package main

// bridgeJS is installed once per page load and exposes a small, stable API
// over MusicKit JS (the same library the Apple Music web player uses).
const bridgeJS = `if(!window.__amt){(()=>{
const M=()=>MusicKit.getInstance();
const sf=()=>M().storefrontId;
const art=(a,s)=>(a&&a.artwork&&a.artwork.url)?a.artwork.url.replace('{w}',s).replace('{h}',s):'';
const pick=x=>{const a=x.attributes||{};const pp=a.playParams||x.playParams||{};
 return {id:x.id,type:x.type,name:a.name||'',artist:a.artistName||a.curatorName||'',album:a.albumName||'',
  dur:Math.round((a.durationInMillis||0)/1000),art:art(a,600),
  cid:pp.catalogId||((x.type==='songs'||x.type==='song')?x.id:''),count:a.trackCount||0}};
const fetchAll=async(path,params,max)=>{let out=[],next=path,p=Object.assign({},params);
 while(next&&out.length<max){const r=await M().api.music(next,p);const d=r.data;out=out.concat(d.data||[]);next=d.next;p={};}
 return out.map(pick)};
window.__amt={
 ready:()=>!!(window.MusicKit&&MusicKit.getInstance&&MusicKit.getInstance()),
 authorized:()=>M().isAuthorized,
 state:()=>{const m=M();const n=m.nowPlayingItem;let np=null;
  if(n){np=pick(n);const pp=n.playParams||{};np.cid=pp.catalogId||(n.type==='song'?n.id:'');}
  return {auth:m.isAuthorized,st:m.playbackState,t:m.currentPlaybackTime||0,dur:m.currentPlaybackDuration||0,
   vol:m.volume,shuffle:m.shuffleMode,repeat:m.repeatMode,pos:m.queue.position,len:m.queue.length,np,sf:m.storefrontId}},
 lib:async(k)=>{const P={playlists:['/v1/me/library/playlists',{limit:100},1000],
   albums:['/v1/me/library/albums',{limit:100},2000],songs:['/v1/me/library/songs',{limit:100},3000],
   recent:['/v1/me/recent/played/tracks',{limit:30},30]}[k];return fetchAll(...P)},
 tracks:async(type,id)=>{const s=sf();const P={'library-playlists':'/v1/me/library/playlists/'+id+'/tracks',
   'library-albums':'/v1/me/library/albums/'+id+'/tracks','albums':'/v1/catalog/'+s+'/albums/'+id+'/tracks',
   'playlists':'/v1/catalog/'+s+'/playlists/'+id+'/tracks'}[type];return fetchAll(P,{limit:100},3000)},
 search:async(term)=>{const r=await M().api.music('/v1/catalog/'+sf()+'/search',{term,types:'songs,albums,playlists',limit:25});
   const R=r.data.results||{};return [].concat(...['songs','albums','playlists'].map(k=>((R[k]&&R[k].data)||[]).map(pick)))},
 playContainer:async(type,id,start)=>{const key={'library-playlists':'playlist','playlists':'playlist','library-albums':'album','albums':'album'}[type];
   await M().setQueue({[key]:id,startWith:start||0});await M().play();return true},
 playSongs:async(ids,start)=>{await M().setQueue({songs:ids,startWith:start||0});await M().play();return true},
 queue:()=>{const m=M();const its=m.queue.items||[];const p=Math.max(0,m.queue.position);return its.slice(p,p+200).map(pick)},
 jump:async(i)=>{const m=M();await m.changeToMediaAtIndex(Math.max(0,m.queue.position)+i);return true},
 toggle:async()=>{const m=M();if(m.playbackState===2)await m.pause();else await m.play();return true},
 next:async()=>{await M().skipToNextItem();return true},
 prev:async()=>{const m=M();if(m.currentPlaybackTime>3)await m.seekToTime(0);else await m.skipToPreviousItem();return true},
 seek:async(d)=>{const m=M();await m.seekToTime(Math.max(0,Math.min(m.currentPlaybackDuration-1,m.currentPlaybackTime+d)));return true},
 vol:(d)=>{const m=M();m.volume=Math.max(0,Math.min(1,Math.round((m.volume+d)*100)/100));return m.volume},
 shuffle:()=>{const m=M();m.shuffleMode=m.shuffleMode?0:1;return m.shuffleMode},
 repeat:()=>{const m=M();m.repeatMode=(m.repeatMode+1)%3;return m.repeatMode},
 stop:async()=>{await M().stop();return true},
 lyrics:async(cid)=>{try{const r=await M().api.music('/v1/catalog/'+sf()+'/songs/'+cid+'/lyrics');return r.data.data[0].attributes.ttml}catch(e){return ''}},
};})()}`
