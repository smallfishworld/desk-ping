import assert from 'node:assert/strict';
import { spawnSync } from 'node:child_process';
import * as fs from 'node:fs';
import * as http from 'node:http';
import * as os from 'node:os';
import * as path from 'node:path';
import { test } from 'node:test';
import { WebSocket } from 'ws';
import { managementHosts, isPrivateLanAddress, loadConfig, type GatewayConfig } from '../src/config';
import { Gateway } from '../src/gateway';
import { Logger } from '../src/logger';
import { Store } from '../src/store';

function tmpDir(): string {
  return fs.mkdtempSync(path.join(os.tmpdir(), 'deskping-more-'));
}

function baseCfg(dataDir: string, extra: Partial<GatewayConfig> = {}): GatewayConfig {
  return {
    host: '127.0.0.1',
    port: 0,
    dataDir,
    apps: [{ id: 'app', key: 'k' }],
    adminKey: 'admin-k',
    queueTtlDays: 7,
    maxQueuePerUser: 200,
    heartbeatSec: 30,
    logRetentionDays: 30,
    historyRetentionDays: 90,
    suppressSuccess: false,
    ...extra,
  };
}

function connectAgent(base: string, username: string, autoPong = true): Promise<{ ws: WebSocket; messages: any[] }> {
  return new Promise((resolve, reject) => {
    const ws = new WebSocket(`${base.replace('http', 'ws')}/ws`, { rejectUnauthorized: false });
    const messages: any[] = [];
    ws.on('message', (data) => {
      const m = JSON.parse(data.toString());
      messages.push(m);
      if (m.type === 'ping' && autoPong) ws.send(JSON.stringify({ type: 'pong', v: 1 }));
    });
    ws.on('error', reject);
    ws.on('open', () => {
      ws.send(
        JSON.stringify({ type: 'register', v: 1, username, machine: 'PC', platform: 'windows', agentVersion: '0.1.0' }),
      );
      resolve({ ws, messages });
    });
  });
}

async function notify(base: string, items: unknown[]): Promise<any> {
  const res = await fetch(`${base}/api/v1/notify`, {
    method: 'POST',
    headers: { 'content-type': 'application/json', 'x-api-key': 'k' },
    body: JSON.stringify({ items }),
  });
  return res.json();
}

const sleep = (ms: number) => new Promise((r) => setTimeout(r, ms));

test('同一用户多台电脑都收到，任一 ack 即送达', async () => {
  const dir = tmpDir();
  const gw = new Gateway(baseCfg(dir));
  const port = await gw.start();
  const base = `http://127.0.0.1:${port}`;
  try {
    const a1 = await connectAgent(base, 'multi');
    const a2 = await connectAgent(base, 'multi');
    await sleep(150);
    await notify(base, [{ receiverUid: 'multi', title: '双机通知', level: 'warning' }]);
    await sleep(250);
    assert.equal(a1.messages.filter((m) => m.type === 'notify').length, 1);
    assert.equal(a2.messages.filter((m) => m.type === 'notify').length, 1);
    const id = a1.messages.find((m) => m.type === 'notify').id;
    a1.ws.send(JSON.stringify({ type: 'ack', v: 1, id }));
    await sleep(150);
    a1.ws.close();
    a2.ws.close();
    const a3 = await connectAgent(base, 'multi');
    await sleep(250);
    assert.equal(a3.messages.filter((m) => m.type === 'notify').length, 0, '已确认不应补推');
    a3.ws.close();
  } finally {
    await gw.stop();
    fs.rmSync(dir, { recursive: true, force: true });
  }
});

test('心跳超时判定离线，正常 pong 保持在线', async () => {
  const dir = tmpDir();
  const gw = new Gateway(baseCfg(dir, { heartbeatSec: 1 }));
  const port = await gw.start();
  const base = `http://127.0.0.1:${port}`;
  try {
    const silent = await connectAgent(base, 'silent', false);
    const alive = await connectAgent(base, 'alive', true);
    let silentClosed = false;
    silent.ws.on('close', () => (silentClosed = true));
    await sleep(4200);
    assert.equal(silentClosed, true, '不回 pong 应被断开');
    assert.equal(alive.ws.readyState, WebSocket.OPEN, '正常 pong 应保持在线');
    alive.ws.close();
    silent.ws.close();
  } finally {
    await gw.stop();
    fs.rmSync(dir, { recursive: true, force: true });
  }
});

test('保留策略：历史与日志按天清理', async () => {
  const dir = tmpDir();
  const store = new Store(dir);
  const old = Date.now() - 100 * 86400_000;
  store.recordHistory({
    id: 'old-1', app: 'app', receiver: 'u', title: '旧记录', body: '', url: null,
    level: 'info', priority: 'normal', createdAt: old, expiresAt: old,
  });
  store.recordHistory({
    id: 'new-1', app: 'app', receiver: 'u', title: '新记录', body: '', url: null,
    level: 'info', priority: 'normal', createdAt: Date.now(), expiresAt: Date.now(),
  });
  assert.equal(store.cleanupHistory(90), 1);
  assert.equal(store.listHistory({}).length, 1);
  store.close();

  const logger = new Logger(dir);
  const oldLog = path.join(dir, 'logs', 'gateway-2020-01-01.log');
  fs.writeFileSync(oldLog, 'old\n');
  logger.info('今天的日志');
  assert.equal(logger.cleanup(30), 1);
  assert.ok(!fs.existsSync(oldLog));
  fs.rmSync(dir, { recursive: true, force: true });
});

test('设置持久化：重启后保留天数与抑制开关不丢失', async () => {
  const dir = tmpDir();
  const gw1 = new Gateway(baseCfg(dir));
  const port1 = await gw1.start();
  const res = await fetch(`http://127.0.0.1:${port1}/api/v1/admin/settings`, {
    method: 'POST',
    headers: { 'content-type': 'application/json', 'x-admin-key': 'admin-k' },
    body: JSON.stringify({ logRetentionDays: 7, historyRetentionDays: 14, suppressSuccess: true }),
  });
  assert.equal(res.status, 200);
  await gw1.stop();

  const gw2 = new Gateway(baseCfg(dir));
  const port2 = await gw2.start();
  try {
    const r = await fetch(`http://127.0.0.1:${port2}/api/v1/admin/settings`, {
      headers: { 'x-admin-key': 'admin-k' },
    });
    const s = await r.json();
    assert.equal(s.logRetentionDays, 7);
    assert.equal(s.historyRetentionDays, 14);
    assert.equal(s.suppressSuccess, true);
  } finally {
    await gw2.stop();
    fs.rmSync(dir, { recursive: true, force: true });
  }
});

test('并发压力：50 个 agent 在线，200 条通知全部送达', async () => {
  const dir = tmpDir();
  const gw = new Gateway(baseCfg(dir));
  const port = await gw.start();
  const base = `http://127.0.0.1:${port}`;
  try {
    const agents = await Promise.all(
      Array.from({ length: 50 }, (_, i) => connectAgent(base, `user${i}`)),
    );
    await sleep(300);
    assert.equal(gw.onlineCount(), 50);
    const items = Array.from({ length: 200 }, (_, i) => ({
      receiverUid: `user${i % 50}`,
      title: `通知${i}`,
      level: 'warning',
    }));
    const r = await notify(base, items);
    assert.deepEqual(r.rejected, []);
    await sleep(800);
    const total = agents.reduce((sum, a) => sum + a.messages.filter((m) => m.type === 'notify').length, 0);
    assert.equal(total, 200);
    for (const a of agents) a.ws.close();
  } finally {
    await gw.stop();
    fs.rmSync(dir, { recursive: true, force: true });
  }
});

test('队列与历史同步：过期不占容量；收件人、首次确认时间不可变', () => {
  const dir = tmpDir();
  const store = new Store(dir);
  try {
    const now = Date.now();
    const message = {
      id: 'current', app: 'app', receiver: 'alice', title: 'test', body: '', url: null,
      level: 'info', priority: 'normal', createdAt: now, expiresAt: now + 60000,
    } as const;
    assert.ok(store.accept({ ...message, id: 'old', createdAt: now - 2, expiresAt: now - 1 }, 1, false));
    assert.ok(store.accept(message, 1, false));
    assert.equal(store.acknowledge('bob', 'current', now), false);
    assert.equal(store.acknowledge('alice', 'old', now), false);
    assert.deepEqual(store.listForUser('alice').map((m) => m.id), ['current']);
    assert.equal(store.acknowledge('alice', 'current', now + 1), true);
    assert.equal(store.acknowledge('alice', 'current', now + 2), false);
    assert.equal(store.listHistory({ status: 'delivered' })[0].deliveredAt, now + 1);
    assert.equal(store.purgeExpired(now), 1);
    assert.equal(store.listHistory({ status: 'expired' })[0].id, 'old');
  } finally {
    store.close();
    fs.rmSync(dir, { recursive: true, force: true });
  }
});

test('管理员改密关闭旧日志流，重新连接后关闭网关不阻塞', { timeout: 5000 }, async () => {
  const dir = tmpDir();
  const gw = new Gateway(baseCfg(dir));
  const port = await gw.start();
  const initial = fs.readFileSync(gw.adminAuth.initialPasswordPath, 'utf8').match(/初始密码：(\S+)/)![1];
  const token = (await gw.adminAuth.login(initial))!.token;
  await gw.adminAuth.changePassword('changed-password', token);
  const base = 'http://127.0.0.1:' + port;
  const url = base + '/api/v1/admin/logs/stream?token=' + token;
  const oldStream = await fetch(url);
  const change = await fetch(base + '/api/v1/admin/change-password', {
    method: 'POST',
    headers: { authorization: 'Bearer ' + token },
    body: JSON.stringify({ newPassword: 'second-password' }),
  });
  assert.equal(change.status, 200);
  assert.match(await oldStream.text(), /data: /);
  const stream = await fetch(url);
  assert.equal(stream.status, 200);
  await gw.stop();
  assert.match(await stream.text(), /data: /);
  fs.rmSync(dir, { recursive: true, force: true });
});

test('显式指定的配置不可缺失，不使用示例密钥启动', () => {
  const dir = tmpDir();
  try {
    const config = path.join(dir, 'config.json');
    assert.throws(() => loadConfig(config), /ENOENT/);
    fs.writeFileSync(config, JSON.stringify({ apps: [{ id: 'app', key: 'change-me' }] }));
    assert.throws(() => loadConfig(config), /apps/);
  } finally { fs.rmSync(dir, { recursive: true, force: true }); }
});

test('Windows PowerShell 生成的 UTF-8 BOM 配置可直接读取', () => {
  const dir = tmpDir();
  try {
    const config = path.join(dir, 'config.json');
    fs.writeFileSync(config, '\uFEFF' + JSON.stringify({ port: 18443 }));
    assert.equal(loadConfig(config).port, 18443);
  } finally { fs.rmSync(dir, { recursive: true, force: true }); }
});

test('旧 LAN、传输与发现字段任何值都拒绝启动且不改写数据', () => {
  const dir = tmpDir();
  const config = path.join(dir, 'config.json');
  const store = new Store(dir);
  store.setSetting('notificationPolicy', '{"revision":9}');
  store.close();
  const database = path.join(dir, 'desk-ping.db');
  const before = fs.readFileSync(database);
  try {
    for (const [legacy, message] of [
      [{ transport:'https' }, /transport 已移除/],
      [{ transport:'http' }, /transport 已移除/],
      [{ tls:null }, /tls 已移除/],
      [{ tls:{ cert:'old-cert.pem', key:'old-key.pem' }, transport:'http' }, /tls 已移除/],
      [{ allowHttpLan:true }, /allowHttpLan 已移除/],
      [{ allowHttpLan:false }, /allowHttpLan 已移除/],
      [{ AllowHttpLan:'trusted' }, /allowHttpLan 已移除/],
      [{ discoveryPort:49321 }, /discoveryPort 已移除/],
      [{ discoveryPort:0 }, /discoveryPort 已移除/],
    ] as const) {
      const raw = JSON.stringify({ dataDir:dir, ...legacy });
      fs.writeFileSync(config, raw);
      assert.throws(() => loadConfig(config), message);
      assert.throws(() => new Gateway({ ...baseCfg(dir), ...legacy } as GatewayConfig), message);
      const cli = spawnSync(process.execPath, [path.join(__dirname, '..', 'src', 'index.js')], {
        env: {...process.env, DESKPING_CONFIG:config}, encoding:'utf8', timeout:5000,
      });
      assert.equal(cli.status,1,cli.stderr);
      assert.match(cli.stderr,message);
      assert.doesNotMatch(cli.stdout,/网关启动/);
      assert.deepEqual(fs.readFileSync(database),before);
      assert.equal(fs.readFileSync(config,'utf8'),raw);
      assert.equal(fs.existsSync(path.join(dir,'管理员初始密码.txt')),false);
    }
    for (const host of ['192.0.2.20', '::', '::1', '::ffff:192.168.1.9', 'localhost', '169.254.1.3']) {
      assert.throws(() => new Gateway(baseCfg(dir, { host })), /本机的 RFC1918/);
    }
    fs.writeFileSync(config, JSON.stringify({ dataDir:dir }));
    assert.equal(loadConfig(config).host,'0.0.0.0');
  } finally {
    fs.rmSync(dir,{recursive:true,force:true});
  }
});

test('显式回环覆盖不会接受私网来源', async () => {
  const dir = tmpDir();
  const gw = new Gateway(baseCfg(dir));
  // Use a fixture request address while sending through the live loopback HTTP server.
  let remote = true;
  const sockets = new Set<import('node:net').Socket>();
  const server = (gw as unknown as {server: http.Server}).server;
  server.prependListener('request',(req) => {
    sockets.add(req.socket);
    if (remote) Object.defineProperty(req.socket, 'remoteAddress', { value: '192.168.5.5', configurable: true });
  });
  const port = await gw.start();
  const url = 'http://127.0.0.1:' + port;
  // Each request must have its own TCP connection; a mutated fixture socket must
  // never enter a shared keep-alive pool, even before the close event arrives.
  const request = (route: string, method = 'GET') => new Promise<{status: number; body: string}>((resolve, reject) => {
    const payload = method === 'POST' ? JSON.stringify({items:[{receiverUid:'demo',title:'synthetic'}]}) : '';
    const req = http.request(url + route, {
      method, agent: false,
      headers: method === 'POST' ? {
        'content-type':'application/json','x-api-key':'k','content-length':Buffer.byteLength(payload),
      } : undefined,
    }, res => {
      let body = '';
      res.setEncoding('utf8');
      res.on('data', chunk => { body += chunk; });
      res.once('error', reject);
      res.once('end', () => resolve({status:res.statusCode!, body}));
    });
    req.once('error', reject);
    req.end(payload);
  });
  try {
    const view = await request('/admin');
    assert.equal(view.status,403);
    assert.match(view.body, /当前不允许这个来源访问 HTTP 管理/);
    assert.equal((await request('/api/v1/admin/login','POST')).status,403);
    assert.equal((await request('/api/v1/notify','POST')).status,403);
    assert.equal((await request('/healthz')).status,403);
    remote = false;
    assert.equal((await request('/admin')).status,200);
    assert.equal(sockets.size,5,'fixture requests use separate TCP connections');
  } finally {
    await gw.stop();
    fs.rmSync(dir,{recursive:true,force:true});
  }
});

test('trusted HTTP LAN scopes actual sockets and preserves management, sender keys, links and ACK', async () => {
  for (const source of ['127.0.0.1', '10.1.2.3', '172.16.5.8', '192.168.9.2', '::ffff:192.168.9.2'])
    assert.equal(isPrivateLanAddress(source), true, source);
  for (const source of ['example.test', '0.0.0.0', '192.0.2.20', '::ffff:192.0.2.20', '2001:db8::1', '172.32.0.1', 'fd12::1', 'fe80::1%en0', '169.254.1.3'])
    assert.equal(isPrivateLanAddress(source), false, source);
  const dir = tmpDir();
  const gw = new Gateway(baseCfg(dir, { host:'0.0.0.0' }));
  const server = (gw as unknown as { server: import('node:http').Server }).server;
  let peer = '192.168.1.5', target = '192.168.1.42';
  const address = (req: import('node:http').IncomingMessage) => {
    Object.defineProperty(req.socket, 'remoteAddress', { value: peer, configurable: true });
    Object.defineProperty(req.socket, 'localAddress', { value: target, configurable: true });
  };
  server.prependListener('request', address);
  server.prependListener('upgrade', address);
  const port = await gw.start();
  const base = 'http://127.0.0.1:' + port;
  const get = (route: string, headers?: Record<string,string>) =>
    fetch(base + route, { headers: { connection:'close', ...headers } });
  const post = (route: string, data: unknown, headers?: Record<string,string>) =>
    fetch(base + route, { method:'POST', body: JSON.stringify(data), headers: {
      'content-type':'application/json', connection:'close', ...headers,
    } });
  const until = async <T>(condition: () => Promise<T | undefined> | T | undefined): Promise<T> => {
    for (let attempt=0; attempt<50; attempt++) {
      const value = await condition();
      if (value !== undefined) return value;
      await sleep(20);
    }
    throw new Error('fixture did not reach requested state');
  };
  const wsDenied = (headers?: Record<string,string>) => new Promise<void>((resolve, reject) => {
    const ws = new WebSocket(base.replace('http', 'ws') + '/ws', { headers });
    ws.once('open', () => { ws.terminate(); reject(new Error('unexpected HTTP 101 before access check')); });
    ws.once('error', (err: Error) => {
      try { assert.match(err.message, /Unexpected server response: 403/); resolve(); } catch (e) { reject(e); }
    });
  });
  try {
    assert.equal((await get('/admin')).status, 200);
    assert.equal((await get('/admin/app.js')).status, 200);
    assert.equal((await get('/api/v1/admin/overview')).status, 401);
    assert.equal((await post('/api/v1/notify', { items:[] }, { 'x-api-key':'wrong-fixture' })).status, 401);
    const initial = fs.readFileSync(gw.adminAuth.initialPasswordPath, 'utf8').match(/初始密码：(\S+)/)![1];
    const first = await post('/api/v1/admin/login', { password:initial }, { origin:base });
    assert.equal(first.status,200);
    const { token, mustChange } = await first.json();
    assert.equal(mustChange,true);
    const auth = { authorization:'Bearer ' + token };
    assert.equal((await get('/api/v1/admin/overview', auth)).status,403);
    assert.equal((await post('/api/v1/admin/change-password', {newPassword:'fixture-private-admin-pass'}, auth)).status,200);
    assert.deepEqual(await (await get('/api/v1/admin/session', auth)).json(), {mustChange:false});
    assert.equal((await get('/api/v1/admin/overview', auth)).status,200);
    assert.equal((await get('/api/v1/admin/notification-policy', auth)).status,404);
    assert.equal((await post('/api/v1/admin/notification-policy', { durationSec:4, sound:true }, auth)).status,404);
    assert.equal((await post('/api/v1/admin/migrate', { host:'other', port:8443 }, auth)).status,400);

    const report = 'http://192.168.1.42:3000/reports/fixture';
    const send = await post('/api/v1/notify', { items: [
      { receiverUid:'fixture-lan', title:'已排队的报告', url:report },
      { receiverUid:'fixture-lan', title:'非法 URL 格式', url:'file:///fixture-report.txt' },
    ] }, { 'x-api-key':'k' });
    assert.equal(send.status,200);
    assert.equal((await send.json()).rejected.length,1);
    const agent = await connectAgent(base,'fixture-lan');
    const pending = await until(() => agent.messages.find(m => m.type === 'notify'));
    assert.equal(pending.url, report);
    agent.ws.send(JSON.stringify({ type:'ack', v:1, id:pending.id }));
    await until(async () => {
      const body = await (await get('/api/v1/admin/history?receiver=fixture-lan', auth)).json();
      return body.history.some((m: any) => m.id === pending.id && m.status === 'delivered') ? true : undefined;
    });
    const otherReport = 'https://reports.example.test/fixture';
    const manual = await post('/api/v1/admin/test-notify', { receiverUid:'fixture-lan', title:'管理测试', url:otherReport }, auth);
    assert.equal(manual.status,200);
    assert.equal((await until(() => agent.messages.find(m => m.type === 'notify' && m.app === 'admin'))).url, otherReport);
    agent.ws.close();

    assert.equal((await get('/admin', { 'x-forwarded-for':'192.168.1.6' })).status,403);
    assert.equal((await get('/admin', { origin:'http://other.example.test' })).status,403);
    await wsDenied({ Origin:base });
    await wsDenied({ 'X-Forwarded-For':'192.168.1.6' });
    target = '192.0.2.20';
    assert.equal((await get('/admin')).status,403);
    await wsDenied();
    target = '192.168.1.42';
    peer = '192.0.2.20';
    await wsDenied();
    assert.equal((await get('/admin')).status,403);
    assert.equal((await get('/healthz')).status,403);
    assert.equal((await post('/api/v1/notify', {items:[]}, {'x-api-key':'k'})).status,403);
  } finally {
    await gw.stop();
    fs.rmSync(dir,{recursive:true,force:true});
  }
});

test('网卡枚举受限仅影响地址展示', () => {
  const unavailable = (): never => { throw new Error('restricted'); };
  assert.deepEqual(managementHosts('0.0.0.0', unavailable), ['127.0.0.1']);
  assert.deepEqual(managementHosts('192.168.1.2', unavailable), ['192.168.1.2']);
});

test('历史保留不删待投递记录，同批按倒序展示，审计独立清理', t => {
  const store = new Store(tmpDir());
  t.after(() => store.close());
  const now = Date.now();
  const item = { app: 'app', receiver: 'u', title: 'test', body: '', url: null,
    level: 'info', priority: 'normal', createdAt: now - 2 * 86400_000, expiresAt: now + 86400_000 } as const;
  for (let i = 0; i < 105; i++) assert.ok(store.accept({ ...item, id: String(i) }, 200, false));
  assert.equal(store.listHistory({})[0].id, '104');
  assert.equal(store.listHistory({ receiver: 'u' })[0].id, '104');
  assert.equal(store.cleanupHistory(1), 0);
  assert.ok(store.acknowledge('u', '104'));
  assert.equal(store.listHistory({})[0].status, 'delivered');
  assert.equal(store.cleanupHistory(1), 1);
  store.audit('test', 'recent');
  store['db'].prepare('UPDATE audit_log SET ts = ?').run(now - 91 * 86400_000);
  store.audit('test', 'new');
  assert.equal(store.cleanupAudit(), 1);
  assert.equal(store.recentAudit()[0].detail, 'new');
});

test('跨端大小限制、旧消息隔离、在线重试退避和 ACK 停止重试', async t => {
  const gw = new Gateway(baseCfg(tmpDir()));
  const base = 'http://127.0.0.1:' + await gw.start();
  t.after(() => gw.stop());
  const store = gw['store'];
  const now = Date.now();
  const url = 'https://example.org/' + 'a'.repeat(66000);
  store.accept({ id: 'legacy', app: 'app', receiver: 'u', title: 'old', body: '', url,
    level: 'info', priority: 'normal', createdAt: now, expiresAt: now + 86400_000 }, 200, false);
  const item = { receiverUid: 'u', title: 'valid' };
  const response = await notify(base, [{ ...item, url }, { ...item, url: 'https://example.org/' + '字'.repeat(1500) }, item]);
  assert.deepEqual(response.rejected.map((r: any) => r.index), [0, 1]);
  const a = await connectAgent(base, 'u');
  async function until(ok: () => boolean) {
    for (let i = 0; i < 200 && !ok(); i++) await sleep(10);
    assert.ok(ok());
  }
  const frames = () => a.messages.filter(m => m.type === 'notify');
  await until(() => frames().length === 1);
  assert.equal(frames()[0].title, 'valid');
  assert.equal(store.listHistory({status:'oversize'})[0].id, 'legacy');
  const id = frames()[0].id;
  const peer = [...gw['agents'].get('u')!][0];
  const due = peer.retry.get(id)!.due;
  gw['retryPending'](due - 1);
  gw['retryPending'](due);
  await until(() => frames().length === 2);
  assert.equal(frames()[1].id, id);
  assert.equal(peer.retry.get(id)!.due, due + 60000);
  a.ws.send(JSON.stringify({v:1, type:'ack', id}));
  await until(() => !peer.retry.has(id));
  gw['retryPending'](due + 60000);
  assert.equal(store.listForUser('u').length, 0);
  assert.equal(peer.retry.size, 0);
});

test('登录并发受限，改密时注销的令牌无法提交新密码', async t => {
  const gw = new Gateway(baseCfg(tmpDir()));
  const base = 'http://127.0.0.1:' + await gw.start();
  t.after(() => gw.stop());
  const auth = gw.adminAuth;
  const password = fs.readFileSync(auth.initialPasswordPath, 'utf8').match(/初始密码：(\S+)/)![1];
  const session = (await auth.login(password))!;
  const pending = auth.changePassword('another-password', session.token);
  auth.logout(session.token);
  assert.equal(await pending, 'stale');
  assert.ok(await auth.login(password));
  gw['activeLogins'] = 4;
  const login = () => fetch(base + '/api/v1/admin/login', { method:'POST', body: JSON.stringify({ password }) });
  assert.equal((await login()).status, 429);
  gw['activeLogins'] = 0;
  gw['attempts'].set('127.0.0.1', { count: 10, until: Date.now() + 60000 });
  assert.equal((await login()).status, 429);
  gw['attempts'].set('127.0.0.1', { count: 10, until: Date.now() - 1 });
  assert.equal((await login()).status, 200);
  assert.equal(gw['attempts'].size, 0);
});

test('启动文件仅允许网络和存储参数，拒绝动态端口与拼写错误', () => {
  const file = path.join(tmpDir(), 'config.json');
  for (const input of [{ port:0 }, { adminPort:0 }, { port:8443, adminPort:8443 }, { heartbeatSecs:15 }, { apps:[] }, { queueTtlDays:7 }, { dataDir:'' }]) {
    fs.writeFileSync(file, JSON.stringify(input));
    assert.throws(() => loadConfig(file));
  }
  fs.writeFileSync(file, JSON.stringify({ port: 3303 }));
  assert.equal(loadConfig(file).adminPort, 3304);
  fs.writeFileSync(file, JSON.stringify({ port: 9000, adminPort: 9001 }));
  assert.equal(loadConfig(file).adminPort, 9001);
});

test('新部署后台管理密钥和策略：重置、停用、重启及原子校验', async t => {
  const dir = tmpDir();
  let gw = new Gateway(baseCfg(dir, { apps: [] }));
  let port = await gw.start();
  t.after(() => gw.stop());
  const request = (route: string, data?: object, headers: Record<string,string> = {'x-admin-key':'admin-k'}) =>
    fetch('http://127.0.0.1:' + port + '/api/v1/' + route, {
      method: data ? 'POST' : 'GET', headers, body: data ? JSON.stringify(data) : undefined,
    });
  const change = (action:string) => request('admin/apps', {id:'hub', action});
  const send = (key:string) => request('notify', {items:[{receiverUid:'demo',title:'hi'}]}, {'x-api-key':key});
  assert.equal((await request('admin/apps', {action:'create',id:'hub'}, {})).status, 401);
  const created = await (await change('create')).json();
  assert.equal(created.key.length,43);
  assert.equal((await change('create')).status,400);
  assert.equal((await send(created.key)).status,200);
  const rotated = await (await change('rotate')).json();
  assert.equal((await send(created.key)).status,401);
  assert.equal((await send(rotated.key)).status,200);
  await change('disable');
  assert.equal((await send(rotated.key)).status,401);
  assert.equal((await request('admin/settings', {queueTtlDays:2, heartbeatSec:10, auditRetentionDays:8, maxQueuePerUser:3})).status,200);
  assert.equal((await request('admin/settings', {queueTtlDays:4, maxQueuePerUser:0})).status,400);
  assert.equal((await request('admin/settings', {heartbeatSecs:2})).status,400);
  assert.equal((await (await request('admin/settings')).json()).activeHeartbeatSec,30);
  assert.ok(!gw['store'].getSetting('senders.v1')!.includes(rotated.key));
  await gw.stop();
  gw = new Gateway(baseCfg(dir, {apps:[]}));
  port = await gw.start();
  const saved = await (await request('admin/settings')).json();
  assert.equal(saved.activeHeartbeatSec,10);
  assert.equal(saved.queueTtlDays,2);
  assert.equal(saved.auditRetentionDays,8);
  assert.deepEqual(saved.apps,[{id:'hub',enabled:false}]);
  assert.equal((await send(rotated.key)).status,401);
  await change('enable');
  assert.equal((await send(rotated.key)).status,200);
  assert.equal((await (await send(rotated.key)).json()).rejected.length,1);
  assert.equal((await send(created.key)).status,401);
});
