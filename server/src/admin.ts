export const ADMIN_HTML = `<!DOCTYPE html>
<html lang="zh-CN">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>DeskPing 网关管理</title>
<style>
  * { box-sizing: border-box; }
  body { font-family: "Microsoft YaHei UI", system-ui, sans-serif; margin: 0; background: #f4f6f9; color: #222; }
  header { background: #1f2a3d; color: #fff; padding: 14px 24px; display: flex; align-items: center; gap: 12px; }
  header h1 { font-size: 17px; margin: 0; font-weight: 600; }
  header .dot { width: 10px; height: 10px; border-radius: 50%; background: #2e9e5b; }
  main { max-width: 1080px; margin: 20px auto; padding: 0 16px; display: grid; gap: 16px; }
  .cards { display: grid; grid-template-columns: repeat(auto-fit, minmax(180px, 1fr)); gap: 16px; }
  .card { background: #fff; border-radius: 10px; padding: 16px 18px; box-shadow: 0 1px 4px rgba(0,0,0,.06); }
  .card .num { font-size: 30px; font-weight: 700; }
  .card .label { color: #888; font-size: 13px; margin-top: 2px; }
  section { background: #fff; border-radius: 10px; padding: 18px; box-shadow: 0 1px 4px rgba(0,0,0,.06); }
  section h2 { font-size: 15px; margin: 0 0 12px; }
  table { width: 100%; border-collapse: collapse; font-size: 13.5px; }
  th { text-align: left; color: #888; font-weight: 500; padding: 6px 8px; border-bottom: 1px solid #eee; }
  td { padding: 7px 8px; border-bottom: 1px solid #f3f3f3; }
  .empty { color: #aaa; font-size: 13.5px; padding: 8px; }
  .row { display: flex; gap: 10px; flex-wrap: wrap; align-items: end; }
  label { display: grid; gap: 4px; font-size: 13px; color: #666; }
  input, select { padding: 8px 10px; border: 1px solid #ddd; border-radius: 6px; font-size: 14px; min-width: 160px; }
  button { padding: 9px 18px; border: 0; border-radius: 6px; background: #3a7bd5; color: #fff; font-size: 14px; cursor: pointer; }
  button:hover { background: #2f6ab8; }
  button.danger { background: #d64545; }
  .msg { font-size: 13px; margin-top: 10px; }
  .ok { color: #2e9e5b; } .err { color: #d64545; }
  #login { max-width: 380px; margin: 80px auto; }
  .hidden { display: none; }
  code { background: #f0f2f5; padding: 1px 6px; border-radius: 4px; font-size: 12.5px; }
</style>
</head>
<body>
<header><span class="dot"></span><h1>DeskPing 网关管理</h1><span id="ver" style="color:#9fb3cc;font-size:13px"></span></header>

<div id="login" class="card">
  <h2 style="margin-top:0">管理员登录</h2>
  <label>adminKey<input id="key" type="password" placeholder="config.json 中的 adminKey"></label>
  <div style="margin-top:14px"><button onclick="login()">登录</button></div>
  <div id="loginMsg" class="msg err"></div>
</div>

<main id="app" class="hidden">
  <div class="cards">
    <div class="card"><div class="num" id="onlineNum">-</div><div class="label">在线 agent</div></div>
    <div class="card"><div class="num" id="queueNum">-</div><div class="label">排队通知</div></div>
    <div class="card"><div class="num" id="userNum">-</div><div class="label">有排队的用户</div></div>
  </div>

  <section>
    <h2>在线 agent</h2>
    <div id="agents"></div>
  </section>

  <section>
    <h2>发送测试通知</h2>
    <div class="row">
      <label>收件人用户名<input id="tUser" placeholder="如 zhangsan"></label>
      <label>标题<input id="tTitle" value="DeskPing 测试通知"></label>
      <label>正文<input id="tBody" value="看到弹窗说明链路正常"></label>
      <label>级别<select id="tLevel"><option value="info">info</option><option value="success" selected>success</option><option value="warning">warning</option><option value="error">error</option></select></label>
      <button onclick="sendTest()">发送</button>
    </div>
    <div id="testMsg" class="msg"></div>
  </section>

  <section>
    <h2>队列（离线未送达）</h2>
    <div id="queue"></div>
  </section>

  <section>
    <h2>地址迁移</h2>
    <p style="color:#888;font-size:13px;margin:0 0 12px">服务器换主机名/端口时，先在新地址起好网关，再在此下发迁移指令，在线 agent 自动更新配置重连。</p>
    <div class="row">
      <label>新主机名<input id="mHost" placeholder="deskping2.公司域名"></label>
      <label>新端口<input id="mPort" type="number" value="8443"></label>
      <button class="danger" onclick="migrate()">下发迁移指令</button>
    </div>
    <div id="migMsg" class="msg"></div>
  </section>

  <section>
    <h2>审计日志（最近 50 条）</h2>
    <div id="audit"></div>
  </section>
</main>

<script>
let KEY = sessionStorage.getItem('deskpingAdminKey') || '';
async function api(path, opts) {
  const res = await fetch(path, Object.assign({}, opts, {
    headers: Object.assign({ 'content-type': 'application/json', 'x-admin-key': KEY }, (opts && opts.headers) || {})
  }));
  if (res.status === 401) throw new Error('unauthorized');
  return res.json();
}
async function login() {
  KEY = document.getElementById('key').value.trim();
  try {
    await api('/api/v1/admin/overview');
    sessionStorage.setItem('deskpingAdminKey', KEY);
    showApp();
  } catch (e) {
    document.getElementById('loginMsg').textContent = 'adminKey 不正确';
  }
}
function showApp() {
  document.getElementById('login').classList.add('hidden');
  document.getElementById('app').classList.remove('hidden');
  refresh();
  setInterval(refresh, 5000);
}
function esc(s) { return String(s == null ? '' : s).replace(/[&<>"]/g, c => ({'&':'&amp;','<':'&lt;','>':'&gt;','"':'&quot;'}[c])); }
function fmtTime(ts) { const d = new Date(ts); return d.toLocaleString('zh-CN', { hour12: false }); }
async function refresh() {
  try {
    const o = await api('/api/v1/admin/overview');
    document.getElementById('onlineNum').textContent = o.agents.length;
    document.getElementById('queueNum').textContent = o.queue.reduce((a, q) => a + q.count, 0);
    document.getElementById('userNum').textContent = o.queue.length;
    document.getElementById('ver').textContent = o.tls ? 'HTTPS/WSS' : 'HTTP/WS（开发模式）';
    document.getElementById('agents').innerHTML = o.agents.length
      ? '<table><tr><th>用户名</th><th>机器名</th><th>IP</th><th>平台</th><th>agent 版本</th><th>连接时间</th></tr>' +
        o.agents.map(a => '<tr><td>' + esc(a.username) + '</td><td>' + esc(a.machine) + '</td><td>' + esc(a.ip) + '</td><td>' + esc(a.platform) + '</td><td>' + esc(a.agentVersion) + '</td><td>' + fmtTime(a.connectedAt) + '</td></tr>').join('') + '</table>'
      : '<div class="empty">暂无在线 agent</div>';
    document.getElementById('queue').innerHTML = o.queue.length
      ? '<table><tr><th>用户名</th><th>排队条数</th><th>最早一条</th></tr>' +
        o.queue.map(q => '<tr><td>' + esc(q.receiver) + '</td><td>' + q.count + '</td><td>' + fmtTime(q.oldest) + '</td></tr>').join('') + '</table>'
      : '<div class="empty">队列为空，全部送达</div>';
    document.getElementById('audit').innerHTML = o.audit.length
      ? '<table><tr><th>时间</th><th>事件</th><th>详情</th></tr>' +
        o.audit.map(a => '<tr><td>' + fmtTime(a.ts) + '</td><td><code>' + esc(a.event) + '</code></td><td>' + esc(a.detail) + '</td></tr>').join('') + '</table>'
      : '<div class="empty">暂无日志</div>';
  } catch (e) { /* 保持页面，下个周期重试 */ }
}
async function sendTest() {
  const el = document.getElementById('testMsg');
  try {
    const r = await api('/api/v1/admin/test-notify', { method: 'POST', body: JSON.stringify({
      receiverUid: document.getElementById('tUser').value.trim(),
      title: document.getElementById('tTitle').value,
      body: document.getElementById('tBody').value,
      level: document.getElementById('tLevel').value
    })});
    el.className = 'msg ok'; el.textContent = r.online ? '已发送，对方在线应立即弹窗' : '已入队，对方上线后补推';
    refresh();
  } catch (e) { el.className = 'msg err'; el.textContent = '发送失败：' + e.message; }
}
async function migrate() {
  const el = document.getElementById('migMsg');
  const host = document.getElementById('mHost').value.trim();
  const port = Number(document.getElementById('mPort').value);
  if (!host || !port) { el.className = 'msg err'; el.textContent = '请填写新主机名和端口'; return; }
  if (!confirm('确认向全部在线 agent 下发迁移指令到 ' + host + ':' + port + '？')) return;
  try {
    const r = await api('/api/v1/admin/migrate', { method: 'POST', body: JSON.stringify({ host, port }) });
    el.className = 'msg ok'; el.textContent = '已下发给 ' + r.sent + ' 个在线 agent';
  } catch (e) { el.className = 'msg err'; el.textContent = '下发失败：' + e.message; }
}
if (KEY) { api('/api/v1/admin/overview').then(showApp).catch(() => {}); }
</script>
</body>
</html>`;
