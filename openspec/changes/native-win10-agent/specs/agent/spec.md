## ADDED Requirements

### Requirement: 无额外运行时的 Windows 分发候选

原生客户端 MUST 提供 Windows x86 和 x64 EXE，运行时无需独立 .NET、Node、VC++ 运行时或额外 DLL。构建和兼容验证 MUST 分离，只有完成干净 Win10 1507–22H2（含适用 LTSB/LTSC）的真实验收才可作为全范围发行。

#### Scenario: 在干净 Win10 原生架构启动

- **WHEN** 在对应架构的目标版本双击下载校验后的候选 EXE
- **THEN** 不依赖可选运行时，建立托盘并按可信配置连接网关

### Requirement: 原生客户端的安全投递

原生客户端 SHALL 保留 DeskPing v1 的通知、显示后 ACK、重连补推以及受限偏好。对于报告链接 MUST 限制为 HTTP(S)，证书固定时 MUST 核对配置的叶证书指纹、TLS 和有效期，不接受连接重定向或降级。只有合格的已固定 TLS 会话支持既有受管偏好协议。

#### Scenario: 重连后收到同一通知

- **WHEN** 已成功展示的通知在重新连接后再次到达
- **THEN** 客户端确认该消息且不重复展示；尚未成功展示则不能确认

#### Scenario: 网关升级且返回无效证书

- **WHEN** 证书指纹或期限不满足原有信任要求
- **THEN** 客户端拒绝建立连接，保留原配置，不确认任何通知
