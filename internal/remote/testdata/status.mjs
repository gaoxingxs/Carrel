import assert from 'node:assert/strict';
import { agentState } from '../web/status.js';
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
const node = () => ({dataset: {}, classList: {add() {}, remove() {}}});
const detail = Object.assign(Object.create(Detail.prototype), {
  id: 'a1', words: {ended: 'Ended'}, dot: node(), nameEl: node(), statusEl: node(), element: node(), composer: node(),
  send(m) { if (!connected) return false; messages.push(m); return true; },
  resumeTerm() {},
});
const agent = {id: 'a1', name: 'Agent', state: 'done', group: 0, statusId: '1'};
detail.update(agent, 'on');
assert.equal(messages.length, 0, 'no acknowledgement before opening the detail');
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
connected = false;
detail.update({...agent, statusId: '3'}, 'on');
assert.equal(messages.length, 0);
connected = true;
detail.reopen();
assert.deepEqual(messages.splice(0), [{t: 'open', id: 'a1'}, {t: 'seen', id: 'a1', statusId: '3'}]);
detail.update({...agent, statusId: '4', seen: true}, 'on');
assert.equal(messages.length, 0, 'desktop already saw this status');
assert.equal(detail.element.dataset.state, 'idle');
detail.closed = true;
detail.update({...agent, statusId: '5'}, 'on');
assert.equal(messages.length, 0);
detail.update(null, 'on');
assert.equal(detail.element.dataset.state, 'idle', 'ended agent retained an active marker');
console.log('phone status marks and visible-detail acknowledgement passed');
