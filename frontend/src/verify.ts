import { ensureProfile } from './api';
import { playbackCodec } from './codec-capability';
import { attachStream, type StreamControl } from './streaming';
import type { Playback } from './types';

type VerifyEpisode = {
  number: number;
  id?: string;
  pageUrl?: string;
  state: string;
};

type VerifyInspection = Playback & {
  channel: 'guest' | 'web';
  sourceUrl: string;
  checkedAt: string;
  title: string;
  intro: string;
  seriesId: string;
  currentId: string;
  currentEpisode: number;
  total: number;
  accessible: number;
  episodes: VerifyEpisode[];
  probe?: {
    httpStatus: number;
    contentType: string;
    mp4Header: boolean;
    error?: string;
  };
  guest?: {
    deviceRegistered?: boolean;
    errorCode?: string;
    message?: string;
  };
};

const $ = <T extends HTMLElement = HTMLElement>(id: string) => document.getElementById(id) as T;
const player = $<HTMLVideoElement>('player');
let current: VerifyInspection | null = null;
let requestVersion = 0;
let controller: AbortController | null = null;
let loading = false;
let activeChannel: 'guest' | 'web' = 'guest';
let hasPlayed = false;
let disposeStream: StreamControl | null = null;
let fallbackAttempted = false;
let lastInput = '';

function text(id: string, value: string | number) {
  $(id).textContent = String(value);
}

function resetPlayer() {
  hasPlayed = false;
  disposeStream?.();
  disposeStream = null;
  player.pause();
  player.removeAttribute('src');
  player.load();
  player.hidden = true;
  $('player-empty').hidden = false;
  text('playback-status', '尚未加载视频');
  text('check-browser', '未尝试');
}

function clearResult() {
  current = null;
  resetPlayer();
  text('player-title', '播放预览');
  text('episode-label', '尚未选择剧集');
  text('series-title', '选择一部短剧');
  text('series-intro', '这里会显示官方页面返回的剧集资料和分集目录。');
  for (const id of ['total-count', 'accessible-count', 'listed-count']) text(id, '—');
  $('episodes').replaceChildren();
  $<HTMLAnchorElement>('official-link').hidden = true;
  $('diagnostic-details').hidden = true;
  $('source-badge').classList.remove('ready');
  text('source-badge', '检查中');
  text('check-page', '正在读取');
  text('check-media', '待检查');
  text('checked-at', '检查中');
  $('notes').replaceChildren();
}

async function inspect(input: string, autoplay = false, forceMP4 = false) {
  const version = ++requestVersion;
  controller?.abort();
  controller = new AbortController();
  loading = true;
  lastInput = input;
  if (!forceMP4) fallbackAttempted = false;
  clearResult();
  activeChannel = $<HTMLSelectElement>('channel').value as 'guest' | 'web';
  $<HTMLButtonElement>('inspect-button').disabled = true;
  text('inspect-button', '正在检查…');
  $<HTMLButtonElement>('cancel-button').hidden = false;
  $('request-status').className = '';
  text(
    'request-status',
    activeChannel === 'guest'
      ? forceMP4
        ? 'HLS 播放受限，正在准备 MP4 兼容回退…'
        : '正在复用匿名设备、查询分集并准备视频；首次处理可能需要 10–60 秒…'
      : '正在读取官方页面和视频样本，通常需要几秒…',
  );
  try {
    const episodeValue = $<HTMLInputElement>('episode-number').value;
    await ensureProfile();
    const codec = forceMP4 ? 'h264' : await playbackCodec();
    const url =
      activeChannel === 'guest'
        ? `/api/inspect?input=${encodeURIComponent(input)}&mode=guest&episode=${encodeURIComponent(episodeValue)}&codec=${codec}${forceMP4 ? '&delivery=mp4' : ''}`
        : `/api/inspect?input=${encodeURIComponent(input)}&mode=web`;
    const response = await fetch(url, { signal: controller.signal });
    const json = await response.json();
    if (version !== requestVersion) return;
    if (!response.ok) throw new Error(json.error || `HTTP ${response.status}`);
    const data = json as VerifyInspection;
    current = data;
    render(data);
    text(
      'request-status',
      data.guest?.message ||
        (data.state === 'media_ready'
          ? `第 ${data.currentEpisode} 集视频已在本机准备好（${(data.mediaType || 'mp4').toUpperCase()}），点击播放验证。`
          : data.state === 'model_received'
            ? '已取得游客播放模型，但本地媒体处理未完成。'
            : data.mediaUrl
              ? '已发现官方公开候选视频，请播放并核对画面。'
              : '已读取剧集信息，当前响应没有支持的公开视频地址。'),
    );
    if (autoplay && data.mediaUrl) {
      try {
        await player.play();
      } catch {
        text('playback-status', '浏览器未自动播放，请点击播放按钮。');
      }
    }
  } catch (error) {
    if (version !== requestVersion) return;
    if ((error as Error).name === 'AbortError') {
      text('request-status', '已取消本次检查。');
      text('source-badge', '已取消');
      return;
    }
    $('request-status').className = 'error';
    text('request-status', (error as Error).message);
    text('source-badge', '检查失败');
    text('check-page', '请求或解析失败');
    text('check-media', '未检查');
    text('checked-at', '未完成');
    text('playback-status', '未加载视频，请修正链接或重试。');
  } finally {
    if (version === requestVersion) {
      loading = false;
      $<HTMLButtonElement>('inspect-button').disabled = false;
      text('inspect-button', '检查视频源');
      $<HTMLButtonElement>('cancel-button').hidden = true;
    }
  }
}

function render(data: VerifyInspection) {
  const episodes = data.episodes || [];
  text('series-title', data.title || '短剧');
  text('series-intro', data.intro || '');
  text('player-title', data.title || '播放预览');
  text('episode-label', data.currentEpisode ? `第 ${data.currentEpisode} 集` : '分集序号未知');
  text('total-count', data.total ?? '—');
  text('accessible-count', data.accessible ?? '—');
  text('listed-count', episodes.filter(e => e.id).length);
  text(
    'source-badge',
    data.guest?.errorCode
      ? '游客通道受阻'
      : data.state === 'media_ready'
        ? '本机视频已就绪'
        : data.state === 'model_received'
          ? '已取得播放模型'
          : data.mediaUrl
            ? '发现候选源'
            : '无公开源',
  );
  $('source-badge').classList.add('ready');
  text(
    'check-page',
    data.guest
      ? `匿名设备${data.guest.deviceRegistered ? '已注册' : '未确认注册'} · ${episodes.length} 个分集`
      : '已读取官方剧集数据',
  );
  text('checked-at', data.checkedAt ? new Date(data.checkedAt).toLocaleString('zh-CN') : '刚刚');
  const link = $<HTMLAnchorElement>('official-link');
  if (data.sourceUrl) {
    link.href = data.sourceUrl;
    link.hidden = false;
  }
  $('notes').replaceChildren(
    ...(data.notes || []).map(note => {
      const li = document.createElement('li');
      li.textContent = note;
      return li;
    }),
  );
  const probe = data.probe;
  text(
    'check-media',
    data.state === 'media_ready'
      ? `官方 CDN 已取流 · 本机 ${(data.mediaType || 'mp4').toUpperCase()} 已生成${data.outputCodec ? ` (${data.outputCodec.toUpperCase()})` : ''}`
      : probe
        ? probe.error || `HTTP ${probe.httpStatus} · ${probe.mp4Header ? 'MP4 文件头有效' : probe.contentType}`
        : data.guest
          ? data.guest.message || '尚未准备媒体'
          : '未发现可检查地址',
  );
  $('episodes').replaceChildren(
    ...episodes.map(episode => {
      const button = document.createElement('button');
      button.type = 'button';
      button.className = 'episode';
      const canInspect = data.channel === 'guest' ? episode.state === 'listed' : Boolean(episode.pageUrl);
      button.disabled = !canInspect;
      button.textContent = String(episode.number);
      button.setAttribute(
        'aria-label',
        `第 ${episode.number} 集${canInspect ? '，检查视频源' : '，上游未开放或未提供 ID'}`,
      );
      const small = document.createElement('small');
      small.textContent = canInspect ? '可检查' : episode.id ? '不可访问' : '未提供';
      button.append(small);
      if (episode.id && episode.id === data.currentId) {
        button.classList.add('active');
        button.setAttribute('aria-current', 'true');
      }
      if (canInspect) {
        button.addEventListener('click', () => {
          if (data.channel === 'guest') {
            $<HTMLInputElement>('episode-number').value = String(episode.number);
            $<HTMLSelectElement>('channel').value = 'guest';
            void inspect(data.seriesId, true);
          } else if (episode.pageUrl) {
            $<HTMLInputElement>('source-input').value = episode.pageUrl;
            void inspect(episode.pageUrl, true);
          }
        });
      }
      return button;
    }),
  );
  text('diagnostic-json', JSON.stringify(data, null, 2));
  $('diagnostic-details').hidden = false;
  if (data.mediaUrl) {
    player.playbackRate = Number($<HTMLSelectElement>('speed').value);
    player.hidden = false;
    $('player-empty').hidden = true;
    disposeStream = attachStream(player, data.mediaUrl, (message, kind) => {
      if (
        data.channel === 'guest' &&
        data.mediaUrl?.endsWith('.m3u8') &&
        kind !== 'network' &&
        !fallbackAttempted
      ) {
        fallbackAttempted = true;
        void inspect(lastInput || data.seriesId, true, true);
        return;
      }
      text('check-browser', message);
      text('playback-status', '播放失败。请查看验证记录或重试。');
    });
    text(
      'playback-status',
      data.channel === 'guest' ? `第 ${data.currentEpisode} 集已就绪，点击播放。` : '候选视频已加载，点击播放核对内容。',
    );
  } else {
    text('playback-status', '没有可播放的公开候选源。');
  }
}

$('inspect-form').addEventListener('submit', e => {
  e.preventDefault();
  void inspect($<HTMLInputElement>('source-input').value);
});
$('cancel-button').addEventListener('click', () => {
  controller?.abort();
});
$('example-button').addEventListener('click', () => {
  const sample = 'https://hongguoduanju.com/player/7710503618658454553';
  $<HTMLInputElement>('source-input').value = sample;
  void inspect(sample);
});
$('speed').addEventListener('change', () => {
  player.playbackRate = Number($<HTMLSelectElement>('speed').value);
});
$('channel').addEventListener('change', () => {
  $('episode-control').hidden = $<HTMLSelectElement>('channel').value !== 'guest';
});
player.addEventListener('loadedmetadata', () => {
  if (current) {
    text(
      'check-browser',
      `已读取媒体信息 · ${Number.isFinite(player.duration) ? `${Math.round(player.duration)} 秒` : '时长未知'}`,
    );
  }
});
player.addEventListener('playing', () => {
  if (current) {
    hasPlayed = true;
    text(
      'check-browser',
      current.channel === 'guest' ? '正在播放游客接口返回的分集' : '候选视频正在播放，内容待核对',
    );
    text(
      'playback-status',
      current.channel === 'guest'
        ? `正在播放 · 第 ${current.currentEpisode} 集`
        : '正在播放候选视频 · 请核对是否为正片',
    );
  }
});
player.addEventListener('pause', () => {
  if (!current || loading || player.ended) return;
  text('playback-status', `已暂停${current.currentEpisode ? ` · 第 ${current.currentEpisode} 集` : ''}`);
  text('check-browser', hasPlayed ? '已验证播放，目前暂停' : '尚未开始播放');
});
player.addEventListener('error', () => {
  if (!current || (!player.getAttribute('src') && !disposeStream)) return;
  const reasons: Record<number, string> = {
    1: '播放已中断',
    2: '视频网络请求失败',
    3: '视频解码失败',
    4: '视频格式或来源不受浏览器支持',
  };
  text('check-browser', reasons[player.error?.code || 0] || '未知媒体错误');
  text('playback-status', '播放失败。HTTP 可访问不代表浏览器可播放，详见验证记录。');
});
player.addEventListener('ended', () => {
  if (loading || !current) return;
  text(
    'playback-status',
    current.channel === 'guest' ? `第 ${current.currentEpisode} 集播放结束` : '候选视频播放结束，尚未验证是否为完整正片。',
  );
  text('check-browser', hasPlayed ? '已验证播放，视频已结束' : '未验证');
  if (!$<HTMLInputElement>('autoplay').checked) return;
  const next = (current.episodes || []).find(
    e => e.number === current!.currentEpisode + 1 && (current!.channel === 'guest' ? e.state === 'listed' : e.pageUrl),
  );
  if (next && current.channel === 'guest') {
    $<HTMLInputElement>('episode-number').value = String(next.number);
    $<HTMLSelectElement>('channel').value = 'guest';
    void inspect(current.seriesId, true);
  } else if (next?.pageUrl) {
    $<HTMLInputElement>('source-input').value = next.pageUrl;
    void inspect(next.pageUrl, true);
  } else {
    text('playback-status', '已到官方响应提供的分集末尾，不能继续自动播放。');
  }
});
