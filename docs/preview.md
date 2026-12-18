# DeskPing 实机预览

请选择与操作系统匹配的文件，完整解压到可写目录。只在可信局域网使用，HTTP 和 WS 不加密。

| 下载包 | 用途 |
| --- | --- |
| Windows-x64 / Windows-x86 | 完整包，含 Gateway 服务端、Client 客户端和配置工具，Windows 网关内置 Node.js |
| Client-Windows-x64 / Client-Windows-x86 | 仅含 Windows 客户端和配置工具，适合已有网关的电脑 |
| gateway-linux-x64 | Linux 网关，需 Node.js 22.13 或更新版本，支持 node:sqlite |
| SHA256SUMS.txt | 以上五个文件的 SHA-256 校验值 |

## 本版更新亮点

- **Web 管理后台重构**：全新侧边栏控制台，划分总览监控、投递记录、应用与 API 接入、路由与发现、系统设置、运行与审计日志。
- **双端口隔离**：API / WS 默认监听 `8443` 端口，Web 管理后台默认独立监听 `8444` 端口（可在 `config.json` 配置 `port` / `adminPort` 或使用环境变量 `DESKPING_PORT` / `DESKPING_ADMIN_PORT`）。
- **API 接入说明与虚拟测试用户**：后台新增 API 接口文档与多语言调用示例，并默认提供可配置的虚拟测试用户 `test_user`，向其推送的通知会直接显示在网页「虚拟测试收件箱」中用于验证 API 可达性。
- **Windows 10 系统通知 & 现代客户端界面**：客户端默认接入 Windows 10 操作中心通知（可在设置中切换），嵌入应用与网页图标，并全面优化通知中心、设置及配置工具界面。

## 第一次使用

1. Windows 完整包双击 `Gateway/start.cmd` 并保持窗口运行。Linux 进入解压目录执行 `./start.sh`。只需启动一台网关。
2. 在网关本机访问 `http://127.0.0.1:8444/admin`（管理后台端口默认为 `8444`，API/WS 端口默认为 `8443`），使用数据目录中的 `管理员初始密码.txt` 登录并改密。默认可不创建配置文件。
3. 打开 `Client/DeskPingConfigurator.exe`，选择同目录的 `DeskPingNative.exe`，填写网关主机名或实际私网 IPv4 和 API 端口 `8443`。同机测试可填 `127.0.0.1`。普通直连无需信任码。点击测试连接，再生成 EXE。
4. 只向同事分发生成的 `DeskPingNative-configured.exe`。运行后可在管理后台「应用与 API 接入」创建密钥、查看接口示例，并使用 `test_user` 虚拟收件箱验证 API 连通性。
5. 左键托盘图标可查看最近 100 条通知及报告，右键可调整网关地址、Windows 10 系统通知开关和提示音偏好。已应用签名迁移的地址由管理员管理。

本预览版用于实机验收。请从同一批次取用客户端和配置工具，不要分发运行后的网关数据目录。
