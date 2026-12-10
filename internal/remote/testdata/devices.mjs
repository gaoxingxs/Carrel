import assert from "node:assert/strict";
import { DeviceDirectory, DIRECTORY_KEY, MAX_HANDOFF, deviceEndpoint, deviceIdentity, encodeDirectory, decodeDirectory, pairingLink } from "../web/devices.js";
import { b64url } from "../web/noise.js";

class Storage {
  values = new Map();
  writes = [];
  getItem(key) { return this.values.get(key) ?? null; }
  setItem(key, value) { this.writes.push(key); this.values.set(key, value); }
}
const key = n => b64url(Uint8Array.from({ length: 32 }, (_, i) => (n + i) % 256));
const target = n => ({ endpoint: `http://device-${n}.local:9763`, name: `设备 ${n}`, key: key(n), lastUsed: 0 });
const error = code => e => e.code === code;
assert.equal(deviceIdentity(key(1)).length, 64);
assert.equal(deviceEndpoint("HTTPS://EXAMPLE.COM:443/"), "https://example.com");
assert.equal(deviceEndpoint("http://[::1]:9763"), "http://[::1]:9763");
for (const raw of ["javascript:alert(1)", "file:///C:/private", "https://user:pass@example.com", "https://@example.com", "https://example.com?token=x", "https://example.com#secret", "https://example.com/..", "https://example.com/a", "http://host:0", "http://host:", "http://host:65536", "http://examp\nle.com", "http://%65xample.com", "http://example.com\\evil", "//example.com"]) {
  assert.throws(() => deviceEndpoint(raw), error("deviceAddress"), raw);
}
const a = target(1), b = target(2), storeA = new Storage(), storeB = new Storage();
storeA.setItem("carrel.device", "PRIVATE_A");
storeB.setItem("carrel.device", "PRIVATE_B");
const da = new DeviceDirectory(storeA, a.endpoint);
assert.equal(storeA.getItem("carrel.device"), "PRIVATE_A");
da.confirm(a.key, a.name);
assert.equal(da.entries.length, 1);
const parsed = pairingLink(`${b.endpoint}/#k=${b.key}&c=012345`);
assert.equal(parsed.code, "012345");
const ab = da.navigation({ ...parsed.target, private: "SECRET", token: "TOKEN", draft: "DRAFT", operation: { action: "stop" } }, parsed.code);
assert.ok(ab.startsWith(b.endpoint + "/#"));
assert.equal(new URL(ab).search, "");
const publicOnly = JSON.stringify(decodeDirectory(new URL(ab).hash.match(/d=([^&]*)/)[1]));
for (const secret of ["PRIVATE_A", "PRIVATE_B", "SECRET", "TOKEN", "DRAFT", "012345", "operation"]) assert.ok(!publicOnly.includes(secret), secret);
const db = new DeviceDirectory(storeB, b.endpoint);
const accepted = db.receive(new URL(ab).hash);
assert.deepEqual(accepted, { key: b.key, code: "012345", endpoint: b.endpoint });
assert.equal(db.entries.length, 2);
assert.equal(storeB.getItem("carrel.device"), "PRIVATE_B", "origin private key never copied");
db.confirm(accepted.key, b.name);
const ba = db.navigation(db.entries.find(e => e.key === a.key));
assert.ok(!new URL(ba).hash.includes("c="), "codes are single-navigation data");
da.receive(new URL(ba).hash);
assert.equal(da.entries.length, 2, "A → B → A retains choices");
assert.equal(storeA.getItem("carrel.device"), "PRIVATE_A");
const reopenB = new DeviceDirectory(storeB, b.endpoint);
assert.equal(reopenB.receive("").key, b.key, "B opens directly without A");

const snapshot = storeA.getItem(DIRECTORY_KEY);
const collision = { ...target(3), endpoint: a.endpoint };
assert.throws(() => da.receive("#d=" + encodeDirectory([collision])), error("deviceIdentityChanged"));
assert.throws(() => da.receive(`#k=${collision.key}&c=123456`), error("deviceIdentityChanged"));
assert.equal(storeA.getItem(DIRECTORY_KEY), snapshot, "conflict keeps every saved record");
const imported = { ...a, endpoint: "http://unverified.local", name: "renamed" };
da.receive("#d=" + encodeDirectory([imported]));
assert.equal(da.entries.find(e => e.key === a.key).endpoint, a.endpoint, "handoff cannot silently replace a pinned address");

assert.equal(decodeDirectory(encodeDirectory(Array.from({ length: 32 }, (_, i) => target(i)))).length, 32);
assert.throws(() => encodeDirectory(Array.from({ length: 33 }, (_, i) => target(i))), error("deviceDirectoryFull"));
assert.throws(() => decodeDirectory("a".repeat(MAX_HANDOFF + 1)), error("deviceDirectoryTooLarge"));
assert.throws(() => encodeDirectory(Array.from({ length: 32 }, (_, i) => ({ ...target(i), name: "测".repeat(128) }))), error("deviceDirectoryTooLarge"));
assert.throws(() => da.receive("#k=" + a.key + "&k=" + b.key), error("deviceDirectoryInvalid"));
assert.throws(() => da.receive("#c=123456"), error("devicePairingLink"));
assert.throws(() => pairingLink(`${b.endpoint}/#k=${b.key}&c=wrong`), error("devicePairingLink"));
assert.throws(() => deviceIdentity("a".repeat(43)), error("deviceKey"));
assert.throws(() => decodeDirectory(b64url(new TextEncoder().encode('{"v":2,"entries":[]}'))), error("deviceDirectoryInvalid"));
assert.throws(() => encodeDirectory([a, a]), error("deviceDirectoryInvalid"));
const damaged = new Storage();
damaged.setItem(DIRECTORY_KEY, "broken");
assert.throws(() => new DeviceDirectory(damaged, a.endpoint), error("deviceDirectoryInvalid"));
assert.equal(damaged.getItem(DIRECTORY_KEY), "broken");
const full = new DeviceDirectory(new Storage(), a.endpoint);
full.storage.setItem = () => { throw Error("quota"); };
assert.throws(() => full.confirm(a.key, a.name), error("deviceStorage"));
assert.equal(full.entries.length, 0, "failed storage write never pretends to remember a device");

const hostedOrigin = "https://carrel-web.pages.dev";
const parsedHosted = pairingLink(`${hostedOrigin}/#e=${encodeURIComponent(b.endpoint)}&k=${b.key}&c=654321`);
assert.equal(parsedHosted.target.endpoint, b.endpoint);
assert.equal(parsedHosted.target.key, b.key);
assert.equal(parsedHosted.code, "654321");

const hostedStore = new Storage();
const hosted = new DeviceDirectory(hostedStore, hostedOrigin);
const recvHosted = hosted.receive(`#e=${encodeURIComponent(a.endpoint)}&k=${a.key}&c=111222`);
assert.equal(recvHosted.endpoint, a.endpoint);
assert.equal(recvHosted.key, a.key);
hosted.confirm(a.key, "Desk A", a.endpoint);
hosted.confirm(b.key, "Desk B", b.endpoint);
assert.equal(hosted.entries.length, 2);
assert.equal(hosted.current().id, deviceIdentity(b.key), "active device tracks the most recently confirmed host");
hosted.setActive(deviceIdentity(a.key));
assert.equal(new DeviceDirectory(hostedStore, hostedOrigin).current().id, deviceIdentity(a.key), "active device persists across reloads");

console.log("mobile directories: migration, origin isolation, handoff, trust conflicts, bounds and secret exclusion passed");
