import {test} from 'node:test';
import assert from 'node:assert/strict';
import {FragmentBudget} from './fragment-budget.ts';
test('fragment budget deduplicates retries and releases evicted ranges',()=>{
 const ledger=new FragmentBudget();ledger.add('main:1',0,2,100);ledger.add('main:1',0,2,100);ledger.add('main:2',2,4,200);
 assert.equal(ledger.retained({length:1,start:()=>0,end:()=>4}),300);
 assert.equal(ledger.retained({length:1,start:()=>2,end:()=>4}),200);
 assert.equal(ledger.retained({length:0,start:()=>0,end:()=>0}),0);
});
