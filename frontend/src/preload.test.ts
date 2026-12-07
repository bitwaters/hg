import test from 'node:test';
import assert from 'node:assert/strict';
import {shouldPreload,preparationEstimate} from './preload.ts';
const safe={elapsed:4,paused:false,hidden:false,saveData:false,slow:false,buffered:20,remaining:150,speed:1,estimate:15};
test('preload starts early with safe buffering and respects playback speed',()=>{
 assert.equal(shouldPreload(safe),true);assert.equal(shouldPreload({...safe,speed:2,buffered:6,remaining:30}),true);assert.equal(shouldPreload({...safe,buffered:6,remaining:100}),false);
});
test('preload respects resource constraints and preparation history',()=>{
 for(const flag of ['paused','hidden','saveData','slow'] as const)assert.equal(shouldPreload({...safe,[flag]:true}),false);
 assert.equal(shouldPreload({...safe,elapsed:1}),false);assert.equal(preparationEstimate([]),45);assert.equal(preparationEstimate([4,5,6,7,30]),35);
});
