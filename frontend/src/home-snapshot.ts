import type { Catalog, Drama } from './types.ts';

const key = 'hongguo.home-snapshot.v1';

export type HomeSnapshot = {
  at: number;
  items: Drama[];
  sections: { title: string; items: Drama[] }[];
  source: string;
};

function valid(items: unknown): items is Drama[] {
  return (
    Array.isArray(items) &&
    items.length <= 50 &&
    items.every(
      d =>
        d &&
        /^\d{10,24}$/.test(d.id) &&
        typeof d.title === 'string' &&
        d.title.length <= 300 &&
        typeof d.cover === 'string' &&
        typeof d.description === 'string' &&
        Number.isInteger(d.episodeCount) &&
        d.episodeCount >= 0 &&
        d.episodeCount <= 5000,
    )
  );
}

export function readHomeSnapshot(storage: Pick<Storage, 'getItem'>, now = Date.now()): HomeSnapshot | undefined {
  try {
    const raw = storage.getItem(key);
    if (!raw || raw.length > 200000) return;
    const s = JSON.parse(raw);
    if (
      typeof s.source !== 'string' ||
      !Number.isFinite(s.at) ||
      now - s.at > 24 * 3600000 ||
      s.at > now + 60000 ||
      !valid(s.items) ||
      !Array.isArray(s.sections) ||
      s.sections.length > 5 ||
      !s.sections.every((r: { title: unknown; items: unknown }) => typeof r.title === 'string' && valid(r.items))
    ) {
      return;
    }
    return s;
  } catch {
    return;
  }
}

export function saveHomeSnapshot(
  storage: Pick<Storage, 'setItem'>,
  catalog: Catalog,
  sections: HomeSnapshot['sections'],
  at = Date.now(),
) {
  try {
    storage.setItem(
      key,
      JSON.stringify({
        at,
        items: catalog.items.slice(0, 50),
        source: catalog.source,
        sections: sections.slice(0, 5).map(s => ({ ...s, items: s.items.slice(0, 50) })),
      }),
    );
  } catch {
    /* Browsing remains available if storage is full. */
  }
}

export function clearHomeSnapshot(storage: Pick<Storage, 'removeItem'>) {
  try {
    storage.removeItem(key);
  } catch {}
}
