import {playbackCodec} from './codec-capability';
import {useEffect} from 'react';
import {ensureProfile} from './api';
import {recommendationCandidates} from './warm-candidates.ts';
import type {WarmCandidate} from './warm-candidates.ts';
import {sessionID} from './session-id';
export const warmSessionID=sessionID;
export async function updatePrewarm(session:string,quality:string,items:WarmCandidate[],paused=false,signal?:AbortSignal){
 await ensureProfile();if(signal?.aborted)return;
 const response=await fetch('/api/prewarm',{method:'POST',signal,keepalive:paused,headers:{'Content-Type':'application/json'},body:JSON.stringify({session,quality,codec:await playbackCodec(),items:items.slice(0,50),paused})});
 if(!response.ok)throw new Error('预热暂不可用');
}
export function useRecommendationPrewarm(ids:string[],quality:string,enabled:boolean){
 const signature=ids.join(',');
 useEffect(()=>{
  const session=warmSessionID(),controller=new AbortController();let last='',sent=0;const appeared=new Map<string,number>();let focus='',focusAt=0;const start=Date.now();
  const tick=()=>{
   const connection=(navigator as Navigator&{connection?:{saveData?:boolean;effectiveType?:string}}).connection;
   const paused=!enabled||document.hidden||!!connection?.saveData||connection?.effectiveType==='2g';
   const visible=new Set<string>(),near=new Set<string>();const now=Date.now();let currentFocus='';
   for(const el of document.querySelectorAll<HTMLElement>('[data-drama-id]')){
    const id=el.dataset.dramaId!;const r=el.getBoundingClientRect();const onscreen=r.bottom>0&&r.top<innerHeight&&r.right>0&&r.left<innerWidth;
    if(onscreen){if(!appeared.has(id))appeared.set(id,now);if(now-appeared.get(id)!>=1000)visible.add(id)}else appeared.delete(id);
    if(r.bottom>0&&r.top<innerHeight*3&&r.right>0&&r.left<innerWidth)near.add(id);
    if(el.matches(':hover')||el.contains(document.activeElement))currentFocus=id;
   }
   if(currentFocus!==focus){focus=currentFocus;focusAt=now}
   const items=paused?[]:recommendationCandidates(signature.split(',').filter(Boolean),visible,near,now-focusAt>=800?focus:'',now-start>8000?50:30);
   const state=JSON.stringify({items,paused});if(state===last&&now-sent<20000)return;last=state;sent=now;
   void updatePrewarm(session,quality,items,paused,controller.signal).catch(()=>{});
  };
  const timer=window.setInterval(tick,1000);tick();document.addEventListener('visibilitychange',tick);
  return()=>{clearInterval(timer);controller.abort();document.removeEventListener('visibilitychange',tick);void updatePrewarm(session,quality,[],true).catch(()=>{})};
 },[signature,quality,enabled]);
}
export function useDetailPrewarm(id:string,episode:number,quality:string){
 useEffect(()=>{const session=warmSessionID(),controller=new AbortController();const send=()=>{if(!document.hidden)void updatePrewarm(session,quality,[{id,episode,priority:2,seconds:12}],false,controller.signal).catch(()=>{})};const timer=setTimeout(send,800);const heartbeat=setInterval(send,20000);return()=>{clearTimeout(timer);clearInterval(heartbeat);controller.abort();void updatePrewarm(session,quality,[],true).catch(()=>{})}},[id,episode,quality]);
}
