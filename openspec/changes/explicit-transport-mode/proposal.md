## Why

内网用户无法取得公司 CA，希望先用 HTTP/WS 验证链路，同时保留 HTTPS/WSS 的正式部署能力。HTTP 必须由部署者明确选用，不能在证书缺失或失败时自动降级。

## What Changes

- 单文件配置器提供 HTTPS/WSS（固定证书指纹）与显式 HTTP/WS（仅用于内网合成测试）。
- 网关配置可明确选择协议。缺少 TLS 证书时 HTTPS 启动报错；HTTP 默认回环，跨设备须单独允许。明文连接的密码、发送端密钥和管理请求只在网关本机使用。
- 文档说明公司 CA 不是唯一办法：内网自签叶证书经安全核验后可固定指纹。

## Capabilities

### New Capabilities

无新服务。

### Modified Capabilities

- agent：显式选择协议并约束明文路径。
- gateway：显式监听模式、安全的明文内网联调。
