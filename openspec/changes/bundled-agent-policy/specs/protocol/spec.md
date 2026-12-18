## ADDED Requirements

### Requirement: 通知偏好兼容扩展

现有 v1 注册 MAY 携带布尔能力声明。网关 SHALL 只向 WSS 上声明能力的 agent 发送 notificationPolicy，包含正整数版本和限定的声音、时长值，或 null 表示撤销；agent 成功应用后 SHALL 回复 notificationPolicyAck 及版本。旧协议能力与既有通知和地址迁移 MUST 保持。

#### Scenario: 确认版本核对

- **WHEN** 网关收到支持能力的客户端对当前版本的 ACK
- **THEN** 该连接计作已应用，旧版本 ACK 不改变当前版本状态
