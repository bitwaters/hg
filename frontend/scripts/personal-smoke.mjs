import { chromium } from '@playwright/test';
import {mkdir,writeFile} from 'node:fs/promises';
import {resolve} from 'node:path';
const out=resolve('../.cache/personal-validation');await mkdir(out,{recursive:true});
const base=process.env.TEST_BASE_URL||'http://127.0.0.1:17891';
const browser=await chromium.launch({executablePath:process.env.BROWSER_PATH||'/Applications/Google Chrome.app/Contents/MacOS/Google Chrome',headless:true});
const context=await browser.newContext({viewport:{width:1366,height:768}}),page=await context.newPage();const errors=[];page.on('pageerror',e=>errors.push(e.message));
try{
 await page.goto(base);await page.locator('.hero h1').waitFor({timeout:60000});await page.getByRole('region',{name:'官网热播',exact:true}).waitFor({timeout:30000});
 const cookie=(await context.cookies()).find(c=>c.name==='hongguo_profile');await page.reload();await page.locator('.hero h1').waitFor({timeout:60000});
 const stable=cookie?.value===(await context.cookies()).find(c=>c.name==='hongguo_profile')?.value;
 const other=await browser.newContext();await other.request.get(base+'/api/profile');const independent=(await other.cookies()).find(c=>c.name==='hongguo_profile')?.value!==cookie?.value;await other.close();
 await page.waitForTimeout(1500);await page.screenshot({path:resolve(out,'home-desktop.png')});
 await page.setViewportSize({width:390,height:844});await page.screenshot({path:resolve(out,'home-mobile.png')});const mobileFits=await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth);
 await page.setViewportSize({width:1366,height:768});
 const search=page.getByRole('textbox',{name:'搜索短剧或粘贴官方链接'});await search.fill('初见玫瑰');await search.press('Enter');await page.getByRole('heading',{name:'标题匹配',exact:true}).waitFor({timeout:60000});await page.screenshot({path:resolve(out,'search.png')});
 await search.fill('7710503618658454553');await search.press('Enter');await page.locator('#detail-title').waitFor({timeout:45000});await page.getByRole('button',{name:'播放第 6 集',exact:true}).click();
 const video=page.locator('.watch-view video');await video.waitFor({timeout:150000});await page.waitForFunction(()=>{const v=document.querySelector('.watch-view video');return v?.currentTime>0},null,{timeout:45000});
 const qualities=await page.getByRole('combobox',{name:'选择清晰度'}).locator('option').allTextContents();
 await page.waitForTimeout(5200);await video.evaluate(v=>{v.currentTime=Math.max(0,v.duration-18);void v.play()});
 await page.getByText('下一集已就绪',{exact:false}).waitFor({timeout:120000});await page.screenshot({path:resolve(out,'preload-ready.png')});
 const start=Date.now();await page.getByRole('button',{name:'下一集',exact:false}).click();await page.getByText('第 7 集 / 共 78 集',{exact:true}).waitFor();await page.waitForFunction(()=>{const v=document.querySelector('.watch-view video');return v?.currentTime>0},null,{timeout:20000});
 const switchMs=Date.now()-start;const playback=await video.evaluate(v=>({duration:v.duration,width:v.videoWidth,height:v.videoHeight,currentTime:v.currentTime}));await page.screenshot({path:resolve(out,'playing-next.png')});
 const result={stableProfile:stable,independentProfiles:independent,mobileFits,qualities,switchMs,playback,errors};await writeFile(resolve(out,'result.json'),JSON.stringify(result,null,2));console.log(JSON.stringify(result,null,2));if(!stable||!independent||!mobileFits||errors.length)process.exitCode=1;
}finally{await context.close();await browser.close()}
