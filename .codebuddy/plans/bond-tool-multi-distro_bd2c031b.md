---
name: bond-tool-multi-distro
overview: 为 bond-tool 引入发行版抽象层（CentOS 7 ifcfg / Ubuntu 20.04+22.04 netplan 双渲染器），并新增主菜单、配置预演与应用回滚、bond 状态查看与删除、诊断自检、非交互 CLI 子命令、时间戳备份中心六大能力。
todos:
  - id: distro-core
    content: 用 [skill:lsp-code-analysis] 定位全部调用点，实现 distro 探测与 Paths 抽象，替换 main.go 门禁
    status: completed
  - id: render-layer
    content: 定义 BondConfig 模型与校验，实现 CentOS7 ifcfg 与 Ubuntu netplan 双渲染器及 golden 测试
    status: completed
    dependencies:
      - distro-core
  - id: apply-pipeline
    content: 实现 runner、原子写、时间戳备份与 manifest、失败自动回滚的 apply 流水线
    status: completed
    dependencies:
      - render-layer
  - id: inspect-doctor
    content: 用 sysfs 重写网口枚举，解析 /proc/net/bonding，实现诊断检查项与分级建议
    status: completed
    dependencies:
      - distro-core
  - id: tui-wizard
    content: 实现主菜单与新建向导：模式选择、高级参数、diff 预演、应用与结果页
    status: completed
    dependencies:
      - render-layer
      - apply-pipeline
  - id: tui-pages
    content: 实现状态查看、删除还原、诊断、备份回滚四个页面
    status: completed
    dependencies:
      - inspect-doctor
      - tui-wizard
  - id: cli-commands
    content: 实现 apply/status/delete/doctor/backup 子命令，支持 dry-run、JSON 与退出码
    status: completed
    dependencies:
      - render-layer
      - apply-pipeline
      - inspect-doctor
  - id: docs-verify
    content: 用 [subagent:code-explorer] 核对残留引用，更新 README/docs，清理遗留文件并交叉编译验证
    status: completed
    dependencies:
      - tui-wizard
      - tui-pages
      - cli-commands
---

## 产品概述
面向 Linux 运维人员的 Bond 网卡配置与巡检工具。以全屏交互式终端界面为主入口，自动识别当前系统类型，在 CentOS 7、Ubuntu 20.04、Ubuntu 22.04 上以各自系统原生方式创建、查看、删除 Bond，并提供配置预演、失败回滚、诊断自检与备份恢复能力；同时提供非交互子命令，便于批量与自动化执行。

## 核心功能
- **系统识别与适配**：启动即识别发行版与版本，界面顶部常驻显示；不支持的系统给出明确提示并退出。不同系统使用各自的配置文件格式、文件权限与生效方式，用户无感知。
- **新建 Bond 向导**：名称 → 选择至少 2 个物理网口（显示连接状态、速率、驱动、MAC，自动过滤已占用/虚拟/回环网口）→ 选择工作模式（0-6，附中文说明与适用场景）→ 高级参数（链路检测间隔、LACP 速率、哈希策略、主网口、上/下线延迟）→ IP 方式（DHCP 或静态，静态含地址、掩码长度、网关、多个 DNS，并校验网关与地址同网段）→ 预演 → 确认应用。
- **配置预演与应用**：写盘前展示每个目标文件的路径、权限、完整内容以及与现有文件的差异（新增/删除行着色）；确认后原子写入并自动生效；生效失败自动还原到变更前状态并说明原因；支持"只生成不生效"。
- **Bond 状态查看**：汇总列表与详情页，展示模式、链路状态、成员口、各成员速率与双工、聚合器标识、故障计数，可手动刷新。
- **Bond 删除**：展示受影响文件与成员口还原方案，需输入名称二次确认，删除后恢复成员口原有配置并生效。
- **诊断自检**：检查内核 Bond 支持、网口物理连接与速率、地址冲突、网关可达性、配置文件语法、云初始化配置覆盖风险，结果分为通过/警告/失败并附修复建议。
- **备份与回滚**：每次变更生成带时间戳的快照与清单文件，可浏览历史快照、查看内容摘要并一键恢复；自动清理超出保留数量的旧快照。
- **非交互子命令**：新建、查看、删除、诊断、备份/恢复均可通过参数化命令完成，支持预演、JSON 输出与"免确认"开关，并以不同退出码区分成功、参数错误、系统不支持、未提权、生效失败已回滚、回滚失败等情形。

## 界面与交互效果
- 全屏终端界面，顶部标题栏固定显示工具名、版本、识别到的系统与当前配置方式；底部常驻快捷键提示。
- 主菜单为纵向列表，方向键移动、回车进入，当前项高亮并在右侧显示一句话说明；危险操作项以警示色标注。
- 统一终端配色：标题品红加粗、选中项绿色、错误红色、警告橙色、辅助说明灰色、表格表头反色。
- 向导以步骤条展示进度（如 1/5），支持 esc 返回上一步、ctrl+c 随时退出。
- 应用与删除前必须二次确认；长内容页支持上下滚动与分页；执行耗时命令时显示加载动画与耗时。


## 技术栈

- **语言**：Go 1.25.1（沿用，无 CGO，可静态交叉编译）
- **TUI**：`charmbracelet/bubbletea v1.3.6` + `bubbles v0.21.0` + `lipgloss v1.1.0`（沿用；需修正 `go.mod` 中 lipgloss 被误标为 indirect 的问题）
- **YAML**：`gopkg.in/yaml.v3`（新增，唯一新依赖；netplan 配置必须结构化生成，禁止手工拼接缩进）
- **CLI**：标准库 `flag` + 手写子命令路由（不引入 cobra，保持依赖极简）
- **进程执行**：`os/exec` + `context` 超时，全程 argv 传参，禁止 `sh -c`
- **日志**：标准库 `log/slog`，输出到文件
- **测试**：标准库 `testing` + `testdata/` golden 文件

## 实现方案

### 核心策略：把发行版差异收敛为一层，把"写盘→生效→回滚"收敛为一条流水线

UI 与 CLI 只构造与发行版无关的 `model.BondConfig`；由 `render.Renderer` 把它翻译成"文件清单 + 命令清单"；由 `apply` 唯一流水线负责备份、写盘、生效、校验与回滚。这样 dry-run、diff、备份、原子写、回滚、golden 测试全部复用同一条代码路径。

```mermaid
graph TD
    M[main.go] --> Q{首个参数是子命令?}
    Q -->|是| CLI[internal/cli]
    Q -->|否| TUI[internal/tui 主菜单]
    CLI --> AP[internal/apply 流水线]
    TUI --> AP
    TUI --> INS[internal/inspect 状态与诊断]
    AP --> RD[internal/render Renderer]
    AP --> BK[internal/backup 快照]
    AP --> RUN[internal/runner 命令执行]
    RD --> C7[centos7 ifcfg 渲染]
    RD --> UB[ubuntu netplan 渲染]
    AP --> DS[internal/distro 探测 + Paths]
    BK --> DS
    INS --> DS
```

流水线（`apply.Execute`）：

```text
BondConfig
  └─ Renderer.Render ──▶ []FileArtifact  (路径 / 内容 / 权限 / 是否删除)
       ├─ 1. 备份：受影响路径（含从口旧配置）复制到 /var/lib/bond-tool/backups/<时间戳>/ + manifest.json
       ├─ 2. 预检：名称与 IP 合法性、从口存在性、端口占用、netplan generate（Ubuntu）
       ├─ 3. 写盘：临时文件 + fsync + rename，netplan 0600 / ifcfg 0644，拒绝符号链接
       ├─ 4. 生效：netplan apply / systemctl restart network（超时 + 捕获输出）
       ├─ 5. 后置校验：/proc/net/bonding/<name> 存在且 MII Status 为 up
       └─ 6. 失败 ──▶ 从快照还原 + 再次生效 + 返回可读错误与快照 ID
```

### 关键决策与理由

1. **Renderer 返回文件清单，不直接落盘**。现有 `bonding_test.go` 把模板在测试里复制一份导致漂移，根因就是"渲染与落盘耦合"。改为纯函数渲染后，golden 测试直接断言生产模板输出。
2. **语义化模式枚举作为唯一真值**。UI/CLI 存 `active-backup`、`802.3ad` 这类语义值，由各渲染器序列化：ifcfg 写入 `BONDING_OPTS="mode=802.3ad ..."`，netplan 写入 `parameters.mode: 802.3ad`。禁止在 UI 层存数字后直接拼进模板。
3. **所有路径经 `distro.Paths.Root` 前缀**。生产为 `""`，测试为 `t.TempDir()`，使 Windows 开发机也能跑全部单测（当前开发机即 Windows）。
4. **零 shell 拼接**。一律 `exec.CommandContext(ctx, name, args...)`；网口名先用白名单正则校验，再确认存在于 `/sys/class/net`，避免命令/路径注入。
5. **Ubuntu 侧额外护栏**：写入前扫描 `/etc/netplan/*.yaml`，若已有文件声明同一从口则给出覆盖警告；检查 `/etc/cloud/cloud.cfg.d/` 是否残留网络配置；文件名用 `60-` 前缀确保合并优先级最高；权限强制 0600。
6. **CentOS 侧向后兼容**：文件名、键名、`NM_CONTROLLED=no`、默认值 `active-backup` + `miimon=100` 全部保持不变，老用户的既有认知与产物不受影响。
7. **并发保护**：进程内互斥 + 文件锁 `/var/lib/bond-tool/lock`，防止 TUI 与 CLI 同时改配置。

### 性能考量

- 渲染与解析复杂度均为 O(文件数) / O(网口数)，可忽略。
- 真正的瓶颈是外部命令：`netplan apply` 约 0.5-2s，`systemctl restart network` 约 1-3s。策略：只执行一次、统一超时（普通命令 30s，重启网络 60s）、TUI 中以 `tea.Cmd` 异步执行并显示 spinner，绝不阻塞 `Update`。
- 网口与 bond 状态在进入页面时采集一次并缓存在模型中，`r` 键显式刷新；禁止在 `View` 中做 sysfs 读取（每帧 IO 会明显掉帧）。
- 诊断检查项用 `sync.WaitGroup` 并发执行，单项命令 3s 超时，整体 10s 上限，避免某个 `ethtool` 卡死拖垮界面。

### 可靠性与安全

- 启动即校验 root（`os.Geteuid()`），未提权直接退出并给出 `sudo` 提示。
- 日志 `/var/log/bond-tool.log`（0640）：记录 argv、退出码、耗时、截断至 4KB 的 stderr；不记录 IP/DNS 等配置明文，仅记录 bond 名称与模式。
- 回滚失败时绝不静默：输出快照路径与手工恢复命令，退出码 6。

### 避免技术债

- 复用现有 Bubble Tea 的 `map[Step]handler` 分发表模式，改造为 `type page int` + `map[page]` 页面路由，减少回归面。
- 保留现有中文文案与 `colors.*` 样式常量风格，仅补充菜单/表格所需样式。
- 除 `yaml.v3` 外不新增依赖；不引入 DI 框架、不引入 ORM 式过度抽象。

## 实施要点（避免回归的具体注意事项）

- **修复三个既有缺陷**：`internal/bonding.go:358-359`、`388-391` 先 `nextStep(StepConfig)`（内部清空 `m.err`）再 `applyBondConfig`，导致失败错误不显示；`566-602` 先 `os.Create` 再 `template.Parse`，模板报错时文件已被截断为空；`604-632` 备份固定 `.bak` 后缀，多次运行互相覆盖。新流水线须天然消除这三类问题。
- **`getInputValue` 的 placeholder 回退保留**，但静态模式下 IP/前缀为空必须报错（现有实现允许空值落盘，会生成残缺配置）。
- **网口枚举重写**：`os.ReadDir("/sys/class/net")`，过滤 `lo`、过滤 `type != 1`、过滤存在 `master` 链接（已被占用）、过滤无 `device` 目录的纯虚拟口，名称自然排序；兼容 `eno1`/`enx*`/`em*`/`ens*`/`enp*s*`。
- **CentOS 生效命令在 SSH 下有断连风险**：默认要求交互确认；CLI 必须显式 `--yes`；提供 `--no-apply` 只写配置不生效；帮助文案提示在 tmux/screen 中执行。
- **Ubuntu 统一使用 `routes: [{to: default, via: ...}]`**，不使用 22.04 已废弃的 `gateway4`；`renderer: networkd` 显式声明。
- **模式与参数联动校验**：`802.3ad` 才允许 `lacp-rate`/`transmit-hash-policy`；`active-backup` 才允许 `primary`；`balance-tlb`/`balance-alb` 不支持 `primary`；`miimon=0` 时不得同时配置 `arp-interval`。
- **交叉编译必须通过**：`GOOS=linux GOARCH=amd64 go build ./...` 与 `go vet ./...` 需在 Windows 上通过，代码中不得出现 Linux-only 的编译期依赖。
- **遗留物清理**：删除 `test/main.go`（与主程序无关的 bubbletea 示例）、`internal/netinterface.go`、`internal/bonding.go`、`internal/bonding_test.go`、`internal/os.go`；`.gitignore` 补充仓库根目录的 4.6MB 构建产物 `bond-tool`。
- **每个可编译的里程碑立即 `git commit`**（遵循既有习惯）。
- **文档同步**：README 明确 CentOS 7 已于 2024-06-30 EOL，仍支持但建议迁移；给出两台系统的配置样例与故障排查步骤。

## 界面实现（终端）

- **主菜单页**：标题栏 `bond-tool v2.0 | CentOS 7.9 (ifcfg) | root`；列表项 `新建 Bond / 查看状态 / 删除 Bond / 网络诊断 / 备份与回滚 / 退出`，右侧灰色一句话说明；`↑↓/jk` 移动、`enter` 进入、`q` 退出。
- **新建向导**：顶部步骤条 `[1/6] 网口 → 模式 → 高级 → 地址 → 预演 → 完成`；模式选择页每项显示 `0 balance-rr  轮询，吞吐优先`，选中项附适用场景提示；高级参数页可折叠，默认值与原行为一致。
- **预演页**：按文件分块，标题为 `路径 (权限)`，正文为 diff（`+` 绿色、`-` 红色、上下文灰色），`↑↓` 滚动，`a` 应用、`e` 返回修改、`q` 取消。
- **状态页**：表格列 `名称 / 模式 / 状态 / 成员口 / 速率`，反色表头；`enter` 查看详情（聚合器 ID、各口链路与故障计数）。
- **诊断页**：分组列出检查项，前缀 `[✓] [!!] [×]` 对应绿/橙/红，失败项下方缩进给出修复建议。
- **备份页**：按时间倒序列出快照，`enter` 查看清单，`r` 恢复（需输入 `yes` 确认）。

## 目录结构

```text
bond-tool/
├── main.go                              # [MODIFY] 极薄入口：参数分流（子命令/TUI）、全局 flag（--log-file/--no-color）、错误与退出码
├── go.mod / go.sum                      # [MODIFY] 新增 yaml.v3；修正 lipgloss 为直接依赖
├── .gitignore                           # [MODIFY] 忽略根目录构建产物 bond-tool、dist/、.idea
├── README.md                            # [NEW] 支持矩阵、安装编译、两种系统的用法示例、安全提示、CentOS 7 EOL 说明
├── colors/colors.go                     # [MODIFY] 删除未使用的 questionStyle；新增 MenuItemStyle/MenuDescStyle/TableHeaderStyle/DiffAddStyle/DiffDelStyle
├── internal/
│   ├── distro/
│   │   ├── distro.go                    # [NEW] Distro 值对象（ID/VersionID/Family/DisplayName）、Supported()、能力标记（ifcfg/netplan）
│   │   ├── detect.go                    # [NEW] 解析 /etc/os-release，精确匹配 centos+7、ubuntu+20.04/22.04；未知系统返回可读错误
│   │   ├── paths.go                     # [NEW] Paths{Root}，提供 OsRelease/NetplanDir/IfcfgDir/BackupDir/LogPath 等；测试可注入 Root
│   │   ├── runtime.go                   # [NEW] CheckRoot()、HasCommand(name)、EUID 抽象（供测试 mock）
│   │   └── detect_test.go               # [NEW] 表驱动：CentOS 7.9 / Ubuntu 20.04 / 22.04 / Fedora 37（拒绝）/ 非 Linux（拒绝）/ 缺 ID（拒绝）
│   ├── model/
│   │   └── config.go                    # [NEW] BondConfig、BondMode 枚举与中文描述、IPConfig、生成/解析 mode 的辅助方法；纯数据无 IO
│   ├── validate/
│   │   ├── validate.go                  # [NEW] 名称、IPv4、前缀 0-32、网关同网段、多 DNS（≤3）、模式参数联动、网口名白名单
│   │   └── validate_test.go             # [NEW] 覆盖边界：空值、越界前缀、跨网段网关、非法模式组合
│   ├── render/
│   │   ├── renderer.go                  # [NEW] FileArtifact + Renderer 接口 + 按 Distro 选择实现的工厂 New(d)
│   │   ├── centos7.go                   # [NEW] ifcfg-bond / ifcfg-slave 渲染（多 DNS 为 DNS1..DNSn、BONDING_OPTS 组装、Delete 标记）
│   │   ├── ubuntu.go                    # [NEW] netplan YAML 结构化渲染（ethernets/bonds/parameters/routes/nameservers），0600，Delete 标记
│   │   ├── centos7_test.go              # [NEW] golden 对比 + 关键键断言 + 静态/DHCP 两种
│   │   ├── ubuntu_test.go               # [NEW] golden 对比 + yaml.Unmarshal 语义断言（缩进与键名错误可被捕获）
│   │   └── testdata/                    # [NEW] centos7_bond0_static.ifcfg、centos7_bond0_dhcp.ifcfg、centos7_enp1s0_slave.ifcfg、ubuntu_bond0_8023ad.yaml、ubuntu_bond0_dhcp.yaml
│   ├── runner/
│   │   ├── runner.go                    # [NEW] Runner 接口 + Exec 实现：context 超时、argv、合并输出、耗时统计、错误包装
│   │   └── runner_test.go               # [NEW] 用临时脚本验证超时、退出码、输出截断
│   ├── backup/
│   │   ├── manifest.go                  # [NEW] Manifest 结构（ID/时间/发行版/操作/文件列表/校验和）
│   │   ├── backup.go                    # [NEW] 创建时间戳快照（io.Copy 而非 cp）、写 manifest.json、按保留数 N 清理
│   │   ├── restore.go                   # [NEW] 按 ID 还原（含"原文件不存在则删除当前文件"语义）、校验和校验
│   │   └── backup_test.go               # [NEW] t.TempDir 下 roundtrip、缺失文件语义、prune 边界
│   ├── apply/
│   │   ├── plan.go                      # [NEW] Plan（Artifacts/Diffs/Backup/Precheck/Apply）、NewPlan 生成与渲染、Diff 计算
│   │   ├── atomic.go                    # [NEW] 原子写：同目录 tmp + chmod + fsync + rename；Lstat 拒绝符号链接
│   │   ├── diff.go                     # [NEW] 行级 diff（精简 LCS），输出带 +/-/上下文标记的结构供 TUI 与 CLI 复用
│   │   ├── apply.go                     # [NEW] Execute：文件锁 → 备份 → 写盘 → 生效 → 后置校验 → 失败回滚；Result 含耗时与输出
│   │   └── apply_test.go                # [NEW] 注入假 Runner 与假 Paths，覆盖成功、写盘失败回滚、生效失败回滚、回滚失败路径
│   ├── inspect/
│   │   ├── interfaces.go                # [NEW] sysfs 网口枚举与属性（operstate/carrier/speed/duplex/mac/driver/是否被占用）
│   │   ├── bond.go                      # [NEW] 解析 /proc/net/bonding/*：模式、MII 状态、成员口、速率、聚合器 ID、故障计数
│   │   ├── doctor.go                    # [NEW] 检查项集合（bonding 模块、网口链路、地址冲突 arping 可选、网关同网段、netplan generate、cloud-init 覆盖），返回 Pass/Warn/Fail + 建议
│   │   ├── interfaces_test.go           # [NEW] 用 fixture 目录模拟 sysfs
│   │   ├── bond_test.go                 # [NEW] 用真实 /proc/net/bonding 样本做解析断言
│   │   └── doctor_test.go               # [NEW] 注入假命令结果，验证分级与建议文案
│   ├── logx/logx.go                     # [NEW] slog 初始化（文件 0640）、字段规范、错误截断
│   ├── tui/
│   │   ├── app.go                       # [NEW] 根模型：页面栈、全局按键（q/ctrl+c/esc）、标题栏与底栏渲染、tea.Cmd 异步消息
│   │   ├── keys.go                      # [NEW] 按键绑定常量与帮助文案
│   │   ├── components.go                # [NEW] 可复用组件：单选列表、多选列表、表单字段、表格、diff 视图、确认框、spinner
│   │   ├── page_wizard.go               # [NEW] 新建向导六步状态机（名称/网口/模式/高级/地址/预演）+ 应用结果页
│   │   ├── page_status.go               # [NEW] 列表与详情的双级页面，r 刷新
│   │   ├── page_delete.go               # [NEW] 选择 bond → 影响范围 → 输入名称确认 → 删除并生效
│   │   ├── page_doctor.go               # [NEW] 并发跑检查、分组展示、展开修复建议
│   │   ├── page_backup.go               # [NEW] 快照列表、清单查看、恢复确认
│   │   └── app_test.go                  # [NEW] 用 teatest 风格直接驱动 Update，断言页面切换与错误态
│   ├── cli/
│   │   ├── cli.go                       # [NEW] 子命令路由、全局 flag、用法文本、退出码常量（0/1/2/3/4/5/6）
│   │   ├── apply.go                     # [NEW] --name/--slaves/--mode/--miimon/--static/--gateway/--dns/--dhcp/--dry-run/--yes/--no-apply
│   │   ├── status.go                    # [NEW] 表格输出 + --json
│   │   ├── delete.go                    # [NEW] 二次确认（--yes 跳过）+ --dry-run
│   │   ├── doctor.go                    # [NEW] 文本/JSON 两种输出，非零退出码表示存在 Fail 项
│   │   ├── backup.go                    # [NEW] backup list / backup restore <id>
│   │   └── output.go                    # [NEW] 文本与 JSON 统一输出、颜色降级（非 TTY 自动关闭）
│   ├── bonding.go                       # [DELETE] 职责拆入 tui/page_wizard.go、render、apply
│   ├── bonding_test.go                  # [DELETE] 由 render 的 golden 测试取代
│   ├── netinterface.go                  # [DELETE] 由 inspect/interfaces.go 取代
│   └── os.go                            # [DELETE] IsCentOS7 由 distro/detect.go 取代，CheckUser 迁至 distro/runtime.go
├── test/main.go                         # [DELETE] 与主程序无关的 bubbletea 示例
└── docs/
    ├── doc.md                           # [MODIFY] 改为架构说明：分层、流水线、两种发行版的配置差异对照表
    └── troubleshooting.md               # [NEW] SSH 断连自救、netplan 合并顺序冲突、cloud-init 覆盖、回滚操作、日志位置
```

## 关键接口

```go
// internal/model/config.go
type BondMode string

const (
	ModeBalanceRR    BondMode = "balance-rr"    // 0
	ModeActiveBackup BondMode = "active-backup" // 1
	ModeBalanceXOR   BondMode = "balance-xor"   // 2
	ModeBroadcast    BondMode = "broadcast"     // 3
	Mode8023AD       BondMode = "802.3ad"       // 4
	ModeBalanceTLB   BondMode = "balance-tlb"   // 5
	ModeBalanceALB   BondMode = "balance-alb"   // 6
)

type BondConfig struct {
	Name         string
	Slaves       []string
	Mode         BondMode
	MIIMonitor   int      // 毫秒，0 表示关闭链路检测
	LACPRate     string   // slow | fast，仅 802.3ad
	HashPolicy   string   // layer2 | layer2+3 | layer3+4 | encap2+3 | encap3+4
	Primary      string   // 仅 active-backup
	UpDelay      int
	DownDelay    int
	DHCP         bool
	Address      string   // CIDR，如 192.168.1.100/24
	Gateway      string
	DNSServers   []string
}
```

```go
// internal/render/renderer.go
type FileArtifact struct {
	Path    string      // 绝对路径
	Content []byte      // 为空且 Delete 为 true 时表示移除该文件
	Mode    os.FileMode // ifcfg 0644 / netplan 0600
	Delete  bool
}

type Renderer interface {
	DistroID() string
	Render(cfg model.BondConfig) ([]FileArtifact, error)
	TouchPaths(cfg model.BondConfig) []string // 需要备份的既有文件（含从口旧配置、可能被覆盖的 netplan 文件）
	PrecheckCmds() [][]string                 // Ubuntu: netplan generate；CentOS: 空
	ApplyCmds() [][]string                    // Ubuntu: netplan apply；CentOS: systemctl restart network
}
```

```go
// internal/apply/plan.go
type Plan struct {
	Distro    distro.Distro
	Artifacts []render.FileArtifact
	Diffs     []Diff
	Backup    backup.Manifest
	Precheck  [][]string
	Apply     [][]string
}

type Result struct {
	SnapshotID string
	Applied    bool
	RolledBack bool
	Duration   time.Duration
	Output     string
}
```


## Agent Extensions

### Skill
- **lsp-code-analysis**
  - Purpose: 在拆分 `internal` 包之前，用语义分析定位 `IsCentOS7`、`GetPhysicalInterfaceNames`、`applyBondConfig`、`bondIfCfg`、`createBondConfig`、`createSlaveConfig`、`Model` 的全部定义与引用，确认 `main.go` 的 dot-import 和跨文件耦合点。
  - Expected outcome: 得到完整的符号引用清单，确保删除 `bonding.go`/`os.go`/`netinterface.go` 时没有遗漏调用点，重构后一次编译通过。

### SubAgent
- **code-explorer**
  - Purpose: 收尾阶段对全仓做一次残留扫描，核对是否还有硬编码的 `/etc/sysconfig/network-scripts`、`systemctl restart network`、旧 `Step` 枚举引用，以及 README/docs 与实际实现（子命令名、flag、退出码）是否一致。
  - Expected outcome: 输出残留引用清单与文档不一致项，逐条修正后仓库无死代码、无过期文档。
