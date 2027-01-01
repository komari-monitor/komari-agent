# komari-agent

简体中文 | [English](readme.en.md)

## 配置方式

agent 参数可以通过命令行参数、环境变量或 JSON 配置文件传入。

最小启动示例：

```bash
./komari-agent --endpoint "https://example.com" --token "your-token"
```

使用环境变量：

```bash
export AGENT_ENDPOINT="https://example.com"
export AGENT_TOKEN="your-token"
./komari-agent
```

使用 JSON 配置文件：

```bash
./komari-agent --config ./config.json
```

`config.json` 示例：

```json
{
  "endpoint": "https://example.com",
  "token": "your-token",
  "interval": 3,
  "disable_auto_update": false,
  "disable_web_ssh": false,
  "ignore_unsafe_cert": false
}
```

配置优先级从低到高为：默认值、命令行参数、环境变量、JSON 配置文件。

常用配置项：

表中支持版本表示该参数本身首次在发布 tag 中出现；环境变量和 JSON 配置文件方式从 `1.1.33` 起支持，早于最早 tag 的参数记为 `0.0.9`。

| JSON 字段 | 环境变量 | 命令行参数 | 说明 | 支持版本 |
| --- | --- | --- | --- | --- |
| `endpoint` | `AGENT_ENDPOINT` | `--endpoint`, `-e` | 面板地址 | `0.0.9` |
| `token` | `AGENT_TOKEN` | `--token`, `-t` | agent token | `0.0.9` |
| `interval` | `AGENT_INTERVAL` | `--interval`, `-i` | 数据采集间隔，单位秒 | `0.0.9` |
| `disable_auto_update` | `AGENT_DISABLE_AUTO_UPDATE` | `--disable-auto-update` | 禁用自动更新 | `0.0.9` |
| `disable_web_ssh` | `AGENT_DISABLE_WEB_SSH` | `--disable-web-ssh` | 禁用远程控制 | `0.0.9` |
| `ignore_unsafe_cert` | `AGENT_IGNORE_UNSAFE_CERT` | `--ignore-unsafe-cert`, `-u` | 忽略不安全证书 | `0.0.9` |
| `include_nics` | `AGENT_INCLUDE_NICS` | `--include-nics` | 仅统计指定网卡，逗号分隔 | `0.0.22` |
| `exclude_nics` | `AGENT_EXCLUDE_NICS` | `--exclude-nics` | 排除指定网卡，逗号分隔 | `0.0.22` |
| `include_mountpoints` | `AGENT_INCLUDE_MOUNTPOINTS` | `--include-mountpoint` | 仅统计指定挂载点，分号分隔 | `0.1.0` |
| `zfs_pools` | `AGENT_ZFS_POOLS` | `--zfs-pools` | 使用 `zpool list` 统计指定 ZFS 存储池的 SIZE/ALLOC 容量（逗号或分号分隔，`*` 表示全部存储池） | 未发布 |
| `cgroup_cpu` | `AGENT_CGROUP_CPU` | `--cgroup-cpu` | Linux 容器按挂载的 cgroup v2/v1 根目录统计整个容器的 CPU 用量，按配额和可用核心数折算百分比。默认关闭。首次采样或无法读取时沿用系统统计，不改变负载指标 | 待定 |
| `cgroup_memory` | `AGENT_CGROUP_MEMORY` | `--cgroup-memory` | 从 Linux 容器挂载的 cgroup v2/v1 根目录读取内存限额和用量（含缓存）。默认关闭。没有有限配额或读取失败时，两项都回退到系统统计 | 未发布 |
| `disk_total` | `AGENT_DISK_TOTAL` | `--disk-total` | 固定上报的磁盘总量（如 `1G`、`512M`，K/M/G/T 为 1024 进制），并通过扫描文件占用计算已用量。用于 btrfs 配额、部分 LXC/容器存储等 `statfs` 返回整个存储池的环境；未设置时行为不变 | 待定 |
| `month_rotate` | `AGENT_MONTH_ROTATE` | `--month-rotate` | 流量统计每月重置日期，`0` 为禁用 | `0.1.0` |
| `rolling_days` | `AGENT_ROLLING_DAYS` | `--rolling-days` | 最近 N × 24 小时的流量，范围 1–31，默认 0（禁用）。与 month_rotate 互斥。面板流量模式选 Agent。请确保工作目录可写，以便保存 net_static.json。首次启用仅统计已有数据，历史流量按默认 10 分钟的保存间隔逐批移出窗口。 | - |
| `auto_discovery_key` | `AGENT_AUTO_DISCOVERY_KEY` | `--auto-discovery` | 自动发现密钥 | `1.0.40` |
| `custom_dns` | `AGENT_CUSTOM_DNS` | `--custom-dns` | 自定义 DNS 服务器 | `1.0.80` |
| `enable_gpu` | `AGENT_ENABLE_GPU` | `--gpu` | 启用详细 GPU 监控 | `1.0.80` |
| `disable_compression` | `AGENT_DISABLE_COMPRESSION` | `--disable-compression` | 禁用 v2 传输压缩 | `1.2.10` |
| `prefer_ip_version` | `AGENT_PREFER_IP_VERSION` | `--prefer-ip-version` | 优先使用 IP 版本，可选 `4` 或 `6` | 未发布 |

完整参数可运行：

```bash
./komari-agent --help
```

## 手动升级

仅替换二进制文件，不会修改或覆盖现有服务配置与启动参数（升级完成后请重启 `komari-agent` 服务）：

```bash
# 升级到最新稳定版（Snapshot 版本默认跟踪最新 Snapshot）
./komari-agent update

# 指定精确版本、版本线或预览通道
./komari-agent update --version 1.6.20
./komari-agent update --version 1.6.*
./komari-agent update --version snapshot
./komari-agent update --version latest
```

详见 `cmd/flags/flag.go` 及 `cmd/root.go`
