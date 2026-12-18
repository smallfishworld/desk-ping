# DeskPing（局域网桌面通知网关）

按 Windows 用户名把消息推送到开发人员个人电脑弹窗的局域网通知工具：网关（Linux/Windows 均可架设）排队分发，Windows 托盘 agent 零配置接收。

为 [code-review-hub](https://github.com/smallfishworld/code-review-hub) 的内网部署而生——评审完成后，按上库人的域账号把结果直接弹到他的电脑桌面，点击打开报告。协议与网关不绑定具体发送方，任何内网系统都可通过同一契约接入。

## 架构

```
发送方（如 code-review-hub） ──HTTPS──▶ 网关 server（Linux/Windows, Node.js + TypeScript）
                                          │  SQLite 离线队列
                                          ▼ WSS
                              agent（Windows 托盘程序, C# 单文件 exe）
                                          │  自动读域用户名注册，HKCU 自启
                                          ▼
                                      自绘卡片弹窗，点击打开链接
```

- **中心化**：通知源头是服务器，网关与发送方同机部署，零额外运维；不做 P2P 去中心化（跨网段发现、防火墙弹窗、身份冒充、离线丢失均与内网约束冲突）。
- **零配置客户端**：内部版单 EXE 内置网关地址与证书指纹，双击即跑；通用版可继续使用同目录配置。支持显式启用受限通知设置同步。
- **可靠投递**：离线排队、上线补推、送达确认、超期丢弃。
- **信任边界**：HTTPS/WSS + 指纹校验网关，共享密钥校验发送方。Windows 用户名仅用于路由，不等于已验证的域身份。
- **地址迁移**：主机名寻址 + 网关下发迁移指令 + 连不上时局域网广播探测兜底，服务器换 IP/端口不失联。

## 文档

需求、设计、任务与进度按 OpenSpec 格式组织：

- 需求与提案：[openspec/changes/initial-lan-notification/proposal.md](openspec/changes/initial-lan-notification/proposal.md)
- 设计：[openspec/changes/initial-lan-notification/design.md](openspec/changes/initial-lan-notification/design.md)
- 任务：[openspec/changes/initial-lan-notification/tasks.md](openspec/changes/initial-lan-notification/tasks.md)
- 能力规格：[gateway](openspec/changes/initial-lan-notification/specs/gateway/spec.md) · [agent](openspec/changes/initial-lan-notification/specs/agent/spec.md) · [protocol](openspec/changes/initial-lan-notification/specs/protocol/spec.md)
- 进度：[PROGRESS.md](PROGRESS.md)

## 仓库结构

```
server/    Node.js + TypeScript 网关（HTTP 接入 + WebSocket 分发 + SQLite 队列）
agent/     C# .NET Framework 4.8 托盘程序（单文件 exe，Win10/11 自带运行时）
docs/      部署说明与给团队的一页使用指南
openspec/  需求 / 设计 / 任务 / 规格
```

## 状态

网关与 Windows agent 已实现。请先阅读[部署说明与信任边界](docs/deploy.md)和[发布验收清单](docs/release-checklist.md)，再用测试账号联调。

## License

MIT
