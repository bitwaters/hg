import Hls from 'hls.js/light';
import {reportPlayback,bufferAhead} from './playback-policy';

export type StreamControl=(()=>void)&{setLoading:(enabled:boolean)=>void;promote:()=>void};
// Each slot owns its MediaSource. No duplicate raw-byte cache can evict the
// standby episode or count the same segments against two memory budgets.
export function attachStream(video:HTMLVideoElement,url:string,onError:(message:string)=>void,warm=false):StreamControl {
 let hls:Hls|undefined,dead=false,loading=true;
 let recoveryTimer:ReturnType<typeof setTimeout>|undefined;
 const dispose=(()=>{dead=true;clearTimeout(recoveryTimer);hls?.destroy()}) as StreamControl;
 dispose.setLoading=(enabled)=>{if(dead||loading===enabled)return;loading=enabled;if(enabled)hls?.startLoad(-1);else hls?.stopLoad()};
 dispose.promote=()=>{warm=false;if(hls){hls.config.maxBufferLength=45;hls.config.maxMaxBufferLength=60;hls.config.maxBufferSize=64*1024*1024;}loading=true;hls?.startLoad(-1)};
 if(!url.endsWith('.m3u8')){video.src=url;return dispose}
 if(!Hls.isSupported()&&video.canPlayType('application/vnd.apple.mpegurl')){video.src=url;return dispose}
 if(!Hls.isSupported()){onError('当前浏览器不支持分段视频，请使用支持MSE或原生HLS的浏览器');return dispose}
 hls=new Hls({autoStartLoad:true,manifestLoadingMaxRetry:2,levelLoadingMaxRetry:2,fragLoadingMaxRetry:2,startPosition:0,lowLatencyMode:false,liveDurationInfinity:false,liveSyncDurationCount:100000,maxBufferLength:warm?30:45,maxMaxBufferLength:warm?32:60,backBufferLength:10,maxBufferSize:(warm?24:64)*1024*1024});
 let networkRetries=0,mediaRetries=0;
 hls.on(Hls.Events.ERROR,(_,data)=>{if(!data.fatal||dead)return;const status=data.response?.code||0;reportPlayback('hls-error',String(data.details),status);
  if(data.type===Hls.ErrorTypes.NETWORK_ERROR&&status!==401&&status!==403&&status!==404&&networkRetries<2){const attempt=++networkRetries;recoveryTimer=setTimeout(()=>{if(!dead&&loading){reportPlayback('network-retry',String(data.details),status);if(String(data.details).startsWith('manifest'))hls!.loadSource(url);else hls!.startLoad(video.currentTime)}},attempt*1000);return}
  if(data.type===Hls.ErrorTypes.MEDIA_ERROR&&mediaRetries++<1){reportPlayback('media-recovery',String(data.details),status);hls!.recoverMediaError();return}
  onError(`视频加载失败（${data.details}${status?`，HTTP ${status}`:''}）`);hls!.stopLoad();
 });
 hls.loadSource(url);hls.attachMedia(video);return dispose;
}
export function standbyTarget(video:HTMLVideoElement,speed:number,duration=video.duration){
 return Math.min(Math.max(15,Math.min(30,15*speed)),Number.isFinite(duration)&&duration>0?duration:30);
}
export function switchReady(video:HTMLVideoElement,speed:number,duration?:number){return video.readyState>=2&&video.videoWidth>0&&bufferAhead(video)+.15>=standbyTarget(video,speed,duration)}
