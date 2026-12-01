// A connection to Carrel: the handshake, then sealed JSON messages both ways.
import { initiate, sealMessage, Reader } from "./noise.js";
import { textEncoder, textDecoder } from "./dom.js";

const PROLOGUE = textEncoder.encode("carrel-phone/1");
const encode = (o) => textEncoder.encode(JSON.stringify(o));
const decode = (b) => JSON.parse(textDecoder.decode(b));

// Close codes Carrel sends, besides the WebSocket's own.
export const REFUSED = 4401;
export const REMOVED = 4403;
export const SLOW = 4408;
export const STOPPED = 4410;

// connect resolves to { welcome, send, close } once Carrel lets the device
// in. It rejects with err.code set to Carrel's reason ("not_paired",
// "code_wrong", …), or with err.closeCode when the connection ended first:
// 1008 when Carrel could not read the handshake, which another computer's
// key, or Carrel's new one, causes.
export function connect({ url, server, device, hello, onMessage, onClose }) {
  return new Promise((resolve, reject) => {
    const ws = new WebSocket(url);
    ws.binaryType = "arraybuffer";
    const hs = initiate(device, server, PROLOGUE, encode(hello));
    let link = null;
    let settled = false;
    const fail = (err) => {
      if (settled) return;
      settled = true;
      reject(err);
    };
    ws.onopen = () => ws.send(hs.message);
    ws.onmessage = (ev) => {
      const data = new Uint8Array(ev.data);
      if (!link) {
        let answer;
        try {
          answer = hs.finish(data);
        } catch {
          fail(Object.assign(new Error("handshake"), { code: "handshake" }));
          ws.close();
          return;
        }
        const welcome = decode(answer.payload);
        if (welcome.error) {
          fail(Object.assign(new Error(welcome.error), { code: welcome.error }));
          return;
        }
        const reader = new Reader(answer.receive);
        link = {
          welcome,
          send(msg) {
            if (ws.readyState !== WebSocket.OPEN) return false;
            const data = encode(msg);
            if (data.length > (1 << 20) || (ws.bufferedAmount || 0) + data.length > (1 << 20)) {
              ws.close();
              return false;
            }
            for (const chunk of sealMessage(answer.send, data)) ws.send(chunk);
            return true;
          },
          close() {
            ws.close();
          },
          reader,
        };
        settled = true;
        resolve(link);
        return;
      }
      let whole;
      try {
        whole = link.reader.add(data);
      } catch {
        ws.close();
        return;
      }
      // The link goes along: a message may come before the caller's then.
      if (whole && onMessage) onMessage(decode(whole), link);
    };
    ws.onclose = (ev) => {
      if (!settled) fail(Object.assign(new Error("closed"), { closeCode: ev.code }));
      else if (onClose) onClose(ev.code, ev.reason);
    };
    ws.onerror = () => {};
  });
}
