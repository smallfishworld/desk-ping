## Why

DeskPing 的 .NET Framework 4.8 版不能在干净的早期 Win10 首启。完整 Win10 1507–22H2 原生 x86/x64、LTSB/LTSC 无单独运行时仍是用户的发版条件。

## What Changes

- 新增不依赖额外运行时的 Windows 原生客户端候选，保留现有客户端供回归和比较，不交付两个客户端同时运行。
- 采用相同连接协议、定向通知、TLS 固定指纹、送达确认及受限通知设置。增加可审核的 x86/x64 构建和真机矩阵。
- 原生候选不能自动变成发布版本；待干净 Win10 全矩阵和功能验收通过再决定替换。

## Capabilities

### New Capabilities

无独立服务或远程控制能力。

### Modified Capabilities

- agent：新增无额外安装运行时的替代实现，用于 Win10 x86/x64 验收。

## Impact

暂不改变现有网关、Hub、协议接口及发布版本。构建需要 Go 开发工具，用户运行只需 EXE 与系统自带 Windows DLL。内网 TLS 信任要求不变。
