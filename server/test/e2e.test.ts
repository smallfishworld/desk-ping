import assert from 'node:assert/strict';
import { spawn, type ChildProcess } from 'node:child_process';
import * as fs from 'node:fs';
import * as os from 'node:os';
import * as path from 'node:path';
import { test } from 'node:test';
import { WebSocket } from 'ws';
import { managementHosts } from '../src/config';

/**
 * 端到端实机模拟：以独立进程启动真实网关，走完整链路
 * 首次启动生成初始密码 -> 登录改密 -> agent 注册 -> hub 推送 -> 弹窗确认 -> 历史/日志核查
 */
test('E2E 默认全内网：独立进程、双端口隔离、网页登录、发送、WS 及历史日志', async () => {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'deskping-e2e-'));
  const port = 18500 + Math.floor(Math.random() * 400);
  const adminPort = port + 500;
  const serverEntry = path.join(__dirname, '..', 'src', 'index.js');
  const config = path.join(dir, 'config.json');
  fs.writeFileSync(config, JSON.stringify({}));
  const proc: ChildProcess = spawn(process.execPath, [serverEntry], {
    env: {
      ...process.env,
      DESKPING_PORT: String(port),
      DESKPING_ADMIN_PORT: String(adminPort),
      DESKPING_HOST: '',
      DESKPING_DATA_DIR: dir,
      DESKPING_CONFIG: config,
    },
    stdio: ['ignore', 'pipe', 'pipe'],
  });
  const ip = managementHosts('0.0.0.0')[1] ?? '127.0.0.1';
  const base = `http://${ip}:${port}`;
  const adminBase = `http://${ip}:${adminPort}`;
  try {
    // 等待启动
    let up = false;
    for (let i = 0; i < 50 && !up; i++) {
      try {
        const [rApi, rAdmin] = await Promise.all([fetch(`${base}/healthz`), fetch(`${adminBase}/healthz`)]);
        up = rApi.ok && rAdmin.ok;
      } catch {
        await new Promise((r) => setTimeout(r, 200));
      }
    }
    assert.ok(up, '网关进程应通过默认地址访问');
    assert.equal((await fetch(`http://127.0.0.1:${port}/healthz`)).status, 200);
    assert.equal((await fetch(`http://127.0.0.1:${adminPort}/admin`)).status, 200);
    assert.equal((await fetch(`${base}/admin`)).status, 404, 'API 端口不暴露管理界面');
    assert.equal((await fetch(`${adminBase}/favicon.ico`)).status, 200);

    // 初始密码 txt
    const txtPath = path.join(dir, '管理员初始密码.txt');
    assert.ok(fs.existsSync(txtPath));
    const password = fs.readFileSync(txtPath, 'utf8').match(/初始密码：(\S+)/)![1];

    // 登录 + 强制改密（走管理端口）
    const login = await fetch(`${adminBase}/api/v1/admin/login`, {
      method: 'POST',
      headers: { 'content-type': 'application/json', origin: adminBase },
      body: JSON.stringify({ password }),
    });
    const { token, mustChange } = await login.json();
    assert.equal(mustChange, true);
    const change = await fetch(`${adminBase}/api/v1/admin/change-password`, {
      method: 'POST',
      headers: { 'content-type': 'application/json', authorization: `Bearer ${token}` },
      body: JSON.stringify({ newPassword: 'e2e-admin-password' }),
    });
    assert.equal(change.status, 200);
    assert.ok(!fs.existsSync(txtPath), '改密后 txt 删除');

    const { key } = await (await fetch(adminBase + '/api/v1/admin/apps', {
      method: 'POST', headers: { authorization: 'Bearer ' + token },
      body: JSON.stringify({ action: 'create', id: 'test' }),
    })).json();
    assert.ok(key);
    assert.equal((await fetch(adminBase + '/api/v1/notify', {
      method: 'POST',
      headers: { 'content-type': 'application/json', 'x-api-key': key },
      body: JSON.stringify({ items: [{ receiverUid: 'test_user', title: 'wrong port' }] }),
    })).status, 404, '管理端口不接受 API 推送');
    // agent 注册
    const ws = new WebSocket(`ws://${ip}:${port}/ws`);
    const received: any[] = [];
    ws.on('message', (data) => {
      const m = JSON.parse(data.toString());
      received.push(m);
      if (m.type === 'ping') ws.send(JSON.stringify({ type: 'pong', v: 1 }));
      if (m.type === 'notify') ws.send(JSON.stringify({ type: 'ack', v: 1, id: m.id }));
    });
    await new Promise<void>((resolve, reject) => {
      ws.on('open', resolve);
      ws.on('error', reject);
    });
    ws.send(
      JSON.stringify({ type: 'register', v: 1, username: 'e2euser', machine: 'E2E-PC', platform: 'windows', agentVersion: '0.1.0' }),
    );
    await new Promise((r) => setTimeout(r, 300));
    assert.ok(received.some((m) => m.type === 'registered'));

    // hub 推送：警告应弹窗，成功应抑制
    const push = await fetch(`${base}/api/v1/notify`, {
      method: 'POST',
      headers: { 'content-type': 'application/json', 'x-api-key': key },
      body: JSON.stringify({
        items: [
          { receiverUid: 'e2euser', title: '评审发现问题', body: '2 个缺陷', level: 'warning', url: 'http://hub/r/9' },
          { receiverUid: 'e2euser', title: '评审通过', level: 'success' },
        ],
      }),
    });
    assert.equal(push.status, 200);
    await new Promise((r) => setTimeout(r, 400));
    const notifies = received.filter((m) => m.type === 'notify');
    assert.equal(notifies.length, 1, '只有警告弹窗，成功被抑制');
    assert.equal(notifies[0].title, '评审发现问题');
    assert.equal(notifies[0].url, 'http://hub/r/9');

    // 虚拟测试用户投递与收件箱验证
    const vPush = await fetch(`${base}/api/v1/notify`, {
      method: 'POST',
      headers: { 'content-type': 'application/json', 'x-api-key': key },
      body: JSON.stringify({ items: [{ receiverUid: 'test_user', title: 'E2E 虚拟用户测试', level: 'success' }] }),
    });
    assert.equal(vPush.status, 200);
    const vInbox = await (await fetch(`${adminBase}/api/v1/admin/test-inbox`, {
      headers: { authorization: `Bearer ${token}` },
    })).json();
    assert.equal(vInbox.items.length, 1);
    assert.equal(vInbox.items[0].title, 'E2E 虚拟用户测试');

    // 历史核查
    const hist = await fetch(`${adminBase}/api/v1/admin/history?receiver=e2euser`, {
      headers: { authorization: `Bearer ${token}` },
    });
    const { history } = await hist.json();
    assert.equal(history.length, 2);
    assert.ok(history.some((h: any) => h.status === 'delivered'));
    assert.ok(history.some((h: any) => h.status === 'suppressed'));

    // SSE 实时日志
    const sseText = await new Promise<string>((resolve, reject) => {
      const ctrl = new AbortController();
      fetch(`${adminBase}/api/v1/admin/logs/stream?token=${token}`, { signal: ctrl.signal })
        .then(async (res) => {
          const reader = res.body!.getReader();
          let text = '';
          const timer = setTimeout(() => {
            ctrl.abort();
            resolve(text);
          }, 1500);
          try {
            for (;;) {
              const { done, value } = await reader.read();
              if (done) break;
              text += Buffer.from(value).toString();
              if (text.includes('agent 注册')) {
                clearTimeout(timer);
                ctrl.abort();
                resolve(text);
                break;
              }
            }
          } catch {
            resolve(text);
          }
        })
        .catch(reject);
    });
    assert.match(sseText, /agent 注册/);

    ws.close();
  } finally {
    proc.kill('SIGTERM');
    await new Promise((r) => setTimeout(r, 300));
    fs.rmSync(dir, { recursive: true, force: true });
  }
});
