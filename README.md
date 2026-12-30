# DeskPing（局域网桌面通知网关）

评审完成后，[Code Review Hub](https://github.com/smallfishworld/code-review-hub) 可按 Windows 用户名将通知发给指定同事。Windows 托盘客户端显示通知，点击报告链接可在默认浏览器打开。其他内网系统也可通过同一发送接口接入。

```text
发送方 ── HTTP ──▶ 网关（Linux/Windows，Node.js + SQLite）
                          │ 离线排队、上线补发
                          ▼ WS
                    Windows 原生托盘客户端 ──▶ 卡片弹窗与送达确认
```

- **只用于可信局域网。** 接入和管理只使用 HTTP，客户端只使用 WS；流量不加密。网关默认监听所有 IPv4 网卡，HTTP/WS 只接受回环或 RFC1918 私网的直接连接；不需要局域网开关。仍应使用防火墙把端口限制在可信办公网，不要开放公网。
- **保留应用密钥与管理员登录。** Windows 用户名仅用于路由，不代表已验证身份。不要推送秘密或任何人拿到链接就能查看的报告。
- **只分发一个客户端 EXE。** 用[离线配置工具](docs/portable-configurator.md)写入主机名或 IP、端口、显示时长与声音。无需安装运行库或配置证书。报告链接本身可用 HTTP 或 HTTPS，DeskPing 不改写。
- **可选的受信发现与迁移。** 可用公开信任码登记客户端，启用同子网广播和分批改址；手填模式照常。声音和显示时长仍只在客户端设置。

## 快速上手

1. 启动网关，打开 `http://网关内网IP:3304/admin`，使用数据目录中的初始密码登录并改密。默认无须创建配置文件。
2. 在「应用接入」创建应用，复制一次性展示的密钥，填入 Hub 的 DeskPing 发送配置。通知策略、队列和保留天数在管理台修改。
3. 配置器可选测试连接，生成单个 EXE。客户端左键托盘打开通知中心，右键修改地址、端口、时长与声音。已展示通知按 Windows 用户加密保存，自绘浮窗默认提醒，可选静默同步未读到 Windows 通知中心。系统通知设置、清理、容量或系统版本可能限制镜像，不影响本机记录。

## 文档

- [部署和 Hub 接入](docs/deploy.md)
- [离线配置工具](docs/portable-configurator.md) · [团队使用指南](docs/team-guide.md)
- [验收候选包](docs/portable-beta.md) · [发布前测试清单](docs/release-checklist.md)
- [当前内网接入规范](openspec/changes/default-lan-access/) · [受信路由规范](openspec/changes/restore-signed-lan-routing/) · [项目进度](PROGRESS.md)

## 仓库结构

`server/` 是 Node.js + TypeScript 网关；`agent-native/` 是 Windows x86/x64 原生客户端和配置工具；`deploy/` 是部署启动文件。

旧 .NET 客户端不再构建或分发。历史实现可查阅 [v0.1.0-preview.2](https://github.com/smallfishworld/desk-ping/tree/v0.1.0-preview.2/agent)。

MIT
