# Automatic Private Discovery Interface
## Purpose
无需手工填写本机广播 IP，即可在已授权的可信局域网中使用 Desk Ping 签名发现，保留现有网关监听和签名授权安全边界。

## ADDED Requirements

### Requirement: 自动选择有效广播网卡
配置 `routing.discoveryPort` 后，网关 SHALL 可以不填写 `advertiseHost`。启用 UDP 时，网关 SHALL 仅对可用本机 RFC1918 IPv4 网卡所在子网的直接探测签名答复。签名中网关地址 SHALL 与实际回复来源一致。

#### Scenario: 生产默认监听无需手填地址
- **WHEN** 顶层 host 与 routing.advertiseHost 均省略，且存在与客户端同网段的私网网卡
- **THEN** 客户端通过广播验签找到真实网关地址，仍在目标 WS 验证并注册

#### Scenario: 多网卡与网卡变化
- **WHEN** 网关具有多个私网接口或本机网卡变化
- **THEN** 发现只从与探测源匹配的可用接口回复；普通启动不依赖固定的广播地址

### Requirement: 保留显式覆盖与既有签名模式
网关 SHALL 保留合法本机 `advertiseHost` 高级覆盖。省略 `routing` 时 SHALL 不启用签名路由；端口 0 SHALL 不启动 UDP 发现，但仍支持地址迁移。WS 签名 SHALL 绑定连接的实际本机地址，不降低认证或授予额外网络范围。

#### Scenario: 单网卡覆盖或仅迁移
- **WHEN** 管理员明确指定本机私网地址，或将发现端口设为 0
- **THEN** 网关尊重覆盖或关闭广播，并保留签名校验和管理员地址迁移。
