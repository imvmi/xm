// Run with: node --test internal/web/testdata/timeline.test.cjs
const {test}=require('node:test');
const assert=require('node:assert/strict');
const vm=require('node:vm');
const fs=require('node:fs');
const path=require('node:path');
const source=fs.readFileSync(path.join(__dirname,'../static/app.js'),'utf8');
function fixture(){
 const notices=[],nodes=new Map(), requests=[], observer={disconnect(){this.targets=[]},observe(target){this.observed++;this.targets.push(target)},observed:0,targets:[]};
 const $=id=>{if(!nodes.has(id))nodes.set(id,{value:'',textContent:'',hidden:false,html:'',children:[],attrs:{},addEventListener(){},setAttribute(k,v){this.attrs[k]=v},replaceChildren(){this.html='';this.children=[]},insertAdjacentHTML(_,html){this.html+=html;this.children.push(...[...html.matchAll(/<article class="post" data-post-id="([^"]+)"/g)].map(m=>({id:m[1]})))},querySelector(){return $('heading')}});return nodes.get(id)};
 const state={authenticated:true,view:'user',target:'alice',timelineTab:'posts',postRequest:0,postIDs:new Set(),postsLoading:false,postsError:false,hasMore:false,offset:0,total:0};
 const ctx=vm.createContext({cancelPostReads:()=>{},isRequestAbort:err=>err?.name==='AbortError',state,$,window:{IntersectionObserver:true},IntersectionObserver:function(cb){observer.callback=cb;return observer},URLSearchParams,clearTimeout,searchTimer:null,number:String,escape:String,avatar:()=>'',userAvatar:()=>'',icon:()=>'',date:String,mediaHTML:()=>'',pollHTML:()=>'',quoteHTML:()=>'',releaseTimelineMedia:()=>{},toast:message=>notices.push(message),api:query=>new Promise((resolve,reject)=>requests.push({query,resolve,reject}))});
 vm.runInContext(source.slice(source.indexOf('function displayPostText('),source.indexOf("$('posts').addEventListener")),ctx);
 const page=(ids,total)=>({total,items:ids.map(id=>({id,username:'alice',text:`post-${id}`,media:[]}))});
 return {ctx,state,$,requests,observer,page,notices};
}
test('pull refresh preserves content until success and restarts the current query at the first page',async()=>{
 const f=fixture();let pending=f.ctx.refreshPosts();
 f.requests[0].resolve({...f.page(['3','2'],4),next_cursor:'2',has_more:true});await pending;
 f.$('search').value='post';f.$('kind-filter').value='photo';
 const html=f.$('posts').html;
 pending=f.ctx.refreshPosts({preserve:true});
 assert.equal(f.$('posts').html,html);assert.equal(f.state.postsLoading,true);
 assert.match(f.requests[1].query,/offset=0/);assert.doesNotMatch(f.requests[1].query,/before=/);
 assert.match(f.requests[1].query,/q=post/);assert.match(f.requests[1].query,/kind=photo/);
 assert.match(f.requests[1].query,/target=alice/);assert.match(f.requests[1].query,/section=posts/);
 assert.equal(f.ctx.loadMorePosts(),f.ctx.loadMorePosts());
 assert.equal(f.requests.length,2);
 f.requests[1].resolve({...f.page(['4','3'],-1),next_cursor:'3',has_more:true});assert.equal(await pending,true);
 assert.deepEqual([...f.state.postIDs],['4','3']);assert.equal(f.state.offset,2);assert.equal(f.state.cursor,'3');
 assert.doesNotMatch(f.$('posts').html,/post-2/);
});
test('failed pull retains posts and pagination state; retry reloads first page even for a completed feed',async()=>{
 const f=fixture();let pending=f.ctx.refreshPosts();
 f.requests[0].resolve({...f.page(['3','2'],2),next_cursor:'2',has_more:false});await pending;
 const html=f.$('posts').html;
 pending=f.ctx.refreshPosts({preserve:true});f.requests[1].reject(Error('offline'));
 assert.equal(await pending,false);assert.equal(f.$('posts').html,html);
 assert.equal(f.state.offset,2);assert.equal(f.state.cursor,'2');assert.equal(f.state.hasMore,false);
 f.observer.callback([{isIntersecting:true}]);assert.equal(f.requests.length,2);
 pending=f.ctx.loadMorePosts();assert.match(f.requests[2].query,/offset=0/);assert.doesNotMatch(f.requests[2].query,/before=/);
 f.requests[2].resolve(f.page(['4'],1));await pending;
 assert.deepEqual([...f.state.postIDs],['4']);assert.equal(f.state.postsRefreshError,false);
});
test('a stale pull refresh cannot replace the new tab or its cursor',async()=>{
 const f=fixture();let pending=f.ctx.refreshPosts();f.requests[0].resolve(f.page(['3'],1));await pending;
 const old=f.ctx.refreshPosts({preserve:true});
 f.state.timelineTab='replies';pending=f.ctx.refreshPosts();f.requests[2].resolve(f.page(['8'],1));await pending;
 f.requests[1].resolve({...f.page(['4','3'],5),next_cursor:'3',has_more:true});await old;
 assert.deepEqual([...f.state.postIDs],['8']);assert.equal(f.state.cursor,'');assert.equal(f.state.hasMore,false);
});
test('append preserves existing DOM; concurrent loads and duplicate IDs are suppressed',async()=>{
 const f=fixture();let pending=f.ctx.refreshPosts();
 f.requests[0].resolve(f.page(['3','2'],4));await pending;
 f.$('posts').html+='EXPANDED_OR_PLAYING';
 pending=f.ctx.loadMorePosts();assert.equal(f.ctx.loadMorePosts(),pending);
 assert.equal(f.requests.length,2);assert.match(f.requests[1].query,/offset=2/);
 f.requests[1].resolve(f.page(['2','1'],4));await pending;
 assert.match(f.$('posts').html,/EXPANDED_OR_PLAYING/);
 assert.equal((f.$('posts').html.match(/post-2/g)||[]).length,1);
 assert.equal(f.state.postIDs.size,3);assert.equal(f.state.hasMore,false);
 assert.equal(f.$('load-more').hidden,true);
});
test('old requests cannot overwrite new tab, user, or search results',async()=>{
 const f=fixture();const old=f.ctx.refreshPosts();
 f.state.timelineTab='replies';f.state.target='bob';f.$('search').value='new';
 const current=f.ctx.refreshPosts();
 f.requests[1].resolve(f.page(['7'],1));await current;
 f.requests[0].resolve(f.page(['9'],100));await old;
 assert.match(f.requests[1].query,/target=bob/);assert.match(f.requests[1].query,/section=replies/);
 assert.match(f.requests[1].query,/q=new/);assert.equal(f.state.total,1);
 assert.match(f.$('posts').html,/post-7/);assert.doesNotMatch(f.$('posts').html,/post-9/);
});
test('failure keeps loaded posts; no automatic retry loop; retry uses the same offset',async()=>{
 const f=fixture();let pending=f.ctx.refreshPosts();f.requests[0].resolve(f.page(['2'],2));await pending;
 const html=f.$('posts').html;
 pending=f.ctx.loadMorePosts();f.requests[1].reject(new Error('offline'));await pending;
 assert.equal(f.$('posts').html,html);assert.equal(f.state.offset,1);
 assert.equal(f.$('load-more').textContent,'重试加载');assert.equal(f.$('load-more').hidden,false);
 f.observer.callback([{isIntersecting:true}]);assert.equal(f.requests.length,2);
 pending=f.ctx.loadMorePosts();assert.match(f.requests[2].query,/offset=1/);
 f.requests[2].resolve(f.page(['1'],2));await pending;
 assert.equal(f.state.postsError,false);assert.equal(f.state.postIDs.size,2);
});
test('an empty final page stops loading even when the count changed',async()=>{
 const f=fixture();const pending=f.ctx.refreshPosts();f.requests[0].resolve(f.page([],10));await pending;
 assert.equal(f.state.hasMore,false);assert.equal(f.$('post-empty').hidden,false);
 await f.ctx.loadMorePosts();assert.equal(f.requests.length,1);
});
test('home uses the global timeline and continues by cursor without recounting',async()=>{
 const f=fixture();f.state.view='home';f.state.target='';f.state.timelineTab='';
 let pending=f.ctx.refreshPosts();
 f.requests[0].resolve({...f.page(['100','99'],3),next_cursor:'99',has_more:true});await pending;
 pending=f.ctx.loadMorePosts();
 assert.match(f.requests[1].query,/before=99/);assert.match(f.requests[1].query,/count=0/);assert.doesNotMatch(f.requests[1].query,/offset=/);
 f.requests[1].resolve({...f.page(['98'],-1),next_cursor:'98',has_more:false});await pending;
 assert.equal(f.state.total,3);assert.equal(f.state.postIDs.size,3);assert.equal(f.state.hasMore,false);
});
test('home and account feeds prefetch at the third-last post, then move the trigger',async()=>{
 for(const view of ['home','user']){
  const f=fixture();f.state.view=view;
  let pending=f.ctx.refreshPosts();
  f.requests[0].resolve({...f.page(['10','9','8','7','6'],10),has_more:true});await pending;
  const old=f.$('posts').children[2];
  assert.equal(f.observer.targets[0],old);
  assert.equal(f.observer.targets[1],f.$('timeline-loader'));
  f.observer.callback([{target:old,isIntersecting:true},{target:f.$('timeline-loader'),isIntersecting:true}]);
  assert.equal(f.requests.length,2);
  f.observer.callback([{target:old,isIntersecting:true}]);
  assert.equal(f.requests.length,2);
  f.requests[1].resolve({...f.page(['5','4','3'],10),has_more:true});
  await new Promise(resolve=>setImmediate(resolve));
  assert.equal(f.observer.targets[0],f.$('posts').children[5]);
  f.observer.callback([{target:old,isIntersecting:true}]);
  assert.equal(f.requests.length,2,'old trigger cannot request another page');
  // Removing a bookmark shifts the trigger to the new third-last post.
  f.$('posts').children.pop();f.ctx.updateTimelineLoader();
  assert.equal(f.observer.targets[0],f.$('posts').children[4]);
 }
});
test('short pages prefetch from the first post; completed and failed pages stop observing',async()=>{
 const f=fixture();let pending=f.ctx.refreshPosts();
 f.requests[0].resolve({...f.page(['2','1'],3),has_more:true});await pending;
 const first=f.$('posts').children[0];
 assert.equal(f.observer.targets[0],first);
 pending=f.ctx.loadMorePosts();f.requests[1].reject(Error('offline'));await pending;
 assert.equal(f.observer.targets.length,0);
 f.observer.callback([{target:first,isIntersecting:true}]);assert.equal(f.requests.length,2);
 pending=f.ctx.loadMorePosts();f.requests[2].resolve({...f.page(['0'],3),has_more:false});await pending;
 assert.equal(f.observer.targets.length,0);
});
test('bookmark feeds carry the account scope and composite cursor',async()=>{
 const f=fixture();f.state.timelineTab='bookmarks';
 let pending=f.ctx.refreshPosts();
 assert.match(f.requests[0].query,/section=bookmarks/);assert.match(f.requests[0].query,/target=alice/);
 f.requests[0].resolve({...f.page(['9'],2),next_cursor:'b:123:9',has_more:true});await pending;
 pending=f.ctx.loadMorePosts();
 assert.match(f.requests[1].query,/before=b%3A123%3A9/);
 f.requests[1].resolve({...f.page(['2'],-1),has_more:false});await pending;
 assert.equal(f.state.postIDs.size,2);
});
test('an old page response cannot undo a successful bookmark change',async()=>{
 const f=fixture();const pending=f.ctx.refreshPosts();
 vm.runInContext(`bookmarkOverrides.set('9',{bookmarked:true,bookmarked_at:123,revision:++bookmarkRevision})`,f.ctx);
 f.requests[0].resolve(f.page(['9'],1));await pending;
 assert.match(f.$('posts').html,/data-bookmark-id="9" aria-pressed="true"/);
});
test('an in-flight bookmark page is refreshed after a collection change',async()=>{
 const f=fixture();f.state.timelineTab='bookmarks';const pending=f.ctx.refreshPosts();
 vm.runInContext(`bookmarkOverrides.set('9',{bookmarked:false,bookmarked_at:0,revision:++bookmarkRevision})`,f.ctx);
 f.requests[0].resolve(f.page(['9'],1));await new Promise(resolve=>setImmediate(resolve));
 assert.equal(f.requests.length,2);
 f.requests[1].resolve(f.page([],0));await pending;
 assert.equal(f.state.postIDs.size,0);assert.equal(f.state.total,0);
});
test('the author handle opens the source post and reply cards open their thread page',()=>{
 const f=fixture();
 const html=f.ctx.postHTML({id:'42',username:'Vickiehavefun',name:'Vickie',created_at:1,text:'reply',reply_to:'41',media:[]});
 assert.match(html,/<a class="timeline-handle" href="https:\/\/x\.com\/i\/status\/42"[^>]*>@Vickiehavefun<\/a>/);
 assert.doesNotMatch(html,/>\s*回复\s*</);
 assert.match(html,/data-open-post="42"/);
 assert.match(html,/https:\/\/x\.com\/i\/status\/41/);
 assert.doesNotMatch(html,/post-footer/);
});
test('media links do not leave trailing blank lines; meaningful paragraphs remain intact',()=>{
 const f=fixture();
 for(const text of ['https://t.co/photo','\n\nhttps://t.co/photo',' \n https://t.co/photo \n']){
  assert.equal(f.ctx.displayPostText({text,media:[{}]}),'');
 }
 assert.equal(f.ctx.displayPostText({text:'正文\n\n https://t.co/photo',media:[{}]}),'正文');
 assert.equal(f.ctx.displayPostText({text:'正文\nhttps://t.co/one\nhttps://t.co/two',media:[{},{}]}),'正文');
 assert.equal(f.ctx.displayPostText({text:'第一行\n第二行\n\n下一段\n\nhttps://t.co/photo',media:[{}]}),'第一行\n第二行\n\n下一段');
 assert.equal(f.ctx.displayPostText({text:'外部链接\nhttps://t.co/article',media:[]}),'外部链接\nhttps://t.co/article');
 const html=f.ctx.quoteHTML({quote_id:'77',quote:{id:'77',username:'alice',text:'引用正文\n\n https://t.co/photo',media:[{}]}});
 assert.match(html,/<div class="post-text quote-text">引用正文<\/div>/);
});
test('an archived quote links its handle without a separate source footer',()=>{
 const f=fixture();
 const html=f.ctx.quoteHTML({quote_id:'77',quote:{id:'77',username:'fishball173',name:'fishball',created_at:1,text:'quoted',media:[]}});
 assert.match(html,/<a class="quote-handle" href="https:\/\/x\.com\/i\/status\/77"[^>]*>@fishball173<\/a>/);
 assert.doesNotMatch(html,/已归档的引用推文|quote-source|data-bookmark-id/);
 assert.match(html,/data-quote-post="77"/);
});

function profileHTML(user){
 const nodes=new Map(),$=id=>{if(!nodes.has(id))nodes.set(id,{textContent:'',innerHTML:''});return nodes.get(id)};
 const state={users:[user],target:user.username};
 const ctx=vm.createContext({cancelPostReads:()=>{},isRequestAbort:err=>err?.name==='AbortError',state,$,document:{title:''},number:String,userStat:(u,key)=>u.stats_pending?'—':String(u[key]),escape:String,date:value=>'DATE:'+value,icon:name=>`<svg data-icon="${name}"></svg>`,avatar:()=>'<span class="avatar"></span>',handle:u=>u.current_username||u.username});
 vm.runInContext(source.slice(source.indexOf('function renderProfile()'),source.indexOf('const timelineTabs=')),ctx);
 ctx.renderProfile();
 return $('profile-header').innerHTML;
}

test('profile follow button occupies the action position and archive status stays below the handle',()=>{
 const html=profileHTML({username:'zlswwww',name:'zlswwww',posts:0,media:0,monitored:true,enabled:false});
 assert.match(html,/<a href="https:\/\/x\.com\/zlswwww" class="user-handle profile-x-link"[^>]*>@zlswwww<\/a>/);
 assert.match(html,/<div class="profile-actions">[\s\S]*id="profile-follow"[^>]*aria-pressed="false"[^>]*>关注<\/button><\/div><h2>/);
 assert.match(html,/class="profile-meta profile-archive-status">[\s\S]*尚未归档/);
 assert.doesNotMatch(html,/>在 X 查看/);
 const archived=profileHTML({username:'alice',name:'Alice',posts:1,media:0,last_saved:'2026-10-18T01:00:00Z'});
 assert.match(archived,/profile-archive-status[\s\S]*最近归档于 DATE:2026-10-18T01:00:00Z/);
});

test('media navigation skips empty pages and shares an in-flight timeline load',async()=>{
 const f=fixture();let pending=f.ctx.refreshPosts();f.requests[0].resolve({...f.page(['9'],30),has_more:true});await pending;
 const current={isConnected:true},next={isConnected:true},media=[current];f.$('posts').querySelectorAll=()=>media;
 pending=f.ctx.loadMorePosts();const navigation=f.ctx.nextTimelineMedia(current,'video',()=>true);
 assert.equal(f.requests.length,2);
 f.requests[1].resolve({...f.page(['8'],30),has_more:true});await pending;await new Promise(setImmediate);
 assert.equal(f.requests.length,3);
 media.push(next);f.requests[2].resolve({...f.page(['7'],30),has_more:true});
 assert.equal(await navigation,next);
});
test('closing a viewer or changing timeline cancels pending media navigation',async()=>{
 for(const cancel of ['viewer','timeline']){
  const f=fixture();let pending=f.ctx.refreshPosts();f.requests[0].resolve({...f.page(['9'],30),has_more:true});await pending;
  const current={isConnected:true},next={isConnected:true},media=[current];f.$('posts').querySelectorAll=()=>media;
  let active=true;pending=f.ctx.nextTimelineMedia(current,'video',()=>active);
  if(cancel==='viewer')active=false;else f.state.postRequest++;
  media.push(next);f.requests[1].resolve({...f.page(['8'],30),has_more:true});
  assert.equal(await pending,null);assert.equal(f.requests.length,2);
 }
});

test('closing a speculative consumer discards its page without advancing the cursor',async()=>{
 const f=fixture();let p=f.ctx.refreshPosts();f.requests[0].resolve({...f.page(['5'],10),has_more:true,next_cursor:'5'});await p;
 let active=true;p=f.ctx.loadMorePosts({background:true,isCurrent:()=>active});active=false;
 f.requests[1].resolve({...f.page(['4'],10),has_more:true,next_cursor:'4'});await p;
 assert.equal(f.state.offset,1);assert.equal(f.state.cursor,'5');assert.equal(f.state.postsLoading,false);assert.equal(f.state.postIDs.has('4'),false);
});
test('foreground navigation can promote and reuse an in-flight speculative page',async()=>{
 const f=fixture();let p=f.ctx.refreshPosts();f.requests[0].resolve({...f.page(['5'],10),has_more:true,next_cursor:'5'});await p;
 let active=true;p=f.ctx.loadMorePosts({background:true,isCurrent:()=>active});const foreground=f.ctx.loadMorePosts();active=false;
 assert.equal(p,foreground);assert.equal(f.requests.length,2);
 f.requests[1].resolve({...f.page(['4'],10),has_more:true,next_cursor:'4'});await p;
 assert.equal(f.state.offset,2);assert.equal(f.state.cursor,'4');assert.equal(f.state.postIDs.has('4'),true);
});

test('speculative failure stays quiet and foreground navigation can retry the same cursor',async()=>{
 const f=fixture();let p=f.ctx.refreshPosts();f.requests[0].resolve({...f.page(['5'],10),has_more:true,next_cursor:'5'});await p;
 p=f.ctx.loadMorePosts({background:true,isCurrent:()=>true});f.requests[1].reject(new Error('offline'));await p;
 assert.equal(f.notices.length,0);assert.equal(f.state.cursor,'5');assert.equal(f.state.postsError,true);
 p=f.ctx.loadMorePosts();assert.match(f.requests[2].query,/before=5/);f.requests[2].resolve({...f.page(['4'],10),has_more:true,next_cursor:'4'});await p;
 assert.equal(f.state.postsError,false);assert.equal(f.state.cursor,'4');
});

test('first pages skip full counts and show loaded rows until the last cursor page',async()=>{
 for(const tab of ['', 'posts', 'replies', 'media', 'bookmarks']){
  const f=fixture();f.state.timelineTab=tab;f.$('search').value='quoted';f.$('kind-filter').value='video';
  let pending=f.ctx.refreshPosts();
  const query=new URLSearchParams(f.requests[0].query.split('?')[1]);
  assert.equal(query.get('count'),'0');assert.equal(query.get('section'),tab);
  assert.equal(query.get('q'),'quoted');assert.equal(query.get('kind'),'video');
  f.requests[0].resolve({...f.page(['3','2'],-1),next_cursor:'2',has_more:true});await pending;
  assert.equal(f.state.total,-1);assert.equal(f.$('result-count').textContent,'已加载 2');
  assert.equal(f.$('load-status').textContent,'已显示 2 条');
  pending=f.ctx.loadMorePosts();f.requests[1].reject(new Error('offline'));await pending;
  assert.equal(f.$('result-count').textContent,'已加载 2');
  pending=f.ctx.loadMorePosts();
  assert.match(f.requests[2].query,/before=2/);
  f.requests[2].resolve({...f.page(['2','1'],-1),next_cursor:'1',has_more:false});await pending;
  assert.equal(f.state.total,3);assert.equal(f.$('result-count').textContent,'3');
  assert.equal(f.$('load-status').textContent,'已显示 3 条，共 3 条 · 已全部加载');
 }
});
test('an uncounted empty first page displays zero and stops pagination',async()=>{
 const f=fixture(),pending=f.ctx.refreshPosts();
 f.requests[0].resolve({...f.page([],-1),has_more:false});await pending;
 assert.equal(f.state.total,0);assert.equal(f.$('result-count').textContent,'0');
 assert.equal(f.state.hasMore,false);assert.equal(f.$('post-empty').hidden,false);
});
test('initial navigation gets the SQLite connection before historical overview counts',async()=>{
 const calls=[],nodes=new Map();let finishNavigation;
 const $=id=>{if(!nodes.has(id))nodes.set(id,{});return nodes.get(id)};
 const ctx=vm.createContext({$,state:{},applyArchiveTheme:()=>{},api:async route=>{calls.push(route);return {}},navigate:()=>{calls.push('navigate');return new Promise(resolve=>finishNavigation=resolve)},refreshOverview:async()=>{calls.push('overview')},toast:()=>{}});
 vm.runInContext(source.slice(source.indexOf('async function enter()'),source.indexOf("$('login-form').addEventListener")),ctx);
 const pending=ctx.enter();await new Promise(setImmediate);
 assert.deepEqual(calls,['/settings','navigate']);
 finishNavigation();await pending;assert.deepEqual(calls,['/settings','navigate','overview']);
});

function connectRequestAPI(f){
 Object.assign(f.ctx,{AbortController,DOMException,setTimeout,showLogin:()=>{},fetch:(url,options)=>new Promise((resolve,reject)=>{
  const call={query:url,signal:options.signal,resolve:body=>resolve({ok:true,status:200,json:async()=>body}),reject};
  options.signal.addEventListener('abort',()=>reject(new DOMException('cancelled','AbortError')),{once:true});
  f.requests.push(call);
 })});
 vm.runInContext(source.slice(source.indexOf('const postReadControllers='),source.indexOf('async function action(')),f.ctx);
}
test('refresh aborts old fetches, retains the new loading state, and emits no cancellation toast',async()=>{
 const f=fixture();connectRequestAPI(f);
 const old=f.ctx.refreshPosts();f.$('search').value='new';const current=f.ctx.refreshPosts();
 assert.equal(f.requests[0].signal.aborted,true);await old;
 assert.equal(f.state.postsLoading,true);assert.equal(f.state.postsError,false);assert.deepEqual(f.notices,[]);
 f.requests[1].resolve(f.page(['8'],1));await current;
 assert.match(f.$('posts').html,/post-8/);assert.equal(f.state.postsLoading,false);
});
test('a timed-out next page keeps the current cursor and can be retried',async()=>{
 const f=fixture();connectRequestAPI(f);let expire;
 f.ctx.setTimeout=fn=>{expire=fn;return 1};f.ctx.clearTimeout=()=>{};
 let pending=f.ctx.refreshPosts();f.requests[0].resolve({...f.page(['8'],-1),next_cursor:'8',has_more:true});await pending;
 pending=f.ctx.loadMorePosts();expire();await pending;
 assert.equal(f.state.cursor,'8');assert.equal(f.state.offset,1);assert.equal(f.state.postsError,true);assert.equal(f.notices.length,1);
 pending=f.ctx.loadMorePosts();assert.match(f.requests[2].query,/before=8/);
 f.requests[2].resolve({...f.page(['7'],-1),has_more:false});await pending;
 assert.equal(f.state.postsError,false);assert.equal(f.state.postIDs.size,2);
});

test('quote display depth folds independently of stored data and keeps a detail entry',()=>{
 const f=fixture();
 let post={id:'5',username:'alice',text:'deepest',media:[]};
 for(let id=4;id>=1;id--)post={id:String(id),username:'alice',text:'quote-'+id,media:[],quote_id:post.id,quote:post};
 const original=JSON.stringify(post);
 assert.equal((f.ctx.quoteHTML(post).match(/class="quote-card"/g)||[]).length,4);
 for(const depth of [0,1,2,3,4]){
  f.state.settings={quote_display_depth:depth};
  const html=f.ctx.quoteHTML(post);
  assert.equal((html.match(/class="quote-card"/g)||[]).length,depth);
  if(depth<4){
   assert.match(html,/引用推文已折叠/);
   assert.match(html,new RegExp('data-open-post="'+(depth+2)+'"'));
   assert.doesNotMatch(html,/暂不可用|尚未归档/);
  }else assert.doesNotMatch(html,/已折叠/);
  assert.equal(JSON.stringify(post),original);
 }
 f.state.settings={quote_display_depth:0};
 assert.match(f.ctx.quoteHTML({quote_id:'99'}),/暂不可用或尚未归档/);
 assert.equal(f.ctx.quoteHTML({id:'99'}),'');
});


test('missing reply preview is one external link without a separate source label',()=>{
 const ctx=vm.createContext({escape:String,avatar:()=>'<span class="avatar"></span>',userAvatar:()=>'',date:String,userURL:u=>'#user/'+u,linkify:text=>text});
 vm.runInContext(source.slice(source.indexOf('function replyHTML('),source.indexOf('function quoteHTML(')),ctx);
 for(const self_reply of [true,false]){
  const html=ctx.replyHTML({reply_to:'999',username:'alice',self_reply,archive_target:'alice'});
  assert.match(html,/^<a class="post-body reply-preview reply-preview-missing"/);
  assert.match(html,/href="https:\/\/x.com\/i\/status\/999" target="_blank" rel="noopener noreferrer"/);
  assert.match(html,/<p class="reply-preview-text">尚未归档或关系无法确认<\/p>/);
  assert.equal((html.match(/<a /g)||[]).length,1);
  assert.doesNotMatch(html,/reply-parent-source|在 X 查看原文 ↗/);
 }
 const archived=ctx.replyHTML({reply_to:'100',username:'alice',self_reply:true,archive_target:'alice',reply_preview:{username:'alice',name:'昵称',text:'原帖内容'}});
 assert.match(archived,/<section class="post-body reply-preview"/);
 assert.match(archived,/原帖内容/);
 assert.match(archived,/class="reply-parent-source"/);
});

function linkFixture(){
 const f=fixture();
 f.ctx.escape=value=>String(value??'').replace(/[&<>"']/g,c=>({'&':'&amp;','<':'&lt;','>':'&gt;','"':'&quot;',"'":'&#39;'}[c]));
 f.ctx.userURL=name=>'#user/'+encodeURIComponent(name);
 return f;
}
test('text links open the real address, archived accounts and topics',()=>{
 const f=linkFixture();
 const html=f.ctx.linkify('看 https://t.co/abc中文 (https://example.com/a_(b)). @Alice、@bob 说 #话题 #2026 #a_b',[{url:'https://t.co/abc',expanded_url:'https://example.org/x?a=1&b=2',display_url:'example.org/x'}],{alice:'alice_old'});
 assert.match(html,/<a class="text-link" href="https:\/\/example.org\/x\?a=1&amp;b=2" target="_blank" rel="noopener noreferrer" title="[^"]+">example.org\/x<\/a>中文/);
 assert.match(html,/href="https:\/\/example.com\/a_\(b\)"[^>]*>https:\/\/example.com\/a_\(b\)<\/a>\)\. /);
 assert.match(html,/href="#user\/alice_old">@Alice<\/a>、/);
 assert.match(html,/href="https:\/\/x.com\/bob" target="_blank"/);
 assert.match(html,/data-topic="#话题"/);assert.match(html,/data-topic="#a_b"/);
 assert.doesNotMatch(html,/data-topic="#2026"/);
});
test('text links never create markup or unsafe addresses from post text',()=>{
 const f=linkFixture();
 const html=f.ctx.linkify('<img src=x onerror=1> javascript:alert(1) https://a.example/"onmouseover=1 me@example.com https://t.co/cut… https://t.co/bad',[{url:'https://t.co/bad',expanded_url:'javascript:alert(1)',display_url:'<b>'}]);
 assert.doesNotMatch(html,/<img|<b>|href="javascript|"onmouseover/);
 assert.equal((html.match(/<a /g)||[]).length,2);
 assert.match(html,/me@example.com https:\/\/t.co\/cut…/);
 assert.match(html,/href="https:\/\/t.co\/bad"/);
});
test('trailing external links stay when media follows, quoted post links go',()=>{
 const f=linkFixture(),links=[{url:'https://t.co/ext',expanded_url:'https://example.com'},{url:'https://t.co/quote',expanded_url:'https://twitter.com/a/status/99'}];
 assert.equal(f.ctx.displayPostText({text:'正文 https://t.co/ext https://t.co/photo',media:[{}],links}),'正文 https://t.co/ext');
 assert.equal(f.ctx.displayPostText({text:'正文 https://t.co/ext',media:[{}],links}),'正文 https://t.co/ext');
 assert.equal(f.ctx.displayPostText({text:'正文 https://t.co/quote',media:[],links,quote_id:'99'}),'正文');
 assert.equal(f.ctx.displayPostText({text:'正文 https://t.co/quote',media:[],links,quote_id:'98'}),'正文 https://t.co/quote');
});
test('a repost names both accounts and drops the RT prefix; old data keeps its badge',()=>{
 const f=linkFixture(),post={id:'5',username:'alice',name:'Alice',archive_target:'alice',repost_id:'9',text:'RT: 原文',media:[],created_at:'then'};
 const html=f.ctx.postHTML({...post,repost:{id:'9',username:'origin',name:'原作者',created_at:'earlier'}});
 assert.match(html,/class="repost-line".*>Alice<\/a><\/strong> 转推了/);
 assert.match(html,/原作者<\/strong>.*status\/9".*@origin/);
 assert.match(html,/<div class="post-text">原文<\/div>/);assert.doesNotMatch(html,/badge neutral">转推/);
 const old=f.ctx.postHTML(post);
 assert.match(old,/badge neutral">转推/);assert.match(old,/RT: 原文/);assert.doesNotMatch(old,/repost-line/);
});
test('hiding reposts applies to timelines but not to bookmarks or excerpts',async()=>{
 const f=fixture();f.state.hideReposts=true;let pending=f.ctx.refreshPosts();
 assert.match(f.requests[0].query,/reposts=0/);f.requests[0].resolve(f.page(['1'],1));await pending;
 f.state.timelineTab='bookmarks';pending=f.ctx.refreshPosts();
 assert.doesNotMatch(f.requests[1].query,/reposts=/);f.requests[1].resolve(f.page(['1'],1));await pending;
});
test('search terms are highlighted in text without touching links or entities',()=>{
 const f=linkFixture();
 assert.deepEqual([...f.ctx.searchTerms('  Go\u3000性能 go "Go 1.27" “整 句” 5" "" ')],['go','性能','Go 1.27','整 句','5"']);
 f.$('search').value='amp GO href <b> @bob';
 const html=f.ctx.highlightSearch(f.ctx.linkify('Go & <b> https://go.test/href @Bob',[],{bob:'bob'}));
 assert.match(html,/^<mark>Go<\/mark> &amp; <mark>&lt;b&gt;<\/mark> /);
 assert.match(html,/href="https:\/\/go.test\/href" target="_blank" rel="noopener noreferrer">https:\/\/<mark>go<\/mark>.test\/<mark>href<\/mark><\/a>/);
 assert.match(html,/<a class="text-link" href="#user\/bob"><mark>@Bob<\/mark><\/a>/);
 f.state.focusPost='1';assert.doesNotMatch(f.ctx.highlightSearch('Go'),/mark/);
});
test('a match far into a long post opens the full text',()=>{
 const f=linkFixture(),post={id:'1',username:'alice',media:[],text:'长'.repeat(280)+'目标'};
 assert.match(f.ctx.postHTML(post),/<div class="post-text">.*展开全文/);
 f.$('search').value='目标';assert.match(f.ctx.postHTML(post),/<div class="post-text expanded">.*<mark>目标<\/mark>.*收起全文/);
 f.$('search').value='长';assert.doesNotMatch(f.ctx.postHTML(post),/post-text expanded/);
});
test('short texts with many lines can be expanded and never scroll inside the card',()=>{
 const f=linkFixture(),html=text=>f.ctx.postHTML({id:'1',username:'alice',media:[],text});
 const lines=n=>Array.from({length:n},(_,i)=>'第'+(i+1)+'行').join('\n');
 assert.doesNotMatch(html(lines(12)),/expand-text/);
 assert.match(html(lines(13)),/<div class="post-text">[^]*展开全文/);
 // Wrapped lines count too, full-width characters being about twice as wide.
 assert.match(html(Array(7).fill('宽'.repeat(37)).join('\n').slice(0,260)),/展开全文/);
 assert.doesNotMatch(html(Array(7).fill('n'.repeat(36)).join('\n').slice(0,260)),/expand-text/);
 f.$('search').value='第20行';assert.match(html(lines(20)),/post-text expanded/);
 f.$('search').value='第2行';assert.doesNotMatch(html(lines(20)),/post-text expanded/);
 for(const file of ['app.css','profile.css'])assert.doesNotMatch(fs.readFileSync(path.join(__dirname,'../static',file),'utf8'),/\.post-text\s*\{[^}]*overflow:auto/);
});
test('a date range covers whole local days in either order',async()=>{
 const f=fixture();f.$('date-from').value='2026-10-03';f.$('date-to').value='2026-10-01';
 const pending=f.ctx.refreshPosts(),q=new URLSearchParams(f.requests[0].query.split('?')[1]);
 assert.equal(Number(q.get('since')),new Date(2026,9,1).getTime());
 assert.equal(Number(q.get('until')),new Date(2026,9,4).getTime());
 f.requests[0].resolve(f.page(['1'],1));await pending;
});
