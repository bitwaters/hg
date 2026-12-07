// Normal newly established browser session only; no existing cookies or device files.
import {chromium} from '@playwright/test';
import assert from 'node:assert/strict';
import {mkdir,writeFile} from 'node:fs/promises';
const base=process.env.TEST_BASE_URL||'http://127.0.0.1:17891';
const series=process.env.TEST_SERIES||'7663510086244895768';
const episodes=(process.env.TEST_EPISODES||'41,42,43,44').split(',').map(Number);
const out=process.env.TEST_OUTPUT||'../.cache/capacity-delivery';await mkdir(out,{recursive:true});
const b=await chromium.launch({executablePath:process.env.BROWSER_PATH||'/Applications/Google Chrome.app/Contents/MacOS/Google Chrome',headless:true});
const c=await b.newContext(),p=await c.newPage(),report={method:'new ordinary browser session, real official source; preparation timing is server-safe, not browser first frame',base,series,episodes};
try{
 await p.goto(base+'/api/health');
 const capability=await p.evaluate(async()=>{const contentType='video/mp4; codecs="hvc1.1.6.L153.B0"';try{if(!MediaSource.isTypeSupported(contentType)||!navigator.mediaCapabilities)return false;const v=await navigator.mediaCapabilities.decodingInfo({type:'media-source',video:{contentType,width:1920,height:1920,bitrate:12000000,framerate:60}});return v.supported&&v.smooth}catch{return false}});
 report.hevcSupported=capability;const codec=capability?'hevc-main':'h264';
 const get=async(path)=>{const r=await c.request.get(base+path,{timeout:390000});assert.equal(r.status(),200,`HTTP ${r.status()} at ${path.split('?')[0]}`);return r.json()};
 await get('/api/profile');
 const before=await get('/api/cache-status');report.before={chargedBytes:before.chargedBytes,metrics:before.metrics};
 const results=await Promise.all(episodes.map(async episode=>{const start=Date.now();const v=await get(`/api/inspect?mode=guest&input=${series}&episode=${episode}&quality=best&codec=${codec}`);assert.equal(v.state,'media_ready',v.guest?.message);return {episode,serverReadyMs:Date.now()-start,outputCodec:v.outputCodec,quality:v.quality,url:v.mediaUrl}}));
 report.cold=results.map(({url,...v})=>v);console.log(JSON.stringify({phase:'serverReady',cold:report.cold}));
 const until=Date.now()+360000;
 for(;;){const completed=await Promise.all(results.map(async v=>{const r=await c.request.get(base+v.url);assert.equal(r.status(),200);return (await r.text()).includes('#EXT-X-ENDLIST')}));if(completed.every(Boolean))break;assert(Date.now()<until,'Production did not complete');await new Promise(r=>setTimeout(r,500))}
 // A compatibility request for the same asset must reuse the verified source store.
 const reusedBefore=await get('/api/cache-status'),start=Date.now();
 const compatible=await get(`/api/inspect?mode=guest&input=${series}&episode=${episodes[0]}&quality=best&codec=h264`);assert.equal(compatible.state,'media_ready',compatible.guest?.message);assert.equal(compatible.outputCodec,'h264');
 report.compatibilityReadyMs=Date.now()-start;
 const after=await get('/api/cache-status');report.after={metrics:after.metrics,chargedBytes:after.chargedBytes,resources:after.resources,queue:after.queue};
 report.sourceDownloadedDuringCompatibility=after.metrics.InputDownloadedBytes-reusedBefore.metrics.InputDownloadedBytes;
 report.sourceReusedDuringCompatibility=after.metrics.InputReusedBytes-reusedBefore.metrics.InputReusedBytes;
 if(capability){assert.equal(report.sourceDownloadedDuringCompatibility,0,'Compatibility redownloaded a verified source');assert(report.sourceReusedDuringCompatibility>0,'Compatibility did not reuse source bytes');assert(report.cold.every(v=>v.outputCodec==='hevc'),'HEVC envelope unexpectedly transcoded')}
 await writeFile(out+'/result.json',JSON.stringify(report,null,2));console.log(JSON.stringify(report,null,2));
}catch(e){report.error=e.message;await writeFile(out+'/failure.json',JSON.stringify(report,null,2));throw e}finally{await b.close()}
