# Changelog

## 1.2.100

相比 `1.2.98`（主控 `2.4.8-fix2` 配套的版本）：

- **后量子控制面**：Agent、Host 和 Rescue 支持使用 TLS 1.3、X25519MLKEM768 和 ML-DSA-65 连接主控。同源模式复用面板 HTTPS，登记时可核对后台授权绑定页的完整 SHA-256 指纹。原地迁移保留 UUID，Linux Host 可协调迁移和重试，Rescue 已安装状态与重新批准分别显示。
- **发布验签**：同一组二进制提供 Ed25519 `*.release.json` 和 ML-DSA-65 `*.release.pq.json` 清单。后量子安装需使用独立分发的发行公钥和支持 ML-DSA-65 的 OpenSSL 3.5 或更新版本。官方安装器固定发行公钥，并优先选择兼容的签名正式版。Windows 使用 Git for Windows 提供的 OpenSSL。
- **Linux 插件作业**：安装器可准备 Bubblewrap 和所需的 AppArmor 配置。插件作业提供离线沙箱、经批准的联网沙箱和显式授权的宿主执行，报告节点与任务就绪诊断，支持 IPv4／IPv6 隔离和事件流续接。检查节点实际就绪的能力和权限后再授权插件。
- **安装与运维**：改进 SELinux 新装路径及受信服务诊断。QGA 审计（Dev）增加执行状态查询事件。Windows 安装器支持带面板 SHA-256 指纹的登记。

先升级主控至 `2.4.10`。在兼容窗口内，从可现场恢复的节点开始，独立核验 Agent CA 和发行签名公钥。以原服务账号重新登记并绑定原 UUID，迁移 Linux Host 信任后重新审批特权与 Rescue。安装及升级验签使用的 ML-DSA-65 发行公钥 ID 为 `komari-release-pq-c6fd79e85473999a`，指纹为 `c6fd79e85473999a535859ff95e1f4325a0e00d03a210cc2b25efdef4a12ca31`。

[同源登记与迁移](https://github.com/r11234567/komari-agent/pull/164) · [分级沙箱](https://github.com/r11234567/komari-agent/pull/170) · [作业流续接](https://github.com/r11234567/komari-agent/pull/172)

[完整变更：1.2.98 → 1.2.100](https://github.com/r11234567/komari-agent/compare/1.2.98...1.2.100)

For each stable release, add a `## <version>` section with the important changes,
compatibility notes, and any actions required before upgrading.
