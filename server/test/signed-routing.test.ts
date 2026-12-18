import assert from 'node:assert/strict';
import { randomBytes } from 'node:crypto';
import { createSocket } from 'node:dgram';
import { once } from 'node:events';
import { copyFileSync, mkdtempSync, rmSync, statSync, writeFileSync } from 'node:fs';
import { BlockList } from 'node:net';
import { networkInterfaces, tmpdir } from 'node:os';
import { join } from 'node:path';
import { test } from 'node:test';
import { setTimeout as delay } from 'node:timers/promises';
import { WebSocket } from 'ws';
import { isRoutingIPv4, loadConfig, type GatewayConfig } from '../src/config';
import { Gateway } from '../src/gateway';
import type { RoutingMigration } from '../src/protocol';
import { RoutingIdentity, MIGRATION_TTL_MS, selectDiscoveryInterfaces } from '../src/signed-routing';
import { Store } from '../src/store';

const keyFile = 'routing-ed25519.pem';
const adminKey = 'test-only-routing-admin-key';
const nonce = (): string => randomBytes(16).toString('base64url');

test('signed proof byte contract, purpose, endpoint, challenge, validity and persistent identity', t => {
  const dir = mkdtempSync(join(tmpdir(), 'desk-ping-proof-'));
  t.after(() => rmSync(dir, { recursive: true, force: true }));
  const first = new RoutingIdentity(dir, 8444, null);
  const retained = new RoutingIdentity(dir, 0, first.fingerprint);
  assert.equal(first.trustCode, 'DP1.' + first.fingerprint + '.8444');
  assert.equal(retained.trustCode, 'DP1.' + first.fingerprint + '.0');
  if (process.platform !== 'win32') assert.equal(statSync(join(dir, keyFile)).mode & 0o777, 0o600);
  const now = Date.now(), challenge = nonce(), host = '192.168.89.1', port = 8443;
  const proof = first.proof('identity', challenge, host, port, now);
  assert.equal(proof.expiresAt, now + 10_000);
  assert.equal(retained.verifyProof(proof, 'identity', challenge, host, port, now), true);
  assert.equal(retained.verifyProof(proof, 'discovery', challenge, host, port, now), false);
  assert.equal(retained.verifyProof(proof, 'identity', nonce(), host, port, now), false);
  assert.equal(retained.verifyProof(proof, 'identity', challenge, host, port + 1, now), false);
  assert.equal(retained.verifyProof(proof, 'identity', challenge, host, port, now + 41_000), false);
  assert.equal(retained.verifyProof(proof, 'identity', challenge, host, port, now - 30_001), false);
  const plan = first.migration(host, port, now + 1, 'alice', 'pc-a', now);
  assert.equal(plan.expiresAt, now + MIGRATION_TTL_MS);
  assert.equal(retained.verifyMigration(plan, host, port, now + MIGRATION_TTL_MS + 100), true);
  assert.equal(retained.verifyMigration(plan, host, port + 1, now), false);
  rmSync(join(dir, keyFile));
  assert.throws(() => new RoutingIdentity(dir, 0, retained.fingerprint), /私钥丢失/);
  new RoutingIdentity(dir, 8444, null);
  assert.throws(() => new RoutingIdentity(dir, 8444, retained.fingerprint), /身份不一致/);
});

test('persisted routing sequence/floor never decreases and offline scope picks newest applicable plan', t => {
  const dir = mkdtempSync(join(tmpdir(), 'desk-ping-route-store-'));
  t.after(() => rmSync(dir, { recursive: true, force: true }));
  const identity = new RoutingIdentity(dir, 0, null);
  const init = Date.now();
  const publish = (store: Store, at: number, targetUid: string, targetMachine: string) =>
    store.publishRoutingPlan(seq => identity.migration('192.168.89.1', 8443, seq, targetUid, targetMachine, at), at)!;
  let store = new Store(dir);
  try {
    const all = publish(store, init, '', '');
    const alice = publish(store, init - 1, 'alice', '');
    const machine = publish(store, init - 2, 'alice', 'room2');
    assert.ok(all.sequence < alice.sequence && alice.sequence < machine.sequence);
    assert.equal(store.nextRoutingPlan('bob', 'room3', init)?.sequence, all.sequence);
    assert.equal(store.nextRoutingPlan('alice', 'room3', init)?.sequence, alice.sequence);
    assert.equal(store.nextRoutingPlan('alice', 'room2', init)?.sequence, machine.sequence);
    assert.equal(store.nextRoutingPlan('alice', 'room2', machine.expiresAt + 1), null);
    store.raiseRoutingFloor(init + 10_000);
    store.raiseRoutingFloor(init - 10_000);
    store.close();
    store = new Store(dir);
    const rollback = publish(store, init - 5000, 'alice', 'room2');
    assert.equal(rollback.sequence, init + 10_001);
    assert.equal(store.nextRoutingPlan('alice', 'room2', init)?.sequence, rollback.sequence);
  } finally { store.close(); }
});

function routingCfg(host: string, dir: string, discoveryPort = 0): GatewayConfig {
  return {
    host, port: 0, dataDir: dir, apps: [], adminKey,
    routing: { advertiseHost: host, discoveryPort }, queueTtlDays: 7, maxQueuePerUser: 20,
    heartbeatSec: 60, logRetentionDays: 1, historyRetentionDays: 1, suppressSuccess: false,
  };
}

function automaticCfg(dir: string, discoveryPort: number): GatewayConfig {
  const file = join(dir, 'config.json');
  writeFileSync(file, JSON.stringify({ dataDir: dir, adminKey, routing: { discoveryPort } }));
  const loaded = loadConfig(file);
  assert.equal(loaded.host, '0.0.0.0');
  assert.equal(loaded.routing?.advertiseHost, undefined);
  return { ...loaded, port: 0, adminPort: undefined };
}

test('routing settings default to automatic discovery and reject invalid explicit IPv4 or discovery ports', t => {
  const dir = mkdtempSync(join(tmpdir(), 'desk-ping-automatic-'));
  t.after(() => rmSync(dir, { recursive: true, force: true }));
  const file = join(dir, 'config.json');
  assert.equal(automaticCfg(dir, 0).routing?.discoveryPort, 0);
  writeFileSync(file, '{}');
  assert.deepEqual(loadConfig(file).routing, { discoveryPort: 38443 });
  writeFileSync(file, JSON.stringify({host:'127.0.0.1'}));
  assert.equal(loadConfig(file).routing, undefined);
  for (const routing of [
    { advertiseHost: '127.0.0.1', discoveryPort: 1234 },
    { advertiseHost: '1.2.3.4', discoveryPort: 1234 },
    { advertiseHost: null, discoveryPort: 1234 }, { discoveryPort: -1 }, {},
  ]) {
    writeFileSync(file, JSON.stringify({ routing }));
    assert.throws(() => loadConfig(file), /routing/);
  }
});

test('automatic discovery limits replies to matching private subnets and prefers the most specific', () => {
  const sender = (host: string, prefix: number) => {
    const subnet = new BlockList();
    subnet.addSubnet(host, prefix, 'ipv4');
    return { host, prefix, subnet };
  };
  const matching = [
    sender('192.168.22.15',16), sender('10.1.2.4',24), sender('192.168.22.21',24),
    sender('192.168.22.30',28),
  ];
  assert.deepEqual(selectDiscoveryInterfaces(matching,'192.168.22.26').map(x=>x.host),
    ['192.168.22.30','192.168.22.21']);
  assert.deepEqual(selectDiscoveryInterfaces(matching,'10.1.2.5').map(x=>x.host),['10.1.2.4']);
  for (const privatePeer of ['172.20.5.2','203.0.113.1','::1'])
    assert.equal(selectDiscoveryInterfaces(matching,privatePeer).length,0);
});

async function privateAgent(host: string, port: number, user: string, machine: string, identity: RoutingIdentity | null, migration?: RoutingMigration) {
  const ws = new WebSocket('ws://' + host + ':' + port + '/ws');
  const inbox: unknown[] = [];
  ws.on('message', data => inbox.push(JSON.parse(data.toString())));
  try {
    await once(ws, 'open');
    if (identity) {
      const challenge = nonce();
      ws.send(JSON.stringify({ type: 'routing_verify', v: 1, nonce: challenge, migration }));
      await waitFor(() => inbox.length > 0);
      assert.equal(identity.verifyProof(inbox.shift(), 'identity', challenge, host, port), true);
    }
    ws.send(JSON.stringify({ type: 'register', v: 1, username: user, machine, platform: 'win32', agentVersion: 'test' }));
    await waitFor(() => inbox.length > 0);
    assert.equal((inbox.shift() as {type: string}).type, 'registered');
    return { ws, inbox };
  } catch (err) {
    ws.terminate();
    throw err;
  }
}

async function waitFor(check: () => boolean | Promise<boolean>): Promise<void> {
  const timeout = Date.now() + 3000;
  while (!(await check())) {
    if (Date.now() > timeout) throw new Error('test routing claim timed out');
    await delay(20);
  }
}

function privateInterface() {
  return Object.values(networkInterfaces()).flatMap(nics => nics ?? [])
    .find(nic => !nic.internal && isRoutingIPv4(nic.address) && nic.cidr && Number(nic.cidr.split('/')[1]) <= 30);
}

test('live private HTTP admin preflight/publish; enrolled and manually configured agents; target floor and offline resumption', async t => {
  const nic = privateInterface();
  if (!nic) { t.skip('no RFC1918 IPv4 interface for live same-machine private-LAN sockets'); return; }
  const host = nic.address;
  const dirs = Array.from({ length: 3 }, () => mkdtempSync(join(tmpdir(), 'desk-ping-routing-')));
  const gateways: Gateway[] = [];
  t.after(async () => {
    await Promise.all(gateways.map(gateway => gateway.stop()));
    dirs.forEach(dir => rmSync(dir, { recursive: true, force: true }));
  });
  const identity = new RoutingIdentity(dirs[0], 0, null);
  copyFileSync(join(dirs[0], keyFile), join(dirs[1], keyFile));
  const a = new Gateway(automaticCfg(dirs[0], 0)), b = new Gateway(automaticCfg(dirs[1], 0));
  const differentIdentity = new Gateway(routingCfg(host, dirs[2]));
  const aPort = await a.start(); gateways.push(a);
  const bPort = await b.start(); gateways.push(b);
  const otherPort = await differentIdentity.start(); gateways.push(differentIdentity);
  const req = (from: number, name: string, body?: unknown, authorized = true) =>
    fetch('http://' + host + ':' + from + '/api/v1/admin/' + name, {
      headers: authorized ? { 'x-admin-key': adminKey } : {},
      method: body === undefined ? 'GET' : 'POST',
      body: body === undefined ? undefined : JSON.stringify(body),
    });
  assert.equal((await req(aPort, 'migrate', { host, port: bPort, confirmAll: true }, false)).status, 401);
  assert.equal((await req(aPort, 'migrate', { host, port: bPort })).status, 400);
  assert.equal((await req(aPort, 'routing/preflight', { host, port: aPort })).status, 400);
  assert.equal((await req(aPort, 'routing/preflight', { host: 'localhost', port: bPort })).status, 400);
  assert.equal((await req(aPort, 'routing/preflight', { host, port: otherPort })).status, 409);
  assert.equal((await req(aPort, 'migrate', { host, port: otherPort, confirmAll: true })).status, 409);
  assert.equal((await req(aPort, 'routing/preflight', { host, port: bPort })).status, 200);
  const alice = await privateAgent(host, aPort, 'Alice', 'PC-1', identity);
  const bob = await privateAgent(host, aPort, 'Bob', 'PC-2', identity);
  const legacy = await privateAgent(host, aPort, 'Alice', 'PC-3', null);
  t.after(() => [alice, bob, legacy].forEach(agent => agent.ws.terminate()));
  const published = await req(aPort, 'migrate', { host, port: bPort, targetUid: ' ALICE ', targetMachine: 'PC-1' });
  assert.equal(published.status, 200);
  const result = await published.json() as { sequence: number; eligible: number };
  assert.equal(result.eligible, 1);
  await waitFor(() => alice.inbox.length > 0);
  const plan = alice.inbox.shift() as RoutingMigration;
  assert.equal(plan.sequence, result.sequence);
  assert.equal(plan.targetUid, 'alice');
  assert.equal(plan.targetMachine, 'pc-1');
  assert.equal(identity.verifyMigration(plan, host, bPort), true);
  const migrated = await privateAgent(host, bPort, 'Alice', 'PC-1', identity, plan);
  t.after(() => migrated.ws.terminate());
  alice.ws.send(JSON.stringify({ type: 'routing_result', v: 1, sequence: plan.sequence, status: 'applied' }));
  await waitFor(async () => {
    const status = await (await req(aPort, 'routing')).json() as { reports: { status: string }[] };
    return status.reports[0]?.status === 'applied';
  });
  assert.equal(bob.inbox.length, 0);
  assert.equal(legacy.inbox.length, 0);
  const offline = await privateAgent(host, aPort, 'Alice', 'PC-1', identity);
  t.after(() => offline.ws.terminate());
  await waitFor(() => offline.inbox.length > 0);
  assert.equal((offline.inbox.shift() as RoutingMigration).sequence, plan.sequence);
  const rollback = await req(bPort, 'migrate', { host, port: aPort, confirmAll: true });
  assert.equal(rollback.status, 200);
  const next = await rollback.json() as { sequence: number; eligible: number };
  assert.ok(next.sequence > plan.sequence);
  assert.equal(next.eligible, 1);
});

for (const automatic of [false, true]) test(
  automatic ? 'live automatically selected UDP signature and WS local address' :
    'live UDP signature respects explicit private address',
  async t => {
    const nic = privateInterface();
    if (!nic) { t.skip('no RFC1918 IPv4 interface for UDP'); return; }
    const host = nic.address;
    const dir = mkdtempSync(join(tmpdir(), 'desk-ping-udp-'));
    let started: Gateway | undefined;
    t.after(async () => {
      await started?.stop();
      rmSync(dir, { recursive: true, force: true });
    });
    const reservation = createSocket('udp4');
    reservation.bind({ port: 0, address: '0.0.0.0' });
    await once(reservation, 'listening');
    const discoveryPort = reservation.address().port;
    await new Promise<void>(resolve => reservation.close(resolve));
    const gateway = new Gateway(automatic ? automaticCfg(dir, discoveryPort) : routingCfg(host, dir, discoveryPort));
    const wsPort = await gateway.start();
    started = gateway;
    const client = createSocket('udp4');
    t.after(() => client.close());
    client.bind({ port: 0, address: host });
    await once(client, 'listening');
    let destination = host;
    if (automatic && process.env.DESKPING_SIGNED_GATEWAY_TEST === '1') {
      client.setBroadcast(true);
      const mask = nic.netmask.split('.').map(Number);
      destination = host.split('.').map((part,i) => Number(part) | (~mask[i] & 255)).join('.');
    }
    const challenge = nonce();
    const reply = once(client, 'message', { signal: AbortSignal.timeout(3000) });
    client.send(JSON.stringify({ type: 'routing_discover', v: 1, nonce: challenge }), discoveryPort, destination);
    const [data, from] = await reply;
    const identity = new RoutingIdentity(dir, discoveryPort, null);
    assert.equal(from.address, host);
    assert.equal(identity.verifyProof(JSON.parse(data.toString()), 'discovery', challenge, host, wsPort), true);
    const agent = await privateAgent(host, wsPort, 'routing-test', 'pc', identity);
    agent.ws.terminate();
    const state = await (await fetch('http://' + host + ':' + wsPort + '/api/v1/admin/routing', {
      headers: { 'x-admin-key': adminKey },
    })).json() as { addresses: string[]; advertiseHost: string | null };
    assert.ok(state.addresses.includes(host));
    assert.equal(state.advertiseHost, automatic ? null : host);
  }
);

test('discovery switch, key stability, validation, port conflict rollback and restart', async t => {
  const dir = mkdtempSync(join(tmpdir(), 'discovery-'));
  const held = createSocket('udp4');
  held.bind(0, '0.0.0.0');
  await once(held, 'listening');
  const blocked = held.address().port;
  const cfg = automaticCfg(dir, blocked);
  let gw = new Gateway(cfg);
  let port = await gw.start();
  t.after(async () => { held.close(); await gw.stop(); rmSync(dir, {recursive:true, force:true}); });
  const request = (body?: unknown, authorized = true) =>
    fetch('http://127.0.0.1:' + port + '/api/v1/admin/' + (body ? 'discovery' : 'routing'), {
      headers: authorized ? {'x-admin-key':adminKey} : {}, method:body ? 'POST' : 'GET',
      body: body ? JSON.stringify(body) : undefined,
    });
  const initial = await (await request()).json();
  assert.ok(initial.discoveryError);
  assert.equal(initial.listening,false);
  assert.match(initial.trustCode,/^DP1\..+\.0$/);
  const free = createSocket('udp4');
  free.bind(0, '0.0.0.0');
  await once(free,'listening');
  const udp = free.address().port;
  free.close();
  await once(free,'close');
  const on = {enabled:true, port:udp, host:null};
  assert.equal((await request(on,false)).status,401);
  for (const input of [{port:0},{port:65536},{enabled:'yes'},{host:'8.8.8.8'},{host:'127.0.0.1'},{extra:1}])
    assert.equal((await request({...on,...input})).status,400);
  const state = await (await request(on)).json();
  assert.equal(state.listening,true);
  assert.equal(state.trustCode, initial.trustCode.slice(0,-1) + udp);
  assert.equal((await request(on)).status,200);
  assert.equal((await request({...on,port:blocked})).status,409);
  assert.equal((await (await request()).json()).trustCode,state.trustCode);
  await gw.stop();
  gw = new Gateway(cfg);
  port = await gw.start();
  assert.equal(gw.routingTrustCode,state.trustCode);
  assert.equal((await request({...on,enabled:false})).status,200);
  assert.equal(gw.routingTrustCode,initial.trustCode);
  const released = createSocket('udp4');
  released.bind(udp,'0.0.0.0');
  await once(released,'listening');
  released.close();
  await gw.stop();
  gw = new Gateway(cfg);
  port = await gw.start();
  const off = await (await request()).json();
  assert.equal(off.discoveryEnabled,false);
  assert.equal(off.configuredPort,udp);
  assert.equal(off.trustCode,initial.trustCode);
});
