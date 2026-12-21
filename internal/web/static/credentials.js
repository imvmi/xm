'use strict';
let apiCredentials=[],apiCredentialEditing='',apiCredentialPending=null,apiCredentialRequest=0;
let apiScopeLabels={};
function renderAPIScopes(definitions){
 apiScopeLabels=Object.fromEntries(definitions.map(s=>[s.id,s.label]));
 if($('credential-scopes').children.length)return;
 const groups=[...new Set(definitions.map(s=>s.group))];
 $('credential-scopes').innerHTML=groups.map(group=>`<fieldset class="credential-scope-group"><legend>${escape(group)}</legend><div class="credential-scopes">${definitions.filter(s=>s.group===group).map(s=>`<label class="check-label"><input id="credential-scope-${escape(s.id.replaceAll(':','-'))}" type="checkbox" data-api-scope="${escape(s.id)}"><span class="option-copy"><strong>${escape(s.label)}</strong><small>${escape(s.description)}</small></span></label>`).join('')}</div></fieldset>`).join('');
}
function clearAPISecret(){$('credential-secret').value='';}
function resetAPICredentials(){apiCredentialRequest++;apiCredentials=[];apiCredentialEditing='';apiCredentialPending=null;$('credential-new').disabled=true;clearAPISecret();$('credential-list').replaceChildren();$('credential-audit').replaceChildren();$('credential-editor').hidden=true;$('credential-form').reset();}
function credentialScopeFields(){const scopes=[...document.querySelectorAll('[data-api-scope]:checked')];const resolveOnly=scopes.length===1&&scopes[0].dataset.apiScope==='media:resolve';const all=$('credential-all-accounts').checked;$('credential-accounts').disabled=all;$('credential-accounts').required=!all&&!resolveOnly;$('credential-expiry').disabled=$('credential-no-expiry').checked;}
function editAPICredential(id=''){
 const c=apiCredentials.find(c=>c.id===id);apiCredentialEditing=id;$('credential-form').reset();$('credential-editor').hidden=false;
 $('credential-editor-title').textContent=c?'编辑 API 凭据':'创建 API 凭据';$('credential-name').value=c?.name||'';$('credential-description').value=c?.description||'';$('credential-enabled').checked=c?.enabled??true;
 $('credential-all-accounts').checked=!!c?.all_accounts;$('credential-accounts').value=(c?.accounts||[]).join('\n');
 const expiry=c?c.expires_at:Math.floor(Date.now()/1000)+30*86400;$('credential-no-expiry').checked=expiry===0;
 const d=new Date(expiry*1000);$('credential-expiry').value=expiry?new Date(d.getTime()-d.getTimezoneOffset()*60000).toISOString().slice(0,16):'';
 for(const [id,key,defaultValue] of [['credential-request-limit','request_limit',60],['credential-task-limit','task_limit',5],['credential-queue-limit','queue_limit',5]])$(id).value=c?.[key]??defaultValue;
 for(const el of document.querySelectorAll('[data-api-scope]'))el.checked=(c?.scopes||['accounts:read','timeline:list','posts:read','media:download','avatars:read']).includes(el.dataset.apiScope);
 credentialScopeFields();acceptSettingsForm('credential-form');$('credential-editor').scrollIntoView({behavior:'smooth',block:'start'});$('credential-name').focus({preventScroll:true});
}
function credentialStatus(c){
 if(c.revoked_at)return ['已撤销','neutral'];if(!c.enabled)return ['已停用','warn'];
 if(c.expires_at&&c.expires_at<=Date.now()/1000)return ['已过期','warn'];return ['有效','ok'];
}
function credentialCardHTML(c){
 const [label,tone]=credentialStatus(c),id=escape(c.id);
 const accounts=c.all_accounts?'<span class="credential-chip">全部账号</span>':c.accounts.length?c.accounts.map(a=>`<span class="credential-chip">@${escape(a)}</span>`).join(''):'<span class="muted">未授权归档账号</span>';
 const scopes=c.scopes.map(s=>`<span class="credential-chip">${escape(apiScopeLabels[s]||s)}</span>`).join('');
 const lastUsed=c.last_used_at?escape(date(c.last_used_at)):c.scopes.includes('media:resolve')?'无记录<span class="muted">（解析调用不记录）</span>':'尚未使用';
 const actions=c.revoked_at?'':`<div class="credential-actions"><button type="button" class="button secondary" data-credential-edit="${id}">编辑</button><button type="button" class="button secondary" data-credential-action="rotate" data-id="${id}">轮换密钥</button><button type="button" class="button credential-revoke" data-credential-action="revoke" data-id="${id}">撤销</button></div>`;
 return `<article class="credential-card${c.revoked_at?' revoked':''}"><header class="credential-card-head"><div class="credential-title"><strong>${escape(c.name)}</strong><span class="badge ${tone}">${label}</span>${c.description?`<p>${escape(c.description)}</p>`:''}</div>${actions}</header><dl class="credential-meta"><dt>账号范围</dt><dd class="credential-chips">${accounts}</dd><dt>权限</dt><dd class="credential-chips">${scopes}</dd><dt>标识</dt><dd><code class="credential-id">${id}</code><button type="button" class="text-button" data-credential-copy="${id}" aria-label="复制凭据标识">复制</button></dd><dt>密钥尾号</dt><dd><code>…${escape(c.secret_tail)}</code></dd><dt>有效期</dt><dd>${c.expires_at?escape(date(c.expires_at)):'永不过期'}</dd><dt>最近使用</dt><dd>${lastUsed}</dd></dl></article>`;
}
async function refreshAPICredentials(){
 const request=++apiCredentialRequest;const [data,audit]=await Promise.all([api('/credentials'),api('/credentials/audit')]);if(request!==apiCredentialRequest||!state.authenticated)return;
 apiCredentials=data.items;renderAPIScopes(data.scope_definitions);$('credential-new').disabled=false;
 $('credential-list').innerHTML=data.items.length?data.items.map(credentialCardHTML).join(''):'<p class="muted">尚无 API 凭据。创建后将密钥交付给需要接入的调用方。</p>';
 $('credential-audit').innerHTML=audit.length?audit.map(e=>`<div class="credential-audit-row"><code>${escape(e.action)}</code><small>${escape(date(e.created_at))} · ${escape(e.credential_id)} · HTTP ${Number(e.status)}</small></div>`).join(''):'<p class="muted">暂无操作记录。</p>';
}
function showAPISecret(secret){$('credential-secret').value=secret;$('credential-secret-status').textContent='完整密钥只在本次显示，关闭后无法再次查看。';$('credential-secret-dialog').showModal();}
$('credential-new').addEventListener('click',()=>editAPICredential());
$('credential-refresh').addEventListener('click',()=>action($('credential-refresh'),refreshAPICredentials));
$('credential-close').addEventListener('click',()=>{$('credential-editor').hidden=true;settingsBaselines.delete('credential-form');updateSettingsDraftNotice();});
$('credential-scopes').addEventListener('change',credentialScopeFields);
$('credential-all-accounts').addEventListener('change',credentialScopeFields);$('credential-no-expiry').addEventListener('change',credentialScopeFields);
$('credential-list').addEventListener('click',e=>{
 const copy=e.target.closest('[data-credential-copy]');if(copy){navigator.clipboard?.writeText(copy.dataset.credentialCopy).then(()=>toast('凭据标识已复制'),()=>toast('复制失败，请手动选择标识',true));return;}
 const edit=e.target.closest('[data-credential-edit]');if(edit){editAPICredential(edit.dataset.credentialEdit);return;}
 const button=e.target.closest('[data-credential-action]');if(!button)return;apiCredentialPending={id:button.dataset.id,kind:button.dataset.credentialAction};
 const c=apiCredentials.find(c=>c.id===apiCredentialPending.id);$('credential-action-text').textContent=apiCredentialPending.kind==='rotate'?`轮换“${c.name}”的密钥后，旧密钥立即失效。请将新密钥更新到调用方。`:`撤销“${c.name}”后，新请求会被拒绝。已提交任务继续执行；此操作无法撤销。`;
 $('credential-action-error').textContent='';$('credential-action-dialog').showModal();
});
$('credential-form').addEventListener('submit',e=>{e.preventDefault();action(e.submitter,async()=>{
 const input={name:$('credential-name').value,description:$('credential-description').value,enabled:$('credential-enabled').checked,scopes:[...document.querySelectorAll('[data-api-scope]:checked')].map(el=>el.dataset.apiScope),all_accounts:$('credential-all-accounts').checked,accounts:$('credential-accounts').value.split(/[\s,，]+/).filter(Boolean),expires_at:$('credential-no-expiry').checked?0:Math.floor(new Date($('credential-expiry').value).getTime()/1000),request_limit:Number($('credential-request-limit').value),task_limit:Number($('credential-task-limit').value),queue_limit:Number($('credential-queue-limit').value)};
 if(!input.scopes.length)throw Error('请至少选择一项权限');
 const result=await api('/credentials'+(apiCredentialEditing?'/'+apiCredentialEditing:''),apiCredentialEditing?'PATCH':'POST',input);if(!state.authenticated)return;
 $('credential-editor').hidden=true;settingsBaselines.delete('credential-form');updateSettingsDraftNotice();if(result.secret)showAPISecret(result.secret);toast('API 凭据已保存');await refreshAPICredentials();
});});
$('credential-action-confirm').addEventListener('click',()=>action($('credential-action-confirm'),async()=>{
 const p=apiCredentialPending;if(!p)return;
 try{const result=await api('/credentials/'+p.id+(p.kind==='rotate'?'/rotate':''),p.kind==='rotate'?'POST':'DELETE');if(!state.authenticated)return;$('credential-action-dialog').close();if(result.secret)showAPISecret(result.secret);await refreshAPICredentials();}catch(e){$('credential-action-error').textContent=e.message;}
}));
$('credential-secret-dialog').addEventListener('close',clearAPISecret);
$('credential-copy').addEventListener('click',()=>action($('credential-copy'),async()=>{
 try{await navigator.clipboard.writeText($('credential-secret').value);$('credential-secret-status').textContent='已复制，请妥善交付给调用方。';}catch{$('credential-secret').focus();$('credential-secret').select();$('credential-secret-status').textContent='请复制已选中的密钥。';}
}));
