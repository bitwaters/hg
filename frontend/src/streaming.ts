import Hls from 'hls.js/light';
import {reportPlayback} from './playback-policy';

// Immutable same-origin segment bytes are shared between the bounded warmer and the main loader.
const segments=new Map<string,ArrayBuffer>();
let segmentBytes=0;
const segmentBudget=8*1024*1024;
export function clearWarmSegments(){segments.clear();segmentBytes=0}
function remember(url:string,data:unknown){
 if(!/\/api\/media\/[a-f0-9]+\/(init\.mp4|seg\d+\.m4s)$/.test(new URL(url,location.href).pathname)||!(data instanceof ArrayBuffer)||data.byteLength>segmentBudget)return;
 const old=segments.get(url);if(old)segmentBytes-=old.byteLength;segments.delete(url);segments.set(url,data);segmentBytes+=data.byteLength;
 while(segmentBytes>segmentBudget){const first=segments.keys().next().value;if(!first)break;segmentBytes-=segments.get(first)!.byteLength;segments.delete(first)}
}
const BaseLoader=Hls.DefaultConfig.loader;
class SegmentLoader extends BaseLoader {
 override load(context:Parameters<InstanceType<typeof BaseLoader>['load']>[0],config:Parameters<InstanceType<typeof BaseLoader>['load']>[1],callbacks:Parameters<InstanceType<typeof BaseLoader>['load']>[2]){
  const data=segments.get(context.url);
  if(data&&context.rangeStart===undefined&&context.rangeEnd===undefined){this.context=context;this.stats.loaded=data.byteLength;this.stats.total=data.byteLength;this.stats.loading.start=performance.now();this.stats.loading.end=performance.now();queueMicrotask(()=>{if(!this.stats.aborted)callbacks.onSuccess({url:context.url,data:data.slice(0)},this.stats,context,null)});return}
  super.load(context,config,{...callbacks,onSuccess:(response,stats,ctx,details)=>{remember(ctx.url,response.data);callbacks.onSuccess(response,stats,ctx,details)}})
 }
}
export function attachStream(video:HTMLVideoElement,url:string,onError:(message:string)=>void,warm=false):()=>void {
 if(!url.endsWith('.m3u8')){video.src=url;return()=>{}}
 if(!Hls.isSupported()&&video.canPlayType('application/vnd.apple.mpegurl')){video.src=url;return()=>{}}
 if(!Hls.isSupported()){onError('当前浏览器不支持分段视频，请使用支持MSE或原生HLS的浏览器');return()=>{}}
 const hls=new Hls({loader:SegmentLoader,autoStartLoad:true,manifestLoadingMaxRetry:2,levelLoadingMaxRetry:2,fragLoadingMaxRetry:2,startPosition:0,lowLatencyMode:false,liveDurationInfinity:false,liveSyncDurationCount:100000,maxBufferLength:warm?4:60,maxMaxBufferLength:warm?8:90,backBufferLength:10,maxBufferSize:warm?4*1024*1024:64*1024*1024});
 let networkRetries=0,mediaRetries=0,recoveryTimer:ReturnType<typeof setTimeout>|undefined;let destroyed=false;
 hls.on(Hls.Events.ERROR,(_,data)=>{if(!data.fatal||destroyed)return;const status=data.response?.code||0;reportPlayback('hls-error',String(data.details),status);
 if(!warm&&data.type===Hls.ErrorTypes.NETWORK_ERROR&&status!==401&&status!==403&&status!==404&&networkRetries<2){const attempt=++networkRetries;recoveryTimer=setTimeout(()=>{if(!destroyed){reportPlayback('network-retry',String(data.details),status);if(String(data.details).startsWith('manifest'))hls.loadSource(url);else hls.startLoad(video.currentTime)}},attempt*1000);return}
 if(!warm&&data.type===Hls.ErrorTypes.MEDIA_ERROR&&mediaRetries++<1){reportPlayback('media-recovery',String(data.details),status);hls.recoverMediaError();return}
 onError(`视频加载失败（${data.details}${status?`，HTTP ${status}`:''}）`);hls.stopLoad();
 });
 if(warm)hls.on(Hls.Events.BUFFER_APPENDED,()=>{if(video.buffered.length&&video.buffered.end(0)-video.buffered.start(0)>=2)hls.stopLoad()});
 hls.loadSource(url);hls.attachMedia(video);return()=>{destroyed=true;clearTimeout(recoveryTimer);hls.destroy()};
}
export function warmStream(url:string):{video:HTMLVideoElement;stop:()=>void}{
 const video=document.createElement('video');video.muted=true;video.playsInline=true;video.preload='auto';const destroy=attachStream(video,url,()=>{},true);
 return{video,stop:()=>{destroy();video.pause();video.removeAttribute('src');video.load()}};
}
