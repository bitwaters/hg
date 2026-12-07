import {chromium} from '@playwright/test';
import {mkdir,writeFile} from 'node:fs/promises';
import assert from 'node:assert/strict';
const base=process.env.TEST_BASE_URL||'http://127.0.0.1:17890',series=process.env.TEST_SERIES||'7663510086244895768',episode=Number(process.env.TEST_EPISODE||98),count=Number(process.env.TEST_COUNT||5),speed=Number(process.env.TEST_SPEED||1),throttle=Number(process.env.TEST_MBPS||0),out=process.env.TEST_OUTPUT||'../.cache/continuous-playback';
await mkdir(out,{recursive:true});
const b=await chromium.launch({executablePath:process.env.BROWSER_PATH||'/Applications/Google Chrome.app/Contents/MacOS/Google Chrome',headless:true,args:process.env.TEST_DISABLE_QUIC==='1'?['--disable-quic']:[]}),c=await b.newContext({viewport:{width:1440,height:1000}}),p=await c.newPage();
let progressTimer;
const traffic=[];p.on('requestfailed',r=>{if(r.url().includes('/api/media/'))traffic.push({type:'failed',url:r.url(),error:r.failure()?.errorText})});p.on('response',r=>{if(r.url().includes('/api/media/'))traffic.push({type:'response',url:r.url(),status:r.status()})});
const errors=[],requests=[],results=[];p.on('pageerror',e=>errors.push(e.message));
p.on('request',r=>{if(r.url().includes('/api/inspect?')){const u=new URL(r.url());requests.push({at:Date.now(),episode:Number(u.searchParams.get('episode')),next:u.searchParams.get('prefetch')==='1'})}});
p.on('response',async r=>{if(r.url().includes('/api/inspect?')&&r.ok()){try{const txt=await r.text();for(const line of txt.split('\n')){try{const j=JSON.parse(line),v=j.result||j;if(v.state==='media_ready')results.push({at:Date.now(),episode:v.currentEpisode,url:v.mediaUrl})}catch{}}}catch{}}});
try{
 assert.equal((await c.request.get(base+'/api/profile')).status(),200);
 const r=await c.request.get(base+'/api/series?id='+series,{timeout:60000});assert.equal(r.status(),200);const detail=await r.json();
 // Only catalog presentation is isolated. Inspect, watch sessions, official
 // permissions, media leases, source preparation and video traffic are real.
 await p.route('**/api/prewarm',r=>r.fulfill({status:202,json:{accepted:0}}));
 await p.route('**/api/catalog*',r=>r.fulfill({json:{items:[detail],hasMore:false,source:'official metadata'}}));
 await p.route('**/api/official-home*',r=>r.fulfill({json:{sections:[]}}));await p.route('**/api/related*',r=>r.fulfill({json:{seasons:[],similar:[],recommended:[]}}));
 await p.addInitScript(({speed})=>{
  localStorage.setItem('hongguo.library.v1',JSON.stringify({favorites:[],history:[],speed,quality:'best',autoplay:true,preload:true}));
  window.__continuous={videos:[],maxSlots:0,blankMs:0,observing:false};let previous=performance.now();
  const sample=()=>{const q=window.__continuous,now=performance.now(),active=document.querySelector('.playback-slot.is-active video');q.maxSlots=Math.max(q.maxSlots,document.querySelectorAll('.playback-slot').length);if(active&&active.readyState>=2)q.observing=true;if(q.observing&&(!active||active.readyState<2||!active.videoWidth))q.blankMs+=now-previous;previous=now;requestAnimationFrame(sample)};requestAnimationFrame(sample);
  new MutationObserver(()=>{for(const v of document.querySelectorAll('video')){if(v.dataset.observed)continue;v.dataset.observed='1';const record={url:'',episode:0,playingAt:0,firstFrameAt:0,endedAt:0,readyAt:0,stalls:0,stallMs:0,waitingAt:0,wasStandby:v.closest('[data-role]')?.dataset.role==='next',reused:false};window.__continuous.videos.push(record);
   const update=()=>{record.url=v.src;record.episode=Number(v.closest('[data-episode]')?.dataset.episode||0);if(!record.readyAt&&v.readyState>=2&&v.buffered.length&&v.buffered.end(0)-v.currentTime+.15>=Math.min(30,Math.max(15,15*speed)))record.readyAt=Date.now()};
   const timer=setInterval(()=>{if(!v.isConnected){clearInterval(timer);return}update()},100);
   v.addEventListener('playing',()=>{update();if(!record.playingAt){record.playingAt=Date.now();record.reused=record.wasStandby;v.requestVideoFrameCallback(()=>{record.firstFrameAt=Date.now()})}if(record.waitingAt){record.stallMs+=Date.now()-record.waitingAt;record.waitingAt=0}});
   v.addEventListener('waiting',()=>{if(record.playingAt&&!v.paused&&!record.waitingAt&&v.currentTime>0){record.stalls++;record.waitingAt=Date.now()}});
   v.addEventListener('ended',()=>{record.endedAt=Date.now();console.log('EPISODE_ENDED',JSON.stringify({episode:record.episode,stalls:record.stalls}))});
  }}).observe(document,{childList:true,subtree:true});
 },{speed});
 await p.goto(base,{waitUntil:'domcontentloaded'});await p.getByRole('button',{name:`查看《${detail.title}》详情`,exact:true}).first().click();
 if(episode>30)await p.getByRole('dialog').getByRole('combobox',{name:'选择分集范围'}).selectOption(String(Math.floor((episode-1)/30)));
 if(throttle){const cd=await c.newCDPSession(p);await cd.send('Network.enable');await cd.send('Network.emulateNetworkConditions',{offline:false,latency:120,downloadThroughput:throttle*1000000/8,uploadThroughput:1000000})}
 p.on('console',m=>{if(m.text().startsWith('EPISODE_ENDED'))console.log(m.text())});
 progressTimer=setInterval(()=>{void p.evaluate(()=>({status:document.querySelector('.playing-status')?.textContent,body:document.querySelector('.screen-state')?.textContent,videos:[...document.querySelectorAll('video')].map(v=>({episode:v.closest('[data-episode]')?.dataset.episode,role:v.closest('[data-role]')?.dataset.role,active:v.closest('[data-role]')?.classList.contains('is-active'),time:v.currentTime,paused:v.paused,ready:v.readyState,duration:v.duration,bufferBytes:v.dataset.bufferBytes,error:v.error?.message,buffered:[...Array(v.buffered.length)].map((_,i)=>[v.buffered.start(i),v.buffered.end(i)])})),qoe:window.__continuous})).then(state=>writeFile(out+'/progress.json',JSON.stringify({...state,requests,results,traffic:traffic.slice(-60)},null,2))).catch(()=>{})},10000);
 const start=Date.now();await p.getByRole('button',{name:`播放第 ${episode} 集`,exact:true}).click();
 await p.waitForFunction(()=>window.__continuous.videos.some(v=>v.playingAt),null,{timeout:175000});console.log('PLAYING',JSON.stringify({startupMs:Date.now()-start,speed,throttle}));
 await p.waitForFunction(count=>window.__continuous.videos.filter(v=>v.endedAt).length>=count,count,{timeout:Math.max(300000,count*180000/speed)});
 await p.getByRole('checkbox',{name:'自动播放下一集'}).uncheck();await p.getByRole('checkbox',{name:'提前准备下一集'}).uncheck();
 const q=await p.evaluate(()=>window.__continuous),played=q.videos.filter(v=>v.endedAt).slice(0,count);
 const boundaries=played.slice(1).map((v,i)=>({from:played[i].episode,to:v.episode,firstFrameGapMs:v.firstFrameAt-played[i].endedAt,playingGapMs:v.playingAt-played[i].endedAt,reused:v.reused,readyBeforeEnd:!!v.readyAt&&v.readyAt<played[i].endedAt}));
 const report={base,series,episode,count,speed,quicDisabled:process.env.TEST_DISABLE_QUIC==='1',downloadMbps:throttle||null,startupMs:played[0].playingAt-start,blankMs:q.blankMs,maxSlots:q.maxSlots,stalls:played.reduce((n,v)=>n+v.stalls,0),stallMs:played.reduce((n,v)=>n+v.stallMs,0),boundaries,played,requests,errors};
 await p.getByRole('button',{name:'返回片库',exact:true}).click();
 await writeFile(out+'/result.json',JSON.stringify(report,null,2));console.log(JSON.stringify(report,null,2));
 assert.equal(errors.length,0);assert.equal(played.length,count);assert.ok(q.maxSlots<=2);assert.ok(boundaries.every(v=>v.reused),'standby video was not reused');assert.equal(report.stalls,0,'mid-playback buffering');assert.ok(boundaries.filter(v=>v.readyBeforeEnd).every(v=>v.firstFrameGapMs<500),'ready handoff exceeded 500ms');
}catch(e){await writeFile(out+'/failure.json',JSON.stringify({error:e.message,errors,requests,body:(await p.locator('body').innerText().catch(()=>'' )).slice(-1200),qoe:await p.evaluate(()=>window.__continuous).catch(()=>null)},null,2));await p.screenshot({path:out+'/failure.png'}).catch(()=>{});throw e}finally{clearInterval(progressTimer);await b.close()}
