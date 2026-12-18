# DeskPing 便携验收候选

候选包用于验收，不代表 Beta 已发布或通过所有旧 Windows 测试。核对 SHA-256 后再解压到有写权限的目录。

| 包 | 启动和依赖 |
| --- | --- |
| Windows 网关 x86 / x64 | 双击 `start.cmd`；内含固定版本 Node.js 22.24.0，不需要全局安装 Node/npm。 |
| Linux 网关 x64 | 执行 `./start.sh`；需系统已有 Node.js 22.13+（含 `node:sqlite`），无需在目标机 npm install。 |
| Windows 原生客户端与离线配置器 x86 / x64 | 用同批工具、模板生成一个客户端 EXE；不需要安装 .NET Framework、Node 或 VC++ 运行时。详见[配置工具说明](portable-configurator.md)。 |

网关只走 HTTP/WS，默认监听所有 IPv4 网卡，管理台可由直连可信私网访问。按[部署说明](deploy.md)复制唯一的 `config.example.json`，配置独立的发送方密钥；没有密钥时不能接入应用推送。防火墙须把端口限制在可信网段；仅本机使用时设置 `"host": "127.0.0.1"`。不包含证书、初始密码或测试密钥；不要把包含实际配置或数据的目录作为分发包。

网关包旁有 `.sha256` 文件，内部 `manifest.json` 记录来源提交、组件、架构、运行时和文件摘要。包名中的 candidate 不代表已签名，也不能代替组织的签名审查。

## 发布前仍需核对

- Windows 10 1507–22H2（含 LTSB/LTSC）干净镜像的 x86、x64 原生验收；CI 或 Windows 11 的 WoW64 测试不能替代。
- 确认普通账户启动、双击分发的单 EXE、HTTP 管理和带鉴权的应用发送、WS 弹窗、确认回执、手动打开报告及重连。
