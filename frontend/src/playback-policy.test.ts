import test from 'node:test';import assert from 'node:assert/strict';import {startupTarget} from './playback-policy.ts';
test('start buffer is bounded by episode and remaining duration',()=>{assert.equal(startupTarget(103,103),12);assert.equal(startupTarget(24,24),6);assert.equal(startupTarget(103,3),3);assert.equal(startupTarget(NaN,Infinity),12)});
