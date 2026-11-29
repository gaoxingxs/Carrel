import assert from 'node:assert/strict';
import { ViewState } from '../web/view-state.js';
import { submitDraft, receiveSubmission } from '../web/submission.js';
class Storage {
  data = new Map();
  get length() { return this.data.size; }
  key(i) { return [...this.data.keys()][i]; }
  getItem(k) { return this.data.get(k) ?? null; }
  setItem(k, v) { this.data.set(k, v); }
  removeItem(k) { this.data.delete(k); }
}
const storage = new Storage();
const keyA = 'A'.repeat(43), keyB = 'B'.repeat(43);
const a = new ViewState(storage, keyA), b = new ViewState(storage, keyB);
const draft = a.draft('same-session');
draft.text = '未发送的中文草稿\n第二行';
a.saveDraft('same-session', draft);
a.saveView({ view: 'projects', project: 'p', agent: 'same-session', tab: 'chat', scroll: 400 });
a.saveSession('same-session', { tab: 'chat', scroll: 400 });
assert.equal(b.draft('same-session').text, '');
assert.equal(new ViewState(storage, keyA).draft('same-session').text, draft.text);
assert.equal(new ViewState(storage, keyA).view().agent, 'same-session');
assert.equal(new ViewState(storage, keyA).session('same-session').scroll, 400);
// Two tabs changing different sessions keep both drafts, even from stale readers.
const other = new ViewState(storage, keyA);
const otherDraft = other.draft('second');
otherDraft.text = 'other tab';
other.saveDraft('second', otherDraft);
a.saveDraft('same-session', draft);
assert.equal(new ViewState(storage, keyA).draft('second').text, 'other tab');
const sent = [];
const persist = () => a.saveDraft('same-session', draft);
assert.equal(submitDraft(draft, m => {
  assert.equal(new ViewState(storage, keyA).draft('same-session').pending.token, m.token, 'persist BEFORE send');
  sent.push(m);
}, 'same-session', persist), true);
const restored = new ViewState(storage, keyA).draft('same-session');
assert.equal(restored.pending.token, sent[0].token);
assert.equal(submitDraft(restored, m => sent.push(m), 'same-session'), false);
receiveSubmission(restored, { token: sent[0].token, state: 'unknown' });
a.saveDraft('same-session', restored);
assert.equal(new ViewState(storage, keyA).draft('same-session').pending.state, 'unknown');
assert.equal(sent.length, 1, 'navigation/reload never replays a message');
receiveSubmission(restored, { token: sent[0].token, state: 'sent' });
a.saveDraft('same-session', restored);
assert.equal(new ViewState(storage, keyA).draft('same-session').text, '');
const blocked = { text: 'keep', pending: null, error: '' };
assert.equal(submitDraft(blocked, () => { throw Error('must not send'); }, 's', () => { throw Error('quota'); }), false);
assert.equal(blocked.text, 'keep');
assert.equal(blocked.pending, null);
assert.equal(blocked.error, 'deviceStateFailed');
// No executable parameters or terminal input is stored with view metadata.
a.saveView({ agent: 'a', action: 'stop', data: '\r', command: 'shell', key: '1' });
assert.deepEqual(a.view(), { view: 'agents', project: null, agent: 'a', tab: 'chat', scroll: null });
const corrupt = new ViewState(storage, keyB);
storage.setItem(corrupt.prefix + 'draft.x', '{bad');
assert.throws(() => corrupt.draft('x'), /deviceStateFailed/);
for (let i = 0; i < 255; i++) a.saveDraft('capacity-' + i, { text: 'retain', pending: null });
assert.throws(() => a.saveDraft('overflow', { text: 'no eviction' }), /deviceStateFailed/);
assert.equal(new ViewState(storage, keyA).draft('second').text, 'other tab');
console.log('host/session isolation, reload, write-before-send, quota, malformed data and no replay passed');
