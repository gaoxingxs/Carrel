import assert from 'node:assert/strict';
import { Detail } from '../web/detail.js';
import { KeyboardViewport } from '../web/terminal-viewport.js';
import { Terminal, onUserData } from '../web/xterm.js';

// A delayed xterm write must finish before the next server grid is applied.
// This also covers the initial output waiting for xterm's lazy import.
const rendered = [];
let finishWrite;
const term = {
  cols: 120,
  write(data, done) {
    finishWrite = () => { rendered.push([this.cols, [...data]]); done(); };
  },
  resize(cols) { this.cols = cols; },
};
const detail = Object.assign(Object.create(Detail.prototype), {
  term, termQueue: [], termWriting: false, fit() {},
});
detail.queueTerm(new Uint8Array([1]));
detail.queueTerm({cols: 40, rows: 30});
detail.queueTerm(new Uint8Array([2]));
detail.queueTerm({cols: 80, rows: 15});
assert.equal(term.cols, 120);
finishWrite();
assert.equal(term.cols, 40);
finishWrite();
assert.equal(term.cols, 80);
assert.deepEqual(rendered, [[120, [1]], [40, [2]]]);
assert.deepEqual(detail.termSize, {cols: 80, rows: 15});

// A callback from a disposed terminal must not drain its replacement.
detail.queueTerm(new Uint8Array([3]));
detail.term = {write() { throw Error('old write reached the new terminal'); }};
detail.termQueue = [new Uint8Array([4])];
detail.termWriting = true;
finishWrite();
assert.equal(detail.termQueue.length, 1);
assert.equal(detail.termWriting, true);
console.log('terminal output/resize ordering passed');

// The first keyboard animation frame must not shrink the shared PTY, nor
// may Chrome's resizes-content shrinkage erase the unobstructed baseline.
const keyboard = new KeyboardViewport();
const frame = { width: 390, height: 670, viewportHeight: 844, layoutHeight: 844, coarse: true, focused: false };
assert.equal(keyboard.measure(frame), 670);
for (const viewportHeight of [830, 720, 480]) {
  assert.equal(keyboard.measure({ ...frame, focused: true, viewportHeight, layoutHeight: viewportHeight, height: viewportHeight - 174 }), 670);
  assert.equal(keyboard.held, true);
}
assert.equal(keyboard.measure({ ...frame, height: 656, viewportHeight: 830, layoutHeight: 830 }), 670);
assert.equal(keyboard.measure(frame), 670);
assert.equal(keyboard.held, false);
assert.equal(keyboard.measure({ ...frame, width: 844, height: 230, viewportHeight: 390, layoutHeight: 390 }), 230);
assert.equal(keyboard.measure({ ...frame, width: 844, height: 180, viewportHeight: 340, layoutHeight: 340 }), 180);

// Real xterm parser replies must not be forwarded as a person's typing.
// This also locks down the one internal hook in the pinned xterm adapter.
const actual = new Terminal({ cols: 80, rows: 24 });
const sent = [];
const observer = onUserData(actual, data => sent.push(data));
actual.input('中文', true);
actual.input('\x1b[I', false);
await new Promise(resolve => actual.write('\x1b[6n\x1b[c', resolve));
assert.deepEqual(sent, ['中文']);
observer.dispose();
actual.dispose();
console.log('keyboard grid and user/automatic input distinction passed');
