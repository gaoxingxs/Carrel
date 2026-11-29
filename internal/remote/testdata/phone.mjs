// The page's client under Node, for TestPage: pair with the code, read the
// board, ping, come back by the device's key, then try a wrong server key.
// Prints what it saw as JSON.
import { connect } from "../web/client.js";
import { newKey, unb64url } from "../web/noise.js";
import assert from "node:assert/strict";

const [url, serverKey, code] = process.argv.slice(2);
const server = unb64url(serverKey);
const device = newKey();
const out = {};

const first = await new Promise((resolve, reject) => {
  connect({
    url,
    server,
    device,
    hello: { v: 1, code, label: "node" },
    onMessage(m, link) {
      if (m.t === "board") {
        out.Board = m;
        link.send({ t: "ping" });
      } else if (m.t === "pong") {
        out.Pong = true;
        resolve(link);
      }
    },
  }).then((l) => {
    out.Welcome = l.welcome;
  }, reject);
});
first.close();

const again = await connect({ url, server, device, hello: { v: 1 } });
out.Again = again.welcome;
again.close();

// A slow socket must fail closed before more user input can be queued. Test
// against the real encrypted handshake; only the reported backlog is injected.
const NativeWebSocket = globalThis.WebSocket;
let socket;
globalThis.WebSocket = class extends NativeWebSocket {
  constructor(...args) { super(...args); socket = this; }
};
const slow = await connect({ url, server, device, hello: { v: 1 } });
Object.defineProperty(socket, "bufferedAmount", { get: () => 1 << 20 });
assert.equal(slow.send({ t: "ping" }), false);
assert.notEqual(socket.readyState, NativeWebSocket.OPEN);
const large = await connect({ url, server, device, hello: { v: 1 } });
assert.equal(large.send({ t: "ping", text: "x".repeat(1 << 20) }), false);
assert.notEqual(socket.readyState, NativeWebSocket.OPEN);
globalThis.WebSocket = NativeWebSocket;

try {
  await connect({ url, server: newKey().public, device, hello: { v: 1 } });
  out.Wrong = "let in";
} catch (err) {
  out.Wrong = err.closeCode === 1008 ? "handshake" : String(err.code || err.closeCode);
}

console.log(JSON.stringify(out));
process.exit(0);
