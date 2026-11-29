import assert from "node:assert/strict";
import fs from "node:fs/promises";
import { DeviceScanner, decodePairingPixels } from "../web/device-scan.js";

const fixtures = JSON.parse(await fs.readFile(process.argv[2], "utf8"));
for (const f of fixtures) {
  const pixels = new Uint8ClampedArray(Buffer.from(f.pixels, "base64"));
  if (f.valid) assert.equal(await decodePairingPixels(pixels, f.size, f.size), f.text);
  else await assert.rejects(decodePairingPixels(pixels, f.size, f.size));
}
assert.equal(await decodePairingPixels(new Uint8ClampedArray(32 * 32 * 4).fill(255), 32, 32), null);
await assert.rejects(decodePairingPixels(new Uint8ClampedArray(4), 1281, 1280), /deviceImageInvalid/);

const video = { srcObject: null, hidden: true, readyState: 0, play: async () => {} };
const found = [], errors = [];
const scanner = new DeviceScanner(video, x => found.push(x), e => errors.push(e.message));
globalThis.isSecureContext = false;
await scanner.camera();
assert.equal(errors.pop(), "deviceCameraUnavailable");
assert.equal(video.hidden, true);
globalThis.isSecureContext = true;
let mediaResolve, stops = 0;
const stream = { getTracks: () => [{ stop: () => stops++ }] };
Object.defineProperty(globalThis, "navigator", { configurable: true, value: { mediaDevices: { getUserMedia: () => new Promise(resolve => { mediaResolve = resolve; }) } } });
const opening = scanner.camera();
scanner.stop();
mediaResolve(stream);
await opening;
assert.equal(stops, 1, "late camera permission cannot leave the camera on after cancellation");
assert.equal(video.srcObject, null);
navigator.mediaDevices.getUserMedia = async () => stream;
await scanner.camera();
assert.equal(video.srcObject, stream);
scanner.stop();
assert.equal(stops, 2);
assert.equal(video.hidden, true);
assert.equal(found.length, 0);
await scanner.image({ size: (10 << 20) + 1, type: "image/png" });
assert.equal(errors.pop(), "deviceImageInvalid");
await scanner.image({ size: 20, type: "image/svg+xml" });
assert.equal(errors.pop(), "deviceImageInvalid");
let imageResolve, closed = false;
globalThis.createImageBitmap = () => new Promise(resolve => { imageResolve = resolve; });
const importing = scanner.image({ size: 20, type: "image/png" });
scanner.stop();
imageResolve({ close: () => { closed = true; } });
await importing;
assert.equal(closed, true, "late image decode is released after dialog closes");
assert.equal(found.length, 0);
const valid = fixtures[0];
const rgba = new Uint8ClampedArray(Buffer.from(valid.pixels, "base64"));
globalThis.document = { createElement: () => ({
  width: 0, height: 0,
  getContext: () => ({ drawImage() {}, getImageData: () => ({ data: rgba, width: valid.size, height: valid.size }) }),
}) };
globalThis.createImageBitmap = async () => ({ width: valid.size, height: valid.size, close() {} });
await scanner.image({ size: 2000, type: "image/png" });
assert.equal(found.pop(), valid.text, "image import fills the verified link without navigating");
video.readyState = 2;
video.videoWidth = video.videoHeight = valid.size;
await scanner.camera();
assert.equal(found.pop(), valid.text, "a video frame uses the same QR decoder");
assert.equal(video.srcObject, null, "successful scan releases the camera");
const inverted = new Uint8ClampedArray(rgba);
for (let i = 0; i < inverted.length; i++) if (i % 4 !== 3) inverted[i] = 255 - inverted[i];
assert.equal(await decodePairingPixels(inverted, valid.size, valid.size), valid.text);
console.log("QR: real image decode, invalid content, missing code, camera fallback, cancellation and limits passed");
