export const ADMIN_HTML = String.raw`<!doctype html>
<html lang="zh-CN">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width,initial-scale=1">
<meta name="color-scheme" content="light">
<title>DeskPing · 网关管理</title>
<style>
:root{--ink:#172b2a;--muted:#516866;--soft:#e8f4f0;--bg:#f3f7f6;--line:#dce9e5;--card:#fff;--accent:#17684f;--on:#fff;--error:#a32926;--warn:#825209;color:var(--ink);background:var(--bg);font:15px/1.55 "Microsoft YaHei UI",system-ui,sans-serif}
*,*::before,*::after{box-sizing:border-box}
body{margin:0;min-width:0}
[hidden]{display:none!important}
a{color:var(--accent);text-decoration:none}
a:hover{text-decoration:underline}
button,input,select{font:inherit}
button,a,input,select{outline-offset:3px}
:focus-visible{outline:2px solid #279976}
input:not([type=checkbox]),select{min-width:0;width:100%;border:1px solid #bdcfca;border-radius:9px;padding:8px 11px;background:#fff;color:var(--ink);min-height:42px}
button{border:1px solid transparent;border-radius:9px;background:var(--accent);color:var(--on);padding:8px 15px;min-height:42px;cursor:pointer;font-weight:630}
button:hover:not(:disabled){background:#11503d}
button:disabled{opacity:.58;cursor:not-allowed}
button.secondary{background:#fff;color:var(--accent);border-color:#c8dcd4}
button.secondary:hover:not(:disabled){background:var(--soft)}
button.danger{background:#fff;color:var(--error);border-color:#ead2d0}
button.danger:hover:not(:disabled){background:#fff3f1}
fieldset{margin:0;padding:0;border:0;min-width:0}
h1,h2,h3,p{margin:0}
label{display:grid;gap:6px;color:var(--ink);font-size:.91rem}
small,.muted{color:var(--muted)}
code{word-break:break-word;font-size:.9em;background:var(--soft);border-radius:5px;padding:2px 5px}
.topbar{position:sticky;z-index:2;top:0;background:#fff;border-bottom:1px solid var(--line)}
.topbar-inner{max-width:1320px;margin:auto;padding:12px clamp(14px,4vw,36px);display:flex;gap:12px;align-items:center;justify-content:space-between;min-height:64px}
.brand{display:flex;align-items:center;gap:10px;color:var(--ink);font-weight:720;font-size:1.03rem;letter-spacing:.02em}
.glyph{height:32px;width:32px;border-radius:10px;background:linear-gradient(135deg,#153b32,#22785d);display:grid;place-items:center;color:#d1f3e6;font-size:20px}
.eyebrow{display:block;color:var(--muted);font-size:.76rem;font-weight:700;letter-spacing:.08em;margin-bottom:7px}
.brand small{display:block;font-size:.72rem;font-weight:540;letter-spacing:0}
.bar-actions{display:flex;align-items:center;gap:10px;min-width:0}
.pill{border-radius:99px;background:var(--soft);color:#245b49;padding:4px 9px;font-size:.78rem;font-weight:650}
.auth-wrap{margin:clamp(20px,8vh,100px) auto;padding:0 14px;max-width:920px;display:grid;grid-template-columns:.92fr 1fr}
.auth-aside{border-radius:20px 0 0 20px;overflow:hidden;background:#163d34;color:#fff;min-height:420px;padding:clamp(24px,5vw,44px);position:relative;display:flex;flex-direction:column;justify-content:center}
.auth-aside::after{position:absolute;content:"";width:270px;height:270px;border-radius:58px;right:-155px;bottom:-140px;transform:rotate(32deg);box-shadow:0 0 0 26px #ffffff16,0 0 0 51px #ffffff12,0 0 0 78px #ffffff0c;background:#1f614d;pointer-events:none}
.auth-aside p{color:#d5eae2;max-width:252px}.auth-aside .eyebrow{color:#b6dece}
.auth-aside h2{font-size:clamp(1.5rem,3vw,2.4rem);line-height:1.2;margin-bottom:12px;letter-spacing:-.035em}
.auth-panel{background:#fff;border:1px solid var(--line);border-left:0;border-radius:0 20px 20px 0;padding:clamp(20px,5vw,46px);display:grid;align-content:center;min-width:0;box-shadow:0 14px 45px #1a423312}
.auth-panel h1{font-size:1.63rem;margin-bottom:5px;letter-spacing:-.02em}
.auth-form{margin-top:20px}.auth-form fieldset{display:grid;gap:14px}.auth-form button{width:100%;margin-top:2px}
.auth-foot{font-size:.86rem;color:var(--muted);margin-top:14px;overflow-wrap:anywhere}
.msg{margin-top:10px;font-size:.88rem;overflow-wrap:anywhere}
.msg:empty{display:none}
.msg.err{color:var(--error);padding:8px 10px;border-radius:8px;background:#fff1ef}
.msg.ok{color:var(--accent)}
.msg.info{color:var(--muted)}
.layout{max-width:1320px;margin:auto;padding:28px clamp(14px,4vw,36px) 52px;display:grid;grid-template-columns:170px minmax(0,1fr);gap:24px}
.nav{align-self:start;position:sticky;top:86px;display:grid;gap:4px;padding:11px;background:#eaf3f0;border:1px solid var(--line);border-radius:13px}
.nav strong{padding:5px 7px;font-size:.85rem;color:var(--muted)}
.nav a{padding:7px;border-radius:7px;color:#24473d;font-weight:590}.nav a:hover{background:#fff;text-decoration:none}
.content{min-width:0;display:grid;gap:14px}
.intro h1{font-size:clamp(1.45rem,3vw,2rem);line-height:1.25}.intro p{margin-top:6px}
.metrics{display:grid;grid-template-columns:repeat(3,minmax(0,1fr));gap:12px}
.metric,.panel{background:#fff;border:1px solid var(--line);border-radius:15px;padding:17px;min-width:0}
.metric .num{font-size:1.9rem;font-weight:720;line-height:1.25;font-variant-numeric:tabular-nums}.metric .label{color:var(--muted);font-size:.84rem}
.group{display:grid;gap:12px;scroll-margin-top:83px;margin-top:8px}.group h2{font-size:1.1rem}.panel h3{font-size:1rem;margin-bottom:9px}
.row{display:flex;flex-wrap:wrap;align-items:end;gap:10px}.row label:not(.check){flex:1 1 145px}.row .check{display:flex;align-items:center;gap:6px;min-height:42px}
.check input{accent-color:var(--accent)}
.table-scroll{max-height:min(58vh,440px);overflow:auto;margin-top:8px}
table{width:100%;border-collapse:collapse;text-align:left;font-size:.87rem}th,td{padding:8px;border-bottom:1px solid var(--line);vertical-align:top;overflow-wrap:anywhere}th{color:#3a574f;white-space:nowrap;background:#f0f6f3;position:sticky;top:0}tbody tr:hover{background:#f6faf8}
.empty{padding:8px;color:var(--muted)}
.log{padding:12px;background:#142d29;color:#e3f2eb;border-radius:10px;height:300px;max-height:52vh;overflow:auto;font:12px/1.55 ui-monospace,"SFMono-Regular",Consolas,monospace;white-space:pre-wrap;overflow-wrap:anywhere}
.log .warn{color:#f3cd87}.log .error{color:#f3a49c}
@media(max-width:780px){.layout{grid-template-columns:1fr;gap:12px}.nav{position:static;display:flex;flex-wrap:wrap;gap:3px}.nav strong{display:none}.auth-aside{min-height:0;padding:24px}.auth-wrap{grid-template-columns:1fr;max-width:490px}.auth-aside{border-radius:17px 17px 0 0}.auth-panel{border-radius:0 0 17px 17px;border:1px solid var(--line);border-top:0}.auth-aside p{max-width:none}}
@media(max-width:420px){.topbar-inner{padding:8px 12px}.bar-actions{gap:5px}.bar-actions .pill{max-width:105px;overflow-wrap:anywhere}.metrics{gap:6px}.metric,.panel{padding:10px}.metric .label{font-size:.75rem}.row button{width:100%}.auth-panel{padding:21px}}
</style>
<script src="/admin/app.js" defer></script>
</head>
<body>
<header class="topbar">
  <div class="topbar-inner">
    <div class="brand"><span class="glyph" aria-hidden="true">◈</span><div>DeskPing<small>网关管理</small></div></div>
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
