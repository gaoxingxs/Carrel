import assert from 'node:assert/strict';
import { agentState, agentActivity, workDuration } from '../web/status.js';
import { WORDS } from '../web/words.js';
import { Detail } from '../web/detail.js';

for (const [state, seen, card, project] of [
  ['', false, 'idle', 'idle'],
  ['working', true, 'working', 'working'],
  ['blocked', true, 'blocked', 'blocked'],
  ['attention', false, 'attention', 'attention'],
  ['attention', true, 'idle', 'idle'],
  ['done', false, 'done', 'done'],
  ['done', true, 'idle', 'idle'],
  ['error', false, 'error', 'error'],
  ['error', true, 'error', 'idle'],
]) {
  assert.equal(agentState({state, seen}), card);
  assert.equal(agentState({state, seen}, true), project);
}
assert.equal(agentState({shell: true}), 'shell');

globalThis.document = { hidden: false };
const messages = [];
let connected = true;
const node = () => ({dataset: {}, setAttribute() {}, classList: {add() {}, remove() {}}});
const detail = Object.assign(Object.create(Detail.prototype), {
  id: 'a1', words: WORDS.en, tab: 'chat', dot: node(), nameEl: node(), statusEl: node(), element: node(), composer: node(),
  activityEl: node(), activityText: node(), activityMark: node(), tabsEl: node(), lifecycleButton: node(),
  send(m) { if (!connected) return false; messages.push(m); return true; },
  resumeTerm() {},
});
const agent = {id: 'a1', name: 'Agent', state: 'done', group: 0, statusId: '1'};
detail.update(agent, 'on');
assert.equal(messages.length, 0, 'no acknowledgement before opening the detail');

const originalShow = detail.show;
detail.show = function(tab) { this.tab = tab; };
detail.update({...agent, capabilities: {conversation:false}}, 'on');
assert.equal(detail.tab, 'term', 'unsupported chat opens the real terminal');
assert.equal(detail.tabsEl.hidden, true);
detail.update({...agent, capabilities: {conversation:true}}, 'on');
assert.equal(detail.tabsEl.hidden, false, 'capabilities update after detecting an agent');
detail.update(agent, 'on');
assert.equal(detail.tabsEl.hidden, false, 'old servers without capabilities remain compatible');
detail.show = originalShow;
detail.tab = 'chat';
detail.reopen();
assert.deepEqual(messages.splice(0), [{t: 'open', id: 'a1'}, {t: 'seen', id: 'a1', statusId: '1'}]);
detail.update(agent, 'on');
assert.equal(messages.length, 0, 'unchanged status must not keep sending');
document.hidden = true;
detail.update({...agent, statusId: '2'}, 'on');
assert.equal(messages.length, 0, 'hidden page must not dismiss a status');
document.hidden = false;
detail.acknowledge();
assert.equal(messages.pop().statusId, '2');
detail.update({...agent, statusId: '3'}, 'off');
assert.equal(messages.length, 0);
assert.equal(detail.statusEl.textContent, WORDS.en.offline, 'retained detail must identify disconnected data');
connected = false;
detail.update({...agent, statusId: '3'}, 'on');
assert.equal(messages.length, 0);
connected = true;
detail.reopen();
assert.deepEqual(messages.splice(0), [{t: 'open', id: 'a1'}, {t: 'seen', id: 'a1', statusId: '3'}]);
detail.update({...agent, statusId: '4', seen: true}, 'on');
assert.equal(messages.length, 0, 'desktop already saw this status');
assert.equal(detail.element.dataset.state, 'idle');
const now = 1800000000000;
for (const [seconds, want] of [[0, '0s'], [59, '59s'], [60, '1m 00s'], [3599, '59m 59s'], [3600, '1h 00m'], [7320, '2h 02m']]) {
  assert.equal(workDuration(now - seconds * 1000, now, WORDS.en), want);
}
assert.equal(workDuration(now + 1000, now, WORDS.en), '0s');
assert.equal(workDuration(0, now, WORDS.en), '');
assert.equal(workDuration(undefined, now, WORDS.en), '');
assert.equal(workDuration(now - 7320000, now, WORDS.zh), '2 小时 02 分');
assert.equal(agentActivity({state:'working', since:now - 65000}, null, WORDS.en, now).text, 'Working · 1m 05s');
const failure = {kind:'error', text:'Model is at capacity', at:now};
assert.equal(agentActivity({state:'working', since:now - 5000}, failure, WORDS.en, now).state, 'error');
assert.equal(agentActivity({state:'working', since:now + 1}, failure, WORDS.en, now).state, 'working');

// Returning to a view uses the server time; inactive views keep no clock.
const timers = new Map();
let nextTimer = 0;
globalThis.setTimeout = (fn) => { timers.set(++nextTimer, fn); return nextTimer; };
globalThis.clearTimeout = (id) => timers.delete(id);
const working = {...agent, state:'working', statusId:'work', since:now - 65000};
detail.update(working, 'on');
assert.equal(timers.size, 1);
detail.update({...working, seen:true}, 'on');
assert.equal(timers.size, 1, 'board updates must not multiply clocks');
detail.update(working, 'off');
assert.equal(timers.size, 0);
assert.equal(detail.activityText.textContent, WORDS.en.offline);
detail.update(working, 'on');
document.hidden = true;
detail.renderActivity();
assert.equal(timers.size, 0, 'hidden page keeps no clock');
document.hidden = false;
detail.renderActivity();
assert.equal(timers.size, 1);
detail.tab = 'term';
detail.renderActivity();
assert.equal(timers.size, 0);
detail.tab = 'chat';
detail.entries = [failure];
detail.renderActivity();
assert.equal(timers.size, 0);
assert.equal(detail.activityText.textContent, failure.text);
detail.entries = [{kind:'user', text:'Try again', at:now + 1}];
detail.update({...working, since:now + 1}, 'on');
assert.equal(timers.size, 1);
detail.update({...agent, state:'error', seen:true, group:2, status:failure.text}, 'on');
assert.equal(timers.size, 0);
assert.equal(detail.activityEl.hidden, false);
assert.equal(detail.activityEl.dataset.state, 'error');
assert.equal(detail.activityText.textContent, failure.text, 'seen error stays visible');
messages.length = 0;
detail.closed = true;
detail.update({...agent, statusId: '5'}, 'on');
assert.equal(messages.length, 0);
detail.update(null, 'on');
assert.equal(detail.element.dataset.state, 'idle', 'ended agent retained an active marker');
assert.equal(timers.size, 0);
console.log('phone status marks, work clock, errors and visible-detail acknowledgement passed');

const bounded = Object.assign(Object.create(Detail.prototype), {
  id:'same',tab:'chat',protocol:['chat-stream/1','terminal-stream/1'],chatToken:'current',termToken:'term-current',
  agent:{runId:'run',lifecycle:'running'},open:new Set(),nodes:new WeakMap(),
  renderActivity(){},renderChat(){}, saveDraft(){return true},setCtrl(){},send(){return true},
});
document.hidden=false;
bounded.onMessage({t:'chat',token:'current',reset:true,entries:Array.from({length:500},(_,i)=>({kind:'user',text:String(i)}))});
assert.equal(bounded.entries.length,300);assert.equal(bounded.entries[0].text,'200');
bounded.onMessage({t:'chat',token:'old',reset:true,entries:[{text:'wrong'}]});
assert.equal(bounded.entries.length,300);
document.hidden=true;
bounded.onMessage({t:'chat',token:'current',reset:true,entries:[{text:'hidden'}]});
assert.equal(bounded.entries.length,300);
document.hidden=false;
bounded.suspend();
bounded.onMessage({t:'chat',token:'current',reset:true,entries:[{text:'late'}]});
assert.equal(bounded.entries.length,300);
bounded.chatToken='reopened';
bounded.onMessage({t:'chat',token:'reopened',reset:true,entries:[{text:'new'}]});
assert.equal(bounded.entries[0].text,'new');
bounded.onMessage({t:'chat',token:'reopened',entries:[{text:'x'.repeat(3<<20)}]});
assert.equal(bounded.entries.length,0,'oversized content evicted');
console.log('phone hidden/suspended views, late tokens and bounded conversation content passed');
