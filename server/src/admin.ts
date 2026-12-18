export const ADMIN_HTML = String.raw`<!doctype html>
<html lang="zh-CN">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width,initial-scale=1">
<meta name="color-scheme" content="light">
<title>DeskPing · 网关管理</title>
<style>
:root{
  --ink:#12213a;--body:#2c405b;--muted:#526782;--bg:#f3f6fb;--line:#dbe5f2;
  --card:#fff;--glass:rgb(255 255 255 / 84%);--soft:#edf4ff;--accent:#1d58c7;
  --hub-gradient:linear-gradient(135deg,#2563eb 0%,#0284c7 56%,#0ea5e9 100%);
  --button-gradient:linear-gradient(135deg,#1d4ed8 0%,#075985 58%,#0369a1 100%);
  --surface-shadow:0 8px 28px -19px #1b478264;--error:#9b292d;--log:#111824;
  color:var(--ink);background:var(--bg);font:15px/1.55 "Microsoft YaHei UI",system-ui,sans-serif
}
*,*::before,*::after{box-sizing:border-box}
body{
  min-width:0;min-height:100vh;margin:0;
  background:radial-gradient(57% 46% at 90% 3%,rgb(14 165 233 / 13%),transparent 73%),
             radial-gradient(59% 46% at 8% 85%,rgb(37 99 235 / 10%),transparent 70%),var(--bg)
}
[hidden]{display:none!important}
a{color:var(--accent);text-decoration:none}
a:hover{text-decoration:underline}
button,input,select{font:inherit}
button,a,input,select,[tabindex]{outline-offset:3px}
:focus-visible{outline:2px solid #1d62d1}
input:not([type=checkbox]),select{
  min-width:0;width:100%;min-height:43px;border:1px solid #bdcce0;border-radius:10px;
  padding:8px 11px;background:#fbfdff;color:var(--ink)
}
input:focus,select:focus{border-color:#2774dc;background:#fff}
button{
  border:1px solid transparent;border-radius:10px;background:#1d4ed8 var(--button-gradient);color:#fff;
  padding:9px 16px;min-height:43px;cursor:pointer;font-weight:650;box-shadow:0 4px 11px -5px #1d4ed88a
}
button:hover:not(:disabled){background:#1e40af}
button:disabled{opacity:.56;cursor:not-allowed}
button.secondary{background:#fff;color:var(--accent);border-color:#c9d9ee;box-shadow:none}
button.secondary:hover:not(:disabled){background:var(--soft)}
button.danger{background:#fff;color:var(--error);border-color:#eccfd4;box-shadow:none}
button.danger:hover:not(:disabled){background:#fff2f4}
fieldset{margin:0;padding:0;border:0;min-width:0}
h1,h2,h3,p{margin:0}
label{display:grid;gap:6px;color:var(--body);font-size:.9rem;font-weight:570}
small,.muted{color:var(--muted)}
code{word-break:break-word;font-size:.91em;background:var(--soft);color:#173f82;border-radius:5px;padding:2px 5px}
.topbar{
  position:sticky;z-index:3;top:0;background:#fff;background:var(--glass);border-bottom:1px solid #d8e5f5;
  box-shadow:0 5px 24px -19px #12264a;backdrop-filter:blur(16px) saturate(145%)
}
.topbar-inner{
  max-width:1320px;margin:auto;padding:10px clamp(14px,4vw,36px);display:flex;gap:12px;
  align-items:center;justify-content:space-between;min-height:66px
}
.brand{display:flex;align-items:center;gap:10px;white-space:nowrap;color:var(--ink);font-weight:750;font-size:1.04rem}
.glyph{
  height:36px;width:36px;border-radius:12px;background:var(--hub-gradient);display:grid;place-items:center;
  color:#fff;box-shadow:0 6px 13px #2479e34d;flex-shrink:0
}
.glyph svg{width:22px;height:22px}
.eyebrow{display:block;color:#365e92;font-size:.76rem;font-weight:720;letter-spacing:.08em;margin-bottom:7px}
.brand small{display:block;font-size:.73rem;font-weight:560}
.bar-actions{display:flex;align-items:center;gap:10px;min-width:0}
.pill{display:inline-block;border-radius:99px;background:var(--soft);color:#234d90;padding:4px 8px;font-size:.76rem;font-weight:680}
.auth-wrap{
  margin:clamp(18px,8vh,96px) auto;padding:0 14px;max-width:940px;display:grid;
  grid-template-columns:.96fr 1fr
}
.auth-aside{
  border-radius:20px 0 0 20px;overflow:hidden;color:#fff;min-height:430px;
  padding:clamp(24px,5vw,46px);position:relative;isolation:isolate;display:flex;flex-direction:column;justify-content:center;
  background:radial-gradient(100% 82% at 100% 100%,#2075b9 0%,transparent 73%),
             linear-gradient(143deg,#14213c 0%,#133765 58%,#135489 100%)
}
.auth-aside::before{
  position:absolute;inset:0;z-index:-1;content:"";
  background:radial-gradient(rgb(195 228 255 / 24%) 1px,transparent 1px) 0 0 / 19px 19px;opacity:.45;pointer-events:none
}
.auth-aside::after{
  position:absolute;content:"";z-index:-1;width:280px;height:280px;border-radius:72px;right:-154px;bottom:-145px;
  transform:rotate(33deg);background:var(--hub-gradient);
  box-shadow:0 0 0 25px #a6d2ff24,0 0 0 50px #a6d2ff19,0 0 0 76px #c3deff0d;pointer-events:none
}
.auth-aside p{color:#e0edfb;max-width:264px}
.auth-aside .eyebrow{color:#c9e6ff}
.auth-aside h2{font-size:clamp(1.5rem,3vw,2.35rem);line-height:1.25;margin-bottom:13px;letter-spacing:-.025em}
.auth-panel{
  background:#fff;background:var(--glass);backdrop-filter:blur(18px) saturate(140%);
  border:1px solid var(--line);border-left:0;border-radius:0 20px 20px 0;
  padding:clamp(20px,5vw,46px);display:grid;align-content:center;min-width:0;box-shadow:0 16px 48px -24px #294d8c80
}
.auth-panel h1{font-size:1.7rem;line-height:1.3;margin-bottom:5px;letter-spacing:-.02em}
.auth-form{margin-top:21px}
.auth-form fieldset{display:grid;gap:14px}
.auth-form button{width:100%;margin-top:2px}
.auth-foot{font-size:.86rem;color:var(--muted);margin-top:15px;overflow-wrap:anywhere}
.msg{margin-top:10px;font-size:.88rem;overflow-wrap:anywhere}
.msg:empty{display:none}
.msg.err{color:var(--error);padding:8px 10px;border-radius:8px;background:#fff0f1}
.msg.ok{color:#176146}.msg.info{color:var(--muted)}
.layout{
  max-width:1320px;margin:auto;padding:29px clamp(14px,4vw,36px) 54px;
  display:grid;grid-template-columns:179px minmax(0,1fr);gap:24px
}
.nav{
  align-self:start;position:sticky;top:88px;display:grid;gap:4px;padding:11px;
  background:var(--glass);border:1px solid var(--line);border-radius:15px;box-shadow:var(--surface-shadow)
}
.nav strong{padding:5px 7px;font-size:.85rem;color:var(--muted)}
.nav a{display:flex;align-items:center;gap:8px;padding:8px;border-radius:8px;color:#253e62;font-weight:610}
.nav a::before{content:"";height:6px;width:6px;border-radius:2px;background:#5998e2}
.nav a:hover,.nav a:focus-visible{background:#eaf3ff;text-decoration:none}
.content{min-width:0;display:grid;gap:15px}
.intro{
  position:relative;overflow:hidden;border-radius:17px;isolation:isolate;border:1px solid #d6e6fa;
  background:linear-gradient(120deg,#f9fbff 16%,#eaf5ff 62%,#dceeff 100%);padding:19px 21px
}
.intro::after{
  content:"";position:absolute;pointer-events:none;z-index:-1;background:var(--hub-gradient);opacity:.18;
  width:180px;height:180px;border-radius:50px;right:-76px;top:-110px;transform:rotate(32deg);
  box-shadow:0 0 0 18px #5799ec52,0 0 0 36px #83bcf847
}
.intro h1{font-size:clamp(1.45rem,3vw,2rem);line-height:1.25}
.intro p{margin-top:6px}
.metrics{display:grid;grid-template-columns:repeat(3,minmax(0,1fr));gap:12px}
.metric,.panel{
  background:var(--card);border:1px solid var(--line);border-radius:15px;padding:16px;min-width:0;
  box-shadow:var(--surface-shadow)
}
.metric{overflow:hidden;position:relative}
.metric::before{content:"";position:absolute;top:0;left:0;right:0;height:3px;background:var(--hub-gradient)}
.metric .num{font-size:1.9rem;font-weight:750;line-height:1.25;font-variant-numeric:tabular-nums}
.metric .label{color:#466385;font-size:.84rem;font-weight:600}
.group{display:grid;gap:12px;scroll-margin-top:86px;margin-top:8px}
.group h2{font-size:1.12rem;display:flex;align-items:center;gap:9px}
.group h2::before{content:"";height:15px;width:4px;border-radius:5px;background:var(--hub-gradient)}
.panel h3{font-size:1rem;margin-bottom:9px}
.row{display:flex;flex-wrap:wrap;align-items:end;gap:10px}
.row label:not(.check){flex:1 1 145px}
.row .check{display:flex;align-items:center;gap:6px;min-height:43px}
.check input{accent-color:var(--accent)}
.table-scroll{max-height:min(58vh,450px);overflow:auto;margin-top:8px;min-width:0;border:1px solid var(--line);border-radius:10px}
table{width:100%;border-collapse:collapse;text-align:left;font-size:.87rem}
th,td{padding:9px;border-bottom:1px solid #e7eef8;vertical-align:top;overflow-wrap:anywhere}
th{color:#29456c;white-space:nowrap;background:#edf4ff;position:sticky;top:0}
tbody tr:nth-child(even){background:#fbfdff}
tbody tr:hover{background:#f0f6ff}
tbody tr:last-child td{border-bottom:0}
.table-badge{display:inline-flex;padding:2px 7px;border-radius:99px;white-space:nowrap;font-size:.75rem;font-weight:650;background:#ecf2fa;color:#38577c}
.table-badge.good{background:#e7f6ee;color:#195940}
.table-badge.waiting{background:#fff1d7;color:#714814}
.table-badge.quiet{background:#eef2f8;color:#4c617d}
.empty{padding:11px;color:var(--muted)}
.log{
  padding:13px;background:var(--log);color:#e0ebfc;border-radius:11px;height:300px;max-height:52vh;overflow:auto;
  font:12px/1.55 ui-monospace,"SFMono-Regular",Consolas,monospace;white-space:pre-wrap;overflow-wrap:anywhere
}
.log .warn{color:#f1cf8b}.log .error{color:#ffafbe}
@media(max-width:780px){
  .layout{grid-template-columns:1fr;gap:12px}
  .nav{position:static;display:flex;flex-wrap:wrap;gap:3px}
  .nav strong{display:none}
  .auth-aside{min-height:0;padding:24px}
  .auth-wrap{grid-template-columns:1fr;max-width:490px}
  .auth-aside{border-radius:17px 17px 0 0}
  .auth-panel{border-radius:0 0 17px 17px;border:1px solid var(--line);border-top:0}
  .auth-aside p{max-width:none}
}
@media(max-width:420px){
  .topbar-inner{padding:8px 12px}
  .bar-actions{gap:5px}
  .bar-actions .pill{max-width:86px;overflow-wrap:anywhere}
  .metrics{gap:6px}
  .metric,.panel{padding:10px}
  .metric .label{font-size:.75rem}
  .row button{width:100%}
  .auth-panel{padding:21px}
  .intro{padding:15px}
}
@media(forced-colors:active){
  .topbar,.panel,.metric,.auth-panel,.intro{border:1px solid CanvasText}
  .glyph{forced-color-adjust:none}
}
</style>
<script src="/admin/app.js" defer></script>
</head>
<body>
<header class="topbar">
  <div class="topbar-inner">
    <div class="brand"><span class="glyph" aria-hidden="true"><svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.7" stroke-linecap="round" stroke-linejoin="round"><path d="M5.5 16.5h13l-1.7-2.6V10a4.8 4.8 0 0 0-9.6 0v3.9zM10 19a2.1 2.1 0 0 0 4 0M4.6 8.2a7.6 7.6 0 0 1 2.2-3.5m12.6 3.5a7.6 7.6 0 0 0-2.2-3.5"/></svg></span><div>DeskPing<small>网关管理</small></div></div>
    <div class="bar-actions"><span id="ver" class="pill" hidden></span><button id="logout" class="secondary" type="button" hidden>退出登录</button></div>
  </div>
</header>

<main id="entry" class="auth-wrap">
  <aside class="auth-aside">
    <span class="eyebrow">局域网通知网关</span>
    <h2>桌面通知，<br>集中管理。</h2>
    <p>查看客户端连接、待投递通知和运行日志。</p>
  </aside>
  <div class="auth-panel">
    <section id="login">
      <span class="eyebrow">管理员入口</span>
      <h1>登录网关</h1>
      <p class="muted">输入此网关的管理员密码。</p>
      <form id="loginForm" class="auth-form" method="post" action="/api/v1/admin/login">
        <fieldset id="loginFields" disabled>
          <label for="key">管理员密码<input id="key" type="password" autocomplete="current-password" required maxlength="1024"></label>
          <button id="loginButton" type="submit">登录</button>
        </fieldset>
      </form>
      <p id="loginMsg" class="msg info" role="status" aria-live="polite">正在加载登录页。若一直未就绪，请刷新，或使用支持 JavaScript 的 Chrome、Edge 或 Firefox。</p>
      <p class="auth-foot">首次登录请在此网关实际数据目录的 <code>管理员初始密码.txt</code> 里，仅复制冒号后的密码。</p>
    </section>
    <section id="changePw" hidden>
      <span class="eyebrow">首次登录</span>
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
    </section>
  </div>
</main>

<main id="app" class="layout" hidden>
  <nav class="nav" aria-label="管理目录">
    <strong>管理目录</strong>
    <a href="#overview">运行概览</a><a href="#delivery">通知投递</a><a href="#settings">网关设置</a><a href="#logs">运行日志</a>
  </nav>
  <div class="content">
    <div id="overview" class="intro group"><div><span class="eyebrow">控制台</span><h1>网关概览</h1><p class="muted">查看在线客户端与通知送达情况。</p></div></div>
    <p id="overviewMsg" class="msg" role="status"></p>
    <div class="metrics">
      <div class="metric"><div class="label">在线客户端</div><div class="num" id="onlineNum">—</div></div>
      <div class="metric"><div class="label">待投递通知</div><div class="num" id="queueNum">—</div></div>
      <div class="metric"><div class="label">待收件账号</div><div class="num" id="userNum">—</div></div>
    </div>
    <div class="panel"><h3>在线客户端</h3><div id="agents" class="table-scroll" tabindex="0" role="region" aria-label="在线客户端"></div></div>
    <section id="delivery" class="group">
      <h2>通知投递</h2>
      <div class="panel">
        <h3>发送测试通知</h3>
        <form id="testForm" class="row">
          <label>收件账号<input id="tUser" placeholder="Windows 用户名" required></label>
          <label>标题<input id="tTitle" value="DeskPing 测试通知" required maxlength="200"></label>
          <label>正文<input id="tBody" value="看到弹窗说明链路正常" maxlength="2000"></label>
          <label>级别<select id="tLevel"><option value="info">信息</option><option value="success" selected>成功</option><option value="warning">提醒</option><option value="error">错误</option></select></label>
          <button type="submit">发送测试</button>
        </form><p id="testMsg" class="msg" role="status"></p>
      </div>
      <div class="panel"><h3>离线队列</h3><div id="queue" class="table-scroll" tabindex="0" role="region" aria-label="离线队列"></div></div>
      <div class="panel">
        <h3>推送记录</h3>
        <form id="historyForm" class="row">
          <label>收件账号<input id="hUser" placeholder="留空查全部"></label>
          <label>状态<select id="hStatus"><option value="">全部</option><option value="delivered">已送达</option><option value="queued">排队中</option><option value="expired">已过期</option><option value="suppressed">已抑制</option></select></label>
          <button class="secondary" type="submit">查询</button>
        </form><p id="historyMsg" class="msg" role="status"></p>
        <div id="history" class="table-scroll" tabindex="0" role="region" aria-label="推送记录"></div>
      </div>
    </section>
    <section id="settings" class="group">
      <h2>网关设置</h2>
      <div class="panel">
        <h3>客户端通知设置</h3>
        <p class="muted">仅支持已启用受管通知、配置证书指纹的客户端。取消发布后恢复客户端本地默认。</p>
        <form id="policyForm" class="row">
          <label class="check"><input id="policyEnabled" type="checkbox">发布更新</label>
          <label>普通弹窗秒数<input id="policyDuration" type="number" min="3" max="60" step="1" value="8" required></label>
          <label class="check"><input id="policySound" type="checkbox">提示音</label>
          <button id="policySave" type="submit" disabled>保存并推送</button>
        </form><p id="policyStatus" class="msg info"></p><p id="policyMessage" class="msg" role="status"></p>
      </div>
      <div class="panel">
        <h3>自动清理</h3>
        <form id="settingsForm" class="row">
          <label>日志保留天数<input id="logDays" type="number" min="0" required></label>
          <label>推送记录保留天数<input id="histDays" type="number" min="0" required></label>
          <label class="check"><input id="suppressSuccess" type="checkbox">无缺陷成功通知不弹窗</label>
          <button id="settingsSave" type="submit" disabled>保存并立即清理</button>
        </form><p class="muted">0 表示不自动清理。保存后会立即执行一次清理。</p><p id="setMsg" class="msg" role="status"></p>
      </div>
      <div class="panel">
        <h3>地址迁移</h3>
        <p class="muted">先在新地址启动网关，再通知在线客户端切换。</p>
        <form id="migrateForm" class="row">
          <label>新主机名<input id="mHost" placeholder="deskping.example.internal" required></label>
          <label>新端口<input id="mPort" type="number" min="1" max="65535" value="8443" required></label>
          <button class="danger" type="submit">下发迁移指令</button>
        </form><p id="migMsg" class="msg" role="status"></p>
      </div>
    </section>
    <section id="logs" class="group">
      <h2>运行日志</h2>
      <div class="panel">
        <h3>实时日志 <span id="logState" class="pill">连接中</span></h3>
        <button id="logPauseBtn" class="secondary" type="button">暂停滚动</button>
        <pre id="logView" class="log" tabindex="0" aria-label="实时运行日志"></pre>
      </div>
      <div class="panel"><h3>审计日志（最近 50 条）</h3><div id="audit" class="table-scroll" tabindex="0" role="region" aria-label="审计日志"></div></div>
    </section>
  </div>
</main>
</body>
</html>`;
