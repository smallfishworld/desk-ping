# DeskPing 部署说明

## 网关部署

要求 Node.js >= 22.5（推荐 24 LTS），Linux / Windows 均可。网关零原生依赖（SQLite 用 Node 内置 `node:sqlite`），拷目录即可运行。

```bash
cd server
npm install --omit=dev
npm run build
cp config.example.json config.json   # 修改密钥、端口、证书路径
npm start
```

### 证书准备（生产必备）

- **有内网 CA**：为网关主机名签发证书，`cert.pem`/`key.pem` 放入 server 目录，agent 配置可不填指纹（走系统校验）。
- **无内网 CA**：自签证书，agent 用指纹固定校验：

```bash
openssl req -x509 -newkey rsa:2048 -keyout key.pem -out cert.pem -days 3650 -nodes -subj "/CN=deskping.公司域名"
```

网关启动时会打印证书指纹，把它填进分发给团队的 agent `config.json` 的 `fingerprint` 字段。

### Linux 常驻（systemd）

```ini
[Unit]
Description=DeskPing Gateway
After=network.target

[Service]
WorkingDirectory=/opt/desk-ping/server
ExecStart=/usr/bin/node dist/src/index.js
Restart=always
User=deskping

[Install]
WantedBy=multi-user.target
```

### Windows 常驻（系统服务）

用 [NSSM](https://nssm.cc/) 把网关注册为服务（开机自启、崩溃重启）：

```bat
nssm install DeskPingGateway "C:\Program Files\nodejs\node.exe" "C:\desk-ping\server\dist\src\index.js"
nssm set DeskPingGateway AppDirectory "C:\desk-ping\server"
nssm start DeskPingGateway
```

### code-review-hub 对接

hub 的 gateway 渠道配置指向完整接口地址，密钥与网关 `config.json` 中对应 app 的 `key` 一致：

- URL：`https://<网关主机名>:8443/api/v1/notify`
- 请求头：`X-Api-Key: <app key>`
- 请求体：`{items:[{receiverUid, title, body, url}]}`，可选扩展字段 `level`（info/success/warning/error，决定弹窗色条）与 `priority`（normal/high/critical）

验证：

```bash
curl -k -X POST https://<网关主机名>:8443/api/v1/notify \
  -H "Content-Type: application/json" -H "X-Api-Key: <app key>" \
  -d '{"items":[{"receiverUid":"你的域用户名","title":"DeskPing 测试","body":"看到弹窗即成功","level":"success"}]}'
```

### 服务器迁移（换 IP/端口）

1. 优先改 DNS 指向新 IP，agent 用主机名寻址，无感。
2. 换主机名/端口时，先在新地址起好网关，再对旧网关调用迁移接口，在线 agent 自动更新配置重连：

```bash
curl -k -X POST https://<旧网关>:8443/api/v1/admin/migrate \
  -H "Content-Type: application/json" -H "X-Admin-Key: <adminKey>" \
  -d '{"host":"新主机名","port":8443}'
```

3. 离线 agent 上线后仍连旧地址：旧网关保留一段时间转发迁移，或靠广播探测兜底（同网段）。

## Agent 分发

1. 从 GitHub Actions 的 `DeskPing-agent` 构建产物下载 `DeskPing.exe`（或本地 `dotnet build agent -c Release`）。
2. 把 `DeskPing.exe` 与填好网关主机名、指纹的 `config.json` 一起打包发给团队（共享目录/hub 下载页）。
3. 团队成员解压双击一次即可，见 [team-guide.md](team-guide.md)。
