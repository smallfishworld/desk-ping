# DeskPing 离线配置工具

配置器和原生客户端不需要 Go、Node、.NET 或安装程序。生成时将网关地址写入输出 EXE。运行后可在托盘保存个人设置，覆盖初始值。

1. 解压对应 Windows 架构的配置工具包，确保 `DeskPingConfigurator.exe` 和 `DeskPingNative.exe` 来自同一个包。
2. 双击配置器。如果通用模板放在旁边，工具会自动选中；也可点「浏览」选择同批模板。
3. 输入网关主机名或可信内网 IPv4 地址（不带协议、路径）和端口，选择显示时长和提示音。不用选择协议或填写证书。只有在配置器和网关运行于同一台电脑时，才使用「读取本机地址」：选中地址并点击「填入主机」，工具不会自行覆盖原值，也不会检查其他电脑能否访问。
4. 如需签名发现或迁移，粘贴运维通过网关本机控制台或已验证渠道提供的「公开信任码」。主机名必须能解析到可信内网 IPv4 或 IPv4 回环地址；不支持 IPv6 或链路本地地址。不需要这两项能力就将信任码留空；启用广播时可留空主机名/IP，跨子网部署建议保留手动引导地址。
5. 可选「测试连接」会访问指定网关验证 WS 协议，有信任码时校验网关签名。测试不注册用户。离线生成无需测试。
6. 点击生成并确认未加密连接提示。默认输出 `DeskPingNative-configured.exe`，不会覆盖原模板或既有文件。**给团队只发新生成的 EXE。**

编入 EXE 的是地址、端口、本地通知偏好及可选公开信任码。不要把签名私钥、密码或发送密钥交给工具。签名不加密 HTTP/WS。配置器只接受同批未修改、未签名的通用模板；如组织要求签名，应在生成后签名。旧版 EXE 不会自动接受新的路由签名身份；只有需要受信发现或迁移的客户端须用同批模板重新生成并分发。参见[可信内网部署说明](deploy.md)。

## 命令行（可选）

```powershell
$p = Start-Process .\DeskPingConfigurator.exe -ArgumentList '--input "DeskPingNative.exe" --output "DeskPingNative-configured.exe" --host gateway.example.internal --port 8443 --duration 8 --allow-plaintext' -PassThru -Wait
$p.ExitCode
```

需要声音时加 `--sound`；如需登记，追加 `--trust-code` 和真实的公开信任码。信任码末段的 UDP 端口为 0 时只启用签名身份和迁移，必须手填引导地址。`--allow-plaintext` 表示已确认这是可信内网中的未加密连接；工具不会在后台替你启用网关的局域网访问。
