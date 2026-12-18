import assert from 'node:assert/strict';
import * as fs from 'node:fs';
import * as https from 'node:https';
import * as os from 'node:os';
import * as path from 'node:path';
import { once } from 'node:events';
import { test } from 'node:test';
import { WebSocket } from 'ws';
import type { GatewayConfig } from '../src/config';
import { Gateway } from '../src/gateway';

const cert = path.resolve(__dirname, '..', '..', 'test', 'fixtures-cert.pem');
const key = path.resolve(__dirname, '..', '..', 'test', 'fixtures-key.pem');

function config(dir: string, tls = true): GatewayConfig {
  return {
    host: '127.0.0.1', port: 0, dataDir: dir, apps: [{ id: 'app', key: 'fixture-app' }],
    adminKey: 'fixture-admin', queueTtlDays: 7, maxQueuePerUser: 200, heartbeatSec: 30,
    discoveryPort: 0, logRetentionDays: 30, historyRetentionDays: 90, suppressSuccess: false,
    ...(tls ? { tls: { cert, key } } : {}),
  };
}

function request(port: number, suffix: string, body?: unknown, headers: Record<string, string> = {}) {
  return new Promise<{ code: number; body: any }>((resolve, reject) => {
    const req = https.request({
      host: '127.0.0.1', port, path: '/api/v1/admin/' + suffix,
      method: body === undefined ? 'GET' : 'POST',
      ca: fs.readFileSync(cert), servername: 'localhost',
      headers: { 'content-type': 'application/json', ...headers },
    }, (res) => {
      let data = '';
      res.setEncoding('utf8');
      res.on('data', (part: string) => data += part);
      res.on('end', () => resolve({ code: res.statusCode!, body: JSON.parse(data) }));
      res.on('error', reject);
    });
    req.on('error', reject);
    req.end(body === undefined ? undefined : JSON.stringify(body));
  });
}

async function connect(port: number, supported: boolean, tls = true) {
  const options = tls ? { ca: fs.readFileSync(cert), servername: 'localhost' } : {};
  const ws = new WebSocket((tls ? 'wss' : 'ws') + '://127.0.0.1:' + port + '/ws', options);
  const messages: any[] = [];
  const waiters: (() => void)[] = [];
  ws.on('message', (data) => {
    const msg = JSON.parse(data.toString());
    messages.push(msg);
    for (const wake of [...waiters]) wake();
    if (msg.type === 'ping') ws.send('{"v":1,"type":"pong"}');
  });
  function wait(type: string, revision?: number): Promise<any> {
    return new Promise((resolve, reject) => {
      const cleanup = () => { clearTimeout(timer); waiters.splice(waiters.indexOf(check), 1); };
      const timer = setTimeout(() => { cleanup(); reject(new Error('missing ' + type)); }, 2000);
      const check = () => {
        const found = messages.find((m) => m.type === type && (revision === undefined || m.revision === revision));
        if (found) { cleanup(); resolve(found); }
      };
      waiters.push(check);
      check();
    });
  }
  await once(ws, 'open');
  ws.send(JSON.stringify({ type: 'register', v: 1, username: supported ? 'fixture-new' : 'fixture-legacy',
    notificationPolicy: supported || undefined }));
  await wait('registered');
  return { ws, wait, messages };
}

async function adminHeaders(gw: Gateway, port: number, first = true): Promise<Record<string, string>> {
  const path = gw.adminAuth.initialPasswordPath;
  const password = first ? fs.readFileSync(path, 'utf8').match(/初始密码：(\S+)/)![1] : 'fixture-new-password';
  const session = await request(port, 'login', { password });
  assert.equal(session.code, 200);
  const headers = { authorization: 'Bearer ' + session.body.token };
  if (first) {
    assert.equal((await request(port, 'notification-policy', { durationSec: 4, sound: true }, headers)).code, 403);
    assert.equal((await request(port, 'change-password', { newPassword: 'fixture-new-password' }, headers)).code, 200);
  }
  return headers;
}

test('WSS 受管设置：校验、旧版兼容、版本确认、重启补发、撤销', async () => {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'dp-policy-'));
  let gw = new Gateway(config(dir));
  try {
    let port = await gw.start();
    let headers = await adminHeaders(gw, port);
    const old = await connect(port, false);
    const client = await connect(port, true);
    await client.wait('notificationPolicy', 1);
    assert.equal((await request(port, 'notification-policy', { durationSec: 4, sound: true },
      { 'x-admin-key': 'fixture-admin' })).code, 401);
    assert.equal((await request(port, 'notification-policy', { durationSec: 4, sound: true, other: true }, headers)).code, 400);
    assert.equal((await request(port, 'notification-policy', { durationSec: 61, sound: true }, headers)).code, 400);
    const publish = await request(port, 'notification-policy', { durationSec: 11, sound: true }, headers);
    assert.equal(publish.code, 200);
    assert.equal(publish.body.revision, 2);
    assert.equal(publish.body.supportedOnline, 1);
    assert.equal(publish.body.appliedOnline, 0);
    const applied = await client.wait('notificationPolicy', 2);
    assert.equal(applied.durationSec, 11);
    assert.equal(applied.sound, true);
    client.ws.send('{"v":1,"type":"notificationPolicyAck","revision":1}');
    assert.equal((await request(port, 'notification-policy', undefined, headers)).body.appliedOnline, 0);
    client.ws.send('{"v":1,"type":"notificationPolicyAck","revision":2}');
    let count = 0;
    for (let i = 0; i < 15 && !count; i++) {
      count = (await request(port, 'notification-policy', undefined, headers)).body.appliedOnline;
      if (!count) await new Promise((r) => setTimeout(r, 10));
    }
    assert.equal(count, 1);
    assert.equal(old.messages.some((m) => m.type === 'notificationPolicy'), false);

    await gw.stop();
    gw = new Gateway(config(dir));
    port = await gw.start();
    headers = await adminHeaders(gw, port, false);
    const reconnected = await connect(port, true);
    assert.equal((await reconnected.wait('notificationPolicy', 2)).durationSec, 11);
    assert.equal((await request(port, 'notification-policy', null, headers)).code, 200);
    const revoked = await reconnected.wait('notificationPolicy', 3);
    assert.equal(revoked.durationSec, null);
    assert.equal(revoked.sound, null);
  } finally {
    await gw.stop();
    fs.rmSync(dir, { recursive: true, force: true });
  }
});

test('明文网关不启用客户端通知设置', async () => {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'dp-policy-dev-'));
  const gw = new Gateway(config(dir, false));
  try {
    const port = await gw.start();
    const client = await connect(port, true, false);
    const response = await fetch('http://127.0.0.1:' + port + '/api/v1/admin/notification-policy');
    assert.equal(response.status, 403);
    assert.equal(client.messages.some((m) => m.type === 'notificationPolicy'), false);
  } finally {
    await gw.stop();
    fs.rmSync(dir, { recursive: true, force: true });
  }
});

test('HTTPS 保留受信任客户端的报告链接和迁移通道', async () => {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'dp-https-delivery-'));
  const gw = new Gateway(config(dir));
  try {
    const port = await gw.start();
    const headers = await adminHeaders(gw, port);
    const client = await connect(port, true);
    const sent = await request(port, 'test-notify', {
      receiverUid: 'fixture-new', title: 'synthetic HTTPS', url: 'https://reports.example.test/1',
    }, headers);
    assert.equal(sent.code, 200);
    assert.equal((await client.wait('notify')).url, 'https://reports.example.test/1');
    const moved = await request(port, 'migrate', {host:'gateway.example.test',port:9443}, headers);
    assert.equal(moved.code, 200);
    const notice = await client.wait('migrate');
    assert.equal(notice.host, 'gateway.example.test');
    assert.equal(notice.port, 9443);
  } finally {
    await gw.stop();
    fs.rmSync(dir,{recursive:true,force:true});
  }
});
