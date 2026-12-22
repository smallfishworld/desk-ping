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

未提供配置时，网关默认监听 API/WS `0.0.0.0:3303` 与 Web 管理台 `0.0.0.0:3304`，可从直连私网打开管理台，但没有发送方密钥，不能接入应用推送。明确指定 `DESKPING_CONFIG` 时，该文件必须存在。

### 让其他可信内网电脑接入

1. 需要自定义监听或存储时，将 `config.example.json` 复制为 `config.json`。省略 `host` 或填写 `0.0.0.0` 会监听所有 IPv4 网卡，API 端口默认 `3303`，Web 管理端口默认 `3304`。有多张网卡时，可填本机已分配的某个 RFC1918 IPv4，只监听该地址；仅本机使用则设 `127.0.0.1`。不支持 IPv6 通配 `::`。浏览器和配置器须使用网关实际私网 IP，不填 `0.0.0.0`。
2. 启动文件只接受 `host`、`port`、`adminHost`、`adminPort`、`dataDir`、可选脚本鉴权 `adminKey` 和受信路由 `routing`。端口范围为 1 到 65535。使用默认值时可以省略整个文件。保护配置和数据目录，仅授权管理员与服务账号读取。
3. 启动后从同一可信内网浏览器打开 `http://<网关局域网IP>:3304/admin`。首次密码在实际数据目录中的 `管理员初始密码.txt`，复制冒号后的密码。登录后必须改密，成功后会删除初始密码文件。在「应用接入」创建 code-review-hub，将仅显示一次的随机密钥复制到 Hub，然后隐藏密钥。重置后旧密钥立即失效，停用后应用不可发送。
4. 用同批[配置器和原生模板](portable-configurator.md)输入网关地址和端口，生成客户端 EXE。分发时只需给同事这个新 EXE。

默认监听所有 IPv4 网卡，操作系统可能在其他接口完成 TCP 握手；DeskPing 仅在实际远端和本地地址均为 RFC1918 IPv4 或回环的情况下处理 HTTP/WS，并拒绝代理转发。请在系统防火墙只允许受控来源访问 TCP 端口；不同用途共用此端口时按可信网段配置。

HTTP/WS 不加密。即使有密码和发送密钥，网络上的其他人仍可能看到或修改流量；Windows 用户名也只用于路由。只在直连的可信、受控私网使用；不要做公网端口映射，不通过转发代理，也不要发送机密内容或免登录的报告分享链接。

### 配置生效范围

应用及策略由管理后台维护，存放在数据目录中的 SQLite 数据库。生成的发送密钥只保存摘要。对每个应用使用不同的标识。更换数据目录将初始化另一套配置。启动时环境变量 DESKPING_HOST、DESKPING_PORT、DESKPING_DATA_DIR 优先于文件。

心跳间隔网关重启后生效。离线保留天数仅影响新推送，调低队列上限不会删除已排队消息。保存保留天数后立即执行清理，请先核对。客户端更换网关时，在托盘验证并保存新地址即可。

## 同子网发现与管理员迁移（可选）

默认监听全部 IPv4 时，服务端首次启动自动生成签名身份和公开信任码，默认开启 UDP 38443。打开管理后台「自动发现、信任码与地址迁移」即可查看内网地址、复制信任码、开关发现、更改 UDP 端口或限定网卡。保存立即应用并写入数据库，重启后优先使用后台设置。仅监听回环地址时不启用局域网发现。

自动模式每 5 秒刷新网卡，按探测来源的本地子网响应。请仅在可信网段开放 UDP，DeskPing 不修改防火墙。UDP 端口冲突时网关仍可直连，后台可更换端口。关闭发现保留签名身份。更换端口后，依赖发现的客户端需要重新写入新信任码；关闭前先配置直连地址。

跨网段使用内网 DNS 主机名（推荐完整域名）或实际私网 IPv4，客户端须能直连网关 TCP 端口。Windows 可执行 `Test-NetConnection deskping.company.lan -Port 3303`。客户端先尝试手填地址；启用发现的信任码还支持同网段广播。主机名须解析到可达的 RFC1918 IPv4，签名身份仍会校验。已签名迁移的客户端优先使用已保存的目标地址。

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

Linux x64 发布包需要 Bash、systemd 用户会话和支持 node:sqlite 的 x64 Node.js 22.13+。把包解压到固定、可写的目录，停止手动运行的 start.sh。使用实际运行网关的普通账号，在解压目录执行，无需 sudo。

```bash
./install-service.sh --user
systemctl --user status deskping
journalctl --user -u deskping -n 50
```

脚本以自身目录作为 WorkingDirectory，记录当前 PATH 中 Node.js 的绝对路径，启用并重启服务，随后检查运行状态。省略 --user 也使用用户模式。默认管理页为 http://127.0.0.1:3304。需要注销后继续运行或开机启动时执行 `loginctl enable-linger "$USER"`，可能需要管理员批准。若无法连接用户总线，请通过 SSH 或本地终端直接登录该账号。

**Windows 迁移到 Linux（首次启动前）**

1. 停止两端网关，备份 Windows 的 Gateway/data 和 Linux 已有数据。以网关账号执行 `mkdir -p ~/.config/deskping/data`。
2. 把 Windows data 目录内的全部文件复制到 `~/.config/deskping/data/`，确认数据库路径为 `~/.config/deskping/data/desk-ping.db`。不要嵌套 data/data 或合并两份 SQLite 文件集。确保账号可读写。
3. 如需保留配置，将 config.json 放在 `~/.config/deskping/config.json`，删除旧的 Windows dataDir 或改为 Linux 绝对路径。再安装，核对应用列表和历史消息。脚本不自动迁移或清空旧库。

Linux 包的 start.sh 和用户服务共用上述目录。DESKPING_CONFIG 优先于用户配置，其次读取包内 config.json。数据位置按 DESKPING_DATA_DIR、配置文件 dataDir、用户目录下的默认 data 依次选择。Linux 支持 `~/` 开头的路径，例如 `"dataDir": "~/.config/deskping/data"`。省略 dataDir 即使用发布包默认值。`./data` 仍按工作目录解析。用 `journalctl --user -u deskping -g "database=" -n 1` 查看启动路径。旧预览版可能在包内创建字面量 `~` 子目录，升级前请停服备份并核对两处数据库，勿直接覆盖。Windows 便携包仍默认使用 Gateway/data。

**更新包**：压缩文件带版本号，解压目录固定为 DeskPing-gateway-linux-x64、DeskPing-Windows-x64 或 DeskPing-Client-Windows-x64（另有 x86）。先停服、备份，将旧目录改名后解压新版到原位置。Linux 保留用户目录并重跑安装脚本。Windows 完整包需恢复 Gateway/data、配置及自定义服务文件，再启动。不要覆盖已配置的客户端 EXE。

**旧包升级或 200/CHDIR 修复**：先执行 `systemctl --user stop deskping`，备份原目录。将新包解压到新目录，按上文手动迁移原配置和数据，检查配置中的路径，再运行安装命令。脚本会备份并替换未修改的旧模板。自定义 unit 需手动备份移走并迁移自定义设置。移动目录或更新 nvm 的 Node.js 后重新安装。使用 `systemctl --user show deskping -p WorkingDirectory -p ExecStart` 核对路径。启动失败时先检查日志、目录权限和端口占用。

卸载时在包内执行 `./uninstall-service.sh --user`，停止并禁用当前账号的 deskping 服务，删除用户 unit，保留程序、配置、数据库和 linger 设置。每个账号共用一个 deskping 服务，切换目录后不要再从旧包卸载。

**从源码部署**：先构建 server，再将仓库 deploy/systemd/deskping.service 中的 WorkingDirectory 改为 server 绝对路径，ExecStart 中的 node 改为实际绝对路径。用户服务复制到 ~/.config/systemd/user/，执行 `systemctl --user daemon-reload` 和 `systemctl --user enable --now deskping`。系统级部署请设置专用 User 和可写目录，将 WantedBy 改为 multi-user.target，复制到 /etc/systemd/system/，执行 `sudo systemctl daemon-reload` 和 `sudo systemctl enable --now deskping`。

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

Hub 的网关渠道配置完整 URL：`http://<网关局域网IP>:3303/api/v1/notify`。在 Hub 填写与网关该 app 一致的发送密钥（请求头 `X-Api-Key`）。发送体为 `{items:[{receiverUid,title,body,url}]}`。收件账号应匹配实际 Windows 用户名，标题和正文上限分别为 200 和 2000。

```bash
curl -X POST "http://<网关局域网IP>:3303/api/v1/notify" \
  -H "Content-Type: application/json" -H "X-Api-Key: <app key>" \
  -d '{"items":[{"receiverUid":"你的Windows用户名","title":"DeskPing 测试","body":"看到弹窗即成功","level":"warning"}]}'
```

接口还支持 `level`（info/success/warning/error）和 `priority`（normal/high/critical）。Hub v0.2.8 默认不传这两项，按 info 和 normal 处理。只有显式传普通优先级的 success 才可能触发网关的成功通知抑制；不会从标题推断评审结果。管理页面的测试通知可用于验证显示。报告网页自身仍应要求用户登录。

## Web 管理页

可查看在线客户端、离线队列、推送记录、实时日志和审计记录，也可发送测试通知、调整日志与推送记录保留时间（默认 365 天，0 表示不自动清理）。保存设置后立即检查一次，随后每小时检查。显示时长和声音只在本地客户端配置。启用受信路由后，页面另有「受信发现与地址迁移」卡片。

### 投递与保留策略

报告链接最长 4096 个 UTF-8 字节，通知序列化后不得超过 64 KiB。旧队列中的超大消息会标记为 oversize，需缩短后重新发送。在线未确认消息从 30 秒开始退避重发，最长间隔 5 分钟。排队中的记录在出队后才参与历史清理。审计日志默认保留 90 天，可在后台更改。
