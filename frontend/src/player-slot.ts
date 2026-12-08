import Artplayer from 'artplayer';
import { attachStream, switchReady, type StreamControl, type StreamFailure } from './streaming';

/** Persistent ArtPlayer + HTMLVideoElement + MediaSource, promoted as a unit. */
export class PlayerSlot {
  readonly host: HTMLDivElement;
  readonly art: Artplayer;
  readonly stream: StreamControl;
  readonly url: string;
  ready = false;
  failed = false;
  private stopped = false;
  onError: (message: string, kind?: StreamFailure) => void;

  constructor(
    root: HTMLDivElement,
    url: string,
    warm: boolean,
    onError: (message: string, kind?: StreamFailure) => void,
  ) {
    this.url = url;
    this.onError = onError;
    this.host = document.createElement('div');
    this.host.className = 'playback-slot';
    this.host.dataset.role = warm ? 'next' : 'current';
    this.host.inert = true;
    this.host.setAttribute('aria-hidden', 'true');
    root.append(this.host);

    this.art = new Artplayer({
      container: this.host,
      url,
      type: 'managed',
      customType: { managed: () => {} },
      theme: '#e50914',
      lang: 'zh-cn',
      volume: 0.8,
      autoplay: false,
      autoSize: false,
      autoMini: false,
      mutex: false,
      setting: true,
      playbackRate: true,
      hotkey: false,
      pip: true,
      fullscreen: false,
      fullscreenWeb: false,
      moreVideoAttr: { playsInline: true, preload: 'auto' },
    });

    this.video.muted = warm;
    this.video.addEventListener('error', () => {
      if (warm && !this.stopped && !this.failed) {
        this.failed = true;
        this.onError('视频解码失败', this.video.error?.code === 2 ? 'network' : 'decode');
      }
    });

    // Fullscreen belongs to the stable outer surface, so switching slots cannot
    // remove the browser's fullscreen element.
    this.art.controls.add({
      name: 'fullscreen',
      position: 'right',
      html: this.art.icons.fullscreenOn,
      tooltip: '全屏',
      click: () => {
        if (document.fullscreenElement) void document.exitFullscreen();
        else void root.requestFullscreen().catch(() => {});
      },
    });
    this.art.controls.add({
      name: 'fullscreenWeb',
      position: 'right',
      html: this.art.icons.fullscreenWebOn,
      tooltip: '网页全屏',
      click: () => root.classList.toggle('watch-media-fullscreen'),
    });

    this.stream = attachStream(
      this.video,
      url,
      (message, kind) => {
        this.failed = true;
        queueMicrotask(() => {
          if (!this.stopped) this.onError(message, kind);
        });
      },
      warm,
    );
  }

  get video() {
    return this.art.video;
  }

  checkReady(speed: number, duration?: number) {
    this.ready = !this.failed && switchReady(this.video, speed, duration);
    return this.ready;
  }

  reveal() {
    this.host.classList.add('is-active');
    this.host.inert = false;
    this.host.removeAttribute('aria-hidden');
  }

  conceal() {
    this.host.classList.remove('is-active');
    this.host.inert = true;
    this.host.setAttribute('aria-hidden', 'true');
  }

  freeze() {
    this.host.inert = true;
    this.host.setAttribute('aria-hidden', 'true');
    if (this.stream.controllable) {
      this.stream.setLoading(false);
      return;
    }
    if (this.host.querySelector('canvas') || !this.video.videoWidth) return;
    const canvas = document.createElement('canvas');
    const scale = Math.min(1, Math.sqrt(1000000 / (this.video.videoWidth * this.video.videoHeight)));
    canvas.width = Math.max(1, Math.floor(this.video.videoWidth * scale));
    canvas.height = Math.max(1, Math.floor(this.video.videoHeight * scale));
    canvas.className = 'playback-frozen-frame';
    try {
      canvas.getContext('2d')!.drawImage(this.video, 0, 0, canvas.width, canvas.height);
      this.host.append(canvas);
      this.stream();
    } catch {
      /* Keep the last native frame if capture is unavailable. */
    }
  }

  stop() {
    if (this.stopped) return;
    this.stopped = true;
    this.video.pause();
    this.stream();
    this.art.destroy(true);
    this.host.remove();
  }
}
