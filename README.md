# bond-tool

面向 Linux 运维人员的 Bond 网卡配置与巡检工具。以全屏交互界面为主入口，自动识别发行版，用各系统原生的配置方式创建、查看、删除 Bond，并提供配置预演、失败自动回滚、诊断自检与快照恢复能力；同时提供非交互子命令，便于脚本与自动化批量执行。

## 支持矩阵

| 发行版 | 版本 | 配置方式 | 生效命令 |
|---|---|---|---|
| CentOS | 7（含 7.x） | `/etc/sysconfig/network-scripts/ifcfg-*` | `systemctl restart network` |
| Ubuntu | 20.04 LTS | `/etc/netplan/60-bond-<名称>.yaml`（renderer: networkd） | `netplan apply` |
| Ubuntu | 22.04 LTS | 同上 | `netplan apply` |

其他发行版会给出明确提示并退出。CentOS 7 已于 2024-06-30 EOL，仍可使用，但建议迁移到受支持的发行版。

## 安装

```bash
# 在开发机上交叉编译
GOOS=linux GOARCH=amd64 go build -o dist/bond-tool .
GOOS=linux GOARCH=arm64 go build -o dist/bond-tool .

# 目标机部署
sudo install -m 0755 dist/bond-tool /usr/local/bin/bond-tool
```

无 CGO 依赖，二进制可直接拷贝到目标机运行。

## 交互式使用

```bash
sudo bond-tool
```

主菜单包含：

| 菜单项 | 说明 |
|---|---|
| 新建 Bond | 名称 → 选择成员网口 → 工作模式 → 高级参数 → 地址 → 预演 → 应用 |
| 查看状态 | Bond 列表与详情（模式、链路、成员口速率/双工/故障计数/聚合器 ID） |
| 删除 Bond | 展示受影响文件，输入名称二次确认后删除并还原成员口 |
| 网络诊断 | 内核 Bonding 支持、网口链路、配置语法、cloud-init 覆盖风险等 |
| 备份与回滚 | 浏览历史快照、查看清单、一键恢复 |

通用按键：`↑/↓` 或 `j/k` 移动、`enter` 确认、`esc` 返回上一步、`ctrl+c` 退出。

新建向导写入前会展示每个目标文件的路径、权限与逐行 diff（`+` 绿色、`-` 红色），确认后才落盘并执行生效命令。

## 非交互子命令

```bash
# 创建 802.3ad 动态聚合，DHCP 地址
sudo bond-tool apply --name bond0 --slaves enp1s0,enp2s0 --mode 802.3ad --yes

# 静态地址，先预演
bond-tool apply --name bond0 --slaves enp1s0,enp2s0 --mode 1 \
    --ip 192.168.1.10/24 --gateway 192.168.1.1 --dns 8.8.8.8,1.1.1.1 --dry-run

# 只写配置不生效（适合在 tmux/screen 中手工切换）
sudo bond-tool apply --name bond0 --slaves enp1s0,enp2s0 --no-apply

# 查看状态
bond-tool status
bond-tool status --json

# 删除并还原成员口
sudo bond-tool delete bond0 --yes

# 诊断（存在失败项时退出码为 5）
bond-tool doctor
bond-tool doctor --json

# 快照
bond-tool backup list
sudo bond-tool backup restore 20261113-101500 --yes
bond-tool backup prune --keep 20
```

`apply` 主要参数：

| 参数 | 说明 |
|---|---|
| `--name` | Bond 名称，默认 `bond0` |
| `--slaves` | 成员网口，逗号分隔，至少两个 |
| `--mode` | 模式编号 0-6 或名称（`active-backup`、`802.3ad` 等） |
| `--miimon` | 链路检测间隔（毫秒），默认 100，0 表示关闭 |
| `--lacp-rate` | `slow` / `fast`，仅 802.3ad |
| `--hash-policy` | `layer2`、`layer2+3`、`layer3+4`、`encap2+3`、`encap3+4` |
| `--primary` | 主网口，仅 active-backup |
| `--up-delay` / `--down-delay` | 上/下线延迟（毫秒） |
| `--ip` | 静态地址，CIDR 格式；不填则使用 DHCP |
| `--gateway` / `--dns` | 网关与 DNS（DNS 最多三个） |
| `--dry-run` | 只打印变更，不写盘、不执行命令 |
| `--yes` | 跳过二次确认 |
| `--no-apply` | 只写配置，不执行生效命令 |

## 退出码

| 退出码 | 含义 |
|---|---|
| 0 | 成功 |
| 1 | 参数错误或用户取消 |
| 2 | 系统不支持 |
| 3 | 未以 root 运行 |
| 4 | 生效失败，已自动回滚 |
| 5 | 配置校验失败 / 诊断存在失败项 |
| 6 | 回滚失败，需要手工恢复 |
| 7 | 目标不存在（Bond 或快照） |
| 8 | 运行时错误（读取系统信息失败等） |

## 两种系统的配置差异

| 维度 | CentOS 7 | Ubuntu 20.04 / 22.04 |
|---|---|---|
| 文件位置 | `/etc/sysconfig/network-scripts/ifcfg-bond0`、`ifcfg-<成员口>` | `/etc/netplan/60-bond-bond0.yaml`（单文件） |
| 文件权限 | 0644 | 0600（否则 netplan 告警） |
| 模式写法 | `BONDING_OPTS="mode=active-backup miimon=100"` | `parameters.mode: active-backup` |
| 链路检测 | `miimon=` | `mii-monitor-interval:` |
| LACP | `lacp_rate=fast` | `lacp-rate: fast` |
| 哈希策略 | `xmit_hash_policy=layer3+4` | `transmit-hash-policy: layer3+4` |
| 成员口 | 独立 `ifcfg-<网口>`，含 `MASTER=` / `SLAVE=yes` | 在同一个文件的 `ethernets` 中声明 |
| 默认路由 | `GATEWAY=` | `routes: [{to: 0.0.0.0/0, via: ...}]`（兼容 netplan 0.99） |
| 备份目录 | `/var/lib/bond-tool/backups/<时间戳>/` | 同左 |

## 安全提示

- **CentOS 7 重启网络会断开 SSH**：`systemctl restart network` 会重建所有网卡。建议在 `tmux` / `screen` 中操作，或先使用 `--no-apply` 只写配置，再在控制台确认。
- **务必确认成员口未被占用**：向导与诊断会自动过滤已被 Bond/网桥占用的网口。
- **先预演再应用**：`--dry-run` 或向导的预演页可提前发现路径、权限与内容问题。
- **失败自动回滚**：写入前会创建时间戳快照，生效失败或配置未按预期出现时自动还原并重新加载旧配置；回滚失败会打印快照 ID 与手工恢复命令。
- **日志**：`/var/log/bond-tool.log`（0640），只记录操作与命令结果，不记录 IP/DNS 明文。
- **文件锁**：`/var/lib/bond-tool/lock` 保证同一时刻只有一个实例（含 `backup restore`）修改配置。
- **快照**：`--no-apply` 只写配置不生效，但仍会创建快照，便于随时回到变更前。
- **颜色**：非终端输出或设置环境变量 `NO_COLOR=1` 时自动关闭彩色。

## 目录结构

```text
main.go                 入口：子命令分流 / TUI 启动 / 全局 flag
internal/distro         发行版探测与路径抽象
internal/model          与发行版无关的 Bond 配置模型
internal/validate       名称、IPv4、掩码、网关同网段、模式参数联动校验
internal/render         ifcfg / netplan 双渲染器（纯函数，不落盘）
internal/apply          计划、diff、原子写入、生效与失败回滚
internal/backup         时间戳快照、清单、还原、保留策略
internal/inspect        sysfs 网口枚举、/proc/net/bonding 解析、诊断检查
internal/tui            Bubble Tea 界面
internal/cli            非交互子命令
internal/runner         带超时的命令执行器
internal/logx           文件日志初始化
```

## 开发

```bash
go test ./...                                  # 全量测试
go test ./internal/render -update              # 更新 golden 文件
go vet ./...
GOOS=linux GOARCH=amd64 go build ./...         # 交叉编译校验
```

## 文档

- [架构与配置差异](docs/doc.md)
- [故障排查](docs/troubleshooting.md)
