'use strict';
let imageGallery=[],imageIndex=0,galleryDrag=null,galleryTimer=null,galleryBusy=false,galleryTarget=null,galleryClosing=false,galleryOverflow='';
let galleryTimeline=false,gallerySession=0,galleryLoading=false;
let galleryZoom=1,galleryPanX=0,galleryPanY=0,viewerReturning=false,pageLeaving=false;
const galleryViewport=$('image-viewport'),galleryTrack=$('image-track');
function galleryPosition(offset=0,animate=false){
 galleryTrack.classList.toggle('animating',animate);
 galleryTrack.style.transform=`translate3d(calc(-100% + ${offset}px),0,0)`;
}
function applyGalleryZoom(){
 const image=$('large-image'),zoomed=galleryZoom>1,button=$('image-zoom');
 if(zoomed){
  // Keep the picture's edges from being dragged past the screen's.
  const limitX=Math.max(0,(image.offsetWidth*galleryZoom-galleryViewport.clientWidth)/2),limitY=Math.max(0,(image.offsetHeight*galleryZoom-galleryViewport.clientHeight)/2);
  galleryPanX=Math.max(-limitX,Math.min(limitX,galleryPanX));galleryPanY=Math.max(-limitY,Math.min(limitY,galleryPanY));
  image.style.transform=`translate3d(${galleryPanX}px,${galleryPanY}px,0) scale(${galleryZoom})`;
 }else{galleryZoom=1;galleryPanX=galleryPanY=0;image.style.removeProperty('transform');}
 galleryViewport.classList.toggle('zoomed',zoomed);
 button.setAttribute('aria-pressed',String(zoomed));button.setAttribute('aria-label',zoomed?'还原大小':'放大');button.title=zoomed?'还原大小（0）':'放大（双击或滚轮）';
}
function resetGalleryZoom(){galleryZoom=1;applyGalleryZoom();}
// Zooms around a point on the screen, so what is under the pointer stays there.
function zoomGallery(scale,x=innerWidth/2,y=innerHeight/2){
 if(galleryBusy||!imageGallery.length||!$('large-image').naturalWidth)return;
 const next=Math.max(1,Math.min(6,scale)),box=galleryViewport.getBoundingClientRect(),ratio=next/galleryZoom;
 const cx=x-box.left-box.width/2,cy=y-box.top-box.height/2;
 galleryPanX=cx-(cx-galleryPanX)*ratio;galleryPanY=cy-(cy-galleryPanY)*ratio;galleryZoom=next<1.02?1:next;
 applyGalleryZoom();
}
function toggleGalleryZoom(x,y){
 const image=$('large-image');
 zoomGallery(galleryZoom>1?1:Math.max(2,image.naturalWidth/Math.max(1,image.offsetWidth)),x,y);
}
function updateGalleryControls(){
 const previous=$('image-prev'),next=$('image-next');
 previous.hidden=next.hidden=imageGallery.length<2&&!(galleryTimeline&&state.hasMore);
 previous.disabled=imageIndex<=0;
 next.disabled=imageIndex>=imageGallery.length-1&&!(galleryTimeline&&state.hasMore);
 if(document.activeElement?.matches('.image-tool:disabled'))$('image-dialog').focus({preventScroll:true});
}
function galleryVerticalPosition(offset=0,animate=false){
 const progress=Math.min(1,Math.abs(offset)/Math.max(1,galleryViewport.clientHeight));
 galleryViewport.classList.toggle('animating',animate);
 galleryViewport.style.transform=`translate3d(0,${offset}px,0) scale(${1-progress*.15})`;
 $('image-dialog').style.backgroundColor=`rgba(0,0,0,${1-progress*.8})`;
 for(const control of $('image-dialog').querySelectorAll('.image-count,.media-download,.image-tool'))control.style.opacity=progress?String(1-progress):'';
}
function showGalleryImage(index){
 clearTimeout(galleryTimer);galleryTimer=null;galleryBusy=false;galleryTarget=null;galleryClosing=false;
 if(!imageGallery.length)return;
 imageIndex=Math.max(0,Math.min(index,imageGallery.length-1));
 resetGalleryZoom();
 refreshGalleryNeighbors();
 galleryPosition();galleryVerticalPosition();
 requestGalleryPrefetch();
}
function refreshGalleryNeighbors(){
 for(const [id,i] of [['gallery-before',imageIndex-1],['large-image',imageIndex],['gallery-after',imageIndex+1]]){
  const img=$(id),src=(id==='large-image'||canPrefetchMedia())?imageGallery[i]:null;
  if(src){if(img.getAttribute('src')!==src)img.src=src;}else img.removeAttribute('src');
 }
 $('large-image').alt=`已归档图片 ${imageIndex+1} / ${imageGallery.length}`;
 const current=imageGallery[imageIndex],download=$('image-download');
 download.hidden=!current?.startsWith('media/');
 if(download.hidden)download.removeAttribute('href');else download.href=current+(current.includes('?')?'&':'?')+'download=1';
 $('image-count').hidden=imageGallery.length<2;
 if(!galleryLoading)$('image-count').textContent=`${imageIndex+1} / ${imageGallery.length}`;
 updateGalleryControls();
}

function openGallery(images,index=0,timeline=false){
 if(!images.length)return;
 gallerySession++;galleryTimeline=timeline;galleryLoading=false;
 imageGallery=images;galleryDrag=null;showGalleryImage(index);
 if(!$('image-dialog').open){galleryOverflow=document.body.style.overflow;document.body.style.overflow='hidden';$('image-dialog').showModal();$('image-dialog').focus({preventScroll:true});enterViewerHistory();}
 requestGalleryPrefetch();
}
// The picture viewer and the expanded video share one history entry, so the back
// button closes them instead of leaving the page behind them.
function enterViewerHistory(){if(!history.state?.xmViewer)history.pushState({...history.state,xmViewer:true},'');}
function leaveViewerHistory(){if(history.state?.xmViewer&&!viewerReturning&&!pageLeaving){viewerReturning=true;history.back();}}
window.addEventListener('popstate',()=>{
 const returning=viewerReturning;viewerReturning=false;
 if(history.state?.xmViewer){
  // Moving forward into, or back over, a viewer that has already closed.
  if(!mediaViewerOpen())leaveViewerHistory();
 }else if(mediaViewerOpen()){
  if(returning)enterViewerHistory();
  else{closeTimelineGallery();collapseExpandedVideo();}
 }
});
// Closing a viewer while the page unloads must not start another navigation;
// its entry is dropped when the page is shown or loaded again.
window.addEventListener('pagehide',()=>{pageLeaving=true;});
window.addEventListener('pageshow',event=>{pageLeaving=false;if(event.persisted&&!mediaViewerOpen())leaveViewerHistory();});
if(history.state?.xmViewer)leaveViewerHistory();
function settleGallery(delta=0){
 if(galleryBusy||!imageGallery.length)return;
 if(galleryLoading&&delta)return;
 if(galleryTimeline){
  imageGallery=[...$('posts').querySelectorAll('[data-image]')].map(item=>item.dataset.image);
  if(delta>0&&imageIndex===imageGallery.length-1&&state.hasMore){loadNextGalleryImage();return;}
 }
 const target=Math.max(0,Math.min(imageIndex+delta,imageGallery.length-1));
 delta=target-imageIndex;if(delta)resetGalleryZoom();
 if(matchMedia('(prefers-reduced-motion: reduce)').matches){showGalleryImage(target);return;}
 galleryBusy=true;galleryTarget=target;
 // Commit the current drag position before animating to the adjacent slide.
 void galleryTrack.offsetWidth;
 galleryPosition(-delta*galleryViewport.clientWidth,true);
 galleryVerticalPosition(0,true);
 galleryTimer=setTimeout(()=>showGalleryImage(target),240);
}
function closeTimelineGallery(){if($('image-dialog').open)$('image-dialog').close();}
async function loadNextGalleryImage(){
 if(galleryLoading)return;
 const session=gallerySession,current=$('posts').querySelectorAll('[data-image]')[imageIndex];
 if(!current)return;
 galleryLoading=true;galleryPosition(0,true);
 $('image-count').hidden=false;$('image-count').textContent='正在查找下一张图片…';
 const next=await nextTimelineMedia(current,'[data-image]',()=>session===gallerySession&&$('image-dialog').open);
 if(session!==gallerySession||!$('image-dialog').open)return;
 galleryLoading=false;
 showGalleryImage(imageIndex);
 if(next)settleGallery(1);
}
function dismissGallery(direction=1){
 gallerySession++;galleryLoading=false;
 if(matchMedia('(prefers-reduced-motion: reduce)').matches){$('image-dialog').close();return;}
 galleryBusy=true;galleryClosing=true;
 galleryVerticalPosition((direction<0?-1:1)*galleryViewport.clientHeight,true);
 clearTimeout(galleryTimer);galleryTimer=setTimeout(()=>$('image-dialog').close(),240);
}
function stepGallery(delta){if(!galleryDrag)settleGallery(delta);}
function cancelGalleryDrag(){galleryDrag=null;if(!galleryBusy&&imageGallery.length&&galleryZoom===1)settleGallery();}
galleryViewport.addEventListener('pointerdown',event=>{
 if(!event.isPrimary){cancelGalleryDrag();return;}
 if(galleryBusy||!imageGallery.length||event.button!==0||(window.visualViewport?.scale||1)>1.01)return;
 galleryDrag={id:event.pointerId,x:event.clientX,y:event.clientY,dx:0,dy:0,axis:null,start:performance.now(),pan:galleryZoom>1?{x:galleryPanX,y:galleryPanY}:null};
 galleryViewport.setPointerCapture(event.pointerId);
});
galleryViewport.addEventListener('pointermove',event=>{
 const drag=galleryDrag;if(!drag||drag.id!==event.pointerId)return;
 const dx=event.clientX-drag.x,dy=event.clientY-drag.y;
 if(drag.pan){
  galleryPanX=drag.pan.x+dx;galleryPanY=drag.pan.y+dy;applyGalleryZoom();return;
 }
 if(!drag.axis){
  if(Math.max(Math.abs(dx),Math.abs(dy))<8)return;
  drag.axis=Math.abs(dy)>Math.abs(dx)?'vertical':'horizontal';
 }
 drag.dx=dx;drag.dy=dy;
 if(drag.axis==='vertical'){galleryVerticalPosition(dy);return;}
 const edge=(imageIndex===0&&dx>0)||(imageIndex===imageGallery.length-1&&dx<0);
 galleryPosition(Math.max(-galleryViewport.clientWidth,Math.min(galleryViewport.clientWidth,dx))*(edge ? .25 : 1));
});
galleryViewport.addEventListener('pointerup',event=>{
 const drag=galleryDrag;if(!drag||drag.id!==event.pointerId)return;
 galleryDrag=null;
 if(galleryViewport.hasPointerCapture(event.pointerId))galleryViewport.releasePointerCapture(event.pointerId);
 if(drag.pan)return;
 if(!drag.axis){
  // Nothing moved, so there is nothing to settle and a double click can zoom.
  if(event.pointerType!=='mouse')return;
  // Clicking the dark area around the picture closes it.
  const box=$('large-image').getBoundingClientRect();
  if(event.clientX<box.left||event.clientX>box.right||event.clientY<box.top||event.clientY>box.bottom)dismissGallery();
  return;
 }
 if(drag.axis==='vertical'){
  const threshold=Math.min(160,Math.max(80,galleryViewport.clientHeight*.18));
  const distance=Math.abs(drag.dy);
  if(distance>threshold||(distance>48&&performance.now()-drag.start<220))dismissGallery(drag.dy);else settleGallery();
  return;
 }
 const threshold=Math.min(80,Math.max(40,galleryViewport.clientWidth*.18));
 const swipe=drag.axis==='horizontal'&&(Math.abs(drag.dx)>threshold||(Math.abs(drag.dx)>24&&performance.now()-drag.start<220));
 settleGallery(swipe?(drag.dx<0?1:-1):0);
});
galleryViewport.addEventListener('pointercancel',cancelGalleryDrag);
galleryViewport.addEventListener('lostpointercapture',()=>{if(galleryDrag)cancelGalleryDrag();});
galleryViewport.addEventListener('dragstart',event=>event.preventDefault());
$('image-dialog').addEventListener('keydown',event=>{
 if(event.key==='ArrowLeft'){event.preventDefault();stepGallery(-1);}
 if(event.key==='ArrowRight'){event.preventDefault();stepGallery(1);}
 if(event.ctrlKey||event.metaKey||event.altKey)return;
 if(event.key==='+'||event.key==='='){event.preventDefault();zoomGallery(galleryZoom*1.5);}
 if(event.key==='-'){event.preventDefault();zoomGallery(galleryZoom/1.5);}
 if(event.key==='0'){event.preventDefault();resetGalleryZoom();}
});
galleryViewport.addEventListener('dblclick',event=>{event.preventDefault();toggleGalleryZoom(event.clientX,event.clientY);});
galleryViewport.addEventListener('wheel',event=>{
 event.preventDefault();if(galleryDrag)return;
 const delta=event.deltaY*(event.deltaMode?16:1);
 zoomGallery(galleryZoom*Math.exp(-Math.max(-120,Math.min(120,delta))*(event.ctrlKey?.01:.002)),event.clientX,event.clientY);
},{passive:false});
$('image-prev').addEventListener('click',()=>stepGallery(-1));
$('image-next').addEventListener('click',()=>stepGallery(1));
$('image-zoom').addEventListener('click',()=>toggleGalleryZoom());
$('image-close').addEventListener('click',()=>$('image-dialog').close());
window.addEventListener('resize',()=>{galleryDrag=null;if($('image-dialog').open){if(galleryClosing)$('image-dialog').close();else showGalleryImage(galleryTarget??imageIndex);}});
window.visualViewport?.addEventListener('resize',()=>{galleryViewport.style.touchAction=window.visualViewport.scale>1.01?'auto':'pinch-zoom';});
$('image-dialog').addEventListener('close',()=>{
 gallerySession++;galleryTimeline=false;galleryLoading=false;clearGalleryPrefetch();leaveViewerHistory();resetGalleryZoom();
 clearTimeout(galleryTimer);galleryTimer=null;galleryBusy=false;galleryTarget=null;galleryDrag=null;galleryClosing=false;
 imageGallery=[];imageIndex=0;galleryPosition();galleryVerticalPosition();
 for(const id of ['large-image','gallery-before','gallery-after'])$(id).removeAttribute('src');
 $('large-image').alt='已归档图片';document.body.style.overflow=galleryOverflow;observeTimelineEnd();
});
