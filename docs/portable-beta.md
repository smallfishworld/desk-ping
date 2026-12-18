# DeskPing v0.1.0-beta.1 验收候选

以下产物是私有测试包，不是已发布的 Beta。构建端使用 Python 3.12、SDK/Node；最终客户端无需这些构建工具。验证哈希后解压到有写权限的目录；建议先在回环地址用虚构通知验证。

| 候选包 | 运行方式 | 兼容性边界 |
| --- | --- | --- |
| Windows 网关 x86 / x64 | 双击 start.cmd；自带固定版官方 Node.js 22.24.0 及运行依赖，无需全局 Node/npm | 宿主 CI 的 x86 为 WoW64，老版 Win10 和原生 32 位不能算已通过 |
| Linux x64 网关 | 执行 ./start.sh，使用系统 Node.js 22.13+；不带 Node 或 npm | 需含 node:sqlite 的受维护 Node，运行包使用内置 JS 依赖，不再 npm install |
| Windows Agent x86 / x64 | 当前候选 ZIP 带通用 DeskPing.exe；另可用 tools/build-agent.ps1 -Architecture x86（或 x64）编译内部预配置单 EXE | 必须具备系统 .NET Framework 4.8；Win10 1507/1511、1607 LTSB、1809 LTSC 的原始镜像不满足条件，不承诺免运行时 |

网关默认回环监听并禁用应用推送。参照 deploy.md 选择可信内网的 config.http.example.json（不需证书）或 config.example.json（需有效 TLS），复制为 config.json 并填独立应用密钥；包不附证书、初始密码或测试密钥。不要把有真实配置的目录作为分发包。

每个包旁有 SHA-256 文件；内部 manifest.json 记录来源提交、组件、架构、运行时和每项载荷摘要。Windows 网关 ZIP 包含 Node 的许可，网关均包含 ws 许可。包名的 candidate 标识不代表已签名或可以跳过组织签名审查。

## 仍需验收

- Win10 x86、x64 各版本的干净机器，最少 1507、1511、1607 LTSB、1809 LTSC、21H2 LTSC、22H2及中间版本；核验系统 Build、本机位数、补丁和预装组件。Win11/WoW64/服务器 CI 不替代。
- 老版需要另行实现无附加运行时的原生客户端、保留 TLS/WSS 固定指纹及通知特性。微软的 [Windows .NET Framework 装机矩阵](https://learn.microsoft.com/en-us/dotnet/framework/install/on-windows-and-server) 说明 1507/1511 无法使用 .NET Framework 4.8。不能将弃用的 .NET 版本或关闭安全校验作为捷径。
- [Node 22 平台矩阵](https://github.com/nodejs/node/blob/v22.x/BUILDING.md#platform-list) 公开提供 x86 构建，但上游基础设施只在 WoW64 测试 x86。包里的架构和直接导入核验不代替目标 Windows 启动测试。
- 全条件通过前，不创建 v0.1.0-beta.1 tag / release。
