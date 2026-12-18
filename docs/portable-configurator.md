# DeskPing 离线配置工具

不需要 Go、Node、.NET 或安装程序。**保持工具和通用模板来自同一个发布包。无需把你的网关地址发送给任何人。**

1. 在 Windows 解压与你电脑位数匹配的配置工具包。保留其中的 DeskPingConfigurator.exe 和 DeskPingNative.exe。
2. 双击 DeskPingConfigurator.exe。若通用模板在旁边，会自动选好；否则点「浏览」选择同批 DeskPingNative.exe。
3. 选择连接模式，填写网关主机名或 IP（不写协议或路径）和端口。默认 HTTPS/WSS：填从网关日志或经管理员可靠渠道核实的叶证书 SHA-256 指纹。可信内网 HTTP/WS 不需要证书或指纹；确认明文警告后即可使用通知、回执和点击报告链接。HTTP 的提示音/时长只在本地配置，不接收远程设置或迁移。
4. 点「生成预配置 EXE」。默认另存为 DeskPingNative-configured.exe。原模板不受影响；输出路径不能已存在。**发给同事只要生成的 EXE**，不要附带模板或配置工具。

如果配置工具和网关运行在**同一台 Windows 电脑**，可点击「读取本机地址」，选中一个本机主机名或网卡 IP，再点「填入主机」。列表优先显示内网 IPv4，并标注网卡名称，方便区分 Wi‑Fi、以太网、VPN 和虚拟网卡。读取与列表选择不会覆盖已有地址；明确填入后也不会改端口、模式或证书指纹。工具不检查其他电脑是否可达，选用前须确认客户端能访问该地址。如果网关在别的电脑（含 Linux），请继续手工填写网关的实际地址。

预配置文件不会写入帐号密码、API 密钥或私钥。不可信网络或敏感信息请选择 HTTPS；客户端固定经核实的自签证书指纹不依赖公司 CA。HTTPS 失败不会降级。不要用兼容模式执行其他应用、移除签名或配置旧版。组织要求签名时，应使用受信任的未签名模板先完成配置，再给输出签名。旧的源码构建脚本仍可独立使用，但这里不需要它。

## 命令行（可选）

在 Windows PowerShell 中运行以下命令，把参数替换成你的值：

```powershell
$p = Start-Process .\DeskPingConfigurator.exe -ArgumentList '--input "DeskPingNative.exe" --output "DeskPingNative-configured.exe" --host gateway.example.internal --port 8443 --fingerprint <verified-64-hex-fingerprint> --duration 8 --manage' -PassThru -Wait
$p.ExitCode
```

未加 --manage 时不会启用服务端通知偏好管理，未加 --sound 时使用静音。内部配置只对通知相关功能有效，不同部署的本地连接覆盖仍须提供完整的安全连接组。模板 SHA 不匹配请重新下载同批未配置版，不要试图修改或回收已签名或已配置文件。

若用可信内网 HTTP/WS，把命令行 HTTPS 指纹参数换成 `--transport http --allow-plaintext`，同时去掉 `--manage`。网关用新版 HTTP 示例，或将旧配置中的 `allowHttpLan` 改为 `"trusted"`。旧网关与旧客户端均需换到支持完整内网 HTTP 的新版。见 [网关部署](deploy.md)。
