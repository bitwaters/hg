const $ = (id) => document.getElementById(id);
const player = $('player');
let current = null;
let requestVersion = 0;
let controller = null;
let loading = false;
let activeChannel = 'guest';
let hasPlayed = false;

function text(id, value) { $(id).textContent = value; }
function resetPlayer() {
  hasPlayed = false;
  player.pause(); player.removeAttribute('src'); player.load(); player.hidden = true;
  $('player-empty').hidden = false;
  text('playback-status', '尚未加载视频'); text('check-browser', '未尝试');
}
function clearResult() {
  current = null;
  resetPlayer();
  text('player-title', '播放预览'); text('episode-label', '尚未选择剧集');
  text('series-title', '选择一部短剧'); text('series-intro', '这里会显示官方页面返回的剧集资料和分集目录。');
  for (const id of ['total-count', 'accessible-count', 'listed-count']) text(id, '—');
  $('episodes').replaceChildren(); $('official-link').hidden = true; $('diagnostic-details').hidden = true;
  $('source-badge').classList.remove('ready'); text('source-badge', '检查中');
  text('check-page', '正在读取'); text('check-media', '待检查'); text('checked-at', '检查中');
  $('notes').replaceChildren();
}
async function inspect(input, autoplay = false) {
  const version = ++requestVersion;
  controller?.abort(); controller = new AbortController();
  loading = true; clearResult();
  activeChannel = $('channel').value;
  $('inspect-button').disabled = true; text('inspect-button', '正在检查…');
  $('request-status').className = ''; text('request-status', activeChannel === 'guest' ? '正在复用匿名设备、查询分集并准备视频；首次处理可能需要 10–60 秒…' : '正在读取官方页面和视频样本，通常需要几秒…');
  try {
    const needsMP4 = activeChannel === 'guest' && !player.canPlayType('application/vnd.apple.mpegurl');
    const response = await fetch(`/api/inspect?input=${encodeURIComponent(input)}&mode=${activeChannel}&episode=${encodeURIComponent($('episode-number').value)}${needsMP4 ? '&delivery=mp4' : ''}`, {signal: controller.signal});
    const data = await response.json();
    if (version !== requestVersion) return;
    if (!response.ok) throw new Error(data.error || `HTTP ${response.status}`);
    current = data; render(data);
    text('request-status', data.guest?.message || (data.state === 'media_ready' ? `第 ${data.currentEpisode} 集视频已在本机准备好，点击播放验证。` : data.state === 'model_received' ? '已取得游客播放模型，但本地媒体处理未完成。' : data.mediaUrl ? '已发现官方公开候选视频，请播放并核对画面。' : '已读取剧集信息，当前响应没有支持的公开视频地址。'));
    if (autoplay && data.mediaUrl) {
      try { await player.play(); } catch { text('playback-status', '浏览器未自动播放，请点击播放按钮。'); }
    }
  } catch (error) {
    if (version !== requestVersion || error.name === 'AbortError') return;
    $('request-status').className = 'error'; text('request-status', error.message);
    text('source-badge', '检查失败'); text('check-page', '请求或解析失败'); text('check-media', '未检查'); text('checked-at', '未完成');
    text('playback-status', '未加载视频，请修正链接或重试。');
  } finally {
    if (version === requestVersion) { loading = false; $('inspect-button').disabled = false; text('inspect-button', '检查视频源'); }
  }
}
function render(data) {
  text('series-title', data.title); text('series-intro', data.intro);
  text('player-title', data.title); text('episode-label', data.currentEpisode ? `第 ${data.currentEpisode} 集` : '分集序号未知');
  text('total-count', data.total); text('accessible-count', data.accessible);
  text('listed-count', data.episodes.filter(e => e.id).length);
  text('source-badge', data.guest?.errorCode ? '游客通道受阻' : data.state === 'media_ready' ? '本机视频已就绪' : data.state === 'model_received' ? '已取得播放模型' : data.mediaUrl ? '发现候选源' : '无公开源'); $('source-badge').classList.add('ready');
  text('check-page', data.guest ? `匿名设备${data.guest.deviceRegistered ? '已注册' : '未确认注册'} · ${data.episodes.length} 个分集` : '已读取官方剧集数据');
  text('checked-at', new Date(data.checkedAt).toLocaleString('zh-CN'));
  $('official-link').href = data.sourceUrl; $('official-link').hidden = false;
  $('notes').replaceChildren(...data.notes.map(note => { const li = document.createElement('li'); li.textContent = note; return li; }));
  const probe = data.probe;
  text('check-media', data.state === 'media_ready' ? `官方 CDN 已取流 · 本机 ${(data.mediaType || 'mp4').toUpperCase()} 已生成` : probe ? (probe.error || `HTTP ${probe.httpStatus} · ${probe.mp4Header ? 'MP4 文件头有效' : probe.contentType}`) : data.guest ? (data.guest.message || '尚未准备媒体') : '未发现可检查地址');
  $('episodes').replaceChildren(...data.episodes.map(episode => {
    const button = document.createElement('button'); button.type = 'button'; button.className = 'episode';
    const canInspect = data.channel === 'guest' ? episode.state === 'listed' : Boolean(episode.pageUrl);
    button.disabled = !canInspect; button.textContent = episode.number;
    button.setAttribute('aria-label', `第 ${episode.number} 集${canInspect ? '，检查视频源' : '，上游未开放或未提供 ID'}`);
    const small = document.createElement('small'); small.textContent = canInspect ? '可检查' : episode.id ? '不可访问' : '未提供'; button.append(small);
    if (episode.id && episode.id === data.currentId) { button.classList.add('active'); button.setAttribute('aria-current', 'true'); }
    if (canInspect) button.addEventListener('click', () => { if (data.channel === 'guest') { $('episode-number').value = episode.number; $('channel').value = 'guest'; inspect(data.seriesId, true); } else { $('source-input').value = episode.pageUrl; inspect(episode.pageUrl, true); } });
    return button;
  }));
  text('diagnostic-json', JSON.stringify(data, null, 2)); $('diagnostic-details').hidden = false;
  if (data.mediaUrl) {
    player.src = data.mediaUrl; player.playbackRate = Number($('speed').value); player.hidden = false; $('player-empty').hidden = true;
    text('playback-status', data.channel === 'guest' ? `第 ${data.currentEpisode} 集已就绪，点击播放。` : '候选视频已加载，点击播放核对内容。');
  } else text('playback-status', '没有可播放的公开候选源。');
}
$('inspect-form').addEventListener('submit', e => { e.preventDefault(); inspect($('source-input').value); });
$('example-button').addEventListener('click', () => { $('source-input').value = 'https://hongguoduanju.com/player/7710503618658454553'; inspect($('source-input').value); });
$('speed').addEventListener('change', () => { player.playbackRate = Number($('speed').value); });
$('channel').addEventListener('change', () => { $('episode-control').hidden = $('channel').value !== 'guest'; });
player.addEventListener('loadedmetadata', () => { if (current) text('check-browser', `已读取媒体信息 · ${Number.isFinite(player.duration) ? Math.round(player.duration) + ' 秒' : '时长未知'}`); });
player.addEventListener('playing', () => { if (current) { hasPlayed = true; text('check-browser', current.channel === 'guest' ? '正在播放游客接口返回的分集' : '候选视频正在播放，内容待核对'); text('playback-status', current.channel === 'guest' ? `正在播放 · 第 ${current.currentEpisode} 集` : '正在播放候选视频 · 请核对是否为正片'); } });
player.addEventListener('pause', () => {
  if (!current || loading || player.ended) return;
  text('playback-status', `已暂停${current.currentEpisode ? ' · 第 ' + current.currentEpisode + ' 集' : ''}`);
  text('check-browser', hasPlayed ? '已验证播放，目前暂停' : '尚未开始播放');
});
player.addEventListener('error', () => {
  if (!current || !player.getAttribute('src')) return;
  const reasons = {1:'播放已中断',2:'视频网络请求失败',3:'视频解码失败',4:'视频格式或来源不受浏览器支持'};
  text('check-browser', reasons[player.error?.code] || '未知媒体错误');
  text('playback-status', '播放失败。HTTP 可访问不代表浏览器可播放，详见验证记录。');
});
player.addEventListener('ended', () => {
  if (loading || !current) return;
  text('playback-status', current.channel === 'guest' ? `第 ${current.currentEpisode} 集播放结束` : '候选视频播放结束，尚未验证是否为完整正片。');
  text('check-browser', hasPlayed ? '已验证播放，视频已结束' : '未验证');
  if (!$('autoplay').checked) return;
  const next = current.episodes.find(e => e.number === current.currentEpisode + 1 && (current.channel === 'guest' ? e.state === 'listed' : e.pageUrl));
  if (next && current.channel === 'guest') { $('episode-number').value = next.number; $('channel').value = 'guest'; inspect(current.seriesId, true); }
  else if (next) { $('source-input').value = next.pageUrl; inspect(next.pageUrl, true); }
  else text('playback-status', '已到官方响应提供的分集末尾，不能继续自动播放。');
});
