# DeskPing 部署说明

## 网关部署

要求 Node.js >= 22.13.0（推荐 24 LTS），Linux / Windows 均可。网关零原生依赖（SQLite 用 Node 内置 `node:sqlite`），拷目录即可运行。

```bash
cd server
npm ci --include=dev
npm run build
npm prune --omit=dev  # 可选：构建完成后再精简运行时依赖
cp config.example.json config.json   # 修改密钥、端口、证书路径
npm start
```

未提供配置文件时，仅监听回环地址，关闭 UDP 发现，不接受应用推送。显式指定的 DESKPING_CONFIG 文件必须存在。复制示例后，为每个应用设置独立的随机密钥；使用默认或示例应用密钥会阻止启动。adminKey 仅供独立的管理脚本使用，不需要时置空。请保护 config.json 与 data 目录，只允许服务账号与授权管理员访问。

### 选择传输协议

#### 没有证书：可信局域网 HTTP/WS

1. 将新版 `config.http.example.json` 复制为网关的 `config.json`，保留 `"transport": "http"` 和 `"allowHttpLan": "trusted"`。不填 `tls`，修改端口（如需）。建议把 `host` 设置为网关实际局域网 IP；`0.0.0.0` 会监听所有 IPv4 接口，不是浏览器应填写的地址。
2. 启动网关，从同一可信局域网访问 `http://<网关局域网IP>:8443/admin`。首次密码在配置的 `dataDir/管理员初始密码.txt`。仍须登录及首次改密；启用 HTTP 并不省略鉴权。
3. Hub URL 选 `http://<网关局域网IP>:8443/api/v1/notify`。在网关 `apps` 为 Hub 配置独立随机密钥，在 Hub 填同一个密钥。应用推送、报告链接、客户端回执均可用。
4. Windows 配置器选「HTTP / WS」，填网关的局域网 IP/主机名和端口。无需指纹。分发生成的新 EXE；用户点击通知中的有效 HTTP(S) 链接才打开报告。

**从 preview.3 升级旧 HTTP 配置：**把已有 `"allowHttpLan": true` 改成 `"allowHttpLan": "trusted"`，重启网关，并用新版客户端 EXE。原来布尔 `true` 的模式只有远端文本接收；省略或 `false` 的 HTTP 默认限本机。升级不自动扩大旧配置的权限，已保存的消息不会被重写。

HTTP 无传输加密，受网络中的他人监听或篡改，收件用户名仅是路由标识。请只在你信任、直接相连的局域网使用，不开放公网、不经未受信任代理、不发送敏感凭据或免鉴权分享链接。对敏感内容或不可信网络，请选 HTTPS/WSS。

#### HTTPS/WSS

从 `config.example.json` 生成 `config.json`，配置 `tls.cert` 和 `tls.key`。没有公司 CA 时，可以自签并核验叶证书指纹；浏览器和 Hub 若使用 HTTPS，必须信任对应证书/签发 CA，不能依靠 DeskPing 客户端保存的指纹。

两种模式当前在每个监听器中二选一；HTTPS 证书缺失、无效或不匹配绝不自动降级。服务端下发通知偏好、自动迁移和 UDP 地址发现只在 HTTPS/WSS 可用；HTTP 客户端可在配置工具里设置本地声音和时长。

### 证书准备（仅 HTTPS 模式）

- **有内网 CA**：为网关主机名签发证书，`cert.pem`/`key.pem` 放入 server 目录，agent 配置可不填指纹（走系统校验）。
- **无内网 CA**：自签证书，agent 用指纹固定校验：

```bash
openssl req -x509 -newkey rsa:2048 -keyout key.pem -out cert.pem -days 3650 -nodes -subj "/CN=deskping.example.internal" -addext "subjectAltName=DNS:deskping.example.internal"
```

请把示例 DNS 名替换为实际访问主机名。网关启动时会打印叶证书的 SHA-256 指纹，把它填进分发给团队的 agent `config.json` 的 `fingerprint` 字段。

自签证书的指纹仅供 agent 固定信任，不能替代浏览器和 Hub 发送端的证书信任。请配置这些客户端信任签发 CA；下文 curl 示例使用 --cacert 指定受信任的 CA（自签时使用经核验的证书），不要关闭校验。

### Linux 常驻（systemd）

系统级服务（需 root）：把 `deploy/systemd/deskping.service` 中的路径改成实际部署路径后：

```bash
sudo cp deploy/systemd/deskping.service /etc/systemd/system/
sudo systemctl daemon-reload
sudo systemctl enable --now deskping
systemctl status deskping
journalctl -u deskping -f
```

用户级服务（`--user` 模式，无需 root，适合只有普通账号的服务器）：

```bash
mkdir -p ~/.config/systemd/user
cp deploy/systemd/deskping.service ~/.config/systemd/user/
systemctl --user daemon-reload
systemctl --user enable --now deskping
systemctl --user status deskping
journalctl --user -u deskping -f
```

注意：`--user` 服务默认随用户登录启动、退出登录后停止。让它开机自启且不依赖登录，执行一次 `loginctl enable-linger $USER`（可能需要管理员批准）。

### Windows 常驻（系统服务）

Windows 对应 systemd 的是「Windows 服务」，用 `sc.exe` 管理（`sc query/start/stop`），但 node 程序本身不是服务程序，需要一个服务包装器，两个常用选择：

**WinSW**（推荐，单文件 exe + XML 配置）：下载 [WinSW](https://github.com/winsw/winsw/releases) 改名为 `deskping-gateway.exe`，与仓库 `deploy/windows/deskping-gateway.xml` 放同一目录（改好路径），然后：

```bat
deskping-gateway.exe install
deskping-gateway.exe start
sc query DeskPingGateway
```

**NSSM**：

```bat
nssm install DeskPingGateway "C:\Program Files\nodejs\node.exe" "C:\desk-ping\server\dist\src\index.js"
nssm set DeskPingGateway AppDirectory "C:\desk-ping\server"
nssm start DeskPingGateway
```

两者都是开机自启、崩溃自动重启，与 systemd 行为一致。

### code-review-hub 对接

hub 的 gateway 渠道配置指向完整接口地址，密钥与网关 `config.json` 中对应 app 的 `key` 一致：

- URL：使用网关选定的协议，`http://<网关局域网IP>:8443/api/v1/notify` 或 `https://<网关主机名>:8443/api/v1/notify`
- 请求头：`X-Api-Key: <app key>`
- 请求体：`{items:[{receiverUid, title, body, url}]}`，可选扩展字段 `level`（info/success/warning/error，决定弹窗色条）与 `priority`（normal/high/critical）

将渠道标题、正文上限分别设为 200、2000，收件人应匹配 Windows 当前账号名。Hub v0.2.8 的 gateway 渠道只发送 receiverUid、title、body、url；缺省 level 按 info 投递。**是否有缺陷不能从“评审成功”推断**：只有发送方显式传 level=success 且优先级为 normal，才会触发成功抑制；管理页的测试通知始终用于验证显示。不要从标题猜测缺陷数。Hub v0.2.8 会在解析响应之前截断为 300 字符，大批量推送请核对网关实际记录。

**信任边界**：应用密钥校验的是发送系统，证书校验的是网关，用户名只是路由键，并非已验证的域身份。请只让受控终端接入，不要对不可信终端开放；敏感报告应使用需登录鉴权的链接或先接入独立的客户端身份校验。不要向未核实的用户发送可直接打开的报告分享链接。

验证：

```bash
curl --cacert ./ca.pem -X POST https://<网关主机名>:8443/api/v1/notify \
  -H "Content-Type: application/json" -H "X-Api-Key: <app key>" \
  -d '{"items":[{"receiverUid":"你的域用户名","title":"DeskPing 测试","body":"看到弹窗即成功","level":"warning"}]}'
```

### 服务器迁移（换 IP/端口）

1. 优先改 DNS 指向新 IP，agent 用主机名寻址，无感。
2. 换主机名/端口时，先在新地址起好网关，再对旧网关调用迁移接口，在线 agent 自动更新配置重连：

```bash
curl --cacert ./ca.pem -X POST https://<旧网关>:8443/api/v1/admin/migrate \
  -H "Content-Type: application/json" -H "X-Admin-Key: <adminKey>" \
  -d '{"host":"新主机名","port":8443}'
```

3. 离线 agent 上线后仍连旧地址：旧网关保留一段时间转发迁移，或靠广播探测兜底（同网段、WSS 且已固定指纹时可用）。未固定指纹请通过 DNS 迁移。明文开发连接不接受 agent 地址迁移。

## Web 管理界面

浏览器打开 `https://<网关主机名>:8443/admin` 登录。**首次启动**网关会随机生成管理员密码并保存到 `data/管理员初始密码.txt`，用它登录后系统强制修改密码，修改成功后 txt 自动删除。

管理界面功能：在线 agent 列表、离线队列、推送记录（可按用户名/状态查询）、**实时日志窗口**（日志按天保存在 `data/logs/`）、发送测试通知、地址迁移、审计日志，以及**自动清理设置**——日志与推送记录的保留天数可在此修改（默认日志 30 天、记录 90 天，0 表示不清理），保存后立即清理一次，之后每小时自动检查。

## Agent 分发

### 内部版：只分发 DeskPing.exe

在 Windows 的仓库目录，安装 .NET SDK 后用 PowerShell 生成内部 EXE。Fingerprint 来源是可信渠道核实的网关叶证书 SHA-256 指纹，不是签名证书。

```powershell
.\tools\build-agent.ps1 -GatewayHost deskping.example.internal -GatewayPort 8443 -Fingerprint $VerifiedGatewayFingerprint -AllowManagedNotifications
```

构建器只注入网关地址、端口、公开指纹、默认声音和时长等非秘密值；不要把 API Key、私钥或口令交给构建工具。产物默认在 dist/deskping-agent/DeskPing.exe。构建后按组织要求验签/签名，不更改现有签名要求。默认仅启用预配置连接；-AllowManagedNotifications 才同意该网关集中设置通知偏好。Windows 域身份仍不是经验证的接收方身份。

同目录 config.json 可覆盖本地声音、普通卡片时长和是否接受远程设置。需要覆盖内部版连接地址时，请在 config.json 一次给出 host、port、useTls=true 和有效的 fingerprint，不允许以明文地址或无指纹配置覆盖已打包的可信连接。既有独立地址迁移仍然可用。更换网关证书时应重新核验指纹、打包或手工更新本地连接组，不通过远程通知设置更换。

### 服务端管理通知偏好

从可信的 HTTPS 管理界面以完成初始改密的管理员登录，在「客户端通知设置」选择是否发布、普通弹窗时长（3–60 秒）和提示音，然后保存。支持的在线客户端应用后确认；离线客户端重连补收。管理页的数字只表示当前连接的应用状态。失败、高优先级卡片仍常驻；正在显示的卡片维持原设置。

上次策略保存在当前 Windows 用户的本地应用数据，按地址和指纹分开，不覆盖连接文件或发布时默认。取消发布即让已联机客户端回退本地默认；离线客户端在下次连接时更新。紧急本地取消可在同目录 config.json 填写 {"allowManagedNotifications":false} 并重启。

API：以管理员 Bearer 会话访问 HTTPS /api/v1/admin/notification-policy，GET 查当前版本与确认数；POST {"durationSec":11,"sound":false} 发布；POST null 撤销。发送方密钥和脚本 adminKey 不可用。没有固定证书指纹的客户端仍可接收通知，但不应用该策略。

### 通用版：EXE + config.json

1. 从 GitHub Actions 的 `DeskPing-agent` 构建产物下载 `DeskPing.exe`（或本地 `dotnet build agent -c Release`）。
2. 把 `DeskPing.exe` 与填好网关主机名、指纹的 `config.json` 一起打包发给团队（共享目录/hub 下载页）。
3. 团队成员解压双击一次即可，见 [team-guide.md](team-guide.md)。
