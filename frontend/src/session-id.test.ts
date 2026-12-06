import test from 'node:test';
import assert from 'node:assert/strict';
import {sessionID} from './session-id.ts';
test('session identifiers do not require randomUUID and remain unique 40-character hex',()=>{
 const ids=Array.from({length:100},()=>sessionID());assert.equal(new Set(ids).size,100);for(const id of ids)assert.match(id,/^[a-f0-9]{40}$/);
});
