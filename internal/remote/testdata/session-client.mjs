import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { SessionClient, operationDigest, sessionTree } from '../web/session-client.js';
import { submitDraft } from '../web/submission.js';
for (const [op,digest] of JSON.parse(readFileSync(process.argv[2],'utf8'))) assert.equal(operationDigest(op),digest);
const values=new Map(), sent=[], errors=[];
const state={read:k=>values.get(k),write:(k,v)=>values.set(k,structuredClone(v))};
const host='a'.repeat(64), epoch='epoch';
const welcome={hostId:host,serverEpoch:epoch,capabilities:['directory/1','operations/1']};
const make=()=>new SessionClient({state,send:m=>{if(m.t==='operate')assert.deepEqual(values.get('operation').sequence,m.sequence);sent.push(m);return true;},changed:()=>{},error:e=>errors.push(e),preview:()=>{}});
let c=make();c.connect(welcome);
c.receive({t:'operation',hostId:host,serverEpoch:epoch,state:'watermark',highWater:4,sequence:0});
const op={action:'create',project:'p',checkout:'c',agent:'Shell'};
assert(c.submit(op));assert(!c.submit(op));assert.equal(c.pending.sequence,5);
const token=sent.find(m=>m.t==='directory').token;
c.receive({t:'directory',hostId:host,serverEpoch:epoch,token,revision:1,reset:true,entries:[{kind:'project',id:'p',name:'Project'}],next:'next'});
assert.equal(c.entries.length,0,'partial pages never published');
c.receive({t:'directory',hostId:host,serverEpoch:epoch,token,revision:1,reset:true,entries:[{kind:'session',id:'s',name:'Session'}]});
assert.equal(c.entries.length,2);
c.disconnect();c=make();c.connect(welcome);
assert.equal(sent.filter(m=>m.t==='operate').length,1,'reload queries only');
assert(sent.some(m=>m.t==='receipt'&&m.sequence===5));
c.receive({t:'operation',hostId:'b'.repeat(64),serverEpoch:epoch,sequence:5,state:'succeeded',highWater:5});
assert.equal(c.pending.state,'unknown','other host ignored');
c.receive({t:'operation',hostId:host,serverEpoch:epoch,sequence:5,digest:operationDigest(op),state:'succeeded',highWater:5,sessionId:'new'});
assert.equal(c.pending.state,'succeeded');
c.review();assert.equal(c.pending,null);assert.equal(values.get('operation'),null);
c.receive({t:'operation',hostId:host,serverEpoch:epoch,state:'watermark',highWater:9,sequence:0});
c.role='watch';assert(!c.submit(op));c.role='';
state.write=()=>{throw Error('quota')};assert(!c.submit(op));assert.equal(sent.filter(m=>m.t==='operate').length,1);
assert(errors.includes('deviceStateFailed'));
console.log('directory paging, Go digest, persist-before-send, reload receipts, host isolation, role and quota checks passed');
const tree=sessionTree([{id:'child',parent:'parent'},{id:'parent'},{id:'orphan',parent:'missing'},{id:'cycle1',parent:'cycle2'},{id:'cycle2',parent:'cycle1'}]);
assert.deepEqual(tree.slice(0,2).map(r=>[r.entry.id,r.depth]),[['parent',0],['child',1]]);
assert.equal(tree.length,5);assert.equal(new Set(tree.map(r=>r.entry.id)).size,5);

// Exercise the same draft -> detail sender used by the phone composer. Chat
// binding is negotiated independently of terminal streaming.
for (const capabilities of [['chat-stream/1'], ['chat-stream/1','terminal-stream/1']]) {
  const client=make();client.connect({...welcome,capabilities});
  client.entries=[{kind:'session',id:'s',terminalId:'pty',runId:'run'}];
  const draft={text:'手机消息\nsecond line',pending:null,error:''};
  assert(submitDraft(draft,m=>client.sendDetail(m),'s'));
  assert.deepEqual(sent.at(-1),{t:'submit',id:'s',token:draft.pending.token,data:draft.text,hostId:host,serverEpoch:epoch,runId:'run'});
  client.entries[0].runId='replacement';
  client.sendDetail({t:'submit',id:'s',runId:'run',data:'old view'});
  assert.equal(sent.at(-1).runId,'run','stale view must not target a new process');
  client.sendDetail({t:'submit',id:'s',runId:'',data:'stopped view'});
  assert.equal(sent.at(-1).runId,'','missing run must remain invalid');
  client.entries=[];
  client.sendDetail({t:'submit',id:'s',runId:'run',data:'directory refreshing'});
  assert.equal(sent.at(-1).hostId,host,'known view still needs target identity before directory arrives');
  const count=sent.length;client.disconnect();
  assert.equal(client.sendDetail({t:'submit',id:'s',runId:'run'}),false);
  assert.equal(sent.length,count,'offline request must not be queued');
}
const modern=make();modern.connect({...welcome,capabilities:['terminal-stream/1']});
modern.entries=[{kind:'session',id:'s',terminalId:'pty',runId:'run'}];
for (const t of ['input','paste','term','resize','unterm','answer','prompt']) {
  const message={t,id:'s',token:'stream',data:'x'};
  modern.sendDetail(message);
  assert.deepEqual(sent.at(-1),{...message,hostId:host,serverEpoch:epoch,runId:'run'});
  assert.equal(message.runId,undefined,'caller request must not be mutated');
}
const legacy=make();legacy.connect({...welcome,capabilities:[]});
legacy.entries=modern.entries;
legacy.sendDetail({t:'input',id:'s',data:'x'});
assert.deepEqual(sent.at(-1),{t:'input',id:'pty',data:'x'});
legacy.sendDetail({t:'submit',id:'pty',token:'legacy',data:'x'});
assert.deepEqual(sent.at(-1),{t:'submit',id:'pty',token:'legacy',data:'x'});
console.log('phone draft target identity, independent capability negotiation, stale runs, offline and legacy sending passed');
