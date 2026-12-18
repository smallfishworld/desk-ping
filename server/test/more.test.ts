import assert from 'node:assert/strict';
import * as dgram from 'node:dgram';
import * as fs from 'node:fs';
import * as https from 'node:https';
import * as os from 'node:os';
import * as path from 'node:path';
import { test } from 'node:test';
import { WebSocket } from 'ws';
import { isPrivateLanAddress, loadConfig, type GatewayConfig } from '../src/config';
import { fingerprintOfPem, Gateway } from '../src/gateway';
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
    discoveryPort: 0,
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

test('UDP 广播探测响应', async (t) => {
  const dir = tmpDir();
  const discoveryPort = 49400 + Math.floor(Math.random() * 500);
  const cert = path.join(__dirname, '..', '..', 'test', 'fixtures-cert.pem');
  const key = path.join(__dirname, '..', '..', 'test', 'fixtures-key.pem');
  const gw = new Gateway(baseCfg(dir, { discoveryPort, tls: { cert, key } }));
  const port = await gw.start();
  try {
    const reply = await new Promise<any>((resolve, reject) => {
      const udp = dgram.createSocket('udp4');
      const timer = setTimeout(() => {
        udp.close();
        reject(new Error('discovery timeout'));
      }, 3000);
      udp.on('message', (data) => {
        clearTimeout(timer);
        udp.close();
        resolve(JSON.parse(data.toString()));
      });
      udp.on('error', (e: NodeJS.ErrnoException) => {
        clearTimeout(timer);
        udp.close();
        reject(e);
      });
      udp.send('DESKPING_DISCOVER v1', discoveryPort, '127.0.0.1', (err) => {
        if (err) {
          clearTimeout(timer);
          udp.close();
          reject(err);
        }
      });
    }).catch((e: NodeJS.ErrnoException) => {
      // 部分沙箱/防火墙环境禁止 UDP 发送（如本机 VM），跳过而非失败；CI 与真实内网可测
      if (e.code === 'EPERM' || e.code === 'EACCES') return null;
      throw e;
    });
    if (reply === null) {
      t.skip('当前环境禁止 UDP 发送，跳过探测测试');
      return;
    }
    assert.equal(reply.service, 'desk-ping');
    assert.equal(reply.port, port);
    assert.equal(reply.tls, true);
  } finally {
    await gw.stop();
    fs.rmSync(dir, { recursive: true, force: true });
  }
});

test('TLS 模式：HTTPS 接口可用，指纹与证书一致', async () => {
  const dir = tmpDir();
  const certPath = path.join(__dirname, '..', '..', 'test', 'fixtures-cert.pem');
  const keyPath = path.join(__dirname, '..', '..', 'test', 'fixtures-key.pem');
  const gw = new Gateway(baseCfg(dir, { tls: { cert: certPath, key: keyPath } }));
  const port = await gw.start();
  try {
    assert.equal(gw.tlsEnabled, true);
    const expected = fingerprintOfPem(fs.readFileSync(certPath, 'utf8'));
    assert.equal(gw.certFingerprint, expected);
    const body = await new Promise<string>((resolve, reject) => {
      https
        .get({ host: '127.0.0.1', port, path: '/healthz', rejectUnauthorized: false }, (res) => {
          let data = '';
          res.on('data', (c) => (data += c));
          res.on('end', () => resolve(data));
        })
        .on('error', reject);
    });
    assert.match(body, /"ok":true/);
    // WSS 注册 + 推送
    const agent = await connectAgent(`https://127.0.0.1:${port}`, 'tlsuser');
    await sleep(200);
    assert.ok(agent.messages.some((m) => m.type === 'registered'));
    agent.ws.close();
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
  const token = gw.adminAuth.login(initial)!.token;
  gw.adminAuth.changePassword('changed-password', token);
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

test('TLS 配对与证书链：配置不完整不降级，指纹只取叶证书', () => {
  const dir = tmpDir();
  try {
    const cert = path.join(__dirname, '..', '..', 'test', 'fixtures-cert.pem');
    assert.throws(() => new Gateway(baseCfg(dir, { tls: { cert, key: '' } })), /TLS/);
    const pem = fs.readFileSync(cert, 'utf8');
    assert.equal(fingerprintOfPem(pem + '\n' + pem), fingerprintOfPem(pem));
  } finally {
    fs.rmSync(dir, { recursive: true, force: true });
  }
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
    fs.writeFileSync(config, '\uFEFF' + JSON.stringify({ apps: [{ id: 'local', key: 'test-token' }] }));
    assert.equal(loadConfig(config).apps[0].id, 'local');
  } finally { fs.rmSync(dir, { recursive: true, force: true }); }
});

test('显式协议配置：HTTPS 无证书拒绝，非回环明文需另行允许', () => {
  const dir = tmpDir();
  try {
    assert.throws(() => new Gateway(baseCfg(dir, { transport: 'https' })), /不会自动降级/);
    assert.throws(() => new Gateway(baseCfg(dir, { transport: 'http', host: '0.0.0.0' })), /allowHttpLan/);
    assert.throws(() => new Gateway(baseCfg(dir, { transport: 'http', tls: { cert: 'stub', key: 'stub' } })), /不能同时配置/);
  } finally {
    fs.rmSync(dir, { recursive: true, force: true });
  }
});

test('HTTP 局域网不接收密码或发送密钥；同机路径正常', async () => {
  const dir = tmpDir();
  const gw = new Gateway(baseCfg(dir, {transport:'http',allowHttpLan:true}));
  // Use a fixture request address while sending through the live loopback HTTP server.
  let remote = true;
  const server = (gw as unknown as {server: import('node:http').Server}).server;
  server.prependListener('request',(req) => {
    if (remote) Object.defineProperty(req.socket, 'remoteAddress', { value: '192.168.5.5', configurable: true });
  });
  const port = await gw.start();
  const url = 'http://127.0.0.1:' + port;
  try {
    const view = await fetch(url + '/admin');
    assert.equal(view.status,403);
    assert.match(await view.text(), /当前不允许这个来源访问 HTTP 管理/);
    const request = (route: string) => fetch(url + route,{
      method:'POST',headers:{'content-type':'application/json','x-api-key':'k'},
      body: JSON.stringify({items:[{receiverUid:'demo',title:'synthetic'}]}),
    });
    assert.equal((await request('/api/v1/admin/login')).status,403);
    assert.equal((await request('/api/v1/notify')).status,403);
    assert.equal((await fetch(url + '/healthz')).status,200);
    remote = false;
    // Do not reuse a socket whose address was overridden for the synthetic remote case.
    await new Promise<void>(resolve => setImmediate(resolve));
    server.closeIdleConnections();
    const local=await fetch(url + '/admin',{headers:{connection:'close'}});
    assert.equal(local.status,200);
  } finally {
    await gw.stop();
    fs.rmSync(dir,{recursive:true,force:true});
  }
});

test('trusted HTTP LAN scopes actual sockets and preserves management, sender keys, links and ACK', async () => {
  for (const source of ['127.0.0.1', '10.1.2.3', '172.16.5.8', '192.168.9.2', '::ffff:192.168.9.2', 'fd12::1', 'fe80::1%en0'])
    assert.equal(isPrivateLanAddress(source), true, source);
  for (const source of ['example.test', '0.0.0.0', '192.0.2.20', '::ffff:192.0.2.20', '2001:db8::1', '172.32.0.1'])
    assert.equal(isPrivateLanAddress(source), false, source);
  const dir = tmpDir();
  const gw = new Gateway(baseCfg(dir, { transport:'http', allowHttpLan:'trusted' }));
  const server = (gw as unknown as { server: import('node:http').Server }).server;
  let peer = '192.168.1.5';
  const address = (req: import('node:http').IncomingMessage) =>
    Object.defineProperty(req.socket, 'remoteAddress', { value: peer, configurable: true });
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
    assert.equal((await get('/api/v1/admin/notification-policy', auth)).status,403);
    assert.equal((await post('/api/v1/admin/migrate', { host:'other', port:8443 }, auth)).status,403);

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
    peer = '192.0.2.20';
    assert.equal((await get('/admin')).status,403);
    assert.equal((await get('/healthz')).status,403);
    assert.equal((await post('/api/v1/notify', {items:[]}, {'x-api-key':'k'})).status,403);
  } finally {
    await gw.stop();
    fs.rmSync(dir,{recursive:true,force:true});
  }
});
