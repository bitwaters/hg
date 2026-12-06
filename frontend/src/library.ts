import type { Drama, Episode, Library, WatchRecord } from './types.ts';

export const storageKey = 'hongguo.library.v1';
export const emptyLibrary = (): Library => ({ favorites: [], history: [], speed: 1, autoplay: true, preload:true, quality: 'best' });
type Store = { getItem(key: string): string | null; setItem(key: string, value: string): void };
const validID = (id: unknown): id is string => typeof id === 'string' && /^\d{10,24}$/.test(id);
const finite = (v: unknown): v is number => typeof v === 'number' && Number.isFinite(v) && v >= 0;
function drama(value: unknown): value is Drama {
  if (!value || typeof value !== 'object') return false;
  const d = value as Drama;
  return validID(d.id) && typeof d.title === 'string' && typeof d.description === 'string' && typeof d.cover === 'string' && finite(d.episodeCount);
}
export function readLibrary(storage: Store): { data: Library; failed: boolean } {
  try {
    const raw = storage.getItem(storageKey);
    if (!raw) return { data: emptyLibrary(), failed: false };
    const value = JSON.parse(raw);
    if (!value || typeof value !== 'object') return { data: emptyLibrary(), failed: true };
    const favorites = (Array.isArray(value.favorites) ? value.favorites : []).filter(drama).slice(0, 200);
    const history = (Array.isArray(value.history) ? value.history : []).filter((r: WatchRecord) => r && drama(r.drama) && Number.isInteger(r.episode) && r.episode > 0 && finite(r.seconds) && finite(r.duration) && finite(r.updatedAt) && typeof r.completed === 'boolean').sort((a: WatchRecord, b: WatchRecord) => b.updatedAt - a.updatedAt).slice(0, 40);
    return { data: { favorites, history, speed: [0.5, 0.75, 1, 1.25, 1.5, 1.75, 2].includes(value.speed) ? value.speed : 1, autoplay: typeof value.autoplay === 'boolean' ? value.autoplay : true,preload:typeof value.preload==='boolean'?value.preload:true, quality: typeof value.quality === 'string' && /^[a-zA-Z0-9_-]{1,24}$/.test(value.quality) ? value.quality : 'best' }, failed: false };
  } catch { return { data: emptyLibrary(), failed: true }; }
}
export function writeLibrary(storage: Store, data: Library): boolean {
  try { storage.setItem(storageKey, JSON.stringify(data)); return true; } catch { return false; }
}
export function addProgress(library: Library, record: WatchRecord): Library {
  return { ...library, history: [record, ...library.history.filter(r => r.drama.id !== record.drama.id)].slice(0, 40) };
}
export function toggleFavorite(library: Library, item: Drama): Library {
  const metadata: Drama = { id: item.id, title: item.title, description: item.description, cover: item.cover, episodeCount: item.episodeCount,...(item.contentType ? {contentType:item.contentType}:{}),...(item.tags?{tags:item.tags}:{}),...(item.seasonIndex?{seasonIndex:item.seasonIndex}:{}) };
  return { ...library, favorites: library.favorites.some(d => d.id === item.id) ? library.favorites.filter(d => d.id !== item.id) : [metadata, ...library.favorites].slice(0, 200) };
}
export function nextEpisode(episodes: Episode[], current: number): Episode | undefined {
  return episodes.find(e => e.number === current + 1 && e.state === 'listed');
}
export function resumePosition(record: WatchRecord | undefined, episode: number, duration: number): number {
  if (!record || record.episode !== episode || record.completed || !finite(duration) || duration < 5) return 0;
  return record.seconds < duration - 5 ? Math.min(record.seconds, duration) : 0;
}
export function mergeDramas(first: Drama[], second: Drama[]): Drama[] {
  const seen = new Set<string>();
  return [...first, ...second].filter(d => { if (seen.has(d.id)) return false; seen.add(d.id); return true; });
}
