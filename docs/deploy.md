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

## Web 管理界面

浏览器打开 `https://<网关主机名>:8443/admin` 登录。**首次启动**网关会随机生成管理员密码并保存到 `data/管理员初始密码.txt`，用它登录后系统强制修改密码，修改成功后 txt 自动删除。

管理界面功能：在线 agent 列表、离线队列、推送记录（可按用户名/状态查询）、**实时日志窗口**（日志按天保存在 `data/logs/`）、发送测试通知、地址迁移、审计日志，以及**自动清理设置**——日志与推送记录的保留天数可在此修改（默认日志 30 天、记录 90 天，0 表示不清理），保存后立即清理一次，之后每小时自动检查。

## Agent 分发

1. 从 GitHub Actions 的 `DeskPing-agent` 构建产物下载 `DeskPing.exe`（或本地 `dotnet build agent -c Release`）。
2. 把 `DeskPing.exe` 与填好网关主机名、指纹的 `config.json` 一起打包发给团队（共享目录/hub 下载页）。
3. 团队成员解压双击一次即可，见 [team-guide.md](team-guide.md)。
