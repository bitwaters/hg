import { useEffect, useRef, useState } from 'react';
import Artplayer from 'artplayer';
import { getJSON, preparePlayback } from './api';
import { disableHEVC } from './codec-capability';
import { addProgress, nextEpisode, resumePosition } from './library';
import { bufferAhead, measuredStartupTarget, preloadResumeTarget, reportPlayback, StartupProbe } from './playback-policy';
import { PlaybackSession } from './playback-session';
import { PlayerSlot } from './player-slot';
import { preparationEstimate, shouldPreload } from './preload';
import { warmSessionID } from './recommendation-prewarm';
import { canStandby } from './streaming';
import type { Detail, Drama, Library, Playback, PreparationProgress } from './types';

type NextJob = {
  promise?: Promise<Playback>;
  key: string;
  controller: AbortController;
  result?: Playback;
  slot?: PlayerSlot;
  failed?: boolean;
  serverSafe?: boolean;
};

export function usePlaybackController({
  initial,
  initialEpisode,
  library,
  updateLibrary,
  onClose,
  onEpisodeChange,
}: {
  initial: Drama;
  initialEpisode: number;
  library: Library;
  updateLibrary: (fn: (old: Library) => Library) => void;
  onClose: () => void;
  onEpisodeChange?: (episode: number) => void;
}) {
  const [detail, setDetail] = useState<Detail | null>(() =>
    'episodes' in initial && Array.isArray(initial.episodes) ? (initial as Detail) : null,
  );
  const [episode, setEpisode] = useState(initialEpisode);
  const [presented, setPresented] = useState(false);
  const [media, setMedia] = useState('');
  const [mediaEpisode, setMediaEpisode] = useState(0);
  const [loadVersion, setLoadVersion] = useState(0);
  const [quality, setQuality] = useState(library.quality || 'best');
  const [qualities, setQualities] = useState<string[]>([]);
  const [actualQuality, setActualQuality] = useState('');
  const [qualityNotice, setQualityNotice] = useState('');
  const [preloadStatus, setPreloadStatus] = useState('');
  const [preloadEnabled, setPreloadEnabled] = useState(library.preload !== false);
  const hevcURLs = useRef(new Set<string>());
  const [error, setError] = useState('');
  const [preparing, setPreparing] = useState(false);
  const [progress, setProgress] = useState<PreparationProgress>({ stage: 'queued' });
  const [elapsed, setElapsed] = useState(0);
  const [retry, setRetry] = useState(0);
  const [detailRetry, setDetailRetry] = useState(0);
  const [status, setStatus] = useState('正在读取剧集信息…');
  const [page, setPage] = useState(Math.floor((initialEpisode - 1) / 40));

  const container = useRef<HTMLDivElement>(null);
  const artRef = useRef<Artplayer | null>(null);
  const activeSlot = useRef<PlayerSlot | null>(null);
  const retiringSlot = useRef<PlayerSlot | null>(null);
  const adoptSlot = useRef<PlayerSlot | null>(null);
  const prefetch = useRef<NextJob | null>(null);

  const leaseID = useRef(warmSessionID());
  const session = useRef<PlaybackSession | null>(null);
  const serverSafety = useRef(new Map<string, boolean>());
  const durationRef = useRef(0);
  const requestID = useRef(0);
  const failed = useRef(false);
  const fallback = useRef(false);
  const saveRef = useRef<() => void>(() => {});
  const reevalPreloadRef = useRef<() => void>(() => {});
  const estimate = useRef(45);
  const samples = useRef<number[]>([]);

  const libraryRef = useRef(library);
  libraryRef.current = library;
  const detailRef = useRef(detail);
  detailRef.current = detail;
  const updateRef = useRef(updateLibrary);
  updateRef.current = updateLibrary;
  const closeRef = useRef(onClose);
  closeRef.current = onClose;
  const episodeChangeRef = useRef(onEpisodeChange);
  episodeChangeRef.current = onEpisodeChange;
  const episodeSyncedRef = useRef(initialEpisode);

  useEffect(() => {
    if (episode !== episodeSyncedRef.current) {
      episodeSyncedRef.current = episode;
      episodeChangeRef.current?.(episode);
    }
  }, [episode]);

  const qualityAction = useRef<(q: string) => void>(() => {});
  const restoreFocus = useRef<HTMLElement | null>(null);
  const backButton = useRef<HTMLButtonElement>(null);
  const preloadRef = useRef(preloadEnabled);
  preloadRef.current = preloadEnabled;
  const selectAction = useRef<(n: number) => void>(() => {});
  const preparingRef = useRef(preparing);
  preparingRef.current = preparing;
  const watchState = useRef({ episode, quality, enabled: preloadEnabled });
  watchState.current = { episode, quality, enabled: preloadEnabled };
  const switchPosition = useRef<{ episode: number; seconds: number; paused: boolean } | null>(null);
  const retryAt = useRef(0);
  const failures = useRef(0);
  const openedAt = useRef(Date.now());
  const closed = useRef(false);
  const measurement = useRef({ at: 0, kind: 'start', preparationMs: 0, warm: false, sent: true });

  session.current ??= new PlaybackSession(leaseID.current);

  const cancelPrefetch = () => {
    const job = prefetch.current;
    prefetch.current = null;
    job?.controller.abort();
    job?.slot?.stop();
    if (job?.result?.mediaUrl && job.result.mediaUrl !== activeSlot.current?.url) {
      serverSafety.current.delete(job.result.mediaUrl);
    }
    setPreloadStatus('');
    if (job) void renewSession().catch(() => {});
  };

  const renewSession = async (releaseSession = false) => {
    if (closed.current && !releaseSession) return;
    const s = watchState.current;
    const v = activeSlot.current?.video;
    const n = nextEpisode(detailRef.current?.episodes || [], s.episode);
    const job = prefetch.current;
    const currentURL = activeSlot.current?.url || '';
    const result = await session.current!.update(
      {
        series: initial.id,
        quality: s.quality,
        episode: s.episode,
        next: s.enabled && job ? n?.number || 0 : 0,
        media: currentURL,
        nextMedia: job?.result?.mediaUrl || '',
        bufferSeconds: v ? bufferAhead(v) : 0,
        speed: v?.playbackRate || 1,
        playing: !!v && !v.paused,
      },
      releaseSession,
    );
    if (result.current && activeSlot.current?.url === currentURL) {
      serverSafety.current.set(currentURL, result.current.startupSafe);
    }
    if (result.next && prefetch.current === job && job) {
      job.serverSafe = result.next.startupSafe;
      if (job.result?.mediaUrl) serverSafety.current.set(job.result.mediaUrl, result.next.startupSafe);
    }
  };

  function closePlayer() {
    saveRef.current();
    closeRef.current();
  }

  useEffect(() => {
    fallback.current = false;
    failures.current = 0;
    retryAt.current = 0;
  }, [initial.id, episode, quality]);

  useEffect(() => {
    const old = document.body.style.overflow;
    restoreFocus.current = document.activeElement as HTMLElement;
    document.body.style.overflow = 'hidden';
    backButton.current?.focus();

    const key = (e: KeyboardEvent) => {
      const root = container.current;
      const v = artRef.current?.video;
      if (e.key === 'Escape') {
        if (root?.classList.contains('watch-media-fullscreen')) {
          root.classList.remove('watch-media-fullscreen');
          return;
        }
        if (!document.fullscreenElement) {
          saveRef.current();
          closeRef.current();
        }
        return;
      }
      const target = e.target as HTMLElement;
      if (v && !['INPUT', 'TEXTAREA', 'SELECT', 'BUTTON'].includes(target.tagName) && !target.isContentEditable) {
        if (e.code === 'Space') {
          e.preventDefault();
          if (v.paused) void v.play().catch(() => {});
          else v.pause();
        }
        if (e.code === 'ArrowRight' || e.code === 'ArrowLeft') {
          e.preventDefault();
          const maxTime = Number.isFinite(v.duration) ? v.duration : durationRef.current;
          v.currentTime = Math.max(0, Math.min(maxTime, v.currentTime + (e.code === 'ArrowRight' ? 5 : -5)));
        }
        if (e.code === 'ArrowUp' || e.code === 'ArrowDown') {
          e.preventDefault();
          v.muted = false;
          v.volume = Math.max(0, Math.min(1, Math.round((v.volume + (e.code === 'ArrowUp' ? 0.1 : -0.1)) * 100) / 100));
        }
        if (e.code === 'KeyM' && !e.ctrlKey && !e.metaKey && !e.altKey) {
          e.preventDefault();
          v.muted = !v.muted;
        }
        if (e.code === 'KeyF' && !e.ctrlKey && !e.metaKey && !e.altKey) {
          e.preventDefault();
          if (document.fullscreenElement) void document.exitFullscreen();
          else void root?.requestFullscreen().catch(() => {});
        }
        if (e.code === 'KeyN' && !e.ctrlKey && !e.metaKey && !e.altKey && !preparingRef.current) {
          const n = nextEpisode(detailRef.current?.episodes || [], watchState.current.episode);
          if (n) {
            e.preventDefault();
            selectAction.current(n.number);
          }
        }
      }
      if (e.key === 'Tab') {
        const nodes = Array.from(
          document.querySelectorAll<HTMLElement>(
            '.watch-view button:not(:disabled), .watch-view input:not(:disabled), .watch-view select, .watch-view [tabindex="0"]',
          ),
        ).filter(el => el.offsetParent !== null && !el.closest('[inert]'));
        const first = nodes[0];
        const last = nodes[nodes.length - 1];
        if (e.shiftKey && document.activeElement === first) {
          e.preventDefault();
          last?.focus();
        } else if (!e.shiftKey && document.activeElement === last) {
          e.preventDefault();
          first?.focus();
        }
      }
    };

    document.addEventListener('keydown', key);
    return () => {
      document.body.style.overflow = old;
      document.removeEventListener('keydown', key);
      restoreFocus.current?.focus();
    };
  }, []);

  useEffect(() => {
    if ('episodes' in initial && Array.isArray(initial.episodes) && detailRetry === 0) return;
    const c = new AbortController();
    getJSON<Detail>(`/api/series?id=${initial.id}`, c.signal)
      .then(setDetail)
      .catch(e => {
        if (!c.signal.aborted) setError(e.message);
      });
    return () => c.abort();
  }, [initial.id, detailRetry]);

  useEffect(() => {
    if (!detail) return;
    const c = new AbortController();
    const current = ++requestID.current;
    const started = Date.now();
    const oldEpisode = mediaEpisode;
    const previous = activeSlot.current?.video;
    if (previous && oldEpisode === episode && !switchPosition.current) {
      switchPosition.current = { episode, seconds: previous.currentTime, paused: previous.paused };
    }
    previous?.pause();
    activeSlot.current?.freeze();
    artRef.current = null;
    setError('');
    failed.current = false;

    const selected = detail.episodes.find(e => e.number === episode);
    if (!selected || selected.state !== 'listed') {
      setError('当前接口没有开放这一集，请选择其他可播放集数。');
      setPreparing(false);
      return;
    }

    setPreparing(true);
    setStatus(`正在准备第 ${episode} 集…`);
    setElapsed(0);
    setProgress({ stage: 'queued' });
    measurement.current = {
      at: started,
      kind: oldEpisode === episode ? 'quality' : oldEpisode === episode - 1 ? 'next' : oldEpisode ? 'jump' : 'start',
      preparationMs: 0,
      warm: false,
      sent: false,
    };

    const target = `${detail.id}/${episode}/${quality}`;
    if (prefetch.current?.key !== target) cancelPrefetch();
    const job = prefetch.current;
    // Official access was already validated for this browser. Keep its exact
    // video/MediaSource, even when it still needs a little more buffering.
    let prepared = job?.result && job.slot && !job.slot.failed ? job : undefined;
    let acceptedURL = '';

    const accept = (result: Playback, preview = false) => {
      if (c.signal.aborted || current !== requestID.current || !result.mediaUrl) return;
      serverSafety.current.set(result.mediaUrl, prepared ? prepared.serverSafe !== false : result.startupSafe !== false);
      if (result.outputCodec === 'hevc') hevcURLs.current.add(result.mediaUrl);
      if (acceptedURL === result.mediaUrl) return;
      acceptedURL = result.mediaUrl;
      const old = activeSlot.current?.video;
      if (old && oldEpisode === episode && !switchPosition.current) {
        switchPosition.current = { episode, seconds: old.currentTime, paused: old.paused };
      }
      if (prepared) {
        adoptSlot.current = prepared.slot!;
        prefetch.current = null;
        setPreloadStatus('');
      }
      measurement.current.preparationMs = Date.now() - started;
      measurement.current.warm = !!prepared || !!result.cacheHit;
      durationRef.current = result.durationSeconds || 0;
      setMediaEpisode(episode);
      setMedia(result.mediaUrl);
      setLoadVersion(v => v + 1);
      setQualities(result.qualities || []);
      setActualQuality(result.quality || quality);
      setQualityNotice(result.qualityFallback ? `本集没有 ${quality}，已使用 ${result.quality}` : '');
      if (preview) setStatus('正在缓冲，即将播放…');
    };

    const foreground = () =>
      preparePlayback(
        `/api/inspect?mode=guest&input=${detail.id}&episode=${episode}&quality=${encodeURIComponent(quality)}&watch=${leaseID.current}${fallback.current ? '&delivery=mp4' : ''}`,
        c.signal,
        p => {
          if (!c.signal.aborted) {
            setProgress(p);
            if (p.media) accept(p.media, true);
          }
        },
      );

    const request = prepared
      ? Promise.resolve(prepared.result!)
      : job?.result && !job.slot
        ? Promise.resolve(job.result)
        : job?.promise
          ? job.promise
              .then(result => {
                if (job.slot && !job.slot.failed) prepared = job;
                return result;
              })
              .catch(() => {
                if (c.signal.aborted) throw new DOMException('取消', 'AbortError');
                return foreground();
              })
          : foreground();

    request
      .then(result => {
        if (c.signal.aborted || current !== requestID.current) return;
        if (!result.mediaUrl || result.state !== 'media_ready') {
          throw new Error(result.guest?.message || '暂时无法准备这一集，请稍后重试。');
        }
        accept(result);
        if (job && !job.slot && prefetch.current === job) {
          prefetch.current = null;
          setPreloadStatus('');
        }
        if (result.preparationMs && result.preparationMs > 500) {
          samples.current = [...samples.current, result.preparationMs / 1000].slice(-12);
          estimate.current = preparationEstimate(samples.current);
        }
      })
      .catch(e => {
        if (!c.signal.aborted && current === requestID.current) {
          setError(e.message);
          setStatus('播放准备失败');
        }
      })
      .finally(() => {
        if (!c.signal.aborted && current === requestID.current) setPreparing(false);
      });

    return () => c.abort();
  }, [detail, episode, retry, quality]);

  useEffect(() => {
    if (error || (presented && !preparing)) return;
    const timer = setInterval(
      () => setElapsed(Math.floor((Date.now() - (measurement.current.at || openedAt.current)) / 1000)),
      1000,
    );
    return () => clearInterval(timer);
  }, [presented, preparing, error]);

  useEffect(() => {
    const renew = () => {
      void renewSession().catch(() => {});
    };
    const timer = setInterval(renew, 5000);
    renew();
    const hide = () => {
      if (document.hidden) {
        cancelPrefetch();
        renew();
      }
    };
    const leave = () => {
      saveRef.current();
      closed.current = true;
      void renewSession(true).catch(() => {});
    };
    const restore = (e: PageTransitionEvent) => {
      closed.current = false;
      renew();
      if (e.persisted) setRetry(n => n + 1);
    };
    document.addEventListener('visibilitychange', hide);
    window.addEventListener('pagehide', leave);
    window.addEventListener('pageshow', restore);
    return () => {
      clearInterval(timer);
      document.removeEventListener('visibilitychange', hide);
      window.removeEventListener('pagehide', leave);
      window.removeEventListener('pageshow', restore);
    };
  }, [detail, episode, media, preloadEnabled]);

  useEffect(() => {
    closed.current = false;
    return () => {
      closed.current = true;
      const job = prefetch.current;
      prefetch.current = null;
      void renewSession(true).catch(() => {});
      job?.controller.abort();
      for (const slot of new Set([activeSlot.current, retiringSlot.current, adoptSlot.current, job?.slot])) {
        slot?.stop();
      }
    };
  }, []);

  useEffect(() => {
    if (!media || mediaEpisode !== episode || !container.current) return;
    let recovering = false;
    let old = activeSlot.current;
    if (retiringSlot.current && retiringSlot.current !== old) {
      old?.stop();
      old = retiringSlot.current;
      activeSlot.current = old;
      retiringSlot.current = null;
    }
    const wasPaused = switchPosition.current?.episode === episode && switchPosition.current.paused;
    // There are at most two slots: discard stale standby before manual loads.
    const adopted = adoptSlot.current;
    adoptSlot.current = null;
    const slot = adopted || new PlayerSlot(container.current, media, false, () => {});
    slot.host.dataset.episode = String(episode);
    retiringSlot.current = old;
    activeSlot.current = slot;
    artRef.current = slot.art;

    const art = slot.art;
    const video = slot.video;
    video.volume = old?.video.volume ?? 0.8;
    video.muted = old?.video.muted ?? false;
    video.playbackRate = libraryRef.current.speed;
    slot.stream.promote();

    let disposed = false;
    let lastSave = 0;
    let pauseTimer = 0;
    let stableAt = 0;
    let stalledAt = 0;
    let hasPlayed = false;
    let startPending = false;
    let revealed = false;
    let frameID = 0;
    let startupTimer = 0;
    const startupProbe = new StartupProbe();

    const save = (completed = false) => {
      const duration = durationRef.current || video.duration;
      if (!Number.isFinite(duration) || duration < 1 || !Number.isFinite(video.currentTime)) return;
      const d = detailRef.current || initial;
      updateRef.current(state =>
        addProgress(state, {
          drama: {
            id: d.id,
            title: d.title,
            cover: d.cover,
            description: d.description,
            episodeCount: d.episodeCount,
            contentType: d.contentType,
            tags: d.tags,
            seasonIndex: d.seasonIndex,
          },
          episode,
          seconds: video.currentTime,
          duration,
          updatedAt: Date.now(),
          completed,
        }),
      );
    };

    const reveal = () => {
      if (disposed || revealed) return;
      revealed = true;
      const sample = measurement.current;
      if (!sample.sent) {
        sample.sent = true;
        void fetch('/api/playback-metrics', {
          method: 'POST',
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify({
            kind: sample.kind,
            firstFrameMs: Date.now() - sample.at,
            preparationMs: sample.preparationMs,
            warm: sample.warm,
          }),
        }).catch(() => {});
      }
      setPresented(true);
      const transferFocus = !!old?.host.contains(document.activeElement);
      slot.reveal();
      if (transferFocus) {
        slot.host.tabIndex = -1;
        slot.host.focus({ preventScroll: true });
      }
      if (old && old !== slot) {
        if (document.pictureInPictureElement === old.video) {
          void document
            .exitPictureInPicture()
            .then(() => video.requestPictureInPicture())
            .catch(() => {});
        }
        old.video.pause();
        old.stop();
        if (old.url !== slot.url) serverSafety.current.delete(old.url);
      }
      retiringSlot.current = null;
    };

    const firstFrame = () => {
      if (revealed || disposed || (!wasPaused && (startPending || serverSafety.current.get(media) === false))) return;
      if (typeof video.requestVideoFrameCallback === 'function') {
        if (!frameID) {
          frameID = video.requestVideoFrameCallback(() => {
            frameID = 0;
            reveal();
          });
        }
      } else if (video.readyState >= 2) {
        reveal();
      }
    };

    const bufferedStart = () => {
      if (!startPending || serverSafety.current.get(media) === false) return;
      const duration = durationRef.current || video.duration;
      const buffered = bufferAhead(video);
      const network = startupProbe.observe(performance.now(), buffered, video.playbackRate);
      const need = media.endsWith('.m3u8')
        ? measuredStartupTarget(duration, Math.max(0, duration - video.currentTime), network)
        : 0;
      if (buffered + 0.1 < need && !video.ended) return;
      startPending = false;
      clearInterval(startupTimer);
      firstFrame();
      void art.play().catch(() => {
        reveal();
        setStatus('视频已就绪，点击播放开始观看');
      });
    };

    const metadata = () => {
      const duration = durationRef.current || video.duration;
      const previous = libraryRef.current.history.find(r => r.drama.id === initial.id);
      const switching = switchPosition.current?.episode === episode;
      const position = switching
        ? Math.min(switchPosition.current!.seconds, Math.max(0, duration - 0.1))
        : adopted
          ? 0
          : resumePosition(previous, episode, duration);
      if (Math.abs(video.currentTime - position) > 0.1) video.currentTime = position;
      switchPosition.current = null;
      video.playbackRate = libraryRef.current.speed;
      clearInterval(startupTimer);
      if (!wasPaused) {
        startPending = true;
        setStatus('正在缓冲，即将播放…');
        startupTimer = window.setInterval(bufferedStart, 200);
        bufferedStart();
      } else {
        firstFrame();
        if (video.readyState >= 2) reveal();
      }
    };

    saveRef.current = () => save(video.ended);

    const playing = () => {
      hasPlayed = true;
      stableAt = performance.now();
      firstFrame();
      if (stalledAt) {
        reportPlayback('stall-end', '', 0, Date.now() - stalledAt);
        stalledAt = 0;
      }
      clearTimeout(pauseTimer);
      setStatus(`正在播放 · 第 ${episode} 集`);
    };

    const pause = () => {
      stableAt = 0;
      if (stalledAt) {
        reportPlayback('stall-end', '', 0, Date.now() - stalledAt);
        stalledAt = 0;
      }
      clearTimeout(pauseTimer);
      pauseTimer = window.setTimeout(cancelPrefetch, 30000);
      save();
      if (!video.ended && !failed.current) setStatus('已暂停');
    };

    const waiting = () => {
      stableAt = 0;
      if (hasPlayed && !video.paused && !stalledAt) {
        stalledAt = Date.now();
        reportPlayback('stall-start');
      }
    };

    const updateNext = () => {
      if (disposed || !revealed) return;
      const buffered = bufferAhead(video);
      const remaining = Math.max(0, (durationRef.current || video.duration) - video.currentTime);
      const speed = video.playbackRate;
      const job = prefetch.current;
      if (job?.slot) {
        // Hysteresis preserves the standby MediaSource while yielding network to
        // the current episode. A final short tail counts as fully buffered.
        const safe = buffered / speed >= preloadResumeTarget(speed) || buffered + 0.2 >= remaining;
        const low = buffered / speed < 8 && buffered + 0.2 < remaining;
        if (low) job.slot.stream.setLoading(false);
        else if (safe && !job.slot.checkReady(speed, job.result?.durationSeconds)) job.slot.stream.setLoading(true);
        if (job.serverSafe !== false && job.slot.checkReady(speed, job.result?.durationSeconds)) {
          job.slot.stream.setLoading(false);
          setPreloadStatus('下一集已就绪');
        }
      }

      const next = nextEpisode(detailRef.current?.episodes || [], episode);
      const connection = (navigator as Navigator & { connection?: { saveData?: boolean; effectiveType?: string } })
        .connection;
      if (
        !next ||
        !preloadRef.current ||
        prefetch.current ||
        retiringSlot.current ||
        Date.now() < retryAt.current ||
        failures.current >= 3 ||
        !shouldPreload({
          elapsed: stableAt ? (performance.now() - stableAt) / 1000 : 0,
          paused: video.paused,
          hidden: document.hidden,
          saveData: !!connection?.saveData,
          slow: connection?.effectiveType === '2g',
          buffered,
          remaining,
          speed,
          estimate: estimate.current,
        })
      ) {
        return;
      }

      const controller = new AbortController();
      const task: NextJob = { key: `${initial.id}/${next.number}/${quality}`, controller };
      prefetch.current = task;
      setPreloadStatus('正在准备下一集');

      const attachNext = (result: Playback) => {
        if (controller.signal.aborted || prefetch.current !== task || !result.mediaUrl) return;
        if (result.outputCodec === 'hevc') hevcURLs.current.add(result.mediaUrl);
        task.serverSafe = result.startupSafe !== false;
        serverSafety.current.set(result.mediaUrl, task.serverSafe);
        task.result = result;
        if (!task.slot && canStandby(result.mediaUrl)) {
          task.slot = new PlayerSlot(container.current!, result.mediaUrl, true, (message, kind) => {
            if (prefetch.current === task) {
              if (result.outputCodec === 'hevc' && kind !== 'network') disableHEVC();
              cancelPrefetch();
              failures.current++;
              retryAt.current = Date.now() + Math.min(30000, 1000 * 2 ** failures.current);
              setPreloadStatus(`下一集准备中断：${message}`);
            }
          });
          task.slot.host.dataset.episode = String(next.number);
          const currentBuffered = bufferAhead(video);
          const currentRemaining = Math.max(0, (durationRef.current || video.duration) - video.currentTime);
          if (
            currentBuffered / video.playbackRate < preloadResumeTarget(video.playbackRate) &&
            currentBuffered + 0.2 < currentRemaining
          ) {
            task.slot.stream.setLoading(false);
          }
        }
        setPreloadStatus(task.slot ? '正在缓冲下一集' : '下一集服务器已准备');
      };

      task.promise = renewSession()
        .then(() =>
          preparePlayback(
            `/api/inspect?mode=guest&input=${initial.id}&episode=${next.number}&quality=${encodeURIComponent(quality)}&prefetch=1&watch=${leaseID.current}`,
            controller.signal,
            p => {
              if (p.media) attachNext(p.media);
            },
          ),
        )
        .then(result => {
          if (controller.signal.aborted || prefetch.current !== task) {
            throw new DOMException('请求已取消', 'AbortError');
          }
          if (result.state !== 'media_ready' || !result.mediaUrl) throw new Error('下一集准备失败');
          attachNext(result);
          void renewSession().catch(() => {});
          return result;
        })
        .catch(() => {
          if (prefetch.current === task) {
            const wasAborted = controller.signal.aborted;
            cancelPrefetch();
            if (!wasAborted) {
              failures.current++;
              retryAt.current = Date.now() + Math.min(30000, 1000 * 2 ** failures.current);
              setPreloadStatus('下一集将重新准备');
            }
          }
          throw new Error('下一集准备失败');
        });
      void task.promise.catch(() => {});
    };

    const timeupdate = () => {
      if (Date.now() - lastSave > 5000 && !video.ended) {
        lastSave = Date.now();
        save();
      }
      updateNext();
    };

    const ended = () => {
      save(true);
      setStatus('本集已看完');
      const n = nextEpisode(detailRef.current?.episodes || [], episode);
      if (libraryRef.current.autoplay && n) {
        setEpisode(n.number);
        setPage(Math.floor((n.number - 1) / 40));
      }
    };

    reevalPreloadRef.current = updateNext;

    const mediaError = () => {
      video.pause();
      failed.current = true;
      setError('视频加载失败，请重新准备这一集。');
      setStatus('视频加载失败');
    };

    slot.onError = (message, kind) => {
      if (disposed || recovering) return;
      if (kind === 'network') {
        mediaError();
        setError(
          /HTTP (401|403)/.test(message)
            ? '访问验证已失效，请重新准备这一集。'
            : /HTTP 404/.test(message)
              ? '播放缓存已更新，请重新准备这一集。'
              : /HTTP (429|503|507)/.test(message)
                ? '服务器暂时繁忙，请稍后重试。'
                : '网络连接中断，请恢复连接后重试。',
        );
        return;
      }
      if (/HTTP (429|503|507)/.test(message)) {
        mediaError();
        setError('服务器正在排队或空间不足，请稍后重试。');
        return;
      }
      if (hevcURLs.current.has(media)) {
        recovering = true;
        disableHEVC();
        hevcURLs.current.delete(media);
        reportPlayback('codec-fallback');
        switchPosition.current = { episode, seconds: video.currentTime, paused: presented && video.paused };
        cancelPrefetch();
        video.pause();
        setStatus('正在切换兼容播放…');
        setRetry(n => n + 1);
        return;
      }
      if (media.endsWith('.m3u8') && !fallback.current) {
        recovering = true;
        fallback.current = true;
        reportPlayback('mp4-fallback');
        switchPosition.current = { episode, seconds: video.currentTime, paused: false };
        cancelPrefetch();
        video.pause();
        setStatus('正在准备备用播放方式…');
        setRetry(n => n + 1);
        return;
      }
      mediaError();
      setError(message);
    };

    const ratechange = () => updateRef.current(state => ({ ...state, speed: video.playbackRate }));
    const unload = () => save(video.ended);
    const events: Record<string, EventListener> = {
      loadedmetadata: metadata,
      playing,
      pause,
      waiting,
      seeking: () => {
        stableAt = 0;
        prefetch.current?.slot?.stream.setLoading(false);
      },
      seeked: () => {
        if (!video.paused) stableAt = performance.now();
      },
      progress: bufferedStart,
      canplay: bufferedStart,
      loadeddata: () => {
        if (wasPaused) reveal();
        else firstFrame();
      },
      timeupdate,
      ratechange,
      ended,
      error: () => {
        if (hevcURLs.current.has(media)) {
          slot.onError('视频解码失败', video.error?.code === 2 ? 'network' : 'decode');
        } else if (!recovering) {
          mediaError();
        }
      },
    };

    for (const [name, fn] of Object.entries(events)) video.addEventListener(name, fn);
    window.addEventListener('pagehide', unload);
    const tick = setInterval(updateNext, 500);
    if (video.readyState >= 1) metadata();

    return () => {
      disposed = true;
      clearInterval(startupTimer);
      clearInterval(tick);
      clearTimeout(pauseTimer);
      if (frameID && typeof video.cancelVideoFrameCallback === 'function') video.cancelVideoFrameCallback(frameID);
      if (stalledAt) reportPlayback('stall-end', '', 0, Date.now() - stalledAt);
      save(video.ended);
      saveRef.current = () => {};
      reevalPreloadRef.current = () => {};
      for (const [name, fn] of Object.entries(events)) video.removeEventListener(name, fn);
      window.removeEventListener('pagehide', unload);
      slot.onError = () => {};
    };
  }, [media, mediaEpisode, episode, loadVersion, initial.id]);

  qualityAction.current = q => {
    if (q === quality && q === actualQuality) return;
    saveRef.current();
    const v = activeSlot.current?.video;
    if (v) switchPosition.current = { episode, seconds: v.currentTime, paused: v.paused };
    cancelPrefetch();
    setQuality(q);
    updateLibrary(old => ({ ...old, quality: q }));
  };

  useEffect(() => {
    const art = artRef.current;
    if (!art || !qualities.length) return;
    const options = {
      name: 'definition',
      position: 'right' as const,
      html: preparing ? '准备中…' : (actualQuality || quality).toUpperCase(),
      selector: [
        { html: '最高画质', value: 'best', default: quality === 'best' },
        ...qualities.map(q => ({ html: q.toUpperCase(), value: q, default: q === quality })),
      ],
      onSelect: (item: { value?: string | number }) => {
        if (item.value) qualityAction.current(String(item.value));
      },
    };
    if (art.controls.definition) art.controls.update(options);
    else art.controls.add(options);
  }, [media, loadVersion, qualities, actualQuality, quality, preparing]);

  const next = nextEpisode(detail?.episodes || [], episode);
  const saved = library.favorites.some(d => d.id === initial.id);
  const title = detail?.title || initial.title;

  const retryPlayback = () => {
    const v = activeSlot.current?.video;
    if (v) switchPosition.current = { episode, seconds: v.currentTime, paused: false };
    detail ? setRetry(n => n + 1) : setDetailRetry(n => n + 1);
  };

  const togglePreload = (enabled: boolean) => {
    setPreloadEnabled(enabled);
    preloadRef.current = enabled;
    watchState.current.enabled = enabled;
    if (!enabled) {
      cancelPrefetch();
    } else {
      failures.current = 0;
      retryAt.current = 0;
      setPreloadStatus('');
      reevalPreloadRef.current();
    }
    updateLibrary(old => ({ ...old, preload: enabled }));
  };

  const selectEpisode = (n: number) => {
    saveRef.current();
    setEpisode(n);
    setPage(Math.floor((n - 1) / 40));
  };
  selectAction.current = selectEpisode;

  return {
    detail,
    episode,
    presented,
    media,
    error,
    preparing,
    progress,
    elapsed,
    status,
    preloadStatus,
    qualityNotice,
    preloadEnabled,
    page,
    next,
    saved,
    title,
    container,
    backButton,
    closePlayer,
    retryPlayback,
    togglePreload,
    selectEpisode,
    setPage,
  };
}
