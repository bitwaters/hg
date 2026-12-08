import { ensureProfile } from './api';

export type PlaybackSnapshot = {
  series: string;
  episode: number;
  next: number;
  quality: string;
  media: string;
  nextMedia: string;
  bufferSeconds: number;
  speed: number;
  playing: boolean;
};

export type AssetStatus = {
  startupSafe: boolean;
  complete: boolean;
  producedSeconds: number;
  active: boolean;
  failed: boolean;
};

export type SessionStatus = {
  current?: AssetStatus;
  next?: AssetStatus;
};

/** Versions are assigned before any async work, so delayed requests cannot
 * resurrect an exited session or revert a newer episode selection. */
export class PlaybackSession {
  private sequence = 0;

  constructor(readonly id: string) {}

  async update(snapshot: PlaybackSnapshot, release = false): Promise<SessionStatus> {
    const body = JSON.stringify({ ...snapshot, session: this.id, sequence: ++this.sequence, release });
    await ensureProfile();
    const response = await fetch('/api/playback/session', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body,
      keepalive: release,
    });
    if (!response.ok) throw new Error('观看任务登记失败');
    return response.json() as Promise<SessionStatus>;
  }
}
