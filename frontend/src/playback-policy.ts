export function bufferAhead(video: HTMLVideoElement): number {
  for (let i = 0; i < video.buffered.length; i++) {
    if (video.buffered.start(i) <= video.currentTime + 0.1 && video.buffered.end(i) > video.currentTime) {
      return video.buffered.end(i) - video.currentTime;
    }
  }
  return 0;
}

export function startupTarget(duration: number, remaining: number): number {
  const total = Number.isFinite(duration) && duration > 0 ? duration : 48;
  const left = Number.isFinite(remaining) ? remaining : 12;
  return Math.max(0, Math.min(12, Math.max(2, total / 4), left));
}

export function reportPlayback(event: string, detail = '', status = 0, elapsedMs = 0) {
  void fetch('/api/playback-events', {
    method: 'POST',
    keepalive: true,
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({
      event,
      detail: detail.slice(0, 96),
      status,
      elapsedMs: Math.max(0, Math.round(elapsedMs)),
    }),
  }).catch(() => {});
}

// Eight seconds of watch time is the low watermark; resume at sixteen.
// Keep the resume target below the main buffer goal at higher playback rates.
export function preloadResumeTarget(speed: number): number {
  return Math.min(16, 32 / Math.max(0.25, speed));
}

export type StartupNetwork = {
  speed: number;
  elapsedMs: number;
  growthRate: number;
  increments: number;
};

// Keep the established runway unless repeated observations show sustained
// download capacity well above consumption. This never changes server readiness.
export function measuredStartupTarget(duration: number, remaining: number, n: StartupNetwork): number {
  const speed = Number.isFinite(n.speed) ? Math.max(0.25, n.speed) : 1;
  const conservative = Math.min(
    Number.isFinite(remaining) ? remaining : 30,
    30,
    startupTarget(duration, remaining) * Math.max(1, speed),
  );
  if (n.elapsedMs < 1000 || n.increments < 2 || !Number.isFinite(n.growthRate) || n.growthRate < speed * 1.6) {
    return conservative;
  }
  return Math.min(conservative, Math.max(4, 4 * speed));
}

export class StartupProbe {
  private firstAt: number | undefined;
  private initial = 0;
  private last = 0;
  private increments = 0;

  observe(now: number, buffered: number, speed: number): StartupNetwork {
    if (buffered + 0.25 < this.last) {
      this.firstAt = undefined;
      this.increments = 0;
    }
    // The first appended segment may already have finished downloading before
    // loadedmetadata. Treat it as a baseline, never as zero-time throughput.
    if (this.firstAt === undefined) {
      this.last = buffered;
      if (buffered > 0) {
        this.firstAt = now;
        this.initial = buffered;
        this.increments = 0;
      }
      return { speed, elapsedMs: 0, growthRate: 0, increments: 0 };
    }
    if (buffered > this.last + 0.25) this.increments++;
    this.last = buffered;
    const elapsedMs = Math.max(0, now - this.firstAt);
    return {
      speed,
      elapsedMs,
      growthRate: elapsedMs > 0 ? (buffered - this.initial) / (elapsedMs / 1000) : 0,
      increments: this.increments,
    };
  }
}
