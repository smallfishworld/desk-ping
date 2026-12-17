## Why

Windows 用户目前必须保留 EXE 旁的配置文件，即使所有人都访问同一网关。通知声和展示时间变动也需要逐台修改，给内部试运行增加了部署与维护成本。

## What Changes

- 增加 PowerShell 打包工具，把经过验证的默认网关地址、TLS SHA-256 指纹和默认通知偏好编译进单个 DeskPing.exe。通用构建仍支持 config.json。
- 新增网关管理页与 API 发布通知偏好：普通弹窗时长 3–60 秒和提示音。支持对在线客户端应用、重连补发、确认及撤销。远程管理是显式启用的可选能力。
- 不下发代码、不修改启动项或连接信任配置，不改变代码签名要求；不修改 Hub 接口或既有地址迁移。

## Capabilities

### New Capabilities

无独立运行组件。

### Modified Capabilities

- agent：内嵌网关默认值和受限偏好同步。
- gateway：管理员发布和查看通知偏好应用状态。
- protocol：兼容的 v1 能力声明、偏好版本和确认。

## Impact

Windows 打包需要 .NET SDK 和 Windows PowerShell/PowerShell；不增加客户端运行时依赖。网关在现有 SQLite settings 内存储一份通知偏好，不改变数据表结构。
