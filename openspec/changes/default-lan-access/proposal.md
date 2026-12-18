# Proposal
## Why
生产部署应直接让受控局域网电脑连接网关，不需要录入本机地址或保留多套旧 HTTP 配置。

## What Changes
- 网关默认监听 IPv4 全网卡，仅处理来自实际私网或本机、且发往实际私网或本机的直接连接。可锁定回环或本机单个私网地址。
- **BREAKING**：移除网关与 Windows 客户端的 `allowHttpLan` 旧配置；网关不接受旧 TLS、传输选择、顶层发现字段。旧配置直接报错并提供示例，不回退或转换。
- 保留现有授权与签名发现、地址迁移；不新增模式和证书。绑定范围不是应用授权，也不改防火墙。

## Capabilities
### New Capabilities
- `private-lan-listener`：直接内网默认监听、连接边界和配置字段收敛。

### Modified Capabilities
无。此变更取代以往变更中需要显式 LAN 开关及网关默认回环的规定；原签名要求与权限仍有效。

## Impact
网关启动、HTTP/WS 入口、便携包示例、Windows 客户端本地配置和上线文档。
