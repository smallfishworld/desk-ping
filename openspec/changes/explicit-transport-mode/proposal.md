## Why

使用 DeskPing 的公司内网不能部署 CA，HTTP/WS 需要实际承担管理、应用推送和报告跳转，而非仅收合成文本。远程明文必须由管理员明确启用，旧部署不能因升级被自动扩大权限。

## What Changes

- 新 HTTP 示例用一个 `allowHttpLan: "trusted"` 设置启用直接可信私网的管理员页面、认证、应用推送和客户端通知含报告链接，无证书或指纹。
- 旧 `allowHttpLan: true` 继续只开放远端文本接收；省略或 false 默认回环。HTTPS 不降级、保持指纹和自签方案，受管偏好、地址迁移和广播发现仍仅 HTTPS。
- Windows 配置器和客户端明确区分两者、提示风险。浏览器报告只由用户点击打开，HTTP/HTTPS 地址都按原来规则验证。

## Capabilities

### New Capabilities

无。

### Modified Capabilities

- agent：可实际使用的 HTTP/WS 通知和手动报告跳转。
- gateway：可独立启用的可信私网 HTTP 管理与应用推送。
