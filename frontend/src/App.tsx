import { useEffect, useRef, useState } from 'react';
import type { FormEvent, ReactNode } from 'react';
import type { Catalog, Detail, Drama, Library, WatchRecord, Related } from './types';
import { getJSON,ensureProfile } from './api';
import {readHomeSnapshot,saveHomeSnapshot,clearHomeSnapshot} from './home-snapshot';
import {nextRecommendations} from './catalog-refresh';
import { emptyLibrary, mergeDramas, readLibrary, toggleFavorite, writeLibrary } from './library';
import { Icon } from './icons';
import { Watch } from './Watch';
import { Carousel } from './Carousel';
import { VirtualGrid } from './VirtualGrid';
import {useRecommendationPrewarm,useDetailPrewarm} from './recommendation-prewarm';

const categories = [['all', '全部短剧'], ['romance', '甜宠爱情'], ['costume', '古装故事'], ['comeback', '逆袭人生'], ['suspense', '悬疑反转'], ['family', '家庭情感'], ['fantasy','玄幻奇幻'], ['urban','都市生活']];
type View = 'home' | 'browse' | 'favorites' | 'history' | 'search';
function initialLibrary() {
  try { return readLibrary(window.localStorage); } catch { return { data: emptyLibrary(), failed: true }; }
}

export function App() {
  const [initial] = useState(initialLibrary);
  const [library, setLibrary] = useState<Library>(initial.data);
  const libraryRef = useRef(library); libraryRef.current = library;
  const [storageFailed, setStorageFailed] = useState(initial.failed);
  const [view, setView] = useState<View>('home');
  const [category, setCategory] = useState('all');
  const [contentType,setContentType]=useState('all');
  const [input, setInput] = useState('');
  const [query, setQuery] = useState('');
  const [snapshot]=useState(()=>{try{return readHomeSnapshot(window.localStorage)}catch{return undefined}});
  const [officialHome,setOfficialHome]=useState<{title:string;items:Drama[]}[]>(snapshot?.sections||[]);
  const [officialError,setOfficialError]=useState('');
  const [catalog, setCatalog] = useState<Catalog>({ items: snapshot?.items||[], hasMore: false, source: snapshot?.source||'' });
  const [catalogView,setCatalogView]=useState<View>('home');
  const [loading, setLoading] = useState(true);
  const [moreLoading, setMoreLoading] = useState(false);
  const [error, setError] = useState('');
  const [reload, setReload] = useState(0);
  const [refreshing,setRefreshing]=useState(false);
  const refreshController=useRef<AbortController|null>(null);
  const metadataSeen=useRef(new Set<string>());
  const [metadataVersion,setMetadataVersion]=useState(0);
  const feedFetchedAt=useRef(snapshot?.at||0);
  const [selected, setSelected] = useState<string | null>(null);
  const [watch, setWatch] = useState<{ drama: Drama; episode: number } | null>(null);
  const [scrolled, setScrolled] = useState(false);
  const feedGeneration = useRef(0);
  const sentinel = useRef<HTMLDivElement>(null);
  const loadingPage = useRef(false);
  const stalledPages = useRef(0);
  const [newRecommendations, setNewRecommendations] = useState(false);
  const moreController = useRef<AbortController | null>(null);

  function updateLibrary(update: (old: Library) => Library) {
    const next = update(libraryRef.current); libraryRef.current = next; setLibrary(next);
    try { if (!writeLibrary(window.localStorage, next)) setStorageFailed(true); } catch { setStorageFailed(true); }
  }
  useEffect(() => { const fn = () => setScrolled(window.scrollY > 30); window.addEventListener('scroll', fn, { passive: true }); return () => window.removeEventListener('scroll', fn); }, []);
  useEffect(() => {
    const generation = ++feedGeneration.current;
    setCatalogView(view);
    refreshController.current?.abort();setRefreshing(false);
    moreController.current?.abort(); loadingPage.current=false; stalledPages.current=0; setMoreLoading(false);
    if (view === 'favorites' || view === 'history') { setLoading(false); setError(''); return; }
    const controller = new AbortController();
    setLoading(true); setError(''); if(view!=='home')setCatalog({ items: [], hasMore: false, source: '' });else if(catalogView!=='home'){let cached;try{cached=readHomeSnapshot(window.localStorage)}catch{};feedFetchedAt.current=cached?.at||0;setCatalog({items:cached?.items||[],hasMore:false,source:cached?.source||''})}
    getJSON<Catalog>(`/api/catalog?type=${contentType}&category=${category}&q=${encodeURIComponent(view === 'search' ? query : '')}&refresh=${reload ? '1' : '0'}`, controller.signal)
      .then(data => { if (generation === feedGeneration.current){feedFetchedAt.current=Date.now();setCatalog(old=>{const known=new Map(old.items.map(d=>[d.id,d]));return {...data,items:data.items.map(d=>({...known.get(d.id),...d}))}})} })
      .catch(e => { if (!controller.signal.aborted) setError(e.message); })
      .finally(() => { if (!controller.signal.aborted) setLoading(false); });
    return () => controller.abort();
  }, [view, query, category, contentType, reload]);
  useEffect(()=>{const controller=new AbortController();setOfficialError('');getJSON<{sections:{title:string;items:Drama[]}[]}>('/api/official-home',controller.signal).then(d=>setOfficialHome(d.sections)).catch(e=>{if(!controller.signal.aborted)setOfficialError(e.message)});return()=>controller.abort()},[]);
  async function refreshRecommendations(){
    if(refreshing)return;
    const controller=new AbortController();refreshController.current=controller;
    moreController.current?.abort();loadingPage.current=false;setMoreLoading(false);
    const generation=++feedGeneration.current;setRefreshing(true);setNewRecommendations(false);setError('');
    try{
      const data=await nextRecommendations(catalog,(cursor,session)=>getJSON<Catalog>(`/api/catalog?type=${contentType}&category=${category}&refresh=1${cursor?`&cursor=${encodeURIComponent(cursor)}&session=${encodeURIComponent(session||'')}`:''}`,controller.signal));
      if(generation===feedGeneration.current){feedFetchedAt.current=Date.now();setCatalog(data);stalledPages.current=0;}
    }catch(e){if(!controller.signal.aborted&&generation===feedGeneration.current)setError((e as Error).message)}
    finally{if(generation===feedGeneration.current)setRefreshing(false)}
  }
  useEffect(()=>()=>refreshController.current?.abort(),[]);
  useEffect(()=>{if(view==='home'&&catalogView==='home'&&feedFetchedAt.current&&(catalog.items.length||officialHome.length))saveHomeSnapshot(window.localStorage,catalog,officialHome,feedFetchedAt.current)},[catalog,officialHome,view,catalogView]);
  const metadataIDs=[...new Set([...officialHome.flatMap(s=>s.items).slice(0,12),...catalog.items.slice(0,48)].filter(d=>!d.contentType||d.contentType==='unknown').map(d=>d.id))].join(',');
  useEffect(()=>{
    if(loading||watch||selected)return;
    const ids=metadataIDs.split(',').filter(id=>id&&!metadataSeen.current.has(id)).slice(0,24);if(!ids.length)return;
    const controller=new AbortController();
    const enrich=(items:Drama[],byID:Map<string,Drama>)=>items.map(d=>{const m=byID.get(d.id);return m?{...d,contentType:m.contentType,tags:m.tags,seasonIndex:m.seasonIndex,albumId:m.albumId}:d}).filter(d=>d.contentType!=='unsupported');
    void(async()=>{await ensureProfile();for(let start=0;start<ids.length;start+=24){
      const batch=ids.slice(start,start+24);const r=await fetch('/api/catalog-metadata',{method:'POST',signal:controller.signal,headers:{'Content-Type':'application/json'},body:JSON.stringify({ids:batch})});if(!r.ok)throw new Error('metadata unavailable');
      const data=await r.json() as {items:Drama[]};if(controller.signal.aborted)return;
      const byID=new Map(data.items.map(d=>[d.id,d]));batch.forEach(id=>metadataSeen.current.add(id));setMetadataVersion(n=>n+1);
      setCatalog(old=>({...old,items:enrich(old.items,byID)}));setOfficialHome(old=>old.map(section=>({...section,items:enrich(section.items,byID)})));
    }})().catch(()=>{});
    return()=>controller.abort();
  },[metadataIDs,metadataVersion,loading,watch,selected]);
  function navigate(next: View) { setView(next); setCategory('all');setContentType('all'); setQuery(''); setError(''); window.scrollTo({ top: 0, behavior: 'smooth' }); }
  function play(drama: Drama, episode?: number) { setSelected(null); setWatch({ drama, episode: episode ?? library.history.find(r => r.drama.id === drama.id)?.episode ?? 1 }); }
  function search(e: FormEvent) {
    e.preventDefault(); const q = input.trim(); if (!q) return;
    const id = q.match(/^\d{10,24}$/)?.[0] || q.match(/^https:\/\/hongguoduanju\.com\/player\/(\d{10,24})(?:\/|\?|#|$)/)?.[1];
    if (id) { setSelected(id); return; }
    setQuery(q); setCategory('all'); setView('search'); window.scrollTo({ top: 0, behavior: 'smooth' });
  }
  async function loadMore() {
    if (loadingPage.current || !catalog.cursor) return;
    loadingPage.current=true;setError('');
    const generation = feedGeneration.current; const controller = new AbortController(); moreController.current = controller; setMoreLoading(true);
    try {
      const next = await getJSON<Catalog>(`/api/catalog?type=${contentType}&category=${category}&q=${encodeURIComponent(view === 'search' ? query : '')}&cursor=${encodeURIComponent(catalog.cursor)}&session=${encodeURIComponent(catalog.session || '')}`, controller.signal);
      if (generation === feedGeneration.current) setCatalog(old => {
        const items=mergeDramas(old.items,next.items);stalledPages.current=items.length===old.items.length?stalledPages.current+1:0;
        return {...next,hasMore:next.hasMore && next.cursor!==old.cursor && stalledPages.current<3,items};
      });
    } catch (e) { if (!controller.signal.aborted) setError((e as Error).message); }
    finally { if (generation === feedGeneration.current) {loadingPage.current=false;setMoreLoading(false);} }
  }
  useEffect(()=>{
    const target=sentinel.current;if(!target||!catalog.hasMore||loading||error||moreLoading||watch||selected||refreshing)return;
    const observer=new IntersectionObserver(entries=>{if(entries.some(e=>e.isIntersecting))void loadMore()},{rootMargin:'500px'});observer.observe(target);return()=>observer.disconnect();
  },[catalog,loading,error,moreLoading,view,watch,selected,refreshing]);
  useEffect(()=>{
    let hiddenAt=Date.now();const visibility=()=>{if(document.hidden)hiddenAt=Date.now();else if(Date.now()-hiddenAt>5*60*1000)setNewRecommendations(true)};
    const timer=window.setInterval(()=>setNewRecommendations(true),5*60*1000);document.addEventListener('visibilitychange',visibility);
    return()=>{clearInterval(timer);document.removeEventListener('visibilitychange',visibility)};
  },[]);
  useRecommendationPrewarm(mergeDramas(catalog.items,officialHome.flatMap(s=>s.items)).slice(0,50).map(d=>d.id),library.quality||'best',view==='home'&&!watch&&!selected&&library.preload!==false);
  useEffect(()=>{if(view!=='home'||watch||selected||loading||refreshing||moreLoading||error||!catalog.hasMore||catalog.items.length>=50)return;const timer=setTimeout(()=>void loadMore(),8000);return()=>clearTimeout(timer)},[view,watch,selected,loading,refreshing,moreLoading,error,catalog]);
  const favorite = (d: Drama) => library.favorites.some(f => f.id === d.id);
  const toggle = (d: Drama) => updateLibrary(old => toggleFavorite(old, d));
  const hero = catalog.items[0]||officialHome[0]?.items[0]||library.history[0]?.drama;
  const finishedCount = library.history.filter(r => r.completed).length;
  const renderCard = (d:Drama) => <DramaCard key={d.id} drama={d} saved={favorite(d)} progress={library.history.find(r=>r.drama.id===d.id)} onDetails={()=>setSelected(d.id)} onPlay={()=>play(d)} onFavorite={()=>toggle(d)} />;
  const isHome = view === 'home';

  const refreshButton=<button className="button outline" disabled={refreshing||loading} onClick={()=>void refreshRecommendations()}>{refreshing?'正在换一批…':newRecommendations?'有新推荐 · 换一批':'换一批推荐'}</button>;
  return <><div inert={watch ? true : undefined}>
    <header className={`site-header ${scrolled || !isHome ? 'solid' : ''}`}>
      <button className="wordmark" onClick={() => navigate('home')} aria-label="红果，回到首页">红果<span>HONGGUO</span></button>
      <nav aria-label="主导航">
        <button className={view === 'home' ? 'active' : ''} onClick={() => navigate('home')}>首页</button>
        <button className={view === 'browse' || view === 'search' ? 'active' : ''} onClick={() => navigate('browse')}>短剧片库</button>
        <button className={view === 'favorites' ? 'active' : ''} onClick={() => navigate('favorites')}>我的片单</button>
      </nav>
      <form className="search-bar" onSubmit={search} role="search"><Icon name="search" size={18} /><input aria-label="搜索短剧或粘贴官方链接" placeholder="搜索短剧、剧集链接" value={input} onChange={e => setInput(e.target.value)} /><button type="submit" className="sr-only">搜索</button></form>
      <button className="profile" aria-label="观看记录" title="观看记录" onClick={() => navigate('history')}>我</button>
    </header>

    <main>
      {isHome && <section className={`hero ${!hero ? 'hero-empty' : ''}`}>
        {hero?.cover && <img className="hero-image" fetchPriority="high" decoding="async" src={hero.cover} alt="" onLoad={e=>{e.currentTarget.style.visibility='visible'}} onError={e => { e.currentTarget.style.visibility = 'hidden'; }} />}
        <div className="hero-shade" />
        <div className="hero-copy">
          <p className="eyebrow"><span className="mini-brand">H</span> 你的私人短剧放映室</p>
          {loading&&!hero ? <><div className="skeleton hero-title-skeleton" /><div className="skeleton hero-text-skeleton" /><p className="hero-caption">正在为你寻找好故事…</p></> : hero ? <>
            <p className="hero-kicker">今日，就从这部开始</p><h1 title={hero.title}>{hero.title}</h1>
            <div className="hero-meta"><span>红果短剧</span>{hero.episodeCount > 0 && <span>共 {hero.episodeCount} 集</span>}<span className="outline-label">竖屏故事</span></div>
            <p className="hero-description">{hero.description || '把零散的时间，留给一个好故事。选一部喜欢的短剧，随时开始，接着上次的情节继续看。'}</p>
            <div className="hero-actions"><button className="button light" onClick={() => play(hero)}><Icon name="play" />{library.history.some(r => r.drama.id === hero.id) ? '继续观看' : '立即播放'}</button><button className="button glass" onClick={() => setSelected(hero.id)}><Icon name="info" />详细信息</button></div>
          </> : <><h1>好故事，<br />总有下一集。</h1><p className="hero-description">你的私人短剧片库。搜索一部想看的剧，或者粘贴红果官方链接开始观看。</p></>}
        </div>
        <div className="hero-bottom"><span><i />个人放映室</span><span>把故事留给自己</span></div>
      </section>}

      <div className={`content ${!isHome ? 'content-inner' : ''}`}>
        {storageFailed && <div className="storage-warning" role="status">当前浏览器无法正常保存记录。你仍然可以观看，收藏和进度可能无法在刷新后保留。</div>}
        {isHome && officialHome.length>0 && <Row title="官网热播" subtitle="来自官网公开热播列表，保留官网顺序"><Carousel label="官网热播">{officialHome[0].items.map(renderCard)}</Carousel></Row>}
        {isHome&&officialError&&<p className="related-notice">{officialError}，下方仍可浏览游客推荐。</p>}
        {isHome && library.history.length > 0 && <Row title="接着上次的故事" subtitle="继续观看" action={() => navigate('history')}><Carousel kind="continue" label="继续观看">{library.history.slice(0, 8).map(record => <ContinueCard key={record.drama.id} record={record} onPlay={() => play(record.drama, record.episode)} onDetails={() => setSelected(record.drama.id)} />)}</Carousel></Row>}

        {view === 'favorites' || view === 'history' ? <>
          <div className="page-heading"><p className="eyebrow">只属于你的故事</p><h1>{view === 'favorites' ? '我的片单' : '继续观看'}</h1><p>{view === 'favorites' ? `${library.favorites.length} 部收藏，想看的时候就回来。` : `${library.history.length} 部观看记录${finishedCount ? `，已看完 ${finishedCount} 部的最近一集` : ''}。从上次停下的地方继续。`}</p></div>
          {view === 'favorites' ? library.favorites.length ? <div className="poster-grid">{library.favorites.map(d => <DramaCard key={d.id} drama={d} saved={true} progress={library.history.find(r => r.drama.id === d.id)} onDetails={() => setSelected(d.id)} onPlay={() => play(d)} onFavorite={() => toggle(d)} />)}</div> : <Empty icon="heart" title="把喜欢的故事，留在这里" text="在短剧卡片或详情页点击收藏，下次就能快速找到。" action={() => navigate('browse')} actionText="去片库逛逛" /> : library.history.length ? <div className="history-grid">{library.history.map(record => <ContinueCard key={record.drama.id} record={record} onPlay={() => play(record.drama, record.episode)} onDetails={() => setSelected(record.drama.id)} />)}</div> : <Empty icon="clock" title="你的下一段故事，还没开始" text="开始观看一部短剧，这里会自动记住你看到哪一集。" action={() => navigate('browse')} actionText="发现一部好剧" />}
        </> : <>
          {!isHome && <div className="page-heading"><p className="eyebrow">红果 · 短剧片库</p><h1>{view === 'search' ? `搜索「${query}」` : '找到你的下一部好剧'}</h1><p>{view === 'search' ? '来自红果的真实搜索结果' : '甜宠、古装、逆袭、悬疑，总有一个故事适合此刻。'}</p></div>}
          <div className="feed-toolbar"><p>{catalog.source}{catalog.notice ? ` · ${catalog.notice}` : ''}</p>{view==='browse'&&category==='all'&&refreshButton}</div>
          <div className="browse-heading"><div><h2>{isHome ? '值得一看的好故事' : view === 'search' ? '搜索结果' : '浏览短剧'}</h2>{isHome && <p>为每一个片刻，找到一个故事</p>}</div>{isHome && <div className="recommendation-actions">{refreshButton}<button className="link-button" onClick={() => navigate('browse')}>探索片库 <Icon name="chevron" size={16} /></button></div>}</div>
          {!isHome&&<div className="category-tabs type-tabs" aria-label="内容类型">{[['all','全部类型'],['live','真人剧'],['comic','漫剧']].map(([value,label])=><button key={value} className={contentType===value?'active':''} onClick={()=>{setContentType(value);if(isHome)setView('browse')}}>{label}</button>)}</div>}
          {view !== 'search' && <div className="category-tabs" aria-label="短剧题材">{categories.map(([id, title]) => <button key={id} className={category === id ? 'active' : ''} onClick={() => { setCategory(id); if (isHome) setView('browse'); }}>{title}</button>)}</div>}
          {loading&&!catalog.items.length ? <div className="poster-grid" aria-label="正在加载剧集" aria-busy="true">{Array.from({ length: 12 }, (_, i) => <div className="card-skeleton" key={i}><div className="skeleton" /><span className="skeleton" /></div>)}</div> : <>
            {error && <ErrorPanel message={error} onRetry={() => setReload(n => n + 1)} />}
            {catalog.items.length > 0 ? isHome ? <>
              <Carousel key={catalog.items[0]?.id} label="推荐短剧">{catalog.items.slice(0, 12).map(d => <DramaCard key={d.id} drama={d} saved={favorite(d)} progress={library.history.find(r => r.drama.id === d.id)} onDetails={() => setSelected(d.id)} onPlay={() => play(d)} onFavorite={() => toggle(d)} />)}</Carousel>
              {catalog.items.length > 12 && <Row title="还有这些好故事" subtitle="再看一眼，也许就心动"><Carousel label="更多短剧">{catalog.items.slice(12, 24).map(d => <DramaCard key={d.id} drama={d} saved={favorite(d)} progress={library.history.find(r => r.drama.id === d.id)} onDetails={() => setSelected(d.id)} onPlay={() => play(d)} onFavorite={() => toggle(d)} />)}</Carousel></Row>}
              {catalog.items.length>24&&<VirtualGrid>{catalog.items.slice(24).map(renderCard)}</VirtualGrid>}
              <div className="library-invitation"><div><span className="eyebrow">故事不止于此</span><h2>下一部心动，等你发现。</h2><p>去片库看看，找到属于你的下一段故事。</p></div><button className="button outline" onClick={() => navigate('browse')}>浏览全部短剧 <Icon name="grid" size={18} /></button></div>
            </> : <>{view==='search' ? <><h3 className="result-heading">标题匹配</h3>{!catalog.items.some(d=>d.match==='exact'||d.match==='title')&&<p className="muted search-empty">暂未找到匹配剧名，可以继续加载或查看下方相关结果。</p>}<VirtualGrid>{[...catalog.items.filter(d=>d.match==='exact'),...catalog.items.filter(d=>d.match==='title')].map(renderCard)}</VirtualGrid>{catalog.items.some(d=>d.match==='related'||!d.match)&&<><h3 className="result-heading">相关短剧 · 非准确匹配</h3><VirtualGrid>{catalog.items.filter(d=>d.match==='related'||!d.match).map(renderCard)}</VirtualGrid></>}</> : <VirtualGrid>{catalog.items.map(renderCard)}</VirtualGrid>}</> : !error && <Empty icon="search" title="暂时没有找到这段故事" text="试试更短的剧名，或者换一个题材。也可以在搜索框粘贴官方剧集链接。" />}
            {catalog.hasMore && <div ref={sentinel} className="load-more"><button className="button outline" onClick={loadMore} disabled={moreLoading}>{moreLoading ? '正在加载…' : '再发现一些'}</button></div>}
          </>}
        </>}
        <footer className="site-footer"><div><span className="footer-brand">红果</span><span>小屏故事，大有看头。</span></div><div><span>个人自用 · 本机保存观看记录</span><a href="/verify/" target="_blank" rel="noreferrer">视频源诊断</a></div><p>非官方个人播放器，剧集资料与视频来自红果内容服务。<button className="link-button reset-profile" onClick={async()=>{if(!window.confirm('重置当前浏览器的推荐身份？收藏和观看记录会保留。'))return;try{await fetch('/api/profile',{method:'DELETE'}).then(r=>{if(!r.ok)throw new Error('重置失败，请重试')});clearHomeSnapshot(window.localStorage);feedFetchedAt.current=0;metadataSeen.current.clear();setCatalog({items:[],hasMore:false,source:''});setReload(n=>n+1)}catch(e){setError((e as Error).message)}}}>重置推荐身份</button></p></footer>
      </div>
    </main>
    </div>{selected && <DetailModal id={selected} onClose={() => setSelected(null)} onPlay={play} saved={d => favorite(d)} onFavorite={toggle} history={library.history} quality={library.quality||'best'} />}
    {watch && <Watch initial={watch.drama} initialEpisode={watch.episode} library={library} updateLibrary={updateLibrary} onClose={() => setWatch(null)} />}
  </>;
}

function DramaCard({ drama, saved, progress, onDetails, onPlay, onFavorite }: { drama: Drama; saved: boolean; progress?: WatchRecord; onDetails: () => void; onPlay: () => void; onFavorite: () => void }) {
  const count = drama.episodeCount > 0 ? `共 ${drama.episodeCount} 集` : '查看剧集详情';
  const caption = progress ? `看到第 ${progress.episode} 集 · ${count}` : `${count}${saved ? ' · 已收藏' : ''}`;
  return <article className="drama-card" data-drama-id={drama.id}><div className="poster-wrap"><button className="poster-button" title={drama.title} onClick={onDetails} aria-label={`查看《${drama.title}》详情`}><Poster drama={drama} /><span className="poster-vignette" /><span className="poster-brand">红果<span>短剧</span></span>{(drama.contentType==='live'||drama.contentType==='comic')&&<span className="content-type-badge">{drama.contentType==='live'?'真人剧':'漫剧'}</span>}<span className="poster-count">{drama.episodeCount > 0 ? `${drama.seasonIndex ? `第 ${drama.seasonIndex} 季 · ` : ''}${drama.episodeCount} 集` : '短剧'}</span></button><div className="card-quick"><button className="round-button play-round" aria-label={`播放《${drama.title}》`} onClick={onPlay}><Icon name="play" size={18} /></button><button className="round-button" aria-label={`${saved ? '取消收藏' : '收藏'}《${drama.title}》`} aria-pressed={saved} onClick={onFavorite}><Icon name={saved ? 'check' : 'plus'} size={18} /></button></div></div><button className="card-name poster-title" title={drama.title} onClick={onDetails}>{drama.title}</button><p className="card-caption" title={caption}>{caption}</p></article>;
}
function Poster({ drama }: { drama: Drama }) {
  const [failed, setFailed] = useState(false);
  return drama.cover && !failed ? <img src={drama.cover} alt={drama.title} loading="lazy" onError={() => setFailed(true)} /> : <div className="poster-fallback"><span>红果短剧</span><strong>{drama.title}</strong></div>;
}
function ContinueCard({ record, onPlay, onDetails }: { record: WatchRecord; onPlay: () => void; onDetails: () => void }) {
  const percentage = record.duration ? Math.min(100, record.seconds / record.duration * 100) : 0;
  return <article className="continue-card"><button className="continue-image" onClick={onPlay} aria-label={`继续观看《${record.drama.title}》第 ${record.episode} 集`}><Poster drama={record.drama} /><span className="continue-overlay"><span className="round-button play-round"><Icon name="play" /></span></span><span className="progress-track"><i style={{ width: `${percentage}%` }} /></span></button><div><button className="card-name" onClick={onDetails}>{record.drama.title}</button><p>第 {record.episode} 集 <span>· {record.completed ? '本集已看完' : `已看 ${Math.floor(record.seconds / 60)}:${String(Math.floor(record.seconds % 60)).padStart(2, '0')}`}</span></p></div></article>;
}
function Row({ title, subtitle, children, action }: { title: string; subtitle?: string; children: ReactNode; action?: () => void }) {
  return <section className="story-section"><div className="browse-heading"><div><h2>{title}</h2>{subtitle && <p>{subtitle}</p>}</div>{action && <button className="link-button" onClick={action}>查看全部 <Icon name="chevron" size={16} /></button>}</div>{children}</section>;
}
export function ErrorPanel({ message, onRetry }: { message: string; onRetry: () => void }) {
  return <div className="error-panel" role="alert"><div><strong>故事暂时没能加载</strong><p>{message}</p></div><button className="button outline" onClick={onRetry}><Icon name="retry" size={17} />重新尝试</button></div>;
}
function Empty({ icon, title, text, action, actionText }: { icon: 'heart' | 'clock' | 'search'; title: string; text: string; action?: () => void; actionText?: string }) {
  return <div className="empty-state"><span className="empty-icon"><Icon name={icon} size={30} /></span><h2>{title}</h2><p>{text}</p>{action && <button className="button red" onClick={action}>{actionText}</button>}</div>;
}

function DetailModal({ id: initialID, onClose, onPlay, saved, onFavorite, history, quality }: { id: string; onClose: () => void; onPlay: (d: Drama, n?: number) => void; saved: (d: Drama) => boolean; onFavorite: (d: Drama) => void; history: WatchRecord[];quality:string }) {
  const [id,setID]=useState(initialID);
  useDetailPrewarm(id,history.find(r=>r.drama.id===id)?.episode||1,quality);
  const dialog = useRef<HTMLDialogElement>(null);
  const [detail, setDetail] = useState<Detail | null>(null);
  const [error, setError] = useState('');
  const [retry, setRetry] = useState(0);
  const [related,setRelated]=useState<Related|null>(null);
  const [relatedError,setRelatedError]=useState('');
  const [episodePage, setEpisodePage] = useState(0);
  useEffect(() => { const d = dialog.current!; d.showModal(); return () => { d.close(); }; }, []);
  useEffect(() => {
    const controller = new AbortController(); setDetail(null); setError('');
    getJSON<Detail>(`/api/series?id=${id}`, controller.signal).then(setDetail).catch(e => { if (!controller.signal.aborted) setError(e.message); });
    return () => controller.abort();
  }, [id, retry]);
  useEffect(()=>{const controller=new AbortController();setRelated(null);setRelatedError('');getJSON<Related>(`/api/related?id=${id}`,controller.signal).then(setRelated).catch(e=>{if(!controller.signal.aborted)setRelatedError(e.message)});return()=>controller.abort()},[id,retry]);
  const resume = history.find(r => r.drama.id === id);
  const available = detail?.episodes.find(e => e.number === (resume?.episode ?? 1) && e.state === 'listed') || detail?.episodes.find(e => e.state === 'listed');
  return <dialog ref={dialog} className="detail-dialog" onCancel={onClose} onClick={e => { if (e.target === e.currentTarget) onClose(); }} aria-labelledby="detail-title">
    <div className="detail-content"><button className="round-button close-modal" onClick={onClose} aria-label="关闭详情"><Icon name="close" /></button>
      {detail ? <>
        <div className="detail-art"><Poster drama={detail} /><div className="detail-art-shade" /><div className="detail-art-copy"><p className="eyebrow">红果 · 短剧</p><h2 id="detail-title">{detail.title}</h2><p className="season-summary">{detail.seasonIndex?`第 ${detail.seasonIndex} 季 · `:''}{related ? ` ${related.seasonsComplete?'共':'已找到'} ${related.seasons.filter(s=>s.confirmed).length} 季 · ${related.seasons.filter(s=>s.confirmed&&s.status!=='coming_soon').length} 季已上线，${related.seasons.filter(s=>s.confirmed&&s.status==='coming_soon').length} 季待上线` : relatedError?'季信息暂不可用':'正在读取季信息…'}</p><div className="detail-actions"><button className="button light" disabled={!available} onClick={() => onPlay(detail, available!.number)}><Icon name="play" />{resume && available?.number === resume.episode ? '继续观看' : '立即播放'}</button><button className="round-button" aria-label={saved(detail) ? '取消收藏' : '加入我的片单'} aria-pressed={saved(detail)} onClick={() => onFavorite(detail)}><Icon name={saved(detail) ? 'check' : 'plus'} /></button></div></div></div>
        <div className="season-top"><h3>同系列各季</h3>{relatedError&&<button className="link-button" onClick={()=>setRetry(n=>n+1)}>重试季信息</button>}{related ? <>{related.seasons.length ? <div className="season-list">{related.seasons.map(season=><button key={season.id} className={season.id===id?'active':''} disabled={season.id===id} onClick={()=>{setEpisodePage(0);setID(season.id);dialog.current?.scrollTo({top:0})}}><strong>{season.seasonIndex ? `第 ${season.seasonIndex} 季` : season.title}</strong><span>{season.confirmed?'已确认系列关系':'可能相关 · 关系未确认'} · {season.status==='coming_soon'?'即将上线':season.episodeCount ? `${season.episodeCount} 集`:'查看详情'}</span></button>)}</div>:<p className="muted">官方暂未提供其他季。</p>}</>:<p className="muted">{relatedError||'正在读取系列资料…'}</p>}
</div><div className="detail-body"><div className="detail-meta"><span className="green-text">{detail.status === 'finished' ? '已完结' : '红果短剧'}</span><span>共 {detail.episodeCount} 集</span><span className="outline-label">竖屏</span></div><div className="drama-tags">{detail.tags?.map(t=><span key={t}>{t}</span>)}{detail.seasonIndex ? <span>第 {detail.seasonIndex} 季</span>:null}</div><p className="detail-description">{detail.description || '官方暂未提供剧情简介。'}</p><div className="episode-heading"><h3>剧集</h3><span>{detail.episodes.length} 集目录</span>{detail.episodes.length > 30 && <select aria-label="选择分集范围" value={episodePage} onChange={e => setEpisodePage(Number(e.target.value))}>{Array.from({ length: Math.ceil(detail.episodes.length / 30) }, (_, i) => <option key={i} value={i}>{i * 30 + 1}–{Math.min((i + 1) * 30, detail.episodes.length)} 集</option>)}</select>}</div><div className="episode-grid">{detail.episodes.slice(episodePage * 30, (episodePage + 1) * 30).map(e => <button key={e.id} disabled={e.state !== 'listed'} className={resume?.episode === e.number ? 'watched' : ''} onClick={() => onPlay(detail, e.number)} aria-label={`播放第 ${e.number} 集`}>{e.number}</button>)}</div>{!available && <p className="muted">当前接口未提供可播放分集。</p>}
        <div className="related-section">        {related&&<><p className="related-notice">{related.notice}</p>{related.similar.length>0&&<><h3>同题材短剧</h3><Carousel label="同题材短剧">{related.similar.map(d=><DramaCard key={d.id} drama={d} saved={saved(d)} onDetails={()=>setID(d.id)} onPlay={()=>onPlay(d,1)} onFavorite={()=>onFavorite(d)} />)}</Carousel></>}<h3>官方推荐好剧</h3><Carousel label="详情官方推荐">{related.recommended.map(d=><DramaCard key={d.id} drama={d} saved={saved(d)} onDetails={()=>setID(d.id)} onPlay={()=>onPlay(d,1)} onFavorite={()=>onFavorite(d)} />)}</Carousel></>}
        </div></div>
      </> : <div className="modal-loading"><h2 id="detail-title">{error ? '暂时无法打开这部短剧' : '正在打开故事…'}</h2>{error ? <ErrorPanel message={error} onRetry={() => setRetry(n => n + 1)} /> : <span className="spinner" />}</div>}
    </div>
  </dialog>;
}
