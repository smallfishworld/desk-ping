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

未提供配置时，网关默认监听 `0.0.0.0:8443`，可从直连私网打开管理台，但没有发送方密钥，不能接入应用推送。明确指定 `DESKPING_CONFIG` 时，该文件必须存在。

### 让其他可信内网电脑接入

1. 将唯一示例 `config.example.json` 复制为 `config.json`。省略 `host` 或填写 `0.0.0.0` 会监听所有 IPv4 网卡，端口默认 `8443`。有多张网卡时，可填本机已分配的某个 RFC1918 IPv4，只监听该地址；仅本机使用则设 `127.0.0.1`。不支持 IPv6 通配 `::`。浏览器和配置器须使用网关实际私网 IP，不填 `0.0.0.0`。
2. 在 `apps` 中给每个发送方设置独立的随机密钥。如果还不需要发送方，可以留空数组。保护配置和数据目录，仅授权管理员与服务账号读取。
3. 启动后从同一可信内网浏览器打开 `http://<网关局域网IP>:8443/admin`。首次密码在实际数据目录中的 `管理员初始密码.txt`，复制冒号后的密码。登录后必须改密，成功后会删除初始密码文件。
4. 用同批[配置器和原生模板](portable-configurator.md)输入网关地址和端口，生成客户端 EXE。分发时只需给同事这个新 EXE。

默认监听所有 IPv4 网卡，操作系统可能在其他接口完成 TCP 握手；DeskPing 仅在实际远端和本地地址均为 RFC1918 IPv4 或回环的情况下处理 HTTP/WS，并拒绝代理转发。请在系统防火墙只允许受控来源访问 TCP 端口；不同用途共用此端口时按可信网段配置。

HTTP/WS 不加密。即使有密码和发送密钥，网络上的其他人仍可能看到或修改流量；Windows 用户名也只用于路由。只在直连的可信、受控私网使用；不要做公网端口映射，不通过转发代理，也不要发送机密内容或免登录的报告分享链接。

### 从旧预览版迁移

1. 停止旧网关，备份整个实际数据目录和旧配置。基于新 `config.example.json` 创建新配置，保留原 `dataDir`、端口、发送方配置与清理设置。不要只复制数据库；管理密码和日志也在原数据目录。
2. 删除旧的 `allowHttpLan`、`transport`、`tls` 和顶层 `discoveryPort`。这些字段只要出现就会拒绝启动，无论旧值是 `true`、`false`、`"trusted"`、`"http"` 还是 `0`，不会静默降级。请使用同批工具生成客户端；如原配置的 `host` 为 `127.0.0.1`，仍保持仅本机，确认防火墙后才删除该项或改为实际私网 IPv4。可选签名发现使用下节的 `routing.discoveryPort`。
3. 如果此前使用 TLS，在 Hub 把 DeskPing 发送接口改成 `http://…/api/v1/notify`，并用新版同批工具和通用模板重新生成客户端。旧 TLS EXE 不会自动转为 WS，也不能作为新工具的模板。启动新版前先从托盘退出旧客户端；如设置过开机自启，也核对启动项指向新版。
4. 换 IP 时，如客户端原已使用受控内网 DNS 主机名且端口不变，可由管理员更新 DNS；没有登记签名身份的客户端仍须重新生成和分发。需要日后可签名发现或改址的客户端，按下节登记。

## 同子网发现与管理员迁移（可选）

未启用受信路由时，原来的手填地址和通知流程不变。需要签名发现或下发地址时，在可信局域网网关的 `config.json` 加入 `routing` 对象，例如：

```json
"routing": { "advertiseHost": "192.168.1.20", "discoveryPort": 38443 }
```

把 `routing.advertiseHost` 换成网关实际监听、分配给本机网卡的 RFC1918 IPv4 地址；省略 `host` 或填写 `0.0.0.0` 时也必须单独指定这张网卡。不要填域名、回环、广播地址或公网 IP。给网关预留固定 IP。HTTP 端口仍由顶层 `port` 配置；`discoveryPort` 是独立 UDP 端口，只在需要广播的本地子网放行。TCP 仅对受控客户端、发送方或管理工作站开放；不要向其他 VLAN 转发广播。只需要签名迁移、不需要广播时，可设 `discoveryPort: 0`。DeskPing 不修改系统防火墙。先核对客户端和网关的系统时钟。

### 登记客户端

1. 在网关**本机启动控制台**核对公开信任码，再从管理台「受信发现与地址迁移」复制同一份码，或通过独立验证的渠道分发。不要仅凭经内网 HTTP 收到的信任码建立信任。公钥没有保密要求，但不能允许他人替换。
2. 在同批配置器粘贴码，生成并分发单个 EXE。启用广播时可以不填引导主机；若 UDP 被阻断或跨 VLAN，填预先核对的手动引导地址。内嵌公钥的客户端先验证身份再注册，不会接纳无签名网关或自动换公钥。
3. 只对需要受信发现或迁移的用户重新生成。未登记的现有 HTTP 客户端继续收通知，不参与发现或迁移。签名不加密 HTTP/WS，也不是认证 Windows 用户的凭据。

### 灰度、切换与回滚

1. 准备新网关：暂不关旧网关；在一致性备份窗口保存原配置和整个数据目录，确保新网关配置好发送方、管理员账号和所需数据。在新网关启动前，通过组织批准的保密渠道、在受限权限的数据目录中恢复原 `routing-ed25519.pem`；从本机控制台比对公钥（信任码中段）。不要把私钥交给配置器，或发到邮件、聊天、仓库、安装包。两端只让指定的服务账号和管理员读取该文件。禁止两个进程并发写同一个活动数据库，不用较旧备份覆盖较新路由状态。
2. 在旧网关管理台输入新网关实际私网 IPv4 和 HTTP 端口，先选一个 Windows 用户及机器，点击「验证目标并继续」，核对确认框再签发。候选端点失败时保留旧地址；预检成功不等于客户端已经切换。
3. 在新网关确认该电脑在线，以实际弹窗、报告点击和投递回执验收，并检查旧网关「迁移反馈」。再签发「全部已登记客户端」的计划。迁移不复制离线队列、历史或报告，也不更改 Hub 的发送地址；需在维护窗口安排发送方切换和旧队列排空，避免同一发送方同时向两个网关推送。
4. 保持旧网关和原地址可访问，给离线客户端留出重新连接和读取未过期计划的窗口。过期或未切换的设备可在旧地址重新上线后由管理员签发新计划，或者由管理员核对新地址和信任码后重新生成引导 EXE。已经保存过迁移记录的设备不会依靠广播或改写 EXE 回退。
5. 回滚时在**当前**网关用同一身份向旧地址签发新的、更高序号计划，不能删除客户端状态或重放旧计划。保留两端状态与准确时钟直到验收完成。怀疑私钥外泄时停用相应身份，通过已验证渠道分发新身份的客户端；旧客户端不会自动接受新公钥。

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

可查看在线客户端、离线队列、推送记录、实时日志和审计记录，也可发送测试通知、调整日志与推送记录保留时间（默认 30/90 天，0 表示不自动清理）。保存设置后立即检查一次，随后每小时检查。显示时长和声音只在本地客户端配置。启用受信路由后，页面另有「受信发现与地址迁移」卡片。

### 投递与保留策略

报告链接最长 4096 个 UTF-8 字节，通知序列化后不得超过 64 KiB。旧队列中的超大消息会标记为 oversize，需缩短后重新发送。在线未确认消息从 30 秒开始退避重发，最长间隔 5 分钟。排队中的记录在出队后才参与历史清理。审计日志独立保留 90 天。
