'use strict';
let mediaResolverController=null,mediaResolverGeneration=0,resolvedLink='',excerptSaving=false;
function resetMediaResolver(){
  mediaResolverGeneration++;mediaResolverController?.abort();mediaResolverController=null;
  $('resolve-form').reset();$('resolve-url').readOnly=false;$('resolve-submit').disabled=false;$('resolve-submit').textContent='获取媒体';$('resolve-cancel').hidden=true;
  $('resolve-status').hidden=true;$('resolve-error').hidden=true;$('resolve-result').hidden=true;$('resolve-empty').hidden=false;
  releaseResolvedMedia();$('resolve-posts').replaceChildren();$('resolve-form').setAttribute('aria-busy','false');
  resetExcerptButton();
}
function resetExcerptButton(){
  resolvedLink='';const button=$('resolve-excerpt');delete button.dataset.postId;
  if(!excerptSaving){button.disabled=false;button.textContent='加入摘录';}
  $('resolve-excerpt-status').hidden=true;$('resolve-excerpt-status').replaceChildren();
}
function releaseResolvedMedia(){
  for(const video of $('resolve-posts').querySelectorAll('video')){video.pause();video.removeAttribute('src');video.load();}
}
function resolverMediaURL(raw){
  try{const u=new URL(raw);return u.protocol==='https:'&&!u.username&&!u.password&&!u.port&&!u.hash&&['pbs.twimg.com','video.twimg.com','video-s.twimg.com'].includes(u.hostname)?u.href:'';}catch{return '';}
}
function resolverVariantLabel(v,index){
  const dimensions=/\/(\d{2,5})x(\d{2,5})\//.exec(v.url||'');
  const quality=dimensions?`${dimensions[1]} × ${dimensions[2]}`:v.bitrate?`${Math.round(v.bitrate/1000)} kbps`:`版本 ${index+1}`;
  return quality+' · MP4'+(index===0?' · 推荐':'');
}
function resolvedMediaCard(media,index){
  const kind={photo:'图片',video:'视频',animated_gif:'动图'}[media.kind]||'媒体';
  const title=media.poll_choice>0?`投票选项 ${media.poll_choice}`:`${kind} ${index+1}`;
  const url=resolverMediaURL(media.url),preview=resolverMediaURL(media.preview_url),photo=media.kind==='photo';
  const variants=(media.variants||[]).filter(v=>resolverMediaURL(v.url));
  const duration=media.duration_ms>0?`${Math.floor(media.duration_ms/60000)}:${String(Math.floor(media.duration_ms/1000)%60).padStart(2,'0')}`:'';
  const dimensions=media.width&&media.height?`${media.width} × ${media.height}`:'';
  let display=photo&&url?`<img src="${escape(url)}" alt="${escape(title)}" loading="lazy" referrerpolicy="no-referrer">`:url?`<video controls playsinline preload="none" src="${escape(url)}"${preview?` poster="${escape(preview)}"`:''}></video>`:'';
  if(!display&&preview)display=`<img src="${escape(preview)}" alt="${kind}封面" loading="lazy" referrerpolicy="no-referrer">`;
  return `<article class="resolve-media-card"><div class="resolve-media-preview">${display}<p class="resolve-preview-failed"${display?' hidden':''}>预览暂不可用，可尝试打开或复制下方直链。</p></div><div class="resolve-media-info"><div class="resolve-media-title"><h3>${escape(title)}</h3><span>${escape([dimensions,duration].filter(Boolean).join(' · '))}</span></div>${media.poll_label?`<p class="resolve-poll-label">${escape(media.poll_label)}</p>`:''}${variants.length>1?`<label for="resolve-variant-${index}">视频版本</label><select id="resolve-variant-${index}" data-resolve-variant>${variants.map((v,i)=>`<option value="${escape(resolverMediaURL(v.url))}">${escape(resolverVariantLabel(v,i))}</option>`).join('')}</select>`:''}${url?`<label for="resolve-direct-${index}">媒体直链${photo?' · 原图':' · MP4'}</label><textarea id="resolve-direct-${index}" rows="3" readonly spellcheck="false" data-resolve-url>${escape(url)}</textarea><div class="resolve-media-actions"><button type="button" class="button secondary" data-resolve-copy>复制直链</button><a class="button secondary" data-resolve-open href="${escape(url)}" target="_blank" rel="noopener noreferrer">打开原文件 ↗</a></div>`:'<p class="field-help">未返回可用的'+(photo?'图片':'MP4')+'直链，请尝试重新解析。</p>'}</div></article>`;
}
function renderResolvedPost(post){
  let index=0,available=0;
  const groups=[];
  for(let current=post,depth=0;current&&depth<=4;current=current.quote,depth++){
    const media=Array.isArray(current.media)?current.media:[];
    available+=media.filter(m=>resolverMediaURL(m.url)).length;
    const sourceURL=/^[1-9]\d{0,19}$/.test(current.id)?`https://x.com/i/status/${current.id}`:'';
    const author=current.name||current.username||'推文作者';
    groups.push(`<section class="resolve-source">${depth?'<span class="resolve-quote-label">引用推文</span>':''}<div class="resolve-source-heading"><strong>${escape(author)}</strong><span>@${escape(current.username)}</span>${current.created_at?`<time>${escape(date(current.created_at,true))}</time>`:''}${sourceURL?`<a href="${sourceURL}" target="_blank" rel="noopener noreferrer">查看原推文 ↗</a>`:''}</div><p class="resolve-source-text">${escape(current.text)}</p>${media.length?`<div class="resolve-media-grid">${media.map(m=>resolvedMediaCard(m,index++)).join('')}</div>`:'<div class="resolve-no-media">这条推文没有图片、视频或动图。</div>'}</section>`);
  }
  $('resolve-posts').innerHTML=groups.join('');$('resolve-result-count').textContent=`媒体资源 · ${index} 项`;
  $('resolve-copy-all').hidden=available===0;$('resolve-result').hidden=false;$('resolve-empty').hidden=true;
  $('resolve-status').textContent=available?`已获取 ${available} 个媒体直链，结果仅保留在当前页面。`:'解析完成，未获取到可用的媒体直链。';$('resolve-status').hidden=false;
}
async function copyResolvedURLs(text,field){
  try{if(!navigator.clipboard?.writeText)throw new Error();await navigator.clipboard.writeText(text);toast('媒体直链已复制');}
  catch{
    if(field){field.focus();field.select();toast('无法自动复制，已选中直链，请手动复制',true);}
    else toast('浏览器不支持自动复制，请在各媒体卡片中选中直链复制',true);
  }
}
$('resolve-form').addEventListener('submit',async event=>{
  event.preventDefault();if(mediaResolverController)return;
  const url=$('resolve-url').value.trim();if(!url)return;
  const controller=new AbortController(),generation=++mediaResolverGeneration;mediaResolverController=controller;
  releaseResolvedMedia();$('resolve-posts').replaceChildren();resetExcerptButton();$('resolve-result').hidden=true;$('resolve-empty').hidden=true;$('resolve-error').hidden=true;
  $('resolve-url').readOnly=true;$('resolve-submit').disabled=true;$('resolve-submit').textContent='正在解析…';$('resolve-cancel').hidden=false;$('resolve-form').setAttribute('aria-busy','true');
  $('resolve-status').hidden=false;$('resolve-status').textContent='正在读取推文和媒体信息，通常需要几秒到一分钟…';
  try{
    const result=await api('/resolve','POST',{url},{signal:controller.signal,timeoutMS:85000});
    if(generation!==mediaResolverGeneration||!state.authenticated||state.view!=='resolve')return;
    renderResolvedPost(result);resolvedLink=url;
  }catch(err){
    if(generation!==mediaResolverGeneration||!state.authenticated||state.view!=='resolve')return;
    $('resolve-status').hidden=true;
    if(isRequestAbort(err)){$('resolve-status').textContent='已取消解析，可以修改链接后重试。';$('resolve-status').hidden=false;}
    else{$('resolve-error').textContent=err.message;$('resolve-error').hidden=false;}
    $('resolve-empty').hidden=false;
  }finally{
    if(generation===mediaResolverGeneration){mediaResolverController=null;$('resolve-url').readOnly=false;$('resolve-submit').disabled=false;$('resolve-submit').textContent='获取媒体';$('resolve-cancel').hidden=true;$('resolve-form').setAttribute('aria-busy','false');}
  }
});
$('resolve-cancel').addEventListener('click',()=>mediaResolverController?.abort());
$('resolve-excerpt').addEventListener('click',async()=>{
  const button=$('resolve-excerpt'),status=$('resolve-excerpt-status');
  if(button.dataset.postId){location.hash='#post/'+encodeURIComponent(button.dataset.postId);return;}
  const url=resolvedLink;if(!url||excerptSaving)return;
  excerptSaving=true;button.disabled=true;button.textContent='正在加入摘录…';
  status.textContent='正在保存推文并下载媒体，视频较大时可能需要几分钟…';status.hidden=false;
  try{
    const result=await api('/excerpts','POST',{url},{timeoutMS:400000});
    if(url!==resolvedLink)return;
    button.dataset.postId=result.id;button.textContent='已摘录 · 查看';
    const media=result.media_downloaded?`，已下载 ${result.media_downloaded} 个媒体`:'';
    status.textContent=(result.message||'已加入摘录'+media)+'。';
    const link=document.createElement('a');link.href='#home';link.textContent='查看全部摘录';
    link.addEventListener('click',()=>{state.homeTimelineTab='excerpts';});status.append(link);
    toast(result.message||'已加入摘录',!!result.message);
  }catch(err){
    if(url!==resolvedLink)return;
    button.textContent='加入摘录';status.textContent=err.message;toast(err.message,true);
  }finally{excerptSaving=false;button.disabled=false;}
});
$('resolve-copy-all').addEventListener('click',()=>{
  const values=[...$('resolve-posts').querySelectorAll('[data-resolve-url]')].map(field=>field.value).filter(Boolean);
  if(values.length)void copyResolvedURLs([...new Set(values)].join('\n'));
});
$('resolve-posts').addEventListener('click',event=>{
  const button=event.target.closest('[data-resolve-copy]');if(!button)return;
  const field=button.closest('.resolve-media-card').querySelector('[data-resolve-url]');
  void copyResolvedURLs(field.value,field);
});
$('resolve-posts').addEventListener('change',event=>{
  if(!event.target.matches('[data-resolve-variant]'))return;
  const card=event.target.closest('.resolve-media-card'),url=resolverMediaURL(event.target.value);if(!url)return;
  card.querySelector('[data-resolve-url]').value=url;card.querySelector('[data-resolve-open]').href=url;
  const video=card.querySelector('video');if(video){video.pause();video.src=url;video.hidden=false;card.querySelector('.resolve-preview-failed').hidden=true;video.load();}
});
$('resolve-posts').addEventListener('error',event=>{
  if(!event.target.matches('img,video'))return;
  const preview=event.target.closest('.resolve-media-preview');if(!preview)return;
  event.target.hidden=true;preview.querySelector('.resolve-preview-failed').hidden=false;
},true);
