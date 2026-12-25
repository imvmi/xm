'use strict';
const $ = id => document.getElementById(id);
const escape = value => String(value ?? '').replace(/[&<>"']/g, c => ({'&':'&amp;','<':'&lt;','>':'&gt;','"':'&quot;',"'":'&#39;'}[c]));
const icon = name => `<svg aria-hidden="true"><use href="#i-${name}"/></svg>`;
const state = {csrf:'', view:'home', settings:null, monitors:[], overview:null, offset:0, cursor:'', total:0, postRequest:0, authenticated:false, users:[], target:'', timelineTab:'posts', postsLoading:false, postsError:false, hasMore:false, postIDs:new Set(), navRequest:0};
let toastTimer, searchTimer;
function toast(message, error=false) { clearTimeout(toastTimer); $('toast').textContent=message; $('toast').classList.toggle('error',error); $('toast').hidden=false; toastTimer=setTimeout(()=>$('toast').hidden=true,error?7000:4000); }
function date(value, short=false) { if(!value)return '尚未执行';const d=new Date(typeof value==='number'?value*1000:value);if(Number.isNaN(d.getTime()))return String(value);return d.toLocaleString('zh-CN',short?{month:'2-digit',day:'2-digit',hour:'2-digit',minute:'2-digit'}:{year:'numeric',month:'2-digit',day:'2-digit',hour:'2-digit',minute:'2-digit'}); }
function number(v) { return Number(v||0).toLocaleString('zh-CN'); }
function bytes(v) { if(!v)return '0 B';const units=['B','KB','MB','GB','TB'];const i=Math.min(Math.floor(Math.log(v)/Math.log(1024)),4);return `${(v/1024**i).toFixed(i>0?1:0)} ${units[i]}`; }
const postReadControllers=new Set();
function cancelPostReads(){for(const controller of postReadControllers)controller.abort();postReadControllers.clear();}
function isRequestAbort(err){return err?.name==='AbortError';}
async function api(path, method='GET', data, request={}) {
  const controller=new AbortController(),signal=request.signal;
  const postRead=method==='GET'&&/^\/posts(?:[/?]|$)/.test(path);
  if(postRead)postReadControllers.add(controller);
  const abort=()=>controller.abort();
  if(signal?.aborted)abort();else signal?.addEventListener('abort',abort,{once:true});
  // Reads have a client deadline even when the server or response body stalls.
  // Long-running mutations retain their operation-specific server deadlines.
  let timedOut=false;
  const timeout=request.timeoutMS??(method==='GET'?30000:0);
  const timer=timeout>0?setTimeout(()=>{if(!controller.signal.aborted){timedOut=true;controller.abort();}},timeout):null;
  const options={method,credentials:'same-origin',headers:{},signal:controller.signal};
  if(method!=='GET'){options.headers['Content-Type']='application/json';options.headers['X-CSRF-Token']=state.csrf;options.body=JSON.stringify(data??{});}
  try{
    let res;
    try{res=await fetch('api'+path,options);}catch(err){if(controller.signal.aborted)throw err;throw new Error('无法连接服务，请检查服务是否正在运行');}
    const body=await res.json().catch(err=>{if(controller.signal.aborted)throw err;return {error:'服务器返回了无法识别的响应'};});
    if(controller.signal.aborted)throw new DOMException('请求已取消','AbortError');
    if(res.status===401&&path!=='/login'){postReadControllers.delete(controller);showLogin();throw new Error('登录已过期，请重新登录');}
    if(!res.ok)throw new Error(body.error||'操作失败');
    // Kept lists may no longer match the archive; own bookmark and excerpt
    // changes are applied to them directly.
    if(method!=='GET'&&!/\/(?:bookmark|excerpt)$/.test(path)&&typeof expireTimelineSnapshots==='function')expireTimelineSnapshots();
    return body;
  }catch(err){
    if(timedOut){const timeoutError=new Error('请求超时，请稍后重试');timeoutError.name='TimeoutError';throw timeoutError;}
    if(controller.signal.aborted)throw new DOMException('请求已取消','AbortError');
    throw err;
  }finally{clearTimeout(timer);signal?.removeEventListener('abort',abort);postReadControllers.delete(controller);}
}

async function action(button, work) { if(button?.disabled)return; if(button)button.disabled=true;try{await work();}catch(err){toast(err.message,true);}finally{if(button)button.disabled=false;} }
function showLogin() {
  if(typeof resetMediaResolver==='function')resetMediaResolver();
  if(typeof cancelTimelineSwipe==='function')cancelTimelineSwipe();
  if(typeof cancelTimelinePull==='function')cancelTimelinePull();
  cancelPostReads();
  if(typeof clearTimelineSnapshots==='function')clearTimelineSnapshots();
  state.postsQuery='';
  if(typeof cancelIdentityRefresh==='function')cancelIdentityRefresh();
  cancelBrowserDiagnostic();
  if(typeof resetStorageCredentialSecrets==='function')resetStorageCredentialSecrets();
  if(typeof resetAPICredentials==='function')resetAPICredentials();
  releaseTimelineMedia();
  userRequest++;userDirectoryCache=null;userStatsValues.clear();userStatsInFlight.clear();lastUserStatsRefresh=0;
  bookmarkSession++;bookmarkOverrides.clear();bookmarkPending.clear();
  settingsBaselines.clear();delete $('cookie-manual-method').dataset.initialized;$('cookie-manual-method').open=false;$('cookie-api-method').open=false;$('cookie-api-advanced').open=false;$('cookie-api-fetch-saved').hidden=true;$('session-settings-form').reset();$('session-settings-result').textContent='';$('collection-settings-form').reset();$('chrome-runtime-form').reset();$('chrome-runtime-result').textContent='';$('archive-display-form').reset();$('settings-form').reset();$('remote-cache-form').reset();$('sqlite-performance-form').reset();$('browser-settings-form').reset();$('sqlite-performance-result').textContent='';updateSettingsDraftNotice();
  state.authenticated=false;state.csrf='';state.homeTimelineTab='';state.postRequest++;document.title='登录 · XM';
  $('app').hidden=true;$('login-view').hidden=false;
  for(const id of ['posts','user-list','profile-header','profile-summary','runs'])$(id).replaceChildren();
  $('notification-form').reset();$('notification-channels').replaceChildren();$('notification-deliveries').replaceChildren();
  $('large-image').removeAttribute('src');$('cookie-content').value='';$('proxy-url').value='';$('cookie-api-form').reset();$('cookie-api-result').textContent='';$('rate-limit-reset-result').textContent='';$('media-retry-reset-result').textContent='';$('media-staging-usage').textContent='';$('media-staging-result').textContent='';$('media-deletions-status').textContent='';$('cookie-api-token-help').textContent='';
  document.querySelectorAll('dialog[open]').forEach(d=>d.close());
  $('notification-editor').hidden=true;state.monitors=[];monitorListReady=false;monitorRequest++;accountPending.clear();accountExpanded.clear();accountScroll=0;accountRestoring=false;state.users=[];state.settings=null;state.overview=null;state.navRequest++;
}
async function enter() {
  state.settings=await api('/settings');applyArchiveTheme(state.settings.archive_theme);
  state.authenticated=true;$('password').value='';$('login-error').textContent='';$('login-view').hidden=true;$('app').hidden=false;
  // SQLite uses one connection: render the initial page before starting global
  // historical statistics, even though their HTTP request is asynchronous.
  await navigate();
  if(state.authenticated)void refreshOverview().catch(err=>{if(state.authenticated)toast(err.message,true);});
}
$('login-form').addEventListener('submit',async event=>{
  event.preventDefault();const button=event.submitter;button.disabled=true;$('login-error').textContent='';
  try{const r=await api('/login','POST',{username:$('username').value,password:$('password').value});state.csrf=r.csrf;await enter();}catch(err){$('login-error').textContent=err.message;}finally{button.disabled=false;}
});
$('logout').addEventListener('click',()=>action($('logout'),async()=>{await api('/logout','POST');showLogin();}));

async function refreshOverview(force=false) {
  const session=bookmarkSession,o=await api('/overview'+(force?'?refresh=1':''));if(!state.authenticated||session!==bookmarkSession)return;state.overview=o;const c=o.counts;
  $('stat-posts').textContent=number(c.posts);$('stat-today').textContent=number(c.today);$('stat-monitors').textContent=number(c.monitors);$('stat-active').textContent=number(c.active);$('stat-media').textContent=number(c.media);$('stat-bytes').textContent=bytes(c.media_bytes);
  const cooling=Number(o.cooldown_until)>o.server_time;
  let label=o.running?`正在采集 @${o.running}`:o.cookie_blocked?'登录状态待处理':!o.cookie_ready?'等待导入 Cookie':cooling?'限流冷却中':o.paused?'自动采集已暂停':'服务运行中';
  $('service-state').replaceChildren();const dot=document.createElement('span');dot.className='status-dot';$('service-state').append(dot,document.createTextNode(label));
  renderGlobalCollection(o.paused);
  const banner=$('connection-banner');banner.hidden=true;banner.replaceChildren();
  let warning='';
  if(o.cookie_blocked)warning=`采集已暂停：${o.cookie_blocked}。请重新导入 Cookie。`;
  else if(!o.cookie_ready)warning='还没有可用的 Cookie。先完成设置，监控任务才能开始采集。';
  else if(cooling)warning=`X 请求限流，全部采集已进入冷却，最早于 ${date(Number(o.cooldown_until),true)} 重试；实际恢复以 X 响应为准。`;
  else if(o.scheduler_error)warning=o.scheduler_error;
  if(warning){banner.hidden=false;banner.append(document.createTextNode(warning+' '));const link=document.createElement('a');link.href='#settings';link.textContent='前往设置 →';banner.append(link);}
}
const titles={home:'首页',archive:'账号',user:'用户动态',activity:'任务',settings:'设置',notifications:'通知设置',resolve:'链接解析'};
// Server-issued same-origin paths (e.g. /avatars/<id>) are made relative so the
// app keeps working when a reverse proxy serves it under a sub-path like /xm/.
function appPath(url){return typeof url==='string'&&url.startsWith('/')&&!url.startsWith('//')?url.slice(1):url;}
function avatar(username, extra='', source='', target='') {
 const initials=escape(username.slice(0,2).toUpperCase()),alt=[...username].reduce((sum,c)=>sum+c.charCodeAt(0),0)%4;
 const tag=target?'a':'span',link=target?` href="${userURL(target)}" aria-label="查看 @${escape(username)} 的时间线"`:'';
 return `<${tag} class="avatar alt${alt} ${extra}"${link}><span class="avatar-fallback">${initials}</span>${source?`<img class="avatar-image" src="${escape(appPath(source))}" alt="" loading="lazy">`:''}</${tag}>`;
}
document.addEventListener('error',event=>{if(event.target instanceof HTMLImageElement&&event.target.classList.contains('avatar-image'))event.target.remove();},true);
function handle(u){return u.current_username||u.username;}
function userAvatar(username){
 const key=String(username??'').toLowerCase();
 const user=state.users?.find(u=>[u.current_username,u.username].some(name=>String(name??'').toLowerCase()===key));
 return user?.avatar_url||'';
}
function userURL(username) { return '#user/'+encodeURIComponent(username); }
async function navigate() {
  if(typeof resetMediaResolver==='function'&&location.hash!=='#resolve')resetMediaResolver();
  if(typeof cancelTimelineSwipe==='function')cancelTimelineSwipe();
  if(typeof cancelTimelinePull==='function')cancelTimelinePull();
  cancelPostReads();
  if(state.authenticated)saveTimelineEntry();
  if(typeof resetPostThread==='function')resetPostThread();
  if(!state.authenticated)return;
  releaseTimelineMedia();
  const request=++state.navRequest;state.postRequest++;state.hasMore=false;state.postsLoading=false;clearTimeout(searchTimer);timelineObserver?.disconnect();
  const directoryScroll=accountScroll;
  accountRestoring=false;
  let next=location.hash.slice(1);const credentialsTab=next==='settings/credentials';if(credentialsTab)next='settings';
  if(typeof clearAPISecret==='function'&&next!=='settings')clearAPISecret();
  if(typeof resetStorageCredentialSecrets==='function'&&next!=='settings')resetStorageCredentialSecrets();
  if(['accounts','archive','monitors'].includes(next)){next='archive';if(location.hash!=='#accounts')history.replaceState(history.state,'','#accounts');}
  const match=/^user\/([A-Za-z0-9_]{1,15})$/.exec(next);
  const postMatch=/^post\/(\d{1,64})$/.exec(next);state.focusPost=postMatch?postMatch[1]:'';
  state.view=match?'user':titles[next]&&next!=='user'?next:'home';
  if(state.view!=='settings')cancelBrowserDiagnostic();
  const saved=enterTimelineEntry();
  accountRestoring=state.view==='archive';
  for(const name of Object.keys(titles))$('view-'+name).hidden=name!==state.view;
  for(const a of document.querySelectorAll('[data-view]')){const active=a.dataset.view===(state.view==='user'?'archive':state.view);a.classList.toggle('active',active);if(active)a.setAttribute('aria-current','page');else a.removeAttribute('aria-current');}window.scrollTo({top:0,behavior:'instant'});
  $('breadcrumb-title').textContent=titles[state.view];document.title=`${titles[state.view]} · XM`;
  $('post-detail-back').hidden=!state.focusPost;
  $('open-resolve').hidden=!!state.focusPost;
  $('home-feed-title').textContent=state.focusPost?'推文详情':'主时间线';
  $('home-feed-title').setAttribute('aria-label',state.focusPost?'推文详情，返回顶部':'主时间线，返回顶部');
  document.querySelector('#home-feed .timeline-tabs').hidden=!!state.focusPost;
  document.querySelector('#view-home .profile-aside').hidden=!!state.focusPost;
  document.querySelector('#timeline-panel .timeline-filters').hidden=!!state.focusPost;
  document.querySelector('#timeline-panel .timeline-result').hidden=!!state.focusPost;
  $('timeline-loader').hidden=!!state.focusPost;
  $('view-home').classList.toggle('post-detail-active',!!state.focusPost);
  if(state.focusPost){$('breadcrumb-title').textContent='推文详情';document.title='推文详情 · XM';}

  if(state.view==='archive'){
    void refreshMonitors().catch(()=>{});
    try{await refreshUsers();}
    finally{
      // Let the directory's responsive layout settle before restoring position.
      if(request===state.navRequest)await new Promise(resolve=>requestAnimationFrame(()=>requestAnimationFrame(resolve)));
      if(request===state.navRequest){window.scrollTo({top:directoryScroll,behavior:'instant'});accountRestoring=false;}
    }
  }
  else if(state.view==='home') {
    state.target='';if(saved)state.homeTimelineTab=saved.tab;state.timelineTab=state.homeTimelineTab||'';$('search').value=saved?.search||'';$('kind-filter').value=saved?.kind||'';setSearchDates(saved?.from,saved?.to);
    $('home-feed').append($('timeline-panel'));syncTabs();
    $('kind-filter').querySelector('option[value="text"]').disabled=false;
    if(saved)await restoreTimeline(saved,request);
    else{await refreshPosts();if(request===state.navRequest&&state.focusPost)await loadPostThread(state.focusPost,request);}
  }
  else if(state.view==='user') {
    document.querySelector('#view-user .profile-feed').append($('timeline-panel'));$('timeline-panel').setAttribute('role','tabpanel');$('timeline-panel').removeAttribute('aria-label');
    state.target=match[1].toLowerCase();state.offset=0;state.timelineTab=saved?.tab||'posts';$('search').value=saved?.search||'';$('kind-filter').value=saved?.kind||'';setSearchDates(saved?.from,saved?.to);
    $('posts').replaceChildren();$('profile-header').replaceChildren();$('profile-top-name').textContent='@'+state.target;$('profile-top-count').textContent='正在读取档案…';
    await refreshUsers(state.target);if(request!==state.navRequest)return;renderProfile();syncTabs();if(saved)await restoreTimeline(saved,request);else await refreshPosts();
  }
  else if(state.view==='activity')await refreshRuns();
  else if(state.view==='settings'){await refreshSettings();if(credentialsTab)selectSettingsTab('credentials');}
  else if(state.view==='notifications')await refreshNotifications();
}
document.querySelector('.skip-link').addEventListener('click',event=>{event.preventDefault();(state.authenticated?$('main-content'):$('username')).focus();});
window.addEventListener('hashchange',()=>navigate().catch(err=>toast(err.message,true)));
let userDirectoryCache=null,userRequest=0,lastUserStatsRefresh=0;
const userStatsValues=new Map();
const userStatsInFlight=new Set();
function userStat(u,key){return u.stats_pending?'—':number(u[key]);}
function withUserStats(u){const s=userStatsValues.get(u.username);return s?{...u,posts:s.posts,media:s.media,last_saved:s.last_saved,stats_pending:false}:u;}
async function refreshUsers(target='',force=false){
 const request=++userRequest,nav=state.navRequest;
 const current=()=>state.authenticated&&request===userRequest&&nav===state.navRequest;
 const cached=target?(userDirectoryCache||state.users).filter(u=>u.username===target):userDirectoryCache;
 state.users=(cached||[]).map(withUserStats);
 if(state.view==='archive'){
  renderUsers();$('user-empty').hidden=true;$('user-status').hidden=false;
  $('user-status').textContent=cached?'正在更新账号列表…':'正在读取账号列表…';$('user-list').setAttribute('aria-busy','true');
 }else if(cached?.length)renderProfile();
 try{
  const users=await api('/users?stats=0'+(target?'&target='+encodeURIComponent(target):''));if(!current())return;
  if(!target)userDirectoryCache=users;
  state.users=users.map(withUserStats);
  if(state.view==='archive'){renderUsers();$('user-list').setAttribute('aria-busy','false');}
  // Start statistics separately so account timelines can load immediately too.
  void refreshUserStats(target,force,request,nav);
 }catch(err){
  if(!current())return;
  if(state.view==='archive'){$('user-list').setAttribute('aria-busy','false');$('user-status').hidden=false;$('user-status').textContent='账号列表加载失败，请点击刷新重试。';}
  throw err;
 }
}
async function refreshUserStats(target='',force=false,request=userRequest,nav=state.navRequest){
 const current=()=>state.authenticated&&request===userRequest&&nav===state.navRequest;
 if(!current())return;
 const key=nav+':'+request+':'+target;if(userStatsInFlight.has(key))return;userStatsInFlight.add(key);
 if(state.view==='archive'){$('user-status').hidden=false;$('user-status').textContent='正在更新统计…';}
 try{
  const query=new URLSearchParams();if(target)query.set('target',target);if(force)query.set('refresh','1');
  const stats=await api('/users/stats'+(query.size?'?'+query:''));if(!current())return;
  for(const s of stats)userStatsValues.set(s.username,s);
  state.users=state.users.map(withUserStats);lastUserStatsRefresh=Date.now();
  if(state.view==='archive'){
   renderUsers();$('user-status').hidden=!state.users.some(u=>u.stats_pending);$('user-status').textContent='部分统计尚未更新，请稍后刷新。';
  }else if(state.view==='user')renderProfile();
 }catch(err){
  if(!current())return;
  lastUserStatsRefresh=Date.now();
  if(state.view==='archive'){$('user-status').hidden=false;$('user-status').textContent='统计更新失败，已有数据保留，请点击刷新重试。';}
  toast(err.message,true);
 }finally{userStatsInFlight.delete(key);}
}
function renderUsers(){renderAccounts();}
$('user-search').addEventListener('input',renderUsers);
function renderProfile(){
 const u=state.users.find(u=>u.username===state.target)||{username:state.target,name:state.target,posts:0,media:0};
 $('profile-top-name').textContent=u.name;$('profile-top-count').textContent=userStat(u,'posts')+' 条已归档推文';document.title=u.name+' (@'+handle(u)+') · XM';
 $('profile-header').innerHTML=`<div class="profile-cover" aria-hidden="true"></div><div class="profile-identity"><div class="profile-actions">${avatar(handle(u),'profile-avatar',u.avatar_url)}<button id="profile-follow" type="button" class="button ${u.followed?'secondary':'primary'} profile-follow" aria-pressed="${!!u.followed}" title="仅在 XM 内关注，不影响 X 上的关注关系"${state.followingPending?.has(u.username)||!state.users.some(account=>account.username===u.username)?' disabled':''}>${u.followed?'已关注':'关注'}</button></div><h2>${escape(u.name)} ${u.protected?icon('lock'):''}</h2><a href="https://x.com/${encodeURIComponent(handle(u))}" class="user-handle profile-x-link" target="_blank" rel="noopener noreferrer" aria-label="在 X 查看 @${escape(handle(u))}">@${escape(handle(u))}</a><div class="profile-meta profile-archive-status">${icon('clock')}<span>${u.stats_pending?'正在读取归档统计…':u.last_saved?'最近归档于 '+escape(date(u.last_saved)):'尚未归档'}</span></div>${u.bio?`<p class="profile-bio">${escape(u.bio)}</p>`:''}<div class="profile-numbers"><span><strong>${userStat(u,'posts')}</strong> 条推文</span><span><strong>${userStat(u,'media')}</strong> 个已归档媒体</span><span class="badge neutral">${u.monitored?(u.enabled?'已启用监控':'监控已暂停'):'已归档'}</span></div></div>`;
 $('profile-summary').innerHTML=`<dl><div><dt>已保存推文</dt><dd>${userStat(u,'posts')}</dd></div><div><dt>已归档媒体（含引用）</dt><dd>${userStat(u,'media')}</dd></div><div><dt>自动采集周期</dt><dd>${u.interval_seconds?number(u.interval_seconds/60)+' 分钟':'未设置'}</dd></div><div><dt>最近采集</dt><dd>${escape(date(u.last_run,true))}</dd></div></dl>`;
}
const timelineTabs=['posts','replies','media','bookmarks'];
const homeTimelineTabs=['','following','bookmarks','excerpts'];
function timelineTabID(name,home=false){return home?(name?'home-tab-'+name:'home-tab-all'):'tab-'+name;}
function syncTabs(){
 const home=state.view==='home';
 const names=home?homeTimelineTabs:timelineTabs,tabs=$(timelineTabID(names[0],home)).parentElement;
 tabs.classList.add('swipe-tabs');tabs.style.setProperty('--tab-count',names.length);tabs.style.setProperty('--tab-index',names.indexOf(state.timelineTab));
 for(const name of home?homeTimelineTabs:timelineTabs){const selected=state.timelineTab===name;const tab=$(timelineTabID(name,home));tab.classList.toggle('selected',selected);tab.setAttribute('aria-selected',String(selected));tab.tabIndex=selected?0:-1;}
 $('timeline-panel').setAttribute('role','tabpanel');$('timeline-panel').removeAttribute('aria-label');
 $('timeline-panel').setAttribute('aria-labelledby',state.focusPost?'home-feed-title':timelineTabID(state.timelineTab,home));
 if(state.focusPost)$('timeline-panel').setAttribute('role','region');
 $('home-timeline-description').textContent=state.focusPost?'已归档对话 · 向右滑动返回':state.timelineTab==='bookmarks'?'全部收藏 · 按收藏时间倒序':state.timelineTab==='excerpts'?'手动摘录的单条推文 · 按摘录时间倒序':state.timelineTab==='following'?'已关注且开启首页显示的账号 · 按发布时间倒序':'已开启首页显示的账号 · 按发布时间倒序';
 $('timeline-order').hidden=!['bookmarks','excerpts'].includes(state.timelineTab);$('timeline-order').textContent=state.timelineTab==='excerpts'?' · 按摘录时间倒序':' · 按收藏时间倒序';
 $('search').placeholder=state.timelineTab==='bookmarks'?'搜索收藏及引用内容':state.timelineTab==='excerpts'?'搜索摘录及引用内容':'搜索推文及引用内容';
 $('kind-filter').querySelector('option[value="text"]').disabled=state.timelineTab==='media';
 syncRepostFilter();
}
function selectTimelineTab(name,home=state.view==='home'){
 if(state.focusPost||state.view!==(home?'home':'user'))return;
 const apply=()=>{if(state.timelineTab===name)return;state.timelineTab=name;if(home)state.homeTimelineTab=name;$('kind-filter').value='';syncTabs();refreshPosts();};
 if(typeof animateTimelineTab==='function')animateTimelineTab(name,home,apply);else apply();
}
for(const home of [false,true])for(const name of home?homeTimelineTabs:timelineTabs){
 const names=home?homeTimelineTabs:timelineTabs,tab=$(timelineTabID(name,home));
 tab.addEventListener('click',()=>selectTimelineTab(name,home));
 tab.addEventListener('keydown',event=>{if(event.ctrlKey||event.metaKey||event.altKey)return;let i=names.indexOf(name);if(event.key==='ArrowRight')i=(i+1)%names.length;else if(event.key==='ArrowLeft')i=(i+names.length-1)%names.length;else if(event.key==='Home')i=0;else if(event.key==='End')i=names.length-1;else return;event.preventDefault();const next=$(timelineTabID(names[i],home));next.focus();next.click();});
}
function defaultVideoMuted(){return state.settings?.video_default_muted!==false;}
function mediaHTML(post) {
  const done=post.media.filter(m=>m.status==='done'&&!isPollMedia(m));let html='';
  if(done.length){const photosOnly=done.every(m=>m.kind==='photo');html+=`<div class="media-grid ${done.length===1?'single':'media-mosaic'}${photosOnly?' photo-grid':''}" data-media-count="${done.length}"${photosOnly?` data-photo-count="${done.length}"`:''}>`;for(const m of done){const src=`media/${encodeURIComponent(post.id)}/${encodeURIComponent(m.id)}`+(m.version?'?v='+encodeURIComponent(m.version):'');if(m.kind==='photo')html+=`<button type="button" class="media-button" data-image="${escape(src)}" aria-label="放大 @${escape(post.username)} 的归档图片"><img src="${escape(src)}" loading="lazy" alt="@${escape(post.username)} 的归档图片"></button>`;else html+=videoHTML(post,src);}html+='</div>';}
  for(const m of post.media.filter(m=>m.status!=='done'&&!(isPollMedia(m)&&post.poll)))html+=`<div class="media-pending">${icon('image')}<span>${m.kind==='photo'?'图片':'视频'}${m.status==='ignored'?'已忽略（未下载，可在任务详情恢复重试）':m.status==='permanent'?'永久失败（不会自动重试）':m.status==='failed'?'下载失败（等待重试）':'等待下载'}${m.error?' · '+escape(m.error):''}</span></div>`;
  return html;
}
const isPollMedia=m=>String(m?.id||'').startsWith('poll-');
function mediaSrc(post,m){return `media/${encodeURIComponent(post.id)}/${encodeURIComponent(m.id)}`+(m.version?'?v='+encodeURIComponent(m.version):'');}
function pollHTML(post){
 const poll=post.poll;if(!poll||!Array.isArray(poll.choices)||!poll.choices.length)return '';
 const total=Number(poll.total)||0,top=Math.max(...poll.choices.map(c=>Number(c.count)||0)),ended=poll.final||(poll.ends_at&&new Date(poll.ends_at).getTime()<=Date.now());
 const media=new Map((post.media||[]).filter(isPollMedia).map(m=>[m.id,m]));
 const rows=poll.choices.map((c,i)=>{
  const count=Number(c.count)||0,pct=total?count*100/total:0,label=pct.toFixed(1).replace(/\.0$/,'')+'%',m=c.image_id?media.get(c.image_id):null;
  let thumb='';
  if(c.image_id){thumb=m&&m.status==='done'?`<button type="button" class="poll-thumb media-button" data-image="${escape(mediaSrc(post,m))}" aria-label="放大投票选项 ${i+1} 的图片"><img src="${escape(mediaSrc(post,m))}" loading="lazy" alt="投票选项 ${i+1} 的图片"></button>`:`<span class="poll-thumb poll-thumb-pending" title="${escape(m?.status==='failed'||m?.status==='permanent'?'图片下载失败':'图片等待下载')}">${icon('image')}</span>`;}
  return `<li class="poll-choice${ended&&top>0&&count===top?' leading':''}">${thumb}<div class="poll-bar"><span class="poll-fill" style="width:${pct.toFixed(2)}%"></span><span class="poll-label">${escape(c.label)}</span></div><span class="poll-percent" title="${escape(number(count))} 票">${label}</span></li>`;
 }).join('');
 const status=ended?'最终结果':poll.ends_at?'截止 '+escape(date(poll.ends_at)):'进行中';
 return `<div class="poll" role="group" aria-label="投票"><ol class="poll-choices">${rows}</ol><p class="poll-meta">${escape(number(total))} 次投票 · ${status}</p></div>`;
}
function displayPostText(post){
 let text=String(post.text??'').trimEnd();
 if(post.repost)text=text.replace(/^RT: /,'');
 const mediaCount=Array.isArray(post.media)?post.media.filter(m=>!String(m?.id||'').startsWith('poll-')).length:0;
 const links=new Map((post.links||[]).map(link=>[link.url,link.expanded_url]));
 // Media and the quoted post are shown below the text, so their trailing short
 // links go; links to other pages stay.
 for(let media=0;;){
  const trailingURL=/(?:^|\s+)(https?:\/\/t\.co\/[A-Za-z0-9]+)$/i.exec(text);
  if(!trailingURL)break;
  const target=links.get(trailingURL[1]);
  if(target){if(!post.quote_id||/\/status\/(\d+)/.exec(target)?.[1]!==post.quote_id)break;}
  else if(media++>=mediaCount)break;
  text=text.slice(0,trailingURL.index).trimEnd();
 }
 return text;
}
const textLinkPattern=/(https?:\/\/t\.co\/[A-Za-z0-9]+|https?:\/\/[^\s<>"'\p{sc=Han}\u3000-\u303f\uff00-\uffef‘’“”…]+)(…)?|(?<![\p{L}\p{N}_@＠./])[@＠]([A-Za-z0-9_]{1,15})(?![A-Za-z0-9_@])|(?<![\p{L}\p{N}_&/#＃])[#＃]([\p{L}\p{M}\p{N}_]+)/gu;
// Turns addresses, handles and topics into links. Everything else is escaped,
// and only http(s) targets are ever written into href.
function linkify(text,links=[],mentions={}){
 const known=new Map((links||[]).map(link=>[link.url,link]));let html='',end=0;
 const external=(url,label,title='')=>`<a class="text-link" href="${escape(url)}" target="_blank" rel="noopener noreferrer"${title?` title="${escape(title)}"`:''}>${escape(label)}</a>`;
 for(const match of text.matchAll(textLinkPattern)){
  let [whole,url,cut,name,topic]=match,replacement='';
  if(url){
   if(cut)continue;// The archive summary was cut inside this address.
   let trimmed=url.replace(/[.,;:!?\]}]+$/,'');
   while(trimmed.endsWith(')')&&trimmed.split(')').length>trimmed.split('(').length)trimmed=trimmed.slice(0,-1).replace(/[.,;:!?]+$/,'');
   whole=trimmed;const link=known.get(trimmed);
   if(link&&/^https?:\/\//i.test(link.expanded_url))replacement=external(link.expanded_url,link.display_url||link.expanded_url,link.expanded_url);
   else replacement=external(trimmed,trimmed);
  }else if(name){
   const target=mentions?.[name.toLowerCase()];
   replacement=target?`<a class="text-link" href="${userURL(target)}">${escape(whole)}</a>`:external('https://x.com/'+name,whole);
  }else if(/\D/.test(topic))replacement=`<a class="text-link" href="#home" data-topic="${escape(whole)}" title="搜索 ${escape(whole)}">${escape(whole)}</a>`;
  else continue;
  html+=escape(text.slice(end,match.index))+replacement;end=match.index+whole.length;
 }
 return html+escape(text.slice(end));
}
// Same rules as the server: spaces separate terms, quotes keep a phrase.
function searchTerms(query){
 const terms=new Map();
 for(const match of String(query||'').matchAll(/["“”]([^"“”]*)["“”]|(\S+)/gu)){
  const term=(match[1]??match[2]).trim();if(term)terms.set(term.toLowerCase(),term);
 }
 return [...terms.values()];
}
let highlightQuery=null,highlightPattern=null;
// Marks the current search in generated HTML, never inside tags or entities.
function highlightSearch(html){
 const query=state.focusPost?'':$('search').value;
 if(query!==highlightQuery){
  highlightQuery=query;
  const terms=searchTerms(query).flatMap(term=>[term,term.replace(/^[@＠]+/,'')]).filter(Boolean).map(escape).sort((a,b)=>b.length-a.length);
  highlightPattern=terms.length?new RegExp(`(${terms.map(term=>term.replace(/[.*+?^${}()|[\]\\]/g,'\\$&')).join('|')})|&(?:amp|lt|gt|quot|#39);`,'giu'):null;
 }
 if(!highlightPattern)return html;
 return html.split(/(<[^>]*>)/).map((part,i)=>i%2?part:part.replace(highlightPattern,(whole,hit)=>hit?`<mark>${hit}</mark>`:whole)).join('');
}
// Estimated for the widest layout, where a line holds about 36 full-width or 65
// Latin characters. Narrow screens wrap earlier, so a long text is long there too.
function postTextLines(text){
 return text.split('\n').reduce((lines,line)=>lines+Math.max(1,Math.ceil([...line].reduce((width,char)=>width+(char.codePointAt(0)<0x2e80?.55:1),0)/36)),0);
}
function postTextHTML(text,post,className){
 const html=highlightSearch(linkify(text,post.links,post.mentions)),long=text.length>260||postTextLines(text)>12;
 // A match below the fold of a long post would otherwise stay invisible.
 const plain=long?html.replace(/<(?!mark>)[^>]*>/g,''):'',match=plain.indexOf('<mark>');
 const open=match>150||match>0&&postTextLines(plain.slice(0,match))>9;
 return `<div class="${className}${open?' expanded':''}">${html}</div>${long?`<button class="expand-text" type="button">${open?'收起全文':'展开全文'}</button>`:''}`;
}
let bookmarkRevision=0,bookmarkSession=0;
const bookmarkOverrides=new Map(),bookmarkPending=new Set();
function bookmarkButton(p){
 const label=p.bookmarked?'取消收藏':'收藏推文';
 return `<button type="button" class="bookmark-button${p.bookmarked?' bookmarked':''}" data-bookmark-id="${escape(p.id)}" aria-pressed="${!!p.bookmarked}" aria-label="${label}" title="${label}"${bookmarkPending.has(p.id)?' disabled':''}>${icon('bookmark')}</button>`;
}
function excerptBadge(p){return p.excerpted?'<span class="badge neutral excerpt-badge" title="手动摘录的推文">摘录</span>':'';}
const excerptPending=new Set();
// Removes a card from the loaded list and keeps counts and paging consistent.
function removeTimelineCard(id){
 const cards=$('posts').querySelectorAll(`article[data-post-id="${CSS.escape(id)}"]`);if(!cards.length)return;
 cards.forEach(card=>card.remove());
 if(state.focusPost)return;
 state.postIDs.delete(id);if(state.total>=0)state.total=Math.max(0,state.total-1);state.offset=Math.max(0,state.offset-1);
 updateTimelineEmpty();updateTimelineLoader();if(!state.postIDs.size&&state.hasMore)loadMorePosts();
}
async function toggleExcerpt(id,wanted){
 if(excerptPending.has(id))return;
 excerptPending.add(id);
 try{
  const result=await api('/posts/'+encodeURIComponent(id)+'/excerpt','PUT',{excerpted:wanted});
  timelineCards(`[data-post-menu="${CSS.escape(id)}"]`).forEach(el=>{el.dataset.excerpted=result.excerpted?'1':'';});
  timelineCards(`article[data-post-id="${CSS.escape(id)}"] > .post-body .post-header`).forEach(header=>{header.querySelector('.excerpt-badge')?.remove();if(result.excerpted)header.querySelector('.timeline-author')?.insertAdjacentHTML('afterend',excerptBadge(result));});
  expireTimelineSnapshots('excerpts');
  if(state.timelineTab==='excerpts'&&!result.excerpted&&!state.focusPost)removeTimelineCard(id);
  toast(result.excerpted?'已加入摘录':'已取消摘录');
 }catch(err){toast(err.message,true);}
 finally{excerptPending.delete(id);}
}
function postMenuButton(p){
 return `<span class="post-menu-wrap"><button type="button" class="post-menu-button" data-post-menu="${escape(p.id)}" data-excerpted="${p.excerpted?'1':''}" aria-haspopup="menu" aria-expanded="false" aria-label="更多操作" title="更多操作">${icon('more')}</button></span>`;
}
let postDeleteID='',postDeleteReplies=false,postDeleting=false;
let postMenuListening=false;
function listenPostMenu(){
 if(postMenuListening)return;postMenuListening=true;
 document.addEventListener('click',event=>{if(!event.target.closest('.post-menu-wrap'))closePostMenu();});
 document.addEventListener('keydown',event=>{
  const menu=document.querySelector('.post-menu');if(!menu)return;
  if(event.key==='Escape'){event.preventDefault();closePostMenu(true);return;}
  if(!['ArrowDown','ArrowUp'].includes(event.key)||!menu.contains(document.activeElement))return;
  const items=[...menu.querySelectorAll('[role="menuitem"]')],i=items.indexOf(document.activeElement);
  event.preventDefault();items[(i+(event.key==='ArrowDown'?1:items.length-1))%items.length].focus();
 });
}
function closePostMenu(focusButton=false){
 const menu=document.querySelector('.post-menu');if(!menu)return;
 const button=menu.parentElement.querySelector('[data-post-menu]');
 menu.remove();if(button){button.setAttribute('aria-expanded','false');if(focusButton)button.focus();}
}
function togglePostMenu(button){
 listenPostMenu();
 const open=button.getAttribute('aria-expanded')==='true';closePostMenu();if(open)return;
 const id=escape(button.dataset.postMenu);
 button.insertAdjacentHTML('afterend',`<div class="post-menu" role="menu" aria-label="推文操作">${button.dataset.excerpted?`<button type="button" role="menuitem" data-excerpt-id="${id}" data-excerpt-wanted="">${icon('bookmark')}取消摘录</button>`:`<button type="button" role="menuitem" data-excerpt-id="${id}" data-excerpt-wanted="1">${icon('plus')}加入摘录</button>`}<button type="button" role="menuitem" class="danger-item" data-delete-post="${id}">${icon('trash')}删除推文</button><button type="button" role="menuitem" class="danger-item" data-delete-post="${id}" data-delete-replies="1">${icon('trash')}删除推文及所有回复</button></div>`);
 button.setAttribute('aria-expanded','true');
 button.nextElementSibling.querySelector('[role="menuitem"]').focus();
}
function confirmDeletePost(item){
 if(postDeleting)return;
 postDeleteID=item.dataset.deletePost;postDeleteReplies=item.dataset.deleteReplies==='1';closePostMenu();
 $('post-delete-title').textContent=postDeleteReplies?'删除这条推文及所有回复？':'删除这条推文？';
 $('post-delete-text').textContent=postDeleteReplies?'这条推文和它下面已归档的全部回复（含多级回复、所有作者）都会删除：图片和视频文件永久删除，无法恢复；文字从时间线、收藏和搜索中隐藏，之后的采集也不会再把它们加回来。':'推文的图片和视频文件会被永久删除，无法恢复；文字会从时间线、收藏和搜索中隐藏。之后的采集也不会再把它加回来。';
 const confirm=$('post-delete-confirm');confirm.disabled=false;confirm.textContent=postDeleteReplies?'删除推文及回复':'确认删除';
 $('post-delete-dialog').showModal();
}
async function deletePost(){
 const id=postDeleteID;if(!id||postDeleting)return;
 const label=postDeleteReplies?'删除推文及回复':'确认删除';
 postDeleting=true;const button=$('post-delete-confirm');button.disabled=true;button.textContent='正在删除…';
 try{
  const result=await api('/posts/'+encodeURIComponent(id)+(postDeleteReplies?'?replies=1':''),'DELETE');
  $('post-delete-dialog').close();
  removeTimelineCard(id);
  toast(result.message||'推文已删除',result.media_failed>0);
  if(state.focusPost===id&&typeof leavePostDetail==='function')leavePostDetail();
 }catch(err){toast(err.message,true);button.disabled=false;button.textContent=label;}
 finally{postDeleting=false;}
}
function reconcileBookmarks(items,revision){
 for(const p of items){const newer=bookmarkOverrides.get(p.id);if(newer&&newer.revision>revision){p.bookmarked=newer.bookmarked;p.bookmarked_at=newer.bookmarked_at;}if(p.quote)reconcileBookmarks([p.quote],revision);}
}
async function toggleBookmark(button){
 const id=button.dataset.bookmarkId;if(bookmarkPending.has(id))return;
 const session=bookmarkSession,wanted=button.getAttribute('aria-pressed')!=='true';
 bookmarkPending.add(id);
 const buttons=()=>timelineCards(`[data-bookmark-id="${id}"]`);
 buttons().forEach(el=>{el.disabled=true;});
 try{
  const result=await api('/posts/'+encodeURIComponent(id)+'/bookmark','PUT',{bookmarked:wanted});
  if(session!==bookmarkSession||!state.authenticated)return;
  bookmarkOverrides.set(id,{...result,revision:++bookmarkRevision});
  buttons().forEach(el=>{el.classList.toggle('bookmarked',result.bookmarked);el.setAttribute('aria-pressed',String(result.bookmarked));el.setAttribute('aria-label',result.bookmarked?'取消收藏':'收藏推文');el.title=result.bookmarked?'取消收藏':'收藏推文';});
  expireTimelineSnapshots('bookmarks');
  if(state.timelineTab==='bookmarks'&&!result.bookmarked){
   const card=$('posts').querySelector(`article[data-post-id="${id}"]`);
   if(card){card.remove();state.postIDs.delete(id);if(state.total>=0)state.total=Math.max(0,state.total-1);state.offset=Math.max(0,state.offset-1);updateTimelineEmpty();updateTimelineLoader();if(!state.postIDs.size&&state.hasMore)loadMorePosts();}
  }
  toast(result.bookmarked?'已收藏':'已取消收藏');
 }catch(err){if(session===bookmarkSession)toast(err.message,true);}
 finally{if(session===bookmarkSession){bookmarkPending.delete(id);buttons().forEach(el=>{el.disabled=false;});}}
}
function replyHTML(p){
 if(!p.reply_to)return '';
 const q=p.reply_preview,source=`https://x.com/i/status/${encodeURIComponent(p.reply_to)}`;
 const username=q?.username||(p.self_reply?p.username:'?'),name=escape(q?.name||username);
 const rail=`<div class="reply-thread-rail">${avatar(username,'post-avatar',q?.avatar_url||(p.self_reply?p.avatar_url||userAvatar(p.username):''))}</div>`;
 if(!q)return `<a class="post-body reply-preview reply-preview-missing" href="${source}" target="_blank" rel="noopener noreferrer" aria-label="回复的推文尚未归档或关系无法确认，在 X 查看原文（新标签页）">${rail}<div class="post-content"><div class="reply-preview-label">回复的推文</div><p class="reply-preview-text">尚未归档或关系无法确认</p></div></a>`;
 const author=p.self_reply&&p.archive_target?`<a href="${userURL(p.archive_target)}">${name}</a>`:name;
 return `<section class="post-body reply-preview" aria-label="回复的推文">${rail}<div class="post-content"><div class="reply-preview-label">原帖摘要</div><div class="post-header"><div class="timeline-author"><strong>${author}</strong><span class="timeline-meta"><a class="timeline-handle" href="${source}" target="_blank" rel="noopener noreferrer">@${escape(username)}</a><span class="timeline-date"> · ${escape(date(q.created_at))}</span></span></div></div><p class="reply-preview-text">${q.text?linkify(q.text,q.links,p.mentions):'原帖没有文字，可能包含媒体'}</p><a class="reply-parent-source" href="${source}" target="_blank" rel="noopener noreferrer">在 X 查看原文 ↗</a></div></section>`;
}
function quoteHTML(p,depth=0){
 if(!p.quote_id)return '';
 if(p.quote_deleted)return `<div class="quote-unavailable quote-deleted">${icon('trash')}<span>该推文已删除</span></div>`;
 if(!p.quote)return `<div class="quote-unavailable">${icon('lock')}<span>引用内容暂不可用或尚未归档</span><a href="https://x.com/i/status/${encodeURIComponent(p.quote_id)}" target="_blank" rel="noopener noreferrer">查看原文 ↗</a></div>`;
 const limit=state.settings?.quote_display_depth??4;
 if(depth>=limit)return `<div class="quote-unavailable quote-collapsed"><span>引用推文已折叠</span><button type="button" class="text-button" data-open-post="${escape(p.quote_id)}">查看引用 →</button></div>`;
 const q=p.quote;
 const source=`https://x.com/i/status/${encodeURIComponent(q.id)}`;
 const text=displayPostText(q);
 return `<div class="quote-card" data-quote-post="${escape(q.id)}" role="link" tabindex="0" aria-label="查看 @${escape(q.username)} 的引用推文"><div class="quote-content"><div class="quote-heading"><div class="quote-author">${avatar(q.username,'tiny-quote',q.avatar_url||userAvatar(q.username))}<strong>${escape(q.name||q.username)}</strong><a class="quote-handle" href="${source}" target="_blank" rel="noopener noreferrer" aria-label="在 X 查看 @${escape(q.username)} 的这条引用推文">${highlightSearch('@'+escape(q.username))}</a><span>· ${escape(date(q.created_at))}</span></div></div>${postTextHTML(text,q,'post-text quote-text')}${mediaHTML(q)}${pollHTML(q)}${quoteHTML(q,depth+1)}</div></div>`;
}
function postHTML(p,options={}){
 const source=`https://x.com/i/status/${encodeURIComponent(p.id)}`,text=displayPostText(p);
 // A repost shows the original author; the account that reposted goes above.
 const r=p.repost,by=r||p,bySource=r?`https://x.com/i/status/${encodeURIComponent(r.id)}`:source;
 const authorLink=who=>{const name=who===r?highlightSearch(escape(who.name||who.username)):escape(who.name||who.username);return who.archive_target?`<a href="${userURL(who.archive_target)}" aria-label="查看 @${escape(who.username)} 的归档">${name}</a>`:name;};
 const author=authorLink(by);
 const reposted=r?`<div class="repost-line">${icon('repost')}<span><strong>${authorLink(p)}</strong> 转推了 · <a href="${source}" target="_blank" rel="noopener noreferrer" aria-label="在 X 查看这条转推">${escape(date(p.created_at))}</a></span></div>`:'';
 const role=options.threadRole||'',thread=!!role,classes=['post'];
 if(p.reply_to&&!thread)classes.push('reply-thread');
 if(thread)classes.push('thread-post','thread-'+role);
 if(p.has_replies)classes.push('has-replies');
 const action=p.has_replies&&!thread?`<div class="reply-preview-actions"><button type="button" class="text-button" data-open-post="${escape(p.id)}">查看回复 <span aria-hidden="true">→</span></button></div>`:'';
 const relation=role==='reply'&&p.reply_to?`<div class="thread-reply-target">回复 <button type="button" class="text-button" data-thread-parent="${escape(p.reply_to)}" aria-label="定位被回复的推文">${p.reply_preview?.username?'@'+escape(p.reply_preview.username):'这条推文'}</button></div>`:'';
 const open=role==='current'?'':` data-open-post="${escape(p.id)}" tabindex="0" aria-label="查看 @${escape(p.username)} 的推文详情"`;
 return `<article class="${classes.join(' ')}" data-post-id="${escape(p.id)}"${open}>${thread?'':replyHTML(p)}${reposted}<div class="post-body">${r?avatar(r.username,'post-avatar',r.avatar_url||userAvatar(r.username),r.archive_target):avatar(p.username,'post-avatar',p.avatar_url||userAvatar(p.username),p.archive_target||p.username)}<div class="post-content"><div class="post-header"><div class="timeline-author"><strong>${author}</strong><span class="timeline-meta"><a class="timeline-handle" href="${bySource}" target="_blank" rel="noopener noreferrer" aria-label="在 X 查看 @${escape(by.username)} 的这条推文">${highlightSearch('@'+escape(by.username))}</a><span class="timeline-date"> · ${escape(date(by.created_at))}</span></span></div>${excerptBadge(p)}${p.repost_id&&!r?'<span class="badge neutral">转推</span>':''}${bookmarkButton(p)}${postMenuButton(p)}</div>${relation}<div class="post-main">${postTextHTML(text,p,'post-text')}${mediaHTML(p)}${pollHTML(p)}${quoteHTML(p)}${action}</div></div></div></article>`;
}
let timelinePrefetchTarget=null;
const timelineObserver='IntersectionObserver' in window?new IntersectionObserver(entries=>{
 if(typeof mediaViewerOpen==='function'&&mediaViewerOpen())return;
 if(entries.some(e=>e.isIntersecting&&(e.target===timelinePrefetchTarget||e.target===$('timeline-loader')))&&!state.postsError)loadMorePosts();
},{rootMargin:'0px 0px 320px 0px'}):null;
function observeTimelineEnd(){
 if(typeof observeTimelineVideos==='function')observeTimelineVideos();
 timelineObserver?.disconnect();timelinePrefetchTarget=null;
 if(typeof mediaViewerOpen==='function'&&mediaViewerOpen())return;
 if(!timelineObserver||state.postsLoading||state.postsError||!state.hasMore||!state.authenticated||!['home','user'].includes(state.view))return;
 // Observe a top-level post, not nested quotes, so tall media gets the same
 // three-post head start as text. Recalculate after append or unbookmark.
 const cards=$('posts').children;
 timelinePrefetchTarget=cards[Math.max(0,cards.length-3)]||$('timeline-loader');
 timelineObserver.observe(timelinePrefetchTarget);
 if(timelinePrefetchTarget!==$('timeline-loader'))timelineObserver.observe($('timeline-loader'));
}
function updateTimelineLoader(){
 const count=state.postIDs.size;
 $('result-count').textContent=state.total>=0?number(state.total):count?`已加载 ${number(count)}`:'…';
 $('posts').setAttribute('aria-busy',String(state.postsLoading));
 $('load-status').textContent=state.postsLoading?(timelineLoadFlight?.replace?'正在刷新动态…':count?'正在加载更多…':'正在加载动态…'):state.postsError?'加载失败，已显示的内容已保留。':count?`已显示 ${number(count)} 条${state.total>=0?`，共 ${number(state.total)} 条`:''}${state.hasMore?'':' · 已全部加载'}`:'暂无归档内容';
 $('load-more').hidden=state.postsLoading||(!state.hasMore&&!state.postsError);
 $('load-more').textContent=state.postsError?'重试加载':'加载更多';
 if(typeof syncTimelineNotice==='function')syncTimelineNotice();
 observeTimelineEnd();
}
// Bookmarks and excerpts are picked by hand, so they always include reposts.
function repostsHidden(){return !!state.hideReposts&&!['bookmarks','excerpts'].includes(state.timelineTab);}
function syncRepostFilter(){
 const button=$('hide-reposts');button.hidden=['bookmarks','excerpts'].includes(state.timelineTab);
 button.setAttribute('aria-pressed',String(!!state.hideReposts));
}
// Identifies the list a page was loaded for, so it is only reused for that list.
function timelineQueryKey(){return JSON.stringify([state.focusPost||'',state.target,state.timelineTab,$('search').value,$('kind-filter').value,repostsHidden(),$('date-from').value,$('date-to').value]);}
// Whole days in the reader's own time zone, whichever end was filled in first.
function searchDates(){
 const [from,to]=[$('date-from').value,$('date-to').value],start=value=>new Date(value+'T00:00').getTime();
 let [first,last]=from&&to&&from>to?[to,from]:[from,to];
 if(last){const end=new Date(last+'T00:00');end.setDate(end.getDate()+1);last=end.getTime();}
 return {since:first?start(first):0,until:last||0};
}
function updateTimelineEmpty(){
 $('post-empty').hidden=state.postIDs.size>0;
 const filtered=$('search').value||$('kind-filter').value||$('date-from').value||$('date-to').value||state.timelineTab==='media'||repostsHidden(),bookmarks=state.timelineTab==='bookmarks',excerpts=state.timelineTab==='excerpts';
 $('post-empty').querySelector('h3').textContent=filtered?'没有找到匹配的动态':bookmarks?'还没有收藏的推文':excerpts?'还没有摘录的推文':state.timelineTab==='following'?'暂无关注动态':state.timelineTab==='replies'?'还没有保存的回复':'还没有保存的推文';
 $('empty-text').textContent=filtered?(repostsHidden()?'当前已隐藏转推，可点击「隐藏转推」重新显示。':'')+'搜索也会匹配引用推文；媒体筛选包含引用中的图片和视频。':excerpts?'在「链接解析」中粘贴推文链接，点击「加入摘录」即可单独保存这条推文，不会采集该账号的其他推文。':bookmarks?(state.view==='user'?'点击推文右上角的书签即可收藏；引用推文可先点击打开详情再收藏。':'点击推文右上角的书签，即可保存到收藏。收藏不受账号首页显示开关影响。'):state.timelineTab==='following'?'前往账号主页点击「关注」。此处仅显示已关注且开启首页显示的账号已归档动态。':state.timelineTab==='replies'?'在监控账号设置中开启「包含回复」，采集后会显示该用户发出的回复。':state.view==='home'?'暂无可显示的动态。请先采集，或在「账号」中开启「在主时间线显示」。':'采集完成后，该用户的推文及引用内容会显示在这里。';
}
async function refreshPosts({preserve=false}={}){
 if(!preserve&&typeof cancelTimelinePull==='function')cancelTimelinePull();
 cancelPostReads();
 if(typeof resetPostThread==='function')resetPostThread();
 if(typeof beginReadingList==='function')beginReadingList();
 clearTimeout(searchTimer);timelineObserver?.disconnect();state.postRequest++;
 state.postsLoading=false;state.postsError=false;state.postsRefreshError=false;
 if(!preserve){
  releaseTimelineMedia();
  state.postsQuery='';state.offset=0;state.cursor='';state.total=-1;state.postIDs.clear();state.hasMore=true;
  $('posts').replaceChildren();$('post-empty').hidden=true;$('result-count').textContent='…';
 }
 return loadMorePosts({replace:preserve});
}
let timelineLoadPromise=null,timelineLoadFlight=null;
function loadMorePosts(options={}){
 if(state.postsLoading){
  if(timelineLoadFlight?.id===state.postRequest){
   if(!options.background)timelineLoadFlight.background=false;
   else if(options.isCurrent)timelineLoadFlight.consumers.push(options.isCurrent);
  }
  return timelineLoadPromise||Promise.resolve();
 }
 const flight={id:state.postRequest,replace:!!options.replace||!!state.postsRefreshError,background:!!options.background,consumers:[options.isCurrent||(()=>true)]};
 timelineLoadFlight=flight;timelineLoadPromise=fetchMorePosts(flight);return timelineLoadPromise;
}
async function fetchMorePosts(flight){
 if(!state.authenticated||!['user','home'].includes(state.view)||state.postsLoading||(!state.hasMore&&!flight.replace))return;
 const id=state.postRequest,revision=bookmarkRevision,query=timelineQueryKey();
 state.postsLoading=true;state.postsError=false;timelineObserver?.disconnect();updateTimelineLoader();
 const q=new URLSearchParams({q:$('search').value,target:state.target,kind:$('kind-filter').value,section:state.timelineTab,offset:String(flight.replace?0:state.offset),count:'0'});
 if(repostsHidden())q.set('reposts','0');
 const {since,until}=searchDates();if(since>0)q.set('since',String(since));if(until>0)q.set('until',String(until));
 if(state.cursor&&!flight.replace){q.set('before',state.cursor);q.delete('offset');}
 try{
  const r=await api(state.focusPost?'/posts/'+encodeURIComponent(state.focusPost):'/posts?'+q);if(flight.background&&!flight.consumers.some(active=>active()))return;if(id!==state.postRequest||!state.authenticated||!['user','home'].includes(state.view))return;
  if(state.timelineTab==='bookmarks'&&revision!==bookmarkRevision){return await refreshPosts({preserve:flight.replace});}
  reconcileBookmarks(r.items,revision);
  if(flight.replace){
   releaseTimelineMedia();$('posts').replaceChildren();
   state.offset=0;state.cursor='';state.total=-1;state.postIDs.clear();state.postsRefreshError=false;
  }
  if(r.total>=0)state.total=r.total;
  const fresh=r.items.filter(p=>{if(state.postIDs.has(p.id))return false;state.postIDs.add(p.id);return true;});
  $('posts').insertAdjacentHTML('beforeend',fresh.map(p=>postHTML(p,state.focusPost?{threadRole:'current'}:{})).join(''));
  state.offset+=r.items.length;state.cursor=r.next_cursor||'';state.hasMore=r.items.length>0&&(r.has_more??state.offset<r.total);
  if(!state.hasMore&&state.total<0)state.total=state.postIDs.size;
  state.postsQuery=query;updateTimelineEmpty();if(typeof placeReadMarker==='function')placeReadMarker();return true;
 }catch(err){
  if(isRequestAbort(err))return;
  if(id!==state.postRequest||!state.authenticated||!['user','home'].includes(state.view))return;
  if(flight.background&&!flight.consumers.some(active=>active()))return;
  state.postsError=true;state.postsRefreshError=flight.replace;if(!flight.background)toast(err.message,true);return false;
 }finally{
  if(id===state.postRequest&&state.authenticated&&['user','home'].includes(state.view)){
   state.postsLoading=false;updateTimelineLoader();
  }
 }
}
// Media viewers share the timeline's filters, cursor and in-flight request.
async function nextTimelineMedia(current,selector,isCurrent){
 const request=state.postRequest;
 while(request===state.postRequest&&isCurrent()&&current.isConnected){
  const items=[...$('posts').querySelectorAll(selector)],index=items.indexOf(current);
  if(index<0)return null;
  if(items[index+1])return items[index+1];
  if(!state.hasMore)return null;
  const offset=state.offset;
  await loadMorePosts();
  if(state.postsError||state.offset===offset)return null;
 }
 return null;
}
function locateQuotedPost(id){
 if(!/^\d{1,64}$/.test(id))return;
 const post=[...$('posts').children].find(el=>el.dataset.postId===id);
 if(post){post.tabIndex=-1;post.focus({preventScroll:true});post.scrollIntoView({block:'center',behavior:'instant'});post.classList.add('post-located');setTimeout(()=>post.classList.remove('post-located'),2400);return;}
 openPostDetail(id);
}
$('post-detail-back').addEventListener('click',()=>leavePostDetail());
$('posts').addEventListener('click',event=>{
 const opener=event.target.closest('[data-open-post]');
 if(opener?.matches('button')){event.preventDefault();openPostDetail(opener.dataset.openPost);return;}
 if(event.target.closest('a,button,input,select,video,audio,[role="slider"],.video-slot')||window.getSelection()?.isCollapsed===false)return;
 const quote=event.target.closest('[data-quote-post]');if(quote)locateQuotedPost(quote.dataset.quotePost);
 else if(opener&&opener.dataset.openPost!==state.focusPost)openPostDetail(opener.dataset.openPost);
});
$('posts').addEventListener('keydown',event=>{
 const quote=event.target.closest('[data-quote-post]');
 if(!['Enter',' '].includes(event.key))return;
 if(quote&&event.target===quote){event.preventDefault();locateQuotedPost(quote.dataset.quotePost);return;}
 const post=event.target.closest('article[data-open-post]');
 if(post&&event.target===post&&post.dataset.openPost!==state.focusPost){event.preventDefault();openPostDetail(post.dataset.openPost);}
});
$('load-more').addEventListener('click',()=>loadMorePosts());
$('posts').addEventListener('click',event=>{
  const bookmark=event.target.closest('[data-bookmark-id]');if(bookmark){event.preventDefault();toggleBookmark(bookmark);return;}
  const excerpt=event.target.closest('[data-excerpt-id]');if(excerpt){event.preventDefault();closePostMenu();void toggleExcerpt(excerpt.dataset.excerptId,excerpt.dataset.excerptWanted==='1');return;}
  const menu=event.target.closest('[data-post-menu]');if(menu){event.preventDefault();togglePostMenu(menu);return;}
  const remove=event.target.closest('[data-delete-post]');if(remove){event.preventDefault();confirmDeletePost(remove);return;}
  const image=event.target.closest('[data-image]');if(image){
   const items=[...$('posts').querySelectorAll('[data-image]')];
   openGallery(items.map(item=>item.dataset.image),Math.max(0,items.indexOf(image)),true);
  }
  if(event.target.classList.contains('expand-text')){const text=event.target.previousElementSibling;const expanded=text.classList.toggle('expanded');event.target.textContent=expanded?'收起全文':'展开全文';}
});
$('search').addEventListener('input',()=>{if(typeof cancelTimelinePull==='function')cancelTimelinePull();cancelPostReads();clearTimeout(searchTimer);state.postRequest++;state.hasMore=false;state.postsLoading=true;timelineObserver?.disconnect();updateTimelineLoader();searchTimer=setTimeout(()=>refreshPosts(),300);});
$('kind-filter').addEventListener('change',()=>refreshPosts());
function localDate(daysAgo=0){const d=new Date();d.setDate(d.getDate()-daysAgo);return `${d.getFullYear()}-${String(d.getMonth()+1).padStart(2,'0')}-${String(d.getDate()).padStart(2,'0')}`;}
function syncDateFilter(open=!$('date-range').hidden){
 const active=!!($('date-from').value||$('date-to').value);
 $('date-range').hidden=!open;$('date-clear').hidden=!active;
 $('date-filter').classList.toggle('active',active);$('date-filter').setAttribute('aria-expanded',String(open));
 $('date-filter').setAttribute('aria-label',active?'日期范围（已设置）':'日期范围');
}
function setSearchDates(from='',to=''){$('date-from').value=from;$('date-to').value=to;syncDateFilter(!!(from||to));}
$('date-filter').addEventListener('click',()=>syncDateFilter($('date-range').hidden));
for(const id of ['date-from','date-to'])$(id).addEventListener('change',()=>{syncDateFilter(true);void refreshPosts();});
for(const button of document.querySelectorAll('[data-date-days]'))button.addEventListener('click',()=>{setSearchDates(localDate(Number(button.dataset.dateDays)-1),localDate());void refreshPosts();});
$('date-clear').addEventListener('click',()=>{setSearchDates();void refreshPosts();});
try{state.hideReposts=localStorage.getItem('xm-hide-reposts')==='1';}catch(_){/* Storage may be blocked; the choice then lasts for this visit. */}
$('hide-reposts').addEventListener('click',()=>{
 state.hideReposts=!state.hideReposts;
 try{localStorage.setItem('xm-hide-reposts',state.hideReposts?'1':'0');}catch(_){/* See above. */}
 syncRepostFilter();void refreshPosts();
});
$('refresh-archive').addEventListener('click',()=>action($('refresh-archive'),()=>Promise.all([refreshUsers('',true),refreshMonitors(),refreshOverview(true)])));
$('refresh-user').addEventListener('click',()=>action($('refresh-user'),async()=>{const request=state.navRequest;await Promise.all([refreshUsers(state.target,true),refreshOverview(true)]);if(request===state.navRequest){renderProfile();await refreshPosts();}}));
for(const header of document.querySelectorAll('[data-timeline-top]')){
 header.addEventListener('click',event=>{
  if(event.target.closest('a,button:not(.timeline-top-button)'))return;
  window.scrollTo({top:0,behavior:window.matchMedia('(prefers-reduced-motion: reduce)').matches?'instant':'smooth'});
 });
}


function monitorStatus(m) { if(m.running)return ['采集中','running'];if(m.requested||m.queued_job)return ['已排队','warn'];if(!m.enabled)return ['已暂停','neutral'];if(state.overview?.cookie_blocked)return ['需更新 Cookie','warn'];if(!state.overview?.cookie_ready)return ['等待 Cookie','warn'];if(Number(state.overview?.cooldown_until)>state.overview?.server_time)return ['限流冷却','warn'];if(state.overview?.paused)return ['全局已暂停','neutral'];if(m.last_status==='budget_wait')return ['等待下次采集','neutral'];if(m.last_status==='incomplete')return ['任务未完成','warn'];if(m.attention&&(m.attention.confirmed||['suspended','protected','identity_conflict'].includes(m.attention.code)))return [{suspended:'账号被冻结',protected:'受保护无权限',identity_conflict:'用户名指向其他账号'}[m.attention.code],'warn'];if(Object.hasOwn(m,'attention')?m.attention:m.last_error)return ['需关注','error'];return ['监控中','']; }
function checkpointHTML(m) {
  if(!m.catchup)return '';
  const checkpoint=m.checkpoint;
  if(!checkpoint)return '<div class="table-sub checkpoint-status">历史补采中 · 正在建立分页断点</div>';
  const phase=checkpoint.phase==='replies'?'回复时间线':'普通推文时间线';
  const reached=checkpoint.reached_at?`<div class="table-sub checkpoint-reached">已读取至 ${escape(date(checkpoint.reached_at))}<span>（当前最旧内容）</span></div>`:'';
  const saved=checkpoint.saved_at?' · '+escape(date(checkpoint.saved_at,true)):'';
  return `<div class="table-sub checkpoint-status">历史补采中 · ${phase}</div>${reached}<div class="table-sub checkpoint-saved">分页断点已保存，下轮从此处继续${saved}</div>`;
}
const baselineLabels={not_started:'尚未补采历史',backfilling:'历史补采中',visible_history_complete:'当前可见历史已完成',partial:'可见历史范围不确定',blocked:'历史补采受阻'};
function baselineHTML(m){const label=baselineLabels[m.baseline_status]||m.baseline_status||'尚未补采历史';const detail=m.baseline_finished?` · ${date(m.baseline_finished,true)}`:'';return `<div class="table-sub baseline-status">${escape(label+detail)}</div>`;}
function monitorNextStep(m){
 if(m.running)return '<div class="table-sub"><a href="#activity">查看当前进度 →</a></div>';
 if(m.queued_job){
  const j=m.queued_job,o=state.overview||{};
  const reason=o.cookie_blocked?'等待更新 X 登录凭据':!o.cookie_ready?'等待导入 X 登录凭据':Number(o.cooldown_until)>o.server_time?'限流冷却中，最早 '+date(Number(o.cooldown_until),true)+' 重试':o.paused&&j.source!=='manual'?'自动采集已暂停，任务保留在队列':j.retry_at>(o.server_time||0)?'最早 '+date(j.retry_at,true)+' 重试':'等待前序任务完成';
  return `<div class="table-sub">${escape(reason)} · <a href="#activity">查看队列 →</a></div>`;
 }
 if(!['incomplete','media_failed','failed','interrupted'].includes(m.last_status)&&!m.catchup)return '';
 if(!m.enabled||state.overview?.paused)return '<div class="table-sub next-step">自动采集已暂停；可手动继续，或恢复自动采集。</div>';
 if(state.overview?.cookie_blocked)return '<div class="table-sub next-step">请先在设置中更新 X 登录凭据。</div>';
 if(Number(state.overview?.cooldown_until)>state.overview?.server_time)return '<div class="table-sub next-step">限流冷却结束后才能继续，手动任务也需等待。</div>';
 return `<div class="table-sub next-step">${m.next_run>(state.overview?.server_time||0)?'下次计划 '+escape(date(m.next_run,true)):'已到计划时间，等待调度'}；也可手动继续。</div>`;
}
function collectionActions(m){
  if(m.running)return `<button class="text-button" data-monitor="${m.username}" data-op="stop">停止并暂停监控</button>`;
  if(m.queued_job)return `<button class="text-button" data-monitor="${m.username}" data-op="cancel-queue">取消本次排队</button>`;
  if(m.requested)return '<span class="muted">正在加入队列</span>';
  if(m.baseline_status==='not_started'||m.baseline_status==='backfilling'||!m.baseline_status)return `<button class="text-button" data-monitor="${m.username}" data-op="backfill">继续补采历史</button>`;
  const rescan=`<button class="text-button" data-monitor="${m.username}" data-op="rescan">重新扫描</button>`;
  return `<button class="text-button" data-monitor="${m.username}" data-op="run">动态更新</button>${rescan}`;
}
let monitorRequest=0,monitorListReady=false;
async function refreshMonitors() {
 const request=++monitorRequest,nav=state.navRequest;
 try{
  const list=await api('/monitors?stats=0');
  if(!state.authenticated||request!==monitorRequest||nav!==state.navRequest)return;
  state.monitors=list;monitorListReady=true;$('account-monitor-status').hidden=true;
  if(state.view==='archive')renderUsers();
 }catch(err){
  if(state.authenticated&&request===monitorRequest&&nav===state.navRequest){$('account-monitor-status').hidden=false;$('account-monitor-status').textContent='采集状态更新失败；归档仍可浏览，请点击刷新重试。';}
  throw err;
 }
}
function visibleInTimeline(m){return m.show_in_timeline!==false;}
$('monitor-filter').addEventListener('change',renderUsers);
$('account-state-filter').addEventListener('change',renderUsers);
$('timeline-filter').addEventListener('change',renderUsers);
$('monitor-sort').addEventListener('change',renderUsers);
// Drafts stay in the current page only; credentials are never written to browser storage.
const settingsBaselines=new Map();
function settingsSnapshot(id){return JSON.stringify([...$(id).elements].filter(el=>el.id&&!['submit','button','file','fieldset'].includes(el.type)&&el.tagName!=='FIELDSET').map(el=>[el.id,el.type==='checkbox'?el.checked:el.value]));}
function settingsFormDirty(id){return settingsBaselines.has(id)&&settingsBaselines.get(id)!==settingsSnapshot(id);}
function updateSettingsDraftNotice(){
 const dirty=[...settingsBaselines.keys()].some(settingsFormDirty);
 $('settings-draft-notice').hidden=!dirty;
 for(const [form,label] of [['collection-settings-form','collection-draft-status'],['chrome-runtime-form','chrome-runtime-draft-status'],['archive-display-form','display-draft-status']])$(label).textContent=settingsFormDirty(form)?'有未保存修改':'设置已保存';
}
function acceptSettingsForm(id,snapshot=settingsSnapshot(id)){settingsBaselines.set(id,snapshot);updateSettingsDraftNotice();}
function hydrateSettingsForm(id,fill){if(settingsFormDirty(id))return;fill();acceptSettingsForm(id);}
// Flow links reveal the related settings without submitting or resetting drafts.
for(const button of document.querySelectorAll('[data-crawler-target]'))button.addEventListener('click',()=>{
 const target=$(button.dataset.crawlerTarget);if(!target)return;
 if(target.tagName==='DETAILS')target.open=true;
 const focus=target.tagName==='DETAILS'?target.querySelector('summary'):target.querySelector('h2,h3');
 if(focus){if(focus.tagName!=='SUMMARY')focus.tabIndex=-1;focus.focus({preventScroll:true});}
 target.scrollIntoView({block:'start',behavior:'instant'});
});
for(const button of document.querySelectorAll('[data-crawler-settings]'))button.addEventListener('click',()=>{
 const name=button.dataset.crawlerSettings;selectSettingsTab(name,true);
 if(name==='data'&&typeof selectDataTab==='function')selectDataTab('location');
 $('settings-'+name).scrollIntoView({block:'start',behavior:'instant'});
});
function updateCollectionSummaries(){
 $('plan-summary').textContent=`周期 ${$('default-interval').value} 小时 · 账号间隔 ${$('queue-interval').value} 秒`;
 $('timeline-summary').textContent=`滚动等待 ${$('scroll-delay').value} ± ${$('scroll-jitter').value} 秒`;
 $('browser-summary').textContent=`每个任务最多 ${$('browser-max-age').value} 小时 · 每个会话最多 ${$('browser-max-tasks').value} 次任务`;
 $('network-summary').textContent=`请求超时 ${$('request-timeout').value} 秒 · ${{conservative:'保守',balanced:'均衡',fast:'快速'}[$('rate-limit-mode').value]}`;
 $('media-summary').textContent=`单文件 ${$('max-media-mib').value} MiB · 首次重试等待 ${$('media-retry-initial').value} 分钟`;
}
for(const form of document.querySelectorAll('#view-settings form')){
 for(const event of ['input','change'])form.addEventListener(event,()=>{updateSettingsDraftNotice();if(['collection-settings-form','chrome-runtime-form'].includes(form.id)){updateScrollSpacingHelp();updateCollectionSummaries();}});
 form.addEventListener('invalid',event=>{let el=event.target.parentElement;while(el&&el!==form){if(el.tagName==='DETAILS')el.open=true;el=el.parentElement;}},true);
}
window.addEventListener('beforeunload',event=>{if([...settingsBaselines.keys()].some(settingsFormDirty)){event.preventDefault();event.returnValue='';}});
function updateKeyboardLayout(){document.body.classList.toggle('keyboard-open',!!window.visualViewport&&window.innerHeight-window.visualViewport.height>150);}
window.visualViewport?.addEventListener('resize',updateKeyboardLayout);
const collectionDefaults={timeline:{'scroll-delay':20,'scroll-jitter':5,'timeline-idle-seconds':24,'known-boundary-posts':3},browser:{'browser-max-age':6,'browser-max-tasks':100},network:{'rate-limit-mode':'balanced','request-timeout':300},media:{'max-media-mib':512,'media-retry-initial':5,'media-retry-max':24}};
for(const button of document.querySelectorAll('[data-default-group]'))button.addEventListener('click',()=>{
 for(const [id,value] of Object.entries(collectionDefaults[button.dataset.defaultGroup]))$(id).value=value;
 updateScrollSpacingHelp();updateCollectionSummaries();updateSettingsDraftNotice();
 $(button.closest('form').id==='chrome-runtime-form'?'chrome-runtime-result':'collection-settings-result').textContent='已填入本组默认值，保存后生效。';
});
$('collection-settings-form').addEventListener('submit',event=>{event.preventDefault();action(event.submitter,async()=>{
  const submitted=settingsSnapshot('collection-settings-form');
  const input={queue_interval_seconds:Number($('queue-interval').value),rate_limit_mode:$('rate-limit-mode').value,request_timeout_seconds:Number($('request-timeout').value),max_media_bytes:Number($('max-media-mib').value)*1048576,media_retry_initial_seconds:Number($('media-retry-initial').value)*60,media_retry_max_seconds:Number($('media-retry-max').value)*3600};
  const interval=Math.round(Number($('default-interval').value)*3600);
  if(interval!==state.settings.default_interval_seconds)input.default_interval_seconds=interval;
  await api('/settings','PUT',input);state.settings=await api('/settings');
  acceptSettingsForm('collection-settings-form',submitted);populateCollectionSettings(state.settings);
  $('collection-settings-result').textContent=input.default_interval_seconds!==undefined?'采集设置已保存；跟随全局的账号已重新安排下次采集。其他设置从下一个任务生效，账号间隔会更新当前等待。':'采集设置已保存；从下一个任务生效，账号间隔会更新当前等待。';toast('采集设置已保存');
});});
$('chrome-runtime-form').addEventListener('submit',event=>{event.preventDefault();action(event.submitter,async()=>{
 const submitted=settingsSnapshot('chrome-runtime-form');
 const input={scroll_delay_seconds:Number($('scroll-delay').value),scroll_jitter_seconds:Number($('scroll-jitter').value),timeline_idle_seconds:Number($('timeline-idle-seconds').value),known_boundary_posts:Number($('known-boundary-posts').value),browser_max_age_seconds:Number($('browser-max-age').value)*3600,browser_max_tasks:Number($('browser-max-tasks').value)};
 await api('/settings','PUT',input);state.settings=await api('/settings');
 acceptSettingsForm('chrome-runtime-form',submitted);populateCollectionSettings(state.settings);
 $('chrome-runtime-result').textContent='浏览器参数已保存，下一个任务生效；当前任务继续使用原设置。';toast('浏览器参数已保存');
});});
$('archive-display-form').addEventListener('submit',event=>{event.preventDefault();action(event.submitter,async()=>{
  const submitted=settingsSnapshot('archive-display-form');
  await api('/settings','PUT',{archive_theme:$('archive-theme').value,timeline_page_size:Number($('timeline-page-size').value),quote_display_depth:Number($('quote-display-depth').value),video_default_muted:$('video-default-muted').checked,video_loop:$('video-loop').checked,video_auto_next:$('video-auto-next').checked,video_timeline_autoplay:$('video-timeline-autoplay').checked,video_timeline_preload:$('video-timeline-preload').checked,media_preload_mode:$('media-preload-mode').value,image_cache_seconds:Number($('image-cache-hours').value)*3600,video_cache_seconds:Number($('video-cache-minutes').value)*60});
  state.settings=await api('/settings');applyArchiveTheme(state.settings.archive_theme);populateArchiveDisplaySettings(state.settings);
  acceptSettingsForm('archive-display-form',submitted);$('archive-display-result').textContent='时间线设置已保存。';toast('时间线设置已保存');
});});
function populateSessionSettings(s){hydrateSettingsForm('session-settings-form',()=>{$('session-ttl-seconds').value=String(s.session_ttl_seconds??43200);});}
$('session-settings-form').addEventListener('submit',event=>{event.preventDefault();action(event.submitter,async()=>{
 const submitted=settingsSnapshot('session-settings-form');
 await api('/settings','PUT',{session_ttl_seconds:Number($('session-ttl-seconds').value)});
 state.settings=await api('/settings');acceptSettingsForm('session-settings-form',submitted);populateSessionSettings(state.settings);
 $('session-settings-result').textContent='已保存，下次登录生效；当前登录保持原到期时间。';toast('登录设置已保存');
});});
function populateSQLiteSettings(s){
 $('sqlite-performance-panel').hidden=s.database_driver!=='sqlite';
 hydrateSettingsForm('sqlite-performance-form',()=>{$('sqlite-read-connections').value=s.sqlite_read_connections??4;});
}
$('sqlite-performance-form').addEventListener('submit',event=>{event.preventDefault();action(event.submitter,async()=>{
 const submitted=settingsSnapshot('sqlite-performance-form');
 await api('/settings','PUT',{sqlite_read_connections:Number($('sqlite-read-connections').value)});
 state.settings=await api('/settings');acceptSettingsForm('sqlite-performance-form',submitted);populateSQLiteSettings(state.settings);
 $('sqlite-performance-result').textContent='读取设置已保存并生效，无需重启。';toast('读取设置已保存');
});});
function updateDisplaySettingsHelp(){
 const descriptions={off:'不额外预读后续媒体；切换时再按需加载。',standard:'提前准备后两张图片和下一条视频的基本信息，并按需加载后续推文。',enhanced:'在标准预加载的基础上，额外缓冲下一条视频；可能下载完整视频并增加流量。'};
 $('display-preload-help').textContent=descriptions[$('media-preload-mode').value]||descriptions.standard;
 $('display-loop-priority').hidden=!($('video-loop').checked&&$('video-auto-next').checked);
}
$('archive-display-form').addEventListener('change',updateDisplaySettingsHelp);
function populateArchiveDisplaySettings(s){hydrateSettingsForm('archive-display-form',()=>{$('archive-theme').value=s.archive_theme||'system';$('timeline-page-size').value=s.timeline_page_size||24;$('quote-display-depth').value=s.quote_display_depth??4;$('video-default-muted').checked=s.video_default_muted!==false;$('video-loop').checked=s.video_loop===true;$('video-auto-next').checked=s.video_auto_next===true;$('video-timeline-autoplay').checked=s.video_timeline_autoplay===true;$('video-timeline-preload').checked=s.video_timeline_preload===true;$('media-preload-mode').value=s.media_preload_mode||'standard';$('image-cache-hours').value=(s.image_cache_seconds||604800)/3600;$('video-cache-minutes').value=(s.video_cache_seconds||600)/60;});updateDisplaySettingsHelp();applyArchiveTheme(s.archive_theme||'system');}
function populateCollectionSettings(s){
 renderGlobalCollection(s.polling_paused);
 hydrateSettingsForm('collection-settings-form',()=>{
  $('default-interval').value=s.default_interval_seconds/3600;$('queue-interval').value=s.queue_interval_seconds;
  $('rate-limit-mode').value=s.rate_limit_mode;$('request-timeout').value=s.request_timeout_seconds;$('max-media-mib').value=s.max_media_bytes/1048576;$('media-retry-initial').value=s.media_retry_initial_seconds/60;$('media-retry-max').value=s.media_retry_max_seconds/3600;
 });
 hydrateSettingsForm('chrome-runtime-form',()=>{
  $('scroll-delay').value=s.scroll_delay_seconds;$('scroll-jitter').value=s.scroll_jitter_seconds;$('timeline-idle-seconds').value=s.timeline_idle_seconds;$('known-boundary-posts').value=s.known_boundary_posts;
  $('browser-max-age').value=s.browser_max_age_seconds/3600;$('browser-max-tasks').value=s.browser_max_tasks;
 });updateScrollSpacingHelp();updateCollectionSummaries();
}
function updateScrollSpacingHelp(){
  const interval=Number($('scroll-delay').value),jitter=Number($('scroll-jitter').value),help=$('scroll-spacing-help');
  $('scroll-jitter').max=Math.max(0,interval-1);
  if(!Number.isFinite(interval)||!Number.isFinite(jitter)){help.textContent='请输入整数秒数；实际等待不能低于 1 秒。';return;}
  help.textContent=jitter===0?`上一轮页面请求完成后，固定等待 ${interval} 秒再滚动。`:`上一轮页面请求完成后，随机等待 ${interval-jitter}～${interval+jitter} 秒再滚动。`;
}
$('scroll-delay').addEventListener('input',updateScrollSpacingHelp);$('scroll-jitter').addEventListener('input',updateScrollSpacingHelp);
function updateMonitorIntervalField(){
 const custom=$('monitor-interval-mode').value==='custom';
 $('monitor-interval-field').hidden=!custom;$('monitor-interval').disabled=!custom;$('monitor-interval').required=custom;
 $('monitor-interval-help').textContent=custom?'可设置 1～10080 分钟（7 天）；实际执行仍受队列等待、全局暂停和限流冷却影响。':`使用「设置 → 爬虫」中的默认周期，当前为 ${number(state.settings.default_interval_seconds/60)} 分钟。`;
}
$('monitor-interval-mode').addEventListener('change',updateMonitorIntervalField);
async function openMonitor(m=null) {
  state.settings=await api('/settings');state.readding=m?.username||null;state.editingMonitor=m?.monitored?m.username:null;
  $('monitor-dialog-title').textContent=state.editingMonitor?'编辑账号配置':m?'重新添加监控':'添加账号';$('monitor-username').value=m?handle(m):'';$('monitor-username').disabled=!!m;
  $('monitor-interval-mode').value=m?.interval_override_seconds?'custom':'global';$('monitor-interval').value=m?.interval_override_seconds?m.interval_override_seconds/60:15;updateMonitorIntervalField();
  $('monitor-replies').checked=m?!!m.replies:true;$('monitor-dialog').showModal();
}
document.querySelectorAll('[data-action="add"]').forEach(b=>b.addEventListener('click',()=>action(b,()=>openMonitor())));
document.querySelectorAll('[data-close]').forEach(b=>b.addEventListener('click',()=>$(b.dataset.close).close()));
$('post-delete-confirm').addEventListener('click',()=>void deletePost());
let monitorSaving=false;
$('monitor-form').addEventListener('submit',async event=>{
  event.preventDefault();if(monitorSaving)return;
  const enable=event.submitter?.value==='enable';
  const payload={username:state.readding||$('monitor-username').value.trim(),replies:$('monitor-replies').checked,interval_override_seconds:$('monitor-interval-mode').value==='custom'?Math.round(Number($('monitor-interval').value)*60):0};
  if(!state.editingMonitor)payload.enabled=enable;
  monitorSaving=true;
  const buttons=[...document.querySelectorAll('#monitor-form button[type="submit"]')];buttons.forEach(b=>b.disabled=true);
  try{
    await api(state.editingMonitor?'/monitors/'+encodeURIComponent(state.editingMonitor):'/monitors',state.editingMonitor?'PUT':'POST',payload);
    $('monitor-dialog').close();toast(enable?(state.overview?.paused?'账号已保存并启用采集；全局自动采集仍暂停，恢复后执行':'账号已保存并启用自动采集'):'账号已保存');
    await refreshOverview();if(state.view==='archive')await refreshAccountsAfterChange();else{userDirectoryCache=null;location.hash='accounts';}
  }catch(err){toast(err.message,true);}
  finally{monitorSaving=false;buttons.forEach(b=>b.disabled=false);}
});
$('user-list').addEventListener('click',event=>handleAccountAction(event));
let globalCollectionPending=false;
function renderGlobalCollection(paused){
 if(globalCollectionPending)return;
 const button=$('global-auto-collection');button.disabled=false;
 button.setAttribute('aria-checked',String(!paused));
 $('global-collection-state').textContent=paused?'已关闭':'已开启';
}
$('global-auto-collection').addEventListener('click',()=>action($('global-auto-collection'),async()=>{
 const paused=$('global-auto-collection').getAttribute('aria-checked')==='true';
 globalCollectionPending=true;
 try{
  await api('/settings','PUT',{polling_paused:paused});
  if(state.settings)state.settings.polling_paused=paused;
  if(state.overview)state.overview.paused=paused;
  toast(paused?'已暂停自动采集，当前任务继续执行':'已恢复自动采集');
  await refreshOverview();await refreshMonitors();
 }finally{globalCollectionPending=false;renderGlobalCollection(state.overview?.paused??state.settings?.polling_paused??!paused);}
}));

let chromeModePending=false,chromeDiagnosticPending=false,chromeDiagnosticController=null;
function renderChromeMode(){
 const button=$('chrome-mode'),remote=$('browser-mode').value==='cdp';
 button.disabled=!state.settings||chromeModePending||chromeDiagnosticPending||remote;
 button.setAttribute('aria-checked',String(state.settings?.chrome_headless!==false));
 $('chrome-mode-state').textContent=remote?'远端管理':chromeModePending?'保存中…':state.settings?.chrome_headless===false?'有界面':'Headless';
 $('test-chrome').disabled=chromeModePending||chromeDiagnosticPending;
 $('test-browser-connection').disabled=chromeModePending||chromeDiagnosticPending;
 $('chrome-mode-help').hidden=remote;
}
$('chrome-mode').addEventListener('click',()=>action($('chrome-mode'),async()=>{
 const headless=state.settings?.chrome_headless===false;
 chromeModePending=true;renderChromeMode();
 try{
  await api('/settings','PUT',{chrome_headless:headless});
  if(state.settings)state.settings.chrome_headless=headless;
  $('chrome-result').textContent='';
  toast(headless?'已开启 Headless，下次诊断和采集生效':'已切换为有界面模式，下次诊断和采集将显示 Chrome 窗口');
 }finally{chromeModePending=false;renderChromeMode();}
}));

function syncBrowserFields(){
 const remote=$('browser-mode').value==='cdp';$('cdp-fields').hidden=!remote;$('browser-local-help').hidden=remote;
 $('cdp-host').disabled=!remote;syncCDPPort();renderChromeMode();
}
function cdpHostURL(){
 const v=$('cdp-host').value.trim();if(!v.includes('://'))return null;
 try{const u=new URL(v);return u.protocol==='http:'||u.protocol==='https:'?u:null}catch{return null}
}
function syncCDPPort(){
 const remote=$('browser-mode').value==='cdp',u=remote&&cdpHostURL();
 $('cdp-port').disabled=!remote||!!u;$('cdp-port-note').hidden=!u;
 if(u)$('cdp-port').value=u.port||(u.protocol==='https:'?443:80);
}
function populateBrowserSettings(s){
 hydrateSettingsForm('browser-settings-form',()=>{$('browser-mode').value=s.browser_mode||'local';$('cdp-host').value=s.cdp_host||'127.0.0.1';$('cdp-port').value=s.cdp_port||9222;});syncBrowserFields();
}
$('browser-mode').addEventListener('change',syncBrowserFields);
$('cdp-host').addEventListener('input',syncCDPPort);
for(const event of ['input','change'])$('browser-settings-form').addEventListener(event,()=>{
 cancelBrowserDiagnostic();
 $('browser-connection-result').textContent='';$('chrome-result').textContent='';
});
function browserSettingsDraft(){
 const input={browser_mode:$('browser-mode').value};
 if(input.browser_mode==='cdp'){input.cdp_host=$('cdp-host').value.trim();if(!input.cdp_host.includes('://'))input.cdp_port=Number($('cdp-port').value);}
 return input;
}
$('browser-settings-form').addEventListener('submit',event=>{event.preventDefault();action(event.submitter,async()=>{
 const submitted=settingsSnapshot('browser-settings-form');
 const input=browserSettingsDraft();
 await api('/settings','PUT',input);state.settings=await api('/settings');
 acceptSettingsForm('browser-settings-form',submitted);populateBrowserSettings(state.settings);renderChromeMode();
 $('chrome-result').textContent='';$('browser-settings-result').textContent='已保存，下次诊断和采集生效；当前任务继续使用原连接。';toast('浏览器连接设置已保存');
});});

function selectSettingsTab(name,focus=false){
 if(name==='storage'||name==='migration')name='data';
 if(!document.querySelector(`[data-settings-tab="${name}"]`))name='account';
 for(const button of document.querySelectorAll('[data-settings-tab]')){
  const selected=button.dataset.settingsTab===name;
  button.setAttribute('aria-selected',String(selected));button.tabIndex=selected?0:-1;
  $('settings-'+button.dataset.settingsTab).hidden=!selected;
  if(selected&&focus)button.focus();
 }
 if(name==='update'&&typeof refreshUpdate==='function')refreshUpdate();
}
for(const button of document.querySelectorAll('[data-settings-tab]')){
 button.addEventListener('click',()=>selectSettingsTab(button.dataset.settingsTab));
 button.addEventListener('keydown',e=>{const names=[...document.querySelectorAll('[data-settings-tab]')].map(b=>b.dataset.settingsTab);let i=names.indexOf(button.dataset.settingsTab);if(e.key==='ArrowRight')i=(i+1)%names.length;else if(e.key==='ArrowLeft')i=(i+names.length-1)%names.length;else if(e.key==='Home')i=0;else if(e.key==='End')i=names.length-1;else return;e.preventDefault();selectSettingsTab(names[i],true);});
}
async function refreshSettings() {
  const s=await api('/settings');state.settings=s;populateArchiveDisplaySettings(s);
  populateSessionSettings(s);populateSQLiteSettings(s);populateBrowserSettings(s);
  $('database-help').textContent='保存正文、引用关系、媒体索引、监控计划与通知队列。';
  $('database-label').textContent=s.database_driver==='sqlite'?'SQLite · 本地数据库':(s.database_driver==='mariadb'?'MariaDB':'MySQL')+' · '+s.database_name;
  $('cookie-badge').textContent=s.cookie_blocked?'需更新':s.cookie_ready?'已保存':'未导入';$('cookie-badge').className='badge '+(s.cookie_blocked?'error':s.cookie_ready?'':'neutral');
  $('cookie-status').textContent=s.cookie_blocked|| (s.cookie_ready?`${s.cookie_imported?'上次更新 '+date(s.cookie_imported)+'。':'Cookie 已保存。'}有效性以采集结果为准。`:'尚未配置登录凭据，选择下方任一种方式开始。');
  if(!$('cookie-manual-method').dataset.initialized){$('cookie-manual-method').open=!s.cookie_ready;$('cookie-manual-method').dataset.initialized='true';}
  hydrateSettingsForm('settings-form',()=>{$('proxy-mode').value=s.proxy_configured?'proxy':'direct';$('proxy-url').value='';$('proxy-label').textContent='当前：'+s.proxy_label;$('proxy-fields').hidden=!s.proxy_configured;});renderChromeMode();populateCollectionSettings(s);
  if(!settingsBaselines.has('cookie-form'))acceptSettingsForm('cookie-form');
  await refreshCookieSource();
  await refreshStorage();
  if(typeof refreshMigrations==='function')await refreshMigrations();
  if(typeof refreshAPICredentials==='function')await refreshAPICredentials();
}
async function refreshCookieSource() {
  const c=await api('/cookies/source');
  hydrateSettingsForm('cookie-api-form',()=>{$('cookie-api-url').value=c.url||'';$('cookie-api-token').value='';$('cookie-api-clear-token').checked=false;
  $('cookie-api-auto').checked=c.url?c.auto_refresh:true;$('cookie-api-proxy').checked=!!c.use_proxy;});
  $('cookie-api-fetch-saved').hidden=!c.url;
  $('cookie-api-summary').textContent=c.url?'已配置 · '+(c.auto_refresh?'自动恢复已开启':'自动恢复未开启'):'尚未配置 · 可在登录失效时自动更新';
  $('cookie-api-url-help').textContent=c.token_configured?'已保存接口认证；修改地址后，请在“访问认证与代理”中重新填写 Token。':'填写可返回 Cookie 的接口地址。';
  $('cookie-api-token-help').textContent=(c.token_configured?'Token 已保存，留空保留。':'无需认证时可留空。')+'修改接口地址后需重新填写 Token。';
  $('cookie-api-result').classList.toggle('form-error',!!c.last_error);
  $('cookie-api-result').textContent=c.last_error?'最近获取失败：'+c.last_error:c.last_fetched?'最近成功获取：'+date(c.last_fetched):'';
}
$('cookie-api-form').addEventListener('submit',event=>{
  event.preventDefault();const fetchNow=event.submitter?.value==='fetch',fields=$('cookie-api-fields');
  if(fields.disabled)return;
  const input={url:$('cookie-api-url').value.trim(),token:$('cookie-api-token').value.trim(),clear_token:$('cookie-api-clear-token').checked,auto_refresh:$('cookie-api-auto').checked,use_proxy:$('cookie-api-proxy').checked};
  action(null,async()=>{
    fields.disabled=true;$('cookie-api-fetch-saved').disabled=true;$('cookie-api-result').classList.remove('form-error');$('cookie-api-result').textContent=fetchNow?'正在保存配置并获取 Cookie…':'正在保存配置…';
    try {
      await api('/cookies/source','PUT',input);$('cookie-api-token').value='';acceptSettingsForm('cookie-api-form');
      const r=fetchNow?await api('/cookies/fetch','POST'): {message:'Cookie API 配置已保存到数据库'};
      await refreshSettings();await refreshOverview();$('cookie-api-result').classList.remove('form-error');$('cookie-api-result').textContent=r.message;toast(r.message);
    } catch(err) { $('cookie-api-result').classList.add('form-error');$('cookie-api-result').textContent=err.message;throw err; }
    finally { fields.disabled=false;$('cookie-api-fetch-saved').disabled=false; }
  });
});
$('cookie-api-fetch-saved').addEventListener('click',()=>{
  if($('cookie-api-fields').disabled)return;
  if(settingsFormDirty('cookie-api-form')){$('cookie-api-method').open=true;$('cookie-api-url').focus();toast('接口配置尚未保存，请在下方选择“保存并获取”',true);return;}
  action($('cookie-api-fetch-saved'),async()=>{
    $('cookie-api-fields').disabled=true;$('cookie-api-result').classList.remove('form-error');$('cookie-api-result').textContent='正在从已保存的接口获取 Cookie…';
    try{const r=await api('/cookies/fetch','POST');await refreshSettings();await refreshOverview();$('cookie-api-result').classList.remove('form-error');$('cookie-api-result').textContent=r.message;toast(r.message);}
    catch(err){$('cookie-api-result').classList.add('form-error');$('cookie-api-result').textContent=err.message;throw err;}
    finally{$('cookie-api-fields').disabled=false;}
  });
});
$('cookie-file-select').addEventListener('click',()=>$('cookie-file').click());
$('proxy-mode').addEventListener('change',()=>$('proxy-fields').hidden=$('proxy-mode').value==='direct');
$('reset-media-retry').addEventListener('click',()=>action($('reset-media-retry'),async()=>{
  $('media-retry-reset-result').textContent='正在清除媒体重试等待…';
  try {
    const r=await api('/media/retry/reset','POST');
    $('media-retry-reset-result').textContent=r.message;toast(r.message);
  } catch(err) { $('media-retry-reset-result').textContent=err.message;throw err; }
}));
async function refreshMediaStaging(){
 const data=await api('/media/staging');
 const u=data.usage;
 $('media-staging-usage').textContent=`暂存占用 ${bytes(u.bytes)} / ${bytes(data.limit_bytes)} · 可清理断点 ${bytes(u.partial_bytes)} · 完整待处理文件 ${bytes(u.complete_bytes)}`;
}
$('media-staging-refresh').addEventListener('click',()=>action($('media-staging-refresh'),refreshMediaStaging));
function showMediaDeletions(r){$('media-deletions-status').textContent=r.pending?`还有 ${r.pending} 个已删除推文的媒体文件未能删除，每 10 分钟自动重试。`:'已删除推文的媒体文件都已清理完毕。';}
$('media-deletions-refresh').addEventListener('click',()=>action($('media-deletions-refresh'),async()=>showMediaDeletions(await api('/media/deletions'))));
$('media-deletions-retry').addEventListener('click',()=>action($('media-deletions-retry'),async()=>{const r=await api('/media/deletions/retry','POST');showMediaDeletions(r);toast(r.pending?`仍有 ${r.pending} 个文件未能删除`:'媒体文件已清理完毕',r.pending>0);}));
$('media-staging-clear').addEventListener('click',()=>$('media-staging-dialog').showModal());
$('media-staging-confirm').addEventListener('click',()=>{
 action($('media-staging-confirm'),async()=>{
  try{
   const r=await api('/media/staging/cleanup','POST',{confirm:true});
   $('media-staging-dialog').close();
   $('media-staging-result').textContent=`${r.message} 已释放 ${bytes(r.removed_bytes)}。`;
   await refreshMediaStaging();
  }catch(err){$('media-staging-result').textContent=err.message;throw err;}
 });
});
$('reset-rate-limit').addEventListener('click',()=>action($('reset-rate-limit'),async()=>{
  $('rate-limit-reset-result').textContent='正在清除 XM 采集冷却…';
  try {
    const r=await api('/rate-limit/reset','POST');
    $('rate-limit-reset-result').textContent=r.message;toast(r.message);
    await refreshOverview();
  } catch(err) { $('rate-limit-reset-result').textContent=err.message;throw err; }
}));
$('cookie-file').addEventListener('change',async()=>{const file=$('cookie-file').files[0];if(!file)return;if(file.size>1024*1024){toast('Cookie 文件不能超过 1 MiB',true);$('cookie-file').value='';return;}try{$('cookie-content').value=await file.text();updateSettingsDraftNotice();$('cookie-file-name').textContent=file.name;}catch{toast('无法读取文件',true);}});
$('cookie-form').addEventListener('submit',event=>{event.preventDefault();action(event.submitter,async()=>{const content=$('cookie-content').value.trim();if(!content)throw new Error('请粘贴 Cookie 或选择文件');const r=await api('/cookies','POST',{content});$('cookie-content').value='';$('cookie-file').value='';$('cookie-file-name').textContent='支持 .json、.txt';acceptSettingsForm('cookie-form');toast(r.message);await refreshSettings();await refreshOverview();});});
function proxyChange() { if($('proxy-mode').value==='direct')return {proxy:''};const p=$('proxy-url').value.trim();if(p)return {proxy:p};if(!state.settings?.proxy_configured)throw new Error('请输入代理地址');return {}; }
$('settings-form').addEventListener('submit',event=>{event.preventDefault();action(event.submitter,async()=>{const submitted=settingsSnapshot('settings-form');await api('/settings','PUT',proxyChange());acceptSettingsForm('settings-form',submitted);toast('代理设置已保存，下一个采集任务生效');await refreshSettings();});});
$('test-proxy').addEventListener('click',()=>action($('test-proxy'),async()=>{$('proxy-result').textContent='正在连接 X…';try{const r=await api('/proxy-test','POST',proxyChange());$('proxy-result').textContent=`收到 HTTP ${r.status} · ${r.latency_ms} ms。${r.message}`;}catch(err){$('proxy-result').textContent=err.message;throw err;}}));
function cancelBrowserDiagnostic(){
 if(!chromeDiagnosticController)return;
 chromeDiagnosticController.abort();chromeDiagnosticController=null;chromeDiagnosticPending=false;
 for(const id of ['browser-connection-result','chrome-result'])$(id).textContent='';
 renderChromeMode();
}
async function testBrowserEnvironment(connectionOnly){
 if(chromeDiagnosticPending||chromeModePending||!$('browser-settings-form').reportValidity())return;
 const input={...browserSettingsDraft(),connection_only:connectionOnly};
 const label=input.browser_mode==='cdp'?(input.cdp_host.includes('://')?`CDP ${input.cdp_host}`:`CDP ${input.cdp_host.includes(':')?'['+input.cdp_host+']':input.cdp_host}:${input.cdp_port}`):'本地 Chrome';
 const result=$(connectionOnly?'browser-connection-result':'chrome-result');
 const controller=new AbortController();chromeDiagnosticController=controller;
 chromeDiagnosticPending=true;renderChromeMode();result.classList.remove('error');
 result.textContent=`测试配置：${label}\n`+(connectionOnly?'正在测试浏览器连接…':'正在检查 Chrome、Cookie、X 网络和登录状态…');
 try{
  const r=await api('/chrome-test','POST',input,{timeoutMS:50000,signal:controller.signal});
  if(chromeDiagnosticController!==controller)return;
  const mark={passed:'✓',failed:'✕',skipped:'○'};
  result.textContent=`测试配置：${label}\n`+r.steps.map(s=>`${mark[s.status]||'·'} ${s.name}：${s.message}`).join('\n')+`\n耗时：${r.latency_ms} ms`;
  result.classList.toggle('error',!r.ok);
 }catch(err){
  if(chromeDiagnosticController!==controller||isRequestAbort(err))return;
  result.textContent=`测试配置：${label}\n${err.message}`;result.classList.add('error');toast(err.message,true);
 }finally{
  if(chromeDiagnosticController===controller){chromeDiagnosticController=null;chromeDiagnosticPending=false;renderChromeMode();}
 }
}
$('test-browser-connection').addEventListener('click',()=>testBrowserEnvironment(true));
$('test-chrome').addEventListener('click',()=>testBrowserEnvironment(false));
const runLabels={running:['采集中','running'],bounded_complete:['已完成',''],incomplete:['本轮未完成','warn'],budget_wait:['历史等待','neutral'],failed:['采集失败','error'],media_failed:['媒体未完成','warn'],cancelled:['已停止','neutral'],interrupted:['已中断','warn']};
const stopLabels={limit_reached:'已达到系统安全上限，可能尚未追赶完成',known_boundary_reached:'已到达上次归档边界',max_scrolls_reached:'已达到本轮滚动上限',no_new_posts_observed:'本轮未再发现新内容'};
const jobLabels={queued:['等待执行','warn'],running:['正在采集','running'],waiting_budget:['等待执行','warn'],waiting_rate:['限流冷却','warn'],waiting_auth:['等待登录恢复','warn'],retrying:['等待重试','warn']};
const sourceLabels={api:'外部 API',manual:'手动',automatic:'自动批次',retry:'自动重试',legacy:'历史任务'};
const modeLabels={incremental:'动态更新',backfill:'历史补采',rescan:'重新扫描'};
const phaseLabels={preparing:'准备任务',identity:'核对账号是否改名',timeline:'读取推文 · 后台归档媒体',avatar:'保存头像 · 后台归档媒体',media:'处理剩余媒体',finishing:'保存执行结果'};
function durationLabel(seconds){const n=Math.max(0,Math.floor(Number(seconds)||0));return n>=3600?`${Math.floor(n/3600)} 小时 ${Math.floor(n%3600/60)} 分钟`:n>=60?`${Math.floor(n/60)} 分 ${n%60} 秒`:`${n} 秒`;}
function taskProfileHTML(task){
 const username=task.current_username||task.target;
 return `<div class="task-identity"><strong><a class="task-archive-link" href="#user/${encodeURIComponent(task.target)}" title="查看 ${escape(task.name||username)} 的归档">${escape(task.name||username)}</a></strong><a class="task-profile-link" href="https://x.com/${encodeURIComponent(username)}" target="_blank" rel="noopener noreferrer" title="在 X 查看 @${escape(username)}">@${escape(username)}</a></div>`;
}
function jobHTML(job,current=false){
 const [label,cls]=jobLabels[job.status]||[job.status,'neutral'];
 const mode=modeLabels[job.mode]||job.mode||'动态更新';
 const detail=current?`${mode} · 已读取 ${number(job.posts_read)} 条 · 新增 ${number(job.new_posts)} 条 · 第 ${number(job.attempts)} 次执行`:`${mode} · ${sourceLabels[job.source]||job.source} · ${job.message||'等待前序任务完成'}`;
 const progress=current?`<p class="job-phase">${escape(phaseLabels[job.phase]||'等待进度更新')}${job.remaining_seconds!=null?' · 已运行 '+escape(durationLabel(job.elapsed_seconds))+' · '+(job.remaining_seconds>0?'时限剩余 '+escape(durationLabel(job.remaining_seconds)):'时限已到，正在收尾'):''}</p>${job.media_total!=null?`<p>此账号媒体已归档 ${number(job.media_done)} / ${number(job.media_total)} 个（含引用媒体）</p>`:''}`:'';
 const controls=current?`<button class="text-button delete" type="button" data-stop-target="${escape(job.target)}">停止并暂停监控</button>`:`<button class="text-button delete" type="button" data-cancel-job="${Number(job.id)}">取消本次排队</button>`;
 return `<article class="job-row ${current?'current':''}"><div class="job-position">${current?icon('clock'):number(job.position)}</div><div class="run-main">${taskProfileHTML(job)}<p>${escape(detail)}</p>${progress}<div class="run-time">${current?'开始于 '+escape(date(job.started_at,true)):'入队于 '+escape(date(job.queued_at,true))}${!current&&job.retry_at?' · 最早 '+escape(date(job.retry_at,true))+' 重试':''}</div></div><div class="job-actions"><span class="badge ${cls}">${escape(label)}</span>${controls}</div></article>`;
}
function runHistoryHTML(r){
 const [label,cls]=runLabels[r.status]||[r.status,'neutral'];
 const source=r.source&&r.source!=='legacy'?` · ${sourceLabels[r.source]||r.source}`:'';
 const mode=` · ${modeLabels[r.mode]||r.mode||'动态更新'}`;
 const problem=['incomplete','media_failed','failed','interrupted'].includes(r.status);
 const ignored=String(r.message||'').includes('手动忽略');
 const summary=problem?({media_failed:'有媒体尚未归档，请查看错误详情',failed:'采集遇到错误，请查看错误详情',interrupted:'任务已中断，请查看错误详情',incomplete:'本轮尚未完成，请查看详情'}[r.status]):(stopLabels[r.message]||r.message||'本轮采集完成');
 const details=problem||ignored?`<div class="run-detail-actions"><button type="button" class="button secondary" data-run-errors="${Number(r.id)||0}">${problem?'错误详情':'媒体详情'}</button>${problem?'<a href="#accounts">查看计划或继续采集 →</a>':''}</div>`:'';
 return `<article class="run-row"><div class="run-main">${taskProfileHTML(r)}<p>本轮读取 ${escape(String(r.posts??0))} 条 · ${r.new_posts==null?'新增未记录':`新增 ${escape(String(r.new_posts))} 条`} · ${escape(summary)}</p><div class="run-time">${escape(date(r.started_at))}${r.finished_at?' → '+escape(date(r.finished_at,true)):''}${escape(mode+source)}</div>${details}</div><span class="badge ${cls}">${escape(label)}</span></article>`;
}
async function refreshRuns() {
  const payload=await api('/activity'),legacy=Array.isArray(payload),runs=legacy?payload:payload.runs;
  if(!legacy){const current=payload.current,queue=payload.queue||[];$('current-job-count').textContent=current?'1':'0';$('queue-count').textContent=number(queue.length);$('current-job').innerHTML=current?jobHTML(current,true):'<div class="activity-empty">当前没有正在执行的任务</div>';$('job-queue').innerHTML=queue.length?queue.map(j=>jobHTML(j)).join(''):'<div class="activity-empty">等待队列为空</div>';const wait=$('queue-wait');wait.hidden=!payload.wait_reason;wait.textContent=payload.wait_reason+(payload.wait_until?' · 预计 '+date(payload.wait_until,true)+' 后继续':'');}
  $('runs').innerHTML=runs.length?runs.map(runHistoryHTML).join(''):'<div class="empty-state"><h3>还没有已结束的执行</h3><p>当前任务结束后，执行结果会显示在这里。</p></div>';
}
$('refresh-runs').addEventListener('click',()=>action($('refresh-runs'),refreshRuns));
$('current-job').addEventListener('click',event=>{const button=event.target.closest('[data-stop-target]');if(!button)return;action(button,async()=>{await api('/monitors/'+encodeURIComponent(button.dataset.stopTarget)+'/stop','POST');toast('已请求停止并暂停此账号；已保存内容保留');await refreshRuns();await refreshOverview();});});
$('job-queue').addEventListener('click',event=>{const button=event.target.closest('[data-cancel-job]');if(!button)return;action(button,async()=>{const result=await api('/activity/jobs/'+button.dataset.cancelJob,'DELETE');toast(result.message);await refreshRuns();if(state.view==='archive')await refreshMonitors();});});
let refreshing=false;
setInterval(async()=>{if(!state.authenticated||document.hidden||refreshing)return;refreshing=true;try{await refreshOverview();if(state.view==='archive')await refreshMonitors();if(state.view==='activity')await refreshRuns();if(state.view==='notifications')await refreshNotifications(false);if(['archive','user'].includes(state.view)&&Date.now()-lastUserStatsRefresh>=30000){if(state.view==='archive'){if(!userStatsInFlight.size)await refreshUsers();}else await refreshUserStats(state.target);}}catch(err){$('service-state').textContent='连接暂时中断';}finally{refreshing=false;}},6000);
document.addEventListener('DOMContentLoaded',async()=>{try{const r=await api('/session');state.csrf=r.csrf;await enter();}catch{showLogin();}});
