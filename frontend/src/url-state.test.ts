import test from 'node:test';
import assert from 'node:assert/strict';
import { formatHashState, parseHashState } from './url-state.ts';

test('hash state round-trips views, filters, detail, and watch episodes', () => {
  assert.equal(
    formatHashState({ view: 'home', category: 'all', contentType: 'all', query: '', detail: null, watch: null }),
    '',
  );

  const browseHash = formatHashState({
    view: 'browse',
    category: 'fantasy',
    contentType: 'comic',
    query: '',
    detail: '7710503618658454553',
    watch: null,
  });
  assert.deepEqual(parseHashState(browseHash), {
    view: 'browse',
    category: 'fantasy',
    contentType: 'comic',
    query: '',
    detail: '7710503618658454553',
    watch: null,
  });

  const watchHash = formatHashState({
    view: 'search',
    category: 'all',
    contentType: 'live',
    query: '玫瑰',
    detail: '7710503618658454553',
    watch: { id: '7710503618658454553', episode: 6 },
  });
  assert.deepEqual(parseHashState(watchHash), {
    view: 'search',
    category: 'all',
    contentType: 'live',
    query: '玫瑰',
    detail: null,
    watch: { id: '7710503618658454553', episode: 6 },
  });
});

test('malformed hash values fall back safely', () => {
  assert.deepEqual(parseHashState('#view=evil&category=bad&type=bad&detail=abc&watch=123:0'), {
    view: 'home',
    category: 'all',
    contentType: 'all',
    query: '',
    detail: null,
    watch: null,
  });
  assert.equal(parseHashState('#view=search').view, 'home');
});
