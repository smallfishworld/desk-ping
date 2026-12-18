## ADDED Requirements

### Requirement: 明文内网客户端可独立部署

Windows 配置器 SHALL 明确提供 HTTP/WS 与 HTTPS/WSS。HTTP 只在操作者明确选择并确认后生成，允许私网地址或解析到私网的主机名，无需 TLS 证书或指纹；HTTPS 保持证书校验且失败不降级。

#### Scenario: 无证书的真实内网通知
- **WHEN** 管理员生成 HTTP 客户端 EXE 并连接显式启用完整业务的可信私网网关
- **THEN** 客户端能注册、收通知并确认；有效 HTTP(S) 报告链接仅由用户交互打开

#### Scenario: 明文边界
- **WHEN** HTTP/WS 客户端收到非 HTTP(S) URL、含账户密码 URL、管理或迁移帧
- **THEN** 不打开不被允许的链接，也不改变客户端配置、信任或所连接的网关。时长和提示音仍可本地设置
