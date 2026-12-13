'use strict';
// Settings → 更新: check GitHub releases, install, and follow the restart.
let updateTimer=null,updateRestarting=null;
const updatePhases={checking:'正在检查最新版本…',downloading:'正在下载并校验新版本…',waiting:'新版本已就绪，等待任务结束后重启…',restarting:'正在安装并重启服务…'};
function updateBusy(s){return ['checking','downloading','waiting','restarting'].includes(s.phase);}
function renderUpdate(s){
 $('update-current').textContent=s.current_version||'源码编译版本';
 $('update-latest').textContent=s.latest_version?(s.latest_version+(s.available?'（可更新）':'（已是最新）')):'尚未检查';
 if(s.release_url)$('update-release-link').href=s.release_url;
 $('update-unsupported').hidden=s.supported;
 $('update-unsupported').textContent=s.supported?'':'无法自动更新：'+s.unsupported_reason;
 let text=s.error?'更新失败：'+s.error:(s.message||updatePhases[s.phase]||'');
 if(!text&&s.previous_version)text=`已从 ${s.previous_version} 更新到 ${s.current_version}。`;
 if(!text&&s.checked_at)text='上次检查：'+date(s.checked_at);
 $('update-status').textContent=text;
 $('update-status').classList.toggle('form-error',Boolean(s.error));
 const waiting=s.phase==='waiting'&&s.waiting_for?.length;
 $('update-waiting').hidden=!waiting;
 $('update-waiting').innerHTML=waiting?s.waiting_for.map(item=>`<li>正在等待：${escape(item)}</li>`).join(''):'';
 const busy=updateBusy(s);
 $('update-check').disabled=busy;
 $('update-install').hidden=!s.supported||!s.available||busy;
 $('update-install').textContent=s.latest_version?`更新到 ${s.latest_version}`:'立即更新';
 $('update-cancel').hidden=!(s.phase==='checking'||s.phase==='downloading'||s.phase==='waiting');
 $('update-auto').checked=s.auto_update;
 $('update-auto').disabled=!s.supported||(!s.auto_allowed&&!s.auto_update);
 if(!s.auto_allowed)$('update-auto-result').textContent='源码编译的版本没有版本号，不支持自动更新；可手动更新为 GitHub 发布版本。';
 $('update-notes-box').hidden=!s.release_notes;
 $('update-notes').textContent=s.release_notes||'';
 clearTimeout(updateTimer);
 if(busy)updateTimer=setTimeout(refreshUpdate,s.phase==='restarting'?1500:3000);
}
async function refreshUpdate(){
 if(state.view!=='settings'&&!updateRestarting)return;
 try{
  const s=await api('/update');
  if(updateRestarting&&(s.current_version||'dev')!==updateRestarting){updateRestarting=null;toast('服务已更新到 '+s.current_version+'，请刷新页面载入新版本');}
  renderUpdate(s);
 }catch(err){
  if(updateRestarting){$('update-status').textContent='服务正在重启，稍候自动重新连接…';clearTimeout(updateTimer);updateTimer=setTimeout(refreshUpdate,2000);return;}
  if(!isRequestAbort(err))$('update-status').textContent=err.message;
 }
}
$('update-check').addEventListener('click',()=>action($('update-check'),async()=>{
 $('update-status').textContent='正在检查最新版本…';
 const s=await api('/update/check','POST',{},{timeoutMS:60000});renderUpdate(s);
 toast(s.available?'发现新版本 '+s.latest_version:'已是最新版本');
}));
$('update-install').addEventListener('click',()=>action($('update-install'),async()=>{
 const s=await api('/update/install','POST');updateRestarting=s.current_version||'dev';renderUpdate(s);
 toast('开始更新，正在运行的任务结束后会自动重启');
}));
$('update-cancel').addEventListener('click',()=>action($('update-cancel'),async()=>{
 const s=await api('/update/cancel','POST');updateRestarting=null;renderUpdate(s);toast('已取消更新');
}));
$('update-auto').addEventListener('change',()=>{const input=$('update-auto');const value=input.checked;action(input,async()=>{
 try{const s=await api('/update','PUT',{auto_update:value});renderUpdate(s);$('update-auto-result').textContent=value?'已开启自动更新，稍后会检查新版本。':'已关闭自动更新。';}
 catch(err){input.checked=!value;throw err;}
});});
