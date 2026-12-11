import { x25519 } from "@noble/curves/ed25519.js";
import { chacha20poly1305 } from "@noble/ciphers/chacha.js";
import { sha256 } from "@noble/hashes/sha2.js";
import { hmac } from "@noble/hashes/hmac.js";

const NAME = "Noise_IK_25519_ChaChaPoly_SHA256";
const NAME_BYTES = new TextEncoder().encode(NAME);
const CHUNK = 65535 - 16 - 1;

export interface KeyPair {
  secret: Uint8Array;
  public: Uint8Array;
}

export function concat(...parts: Uint8Array[]): Uint8Array {
  const out = new Uint8Array(parts.reduce((n, p) => n + p.length, 0));
  let at = 0;
  for (const p of parts) {
    out.set(p, at);
    at += p.length;
  }
  return out;
}

function hkdf(ck: Uint8Array, ikm: Uint8Array): [Uint8Array, Uint8Array] {
  const temp = hmac(sha256, ck, ikm);
  const one = hmac(sha256, temp, Uint8Array.of(1));
  return [one, hmac(sha256, temp, concat(one, Uint8Array.of(2)))];
}

const MAX_NONCE = 0xffffffffffffffffn;

export class Cipher {
  private key: Uint8Array;
  private n = 0n;

  constructor(key: Uint8Array) {
    this.key = key;
  }

  private nonce(n: bigint): Uint8Array {
    if (n >= MAX_NONCE) throw new Error("Noise nonce overflow");
    const b = new Uint8Array(12);
    new DataView(b.buffer).setBigUint64(4, n, true);
    return b;
  }

  seal(ad: Uint8Array, plain: Uint8Array): Uint8Array {
    const out = chacha20poly1305(this.key, this.nonce(this.n), ad).encrypt(plain);
    this.n += 1n;
    return out;
  }

  open(ad: Uint8Array, sealed: Uint8Array): Uint8Array {
    const out = chacha20poly1305(this.key, this.nonce(this.n), ad).decrypt(sealed);
    this.n += 1n;
    return out;
  }
}

class Symmetric {
  private h: Uint8Array = NAME_BYTES;
  private ck: Uint8Array = NAME_BYTES;
  private cipher: Cipher | null = null;

  mixHash(data: Uint8Array) {
    this.h = sha256(concat(this.h, data));
  }

  mixKey(ikm: Uint8Array) {
    const [ck, key] = hkdf(this.ck, ikm);
    this.ck = ck;
    this.cipher = new Cipher(key);
  }

  encryptAndHash(plain: Uint8Array): Uint8Array {
    const out = this.cipher ? this.cipher.seal(this.h, plain) : plain;
    this.mixHash(out);
    return out;
  }

  decryptAndHash(sealed: Uint8Array): Uint8Array {
    const out = this.cipher ? this.cipher.open(this.h, sealed) : sealed;
    this.mixHash(sealed);
    return out;
  }

  split(): [Cipher, Cipher] {
    const [k1, k2] = hkdf(this.ck, new Uint8Array(0));
    return [new Cipher(k1), new Cipher(k2)];
  }
}

export function newKey(): KeyPair {
  const secret = x25519.utils.randomSecretKey();
  return { secret, public: x25519.getPublicKey(secret) };
}

export function publicKey(secret: Uint8Array): Uint8Array {
  return x25519.getPublicKey(secret);
}

export function initiate(
  own: KeyPair,
  remote: Uint8Array,
  prologue: Uint8Array,
  payload: Uint8Array,
  ephemeral: KeyPair = newKey()
) {
  const st = new Symmetric();
  st.mixHash(prologue);
  st.mixHash(remote);
  const e = ephemeral;
  st.mixHash(e.public);
  st.mixKey(x25519.getSharedSecret(e.secret, remote));
  const s = st.encryptAndHash(own.public);
  st.mixKey(x25519.getSharedSecret(own.secret, remote));
  const sealed = st.encryptAndHash(payload);
  let finished = false;
  return {
    message: concat(e.public, s, sealed),
    finish(answer: Uint8Array) {
      if (finished) throw new Error("handshake already finished");
      finished = true;
      try {
        if (answer.length < 48) throw new Error("short answer");
        const re = answer.subarray(0, 32);
        st.mixHash(re);
        st.mixKey(x25519.getSharedSecret(e.secret, re));
        st.mixKey(x25519.getSharedSecret(own.secret, re));
        const reply = st.decryptAndHash(answer.subarray(32));
        const [send, receive] = st.split();
        return { payload: reply, send, receive };
      } finally {
        e.secret.fill(0);
      }
    },
  };
}

export function sealMessage(cipher: Cipher, data: Uint8Array): Uint8Array[] {
  const out: Uint8Array[] = [];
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

export class Reader {
  private cipher: Cipher;
  private parts: Uint8Array[] = [];
  private bytes = 0;

  constructor(cipher: Cipher) {
    this.cipher = cipher;
  }

  add(sealed: Uint8Array): Uint8Array | null {
    if (sealed.length > 65535) throw new Error("oversized Noise frame");
    const plain = this.cipher.open(new Uint8Array(0), sealed);
    this.bytes += Math.max(0, plain.length - 1);
    if (!plain.length || plain[0] > 1 || this.bytes > 8 << 20 || this.parts.length >= 512) {
      this.parts = [];
      this.bytes = 0;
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

export function b64url(bytes: Uint8Array): string {
  let s = "";
  for (const b of bytes) s += String.fromCharCode(b);
  return btoa(s).replace(/\+/g, "-").replace(/\//g, "_").replace(/=+$/, "");
}

export function unb64url(text: string): Uint8Array {
  const s = atob(text.replace(/-/g, "+").replace(/_/g, "/"));
  return Uint8Array.from(s, (c) => c.charCodeAt(0));
}

export function sha256Hex(bytes: Uint8Array): string {
  return [...sha256(bytes)].map((b) => b.toString(16).padStart(2, "0")).join("");
}
