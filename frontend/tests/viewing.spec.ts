import { test, expect } from '@playwright/test';
import { readFile } from 'node:fs/promises';

// Explicit test fixtures exercise UI state only. Production never imports these fixtures.
const drama = { id: '7710503618658454553', title: '回归测试短剧', description: '这是一条自动化回归测试资料。', cover: '', episodeCount: 3 };
const detail = { ...drama, status: 'finished', episodes: [1, 2, 3].map(n => ({ number: n, id: `771050556482809346${n}`, state: n === 3 ? 'unavailable' : 'listed' })) };
test.beforeEach(async ({ page }) => {
  await page.route('**/api/catalog-metadata',r=>r.fulfill({json:{items:[]}}));
  await page.route('**/api/playback/session',route=>route.fulfill({json:{ok:true}}));
  await page.route('**/api/watch-session',route=>route.fulfill({json:{ok:true}}));
  await page.route('**/api/prewarm',route=>route.fulfill({status:202,json:{accepted:0}}));
  await page.route('**/api/playback-events',route=>route.fulfill({status:204}));
  await page.route('**/api/playback-metrics',route=>route.fulfill({status:204}));
  await page.route('**/api/profile',route=>route.fulfill({json:{independent:true}}));
  await page.route('**/api/official-home*',route=>route.fulfill({json:{sections:[]}}));
  await page.route('**/api/related*', route=>route.fulfill({json:{seasons:[],similar:[],recommended:[],notice:'TEST FIXTURE'}}));
  await page.route('**/api/media-lease*',route=>route.fulfill({json:{ok:true}}));
  await page.route('**/api/catalog*', route => route.fulfill({ json: { items: [drama], hasMore: false, source: 'TEST FIXTURE' } }));
  await page.route('**/api/series*', route => route.fulfill({ json: detail }));
});
test('details keep foreground playback separate, favorites persist, and mobile fits', async ({ page }) => {
  let playbackCalls = 0;
  await page.route('**/api/inspect*', route => { playbackCalls++; return route.fulfill({ json: {} }); });
  await page.goto('/');
  await page.getByRole('button', { name: '查看《回归测试短剧》详情' }).click();
  const dialog = page.getByRole('dialog'); await expect(dialog.getByRole('heading', { name: drama.title })).toBeVisible();
  await expect(dialog.getByRole('button', { name: '播放第 3 集' })).toBeDisabled();
  expect(playbackCalls).toBe(0);
  await dialog.getByRole('button', { name: '加入我的片单' }).click();
  await page.getByRole('button', { name: '关闭详情' }).click();
  await page.getByRole('button', { name: '我的片单', exact: true }).click();
  await expect(page.getByRole('button', { name: '查看《回归测试短剧》详情' })).toBeVisible();
  await page.reload();
  await page.getByRole('button', { name: '我的片单', exact: true }).click();
  await expect(page.getByRole('button', { name: '查看《回归测试短剧》详情' })).toBeVisible();
  await page.setViewportSize({ width: 390, height: 844 });
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(true);
});
test('ArtPlayer mounts one correct episode and progress restores after reopening', async ({ page }) => {
  const clip = await readFile('/tmp/hongguo-ui-test.mp4');
  const requests: string[] = [];
  await page.route('**/api/inspect*', async route => {
    const n = new URL(route.request().url()).searchParams.get('episode')!; requests.push(n);
    if (n === '1') await new Promise(resolve => setTimeout(resolve, 500));
    try { await route.fulfill({ json: { state: 'media_ready', mediaUrl: `/api/media/test-${n}`, notes: [] } }); } catch { /* A switched-away request is intentionally aborted. */ }
  });
  await page.route('**/api/media/test-*', route => {
    const range = route.request().headers().range?.match(/bytes=(\d+)-(\d*)/);
    const start = range ? Number(range[1]) : 0, end = range?.[2] ? Math.min(Number(range[2]), clip.length - 1) : clip.length - 1;
    return route.fulfill({ status: range ? 206 : 200, body: clip.subarray(start, end + 1), contentType: 'video/mp4', headers: { 'Accept-Ranges': 'bytes', 'Content-Length': String(end - start + 1), ...(range ? { 'Content-Range': `bytes ${start}-${end}/${clip.length}` } : {}) } });
  });
  await page.goto('/');
  await page.getByRole('button', { name: '立即播放', exact: true }).first().click();
  const watch = page.getByRole('dialog', { name: `正在观看《${drama.title}》` });
  await watch.getByRole('button', { name: '播放第 2 集', exact: true }).click();
  const video = watch.locator('video');
  await expect(video).toHaveCount(1);
  await expect(video).toHaveAttribute('src', '/api/media/test-2');
  await expect.poll(() => video.evaluate((v: HTMLVideoElement) => v.readyState)).toBeGreaterThanOrEqual(2);
  await video.evaluate((v: HTMLVideoElement) => { v.pause(); v.currentTime = 10; v.dispatchEvent(new Event('timeupdate')); });
  await expect.poll(() => video.evaluate((v: HTMLVideoElement) => v.currentTime)).toBeGreaterThanOrEqual(9);
  await watch.getByRole('button', { name: '返回片库' }).click();
  const saved = await page.evaluate(() => JSON.parse(localStorage.getItem('hongguo.library.v1') || '{}'));
  expect(saved.history[0].episode).toBe(2); expect(saved.history[0].seconds).toBeGreaterThanOrEqual(9);
  expect(saved.history[0].drama.mediaUrl).toBeUndefined();
  await page.getByRole('button', { name: `继续观看《${drama.title}》第 2 集` }).click();
  await expect(page.locator('.watch-view video')).toHaveAttribute('src', '/api/media/test-2');
  await expect.poll(() => page.locator('.playback-slot.is-active video').evaluate((v: HTMLVideoElement) => v.currentTime)).toBeGreaterThanOrEqual(9);
  expect(requests).toContain('2');
});
test('upstream failure is visible and can be retried without fake content', async ({ page }) => {
  let attempt = 0;
  await page.route('**/api/catalog*', route => ++attempt === 1 ? route.fulfill({ status: 502, json: { error: '上游暂时不可用' } }) : route.fulfill({ json: { items: [drama], hasMore: false, source: 'TEST FIXTURE' } }));
  await page.goto('/');
  await expect(page.getByRole('alert')).toContainText('上游暂时不可用');
  await page.getByRole('button', { name: '重新尝试' }).click();
  await expect(page.getByRole('heading', { name: drama.title, exact: true })).toBeVisible();
});

test('first-screen posters, carousel controls and full two-line titles', async ({ page }) => {
  const longTitle = '这是一部用于检查两行标题显示与完整标题提示的自动化测试短剧';
  const items = Array.from({ length: 12 }, (_, i) => ({ ...drama, id: String(7710503618658454553n + BigInt(i)), title: i === 0 ? longTitle : `测试片单 ${i + 1}` }));
  await page.route('**/api/catalog*', route => route.fulfill({ json: { items, hasMore: false, source: 'TEST FIXTURE' } }));
  await page.setViewportSize({ width: 1366, height: 768 }); await page.goto('/');
  const row = page.getByRole('region', { name: '推荐短剧', exact: true });
  await expect(row.locator('.drama-card')).toHaveCount(12);
  const poster = row.locator('.poster-wrap').first();
  expect((await poster.boundingBox())!.y).toBeLessThan(650);
  const name = row.locator('.poster-title').first();
  await expect(name).toHaveAttribute('title', longTitle);
  expect(await name.evaluate(e => getComputedStyle(e).webkitLineClamp)).toBe('2');
  await expect(row.locator('.card-caption').first()).toHaveText('共 3 集');
  await row.getByRole('button', { name: '向右浏览推荐短剧' }).click();
  await expect.poll(() => row.locator('.poster-row').evaluate(e => e.scrollLeft)).toBeGreaterThan(100);
  await row.getByRole('button', { name: '向左浏览推荐短剧' }).click();
  await expect.poll(() => row.locator('.poster-row').evaluate(e => e.scrollLeft)).toBeLessThan(5);
  await page.setViewportSize({ width: 390, height: 844 }); await page.evaluate(() => scrollTo(0, 0));
  expect((await poster.boundingBox())!.y).toBeLessThan(700);
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true);
});

test('preparation displays streamed stages, real download percentage and cancellation', async ({ page }) => {
  await page.addInitScript(() => {
    const original = window.fetch;
    window.fetch = async (...args: Parameters<typeof fetch>) => {
      if (!String(args[0]).includes('/api/inspect')) return original(...args);
      const timers: number[] = [];
      const encoder = new TextEncoder();
      const body = new ReadableStream({
        start(controller) {
          const emit = (progress: object) => controller.enqueue(encoder.encode(JSON.stringify({ type: 'progress', progress }) + '\n'));
          emit({ stage: 'resolving' });
          timers.push(setTimeout(() => emit({ stage: 'downloading', downloadedBytes: 2097152, totalBytes: 4194304 }), 100));
          timers.push(setTimeout(() => emit({ stage: 'processing' }), 2400));
        },
        cancel() { timers.forEach(clearTimeout); document.documentElement.dataset.streamCancelled = 'true'; },
      });
      return new Response(body, { headers: { 'content-type': 'application/x-ndjson' } });
    };
  });
  await page.goto('/'); await page.getByRole('button', { name: '立即播放', exact: true }).first().click();
  await page.getByText('查看准备进度',{exact:true}).click();
  await expect(page.getByRole('heading', { name: '正在下载这一集' })).toBeVisible();
  await expect(page.getByRole('progressbar', { name: '视频下载进度' })).toHaveAttribute('value', '50');
  await expect(page.locator('.preparation-time')).toHaveText(/已等待 [1-9]\d* 秒/);
  await expect(page.getByRole('heading', { name: '服务器正在准备视频' })).toBeVisible();
  await expect(page.getByRole('progressbar')).toHaveCount(0);
  await page.getByRole('button', { name: '返回片库' }).click();
  await expect.poll(() => page.locator('html').getAttribute('data-stream-cancelled')).toBe('true');
  await expect(page.locator('.watch-view')).toHaveCount(0);
});

test('search separates matching titles from related dramas and seasons open without preparing',async({page})=>{
 const next={...drama,id:'7706857110667004952',title:'回归测试短剧第二季',seasonIndex:2};
 await page.route('**/api/catalog*',route=>route.fulfill({json:{items:[{...drama,match:'exact'},{...next,match:'title'},{...drama,id:'7710503618658454554',title:'其他相关故事',match:'related'}],hasMore:false,source:'TEST FIXTURE'}}));
 await page.route('**/api/related*',route=>route.fulfill({json:{seasons:[{...drama,seasonIndex:1,status:'finished',confirmed:true},{...next,status:'ongoing',confirmed:true}],similar:[],recommended:[],notice:'TEST FIXTURE'}}));
 let prepares=0;await page.route('**/api/inspect*',route=>{prepares++;return route.fulfill({json:{}})});
 await page.goto('/');const search=page.getByRole('textbox',{name:'搜索短剧或粘贴官方链接'});await search.fill('回归测试短剧');await search.press('Enter');
 await expect(page.getByRole('heading',{name:'标题匹配',exact:true})).toBeVisible();await expect(page.getByRole('heading',{name:'相关短剧 · 非准确匹配'})).toBeVisible();
 await page.getByRole('button',{name:'查看《回归测试短剧》详情',exact:true}).click();
 await page.getByRole('button',{name:'第 2 季 已确认系列关系',exact:false}).click();
 expect(prepares).toBe(0);
});

test('infinite feed keeps sessions, stops duplicate-only pages and bounds rendered posters',async({page})=>{
 let calls=0;let sessionSeen=false;
 const items=Array.from({length:300},(_,i)=>({...drama,id:String(7710503618658454553n+BigInt(i)),title:`长片库 ${i}`}));
 await page.route('**/api/catalog*',route=>{calls++;const u=new URL(route.request().url());if(u.searchParams.get('cursor'))sessionSeen=u.searchParams.get('session')==='test-session';return route.fulfill({json:{items,cursor:`cursor-${calls}`,session:'test-session',hasMore:true,source:'TEST FIXTURE'}})});
 await page.goto('/');await page.getByRole('button',{name:'短剧片库',exact:true}).click();await expect(page.locator('.virtual-grid')).toBeVisible();
 expect(await page.locator('.drama-card').count()).toBeLessThan(100);
 for(let i=0;i<4;i++){await page.evaluate(()=>scrollTo(0,document.body.scrollHeight));await page.waitForTimeout(400)}
 await expect.poll(()=>sessionSeen).toBe(true);const stopped=calls;await page.waitForTimeout(800);expect(calls).toBe(stopped);
 expect(await page.locator('.drama-card').count()).toBeLessThan(100);
});

test('quality switch resumes and only next episode is prefetched after playback',async({page})=>{
 const clip=await readFile('/tmp/hongguo-ui-test.mp4');const calls:{episode:string|null;quality:string|null;prefetch:boolean}[]=[];
 await page.route('**/api/inspect*',route=>{const u=new URL(route.request().url());calls.push({episode:u.searchParams.get('episode'),quality:u.searchParams.get('quality'),prefetch:u.searchParams.get('prefetch')==='1'});return route.fulfill({json:{state:'media_ready',mediaUrl:`/api/media/test-${u.searchParams.get('episode')}-${u.searchParams.get('quality')}`,quality:u.searchParams.get('quality'),qualities:['540p','720p'],preparationMs:1000,notes:[]}})});
 await page.route('**/api/media/test-*',route=>route.fulfill({body:clip,contentType:'video/mp4',headers:{'Accept-Ranges':'bytes'}}));
 await page.goto('/');await page.getByRole('button',{name:'立即播放',exact:true}).first().click();
 const video=page.locator('.playback-slot.is-active video');await expect.poll(()=>video.evaluate((v:HTMLVideoElement)=>v.readyState)).toBeGreaterThanOrEqual(2);
 await video.evaluate((v:HTMLVideoElement)=>{v.pause();v.currentTime=8;v.dispatchEvent(new Event('timeupdate'))});
 await video.evaluate((v:HTMLVideoElement)=>{(window as any).__qualityVideo=v;v.volume=.35});
 await page.locator('.art-control-fullscreenWeb').click();
 await expect(page.locator('.art-container')).toHaveClass(/watch-media-fullscreen/);
 await page.locator('.art-control-definition').click();await page.locator('.art-control-definition').getByText('720P',{exact:true}).click();
 await expect(video).toHaveAttribute('src','/api/media/test-1-720p');await expect.poll(()=>video.evaluate((v:HTMLVideoElement)=>v.currentTime)).toBeGreaterThanOrEqual(7);
 expect(await video.evaluate(v=>v===(window as any).__qualityVideo)).toBe(false);
 await expect(page.locator('.art-container')).toHaveClass(/watch-media-fullscreen/);
 await page.locator('.art-control-fullscreenWeb').click();
 expect(await video.evaluate((v:HTMLVideoElement)=>v.paused)).toBe(true);
 expect(await video.evaluate((v:HTMLVideoElement)=>v.volume)).toBeCloseTo(.35);
 expect(calls.filter(c=>c.prefetch)).toHaveLength(0);
 await video.evaluate((v:HTMLVideoElement)=>{v.currentTime=13;void v.play()});
 await expect.poll(()=>calls.filter(c=>c.prefetch).length,{timeout:14000}).toBe(1);
 expect(calls.find(c=>c.prefetch)).toEqual({episode:'2',quality:'720p',prefetch:true});
 // Native MP4 may stop preload below 15 seconds; the API alone must not
 // claim ready. HLS readiness and unchanged MediaSource are checked below.
 await expect(page.locator('.playing-status')).toContainText(/下一集/);
 await expect(page.locator('.playback-slot[aria-hidden="true"] video')).toHaveCount(0);
 await page.getByRole('button',{name:'返回片库'}).click();
 const data=await page.evaluate(()=>JSON.parse(localStorage.getItem('hongguo.library.v1')||'{}'));expect(data.quality).toBe('720p');
});


test('type and genre filters compose and season navigation is at the top',async({page})=>{
 const requested:string[]=[];
 await page.route('**/api/catalog*',route=>{requested.push(route.request().url());return route.fulfill({json:{items:[{...drama,contentType:'comic'}],hasMore:false,source:'TEST FIXTURE'}})});
 await page.route('**/api/related*',route=>route.fulfill({json:{seasonsComplete:true,seasons:[{...drama,seasonIndex:1,confirmed:true,status:'finished'},{...drama,id:'7710503618658454554',seasonIndex:2,confirmed:true,status:'coming_soon'}],similar:[],recommended:[],notice:'TEST FIXTURE'}}));
 await page.goto('/');await page.getByRole('button',{name:'短剧片库',exact:true}).click();await page.getByRole('button',{name:'漫剧',exact:true}).click();await page.getByRole('button',{name:'玄幻奇幻',exact:true}).click();
 await expect.poll(()=>requested.some(url=>{const u=new URL(url);return u.searchParams.get('type')==='comic'&&u.searchParams.get('category')==='fantasy'})).toBe(true);
 await page.getByRole('button',{name:'查看《回归测试短剧》详情',exact:true}).click();await expect(page.locator('.season-summary')).toContainText('共 2 季');await expect(page.locator('.season-top')).toContainText('即将上线');
 const season=await page.locator('.season-top').boundingBox(),episodes=await page.locator('.detail-body .episode-heading').boundingBox();expect(season!.y).toBeLessThan(episodes!.y);
});

test('switching episode pauses old media while next episode prepares',async({page})=>{
 const clip=await readFile('/tmp/hongguo-ui-test.mp4');let pending=false;let release=()=>{};const nextReady=new Promise<void>(resolve=>{release=resolve});
 await page.route('**/api/inspect*',async route=>{const n=new URL(route.request().url()).searchParams.get('episode');if(n==='2'){pending=true;await nextReady}await route.fulfill({json:{state:'media_ready',mediaUrl:`/api/media/pause-${n}`,qualities:['540p'],quality:'540p'}})});
 await page.route('**/api/media/pause-*',route=>route.fulfill({body:clip,contentType:'video/mp4'}));
 await page.goto('/');await page.getByRole('button',{name:'立即播放',exact:true}).first().click();const video=page.locator('.playback-slot.is-active video');await expect.poll(()=>video.evaluate((v:HTMLVideoElement)=>v.currentTime)).toBeGreaterThan(0);
 await page.getByRole('button',{name:'播放第 2 集',exact:true}).click();await expect.poll(()=>pending).toBe(true);expect(await video.evaluate((v:HTMLVideoElement)=>v.paused)).toBe(true);await expect(page.locator('.playback-frozen-frame')).toHaveCount(1);release();await expect(video).toHaveAttribute('src','/api/media/pause-2');
});

test('media failure retry is clickable and reloads the same cached URL',async({page})=>{
 const clip=await readFile('/tmp/hongguo-ui-test.mp4');let fixed=false,mediaCalls=0,inspections=0;
 await page.route('**/api/inspect*',route=>{inspections++;return route.fulfill({json:{state:'media_ready',mediaUrl:'/api/media/retry-same',qualities:['540p'],quality:'540p'}})});
 await page.route('**/api/media/retry-same',route=>{mediaCalls++;return fixed?route.fulfill({body:clip,contentType:'video/mp4'}):route.fulfill({status:404,body:'temporary failure'})});
 await page.goto('/');await page.getByRole('button',{name:'立即播放',exact:true}).first().click();const retry=page.getByRole('button',{name:'重新尝试',exact:true});await expect(retry).toBeVisible();const before=mediaCalls;fixed=true;await retry.click();await expect.poll(()=>inspections).toBe(2);await expect.poll(()=>mediaCalls).toBeGreaterThan(before);await expect.poll(()=>page.locator('.playback-slot.is-active video').evaluate((v:HTMLVideoElement)=>v.currentTime)).toBeGreaterThan(0);
});

test('manual viewing can preload early while automatic next episode is disabled',async({page})=>{
 const clip=await readFile('/tmp/hongguo-ui-test.mp4');let prefetched=0;
 await page.addInitScript(()=>localStorage.setItem('hongguo.library.v1',JSON.stringify({favorites:[],history:[],speed:2,autoplay:false,preload:true})));
 await page.route('**/api/inspect*',route=>{const u=new URL(route.request().url());if(u.searchParams.get('prefetch')==='1')prefetched++;return route.fulfill({json:{state:'media_ready',mediaUrl:`/api/media/early-${u.searchParams.get('episode')}`,qualities:['540p'],quality:'540p',preparationMs:1000}})});
 await page.route('**/api/media/early-*',route=>route.fulfill({body:clip,contentType:'video/mp4'}));
 await page.goto('/');await page.getByRole('button',{name:'立即播放',exact:true}).first().click();await expect.poll(()=>page.locator('.playback-slot.is-active video').evaluate((v:HTMLVideoElement)=>v.currentTime)).toBeGreaterThan(0);
 await expect(page.getByRole('checkbox',{name:'自动播放下一集'})).not.toBeChecked();await expect.poll(()=>prefetched,{timeout:12000}).toBe(1);
 await page.getByRole('checkbox',{name:'提前准备下一集'}).uncheck();await expect(page.getByRole('checkbox',{name:'自动播放下一集'})).not.toBeChecked();
});

test('HLS plays before the final playlist and follows later segments',async({page})=>{
 let complete=false,partialRequests=0;const token='a'.repeat(40),base=`/api/media/${token}/`;const manifest=await readFile('/tmp/hongguo-hls-fixture/index.m3u8','utf8');
 const lines=manifest.split('\n');let segments=0;const partial:string[]=[];for(const line of lines){if(line.startsWith('#EXTINF:')&&segments>=4)break;if(line.endsWith('.m4s'))segments++;partial.push(line)}
 await page.route('**/api/inspect*',route=>route.fulfill({json:{state:'media_ready',mediaUrl:base+'index.m3u8',mediaType:'hls',durationSeconds:24,quality:'540p',qualities:['540p']}}));
 await page.route(`**${base}*`,async route=>{const name=new URL(route.request().url()).pathname.split('/').pop()!;if(name==='index.m3u8'){if(!complete)partialRequests++;return route.fulfill({body:complete?manifest:partial.join('\n')+'\n',contentType:'application/vnd.apple.mpegurl'})};return route.fulfill({body:await readFile('/tmp/hongguo-hls-fixture/'+name),contentType:'video/mp4'})});
 await page.goto('/');await page.getByRole('button',{name:'立即播放',exact:true}).first().click();await expect.poll(()=>page.locator('.playback-slot.is-active video').evaluate((v:HTMLVideoElement)=>v.currentTime),{timeout:12000}).toBeGreaterThan(0);expect(partialRequests).toBeGreaterThan(0);expect(complete).toBe(false);
 complete=true;await expect.poll(()=>page.locator('.playback-slot.is-active video').evaluate((v:HTMLVideoElement)=>v.duration),{timeout:15000}).toBeGreaterThan(23);await page.getByRole('button',{name:'返回片库'}).click();
});

test('homepage warms 30 then 50 candidates and details raise prefix priority',async({page})=>{
 const items=Array.from({length:60},(_,i)=>({...drama,id:String(7710503618658454553n+BigInt(i)),title:`预热测试 ${i}`}));
 const snapshots:{items:{id:string;priority:number;seconds:number}[];paused:boolean}[]=[];
 await page.route('**/api/catalog*',route=>route.fulfill({json:{items,hasMore:false,source:'TEST FIXTURE'}}));
 await page.route('**/api/prewarm',route=>{snapshots.push(route.request().postDataJSON());return route.fulfill({status:202,json:{accepted:0}})});
 await page.goto('/');await expect.poll(()=>snapshots.some(s=>!s.paused&&s.items.length===30)).toBe(true);
 await expect.poll(()=>snapshots.some(s=>!s.paused&&s.items.length===50),{timeout:15000}).toBe(true);
 await page.getByRole('button',{name:'查看《预热测试 0》详情',exact:true}).first().click();
 await expect.poll(()=>snapshots.some(s=>s.items.some(c=>c.id===drama.id&&c.priority===2&&c.seconds===12))).toBe(true);
 expect(snapshots.every(s=>s.items.length<=50)).toBe(true);
});

test('switching joins pending next demand and falls back to foreground on failure',async({page})=>{
 const clip=await readFile('/tmp/hongguo-ui-test.mp4');let promotionPending=false,foregroundNext=0;let release!:()=>void;const blocked=new Promise<void>(r=>release=r);
 await page.route('**/api/inspect*',async route=>{const u=new URL(route.request().url()),n=u.searchParams.get('episode');const bg=u.searchParams.get('prefetch')==='1';if(n==='2'&&bg&&u.searchParams.get('scope')!=='prefix'){promotionPending=true;await blocked;await route.fulfill({status:502,json:{error:'test temporary failure'}}).catch(()=>{});return}if(n==='2'&&!bg)foregroundNext++;await route.fulfill({json:{state:'media_ready',mediaUrl:`/api/media/lifecycle-${n}`,durationSeconds:24,quality:'1080p',qualities:['1080p']}}).catch(()=>{})});
 await page.route('**/api/media/lifecycle-*',route=>route.fulfill({body:clip,contentType:'video/mp4'}));
 try{await page.goto('/');await page.getByRole('button',{name:'立即播放',exact:true}).first().click();const video=page.locator('.playback-slot.is-active video');await expect.poll(()=>video.evaluate((v:HTMLVideoElement)=>v.readyState)).toBeGreaterThanOrEqual(2);await video.evaluate((v:HTMLVideoElement)=>{v.currentTime=11;void v.play()});await expect.poll(()=>promotionPending,{timeout:14000}).toBe(true);await page.getByRole('button',{name:'播放第 2 集',exact:true}).click();release();await expect.poll(()=>foregroundNext).toBe(1);await expect(video).toHaveAttribute('src','/api/media/lifecycle-2');await expect.poll(()=>video.evaluate((v:HTMLVideoElement)=>v.currentTime)).toBeGreaterThan(0)}finally{release()}
});

test('HTTP-style crypto without randomUUID renders homepage and player',async({page})=>{
 const errors:string[]=[];page.on('pageerror',e=>errors.push(e.message));
 await page.addInitScript(()=>{Object.defineProperty(globalThis.crypto,'randomUUID',{value:undefined,configurable:true})});
 await page.route('**/api/inspect*',route=>route.fulfill({json:{state:'media_ready',mediaUrl:'/api/media/http-compat',quality:'1080p',qualities:['1080p']}}));
 const clip=await readFile('/tmp/hongguo-ui-test.mp4');await page.route('**/api/media/http-compat',route=>route.fulfill({contentType:'video/mp4',body:clip}));
 await page.goto('/');await expect(page.getByRole('heading',{name:drama.title,exact:true})).toBeVisible();await page.getByRole('button',{name:'立即播放',exact:true}).first().click();await expect.poll(()=>page.locator('.playback-slot.is-active video').evaluate((v:HTMLVideoElement)=>v.readyState)).toBeGreaterThanOrEqual(2);expect(errors).toEqual([]);
});

test('failed HLS automatically prepares isolated MP4 fallback',async({page})=>{
 const clip=await readFile('/tmp/hongguo-ui-test.mp4');let fallbackCalls=0;
 await page.route('**/api/inspect*',route=>{const mp4=new URL(route.request().url()).searchParams.get('delivery')==='mp4';if(mp4)fallbackCalls++;return route.fulfill({json:{state:'media_ready',mediaUrl:mp4?'/api/media/recovery-mp4':'/api/media/'+'f'.repeat(40)+'/index.m3u8',durationSeconds:24,quality:'1080p',qualities:['1080p']}})});
 await page.route('**/api/media/'+ 'f'.repeat(40)+'/**',route=>route.fulfill({status:200,body:'invalid HLS manifest'}));await page.route('**/api/media/recovery-mp4',route=>route.fulfill({body:clip,contentType:'video/mp4'}));
 await page.goto('/');await page.getByRole('button',{name:'立即播放',exact:true}).first().click();await expect.poll(()=>fallbackCalls,{timeout:25000}).toBe(1);await expect(page.locator('.playback-slot.is-active video')).toHaveAttribute('src','/api/media/recovery-mp4');await expect.poll(()=>page.locator('.playback-slot.is-active video').evaluate((v:HTMLVideoElement)=>v.currentTime)).toBeGreaterThan(0);
});

test('five HLS episodes reuse buffered slots and preserve a visible frame through handoff',async({page})=>{
 test.setTimeout(110000);
 const episodes=Array.from({length:5},(_,i)=>({number:i+1,id:String(i+1),state:'listed'}));
 await page.route('**/api/series*',r=>r.fulfill({json:{...detail,episodeCount:5,episodes}}));
 await page.addInitScript(()=>localStorage.setItem('hongguo.library.v1',JSON.stringify({favorites:[],history:[],speed:2,autoplay:true,preload:true,quality:'best'})));
 const manifest=await readFile('/tmp/hongguo-hls-fixture/index.m3u8');
 let foreground=0,background=0;
 await page.route('**/api/inspect*',r=>{const q=new URL(r.request().url()).searchParams,n=q.get('episode')!,token=n.repeat(40);if(q.get('prefetch')==='1')background++;else foreground++;return r.fulfill({json:{state:'media_ready',mediaUrl:`/api/media/${token}/index.m3u8`,durationSeconds:24,quality:'1080p',qualities:['1080p']}})});
 await page.route(/\/api\/media\/[1-5]{40}\/.+/,async r=>{const name=new URL(r.request().url()).pathname.split('/').pop()!;return r.fulfill({body:name==='index.m3u8'?manifest:await readFile('/tmp/hongguo-hls-fixture/'+name),contentType:name==='index.m3u8'?'application/vnd.apple.mpegurl':'video/mp4'})});
 await page.goto('/');await page.getByRole('button',{name:'立即播放',exact:true}).first().click();
 const active=page.locator('.playback-slot.is-active video');await expect.poll(()=>active.evaluate((v:HTMLVideoElement)=>v.currentTime)).toBeGreaterThan(0);
 for(let n=1;n<=4;n++){
  await expect(page.getByText('下一集已就绪',{exact:false})).toBeVisible({timeout:14000});
  await page.locator(`.playback-slot[data-episode="${n+1}"] video`).evaluate(v=>{(window as any).__preparedVideo=v;(window as any).__preparedSrc=(v as HTMLVideoElement).src});
  await expect(page.locator('.playback-slot')).toHaveCount(2);
  if(n===1){await page.locator('.is-active .art-control-fullscreenWeb').click();await expect(page.locator('.art-container')).toHaveClass(/watch-media-fullscreen/)}
  await expect(page.locator(`.playback-slot.is-active[data-episode="${n+1}"]`)).toBeVisible({timeout:18000});
  expect(await active.evaluate(v=>v===(window as any).__preparedVideo&&(v as HTMLVideoElement).src===(window as any).__preparedSrc)).toBe(true);
  await expect(page.locator('.art-container')).toHaveClass(/watch-media-fullscreen/);
  await expect(page.locator('.screen-state')).toHaveCount(0);
 }
 await expect.poll(()=>active.evaluate((v:HTMLVideoElement)=>v.ended),{timeout:18000}).toBe(true);
 expect(foreground).toBe(1);expect(background).toBe(4);
});

test('detail metadata is reused and preparation cover remains until first frame',async({page})=>{
 const clip=await readFile('/tmp/hongguo-ui-test.mp4');let detailCalls=0;let release!:()=>void;const hold=new Promise<void>(r=>release=r);
 await page.route('**/api/series*',r=>{detailCalls++;return r.fulfill({json:{...detail,cover:'/test-poster.svg'}})});
 await page.route('**/test-poster.svg',r=>r.fulfill({body:'<svg xmlns="http://www.w3.org/2000/svg" width="90" height="160"><rect width="90" height="160" fill="#501818"/></svg>',contentType:'image/svg+xml'}));
 await page.route('**/api/inspect*',r=>r.fulfill({json:{state:'media_ready',mediaUrl:'/api/media/held-first-frame'}}));
 await page.route('**/api/media/held-first-frame',async r=>{await hold;await r.fulfill({body:clip,contentType:'video/mp4'}).catch(()=>{})});
 try{
  await page.goto('/');await page.getByRole('button',{name:'查看《回归测试短剧》详情',exact:true}).click();await page.getByRole('dialog').getByRole('button',{name:'立即播放',exact:true}).click();
  await expect(page.locator('.screen-state')).toBeVisible();await expect(page.locator('.preparation-art')).toHaveAttribute('src','/test-poster.svg');
  await expect(page.locator('.preparation-steps')).not.toBeVisible();await expect(page.getByText('本机处理',{exact:true})).toHaveCount(0);
  expect(detailCalls).toBe(1);await page.screenshot({path:'/tmp/hongguo-startup-cover.png'});release();await expect(page.locator('.screen-state')).toHaveCount(0);await expect.poll(()=>page.locator('.is-active video').evaluate((v:HTMLVideoElement)=>v.currentTime)).toBeGreaterThan(0);
 }finally{release()}
});

for(const fast of [true,false])test(`startup ${fast?'advances on sustained fast growth':'keeps safe buffering on slow growth'}`,async({page})=>{
 const token=(fast?'c':'d').repeat(40),base=`/api/media/${token}/`;let complete=false;
 const manifest=await readFile('/tmp/hongguo-hls-fixture/index.m3u8','utf8');const partial:string[]=[];let segments=0;for(const line of manifest.split('\n')){if(line.startsWith('#EXTINF:')&&segments>=4)break;if(line.endsWith('.m4s'))segments++;partial.push(line)}
 await page.route('**/api/inspect*',r=>r.fulfill({json:{state:'media_ready',mediaUrl:base+'index.m3u8',durationSeconds:120,quality:'1080p',qualities:['1080p']}}));
 await page.route(`**${base}*`,async r=>{const name=new URL(r.request().url()).pathname.split('/').pop()!;if(name==='index.m3u8')return r.fulfill({body:complete?manifest:partial.join('\n')+'\n',contentType:'application/vnd.apple.mpegurl'});if(name.startsWith('seg'))await new Promise(resolve=>setTimeout(resolve,fast?600:1800));await r.fulfill({body:await readFile('/tmp/hongguo-hls-fixture/'+name),contentType:'video/mp4'}).catch(()=>{})});
 await page.goto('/');await page.getByRole('button',{name:'立即播放',exact:true}).first().click();
 if(fast){await expect.poll(()=>page.locator('video').first().evaluate((v:HTMLVideoElement)=>v.currentTime),{timeout:10000}).toBeGreaterThan(0);expect(complete).toBe(false)}
 else{await expect.poll(()=>page.locator('video').first().evaluate((v:HTMLVideoElement)=>v.buffered.length?v.buffered.end(0):0),{timeout:15000}).toBeGreaterThan(7);expect(await page.locator('video').first().evaluate((v:HTMLVideoElement)=>v.currentTime)).toBe(0);await expect(page.locator('.screen-state')).toBeVisible();complete=true;await expect.poll(()=>page.locator('.is-active video').evaluate((v:HTMLVideoElement)=>v.currentTime),{timeout:15000}).toBeGreaterThan(0)}
 await page.getByRole('button',{name:'返回片库'}).click();
});

test('server readiness gates autoplay and unified heartbeat replaces legacy leases',async({page})=>{
 let safe=false,legacy=0;const snapshots:any[]=[];
 await page.route('**/api/watch-session',r=>{legacy++;return r.fulfill({json:{ok:true}})});
 await page.route('**/api/media-lease*',r=>{legacy++;return r.fulfill({json:{ok:true}})});
 await page.route('**/api/playback/session',r=>{const snapshot=r.request().postDataJSON();snapshots.push(snapshot);return r.fulfill({json:{ok:true,...(snapshot.media?{current:{startupSafe:safe,complete:safe,producedSeconds:24,active:!safe,failed:false}}:{})}})});
 await page.route('**/api/inspect*',r=>r.fulfill({contentType:'application/x-ndjson',body:JSON.stringify({type:'progress',progress:{stage:'processing',media:{state:'media_ready',mediaUrl:'/api/media/gate/index.m3u8',durationSeconds:24,startupSafe:false}}})+'\n'+JSON.stringify({type:'result',result:{state:'media_ready',mediaUrl:'/api/media/gate/index.m3u8',durationSeconds:24,startupSafe:false}})+'\n'}));
 const {readFile}=await import('node:fs/promises');
 await page.route('**/api/media/gate/*',async r=>{const name=new URL(r.request().url()).pathname.split('/').pop()!;return r.fulfill({body:await readFile('/tmp/hongguo-hls-fixture/'+name),contentType:name.endsWith('m3u8')?'application/vnd.apple.mpegurl':'video/mp4'})});
 await page.goto('/');await page.getByRole('button',{name:'立即播放',exact:true}).first().click();
 const video=page.locator('.watch-view video');await expect.poll(()=>video.evaluate((v:HTMLVideoElement)=>v.readyState)).toBeGreaterThanOrEqual(2);
 expect(await video.evaluate((v:HTMLVideoElement)=>v.paused)).toBe(true);safe=true;
 await expect.poll(()=>page.locator('.playback-slot.is-active video').evaluate((v:HTMLVideoElement)=>v.currentTime),{timeout:10000}).toBeGreaterThan(0);
 expect(legacy).toBe(0);await page.getByRole('button',{name:'返回片库'}).click();await expect.poll(()=>snapshots.at(-1)?.release).toBe(true);
 expect(snapshots.map(s=>s.sequence)).toEqual([...snapshots.map(s=>s.sequence)].sort((a,b)=>a-b));
});

test('closing during pending next preparation cannot resurrect the viewing session',async({page})=>{
 const clip=await readFile('/tmp/hongguo-ui-test.mp4');const snapshots:any[]=[];let pending:any;
 await page.route('**/api/playback/session',r=>{snapshots.push(r.request().postDataJSON());return r.fulfill({json:{ok:true}})});
 await page.route('**/api/inspect*',r=>{if(new URL(r.request().url()).searchParams.get('prefetch')==='1'){pending=r;return new Promise(()=>{})}return r.fulfill({json:{state:'media_ready',mediaUrl:'/api/media/closing-1',durationSeconds:24,notes:[]}})});
 await page.route('**/api/media/closing-1',r=>r.fulfill({body:clip,contentType:'video/mp4'}));
 await page.goto('/');await page.getByRole('button',{name:'立即播放',exact:true}).first().click();
 const video=page.locator('.playback-slot.is-active video');await expect.poll(()=>video.evaluate((v:HTMLVideoElement)=>v.currentTime)).toBeGreaterThan(0);
 await video.evaluate((v:HTMLVideoElement)=>{v.currentTime=11;void v.play()});await expect.poll(()=>!!pending,{timeout:10000}).toBe(true);
 await page.getByRole('button',{name:'返回片库',exact:true}).click();await expect.poll(()=>snapshots.at(-1)?.release).toBe(true);
 await pending.fulfill({status:502,json:{error:'cancelled pending preparation'}}).catch(()=>{});
 await page.waitForTimeout(300);expect(snapshots.at(-1).release).toBe(true);
});

test('standby resumes a manifest aborted before parsing without replacing its video',async({page})=>{
 const {readFile}=await import('node:fs/promises');let manifests=0;
 await page.route('**/api/inspect*',r=>{const n=new URL(r.request().url()).searchParams.get('episode');return r.fulfill({json:{state:'media_ready',mediaUrl:`/api/media/manifest-${n}/index.m3u8`,durationSeconds:24,notes:[]}})});
 await page.route('**/api/media/manifest-*/*',async r=>{
  const url=new URL(r.request().url()),name=url.pathname.split('/').pop()!;
  if(url.pathname.includes('manifest-2')&&name==='index.m3u8'&&++manifests===1)await new Promise(resolve=>setTimeout(resolve,4000));
  await r.fulfill({body:await readFile('/tmp/hongguo-hls-fixture/'+name),contentType:name.endsWith('m3u8')?'application/vnd.apple.mpegurl':'video/mp4'}).catch(()=>{});
 });
 await page.goto('/');await page.getByRole('button',{name:'立即播放',exact:true}).first().click();
 await expect.poll(()=>manifests,{timeout:12000}).toBe(1);
 await page.locator('.playback-slot[data-episode="2"] video').evaluate(v=>{(window as any).__manifestVideo=v});
 await page.locator('.playback-slot.is-active video').evaluate(v=>v.dispatchEvent(new Event('seeking')));
 await expect.poll(()=>manifests,{timeout:8000}).toBeGreaterThanOrEqual(2);
 await expect(page.getByText('下一集已就绪',{exact:false})).toBeVisible({timeout:10000});
 expect(await page.locator('.playback-slot[data-episode="2"] video').evaluate(v=>v===(window as any).__manifestVideo)).toBe(true);
});

test('HEVC Main fMP4 decodes through the production Hls light player',async({page})=>{
 let chosen='';
 await page.route('**/api/inspect*',r=>{chosen=new URL(r.request().url()).searchParams.get('codec')||'';return r.fulfill({json:{state:'media_ready',outputCodec:'hevc',mediaUrl:'/api/media/hevc-real/index.m3u8',durationSeconds:24,notes:[]}})});
 await page.route('**/api/media/hevc-real/*',async r=>{const name=new URL(r.request().url()).pathname.split('/').pop()!;await r.fulfill({body:await readFile('/tmp/hongguo-hevc-fixture/'+name),contentType:name.endsWith('m3u8')?'application/vnd.apple.mpegurl':'video/mp4'})});
 await page.goto('/');await page.getByRole('button',{name:'立即播放',exact:true}).first().click();
 await expect.poll(()=>chosen).toBe('hevc-main');
 await expect.poll(()=>page.locator('.playback-slot.is-active video').evaluate((v:HTMLVideoElement)=>v.currentTime),{timeout:15000}).toBeGreaterThan(0);
 expect(await page.locator('.playback-slot.is-active video').evaluate((v:HTMLVideoElement)=>v.videoWidth)).toBe(360);
});

test('failed HEVC decoding falls back once to compatible HLS without MP4 work',async({page})=>{
 const policies:string[]=[];
 await page.route('**/api/inspect*',r=>{const q=new URL(r.request().url()).searchParams;policies.push(`${q.get('codec')}:${q.get('delivery')||'hls'}`);const hevc=q.get('codec')==='hevc-main';return r.fulfill({json:{state:'media_ready',outputCodec:hevc?'hevc':'h264',mediaUrl:`/api/media/${hevc?'hevc-bad':'h264-good'}/index.m3u8`,durationSeconds:24,notes:[]}})});
 await page.route('**/api/media/hevc-bad/*',r=>r.fulfill({status:200,body:'invalid HLS manifest'}));
 await page.route('**/api/media/h264-good/*',async r=>{const name=new URL(r.request().url()).pathname.split('/').pop()!;await r.fulfill({body:await readFile('/tmp/hongguo-hls-fixture/'+name),contentType:name.endsWith('m3u8')?'application/vnd.apple.mpegurl':'video/mp4'})});
 await page.goto('/');await page.getByRole('button',{name:'立即播放',exact:true}).first().click();
 await expect.poll(()=>page.locator('.playback-slot.is-active video').evaluate((v:HTMLVideoElement)=>v.currentTime),{timeout:18000}).toBeGreaterThan(0);
 expect(policies[0]).toBe('hevc-main:hls');expect(policies.filter(p=>p==='hevc-main:hls')).toHaveLength(1);expect(policies).toContain('h264:hls');expect(policies.some(p=>p.endsWith(':mp4'))).toBe(false);
});

test('queue errors do not request a second delivery pipeline',async({page})=>{
 const requests:string[]=[];
 await page.route('**/api/inspect*',r=>{requests.push(r.request().url());return r.fulfill({contentType:'application/x-ndjson',body:JSON.stringify({type:'error',code:'queue_full',error:'视频准备队列已满，请稍后重试'})+'\n'})});
 await page.goto('/');await page.getByRole('button',{name:'立即播放',exact:true}).first().click();await expect(page.getByRole('alert')).toContainText('队列已满');
 await page.waitForTimeout(300);expect(requests).toHaveLength(1);expect(requests[0]).not.toContain('delivery=mp4');
});

test('native HEVC decoder error preserves position and recovers only once',async({page})=>{
 const policies:string[]=[];
 await page.route('**/api/inspect*',r=>{const q=new URL(r.request().url()).searchParams;policies.push(`${q.get('codec')}:${q.get('delivery')||'hls'}`);return r.fulfill({json:{state:'media_ready',outputCodec:q.get('codec')==='hevc-main'?'hevc':'h264',mediaUrl:`/api/media/native-${q.get('codec')}/index.m3u8`,durationSeconds:24,notes:[]}})});
 await page.route('**/api/media/native-*/*',async r=>{const u=new URL(r.request().url()),name=u.pathname.split('/').pop()!,dir=u.pathname.includes('hevc-main')?'hongguo-hevc-fixture':'hongguo-hls-fixture';await r.fulfill({body:await readFile(`/tmp/${dir}/${name}`),contentType:name.endsWith('m3u8')?'application/vnd.apple.mpegurl':'video/mp4'})});
 await page.goto('/');await page.getByRole('button',{name:'立即播放',exact:true}).first().click();
 const video=page.locator('.playback-slot.is-active video');await expect.poll(()=>video.evaluate((v:HTMLVideoElement)=>v.currentTime)).toBeGreaterThan(0);
 await video.evaluate((v:HTMLVideoElement)=>{v.currentTime=7;v.dispatchEvent(new Event('error'));v.dispatchEvent(new Event('error'))});
 await expect.poll(()=>policies.includes('h264:hls')).toBe(true);await expect.poll(()=>page.locator('.playback-slot.is-active video').evaluate((v:HTMLVideoElement)=>v.currentTime)).toBeGreaterThan(6.5);
 expect(policies.filter(p=>p==='hevc-main:hls')).toHaveLength(1);expect(policies.some(p=>p.endsWith(':mp4'))).toBe(false);
});

test('HEVC and AAC terminal timestamps close MSE after progressive EVENT becomes VOD',async({page})=>{
 test.setTimeout(35000);
 await page.addInitScript(()=>localStorage.setItem('hongguo.library.v1',JSON.stringify({favorites:[],history:[],speed:2,autoplay:true,preload:true})));
 let started=0;
 const playlist=(await readFile('/tmp/hongguo-hevc-tail-fixture/index.m3u8')).toString();
 await page.route('**/api/inspect*',r=>{const n=new URL(r.request().url()).searchParams.get('episode');return r.fulfill({json:{state:'media_ready',outputCodec:'hevc',mediaUrl:`/api/media/tail-${n}/index.m3u8`,durationSeconds:26,notes:[]}})});
 await page.route('**/api/media/tail-*/*',async r=>{const name=new URL(r.request().url()).pathname.split('/').pop()!;
  if(name==='index.m3u8'){started||=Date.now();const chunks=playlist.split('#EXTINF:');const body=Date.now()-started<4000?chunks[0].replace('PLAYLIST-TYPE:VOD','PLAYLIST-TYPE:EVENT')+chunks.slice(1,4).map(c=>'#EXTINF:'+c.replace('#EXT-X-ENDLIST','')).join(''):playlist;return r.fulfill({body,contentType:'application/vnd.apple.mpegurl'})}
  return r.fulfill({body:await readFile('/tmp/hongguo-hevc-tail-fixture/'+name),contentType:'video/mp4'});
 });
 await page.goto('/');await page.getByRole('button',{name:'立即播放',exact:true}).first().click();
 const first=page.locator('.playback-slot[data-episode="1"] video');await first.waitFor();await first.evaluate(v=>v.addEventListener('ended',()=>{(window as any).__tailEnded=true},{once:true}));
 await expect.poll(()=>first.evaluate((v:HTMLVideoElement)=>v.currentTime)).toBeGreaterThan(0);
 await expect.poll(()=>page.evaluate(()=>(window as any).__tailEnded),{timeout:25000}).toBe(true);
 await expect.poll(()=>page.locator('.playback-slot[data-episode="2"].is-active video').evaluate((v:HTMLVideoElement)=>v.currentTime),{timeout:5000}).toBeGreaterThan(0);
});

test('transport failures keep the codec and never start duplicate conversion',async({page})=>{
 test.setTimeout(35000);const requests:string[]=[];
 await page.route('**/api/inspect*',r=>{requests.push(r.request().url());return r.fulfill({json:{state:'media_ready',outputCodec:'hevc',mediaUrl:'/api/media/offline/index.m3u8',durationSeconds:24,notes:[]}})});
 await page.route('**/api/media/offline/*',r=>r.abort('internetdisconnected'));
 await page.goto('/');await page.getByRole('button',{name:'立即播放',exact:true}).first().click();await expect(page.getByRole('alert')).toContainText('网络连接中断',{timeout:30000});
 expect(requests).toHaveLength(1);expect(requests[0]).not.toContain('delivery=mp4');expect(requests[0]).toContain('codec=hevc-main');
});

test('homepage snapshot paints immediately during a slow refresh',async({page})=>{
 let release!:()=>void;const waiting=new Promise<void>(resolve=>release=resolve);
 await page.route('**/api/catalog?*',async r=>{await waiting;await r.fulfill({json:{items:[{...drama,title:'最新推荐'}],hasMore:false,source:'official'}}).catch(()=>{})});
 await page.addInitScript(d=>localStorage.setItem('hongguo.home-snapshot.v1',JSON.stringify({at:Date.now(),items:[d],sections:[],source:'上次推荐'})),drama);
 await page.goto('/');await expect(page.locator('.hero h1')).toHaveText(drama.title);await expect(page.locator('.hero-title-skeleton')).toHaveCount(0);
 release();await expect(page.locator('.hero h1')).toHaveText('最新推荐');
});

test('official hot cards acquire verified comic type without delaying the hero',async({page})=>{
 const hot={...drama,id:'7710503618658454554',title:'官方热播测试'};let release!:()=>void;const pending=new Promise<void>(r=>release=r);
 await page.route('**/api/official-home*',r=>r.fulfill({json:{sections:[{title:'热播',items:[hot]}]}}));
 await page.route('**/api/catalog-metadata',async r=>{await pending;await r.fulfill({json:{items:[{id:hot.id,contentType:'comic',tags:['玄幻']}]}}).catch(()=>{})});
 await page.goto('/');await expect(page.locator('.hero h1')).toBeVisible();await expect(page.getByText('类型待确认',{exact:true})).toHaveCount(0);
 release();await expect(page.getByRole('region',{name:'官网热播',exact:true}).locator('.content-type-badge')).toHaveText('漫剧');
});

test('refresh recommendations follows cursor and replaces cards while hot order stays stable',async({page})=>{
 await page.addInitScript(()=>{window.IntersectionObserver=class{observe(){}disconnect(){}unobserve(){}takeRecords(){return []}} as any});
 let requestedCursor='';
 await page.route('**/api/catalog?*',r=>{const u=new URL(r.request().url());requestedCursor=u.searchParams.get('cursor')||'';return r.fulfill({json:{items:requestedCursor?[{...drama,id:'7710503618658454555',title:'下一批推荐'}]:[drama],cursor:requestedCursor?undefined:'official-next',session:'existing-session',hasMore:!requestedCursor,source:'official'}})});
 await page.goto('/');await expect(page.locator('.hero h1')).toHaveText(drama.title);await page.getByRole('button',{name:'换一批推荐',exact:true}).click();
 await expect(page.locator('.hero h1')).toHaveText('下一批推荐');expect(requestedCursor).toBe('official-next');
});

test('search resets hidden content type filter and detail modal resets episode page across recommendations', async ({ page }) => {
 const longDrama = { ...drama, id: '7710503618658454601', title: '长篇测试剧', episodeCount: 60 };
 const shortDrama = { ...drama, id: '7710503618658454602', title: '短篇推荐剧', episodeCount: 5 };
 const searchTypes: string[] = [];
 let relatedCalls = 0;
 await page.route('**/api/catalog*', r => {
  const u = new URL(r.request().url());
  if (u.searchParams.get('q')) searchTypes.push(u.searchParams.get('type') || '');
  return r.fulfill({ json: { items: [{ ...longDrama, match: 'exact' }], hasMore: false, source: 'TEST FIXTURE' } });
 });
 await page.route('**/api/series*', r => {
  const id = new URL(r.request().url()).searchParams.get('id');
  const count = id === shortDrama.id ? 5 : 60;
  const base = id === shortDrama.id ? shortDrama : longDrama;
  return r.fulfill({ json: { ...base, status: 'finished', episodes: Array.from({ length: count }, (_, i) => ({ number: i + 1, id: `${id}-${i + 1}`, state: 'listed' })) } });
 });
 await page.route('**/api/related*', r => {
  relatedCalls++;
  if (relatedCalls === 1) return r.fulfill({ status: 502, json: { error: '季信息暂时不可用' } });
  return r.fulfill({ json: { seasons: [], similar: [], recommended: [shortDrama], notice: 'TEST FIXTURE' } });
 });
 await page.goto('/');
 await page.getByRole('button', { name: '短剧片库', exact: true }).click();
 await page.getByRole('button', { name: '漫剧', exact: true }).click();
 const box = page.getByRole('textbox', { name: '搜索短剧或粘贴官方链接' });
 await box.fill('长篇');
 await box.press('Enter');
 await expect.poll(() => searchTypes).toContain('all');
 await page.getByRole('button', { name: `查看《${longDrama.title}》详情`, exact: true }).click();
 const dialog = page.getByRole('dialog');
 await expect(dialog.getByRole('heading', { name: longDrama.title })).toBeVisible();
 await dialog.getByRole('button', { name: '重试季信息', exact: true }).click();
 await expect(dialog.getByRole('heading', { name: longDrama.title })).toBeVisible();
 await expect(dialog.locator('.season-summary')).toContainText('暂未获取其他季信息');
 await dialog.getByLabel('选择分集范围').selectOption('1');
 await expect(dialog.getByRole('button', { name: '播放第 31 集', exact: true })).toBeVisible();
 await dialog.getByRole('button', { name: `查看《${shortDrama.title}》详情`, exact: true }).click();
 await expect(dialog.getByRole('heading', { name: shortDrama.title })).toBeVisible();
 await expect(dialog.getByRole('button', { name: '播放第 1 集', exact: true })).toBeVisible();
 await expect.poll(() => new URL(page.url()).hash).toContain(`detail=${shortDrama.id}`);
 // Back returns to previous drama in detail modal, then closes detail modal.
 await page.goBack();
 await expect(dialog.getByRole('heading', { name: longDrama.title })).toBeVisible();
 await page.goBack();
 await expect(dialog).toHaveCount(0);
});

test('episode switch replaces URL hash and preload failure backs off instead of tight-looping', async ({ page }) => {
 const clip = await readFile('/tmp/hongguo-ui-test.mp4');
 let prefetchAttempts = 0;
 await page.route('**/api/inspect*', r => {
  const u = new URL(r.request().url());
  const ep = u.searchParams.get('episode');
  if (u.searchParams.get('prefetch') === '1') {
   prefetchAttempts++;
   return r.fulfill({ status: 502, json: { error: 'upstream preload error' } });
  }
  return r.fulfill({ json: { state: 'media_ready', mediaUrl: `/api/media/urlsync-${ep}`, durationSeconds: 24, qualities: ['540p'], quality: '540p' } });
 });
 await page.route('**/api/media/urlsync-*', r => r.fulfill({ body: clip, contentType: 'video/mp4' }));
 await page.goto('/');
 const startHistoryLen = await page.evaluate(() => history.length);
 await page.getByRole('button', { name: '立即播放', exact: true }).first().click();
 const watch = page.getByRole('dialog', { name: `正在观看《${drama.title}》` });
 const video = watch.locator('.playback-slot.is-active video');
 await expect.poll(() => video.evaluate((v: HTMLVideoElement) => v.currentTime)).toBeGreaterThan(0);
 await expect.poll(() => decodeURIComponent(new URL(page.url()).hash)).toContain(`watch=${drama.id}:1`);
 // Wait for first preload failure and verify exponential backoff prevents immediate tight-loop retries.
 await video.evaluate((v: HTMLVideoElement) => { v.currentTime = 11; void v.play(); });
 await expect.poll(() => prefetchAttempts, { timeout: 12000 }).toBe(1);
 await page.waitForTimeout(1200);
 expect(prefetchAttempts).toBe(1);
 // Switch to episode 2: URL updates via replaceState without growing history length.
 await watch.getByRole('button', { name: '播放第 2 集', exact: true }).click();
 await expect.poll(() => decodeURIComponent(new URL(page.url()).hash)).toContain(`watch=${drama.id}:2`);
 const afterSwitchHistoryLen = await page.evaluate(() => history.length);
 expect(afterSwitchHistoryLen).toBe(startHistoryLen + 1);
 // Reloading restores episode 2 directly.
 await page.reload();
 await expect(page.getByRole('dialog', { name: `正在观看《${drama.title}》` }).locator('video')).toHaveAttribute('src', '/api/media/urlsync-2');
});

test('history entries can be removed individually or cleared and badge does not overlap quick actions', async ({ page }) => {
 const hot = { ...drama, id: '7710503618658454701', title: '角标测试剧', contentType: 'comic' as const };
 await page.addInitScript(d => {
  localStorage.setItem('hongguo.library.v1', JSON.stringify({
   favorites: [],
   history: [{ drama: d, episode: 2, seconds: 30, duration: 120, updatedAt: Date.now(), completed: false }],
   speed: 1, autoplay: true, preload: true, quality: 'best',
  }));
 }, hot);
 await page.route('**/api/catalog*', r => r.fulfill({ json: { items: [hot], hasMore: false, source: 'TEST FIXTURE' } }));
 await page.goto('/');
 const card = page.locator('.drama-card').first();
 await card.hover();
 const badgeBox = await card.locator('.content-type-badge').boundingBox();
 const quickBox = await card.locator('.card-quick').boundingBox();
 expect(badgeBox!.y + badgeBox!.height).toBeLessThanOrEqual(quickBox!.y);
 await page.getByRole('button', { name: '观看记录', exact: true }).click();
 await expect(page.getByRole('button', { name: `删除《${hot.title}》观看记录`, exact: true })).toBeVisible();
 await page.getByRole('button', { name: `删除《${hot.title}》观看记录`, exact: true }).click();
 await expect(page.getByText('你的下一段故事，还没开始')).toBeVisible();
});
