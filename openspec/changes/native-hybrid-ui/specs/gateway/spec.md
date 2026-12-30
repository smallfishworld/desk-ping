## ADDED Requirements

### Requirement: 混合通知策略兼容
网关 SHALL 保持现有 systemNotify、Revision、Force 协议和信任约束。管理界面应将 systemNotify=true 说明为新版客户端静默同步 Windows 通知中心，false 为仅自绘；注明旧版本为原系统气泡选项。不得扩大旧有通知政策权限。
#### Scenario: 新旧客户端共存
- **WHEN** 管理员下发策略
- **THEN** 新客户端默认自绘、根据字段设置镜像，旧客户端按旧实现，版本差异在界面明确说明，其他偏好和签名不变。
