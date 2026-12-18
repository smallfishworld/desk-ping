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
  main, section { min-width: 0; }
  #agents, #history, #queue, #audit { max-height: 60vh; overflow: auto; }
  td { overflow-wrap: anywhere; }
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
  <label>密码<input id="key" type="password" placeholder="首次启动见 data/管理员初始密码.txt"></label>
  <div style="margin-top:14px"><button onclick="login()">登录</button></div>
  <div id="loginMsg" class="msg err"></div>
</div>

<div id="changePw" class="card hidden" style="max-width:380px;margin:80px auto">
  <h2 style="margin-top:0">修改管理员密码</h2>
  <p style="color:#888;font-size:13px">首次登录必须修改初始密码，修改后初始密码文件自动删除。</p>
  <label>新密码（至少 8 位）<input id="newPw" type="password"></label>
  <label style="margin-top:10px">再次输入<input id="newPw2" type="password"></label>
  <div style="margin-top:14px"><button onclick="changePassword()">确认修改</button></div>
  <div id="changeMsg" class="msg err"></div>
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
    <h2>推送记录</h2>
    <div class="row" style="margin-bottom:12px">
      <label>用户名过滤<input id="hUser" placeholder="留空查全部"></label>
      <label>状态<select id="hStatus"><option value="">全部</option><option value="delivered">已送达</option><option value="queued">排队中</option><option value="expired">已过期</option><option value="suppressed">已抑制</option></select></label>
      <button onclick="loadHistory()">查询</button>
    </div>
    <div id="history"></div>
  </section>

  <section>
    <h2>实时日志 <span id="logState" style="color:#2e9e5b;font-size:12px">● 实时</span></h2>
    <div class="row" style="margin-bottom:10px">
      <button id="logPauseBtn" onclick="toggleLogPause()">暂停滚动</button>
      <span style="color:#888;font-size:13px">日志按天保存在服务器 data/logs/ 目录</span>
    </div>
    <pre id="logView" style="background:#141a24;color:#c9d4e3;border-radius:8px;padding:12px;height:300px;overflow:auto;font-size:12.5px;line-height:1.55;margin:0;white-space:pre-wrap"></pre>
  </section>

  <section id="policy">
    <h2>客户端通知设置</h2>
    <p class="msg">只适用于已启用远程通知设置且固定网关指纹的 Windows 客户端。关闭发布可恢复客户端默认。</p>
    <form id="policyForm" class="row">
      <label>发布更新 <input id="policyEnabled" type="checkbox"></label>
      <label>普通弹窗秒数<input id="policyDuration" type="number" min="3" max="60" step="1" value="8"></label>
      <label>提示音<input id="policySound" type="checkbox"></label>
      <button id="policySave" type="submit" disabled>保存并推送</button>
    </form>
    <div id="policyStatus" class="msg" aria-live="polite"></div>
    <div id="policyMessage" class="msg" aria-live="polite"></div>
  </section>

  <section>
    <h2>自动清理设置</h2>
    <div class="row">
      <label>日志保留天数<input id="logDays" type="number" min="0"></label>
      <label>推送记录保留天数<input id="histDays" type="number" min="0"></label>
      <label style="display:flex;align-items:center;gap:6px;padding-bottom:9px"><input id="suppressSuccess" type="checkbox" style="min-width:0">评审成功无缺陷不弹窗</label>
      <button onclick="saveSettings()">保存并立即清理</button>
    </div>
    <div id="setMsg" class="msg"></div>
    <p style="color:#888;font-size:13px;margin:8px 0 0">0 表示不自动清理。保存后立即执行一次清理，之后每小时自动检查。</p>
  </section>

  <section>
    <h2>审计日志（最近 50 条）</h2>
    <div id="audit"></div>
  </section>
</main>

<script>
let TOKEN = sessionStorage.getItem('deskpingToken') || '';
async function api(path, opts) {
  const res = await fetch(path, Object.assign({}, opts, {
    headers: Object.assign({ 'content-type': 'application/json', 'authorization': 'Bearer ' + TOKEN }, (opts && opts.headers) || {})
  }));
  if (res.status === 401) throw new Error('unauthorized');
  const result = await res.json();
  if (!res.ok) throw new Error(result.error || ('HTTP ' + res.status));
  return result;
}
async function login() {
  const el = document.getElementById('loginMsg');
  try {
    const res = await fetch('/api/v1/admin/login', { method: 'POST', headers: { 'content-type': 'application/json' },
      body: JSON.stringify({ password: document.getElementById('key').value }) });
    if (!res.ok) throw new Error('密码不正确');
    const r = await res.json();
    TOKEN = r.token;
    sessionStorage.setItem('deskpingToken', TOKEN);
    document.getElementById('login').classList.add('hidden');
    if (r.mustChange) document.getElementById('changePw').classList.remove('hidden');
    else showApp();
  } catch (e) { el.textContent = e.message; }
}
async function changePassword() {
  const el = document.getElementById('changeMsg');
  const pw = document.getElementById('newPw').value;
  if (pw.length < 8) { el.textContent = '新密码至少 8 位'; return; }
  if (pw !== document.getElementById('newPw2').value) { el.textContent = '两次输入不一致'; return; }
  try {
    await api('/api/v1/admin/change-password', { method: 'POST', body: JSON.stringify({ newPassword: pw }) });
    document.getElementById('changePw').classList.add('hidden');
    showApp();
  } catch (e) { el.textContent = '修改失败：' + e.message; }
}
let policyEditable = false;
const policyElement = (id) => document.getElementById(id);
async function loadPolicy(fill = false) {
  try {
    const r = await api('/api/v1/admin/notification-policy');
    const el = policyElement('policyStatus');
    el.textContent = '版本 ' + r.revision + '，' + (r.preferences ? '发布中' : '使用客户端默认') +
      '。在线已应用 ' + r.appliedOnline + ' / ' + r.supportedOnline + ' 台';
    if (fill || !policyEditable) {
      policyElement('policyEnabled').checked = !!r.preferences;
      policyElement('policyDuration').value = r.preferences ? r.preferences.durationSec : 8;
      policyElement('policySound').checked = !!(r.preferences && r.preferences.sound);
    }
    policyEditable = true;
    policyElement('policySave').disabled = false;
  } catch (err) {
    policyEditable = false;
    policyElement('policySave').disabled = true;
    policyElement('policyStatus').textContent = err.message;
  }
}
policyElement('policyForm').addEventListener('submit', async (ev) => {
  ev.preventDefault();
  const message = policyElement('policyMessage');
  const save = policyElement('policySave');
  save.disabled = true;
  message.textContent = '';
  try {
    const body = policyElement('policyEnabled').checked ? {
      durationSec: Number(policyElement('policyDuration').value), sound: policyElement('policySound').checked
    } : null;
    await api('/api/v1/admin/notification-policy', { method: 'POST', body: JSON.stringify(body) });
    message.textContent = '已保存，等待客户端确认。';
    await loadPolicy(true);
  } catch (err) {
    message.textContent = '未保存：' + err.message;
    save.disabled = !policyEditable;
  }
});
function showApp() {
  document.getElementById('app').classList.remove('hidden');
  refresh(); loadHistory(); loadSettings(); startLogStream(); loadPolicy(true);
  setInterval(() => { refresh(); loadPolicy(false); }, 5000);
}
function esc(s) { return String(s == null ? '' : s).replace(/[&<>"]/g, c => ({'&':'&amp;','<':'&lt;','>':'&gt;','"':'&quot;'}[c])); }
function fmtTime(ts) { return new Date(ts).toLocaleString('zh-CN', { hour12: false }); }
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
  } catch (e) { /* 下个周期重试 */ }
}
async function loadHistory() {
  try {
    const q = new URLSearchParams();
    const u = document.getElementById('hUser').value.trim();
    const st = document.getElementById('hStatus').value;
    if (u) q.set('receiver', u);
    if (st) q.set('status', st);
    q.set('limit', '100');
    const r = await api('/api/v1/admin/history?' + q.toString());
    const statusText = { delivered: '<span style="color:#2e9e5b">已送达</span>', queued: '<span style="color:#e8a13a">排队中</span>', expired: '<span style="color:#d64545">已过期</span>', suppressed: '<span style="color:#999">已抑制</span>' };
    document.getElementById('history').innerHTML = r.history.length
      ? '<table><tr><th>时间</th><th>收件人</th><th>来源</th><th>标题</th><th>级别</th><th>状态</th><th>送达时间</th></tr>' +
        r.history.map(h => '<tr><td>' + fmtTime(h.createdAt) + '</td><td>' + esc(h.receiver) + '</td><td>' + esc(h.app) + '</td><td>' + esc(h.title) + '</td><td>' + esc(h.level) + '</td><td>' + (statusText[h.status] || esc(h.status)) + '</td><td>' + (h.deliveredAt ? fmtTime(h.deliveredAt) : '-') + '</td></tr>').join('') + '</table>'
      : '<div class="empty">暂无推送记录</div>';
  } catch (e) { /* ignore */ }
}
let logPaused = false;
function toggleLogPause() {
  logPaused = !logPaused;
  document.getElementById('logPauseBtn').textContent = logPaused ? '恢复滚动' : '暂停滚动';
  document.getElementById('logState').textContent = logPaused ? '● 已暂停' : '● 实时';
  document.getElementById('logState').style.color = logPaused ? '#e8a13a' : '#2e9e5b';
}
function startLogStream() {
  const view = document.getElementById('logView');
  const es = new EventSource('/api/v1/admin/logs/stream?token=' + encodeURIComponent(TOKEN));
  es.onopen = () => { if (!logPaused) document.getElementById('logState').textContent = '● 实时'; };
  es.onmessage = (ev) => {
    const e = JSON.parse(ev.data);
    const line = document.createElement('div');
    line.textContent = fmtTime(e.ts) + ' [' + e.level.toUpperCase() + '] ' + e.text;
    if (e.level === 'warn') line.style.color = '#e8c37a';
    if (e.level === 'error') line.style.color = '#f08a8a';
    view.appendChild(line);
    while (view.childNodes.length > 500) view.removeChild(view.firstChild);
    if (!logPaused) view.scrollTop = view.scrollHeight;
  };
  es.onerror = () => { document.getElementById('logState').textContent = '● 重连中'; };
}
async function loadSettings() {
  try {
    const s = await api('/api/v1/admin/settings');
    document.getElementById('logDays').value = s.logRetentionDays;
    document.getElementById('histDays').value = s.historyRetentionDays;
    document.getElementById('suppressSuccess').checked = Boolean(s.suppressSuccess);
  } catch (e) { /* ignore */ }
}
async function saveSettings() {
  const el = document.getElementById('setMsg');
  try {
    const r = await api('/api/v1/admin/settings', { method: 'POST', body: JSON.stringify({
      logRetentionDays: Number(document.getElementById('logDays').value),
      historyRetentionDays: Number(document.getElementById('histDays').value),
      suppressSuccess: document.getElementById('suppressSuccess').checked
    })});
    el.className = 'msg ok';
    el.textContent = '已保存：日志保留 ' + r.logRetentionDays + ' 天，推送记录保留 ' + r.historyRetentionDays + ' 天，清理已执行';
    loadHistory();
  } catch (e) { el.className = 'msg err'; el.textContent = '保存失败：' + e.message; }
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
    refresh(); loadHistory();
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
if (TOKEN) {
  api('/api/v1/admin/overview').then(() => {
    document.getElementById('login').classList.add('hidden');
    showApp();
  }).catch(() => { sessionStorage.removeItem('deskpingToken'); TOKEN = ''; });
}
</script>
</body>
</html>`;
