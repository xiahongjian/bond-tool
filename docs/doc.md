# 架构说明

## 设计目标

1. **发行版差异只收敛在一层**：UI 与 CLI 只构造与系统无关的 `model.BondConfig`，由 `render.Renderer` 翻译成具体文件。
2. **写盘、生效、回滚只有一条流水线**：`apply.Execute` 是唯一会修改系统的入口，dry-run、diff、备份、原子写、回滚、golden 测试共用同一条代码路径。
3. **纯函数渲染**：渲染器只返回「文件清单 + 命令清单」，不直接落盘，因此可以完全离线测试。

## 分层

```text
main.go
  ├─ internal/cli   (非交互子命令)
  └─ internal/tui   (交互界面)
         │
         ▼
   internal/apply   ──► internal/backup ──► internal/fsutil
         │                  │
         │                  ▼
         │            internal/runner
         ▼
   internal/render  ──► internal/model / internal/validate
         │
         ▼
   internal/distro  (Distro + Paths)
         │
         ▼
   internal/inspect (sysfs / /proc)
```

## 执行流水线

```text
BondConfig
  └─ Renderer.Render ──► []FileArtifact（路径 / 内容 / 权限 / 是否删除）
       ├─ 1. 备份：受影响路径复制到 /var/lib/bond-tool/backups/<时间戳>/ + manifest.json
       ├─ 2. 写盘：临时文件 + fsync + rename，netplan 0600 / ifcfg 0644，拒绝符号链接
       ├─ 3. 预校验：Ubuntu 执行 netplan generate（CentOS 为纯文本，无需校验）
       ├─ 4. 生效：netplan apply / systemctl restart network（带超时、捕获输出）
       ├─ 5. 后置校验：轮询 /proc/net/bonding/<名称> 是否按预期出现或消失
       └─ 6. 失败：从快照还原 → 重新加载旧配置 → 返回可读错误与快照 ID
```

快照目录结构：

```text
/var/lib/bond-tool/backups/20261113-101500/
├── manifest.json     # 时间、发行版、操作、Bond、文件清单、SHA256、结果
└── files/
    ├── 000-ifcfg-bond0
    └── 001-ifcfg-enp1s0
```

回滚语义：

| 快照记录 | 回滚动作 |
|---|---|
| 文件原本存在 | 写回原始内容与权限，并校验 SHA256 |
| 文件原本不存在 | 从宿主机删除 |

## 为什么 mode 用语义值而不是数字

ifcfg 的 `BONDING_OPTS` 与 netplan 的 `parameters.mode` 写法不同（数字 vs 字符串），
且 netplan 的键名与 ifcfg 完全不同（`mii-monitor-interval` vs `miimon`）。
若在 UI 层存数字再拼模板，两个渲染器都要做二次映射且容易漏项。
因此 `model.BondMode` 统一用语义值（`active-backup`、`802.3ad`…），
由渲染器负责序列化，`BondMode.Number()` 仅用于展示与 ifcfg 兼容。

## 配置格式对照

| 维度 | CentOS 7 | Ubuntu 20.04 – 26.04 |
|---|---|---|
| 文件 | `/etc/sysconfig/network-scripts/ifcfg-bond0`、`ifcfg-<成员口>` | `/etc/netplan/60-bond-bond0.yaml` |
| 权限 | 0644 | 0600 |
| 模式 | `BONDING_OPTS="mode=802.3ad ..."` | `parameters.mode: 802.3ad` |
| 链路检测 | `miimon=100` | `mii-monitor-interval: 100` |
| LACP 速率 | `lacp_rate=fast` | `lacp-rate: fast` |
| 哈希策略 | `xmit_hash_policy=layer3+4` | `transmit-hash-policy: layer3+4` |
| 主网口 | `primary=enp1s0` | `primary: enp1s0` |
| 上下线延迟 | `updelay=200` / `downdelay=200` | `up-delay: 200` / `down-delay: 200` |
| 静态地址 | `BOOTPROTO=static` + `IPADDR` + `PREFIX` | `addresses: [192.168.1.10/24]` |
| 默认路由 | `GATEWAY=192.168.1.1` | `routes: [{to: 0.0.0.0/0, via: 192.168.1.1}]` |
| DNS | `DNS1=`、`DNS2=`… | `nameservers.addresses: [...]` |
| 成员口 | 独立 ifcfg + `MASTER=` / `SLAVE=yes` | 同一文件的 `ethernets` + `bonds.<名称>.interfaces` |
| 生效 | `systemctl restart network`（会断 SSH） | `netplan apply`（增量应用） |

Ubuntu 侧刻意使用 `to: 0.0.0.0/0` 而不是 `to: default`，
因为 `default` 关键字需要 netplan ≥ 0.103，而 Ubuntu 20.04 自带 0.99。

## 参数联动规则

| 参数 | 允许的模式 |
|---|---|
| `lacp-rate` | 仅 `802.3ad` |
| `xmit_hash_policy` | `802.3ad`、`balance-xor` |
| `primary` | 仅 `active-backup`，且必须是成员口之一 |
| `miimon` | 0（关闭）或 10–60000 |

非法的显式组合会被 `validate.ModeParams` 拒绝，不会被静默丢弃。

## 可测试性

- `distro.Paths.Root` 非空时，所有读写都会映射到临时目录，因此在 Windows 开发机上也能跑完整的写盘、备份、回滚测试。
- `runner.Runner` 是接口，测试用假执行器注入成功/失败/超时。
- `render/testdata/` 下的 `*.ifcfg` 与 `*.yaml` golden 文件由 `go test ./internal/render -update` 维护。
