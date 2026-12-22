# Agent 验证

先初始化协议子模块，再执行 `go test ./...`。本地构建 Agent、Rescue 和 Host；发布资产额外验证签名、公钥元数据和校验和。[CI 工作流](../../.github/workflows/build.yml)在 Linux 上运行全量单元测试与安装脚本检查，并并发交叉编译各支持平台。用覆盖目标的真实系统运行权限、service 和 eBPF 场景；交叉编译只证明编译。

本机特权 fixture 和运行命令见[测试目录](../../tests/privileged-audit/README.md)。[历史记录](../history/README.md)保留阶段断言和验证出处。
