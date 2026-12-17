# 提案：DeskPing 局域网桌面通知（initial-lan-notification）

## Why（为什么）

code-review-hub 在企业内网部署时，评审结果需要通知到上库人本人。现有渠道在内网各有硬伤：

- 邮件：不实时，依赖邮件客户端常开；
- 聊天机器人 webhook：通知到群或 IM 账号，不是电脑桌面，且内网未必有可用 IM；
- Windows 自带 `msg.exe`：需逐台改注册表（`AllowRemoteRPC`）并持有目标机管理员凭据，部署者无组策略权限，工作组/域环境均难以落地；弹窗无链接、无送达记录；
- 开源推送工具（ntfy/Gotify）：服务器成熟，但 Windows 客户端需每人手工配置服务器地址与订阅主题/账号，无法自动识别电脑用户名，配置成本落在每个开发人员头上，填错即收不到或收到别人的。

内网是域环境，SVN 账号即域账号即 Windows 用户名，通知对象天然可用用户名寻址。缺的是一个**按用户名寻址、客户端零配置、免管理员**的局域网桌面通知通道。

## What Changes（做什么）

新建 DeskPing，由两个部件组成：

- **网关 server**（Node.js + TypeScript，支持架设在 Linux 与 Windows 服务器）：接收发送方的批量推送请求（`POST /api/v1/notify`，请求体兼容 code-review-hub gateway 契约），按收件人用户名排队，通过 WebSocket 分发给在线 agent；离线消息持久化排队，上线补推，送达确认后删除。
- **托盘 agent**（Windows，C# .NET Framework 4.8 单文件 exe）：双击即跑，无需管理员权限；自动读取当前 Windows 用户名向网关注册，写 HKCU 自启；收到通知弹出精美自绘卡片（状态色条、进度条、悬停暂停），点击打开链接；断线自动重连。

配套机制：

- 传输走 HTTPS/WSS，证书指纹固定防冒充；发送方以共享密钥鉴权。
- 地址韧性：主机名寻址、网关下发迁移指令、连接失败时局域网广播探测兜底，服务器换 IP/端口不失联。
- 分发零配置：分发包预置网关配置，团队成员解压双击一次即完成接入。

## Capabilities（能力）

### 新增能力

- `gateway`：网关的推送接入、鉴权、排队、投递、离线补推与迁移指令下发。
- `agent`：Windows agent 的零配置注册、自启、弹窗、重连与地址兜底。
- `protocol`：网关与 agent 之间的消息协议（注册/心跳/通知/确认/迁移），含版本演进规则。

### 修改能力

无（新项目）。

## Impact（影响）

- code-review-hub 侧配置其 gateway 渠道指向 DeskPing 的完整接口地址（`https://<网关主机名>:<端口>/api/v1/notify`），`receiverUid` 即域用户名；若 hub 侧路径写死，需 hub 配合改为可配置完整 URL。
- 新增一个可与 hub 同机部署（Linux 或 Windows 服务器）的 Node 服务和一个 SQLite 数据文件；每台开发机新增一个托盘进程。
- 不引入新的外部服务依赖，不要求组策略、管理员权限或防火墙入站放行。

## Out of Scope（不做）

- 去中心化/P2P 分发（理由见 design.md 决策 1）。
- 手机端、macOS/Linux agent（协议预留，首版不实现）。
- 双向聊天、已读回执上报给发送方、通知中心历史查询 UI（首版不做，协议预留字段）。
- 与 AD/LDAP 集成校验用户名真实性（首版靠内网信任 + 注册日志，预留校验扩展点）。
