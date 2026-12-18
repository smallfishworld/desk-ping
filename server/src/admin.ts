export const ADMIN_HTML = String.raw`<!doctype html>
<html lang="zh-CN">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width,initial-scale=1">
<meta name="color-scheme" content="dark">
<title>DeskPing · 网关管理</title>
<style>
:root{
  color-scheme:dark;color-scheme:only dark;
  --backdrop:#0b141f;--surface:#142132;--field:#101b29;--raised:#1b2b40;
  --line:#304258;--control:#718198;--text:#e9eef7;--muted:#adbbce;
  --accent:#78a7f0;--action:#294d85;--action-hover:#365c93;
  --danger:#ffb3bf;--danger-bg:#30202a;--success:#99e0c0;--waiting:#c5d0e0;
  --desktop-gutter:clamp(12px,1.05vw,20px);--desktop-bar:58px;--desktop-gap:9px;
  font:15px/1.55 "Microsoft YaHei UI",system-ui,sans-serif;
  color:var(--text);background:var(--backdrop);accent-color:var(--accent)
}
*,*::before,*::after{box-sizing:border-box}
body,h1,h2,p,dl,dd{margin:0}
body{min-height:100vh;background:linear-gradient(158deg,#111e2e 0,#0e1826 360px,var(--backdrop) 780px)}
[hidden]{display:none!important}
button,input,select{font:inherit}
summary{color:var(--text);cursor:pointer}
button,input:not([type=checkbox]),select{
  min-height:42px;border:1px solid var(--control);border-radius:8px;
}
input:not([type=checkbox]),select{
  min-width:0;width:100%;padding:8px 10px;background:var(--field);color:var(--text)
}
input::placeholder{color:var(--muted);opacity:1}
:focus-visible{outline:2px solid var(--accent);outline-offset:3px}
button{
  background:var(--action);color:#fff;padding:8px 14px;border-color:#7190c1;
  font-weight:650;cursor:pointer
}
button:hover:not(:disabled){background:var(--action-hover)}
button:disabled{opacity:.55;cursor:not-allowed}
button.secondary{color:var(--text);background:var(--raised);border-color:var(--control)}
button.secondary:hover:not(:disabled){background:#22314a}
fieldset{min-width:0;margin:0;padding:0;border:0}
label{display:grid;gap:5px;font-size:.88rem;font-weight:600}
.muted,small{color:var(--muted)}
code{font-size:.89em;background:var(--raised);color:#c8dcff;border-radius:4px;padding:2px 5px}
.topbar{background:var(--surface);border-bottom:1px solid var(--line)}
.topbar-inner{
  max-width:1200px;margin-inline:auto;padding:8px clamp(12px,3vw,28px);
  min-height:57px;display:flex;gap:10px;align-items:center;justify-content:space-between
}
.brand{display:flex;align-items:center;gap:9px;font-weight:750;line-height:1.18}
.brand small{display:block;margin-top:3px;font-size:.72rem;font-weight:560}
.glyph{width:32px;height:32px;flex:none;display:grid;place-items:center;color:var(--accent);background:var(--raised);border-radius:7px}
.glyph svg{width:21px;height:21px}
.bar-actions{display:flex;flex-wrap:wrap;align-items:center;justify-content:flex-end;gap:8px 12px;min-width:0}
.bar-actions button{min-height:36px;padding:5px 9px;font-size:.85rem}
.protocol{font-size:.78rem;color:var(--muted);overflow-wrap:anywhere}
.auth-wrap{
  inline-size:min(100%,460px);min-block-size:100vh;min-block-size:100dvh;margin-inline:auto;
  padding:14px;display:grid;grid-template-columns:minmax(0,1fr);align-items:center;align-items:safe center
}
.auth-brand{color:var(--accent);font-size:.88rem;font-weight:700;margin-bottom:10px}
.auth-exit{width:100%;margin-top:8px;min-height:36px}
#plainHttpNotice{font-size:.84rem;padding-block:3px 9px}
.auth-panel,.panel{min-width:0;background:var(--surface);border:1px solid var(--line);border-radius:12px}
.auth-panel{min-width:0;padding:clamp(17px,5vw,30px)}
.auth-panel h1{font-size:1.6rem;margin-bottom:4px}
.auth-form{margin-top:18px}
.auth-form fieldset{display:grid;gap:12px}
.auth-foot{border-top:1px solid var(--line);padding-top:12px;margin-top:15px;color:var(--muted);font-size:.84rem;overflow-wrap:anywhere}
.msg{margin-top:8px;font-size:.88rem;overflow-wrap:anywhere}
.msg:empty{margin:0}
.msg.err{color:var(--danger);background:var(--danger-bg);padding:7px 9px;border-radius:6px}
.msg.err:empty{padding:0}
.msg.ok{color:var(--success)}.msg.info{color:var(--muted)}
.console{max-width:1200px;margin-inline:auto;padding:14px clamp(12px,3vw,28px) 44px}
.console-heading{background:var(--surface);border:1px solid var(--line);border-radius:9px;padding:9px 13px;margin-bottom:11px}
.metrics{display:grid;grid-template-columns:repeat(3,minmax(0,1fr));gap:7px 12px;font-variant-numeric:tabular-nums}
.metrics div{display:flex;align-items:baseline;gap:7px}
.metrics div+div{border-left:1px solid var(--line);padding-left:12px}
.metrics dt{color:var(--muted);font-size:.82rem;line-height:1.2}
.metrics dd{font-size:1.12rem;font-weight:720;line-height:1.2}
.console-status:not(:empty){margin-bottom:10px}
.monitor{display:grid;grid-template-columns:minmax(0,2fr) minmax(0,3fr);gap:11px;margin-bottom:11px}
.monitor>.panel{grid-column:auto;align-self:stretch}
.monitor .table-scroll{max-height:min(43vh,295px)}
#agents table{min-width:620px}
#agents td:nth-child(n+3){white-space:nowrap}
#agents td:nth-child(-n+2){min-width:92px;max-width:175px}
#history table{min-width:640px}
#history{overflow-anchor:none}
.card-head{display:flex;flex-wrap:wrap;align-items:center;justify-content:space-between;gap:3px 10px}
.panel .card-head h2{margin:0}
.refresh-tools{display:flex;align-items:center;flex-wrap:wrap;gap:4px 9px}
.refresh-tools button{min-height:30px;padding:3px 8px;font-size:.79rem}
.freshness{font-size:.75rem;color:var(--muted)}
.history-filter{flex-basis:100%;margin-top:2px;font-size:.83rem}
.history-filter summary{width:fit-content;min-height:24px;padding:2px 0}
.history-filter .row{padding-top:6px}
.fold{margin-top:8px;border-top:1px solid var(--line);padding-top:7px}
.fold summary{font-size:.89rem;font-weight:620}
.fold>.muted{font-size:.82rem;margin:5px 0 8px}
.cards{display:grid;grid-template-columns:repeat(6,minmax(0,1fr));gap:12px;align-items:start}
.panel{grid-column:span 3;padding:14px}
.panel.full{grid-column:1/-1}.panel.span-4{grid-column:span 4}.panel.span-2{grid-column:span 2}
.panel h2{font-size:1rem;line-height:1.35;margin-bottom:8px}
.panel>.muted{font-size:.85rem;margin-bottom:8px}
.settings-grid{margin-top:12px}
.routing-card>summary{min-height:32px;font-weight:690;padding-block:4px}
.routing-card[open]>summary{margin-bottom:8px}
.routing-controls{display:grid;gap:12px;margin-block:12px}
.routing-controls .muted{font-size:.85rem}
.routing-trust{display:grid;grid-template-columns:minmax(0,380px) auto}
.routing-trust input{font-family:ui-monospace,Consolas,monospace}
.routing-scope,.routing-targets{margin-block:7px}
.routing-scope label{min-height:38px}
.routing-form [aria-invalid=true]{border-color:var(--danger)}
.routing-history{max-block-size:min(36vh,280px)}
.routing-history table{min-width:460px}
.routing-dialog{inline-size:min(92vw,420px);max-block-size:85vh;overflow:auto;border:1px solid var(--control);border-radius:12px;padding:18px;color:var(--text);background:var(--surface)}
.routing-dialog:modal{overscroll-behavior:contain}
.routing-dialog::backdrop{background:#05090ecc;overflow:hidden;overscroll-behavior:contain}
.routing-dialog h2{margin-bottom:6px}
.routing-dialog p{overflow-wrap:anywhere}
.routing-dialog .section-actions{justify-content:flex-end;margin-top:13px}
@media(max-width:440px){.routing-trust{grid-template-columns:minmax(0,1fr)}.routing-trust button{width:fit-content}}

.section-bar{display:flex;flex-wrap:wrap;align-items:center;justify-content:space-between;gap:6px 12px}
.section-bar h2{margin-bottom:0}
.section-actions{display:flex;align-items:center;flex-wrap:wrap;gap:6px 9px}
.section-actions button{min-height:34px;padding:5px 9px;font-size:.83rem}
.row{display:flex;flex-wrap:wrap;align-items:end;gap:8px 10px}
.row label:not(.check){min-width:0;flex:1 1 112px}
.row label.grow:not(.check){flex-basis:170px}
.row .check{display:flex;align-items:center;gap:6px;min-height:42px}
.check input{width:17px;height:17px;margin:0}
.table-scroll,.log{
  min-width:0;max-width:100%;margin-top:8px;border:1px solid var(--line);border-radius:8px;
  overflow:auto;scrollbar-gutter:stable;background:var(--field)
}
.table-scroll{max-height:min(52vh,390px)}
table{width:100%;min-width:300px;border-collapse:separate;border-spacing:0;text-align:left;font-size:.84rem}
th,td{padding:7px 9px;border-bottom:1px solid var(--line);vertical-align:top;overflow-wrap:anywhere}
thead{position:sticky;top:0;z-index:1}
th{background:var(--raised);color:var(--text);white-space:nowrap;font-weight:620}
tbody tr:hover{background:var(--surface)}
tbody tr:last-child td{border-bottom:0}
.table-badge{color:var(--muted);white-space:nowrap}
.table-badge.good{color:var(--success)}.table-badge.waiting{color:var(--waiting)}
.empty{padding:9px 10px;color:var(--muted);font-size:.86rem}
.log{padding:9px 11px;height:224px;max-height:48vh;color:#dce7f8;font:12px/1.55 ui-monospace,"SFMono-Regular",Consolas,monospace;white-space:pre-wrap;overflow-wrap:anywhere}
.log .warn{color:var(--waiting)}.log .error{color:var(--danger)}
@media(min-width:1000px){
  .topbar-inner,.console{max-width:none;padding-inline:var(--desktop-gutter)}
  .topbar-inner{min-height:calc(var(--desktop-bar) - 1px);padding-block:7px}
  .console{padding-block:var(--desktop-gap) 15px}
}
@media(min-width:1000px) and (min-height:660px){
  .workspace{
    block-size:calc(100vh - var(--desktop-bar) - 2 * var(--desktop-gap));
    block-size:calc(100dvh - var(--desktop-bar) - 2 * var(--desktop-gap));
    display:grid;grid-template-rows:auto minmax(0,1fr) auto;gap:var(--desktop-gap)
  }
  .workspace .console-heading,.workspace .monitor{margin-bottom:0}
  .workspace .console-status:not(:empty){margin-bottom:0}
  .monitor{min-block-size:0;gap:var(--desktop-gap)}
  .monitor>.panel{min-block-size:0;min-inline-size:0;display:flex;flex-direction:column;padding:11px 12px}
  .monitor>.panel>:not(.table-scroll){flex:0 0 auto}
  .monitor .table-scroll{flex:1 1 0;min-block-size:0;max-block-size:none}
  .monitor .card-head{min-block-size:30px}
  .history-head{display:grid;grid-template-columns:minmax(0,1fr) auto auto}
  .history-head .history-filter{margin-top:0}
  .history-head .history-filter[open]{grid-column:1/-1}
  .history-head .history-filter summary{padding:4px 0;white-space:nowrap}
  .task-pair{gap:var(--desktop-gap);align-items:stretch}
  .task-pair>.panel{padding:9px 11px}
  .task-pair .table-scroll{max-block-size:94px}
  .task-pair .row{gap:7px 8px}
  .task-pair .row label:not(.check){flex-basis:88px}
  .task-pair .row label.grow:not(.check){flex-basis:130px}
  .settings-grid{margin-top:var(--desktop-gap)}
}
@media(min-width:1600px){
  .task-pair{grid-template-columns:minmax(0,1000px) minmax(0,1fr)}
  .task-pair>.panel{grid-column:auto}
  .settings-grid .row{max-inline-size:900px}
}
@media(pointer:coarse){
  .refresh-tools button,.section-actions button,.bar-actions button,.auth-exit{min-height:44px}
}
@media(max-width:850px){
  .monitor,.cards{grid-template-columns:minmax(0,1fr)}
  .panel,.panel.span-4,.panel.span-2{grid-column:1}
}
@media(max-width:440px){
  .console{padding-top:10px}
  .metrics div{flex-direction:column;gap:3px}
  .metrics div+div{padding-left:8px}
  .metrics dt{font-size:.74rem}
  .protocol{font-size:.72rem}
  .panel{padding:11px}
  .row button{width:100%}
  .auth-form button{width:100%}
}
@media(forced-colors:active){
  .topbar,.panel,.auth-panel,.table-scroll,.log{border-color:CanvasText}
  :focus-visible{outline-color:Highlight}
}
</style>
<script src="/admin/app.js" defer></script>
</head>
<body>
<header id="dashboardBar" class="topbar" hidden>
  <div class="topbar-inner">
    <div class="brand"><span class="glyph" aria-hidden="true"><svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.7" stroke-linecap="round" stroke-linejoin="round"><path d="M5.5 16.5h13l-1.7-2.6V10a4.8 4.8 0 0 0-9.6 0v3.9zM10 19a2.1 2.1 0 0 0 4 0M4.6 8.2a7.6 7.6 0 0 1 2.2-3.5m12.6 3.5a7.6 7.6 0 0 0-2.2-3.5"/></svg></span><div>DeskPing<small>网关管理</small></div></div>
    <div class="bar-actions"><span id="ver" class="protocol">HTTP / WS · 未加密</span><button id="logout" class="secondary" type="button">退出登录</button></div>
  </div>
</header>

<main>
  <div id="entry" class="auth-wrap"><div class="auth-panel">
    <p class="auth-brand">DeskPing</p>
    <p id="plainHttpNotice" class="muted">HTTP 未加密，登录密码和通知可能被监听。请确认当前网络可信。</p>
    <section id="login">
      <h1>登录网关</h1>
      <p class="muted">输入当前网关的管理员密码。</p>
      <form id="loginForm" class="auth-form" method="post" action="/api/v1/admin/login">
        <fieldset id="loginFields" disabled>
          <label for="key">管理员密码<input id="key" type="password" autocomplete="current-password" aria-describedby="loginHint" required maxlength="1024"></label>
          <button id="loginButton" type="submit">登录</button>
        </fieldset>
      </form>
      <p id="loginMsg" class="msg info" role="status" aria-live="polite">正在加载登录页。若一直未就绪，请刷新，或使用支持 JavaScript 的 Chrome、Edge 或 Firefox。</p>
      <p id="loginHint" class="auth-foot">首次登录：打开网关数据目录中的 <code>管理员初始密码.txt</code>，复制冒号后的密码。</p>
    </section>
    <section id="changePw" hidden>
      <h1>设置新密码</h1>
      <p class="muted">继续之前必须修改初始密码。改密后网关会删除初始密码文件。</p>
      <form id="changeForm" class="auth-form" method="post" action="/api/v1/admin/change-password">
        <fieldset id="changeFields" disabled>
          <label for="newPw">新密码（至少 8 位）<input id="newPw" type="password" autocomplete="new-password" required minlength="8" maxlength="1024"></label>
          <label for="newPw2">确认新密码<input id="newPw2" type="password" autocomplete="new-password" required minlength="8" maxlength="1024"></label>
          <button id="changeButton" type="submit">保存并进入控制台</button>
        </fieldset>
      </form>
      <p id="changeMsg" class="msg info" role="status" aria-live="polite"></p>
      <button id="authLogout" class="secondary auth-exit" type="button">退出登录</button>
    </section>
  </div></div>

  <div id="app" class="console" hidden>
    <div class="workspace">
    <div class="summary-block">
    <div class="console-heading" id="appTitle" tabindex="-1" role="group" aria-label="网关状态摘要">
      <dl class="metrics">
        <div><dt>在线客户端</dt><dd id="onlineNum">—</dd></div>
        <div><dt>待投递（条）</dt><dd id="queueNum">—</dd></div>
        <div><dt>待收件账号</dt><dd id="userNum">—</dd></div>
      </dl>
    </div>
    <p id="overviewMsg" class="msg console-status" role="status"></p>
    </div>
    <div class="monitor">
      <section class="panel" id="agentsCard">
        <div class="card-head"><h2 id="agentsTitle">在线客户端</h2></div>
        <div id="agents" class="table-scroll" tabindex="0" role="region" aria-labelledby="agentsTitle"></div>
      </section>
      <section class="panel" id="historyCard">
        <div class="card-head history-head">
          <h2 id="historyTitle">最近投递</h2>
          <div class="refresh-tools">
            <small id="historyFreshness" class="freshness">尚未更新</small>
            <button id="historyRefresh" class="secondary" type="button" aria-label="刷新投递记录">刷新</button>
          </div>
          <details id="historyFilters" class="history-filter">
            <summary>筛选记录</summary>
            <form id="historyForm" class="row">
            <label for="hUser">收件账号<input id="hUser" placeholder="留空查全部"></label>
            <label for="hStatus">状态<select id="hStatus"><option value="">全部</option><option value="delivered">已送达</option><option value="queued">排队中</option><option value="expired">已过期</option><option value="oversize">超出大小限制</option><option value="suppressed">已抑制</option></select></label>
            <button class="secondary" type="submit">查询</button>
          </form>
          </details>
        </div>
        <p id="historyMsg" class="msg" role="status"></p>
        <div id="history" class="table-scroll" tabindex="0" role="region" aria-labelledby="historyTitle"></div>
      </section>
    </div>
    <div class="cards task-pair">
      <section class="panel span-4">
        <h2>发送测试通知</h2>
        <form id="testForm" class="row">
          <label for="tUser">收件账号<input id="tUser" placeholder="Windows 用户名" required></label>
          <label for="tTitle">标题<input id="tTitle" value="DeskPing 测试通知" required maxlength="200"></label>
          <label class="grow" for="tBody">正文<input id="tBody" value="看到弹窗说明链路正常" maxlength="2000"></label>
          <label class="grow" for="tUrl">报告链接（可选）<input id="tUrl" type="url" placeholder="http(s)://…"></label>
          <label for="tLevel">级别<select id="tLevel"><option value="info">信息</option><option value="success" selected>成功</option><option value="warning">提醒</option><option value="error">错误</option></select></label>
          <button type="submit">发送测试</button>
        </form>
        <p id="testMsg" class="msg" role="status"></p>
      </section>
      <section class="panel span-2">
        <h2 id="queueTitle">离线队列</h2>
        <div id="queue" class="table-scroll" tabindex="0" role="region" aria-labelledby="queueTitle"></div>
      </section>
    </div>
    </div>
    <div class="cards settings-grid">

      <details class="panel full routing-card" id="routingDetails">
        <summary id="routingTitle">自动发现、信任码与地址迁移</summary>
        <p id="routingState" class="muted">展开后读取受信路由状态。</p>
        <form id="discoveryForm" class="row" hidden method="post">
          <label class="check"><input id="discoverOn" type="checkbox">启用同网段自动发现</label>
          <label>UDP 端口<input id="discoverPort" type="number" min="1" max="65535" required></label>
          <label class="grow">网卡<select id="discoverHost"><option value="">自动匹配客户端子网</option></select></label>
          <button type="submit">保存并应用</button>
        </form>
        <p class="muted">更改 UDP 端口后，依赖自动发现的客户端需使用新信任码重新生成。关闭发现前请确保客户端有直连地址。跨网段请在配置器填写可解析的主机名或私网 IP，通过 TCP 直连。</p>
        <p id="discoverMsg" class="msg" role="status"></p>
        <div id="routingControls" class="routing-controls" hidden>
          <div>
            <div class="row routing-trust">
              <label for="routingTrust">公开信任码<input id="routingTrust" readonly spellcheck="false" aria-describedby="routingTrustHint"></label>
              <button id="routingCopy" class="secondary" type="button">复制信任码</button>
            </div>
            <p id="routingTrustHint" class="muted">首次登记请在网关本机启动控制台核对，或通过已验证渠道比对后再粘贴到配置工具。签名只验证路由身份；HTTP/WS 仍然不加密。</p>
            <p id="routingCopyMsg" class="msg" role="status"></p>
          </div>
          <div>
            <h2 id="routingFormTitle">下发网关地址</h2>
            <p class="muted">先为一台电脑验证通知与回执，再全量下发。目标验签或注册失败时客户端保留原地址。回滚也应从当前网关发出新的迁移。</p>
            <form id="routingForm" class="routing-form" action="/api/v1/admin/routing/preflight" method="post" aria-labelledby="routingFormTitle">
              <div class="row">
                <label for="routingHost">目标 IPv4 地址<input id="routingHost" name="host" placeholder="192.168.1.20" inputmode="decimal" maxlength="15" autocomplete="off" required></label>
                <label for="routingPort">目标 HTTP 端口<input id="routingPort" name="port" type="number" min="1" max="65535" value="8443" required></label>
              </div>
              <fieldset class="routing-scope">
                <legend>范围</legend>
                <div class="row">
                  <label class="check"><input name="scope" type="radio" value="pilot" checked>指定用户或设备</label>
                  <label class="check"><input name="scope" type="radio" value="all">全部已登记客户端</label>
                </div>
              </fieldset>
              <div class="row routing-targets" id="routingTargets">
                <label for="routingUid">Windows 用户名<input id="routingUid" aria-describedby="routingScopeHint" name="targetUid" maxlength="120" autocomplete="off" spellcheck="false"></label>
                <label for="routingMachine">Windows 机器名<input id="routingMachine" aria-describedby="routingScopeHint" name="targetMachine" maxlength="120" autocomplete="off" spellcheck="false"></label>
              </div>
              <p class="muted" id="routingScopeHint">至少填一个条件；都填写时须同时匹配。</p>
              <button id="routingPreflight" type="submit">验证目标并继续</button>
            </form>
            <p id="routingMsg" class="msg" role="status"></p>
          </div>
          <div>
            <div class="section-bar">
              <h2 id="routingReportsTitle">迁移反馈</h2>
              <div class="section-actions"><button id="routingRefresh" class="secondary" type="button">刷新迁移状态</button></div>
            </div>
            <p id="routingLatest" class="muted"></p>
            <p class="muted">已尝试投递不代表客户端已切换；反馈供运维参考，仍需验证目标网关的实际通知与回执。</p>
            <div id="routingReports" class="table-scroll routing-history" tabindex="0" role="region" aria-labelledby="routingReportsTitle"></div>
          </div>
        </div>
        <dialog id="routingConfirm" class="routing-dialog" aria-labelledby="routingConfirmTitle">
          <h2 id="routingConfirmTitle">确认签发地址迁移</h2>
          <p id="routingConfirmText"></p>
          <form method="dialog" class="section-actions">
            <button value="cancel" type="submit" class="secondary" autofocus>取消</button>
            <button value="confirm" type="submit">签发并下发</button>
          </form>
        </dialog>
      </details>
      <section class="panel full">
        <h2>应用接入</h2>
        <p class="muted">每个发送方使用一个独立密钥。重置后旧密钥立即失效。</p>
        <form id="senderForm" method="post" class="row">
          <label for="senderId">应用标识<input id="senderId" placeholder="code-review-hub" pattern="[a-zA-Z0-9._\-]{1,64}" required maxlength="64"></label>
          <button type="submit">创建应用</button>
        </form>
        <p id="senderMsg" class="msg" role="status"></p>
        <div id="keyBox" hidden><label>请立即复制密钥，仅显示一次<input id="senderKey" autocomplete="off" readonly></label><button id="hideKey" type="button" class="secondary">已复制，隐藏</button></div>
        <div id="senders"></div>
      </section>
      <section class="panel full">
        <h2>通知与数据保留</h2>
        <p class="muted" id="networkInfo"></p>
        <p class="muted">客户端声音和弹窗时长仍由本地配置，不会远程下发。</p>
        <p class="muted">日志和推送记录填 0 表示永久保留。审计至少保留 1 天。保存后会立即清理过期记录。</p>
        <form id="settingsForm" class="row">
          <label for="logDays">日志保留天数<input id="logDays" type="number" min="0" required></label>
          <label for="histDays">推送记录保留天数<input id="histDays" type="number" min="0" required></label>
          <label>审计保留天数<input id="auditDays" type="number" min="1" max="36500" required></label>
          <label>新通知有效天数<input id="ttlDays" type="number" min="1" max="36500" required></label>
          <label>每人队列上限<input id="queueLimit" type="number" min="1" max="100000" required></label>
          <label>心跳秒数（重启生效）<input id="heartbeat" type="number" min="1" max="86400" required></label>
          <label class="check" for="suppressSuccess"><input id="suppressSuccess" type="checkbox">无缺陷成功通知不弹窗</label>
          <button id="settingsSave" type="submit" disabled>保存并立即清理</button>
        </form>
        <p id="setMsg" class="msg" role="status"></p>
      </section>
      <section class="panel full">
        <div class="section-bar">
          <h2 id="logTitle">实时运行日志</h2>
          <div class="section-actions">
            <small id="logState">连接中</small><button id="logPauseBtn" class="secondary" type="button">暂停滚动</button>
          </div>
        </div>
        <pre id="logView" class="log" tabindex="0" role="region" aria-labelledby="logTitle"></pre>
        <details id="auditDetails" class="fold">
          <summary id="auditTitle">审计日志（最近 50 条）</summary>
          <div id="audit" class="table-scroll" tabindex="0" role="region" aria-labelledby="auditTitle"></div>
        </details>
      </section>
    </div>
  </div>
</main>
</body>
</html>`;
