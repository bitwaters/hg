import { test } from 'node:test';
import assert from 'node:assert/strict';
import { readPreparation } from './api.ts';

const signal = () => new AbortController().signal;
const response = (s: string) => new Response(s, { headers: { 'content-type': 'application/x-ndjson' } });
test('preparation handles chunk boundaries and preserves Chinese error/result text', async () => {
  const body = new TextEncoder().encode(JSON.stringify({ type: 'progress', progress: { stage: 'downloading', downloadedBytes: 5, totalBytes: 10 } }) + '\n' + JSON.stringify({ type: 'result', result: { state: 'media_ready', mediaUrl: '/api/media/test', notes: ['真实结果'] } }));
  const stream = new ReadableStream({ start(controller) { for (let i = 0; i < body.length; i += 3) controller.enqueue(body.subarray(i, i + 3)); controller.close(); } });
  const stages: string[] = [];
  const result = await readPreparation(new Response(stream, { headers: { 'content-type': 'application/x-ndjson' } }), signal(), p => stages.push(p.stage));
  assert.equal(result.notes[0], '真实结果'); assert.deepEqual(stages, ['downloading']);
});
test('stage-only and failed streams are not successful playback', async () => {
  await assert.rejects(readPreparation(response('{"type":"progress","progress":{"stage":"processing"}}\n'), signal(), () => {}), /中断/);
  await assert.rejects(readPreparation(response('{"type":"error","error":"上游拒绝"}\n'), signal(), () => {}), /上游拒绝/);
  await assert.rejects(readPreparation(response('{bad}\n'), signal(), () => {}), /格式异常/);
});
test('old JSON responses work and aborted pending reads are released', async () => {
  const result = await readPreparation(new Response(JSON.stringify({ state: 'media_ready' }), { headers: { 'content-type': 'application/json' } }), signal(), () => {});
  assert.equal(result.state, 'media_ready');
  const controller = new AbortController(); let cancelled = false;
  const stream = new ReadableStream({ cancel() { cancelled = true; } });
  const pending = readPreparation(new Response(stream, { headers: { 'content-type': 'application/x-ndjson' } }), controller.signal, () => {});
  controller.abort(); await assert.rejects(pending, { name: 'AbortError' }); assert.equal(cancelled, true);
});
test('readable preview is delivered while preparation is still pending',async()=>{
 let streamController!:ReadableStreamDefaultController<Uint8Array>;let settled=false;let preview=false;
 const stream=new ReadableStream<Uint8Array>({start(c){streamController=c}});
 const promise=readPreparation(new Response(stream,{headers:{'content-type':'application/x-ndjson'}}),signal(),p=>{preview=p.media?.startupSafe===false}).finally(()=>{settled=true});
 const emit=(value:unknown)=>streamController.enqueue(new TextEncoder().encode(JSON.stringify(value)+'\n'));
 emit({type:'progress',progress:{stage:'processing',media:{state:'media_ready',mediaUrl:'/api/media/early/index.m3u8',startupSafe:false}}});
 await new Promise(resolve=>setTimeout(resolve,0));assert.equal(preview,true);assert.equal(settled,false);
 emit({type:'result',result:{state:'media_ready',mediaUrl:'/api/media/early/index.m3u8',startupSafe:true}});streamController.close();assert.equal((await promise).startupSafe,true);
});
