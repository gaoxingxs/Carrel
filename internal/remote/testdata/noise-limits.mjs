import assert from "node:assert/strict";
import { Reader, sealMessage } from "../web/noise.js";

// Keep the transport framing, using a transparent cipher to exercise malformed
// decrypted payloads that a regular encoder would never produce.
const cipher = { seal: (_, b) => b, open: (_, b) => b };
const reader = new Reader(cipher);
const data = new Uint8Array(8 << 20).fill(42);
let message;
for (const frame of sealMessage(cipher, data)) message = reader.add(frame);
assert.deepEqual(message, data);
assert.equal(reader.bytes, 0);
assert.equal(reader.parts.length, 0);
assert.throws(() => {
  for (const frame of sealMessage(cipher, new Uint8Array((8 << 20) + 1))) reader.add(frame);
}, /oversized/);
assert.equal(reader.bytes, 0);
assert.equal(reader.parts.length, 0);
for (let i = 0; i < 512; i++) assert.equal(reader.add(new Uint8Array([1])), null);
assert.throws(() => reader.add(new Uint8Array([1])), /oversized/);
assert.throws(() => reader.add(new Uint8Array([2])), /invalid/);
assert.throws(() => reader.add(new Uint8Array(0)), /invalid/);
assert.throws(() => reader.add(new Uint8Array(65536)), /oversized/);
assert.deepEqual(reader.add(new Uint8Array([0, 7])), new Uint8Array([7]));
console.log("Noise framing and reassembly bounds passed");
