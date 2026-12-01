import assert from 'node:assert/strict';
import { PhonePush, pushEnvironment, subscriptionDigest } from '../web/push.js';
import { b64url } from '../web/noise.js';

const settle = () => new Promise(resolve => setImmediate(resolve));
const key = new Uint8Array(65).fill(1), vapid = b64url(key);
const storage = () => { const m=new Map(); return {getItem:k=>m.get(k),setItem:(k,v)=>m.set(k,v),removeItem:k=>m.delete(k)}; };
function fixture() {
  let current=null, subscribeCalls=0, permissionCalls=0, unregisterFails=false;
  const permission={permission:'default'};
  const sub={ endpoint:'https://push.test/secret',options:{applicationServerKey:key},
    toJSON:()=>({endpoint:'https://push.test/secret',keys:{p256dh:'a2V5',auth:'YXV0aA'}}),
    unsubscribe:async()=>{if(unregisterFails)throw Error('failed');current=null;return true;}};
  const reg={pushManager:{getSubscription:async()=>current,subscribe:()=>{subscribeCalls++;if(permission.permission==='default')permissionCalls++;permission.permission='granted';current=sub;return Promise.resolve(sub);}}};
  const env={secure:true,origin:'https://desk.test',navigator:{userAgent:'iPhone',standalone:true,serviceWorker:{register:async()=>reg,ready:Promise.resolve(reg)}},Notification:permission,PushManager:{},matchMedia:()=>({matches:false})};
  const sent=[];const model=new PhonePush({env,send:m=>{sent.push(m);return true},changed:()=>{},storage:storage(),timeout:5000});
  const welcome={capabilities:['push-status-v1'],serverEpoch:'epoch',vapid};
  const reply=(request,extra={})=>model.receive({t:'push-state',requestId:request?.requestId,serverEpoch:'epoch',revision:'0',enabled:false,digest:'',...extra});
  return {model,env,reg,sent,sub,welcome,reply,get current(){return current},set current(v){current=v},get calls(){return {subscribeCalls,permissionCalls}},failUnsubscribe:()=>unregisterFails=true};
}

{
  const f=fixture();assert.equal(pushEnvironment({...f.env,secure:false}),'pushHTTPS');
  assert.equal(pushEnvironment({...f.env,navigator:{...f.env.navigator,standalone:false}}),'homeScreen');
  assert.equal(pushEnvironment({...f.env,navigator:{...f.env.navigator,userAgent:'Safari',platform:'MacIntel',maxTouchPoints:5,standalone:false}}),'homeScreen');
  assert.equal(pushEnvironment({...f.env,PushManager:null}),'pushUnsupported');
  await f.model.prepare();assert.equal(f.calls.permissionCalls,0);assert.equal(f.model.state().status,'pushOffline');
  f.model.connect({...f.welcome,capabilities:[]});assert.equal(f.model.state().status,'pushLegacy');f.model.disconnect();
}
{
  const f=fixture();f.env.navigator.serviceWorker.register=async()=>{throw Error('fail')};
  await f.model.prepare();assert.equal(f.model.state().status,'pushInitFailed');
  f.model.connect(f.welcome);f.reply(f.sent.at(-1));await settle();
  assert.equal(f.model.state().status,'pushInitFailed','successful server query cannot erase a browser initialization failure');
  f.model.disconnect();
}
{
  const f=fixture();await f.model.prepare();f.model.connect(f.welcome);f.reply(f.sent.at(-1));await settle();
  assert(f.model.state().canEnable);
  f.model.enable();assert.equal(f.calls.permissionCalls,1,'subscribe is invoked directly by enable, before any await');
  assert(!f.model.state().enabled);await settle();
  const enable=f.sent.at(-1);assert.equal(enable.t,'push');
  assert(!f.model.state().enabled,'sending is not confirmation');
  f.reply(enable,{code:'save_failed'});assert(!f.model.state().enabled);
  f.model.enable();await settle();assert.equal(f.calls.subscribeCalls,1,'retry reuses same subscription');
  const retry=f.sent.at(-1), digest=subscriptionDigest(f.sub,vapid,f.env.origin);
  f.reply(retry,{revision:'1',enabled:true,digest});assert(f.model.state().enabled);assert(!f.model.intent);
  f.env.navigator.standalone=false;assert(!f.model.state().enabled,'an unavailable environment cannot show enabled');f.env.navigator.standalone=true;
  f.model.test();const test=f.sent.at(-1);assert.equal(test.t,'push-test');
  f.reply(test,{revision:'1',enabled:true,digest,result:{state:'pending',sequence:'1'}});
  f.reply(null,{revision:'1',enabled:true,digest,result:{state:'accepted',sequence:'1'}});
  assert.equal(f.model.state().result.state,'accepted');
  f.model.disable();const off=f.sent.at(-1);assert(f.model.intent.enabled===false);
  f.reply(off,{revision:'2',enabled:false});await settle();assert(!f.current);assert(!f.model.state().enabled);
  f.reply(retry,{revision:'1',enabled:true,digest});assert(!f.model.state().enabled,'late ack cannot enable');
  f.model.disconnect();assert.equal(f.model.requests.size,0);
}
{
  const f=fixture();await f.model.prepare();f.model.connect(f.welcome);f.reply(f.sent.at(-1));await settle();f.model.enable();await settle();
  const lost=f.sent.at(-1),digest=subscriptionDigest(f.sub,vapid,f.env.origin);
  f.model.disconnect();f.model.connect(f.welcome);await settle();
  f.reply(lost,{revision:'1',enabled:true,digest});assert(!f.model.state().enabled);
  f.reply(f.sent.at(-1),{revision:'1',enabled:true,digest});assert(f.model.state().enabled);assert.equal(f.calls.subscribeCalls,1);
  f.model.disable();const off=f.sent.at(-1);f.failUnsubscribe();f.reply(off,{revision:'2'});await settle();assert.equal(f.model.state().status,'pushUnsubscribeFailed');
  f.model.disconnect();
}
{
  const f=fixture();f.env.Notification.permission='denied';await f.model.prepare();f.model.connect(f.welcome);f.reply(f.sent.at(-1));await settle();
  f.model.enable();f.model.test();await f.model.refresh();assert.equal(f.calls.permissionCalls,0);assert.equal(f.model.state().status,'alertsDenied');f.model.disconnect();
}
{
  const f=fixture();f.env.Notification.permission='granted';await f.model.prepare();f.model.connect(f.welcome);await settle();
  f.reply(f.sent.at(-1),{revision:'1',enabled:true,digest:'lost-browser-subscription'});
  assert.equal(f.sent.at(-1).t,'push');assert.equal(f.sent.at(-1).sub,null,'missing local subscription retires server record');assert.equal(f.calls.subscribeCalls,0);f.model.disconnect();
}
{
  const f=fixture();f.current=f.sub;f.env.Notification.permission='granted';
  await f.model.prepare();f.model.connect(f.welcome);await settle();
  f.reply(f.sent.at(-1),{revision:'2',result:{state:'failed',code:'subscription_gone',sequence:'1'}});
  f.model.enable();await settle();
  assert.equal(f.current,null,'an expired subscription is retired before re-enabling');
  assert.equal(f.calls.subscribeCalls,0,'cleanup must not consume the permission gesture');
  f.model.enable();assert.equal(f.calls.subscribeCalls,1,'next explicit click creates a fresh subscription');
  await settle();f.model.disconnect();
}
console.log('push readiness, user gesture, saved state, recovery, test receipts, origin/epoch isolation passed');
