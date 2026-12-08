export type Drama = { id: string; title: string; description: string; cover: string; episodeCount: number; contentType?: 'live'|'comic'|'unknown'|'unsupported'; tags?: string[]; seasonIndex?: number; albumId?: string; match?: 'exact' | 'title' | 'related' };
export type Episode = { number: number; id: string; state: 'listed' | 'unavailable' | 'not_provided' };
export type Detail = Drama & { episodes: Episode[]; status: string };
export type Catalog = { items: Drama[]; cursor?: string; hasMore: boolean; source: string; session?: string; notice?: string };
export type WatchRecord = { drama: Drama; episode: number; seconds: number; duration: number; updatedAt: number; completed: boolean };
export type Library = { favorites: Drama[]; history: WatchRecord[]; speed: number; autoplay: boolean; preload?: boolean; quality?: string };
export type Playback = { outputCodec?:string; startupSafe?:boolean;productionComplete?:boolean;producedSeconds?:number; mediaUrl?: string; mediaType?: string; durationSeconds?: number; state: string; guest?: { message?: string; errorCode?: string }; notes: string[]; quality?: string; qualities?: string[]; qualityFallback?: boolean; cacheHit?: boolean;preparationMs?: number };
export type PreparationStage = 'queued' | 'metadata' | 'resolving' | 'downloading' | 'processing' | 'ready';
export type PreparationProgress = { media?:Playback; queuePosition?:number;estimatedWaitSeconds?:number; stage: PreparationStage; downloadedBytes?: number; totalBytes?: number };

export type Related = { seasonsComplete?: boolean; seasons: (Drama & { status: string; confirmed: boolean })[]; similar: Drama[]; recommended: Drama[]; notice: string };
