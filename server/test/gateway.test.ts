import assert from 'node:assert/strict';
import * as fs from 'node:fs';
import * as os from 'node:os';
import * as path from 'node:path';
import { after, before, test } from 'node:test';
import { WebSocket } from 'ws';
import type { GatewayConfig } from '../src/config';
import { Gateway } from '../src/gateway';

let gateway: Gateway;
let base: string;
let dataDir: string;

before(async () => {
  dataDir = fs.mkdtempSync(path.join(os.tmpdir(), 'deskping-test-'));
  const cfg: GatewayConfig = {
    host: '127.0.0.1',
    port: 0,
    dataDir,
    apps: [{ id: 'code-review-hub', key: 'test-key' }],
    adminKey: 'test-admin',
    queueTtlDays: 7,
    maxQueuePerUser: 3,
    heartbeatSec: 30,
    logRetentionDays: 30,
    historyRetentionDays: 90,
    suppressSuccess: true,
  };
  gateway = new Gateway(cfg);
  const port = await gateway.start();
  base = `http://127.0.0.1:${port}`;
});

after(async () => {
  await gateway.stop();
  fs.rmSync(dataDir, { recursive: true, force: true });
});

async function notify(items: unknown[], key = 'test-key'): Promise<{ status: number; body: any }> {
  const res = await fetch(`${base}/api/v1/notify`, {
    method: 'POST',
    headers: { 'content-type': 'application/json', 'x-api-key': key },
    body: JSON.stringify({ items }),
  });
  return { status: res.status, body: await res.json() };
}

function connectAgent(username: string): Promise<{ ws: WebSocket; messages: any[]; waitFor: (t: string) => Promise<any> }> {
  return new Promise((resolve, reject) => {
    const ws = new WebSocket(`${base.replace('http', 'ws')}/ws`);
    const messages: any[] = [];
    const waiters: { type: string; resolve: (m: any) => void }[] = [];
    ws.on('message', (data) => {
      const m = JSON.parse(data.toString());
      messages.push(m);
      const i = waiters.findIndex((w) => w.type === m.type);
      if (i >= 0) waiters.splice(i, 1)[0].resolve(m);
      if (m.type === 'ping') ws.send(JSON.stringify({ type: 'pong', v: 1 }));
    });
    ws.on('error', reject);
    ws.on('open', () => {
      ws.send(JSON.stringify({ type: 'register', v: 1, username, machine: 'PC-01', platform: 'windows', agentVersion: '0.1.0' }));
      resolve({
        ws,
        messages,
        waitFor: (type: string) =>
          new Promise((r) => {
            const found = messages.find((m) => m.type === type);
            if (found) r(found);
            else waiters.push({ type, resolve: r });
          }),
      });
    });
  });
}

test('鉴权失败返回 401', async () => {
  const r = await notify([{ receiverUid: 'zhangsan', title: 'hi' }], 'wrong-key');
  assert.equal(r.status, 401);
});

test('在线投递 + ack 后不再补推', async () => {
  const agent = await connectAgent('ZhangSan');
  await agent.waitFor('registered');
  const r = await notify([{ receiverUid: 'zhangsan', title: '评审完成', body: 'r123 发现 2 个问题', url: 'http://hub/r/1', level: 'warning' }]);
  assert.equal(r.status, 200);
  assert.deepEqual(r.body.rejected, []);
  const msg = await agent.waitFor('notify');
  assert.equal(msg.title, '评审完成');
  assert.equal(msg.level, 'warning');
  assert.equal(msg.app, 'code-review-hub');
  assert.equal(msg.url, 'http://hub/r/1');
  agent.ws.send(JSON.stringify({ type: 'ack', v: 1, id: msg.id }));
  await new Promise((r2) => setTimeout(r2, 100));
  agent.ws.close();

  const agent2 = await connectAgent('zhangsan');
  await agent2.waitFor('registered');
  await new Promise((r2) => setTimeout(r2, 200));
  assert.equal(agent2.messages.filter((m) => m.type === 'notify').length, 0);
  agent2.ws.close();
});

test('离线排队，上线补推', async () => {
  await notify([{ receiverUid: 'lisi', title: '第一条' }, { receiverUid: 'lisi', title: '第二条' }]);
  const agent = await connectAgent('lisi');
  await agent.waitFor('registered');
  await new Promise((r) => setTimeout(r, 200));
  const titles = agent.messages.filter((m) => m.type === 'notify').map((m) => m.title);
  assert.deepEqual(titles, ['第一条', '第二条']);
  agent.ws.close();
});

test('非法条目逐项拒绝，合法条目照常入队', async () => {
  const r = await notify([
    { receiverUid: '', title: 'x' },
    { receiverUid: 'wangwu', title: '' },
    { receiverUid: 'wangwu', title: 'ok', level: 'bogus' },
    { receiverUid: 'wangwu', title: '正常' },
  ]);
  assert.equal(r.status, 200);
  assert.equal(r.body.rejected.length, 3);
  assert.deepEqual(r.body.rejected.map((x: any) => x.index), [0, 1, 2]);
});

test('单用户队列上限', async () => {
  await notify([{ receiverUid: 'capacity', title: 'first' }]);
  const r = await notify([
    { receiverUid: 'capacity', title: 'a' },
    { receiverUid: 'capacity', title: 'b' },
    { receiverUid: 'capacity', title: 'c' },
  ]);
  assert.equal(r.body.rejected.length, 1);
  assert.equal(r.body.rejected[0].reason, 'queue full for receiver');
  assert.equal(r.body.rejected[0].message, r.body.rejected[0].reason);
});

test('停用远程迁移，原样保留通知中的普通报告链接', async () => {
  const agent = await connectAgent('http-text-user');
  await agent.waitFor('registered');
  try {
    const res = await fetch(base + '/api/v1/admin/migrate', {
      method: 'POST',
      headers: { 'content-type': 'application/json', 'x-admin-key': 'test-admin' },
      body: JSON.stringify({ host: 'newhost.local', port: 9443 }),
    });
    assert.equal(res.status, 403);
    const r = await notify([{receiverUid:'http-text-user',title:'demo', url:'https://report.example.test/1'}]);
    assert.deepEqual(r.body.rejected, []);
    const message = await agent.waitFor('notify');
    assert.equal(message.url, 'https://report.example.test/1');
    assert.equal(agent.messages.some((m) => m.type === 'migrate'), false);
  } finally { agent.ws.close(); }
});

test('管理界面与 overview 鉴权', async () => {
  const page = await fetch(`${base}/admin`);
  assert.equal(page.status, 200);
  assert.match(await page.text(), /DeskPing · 网关管理/);

  const noKey = await fetch(`${base}/api/v1/admin/overview`);
  assert.equal(noKey.status, 401);

  const agent = await connectAgent('admincheck');
  await agent.waitFor('registered');
  const res = await fetch(`${base}/api/v1/admin/overview`, { headers: { 'x-admin-key': 'test-admin' } });
  assert.equal(res.status, 200);
  const body = await res.json();
  assert.ok(body.agents.some((a: any) => a.username === 'admincheck' && a.machine === 'PC-01'));
  assert.ok(Array.isArray(body.queue) && Array.isArray(body.audit));

  const testRes = await fetch(`${base}/api/v1/admin/test-notify`, {
    method: 'POST',
    headers: { 'content-type': 'application/json', 'x-admin-key': 'test-admin' },
    body: JSON.stringify({ receiverUid: 'admincheck', title: '管理界面测试', level: 'success' }),
  });
  assert.equal(testRes.status, 200);
  assert.equal((await testRes.json()).online, true);
  const msg = await agent.waitFor('notify');
  assert.equal(msg.title, '管理界面测试');
  agent.ws.close();
});

test('管理员初始密码：随机生成存 txt，强制改密后删除', async () => {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'deskping-auth-'));
  const cfg: GatewayConfig = {
    host: '127.0.0.1', port: 0, dataDir: dir,
    apps: [{ id: 'app', key: 'k' }], adminKey: '',
    queueTtlDays: 7, maxQueuePerUser: 10, heartbeatSec: 30,
    logRetentionDays: 30, historyRetentionDays: 90, suppressSuccess: true,
  };
  const gw = new Gateway(cfg);
  const port = await gw.start();
  const b = `http://127.0.0.1:${port}`;
  try {
    const txtPath = path.join(dir, '管理员初始密码.txt');
    assert.ok(fs.existsSync(txtPath), '初始密码 txt 应存在');
    const password = fs.readFileSync(txtPath, 'utf8').match(/初始密码：(\S+)/)![1];

    const bad = await fetch(`${b}/api/v1/admin/login`, {
      method: 'POST', headers: { 'content-type': 'application/json' },
      body: JSON.stringify({ password: 'wrong' }),
    });
    assert.equal(bad.status, 401);

    const login = await fetch(`${b}/api/v1/admin/login`, {
      method: 'POST', headers: { 'content-type': 'application/json' },
      body: JSON.stringify({ password }),
    });
    assert.equal(login.status, 200);
    const { token, mustChange } = await login.json();
    assert.equal(mustChange, true);

    const restricted = await fetch(`${b}/api/v1/admin/overview`, { headers: { authorization: `Bearer ${token}` } });
    assert.equal(restricted.status, 403);
    const otherSession = (await gw.adminAuth.login(password))!;

    const change = await fetch(`${b}/api/v1/admin/change-password`, {
      method: 'POST',
      headers: { 'content-type': 'application/json', authorization: `Bearer ${token}` },
      body: JSON.stringify({ newPassword: 'my-new-password' }),
    });
    assert.equal(change.status, 200);
    assert.equal(gw.adminAuth.checkToken(otherSession.token), false);
    assert.equal(gw.adminAuth.checkToken(token), true);
    assert.ok(!fs.existsSync(txtPath), '改密后 txt 应自动删除');

    const relogin = await fetch(`${b}/api/v1/admin/login`, {
      method: 'POST', headers: { 'content-type': 'application/json' },
      body: JSON.stringify({ password: 'my-new-password' }),
    });
    assert.equal(relogin.status, 200);
    assert.equal((await relogin.json()).mustChange, false);

    // 日志文件已落盘
    const logFiles = fs.readdirSync(path.join(dir, 'logs'));
    assert.ok(logFiles.some((f) => f.startsWith('gateway-')), '应有日志文件');
  } finally {
    await gw.stop();
    fs.rmSync(dir, { recursive: true, force: true });
  }
});

test('推送记录入历史，ack 后状态 delivered', async () => {
  const agent = await connectAgent('historyuser');
  await agent.waitFor('registered');
  await notify([{ receiverUid: 'historyuser', title: '历史记录测试' }]);
  const msg = await agent.waitFor('notify');
  agent.ws.send(JSON.stringify({ type: 'ack', v: 1, id: msg.id }));
  await new Promise((r) => setTimeout(r, 150));
  const res = await fetch(`${base}/api/v1/admin/history?receiver=historyuser`, {
    headers: { 'x-admin-key': 'test-admin' },
  });
  assert.equal(res.status, 200);
  const { history } = await res.json();
  assert.equal(history.length, 1);
  assert.equal(history[0].title, '历史记录测试');
  assert.equal(history[0].status, 'delivered');
  assert.ok(history[0].deliveredAt > 0);
  agent.ws.close();
});

test('成功无缺陷通知默认抑制：不弹窗、历史记 suppressed', async () => {
  const agent = await connectAgent('quietuser');
  await agent.waitFor('registered');
  const r = await notify([{ receiverUid: 'quietuser', title: '评审通过无缺陷', level: 'success' }]);
  assert.equal(r.status, 200);
  await new Promise((r2) => setTimeout(r2, 250));
  assert.equal(agent.messages.filter((m) => m.type === 'notify').length, 0);
  // 高优先级成功通知不抑制
  await notify([{ receiverUid: 'quietuser', title: '重要里程碑通过', level: 'success', priority: 'high' }]);
  const msg = await agent.waitFor('notify');
  assert.equal(msg.title, '重要里程碑通过');
  const res = await fetch(`${base}/api/v1/admin/history?receiver=quietuser`, {
    headers: { 'x-admin-key': 'test-admin' },
  });
  const { history } = await res.json();
  assert.ok(history.some((h: any) => h.title === '评审通过无缺陷' && h.status === 'suppressed'));
  agent.ws.close();
});

test('队列满时无须弹窗的消息只记历史；管理员测试也遵守容量', async () => {
  const receiverUid = 'suppression-at-capacity';
  await notify([1, 2, 3].map((n) => ({ receiverUid, title: String(n) })));
  const result = await notify([{ receiverUid, title: 'no issues', level: 'success' }]);
  assert.deepEqual(result.body.rejected, []);
  const headers = { 'x-admin-key': 'test-admin' };
  const history = await fetch(base + '/api/v1/admin/history?receiver=' + receiverUid, { headers });
  assert.equal((await history.json()).history.filter((m: any) => m.status === 'suppressed').length, 1);
  const extra = await fetch(base + '/api/v1/admin/test-notify', {
    method: 'POST', headers, body: JSON.stringify({ receiverUid, title: 'extra' }),
  });
  assert.equal(extra.status, 409);
});

test('Hub v0.2.8 四字段契约：HTTP(S) 链接，缺省级别为 info，不从标题猜测结果', async () => {
  const receiverUid = 'hub-user';
  const agent = await connectAgent(receiverUid);
  try {
    await agent.waitFor('registered');
    const result = await notify([
      { receiverUid, title: '评审成功', body: '仍有缺陷', url: 'https://review.test/r/1' },
      { receiverUid, title: 'invalid', url: 'relative' },
    ]);
    assert.deepEqual(result.body.rejected.map((m: any) => m.index), [1]);
    const msg = await agent.waitFor('notify');
    assert.equal(msg.level, 'info');
    assert.equal(msg.url, 'https://review.test/r/1', 'report protocol stays unchanged');
  } finally {
    agent.ws.close();
  }
});

test('客户端注册收到默认策略，后台更新后实时广播给在线客户端', async () => {
  const agent = await connectAgent('policy-user');
  try {
    const reg = await agent.waitFor('registered');
    const initial = reg.clientPolicy;
    assert.ok(initial);
    assert.equal(initial.durationSec, 60);
    assert.equal(initial.historyDays, 365);
    assert.equal(initial.systemNotify, true);
    assert.equal(initial.sound, false);
    assert.equal(initial.force, false);

    const beforeCount = agent.messages.filter((m) => m.type === 'client_policy').length;
    const res = await fetch(`${base}/api/v1/admin/settings`, {
      method: 'POST',
      headers: { 'content-type': 'application/json', 'x-admin-key': 'test-admin' },
      body: JSON.stringify({
        clientDurationSec: 45,
        clientSound: true,
        clientSystemNotify: false,
        clientHistoryDays: 180,
        clientPolicyForce: true,
      }),
    });
    assert.equal(res.status, 200);
    // Wait for broadcasted frame
    const deadline = Date.now() + 2000;
    while (agent.messages.filter((m) => m.type === 'client_policy').length <= beforeCount && Date.now() < deadline) {
      await new Promise((r) => setTimeout(r, 20));
    }
    const pushed = agent.messages.filter((m) => m.type === 'client_policy').at(-1);
    assert.ok(pushed);
    assert.equal(pushed.durationSec, 45);
    assert.equal(pushed.sound, true);
    assert.equal(pushed.systemNotify, false);
    assert.equal(pushed.historyDays, 180);
    assert.equal(pushed.force, true);
    assert.ok(pushed.rev > initial.rev);
  } finally {
    agent.ws.close();
  }
});

test('缺省 level 时按 status 兜底映射，显式 level 优先且「成功」不被抑制', async () => {
  const agent = await connectAgent('status-map-user');
  try {
    await agent.waitFor('registered');
    agent.ws.on('message', (data) => {
      const m = JSON.parse(data.toString());
      if (m.type === 'notify') {
        agent.ws.send(JSON.stringify({ type: 'ack', v: 1, id: m.id }));
      }
    });
    const r1 = await notify([
      { receiverUid: 'status-map-user', title: 'zh fail', status: '失败' },
      { receiverUid: 'status-map-user', title: 'en fail', status: 'failed' },
      { receiverUid: 'status-map-user', title: 'zh warn', status: '警告' },
    ]);
    assert.equal(r1.status, 200);
    assert.deepEqual(r1.body.rejected, []);
    const waitCount = async (want: number) => {
      const deadline = Date.now() + 2000;
      while (agent.messages.filter((m) => m.type === 'notify').length < want && Date.now() < deadline) {
        await new Promise((res) => setTimeout(res, 20));
      }
    };
    await waitCount(3);

    const r2 = await notify([
      { receiverUid: 'status-map-user', title: 'en warn', status: 'warning' },
      { receiverUid: 'status-map-user', title: 'legacy ok', status: '成功' },
      { receiverUid: 'status-map-user', title: 'passed ok', status: '通过' },
    ]);
    assert.equal(r2.status, 200);
    assert.deepEqual(r2.body.rejected, []);
    await waitCount(5);

    const r3 = await notify([
      { receiverUid: 'status-map-user', title: 'explicit level', status: '失败', level: 'warning' },
      { receiverUid: 'status-map-user', title: 'bad status type', status: 123 },
      { receiverUid: 'status-map-user', title: 'status too long', status: 'x'.repeat(65) },
    ]);
    assert.equal(r3.status, 200);
    assert.equal(r3.body.rejected.length, 2);
    assert.equal(r3.body.rejected[0].index, 1);
    assert.equal(r3.body.rejected[0].reason, 'invalid status');
    assert.equal(r3.body.rejected[1].index, 2);
    assert.equal(r3.body.rejected[1].reason, 'invalid status');
    await waitCount(6);

    const levels = Object.fromEntries(
      agent.messages.filter((m) => m.type === 'notify').map((m) => [m.title, m.level]),
    );
    assert.deepEqual(levels, {
      'zh fail': 'error',
      'en fail': 'error',
      'zh warn': 'warning',
      'en warn': 'warning',
      'legacy ok': 'info',
      'explicit level': 'warning',
    });
    assert.equal('passed ok' in levels, false);
  } finally {
    agent.ws.close();
  }
});
