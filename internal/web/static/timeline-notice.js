'use strict';
// Tells an open home page about posts archived meanwhile, and marks where
// reading stopped last time. The position is kept per tab in this browser.
const readStorageKey='xm-read-position',newPostsIntervalMS=30000,readPagesLimit=20;
let readPositions={},readMarkerID='',readReturnPending=false,readReturnBusy=false,newPosts=0,newPostsChecking=false,readTimer=null;
try{readPositions=JSON.parse(localStorage.getItem(readStorageKey))||{};}catch(_){/* Unreadable or blocked storage only loses the marker. */}

// Newer posts have longer or, at equal length, greater IDs.
function comparePostIDs(a,b){return a.length-b.length||(a<b?-1:a>b?1:0);}
function readSection(){return state.timelineTab||'all';}
// Only the plain home tabs have a reading position; a search is not a place.
function isReadingList(){
 return state.authenticated&&state.view==='home'&&!state.focusPost&&['','following'].includes(state.timelineTab)
  &&!$('search').value&&!$('kind-filter').value&&!$('date-from').value&&!$('date-to').value;
}
function readingListLoaded(){return isReadingList()&&!!state.postsQuery&&state.postsQuery===timelineQueryKey();}
function readingCards(){return [...$('posts').querySelectorAll(':scope>article[data-post-id]')];}
function storeReadPosition(id){
 if(!id||readPositions[readSection()]===id)return;
 readPositions[readSection()]=id;
 try{localStorage.setItem(readStorageKey,JSON.stringify(readPositions));}catch(_){/* See above. */}
}
function rememberReadPosition(){
 clearTimeout(readTimer);readTimer=null;
 if(!readingListLoaded()||$('timeline-panel').inert)return;
 // Looking at the top of a new list is not a reason to forget the old place.
 if(scrollY<=1&&readReturnPending)return;
 const cards=readingCards();
 storeReadPosition((scrollY<=1?cards[0]:cards.find(card=>card.getBoundingClientRect().bottom>120))?.dataset.postId);
}
// Called whenever a list is read from its start.
function beginReadingList(){
 rememberReadPosition();
 newPosts=0;readReturnBusy=false;
 readMarkerID=isReadingList()?String(readPositions[readSection()]||''):'';
 if(!/^\d{1,64}$/.test(readMarkerID))readMarkerID='';
 readReturnPending=!!readMarkerID;
 renderTimelineNotice();
}
// Called after every page: puts the marker above the post read last.
function placeReadMarker(){
 if(!isReadingList())return;
 const cards=readingCards();
 if(!readMarkerID){if(cards.length&&!readPositions[readSection()])storeReadPosition(cards[0].dataset.postId);return;}
 if($('posts').querySelector('.read-marker'))return;
 const index=cards.findIndex(card=>comparePostIDs(card.dataset.postId,readMarkerID)<=0);
 if(index===0||(index<0&&!state.hasMore))readReturnPending=false;
 if(index>0)cards[index].insertAdjacentHTML('beforebegin','<div class="read-marker" role="separator"><span>上次读到这里</span></div>');
}
function syncTimelineNotice(){
 if(readReturnPending&&readingListLoaded()){
  const marker=$('posts').querySelector('.read-marker');
  // A marker within a short scroll is found without help.
  if(marker&&marker.getBoundingClientRect().top<innerHeight*1.5)readReturnPending=false;
 }
 renderTimelineNotice();
}
function renderTimelineNotice(){
 const shown=isReadingList(),fresh=$('new-posts'),back=$('read-return');
 fresh.hidden=!shown||!newPosts;
 back.hidden=$('read-return-close').hidden=!shown||!readReturnPending||!state.postIDs.size;
 const label=newPosts>999?'有 999+ 条新动态':`有 ${newPosts} 条新动态`;
 if(newPosts&&fresh.textContent!==label)fresh.textContent=label;
 back.disabled=readReturnBusy;back.textContent=readReturnBusy?'正在查找…':'回到上次读到的位置';
 $('timeline-notice').hidden=fresh.hidden&&back.hidden;
}
// The server counts the posts down to the last one shown here. Whatever exceeds
// the number shown was archived later, including posts between older ones.
async function checkNewPosts(){
 if(newPostsChecking||document.hidden||state.postsLoading||state.postsError||!readingListLoaded())return;
 const cards=readingCards();if(!cards.length)return;
 const request=state.postRequest,known=state.postIDs.size,query=state.postsQuery;
 const q=new URLSearchParams({from:cards.at(-1).dataset.postId,section:state.timelineTab});
 if(repostsHidden())q.set('reposts','0');
 newPostsChecking=true;
 try{
  const {count}=await api('/posts/newer?'+q);
  if(request!==state.postRequest||known!==state.postIDs.size||query!==state.postsQuery)return;
  newPosts=Math.max(0,count-known);renderTimelineNotice();
 }catch(_){/* A missed check is repeated; the page itself keeps working. */}
 finally{newPostsChecking=false;}
}
async function showNewPosts(){
 if(await refreshPosts({preserve:true})){
  window.scrollTo({top:0,behavior:'instant'});
  // Judge the distance to the marker from the top, not from where the click was.
  const newest=readingCards()[0]?.dataset.postId;
  readReturnPending=!!readMarkerID&&!!newest&&comparePostIDs(newest,readMarkerID)>0;
 }
 syncTimelineNotice();
}
async function returnToReadPosition(){
 if(readReturnBusy)return;
 const request=state.navRequest,query=timelineQueryKey(),marker=readMarkerID;
 const current=()=>request===state.navRequest&&query===timelineQueryKey()&&marker===readMarkerID&&readReturnPending;
 const find=()=>$('posts').querySelector('.read-marker');
 readReturnBusy=true;renderTimelineNotice();
 for(let pages=0;pages<readPagesLimit&&current()&&!find()&&state.hasMore&&!state.postsError;pages++){
  const offset=state.offset;await loadMorePosts();if(state.offset===offset)break;
 }
 readReturnBusy=false;
 if(!current()){renderTimelineNotice();return;}
 const target=find();
 if(target){
  readReturnPending=false;
  window.scrollTo({top:scrollY+target.getBoundingClientRect().top-110,behavior:'instant'});
 }else if(!state.postsError)toast('上次读到的位置比较靠前，已先加载一部分，可再次点击继续查找');
 renderTimelineNotice();
}
$('new-posts').addEventListener('click',()=>action($('new-posts'),showNewPosts));
$('read-return').addEventListener('click',()=>void returnToReadPosition());
$('read-return-close').addEventListener('click',()=>{readReturnPending=false;renderTimelineNotice();rememberReadPosition();});
window.addEventListener('scroll',()=>{
 if(readTimer||!isReadingList())return;
 readTimer=setTimeout(()=>{rememberReadPosition();syncTimelineNotice();},200);
},{passive:true});
window.addEventListener('pagehide',()=>{if(readTimer)rememberReadPosition();});
document.addEventListener('visibilitychange',()=>{if(!document.hidden)void checkNewPosts();});
setInterval(()=>void checkNewPosts(),newPostsIntervalMS);
