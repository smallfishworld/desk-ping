# 任务：DeskPing 首版（initial-lan-notification）

## 1. 网关 server（Node.js + TypeScript）

- [x] 1.1 项目脚手架：TypeScript 工程、配置加载（端口/密钥/证书/数据目录）、日志；跨平台（Linux/Windows）路径与进程处理
- [x] 1.2 SQLite 存储层：每用户队列、注册审计日志、应用（app）表
- [x] 1.3 推送接入接口：`POST /api/v1/notify`，共享密钥鉴权、字段校验、`rejected` 逐项报告
- [x] 1.4 WebSocket 分发：注册握手、心跳、在线注册表、推送与 `ack` 处理
- [x] 1.5 离线补推与超期清理：上线按序补推、过期丢弃、单用户队列上限
- [x] 1.6 HTTPS/WSS：内网 CA 证书与自签证书两种模式，证书指纹输出供 agent 配置
- [x] 1.7 迁移指令：管理接口触发 `migrate` 下发
- [x] 1.8 广播探测响应：UDP 监听探测请求并回复网关地址（供 agent 兜底）
- [x] 1.9 单元测试：队列、鉴权、补推、去重、超期；与 hub 契约的对接测试
- [x] 1.10 Web 管理界面：`/admin` 页面（在线 agent/队列/审计、测试通知、迁移下发）
- [x] 1.11 管理员密码：首次启动随机生成存 txt、强制改密后自动删除、scrypt 哈希存储
- [x] 1.12 日志系统：按天落盘 data/logs/、管理界面 SSE 实时窗口、保留天数可设置自动清理
- [x] 1.13 推送记录：message_history 入库（状态 queued/delivered/expired）、管理界面可查、保留天数可设置自动清理
- [x] 1.14 服务化部署：systemd 系统级与 --user 模式单元文件、Windows WinSW/NSSM 服务配置
- [x] 1.15 成功无缺陷通知默认抑制（只记历史不弹窗，管理界面可开关）

## 2. Agent（C# .NET Framework 4.8）

- [x] 2.1 项目脚手架：WinForms 托盘程序、单实例、配置读写（同目录 config.json）
- [x] 2.2 身份与自启：读取 Windows 用户名、HKCU Run 自启、托盘菜单（状态/退出/取消自启）
- [x] 2.3 连接层：WSS 连接、证书指纹固定、注册握手、心跳、指数退避重连、睡眠唤醒重连
- [x] 2.4 弹窗：自绘圆角卡片（状态色条/进度条/滑入动画）、8 秒自动消失+悬停暂停、失败常驻、堆叠排队、不抢焦点、点击打开链接、消息 ID 去重、托盘「最近通知」列表
- [x] 2.5 地址韧性：迁移消息处理与持久化、连续失败后 UDP 广播探测兜底（指纹验证后采纳）
- [x] 2.6 异常状态呈现：连接失败/证书异常时托盘图标与提示
- [ ] 2.7 打包：单文件 exe、分发包（exe + 预置配置模板）、SmartScreen 说明

## 3. 联调与部署

- [x] 3.1 本地联调：网关自动化测试 18 项（单元/集成/E2E/压力）+ agent 逻辑测试；Windows 实机清单见 docs/release-checklist.md
- [ ] 3.2 与 code-review-hub 对接：gateway 渠道指向 DeskPing，真实评审通知验证
- [x] 3.3 部署文档：网关部署（Linux systemd/Docker、Windows 系统服务）、证书准备、hub 配置步骤
- [x] 3.4 团队使用指南：一页说明（下载、双击、SmartScreen 处理、常见问题）
- [ ] 3.5 内网试运行：小范围开发人员试用，收集弹窗/重连/误报问题并修复

## 4. 扩展预留（首版只留接口，不实现）

- [x] 4.1 协议字段预留确认：`priority` / `actions` / `app` / `platform` / `notice` 在代码中占位
- [x] 4.2 多应用数据模型确认：app 表与密钥校验按多应用实现，首版单应用配置
- [ ] 4.3 记录后续候选：macOS/Linux agent、AD 用户名校验、agent 自动更新、在线列表页面、多网关联邦
