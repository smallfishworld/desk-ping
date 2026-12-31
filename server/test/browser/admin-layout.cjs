// Optional real-browser layout regression. Run after npm run build with Playwright available.
const assert = require('node:assert/strict');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const { chromium } = require('playwright');
const { WebSocket } = require('ws');
const { Gateway } = require('../../dist/src/gateway.js');

const baseline = process.argv.includes('--baseline');
const output = process.env.DESKPING_SCREENSHOTS;
const password = 'fixture-only-password';
const sizes = [[1920,800],[1920,1080],[3840,2160],[1366,768],[1280,720],[390,844]];
const n = 80;
const config = {
  host:'127.0.0.1', port:0, adminHost:'127.0.0.1', adminPort:0, dataDir:fs.mkdtempSync(path.join(os.tmpdir(),'deskping-layout-')),
  apps:[{id:'code-review-hub',key:'fixture-key'}], adminKey:'fixture-admin',
  queueTtlDays:7,maxQueuePerUser:200,heartbeatSec:30,logRetentionDays:30,
  historyRetentionDays:90,suppressSuccess:true
};
const gateway = new Gateway(config);
const sockets = [];
let browser;
let base;
const name = (prefix,i) => prefix + '-' + String(i).padStart(3,'0');

async function agent(i) {
  await new Promise((resolve,reject) => {
    const ws = new WebSocket(base.replace('http','ws')+'/ws');
    sockets.push(ws);
    ws.on('error',reject);
    ws.on('open', () => ws.send(JSON.stringify({
      type:'register',v:1,username:name('demo-user',i),machine:name('DEV-PC',i),
      platform:'windows',arch:'x64',agentVersion:'1.0.1'
    })));
    ws.on('message',data => {
      const m = JSON.parse(String(data));
      if (m.type === 'registered') resolve();
      if (m.type === 'ping') ws.send(JSON.stringify({type:'pong',v:1}));
      if (m.type === 'notify') ws.send(JSON.stringify({type:'ack',v:1,id:m.id}));
    });
  });
}
async function notify(items) {
  const res = await fetch(base+'/api/v1/notify',{method:'POST',
    headers:{'content-type':'application/json','x-api-key':'fixture-key'},
    body:JSON.stringify({items})});
  assert.equal(res.status,200);
  assert.deepEqual((await res.json()).rejected,[]);
}
async function metrics(page, ids) {
  return page.evaluate(ids => {
    const rect = el => {
      const b = el.getBoundingClientRect();
      return {top:Math.round(b.top),bottom:Math.round(b.bottom),width:Math.round(b.width),height:el.clientHeight,
        scrollHeight:el.scrollHeight,scrollWidth:el.scrollWidth,clientWidth:el.clientWidth,
        rows:el.querySelectorAll('tbody tr').length};
    };
    const m = Object.fromEntries(ids.map(id => [id,rect(document.getElementById(id))]));
    m.doc = {height:document.documentElement.scrollHeight,width:document.documentElement.scrollWidth,
      viewportH:innerHeight,viewportW:innerWidth};
    m.testForm = rect(document.querySelector('#testForm'));
    return m;
  },ids);
}
async function see(page,view) {
  await page.locator('[data-nav="'+view+'"]').click();
  await page.locator('[data-view="'+view+'"]').waitFor({state:'visible'});
}
async function capture(page,w,h,view) {
  if (output && (w===1920 || w===3840)) {
    fs.mkdirSync(output,{recursive:true});
    await page.screenshot({path:path.join(output,(baseline?'before':'after')+'-'+view+'-'+w+'x'+h+'.png')});
  }
}
function checkScroll(m,id) {
  assert.ok(m[id].scrollHeight > m[id].height, id+' fixture should overflow vertically');
}
async function verifyScrollable(page,id) {
  const result = await page.locator('#'+id).evaluate(el => {
    el.scrollTop = el.scrollHeight;
    const max=el.scrollHeight-el.clientHeight;
    const reached=el.scrollTop;
    el.scrollTop=0;
    return {max,reached};
  });
  assert.ok(result.max>0 && Math.abs(result.max-result.reached)<2,id+' bottom reachable');
}

(async()=>{
  try {
    const port=await gateway.start();
    base='http://127.0.0.1:'+port;
    await gateway.adminAuth.changePassword(password);
    await Promise.all(Array.from({length:n},(_,i)=>agent(i+1)));
    await notify(Array.from({length:n},(_,i)=>({
      receiverUid:name('offline-user',i+1),title:'代码评审 · 示例 '+(i+1),
      body:'测试数据，非真实通知',level:'warning'})));
    await notify(Array.from({length:20},(_,i)=>({
      receiverUid:name('demo-user',i+1),title:'代码评审完成 · 示例 '+(i+1),
      body:'测试数据，非真实通知',level:'info'})));
    await notify(Array.from({length:30},(_,i)=>({
      receiverUid:'test_user',title:'虚拟收件箱 · 示例 '+(i+1),
      body:'测试数据，非真实通知',level:'success'})));
    for(let i=0;i<120;i++) gateway.logger.info('演示运行日志 · 网关收到模拟客户端心跳 '+i);
    browser=await chromium.launch({executablePath:process.env.CHROMIUM_PATH||undefined,args:['--no-sandbox','--disable-gpu'],ignoreDefaultArgs:['--hide-scrollbars']});
    const page=await browser.newPage({viewport:{width:1920,height:1080},locale:'zh-CN',deviceScaleFactor:1});
    await page.goto('http://127.0.0.1:'+gateway.adminPort+'/admin');
    await page.locator('#key').fill(password);
    await page.locator('#loginButton').click();
    await page.locator('#agents tbody tr').first().waitFor();
    assert.equal(await page.locator('#agents tbody tr').count(),n);
    let shortDesktop;
    for (const [w,h] of sizes) {
      await page.setViewportSize({width:w,height:h});
      await see(page,'overview');
      await page.evaluate(()=>scrollTo(0,0));
      const o=await metrics(page,['agents','queue','testPanel']);
      await capture(page,w,h,'overview');
      await see(page,'history');
      await page.locator('#history tbody tr').first().waitFor();
      await page.evaluate(()=>scrollTo(0,0));
      const d=await metrics(page,['history']);
      await capture(page,w,h,'history');
      await see(page,'logs');
      await page.locator('#logView').waitFor();
      await page.waitForTimeout(150);
      await page.evaluate(()=>scrollTo(0,0));
      const l=await metrics(page,['logView','audit']);
      await capture(page,w,h,'logs');
      console.log(JSON.stringify({w,h,overview:o,history:d,logs:l}));
      if(!baseline) {
        if(w===1920 && h===800) shortDesktop={agents:o.agents.height,queue:o.queue.height,history:d.history.height};
        if(w===1920 && h===1080) {
          assert.ok(shortDesktop,'same-width short viewport measured');
          assert.ok(o.agents.height>shortDesktop.agents+130,'online list grows with height');
          assert.ok(o.queue.height>shortDesktop.queue+130,'queue grows with height');
          assert.ok(d.history.height>shortDesktop.history+200,'history grows with height');
        }
        await verifyScrollable(page,'audit');
        for (const [x,ids] of [[o,['agents','queue']],[d,['history']]]) {
          assert.ok(x.doc.width <= w+1,'no horizontal document overflow');
          for (const id of ids) checkScroll(x,id);
        }
        if(w>=1366 && h>=768) {
          assert.ok(o.doc.height<=h+2,'overview fits viewport');
          assert.ok(d.doc.height<=h+2,'history fits viewport');
          assert.ok(l.doc.height<=h+2,'logs fit viewport');
          assert.ok(o.testForm.bottom<h,'test form reachable without page scroll');
          assert.ok(o.testPanel.height>=(h>=1080?250:195),'test panel has comfortable height');
          assert.ok(Math.abs(o.agents.height-o.queue.height)<2,'balanced list heights');
          assert.ok(d.history.height>h*0.55,'history uses available height');
          if(h>=1080) assert.ok(o.agents.height>h*0.38,'overview uses available height');
          else assert.ok(o.agents.height>=230,'compact desktop preserves comfortable list height');
          const beforeCollapse=l.logView.height;
          await page.locator('#auditTitle').click();
          assert.ok((await metrics(page,['logView'])).logView.height>beforeCollapse,'closing audit gives log more room');
          await page.locator('#auditTitle').click();
        }
        await verifyScrollable(page,'logView');
        await see(page,'history');
        await verifyScrollable(page,'history');
        await see(page,'overview');
        await verifyScrollable(page,'agents');
        await verifyScrollable(page,'queue');
        await see(page,'api');
        await page.locator('#testInbox .inbox-card').first().waitFor();
        assert.equal(await page.locator('#testInbox .inbox-card').count(),30);
        await verifyScrollable(page,'testInbox');
      }
    }
  } finally {
    if(browser) await browser.close();
    sockets.forEach(ws=>ws.terminate());
    await gateway.stop();
    fs.rmSync(config.dataDir,{recursive:true,force:true});
  }
})().catch(err=>{console.error(err);process.exitCode=1});
