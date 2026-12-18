## ADDED Requirements

### Requirement: 显式使用 HTTP 或 HTTPS

离线配置器 SHALL 默认 HTTPS/WSS 并验证固定指纹。选用 HTTP/WS MUST 有额外确认、无指纹和受管设置，并限制到私网或回环目标。HTTPS 信任失败 MUST NOT 降级。明文测试 MUST NOT 允许远程迁移、发现、偏好或打开报告。

#### Scenario: 确认后进行纯内网明文测试

- **WHEN** 试用者显式选择明文并确认，仅用合成通知
- **THEN** 客户端使用 WS，显示明文测试标记，不自动打开链接或应用管理设置
