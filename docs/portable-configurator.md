# DeskPing 离线配置工具

配置器和原生客户端不需要 Go、Node、.NET 或安装程序。网关地址只保存在你电脑上的输出 EXE，不需要发给任何人。

1. 解压对应 Windows 架构的配置工具包，确保 `DeskPingConfigurator.exe` 和 `DeskPingNative.exe` 来自同一个包。
2. 双击配置器。如果通用模板放在旁边，工具会自动选中；也可点「浏览」选择同批模板。
3. 输入网关主机名/IP（不带协议、路径）和端口，选择显示时长和提示音。不用选择协议或填写证书。只有在配置器和网关运行于同一台电脑时，才使用「读取本机地址」：选中地址并点击「填入主机」，工具不会自行覆盖原值，也不会检查其他电脑能否访问。
4. 点击生成并确认未加密连接提示。默认输出 `DeskPingNative-configured.exe`，不会覆盖原模板或既有文件。**给团队只发新生成的 EXE。**

编入 EXE 的只有地址、端口和本地通知偏好。不要把密码或发送密钥交给工具。配置器只接受同批未修改、未签名的通用模板；如组织要求签名，应在生成后签名。旧版 EXE 不会自动迁移，请重新生成并分发。参见[可信内网部署说明](deploy.md)。

## 命令行（可选）

```powershell
$p = Start-Process .\DeskPingConfigurator.exe -ArgumentList '--input "DeskPingNative.exe" --output "DeskPingNative-configured.exe" --host gateway.example.internal --port 8443 --duration 8 --allow-plaintext' -PassThru -Wait
$p.ExitCode
```

需要声音时加 `--sound`。`--allow-plaintext` 表示已确认这是可信内网中的未加密连接；工具不会在后台替你启用网关的局域网访问。
