import assert from 'node:assert/strict';
import * as dgram from 'node:dgram';
import * as fs from 'node:fs';
import * as https from 'node:https';
import * as os from 'node:os';
import * as path from 'node:path';
import { test } from 'node:test';
import { WebSocket } from 'ws';
import type { GatewayConfig } from '../src/config';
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
  const gw = new Gateway(baseCfg(dir, { discoveryPort }));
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
