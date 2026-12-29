# DeskPing v1.0.2 正式版发行说明

请选择与操作系统匹配的文件，完整解压到可写目录。只在可信局域网使用，HTTP 和 WS 不加密。

| 下载包 | 用途 |
| --- | --- |
| Windows-x64 / Windows-x86 | 完整包，含 Gateway 服务端、Client 客户端和配置工具，Windows 网关内置 Node.js |
| Client-Windows-x64 / Client-Windows-x86 | 仅含 Windows 客户端和配置工具，适合已有网关的电脑 |
| gateway-linux-x64 | Linux 网关（兼容 `systemctl --user`），需 Node.js 22.13 或更新版本，支持 `node:sqlite` |
| SHA256SUMS.txt | 以上五个文件的 SHA-256 校验值 |

## v1.0.2 更新与修复

- Web 管理后台在线客户端、离线队列、投递记录、运行日志及审计记录滚动区域按实际窗口高度与宽度动态扩展，大屏充分利用空间，小屏保留页面滚动与完整操作区。
- 增加 Chromium 浏览器布局回归测试，覆盖 1080p、4K、紧凑桌面、移动端及同宽不同高度的动态调整。
- 本次仅变更管理台布局，无需升级已部署客户端。网关更新前停服并备份配置及完整数据目录，替换程序后启动并刷新浏览器。

## v1.0.1 更新与修复

- **修复 Windows 客户端偶发闪退（内存安全根因）**：重构 Win32 `call()` / `win()` 指针传递与过程缓存，强制所有传入 Win32 API 的 Go 结构体指针逃逸至不可移动堆并保活，消除扩栈导致的悬空指针访问异常；同时补齐可选 DLL 导出校验、重入保护与 `%LOCALAPPDATA%\DeskPing\crash.log` 崩溃日志记录。
- **1:1 对齐「暗夜极光」视觉稿渲染**：修复 GDI 离屏画布默认白底导致的文字块问题，重建设置窗口三卡片结构与深曜石圆角输入框，为配置工具下拉框启用原生暗色主题（`DarkMode_CFD`），优化通知中心列表与详情顶栏层次。
- **Linux 用户服务与路径修复**：修复 Linux 配置路径 `~/` 未展开的问题，启动日志新增 `database=`，新增 `./install-service.sh --user` / `./uninstall-service.sh --user` 一键部署脚本与独立数据目录 `~/.config/deskping/data/`。

## Linux 用户服务

压缩包名保留版本号，解压目录不含版本。Linux 默认使用 `~/.config/deskping/data/`，升级前请核对并备份用户数据目录及旧包内的 `./~/.config/deskping/data` 和 `./data`（不会自动迁移数据；已有配置写了 `./data` 时请根据实际数据位置调整）。Windows 默认保留 `Gateway/data` 布局，更新前请备份。解压到固定可写目录后在包内执行 `./install-service.sh --user` 即可自动检测 Node.js 与工作目录并注册用户服务，详细步骤见包内 `deploy.md`。

## 核心特性

- **暗夜极光统一视觉体系**：客户端 5 个原生界面（左右主从分栏通知中心、设置、自绘弹窗卡片、托盘右键菜单、离线配置工具）与 Web 管理台全面采用黑曜灰 + 靛蓝微光渐变设计，纯原生 Win32 GDI 双缓冲零闪烁。
- **双端口隔离（默认 `3303` / `3304`）**：API / WS 默认监听 `3303`，Web 管理后台独立监听 `3304`（可通过 `config.json` 或 `DESKPING_PORT` / `DESKPING_ADMIN_PORT` 调整）。
- **服务端托管客户端默认策略**：可在 Web 管理后台统一配置并实时下发客户端默认浮窗时长（默认 `60s`）、本地记录保留天数（默认 `365` 天）、系统通知开关与提示音，支持保留本地自定义或强制覆盖。
- **签名静默自动升级与重启**：支持在 Web 后台上传通用模板 `DeskPingNative.exe`，经 Ed25519 签名与 SHA-256 双重校验后静默移植配置槽、替换并重启。
- **离线配置工具自动探测**：新增「探测网关」按钮，一键自动发现局域网 DeskPing 网关 IP 与主机名，默认生成 `DeskPing.exe`。
- **API 接入文档与虚拟测试收件箱**：内置 `test_user` 虚拟测试用户与多语言调用示例，快速验证上游系统（如 CodeReview Hub）API 连通性。

## 快速上手

1. Windows 完整包双击 `Gateway/start.cmd`；Linux 解压后执行 `./install-service.sh --user` 或 `./start.sh`（推荐使用 `systemctl --user` 并启用 `loginctl enable-linger $USER` 常驻）。
2. 在网关本机访问 `http://127.0.0.1:3304/admin`，使用数据目录中 `管理员初始密码.txt` 登录并修改密码。
3. 打开 `Client/DeskPingConfigurator.exe`，点击「探测网关」自动发现局域网网关 IP 与主机名（或手工输入与粘贴 `DP1` 信任码），点击「测试连接」并生成 `DeskPing.exe`。
4. 仅向同事分发生成的 `DeskPing.exe`；后续版本升级直接将新版本的 `DeskPingNative.exe` 上传至 Web 后台即可静默推送升级。
