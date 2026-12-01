// Noise_IK_25519_ChaChaPoly_SHA256, the initiator's side, after the Noise
// Protocol Framework (revision 34). Carrel answers with flynn/noise; the
// Go tests run this file against it.
import { x25519, chacha20poly1305, sha256, hmac } from "./crypto.js";

const NAME = "Noise_IK_25519_ChaChaPoly_SHA256";

export function concat(...parts) {
  const out = new Uint8Array(parts.reduce((n, p) => n + p.length, 0));
  let at = 0;
  for (const p of parts) {
    out.set(p, at);
    at += p.length;
  }
  return out;
}

function hkdf(ck, ikm) {
  const temp = hmac(sha256, ck, ikm);
  const one = hmac(sha256, temp, Uint8Array.of(1));
  return [one, hmac(sha256, temp, concat(one, Uint8Array.of(2)))];
}

// Cipher is a CipherState: a key and the count of messages it sealed.
export class Cipher {
  constructor(key) {
    this.key = key;
    this.n = 0;
  }
  nonce() {
    const b = new Uint8Array(12);
    new DataView(b.buffer).setBigUint64(4, BigInt(this.n++), true);
    return b;
  }
  seal(ad, plain) {
    return chacha20poly1305(this.key, this.nonce(), ad).encrypt(plain);
  }
  open(ad, sealed) {
    return chacha20poly1305(this.key, this.nonce(), ad).decrypt(sealed);
  }
}

const NAME_BYTES = new TextEncoder().encode(NAME);

class Symmetric {
  constructor() {
    // The name is 32 bytes, the hash's length: h is the name itself.
    this.h = NAME_BYTES;
    this.ck = this.h;
    this.cipher = null;
  }
  mixHash(data) {
    this.h = sha256(concat(this.h, data));
  }
  mixKey(ikm) {
    const [ck, key] = hkdf(this.ck, ikm);
    this.ck = ck;
    this.cipher = new Cipher(key);
  }
  encryptAndHash(plain) {
    const out = this.cipher ? this.cipher.seal(this.h, plain) : plain;
    this.mixHash(out);
    return out;
  }
  decryptAndHash(sealed) {
    const out = this.cipher ? this.cipher.open(this.h, sealed) : sealed;
    this.mixHash(sealed);
    return out;
  }
  split() {
    return hkdf(this.ck, new Uint8Array(0)).map((k) => new Cipher(k));
  }
}

export function newKey() {
  const secret = x25519.utils.randomSecretKey();
  return { secret, public: x25519.getPublicKey(secret) };
}

export function publicKey(secret) {
  return x25519.getPublicKey(secret);
}

// initiate writes the first message: -> e, es, s, ss, with payload sealed.
// Its finish reads the answer (<- e, ee, se) and returns the answer's
// payload and the two ciphers: send, for messages to Carrel, and receive.
// ephemeral is for tests only.
export function initiate(own, remote, prologue, payload, ephemeral = newKey()) {
  const st = new Symmetric();
  st.mixHash(prologue);
  st.mixHash(remote);
  const e = ephemeral;
  st.mixHash(e.public);
  st.mixKey(x25519.getSharedSecret(e.secret, remote));
  const s = st.encryptAndHash(own.public);
  st.mixKey(x25519.getSharedSecret(own.secret, remote));
  const sealed = st.encryptAndHash(payload);
  return {
    message: concat(e.public, s, sealed),
    finish(answer) {
      if (answer.length < 48) throw new Error("short answer");
      const re = answer.subarray(0, 32);
      st.mixHash(re);
      st.mixKey(x25519.getSharedSecret(e.secret, re));
      st.mixKey(x25519.getSharedSecret(own.secret, re));
      const reply = st.decryptAndHash(answer.subarray(32));
      const [send, receive] = st.split();
      return { payload: reply, send, receive };
    },
  };
}

// Messages go as chunks of at most 65535 bytes sealed, each starting with
// a byte that says whether more of the same message follows.
const CHUNK = 65535 - 16 - 1;

export function sealMessage(cipher, data) {
  const out = [];
  let at = 0;
  do {
    const n = Math.min(CHUNK, data.length - at);
    const plain = new Uint8Array(n + 1);
    plain[0] = at + n < data.length ? 1 : 0;
    plain.set(data.subarray(at, at + n), 1);
    out.push(cipher.seal(new Uint8Array(0), plain));
    at += n;
  } while (at < data.length);
  return out;
}

// Reader puts chunks back together: add returns a whole message, or null.
export class Reader {
  constructor(cipher) {
    this.cipher = cipher;
    this.parts = [];
    this.bytes = 0;
  }
  add(sealed) {
    if (sealed.length > 65535) throw new Error("oversized Noise frame");
    const plain = this.cipher.open(new Uint8Array(0), sealed);
    this.bytes += Math.max(0, plain.length - 1);
    if (!plain.length || plain[0] > 1 || this.bytes > (8 << 20) || this.parts.length >= 512) {
      this.parts = []; this.bytes = 0;
      throw new Error("invalid or oversized Noise message");
    }
    this.parts.push(plain.subarray(1));
    if (plain[0] === 1) return null;
    const whole = concat(...this.parts);
    this.parts = [];
    this.bytes = 0;
    return whole;
  }
}

export function b64url(bytes) {
  let s = "";
  for (const b of bytes) s += String.fromCharCode(b);
  return btoa(s).replace(/\+/g, "-").replace(/\//g, "_").replace(/=+$/, "");
}

export function unb64url(text) {
  const s = atob(text.replace(/-/g, "+").replace(/_/g, "/"));
  return Uint8Array.from(s, (c) => c.charCodeAt(0));
}
