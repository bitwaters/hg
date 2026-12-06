import { useEffect, useRef, useState } from 'react';
import type { ReactNode } from 'react';
import { Icon } from './icons';

export function Carousel({ label, children, kind = 'poster' }: { label: string; children: ReactNode; kind?: 'poster' | 'continue' }) {
  const track = useRef<HTMLDivElement>(null);
  const [edges, setEdges] = useState({ previous: false, next: false, overflow: false });
  useEffect(() => {
    const element = track.current!;
    const measure = () => setEdges({ previous: element.scrollLeft > 3, next: element.scrollLeft + element.clientWidth < element.scrollWidth - 3, overflow: element.scrollWidth > element.clientWidth + 3 });
    const observer = new ResizeObserver(measure); observer.observe(element);
    element.addEventListener('scroll', measure, { passive: true }); measure();
    return () => { observer.disconnect(); element.removeEventListener('scroll', measure); };
  }, [children]);
  function move(direction: number) {
    const element = track.current;
    if (element) element.scrollBy({ left: direction * element.clientWidth * 0.85, behavior: window.matchMedia('(prefers-reduced-motion: reduce)').matches ? 'instant' : 'smooth' });
  }
  return <div className={`carousel ${edges.previous ? 'has-previous' : ''} ${edges.next ? 'has-next' : ''}`} role="region" aria-label={label}>
    <div ref={track} className={kind === 'poster' ? 'poster-row' : 'continue-row'}>{children}</div>
    {edges.overflow && <><button className="carousel-nav previous" disabled={!edges.previous} aria-label={`向左浏览${label}`} onClick={() => move(-1)}><Icon name="chevron" size={24} /></button><button className="carousel-nav next" disabled={!edges.next} aria-label={`向右浏览${label}`} onClick={() => move(1)}><Icon name="chevron" size={24} /></button></>}
  </div>;
}
