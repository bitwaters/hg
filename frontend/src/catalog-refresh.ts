import type { Catalog } from './types.ts';

// Follow the browser's existing official continuation, preserving upstream order.
export async function nextRecommendations(
  current: Catalog,
  load: (cursor?: string, session?: string) => Promise<Catalog>,
): Promise<Catalog> {
  const seen = new Set(current.items.map(d => d.id));
  let cursor = current.cursor;
  let session = current.session;
  let last: Catalog | undefined;

  for (let n = 0; n < 3; n++) {
    let page: Catalog;
    try {
      page = await load(cursor, session);
    } catch (e) {
      if (n === 0 && cursor && String((e as Error).message).includes('推荐会话已过期')) {
        cursor = undefined;
        session = undefined;
        page = await load();
      } else {
        throw e;
      }
    }
    last = page;
    const items = page.items.filter(d => !seen.has(d.id));
    if (items.length) return { ...page, items };
    if (!page.hasMore || !page.cursor || page.cursor === cursor) break;
    cursor = page.cursor;
    session = page.session;
  }

  return {
    ...current,
    cursor: last?.cursor ?? current.cursor,
    session: last?.session ?? current.session,
    hasMore: last?.hasMore ?? current.hasMore,
    notice: '官方暂时没有新的推荐，已保留当前内容。',
  };
}
