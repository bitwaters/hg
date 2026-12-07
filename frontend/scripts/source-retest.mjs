import {chromium} from '@playwright/test';
import {mkdir,writeFile} from 'node:fs/promises';
import {resolve} from 'node:path';
import assert from 'node:assert/strict';
const base=process.env.TEST_BASE_URL||'http://127.0.0.1:17892',output=resolve('../.cache/source-retest');await mkdir(output,{recursive:true});
const browser=await chromium.launch({executablePath:'/Applications/Google Chrome.app/Contents/MacOS/Google Chrome',headless:true});const report={};
try{
 const first=await browser.newContext({viewport:{width:1440,height:1000}});
 const get=async(path)=>{const r=await first.request.get(base+path,{timeout:170000});assert.equal(r.status(),200,`HTTP ${r.status()} at ${path.split('?')[0]}`);return r.json()};
 await get('/api/profile'); // New standard session; no cookie export or existing identity reads.
 const id='7710503618658454553',episode=Number(process.env.TEST_EPISODE||3),detail=await get(`/api/series?id=${id}`);
 const started=Date.now(),prefix=await get(`/api/inspect?mode=guest&input=${id}&episode=${episode}&quality=best&prefetch=1&scope=prefix&seconds=10`);
 assert.equal(prefix.state,'media_ready',prefix.guest?.message);report.prefixPreparationMs=Date.now()-started;report.quality=prefix.quality;console.log(JSON.stringify({phase:'prefixReady',...report}));
 const waitUntil=async(fn,timeout=90000)=>{const until=Date.now()+timeout;while(Date.now()<until){const value=await fn();if(value)return value;await new Promise(r=>setTimeout(r,300))}throw new Error('Test condition timed out')};
 await waitUntil(async()=>{const s=await get('/api/cache-status');return s.classes.active===0});
 const before=await(await first.request.get(base+prefix.mediaUrl)).text();report.prefixWasIncomplete=!before.includes('#EXT-X-ENDLIST');assert(report.prefixWasIncomplete);
 const page=await first.newPage(),errors=[];page.on('pageerror',e=>errors.push(e.message));
 // Isolate unrelated recommendations; actual series, preparation and media use the real source.
 await page.route('**/api/prewarm',route=>route.fulfill({status:202,json:{accepted:0}}));
 await page.route('**/api/official-home*',route=>route.fulfill({json:{sections:[]}}));
 await page.route('**/api/related*',route=>route.fulfill({json:{seasons:[],similar:[],recommended:[],notice:''}}));
 await page.route('**/api/catalog*',route=>route.fulfill({json:{items:[detail],hasMore:false,source:'Real series metadata'}}));
 await page.addInitScript(()=>{new MutationObserver(()=>{const v=document.querySelector('video');if(!v||v.dataset.measured)return;v.dataset.measured='1';v.addEventListener('playing',()=>{if(v.requestVideoFrameCallback)v.requestVideoFrameCallback(()=>{window.__firstVideoFrame=performance.now()});else window.__firstVideoFrame=performance.now()},{once:true})}).observe(document,{childList:true,subtree:true})});
 await page.goto(base);await page.getByRole('button',{name:`查看《${detail.title}》详情`,exact:true}).first().click();
 const play=page.getByRole('button',{name:`播放第 ${episode} 集`,exact:true});await play.waitFor();const clickAt=await page.evaluate(()=>performance.now());await play.click();
 await page.waitForFunction(()=>window.__firstVideoFrame>0,null,{timeout:120000});report.warmFirstFrameMs=Math.round(await page.evaluate(()=>window.__firstVideoFrame)-clickAt);report.video=await page.locator('.watch-view video').evaluate(v=>({width:v.videoWidth,height:v.videoHeight,readyState:v.readyState}));
 await page.getByRole('checkbox',{name:'提前准备下一集'}).uncheck().catch(()=>{});
 const full=await get(`/api/inspect?mode=guest&input=${id}&episode=${episode}&quality=best`);report.warmReturnedSameURL=full.mediaUrl===prefix.mediaUrl;assert(report.warmReturnedSameURL);
 console.log(JSON.stringify({phase:'browserFirstFrame',warmFirstFrameMs:report.warmFirstFrameMs,video:report.video}));await page.screenshot({path:resolve(output,'warm-play.png')});
 await waitUntil(async()=>{const p=await(await first.request.get(base+prefix.mediaUrl)).text();return p.includes('#EXT-X-ENDLIST')});report.fullHasEndlist=true;
 const second=await browser.newContext();assert.equal((await second.request.get(base+'/api/profile')).status(),200);report.unvalidatedStatus=(await second.request.get(base+prefix.mediaUrl)).status();assert.equal(report.unvalidatedStatus,404);
 const sharedAt=Date.now(),shared=await(await second.request.get(base+`/api/inspect?mode=guest&input=${id}&episode=${episode}&quality=best`,{timeout:170000})).json();assert.equal(shared.state,'media_ready',shared.guest?.message);report.secondBrowserValidationMs=Date.now()-sharedAt;report.sharedSameURL=shared.mediaUrl===prefix.mediaUrl;assert(report.sharedSameURL);report.validatedStatus=(await second.request.get(base+shared.mediaUrl)).status();assert.equal(report.validatedStatus,200);
 report.cache=await get('/api/cache-status');await page.getByRole('button',{name:'返回片库',exact:true}).click();report.errors=errors;assert.equal(errors.length,0);await writeFile(resolve(output,'result.json'),JSON.stringify(report,null,2));console.log(JSON.stringify(report,null,2));await first.close();await second.close();
}catch(e){await writeFile(resolve(output,'failure.json'),JSON.stringify({error:e.message,report},null,2));throw e}finally{await browser.close()}
