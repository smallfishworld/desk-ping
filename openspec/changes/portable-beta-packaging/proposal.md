## Why

首个私有 Beta 需要离线、可追溯的便携分发。当前 CI 只有 Windows Agent 和源码测试，网关还需要目标机安装 Node/npm。Windows 10 全版本承诺与当前 Agent 的 .NET Framework 4.8 要求冲突，必须将验证产物与正式发布分开。

## What Changes

- 增加独立验收打包流程：Windows x86/x64 网关携带验证过的官方 Node 22；Linux x64 网关使用系统 Node，不随包携带运行时。
- 编译并核验 Windows x86/x64 Agent 安装前体验，明确当前只面向已具备 .NET Framework 4.8 的系统，较早的干净系统仍是发布阻塞。
- 私有暂存包提供 SHA-256 及源码提交号。未通过全部矩阵（包括 Win10 1507–22H2 的 x86/x64、LTSB/LTSC、无额外运行时），不得打记号或发布为满足要求的 v0.1.0-beta.1。

## Capabilities

### New Capabilities

- release：可复用的私有便携包构建、完整性校验和发布门槛。

### Modified Capabilities

无协议或客户端行为变更。

## Impact

影响发布 CI、安装文档和打包脚本。不改变网关及消息语义、证书信任、操作系统或用户现有部署。
