# 故障排查

## 1. 改完配置 SSH 断了怎么办

**CentOS 7**：`systemctl restart network` 会重建全部网卡，SSH 必然瞬时中断。如果新配置有误，可能再也连不上。

自救顺序：

1. 通过 IPMI / 云控制台 VNC 登录。
2. 查看最近的快照：

   ```bash
   bond-tool backup list
   ```

3. 恢复：

   ```bash
   sudo bond-tool backup restore <快照ID> --yes
   ```

4. 如果工具也起不来，快照目录里保留了原始文件，可手工复制：

   ```bash
   ls /var/lib/bond-tool/backups/<快照ID>/files/
   cat /var/lib/bond-tool/backups/<快照ID>/manifest.json
   cp /var/lib/bond-tool/backups/<快照ID>/files/000-ifcfg-bond0 /etc/sysconfig/network-scripts/ifcfg-bond0
   systemctl restart network
   ```

**预防**：在 `tmux` / `screen` 中执行；或先用 `--no-apply` 只写配置，确认无误后再手工重启网络。

**Ubuntu**：`netplan apply` 通常不会断开已有 SSH，但配置写错同样会导致断网，处理方式相同。

## 2. netplan 报 "Permissions for file are too open"

`/etc/netplan/*.yaml` 权限必须是 0600：

```bash
sudo chmod 600 /etc/netplan/60-bond-*.yaml
sudo netplan apply
```

bond-tool 写入时会自动设为 0600；若你手工编辑过文件，需要重新收紧权限。

## 3. netplan 配置被其它文件覆盖

netplan 按文件名字典序合并，**后加载的文件优先**。bond-tool 使用 `60-bond-<名称>.yaml`，可覆盖 `50-cloud-init.yaml` 等同名网口的声明。

排查：

```bash
grep -rn "enp1s0" /etc/netplan/
netplan get
```

若存在更高序号（如 `90-xxx.yaml`）的文件声明了同一网口，需要删除或调整。

## 3.1 netplan apply 没报错，但某个网口没配上（Ubuntu 24.04+）

较新的 netplan 会跳过无法解析的配置文件并继续生成其余配置，不再整体失败。表现是命令返回 0，但个别网口（甚至 bond）完全没有生效。

排查：

```bash
sudo bond-tool doctor          # 查看「netplan 文件可解析性」
# 或逐个文件校验
for f in /etc/netplan/*.yaml; do echo "== $f"; python3 -c "import sys,yaml;yaml.safe_load(open(sys.argv[1]))" "$f"; done
```

常见原因：混入了 tab 缩进、列表少了 `-`、层级缩进错位、文件权限过宽。修复或移走损坏文件后重新 `netplan apply`。

## 4. 重启后配置被 cloud-init 还原

现象：配置当时生效，重启后成员口回到 DHCP 或 bond 消失。

原因：cloud-init 在每次启动时重新生成 `/etc/netplan/50-cloud-init.yaml`。

处理：

```bash
cat > /etc/cloud/cloud.cfg.d/99-disable-network-config.cfg <<'EOF'
network: {config: disabled}
EOF
```

`bond-tool doctor` 会检查该风险并给出提示。

## 5. Bond 建好了但接口不存在

按顺序排查：

```bash
lsmod | grep bonding                  # 模块是否加载
modprobe bonding                      # 手工加载
ip link show                          # 接口是否存在
cat /proc/net/bonding/bond0           # 运行时状态
journalctl -u systemd-networkd -n 50  # Ubuntu
journalctl -u network -n 50           # CentOS 7
```

常见原因：

- 成员口已被其它 Bond/网桥占用（`/sys/class/net/<网口>/master` 非空）。
- 成员口名称在重启后发生变化（CentOS 7 的 `biosdevname`、Ubuntu 的可预测网卡名）。
- 交换机未配置对应的聚合组（`802.3ad` 必须配置 LACP 端口组）。

## 6. Bond 状态是 down 或成员口链路异常

```bash
bond-tool status
cat /proc/net/bonding/bond0
ethtool enp1s0
```

- `MII Status: down`：网线未插、对端端口未启用或光模块异常。
- `Link Failure Count` 持续增长：链路抖动，检查网线与交换机端口。
- `802.3ad` 下 `Aggregator ID` 不一致：交换机 LACP 配置不匹配（速率、key、端口组）。

## 6.1 删除 Bond 后设备仍然存在（CentOS 7）

现象：`bond-tool delete bond0` 报「配置已删除，但 Bond 接口仍然存在」并自动回滚；或者手工删掉 `ifcfg-bond0`、`systemctl restart network` 之后，`/proc/net/bonding/bond0` 还在，`bond-tool status` 依然列出 bond0。

原因：Bond 设备由 bonding 驱动在内核中创建，**删配置文件和重启 network 服务都不会删除设备**。CentOS 7 的 network 服务只按 ifcfg 文件处理接口，文件没了它就不管这个设备，但设备本身仍在。

手工清理：

```bash
ip link set bond0 down
ip link del bond0
cat /sys/class/net/bonding_masters     # 应不再列出 bond0
ip link show bond0                      # 应提示设备不存在
```

如果 `ip link del` 报 `Device or resource busy`：

1. 先确认没有成员口仍被占用：`cat /proc/net/bonding/bond0`，对每个成员口执行 `ip link set <成员口> nomaster`；
2. 或直接删除成员口上的从属关系：`echo <成员口> > /sys/class/net/bond0/bonding/slaves`（写入空值表示清空）；
3. 仍失败时可以先 `ip link set bond0 down`，再 `ip link del bond0`。

如果删除后 bond0 **立刻重新出现**，说明加载 bonding 模块时带了 `max_bonds`：

```bash
grep -rn max_bonds /etc/modprobe.d/ /etc/modules-load.d/ 2>/dev/null
```

把对应行（如 `options bonding max_bonds=1`）注释掉后，重新执行 `ip link del bond0`。`bond-tool doctor` 的「bonding 模块参数」一项会检查该风险。

bond-tool 的删除流程会在 `systemctl restart network` 之前自动执行 `ip link set <名称> down` 与 `ip link del <名称>`；设备本来就不存在时（`Cannot find device`）视为正常，不会因此回滚。

## 7. 提示 "另一个 bond-tool 实例正在修改网络配置"

`/var/lib/bond-tool/lock` 被占用。确认没有其它实例在运行后再重试：

```bash
ps aux | grep bond-tool
```

锁由进程持有，进程退出即释放，不会残留死锁。

## 8. 提示 "未找到历史快照，成员口将写入中性配置"

说明这些成员口从来没有被 bond-tool 备份过（例如手工创建的 Bond）。删除时成员口会被写成不含 `MASTER`/`SLAVE` 的中性配置，即不配置地址。删除后需要手工为成员口配置地址：

```bash
vi /etc/sysconfig/network-scripts/ifcfg-enp1s0
systemctl restart network
```

或在 Ubuntu 上编辑 netplan 后 `netplan apply`。

## 9. 生效失败但文件已经写入了

正常情况下会自动回滚并提示「已自动回滚到变更前的配置」。如果看到「回滚失败」并给出快照 ID：

```bash
sudo bond-tool backup restore <快照ID> --yes --no-apply
# 手工检查文件无误后
sudo netplan apply            # Ubuntu
sudo systemctl restart network # CentOS 7
```

## 10. 日志在哪里

```bash
tail -n 100 /var/log/bond-tool.log
```

日志权限 0640，记录操作类型、目标文件、命令退出码与耗时、截断后的错误输出；不记录 IP/DNS 明文。
TUI 模式下可指定其它路径：

```bash
sudo bond-tool --log-file /tmp/bond-tool.log --debug
```
