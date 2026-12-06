type Name = 'play' | 'plus' | 'check' | 'search' | 'close' | 'back' | 'next' | 'info' | 'chevron' | 'heart' | 'clock' | 'grid' | 'retry';
const paths: Record<Name, string> = {
  play: 'M8 5l11 7-11 7V5Z', plus: 'M12 5v14M5 12h14', check: 'm5 12 4 4L19 6',
  search: 'm20 20-4.5-4.5M18 10.5a7.5 7.5 0 1 1-15 0 7.5 7.5 0 0 1 15 0',
  close: 'm6 6 12 12M6 18 18 6', back: 'm14 5-7 7 7 7M7 12h14', next: 'm6 5 10 7-10 7V5ZM19 5v14',
  info: 'M12 11v6M12 7h.01M22 12A10 10 0 1 1 2 12a10 10 0 0 1 20 0',
  chevron: 'm9 5 7 7-7 7', heart: 'M20.8 4.6a5.5 5.5 0 0 0-7.8 0L12 5.7l-1.1-1.1a5.5 5.5 0 0 0-7.8 7.8L12 21l8.8-8.6a5.5 5.5 0 0 0 0-7.8Z',
  clock: 'M12 6v6l4 2M22 12A10 10 0 1 1 2 12a10 10 0 0 1 20 0', grid: 'M3 3h7v7H3V3ZM14 3h7v7h-7V3ZM3 14h7v7H3v-7ZM14 14h7v7h-7v-7Z',
  retry: 'M20 7v5h-5M4 17v-5h5M6 6a8 8 0 0 1 13 3M18 18A8 8 0 0 1 5 15',
};
export function Icon({ name, size = 20 }: { name: Name; size?: number }) {
  return <svg width={size} height={size} viewBox="0 0 24 24" fill={name === 'play' ? 'currentColor' : 'none'} stroke="currentColor" strokeWidth="1.7" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true"><path d={paths[name]} /></svg>;
}
