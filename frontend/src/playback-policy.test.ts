import test from 'node:test';import assert from 'node:assert/strict';import {startupTarget} from './playback-policy.ts';
test('start buffer is bounded by episode and remaining duration',()=>{assert.equal(startupTarget(103,103),12);assert.equal(startupTarget(24,24),6);assert.equal(startupTarget(103,3),3);assert.equal(startupTarget(NaN,Infinity),12)});

import {preloadResumeTarget} from './playback-policy.ts';
test('standby resume watermark stays reachable at double playback speed',()=>{
 for(const speed of [.5,1,1.5,2]){const target=preloadResumeTarget(speed);assert.ok(target>12);assert.ok(target*speed<=40)}
 assert.equal(preloadResumeTarget(1),28);assert.equal(preloadResumeTarget(2),20);
});
