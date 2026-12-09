'use strict';
(() => {
  const panel=$('timeline-panel'),indicator=$('timeline-pull');
  const label=indicator.querySelector('[role="status"]');
  const mobile=matchMedia('(max-width: 760px)');
  const controls='a,button,input,select,textarea,video,audio,[role="slider"],[contenteditable="true"],.video-slot';
  const threshold=64;
  let gesture=null,busy=false,sequence=0,timer=0,suppressClickUntil=0;
  const enabled=()=>mobile.matches&&state.authenticated&&!state.focusPost&&['home','user'].includes(state.view)
    &&!panel.inert&&!document.querySelector('dialog[open],.video-expanded')&&!document.fullscreenElement
    &&!(typeof mediaViewerOpen==='function'&&mediaViewerOpen())&&(window.visualViewport?.scale??1)===1;

  function show(phase,height,text){
    indicator.dataset.phase=phase;
    indicator.style.height=height+'px';
    indicator.style.setProperty('--pull-turn',Math.min(height/threshold,1)*180+'deg');
    if(label.textContent!==text)label.textContent=text;
  }
  function reset(){
    sequence++;clearTimeout(timer);gesture=null;busy=false;
    show('idle',0,'');
  }
  window.cancelTimelinePull=reset;
  function nestedScroller(target){
    for(let el=target;el&&el!==panel;el=el.parentElement){
      if(el.scrollHeight>el.clientHeight&&/(auto|scroll)/.test(getComputedStyle(el).overflowY))return true;
    }
    return false;
  }
  panel.addEventListener('touchstart',event=>{
    if(event.touches.length!==1){if(gesture)reset();return;}
    if(busy||!enabled()||state.postsLoading||scrollY>1||event.target.closest(controls)
      ||nestedScroller(event.target)||getSelection()?.isCollapsed===false)return;
    clearTimeout(timer);
    const touch=event.touches[0];
    gesture={id:touch.identifier,x:touch.clientX,y:touch.clientY,locked:false,height:0};
  },{passive:true});
  panel.addEventListener('touchmove',event=>{
    if(!gesture)return;
    if(event.touches.length!==1||!enabled()){reset();return;}
    const touch=event.touches[0];
    if(touch.identifier!==gesture.id){reset();return;}
    const dx=touch.clientX-gesture.x,dy=touch.clientY-gesture.y;
    if(!gesture.locked){
      if(Math.max(Math.abs(dx),Math.abs(dy))<8)return;
      if(dy<=0||dy<Math.abs(dx)*1.2||scrollY>1){gesture=null;return;}
      gesture.locked=true;
      // Horizontal swiping owns the panel transform; vertical pulling only
      // opens this spacer so the two gestures never share a transform.
      if(typeof cancelTimelineSwipe==='function')cancelTimelineSwipe();
    }
    if(!event.cancelable){reset();return;}
    event.preventDefault();
    suppressClickUntil=performance.now()+400;
    gesture.height=Math.min(96,Math.max(0,dy)*.45);
    const ready=gesture.height>=threshold;
    show(ready?'ready':'pulling',gesture.height,ready?'松开刷新':'下拉刷新');
  },{passive:false});
  panel.addEventListener('touchend',async ()=>{
    if(!gesture)return;
    const refresh=gesture.locked&&gesture.height>=threshold;
    gesture=null;
    if(!refresh){show('idle',0,'');return;}
    busy=true;
    const token=++sequence;
    show('refreshing',56,'正在刷新…');
    // Refresh the current archive query, keeping its tab/search/media filter.
    // Existing posts remain usable if the request fails.
    const ok=await refreshPosts({preserve:true});
    if(token!==sequence)return;
    show(ok?'success':'error',56,ok?'已更新':'刷新失败，请重试');
    timer=setTimeout(reset,ok?700:1600);
  },{passive:true});
  panel.addEventListener('touchcancel',()=>{if(gesture)reset();},{passive:true});
  panel.addEventListener('click',event=>{
    if(performance.now()<suppressClickUntil){event.preventDefault();event.stopImmediatePropagation();}
  },true);
  window.addEventListener('resize',reset);
  document.addEventListener('visibilitychange',()=>{if(document.hidden)reset();});
})();
