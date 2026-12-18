## ADDED Requirements

### Requirement: 可验证的网关便携载荷

发布工具 SHALL 打包锁定的网关依赖。Windows x86/x64 便携候选 MUST 使用同架构已验证文件完整性的 Node，不要求安装 Node 或复制 DLL；Linux x64 MUST 使用系统已安装 Node，不附带 Node/npm。包 MUST NOT 包含真实密钥或测试密钥。

#### Scenario: 在无全局 Node 的 Windows 候选环境运行

- **WHEN** 验收人员解压匹配本机架构的包并执行启动器
- **THEN** 启动器运行包内 Node 和网关，能创建本地 SQLite 队列

#### Scenario: Linux 使用预装 Node

- **WHEN** 验收人员通过已安装且兼容的 Node 启动解压后的 Linux x64 包
- **THEN** 网关不需要联网或重新安装依赖

### Requirement: 私有 Beta 的兼容性发布门槛

候选产物 MUST 标记平台、架构、提交 SHA 和摘要；Win10 x86/x64 1507–22H2（包括 LTSB/LTSC）免额外运行时验收不齐时，MUST NOT 宣称全矩阵通过或触发 v0.1.0-beta.1 发布。

#### Scenario: 旧版 Windows 验收缺失

- **WHEN** 网关或客户端仅在 Win11、实验 Runner 或 WoW64 上验收
- **THEN** 可生成私有候选包，但缺失的干净 Win10 与原生 x86 仍列为独立的发布阻塞
