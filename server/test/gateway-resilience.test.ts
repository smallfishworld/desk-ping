import assert from 'node:assert/strict';
import * as fs from 'node:fs';
import * as http from 'node:http';
import * as os from 'node:os';
import * as path from 'node:path';
import * as crypto from 'node:crypto';
import { DatabaseSync } from 'node:sqlite';
import { test } from 'node:test';
import { WebSocket } from 'ws';
import { DEFAULT_SLOT_MARKER } from '../src/client-upgrade';
import { Gateway } from '../src/gateway';

const wait = (ms = 10) => new Promise<void>(r => setTimeout(r, ms));
async function until(check: () => boolean, label: string): Promise<void> {
  for (let i = 0; i < 300; i++) { if (check()) return; await wait(); }
  assert.fail(label);
}
async function fixture() {
  const dataDir = fs.mkdtempSync(path.join(os.tmpdir(), 'deskping-resilience-'));
  const g = new Gateway({ host: '127.0.0.1', port: 0, dataDir,
    apps: [{id:'test',key:'resilience-send'}], adminKey:'resilience-admin',
    queueTtlDays: 7, maxQueuePerUser: 200, heartbeatSec:30, logRetentionDays:30,
    historyRetentionDays:90,suppressSuccess:false });
  const port = await g.start();
  const base = 'http://127.0.0.1:' + port;
  // Inspect only test-owned peer/socket buffers and inject deterministic backpressure.
  const internals = g as unknown as {
    agents: Map<string,Set<{ws:WebSocket;machine:string;retry:Map<string,unknown>}>>;
    streams: Set<http.ServerResponse>;
    downloads: Set<http.ServerResponse>;
    retryPending: (now:number) => void;
    heartbeatTick: () => void;
    retentionTick: () => void;
    broadcastClientPolicy: () => void;
  };
  return {
    g, dataDir, base, internals,
    post: (route:string, body:unknown, header='x-admin-key', value='resilience-admin') =>
      fetch(base + route, {method:'POST',headers:{[header]:value,'content-type':'application/json'},body:JSON.stringify(body)}),
    notify: (title='fixture') => fetch(base + '/api/v1/notify', {method:'POST',
      headers:{'x-api-key':'resilience-send','content-type':'application/json'},
      body:JSON.stringify({items:[{receiverUid:'resilience-user',title}]})}),
    async agent(machine:string) {
      const ws = new WebSocket(base.replace('http','ws') + '/ws');
      const frames:any[] = [];
      ws.on('error', () => {});
      ws.on('message', d => {
        const m = JSON.parse(String(d)); frames.push(m);
        if (m.type==='ping') ws.send(JSON.stringify({type:'pong',v:1}));
      });
      ws.on('open', () => ws.send(JSON.stringify({type:'register',v:1,
        username:'resilience-user', machine, platform:'windows'})));
      await until(() => frames.some(m => m.type==='registered'),'registration');
      return {ws,frames,ack: (id:string) => ws.send(JSON.stringify({type:'ack',v:1,id}))};
    },
    async close() { await g.stop(); fs.rmSync(dataDir,{recursive:true,force:true}); }
  };
}

test('malformed API test JSON object and actual SQLite writer lock do not terminate gateway', async () => {
  const f = await fixture();
  const db = new DatabaseSync(path.join(f.dataDir,'desk-ping.db'));
  try {
    for (const body of [null, true, [], 'invalid']) {
      assert.equal((await f.post('/api/v1/admin/api-test',body)).status,400);
    }
    db.exec('BEGIN IMMEDIATE');
    try {
      const response = await f.notify();
      assert.equal(response.status,503);
      assert.match(await response.text(),/storage unavailable/);
      assert.doesNotThrow(() => f.internals.retentionTick());
      const a = await f.agent('locked-register');
      a.ws.close();
    } finally { db.exec('ROLLBACK'); }
    assert.equal((await fetch(f.base+'/healthz')).status,200);
    assert.equal((await f.notify()).status,200);
    const a = await f.agent('locked-ack');
    await until(() => a.frames.some(m=>m.type==='notify'),'first message');
    const id=a.frames.find(m=>m.type==='notify').id;
    db.exec('BEGIN IMMEDIATE');
    try {
      a.ack(id);
      await until(() => a.ws.readyState===WebSocket.CLOSED,'ACK failure closes peer, not gateway');
      assert.equal(db.prepare('SELECT COUNT(*) AS n FROM messages WHERE id=?').get(id)?.n,1);
    } finally { db.exec('ROLLBACK'); }
    const b=await f.agent('recovered');
    await until(()=>b.frames.some(m=>m.id===id),'durable replay');
    b.ack(id);
    await until(()=>db.prepare('SELECT COUNT(*) AS n FROM messages WHERE id=?').get(id)?.n===0,'committed acknowledgement');
  } finally {db.close();await f.close();}
});

test('same UID ACK preserves backpressured peer initial delivery and stops retries after first send', async () => {
  const f=await fixture();
  try {
    const a=await f.agent('A'),b=await f.agent('B');
    const slow=[...f.internals.agents.get('resilience-user')!].find(x=>x.machine==='B')!;
    Object.defineProperty(slow.ws,'bufferedAmount',{configurable:true,get:()=>1024*1024});
    assert.equal((await f.notify()).status,200);
    await until(()=>a.frames.some(x=>x.type==='notify'),'fast peer');
    const id=a.frames.find(x=>x.type==='notify').id;
    assert.equal(b.frames.some(x=>x.id===id),false);
    a.ack(id);
    await until(()=>!([...f.internals.agents.get('resilience-user')!].find(x=>x.machine==='A')!.retry.has(id)), 'fast ACK');
    assert.ok(slow.retry.has(id),'slow initial must survive user-level ACK');
    delete (slow.ws as any).bufferedAmount;
    f.internals.retryPending(Date.now()+10000);
    await until(()=>b.frames.some(x=>x.id===id),'slow peer receives after relief');
    assert.equal(slow.retry.has(id),false);
    f.internals.retryPending(Date.now()+600000);
    await wait(30);
    assert.equal(b.frames.filter(x=>x.id===id).length,1);
    const c=await f.agent('C');
    await wait(30);
    assert.equal(c.frames.some(x=>x.id===id),false,'newly connecting peer must not replay delivered queue');
    Object.defineProperty(slow.ws,'bufferedAmount',{configurable:true,get:()=>1024*1024});
    f.internals.broadcastClientPolicy();
    await until(()=>b.ws.readyState===WebSocket.CLOSED,'congested control frame forces fresh registration');
    assert.equal(a.ws.readyState,WebSocket.OPEN);
  } finally {await f.close();}
});

test('SSE slow consumer is bounded and disconnected without losing an available peer', async () => {
  const f=await fixture();
  try {
    const pw=fs.readFileSync(f.g.adminAuth.initialPasswordPath,'utf8').split('：')[1].split('\n')[0];
    const first=await f.g.adminAuth.login(pw);
    assert.ok(first);
    assert.equal(await f.g.adminAuth.changePassword('fixture-strong-password',first.token),'ok');
    const auth=await f.g.adminAuth.login('fixture-strong-password');
    assert.ok(auth);
    const connect=()=>http.get(f.base+'/api/v1/admin/logs/stream?token='+auth.token,res=>res.resume());
    const a=connect();const b=connect();a.on('error',()=>{});b.on('error',()=>{});
    await until(()=>f.internals.streams.size===2,'two SSE streams');
    const slow=[...f.internals.streams][0];
    Object.defineProperty(slow,'writableLength',{configurable:true,get:()=>1024*1024});
    f.g.logger.info('fixture slow SSE');
    await until(()=>f.internals.streams.size===1,'only slow stream disconnected');
    assert.equal((await fetch(f.base+'/healthz')).status,200);
    a.destroy();b.destroy();
    await until(()=>f.internals.streams.size===0,'stream listeners released');
  } finally { await f.close(); }
});

function pe():Buffer {
  const buf=Buffer.alloc(2048);const offset=128;const start=offset+24;
  buf.write('MZ');buf.writeUInt32LE(offset,60);buf.write('PE\0\0',offset);
  buf.writeUInt16LE(0x8664,offset+4);buf.writeUInt16LE(240,offset+20);
  buf.writeUInt16LE(0x20b,start);buf.writeUInt32LE(16,start+108);
  DEFAULT_SLOT_MARKER.copy(buf,start+240);
  return buf;
}

test('failed upgrade metadata transaction removes only newly staged unreferenced content', async()=>{
  const f=await fixture();
  const db=new DatabaseSync(path.join(f.dataDir,'desk-ping.db'));
  const bytes=pe();
  const hash=crypto.createHash('sha256').update(bytes).digest('hex');
  const file=path.join(f.dataDir,'upgrades',hash+'.exe');
  const upload=(version:string)=>fetch(f.base+'/api/v1/admin/upgrades/upload?version='+version,{
    method:'POST',headers:{'x-admin-key':'resilience-admin'},body:new Uint8Array(bytes)});
  try {
    db.exec('BEGIN IMMEDIATE');
    try {assert.equal((await upload('1.2.3')).status,503);assert.equal(fs.existsSync(file),false);}
    finally{db.exec('ROLLBACK');}
    assert.equal((await upload('1.2.3')).status,200);
    assert.equal(fs.existsSync(file),true);
    db.exec('BEGIN IMMEDIATE');
    try {assert.equal((await upload('1.2.4')).status,503);assert.equal(fs.existsSync(file),true);}
    finally{db.exec('ROLLBACK');}
    const dl=await fetch(f.base+'/api/v1/upgrade/download?sha256='+hash);
    assert.equal(dl.status,200);
    assert.deepEqual(Buffer.from(await dl.arrayBuffer()),bytes);
    const orphan=path.join(f.dataDir,'upgrades','b'.repeat(64)+'.exe');
    fs.writeFileSync(orphan,bytes);
    const old=new Date(Date.now()-7200_000);
    fs.utimesSync(orphan,old,old);fs.utimesSync(file,old,old);
    f.internals.retentionTick();
    assert.equal(fs.existsSync(orphan),false);
    assert.equal(fs.existsSync(file),true);
  } finally {db.close();await f.close();}
});

test('download concurrency limit, timeout and shutdown release active HTTP streams',async()=>{
  const f=await fixture();
  const db=new DatabaseSync(path.join(f.dataDir,'desk-ping.db'));
  const requests:http.ClientRequest[]=[];
  try {
    // A sparse fixture file avoids uploading 16 × 32 MiB; the real download route is used.
    const hash='a'.repeat(64),size=32*1024*1024;
    const dir=path.join(f.dataDir,'upgrades');fs.mkdirSync(dir);
    const fd=fs.openSync(path.join(dir,hash+'.exe'),'w');fs.ftruncateSync(fd,size);fs.closeSync(fd);
    db.prepare('INSERT INTO upgrade_packages VALUES (?,?,?,?,?,?)').run('1.2.3','amd64',hash,size,'fixture.exe',Date.now());
    const url=f.base+'/api/v1/upgrade/download?sha256='+hash;
    for(let i=0;i<16;i++){
      const req=http.get(url,res=>res.pause());
      req.on('error',()=>{});requests.push(req);
    }
    await until(()=>f.internals.downloads.size===16,'active downloads');
    const rejected=await fetch(url);
    assert.equal(rejected.status,429);await rejected.text();
    const first=[...f.internals.downloads][0];
    // Deterministic idle timeout: invoke the real socket timeout handler, not a wall-clock minute.
    first.emit('timeout');
    await until(()=>f.internals.downloads.size===15,'timeout releases stream');
    const extra=http.get(url,res=>res.pause());extra.on('error',()=>{});requests.push(extra);
    await until(()=>f.internals.downloads.size===16,'slot reused');
    await f.g.stop();
    await until(()=>f.internals.downloads.size===0,'shutdown releases all streams');
  } finally {for(const req of requests)req.destroy();db.close();await f.close();}
});

test('staged upgrade is not final until a registration matches target identity, arch and version',async()=>{
  const f=await fixture();
  try {
    const store=(f.g as any).store as import('../src/store').Store;
    store.recordUpgradeReport(1,'fixture','pc','amd64','1.2.3','staged');
    assert.equal(store.recentUpgradeReports()[0].status,'staged');
    assert.equal(store.confirmUpgradeRegistration('other','pc','amd64','1.2.3'),0);
    assert.equal(store.confirmUpgradeRegistration('fixture','other','amd64','1.2.3'),0);
    assert.equal(store.confirmUpgradeRegistration('fixture','pc','386','1.2.3'),0);
    assert.equal(store.confirmUpgradeRegistration('fixture','pc','amd64','1.2.2'),0);
    // A failed attempt must never be converted to success merely because a matching version appears.
    store.recordUpgradeReport(2,'fixture','pc','amd64','1.2.3','replace_failed');
    assert.equal(store.confirmUpgradeRegistration('fixture','pc','amd64','1.2.3'),1);
    assert.equal(store.recentUpgradeReports().find(x=>x.sequence===1)?.status,'applied');
    assert.equal(store.recentUpgradeReports().find(x=>x.sequence===2)?.status,'replace_failed');
  } finally { await f.close(); }
});

test('native WebSocket ping cannot bypass congestion cap while another peer stays healthy',async()=>{
  const f=await fixture();
  try {
    const a=await f.agent('healthy'), b=await f.agent('slow-native-ping');
    const slow=[...f.internals.agents.get('resilience-user')!].find(x=>x.machine==='slow-native-ping')!;
    let writes=0;
    const pong=slow.ws.pong.bind(slow.ws);
    slow.ws.pong=(...args:Parameters<WebSocket['pong']>)=>{writes++;pong(...args);};
    Object.defineProperty(slow.ws,'bufferedAmount',{configurable:true,get:()=>1024*1024});
    let echo='';
    a.ws.on('pong',data=>{echo=data.toString();});
    a.ws.ping('healthy check');
    // Actual WebSocket protocol ping frames, with deterministic sender buffering.
    for(let i=0;i<40;i++) b.ws.ping('fixture');
    await until(()=>b.ws.readyState===WebSocket.CLOSED,'slow peer closed on native PONG overflow');
    await until(()=>echo==='healthy check','healthy native PONG echoed');
    assert.equal(writes,0,'no raw pong escapes the cap');
    assert.equal(a.ws.readyState,WebSocket.OPEN);
    assert.equal((await f.notify()).status,200);
    await until(()=>a.frames.some(x=>x.type==='notify'),'healthy peer continues receiving');
  } finally {await f.close();}
});
