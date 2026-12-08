import { test } from 'node:test';
import assert from 'node:assert/strict';
import { addProgress, clearHistory, emptyLibrary, exportLibraryJSON, importLibraryJSON, mergeDramas, nextEpisode, readLibrary, removeHistory, resumePosition, storageKey, toggleFavorite, writeLibrary } from './library.ts';
import type { Drama, WatchRecord } from './types.ts';

const drama: Drama = { id: '7710503618658454553', title: '测试短剧', description: '', cover: '', episodeCount: 78 };
const record: WatchRecord = { drama, episode: 6, seconds: 50, duration: 120, updatedAt: 1, completed: false };
test('favorites and progress preserve stable identities across serialization', () => {
  let value = ''; const store = { getItem: () => value, setItem: (_key: string, v: string) => { value = v; } };
  let library = toggleFavorite(emptyLibrary(), drama); library = addProgress(library, record);
  assert.equal(writeLibrary(store, library), true);
  assert.deepEqual(readLibrary(store).data, library);
  assert.equal(value.includes('mediaUrl'), false);
  assert.equal(toggleFavorite(library, drama).favorites.length, 0);
  assert.equal(storageKey, 'hongguo.library.v1');
});
test('bad storage is recoverable and cannot restore invalid watch records', () => {
  assert.equal(readLibrary({ getItem: () => '{bad', setItem() {} }).failed, true);
  assert.equal(writeLibrary({ getItem: () => null, setItem() { throw Error('quota'); } }, emptyLibrary()), false);
  const data = readLibrary({ getItem: () => JSON.stringify({ history: [record, { ...record, seconds: -2 }, { ...record, drama: { ...drama, id: 123 } }], speed: 99 }), setItem() {} }).data;
  assert.equal(data.history.length, 1); assert.equal(data.speed, 1);
});
test('resume is episode-specific and completed episodes restart', () => {
  assert.equal(resumePosition(record, 6, 120), 50);
  assert.equal(resumePosition(record, 7, 120), 0);
  assert.equal(resumePosition({ ...record, completed: true }, 6, 120), 0);
  assert.equal(resumePosition({ ...record, seconds: 119 }, 6, 120), 0);
  assert.equal(resumePosition(record, 6, NaN), 0);
});
test('next episode cannot skip a locked episode and pagination deduplicates', () => {
  assert.equal(nextEpisode([{ number: 7, id: '7', state: 'unavailable' }, { number: 8, id: '8', state: 'listed' }], 6), undefined);
  assert.equal(nextEpisode([{ number: 7, id: '7', state: 'listed' }], 6)?.number, 7);
  assert.equal(mergeDramas([drama], [drama]).length, 1);
  assert.equal(addProgress(addProgress(emptyLibrary(), record), { ...record, seconds: 70 }).history.length, 1);
});
test('history removal and JSON backup export/import sanitize fields safely', () => {
  let lib = addProgress(toggleFavorite(emptyLibrary(), drama), record);
  const json = exportLibraryJSON(lib);
  assert.equal(json.includes('mediaUrl'), false);
  const restored = importLibraryJSON(json);
  assert.ok(restored);
  assert.deepEqual(restored, lib);
  assert.equal(importLibraryJSON('{"unrelated":true}'), null);
  assert.equal(importLibraryJSON('{"favorites":"invalid"}'), null);
  assert.equal(importLibraryJSON('{"favorites":[{"id":"bad"}]}'), null);
  assert.equal(importLibraryJSON('{"history":"invalid"}'), null);
  assert.equal(importLibraryJSON('{"history":[{"drama":{"id":"7710503618658454553","title":"x","description":"","cover":"","episodeCount":1},"episode":0,"seconds":0,"duration":10,"updatedAt":1,"completed":false}]}'), null);
  assert.equal(importLibraryJSON('{"favorites":[],"speed":99}'), null);
  assert.equal(importLibraryJSON('bad json'), null);
  lib = removeHistory(lib, drama.id);
  assert.equal(lib.history.length, 0);
  lib = addProgress(lib, record);
  assert.equal(clearHistory(lib).history.length, 0);
});
