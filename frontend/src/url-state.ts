export type AppView = 'home' | 'browse' | 'favorites' | 'history' | 'search';

export type UrlState = {
  view: AppView;
  category: string;
  contentType: string;
  query: string;
  detail: string | null;
  watch: { id: string; episode: number } | null;
};

const validViews = new Set<AppView>(['home', 'browse', 'favorites', 'history', 'search']);
const validCategories = new Set(['all', 'romance', 'costume', 'comeback', 'suspense', 'family', 'fantasy', 'urban']);
const validTypes = new Set(['all', 'live', 'comic']);
const idPattern = /^\d{10,24}$/;

export const defaultUrlState: UrlState = {
  view: 'home',
  category: 'all',
  contentType: 'all',
  query: '',
  detail: null,
  watch: null,
};

export function parseHashState(hash: string): UrlState {
  const cleaned = hash.replace(/^#/, '');
  if (!cleaned) return { ...defaultUrlState };
  const params = new URLSearchParams(cleaned);
  const rawView = params.get('view') as AppView | null;
  const view: AppView = rawView && validViews.has(rawView) ? rawView : 'home';
  const rawCat = params.get('category') || 'all';
  const category = validCategories.has(rawCat) ? rawCat : 'all';
  const rawType = params.get('type') || 'all';
  const contentType = validTypes.has(rawType) ? rawType : 'all';
  const query = view === 'search' ? (params.get('q') || '').trim().slice(0, 80) : '';
  const rawDetail = params.get('detail');
  const detail = rawDetail && idPattern.test(rawDetail) ? rawDetail : null;
  const rawWatch = params.get('watch');
  let watch: { id: string; episode: number } | null = null;
  if (rawWatch) {
    const [id, ep] = rawWatch.split(':');
    const episode = Number(ep);
    if (id && idPattern.test(id) && Number.isInteger(episode) && episode >= 1 && episode <= 5000) {
      watch = { id, episode };
    }
  }
  return {
    view: view === 'search' && !query ? 'home' : view,
    category,
    contentType,
    query,
    detail: watch ? null : detail,
    watch,
  };
}

export function formatHashState(state: UrlState): string {
  const params = new URLSearchParams();
  if (state.view !== 'home') params.set('view', state.view);
  if (state.view === 'browse' && state.category !== 'all') params.set('category', state.category);
  if ((state.view === 'browse' || state.view === 'search') && state.contentType !== 'all') {
    params.set('type', state.contentType);
  }
  if (state.view === 'search' && state.query) params.set('q', state.query);
  if (state.watch) {
    params.set('watch', `${state.watch.id}:${state.watch.episode}`);
  } else if (state.detail) {
    params.set('detail', state.detail);
  }
  const encoded = params.toString();
  return encoded ? `#${encoded}` : '';
}
