import assert from 'node:assert/strict';
import { Detail } from '../web/detail.js';
import { KeyboardViewport, TerminalTouchScroll } from '../web/terminal-viewport.js';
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

// A suspended view drops queued output, and an old write completion cannot
// drain newly subscribed output even when the xterm object is reused.
const callbacks=[];
const lifecycle=Object.assign(Object.create(Detail.prototype),{
  term:{write(_data,done){callbacks.push(done)}},termQueue:[],termWriting:false,
  fit(){}, saveDraft(){return true},setCtrl(){},send(){return true},
});
lifecycle.queueTerm(new Uint8Array([1]));
lifecycle.queueTerm(new Uint8Array([2]));
lifecycle.suspend();
assert.equal(lifecycle.termQueue.length,0);
lifecycle.queueTerm(new Uint8Array([3]));
lifecycle.queueTerm(new Uint8Array([4]));
callbacks[0]();assert.equal(lifecycle.termQueue.length,1);
callbacks[1]();assert.equal(lifecycle.termQueue.length,0);
let overflow=false;
lifecycle.termWriting=true;lifecycle.failTerm=()=>{overflow=true;lifecycle.suspendTerm()};
for(let i=0;i<257;i++)lifecycle.queueTerm({cols:80,rows:24});
assert(overflow);assert.equal(lifecycle.termQueue.length,0);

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

// Touch scrolling crosses the keyboard-clipped grid and its history without
// typing, refocusing, reversing direction, or retaining a listener on close.
const host = new EventTarget();
let top = 0;
Object.defineProperty(host, 'scrollTop', { get: () => top, set: n => { top = Math.max(0, Math.min(100, n)); } });
const buffer = {type:'normal', baseY:100, viewportY:100};
let selected = false, pans = 0;
const touchTerm = {
  buffer:{active:buffer}, rows:20, options:{disableStdin:false},
  hasSelection:() => selected,
  element:{querySelector:() => ({getBoundingClientRect:() => ({height:400})})},
  scrollLines(n) { buffer.viewportY = Math.max(0, Math.min(buffer.baseY, buffer.viewportY + n)); },
};
const scroll = new TerminalTouchScroll(touchTerm, host, () => pans++);
function touch(type, y, x=50, count=1) {
  const ev = new Event(type, {cancelable:true});
  ev.touches = Array.from({length:count}, (_,i) => ({identifier:i,clientX:x,clientY:y}));
  host.dispatchEvent(ev);
  return ev.defaultPrevented;
}
host.scrollTop = 100;
touch('touchstart',100);
touch('touchmove',160);
assert.equal(host.scrollTop,40);
assert.equal(buffer.viewportY,100);
touch('touchmove',220);
assert.equal(host.scrollTop,0);
assert.equal(buffer.viewportY,99);
touch('touchmove',100);
assert.equal(buffer.viewportY,100);
assert.equal(host.scrollTop,100);
touch('touchend',100);
const click = new Event('click', {cancelable:true});
host.dispatchEvent(click);
assert.equal(click.defaultPrevented,true, 'drag must not open the keyboard');
host.scrollTop = 0;
touchTerm.options.disableStdin = true;
touch('touchstart',100);
for (let y=104;y<=140;y+=4) touch('touchmove',y);
assert.equal(buffer.viewportY,98, 'small moves accumulate even in watch-only mode');
touch('touchend',140);
touch('touchstart',100);
assert.equal(touch('touchmove',101,90),false, 'horizontal drag stays native');
touch('touchstart',100);
assert.equal(touch('touchmove',200,50,2),false, 'pinch stays native');
selected = true;
touch('touchstart',100);
assert.equal(touch('touchmove',200),false, 'selection stays native');
selected = false;
scroll.dispose();
const stopped = pans;
touch('touchstart',100);
touch('touchmove',200);
assert.equal(pans,stopped, 'disposed view retained touch listeners');
console.log('terminal touch history, keyboard clipping, selection and disposal passed');
