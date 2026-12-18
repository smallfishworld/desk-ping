## ADDED Requirements

### Requirement: 网关明文监听限制

网关 SHALL 支持明确指定 HTTP 或 HTTPS。HTTPS 缺失证书 MUST 失败，不得降级。HTTP 跨设备监听 MUST 显式允许；未经加密的远端请求 MUST NOT 访问管理员或发送 API。

#### Scenario: HTTP 私网联调

- **WHEN** 部署者显式启用 HTTP 私网模式
- **THEN** 远端客户端可接收合成纯文本通知（不携带报告链接），管理和发送测试动作仅可在网关本机执行
