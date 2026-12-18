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
  textContent = '';
  className = '';
  attributes: Record<string, string> = {};
  events: Record<string, EventHandler> = {};
  addEventListener(name: string, cb: EventHandler): void { this.events[name] = cb; }
  setAttribute(name: string, value: string): void { this.attributes[name] = value; }
  focus(): void {}
  async invoke(name: string): Promise<unknown> {
    assert.ok(this.events[name], 'DOM controller attached');
    let prevented = false;
    const result = await this.events[name]({ preventDefault: () => { prevented = true; } });
    if (name === 'submit') assert.equal(prevented, true, 'password forms never navigate with credentials');
    return result;
  }
}

function browser(opts: { scriptedFetch?: typeof fetch; stored?: string; denyingStorage?: boolean } = {}) {
  const elements = new Map<string, MockElement>();
  for (const match of ADMIN_HTML.matchAll(/<[^>]+id="([^"]+)"[^>]*>/g)) {
    const el = new MockElement();
    el.hidden = /\s+hidden\b/.test(match[0]);
    el.disabled = /\s+disabled\b/.test(match[0]);
    elements.set(match[1], el);
  }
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
  runInNewContext(ADMIN_JS, {
    document: { getElementById: element }, window: { sessionStorage: storage },
    fetch: opts.scriptedFetch,
    setTimeout: (callback: () => void, period: number) => setTimeout(callback, Math.min(30, period)),
    clearTimeout, AbortController, TypeError, URLSearchParams,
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

test('admin uses one dark console without sidebar and keeps all management sections', () => {
  assert.match(ADMIN_HTML, /name="color-scheme" content="dark"/);
  assert.match(ADMIN_HTML, /color-scheme:only dark/);
  assert.equal((ADMIN_HTML.match(/<main\b/g) ?? []).length, 1);
  assert.doesNotMatch(ADMIN_HTML, /<nav\b|<aside\b|role="tablist"|prefers-color-scheme|gradient\(/);
  assert.match(ADMIN_HTML, /id="appTitle" tabindex="-1"/);
  for (const id of ['agents', 'queue', 'history', 'logView', 'audit']) {
    assert.match(ADMIN_HTML, new RegExp('id="' + id + '"[^>]*tabindex="0" role="region" aria-labelledby="[^"]+"'));
  }
  for (const id of ['testForm', 'historyForm', 'policyForm', 'settingsForm', 'migrateForm', 'logPauseBtn', 'logout']) {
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

test('live gateway serves uncached admin assets and keeps access gated through setup/logout', async () => {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'dp-admin-ui-'));
  const gateway = new Gateway({
    host: '127.0.0.1', port: 0, dataDir: dir, apps: [], adminKey: 'fixture-admin-key',
    queueTtlDays: 7, maxQueuePerUser: 20, heartbeatSec: 30, discoveryPort: 0,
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
