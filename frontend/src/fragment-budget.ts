/** Compressed bytes currently retained by MSE, rather than a raw-byte cache.
 * One in-flight fragment can cross the watermark before loading is suspended. */
export class FragmentBudget {
  private fragments = new Map<string, { start: number; end: number; bytes: number }>();

  add(id: string, start: number, end: number, bytes: number) {
    if (Number.isFinite(start) && end > start && bytes > 0) {
      this.fragments.set(id, { start, end, bytes });
    }
  }

  retained(ranges: { length: number; start: (i: number) => number; end: (i: number) => number }) {
    let total = 0;
    for (const [id, frag] of this.fragments) {
      let present = false;
      for (let i = 0; i < ranges.length; i++) {
        if (ranges.end(i) > frag.start + 0.01 && ranges.start(i) < frag.end - 0.01) {
          present = true;
          break;
        }
      }
      if (present) total += frag.bytes;
      else this.fragments.delete(id);
    }
    return total;
  }
}
