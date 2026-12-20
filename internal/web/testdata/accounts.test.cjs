const {test}=require('node:test');
const assert=require('node:assert/strict');
const fs=require('node:fs');
const vm=require('node:vm');
const path=require('node:path');
const source=fs.readFileSync(path.join(__dirname,'../static/accounts.js'),'utf8');
function fixture(ready=true){
 const controls={'archive-overview':{addEventListener(){}},'archive-overview-toggle':{},'user-search':{value:''},'monitor-filter':{value:'all'},'account-state-filter':{value:'all'},'timeline-filter':{value:'all'},'monitor-sort':{value:'username'}};
 const state={users:[
  {username:'alice',current_username:'alice_new',name:'Alice Name',monitored:true,posts:12,media:4,stats_pending:false},
  {username:'bob',name:'Bob',monitored:false,show_in_timeline:false,posts:5,media:2,stats_pending:false}
 ],monitors:[
  {username:'alice',current_username:'alice_new',enabled:true,show_in_timeline:true,interval_seconds:3600,interval_override_seconds:0,posts:-1,last_finished:100},
  {username:'newbie',enabled:false,interval_seconds:300,interval_override_seconds:300,posts:-1,last_error:'failed',last_finished:200}
 ]};
 const escape=s=>String(s??'').replace(/[&<>"']/g,c=>({'&':'&amp;','<':'&lt;','>':'&gt;','"':'&quot;',"'":'&#39;'}[c]));
 const ctx=vm.createContext({state,monitorListReady:ready,document:{addEventListener(){}},window:{addEventListener(){}},$:id=>controls[id],handle:u=>u.current_username||u.username,visibleInTimeline:u=>u.show_in_timeline!==false,escape,number:String,date:String,avatar:()=>'',icon:()=>'',userURL:name=>'#user/'+name,userStat:(u,k)=>u[k]||0,monitorStatus:()=>['已暂停','neutral'],baselineHTML:()=>'<p>历史基线</p>',checkpointHTML:()=>'<p>断点</p>',monitorNextStep:()=>'',collectionActions:()=>'<button data-op="run">动态更新</button>'});
 vm.runInContext(source.slice(0,source.indexOf('function accountCard(')),ctx);
 vm.runInContext(source.slice(source.indexOf('function accountCard('),source.indexOf('function renderAccounts(')),ctx);
 return {ctx,state,controls,rows:()=>ctx.accountRows(),names:()=>Array.from(ctx.filteredAccounts(ctx.accountRows()),u=>u.username)};
}
test('one row per archive key includes unmonitored archives and new empty monitors',()=>{
 const f=fixture(),rows=f.rows();
 assert.equal(rows.length,3);
 assert.equal(rows[0].posts,12);assert.equal(rows[0].media,4);assert.equal(rows[0].stats_pending,false);
 assert.equal(rows[1].monitored,false);assert.equal(rows[1].show_in_timeline,false);
 assert.equal(rows[2].monitored,true);assert.equal(rows[2].stats_pending,true);
});
test('directory remains useful before runtime loads, without pretending collection is healthy',()=>{
 const f=fixture(false),rows=f.rows();
 assert.equal(rows.length,2);assert.equal(rows[0].runtime_pending,true);
 assert.equal(rows[0].posts,12);assert.equal(rows[1].runtime_pending,false);
});
test('filters distinguish paused monitors from archive-only accounts and allow old/new/name search',()=>{
 const f=fixture();
 for(const [control,filter,want] of [['monitor-filter','enabled',['alice']],['monitor-filter','paused',['newbie']],['monitor-filter','archived',['bob']],['account-state-filter','attention',['newbie']],['timeline-filter','hidden',['bob']]]){
  f.controls[control].value=filter;assert.deepEqual(f.names(),want);f.controls[control].value='all';
 }
 f.controls['monitor-filter'].value='paused';f.controls['timeline-filter'].value='hidden';assert.deepEqual(f.names(),[]);
 f.controls['timeline-filter'].value='all';
 f.controls['monitor-filter'].value='all';
 for(const q of ['alice','alice_new','Alice Name']){
  f.controls['user-search'].value=q;assert.deepEqual(f.names(),['alice']);
 }
});
test('pending statistics sort last in either direction, not as zero',()=>{
 const f=fixture();
 f.controls['monitor-sort'].value='posts-desc';assert.deepEqual(f.names(),['alice','bob','newbie']);
 f.controls['monitor-sort'].value='posts-asc';assert.deepEqual(f.names(),['bob','alice','newbie']);
 f.controls['monitor-sort'].value='recent';assert.deepEqual(f.names(),['newbie','alice','bob']);
});
test('cancelled monitors stay as archives; re-added rows retain counts and do not duplicate',()=>{
 const f=fixture();
 f.state.monitors=[];assert.equal(f.rows().length,2);assert.equal(f.rows()[0].monitored,false);
 f.state.monitors=[{username:'alice',enabled:true,posts:-1}];
 assert.equal(f.rows().length,2);assert.equal(f.rows()[0].monitored,true);assert.equal(f.rows()[0].posts,12);
});
test('cards expose independent switches, truncate names and move diagnostics into management',()=>{
 const f=fixture(),u={...f.rows()[0],last_error:'error <img>',name:'Very long "name"',enabled:false};
 const card=f.ctx.accountCard(u);
 assert.equal((card.match(/role="switch"/g)||[]).length,2);
 assert.match(card,/aria-checked="true"[^>]*data-op="timeline"/);
 assert.match(card,/aria-checked="false"[^>]*data-op="toggle"/);
 assert.ok(card.indexOf('data-op="timeline"')<card.indexOf('data-op="toggle"'));
 assert.match(card,/title="Very long &quot;name&quot;"/);
 assert.match(card,/需关注/);
 assert.doesNotMatch(card,/account-menu-trigger|>管理</);
 assert.doesNotMatch(card,/<details|data-op="edit"|error &lt;img&gt;/);
 vm.runInContext("accountExpanded.add('alice:status')",f.ctx);
 const menu=f.ctx.accountManagementHTML(u);
 assert.match(menu,/<details[^>]* open>/);
 assert.match(menu,/采集详情/);
 assert.match(menu,/error &lt;img&gt;/);
 assert.match(menu,/role="switch" aria-checked="false"[^>]*data-op="replies"/);
 assert.match(menu,/id="account-interval-form"/);
 assert.doesNotMatch(menu,/data-op="edit"/);
 assert.match(menu,/>采集设置</);
 assert.match(menu,/>立即采集</);
 assert.match(menu,/>账号管理</);
 assert.match(menu,/data-monitor="alice" data-op="identity">更新账号身份/);
 assert.doesNotMatch(menu,/data-op="toggle"|data-op="delete"|查看归档|NaN/);
});
test('archive-only and unresolved runtime accounts cannot toggle collection',()=>{
 const f=fixture();
 const archived=f.rows()[1];
 assert.match(f.ctx.accountCard(archived),/aria-checked="false"[^>]*data-op="toggle" disabled/);
 assert.match(f.ctx.accountManagementHTML(archived),/data-op="readd"/);
 assert.doesNotMatch(f.ctx.accountManagementHTML(archived),/采集详情|data-op="replies"|data-op="delete"/);
 const pending=fixture(false),u=pending.rows()[0];
 assert.match(pending.ctx.accountCard(u),/data-op="toggle" disabled/);
 assert.doesNotMatch(pending.ctx.accountManagementHTML(u),/data-op="replies"|data-op="run"/);
});
test('global pause remains distinct from an enabled per-account switch',()=>{
 const f=fixture();f.state.overview={paused:true};
 const u=f.rows()[0];
 assert.match(f.ctx.accountCard(u),/aria-checked="true"[^>]*data-op="toggle"/);
 assert.match(f.ctx.accountManagementHTML(u),/全局自动采集已暂停/);
});

test('attention reasons are visible on cards and actionable in the management dialog',()=>{
 const f=fixture(),u={...f.rows()[0],enabled:false,last_finished:100,attention:{code:'suspended',label:'账号已被冻结',suggestion:'待解冻后再开启自动采集。'}};
 assert.match(f.ctx.accountCard(u),/上次采集：账号已被冻结/);
 assert.match(f.ctx.accountManagementHTML(u),/待解冻后再开启自动采集/);
 assert.match(f.ctx.accountManagementHTML(u),/记录于 100/);
 u.attention={code:'username_unavailable',label:'账号未找到，可能已改名',suggestion:'使用“更新账号身份”核对。'};
 assert.match(f.ctx.accountCard(u),/可能已改名/);
 u.attention.label='<img src=x>';u.attention.suggestion='" onclick="alert(1)';
 assert.doesNotMatch(f.ctx.accountCard(u),/<img src=x>| onclick="alert/);
 assert.match(f.ctx.accountManagementHTML(u),/&lt;img src=x&gt;/);
});
test('authoritative null attention excludes intentional stops and cleared diagnostics',()=>{
 const f=fixture();Object.assign(f.state.monitors[1],{last_error:'任务已停止；已入库内容保留',last_status:'cancelled',attention:null});
 f.controls['account-state-filter'].value='attention';assert.deepEqual(f.names(),[]);
 assert.doesNotMatch(f.ctx.accountCard(f.rows()[2]),/需关注|account-attention/);
 const old={monitored:true,last_error:'任务已停止；已入库内容保留',last_status:'cancelled'};
 assert.equal(f.ctx.accountNeedsAttention(old),false);
});

test('account failures have distinct filters and reversible archive management',()=>{
 const f=fixture();
 for(const code of ['suspended','username_unavailable','protected','identity_conflict','identity_unresolved']){
  f.state.monitors[0].attention={code,label:'明确诊断',suggestion:'处理建议'};
  f.controls['account-state-filter'].value=code;assert.deepEqual(f.names(),['alice']);
  const u=f.rows()[0],card=f.ctx.accountCard(u),menu=f.ctx.accountManagementHTML(u);
  assert.match(card,/data-op="manage"/);
  assert.match(menu,/data-op="recheck"/);
  assert.match(menu,/data-op="archive-only"/);
  assert.match(menu,/在 X 核实账号状态|查看当前用户名主页/);
  assert.match(menu,/不开启自动采集/);
  if(code==='identity_conflict'){assert.match(menu,/核对原账号的新用户名/);assert.match(f.ctx.accountManagementHTML({...u,user_id:'42'}),/https:\/\/x.com\/i\/user\/42/);}
  assert.doesNotMatch(f.ctx.accountManagementHTML({...u,running:true}),/data-op="recheck"|data-op="archive-only"/);
  assert.doesNotMatch(f.ctx.accountManagementHTML({...u,queued_job:{id:1}}),/data-op="recheck"/);
 }
});

test('confirmed account states leave the attention list but keep their own filter',()=>{
 const f=fixture();
 for(const code of ['suspended','protected','identity_conflict']){
  f.state.monitors[1].attention={code,label:'明确诊断',suggestion:'处理建议',confirmed:true};
  f.controls['account-state-filter'].value='attention';assert.deepEqual(f.names(),[]);
  f.controls['account-state-filter'].value=code;assert.deepEqual(f.names(),['newbie']);
  const card=f.ctx.accountCard(f.rows()[2]);
  assert.doesNotMatch(card,/需关注/);assert.match(card,/上次采集：明确诊断/);
 }
 for(const code of ['username_unavailable','identity_unresolved','collection_failed']){
  f.state.monitors[1].attention={code,label:'待确认',suggestion:'处理建议'};
  f.controls['account-state-filter'].value='attention';assert.deepEqual(f.names(),['newbie']);
 }
});
