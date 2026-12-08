import { useEffect, useRef, useState } from 'react';
import type { ReactNode } from 'react';

export function VirtualGrid({ children }: { children: ReactNode[] }) {
  const root = useRef<HTMLDivElement>(null);
  const grid = useRef<HTMLDivElement>(null);
  const [range, setRange] = useState({ start: 0, end: 48, top: 0, height: 0 });

  useEffect(() => {
    let frame = 0;
    const measure = () => {
      cancelAnimationFrame(frame);
      frame = requestAnimationFrame(() => {
        const host = root.current;
        const inner = grid.current;
        if (!host || !inner || host.clientWidth <= 0) return;
        const style = getComputedStyle(inner);
        const cols = Math.max(1, style.gridTemplateColumns.split(' ').filter(Boolean).length);
        const gap = parseFloat(style.columnGap) || 20;
        const rowGap = parseFloat(style.rowGap) || 30;
        const cardWidth = Math.max(1, (host.clientWidth - gap * (cols - 1)) / cols);
        const step = Math.max(1, cardWidth * 1.5 + 55 + 3 + 18 + rowGap);
        const rows = Math.ceil(children.length / cols);
        const offset = Math.max(0, -host.getBoundingClientRect().top);
        const startRow = Math.max(0, Math.floor(offset / step) - 3);
        const endRow = Math.min(rows, Math.ceil((offset + window.innerHeight) / step) + 3);
        setRange({
          start: startRow * cols,
          end: endRow * cols,
          top: startRow * step,
          height: Math.max(0, rows * step - rowGap),
        });
      });
    };
    const observer = new ResizeObserver(measure);
    if (root.current) observer.observe(root.current);
    window.addEventListener('scroll', measure, { passive: true });
    measure();
    return () => {
      observer.disconnect();
      window.removeEventListener('scroll', measure);
      cancelAnimationFrame(frame);
    };
  }, [children.length]);

  return (
    <div ref={root} className="virtual-grid" style={range.height ? { height: range.height } : undefined}>
      <div
        ref={grid}
        className="poster-grid"
        style={range.height ? { position: 'absolute', top: range.top, width: '100%' } : undefined}
      >
        {children.slice(range.start, range.end)}
      </div>
    </div>
  );
}
