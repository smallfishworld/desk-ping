# DeskPing 实机预览

请选择与操作系统匹配的文件，完整解压到可写目录。只在可信局域网使用，HTTP 和 WS 不加密。

| 下载包 | 用途 |
| --- | --- |
| Windows-x64 / Windows-x86 | 完整包，含 Gateway 服务端、Client 客户端和配置工具，Windows 网关内置 Node.js |
| Client-Windows-x64 / Client-Windows-x86 | 仅含 Windows 客户端和配置工具，适合已有网关的电脑 |
| gateway-linux-x64 | Linux 网关，需 Node.js 22.13 或更新版本，支持 node:sqlite |
| SHA256SUMS.txt | 以上五个文件的 SHA-256 校验值 |

## 第一次使用

1. Windows 完整包双击 `Gateway/start.cmd` 并保持窗口运行。Linux 进入解压目录执行 `./start.sh`。只需启动一台网关。
2. 在网关本机访问 `http://127.0.0.1:8443/admin`，使用数据目录中的 `管理员初始密码.txt` 登录并改密。默认可不创建配置文件。
3. 打开 `Client/DeskPingConfigurator.exe`，选择同目录的 `DeskPingNative.exe`，填写网关主机名或实际私网 IPv4 和端口 8443。同机测试可填 127.0.0.1。普通直连无需信任码。点击测试连接，再生成 EXE。
4. 只向同事分发生成的 `DeskPingNative-configured.exe`。运行后到管理台查看在线用户名，发送一条测试通知。接入 Code Review Hub 时在「应用接入」创建并复制密钥。
5. 左键托盘图标可查看最近 100 条通知及报告，右键可调整网关和通知偏好。已应用签名迁移的地址由管理员管理。

本预览版用于实机验收。请从同一批次取用客户端和配置工具，不要分发运行后的网关数据目录。
