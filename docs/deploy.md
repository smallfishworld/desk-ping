# DeskPing 部署说明

DeskPing 网关、管理页和发送接口只走 HTTP，Windows 客户端只走 WS。报告网页可用 HTTP 或 HTTPS；客户端仅在你点击时打开原始链接，不会改写地址。

## 启动网关

- Windows 便携包：解压后双击 `start.cmd`，无需安装 Node.js。
- Linux x64 便携包：有 Node.js 22.13+（含 `node:sqlite`）时运行 `./start.sh`。
- 如果从源码运行：

```bash
cd server
npm ci --include=dev
npm run build
npm start
```

未提供配置时，网关只监听本机，不接受应用推送。明确指定 `DESKPING_CONFIG` 时，该文件必须存在。

### 让其他可信内网电脑接入

1. 将唯一示例 `config.example.json` 复制为 `config.json`。将 `host` 改成网关实际局域网 IP，并设置 `"allowHttpLan": "trusted"`；端口默认 `8443`。不要把 `0.0.0.0` 当成浏览器或配置器要填写的地址。
2. 在 `apps` 中给每个发送方设置独立的随机密钥。如果还不需要发送方，可以留空数组。保护配置和数据目录，仅授权管理员与服务账号读取。
3. 启动后从同一可信内网浏览器打开 `http://<网关局域网IP>:8443/admin`。首次密码在实际数据目录中的 `管理员初始密码.txt`，复制冒号后的密码。登录后必须改密，成功后会删除初始密码文件。
4. 用同批[配置器和原生模板](portable-configurator.md)输入网关地址和端口，生成客户端 EXE。分发时只需给同事这个新 EXE。

HTTP/WS 不加密。即使有密码和发送密钥，网络上的其他人仍可能看到或修改流量；Windows 用户名也只用于路由。只在直连的可信、受控私网使用；不要做公网端口映射，不通过转发代理，也不要发送机密内容或免登录的报告分享链接。

### 从旧预览版迁移

1. 停止旧网关，备份整个实际数据目录和旧配置。基于新 `config.example.json` 创建新配置，保留原 `dataDir`、端口、发送方配置与清理设置。不要只复制数据库；管理密码和日志也在原数据目录。
2. 不要沿用旧 `tls`、`transport: "https"` 或非零 `discoveryPort`。旧的 `allowHttpLan: true` 只允许明文文本联调，不会被自动视为完整内网授权。如确认新部署只供可信私网使用，请明确设成 `"allowHttpLan": "trusted"`；只在本机使用则继续回环。旧 TLS 或旧实验配置不会悄悄切成明文。
3. 在 Hub 把 DeskPing 发送接口改成新的 `http://…/api/v1/notify`，向团队重新分发用新版同批工具和通用模板生成的客户端。旧预配置 EXE 不会自动转为 WS，也不能作为新工具的模板。启动新版前先从托盘退出旧客户端；如果先前设置了开机自启，也核对启动项指向新版。
4. 换 IP 时，如客户端原已使用受控内网 DNS 主机名且端口不变，可由管理员更新 DNS；否则重新生成和分发客户端。不再通过远程命令、广播或服务器托管更改客户端地址/偏好。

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

### Code Review Hub 对接

Hub 的网关渠道配置完整 URL：`http://<网关局域网IP>:8443/api/v1/notify`。在 Hub 填写与网关该 app 一致的发送密钥（请求头 `X-Api-Key`）。发送体为 `{items:[{receiverUid,title,body,url}]}`。收件账号应匹配实际 Windows 用户名，标题和正文上限分别为 200 和 2000。

```bash
curl -X POST "http://<网关局域网IP>:8443/api/v1/notify" \
  -H "Content-Type: application/json" -H "X-Api-Key: <app key>" \
  -d '{"items":[{"receiverUid":"你的Windows用户名","title":"DeskPing 测试","body":"看到弹窗即成功","level":"warning"}]}'
```

接口还支持 `level`（info/success/warning/error）和 `priority`（normal/high/critical）。Hub v0.2.8 默认不传这两项，按 info 和 normal 处理。只有显式传普通优先级的 success 才可能触发网关的成功通知抑制；不会从标题推断评审结果。管理页面的测试通知可用于验证显示。报告网页自身仍应要求用户登录。

## Web 管理页

可查看在线客户端、离线队列、推送记录、实时日志和审计记录，也可发送测试通知、调整日志与推送记录保留时间（默认 30/90 天，0 表示不自动清理）。保存设置后立即检查一次，随后每小时检查。显示时长和声音只在本地客户端配置；不再提供远程设置、推送地址迁移或 UDP 发现。
