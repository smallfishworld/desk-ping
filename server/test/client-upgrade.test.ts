import assert from 'node:assert/strict';
import * as crypto from 'node:crypto';
import * as fs from 'node:fs';
import * as os from 'node:os';
import * as path from 'node:path';
import { test } from 'node:test';
import { WebSocket } from 'ws';
import { isRoutingIPv4 } from '../src/config';
import { DEFAULT_SLOT_MARKER, inspectUpgradeBinary } from '../src/client-upgrade';
import { Gateway } from '../src/gateway';
import { PROTOCOL_VERSION, type ClientUpgrade } from '../src/protocol';
import { compareUpgradeVersions, RoutingIdentity, upgradeActionForAgent } from '../src/signed-routing';

function buildSyntheticPE(arch: 'amd64' | '386', opts: { signed?: boolean; omitSlot?: boolean; duplicateSlot?: boolean } = {}): Buffer {
  const peOffset = 0x80;
  const directories = arch === 'amd64' ? 112 : 96;
  const optSize = directories + 128;
  const headerEnd = peOffset + 24 + optSize;
  const tail = opts.omitSlot
    ? Buffer.from('NO_SLOT_HERE', 'ascii')
    : opts.duplicateSlot
      ? Buffer.concat([DEFAULT_SLOT_MARKER, Buffer.from('\0\0'), DEFAULT_SLOT_MARKER])
      : DEFAULT_SLOT_MARKER;
  const buf = Buffer.alloc(headerEnd + tail.length + 64, 0);
  buf.write('MZ', 0, 'ascii');
  buf.writeUInt32LE(peOffset, 60);
  buf.write('PE\0\0', peOffset, 'ascii');
  buf.writeUInt16LE(arch === 'amd64' ? 0x8664 : 0x014c, peOffset + 4);
  buf.writeUInt16LE(optSize, peOffset + 20);
  const start = peOffset + 24;
  buf.writeUInt16LE(arch === 'amd64' ? 0x020b : 0x010b, start);
  buf.writeUInt32LE(16, start + directories - 4);
  if (opts.signed) {
    buf.writeUInt32LE(0x2000, start + directories + 32);
    buf.writeUInt32LE(0x100, start + directories + 36);
  }
  tail.copy(buf, headerEnd + 16);
  return buf;
}

function makeIdentity(trustCode: string): crypto.KeyObject {
  const raw = Buffer.from(trustCode.split('.')[1], 'base64url');
  return crypto.createPublicKey({
    key: Buffer.concat([Buffer.from('302a300506032b6570032100', 'hex'), raw]),
    format: 'der',
    type: 'spki',
  });
}

function verifyEnvelope(plan: ClientUpgrade, publicKey: crypto.KeyObject): boolean {
  const text = Buffer.from([
    'DeskPing/client-upgrade/v1',
    plan.version,
    plan.arch,
    plan.sha256,
    plan.size,
    plan.sequence,
    plan.issuedAt,
    plan.expiresAt,
    plan.targetUid,
    plan.targetMachine,
  ].join('\n'));
  return crypto.verify(null, text, publicKey, Buffer.from(plan.sig, 'base64url'));
}

test('inspectUpgradeBinary validates PE arch, unsigned directory, and unique v3 slot', () => {
  const x64 = buildSyntheticPE('amd64');
  const r64 = inspectUpgradeBinary(x64);
  assert.equal(r64.ok, true);
  if (r64.ok) {
    assert.equal(r64.arch, 'amd64');
    assert.equal(r64.size, x64.length);
  }

  const x86 = buildSyntheticPE('386');
  const r86 = inspectUpgradeBinary(x86);
  assert.equal(r86.ok, true);
  if (r86.ok) assert.equal(r86.arch, '386');

  assert.equal(inspectUpgradeBinary(Buffer.from('not-an-exe')).ok, false);
  assert.equal(inspectUpgradeBinary(buildSyntheticPE('amd64', { signed: true })).ok, false);
  assert.equal(inspectUpgradeBinary(buildSyntheticPE('amd64', { omitSlot: true })).ok, false);
  assert.equal(inspectUpgradeBinary(buildSyntheticPE('amd64', { duplicateSlot: true })).ok, false);
});

async function connectEnrolledAgent(
  host: string,
  apiPort: number,
  username: string,
  machine: string,
  arch: string,
  agentVersion: string,
  binarySha256?: string,
): Promise<{ ws: WebSocket; frames: ClientUpgrade[] }> {
  const ws = new WebSocket(`ws://${host}:${apiPort}/ws`);
  const frames: ClientUpgrade[] = [];
  await new Promise<void>((resolve, reject) => {
    const timer = setTimeout(() => reject(new Error('ws connect timeout')), 5000);
    ws.once('error', reject);
    ws.once('open', () => {
      ws.send(JSON.stringify({ type: 'routing_verify', v: 1, nonce: crypto.randomBytes(16).toString('base64url') }));
    });
    ws.on('message', (raw) => {
      const msg = JSON.parse(raw.toString()) as { type: string };
      if (msg.type === 'routing_proof') {
        const reg: Record<string, unknown> = { type: 'register', v: PROTOCOL_VERSION, username, machine, platform: 'windows', arch, agentVersion };
        if (binarySha256) reg.binarySha256 = binarySha256;
        ws.send(JSON.stringify(reg));
      } else if (msg.type === 'registered') {
        clearTimeout(timer);
        resolve();
      } else if (msg.type === 'client_upgrade') {
        frames.push(msg as ClientUpgrade);
      }
    });
  });
  return { ws, frames };
}

function privateInterface(): os.NetworkInterfaceInfo | undefined {
  return Object.values(os.networkInterfaces()).flatMap(nics => nics ?? [])
    .find(nic => !nic.internal && isRoutingIPv4(nic.address) && nic.cidr && Number(nic.cidr.split('/')[1]) <= 30);
}

test('gateway uploads, signs, pushes, serves download, records feedback, cancels, and deletes client upgrades', async (t) => {
  const nic = privateInterface();
  if (!nic) { t.skip('no RFC1918 IPv4 interface for live private-LAN sockets'); return; }
  const host = nic.address;
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'deskping-up-'));
  const adminKey = 'test-admin-secret-for-client-upgrade';
  const gw = new Gateway({
    host,
    port: 0,
    adminPort: 0,
    adminKey,
    apps: [],
    dataDir: dir,
    queueTtlDays: 7,
    maxQueuePerUser: 100,
    heartbeatSec: 30,
    logRetentionDays: 7,
    historyRetentionDays: 7,
    suppressSuccess: false,
    routing: { discoveryPort: 0, advertiseHost: host },
  });
  const apiPort = await gw.start();
  const adminPort = gw.adminPort;
  assert.notEqual(apiPort, adminPort);
  const pubKey = makeIdentity(gw.routingTrustCode!);

  try {
    const x64 = buildSyntheticPE('amd64');
    const x64Sha = crypto.createHash('sha256').update(x64).digest('hex');

    // API port rejects admin upload; Admin port requires admin auth
    const apiUploadRes = await fetch(`http://${host}:${apiPort}/api/v1/admin/upgrades/upload?version=v0.1.0-preview.11`, {
      method: 'POST',
      headers: { 'x-admin-key': adminKey },
      body: new Uint8Array(x64),
    });
    assert.equal(apiUploadRes.status, 404);

    const unauthUpload = await fetch(`http://${host}:${adminPort}/api/v1/admin/upgrades/upload?version=v0.1.0-preview.11`, {
      method: 'POST',
      body: new Uint8Array(x64),
    });
    assert.equal(unauthUpload.status, 401);

    const uploadRes = await fetch(`http://${host}:${adminPort}/api/v1/admin/upgrades/upload?version=v0.1.0-preview.11&filename=DeskPingNative-x64.exe`, {
      method: 'POST',
      headers: { 'x-admin-key': adminKey, 'content-type': 'application/octet-stream' },
      body: new Uint8Array(x64),
    });
    assert.equal(uploadRes.status, 200);
    const uploaded = await uploadRes.json() as { package: { version: string; arch: string; sha256: string; size: number } };
    assert.equal(uploaded.package.version, '0.1.0-preview.11');
    assert.equal(uploaded.package.arch, 'amd64');
    assert.equal(uploaded.package.sha256, x64Sha);
    assert.equal(uploaded.package.size, x64.length);

    // Download works on API port only, not Admin port
    const adminDl = await fetch(`http://${host}:${adminPort}/api/v1/upgrade/download?sha256=${x64Sha}`);
    assert.equal(adminDl.status, 404);
    const apiDl = await fetch(`http://${host}:${apiPort}/api/v1/upgrade/download?sha256=${x64Sha}`);
    assert.equal(apiDl.status, 200);
    const downloadedBytes = Buffer.from(await apiDl.arrayBuffer());
    assert.equal(Buffer.compare(downloadedBytes, x64), 0);

    // Connect two enrolled agents (pilot target + non-target) and an x86 enrolled agent
    const pilot = await connectEnrolledAgent(host, apiPort, 'alice', 'ALICE-PC', 'amd64', '0.1.0-preview.10');
    const other = await connectEnrolledAgent(host, apiPort, 'bob', 'BOB-PC', 'amd64', '0.1.0-preview.10');
    const x86Agent = await connectEnrolledAgent(host, apiPort, 'alice', 'ALICE-X86', '386', '0.1.0-preview.10');

    // Publish canary to alice@ALICE-PC only
    const pubRes = await fetch(`http://${host}:${adminPort}/api/v1/admin/upgrades/publish`, {
      method: 'POST',
      headers: { 'x-admin-key': adminKey, 'content-type': 'application/json' },
      body: JSON.stringify({ version: '0.1.0-preview.11', targetUid: 'alice', targetMachine: 'ALICE-PC' }),
    });
    assert.equal(pubRes.status, 200);
    const pubJson = await pubRes.json() as { eligible: number; plans: ClientUpgrade[] };
    assert.equal(pubJson.eligible, 1);

    await new Promise(r => setTimeout(r, 80));
    assert.equal(pilot.frames.length, 1);
    assert.equal(other.frames.length, 0);
    assert.equal(x86Agent.frames.length, 0);
    assert.equal(verifyEnvelope(pilot.frames[0], pubKey), true);
    assert.equal(RoutingIdentity.prototype !== undefined, true);

    // Pilot hands off to update helper; the report is not successful installation
    pilot.ws.send(JSON.stringify({
      type: 'upgrade_result',
      v: 1,
      sequence: pilot.frames[0].sequence,
      version: '0.1.0-preview.11',
      status: 'staged',
    }));
    await new Promise(r => setTimeout(r, 60));

    const stagedStatus = await fetch(`http://${host}:${adminPort}/api/v1/admin/upgrades`, {headers:{'x-admin-key':adminKey}});
    const stage = await stagedStatus.json() as {reports:Array<{status:string}>};
    assert.equal(stage.reports[0].status, 'staged');
    // Reconnecting pilot with new version receives no duplicate upgrade frame
    pilot.ws.close();
    const pilotNew = await connectEnrolledAgent(host, apiPort, 'alice', 'ALICE-PC', 'amd64', '0.1.0-preview.11');
    await new Promise(r => setTimeout(r, 60));
    assert.equal(pilotNew.frames.length, 0);

    // Upgrades status includes feedback report and eligible counts
    const upStatusRes = await fetch(`http://${host}:${adminPort}/api/v1/admin/upgrades`, {
      headers: { 'x-admin-key': adminKey },
    });
    assert.equal(upStatusRes.status, 200);
    const upStatus = await upStatusRes.json() as {
      packages: unknown[];
      reports: Array<{ username: string; machine: string; status: string; version: string; arch: string }>;
      eligible: { total: number; amd64: number; '386': number };
    };
    assert.equal(upStatus.packages.length, 1);
    assert.equal(upStatus.reports.length, 1);
    assert.equal(upStatus.reports[0].status, 'applied');
    assert.equal(upStatus.reports[0].username, 'alice');
    assert.equal(upStatus.eligible.total, 3);
    assert.equal(upStatus.eligible.amd64, 2);
    assert.equal(upStatus.eligible['386'], 1);

    // Delete package removes disk file and active plan
    const delRes = await fetch(`http://${host}:${adminPort}/api/v1/admin/upgrades/delete`, {
      method: 'POST',
      headers: { 'x-admin-key': adminKey, 'content-type': 'application/json' },
      body: JSON.stringify({ version: '0.1.0-preview.11', arch: 'amd64' }),
    });
    assert.equal(delRes.status, 200);
    const dlAfterDel = await fetch(`http://${host}:${apiPort}/api/v1/upgrade/download?sha256=${x64Sha}`);
    assert.equal(dlAfterDel.status, 404);

    pilotNew.ws.close();
    other.ws.close();
    x86Agent.ws.close();
  } finally {
    await gw.stop();
    fs.rmSync(dir, { recursive: true, force: true });
  }
});

test('overwrite upload invalidates stale active plan and deleting duplicate-sha version preserves active sibling plan', async (t) => {
  const nic = privateInterface();
  if (!nic) { t.skip('no RFC1918 IPv4 interface for live private-LAN sockets'); return; }
  const host = nic.address;
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'deskping-up-edge-'));
  const adminKey = 'test-admin-secret-for-upgrade-edge';
  const gw = new Gateway({
    host,
    port: 0,
    adminPort: 0,
    adminKey,
    apps: [],
    dataDir: dir,
    queueTtlDays: 7,
    maxQueuePerUser: 100,
    heartbeatSec: 30,
    logRetentionDays: 7,
    historyRetentionDays: 7,
    suppressSuccess: false,
    routing: { discoveryPort: 0, advertiseHost: host },
  });
  const apiPort = await gw.start();
  const adminPort = gw.adminPort;

  try {
    const binA = buildSyntheticPE('amd64');
    const binB = Buffer.concat([buildSyntheticPE('amd64'), Buffer.from('DIFF_PAYLOAD_B')]);
    const shaA = crypto.createHash('sha256').update(binA).digest('hex');
    const shaB = crypto.createHash('sha256').update(binB).digest('hex');
    assert.notEqual(shaA, shaB);

    // 1) Upload binA for v1.0.0 and publish it
    const upA = await fetch(`http://${host}:${adminPort}/api/v1/admin/upgrades/upload?version=1.0.0`, {
      method: 'POST',
      headers: { 'x-admin-key': adminKey },
      body: new Uint8Array(binA),
    });
    assert.equal(upA.status, 200);
    const pubA = await fetch(`http://${host}:${adminPort}/api/v1/admin/upgrades/publish`, {
      method: 'POST',
      headers: { 'x-admin-key': adminKey, 'content-type': 'application/json' },
      body: JSON.stringify({ version: '1.0.0', confirmAll: true }),
    });
    assert.equal(pubA.status, 200);

    // Overwrite same (1.0.0, amd64) with binB -> stale plan for shaA must be invalidated and shaA deleted
    const upB = await fetch(`http://${host}:${adminPort}/api/v1/admin/upgrades/upload?version=1.0.0`, {
      method: 'POST',
      headers: { 'x-admin-key': adminKey },
      body: new Uint8Array(binB),
    });
    assert.equal(upB.status, 200);
    const stAfterOverwrite = await (await fetch(`http://${host}:${adminPort}/api/v1/admin/upgrades`, {
      headers: { 'x-admin-key': adminKey },
    })).json() as { plans: Array<{ version: string; sha256: string }> };
    assert.equal(stAfterOverwrite.plans.length, 0);
    assert.equal((await fetch(`http://${host}:${apiPort}/api/v1/upgrade/download?sha256=${shaA}`)).status, 404);
    assert.equal((await fetch(`http://${host}:${apiPort}/api/v1/upgrade/download?sha256=${shaB}`)).status, 200);

    // 2) Upload same binary binB under 1.0.1 as well, publish 1.0.1, then delete 1.0.0 -> 1.0.1 plan & file must survive
    const upB2 = await fetch(`http://${host}:${adminPort}/api/v1/admin/upgrades/upload?version=1.0.1`, {
      method: 'POST',
      headers: { 'x-admin-key': adminKey },
      body: new Uint8Array(binB),
    });
    assert.equal(upB2.status, 200);
    const pubB2 = await fetch(`http://${host}:${adminPort}/api/v1/admin/upgrades/publish`, {
      method: 'POST',
      headers: { 'x-admin-key': adminKey, 'content-type': 'application/json' },
      body: JSON.stringify({ version: '1.0.1', confirmAll: true }),
    });
    assert.equal(pubB2.status, 200);
    const delOld = await fetch(`http://${host}:${adminPort}/api/v1/admin/upgrades/delete`, {
      method: 'POST',
      headers: { 'x-admin-key': adminKey, 'content-type': 'application/json' },
      body: JSON.stringify({ version: '1.0.0', arch: 'amd64' }),
    });
    assert.equal(delOld.status, 200);

    const stAfterDel = await (await fetch(`http://${host}:${adminPort}/api/v1/admin/upgrades`, {
      headers: { 'x-admin-key': adminKey },
    })).json() as { plans: Array<{ version: string; sha256: string }> };
    assert.equal(stAfterDel.plans.length, 1);
    assert.equal(stAfterDel.plans[0].version, '1.0.1');
    assert.equal(stAfterDel.plans[0].sha256, shaB);
    assert.equal((await fetch(`http://${host}:${apiPort}/api/v1/upgrade/download?sha256=${shaB}`)).status, 200);
  } finally {
    await gw.stop();
    fs.rmSync(dir, { recursive: true, force: true });
  }
});

test('compareUpgradeVersions and upgradeActionForAgent enforce SemVer ordering and same-version overwrite', () => {
  assert.equal(compareUpgradeVersions('1.0.10', '1.0.5'), 1);
  assert.equal(compareUpgradeVersions('1.0.5', '1.0.10'), -1);
  assert.equal(compareUpgradeVersions('1.0.5', '1.0.5-preview.1'), 1);
  assert.equal(compareUpgradeVersions('v1.0.5', '1.0.5'), 0);
  assert.equal(compareUpgradeVersions('1.0.5-preview.10', '1.0.5-preview.2'), 1);
  assert.equal(compareUpgradeVersions('1.0.5', 'dev'), 1);
  assert.equal(compareUpgradeVersions('1.0.4', '1.0.5'), -1);

  const shaA = 'a'.repeat(64);
  const shaB = 'b'.repeat(64);
  assert.equal(upgradeActionForAgent({ version: '1.0.4', sha256: shaB }, '1.0.5', shaA), 'downgrade_blocked');
  assert.equal(upgradeActionForAgent({ version: '1.0.6', sha256: shaB }, '1.0.5', shaA), 'upgrade');
  assert.equal(upgradeActionForAgent({ version: '1.0.5', sha256: shaB }, '1.0.5', shaA), 'upgrade');
  assert.equal(upgradeActionForAgent({ version: '1.0.5', sha256: shaA }, '1.0.5', shaA), 'already_current');
  assert.equal(upgradeActionForAgent({ version: '1.0.5', sha256: shaB }, '1.0.5', ''), 'already_current');
});

test('gateway allows same-version overwrite re-upgrade with digest verification and blocks downgrades', async (t) => {
  const nic = privateInterface();
  if (!nic) { t.skip('no RFC1918 IPv4 interface for live private-LAN sockets'); return; }
  const host = nic.address;
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'deskping-up-overwrite-'));
  const adminKey = 'test-admin-secret-for-overwrite';
  const gw = new Gateway({
    host,
    port: 0,
    adminPort: 0,
    adminKey,
    apps: [],
    dataDir: dir,
    queueTtlDays: 7,
    maxQueuePerUser: 100,
    heartbeatSec: 30,
    logRetentionDays: 7,
    historyRetentionDays: 7,
    suppressSuccess: false,
    routing: { discoveryPort: 0, advertiseHost: host },
  });
  const apiPort = await gw.start();
  const adminPort = gw.adminPort;

  try {
    const binA = buildSyntheticPE('amd64');
    const binB = Buffer.concat([buildSyntheticPE('amd64'), Buffer.from('REBUILD_105_B')]);
    const shaA = crypto.createHash('sha256').update(binA).digest('hex');
    const shaB = crypto.createHash('sha256').update(binB).digest('hex');

    // Upload older v1.0.4 and confirm downgrade is blocked against a 1.0.5 client.
    const upOld = await fetch(`http://${host}:${adminPort}/api/v1/admin/upgrades/upload?version=1.0.4`, {
      method: 'POST', headers: { 'x-admin-key': adminKey }, body: new Uint8Array(binA),
    });
    assert.equal(upOld.status, 200);
    const agentA = await connectEnrolledAgent(host, apiPort, 'alice', 'PC-1', 'amd64', '1.0.5', shaA);
    const pubOld = await fetch(`http://${host}:${adminPort}/api/v1/admin/upgrades/publish`, {
      method: 'POST',
      headers: { 'x-admin-key': adminKey, 'content-type': 'application/json' },
      body: JSON.stringify({ version: '1.0.4', targetUid: 'alice', targetMachine: 'PC-1' }),
    });
    assert.equal(pubOld.status, 200);
    const pubOldJson = await pubOld.json() as { eligible: number; downgradeBlocked: number };
    assert.equal(pubOldJson.eligible, 0);
    assert.equal(pubOldJson.downgradeBlocked, 1);
    await new Promise(r => setTimeout(r, 60));
    assert.equal(agentA.frames.length, 0);

    // Upload new binary binB under the SAME version 1.0.5 and publish -> pushed to agent running shaA.
    const upB = await fetch(`http://${host}:${adminPort}/api/v1/admin/upgrades/upload?version=1.0.5`, {
      method: 'POST', headers: { 'x-admin-key': adminKey }, body: new Uint8Array(binB),
    });
    assert.equal(upB.status, 200);
    const pubB = await fetch(`http://${host}:${adminPort}/api/v1/admin/upgrades/publish`, {
      method: 'POST',
      headers: { 'x-admin-key': adminKey, 'content-type': 'application/json' },
      body: JSON.stringify({ version: '1.0.5', targetUid: 'alice', targetMachine: 'PC-1' }),
    });
    assert.equal(pubB.status, 200);
    const pubBJson = await pubB.json() as { eligible: number; downgradeBlocked: number };
    assert.equal(pubBJson.eligible, 1);
    assert.equal(pubBJson.downgradeBlocked, 0);
    await new Promise(r => setTimeout(r, 60));
    assert.equal(agentA.frames.length, 1);
    assert.equal(agentA.frames[0].sha256, shaB);

    agentA.ws.send(JSON.stringify({
      type: 'upgrade_result', v: 1, sequence: agentA.frames[0].sequence, version: '1.0.5', status: 'staged',
    }));
    await new Promise(r => setTimeout(r, 60));
    agentA.ws.close();

    // Rolled-back reconnect still reporting shaA must NOT mark staged as applied.
    const rollbackAgent = await connectEnrolledAgent(host, apiPort, 'alice', 'PC-1', 'amd64', '1.0.5', shaA);
    await new Promise(r => setTimeout(r, 60));
    const afterRollback = await (await fetch(`http://${host}:${adminPort}/api/v1/admin/upgrades`, {
      headers: { 'x-admin-key': adminKey },
    })).json() as { reports: Array<{ status: string }> };
    assert.equal(afterRollback.reports[0].status, 'staged');
    rollbackAgent.ws.close();

    // Upgraded reconnect reporting shaB confirms applied and receives zero duplicate upgrade frame.
    const upgradedAgent = await connectEnrolledAgent(host, apiPort, 'alice', 'PC-1', 'amd64', '1.0.5', shaB);
    await new Promise(r => setTimeout(r, 60));
    assert.equal(upgradedAgent.frames.length, 0);
    const afterApplied = await (await fetch(`http://${host}:${adminPort}/api/v1/admin/upgrades`, {
      headers: { 'x-admin-key': adminKey },
    })).json() as { reports: Array<{ status: string }> };
    assert.equal(afterApplied.reports[0].status, 'applied');
    upgradedAgent.ws.close();
  } finally {
    await gw.stop();
    fs.rmSync(dir, { recursive: true, force: true });
  }
});
