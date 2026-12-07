export function bufferAhead(video:HTMLVideoElement):number {for(let i=0;i<video.buffered.length;i++)if(video.buffered.start(i)<=video.currentTime+.1&&video.buffered.end(i)>video.currentTime)return video.buffered.end(i)-video.currentTime;return 0}
export function startupTarget(duration:number,remaining:number):number{const total=Number.isFinite(duration)&&duration>0?duration:48;const left=Number.isFinite(remaining)?remaining:12;return Math.max(0,Math.min(12,Math.max(2,total/4),left))}
export function reportPlayback(event:string,detail='',status=0,elapsedMs=0){void fetch('/api/playback-events',{method:'POST',keepalive:true,headers:{'Content-Type':'application/json'},body:JSON.stringify({event,detail:detail.slice(0,96),status,elapsedMs:Math.max(0,Math.round(elapsedMs))})}).catch(()=>{})}
// The resume threshold must be reachable with a 45-second main buffer even
// at 2x speed; otherwise a seek could suspend standby loading until the tail.
export function preloadResumeTarget(speed:number):number{return Math.min(28,40/Math.max(.25,speed))}
