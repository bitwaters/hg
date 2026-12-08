// A conservative capability envelope: HEVC Main 8-bit, at most 1920x1920/60fps.
// Missing APIs (including insecure HTTP contexts) use the compatibility path.
const codec = 'hvc1.1.6.L153.B0';
let capability: Promise<boolean> | undefined;
let blocked = false;

export async function supportsHEVC(): Promise<boolean> {
  if (blocked) return false;
  capability ??= (async () => {
    try {
      const type = `video/mp4; codecs="${codec}"`;
      if (typeof MediaSource === 'undefined' || !MediaSource.isTypeSupported(type) || !navigator.mediaCapabilities?.decodingInfo) {
        return false;
      }
      const result = await navigator.mediaCapabilities.decodingInfo({
        type: 'media-source',
        video: { contentType: type, width: 1920, height: 1920, bitrate: 12000000, framerate: 60 },
      });
      return result.supported && result.smooth;
    } catch {
      return false;
    }
  })();
  return (await capability) && !blocked;
}

export function disableHEVC() {
  blocked = true;
}

export async function playbackCodec() {
  return (await supportsHEVC()) ? 'hevc-main' : 'h264';
}
