import { chromium } from '@playwright/test';
import { mkdir, writeFile } from 'node:fs/promises';
import { resolve } from 'node:path';
const base = process.env.TEST_BASE_URL || 'http://127.0.0.1:17891';
const out = resolve('../.cache/ui-improved'); await mkdir(out,{recursive:true});
const browser=await chromium.launch({executablePath:process.env.BROWSER_PATH || '/Applications/Google Chrome.app/Contents/MacOS/Google Chrome',headless:true});
const page=await browser.newPage({viewport:{width:1366,height:768}}); const errors=[]; page.on('pageerror',e=>errors.push(e.message));
try {
 await page.goto(base); await page.locator('.drama-card').first().waitFor({timeout:45000});
 await page.waitForFunction(()=>{const i=document.querySelector('.hero-image');return i?.complete;});
 const metrics={};
 for(const [name,width,height] of [['desktop',1366,768],['mobile',390,844]]){
  await page.setViewportSize({width,height}); await page.evaluate(()=>scrollTo(0,0)); await page.waitForTimeout(300);
  metrics[name]=await page.evaluate(()=>({heroHeight:document.querySelector('.hero').getBoundingClientRect().height,firstPosterY:document.querySelector('.poster-wrap').getBoundingClientRect().y,pageWidth:document.documentElement.scrollWidth,viewportWidth:innerWidth}));
  await page.screenshot({path:resolve(out,name+'.png')});
 }
 await page.setViewportSize({width:1366,height:768});
 const search=page.getByRole('textbox',{name:'搜索短剧或粘贴官方链接'}); await search.fill('7710503618658454553');await search.press('Enter');
 await page.locator('#detail-title').waitFor({timeout:45000});
 let events=[];let responseDone;
 page.on('response',r=>{if(r.url().includes('/api/inspect'))responseDone=r.text().then(t=>{events=t.trim().split('\n').map(s=>JSON.parse(s));});});
 await page.getByRole('button',{name:'播放第 6 集',exact:true}).click();
 try {await page.getByRole('heading',{name:'正在为浏览器处理视频',exact:true}).waitFor({timeout:120000});await page.screenshot({path:resolve(out,'preparing.png')});} catch {}
 await page.locator('.watch-view video').waitFor({timeout:160000});
 await page.waitForFunction(()=>{const v=document.querySelector('.watch-view video');return v?.currentTime>0;},null,{timeout:45000});
 await responseDone;
 const playback=await page.locator('.watch-view video').evaluate(v=>({duration:v.duration,width:v.videoWidth,height:v.videoHeight,currentTime:v.currentTime}));
 await page.screenshot({path:resolve(out,'playing.png')});
 const stages=[...new Set(events.filter(e=>e.type==='progress').map(e=>e.progress.stage))];
 const download=events.filter(e=>e.progress?.downloadedBytes).at(-1)?.progress;
 const result={base,metrics,stages,download,state:events.find(e=>e.type==='result')?.result?.state,playback,errors};
 await writeFile(resolve(out,'result.json'),JSON.stringify(result,null,2)); console.log(JSON.stringify(result,null,2));
 if(errors.length||!stages.includes('processing')||!playback.width) process.exitCode=1;
} finally {await browser.close();}
