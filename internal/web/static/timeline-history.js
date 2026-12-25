'use strict';
// Every browser history entry carries an id, so going back (browser button,
// phone gesture or the page's own button) returns to the same list, filters and
// reading position. Lists stay in memory only and are dropped on logout.
const timelineSnapshots=new Map();
const timelineSnapshotLimit=50,timelineSnapshotNodes=8,timelineResumeMS=30*60*1000;
let historyEntryID='',historyEntryHash='',historyDepth=0,resumeHome=false,pendingSearch=null,restoringEntryID='';
if('scrollRestoration' in history)history.scrollRestoration='manual';

function timelineAnchor(){
 for(const card of $('posts').children){
  if(!card.dataset.postId)continue;
  const rect=card.getBoundingClientRect();
  if(rect.bottom>0)return {id:card.dataset.postId,top:rect.top};
 }
 return null;
}
// Runs before navigate() resets anything, while the old page is still shown.
function saveTimelineEntry(){
 if(!historyEntryID||!['home','user'].includes(state.view))return;
 // A page left before it finished restoring keeps its earlier snapshot.
 if(restoringEntryID===historyEntryID&&timelineSnapshots.has(historyEntryID))return;
 if(typeof rememberReadPosition==='function')rememberReadPosition();
 const loaded=!!state.postsQuery&&state.postsQuery===timelineQueryKey()&&!threadContextLoading&&!threadRepliesLoading;
 const saved={view:state.view,target:state.target,focus:state.focusPost,time:Date.now(),scroll:scrollY,anchor:scrollY>0?timelineAnchor():null,
  tab:state.timelineTab,search:$('search').value,kind:$('kind-filter').value,from:$('date-from').value,to:$('date-to').value,query:timelineQueryKey(),
  offset:state.offset,cursor:state.cursor,total:state.total,hasMore:state.hasMore,ids:[...state.postIDs],nodes:null,
  thread:{next:threadContextNext,cursor:threadReplyCursor,more:threadRepliesMore,context:[...threadContextSeen],replies:[...threadReplySeen]}};
 if(loaded){
  closePostMenu();releaseTimelineMedia();
  saved.nodes=document.createDocumentFragment();saved.nodes.append(...$('posts').childNodes);
 }
 state.postsQuery='';
 timelineSnapshots.delete(historyEntryID);timelineSnapshots.set(historyEntryID,saved);
 while(timelineSnapshots.size>timelineSnapshotLimit)timelineSnapshots.delete(timelineSnapshots.keys().next().value);
 const withNodes=[...timelineSnapshots.values()].filter(item=>item.nodes);
 for(const item of withNodes.slice(0,-timelineSnapshotNodes))item.nodes=null;
}
// Identifies the entry being shown and returns what was saved for it, if any.
function enterTimelineEntry(){
 const known=history.state?.xm;
 if(known){historyEntryID=known;historyDepth=Number(history.state.depth)||0;}
 else{
  historyDepth=historyEntryID?historyDepth+1:0;
  historyEntryID=Date.now().toString(36)+Math.random().toString(36).slice(2);
  history.replaceState({xm:historyEntryID,depth:historyDepth},'');
 }
 historyEntryHash=location.hash;
 const resume=resumeHome,search=pendingSearch;resumeHome=false;pendingSearch=null;restoringEntryID='';
 if(!['home','user'].includes(state.view))return null;
 if(search)return {view:state.view,tab:search.tab,search:search.text,kind:'',query:'',offset:0,scroll:0,anchor:null,nodes:null};
 let saved=timelineSnapshots.get(historyEntryID);
 if(!saved&&resume&&!known&&state.view==='home'&&!state.focusPost){
  const latest=[...timelineSnapshots.values()].reverse().find(item=>item.view==='home'&&!item.focus);
  if(latest){
   saved=Date.now()-latest.time<timelineResumeMS?{...latest}:{...latest,nodes:null,offset:0,scroll:0,anchor:null};
   latest.nodes=null;timelineSnapshots.set(historyEntryID,saved);
  }
 }
 const target=state.view==='user'?location.hash.slice(6).toLowerCase():'';
 if(!saved||saved.view!==state.view||(saved.focus||'')!==state.focusPost||(saved.target||'')!==target)return null;
 restoringEntryID=historyEntryID;
 return saved;
}
async function restoreTimelineScroll(saved,request){
 const apply=()=>{
  const card=saved.anchor&&$('posts').querySelector(`:scope>[data-post-id="${CSS.escape(saved.anchor.id)}"]`);
  const top=card?scrollY+card.getBoundingClientRect().top-saved.anchor.top:saved.scroll;
  window.scrollTo({top,behavior:'instant'});
 };
 apply();const at=scrollY;
 // Photos and the profile header can still change the layout for a frame.
 await new Promise(resolve=>requestAnimationFrame(()=>requestAnimationFrame(resolve)));
 if(request===state.navRequest&&Math.abs(scrollY-at)<2)apply();
}
async function restoreTimeline(saved,request){
 const current=()=>request===state.navRequest&&state.authenticated;
 if(saved.nodes&&saved.query===timelineQueryKey()){
  state.postRequest++;state.postsLoading=false;state.postsError=false;state.postsRefreshError=false;
  Object.assign(state,{offset:saved.offset,cursor:saved.cursor,total:saved.total,hasMore:saved.hasMore,postIDs:new Set(saved.ids),postsQuery:saved.query});
  $('posts').replaceChildren(saved.nodes);saved.nodes=null;
  if(state.focusPost){
   const thread=saved.thread;postThreadSession++;
   threadContextNext=thread.next;threadReplyCursor=thread.cursor;threadRepliesMore=thread.more;
   threadContextSeen=new Set(thread.context);threadReplySeen=new Set(thread.replies);
  }
  updateTimelineEmpty();updateTimelineLoader();
  if(typeof checkNewPosts==='function')void checkNewPosts();
 }else{
  // The archive changed or the list was dropped from memory: read it again, as
  // far down as it was, with an upper bound on the number of pages.
  await refreshPosts();
  if(current()&&state.focusPost)await loadPostThread(state.focusPost,request);
  const query=timelineQueryKey();
  for(let pages=0;pages<20&&current()&&!state.focusPost&&state.hasMore&&!state.postsError&&state.offset<saved.offset&&state.postsQuery===query;pages++){
   const offset=state.offset;await loadMorePosts();if(state.offset===offset)break;
  }
  // Someone who already scrolled or searched meanwhile keeps their position.
  if(!current()||scrollY>0||timelineQueryKey()!==query){if(current())restoringEntryID='';return;}
 }
 // The list is back and is scrolled at once, so leaving again may save it.
 restoringEntryID='';
 await restoreTimelineScroll(saved,request);
}
// Cards on screen and in kept lists, so a change made on one page shows on all.
function timelineCards(selector){
 return [document,...[...timelineSnapshots.values()].map(item=>item.nodes).filter(Boolean)].flatMap(root=>[...root.querySelectorAll(selector)]);
}
function expireTimelineSnapshots(tab){
 for(const item of timelineSnapshots.values())if(!tab||(item.tab===tab&&!item.focus))item.nodes=null;
}
function clearTimelineSnapshots(){timelineSnapshots.clear();restoringEntryID='';resumeHome=false;pendingSearch=null;}

// Searches open as their own entry, so going back returns to the post.
function openTopicSearch(text){
 const user=state.view==='user';
 const hash=user?'#user/'+encodeURIComponent(state.target):'#home';
 const search={text,tab:user&&state.timelineTab==='replies'?'replies':user?'posts':''};
 history.pushState(null,'',hash);pendingSearch=search;
 navigate().catch(err=>toast(err.message,true));
}
document.addEventListener('click',event=>{
 if(event.defaultPrevented||event.button||event.ctrlKey||event.metaKey||event.shiftKey||event.altKey)return;
 const topic=event.target.closest('a[data-topic]');
 if(topic){event.preventDefault();openTopicSearch(topic.dataset.topic);return;}
 const link=event.target.closest('a[href^="#"]');if(!link||!state.authenticated)return;
 const hash=link.getAttribute('href');
 if(hash===(location.hash||'#home')){
  // Following a link to the current page would only discard its history entry.
  event.preventDefault();
  if(hash!=='#home'||state.view!=='home')return;
  if(scrollY>0)window.scrollTo({top:0,behavior:matchMedia('(prefers-reduced-motion: reduce)').matches?'instant':'smooth'});
  else if(!state.postsLoading)void refreshPosts({preserve:true});
 }else if(hash==='#home')resumeHome=true;
});
// Entries that share an address do not raise hashchange.
window.addEventListener('popstate',()=>{
 const id=history.state?.xm;
 if(state.authenticated&&id&&id!==historyEntryID&&location.hash===historyEntryHash)navigate().catch(err=>toast(err.message,true));
});
