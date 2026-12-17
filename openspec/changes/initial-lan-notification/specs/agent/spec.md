# agent 规格

## ADDED Requirements

### Requirement: 零配置零管理员运行

agent SHALL 为单文件 exe，双击即运行，不要求管理员权限、不写系统目录、不开监听端口。agent MUST 自动读取当前 Windows 用户名作为注册身份，用户无需输入任何账号信息。网关地址 SHALL 来自同目录预置配置文件；配置缺失时 MAY 弹窗让用户填写一次并持久化。

#### Scenario: 团队成员首次运行

- **WHEN** 用户解压分发包并双击 agent
- **THEN** agent 以其域用户名完成注册，托盘出现图标，全程无输入、无管理员提示

### Requirement: 开机自启

agent 首次运行 SHALL 将自身写入当前用户 HKCU Run 自启项，后续登录自动启动。托盘菜单 MUST 提供退出与取消自启选项，取消后不再自动启动。

#### Scenario: 重启电脑后自动上线

- **WHEN** 用户重启并登录 Windows
- **THEN** agent 自动启动并注册上线，离线期间排队的通知随即补推弹窗

### Requirement: 原生 toast 弹窗

agent 收到通知 SHALL 弹出 Windows 原生 toast，显示标题与正文；通知带链接时，点击 toast MUST 以默认浏览器打开链接。agent MUST 按消息 ID 去重，同一通知重投不重复弹窗。弹窗 SHALL 遵守系统勿扰模式（首版不穿透）。

#### Scenario: 点击评审通知

- **WHEN** 用户点击「代码评审完成」toast
- **THEN** 默认浏览器打开对应报告链接

### Requirement: 断线重连

agent 与网关连接断开后 SHALL 自动重连，采用指数退避（上限 60 秒），网络恢复或电脑从睡眠唤醒后 MUST 尽快重连并重新注册。重连成功后 SHALL 接收离线补推。

#### Scenario: 笔记本合盖再打开

- **WHEN** 电脑睡眠期间连接断开，用户唤醒电脑
- **THEN** agent 在数秒内重连注册，睡眠期间的通知补推弹窗

### Requirement: 地址韧性

agent 配置 SHALL 以主机名寻址。收到网关迁移消息时 MUST 持久化新地址并重连。连续连接失败达到阈值时，agent SHALL 在局域网广播探测网关；探测响应 MUST 通过证书指纹验证后才可采纳为新地址并持久化。

#### Scenario: 服务器换 IP

- **WHEN** 网关服务器 IP 变更且 DNS 已更新
- **THEN** agent 下次重连经主机名解析到新 IP，用户无感知

#### Scenario: 广播探测遇到冒充者

- **WHEN** 局域网内第三方伪造探测响应指向其服务器
- **THEN** agent 因证书指纹不匹配拒绝该地址，继续按原配置重试

### Requirement: 证书指纹固定

agent 连接网关 SHALL 校验 TLS 证书指纹与配置中的固定值一致，不一致 MUST 拒绝连接并在托盘状态中提示异常，不得静默降级为明文。

#### Scenario: 中间人伪装网关

- **WHEN** 连接被劫持到持有其他证书的服务器
- **THEN** agent 拒绝连接，不接收任何通知，托盘图标显示异常状态
