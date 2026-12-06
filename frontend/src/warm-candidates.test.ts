import test from 'node:test';
import assert from 'node:assert/strict';
import {recommendationCandidates} from './warm-candidates.ts';
import {emptyLibrary} from './library.ts';
test('recommendations cover 30 initially and 50 idle, with intent and visible cards first',()=>{
 const ids=Array.from({length:80},(_,i)=>String(i));
 const first=recommendationCandidates(ids,new Set(['40']),new Set(['41']),'70',30);
 assert.equal(first.length,30);assert.deepEqual(first.slice(0,3).map(c=>c.id),['70','40','41']);assert.deepEqual(first.slice(0,3).map(c=>c.seconds),[12,10,8]);assert.equal(new Set(first.map(c=>c.id)).size,30);
 assert.equal(recommendationCandidates(ids,new Set(),new Set(),'',50).length,50);assert.equal(emptyLibrary().quality,'best');
});
