# bond-tool

Linux Bond 网卡配置与巡检工具。自动识别发行版，用各系统原生的方式创建、查看、删除 Bond，写入前可预演 diff，生效失败自动回滚；同时提供非交互子命令，便于脚本与批量运维。

当前版本：**v2.0.0**

```
支持系统：CentOS 7  ·  Ubuntu 20.04 / 22.04 / 24.04 / 26.04 LTS
配置后端：ifcfg（network-scripts）  ·  netplan（systemd-networkd）
```

## 目录

- [功能特性](#功能特性)
- [支持矩阵](#支持矩阵)
- [工作原理](#工作原理)
- [安装](#安装)
- [快速开始](#快速开始)
- [交互式界面](#交互式界面)
- [命令行参考](#命令行参考)
- [Bond 工作模式](#bond-工作模式)
- [生成的配置文件](#生成的配置文件)
- [快照与回滚](#快照与回滚)
- [诊断项](#诊断项)
- [退出码](#退出码)
- [两种系统的差异](#两种系统的差异)
- [安全须知](#安全须知)
- [故障排查](#故障排查)
- [目录结构](#目录结构)
- [开发](#开发)

## 功能特性

- **发行版自适应**：启动即识别系统与版本，界面顶部常驻显示；不支持的系统给出明确提示并退出。
- **配置预演**：写入前展示每个目标文件的路径、权限与逐行 diff（新增绿色、删除红色），确认后才落盘。
- **失败自动回滚**：写入前创建时间戳快照，生效失败或配置未按预期出现时自动还原并重新加载旧配置。
- **原子写入**：临时文件 + `fsync` + `rename`，拒绝符号链接；netplan 强制 0600，ifcfg 保持 0644。
- **Bond 状态巡检**：解析 `/proc/net/bonding`，展示模式、链路、成员口速率/双工/故障计数/聚合器 ID。
- **删除可还原**：删除 Bond 时从历史快照还原成员口原有配置，而不是留下一堆残废 ifcfg。
- **诊断自检**：内核 Bonding 支持、物理网口链路、配置语法、cloud-init 覆盖风险等 8 项并发检查。
- **双形态**：全屏 TUI 向导 + 非交互子命令，后者支持 `--dry-run`、`--json` 与分级退出码。
- **依赖极简**：仅 `bubbletea` / `bubbles` / `lipgloss` / `yaml.v3`，无 CGO，可静态交叉编译。

## 支持矩阵

| 发行版 | 版本 | 配置方式 | netplan | 生效命令 |
|---|---|---|---|---|
| CentOS | 7（含 7.x） | `/etc/sysconfig/network-scripts/ifcfg-*` | — | `systemctl restart network` |
| Ubuntu | 20.04 LTS | `/etc/netplan/60-bond-<名称>.yaml`（renderer: networkd） | 0.99 | `netplan apply` |
| Ubuntu | 22.04 LTS | 同上 | 0.105 | `netplan apply` |
| Ubuntu | 24.04 LTS | 同上 | 1.0 | `netplan apply` |
| Ubuntu | 26.04 LTS | 同上 | 1.2 | `netplan apply` |

其他发行版（Fedora、Debian、RHEL 8+、非 LTS 的 Ubuntu 等）会提示不支持并以退出码 2 结束。

新增 LTS 版本时，只需在 `internal/distro/distro.go` 的 `UbuntuLTSVersions` 中追加一行，错误提示与诊断建议会自动同步。

> CentOS 7 已于 2024-06-30 EOL，本工具仍完整支持，但建议尽早迁移到受支持的发行版。

## 工作原理

把发行版差异收敛到渲染层，把「写盘 → 生效 → 回滚」收敛到一条流水线：

```text
            ┌──────────────┐        ┌──────────────┐
            │  TUI 向导    │        │  CLI 子命令  │
            └──────┬───────┘        └──────┬───────┘
                   └────────┬──────────────┘
                            ▼
                  model.BondConfig（与系统无关）
                            ▼
                  render.Renderer（按发行版选择实现）
                   ├─ centos7：ifcfg 文件
                   └─ ubuntu ：netplan YAML
                            ▼
                []FileArtifact（路径 / 内容 / 权限）
                            ▼
                  apply.Execute（唯一改系统的入口）
                   ├─ 1 加锁 + 备份快照
                   ├─ 2 原子写盘
                   ├─ 3 预校验（netplan generate）
                   ├─ 4 生效（netplan apply / systemctl restart network）
                   ├─ 5 后置校验（轮询 /proc/net/bonding）
                   └─ 6 失败 → 从快照还原 → 重新加载旧配置
```

因为渲染是纯函数、路径可注入，dry-run、diff、备份、回滚、golden 测试都复用同一条代码路径。

## 安装

环境要求：Go 1.25.1 及以上（仅编译时需要）。

### 在目标机上编译

```bash
git clone <repo> && cd bond-tool
go build -o bond-tool .
sudo install -m 0755 bond-tool /usr/local/bin/
```

### 在开发机交叉编译后拷贝

```bash
GOOS=linux GOARCH=amd64 go build -o dist/bond-tool-linux-amd64 .
GOOS=linux GOARCH=arm64 go build -o dist/bond-tool-linux-arm64 .

scp dist/bond-tool-linux-amd64 root@host:/tmp/bond-tool
ssh root@host 'install -m 0755 /tmp/bond-tool /usr/local/bin/bond-tool'
```

无 CGO、无运行时依赖，单个二进制即可直接运行。

## 发布与打包

一条命令产出可直接分发的发布包（linux/amd64）：

```bash
make release
```

没有 `make` 的环境（例如 Windows）直接调用脚本，效果完全一致：

```bash
bash scripts/release.sh
```

### 依赖

| 工具 | 用途 | 是否必需 |
|---|---|---|
| Go 1.25.1+ | 交叉编译 | 必需 |
| bash | 运行打包脚本 | 必需 |
| tar / gzip | 归档 | 必需 |
| `sha256sum` 或 `shasum` | 生成校验和 | 必需 |
| git | 解析版本号与归档时间戳 | 可选，缺失时回退源码版本 |

Windows 建议在 WSL 或 Git Bash 中执行；未安装 `make` 时用 `bash scripts/release.sh`。

### 常用命令

| 命令 | 说明 |
|---|---|
| `make release` | 打包 |
| `make release VERSION=v2.1.0` | 手工指定版本 |
| `make release-dry` | 只打印版本、包名、文件清单与编译命令，不写任何文件 |
| `bash scripts/release.sh --keep-staging` | 打包后保留 staging 目录，便于排查 |
| `make check` | `gofmt` 校验 + `go vet` + `go test` |
| `make clean` | 删除 `dist/` |

### 版本号规则

二进制内版本**不带** `v`，包名**带** `v`，避免 `bond-tool version` 的输出因构建来源不同而不一致。

| 场景 | 包名版本 | 二进制内版本 |
|---|---|---|
| `--version v2.1.0` 或 `VERSION=v2.1.0` | `v2.1.0` | `2.1.0` |
| 当前提交正好在 tag 上且工作区干净 | `v2.0.0` | `2.0.0` |
| 工作区有未提交改动 | `v2.0.0-dirty` | `2.0.0-dirty` |
| tag 之后还有提交 | `v2.0.0-3-gabc1234` | `2.0.0-3-gabc1234` |
| 仓库没有任何 tag | `v0.0.0-dev+gabc1234` | `0.0.0-dev+gabc1234` |
| 无 git | 源码默认值 `2.0.0` | `2.0.0` |

解析优先级：`--version` > `VERSION` 环境变量 > 精确 tag > `git describe` > 源码默认值。

### 产物结构

```text
dist/
├── bond-tool-v2.0.0-linux-amd64.tar.gz
└── SHA256SUMS                     # <sha256>  bond-tool-v2.0.0-linux-amd64.tar.gz
```

包内结构：

```text
bond-tool-v2.0.0-linux-amd64/
├── bond-tool                      # 0755
├── README.md
├── LICENSE                        # MIT
├── docs/
│   ├── doc.md
│   └── troubleshooting.md
└── examples/
    ├── ifcfg-bond0                # CentOS 7 Bond 主配置
    ├── ifcfg-enp1s0               # CentOS 7 成员口配置
    └── 60-bond-bond0.yaml         # Ubuntu netplan 配置
```

### 校验与安装

```bash
cd dist
sha256sum -c SHA256SUMS              # macOS 用 shasum -a 256 -c SHA256SUMS
tar -xzf bond-tool-v2.0.0-linux-amd64.tar.gz
sudo install -m 0755 bond-tool-v2.0.0-linux-amd64/bond-tool /usr/local/bin/
```

打包脚本在 Linux/amd64 宿主上会自动解包运行 `bond-tool version` 校验版本号；其它宿主跳过并给出提示。检测到 GNU tar 时使用固定 mtime/属主/排序，同一提交重复打包可得到一致的归档。

## 快速开始

```bash
# 1. 交互式：跟随向导完成配置
sudo bond-tool

# 2. 非交互：先预演，确认无误再去掉 --dry-run
bond-tool apply --name bond0 --slaves enp1s0,enp2s0 --mode 802.3ad --dry-run
sudo bond-tool apply --name bond0 --slaves enp1s0,enp2s0 --mode 802.3ad --yes

# 3. 查看结果
bond-tool status
```

## 交互式界面

```bash
sudo bond-tool
```

### 主菜单

```
 bond-tool v2.0.0                                    Ubuntu 22.04 (netplan) · root
 ────────────────────────────────────────────────────────────────────────────────
 请选择操作

 ▌ 1  新建 Bond    选择一个或多个物理网口创建 Bond，写入前可预演 diff
   2  查看状态     查看现有 Bond 的模式、链路与成员口状态
   3  删除 Bond     移除 Bond 配置并把成员口还原为原有配置
   4  网络诊断     检查内核支持、网口链路、配置语法与 cloud-init 风险
   5  备份与回滚   浏览历史快照并一键恢复
   6  退出         退出 bond-tool
```

| 序号 | 菜单项 | 说明 |
|---|---|---|
| 1 | 新建 Bond | 名称 → 成员网口 → 工作模式 → 高级参数 → 地址 → 预演 → 应用 |
| 2 | 查看状态 | Bond 列表与详情（模式、链路、成员口速率/双工/故障计数/聚合器 ID） |
| 3 | 删除 Bond | 展示受影响文件，输入名称二次确认后删除并还原成员口 |
| 4 | 网络诊断 | 内核 Bonding 支持、网口链路、配置语法、cloud-init 覆盖风险等 |
| 5 | 备份与回滚 | 浏览历史快照、查看清单、一键恢复 |
| 6 | 退出 | 退出程序 |

选中项只用一个左侧色条 `▌` 标记，标题加粗显示，其余列位置固定，光标移动时文字不会位移。危险操作（删除 Bond）标题使用警示红。顶部标题栏固定显示工具版本、识别到的系统与当前用户，下方一条细横线收口。

### 新建向导

步骤条：`1 名称 → 2 网口 → 3 模式 → 4 高级参数 → 5 地址 → 6 预演`

1. **名称**：默认 `bond0`，允许字母、数字、下划线、点和连字符，最长 15 字符；已存在的 Bond 名称会被拒绝。
2. **成员网口**：列出物理网口及其连接状态、速率、驱动、MAC，空格多选，至少两个；已被 Bond/网桥占用的网口自动过滤。
3. **模式**：mode 0-6，每项附中文说明与适用场景；选中 `802.3ad` 会自动补齐 `lacp-rate: slow` 与 `transmit-hash-policy: layer3+4`。
4. **高级参数**：`miimon`、`lacp-rate`、`xmit_hash_policy`、`primary`、`updelay`、`downdelay`，按模式动态显示可用项。
5. **地址**：DHCP 或静态；静态含地址、掩码长度、网关（可空）、多个 DNS，并校验网关与地址同网段。
6. **预演**：按文件展示路径、权限与 diff；`a` 应用、`e` 修改、`q` 取消。

### 按键

| 场景 | 按键 |
|---|---|
| 通用 | `↑/↓` 或 `j/k` 移动，`enter` 确认，`esc` 返回上一步，`ctrl+c` 退出 |
| 主菜单 | 直接按 `1`-`6` 进入对应功能 |
| 多选网口 | `空格` 选中/取消 |
| 高级参数 | `←/→` 修改枚举项 |
| 预演页 | `↑/↓` 滚动，`a` 应用，`e` 返回修改，`q` 取消 |
| 状态/诊断/备份页 | `r` 刷新或重新检查，`enter` 查看详情，`esc` 返回列表 |
| 删除确认 | 输入 Bond 名称后回车 |
| 恢复确认 | 输入 `yes` 后回车 |

### 界面配色

全界面统一为青蓝主题，只在 `colors/colors.go` 一处定义：

| 语义 | 深色终端 | 浅色终端 | 用途 |
|---|---|---|---|
| 强调 | `#4EC9D7` | `#0E7C86` | 标题、选中项、序号、按键名 |
| 正文 | `#D7DEE5` | `#1F2328` | 列表项、表格数据 |
| 次要 | `#7D8791` | `#6E7781` | 说明文字、表头、元信息 |
| 弱化 | `#5A636C` | `#8C959F` | 分隔线、未激活序号 |
| 成功 | `#56D364` | `#1A7F37` | 通过、diff 新增 |
| 警告 | `#E3B341` | `#9A6700` | 警告项、危险操作提示 |
| 错误 | `#F85149` | `#CF222E` | 失败、删除、diff 删除 |

正文与灰阶使用 `lipgloss.AdaptiveColor`，终端为浅色背景时自动切换为深色取值。焦点一律用「左侧色条 + 主色加粗」表达，不使用整行反色或背景块。宽度小于 60 列时自动隐藏说明列。

## 命令行参考

```text
bond-tool                                   进入交互式界面
bond-tool <子命令> [参数...]

子命令：apply  status  delete  doctor  backup  version  help
```

### apply

创建或修改 Bond。

```bash
bond-tool apply --slaves enp1s0,enp2s0 [选项]
```

| 参数 | 默认值 | 说明 |
|---|---|---|
| `--name` | `bond0` | Bond 名称 |
| `--slaves` | 必填 | 成员网口，逗号分隔，至少两个 |
| `--mode` | `active-backup` | 模式编号 0-6 或名称（`802.3ad`、`balance-rr` 等） |
| `--miimon` | `100` | 链路检测间隔（毫秒），0 表示关闭 |
| `--lacp-rate` | 模式相关 | `slow` / `fast`，仅 `802.3ad` |
| `--hash-policy` | 模式相关 | `layer2`、`layer2+3`、`layer3+4`、`encap2+3`、`encap3+4` |
| `--primary` | 空 | 主网口，仅 `active-backup`，必须是成员口之一 |
| `--up-delay` / `--down-delay` | `0` | 上/下线延迟（毫秒） |
| `--ip` | 空 | 静态地址，CIDR 格式，如 `192.168.1.10/24`；不填则使用 DHCP |
| `--gateway` | 空 | 网关地址，需与 `--ip` 同网段 |
| `--dns` | 空 | DNS，逗号分隔，最多三个 |
| `--dry-run` | `false` | 只打印变更，不写盘、不执行命令，也不需要 root |
| `--yes` | `false` | 跳过二次确认，供脚本使用 |
| `--no-apply` | `false` | 只写配置，不执行生效命令 |

```bash
# 802.3ad + DHCP
sudo bond-tool apply --name bond0 --slaves enp1s0,enp2s0 --mode 802.3ad --yes

# 主备 + 静态地址，先预演
bond-tool apply --name bond0 --slaves enp1s0,enp2s0 --mode 1 \
    --ip 192.168.1.10/24 --gateway 192.168.1.1 --dns 8.8.8.8,1.1.1.1 --dry-run

# 只写配置，稍后在控制台手工生效
sudo bond-tool apply --name bond0 --slaves enp1s0,enp2s0 --no-apply
```

静态地址模式下，确认前会用 `arping -D` 做一次地址冲突探测（未安装 `arping` 自动跳过）。配置与现有内容一致时不会重复写入，也不会创建多余快照。

### status

```bash
bond-tool status
bond-tool status --json
```

文本输出示例：

```text
名称         模式           状态   成员口   速率
bond0        active-backup  up     2/2 正常 1000 Mbps
```

JSON 字段：`name`、`mode`、`mode_raw`、`mii_status`、`mii_polling_interval_ms`、`up_delay_ms`、`down_delay_ms`、`lacp_rate`、`transmit_hash_policy`、`healthy_slaves`、`slaves`。

### delete

```bash
sudo bond-tool delete bond0 [--dry-run] [--yes] [--no-apply]
```

删除流程：读取 `/proc/net/bonding/bond0` 得到成员口 → 展示将要删除/还原的文件 → 输入 `yes` 二次确认（`--yes` 跳过）→ 从历史快照还原成员口配置 → 删除 Bond 配置 → 生效。TUI 中则要求输入 Bond 名称确认。

找不到历史快照时，成员口会写成不含 `MASTER`/`SLAVE` 的中性配置（不配置地址），并在输出中提示。

### doctor

```bash
bond-tool doctor
bond-tool doctor --json
```

存在必须修复项（`fail`）时退出码为 5，`warn` 不影响退出码。JSON 输出每项含 `id`、`title`、`status`（`pass`/`warn`/`fail`/`skip`）、`message`、`advice`、`duration`。

### backup

```bash
bond-tool backup list [--json]
sudo bond-tool backup restore <快照ID> [--yes] [--no-apply]
bond-tool backup prune --keep 20
```

`restore` 会先还原文件，再执行对应发行版的生效命令；`--no-apply` 只还原文件。该命令与 `apply`/`delete` 共用同一把文件锁。

### 全局参数

仅在无子命令（即进入 TUI）时生效：

| 参数 | 说明 |
|---|---|
| `--log-file <路径>` | 日志文件，默认 `/var/log/bond-tool.log` |
| `--debug` | 输出调试日志 |
| `-h, --help` | 打印帮助（任何模式都可用） |
| `-v, --version` | 打印版本（任何模式都可用） |

## Bond 工作模式

| 编号 | 名称 | 说明 | 交换机配置 |
|---|---|---|---|
| 0 | `balance-rr` | 轮询，吞吐优先 | 静态聚合（port-channel） |
| 1 | `active-backup` | 主备，故障自动切换 | 无需配置，最通用 |
| 2 | `balance-xor` | 按哈希分流 | 静态聚合 |
| 3 | `broadcast` | 所有成员口广播 | 特殊容错场景，带宽浪费严重 |
| 4 | `802.3ad` | 动态聚合（LACP） | LACP 端口组，推荐用于服务器互联 |
| 5 | `balance-tlb` | 自适应发送负载均衡 | 无需配置，下行由单口承载 |
| 6 | `balance-alb` | 自适应收发负载均衡 | 无需配置，依赖 ARP，部分交换机不兼容 |

参数与模式的联动规则：

| 参数 | 允许的模式 |
|---|---|
| `lacp-rate` | 仅 `802.3ad` |
| `xmit_hash_policy` | `802.3ad`、`balance-xor` |
| `primary` | 仅 `active-backup` |
| `miimon` | 0（关闭）或 10–60000 |

## 生成的配置文件

### CentOS 7

`/etc/sysconfig/network-scripts/ifcfg-bond0`（0644）：

```ini
DEVICE=bond0
TYPE=Bond
BONDING_MASTER=yes
ONBOOT=yes
BONDING_OPTS="mode=802.3ad miimon=100 lacp_rate=fast xmit_hash_policy=layer3+4 updelay=200"
NM_CONTROLLED=no
BOOTPROTO=static
IPADDR=192.168.1.10
PREFIX=24
GATEWAY=192.168.1.1
DNS1=8.8.8.8
DNS2=1.1.1.1
```

每个成员口一个文件，`/etc/sysconfig/network-scripts/ifcfg-enp1s0`：

```ini
DEVICE=enp1s0
TYPE=Ethernet
BOOTPROTO=none
ONBOOT=yes
MASTER=bond0
SLAVE=yes
NM_CONTROLLED=no
```

### Ubuntu 20.04 / 22.04 / 24.04 / 26.04

`/etc/netplan/60-bond-bond0.yaml`（0600）：

```yaml
# 由 bond-tool 生成，请勿手工编辑。
network:
  version: 2
  renderer: networkd
  ethernets:
    enp1s0: {}
    enp2s0: {}
  bonds:
    bond0:
      interfaces:
        - enp1s0
        - enp2s0
      parameters:
        mode: 802.3ad
        mii-monitor-interval: 100
        lacp-rate: fast
        transmit-hash-policy: layer3+4
        up-delay: 200
      addresses:
        - 192.168.1.10/24
      routes:
        - to: 0.0.0.0/0
          via: 192.168.1.1
      nameservers:
        addresses:
          - 8.8.8.8
          - 1.1.1.1
```

文件名使用 `60-` 前缀，确保覆盖 `50-cloud-init.yaml` 等低序号文件中同名网口的声明。默认路由刻意写成 `to: 0.0.0.0/0` 而非 `to: default`，以兼容 Ubuntu 20.04 自带的 netplan 0.99。

各版本 netplan 差异：

| Ubuntu | netplan | 对本工具的影响 |
|---|---|---|
| 20.04 | 0.99 | 不支持 `to: default`，故统一使用 `0.0.0.0/0` |
| 22.04 | 0.105 | 同上 |
| 24.04 | 1.0 | bond 与 routes 语法不变；`gateway4` 已弃用（本工具未使用） |
| 26.04 | 1.2 | 语法不变；对损坏配置的容错增强，因此需要逐文件校验 YAML |

由于较新的 netplan 在遇到无法解析的文件时可能跳过该文件继续生成其余配置，而不是整体失败，建议变更前先跑 `bond-tool doctor`，确认「netplan 文件可解析性」一项通过。

## 快照与回滚

每次变更前自动创建快照：

```text
/var/lib/bond-tool/backups/20261113-101500/
├── manifest.json          # 时间、发行版、操作、Bond、模式、文件清单、SHA256、结果
└── files/
    ├── 000-ifcfg-bond0
    └── 001-ifcfg-enp1s0
```

回滚语义：

| 快照记录 | 回滚动作 |
|---|---|
| 文件原本存在 | 写回原始内容与权限，并校验 SHA256 |
| 文件原本不存在 | 从系统删除 |

生效失败时的处理顺序：还原文件 → 重新加载旧配置 → 返回可读错误与快照 ID。

- 完全回滚且旧配置重新加载成功：退出码 4，提示「已自动回滚到变更前的配置」。
- 文件已还原但旧配置无法重新加载：退出码 6，提示需要人工确认。
- 快照还原失败：退出码 6，打印快照 ID 与手工恢复命令。

保留策略：TUI 每次应用后保留最近 20 个快照；CLI 使用 `bond-tool backup prune --keep N` 手动清理。

## 诊断项

`bond-tool doctor` 并发执行以下检查，单项 5 秒超时：

| 检查项 | 判定内容 |
|---|---|
| 操作系统支持 | 是否为 CentOS 7 或受支持的 Ubuntu LTS |
| 运行权限 | 是否以 root 运行 |
| 内核 Bonding 支持 | `bonding_masters` 是否存在、当前有哪些 Bond |
| bonding 模块参数 | `modprobe.d` / `modules-load.d` 中的 `max_bonds`，大于 0 会告警 |
| 配置目录与命令 | `/etc/netplan` 或 `/etc/sysconfig/network-scripts`、`netplan` / `systemctl` 是否可用 |
| netplan 文件可解析性 | 逐个解析 `/etc/netplan/*.yaml`，避免 netplan 1.x 静默跳过损坏文件 |
| cloud-init 覆盖风险 | `/etc/cloud/cloud.cfg.d/` 是否残留网络配置、是否存在 `50-cloud-init.yaml` |
| 物理网口 | 可用物理网口数量、未连接的网口 |
| 现有 Bond 健康 | 整体链路、成员口链路是否 down |
| 配置语法校验 | Ubuntu 执行 `netplan generate`；CentOS ifcfg 为纯文本，直接通过 |

结果分四级：`[✓]` 通过、`[!!]` 警告、`[×]` 失败、`[-]` 跳过，失败与警告项附修复建议。

## 退出码

| 退出码 | 含义 |
|---|---|
| 0 | 成功 |
| 1 | 参数错误或用户取消 |
| 2 | 系统不支持 |
| 3 | 未以 root 运行 |
| 4 | 生效失败，已自动回滚 |
| 5 | 配置校验失败 / 诊断存在失败项 |
| 6 | 回滚失败或需人工介入 |
| 7 | 目标不存在（Bond 或快照） |
| 8 | 运行时错误（读取系统信息失败等） |

## 两种系统的差异

| 维度 | CentOS 7 | Ubuntu 20.04 – 26.04 |
|---|---|---|
| 文件位置 | `ifcfg-bond0` + 每个成员口一个 `ifcfg-<网口>` | 单个 `60-bond-<名称>.yaml` |
| 文件权限 | 0644 | 0600（否则 netplan 告警） |
| 模式写法 | `BONDING_OPTS="mode=802.3ad ..."` | `parameters.mode: 802.3ad` |
| 链路检测 | `miimon=100` | `mii-monitor-interval: 100` |
| LACP 速率 | `lacp_rate=fast` | `lacp-rate: fast` |
| 哈希策略 | `xmit_hash_policy=layer3+4` | `transmit-hash-policy: layer3+4` |
| 主网口 | `primary=enp1s0` | `primary: enp1s0` |
| 上下线延迟 | `updelay` / `downdelay` | `up-delay` / `down-delay` |
| 静态地址 | `BOOTPROTO=static` + `IPADDR` + `PREFIX` | `addresses: [192.168.1.10/24]` |
| 默认路由 | `GATEWAY=` | `routes: [{to: 0.0.0.0/0, via: ...}]` |
| DNS | `DNS1=`、`DNS2=`… | `nameservers.addresses` |
| 成员口 | 独立文件 + `MASTER=` / `SLAVE=yes` | 同一文件的 `ethernets` + `bonds.<名称>.interfaces` |
| 生效命令 | `systemctl restart network`（会断 SSH） | `netplan apply`（增量应用） |
| 备份目录 | `/var/lib/bond-tool/backups/<时间戳>/` | 同左 |

## 安全须知

- **CentOS 7 重启网络会断开 SSH**：`systemctl restart network` 会重建全部网卡。建议在 `tmux` / `screen` 中操作，或先用 `--no-apply` 只写配置，再到控制台生效。
- **先预演再应用**：`--dry-run` 或向导预演页可提前发现路径、权限与内容问题。
- **确认成员口未被占用**：向导与诊断会自动过滤已被 Bond/网桥占用的网口。
- **失败自动回滚**：写入前创建快照，生效失败自动还原并重新加载旧配置；回滚失败会打印快照 ID 与手工恢复命令。
- **`--no-apply` 也会创建快照**，方便随时回到变更前。
- **文件锁**：`/var/lib/bond-tool/lock` 保证同一时刻只有一个实例（含 `backup restore`）修改配置。
- **日志**：`/var/log/bond-tool.log`（0640），只记录操作类型、目标文件、命令退出码与耗时、截断后的错误输出，不记录 IP/DNS 明文。
- **颜色控制**：输出到非终端或设置 `NO_COLOR=1` 时自动关闭彩色。

## 故障排查

| 现象 | 处理 |
|---|---|
| 改完配置 SSH 断了 | 通过控制台登录，执行 `bond-tool backup restore <快照ID> --yes` |
| netplan 报 `Permissions ... too open` | `chmod 600 /etc/netplan/60-bond-*.yaml` |
| 配置被其它 netplan 文件覆盖 | `grep -rn "<网口>" /etc/netplan/`，检查是否存在更高序号文件 |
| 某个网口在 24.04+ 上没生效，但 `netplan apply` 没报错 | 可能有损坏的 YAML 被跳过，执行 `bond-tool doctor` 查看「netplan 文件可解析性」 |
| 重启后配置被 cloud-init 还原 | 写入 `/etc/cloud/cloud.cfg.d/99-disable-network-config.cfg`：`network: {config: disabled}` |
| Bond 接口不存在 | `lsmod \| grep bonding`、`ip link`、`journalctl -u network` / `-u systemd-networkd` |
| 删除 Bond 后配置已删、设备仍在 | `ip link set bond0 down && ip link del bond0`；若删除后立刻重现，检查 `/etc/modprobe.d` 里的 `options bonding max_bonds` |
| 802.3ad 聚合器 ID 不一致 | 检查交换机 LACP 端口组配置、速率与 key |
| 提示锁被占用 | `ps aux \| grep bond-tool`，确认无其它实例 |

完整排查步骤见 [docs/troubleshooting.md](docs/troubleshooting.md)。

## 目录结构

```text
main.go                 入口：子命令分流 / TUI 启动 / 全局 flag
colors/                 Lipgloss 样式常量
internal/
├── distro/             发行版探测、路径抽象（可注入 Root 便于测试）
├── model/              Bond 配置模型与模式枚举（与发行版无关）
├── validate/           名称、IPv4、掩码、网关同网段、模式参数联动
├── render/             ifcfg / netplan 双渲染器（纯函数，不落盘）+ golden 测试
├── apply/              计划、diff、原子写入、生效、失败回滚、文件锁
├── backup/             时间戳快照、manifest、还原、保留策略
├── inspect/            sysfs 网口枚举、/proc/net/bonding 解析、诊断检查
├── tui/                Bubble Tea 界面（主菜单 + 5 个功能页）
├── cli/                非交互子命令与输出格式
├── runner/             带超时的命令执行器
├── logx/               文件日志初始化
└── version/            版本号
docs/
├── doc.md              架构说明与配置差异
└── troubleshooting.md  故障排查手册
```

## 开发

```bash
go test ./...                        # 全量测试
go test ./internal/render -update    # 更新 golden 文件
go vet ./...
GOOS=linux GOARCH=amd64 go build ./...   # 交叉编译校验
GOOS=linux GOARCH=arm64 go build ./...
```

测试特点：

- 所有读写经 `distro.Paths.Root` 映射到临时目录，Windows 开发机也能跑完整的写盘、备份、回滚测试。
- `runner.Runner` 为接口，测试可注入成功/失败/超时的假执行器。
- 渲染器输出与 `internal/render/testdata/` 下的 ifcfg / netplan golden 文件逐字节比对。
- 回滚路径覆盖：写入失败、预校验失败、生效失败、回滚后重新加载失败。

## 依赖

| 依赖 | 用途 |
|---|---|
| `github.com/charmbracelet/bubbletea` | TUI 运行时 |
| `github.com/charmbracelet/bubbles` | 输入框等组件 |
| `github.com/charmbracelet/lipgloss` | 终端样式与布局 |
| `gopkg.in/yaml.v3` | netplan 配置结构化生成 |

Go 1.25.1，无 CGO，可静态交叉编译到 `linux/amd64`、`linux/arm64`。

## 文档

- [架构说明与配置差异](docs/doc.md)
- [故障排查手册](docs/troubleshooting.md)
