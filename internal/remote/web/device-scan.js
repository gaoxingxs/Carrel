import { pairingLink } from "./devices.js";

let decoder;
async function qrDecoder() {
  if (!decoder) decoder = import("./qr.js").catch(error => { decoder = null; throw error; });
  return (await decoder).decodeQR;
}

export async function decodePairingPixels(pixels, width, height) {
  if (!Number.isInteger(width) || !Number.isInteger(height) || width < 1 || height < 1 || width * height > 1280 * 1280 || pixels.length !== width * height * 4) throw Error("deviceImageInvalid");
  const decode = await qrDecoder();
  const result = decode(pixels, width, height, { inversionAttempts: "attemptBoth" });
  if (!result) return null;
  // Even a successfully decoded QR is only data until it is a valid link.
  const { target, code } = pairingLink(result.data);
  return target.endpoint + "/#" + new URLSearchParams({ k: target.key, c: code });
}

export class DeviceScanner {
  constructor(video, found, failed) {
    this.video = video;
    this.found = found;
    this.failed = failed;
    this.generation = 0;
    this.stream = null;
    this.timer = null;
  }

  stop() {
    this.generation++;
    clearTimeout(this.timer);
    for (const track of this.stream?.getTracks() || []) track.stop();
    this.stream = null;
    this.video.srcObject = null;
    this.video.hidden = true;
  }

  async pixels(source, width, height, limit) {
    if (!width || !height || width * height > 100_000_000) throw Error("deviceImageInvalid");
    const scale = Math.min(1, limit / Math.max(width, height));
    const canvas = document.createElement("canvas");
    canvas.width = Math.max(1, Math.round(width * scale));
    canvas.height = Math.max(1, Math.round(height * scale));
    const ctx = canvas.getContext("2d", { willReadFrequently: true });
    ctx.drawImage(source, 0, 0, canvas.width, canvas.height);
    const image = ctx.getImageData(0, 0, canvas.width, canvas.height);
    try { return await decodePairingPixels(image.data, image.width, image.height); }
    finally { canvas.width = canvas.height = 0; }
  }

  async camera() {
    this.stop();
    const generation = this.generation;
    try {
      if (!globalThis.isSecureContext || !navigator.mediaDevices?.getUserMedia) throw Error("deviceCameraUnavailable");
      const stream = await navigator.mediaDevices.getUserMedia({ audio: false, video: { facingMode: { ideal: "environment" }, width: { ideal: 720 }, height: { ideal: 720 } } });
      if (generation !== this.generation) { for (const track of stream.getTracks()) track.stop(); return; }
      this.stream = stream;
      this.video.srcObject = stream;
      this.video.hidden = false;
      await this.video.play();
      if (generation !== this.generation) return;
      const scan = async () => {
        if (generation !== this.generation) return;
        try {
          if (this.video.readyState >= 2) {
            const link = await this.pixels(this.video, this.video.videoWidth, this.video.videoHeight, 720);
            if (generation !== this.generation) return;
            if (link) { this.stop(); this.found(link); return; }
          }
        } catch (error) {
          if (generation !== this.generation) return;
          this.stop();
          this.failed(error);
          return;
        }
        this.timer = setTimeout(scan, 250);
      };
      await scan();
    } catch (error) {
      if (generation !== this.generation) return;
      this.stop();
      this.failed(error);
    }
  }

  async image(file) {
    this.stop();
    const generation = this.generation;
    let bitmap;
    try {
      if (!file || file.size > 10 << 20 || !["image/png", "image/jpeg", "image/webp", "image/gif"].includes(file.type)) throw Error("deviceImageInvalid");
      bitmap = await createImageBitmap(file);
      if (generation !== this.generation) return;
      const link = await this.pixels(bitmap, bitmap.width, bitmap.height, 1280);
      if (generation !== this.generation) return;
      if (!link) throw Error("deviceQRMissing");
      this.found(link);
    } catch (error) {
      if (generation === this.generation) this.failed(error);
    } finally { bitmap?.close(); }
  }
}
