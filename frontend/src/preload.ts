export type PreloadConditions = {
  elapsed: number;
  paused: boolean;
  hidden: boolean;
  saveData: boolean;
  slow: boolean;
  buffered: number;
  remaining: number;
  speed: number;
  estimate: number;
};

export function shouldPreload(c: PreloadConditions): boolean {
  if (c.paused || c.hidden || c.saveData || c.slow || c.elapsed < 3 || !Number.isFinite(c.remaining) || c.remaining <= 0) {
    return false;
  }
  const speed = Math.max(0.25, c.speed);
  const actualRemaining = c.remaining / speed;
  // Start early once the current episode has a safe buffer. At high speed or near the end, allow smaller buffers.
  return (
    c.buffered >= Math.min(Math.max(4, 8 * speed), c.remaining) ||
    (actualRemaining <= c.estimate + 8 && c.buffered >= Math.min(3 * speed, c.remaining))
  );
}

export function preparationEstimate(samples: number[]): number {
  if (!samples.length) return 45;
  const ordered = samples.slice(-12).sort((a, b) => a - b);
  return Math.max(3, Math.min(100, ordered[Math.ceil(ordered.length * 0.9) - 1] + 5));
}
