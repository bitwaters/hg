import { useEffect, useRef, useState } from 'react';
import Artplayer from 'artplayer';
import {attachStream,warmStream,clearWarmSegments} from './streaming';
import {bufferAhead,startupTarget,reportPlayback} from './playback-policy';
import {shouldPreload,preparationEstimate} from './preload';
import {updatePrewarm,warmSessionID} from './recommendation-prewarm';
import type { Detail, Drama, Library, PreparationProgress, PreparationStage, Playback } from './types';
import { getJSON, preparePlayback } from './api';
import { addProgress, nextEpisode, resumePosition, toggleFavorite } from './library';
import { Icon } from './icons';

export function Watch({ initial, initialEpisode, library, updateLibrary, onClose }: { initial: Drama; initialEpisode: number; library: Library; updateLibrary: (fn: (old: Library) => Library) => void; onClose: () => void }) {
  const [detail, setDetail] = useState<Detail | null>(null);
  const [episode, setEpisode] = useState(initialEpisode);
  const [media, setMedia] = useState('');
  const [loadVersion,setLoadVersion]=useState(0);
  const [quality,setQuality]=useState(library.quality||'best');
  const [qualities,setQualities]=useState<string[]>([]);
  const [actualQuality,setActualQuality]=useState('');
  const [qualityNotice,setQualityNotice]=useState('');
  const [preloadStatus,setPreloadStatus]=useState('');
  const leaseID=useRef(warmSessionID());
  const qualityAction=useRef<(q:string)=>void>(()=>{});
  const switchPaused=useRef(false);
  const retryIntent=useRef(false);
  const fallback=useRef(false);
  useEffect(()=>{fallback.current=false},[initial.id,episode,quality]);
  const durationRef=useRef(0);
  const estimate=useRef(15);
  const measurement=useRef<{at:number;kind:string;preparationMs:number;warm:boolean;sent:boolean}>({at:0,kind:'start',preparationMs:0,warm:false,sent:true});
  const samples=useRef<number[]>([]);
  const continuous=useRef(0);const previousEpisode=useRef(initialEpisode);
  useEffect(()=>{if(episode!==previousEpisode.current+1)continuous.current=0;previousEpisode.current=episode},[episode]);
  const warmer=useRef<ReturnType<typeof warmStream>|null>(null);
  const [preloadEnabled,setPreloadEnabled]=useState(library.preload!==false);
  const preloadRef=useRef(preloadEnabled);preloadRef.current=preloadEnabled;
  const prefetchRetry=useRef({count:0,at:0});
  const switchPosition=useRef<{episode:number;seconds:number}|null>(null);
  const prefetch=useRef<{key:string;controller:AbortController;promise:Promise<Playback>;result?:Playback;full?:boolean;promoting?:boolean}|null>(null);
  const mediaRef=useRef(media);mediaRef.current=media;
  const cancelPrefetch=()=>{warmer.current?.stop();warmer.current=null;prefetch.current?.controller.abort();const url=prefetch.current?.result?.mediaUrl;if(url)void fetch(`/api/media-lease?lease=${leaseID.current}&media=${encodeURIComponent(url)}&release=1`,{method:'POST',keepalive:true}).catch(()=>{});prefetch.current=null;setPreloadStatus('')};
  const [mediaEpisode, setMediaEpisode] = useState(0);
  const [error, setError] = useState('');
  const [preparing, setPreparing] = useState(false);
  const [progress, setProgress] = useState<PreparationProgress>({ stage: 'queued' });
  const [elapsed, setElapsed] = useState(0);
  const [retry, setRetry] = useState(0);
  const [detailRetry, setDetailRetry] = useState(0);
  const [status, setStatus] = useState('正在读取剧集信息…');
  const [page, setPage] = useState(Math.floor((initialEpisode - 1) / 40));
  const container = useRef<HTMLDivElement>(null);
  const artRef = useRef<Artplayer | null>(null);
  const libraryRef = useRef(library); libraryRef.current = library;
  const updateRef = useRef(updateLibrary); updateRef.current = updateLibrary;
  const detailRef = useRef(detail); detailRef.current = detail;
  const requestID = useRef(0);
  const failed = useRef(false);
  const closeRef = useRef(onClose); closeRef.current = onClose;
  const saveRef = useRef<() => void>(() => {});
  function closePlayer() { saveRef.current(); closeRef.current(); }
  const restoreFocus = useRef<HTMLElement | null>(null);
  const backButton = useRef<HTMLButtonElement>(null);

  useEffect(() => {
    const old = document.body.style.overflow;
    restoreFocus.current = document.activeElement as HTMLElement;
    document.body.style.overflow = 'hidden'; backButton.current?.focus();
    const key = (e: KeyboardEvent) => {
      if (e.key === 'Escape' && !document.fullscreenElement && !artRef.current?.fullscreenWeb) { saveRef.current(); closeRef.current(); }
      if (e.key === 'Tab') {
        const nodes = Array.from(document.querySelectorAll<HTMLElement>('.watch-view button:not(:disabled), .watch-view input:not(:disabled), .watch-view select, .watch-view [tabindex="0"]')).filter(el => el.offsetParent !== null);
        const first = nodes[0], last = nodes[nodes.length - 1];
        if (e.shiftKey && document.activeElement === first) { e.preventDefault(); last?.focus(); }
        else if (!e.shiftKey && document.activeElement === last) { e.preventDefault(); first?.focus(); }
      }
    };
    document.addEventListener('keydown', key);
    return () => { document.body.style.overflow = old; document.removeEventListener('keydown', key); restoreFocus.current?.focus(); };
  }, []);
  useEffect(() => {
    const controller = new AbortController(); setError('');
    getJSON<Detail>(`/api/series?id=${initial.id}`, controller.signal).then(data => { setDetail(data); setStatus('准备开始播放'); }).catch(e => { if (!controller.signal.aborted) { setError(e.message); setStatus('剧集信息暂不可用'); } });
    return () => controller.abort();
  }, [initial.id, detailRetry]);
  useEffect(() => {
    if (!detail) return;
    const controller = new AbortController(); const current = ++requestID.current;
    if(mediaEpisode!==episode){artRef.current?.video.pause();setMedia('')}; setError(''); failed.current = false;
    const selected = detail.episodes.find(e => e.number === episode);
    if (!selected || selected.state !== 'listed') { setError('当前接口没有开放这一集，请选择其他可播放集数。'); setPreparing(false); return; }
    setPreparing(true); setStatus(`正在准备第 ${episode} 集…`); setElapsed(0); setProgress({ stage: 'queued' });
    const startedAt = Date.now();const previousMeasurement=measurement.current;measurement.current={at:startedAt,kind:mediaEpisode===episode&&media?'quality':mediaEpisode===episode-1?'next':mediaEpisode?'jump':'start',preparationMs:0,warm:false,sent:false};if(previousMeasurement.at===0)measurement.current.kind='start';
    const timer = window.setInterval(() => setElapsed(Math.floor((Date.now() - startedAt) / 1000)), 1000);
    const target=`${detail.id}/${episode}/${quality}`;
    if(prefetch.current&&prefetch.current.key!==target)cancelPrefetch();
    const ready=prefetch.current?.key===target && prefetch.current.full ? prefetch.current.result : undefined;
    const request=preparePlayback(`/api/inspect?mode=guest&input=${detail.id}&episode=${episode}&quality=${encodeURIComponent(quality)}${fallback.current?'&delivery=mp4':''}`, controller.signal, p => {
      if (!controller.signal.aborted && current === requestID.current) setProgress(p);
    })
    ;request.then(result => {
        if (controller.signal.aborted || current !== requestID.current) return;
        if (!result.mediaUrl || result.state !== 'media_ready') throw new Error(result.guest?.message || '暂时无法准备这一集，请稍后重试。');
        if(artRef.current&&mediaEpisode===episode){switchPosition.current={episode,seconds:artRef.current.video.currentTime};switchPaused.current=retryIntent.current?false:artRef.current.video.paused}
        retryIntent.current=false;
        measurement.current.preparationMs=Date.now()-startedAt;measurement.current.warm=!!ready||!!result.cacheHit;
        durationRef.current=result.durationSeconds||0;
        setMediaEpisode(episode); setMedia(result.mediaUrl);setLoadVersion(v=>v+1); setStatus('视频已就绪');
        setQualities(result.qualities||[]);setActualQuality(result.quality||quality);
        setQualityNotice(result.qualityFallback ? `本集没有 ${quality}，已使用 ${result.quality}` : '');
        if(result.preparationMs&&result.preparationMs>500){samples.current=[...samples.current,(result.preparationMs/1000)].slice(-12);estimate.current=preparationEstimate(samples.current)}
        if(prefetch.current?.key===target){warmer.current?.stop();warmer.current=null;prefetch.current=null;setPreloadStatus('')}
        prefetchRetry.current={count:0,at:0};
      }).catch(e => { if (!controller.signal.aborted && current === requestID.current) { if(media&&mediaEpisode===episode&&!retryIntent.current)setQualityNotice(`清晰度切换失败：${e.message}`);else setError(e.message); setStatus('播放准备失败'); } })
      .finally(() => { window.clearInterval(timer); if (!controller.signal.aborted && current === requestID.current) setPreparing(false); });
    return () => { controller.abort(); window.clearInterval(timer); };
  }, [detail, episode, retry, quality]);

  useEffect(()=>{
    const renew=()=>{const v=artRef.current?.video;const stalled=v&&!v.paused&&(v.readyState<3||bufferAhead(v)<Math.min(12*v.playbackRate,Math.max(0,(durationRef.current||v.duration)-v.currentTime)));for(const url of [mediaRef.current,prefetch.current?.result?.mediaUrl])if(url)void fetch(`/api/media-lease?lease=${leaseID.current}&media=${encodeURIComponent(url)}&purpose=${url===mediaRef.current?'watch':'warm'}&buffering=${stalled&&url===mediaRef.current?1:0}`,{method:'POST'}).catch(()=>{})};
    const timer=window.setInterval(renew,5000);renew();
    const hide=()=>{if(document.hidden)cancelPrefetch()};document.addEventListener('visibilitychange',hide);
    return()=>{clearInterval(timer);document.removeEventListener('visibilitychange',hide);if(media)void fetch(`/api/media-lease?lease=${leaseID.current}&media=${encodeURIComponent(media)}&release=1`,{method:'POST',keepalive:true}).catch(()=>{})};
  },[media]);
  useEffect(()=>()=>{void updatePrewarm(leaseID.current,quality,[],true).catch(()=>{});warmer.current?.stop();clearWarmSegments();prefetch.current?.controller.abort();for(const url of [mediaRef.current,prefetch.current?.result?.mediaUrl])if(url)void fetch(`/api/media-lease?lease=${leaseID.current}&media=${encodeURIComponent(url)}&release=1`,{method:'POST',keepalive:true}).catch(()=>{})},[]);

  useEffect(() => {
    if (!media || mediaEpisode !== episode || !container.current) return;
    const existing=artRef.current;
    const art = existing || new Artplayer({
      container: container.current, url: media, type:media.endsWith('.m3u8')?'m3u8':'mp4', customType:{m3u8:()=>{}},
      theme: '#e50914', lang: 'zh-cn', volume: 0.8, autoplay: false,
      autoSize: false, autoMini: false, mutex: true, setting: true, playbackRate: true,
      hotkey: true, pip: true, fullscreen: true, fullscreenWeb: true,
      moreVideoAttr: { playsInline: true },
    });
    artRef.current = art;
    const video = art.video;
    let lastSave = 0;
    let pauseTimer=0;
    const playingStarted=Date.now();
    const save = (completed = false) => {
      const duration=durationRef.current||video.duration;
      if (!Number.isFinite(duration) || duration < 1 || !Number.isFinite(video.currentTime) || video.currentTime < 0) return;
      const drama = detailRef.current || initial;
      // Only stable display metadata is persisted, never temporary media URLs or API credentials.
      updateRef.current(old => addProgress(old, { drama: { id: drama.id, title: drama.title, cover: drama.cover, description: drama.description, episodeCount: drama.episodeCount,contentType:drama.contentType,tags:drama.tags,seasonIndex:drama.seasonIndex }, episode, seconds: video.currentTime, duration, updatedAt: Date.now(), completed }));
    };
    let startPending=false;let stalledAt=0;let hasPlayed=false;
    const bufferedStart=()=>{if(!startPending)return;const duration=durationRef.current||video.duration;const need=media.endsWith('.m3u8')?startupTarget(duration,Math.max(0,duration-video.currentTime)):0;if(bufferAhead(video)+.1<need&&!video.ended)return;startPending=false;void art.play().catch(()=>setStatus('视频已就绪，点击播放开始观看'))};
    const metadata = () => {
      const totalDuration=durationRef.current||video.duration;
      const previous = libraryRef.current.history.find(r => r.drama.id === initial.id);
      const switching=switchPosition.current?.episode===episode;
      video.currentTime = switching ? Math.min(switchPosition.current!.seconds,Math.max(0,totalDuration-.1)) : resumePosition(previous, episode,totalDuration);
      switchPosition.current=null;
      video.playbackRate = libraryRef.current.speed;
      setStatus('点击播放，开始这一集');
      if(!switching||!switchPaused.current){startPending=true;setStatus('正在积累播放缓冲…');bufferedStart()}
    };
    saveRef.current = () => save(video.ended);
    const playing = () => {hasPlayed=true;if(stalledAt){reportPlayback('stall-end','',0,Date.now()-stalledAt);stalledAt=0};clearTimeout(pauseTimer);setStatus(`正在播放 · 第 ${episode} 集`)};
    const pause = () => { if(stalledAt){reportPlayback('stall-end','',0,Date.now()-stalledAt);stalledAt=0};clearTimeout(pauseTimer);pauseTimer=window.setTimeout(cancelPrefetch,30000);save(); if (!video.ended && !failed.current) setStatus('已暂停'); };
    const waiting=()=>{if(hasPlayed&&!video.paused&&!stalledAt){stalledAt=Date.now();reportPlayback('stall-start')}};
    video.addEventListener('waiting',waiting);video.addEventListener('progress',bufferedStart);video.addEventListener('canplay',bufferedStart);
    const timeupdate = () => {
      const sample=measurement.current;if(!sample.sent&&video.currentTime>0&&!video.paused){sample.sent=true;void fetch('/api/playback-metrics',{method:'POST',headers:{'Content-Type':'application/json'},body:JSON.stringify({kind:sample.kind,firstFrameMs:Date.now()-sample.at,preparationMs:sample.preparationMs,warm:sample.warm})}).catch(()=>{})}
      if (Date.now() - lastSave > 5000 && !video.ended) { lastSave = Date.now(); save(); }
      const next=nextEpisode(detailRef.current?.episodes||[],episode);
      if(continuous.current>=2&&prefetch.current?.full&&video.currentTime>=10){const distant=nextEpisode(detailRef.current?.episodes||[],episode+1);if(distant){continuous.current=0;void updatePrewarm(leaseID.current,quality,[{id:initial.id,episode:distant.number,priority:6,seconds:12}]).catch(()=>{})}}
      const connection=(navigator as Navigator & {connection?:{saveData?:boolean;effectiveType?:string}}).connection;
      const buffered=Array.from({length:video.buffered.length},(_,i)=>video.buffered.start(i)<=video.currentTime && video.buffered.end(i)>=video.currentTime ? video.buffered.end(i)-video.currentTime : 0).reduce((a,b)=>Math.max(a,b),0);
      if(next&&preloadRef.current&&prefetch.current?.result&&!prefetch.current.full&&!prefetch.current.promoting&&video.currentTime>=10&&!video.paused&&buffered>=Math.min(5*video.playbackRate,(durationRef.current||video.duration)-video.currentTime)){
        const job=prefetch.current;job.promoting=true;job.promise=preparePlayback(`/api/inspect?mode=guest&input=${initial.id}&episode=${next.number}&quality=${encodeURIComponent(quality)}&prefetch=1`,job.controller.signal,()=>{}).then(result=>{if(result.state!=='media_ready'||!result.mediaUrl)throw new Error('下一集补齐失败');job.result=result;job.full=true;job.promoting=false;return result}).catch(e=>{if(prefetch.current===job){const aborted=job.controller.signal.aborted;cancelPrefetch();if(!aborted){if(!/后台.*(暂缓|忙碌)/.test(String(e)))prefetchRetry.current.count++;prefetchRetry.current.at=Date.now()+15000}}throw e});void job.promise.catch(()=>{});
      }
      if(!next||!preloadRef.current||prefetch.current||Date.now()<prefetchRetry.current.at||prefetchRetry.current.count>=2||!shouldPreload({elapsed:(Date.now()-playingStarted)/1000,paused:video.paused,hidden:document.hidden,saveData:!!connection?.saveData,slow:connection?.effectiveType==='2g',buffered,remaining:(durationRef.current||video.duration)-video.currentTime,speed:video.playbackRate,estimate:estimate.current}))return;
      const controller=new AbortController(),key=`${initial.id}/${next.number}/${quality}`;
      setPreloadStatus('正在准备下一集');
      const job={key,controller,promise:Promise.resolve({state:''} as Playback),result:undefined as Playback|undefined,full:false,promoting:false};prefetch.current=job;
      job.promise=preparePlayback(`/api/inspect?mode=guest&input=${initial.id}&episode=${next.number}&quality=${encodeURIComponent(quality)}&prefetch=1&scope=prefix&seconds=12`,controller.signal,()=>{}).then(result=>{
        if(result.state!=='media_ready'||!result.mediaUrl)throw new Error('下一集未就绪');job.result=result;if(prefetch.current===job){warmer.current?.stop();warmer.current=warmStream(result.mediaUrl);setPreloadStatus('下一集已就绪')}return result;
      }).catch(e=>{if(prefetch.current===job){setPreloadStatus(controller.signal.aborted?'':'下一集将按需准备');prefetch.current=null;if(!controller.signal.aborted){if(!/后台.*(暂缓|忙碌)/.test(String(e)))prefetchRetry.current.count++;prefetchRetry.current.at=Date.now()+15000;}}throw e});
      void job.promise.catch(()=>{});
    };
    const ratechange = () => updateRef.current(old => ({ ...old, speed: video.playbackRate }));
    const ended = () => {
      continuous.current++;save(true); setStatus('本集已看完');
      const next = nextEpisode(detailRef.current?.episodes || [], episode);
      if (libraryRef.current.autoplay && next) { setEpisode(next.number); setPage(Math.floor((next.number - 1) / 40)); }
    };
    const mediaError = () => { if(art.fullscreenWeb)art.fullscreenWeb=false;if(art.fullscreen)art.fullscreen=false;video.pause();failed.current = true; setError('视频加载失败，可能是本地缓存已过期。请重新准备这一集。'); setStatus('视频加载失败'); };
    const unload = () => save(video.ended);
    video.addEventListener('loadedmetadata', metadata); video.addEventListener('playing', playing); video.addEventListener('pause', pause); video.addEventListener('timeupdate', timeupdate); video.addEventListener('ratechange', ratechange); video.addEventListener('ended', ended); video.addEventListener('error', mediaError); window.addEventListener('pagehide', unload);
    const stopStream=attachStream(video,media,message=>{if(media.endsWith('.m3u8')&&!fallback.current){fallback.current=true;reportPlayback('mp4-fallback');switchPosition.current={episode,seconds:video.currentTime};retryIntent.current=true;cancelPrefetch();video.pause();setStatus('正在准备备用播放方式…');setRetry(v=>v+1);return}mediaError();setError(message);setStatus('播放恢复失败')});
    return () => {
      startPending=false;video.removeEventListener('waiting',waiting);video.removeEventListener('progress',bufferedStart);video.removeEventListener('canplay',bufferedStart);if(stalledAt)reportPlayback('stall-end','',0,Date.now()-stalledAt);
      clearTimeout(pauseTimer);
      if (video.isConnected) save(video.ended);
      saveRef.current = () => {};
      video.removeEventListener('loadedmetadata', metadata); video.removeEventListener('playing', playing); video.removeEventListener('pause', pause); video.removeEventListener('timeupdate', timeupdate); video.removeEventListener('ratechange', ratechange); video.removeEventListener('ended', ended); video.removeEventListener('error', mediaError); window.removeEventListener('pagehide', unload);stopStream();

    };
  }, [media, mediaEpisode, episode, loadVersion, initial.id, initial.title]);

  useEffect(()=>()=>{artRef.current?.destroy(false);artRef.current=null},[]);
  qualityAction.current=(q)=>{if(q===quality&&q===actualQuality)return;saveRef.current();cancelPrefetch();setQuality(q);updateLibrary(old=>({...old,quality:q}))};
  useEffect(()=>{const art=artRef.current;if(!art||!qualities.length)return;
    const options={name:'definition',position:'right' as const,html:preparing?'准备中…':(actualQuality||quality).toUpperCase(),selector:[{html:'最高画质',value:'best',default:quality==='best'},...qualities.map(q=>({html:q.toUpperCase(),value:q,default:q===quality}))],onSelect:(item:{value?:string|number})=>{if(item.value)qualityAction.current(String(item.value))}};
    if(art.controls.definition)art.controls.update(options);else art.controls.add(options);
  },[media,qualities,actualQuality,quality,preparing]);
  const next = nextEpisode(detail?.episodes || [], episode);
  const saved = library.favorites.some(d => d.id === initial.id);
  const title = detail?.title || initial.title;
  return <section className="watch-view" role="dialog" aria-modal="true" aria-label={`正在观看《${title}》`}>
    <header className="watch-header"><button className="back-button" ref={backButton} onClick={closePlayer}><Icon name="back" />返回片库</button><span className="watch-brand">红果<span>放映中</span></span><span className="watch-source">私人放映室</span></header>
    <div className="watch-layout"><div className="watch-main"><div className="screen-frame"><div ref={container} className={`art-container ${!media || mediaEpisode !== episode || error ? 'no-media' : ''}`} />
      {(!media || mediaEpisode !== episode || error) && <div className="screen-state" role={error ? 'alert' : 'status'}>{error ? <><span className="empty-icon"><Icon name="info" size={28} /></span><h2>这一集暂时没能开始</h2><p>{error}</p><button className="button light" onClick={() => {retryIntent.current=true;detail ? setRetry(n => n + 1) : setDetailRetry(n => n + 1)}}><Icon name="retry" size={18} />重新尝试</button></> : preparing ? <PreparationState progress={progress} elapsed={elapsed} episode={episode} /> : <><span className="spinner" /><h2>{status}</h2><p>正在读取剧集资料…</p></>}</div>}
    </div><div className="watch-caption"><span className="playing-status" role="status" aria-live="polite">{status}{preloadStatus&&<small> · {preloadStatus}</small>}</span><button className="link-button" disabled={!next || preparing} onClick={() => { if (next) { setEpisode(next.number); setPage(Math.floor((next.number - 1) / 40)); } }}>下一集 <Icon name="next" size={18} /></button></div><div className="watch-title"><div><p className="eyebrow">红果 · 竖屏短剧</p><h1>{title}</h1><p className="muted">第 {episode} 集{detail ? ` / 共 ${detail.episodeCount} 集` : ''}</p></div><button className="button outline" aria-pressed={saved} onClick={() => updateLibrary(old => toggleFavorite(old, detail || initial))}><Icon name={saved ? 'check' : 'plus'} size={18} />{saved ? '已在片单' : '加入片单'}</button></div><p className="watch-description">{detail?.description || initial.description}</p></div>
    <aside className="watch-sidebar">{qualityNotice&&<p className="quality-notice" role="status">{qualityNotice}</p>}<div className="episode-heading"><h2>剧集列表</h2><span>{detail ? `${detail.episodes.length} 集` : '加载中'}</span></div><label className="autoplay-toggle"><span>提前准备下一集</span><input type="checkbox" checked={preloadEnabled} onChange={e=>{setPreloadEnabled(e.target.checked);if(!e.target.checked)cancelPrefetch();updateLibrary(old=>({...old,preload:e.target.checked}))}} /></label><label className="autoplay-toggle"><span>自动播放下一集</span><input type="checkbox" checked={library.autoplay} onChange={e=>updateLibrary(old=>({...old,autoplay:e.target.checked}))} /></label>{detail && detail.episodes.length > 40 && <select className="episode-range" aria-label="选择分集范围" value={page} onChange={e => setPage(Number(e.target.value))}>{Array.from({ length: Math.ceil(detail.episodes.length / 40) }, (_, i) => <option key={i} value={i}>{i * 40 + 1}–{Math.min((i + 1) * 40, detail.episodes.length)} 集</option>)}</select>}<div className="episode-grid watch-episodes">{detail?.episodes.slice(page * 40, (page + 1) * 40).map(e => <button key={e.id} disabled={e.state !== 'listed'} className={episode === e.number ? 'active' : ''} aria-current={episode === e.number ? 'true' : undefined} aria-label={`播放第 ${e.number} 集`} onClick={() => {saveRef.current();setEpisode(e.number)}}>{e.number}{episode === e.number && <span className="episode-playing">▥</span>}</button>)}</div><p className="sidebar-note">进度会自动保存在当前浏览器。<br />下次回来，故事接着讲。</p></aside></div>
  </section>;
}

const preparationLabels: Record<PreparationStage, string> = { queued: '等待视频准备', metadata: '正在读取剧集资料', resolving: '正在获取视频地址', downloading: '正在下载这一集', processing: '正在为浏览器处理视频', ready: '视频已准备好' };
const visibleSteps: { stage: PreparationStage; label: string }[] = [{ stage: 'resolving', label: '获取视频' }, { stage: 'downloading', label: '下载' }, { stage: 'processing', label: '本机处理' }];
function PreparationState({ progress, elapsed, episode }: { progress: PreparationProgress; elapsed: number; episode: number }) {
  const index = visibleSteps.findIndex(step => step.stage === progress.stage);
  const total = progress.totalBytes || 0, downloaded = progress.downloadedBytes || 0;
  const percentage = total > 0 ? Math.min(100, Math.floor(downloaded / total * 100)) : null;
  return <><span className="spinner" /><p className="preparation-episode">第 {episode} 集</p><h2>{preparationLabels[progress.stage] || '正在准备视频'}</h2>
    <ol className="preparation-steps" aria-label="视频准备阶段">{visibleSteps.map((step, i) => <li key={step.stage} className={index === i ? 'current' : index > i || progress.stage === 'ready' ? 'complete' : ''}>{index > i || progress.stage === 'ready' ? <Icon name="check" size={14} /> : <span className="step-dot" />}{step.label}</li>)}</ol>
    {progress.stage === 'downloading' && <div className="download-feedback">{percentage !== null && <progress max={100} value={percentage} aria-label="视频下载进度" />}<span>{percentage !== null ? `${percentage}% · ` : ''}{downloaded > 0 ? `${(downloaded / 1048576).toFixed(1)} MB` : '正在连接视频服务'}{total > 0 ? ` / ${(total / 1048576).toFixed(1)} MB` : ''}</span></div>}
    <p className="preparation-time" aria-live="off">已等待 {elapsed} 秒</p><p className="preparation-hint">首次播放需要准备单集视频。完成后会自动开始，<br />你也可以选择其他集数或返回片库。</p>
  </>;
}
