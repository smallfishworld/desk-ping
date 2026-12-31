export const ADMIN_JS = String.raw`
(() => {
  'use strict';
  const byId = id => document.getElementById(id);
  const queryAll = selector => (typeof document.querySelectorAll === 'function' ? [...document.querySelectorAll(selector)] : []);
  const REQUEST_TIMEOUT = 12000;
  const STORE_KEY = 'deskpingToken';
  let token = '';
  let timer = null;
  let events = null;
  let logsPaused = false;
  let appActive = false;
  let refreshing = false;
  let historyRequest = null;
  let historySequence = 0;
  let historyQuery = '';
  let historyRenderKey = '';
  let historyUpdated = '';
  let routingVersion = 0;
  let routingRenderKey = '';
  let currentApiPort = 3303;
  let currentAdminPort = 3304;
  let currentTestUser = 'test_user';
  let activeLang = 'curl';
  let activeView = 'overview';
  let inboxRenderKey = '';
  let inboxRequest = 0;
  let upgradeVersion = 0;
  let upgradeEnabled = false;
  let upgradePackagesKey = '';
  let upgradeReportsKey = '';
  let upgradeRequest = null;
  let upgradeUpdated = '';
  let upgradeFastTimer = null;
  let upgradeEventTimer = null;
  let upgradeBusy = false;

  function clearUpgradeTimers() {
    if (upgradeFastTimer !== null) { clearTimeout(upgradeFastTimer); upgradeFastTimer = null; }
    if (upgradeEventTimer !== null) { clearTimeout(upgradeEventTimer); upgradeEventTimer = null; }
  }

  function status(id, text, tone = 'info') {
    const el = byId(id);
    if (!el) return;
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

  function currentHost() {
    try { return (window.location && window.location.hostname) || '127.0.0.1'; }
    catch (_) { return '127.0.0.1'; }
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
      if (error instanceof TypeError) throw new Error('未能连接网关，请核对地址及网络连接。');
      throw error;
    } finally {
      clearTimeout(timeout);
      options.signal?.removeEventListener('abort', cancel);
    }
  }

  function switchView(name) {
    activeView = name;
    for (const btn of queryAll('[data-nav]')) {
      if (btn.dataset.nav === name) btn.setAttribute('aria-current', 'page');
      else btn.removeAttribute('aria-current');
    }
    for (const view of queryAll('.view[data-view]')) {
      view.hidden = view.dataset.view !== name;
    }
    if (name !== 'upgrade') clearUpgradeTimers();
    if (appActive && name === 'routing') {
      const details = byId('routingDetails');
      if (details) details.open = true;
      loadRouting();
    }
    if (appActive && name === 'api') {
      loadTestInbox();
    }
    if (appActive && name === 'history') {
      history();
    }
    if (appActive && name === 'upgrade') {
      loadUpgrades();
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
    if (view === 'app') {
      switchView('overview');
      byId('appTitle').focus();
    }
  }

  function stopDashboard() {
    appActive = false;
    hideKey();
    byId('senders').textContent = '';
    byId('senderMsg').textContent = '';
    if (timer !== null) { clearInterval(timer); timer = null; }
    if (events !== null) { events.close(); events = null; }
    logsPaused = false;
    routingVersion++;
    routingRenderKey = '';
    inboxRenderKey = '';
    inboxRequest++;
    byId('routingTrust').value = '';
    byId('discoveryForm').hidden = true;
    byId('discoverMsg').textContent = '';
    discoveryDirty = false;
    byId('routingForm').reset();
    byId('routingDetails').open = false;
    byId('routingControls').hidden = true;
    byId('routingTargets').hidden = false;
    byId('routingScopeHint').hidden = false;
    byId('routingUid').removeAttribute('aria-invalid');
    byId('routingState').textContent = '展开后读取受信路由状态。';
    const routingDialog = byId('routingConfirm');
    if (routingDialog.open) routingDialog.close('cancel');
    for (const id of ['routingLatest','routingReports','routingMsg','routingCopyMsg']) byId(id).textContent = '';

    historySequence++;
    historyRequest?.abort();
    historyRequest = null;
    historyQuery = '';
    historyRenderKey = '';
    historyUpdated = '';
    upgradeVersion++;
    upgradeRequest?.abort();
    upgradeRequest = null;
    clearUpgradeTimers();
    upgradeEnabled = false;
    upgradePackagesKey = '';
    upgradeReportsKey = '';
    upgradeUpdated = '';
    upgradeBusy = false;
    const upgradeFreshness = byId('upgradeFreshness');
    if (upgradeFreshness) upgradeFreshness.textContent = '尚未更新';
    byId('upgradeUploadForm')?.reset();
    byId('upgradePublishForm')?.reset();
    byId('upgradeTargets').hidden = false;
    byId('upgradeScopeHint').hidden = false;
    byId('upgradeUid').removeAttribute('aria-invalid');
    const upgradeDialog = byId('upgradeConfirm');
    if (upgradeDialog?.open) upgradeDialog.close('cancel');
    for (const id of ['upgradeState','upgradeActive']) {
      const el = byId(id);
      if (el) el.textContent = '';
    }
    for (const id of ['upgradePackages','upgradeReports','upgradeUploadMsg','upgradePublishMsg']) {
      const el = byId(id);
      if (el) el.textContent = '';
    }
    byId('hUser').value = '';
    byId('hStatus').value = '';
    byId('historyFreshness').textContent = '尚未更新';
    byId('logPauseBtn').textContent = '暂停滚动';
    byId('logView').textContent = '';
    const probeKey = byId('probeApiKey');
    if (probeKey) probeKey.value = '';
    for (const id of ['overviewMsg','historyMsg','testMsg','setMsg','agents','queue','history','audit','testInbox','testInboxMsg','probeMsg','testUserMsg','apiCopyMsg']) {
      const el = byId(id);
      if (el) el.textContent = '';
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
    if (scrollTop < 1 || typeof root.getBoundingClientRect !== 'function') return null;
    const edge = root.getBoundingClientRect().top + (root.querySelector('thead')?.offsetHeight || 0);
    for (const row of root.querySelectorAll('tbody tr[data-history-id]')) {
      const rect = row.getBoundingClientRect();
      if (rect.bottom > edge) return { id: row.dataset.historyId, top: rect.top };
    }
    return null;
  }

  function table(id, columns, rows, empty, keys) {
    const root = byId(id);
    if (!root) return;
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
          badge.className = 'table-badge ' + (['good','waiting','warn','err','quiet'].includes(value.tone) ? value.tone : 'quiet');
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
      table('agents', ['账号','设备','连接时间','IP','平台/架构','版本'], overview.agents.map(a => [
        a.username,
        a.machine,
        datetime(a.connectedAt),
        a.ip,
        a.arch ? (a.platform + ' / ' + a.arch) : a.platform,
        a.enrolled ? (a.agentVersion + ' · 已登记') : a.agentVersion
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
      const names = new Map([['delivered','已送达'],['queued','待投递'],['expired','已过期'],['oversize','超出大小限制'],['suppressed','已抑制']]);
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

  function hideKey() {
    byId('senderKey').value = '';
    byId('keyBox').hidden = true;
  }

  let changingSender = false;
  async function changeSender(id, action) {
    if (changingSender || !appActive) return;
    if (action === 'rotate' && !window.confirm('确定重置 ' + id + ' 的密钥？旧密钥立即失效。')) return;
    if (action === 'disable' && !window.confirm('确定停用 ' + id + '？')) return;
    const session = token;
    changingSender = true;
    hideKey();
    try {
      const result = await api('apps', { method:'POST', body:{ id, action } });
      if (!appActive || session !== token) return;
      renderSenders(result.apps);
      if (result.key) {
        byId('senderKey').value = result.key;
        byId('keyBox').hidden = false;
        byId('senderKey').focus();
      }
      status('senderMsg', id + ' 已更新', 'ok');
      byId('senderId').value = '';
    } catch (e) {
      if (appActive && session === token) status('senderMsg', e.message, 'err');
    } finally { changingSender = false; }
  }

  function renderSenders(apps) {
    const root = byId('senders');
    root.textContent = '';
    if (!apps.length) {
      const p = document.createElement('p');
      p.className = 'empty';
      p.textContent = '暂无应用，创建后可获得调用 API 的 X-API-Key。';
      root.appendChild(p);
      return;
    }
    for (const app of apps) {
      const row = document.createElement('div');
      row.className = 'sender-row';
      const left = document.createElement('div');
      const title = document.createElement('strong');
      title.textContent = app.id + ' ';
      const badge = document.createElement('span');
      badge.className = 'table-badge ' + (app.enabled ? 'good' : 'quiet');
      badge.textContent = app.enabled ? '已启用' : '已停用';
      left.appendChild(title);
      left.appendChild(badge);
      row.appendChild(left);
      const actions = document.createElement('div');
      actions.className = 'sender-actions';
      for (const [action, name] of [['rotate','重置密钥'],app.enabled ? ['disable','停用'] : ['enable','启用']]) {
        const button = document.createElement('button');
        button.className = 'secondary';
        button.type = 'button';
        button.textContent = name;
        button.addEventListener('click', () => changeSender(app.id, action));
        actions.appendChild(button);
      }
      row.appendChild(actions);
      root.appendChild(row);
    }
  }

  function renderApiExamples() {
    const host = currentHost();
    const port = currentApiPort || 3303;
    const base = 'http://' + host + ':' + port;
    const notifyUrl = base + '/api/v1/notify';
    const healthUrl = base + '/healthz';
    const receiver = currentTestUser || 'test_user';
    if (byId('apiNotifyUrl')) byId('apiNotifyUrl').textContent = notifyUrl;
    if (byId('apiHealthUrl')) byId('apiHealthUrl').textContent = healthUrl;
    const codeEl = byId('apiExampleCode');
    if (!codeEl) return;
    for (const btn of queryAll('.code-tab[data-lang]')) {
      btn.setAttribute('aria-pressed', btn.dataset.lang === activeLang ? 'true' : 'false');
    }
    const payload = JSON.stringify({
      items: [{ receiverUid: receiver, title: 'API 测试', body: '连通正常' }]
    });
    const snippets = {
      curl:
        'curl -X POST "' + notifyUrl + '" \\\n' +
        '  -H "Content-Type: application/json" -H "X-API-Key: <密钥>" \\\n' +
        "  -d '" + payload + "'",
      powershell:
        '$headers = @{ "X-API-Key" = "<密钥>" }\n' +
        '$body = \'' + payload.replace(/'/g, "''") + '\'\n' +
        'Invoke-RestMethod -Uri "' + notifyUrl + '" -Method Post -Headers $headers -ContentType "application/json; charset=utf-8" -Body $body'
    };
    codeEl.textContent = snippets[activeLang] || snippets.curl;
  }

  function safeReportLink(raw) {
    if (typeof raw !== 'string' || !raw) return '';
    try {
      const parsed = new URL(raw);
      return (parsed.protocol === 'http:' || parsed.protocol === 'https:') ? parsed.toString() : '';
    } catch (_) { return ''; }
  }

  async function loadTestInbox() {
    if (!appActive) return;
    const box = byId('testInbox');
    if (!box) return;
    const request = ++inboxRequest;
    const session = token;
    try {
      const data = await api('test-inbox');
      if (!appActive || token !== session || request !== inboxRequest) return;
      const items = Array.isArray(data.items) ? data.items : [];
      const key = JSON.stringify(items);
      if (key === inboxRenderKey) return;
      inboxRenderKey = key;
      box.textContent = '';
      if (!items.length) {
        const empty = document.createElement('p');
        empty.className = 'empty';
        empty.textContent = '虚拟测试用户（' + (data.testUser || currentTestUser) + '）暂未收到通知。使用右侧/左侧接口向该用户推送即可在此实时查看。';
        box.appendChild(empty);
        return;
      }
      for (const item of items) {
        const card = document.createElement('div');
        card.className = 'inbox-card level-' + (['info','success','warning','error'].includes(item.level) ? item.level : 'info');
        const meta = document.createElement('div');
        meta.className = 'inbox-meta';
        const left = document.createElement('span');
        left.textContent = (item.app || 'unknown') + ' → ' + (item.receiver || currentTestUser) + ' · ' + (item.level || 'info');
        const right = document.createElement('span');
        right.textContent = datetime(item.receivedAt || item.createdAt);
        meta.appendChild(left);
        meta.appendChild(right);
        const title = document.createElement('div');
        title.className = 'inbox-title';
        title.textContent = item.title || '(无标题)';
        card.appendChild(meta);
        card.appendChild(title);
        if (item.body) {
          const body = document.createElement('div');
          body.className = 'inbox-body';
          body.textContent = item.body;
          card.appendChild(body);
        }
        const safeUrl = safeReportLink(item.url);
        if (safeUrl) {
          const link = document.createElement('a');
          link.href = safeUrl;
          link.target = '_blank';
          link.rel = 'noopener noreferrer';
          link.textContent = '打开报告链接 →';
          card.appendChild(link);
        }
        box.appendChild(card);
      }
    } catch (_) {
      /* Preserve existing inbox display on transient failure. */
    }
  }

  async function loadSettings() {
    const session = token;
    try {
      const s = await api('settings');
      if (!appActive || token !== session) return;
      renderSenders(s.apps || []);
      currentApiPort = Number(s.apiPort || s.port || 3303);
      currentAdminPort = Number(s.adminPort || currentApiPort);
      currentTestUser = typeof s.testUser === 'string' && s.testUser.trim() ? s.testUser.trim() : 'test_user';
      if (byId('portBadges')) {
        byId('portBadges').textContent = s.separateAdminPort
          ? ('API :' + currentApiPort + ' · 管理 :' + currentAdminPort)
          : ('共享端口 :' + currentApiPort);
      }
      if (byId('portSummary')) {
        byId('portSummary').textContent = s.separateAdminPort
          ? ('API ' + currentApiPort + ' / 管理 ' + currentAdminPort)
          : ('端口 ' + currentApiPort);
      }
      byId('networkInfo').textContent =
        'API / WS 监听 ' + (s.host || '0.0.0.0') + ':' + currentApiPort +
        ' · 管理后台监听 ' + (s.adminHost || s.host || '0.0.0.0') + ':' + currentAdminPort +
        ' · 当前心跳 ' + s.activeHeartbeatSec + ' 秒';
      if (byId('testUserInput')) byId('testUserInput').value = currentTestUser;
      if (byId('tUser') && !byId('tUser').value) byId('tUser').value = currentTestUser;
      byId('ttlDays').value = s.queueTtlDays;
      byId('queueLimit').value = s.maxQueuePerUser;
      byId('auditDays').value = s.auditRetentionDays;
      byId('heartbeat').value = s.heartbeatSec;
      byId('logDays').value = s.logRetentionDays;
      byId('histDays').value = s.historyRetentionDays;
      byId('suppressSuccess').checked = Boolean(s.suppressSuccess);
      byId('settingsSave').disabled = false;
      if (byId('clientDurationSec')) {
        byId('clientDurationSec').value = s.clientDurationSec ?? 60;
        byId('clientHistoryDays').value = s.clientHistoryDays ?? 365;
        byId('clientSystemNotify').checked = s.clientSystemNotify !== false;
        byId('clientSound').checked = Boolean(s.clientSound);
        byId('clientPolicyForce').checked = Boolean(s.clientPolicyForce);
        byId('clientPolicySave').disabled = false;
      }
      renderApiExamples();
    } catch (e) { if (appActive) status('setMsg', e.message, 'err'); }
  }

  const routingResultNames = {
    sent:'尝试投递', applied:'已切换', already_applied:'已切换过',
    unavailable:'目标不可用，保留原地址', save_failed:'未能保存，保留原地址',
    expired:'计划已过期'
  };

  let discoveryDirty = false;
  function renderDiscovery(state) {
    byId('discoveryForm').hidden = !state.enabled;
    if (!state.enabled || discoveryDirty) return;
    byId('discoverOn').checked = state.discoveryEnabled;
    byId('discoverPort').value = state.configuredPort;
    const select = byId('discoverHost');
    const addresses = new Set(state.interfaces || []);
    if (state.advertiseHost) addresses.add(state.advertiseHost);
    select.textContent = '';
    for (const ip of ['', ...addresses]) {
      const option = document.createElement('option');
      option.value = ip;
      option.textContent = ip || '自动匹配客户端子网';
      select.appendChild(option);
    }
    select.value = state.advertiseHost || '';
  }

  async function loadRouting(manual = false) {
    if (!appActive || !byId('routingDetails').open) return;
    const session = token;
    const turn = ++routingVersion;
    try {
      const state = await api('routing', { token: session });
      if (!appActive || token !== session || turn !== routingVersion) return;
      renderDiscovery(state);
      const enabled = state.enabled === true;
      byId('routingControls').hidden = !enabled;
      const endpoints = Array.isArray(state.addresses) ? state.addresses.map(host => host + ':' + state.port) : [];
      byId('routingState').textContent = !enabled
        ? '仅本机监听，局域网自动发现不可用。'
        : ((endpoints.length ? '本机 ' + endpoints.join('、') : '等待本机私网网卡') + ' · ' +
           (state.discoveryError || (state.listening ? '同子网 UDP ' + state.discoveryPort : '广播已关闭')) +
           ' · 已登记在线 ' + state.eligible + ' 台');
      if (!enabled) return;
      const trust = byId('routingTrust');
      if (trust.value !== state.trustCode) trust.value = state.trustCode || '';
      const latest = state.latest;
      byId('routingLatest').textContent = latest
        ? '最近计划 #' + latest.sequence + ' · ' + latest.host + ':' + latest.port +
          ' · ' + routingScope(latest) + ' · 有效至 ' + datetime(latest.expiresAt)
        : '目前没有有效的迁移计划。';
      const rows = (Array.isArray(state.reports) ? state.reports.slice(0, 100) : []).map(report => [
        datetime(report.at), report.sequence, report.username, report.machine,
        Object.hasOwn(routingResultNames, report.status) ? routingResultNames[report.status] : '未知反馈'
      ]);
      const render = JSON.stringify(rows);
      if (render !== routingRenderKey) {
        table('routingReports', ['时间','迁移序号','账号','设备','客户端结果'], rows, '还没有迁移反馈。');
        routingRenderKey = render;
      }
      if (manual) status('routingMsg', '迁移状态已刷新。', 'ok');
    } catch (error) {
      if (!appActive || token !== session || turn !== routingVersion) return;
      byId('routingState').textContent = '未能读取最新状态：' + error.message;
    }
  }

  function routingScope(route) {
    return route.targetUid || route.targetMachine
      ? [route.targetUid && ('用户 ' + route.targetUid), route.targetMachine && ('设备 ' + route.targetMachine)].filter(Boolean).join('，')
      : '全部已登记客户端';
  }

  function confirmRouting(message) {
    const dialog = byId('routingConfirm');
    if (typeof dialog.showModal !== 'function') return Promise.resolve(window.confirm(message));
    byId('routingConfirmText').textContent = message;
    dialog.returnValue = '';
    return new Promise(resolve => {
      dialog.addEventListener('close', () => {
        const accepted = dialog.returnValue === 'confirm';
        dialog.returnValue = '';
        resolve(accepted);
      }, { once: true });
      dialog.showModal();
    });
  }

  async function submitRouting(ev) {
    ev.preventDefault();
    const form = byId('routingForm');
    if (!appActive || byId('routingControls').hidden || form.dataset.busy === 'true') return;
    const source = new FormData(form);
    const host = String(source.get('host')).trim();
    const port = Number(source.get('port'));
    const all = source.get('scope') === 'all';
    const targetUid = all ? '' : String(source.get('targetUid')).trim();
    const targetMachine = all ? '' : String(source.get('targetMachine')).trim();
    if (!all && !targetUid && !targetMachine) {
      byId('routingUid').setAttribute('aria-invalid', 'true');
      status('routingMsg', '指定范围需填写 Windows 用户名或机器名。', 'err');
      byId('routingUid').focus();
      return;
    }
    const session = token;
    const current = () => appActive && token === session;
    const button = byId('routingPreflight');
    form.dataset.busy = 'true';
    button.setAttribute('aria-disabled','true');
    try {
      status('routingMsg', '正在验证目标网关的签名身份…');
      await api('routing/preflight', { method:'POST', token:session, body:{host,port} });
      if (!current()) return;
      const description = '目标 ' + host + ':' + port + ' 已通过预检。下发范围：' +
        routingScope({targetUid,targetMachine}) + '。确认后，在线匹配客户端将尝试切换。';
      if (!await confirmRouting(description)) {
        if (current()) status('routingMsg', '已取消，未下发。');
        return;
      }
      if (!current()) return;
      status('routingMsg', '正在签发并尝试投递…');
      const result = await api('migrate', {
        method:'POST',token:session,body:{host,port,targetUid,targetMachine,confirmAll:all}
      });
      if (!current()) return;
      status('routingMsg', '迁移 #' + result.sequence + ' 已签发，已尝试投递 ' + result.eligible +
        ' 台。请查看客户端反馈并在目标网关验证实际通知。', 'ok');
      loadRouting();
    } catch (error) {
      if (current()) status('routingMsg', error.message, 'err');
    } finally {
      form.dataset.busy = 'false';
      button.removeAttribute('aria-disabled');
    }
  }

  const upgradeStatusNames = {
    staged: { label: '已交接，待目标版本重新连接', tone: 'warn' },
    applied: { label: '目标版本已重新连接', tone: 'good' },
    already_current: { label: '已是目标版本', tone: 'good' },
    download_failed: { label: '下载安装包失败', tone: 'err' },
    verify_failed: { label: '校验或验签失败', tone: 'err' },
    slot_failed: { label: '内嵌配置迁移失败', tone: 'err' },
    permission_denied: { label: '目录无写入权限', tone: 'err' },
    replace_failed: { label: '替换或拉起失败', tone: 'err' },
    downgrade_blocked: { label: '已拒绝版本回退', tone: 'warn' },
    expired: { label: '计划已过期', tone: 'warn' }
  };

  function formatBytes(size) {
    if (!Number.isFinite(size) || size <= 0) return '—';
    if (size >= 1024 * 1024) return (size / (1024 * 1024)).toFixed(2) + ' MB';
    return Math.round(size / 1024) + ' KB';
  }

  function renderUpgradePackages(packages) {
    const root = byId('upgradePackages');
    if (!root) return;
    if (!packages.length) {
      const empty = document.createElement('p');
      empty.className = 'empty';
      empty.textContent = '暂无已上传的客户端升级包。';
      root.replaceChildren(empty);
      return;
    }
    const element = document.createElement('table');
    element.setAttribute('aria-labelledby', 'upgradePackagesTitle');
    const head = document.createElement('thead');
    const headings = document.createElement('tr');
    ['版本', '架构', '大小', 'SHA-256', '上传时间', '操作'].forEach(title => {
      const th = document.createElement('th');
      th.scope = 'col';
      th.textContent = title;
      headings.appendChild(th);
    });
    head.appendChild(headings);
    element.appendChild(head);
    const body = document.createElement('tbody');
    packages.forEach(pkg => {
      const row = document.createElement('tr');
      [pkg.version, pkg.arch, formatBytes(pkg.size), pkg.sha256.slice(0, 12) + '…', datetime(pkg.uploadedAt)].forEach(val => {
        const td = document.createElement('td');
        td.textContent = val;
        row.appendChild(td);
      });
      const actionTd = document.createElement('td');
      const delBtn = document.createElement('button');
      delBtn.type = 'button';
      delBtn.className = 'danger';
      delBtn.style.minBlockSize = '30px';
      delBtn.style.padding = '2px 10px';
      delBtn.style.fontSize = '.8rem';
      delBtn.textContent = '删除';
      delBtn.addEventListener('click', () => deleteUpgradePackage(pkg.version, pkg.arch));
      actionTd.appendChild(delBtn);
      row.appendChild(actionTd);
      body.appendChild(row);
    });
    element.appendChild(body);
    root.replaceChildren(element);
  }

  function renderUpgradeVersionSelect(packages) {
    const select = byId('upgradeTargetVersion');
    if (!select) return;
    const prev = select.value;
    const versions = [];
    const byVer = new Map();
    for (const pkg of packages) {
      if (!byVer.has(pkg.version)) {
        byVer.set(pkg.version, []);
        versions.push(pkg.version);
      }
      byVer.get(pkg.version).push(pkg.arch);
    }
    select.textContent = '';
    if (!versions.length) {
      const opt = document.createElement('option');
      opt.value = '';
      opt.textContent = '请先上传客户端安装包';
      select.appendChild(opt);
      return;
    }
    for (const v of versions) {
      const opt = document.createElement('option');
      opt.value = v;
      opt.textContent = v + ' (' + byVer.get(v).join(' / ') + ')';
      select.appendChild(opt);
    }
    if (versions.includes(prev)) select.value = prev;
  }

  async function deleteUpgradePackage(version, arch) {
    if (!appActive || upgradeBusy) return;
    if (!window.confirm('确定删除版本 ' + version + ' (' + arch + ') 的升级包？关联的待执行计划也会一并取消。')) return;
    upgradeBusy = true;
    try {
      await api('upgrades/delete', { method: 'POST', body: { version, arch } });
      upgradePackagesKey = '';
      upgradeReportsKey = '';
      status('upgradeUploadMsg', '已删除安装包 ' + version + ' (' + arch + ')。', 'ok');
      await loadUpgrades(false, true);
    } catch (e) {
      if (appActive) status('upgradeUploadMsg', e.message, 'err');
    } finally {
      upgradeBusy = false;
    }
  }

  function scheduleUpgradeRefresh(delay) {
    if (upgradeEventTimer !== null) return;
    upgradeEventTimer = setTimeout(() => {
      upgradeEventTimer = null;
      if (appActive && activeView === 'upgrade' && !document.hidden) loadUpgrades();
    }, delay);
  }

  async function loadUpgrades(manual = false, force = false) {
    if (!appActive || (!manual && !force && upgradeRequest)) return;
    const session = token;
    const turn = ++upgradeVersion;
    upgradeRequest?.abort();
    const controller = new AbortController();
    upgradeRequest = controller;
    const isCurrent = () => appActive && token === session && upgradeVersion === turn && !controller.signal.aborted;
    const freshness = byId('upgradeFreshness');
    if (manual && freshness) {
      freshness.textContent = upgradeUpdated ? '刷新中 · 上次 ' + upgradeUpdated : '正在查询…';
    }
    try {
      const state = await api('upgrades', { token: session, signal: controller.signal });
      if (!isCurrent()) return;
      const enabled = state.enabled === true;
      upgradeEnabled = enabled;
      const elg = state.eligible || { total: 0, amd64: 0, '386': 0 };
      byId('upgradeState').textContent = !enabled
        ? '仅本机监听未启用签名身份时，无法签发客户端自动升级。'
        : ('已登记在线客户端 ' + elg.total + ' 台（amd64: ' + (elg.amd64 || 0) + '，386: ' + (elg['386'] || 0) + '）。仅已配置信任码的客户端会执行静默升级。');
      byId('upgradePublishBtn').disabled = !enabled;
      if (byId('upgradeCancelBtn')) byId('upgradeCancelBtn').disabled = !enabled;
      const packages = Array.isArray(state.packages) ? state.packages : [];
      const plans = Array.isArray(state.plans) ? state.plans : [];
      const reports = Array.isArray(state.reports) ? state.reports : [];
      byId('upgradeActive').textContent = plans.length
        ? plans.map(p => '#' + p.sequence + ' v' + p.version + ' (' + p.arch + ') · ' + routingScope(p) + ' · 有效至 ' + datetime(p.expiresAt)).join(' ｜ ')
        : '目前没有生效中的自动升级计划。';
      const nextPackagesKey = JSON.stringify(packages);
      if (nextPackagesKey !== upgradePackagesKey) {
        upgradePackagesKey = nextPackagesKey;
        renderUpgradePackages(packages);
        renderUpgradeVersionSelect(packages);
      }
      const nextReportsKey = JSON.stringify(reports);
      if (nextReportsKey !== upgradeReportsKey) {
        upgradeReportsKey = nextReportsKey;
        table('upgradeReports', ['时间', '序号', '账号', '设备', '版本/架构', '状态'], reports.map(r => [
          datetime(r.at),
          r.sequence,
          r.username,
          r.machine,
          r.version + ' (' + (r.arch || '—') + ')',
          Object.hasOwn(upgradeStatusNames, r.status) ? upgradeStatusNames[r.status] : String(r.status)
        ]), '还没有升级执行反馈。');
      }
      upgradeUpdated = new Date().toLocaleTimeString('zh-CN', { hour12: false });
      if (freshness) freshness.textContent = '更新于 ' + upgradeUpdated;
      if (upgradeFastTimer !== null) { clearTimeout(upgradeFastTimer); upgradeFastTimer = null; }
      if (activeView === 'upgrade' && !document.hidden && (plans.length > 0 || reports.some(r => r.status === 'staged'))) {
        upgradeFastTimer = setTimeout(() => {
          upgradeFastTimer = null;
          if (appActive && activeView === 'upgrade' && !document.hidden) loadUpgrades();
        }, 2000);
      }
      if (manual) status('upgradePublishMsg', '升级状态已刷新。', 'ok');
    } catch (error) {
      if (!isCurrent()) return;
      if (freshness) freshness.textContent = upgradeUpdated ? '未更新 · 上次 ' + upgradeUpdated : '无法更新';
      if (!upgradeUpdated || manual) byId('upgradeState').textContent = '无法读取升级状态：' + error.message;
    } finally {
      if (upgradeVersion === turn) upgradeRequest = null;
    }
  }

  async function submitUpgradeUpload(ev) {
    ev.preventDefault();
    const form = byId('upgradeUploadForm');
    if (!appActive || form.dataset.busy === 'true') return;
    const version = byId('upgradeVersion').value.trim();
    const fileInput = byId('upgradeFile');
    const file = fileInput?.files?.[0];
    if (!version || !file) {
      status('upgradeUploadMsg', '请填写版本号并选择通用版 DeskPingNative.exe。', 'err');
      return;
    }
    const session = token;
    const btn = byId('upgradeUploadBtn');
    form.dataset.busy = 'true';
    btn.disabled = true;
    status('upgradeUploadMsg', '正在上传并校验 PE 架构与配置槽…');
    const controller = new AbortController();
    const timeout = setTimeout(() => controller.abort(), 60000);
    try {
      const q = new URLSearchParams({ version, filename: file.name || 'DeskPingNative.exe' });
      const res = await fetch('/api/v1/admin/upgrades/upload?' + q.toString(), {
        method: 'POST',
        credentials: 'same-origin',
        cache: 'no-store',
        signal: controller.signal,
        headers: {
          authorization: 'Bearer ' + session,
          'content-type': 'application/octet-stream'
        },
        body: file
      });
      const result = await res.json().catch(() => ({}));
      if (res.status === 401 && session && session === token) {
        clearSession('登录已失效，请重新输入管理员密码。');
        return;
      }
      if (!res.ok) throw new Error(result.error || ('上传失败 HTTP ' + res.status));
      if (!appActive || session !== token) return;
      const pkg = result.package;
      upgradePackagesKey = '';
      upgradeReportsKey = '';
      byId('upgradeFile').value = '';
      status('upgradeUploadMsg', '已上传 v' + pkg.version + ' (' + pkg.arch + ')，SHA-256: ' + pkg.sha256.slice(0, 16) + '…', 'ok');
      await loadUpgrades(false, true);
      if (byId('upgradeTargetVersion')) byId('upgradeTargetVersion').value = pkg.version;
    } catch (error) {
      if (appActive && session === token) {
        status('upgradeUploadMsg', controller.signal.aborted ? '上传超时，请重试。' : (error.message || '上传失败'), 'err');
      }
    } finally {
      clearTimeout(timeout);
      form.dataset.busy = 'false';
      btn.disabled = false;
    }
  }

  function confirmUpgrade(message) {
    const dialog = byId('upgradeConfirm');
    if (!dialog || typeof dialog.showModal !== 'function') return Promise.resolve(window.confirm(message));
    byId('upgradeConfirmText').textContent = message;
    dialog.returnValue = '';
    return new Promise(resolve => {
      dialog.addEventListener('close', () => {
        const accepted = dialog.returnValue === 'confirm';
        dialog.returnValue = '';
        resolve(accepted);
      }, { once: true });
      dialog.showModal();
    });
  }

  async function submitUpgradePublish(ev) {
    ev.preventDefault();
    const form = byId('upgradePublishForm');
    if (!appActive || form.dataset.busy === 'true') return;
    const version = byId('upgradeTargetVersion').value;
    if (!version) {
      status('upgradePublishMsg', '请先上传客户端安装包后再下发。', 'err');
      return;
    }
    const source = new FormData(form);
    const all = source.get('upgradeScope') === 'all';
    const targetUid = all ? '' : String(byId('upgradeUid')?.value || '').trim();
    const targetMachine = all ? '' : String(byId('upgradeMachine')?.value || '').trim();
    if (!all && !targetUid && !targetMachine) {
      byId('upgradeUid').setAttribute('aria-invalid', 'true');
      status('upgradePublishMsg', '指定范围需填写 Windows 用户名或机器名。', 'err');
      byId('upgradeUid').focus();
      return;
    }
    const session = token;
    const btn = byId('upgradePublishBtn');
    form.dataset.busy = 'true';
    btn.disabled = true;
    try {
      const description = '即将向范围「' + routingScope({ targetUid, targetMachine }) +
        '」签发静默升级到版本 v' + version + '。在线匹配的客户端会自动校验、保留配置并重启！';
      if (!await confirmUpgrade(description)) {
        if (appActive && token === session) status('upgradePublishMsg', '已取消下发。');
        return;
      }
      if (!appActive || token !== session) return;
      status('upgradePublishMsg', '正在签名并推送升级指令…');
      const result = await api('upgrades/publish', {
        method: 'POST',
        token: session,
        body: { version, targetUid, targetMachine, confirmAll: all }
      });
      if (!appActive || token !== session) return;
      upgradePackagesKey = '';
      upgradeReportsKey = '';
      status('upgradePublishMsg', '升级指令已下发给 ' + result.eligible + ' 台在线客户端（另有 ' +
        (result.alreadyCurrent || 0) + ' 台已是目标版本' +
        ((result.downgradeBlocked || 0) > 0 ? '，已拒绝 ' + result.downgradeBlocked + ' 台版本回退' : '') +
        '），离线客户端上线后将自动升级。', 'ok');
      await loadUpgrades(false, true);
    } catch (error) {
      if (appActive && token === session) status('upgradePublishMsg', error.message, 'err');
    } finally {
      form.dataset.busy = 'false';
      btn.disabled = !upgradeEnabled;
    }
  }

  async function cancelUpgradePlans() {
    if (!appActive || upgradeBusy) return;
    upgradeBusy = true;
    try {
      const res = await api('upgrades/cancel', { method: 'POST' });
      upgradePackagesKey = '';
      upgradeReportsKey = '';
      status('upgradePublishMsg', '已撤销 ' + (res.cleared || 0) + ' 条在途升级计划（已触发升级的客户端不受影响）。', 'ok');
      await loadUpgrades(false, true);
    } catch (e) {
      if (appActive) status('upgradePublishMsg', e.message, 'err');
    } finally {
      upgradeBusy = false;
    }
  }

  async function copyText(text, msgId, okText, fallbackEl) {
    if (!text) return;
    try {
      if (navigator.clipboard && typeof navigator.clipboard.writeText === 'function') {
        await navigator.clipboard.writeText(text);
        status(msgId, okText, 'ok');
        return;
      }
    } catch (_) { /* Clipboard restricted on plain HTTP. */ }
    if (fallbackEl && typeof fallbackEl.focus === 'function' && typeof fallbackEl.select === 'function') {
      fallbackEl.focus();
      fallbackEl.select();
    }
    status(msgId, '请按 Ctrl+C（Mac：⌘C）手动复制。');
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
      if (appActive && activeView === 'upgrade' && typeof e.text === 'string' &&
          (e.text.includes('客户端升级') || e.text.includes('agent 注册'))) {
        scheduleUpgradeRefresh(250);
      }
    };
  }

  function enterDashboard() {
    if (appActive) return;
    appActive = true;
    byId('settingsSave').disabled = true;
    show('app');
    refresh(); history(); loadSettings(); startLogs(); loadTestInbox();
    let ticks = 0;
    timer = setInterval(() => {
      refresh();
      if (activeView === 'api' && !document.hidden) loadTestInbox();
      if (activeView === 'upgrade' && !document.hidden) loadUpgrades();
      if (++ticks % 3 === 0 && !document.hidden) { history(); loadRouting(); }
    }, 5000);
  }

  function bindForm(id, message, busy, submit) {
    const form = byId(id);
    if (!form) return;
    form.addEventListener('submit', async ev => {
      ev.preventDefault();
      if (form.dataset.busy === 'true' || !appActive) return;
      const button = form.querySelector('button[type=submit]');
      if (button && button.disabled) return;
      form.dataset.busy = 'true';
      if (button) button.disabled = true;
      try {
        status(message, busy);
        const result = await submit();
        if (appActive && result !== undefined) status(message, result, result ? 'ok' : 'info');
      } catch (e) {
        if (appActive) status(message, e.message, 'err');
      } finally {
        form.dataset.busy = 'false';
        if (button) button.disabled = false;
      }
    });
  }

  if (typeof fetch !== 'function' || typeof AbortController !== 'function') {
    status('loginMsg', '这个浏览器不支持网关登录，请使用当前版 Chrome、Edge 或 Firefox。','err');
    return;
  }
  byId('loginForm').addEventListener('submit', login);
  byId('changeForm').addEventListener('submit', change);

  for (const btn of queryAll('[data-nav]')) {
    btn.addEventListener('click', () => switchView(btn.dataset.nav));
  }
  for (const tab of queryAll('.code-tab[data-lang]')) {
    tab.addEventListener('click', () => { activeLang = tab.dataset.lang; renderApiExamples(); });
  }
  byId('copyApiExample')?.addEventListener('click', () => copyText(byId('apiExampleCode').textContent, 'apiCopyMsg', '示例代码已复制。'));
  byId('copySenderKey')?.addEventListener('click', () => copyText(byId('senderKey').value, 'senderMsg', '密钥已复制。', byId('senderKey')));

  byId('routingDetails').addEventListener('toggle', () => {
    if (byId('routingDetails').open) loadRouting();
  });
  byId('routingRefresh').addEventListener('click', () => loadRouting(true));
  byId('routingCopy').addEventListener('click', () => copyText(byId('routingTrust').value, 'routingCopyMsg', '已复制公开信任码。', byId('routingTrust')));
  byId('routingForm').addEventListener('submit', submitRouting);
  byId('routingForm').addEventListener('change', event => {
    if (event.target.name !== 'scope') return;
    const all = event.target.value === 'all';
    byId('routingTargets').hidden = all;
    byId('routingScopeHint').hidden = all;
    byId('routingUid').removeAttribute('aria-invalid');
  });
  for (const id of ['routingUid','routingMachine']) {
    byId(id).addEventListener('input', () => byId('routingUid').removeAttribute('aria-invalid'));
  }
  byId('upgradeUploadForm')?.addEventListener('submit', submitUpgradeUpload);
  byId('upgradePublishForm')?.addEventListener('submit', submitUpgradePublish);
  byId('upgradePublishForm')?.addEventListener('change', event => {
    if (event.target.name !== 'upgradeScope') return;
    const all = event.target.value === 'all';
    byId('upgradeTargets').hidden = all;
    byId('upgradeScopeHint').hidden = all;
    byId('upgradeUid').removeAttribute('aria-invalid');
  });
  for (const id of ['upgradeUid', 'upgradeMachine']) {
    byId(id)?.addEventListener('input', () => byId('upgradeUid').removeAttribute('aria-invalid'));
  }
  byId('upgradeCancelBtn')?.addEventListener('click', cancelUpgradePlans);
  byId('upgradeRefresh')?.addEventListener('click', () => loadUpgrades(true, true));
  if (typeof document.addEventListener === 'function') {
    document.addEventListener('visibilitychange', () => {
      if (document.hidden || !appActive) return;
      if (activeView === 'upgrade') loadUpgrades();
      else if (activeView === 'overview') refresh();
      else if (activeView === 'api') loadTestInbox();
    });
  }
  if (typeof window.addEventListener === 'function') {
    window.addEventListener('focus', () => {
      if (appActive && activeView === 'upgrade') loadUpgrades();
    });
  }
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
    if (result.virtual) { inboxRenderKey = ''; loadTestInbox(); return '已投递到虚拟测试用户收件箱。'; }
    return result.online ? '通知已提交，等待客户端确认。' : '已入队，收件人上线后补发。';
  });
  bindForm('testUserForm', 'testUserMsg', '正在保存虚拟测试用户…', async () => {
    const nextUser = byId('testUserInput').value.trim();
    const res = await api('settings', { method: 'POST', body: { testUser: nextUser } });
    const oldUser = currentTestUser;
    currentTestUser = res.testUser || nextUser;
    if (byId('tUser') && (!byId('tUser').value || byId('tUser').value === oldUser)) {
      byId('tUser').value = currentTestUser;
    }
    inboxRenderKey = '';
    renderApiExamples();
    await loadTestInbox();
    return '虚拟测试用户已更新为 ' + currentTestUser + '。';
  });
  bindForm('apiProbeForm', 'probeMsg', '正在探测 API 端口…', async () => {
    const apiKey = byId('probeApiKey').value.trim();
    const res = await api('api-test', { method: 'POST', body: { apiKey, receiverUid: currentTestUser } });
    inboxRenderKey = '';
    await loadTestInbox();
    if (!res.health?.ok) {
      throw new Error('API 端口 ' + res.apiPort + ' /healthz 探测失败：' + (res.health?.error || ('HTTP ' + res.health?.status)));
    }
    let summary = 'API :' + res.apiPort + ' /healthz 可达（' + res.health.latencyMs + 'ms）';
    if (res.notify) {
      if (!res.notify.ok) {
        throw new Error(summary + '；但 /api/v1/notify 返回 HTTP ' + res.notify.status + '（请检查 X-API-Key 是否有效）');
      }
      summary += ' · /api/v1/notify 推送成功（' + res.notify.latencyMs + 'ms），已在下方收件箱展示';
    }
    return summary;
  });
  byId('testInboxRefresh')?.addEventListener('click', () => { inboxRenderKey = ''; loadTestInbox(); });
  byId('testInboxClear')?.addEventListener('click', async () => {
    if (!appActive) return;
    const session = token;
    const button = byId('testInboxClear');
    const message = byId('testInboxMsg');
    if (button.disabled) return;
    button.disabled = true;
    message.textContent = '正在清空…';
    message.className = 'msg';
    try {
      await api('test-inbox/clear', { method: 'POST' });
      if (!appActive || token !== session) return;
      // Invalidate older polls and confirm the clear immediately; refresh for newly arriving items.
      inboxRenderKey = '';
      inboxRequest++;
      const box = byId('testInbox');
      box.textContent = '';
      const empty = document.createElement('p');
      empty.className = 'empty';
      empty.textContent = '虚拟测试收件箱已清空。';
      box.appendChild(empty);
      await loadTestInbox();
      if (!appActive || token !== session) return;
      message.className = 'msg ok';
      message.textContent = '收件箱已清空。';
    } catch (error) {
      if (!appActive || token !== session) return;
      message.className = 'msg err';
      message.textContent = '清空失败：' + error.message;
    } finally {
      button.disabled = false;
    }
  });
  byId('hideKey').addEventListener('click', hideKey);
  byId('senderForm').addEventListener('submit', ev => {
    ev.preventDefault();
    return changeSender(byId('senderId').value.trim(), 'create');
  });
  byId('discoveryForm').addEventListener('input', () => { discoveryDirty = true; });
  bindForm('discoveryForm', 'discoverMsg', '正在应用…', async () => {
    const session = token;
    const fields = ['discoverOn','discoverHost','discoverPort'].map(byId);
    const body = { enabled: fields[0].checked, host: fields[1].value || null, port: Number(fields[2].value) };
    fields.forEach(el => { el.disabled = true; });
    try {
      const state = await api('discovery', {method:'POST', body});
      if (!appActive || session !== token) return;
      discoveryDirty = false;
      renderDiscovery(state);
      byId('routingTrust').value = state.trustCode;
      await loadRouting();
      return state.listening ? '自动发现已启用，UDP ' + state.discoveryPort : '自动发现已关闭，签名身份已保留。';
    } finally { fields.forEach(el => { el.disabled = false; }); }
  });
  bindForm('settingsForm', 'setMsg', '正在保存并清理…', async () => {
    await api('settings', {method:'POST',body:{
      auditRetentionDays:Number(byId('auditDays').value), queueTtlDays:Number(byId('ttlDays').value),
      heartbeatSec:Number(byId('heartbeat').value), maxQueuePerUser:Number(byId('queueLimit').value),
      logRetentionDays:Number(byId('logDays').value),historyRetentionDays:Number(byId('histDays').value),
      suppressSuccess:byId('suppressSuccess').checked
    }});
    history();
    return '已保存，清理已执行。';
  });
  if (byId('clientPolicyForm')) {
    bindForm('clientPolicyForm', 'clientPolicyMsg', '正在保存并下发…', async () => {
      await api('settings', {method:'POST',body:{
        clientDurationSec:Number(byId('clientDurationSec').value),
        clientHistoryDays:Number(byId('clientHistoryDays').value),
        clientSystemNotify:byId('clientSystemNotify').checked,
        clientSound:byId('clientSound').checked,
        clientPolicyForce:byId('clientPolicyForce').checked
      }});
      return '已保存并实时推送给在线客户端。';
    });
  }
  restore();
})();
`;