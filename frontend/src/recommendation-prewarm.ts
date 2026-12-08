import { useEffect } from 'react';
import { ensureProfile } from './api';
import { playbackCodec } from './codec-capability';
import { sessionID } from './session-id';
import { recommendationCandidates } from './warm-candidates.ts';
import type { WarmCandidate } from './warm-candidates.ts';

export const warmSessionID = sessionID;

export async function updatePrewarm(
  session: string,
  quality: string,
  items: WarmCandidate[],
  paused = false,
  signal?: AbortSignal,
) {
  await ensureProfile();
  if (signal?.aborted) return;
  const response = await fetch('/api/prewarm', {
    method: 'POST',
    signal,
    keepalive: paused,
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({
      session,
      quality,
      codec: await playbackCodec(),
      items: items.slice(0, 50),
      paused,
    }),
  });
  if (!response.ok) throw new Error('预热暂不可用');
}

export function useRecommendationPrewarm(ids: string[], quality: string, enabled: boolean) {
  const signature = ids.join(',');
  useEffect(() => {
    const session = warmSessionID();
    const controller = new AbortController();
    const start = Date.now();
    const visible = new Set<string>();
    const near = new Set<string>();
    const dwellTimers = new Map<string, number>();
    const observed = new WeakSet<Element>();
    let focus = '';
    let confirmedFocus = '';
    let focusTimer = 0;
    let last = '';
    let sent = 0;

    const send = (forceHeartbeat = false) => {
      const connection = (navigator as Navigator & { connection?: { saveData?: boolean; effectiveType?: string } })
        .connection;
      const paused = !enabled || document.hidden || !!connection?.saveData || connection?.effectiveType === '2g';
      const now = Date.now();
      const items = paused
        ? []
        : recommendationCandidates(
            signature.split(',').filter(Boolean),
            visible,
            near,
            confirmedFocus,
            now - start > 8000 ? 50 : 30,
          );
      const state = JSON.stringify({ items, paused });
      if (!forceHeartbeat && state === last && now - sent < 20000) return;
      last = state;
      sent = now;
      void updatePrewarm(session, quality, items, paused, controller.signal).catch(() => {});
    };

    const visibleObserver = new IntersectionObserver(
      entries => {
        for (const entry of entries) {
          const id = (entry.target as HTMLElement).dataset.dramaId;
          if (!id) continue;
          if (entry.isIntersecting) {
            if (!visible.has(id) && !dwellTimers.has(id)) {
              const timer = window.setTimeout(() => {
                dwellTimers.delete(id);
                visible.add(id);
                send();
              }, 1000);
              dwellTimers.set(id, timer);
            }
          } else {
            const timer = dwellTimers.get(id);
            if (timer !== undefined) {
              clearTimeout(timer);
              dwellTimers.delete(id);
            }
            if (visible.delete(id)) send();
          }
        }
      },
      { rootMargin: '0px' },
    );

    const nearObserver = new IntersectionObserver(
      entries => {
        let changed = false;
        for (const entry of entries) {
          const id = (entry.target as HTMLElement).dataset.dramaId;
          if (!id) continue;
          if (entry.isIntersecting) {
            if (!near.has(id)) {
              near.add(id);
              changed = true;
            }
          } else if (near.delete(id)) {
            changed = true;
          }
        }
        if (changed) send();
      },
      { rootMargin: '200% 0px' },
    );

    const observeCards = () => {
      for (const el of document.querySelectorAll<HTMLElement>('[data-drama-id]')) {
        if (observed.has(el)) continue;
        observed.add(el);
        visibleObserver.observe(el);
        nearObserver.observe(el);
      }
    };

    const mutationObserver = new MutationObserver(observeCards);
    mutationObserver.observe(document.body, { childList: true, subtree: true });
    observeCards();

    const updateFocus = (id: string) => {
      if (id === focus) return;
      focus = id;
      clearTimeout(focusTimer);
      if (!id) {
        if (confirmedFocus) {
          confirmedFocus = '';
          send();
        }
        return;
      }
      focusTimer = window.setTimeout(() => {
        if (focus === id && confirmedFocus !== id) {
          confirmedFocus = id;
          send();
        }
      }, 800);
    };

    const cardID = (target: EventTarget | null) =>
      target instanceof Element ? target.closest<HTMLElement>('[data-drama-id]')?.dataset.dramaId || '' : '';
    const onEnter = (e: Event) => updateFocus(cardID(e.target));
    const onLeave = (e: MouseEvent | FocusEvent) => {
      if (!cardID(e.relatedTarget)) updateFocus('');
    };
    const onVisibility = () => send();

    document.addEventListener('pointerover', onEnter, true);
    document.addEventListener('focusin', onEnter, true);
    document.addEventListener('pointerout', onLeave, true);
    document.addEventListener('focusout', onLeave, true);
    document.addEventListener('visibilitychange', onVisibility);

    send();
    const expandTimer = window.setTimeout(() => send(), 8100);
    const heartbeat = window.setInterval(() => send(true), 20000);

    return () => {
      clearTimeout(expandTimer);
      clearTimeout(focusTimer);
      clearInterval(heartbeat);
      for (const timer of dwellTimers.values()) clearTimeout(timer);
      dwellTimers.clear();
      visibleObserver.disconnect();
      nearObserver.disconnect();
      mutationObserver.disconnect();
      document.removeEventListener('pointerover', onEnter, true);
      document.removeEventListener('focusin', onEnter, true);
      document.removeEventListener('pointerout', onLeave, true);
      document.removeEventListener('focusout', onLeave, true);
      document.removeEventListener('visibilitychange', onVisibility);
      controller.abort();
      void updatePrewarm(session, quality, [], true).catch(() => {});
    };
  }, [signature, quality, enabled]);
}

export function useDetailPrewarm(id: string, episode: number, quality: string) {
  useEffect(() => {
    const session = warmSessionID();
    const controller = new AbortController();
    const send = () => {
      if (!document.hidden) {
        void updatePrewarm(session, quality, [{ id, episode, priority: 2, seconds: 12 }], false, controller.signal).catch(
          () => {},
        );
      }
    };
    const timer = window.setTimeout(send, 800);
    const heartbeat = window.setInterval(send, 20000);
    return () => {
      clearTimeout(timer);
      clearInterval(heartbeat);
      controller.abort();
      void updatePrewarm(session, quality, [], true).catch(() => {});
    };
  }, [id, episode, quality]);
}
