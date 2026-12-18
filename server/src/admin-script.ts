export const ADMIN_JS = String.raw`
(() => {
  'use strict';
  const byId = id => document.getElementById(id);
  const REQUEST_TIMEOUT = 12000;
  const STORE_KEY = 'deskpingToken';
  const plainHttp = window.location?.protocol === 'http:';
  let token = '';
  let timer = null;
  let events = null;
  let logsPaused = false;
  let policyLoaded = false;
  let appActive = false;
  let refreshing = false;
  let historyRequest = null;
  let historySequence = 0;
  let historyQuery = '';
  let historyRenderKey = '';
  let historyUpdated = '';

  function status(id, text, tone = 'info') {
    const el = byId(id);
    el.className = 'msg' + (id === 'overviewMsg' ? ' console-status' : '') + ' ' + tone;
    el.textContent = text;
  }

  function storedToken() {
    try { return window.sessionStorage.getItem(STORE_KEY) || ''; }
    catch (_) { return ''; }
  }

  function storeToken(value) {
    try {
      if (value) window.sessionStorage.setItem(STORE_KEY, value);
      else window.sessionStorage.removeItem(STORE_KEY);
    } catch (_) { /* This browser permits an in-memory session only. */ }
  }

  async function api(path, options = {}) {
    const current = options.token === undefined ? token : options.token;
    const auth = options.auth !== false;
    const controller = new AbortController();
    const cancel = () => controller.abort();
    if (options.signal?.aborted) cancel();
    else options.signal?.addEventListener('abort', cancel, { once: true });
    const timeout = setTimeout(() => controller.abort(), REQUEST_TIMEOUT);
    try {
      const headers = {};
      if (auth && current) headers.authorization = 'Bearer ' + current;
      if (options.body !== undefined) headers['content-type'] = 'application/json';
      const response = await fetch('/api/v1/admin/' + path, {
        method: options.method || 'GET', body: options.body === undefined ? undefined : JSON.stringify(options.body),
        credentials: 'same-origin', cache: 'no-store', signal: controller.signal, headers
      });
      let result = {};
      try { result = await response.json(); }
      catch (_) {
        if (controller.signal.aborted) throw _;
        if (response.ok) throw new Error('收到无法识别的网关响应，请确认打开的是 DeskPing 网关地址。');
      }
      if (controller.signal.aborted) throw new Error('request aborted');
      if (!response.ok) {
        const failure = new Error(result && typeof result.error === 'string' ? result.error : '网关返回 HTTP ' + response.status);
        failure.status = response.status;
        if (auth && current && current === token && response.status === 401 && options.expire !== false) {
          clearSession('登录已失效，请重新输入管理员密码。');
        }
        throw failure;
      }
      return result;
    } catch (error) {
      if (controller.signal.aborted) throw new Error('网关响应超时。请确认地址和网络后重试。');
      if (error instanceof TypeError) throw new Error('未能连接网关，请核对地址、HTTPS 证书及网络连接。');
      throw error;
    } finally {
      clearTimeout(timeout);
      options.signal?.removeEventListener('abort', cancel);
    }
  }

  function show(view) {
    byId('entry').hidden = view === 'app';
    byId('login').hidden = view !== 'login';
    byId('changePw').hidden = view !== 'change';
    byId('app').hidden = view !== 'app';
    byId('dashboardBar').hidden = view !== 'app';
    if (view === 'login') {
      byId('loginFields').disabled = false;
      byId('key').focus();
    }
    if (view === 'change') {
      byId('changeFields').disabled = false;
      byId('newPw').focus();
    }
    if (view === 'app') byId('appTitle').focus();
    else byId('ver').hidden = true;
  }

  function stopDashboard() {
    appActive = false;
    if (timer !== null) { clearInterval(timer); timer = null; }
    if (events !== null) { events.close(); events = null; }
    policyLoaded = false;
    logsPaused = false;
    historySequence++;
    historyRequest?.abort();
    historyRequest = null;
    historyQuery = '';
    historyRenderKey = '';
    historyUpdated = '';
    byId('hUser').value = '';
    byId('hStatus').value = '';
    byId('historyFreshness').textContent = '尚未更新';
    byId('logPauseBtn').textContent = '暂停滚动';
    byId('logView').textContent = '';
    for (const id of ['overviewMsg','historyMsg','policyMessage','testMsg','migMsg','setMsg','agents','queue','history','audit']) {
      byId(id).textContent = '';
    }
  }

  function clearSession(message = '') {
    token = '';
    storeToken('');
    byId('key').value = '';
    byId('newPw').value = '';
    byId('newPw2').value = '';
    stopDashboard();
    show('login');
    status('loginMsg', message);
  }

  async function login(ev) {
    ev.preventDefault();
    const fields = byId('loginFields');
    if (fields.disabled) return;
    const password = byId('key').value;
    if (!password) { status('loginMsg', '请输入管理员密码。', 'err'); return; }
    fields.disabled = true;
    byId('loginForm').setAttribute('aria-busy', 'true');
    byId('loginButton').textContent = '正在登录…';
    status('loginMsg', '正在向网关验证密码…');
    try {
      const result = await api('login', { method: 'POST', auth: false, body: { password } });
      if (!result || typeof result.token !== 'string' || !result.token || typeof result.mustChange !== 'boolean') {
        throw new Error('登录响应无效，请确认打开的是 DeskPing 网关地址。');
      }
      token = result.token;
      storeToken(token);
      byId('key').value = '';
      status('loginMsg', '');
      if (result.mustChange) {
        status('changeMsg', '初始密码已验证，请设置新的管理员密码。');
        show('change');
      } else {
        enterDashboard();
      }
    } catch (error) {
      byId('key').value = '';
      status('loginMsg', error.message || '登录失败。', 'err');
    } finally {
      fields.disabled = false;
      byId('loginForm').setAttribute('aria-busy', 'false');
      byId('loginButton').textContent = '登录';
      if (!byId('login').hidden) byId('key').focus();
    }
  }

  async function change(ev) {
    ev.preventDefault();
    const fields = byId('changeFields');
    if (fields.disabled) return;
    const password = byId('newPw').value;
    if (password.length < 8 || password !== byId('newPw2').value) {
      status('changeMsg', password.length < 8 ? '密码至少需要 8 位。' : '两次密码不一致。', 'err');
      return;
    }
    fields.disabled = true;
    byId('changeForm').setAttribute('aria-busy', 'true');
    byId('changeButton').textContent = '正在保存…';
    status('changeMsg', '正在更新管理员密码…');
    try {
      await api('change-password', { method: 'POST', body: { newPassword: password } });
      byId('newPw').value = '';
      byId('newPw2').value = '';
      enterDashboard();
    } catch (error) {
      status('changeMsg', error.message || '密码修改失败。', 'err');
    } finally {
      fields.disabled = false;
      byId('changeForm').setAttribute('aria-busy', 'false');
      byId('changeButton').textContent = '保存并进入控制台';
    }
  }

  async function restore() {
    token = storedToken();
    if (!token) { show('login'); status('loginMsg', ''); return; }
    status('loginMsg', '正在检查上次的登录状态…');
    try {
      const result = await api('session', { expire: false });
      if (!result || typeof result.mustChange !== 'boolean') throw new Error('会话响应无效。');
      if (result.mustChange) {
        status('changeMsg', '已恢复登录，请继续设置新密码。');
        show('change');
      } else {
        enterDashboard();
      }
    } catch (error) {
      clearSession(error.status === 401 ? '上次登录已失效，请重新登录。' : (error.message || '无法恢复登录。'));
    }
  }

  function signOut() {
    const previous = token;
    clearSession('已退出登录。');
    if (previous) api('logout', { method: 'POST', token: previous, expire: false }).catch(() => {});
  }

  function datetime(value) {
    return value ? new Date(value).toLocaleString('zh-CN', { hour12: false }) : '—';
  }

  function viewAnchor(root, scrollTop) {
    if (scrollTop < 1) return null;
    const edge = root.getBoundingClientRect().top + (root.querySelector('thead')?.offsetHeight || 0);
    for (const row of root.querySelectorAll('tbody tr[data-history-id]')) {
      const rect = row.getBoundingClientRect();
      if (rect.bottom > edge) return { id: row.dataset.historyId, top: rect.top };
    }
    return null;
  }

  function table(id, columns, rows, empty, keys) {
    const root = byId(id);
    const { scrollTop, scrollLeft } = root;
    const anchor = keys && viewAnchor(root, scrollTop);
    if (!rows.length) {
      const node = document.createElement('p');
      node.className = 'empty';
      node.textContent = empty;
      root.replaceChildren(node);
      return;
    }
    const element = document.createElement('table');
    element.setAttribute('aria-labelledby', id + 'Title');
    const head = document.createElement('thead');
    const headings = document.createElement('tr');
    columns.forEach(title => {
      const cell = document.createElement('th'); cell.scope = 'col'; cell.textContent = title; headings.appendChild(cell);
    });
    head.appendChild(headings);
    element.appendChild(head);
    const body = document.createElement('tbody');
    let anchoredRow = null;
    rows.forEach((values, index) => {
      const row = document.createElement('tr');
      if (keys && keys[index]) {
        row.dataset.historyId = keys[index];
        if (anchor && anchor.id === keys[index]) anchoredRow = row;
      }
      values.forEach(value => {
        const cell = document.createElement('td');
        if (value && typeof value === 'object' && typeof value.label === 'string') {
          const badge = document.createElement('span');
          badge.className = 'table-badge ' + (['good','waiting','quiet'].includes(value.tone) ? value.tone : 'quiet');
          badge.textContent = value.label;
          cell.appendChild(badge);
        } else {
          cell.textContent = value == null ? '—' : String(value);
        }
        row.appendChild(cell);
      });
      body.appendChild(row);
    });
    element.appendChild(body);
    root.replaceChildren(element);
    root.scrollTop = scrollTop;
    root.scrollLeft = scrollLeft;
    if (anchoredRow) root.scrollTop += anchoredRow.getBoundingClientRect().top - anchor.top;
  }

  async function refresh() {
    if (!appActive || refreshing) return;
    refreshing = true;
    try {
      const overview = await api('overview');
      if (!appActive) return;
      byId('onlineNum').textContent = overview.agents.length;
      byId('queueNum').textContent = overview.queue.reduce((sum, row) => sum + row.count, 0);
      byId('userNum').textContent = overview.queue.length;
      byId('ver').textContent = overview.tls ? 'HTTPS / WSS' : 'HTTP / WS · 未加密';
      byId('ver').hidden = false;
      table('agents', ['账号','设备','连接时间','IP','平台','版本','通知设置'], overview.agents.map(a => [
        a.username,a.machine,datetime(a.connectedAt),a.ip,a.platform,a.agentVersion,a.supportsPolicy ? (a.policyApplied ? {label:'已应用',tone:'good'} : {label:'等待确认',tone:'waiting'}) : {label:'本地',tone:'quiet'}
      ]), '暂无在线客户端。');
      table('queue', ['账号','待投递','最早一条'], overview.queue.map(q => [q.receiver,q.count,datetime(q.oldest)]), '暂无等待投递的通知。');
      table('audit', ['时间','事件','详情'], overview.audit.map(a => [datetime(a.ts),a.event,a.detail]), '暂无审计日志。');
      status('overviewMsg', '');
    } catch (e) {
      if (appActive) status('overviewMsg', '无法刷新网关状态：' + e.message,'err');
    } finally {
      refreshing = false;
    }
  }

  function applyHistoryFilters() {
    const q = new URLSearchParams();
    const receiver = byId('hUser').value.trim();
    const state = byId('hStatus').value;
    if (receiver) q.set('receiver', receiver);
    if (state) q.set('status', state);
    const next = q.toString();
    if (historyQuery !== next) {
      historyQuery = next;
      historyRenderKey = '';
      historyUpdated = '';
      table('history', [], [], '正在查询当前筛选…');
      byId('historyFreshness').textContent = '尚未更新';
    }
    return history(true);
  }

  async function history(manual = false) {
    if (!appActive || (!manual && historyRequest)) return;
    const sequence = ++historySequence;
    historyRequest?.abort();
    const controller = new AbortController();
    historyRequest = controller;
    const isCurrent = () => appActive && historySequence === sequence && !controller.signal.aborted;
    const freshness = byId('historyFreshness');
    const q = new URLSearchParams(historyQuery);
    q.set('limit', '100');
    if (manual) {
      status('historyMsg', '');
      freshness.textContent = historyUpdated ? '刷新中 · 上次 ' + historyUpdated : '正在查询…';
    }
    try {
      const result = await api('history?' + q, { signal: controller.signal });
      if (!isCurrent()) return;
      const names = new Map([['delivered','已送达'],['queued','待投递'],['expired','已过期'],['suppressed','已抑制']]);
      const keys = result.history.map(h => String(h.id || ''));
      const rows = result.history.map(h => [
        datetime(h.createdAt),{label:names.get(h.status) || h.status,tone:h.status==='delivered'?'good':h.status==='queued'?'waiting':'quiet'},h.title,h.receiver,h.app,h.level,datetime(h.deliveredAt)
      ]);
      const renderKey = JSON.stringify([keys, rows]);
      if (renderKey !== historyRenderKey) {
        table('history', ['时间','状态','通知','收件账号','来源','级别','送达时间'], rows, '没有匹配的投递记录。', keys);
        historyRenderKey = renderKey;
      }
      historyUpdated = new Date().toLocaleTimeString('zh-CN', { hour12: false });
      freshness.textContent = '更新于 ' + historyUpdated;
      status('historyMsg', '');
    } catch (e) {
      if (!isCurrent()) return;
      freshness.textContent = historyUpdated ? '未更新 · 上次 ' + historyUpdated : '无法更新';
      if (!historyRenderKey) table('history', [], [], '未能读取记录，请刷新重试。');
      if (manual) status('historyMsg', e.message, 'err');
    } finally {
      if (historySequence === sequence) historyRequest = null;
    }
  }

  async function loadSettings() {
    try {
      const s = await api('settings');
      if (!appActive) return;
      byId('logDays').value = s.logRetentionDays;
      byId('histDays').value = s.historyRetentionDays;
      byId('suppressSuccess').checked = Boolean(s.suppressSuccess);
      byId('settingsSave').disabled = false;
    } catch (e) { if (appActive) status('setMsg', e.message, 'err'); }
  }

  async function loadPolicy(fill) {
    if (!appActive) return;
    try {
      const p = await api('notification-policy');
      if (!appActive) return;
      status('policyStatus', '版本 ' + p.revision + ' · ' + (p.preferences ? '发布中' : '使用本地默认') +
        ' · 在线已应用 ' + p.appliedOnline + ' / ' + p.supportedOnline + ' 台');
      if (fill || !policyLoaded) {
        byId('policyEnabled').checked = Boolean(p.preferences);
        byId('policyDuration').value = p.preferences ? p.preferences.durationSec : 8;
        byId('policySound').checked = Boolean(p.preferences && p.preferences.sound);
      }
      policyLoaded = true;
      if (byId('policyForm').dataset.busy !== 'true') byId('policySave').disabled = false;
    } catch (e) {
      if (!appActive) return;
      policyLoaded = false;
      byId('policySave').disabled = true;
      status('policyStatus', e.message, 'err');
    }
  }

  function startLogs() {
    const view = byId('logView');
    byId('logState').textContent = '连接中';
    if (typeof EventSource !== 'function') { byId('logState').textContent = '浏览器不支持实时日志'; return; }
    events = new EventSource('/api/v1/admin/logs/stream?token=' + encodeURIComponent(token));
    events.onopen = () => { byId('logState').textContent = logsPaused ? '已暂停滚动' : '实时'; };
    events.onerror = () => { byId('logState').textContent = '连接中断，正在重试'; };
    events.onmessage = ev => {
      let e;
      try { e = JSON.parse(ev.data); } catch (_) { return; }
      const line = document.createElement('div');
      line.textContent = datetime(e.ts) + ' [' + String(e.level).toUpperCase() + '] ' + e.text;
      if (e.level === 'warn' || e.level === 'error') line.className = e.level;
      view.appendChild(line);
      while (view.childNodes.length > 500) view.removeChild(view.firstChild);
      if (!logsPaused) view.scrollTop = view.scrollHeight;
    };
  }

  function enterDashboard() {
    if (appActive) return;
    appActive = true;
    byId('settingsSave').disabled = true;
    byId('policySave').disabled = true;
    show('app');
    refresh(); history(); loadSettings(); loadPolicy(true); startLogs();
    let ticks = 0;
    timer = setInterval(() => {
      refresh(); loadPolicy(false);
      if (++ticks % 3 === 0 && !document.hidden) history();
    }, 5000);
  }

  function bindForm(id, message, busy, submit) {
    const form = byId(id);
    form.addEventListener('submit', async ev => {
      ev.preventDefault();
      if (form.dataset.busy === 'true' || !appActive) return;
      const button = form.querySelector('button[type=submit]');
      if (button.disabled) return;
      form.dataset.busy = 'true';
      button.disabled = true;
      try {
        status(message, busy);
        const result = await submit();
        if (appActive && result !== undefined) status(message, result, result ? 'ok' : 'info');
      } catch (e) {
        if (appActive) status(message, e.message, 'err');
      } finally {
        form.dataset.busy = 'false';
        button.disabled = id === 'policyForm' && !policyLoaded;
      }
    });
  }

  if (typeof fetch !== 'function' || typeof AbortController !== 'function') {
    status('loginMsg', '这个浏览器不支持网关登录，请使用当前版 Chrome、Edge 或 Firefox。','err');
    return;
  }
  if (plainHttp) {
    byId('plainHttpNotice').hidden = false;
    byId('plainHttpSettings').hidden = false;
    byId('policyPanel').hidden = true;
    byId('migrationDetails').hidden = true;
  }
  byId('loginForm').addEventListener('submit', login);
  byId('changeForm').addEventListener('submit', change);
  byId('logout').addEventListener('click', signOut);
  byId('authLogout').addEventListener('click', signOut);
  byId('historyForm').addEventListener('submit', ev => { ev.preventDefault(); return applyHistoryFilters(); });
  byId('historyRefresh').addEventListener('click', () => history(true));
  byId('logPauseBtn').addEventListener('click', () => {
    logsPaused = !logsPaused;
    byId('logPauseBtn').textContent = logsPaused ? '恢复滚动' : '暂停滚动';
    byId('logState').textContent = logsPaused ? '已暂停滚动' : '实时';
    if (!logsPaused) byId('logView').scrollTop = byId('logView').scrollHeight;
  });
  bindForm('testForm', 'testMsg', '正在发送测试通知…', async () => {
    const result = await api('test-notify', {method:'POST',body:{
      receiverUid:byId('tUser').value.trim(),title:byId('tTitle').value,body:byId('tBody').value,url:byId('tUrl').value.trim() || undefined,level:byId('tLevel').value
    }});
    refresh(); history();
    return result.online ? '通知已提交，等待客户端确认。' : '已入队，收件人上线后补发。';
  });
  bindForm('settingsForm', 'setMsg', '正在保存并清理…', async () => {
    await api('settings', {method:'POST',body:{
      logRetentionDays:Number(byId('logDays').value),historyRetentionDays:Number(byId('histDays').value),
      suppressSuccess:byId('suppressSuccess').checked
    }});
    history();
    return '已保存，清理已执行。';
  });
  bindForm('migrateForm', 'migMsg', '正在准备迁移指令…', async () => {
    const host = byId('mHost').value.trim(), port = Number(byId('mPort').value);
    if (!host || !Number.isInteger(port) || port < 1 || port > 65535) throw new Error('请输入主机名和 1–65535 的整数端口。');
    if (!confirm('向所有在线客户端下发迁移指令到 ' + host + ':' + port + '？')) return '';
    const data = await api('migrate', {method:'POST',body:{ host, port }});
    return '已向 ' + data.sent + ' 个在线客户端下发迁移指令。';
  });
  bindForm('policyForm', 'policyMessage', '正在发布设置…', async () => {
    const preferences = byId('policyEnabled').checked ? {
      durationSec:Number(byId('policyDuration').value),sound:byId('policySound').checked
    } : null;
    await api('notification-policy', {method:'POST',body:preferences});
    await loadPolicy(true);
    return '已保存，等待客户端确认。';
  });
  restore();
})();
`;
