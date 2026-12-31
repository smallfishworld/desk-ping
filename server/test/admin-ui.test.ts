import assert from 'node:assert/strict';
import * as fs from 'node:fs';
import * as os from 'node:os';
import * as path from 'node:path';
import { test } from 'node:test';
import { runInNewContext } from 'node:vm';
import { ADMIN_HTML } from '../src/admin';
import { ADMIN_JS } from '../src/admin-script';
import { Gateway } from '../src/gateway';

type EventHandler = (event: { preventDefault: () => void }) => unknown;
class MockElement {
  hidden = false;
  disabled = false;
  value = '';
  private ownText = '';
  children: MockElement[] = [];
  get childNodes(): MockElement[] { return this.children; }
  get firstChild(): MockElement | undefined { return this.children[0]; }
  removeChild(el: MockElement): void { this.children = this.children.filter(c => c !== el); }
  dataset: Record<string, string> = {};
  scrollTop = 0;
  scrollLeft = 0;
  get textContent(): string { return this.ownText + this.children.map(el => el.textContent).join(''); }
  set textContent(text: string) { this.ownText = text; this.children = []; }
  replaceChildren(...children: MockElement[]): void { this.ownText = ''; this.children = children; }
  appendChild(el: MockElement): void { this.children.push(el); }
  className = '';
  style: Record<string, string> = {};
  attributes: Record<string, string> = {};
  events: Record<string, EventHandler> = {};
  addEventListener(name: string, cb: EventHandler): void { this.events[name] = cb; }
  setAttribute(name: string, value: string): void { this.attributes[name] = value; }
  removeAttribute(name: string): void { delete this.attributes[name]; }
  reset(): void {}
  focus(): void {}
  async invoke(name: string): Promise<unknown> {
    assert.ok(this.events[name], 'DOM controller attached');
    let prevented = false;
    const result = await this.events[name]({ preventDefault: () => { prevented = true; } });
    if (name === 'submit') assert.equal(prevented, true, 'password forms never navigate with credentials');
    return result;
  }
}

function browser(opts: {
  scriptedFetch?: typeof fetch;
  stored?: string;
  denyingStorage?: boolean;
  setTick?: (tick: () => void) => void;
  onNav?: (navs: MockElement[]) => void;
  docListeners?: Record<string, () => void>;
  onEventSource?: (es: { onmessage?: (ev: { data: string }) => void; close: () => void }) => void;
} = {}) {
  const elements = new Map<string, MockElement>();
  for (const match of ADMIN_HTML.matchAll(/<[^>]+id="([^"]+)"[^>]*>/g)) {
    const el = new MockElement();
    el.hidden = /\s+hidden\b/.test(match[0]);
    el.disabled = /\s+disabled\b/.test(match[0]);
    elements.set(match[1], el);
  }
  const navs: MockElement[] = [];
  for (const match of ADMIN_HTML.matchAll(/data-nav="([^"]+)"/g)) {
    const el = new MockElement();
    el.dataset.nav = match[1];
    navs.push(el);
  }
  opts.onNav?.(navs);
  function element(id: string): MockElement {
    const el = elements.get(id);
    assert.ok(el, 'template missing #' + id);
    return el;
  }
  const storage = {
    getItem: () => { if (opts.denyingStorage) throw new Error('Storage disabled'); return opts.stored || ''; },
    setItem: () => { if (opts.denyingStorage) throw new Error('Storage disabled'); },
    removeItem: () => { if (opts.denyingStorage) throw new Error('Storage disabled'); },
  };
  const docObj = {
    getElementById: element,
    createElement: () => new MockElement(),
    querySelectorAll: (selector: string) => selector === '[data-nav]' ? navs : [],
    hidden: false,
    ...(opts.docListeners ? { addEventListener: (name: string, cb: () => void) => { opts.docListeners![name] = cb; } } : {}),
  };
  const EventSourceMock = opts.onEventSource
    ? function MockES() {
        const es = { onmessage: undefined as ((ev: { data: string }) => void) | undefined, onopen: undefined, onerror: undefined, close: () => {} };
        opts.onEventSource!(es);
        return es;
      }
    : undefined;
  runInNewContext(ADMIN_JS, {
    document: docObj,
    window: { sessionStorage: storage, location: { hostname: '127.0.0.1' } },
    fetch: opts.scriptedFetch,
    EventSource: EventSourceMock,
    setTimeout: (callback: () => void, period: number) => setTimeout(callback, Math.min(30, period)),
    clearTimeout, AbortController, TypeError, URLSearchParams,
    setInterval: (callback: () => void, period: number) => {
      assert.equal(period, 5000);
      opts.setTick?.(callback);
      return 1;
    },
    clearInterval: () => {},
  });
  return element;
}

test('admin auth HTML has semantic fail-closed forms and script initialization hint', () => {
  assert.match(ADMIN_HTML, /src="\/admin\/app\.js" defer/);
  assert.match(ADMIN_HTML, /id="loginForm"[^>]+method="post"/);
  assert.match(ADMIN_HTML, /id="changeForm"[^>]+method="post"/);
  assert.match(ADMIN_HTML, /id="loginFields" disabled/);
  assert.match(ADMIN_HTML, /id="key" type="password" autocomplete="current-password"[^>]* required/);
  assert.match(ADMIN_HTML, /id="loginButton" type="submit"/);
  assert.doesNotMatch(ADMIN_HTML, /on(?:click|submit)=/);
  assert.equal(browser()('loginFields').disabled, true);
  assert.match(browser()('loginMsg').textContent, /浏览器不支持/);
});

test('admin uses modern sidebar console and keeps all management sections, API guide, and virtual test inbox', () => {
  assert.match(ADMIN_HTML, /name="color-scheme" content="dark"/);
  assert.match(ADMIN_HTML, /color-scheme:only dark/);
  assert.match(ADMIN_HTML, /<link rel="icon" type="image\/svg\+xml" href="\/favicon\.svg">/);
  assert.match(ADMIN_HTML, /<link rel="icon" href="\/favicon\.ico">/);
  assert.equal((ADMIN_HTML.match(/<main\b/g) ?? []).length, 1);
  assert.equal((ADMIN_HTML.match(/<nav class="sidebar"/g) ?? []).length, 1);
  for (const view of ['overview', 'history', 'api', 'routing', 'upgrade', 'settings', 'logs']) {
    assert.match(ADMIN_HTML, new RegExp('data-view="' + view + '"'));
    assert.match(ADMIN_HTML, new RegExp('data-nav="' + view + '"'));
  }
  assert.match(ADMIN_HTML, /id="appTitle" tabindex="-1" role="group"/);
  assert.match(ADMIN_HTML, /id="dashboardBar" class="topbar" hidden/);
  assert.match(ADMIN_HTML, /id="authLogout"/);
  assert.match(ADMIN_HTML, /id="portBadges"/);
  assert.match(ADMIN_HTML, /id="portSummary"/);
  assert.match(ADMIN_HTML, /id="apiExampleCode"/);
  assert.match(ADMIN_HTML, /id="testUserForm"/);
  assert.match(ADMIN_HTML, /id="testUserInput"/);
  assert.match(ADMIN_HTML, /id="apiProbeForm"/);
  assert.match(ADMIN_HTML, /id="testInbox"/);
  assert.doesNotMatch(ADMIN_HTML, /id="logout"[^>]+hidden/);
  assert.match(ADMIN_HTML, /id="agentsCard"[\s\S]*id="testPanel"[\s\S]*id="testForm"/);
  assert.match(ADMIN_HTML, /<textarea id="tBody"/);
  assert.match(ADMIN_HTML, /id="upgradeFreshness"/);
  assert.match(ADMIN_HTML, /id="historyRefresh"/);
  assert.match(ADMIN_HTML, /id="historyFreshness"/);
  assert.doesNotMatch(ADMIN_HTML, /migrationDetails|migrateForm|policyForm|HTTPS|证书指纹/);
  assert.match(ADMIN_HTML, /HTTP \/ WS · 未加密/);
  assert.match(ADMIN_HTML, /<details id="auditDetails"/);
  assert.match(ADMIN_HTML, /id="routingDetails"/);
  assert.match(ADMIN_HTML, /id="routingTrust" readonly/);
  assert.match(ADMIN_HTML, /id="routingForm"[^>]+method="post"/);
  assert.match(ADMIN_HTML, /<dialog id="routingConfirm"[^>]+aria-labelledby="routingConfirmTitle"/);
  assert.match(ADMIN_HTML, /id="upgradeUploadForm"[^>]+method="post"/);
  assert.match(ADMIN_HTML, /id="upgradePublishForm"[^>]+method="post"/);
  assert.match(ADMIN_HTML, /<dialog id="upgradeConfirm"[^>]+aria-labelledby="upgradeConfirmTitle"/);
  for (const id of ['agents', 'queue', 'history', 'logView', 'audit', 'testInbox', 'upgradePackages', 'upgradeReports']) {
    assert.match(ADMIN_HTML, new RegExp('id="' + id + '"[^>]*tabindex="0" role="region" aria-labelledby="[^"]+"'));
  }
  for (const id of ['testForm', 'historyForm', 'settingsForm', 'logPauseBtn', 'logout']) {
    assert.match(ADMIN_HTML, new RegExp('id="' + id + '"'));
  }
});

test('login controller: one pending submit, storage failure still reaches forced password setup', async () => {
  let release: (res: Response) => void = () => {};
  let requests = 0;
  const el = browser({
    denyingStorage: true,
    scriptedFetch: (async (url: string, options: RequestInit) => {
      requests++;
      assert.equal(url, '/api/v1/admin/login');
      assert.equal(options.method, 'POST');
      assert.deepEqual(JSON.parse(String(options.body)), { password: 'fixture-password' });
      return new Promise<Response>(resolve => { release = resolve; });
    }) as typeof fetch
  });
  el('key').value = 'fixture-password';
  const first = el('loginForm').invoke('submit');
  assert.match(el('loginMsg').textContent, /正在/);
  assert.equal(el('loginFields').disabled, true);
  await el('loginForm').invoke('submit');
  assert.equal(requests, 1);
  release(Response.json({ token: 'synthetic-token', mustChange: true }));
  await first;
  assert.equal(el('changePw').hidden, false);
  assert.equal(el('app').hidden, true);
  assert.equal(el('key').value, '');
  assert.equal(el('changeFields').disabled, false);
});

test('login controller: credential failure and timeout allow a visible retry', async () => {
  let attempt = 0;
  const f = (async (_url: string, options: RequestInit) => {
    attempt++;
    if (attempt === 1) return Response.json({ error: '密码不正确' }, { status: 401 });
    return new Promise<Response>((_, reject) =>
      options.signal?.addEventListener('abort', () => reject(new Error('aborted'))));
  }) as typeof fetch;
  const el = browser({ scriptedFetch: f });
  el('key').value = 'demo wrong';
  await el('loginForm').invoke('submit');
  assert.match(el('loginMsg').textContent, /密码不正确/);
  assert.equal(el('loginFields').disabled, false);
  el('key').value = 'demo timeout';
  await el('loginForm').invoke('submit');
  assert.match(el('loginMsg').textContent, /超时/);
  assert.equal(el('loginFields').disabled, false);
  assert.equal(el('key').value, '');
});

test('login controller: refresh restores the forced change screen without exposing dashboard', async () => {
  const el = browser({
    stored: 'prior-fixture-token',
    scriptedFetch: (async (url: string, opts: RequestInit) => {
      assert.equal(url, '/api/v1/admin/session');
      assert.equal((opts.headers as Record<string, string>).authorization, 'Bearer prior-fixture-token');
      return Response.json({ mustChange: true });
    }) as typeof fetch,
  });
  await new Promise<void>(resolve => setImmediate(resolve));
  assert.equal(el('login').hidden, true);
  assert.equal(el('changePw').hidden, false);
  assert.equal(el('app').hidden, true);
});

test('delivery history uses committed filters, ignores late requests, and retains the same table', async () => {
  type Pending = { query: URLSearchParams; signal: AbortSignal | null | undefined; reply: (result: Response) => void };
  const pending: Pending[] = [];
  let tick: () => void = () => { throw new Error('overview cadence not started'); };
  const historyRows = (title: string) => Response.json({ history: [{
    id: 'fixture-delivery-1', createdAt: 10, deliveredAt: 20, title, receiver: 'fixture', app: 'lab', level: 'info', status: 'delivered',
  }] });
  const f = (async (u: string, options: RequestInit) => {
    const url = new URL(u, 'http://127.0.0.1');
    const route = url.pathname.split('/').pop();
    if (route === 'history') {
      // Deliberately reply to cancelled requests: guards must also cover late
      // responses when transport cannot cancel them in time.
      return new Promise<Response>(reply => pending.push({ query: url.searchParams, signal: options.signal, reply }));
    }
    if (route === 'session') return Response.json({ mustChange: false });
    if (route === 'overview') return Response.json({ agents: [], queue: [], audit: [] });
    if (route === 'settings') return Response.json({ logRetentionDays: 30, historyRetentionDays: 90 });
    if (route === 'test-inbox') return Response.json({ testUser: 'test_user', items: [] });
    if (route === 'logout') return Response.json({ ok: true });
    throw new Error('unexpected route ' + route);
  }) as typeof fetch;
  const flush = () => new Promise<void>(resolve => setImmediate(resolve));
  const el = browser({ stored: 'fixture-session-token', scriptedFetch: f, setTick: value => { tick = value; } });
  await flush();
  assert.equal(pending.length, 1);
  assert.equal(pending[0].query.get('limit'), '100');
  el('hUser').value = 'old-selection';
  const a = el('historyForm').invoke('submit');
  el('hUser').value = 'new-selection';
  const b = el('historyForm').invoke('submit');
  assert.equal(pending[0].signal?.aborted, true);
  assert.equal(pending[1].signal?.aborted, true);
  assert.equal(pending[2].query.get('receiver'), 'new-selection');
  tick(); tick(); tick();
  assert.equal(pending.length, 3, 'periodic refresh does not preempt a manual request');
  pending[2].reply(historyRows('Newest filtered data'));
  await b;
  const table = el('history').children[0];
  assert.deepEqual(table.children[0].children[0].children.slice(0, 3).map(cell => cell.textContent), ['时间', '状态', '通知']);
  const freshness = el('historyFreshness').textContent;
  assert.match(freshness, /更新于/);
  pending[1].reply(Response.json({ error: 'late failure must not affect UI' }, { status: 401 }));
  pending[0].reply(historyRows('Obsolete initial data'));
  await a; await flush();
  assert.match(el('history').textContent, /Newest filtered data/);
  assert.equal(el('history').children[0], table);
  assert.equal(el('historyFreshness').textContent, freshness);
  assert.equal(el('historyMsg').textContent, '');
  assert.equal(el('app').hidden, false, 'late 401 did not invalidate the active session');

  el('hUser').value = 'unsaved draft';
  const refresh = el('historyRefresh').invoke('click');
  assert.equal(pending[3].query.get('receiver'), 'new-selection');
  pending[3].reply(historyRows('Newest filtered data'));
  await refresh;
  assert.equal(el('history').children[0], table, 'identical list is not rebuilt');
  assert.equal(el('hUser').value, 'unsaved draft');
  tick(); tick(); tick();
  assert.equal(pending[4].query.get('receiver'), 'new-selection');
  pending[4].reply(Response.json({ error: 'offline fixture' }, { status: 503 }));
  await flush();
  assert.match(el('historyFreshness').textContent, /未更新 · 上次/);
  assert.equal(el('history').children[0], table, 'background failure preserves last successful result');

  const afterLogout = el('historyRefresh').invoke('click');
  await el('logout').invoke('click');
  pending[5].reply(historyRows('Should never render after logout'));
  await afterLogout;
  assert.equal(el('history').textContent, '');
  assert.equal(el('historyFreshness').textContent, '尚未更新');
});

test('live gateway serves uncached admin assets and keeps access gated through setup/logout', async () => {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'dp-admin-ui-'));
  const gateway = new Gateway({
    host: '127.0.0.1', port: 0, dataDir: dir, apps: [], adminKey: 'fixture-admin-key',
    queueTtlDays: 7, maxQueuePerUser: 20, heartbeatSec: 30,
    logRetentionDays: 30, historyRetentionDays: 90, suppressSuccess: true,
  });
  const port = await gateway.start();
  const base = 'http://127.0.0.1:' + port;
  const admin = '/api/v1/admin/';
  const request = (route: string, options?: RequestInit) => fetch(base + route, options);
  function post(body: unknown, token?: string): RequestInit {
    return { method:'POST', body: JSON.stringify(body), headers: {
      'content-type': 'application/json', ...(token ? { authorization: 'Bearer ' + token } : {}),
    } };
  }
  try {
    const html = await request('/admin');
    assert.equal(html.headers.get('cache-control'), 'no-store');
    assert.equal(await html.text(), ADMIN_HTML);
    const js = await request('/admin/app.js');
    assert.equal(js.headers.get('cache-control'), 'no-store');
    assert.equal(js.headers.get('x-content-type-options'), 'nosniff');
    assert.equal(await js.text(), ADMIN_JS);
    assert.equal((await request(admin + 'session', {headers: {'x-admin-key':'fixture-admin-key'}})).status, 401);

    const initial = fs.readFileSync(gateway.adminAuth.initialPasswordPath, 'utf8').match(/初始密码：(\S+)/)![1];
    const login = await request(admin + 'login', post({password:initial}));
    assert.equal(login.status, 200);
    assert.equal(login.headers.get('cache-control'), 'no-store');
    const { token } = await login.json();
    const headers = {authorization:'Bearer ' + token};
    assert.deepEqual(await (await request(admin + 'session', {headers})).json(), {mustChange:true});
    assert.equal((await request(admin + 'overview', {headers})).status, 403);
    assert.equal((await request(admin + 'change-password', post({newPassword:'demo-new-password'},token))).status, 200);
    assert.deepEqual(await (await request(admin + 'session', {headers})).json(), {mustChange:false});
    assert.equal((await request(admin + 'overview', {headers})).status, 200);
    assert.equal((await request(admin + 'logout', {method:'POST',headers})).status, 200);
    assert.equal((await request(admin + 'session', {headers})).status, 401);
    assert.equal((await request(admin + 'overview', {headers})).status, 401);
  } finally {
    await gateway.stop();
    fs.rmSync(dir, {recursive:true,force:true});
  }
});

test('应用接入显示一次密钥，关闭或退出时清除，策略读取统一配置', async () => {
  let created = '';
  const f = (async (u: string, options: RequestInit) => {
    const route = new URL(u, 'http://localhost').pathname.split('/').pop();
    if (route === 'session') return Response.json({mustChange:false});
    if (route === 'overview') return Response.json({agents:[],queue:[],audit:[]});
    if (route === 'history') return Response.json({history:[]});
    if (route === 'test-inbox') return Response.json({testUser:'test_user',items:[]});
    if (route === 'settings') return Response.json({apps:[],heartbeatSec:22,queueTtlDays:8,maxQueuePerUser:60,auditRetentionDays:120});
    if (route === 'apps') {
      created = JSON.parse(String(options.body)).id;
      return Response.json({ apps:[{id:created,enabled:true}],key:'fixture-secret' });
    }
    return Response.json({ok:true});
  }) as typeof fetch;
  const el = browser({ stored:'test-token', scriptedFetch:f });
  await new Promise<void>(resolve => setImmediate(resolve));
  assert.equal(Number(el('queueLimit').value),60);
  assert.equal(Number(el('heartbeat').value),22);
  for (const action of ['hideKey','logout']) {
    el('senderId').value = 'hub-' + action;
    await el('senderForm').invoke('submit');
    assert.equal(created, 'hub-' + action);
    assert.equal(el('senderKey').value, 'fixture-secret');
    assert.equal(el('keyBox').hidden,false);
    assert.doesNotMatch(el('senders').textContent,/fixture-secret/);
    await el(action).invoke('click');
    assert.equal(el('senderKey').value,'');
    assert.equal(el('keyBox').hidden,true);
  }
});

test('discovery controls display live trust code and preserve unsaved changes', async () => {
  const f = (async (u:string) => {
    const route = new URL(u,'http://localhost').pathname.split('/').pop();
    if (route === 'routing') return Response.json({enabled:true, discoveryEnabled:true, listening:true,
      configuredPort:38443, discoveryPort:38443, interfaces:['192.168.0.1'], addresses:['192.168.0.1'],
      port:8443, trustCode:'DP1.fixture.38443', eligible:0, reports:[]});
    if (route === 'overview') return Response.json({agents:[],queue:[],audit:[]});
    if (route === 'history') return Response.json({history:[]});
    if (route === 'test-inbox') return Response.json({testUser:'test_user',items:[]});
    return Response.json({mustChange:false,apps:[]});
  }) as typeof fetch;
  const el = browser({stored:'fixture',scriptedFetch:f});
  const flush = () => new Promise<void>(resolve => setImmediate(resolve));
  await flush();
  Object.assign(el('routingDetails'), {open:true});
  await el('routingDetails').invoke('toggle');
  await flush();
  assert.equal(el('discoveryForm').hidden,false);
  assert.equal(el('routingTrust').value,'DP1.fixture.38443');
  assert.equal(el('discoverHost').children.length,2);
  el('discoverPort').value = '40100';
  await el('discoveryForm').invoke('input');
  await el('routingRefresh').invoke('click');
  await flush();
  assert.equal(el('discoverPort').value,'40100');
});

test('dual-port isolation, favicon endpoints, virtual test_user inbox, and api-test probe', async () => {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'dp-dual-port-'));
  const gateway = new Gateway({
    host: '127.0.0.1', port: 0, adminPort: 0, dataDir: dir,
    apps: [{ id: 'ci-bot', key: 'ci-secret-key' }], adminKey: 'dual-admin-key',
    queueTtlDays: 7, maxQueuePerUser: 20, heartbeatSec: 30,
    logRetentionDays: 30, historyRetentionDays: 90, suppressSuccess: true,
  });
  const apiPort = await gateway.start();
  const adminPort = gateway.adminPort;
  assert.notEqual(apiPort, adminPort);
  const apiBase = 'http://127.0.0.1:' + apiPort;
  const adminBase = 'http://127.0.0.1:' + adminPort;
  const adminHeaders = { 'x-admin-key': 'dual-admin-key' };
  try {
    // Port isolation checks
    assert.equal((await fetch(apiBase + '/admin')).status, 404);
    assert.equal((await fetch(apiBase + '/api/v1/admin/overview', { headers: adminHeaders })).status, 404);
    assert.equal((await fetch(adminBase + '/api/v1/notify', {
      method: 'POST', headers: { 'x-api-key': 'ci-secret-key', 'content-type': 'application/json' },
      body: JSON.stringify({ items: [{ receiverUid: 'test_user', title: 'wrong port' }] }),
    })).status, 404);

    // Favicon checks on admin port
    const ico = await fetch(adminBase + '/favicon.ico');
    assert.equal(ico.status, 200);
    assert.equal(ico.headers.get('content-type'), 'image/x-icon');
    const svg = await fetch(adminBase + '/favicon.svg');
    assert.equal(svg.status, 200);
    assert.match(svg.headers.get('content-type') || '', /image\/svg\+xml/);

    // Virtual test_user receives notification via standard /api/v1/notify (even with level=success & suppressSuccess=true)
    const notifyRes = await fetch(apiBase + '/api/v1/notify', {
      method: 'POST',
      headers: { 'x-api-key': 'ci-secret-key', 'content-type': 'application/json' },
      body: JSON.stringify({
        items: [{ receiverUid: 'test_user', title: 'API 可达性验证', body: '来自外部系统', level: 'success', url: 'https://ci.example/1' }],
      }),
    });
    assert.equal(notifyRes.status, 200);
    assert.deepEqual(await notifyRes.json(), { rejected: [] });

    const inboxRes = await (await fetch(adminBase + '/api/v1/admin/test-inbox', { headers: adminHeaders })).json();
    assert.equal(inboxRes.testUser, 'test_user');
    assert.equal(inboxRes.items.length, 1);
    assert.equal(inboxRes.items[0].title, 'API 可达性验证');
    assert.equal(inboxRes.items[0].app, 'ci-bot');

    // Does not pile up in offline queue
    const overview = await (await fetch(adminBase + '/api/v1/admin/overview', { headers: adminHeaders })).json();
    assert.equal(overview.queue.length, 0);

    // Reconfigure virtual test user and probe via /api/v1/admin/api-test
    const setRes = await fetch(adminBase + '/api/v1/admin/settings', {
      method: 'POST',
      headers: { ...adminHeaders, 'content-type': 'application/json' },
      body: JSON.stringify({ testUser: 'qa_virtual' }),
    });
    assert.equal(setRes.status, 200);
    assert.equal((await setRes.json()).testUser, 'qa_virtual');

    const probeRes = await fetch(adminBase + '/api/v1/admin/api-test', {
      method: 'POST',
      headers: { ...adminHeaders, 'content-type': 'application/json' },
      body: JSON.stringify({ apiKey: 'ci-secret-key', title: '探针测试' }),
    });
    assert.equal(probeRes.status, 200);
    const probe = await probeRes.json();
    assert.equal(probe.health.ok, true);
    assert.equal(probe.notify.ok, true);
    assert.equal(probe.receiverUid, 'qa_virtual');

    const inbox2 = await (await fetch(adminBase + '/api/v1/admin/test-inbox', { headers: adminHeaders })).json();
    assert.equal(inbox2.testUser, 'qa_virtual');
    assert.equal(inbox2.items[0].title, '探针测试');

    await fetch(adminBase + '/api/v1/admin/test-inbox/clear', { method: 'POST', headers: adminHeaders });
    const cleared = await (await fetch(adminBase + '/api/v1/admin/test-inbox', { headers: adminHeaders })).json();
    assert.equal(cleared.items.length, 0);
  } finally {
    await gateway.stop();
    fs.rmSync(dir, { recursive: true, force: true });
  }
});

test('virtual inbox clear failure retains visible items and gives an actionable retry', async () => {
  let fail = true;
  const item = { id:'fixture',title:'Keep on failure',receiver:'test_user',app:'fixture',createdAt:1 };
  let items = [item];
  const fetcher = (async (u:string) => {
    if (u.endsWith('/session')) return Response.json({mustChange:false});
    if (u.endsWith('/test-inbox/clear')) {
      if (fail) return Response.json({error:'temporary network fixture'}, {status:503});
      items=[];return Response.json({ok:true,items:[]});
    }
    if (u.endsWith('/test-inbox')) return Response.json({items});
    return Response.json({});
  }) as typeof fetch;
  const el=browser({stored:'fixture',scriptedFetch:fetcher});
  await new Promise<void>(resolve=>setImmediate(resolve));
  assert.match(el('testInbox').textContent,/Keep on failure/);
  await el('testInboxClear').invoke('click');
  assert.match(el('testInboxMsg').textContent,/清空失败.*temporary network fixture/);
  assert.match(el('testInbox').textContent,/Keep on failure/);
  assert.equal(el('testInboxClear').disabled,false);
  fail=false;await el('testInboxClear').invoke('click');
  assert.match(el('testInboxMsg').textContent,/已清空/);
  assert.doesNotMatch(el('testInbox').textContent,/Keep on failure/);
});

test('upgrade view auto-refreshes reports without rebuilding unchanged packages, reacts to visibility/SSE, and resets on logout', async () => {
  const pkg = { version: '1.0.5', arch: 'amd64', size: 1024 * 1024, sha256: 'a'.repeat(64), filename: 'DeskPingNative.exe', uploadedAt: 100 };
  let reports = [{ sequence: 1, username: 'alice', machine: 'PC-1', arch: 'amd64', version: '1.0.5', status: 'staged', at: 100 }];
  let upgradeHits = 0;
  let tick: () => void = () => { throw new Error('tick not set'); };
  let navs: MockElement[] = [];
  const docListeners: Record<string, () => void> = {};
  const esRef: { current?: { onmessage?: (ev: { data: string }) => void; close: () => void } } = {};
  const fetcher = (async (u: string) => {
    const route = new URL(u, 'http://127.0.0.1').pathname.split('/').pop();
    if (route === 'session') return Response.json({ mustChange: false });
    if (route === 'upgrades') {
      upgradeHits++;
      return Response.json({ enabled: true, eligible: { total: 1, amd64: 1, '386': 0 }, packages: [pkg], plans: [], reports });
    }
    if (route === 'overview') return Response.json({ agents: [], queue: [], audit: [] });
    if (route === 'history') return Response.json({ history: [] });
    if (route === 'settings') return Response.json({ apps: [] });
    if (route === 'test-inbox') return Response.json({ testUser: 'test_user', items: [] });
    return Response.json({ ok: true });
  }) as typeof fetch;
  const el = browser({
    stored: 'fixture-upgrade-token',
    scriptedFetch: fetcher,
    setTick: cb => { tick = cb; },
    onNav: list => { navs = list; },
    docListeners,
    onEventSource: inst => { esRef.current = inst; },
  });
  const flush = () => new Promise<void>(resolve => setImmediate(resolve));
  await flush();
  const upgradeNav = navs.find(n => n.dataset.nav === 'upgrade')!;
  await upgradeNav.invoke('click');
  await flush();
  assert.equal(upgradeHits, 1);
  const pkgTable = el('upgradePackages').children[0];
  assert.match(el('upgradeFreshness').textContent, /更新于/);
  assert.match(el('upgradeReports').textContent, /已交接/);

  // 5s periodic tick refreshes reports without rebuilding unchanged packages table.
  reports = [{ sequence: 1, username: 'alice', machine: 'PC-1', arch: 'amd64', version: '1.0.5', status: 'applied', at: 200 }];
  tick();
  await flush();
  assert.equal(upgradeHits, 2);
  assert.equal(el('upgradePackages').children[0], pkgTable, 'unchanged packages table is preserved');
  assert.match(el('upgradeReports').textContent, /目标版本已重新连接/);

  // Tab visibilitychange triggers refresh on upgrade view.
  docListeners.visibilitychange?.();
  await flush();
  assert.equal(upgradeHits, 3);

  // SSE upgrade log event triggers debounced refresh.
  esRef.current?.onmessage?.({ data: JSON.stringify({ ts: 300, level: 'info', text: '客户端升级反馈 alice@PC-1 #1 status=applied' }) });
  await new Promise<void>(resolve => setTimeout(resolve, 60));
  await flush();
  assert.ok(upgradeHits >= 4, 'SSE log event triggered upgrade refresh');

  await el('logout').invoke('click');
  assert.equal(el('upgradeFreshness').textContent, '尚未更新');
});
