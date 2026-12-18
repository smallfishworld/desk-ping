## Why

内网部署者希望在自己的 Windows 上填写网关参数并生成单文件客户端，不把内网地址交给开发者，也不安装 Go 或下载源码。现有 PowerShell 工具是构建脚本，不能满足免工具链的现场配置。

## What Changes

- 增加现场离线使用的原生 Windows 配置工具，支持 x86/x64。双击选择模板、填写网关与偏好并生成新 EXE。
- 客户端读取固定配置区，未配置仍支持同目录配置。保留源码编译时注入方式。
- 工具仅接受同批校验过的未签名 DeskPing 通用模板，拒绝其他文件、已配置及已签名模板。按组织流程先配置后签名。

## Capabilities

### New Capabilities

无新运行服务。

### Modified Capabilities

- agent：可由离线工具写入经校验的网关公开参数。
