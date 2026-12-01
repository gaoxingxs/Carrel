import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import vm from 'node:vm';
import { notificationTarget } from '../web/notification.js';

const handlers = {}, shown = [], opened = [], navigated = [];
const host = 'a'.repeat(64), origin = 'https://alpha.example';
let windows = [{ url:'https://beta.example/', focus(){throw Error('focused Beta')}, navigate(){throw Error('navigated Beta')} }];
const self = { location:{origin}, addEventListener:(name,fn)=>handlers[name]=fn,
  registration:{showNotification:(title,options)=>shown.push({title,options})},
  clients:{matchAll:async()=>windows, openWindow:async url=>opened.push(url)} };
vm.runInNewContext(readFileSync(new URL('../web/sw.js',import.meta.url),'utf8'), { self, URL, URLSearchParams });
const alert = {hostId:host,serverEpoch:'epoch',sessionId:'same',runId:'run',id:'terminal',title:'Alpha · Session',prompt:{fp:'fp',options:[{key:'1',label:'Yes'}]}};
let work;
handlers.push({data:{json:()=>alert}, waitUntil:p=>work=p}); await work;
assert.equal(shown[0].options.tag,host+':same');
assert.equal(shown[0].options.data.id,'same');
const notification={data:shown[0].options.data,close(){}};
handlers.notificationclick({notification,action:'1',waitUntil:p=>work=p}); await work;
assert.equal(opened.length,1,'A notification opens A when only B is present');
const url=new URL(opened[0]), frag=new URLSearchParams(url.hash.slice(1));
assert.equal(url.origin,origin);assert.equal(frag.get('h'),host);assert.equal(frag.get('run'),'run');
windows.push({url:origin+'/',focus:async()=>{},navigate:async url=>navigated.push(url)});
handlers.notificationclick({notification,action:'1',waitUntil:p=>work=p}); await work;
assert.equal(opened.length,1);assert.equal(navigated[0],opened[0]);
const posted = [];
windows = [{url:origin+'/',focus:async()=>{},postMessage:msg=>posted.push(msg),navigate(){throw Error('should prefer postMessage')}}];
handlers.notificationclick({notification,action:'1',waitUntil:p=>work=p}); await work;
assert.equal(posted.length,1);assert.equal(posted[0].type,'carrel-open');assert.equal(posted[0].hash,new URL(opened[0]).hash);
const pending={id:'same',hostId:host,epoch:'epoch',runId:'run',key:'1',fp:'fp'};
const sessions={hostId:host,epoch:'epoch',supports:()=>true,entries:[{kind:'session',id:'same',terminalId:'terminal',runId:'run',state:'running'}]};
const agents=[{id:'same'}];
assert(notificationTarget(pending,sessions,agents,true).answer);
for(const patch of [{hostId:'b'.repeat(64)},{epoch:'old'},{runId:'old'},{hostId:null},{runId:null}]) assert(!notificationTarget({...pending,...patch},sessions,agents,true).answer);
assert.equal(notificationTarget(pending,sessions,agents,false).error,'watchOnly');
assert.equal(notificationTarget({...pending,id:'terminal'},sessions,agents,true).id,'same');
sessions.entries[0].state='stopped';assert(!notificationTarget(pending,sessions,agents,true).answer);
console.log('notification origin routing, stable identity, epoch/run, permissions and legacy navigation passed');
