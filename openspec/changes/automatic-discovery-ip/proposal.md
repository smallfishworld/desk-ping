# Proposal

## Why
预览版的签名广播要求管理员复制一个本机私网地址。实际部署不应为了自动发现再手工配置广播 IP。

## What Changes
- 路由仍由 `routing` 显式启用。只写 `routing.discoveryPort` 即可，省略 `advertiseHost` 由网关自动发现合适的私网网卡。
- 保留可选的高级网卡覆盖；UDP 端口为 0 仍只启用签名迁移。默认监听、授权和签名规则全部维持。

## Capabilities
### New Capabilities
- `automatic-private-discovery-interface`: 自动选择签名 UDP 广播的私网网卡和网关地址。

### Modified Capabilities
无。此变更只把 `restore-signed-lan-routing` 的网卡手填改为可选。

## Impact
网关 routing 配置、签名实现、状态和部署文档。不改客户端协议、二进制源代码、管理认证或网关启动默认绑定。
