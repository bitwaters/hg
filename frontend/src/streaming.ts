import Hls from 'hls.js/light';
import { FragmentBudget } from './fragment-budget';
import { bufferAhead, reportPlayback } from './playback-policy';

export const canStandby = (url: string) => url.endsWith('.m3u8') && Hls.isSupported();
export type StreamFailure = 'network' | 'decode' | 'format';
export type StreamControl = (() => void) & {
  controllable: boolean;
  setLoading: (enabled: boolean) => void;
  promote: () => void;
};

// Each slot owns its MediaSource. No duplicate raw-byte cache can evict the
// standby episode or count the same segments against two memory budgets.
export function attachStream(
  video: HTMLVideoElement,
  url: string,
  onError: (message: string, kind?: StreamFailure) => void,
  warm = false,
): StreamControl {
  let hls: Hls | undefined;
  let dead = false;
  let loading = true;
  let budgetBlocked = false;
  let lastFlush = 0;
  let manifestReady = false;
  const budget = new FragmentBudget();
  let budgetTimer: ReturnType<typeof setInterval> | undefined;
  let recoveryTimer: ReturnType<typeof setTimeout> | undefined;
  let eofTimer: ReturnType<typeof setTimeout> | undefined;
  let eof = false;
  let lastBufferedSN = -1;
  let terminal: { live: boolean; endSN: number; edge: number } | undefined;

  const dispose = (() => {
    dead = true;
    clearTimeout(recoveryTimer);
    clearTimeout(eofTimer);
    clearInterval(budgetTimer);
    hls?.destroy();
    video.removeAttribute('src');
    video.load();
  }) as StreamControl;

  dispose.controllable = canStandby(url);

  // stopLoad also aborts an in-flight initial manifest. startLoad alone cannot
  // recover that state: no levels exist yet. Re-fetch it when demand resumes.
  const resume = () => {
    if (dead || !hls || !loading || budgetBlocked) return;
    if (!manifestReady) hls.loadSource(url);
    else hls.startLoad(-1);
  };

  dispose.setLoading = enabled => {
    if (dead || loading === enabled) return;
    loading = enabled;
    if (enabled) resume();
    else hls?.stopLoad();
  };

  dispose.promote = () => {
    warm = false;
    budgetBlocked = false;
    if (hls) {
      hls.config.maxBufferLength = 45;
      hls.config.maxMaxBufferLength = 60;
      hls.config.maxBufferSize = 64 * 1024 * 1024;
    }
    loading = true;
    resume();
  };

  if (!url.endsWith('.m3u8')) {
    video.src = url;
    return dispose;
  }
  if (!Hls.isSupported() && video.canPlayType('application/vnd.apple.mpegurl')) {
    video.src = url;
    return dispose;
  }
  if (!Hls.isSupported()) {
    onError('当前浏览器不支持分段视频，请使用支持MSE或原生HLS的浏览器', 'format');
    return dispose;
  }

  hls = new Hls({
    autoStartLoad: false,
    manifestLoadingMaxRetry: 2,
    levelLoadingMaxRetry: 2,
    fragLoadingMaxRetry: 2,
    startPosition: 0,
    lowLatencyMode: false,
    liveDurationInfinity: false,
    liveSyncDurationCount: 100000,
    maxBufferLength: warm ? 30 : 45,
    maxMaxBufferLength: warm ? 32 : 60,
    backBufferLength: 10,
    maxBufferSize: (warm ? 24 : 64) * 1024 * 1024,
  });

  const enforceBudget = () => {
    if (dead || !hls) return;
    const bytes = budget.retained(video.buffered);
    const limit = (warm ? 24 : 64) * 1024 * 1024;
    video.dataset.bufferBytes = String(bytes);
    if (bytes >= limit && !budgetBlocked) {
      budgetBlocked = true;
      hls.stopLoad();
    }
    if (budgetBlocked && video.currentTime > 10 && performance.now() - lastFlush > 1000) {
      lastFlush = performance.now();
      hls.trigger(Hls.Events.BUFFER_FLUSHING, { startOffset: 0, endOffset: video.currentTime - 10, type: null });
    }
    if (budgetBlocked && bytes < limit * 0.8) {
      budgetBlocked = false;
      if (loading) resume();
    }
  };

  hls.on(Hls.Events.MANIFEST_PARSED, () => {
    manifestReady = true;
    if (loading && !budgetBlocked) resume();
    else hls?.stopLoad();
  });

  // The final muxed fragment can be classified as partial when AAC and HEVC
  // end timestamps differ slightly. Close MSE after all terminal appends drain,
  // so the decoder releases its last reordered frames and emits native ended.
  const closeTerminal = () => {
    if (dead || eof || !hls || !terminal || terminal.live || lastBufferedSN !== terminal.endSN || !video.buffered.length) {
      return;
    }
    const end = video.buffered.end(video.buffered.length - 1);
    if (end + 0.25 < terminal.edge) return;
    clearTimeout(eofTimer);
    eofTimer = setTimeout(() => {
      if (!dead && !eof && hls && terminal && !terminal.live && lastBufferedSN === terminal.endSN) {
        hls.trigger(Hls.Events.BUFFER_EOS, { type: null });
      }
    }, 250);
  };

  hls.on(Hls.Events.LEVEL_UPDATED, (_, data) => {
    terminal = data.details;
    closeTerminal();
  });

  hls.on(Hls.Events.BUFFER_APPENDING, () => {
    if (eof) {
      eof = false;
      lastBufferedSN = -1;
      delete video.dataset.bufferedToEnd;
    }
  });

  hls.on(Hls.Events.BUFFERED_TO_END, () => {
    eof = true;
    video.dataset.bufferedToEnd = 'true';
    clearTimeout(eofTimer);
  });

  let networkRetries = 0;
  let mediaRetries = 0;
  let stableFrags = 0;
  let lastErrorAt = 0;

  hls.on(Hls.Events.FRAG_BUFFERED, (_, data) => {
    const f = data.frag;
    if (f.type === 'main' && typeof f.sn === 'number') {
      lastBufferedSN = f.sn;
      if (lastErrorAt && ++stableFrags >= 3 && performance.now() - lastErrorAt >= 15000) {
        networkRetries = 0;
        mediaRetries = 0;
        stableFrags = 0;
        lastErrorAt = 0;
      }
    }
    budget.add(`${f.type}:${f.level}:${f.sn}`, f.start, f.start + f.duration, f.stats.total);
    enforceBudget();
    closeTerminal();
  });

  hls.on(Hls.Events.BUFFER_FLUSHED, enforceBudget);
  budgetTimer = setInterval(enforceBudget, 500);

  hls.on(Hls.Events.ERROR, (_, data) => {
    if (!data.fatal || dead) return;
    const status = data.response?.code || 0;
    reportPlayback('hls-error', String(data.details), status);
    lastErrorAt = performance.now();
    stableFrags = 0;
    const formatError = /Parsing|Incompatible|Codec/i.test(String(data.details));
    if (
      data.type === Hls.ErrorTypes.NETWORK_ERROR &&
      !formatError &&
      status !== 401 &&
      status !== 403 &&
      status !== 404 &&
      networkRetries < 2
    ) {
      const attempt = ++networkRetries;
      recoveryTimer = setTimeout(() => {
        if (!dead && loading) {
          reportPlayback('network-retry', String(data.details), status);
          if (String(data.details).startsWith('manifest')) {
            manifestReady = false;
            resume();
          } else {
            hls!.startLoad(video.currentTime);
          }
        }
      }, attempt * 1000);
      return;
    }
    if (data.type === Hls.ErrorTypes.MEDIA_ERROR && mediaRetries++ < 1) {
      reportPlayback('media-recovery', String(data.details), status);
      hls!.recoverMediaError();
      return;
    }
    onError(
      `视频加载失败（${data.details}${status ? `，HTTP ${status}` : ''}）`,
      formatError ? 'format' : data.type === Hls.ErrorTypes.NETWORK_ERROR ? 'network' : 'decode',
    );
    hls!.stopLoad();
  });

  hls.loadSource(url);
  hls.attachMedia(video);
  return dispose;
}

export function standbyTarget(video: HTMLVideoElement, speed: number, duration = video.duration) {
  return Math.min(Math.max(15, Math.min(30, 15 * speed)), Number.isFinite(duration) && duration > 0 ? duration : 30);
}

export function switchReady(video: HTMLVideoElement, speed: number, duration?: number) {
  return video.readyState >= 2 && video.videoWidth > 0 && bufferAhead(video) + 0.15 >= standbyTarget(video, speed, duration);
}
