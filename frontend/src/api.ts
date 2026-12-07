import {playbackCodec} from './codec-capability.ts';
let profileReady: Promise<void> | undefined;
export function ensureProfile(): Promise<void> {
  if(!profileReady){
    const establish=async()=>{const r=await fetch('/api/profile');if(!r.ok)throw new Error('无法建立本机浏览器档案，请重试')};
    profileReady=Promise.resolve(typeof navigator!=='undefined'&&navigator.locks ? navigator.locks.request('hongguo-profile',establish) : establish()).then(()=>{}).catch(e=>{profileReady=undefined;throw e});
  }
  return profileReady!;
}
export async function getJSON<T>(url: string, signal?: AbortSignal): Promise<T> {
  await ensureProfile();
  const response = await fetch(url, { signal });
  let data;
  try { data = await response.json(); } catch { throw new Error('服务暂时没有返回有效数据，请稍后重试。'); }
  if (!response.ok) throw new Error(data.error || `请求失败（${response.status}）`);
  return data as T;
}
import type { Playback, PreparationProgress } from './types.ts';


export async function readPreparation(response: Response, signal: AbortSignal, onProgress: (p: PreparationProgress) => void): Promise<Playback> {
  if (signal.aborted) throw new DOMException('请求已取消', 'AbortError');
  if (!response.ok || !response.headers.get('content-type')?.includes('application/x-ndjson')) {
    const data = await response.json();
    if (signal.aborted) throw new DOMException('请求已取消', 'AbortError');
    if (!response.ok) throw new Error(data.error || `请求失败（${response.status}）`);
    return data as Playback;
  }
  if (!response.body) throw new Error('视频准备连接没有返回内容，请重试。');
  const reader = response.body.getReader(), decoder = new TextDecoder();
  const abort = () => { void reader.cancel().catch(() => {}); };
  signal.addEventListener('abort', abort, { once: true });
  let buffer = '', result: Playback | undefined;
  const accept = (line: string) => {
    if (!line.trim()) return;
    let event;
    try { event = JSON.parse(line); } catch { throw new Error('视频准备反馈格式异常，请重试。'); }
    if (event.type === 'progress' && event.progress) onProgress(event.progress as PreparationProgress);
    if (event.type === 'error') throw new Error(event.error || '视频准备失败，请重试。');
    if (event.type === 'result' && event.result) result = event.result as Playback;
  };
  try {
    for (;;) {
      if (signal.aborted) throw new DOMException('请求已取消', 'AbortError');
      const { done, value } = await reader.read();
      buffer += decoder.decode(value, { stream: !done });
      if (buffer.length > 1024 * 1024) throw new Error('视频准备反馈过大，请重试。');
      let newline;
      while ((newline = buffer.indexOf('\n')) !== -1) { accept(buffer.slice(0, newline)); buffer = buffer.slice(newline + 1); }
      if (done) break;
    }
    accept(buffer);
    if (signal.aborted) throw new DOMException('请求已取消', 'AbortError');
    if (!result) throw new Error('视频准备连接已中断，请重新尝试。');
    return result;
  } finally { signal.removeEventListener('abort', abort); await reader.cancel().catch(() => {}); reader.releaseLock(); }
}
export async function preparePlayback(url: string, signal: AbortSignal, onProgress: (p: PreparationProgress) => void): Promise<Playback> {
  await ensureProfile();
  const codec=await playbackCodec();
  const response = await fetch(`${url}&codec=${url.includes('delivery=mp4')?'h264':codec}`, { signal, headers: { Accept: 'application/x-ndjson' } });
  return readPreparation(response, signal, onProgress);
}
