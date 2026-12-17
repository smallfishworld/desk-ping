# protocol 规格

## ADDED Requirements

### Requirement: 消息格式与版本

网关与 agent 之间 SHALL 使用 WebSocket 传输 JSON 消息。每条消息 MUST 含 `type`（类型）与 `v`（协议版本，首版为 1）。接收方 MUST 忽略未知字段与未知消息类型，保证新旧版本可互通；不兼容变更 MUST 提升主版本号并在注册握手时协商。

#### Scenario: 新版网关向旧版 agent 发新字段

- **WHEN** 网关在通知消息中增加旧版 agent 不认识的字段
- **THEN** 旧版 agent 忽略该字段，正常弹窗

### Requirement: 注册握手

agent 连接后 SHALL 首先发送 `register` 消息，含用户名、机器名、平台、agent 版本与协议版本。网关 MUST 回复 `registered` 确认（含服务器时间与心跳间隔）；握手完成前网关不得推送通知，agent 不得发送其他消息。

#### Scenario: 注册后补推

- **WHEN** agent 完成注册握手
- **THEN** 网关随即推送该用户队列中的未过期通知

### Requirement: 心跳

连接双方 SHALL 以注册时约定的间隔互发 `ping`/`pong`。任一方连续两个周期未收到对方心跳，MUST 判定连接失效：网关移除在线注册，agent 进入重连流程。

#### Scenario: 网络静默中断

- **WHEN** 网线被拔且 TCP 未正常关闭
- **THEN** 双方在心跳超时内感知失效，agent 重连、网关转离线排队

### Requirement: 通知与确认

网关推送通知使用 `notify` 消息，含唯一消息 ID、标题、正文、可选链接、来源应用、优先级与过期时间。agent 弹窗后 SHALL 回复 `ack`（含消息 ID）；网关收到确认后删除队列条目。消息 ID 在同一收件人范围内唯一，agent 以此去重。

#### Scenario: 确认丢失导致重投

- **WHEN** agent 已弹窗但 `ack` 在断线中丢失，重连后网关重投同一 ID
- **THEN** agent 识别为已处理，仅回 `ack` 不再弹窗

### Requirement: 迁移消息

网关 SHALL 支持 `migrate` 消息，含新主机名与端口。agent 收到后 MUST 持久化新地址、断开并连接新地址重新注册。迁移消息仅可由已通过证书校验的网关连接下发。

#### Scenario: 收到迁移消息

- **WHEN** 在线 agent 收到 `migrate` 指向新地址
- **THEN** agent 更新本地配置并在新地址完成注册，后续通知经新地址到达

### Requirement: 扩展预留

协议 SHALL 预留以下演进空间，首版可不实现语义但字段位置与命名先行约定：通知的 `priority`（优先级）、`actions`（按钮数组）、`app`（来源应用）；注册的 `platform`（平台标识，为 macOS/Linux/移动端 agent 预留）；网关的 `notice` 系统消息（版本提示、维护公告）。

#### Scenario: 未来 agent 接入

- **WHEN** 未来 macOS agent 以 `platform: "macos"` 注册
- **THEN** 网关无需协议变更即可为其排队投递
