'use strict';
let videoPlayRequest=0,expandedVideoShell=null,videoFullscreenRequest=0,videoPageOverflow='';
let videoDrag=null,videoTap=null,videoSwipePending=false,videoSuppressClick=false;
const videoRates=[.5,.75,1,1.25,1.5,2,3];
let videoRate=1;
let timelineAutoVideo=null,timelineVideoSlots=new Map(),timelineVideoBlocked=new WeakSet();
let timelineNearbySlots=new Set(),timelinePreloadedVideos=new Set(),timelinePreloadFailed=new WeakSet();
const timelinePreloadObserver='IntersectionObserver' in window?new IntersectionObserver(entries=>{
 for(const entry of entries)if(timelineVideoSlots.has(entry.target)){
  if(entry.isIntersecting)timelineNearbySlots.add(entry.target);else timelineNearbySlots.delete(entry.target);
 }
 syncTimelinePreload();
},{rootMargin:'300px 0px 600px 0px'}):null;
const timelineVideoObserver='IntersectionObserver' in window?new IntersectionObserver(entries=>{
 for(const entry of entries)if(timelineVideoSlots.has(entry.target))timelineVideoSlots.set(entry.target,entry.isIntersecting?entry.intersectionRatio:0);
 syncTimelineAutoplay();
},{threshold:[0,.25,.5,.75,1]}):null;
function observeTimelineVideos(){
 if(!timelineVideoObserver||(state.settings?.video_timeline_autoplay!==true&&state.settings?.video_timeline_preload!==true))return;
 for(const slot of timelineVideoSlots.keys())if(!slot.isConnected){timelineVideoObserver.unobserve(slot);timelinePreloadObserver?.unobserve(slot);timelineVideoSlots.delete(slot);timelineNearbySlots.delete(slot);}
 for(const slot of $('posts').querySelectorAll('.video-slot'))if(!timelineVideoSlots.has(slot)){timelineVideoSlots.set(slot,0);timelineVideoObserver.observe(slot);timelinePreloadObserver?.observe(slot);}
 syncTimelineAutoplay();
}
function releaseTimelinePreload(video,failed=false){
 timelinePreloadedVideos.delete(video);
 if(failed)timelinePreloadFailed.add(video);
 if(video.dataset.prefetch==='timeline'){
  delete video.dataset.prefetch;video.pause();video.removeAttribute('src');video.preload='none';video.load();
 }
}
function clearTimelinePreload(keep=null){
 for(const video of timelinePreloadedVideos)if(video!==keep)releaseTimelinePreload(video);
}
function syncTimelinePreload(){
 const allowed=state.settings?.video_timeline_preload===true&&state.authenticated&&['home','user'].includes(state.view)&&!document.hidden&&!expandedVideoShell&&!$('image-dialog').open;
 const candidates=allowed?[...timelineNearbySlots].filter(slot=>slot.isConnected).sort((a,b)=>Math.abs(a.getBoundingClientRect().top)-Math.abs(b.getBoundingClientRect().top)).map(slot=>slot.querySelector('video')).filter(video=>!timelinePreloadFailed.has(video)&&(!video.getAttribute('src')||video.dataset.prefetch==='timeline')).slice(0,2):[];
 const wanted=new Set(candidates);
 for(const video of timelinePreloadedVideos)if(!wanted.has(video))releaseTimelinePreload(video);
 for(const video of wanted)if(!timelinePreloadedVideos.has(video)){
  timelinePreloadedVideos.add(video);video.dataset.prefetch='timeline';video.preload='auto';
  video.defaultMuted=true;video.muted=true;video.playsInline=true;
  video.src=video.closest('.video-shell').querySelector('[data-video-src]').dataset.videoSrc;video.load();
 }
}
function syncTimelineAutoplay(){
 syncTimelinePreload();
 if(expandedVideoShell)return;
 const allowed=state.settings?.video_timeline_autoplay===true&&state.authenticated&&['home','user'].includes(state.view)&&!document.hidden&&!$('image-dialog').open;
 let next=null,best=0;
 if(allowed)for(const [slot,ratio] of timelineVideoSlots){
  const video=slot.querySelector('video');
  if(slot.isConnected&&ratio>=.5&&!timelineVideoBlocked.has(video)&&ratio>best){next=video;best=ratio;}
 }
 if(timelineAutoVideo&&timelineAutoVideo!==next){timelineAutoVideo.pause();timelineAutoVideo=null;}
 if(!next||timelineAutoVideo===next)return;
 timelineAutoVideo=next;
 if(next.getAttribute('src')&&!next.dataset.prefetch){next.loop=state.settings?.video_loop===true;playTimelineVideo(next,true);}
 else startTimelineVideo(next.closest('.video-shell').querySelector('[data-video-src]'),true);
}
function videoIcon(name){
 const paths={play:'<path d="m8 5 11 7-11 7Z" fill="currentColor" stroke="none"/>',pause:'<path d="M7 5h4v14H7zm6 0h4v14h-4z" fill="currentColor" stroke="none"/>',muted:'<path d="M11 5 6 9H3v6h3l5 4zM16 9l6 6m0-6-6 6"/>',sound:'<path d="M11 5 6 9H3v6h3l5 4zM15 8a6 6 0 0 1 0 8m3-11a10 10 0 0 1 0 14"/>',expand:'<path d="M9 3H3v6m12-6h6v6M3 15v6h6m12-6v6h-6"/>',download:'<path d="M12 3v12m-5-5 5 5 5-5M4 20h16"/>',collapse:'<path d="M3 9h6V3m12 6h-6V3M9 21v-6H3m12 6v-6h6"/>'};
 return `<svg viewBox="0 0 24 24" aria-hidden="true">${paths[name]||paths.play}</svg>`;
}
function videoHTML(post,src){
 return `<div class="video-slot"><div class="video-shell"><button type="button" class="video-load" data-video-src="${escape(src)}" aria-label="全屏播放 @${escape(post.username)} 的归档原视频"><span aria-hidden="true">▶</span><strong>播放原视频</strong><small>点击全屏播放 · 原始画质</small></button><video playsinline preload="none" tabindex="0" role="button" hidden aria-label="点击全屏显示视频" aria-expanded="false"></video><span class="video-loading" role="status" hidden>正在加载…</span><a class="media-download" data-video-action="download" href="${escape(src+(src.includes('?')?'&':'?')+'download=1')}" download aria-label="下载视频" title="下载视频">${videoIcon('download')}</a><span class="video-seek-hint" aria-hidden="true" hidden></span><div class="video-controls" hidden><button type="button" data-video-action="play" aria-label="播放">${videoIcon('play')}</button><input class="video-seek" type="range" min="0" max="1000" step="1" value="0" aria-label="视频播放进度" disabled><span class="video-time">0:00 / 0:00</span><button type="button" class="video-speed" data-video-action="speed" aria-label="播放速度" aria-expanded="false">倍速</button><button type="button" data-video-action="mute" aria-label="开启声音" aria-pressed="true">${videoIcon('muted')}</button><button type="button" data-video-action="fullscreen" aria-label="全屏显示">${videoIcon('expand')}</button><div class="video-speed-menu" role="group" aria-label="播放速度" hidden>${videoRates.map(rate=>`<button type="button" data-video-action="rate" data-rate="${rate}" aria-pressed="${rate===videoRate}">${rate}x</button>`).join('')}</div></div></div></div>`;
}
function videoTime(seconds){
 const value=Number.isFinite(seconds)?Math.max(0,Math.floor(seconds)):0;
 const hours=Math.floor(value/3600),minutes=Math.floor(value/60)%60;
 return (hours?hours+':'+String(minutes).padStart(2,'0'):Math.floor(value/60))+':'+String(value%60).padStart(2,'0');
}
function applyVideoRate(video){
 // load() restores playbackRate from defaultPlaybackRate, so keep both in step.
 video.defaultPlaybackRate=videoRate;video.playbackRate=videoRate;
}
function setVideoRate(rate){
 if(!videoRates.includes(rate))return;
 videoRate=rate;
 for(const video of document.querySelectorAll('#posts video[src]')){applyVideoRate(video);syncVideoControls(video);}
}
function setVideoSpeedMenu(shell,open){
 const menu=shell?.querySelector('.video-speed-menu');if(!menu||menu.hidden===!open)return false;
 menu.hidden=!open;
 const button=shell.querySelector('[data-video-action="speed"]');button.setAttribute('aria-expanded',String(open));
 if(open)for(const item of menu.querySelectorAll('[data-rate]'))item.setAttribute('aria-pressed',String(Number(item.dataset.rate)===videoRate));
 else if(menu.contains(document.activeElement))button.focus({preventScroll:true});
 return true;
}
// A full-width swipe covers a short video entirely, but stays precise on long ones.
function videoSwipeTime(start,dx,width,duration){
 const span=Math.min(duration,Math.max(120,duration/4));
 return Math.min(duration,Math.max(0,start+dx/Math.max(1,width)*span));
}
function seekVideo(video,time){
 if(!Number.isFinite(video.duration)||video.duration<=0)return;
 const ended=video.ended;
 video.currentTime=Math.min(video.duration,Math.max(0,time));
 // Seeking back from the end continues playback, as the finished video was not paused by the user.
 if(ended&&video.currentTime<video.duration){timelineVideoBlocked.delete(video);playTimelineVideo(video);}
 syncVideoControls(video);
}
function syncVideoControls(video){
 const shell=video.closest('.video-shell');if(!shell)return;
 const loaded=!!video.getAttribute('src')&&!video.dataset.prefetch,paused=video.paused||video.ended;
 shell.querySelector('.video-controls').hidden=!loaded;
 const play=shell.querySelector('[data-video-action="play"]');
 play.innerHTML=videoIcon(paused?'play':'pause');play.setAttribute('aria-label',paused?'播放':'暂停');
 const muted=video.muted||video.volume===0,mute=shell.querySelector('[data-video-action="mute"]');
 mute.innerHTML=videoIcon(muted?'muted':'sound');mute.setAttribute('aria-label',muted?'开启声音':'静音');mute.setAttribute('aria-pressed',String(muted));
 const speed=shell.querySelector('[data-video-action="speed"]');
 speed.textContent=videoRate===1?'倍速':videoRate+'x';speed.setAttribute('aria-label',`播放速度，当前 ${videoRate} 倍`);
 const seek=shell.querySelector('.video-seek'),duration=video.duration;
 const seeking=videoDrag?.shell===shell&&videoDrag.seekTime!=null,position=seeking?videoDrag.seekTime:video.currentTime;
 seek.disabled=!Number.isFinite(duration)||duration<=0;
 seek.value=seek.disabled?0:Math.round(position/duration*1000);
 shell.querySelector('.video-time').textContent=videoTime(position)+' / '+videoTime(duration);
 const hint=shell.querySelector('.video-seek-hint');hint.hidden=!seeking;
 if(seeking){
  const delta=Math.round(position-videoDrag.seekStart);
  hint.textContent=`${videoTime(position)} / ${videoTime(duration)}（${delta<0?'−':'+'}${Math.abs(delta)} 秒）`;
 }
 const loading=shell.querySelector('.video-loading'),navigating=videoSwipePending&&shell===expandedVideoShell;
 loading.textContent=navigating?'正在查找下一条视频…':'正在加载…';
 loading.hidden=seeking||!navigating&&(!loaded||paused||video.readyState>=3);
 const expanded=shell===expandedVideoShell,full=shell.querySelector('[data-video-action="fullscreen"]');
 full.innerHTML=videoIcon(expanded?'collapse':'expand');full.setAttribute('aria-label',expanded?'返回时间线内嵌视频':'全屏显示');
 video.setAttribute('aria-label',expanded?`${paused?'点击继续播放':'点击暂停'}；左右滑动调整进度，上滑观看下一条，下滑返回时间线`:'点击全屏显示视频');video.setAttribute('aria-expanded',String(expanded));
}
// keepPrefetch is the video that takes over, which also keeps the history entry.
function collapseExpandedVideo(restoreFocus=true,keepPrefetch=null){
 clearVideoPrefetch(keepPrefetch);videoPrefetchOwner=null;
 const shell=expandedVideoShell;if(!shell)return;
 resetVideoDrag();videoTap=null;videoSwipePending=false;setVideoSpeedMenu(shell,false);
 expandedVideoShell=null;videoFullscreenRequest++;
 shell.classList.remove('video-expanded');shell.removeAttribute('role');shell.removeAttribute('aria-modal');shell.removeAttribute('aria-label');delete shell.dataset.nativeFullscreen;
 document.body.style.overflow=videoPageOverflow;
 if(document.fullscreenElement===shell)document.exitFullscreen().catch(()=>{});
 const video=shell.querySelector('video');syncVideoControls(video);
 video.loop=state.settings?.video_loop===true;
 if(state.settings?.video_timeline_autoplay===true)timelineAutoVideo=video;
 if(restoreFocus&&video.isConnected)video.focus({preventScroll:true});
 if(!keepPrefetch){observeTimelineEnd();if(typeof leaveViewerHistory==='function')leaveViewerHistory();}
}
function expandTimelineVideo(video){
 const shell=video.closest('.video-shell');if(!shell||expandedVideoShell===shell)return;
 if(expandedVideoShell)collapseExpandedVideo(false,video);
 clearTimelinePreload(video);
 if(timelineAutoVideo&&timelineAutoVideo!==video)timelineAutoVideo.pause();
 timelineAutoVideo=null;
 const request=++videoFullscreenRequest;
 expandedVideoShell=shell;videoPageOverflow=document.body.style.overflow;document.body.style.overflow='hidden';
 video.loop=state.settings?.video_loop===true&&state.settings?.video_auto_next!==true;
 shell.classList.add('video-expanded');shell.setAttribute('role','dialog');shell.setAttribute('aria-modal','true');shell.setAttribute('aria-label','视频播放器');
 syncVideoControls(video);video.focus({preventScroll:true});
 if(typeof enterViewerHistory==='function')enterViewerHistory();
 requestVideoPrefetch();
 // Keep the video in place (and keep its currentTime). iPhone/denied fullscreen
 // uses the fixed viewport layout instead of the OS player that intercepts taps.
 if(shell.requestFullscreen&&document.fullscreenEnabled){
  try{Promise.resolve(shell.requestFullscreen({navigationUI:'hide'})).then(()=>{
   if(request!==videoFullscreenRequest||expandedVideoShell!==shell){if(document.fullscreenElement===shell)document.exitFullscreen().catch(()=>{});}
  }).catch(()=>{});}catch{}
 }
}
function toggleVideoFullscreen(video){if(expandedVideoShell===video.closest('.video-shell'))collapseExpandedVideo();else expandTimelineVideo(video);}
function resetTimelineVideo(video,failed=false){
 if(failed)timelineVideoBlocked.add(video);
 const shell=video.closest('.video-shell');
 if(shell===expandedVideoShell)collapseExpandedVideo(false);
 delete video.dataset.playRequest;
 video.pause();video.removeAttribute('src');video.load();video.hidden=true;
 const button=shell?.querySelector('[data-video-src]');
 if(button){button.hidden=false;button.querySelector('strong').textContent=failed?'重试播放':'播放原视频';button.querySelector('small').textContent=failed?'视频加载失败，点击重试':'点击全屏播放 · 原始画质';}
 syncVideoControls(video);
}
function releaseTimelineMedia(){
 videoSuppressClick=false;
 timelineNearbySlots.clear();
 clearTimelinePreload();
 resetVideoPrefetch();
 videoTap=null;
 if(typeof closeTimelineGallery==='function')closeTimelineGallery();
 if(expandedVideoShell)collapseExpandedVideo(false);
 for(const video of document.querySelectorAll('#posts video[src]'))resetTimelineVideo(video);
 timelineVideoObserver?.disconnect();timelineVideoSlots.clear();timelineVideoBlocked=new WeakSet();timelineAutoVideo=null;
 timelinePreloadObserver?.disconnect();timelineNearbySlots.clear();timelinePreloadFailed=new WeakSet();
}
function playTimelineVideo(video,automatic=false){
 applyVideoRate(video);
 const request=video.dataset.playRequest=String(++videoPlayRequest);
 video.play().catch(err=>{
  if(!video.isConnected||video.dataset.playRequest!==request||!video.getAttribute('src')||err.name==='AbortError')return;
  // A delayed autoplay rejection must not restart a video after scrolling away,
  // opening a viewer, or explicitly pausing/playing it.
  if(automatic&&(timelineAutoVideo!==video||timelineVideoBlocked.has(video)||document.hidden||expandedVideoShell||$('image-dialog').open))return;
  if(err.name==='NotAllowedError'){
   if(automatic&&!video.muted){video.muted=true;playTimelineVideo(video,true);return;}
   timelineVideoBlocked.add(video);syncVideoControls(video);if(!automatic)toast('请点击下方播放按钮继续播放');return;
  }
  resetTimelineVideo(video,true);
 });
 syncVideoControls(video);
}
function toggleTimelinePlayback(video){
 if(video.paused||video.ended){timelineVideoBlocked.delete(video);if(video.ended)video.currentTime=0;playTimelineVideo(video);}
 else{timelineVideoBlocked.add(video);video.pause();}
 syncVideoControls(video);
}
function activateTimelineVideo(video){
 if(video.closest('.video-shell')===expandedVideoShell)toggleTimelinePlayback(video);
 else expandTimelineVideo(video);
}
function startTimelineVideo(button,automatic=false){
 const video=button.closest('.video-shell')?.querySelector('video');if(!video||(video.getAttribute('src')&&!video.dataset.prefetch))return;
 claimVideoPrefetch(video);video.preload='auto';
 video.defaultMuted=defaultVideoMuted();video.muted=defaultVideoMuted();video.playsInline=true;video.loop=state.settings?.video_loop===true;
 button.hidden=true;video.hidden=false;if(video.getAttribute('src')!==button.dataset.videoSrc)video.src=button.dataset.videoSrc;
 if(!automatic){timelineVideoBlocked.delete(video);expandTimelineVideo(video);}
 playTimelineVideo(video,automatic);
}
$('posts').addEventListener('click',event=>{
 const load=event.target.closest('[data-video-src]');if(load){event.preventDefault();startTimelineVideo(load);return;}
 const shell=event.target.closest('.video-shell');if(!shell)return;
 const video=shell.querySelector('video'),button=event.target.closest('[data-video-action]');
 const menuClosed=!event.target.closest('.video-speed-menu,[data-video-action="speed"]')&&setVideoSpeedMenu(shell,false);
 if(button?.dataset.videoAction==='download')return;
 if(button){
  event.preventDefault();
  switch(button.dataset.videoAction){
   case 'play':toggleTimelinePlayback(video);break;
   case 'mute':video.muted=!(video.muted||video.volume===0);if(!video.muted&&video.volume===0)video.volume=1;break;
   case 'speed':setVideoSpeedMenu(shell,shell.querySelector('.video-speed-menu').hidden);break;
   case 'rate':setVideoRate(Number(button.dataset.rate));setVideoSpeedMenu(shell,false);break;
   case 'fullscreen':toggleVideoFullscreen(video);break;
  }
  syncVideoControls(video);return;
 }
 if(event.target===video&&!videoSuppressClick&&!menuClosed)activateTimelineVideo(video);
});
function resetVideoDrag(){
 const drag=videoDrag;videoDrag=null;
 if(drag&&drag.shell.hasPointerCapture(drag.id))drag.shell.releasePointerCapture(drag.id);
 const video=expandedVideoShell?.querySelector('video');
 if(video){video.style.transform='';if(drag?.seekTime!=null)syncVideoControls(video);}
}
async function nextExpandedVideo(automatic=false){
 if(videoSwipePending||!expandedVideoShell)return;
 const shell=expandedVideoShell,request=videoFullscreenRequest;
 const active=()=>expandedVideoShell===shell&&request===videoFullscreenRequest&&(!automatic||(!document.hidden&&state.settings?.video_auto_next===true));
 videoSwipePending=true;
 syncVideoControls(shell.querySelector('video'));
 const next=await nextTimelineMedia(shell,'.video-shell',active);
 if(!active()){if(expandedVideoShell===shell){videoSwipePending=false;syncVideoControls(shell.querySelector('video'));}return;}
 if(!next){videoSwipePending=false;syncVideoControls(shell.querySelector('video'));if(!state.postsError)toast('已到当前时间线的最后一条视频');return;}
 // Finish the old native fullscreen exit before opening the next player, so
 // its fullscreenchange event cannot collapse the new player.
 if(document.fullscreenElement===shell){
  delete shell.dataset.nativeFullscreen;
  try{await document.exitFullscreen();}catch{}
  if(!active())return;
 }
 const video=next.querySelector('video');
 if(prefetchedVideo===video)prefetchedVideo=null;
 shell.querySelector('video').pause();collapseExpandedVideo(false,video);
 if(video.getAttribute('src')&&!video.dataset.prefetch){playTimelineVideo(video);expandTimelineVideo(video);}
 else startTimelineVideo(next.querySelector('[data-video-src]'));
}
$('posts').addEventListener('pointerdown',event=>{
 videoTap=null;
 if(!event.isPrimary){resetVideoDrag();return;}
 videoSuppressClick=false;
 const shell=event.target.closest('.video-shell');
 const tapTarget=event.target.closest('video,[data-video-action],[data-video-src]');
 if(shell&&tapTarget&&event.pointerType==='touch')videoTap={target:tapTarget,x:event.clientX,y:event.clientY};
 if(!shell||shell!==expandedVideoShell||event.button!==0||event.target.closest('.video-controls,.media-download')||(window.visualViewport?.scale||1)>1.01)return;
 // Capture only after movement so a stationary mouse click still targets the video.
 videoDrag={shell,id:event.pointerId,x:event.clientX,y:event.clientY,dx:0,dy:0,axis:null,seekTime:null,seekStart:0,start:performance.now()};
});
$('posts').addEventListener('pointermove',event=>{
 if(videoTap&&Math.max(Math.abs(event.clientX-videoTap.x),Math.abs(event.clientY-videoTap.y))>8)videoTap=null;
 const drag=videoDrag;if(!drag||drag.id!==event.pointerId)return;
 const dx=event.clientX-drag.x,dy=event.clientY-drag.y;
 if(!drag.axis){if(Math.max(Math.abs(dx),Math.abs(dy))<8)return;drag.axis=Math.abs(dy)>Math.abs(dx)?'vertical':'horizontal';drag.shell.setPointerCapture(event.pointerId);}
 drag.dx=dx;drag.dy=dy;videoSuppressClick=true;
 const video=drag.shell.querySelector('video');
 if(drag.axis==='vertical'){video.style.transform=`translate3d(0,${dy}px,0)`;return;}
 if(!Number.isFinite(video.duration)||video.duration<=0)return;
 // Preview only; the video seeks once on release so remote files are not requested repeatedly.
 if(drag.seekTime===null){drag.seekStart=video.currentTime;drag.seekX=drag.x+Math.sign(dx)*8;}
 drag.seekTime=videoSwipeTime(drag.seekStart,event.clientX-drag.seekX,drag.shell.clientWidth,video.duration);
 syncVideoControls(video);
});
$('posts').addEventListener('pointerup',event=>{
 const drag=videoDrag;if(!drag||drag.id!==event.pointerId)return;
 resetVideoDrag();
 if(drag.axis==='horizontal'){if(drag.seekTime!==null)seekVideo(drag.shell.querySelector('video'),drag.seekTime);return;}
 if(drag.axis!=='vertical')return;
 const distance=Math.abs(drag.dy),threshold=Math.min(160,Math.max(80,drag.shell.clientHeight*.18));
 if(distance>threshold||(distance>48&&performance.now()-drag.start<220)){
  // Complete touchend before changing the touched element's fullscreen layout.
  const request=videoFullscreenRequest;
  setTimeout(()=>{if(expandedVideoShell===drag.shell&&videoFullscreenRequest===request){if(drag.dy>0)collapseExpandedVideo();else void nextExpandedVideo();}},0);
 }
});
$('posts').addEventListener('pointercancel',()=>{videoTap=null;resetVideoDrag();});
$('posts').addEventListener('lostpointercapture',event=>{if(videoDrag?.shell===event.target)resetVideoDrag();});
// Handle stationary touches explicitly: browsers can suppress their synthetic
// click after a swipe. Prevent that click so play/mute buttons only fire once.
$('posts').addEventListener('touchend',event=>{
 const tap=videoTap;videoTap=null;
 if(!tap||!tap.target.isConnected||event.touches.length)return;
 event.preventDefault();tap.target.click();
},{passive:false});
$('posts').addEventListener('input',event=>{
 if(!event.target.matches('.video-seek'))return;
 const video=event.target.closest('.video-shell').querySelector('video');
 if(Number.isFinite(video.duration)&&video.duration>0){video.currentTime=Number(event.target.value)/1000*video.duration;syncVideoControls(video);}
});
for(const name of ['play','playing','pause','ended','timeupdate','loadedmetadata','durationchange','volumechange','waiting','canplay']){
 $('posts').addEventListener(name,event=>{
  if(!event.target.matches('video')||event.target.dataset.prefetch)return;
  if(event.target.closest('.video-shell')===expandedVideoShell){
   if(name==='waiting'||name==='pause')clearVideoPrefetch();
   if(name==='playing'||name==='canplay')requestVideoPrefetch();
   if(name==='ended'&&state.settings?.video_auto_next===true&&!document.hidden)void nextExpandedVideo(true);
  }
  if(name==='ended')timelineVideoBlocked.add(event.target);
  if(name==='play'&&!event.target.paused&&!expandedVideoShell&&state.settings?.video_timeline_autoplay===true)timelineAutoVideo=event.target;
  if(name==='play')for(const other of document.querySelectorAll('#posts video[src]'))if(other!==event.target)other.pause();
  syncVideoControls(event.target);
 },true);
}
$('posts').addEventListener('error',event=>{if(event.target.dataset.prefetch==='timeline'){releaseTimelinePreload(event.target,true);return;}if(event.target.dataset.prefetch){clearVideoPrefetch(null,true);return;}if(event.target.matches('video[src]'))resetTimelineVideo(event.target,true);},true);
$('posts').addEventListener('keydown',event=>{
 if(event.target.matches('video')&&(event.key==='Enter'||event.key===' ')){event.preventDefault();if(!event.repeat)activateTimelineVideo(event.target);}
});
document.addEventListener('pointerdown',event=>{
 for(const menu of document.querySelectorAll('#posts .video-speed-menu:not([hidden])')){
  const shell=menu.closest('.video-shell');if(!shell.contains(event.target))setVideoSpeedMenu(shell,false);
 }
});
document.addEventListener('fullscreenchange',()=>{
 if(!expandedVideoShell)return;
 if(document.fullscreenElement===expandedVideoShell)expandedVideoShell.dataset.nativeFullscreen='true';
 else if(expandedVideoShell.dataset.nativeFullscreen)collapseExpandedVideo();
});
document.addEventListener('keydown',event=>{
 if(!expandedVideoShell)return;
 if(event.key==='Escape'){event.preventDefault();if(!setVideoSpeedMenu(expandedVideoShell,false))collapseExpandedVideo();return;}
 if(event.target.matches('video')&&(event.key==='ArrowLeft'||event.key==='ArrowRight')){event.preventDefault();seekVideo(event.target,event.target.currentTime+(event.key==='ArrowLeft'?-5:5));return;}
 if(event.target.matches('video')&&event.key==='ArrowUp'){event.preventDefault();void nextExpandedVideo();return;}
 if(event.target.matches('video')&&event.key==='ArrowDown'){event.preventDefault();collapseExpandedVideo();return;}
 if(event.key==='Tab'){
  const items=[...expandedVideoShell.querySelectorAll('video,a[href],button:not([hidden]),input:not(:disabled)')].filter(el=>el.getClientRects().length);
  const first=items[0],last=items.at(-1);
  if(event.shiftKey&&(document.activeElement===first||!expandedVideoShell.contains(document.activeElement))){event.preventDefault();last?.focus();}
  else if(!event.shiftKey&&(document.activeElement===last||!expandedVideoShell.contains(document.activeElement))){event.preventDefault();first?.focus();}
 }
});
window.addEventListener('pagehide',releaseTimelineMedia);
document.addEventListener('visibilitychange',syncTimelineAutoplay);
$('image-dialog').addEventListener('toggle',syncTimelineAutoplay);
