import { useEffect, useRef } from 'react';
import { Icon } from './icons';
import { toggleFavorite } from './library';
import type { Drama, Library, PreparationProgress, PreparationStage } from './types';
import { usePlaybackController } from './usePlaybackController';

export function Watch(props: {
  initial: Drama;
  initialEpisode: number;
  library: Library;
  updateLibrary: (fn: (old: Library) => Library) => void;
  onClose: () => void;
  onEpisodeChange?: (episode: number) => void;
}) {
  const { initial, library, updateLibrary } = props;
  const {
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
  } = usePlaybackController(props);

  const episodeListRef = useRef<HTMLDivElement>(null);
  useEffect(() => {
    episodeListRef.current?.querySelector<HTMLElement>('button[aria-current="true"]')?.scrollIntoView({ block: 'nearest' });
  }, [episode, page, detail]);

  return (
    <section className="watch-view" role="dialog" aria-modal="true" aria-label={`正在观看《${title}》`}>
      <header className="watch-header">
        <button className="back-button" ref={backButton} onClick={closePlayer}>
          <Icon name="back" />
          返回片库
        </button>
        <span className="watch-brand">
          红果<span>放映中</span>
        </span>
        <span className="watch-source">私人放映室</span>
      </header>
      <div className="watch-layout">
        <div className="watch-main">
          <div className="screen-frame">
            <div ref={container} className={`art-container ${!media || error ? 'no-media' : ''}`} />
            {(!media || !presented || error) && (
              <div className="screen-state" role={error ? 'alert' : 'status'}>
                {error ? (
                  <>
                    <span className="empty-icon">
                      <Icon name="info" size={28} />
                    </span>
                    <h2>这一集暂时没能开始</h2>
                    <p>{error}</p>
                    <button className="button light" onClick={retryPlayback}>
                      <Icon name="retry" size={18} />
                      重新尝试
                    </button>
                  </>
                ) : (
                  <>
                    {(detail?.cover || initial.cover) && (
                      <img className="preparation-art" src={detail?.cover || initial.cover} alt="" />
                    )}
                    <PreparationState progress={progress} elapsed={elapsed} episode={episode} />
                  </>
                )}
              </div>
            )}
          </div>
          <div className="watch-caption">
            <span className="playing-status" role="status" aria-live="polite">
              {status}
              {preloadStatus && <small> · {preloadStatus}</small>}
            </span>
            <button
              className="link-button"
              disabled={!next || preparing}
              onClick={() => {
                if (next) selectEpisode(next.number);
              }}
            >
              下一集 <Icon name="next" size={18} />
            </button>
          </div>
          <div className="watch-title">
            <div>
              <p className="eyebrow">红果 · 竖屏短剧</p>
              <h1>{title}</h1>
              <p className="muted">
                第 {episode} 集{detail ? ` / 共 ${detail.episodeCount} 集` : ''}
              </p>
            </div>
            <button
              className="button outline"
              aria-pressed={saved}
              onClick={() => updateLibrary(old => toggleFavorite(old, detail || initial))}
            >
              <Icon name={saved ? 'check' : 'plus'} size={18} />
              {saved ? '已在片单' : '加入片单'}
            </button>
          </div>
          <p className="watch-description">{detail?.description || initial.description}</p>
        </div>
        <aside className="watch-sidebar">
          {qualityNotice && (
            <p className="quality-notice" role="status">
              {qualityNotice}
            </p>
          )}
          <div className="episode-heading">
            <h2>剧集列表</h2>
            <span>{detail ? `${detail.episodes.length} 集` : '加载中'}</span>
          </div>
          <label className="autoplay-toggle">
            <span>提前准备下一集</span>
            <input type="checkbox" checked={preloadEnabled} onChange={e => togglePreload(e.target.checked)} />
          </label>
          <label className="autoplay-toggle">
            <span>自动播放下一集</span>
            <input
              type="checkbox"
              checked={library.autoplay}
              onChange={e => updateLibrary(old => ({ ...old, autoplay: e.target.checked }))}
            />
          </label>
          {detail && detail.episodes.length > 40 && (
            <select
              className="episode-range"
              aria-label="选择分集范围"
              value={page}
              onChange={e => setPage(Number(e.target.value))}
            >
              {Array.from({ length: Math.ceil(detail.episodes.length / 40) }, (_, i) => (
                <option key={i} value={i}>
                  {i * 40 + 1}–{Math.min((i + 1) * 40, detail.episodes.length)} 集
                </option>
              ))}
            </select>
          )}
          <div ref={episodeListRef} className="episode-grid watch-episodes">
            {detail?.episodes.slice(page * 40, (page + 1) * 40).map(e => (
              <button
                key={e.id}
                disabled={e.state !== 'listed'}
                className={episode === e.number ? 'active' : ''}
                aria-current={episode === e.number ? 'true' : undefined}
                aria-label={`播放第 ${e.number} 集`}
                onClick={() => selectEpisode(e.number)}
              >
                {e.number}
                {episode === e.number && <span className="episode-playing">▥</span>}
              </button>
            ))}
          </div>
          <p className="sidebar-note">
            进度会自动保存在当前浏览器。
            <br />
            下次回来，故事接着讲。
          </p>
        </aside>
      </div>
    </section>
  );
}

const preparationLabels: Record<PreparationStage, string> = {
  queued: '等待视频准备',
  metadata: '正在读取剧集资料',
  resolving: '正在获取视频地址',
  downloading: '正在下载这一集',
  processing: '服务器正在准备视频',
  ready: '视频已准备好',
};

const visibleSteps: { stage: PreparationStage; label: string }[] = [
  { stage: 'resolving', label: '获取视频' },
  { stage: 'downloading', label: '下载' },
  { stage: 'processing', label: '服务器准备' },
];

function PreparationState({
  progress,
  elapsed,
  episode,
}: {
  progress: PreparationProgress;
  elapsed: number;
  episode: number;
}) {
  const index = visibleSteps.findIndex(step => step.stage === progress.stage);
  const total = progress.totalBytes || 0;
  const downloaded = progress.downloadedBytes || 0;
  const percentage = total > 0 ? Math.min(100, Math.floor((downloaded / total) * 100)) : null;

  return (
    <>
      <span className="spinner" />
      <p className="preparation-episode">第 {episode} 集</p>
      <h2>{elapsed >= 8 ? '正在准备这集视频' : '准备播放…'}</h2>
      <p className="preparation-hint">
        {elapsed >= 3 && progress.queuePosition
          ? `正在排队，第 ${progress.queuePosition} 位${progress.estimatedWaitSeconds ? `，预计约 ${progress.estimatedWaitSeconds} 秒` : ''}`
          : elapsed >= 8
            ? '首次准备可能稍久，完成后会自动播放。'
            : '即将进入故事'}
      </p>
      <details className="preparation-details">
        <summary>查看准备进度</summary>
        <h3>{preparationLabels[progress.stage] || '正在准备视频'}</h3>
        <ol className="preparation-steps" aria-label="视频准备阶段">
          {visibleSteps.map((step, i) => (
            <li key={step.stage} className={index === i ? 'current' : index > i || progress.stage === 'ready' ? 'complete' : ''}>
              {index > i || progress.stage === 'ready' ? <Icon name="check" size={14} /> : <span className="step-dot" />}
              {step.label}
            </li>
          ))}
        </ol>
        {progress.stage === 'downloading' && (
          <div className="download-feedback">
            {percentage !== null && <progress max={100} value={percentage} aria-label="视频下载进度" />}
            <span>
              {percentage !== null ? `${percentage}% · ` : ''}
              {downloaded > 0 ? `${(downloaded / 1048576).toFixed(1)} MB` : '正在连接视频服务'}
              {total > 0 ? ` / ${(total / 1048576).toFixed(1)} MB` : ''}
            </span>
          </div>
        )}
        <p className="preparation-time" aria-live="off">
          已等待 {elapsed} 秒
        </p>
      </details>
    </>
  );
}
