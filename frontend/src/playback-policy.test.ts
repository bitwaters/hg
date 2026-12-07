import test from 'node:test';import assert from 'node:assert/strict';import {startupTarget} from './playback-policy.ts';
test('start buffer is bounded by episode and remaining duration',()=>{assert.equal(startupTarget(103,103),12);assert.equal(startupTarget(24,24),6);assert.equal(startupTarget(103,3),3);assert.equal(startupTarget(NaN,Infinity),12)});

import {preloadResumeTarget} from './playback-policy.ts';
test('standby resume watermark stays reachable at double playback speed',()=>{
 for(const speed of [.5,1,1.5,2]){const target=preloadResumeTarget(speed);assert.ok(target>12);assert.ok(target*speed<=40)}
 assert.equal(preloadResumeTarget(1),28);assert.equal(preloadResumeTarget(2),20);
});

import {measuredStartupTarget,StartupProbe} from './playback-policy.ts';
test('fast startup requires sustained repeatable growth and remains speed-aware',()=>{
 const fast={speed:1,elapsedMs:1200,growthRate:4,increments:3};
 assert.equal(measuredStartupTarget(100,100,fast),4);
 assert.equal(measuredStartupTarget(100,100,{...fast,speed:2}),8);
 assert.equal(measuredStartupTarget(100,2,fast),2);
 for(const n of [{...fast,elapsedMs:500},{...fast,increments:1},{...fast,growthRate:1.4},{...fast,growthRate:NaN}])assert.equal(measuredStartupTarget(100,100,n),12);
 const probe=new StartupProbe();probe.observe(0,0,1);probe.observe(500,2,1);probe.observe(1200,4,1);const n=probe.observe(1800,6,1);assert.equal(measuredStartupTarget(100,100,n),4);
 const seek=probe.observe(1900,0,1);assert.equal(seek.elapsedMs,0);assert.equal(measuredStartupTarget(100,100,seek),12);
});

test('initial appended burst does not inflate startup throughput',()=>{
 const p=new StartupProbe();p.observe(0,0,1);p.observe(100,2,1);const n=p.observe(1900,4,1);
 assert.equal(n.increments,1);assert.ok(n.growthRate<1.6);assert.equal(measuredStartupTarget(120,120,n),12);
});

test('unknown throughput retains actual watch time at double speed',()=>{
 const unknown={speed:2,elapsedMs:0,growthRate:0,increments:0};
 assert.equal(measuredStartupTarget(120,120,unknown),24);assert.equal(measuredStartupTarget(120,3,unknown),3);
});
