# DeskPing 离线配置工具

不需要 Go、Node、.NET 或安装程序。**保持工具和通用模板来自同一个发布包。无需把你的网关地址发送给任何人。**

1. 在 Windows 解压与你电脑位数匹配的配置工具包。保留其中的 DeskPingConfigurator.exe 和 DeskPingNative.exe。
2. 双击 DeskPingConfigurator.exe。若通用模板在旁边，会自动选好；否则点「浏览」选择同批 DeskPingNative.exe。
3. 填内网网关主机名或 IP（不写 https:// 或路径）、HTTPS 端口，以及从网关日志或管理员可靠渠道核实的叶证书 SHA-256 指纹。默认 8443。按需选择提示音、普通卡片时长和是否接受网关管理该偏好。
4. 点「生成预配置 EXE」。默认另存为 DeskPingNative-configured.exe。原模板不受影响；输出路径不能已存在。**发给同事只要生成的 EXE**，不要附带模板或配置工具。

预配置文件始终用 TLS，不写入帐号密码、API 密钥或私钥。不要用兼容模式执行其他应用、移除签名或配置旧版。组织要求签名时，应使用受信任的未签名模板先完成配置，再给输出签名。旧的源码构建脚本仍可独立使用，但这里不需要它。

## 命令行（可选）

在 Windows PowerShell 中运行以下命令，把参数替换成你的值：

```powershell
$p = Start-Process .\DeskPingConfigurator.exe -ArgumentList '--input "DeskPingNative.exe" --output "DeskPingNative-configured.exe" --host gateway.example.internal --port 8443 --fingerprint <verified-64-hex-fingerprint> --duration 8 --manage' -PassThru -Wait
$p.ExitCode
```

未加 --manage 时不会启用服务端通知偏好管理，未加 --sound 时使用静音。内部配置只对通知相关功能有效，不同部署的本地连接覆盖仍须提供完整的安全连接组。模板 SHA 不匹配请重新下载同批未配置版，不要试图修改或回收已签名或已配置文件。
