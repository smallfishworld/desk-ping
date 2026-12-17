# gateway 规格

## ADDED Requirements

### Requirement: 推送接入与鉴权

网关 SHALL 提供 HTTPS 批量推送接口 `POST /api/v1/notify`，请求体兼容 code-review-hub gateway 契约：`{items:[{receiverUid,title,body,url}]}`。网关 MUST 校验发送方共享密钥，校验失败返回 401 且不入队。响应 SHALL 包含 `rejected` 数组，逐项报告被拒绝的条目及原因（如字段缺失、超长）；全部接受时 `rejected` 为空数组。

#### Scenario: 合法批量推送

- **WHEN** 发送方携带正确密钥 POST 两条通知
- **THEN** 网关返回 200，`rejected` 为空，两条通知进入对应收件人的队列

#### Scenario: 密钥错误

- **WHEN** 请求密钥缺失或错误
- **THEN** 网关返回 401，通知不入队，并记录审计日志

### Requirement: 按用户名排队与投递

网关 SHALL 以 `receiverUid`（Windows 用户名，不区分大小写）为寻址键维护每用户队列。收件人 agent 在线时 MUST 立即经 WebSocket 推送；离线时 MUST 持久化排队，agent 上线注册后按入队顺序补推。同一用户名多个 agent 在线时，通知 SHALL 投递到全部在线 agent，任一确认即视为送达。

#### Scenario: 收件人离线后上线

- **WHEN** 通知入队时收件人无在线 agent，随后该用户 agent 上线注册
- **THEN** 网关按顺序补推全部未过期通知

#### Scenario: 同一用户两台电脑在线

- **WHEN** 同一用户名在两台电脑运行 agent 且通知到达
- **THEN** 两台均收到弹窗，任一确认后网关将该通知标记送达，不再补推

### Requirement: 送达确认与超期丢弃

网关 SHALL 在收到 agent 的送达确认后删除对应队列条目；未确认条目在 agent 重连后 MUST 重新投递。队列条目 SHALL 带过期时间（默认 7 天），超期未送达 MUST 丢弃并记录日志。单用户队列 SHALL 有上限，超限时拒绝新条目并在 `rejected` 中说明。

#### Scenario: 投递后未确认即断线

- **WHEN** agent 收到通知后未确认即断开连接，随后重连
- **THEN** 网关重新投递该通知（agent 侧按消息 ID 去重，避免重复弹窗）

### Requirement: 注册管理与审计

网关 SHALL 接受 agent 的 WebSocket 注册（用户名、机器名、平台、agent 版本），维护在线注册表，并将注册事件（用户名/机器名/IP/时间）写入审计日志。心跳超时未达的连接 MUST 被判定离线并移除。

#### Scenario: agent 异常退出

- **WHEN** agent 进程被杀且未正常断开
- **THEN** 网关在心跳超时后将其移出在线表，后续通知转入离线队列

### Requirement: 迁移指令下发

网关 SHALL 支持管理员触发地址迁移：向全部在线 agent 下发迁移消息（新主机名/端口），agent 持久化新地址并重连。迁移期间新入队通知 MUST 保留在队列中，迁移完成后由新网关继续投递（队列数据随部署迁移）。

#### Scenario: 服务器换端口

- **WHEN** 管理员在旧网关触发迁移并指定新地址
- **THEN** 在线 agent 收到迁移消息、更新本地配置并连接到新地址，用户无感知

### Requirement: 多发送方扩展

网关数据模型 SHALL 以应用（app）区分发送方，每个应用独立密钥与标识，通知携带来源应用字段。首版可仅配置单个应用，但接口与存储 MUST NOT 假设只有一个发送方。

#### Scenario: 第二个系统接入

- **WHEN** 另一个内网系统以其应用密钥推送通知
- **THEN** 网关按相同契约入队投递，agent 弹窗可区分来源应用

### Requirement: 跨平台架设

网关 SHALL 可架设在 Linux 与 Windows 服务器上，功能与接口一致。Windows 上 MUST 支持以系统服务方式常驻运行（开机自启、崩溃自动重启），数据目录与证书路径可配置，不依赖 POSIX 特性。

#### Scenario: 架设在 Windows 服务器

- **WHEN** 管理员在 Windows Server 上安装网关并注册为系统服务
- **THEN** 网关随开机自启，推送接口与 agent 连接行为与 Linux 部署一致
