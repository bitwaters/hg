import type { Drama, Episode, Library, WatchRecord } from './types.ts';

export const storageKey = 'hongguo.library.v1';
export const emptyLibrary = (): Library => ({
  favorites: [],
  history: [],
  speed: 1,
  autoplay: true,
  preload: true,
  quality: 'best',
});

type Store = { getItem(key: string): string | null; setItem(key: string, value: string): void };

const validID = (id: unknown): id is string => typeof id === 'string' && /^\d{10,24}$/.test(id);
const finite = (v: unknown): v is number => typeof v === 'number' && Number.isFinite(v) && v >= 0;
const validSpeeds = [0.5, 0.75, 1, 1.25, 1.5, 1.75, 2];

function drama(value: unknown): value is Drama {
  if (!value || typeof value !== 'object') return false;
  const d = value as Drama;
  return (
    validID(d.id) &&
    typeof d.title === 'string' &&
    typeof d.description === 'string' &&
    typeof d.cover === 'string' &&
    finite(d.episodeCount)
  );
}

function sanitizeDrama(item: Drama): Drama {
  return {
    id: item.id,
    title: item.title,
    description: item.description,
    cover: item.cover,
    episodeCount: item.episodeCount,
    ...(item.contentType ? { contentType: item.contentType } : {}),
    ...(Array.isArray(item.tags) ? { tags: item.tags.filter(t => typeof t === 'string') } : {}),
    ...(typeof item.seasonIndex === 'number' && Number.isInteger(item.seasonIndex) ? { seasonIndex: item.seasonIndex } : {}),
  };
}

function parseLibraryObject(value: unknown): Library | null {
  if (!value || typeof value !== 'object' || Array.isArray(value)) return null;
  const v = value as Record<string, unknown>;
  const rawFavorites = Array.isArray(v.favorites) ? v.favorites : [];
  const favorites = rawFavorites.filter(drama).slice(0, 200).map(sanitizeDrama);
  const rawHistory = Array.isArray(v.history) ? v.history : [];
  const history = rawHistory
    .filter((r): r is WatchRecord => {
      if (!r || typeof r !== 'object') return false;
      const rec = r as WatchRecord;
      return (
        drama(rec.drama) &&
        Number.isInteger(rec.episode) &&
        rec.episode > 0 &&
        finite(rec.seconds) &&
        finite(rec.duration) &&
        finite(rec.updatedAt) &&
        typeof rec.completed === 'boolean'
      );
    })
    .map(rec => ({
      drama: sanitizeDrama(rec.drama),
      episode: rec.episode,
      seconds: rec.seconds,
      duration: rec.duration,
      updatedAt: rec.updatedAt,
      completed: rec.completed,
    }))
    .sort((a, b) => b.updatedAt - a.updatedAt)
    .slice(0, 40);
  return {
    favorites,
    history,
    speed: typeof v.speed === 'number' && validSpeeds.includes(v.speed) ? v.speed : 1,
    autoplay: typeof v.autoplay === 'boolean' ? v.autoplay : true,
    preload: typeof v.preload === 'boolean' ? v.preload : true,
    quality: typeof v.quality === 'string' && /^[a-zA-Z0-9_-]{1,24}$/.test(v.quality) ? v.quality : 'best',
  };
}

export function readLibrary(storage: Store): { data: Library; failed: boolean } {
  try {
    const raw = storage.getItem(storageKey);
    if (!raw) return { data: emptyLibrary(), failed: false };
    const parsed = parseLibraryObject(JSON.parse(raw));
    if (!parsed) return { data: emptyLibrary(), failed: true };
    return { data: parsed, failed: false };
  } catch {
    return { data: emptyLibrary(), failed: true };
  }
}

export function writeLibrary(storage: Store, data: Library): boolean {
  try {
    storage.setItem(storageKey, JSON.stringify(data));
    return true;
  } catch {
    return false;
  }
}

export function addProgress(library: Library, record: WatchRecord): Library {
  return {
    ...library,
    history: [record, ...library.history.filter(r => r.drama.id !== record.drama.id)].slice(0, 40),
  };
}

export function removeHistory(library: Library, dramaID: string): Library {
  return {
    ...library,
    history: library.history.filter(r => r.drama.id !== dramaID),
  };
}

export function clearHistory(library: Library): Library {
  return { ...library, history: [] };
}

export function exportLibraryJSON(library: Library): string {
  const safe = parseLibraryObject(library) ?? emptyLibrary();
  return JSON.stringify({ version: 1, exportedAt: new Date().toISOString(), ...safe }, null, 2);
}

function isValidWatchRecord(r: unknown): r is WatchRecord {
  if (!r || typeof r !== 'object' || Array.isArray(r)) return false;
  const rec = r as WatchRecord;
  return (
    drama(rec.drama) &&
    Number.isInteger(rec.episode) &&
    rec.episode > 0 &&
    finite(rec.seconds) &&
    finite(rec.duration) &&
    finite(rec.updatedAt) &&
    typeof rec.completed === 'boolean'
  );
}

export function importLibraryJSON(raw: string): Library | null {
  if (!raw || raw.length > 512 * 1024) return null;
  try {
    const parsed: unknown = JSON.parse(raw);
    if (!parsed || typeof parsed !== 'object' || Array.isArray(parsed)) return null;
    const v = parsed as Record<string, unknown>;
    if (!('favorites' in v) && !('history' in v)) return null;
    if ('favorites' in v && (!Array.isArray(v.favorites) || !v.favorites.every(drama))) return null;
    if ('history' in v && (!Array.isArray(v.history) || !v.history.every(isValidWatchRecord))) return null;
    if ('speed' in v && (typeof v.speed !== 'number' || !validSpeeds.includes(v.speed))) return null;
    if ('autoplay' in v && typeof v.autoplay !== 'boolean') return null;
    if ('preload' in v && typeof v.preload !== 'boolean') return null;
    if ('quality' in v && (typeof v.quality !== 'string' || !/^[a-zA-Z0-9_-]{1,24}$/.test(v.quality))) return null;
    return parseLibraryObject(v);
  } catch {
    return null;
  }
}

export function toggleFavorite(library: Library, item: Drama): Library {
  const metadata = sanitizeDrama(item);
  return {
    ...library,
    favorites: library.favorites.some(d => d.id === item.id)
      ? library.favorites.filter(d => d.id !== item.id)
      : [metadata, ...library.favorites].slice(0, 200),
  };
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
  return [...first, ...second].filter(d => {
    if (seen.has(d.id)) return false;
    seen.add(d.id);
    return true;
  });
}
