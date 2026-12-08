import test from 'node:test';import assert from 'node:assert/strict';
import {readHomeSnapshot,saveHomeSnapshot} from './home-snapshot.ts';
import {nextRecommendations} from './catalog-refresh.ts';
const d=(id:string)=>({id,title:id,description:'story',cover:'',episodeCount:10});
test('home snapshot stores display data without continuation or identity and expires',()=>{
 let value='';const storage={setItem(_k:string,v:string){value=v},getItem(){return value}};
 saveHomeSnapshot(storage,{items:[d('7710503618658454553')],hasMore:true,cursor:'opaque',session:'session',source:'official'},[],1000);
 assert(!value.includes('opaque'));assert(!value.includes('session'));assert.equal(readHomeSnapshot(storage,1100)?.items.length,1);assert.equal(readHomeSnapshot(storage,1000+24*3600000+1),undefined);
 value=value.replace('"description":"story"','"description":{}');assert.equal(readHomeSnapshot(storage,1100),undefined);
});
test('refresh advances official cursor and skips duplicate batches without changing identity',async()=>{
 const a=d('7710503618658454553'),b=d('7710503618658454554');const calls:unknown[]=[];
 const page=await nextRecommendations({items:[a],cursor:'next1',session:'same',hasMore:true,source:'official'},async(cursor,session)=>{calls.push([cursor,session]);return cursor==='next1'?{items:[a],cursor:'next2',session:'same',hasMore:true,source:'official'}:{items:[b],hasMore:false,session:'same',source:'official'}});
 assert.deepEqual(calls,[['next1','same'],['next2','same']]);assert.equal(page.items[0].id,b.id);
});
test('unchanged upstream retains visible results and reports that no new recommendations exist',async()=>{
 const a=d('7710503618658454553');const page=await nextRecommendations({items:[a],hasMore:false,source:'official'},async()=>({items:[a],hasMore:false,source:'official'}));assert.equal(page.items[0].id,a.id);assert.match(page.notice||'',/没有新的推荐/);
});
