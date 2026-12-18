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
  --backdrop:#0b1019;--surface:#121a28;--field:#0f1724;--raised:#192338;
  --line:#2c394d;--control:#67768c;--text:#e9eef7;--muted:#aab7ca;
  --accent:#87b4ff;--action:#2856bc;--action-hover:#22479f;
  --danger:#ffb3bf;--danger-bg:#30202a;--success:#99e0c0;--waiting:#efca86;
  font:15px/1.55 "Microsoft YaHei UI",system-ui,sans-serif;
  color:var(--text);background:var(--backdrop);accent-color:var(--accent)
}
*,*::before,*::after{box-sizing:border-box}
body,h1,h2,p,dl,dd{margin:0}
[hidden]{display:none!important}
button,input,select{font:inherit}
button,input:not([type=checkbox]),select{
  min-height:42px;border:1px solid var(--control);border-radius:8px;
}
input:not([type=checkbox]),select{
  min-width:0;width:100%;padding:8px 10px;background:var(--field);color:var(--text)
}
input::placeholder{color:var(--muted);opacity:1}
:focus-visible{outline:2px solid var(--accent);outline-offset:3px}
button{
  background:var(--action);color:#fff;padding:8px 14px;border-color:#7799eb;
  font-weight:650;cursor:pointer
}
button:hover:not(:disabled){background:var(--action-hover)}
button:disabled{opacity:.55;cursor:not-allowed}
button.secondary{color:var(--text);background:var(--raised);border-color:var(--control)}
button.secondary:hover:not(:disabled){background:#22314a}
button.danger{color:var(--danger);background:var(--danger-bg);border-color:#9a6474}
button.danger:hover:not(:disabled){background:#422833}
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
.auth-wrap{max-width:460px;margin:clamp(22px,9vh,96px) auto;padding-inline:14px}
.auth-panel,.panel{min-width:0;background:var(--surface);border:1px solid var(--line);border-radius:12px}
.auth-panel{padding:clamp(17px,5vw,30px)}
.auth-panel h1{font-size:1.6rem;margin-bottom:4px}
.auth-form{margin-top:18px}
.auth-form fieldset{display:grid;gap:12px}
.auth-foot{border-top:1px solid var(--line);padding-top:12px;margin-top:15px;color:var(--muted);font-size:.84rem;overflow-wrap:anywhere}
.msg{margin-top:8px;font-size:.88rem;overflow-wrap:anywhere}
.msg:empty{margin:0}
.msg.err{color:var(--danger);background:var(--danger-bg);padding:7px 9px;border-radius:6px}
.msg.err:empty{padding:0}
.msg.ok{color:var(--success)}.msg.info{color:var(--muted)}
.console{max-width:1200px;margin-inline:auto;padding:22px clamp(12px,3vw,28px) 44px}
.console-heading{display:flex;flex-wrap:wrap;justify-content:space-between;align-items:center;gap:9px 20px;margin-bottom:15px}
.console-heading h1{font-size:clamp(1.38rem,3vw,1.8rem);line-height:1.25}
.metrics{display:flex;flex-wrap:wrap;gap:5px 19px;font-variant-numeric:tabular-nums}
.metrics div{display:flex;align-items:baseline;gap:6px}
.metrics dt{color:var(--muted);font-size:.82rem}
.metrics dd{font-size:1rem;font-weight:750}
.console-status:not(:empty){margin-bottom:12px}
.cards{display:grid;grid-template-columns:repeat(6,minmax(0,1fr));gap:12px;align-items:start}
.panel{grid-column:span 3;padding:14px}
.panel.full{grid-column:1/-1}.panel.span-4{grid-column:span 4}.panel.span-2{grid-column:span 2}
.panel h2{font-size:1rem;line-height:1.35;margin-bottom:8px}
.panel>.muted{font-size:.85rem;margin-bottom:8px}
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
.wide-table table{min-width:630px}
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
@media(max-width:850px){
  .cards{grid-template-columns:minmax(0,1fr)}
  .panel,.panel.span-4,.panel.span-2{grid-column:1}
}
@media(max-width:440px){
  .console{padding-top:15px}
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
<header class="topbar">
  <div class="topbar-inner">
    <div class="brand"><span class="glyph" aria-hidden="true"><svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.7" stroke-linecap="round" stroke-linejoin="round"><path d="M5.5 16.5h13l-1.7-2.6V10a4.8 4.8 0 0 0-9.6 0v3.9zM10 19a2.1 2.1 0 0 0 4 0M4.6 8.2a7.6 7.6 0 0 1 2.2-3.5m12.6 3.5a7.6 7.6 0 0 0-2.2-3.5"/></svg></span><div>DeskPing<small>网关管理</small></div></div>
    <div class="bar-actions"><span id="ver" class="protocol" hidden></span><button id="logout" class="secondary" type="button" hidden>退出登录</button></div>
  </div>
</header>

<main>
  <div id="entry" class="auth-wrap"><div class="auth-panel">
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
    </section>
  </div></div>

  <div id="app" class="console" hidden>
    <div class="console-heading">
      <h1 id="appTitle" tabindex="-1">网关控制台</h1>
      <dl class="metrics">
        <div><dt>在线客户端</dt><dd id="onlineNum">—</dd></div>
        <div><dt>待投递</dt><dd id="queueNum">—</dd></div>
        <div><dt>待收件账号</dt><dd id="userNum">—</dd></div>
      </dl>
    </div>
    <p id="overviewMsg" class="msg console-status" role="status"></p>
    <div class="cards">
      <section class="panel span-4">
        <h2 id="agentsTitle">在线客户端</h2>
        <div id="agents" class="table-scroll wide-table" tabindex="0" role="region" aria-labelledby="agentsTitle"></div>
      </section>
      <section class="panel span-2">
        <h2 id="queueTitle">离线队列</h2>
        <div id="queue" class="table-scroll" tabindex="0" role="region" aria-labelledby="queueTitle"></div>
      </section>
      <section class="panel full">
        <h2>发送测试通知</h2>
        <form id="testForm" class="row">
          <label for="tUser">收件账号<input id="tUser" placeholder="Windows 用户名" required></label>
          <label for="tTitle">标题<input id="tTitle" value="DeskPing 测试通知" required maxlength="200"></label>
          <label class="grow" for="tBody">正文<input id="tBody" value="看到弹窗说明链路正常" maxlength="2000"></label>
          <label for="tLevel">级别<select id="tLevel"><option value="info">信息</option><option value="success" selected>成功</option><option value="warning">提醒</option><option value="error">错误</option></select></label>
          <button type="submit">发送测试</button>
        </form>
        <p id="testMsg" class="msg" role="status"></p>
      </section>
      <section class="panel full">
        <h2 id="historyTitle">推送记录</h2>
        <form id="historyForm" class="row">
          <label for="hUser">收件账号<input id="hUser" placeholder="留空查全部"></label>
          <label for="hStatus">状态<select id="hStatus"><option value="">全部</option><option value="delivered">已送达</option><option value="queued">排队中</option><option value="expired">已过期</option><option value="suppressed">已抑制</option></select></label>
          <button class="secondary" type="submit">查询</button>
        </form>
        <p id="historyMsg" class="msg" role="status"></p>
        <div id="history" class="table-scroll wide-table" tabindex="0" role="region" aria-labelledby="historyTitle"></div>
      </section>
      <section class="panel">
        <h2>客户端通知设置</h2>
        <p class="muted">作用于启用了受管通知且验证了证书指纹的客户端。取消发布后恢复客户端本地默认。</p>
        <form id="policyForm" class="row">
          <label class="check" for="policyEnabled"><input id="policyEnabled" type="checkbox">发布更新</label>
          <label for="policyDuration">普通弹窗秒数<input id="policyDuration" type="number" min="3" max="60" step="1" value="8" required></label>
          <label class="check" for="policySound"><input id="policySound" type="checkbox">提示音</label>
          <button id="policySave" type="submit" disabled>保存并推送</button>
        </form>
        <p id="policyStatus" class="msg info"></p><p id="policyMessage" class="msg" role="status"></p>
      </section>
      <section class="panel">
        <h2>自动清理</h2>
        <p class="muted">0 表示不自动清理。保存后会立即清理过期记录。</p>
        <form id="settingsForm" class="row">
          <label for="logDays">日志保留天数<input id="logDays" type="number" min="0" required></label>
          <label for="histDays">推送记录保留天数<input id="histDays" type="number" min="0" required></label>
          <label class="check" for="suppressSuccess"><input id="suppressSuccess" type="checkbox">无缺陷成功通知不弹窗</label>
          <button id="settingsSave" type="submit" disabled>保存并立即清理</button>
        </form>
        <p id="setMsg" class="msg" role="status"></p>
      </section>
      <section class="panel full">
        <h2>地址迁移</h2>
        <p class="muted">先在新地址启动网关，再通知在线客户端切换。</p>
        <form id="migrateForm" class="row">
          <label class="grow" for="mHost">新主机名<input id="mHost" placeholder="deskping.example.internal" required></label>
          <label for="mPort">新端口<input id="mPort" type="number" min="1" max="65535" value="8443" required></label>
          <button class="danger" type="submit">下发迁移指令</button>
        </form>
        <p id="migMsg" class="msg" role="status"></p>
      </section>
      <section class="panel">
        <div class="section-bar">
          <h2 id="logTitle">实时运行日志</h2>
          <div class="section-actions">
            <small id="logState">连接中</small><button id="logPauseBtn" class="secondary" type="button">暂停滚动</button>
          </div>
        </div>
        <pre id="logView" class="log" tabindex="0" role="region" aria-labelledby="logTitle"></pre>
      </section>
      <section class="panel">
        <h2 id="auditTitle">审计日志（最近 50 条）</h2>
        <div id="audit" class="table-scroll" tabindex="0" role="region" aria-labelledby="auditTitle"></div>
      </section>
    </div>
  </div>
</main>
</body>
</html>`;
