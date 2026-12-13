const {test}=require('node:test');
const assert=require('node:assert/strict');
const vm=require('node:vm');
const fs=require('node:fs');
const path=require('node:path');
const source=fs.readFileSync(path.join(__dirname,'../static/app.js'),'utf8');
function context(){
 const ctx=vm.createContext({escape:v=>String(v??'').replace(/[&<>"']/g,c=>({'&':'&amp;','<':'&lt;','>':'&gt;','"':'&quot;',"'":'&#39;'}[c])),icon:name=>`<svg data-icon="${name}"></svg>`,number:v=>String(v),date:v=>String(v),videoHTML:()=>'<video></video>',Date,Map});
 vm.runInContext(source.slice(source.indexOf('function mediaHTML('),source.indexOf('function displayPostText(')),ctx);
 return ctx;
}
const poll={choices:[{label:'A <b>',count:52,image_id:'poll-1'},{label:'B',count:185,image_id:'poll-2'},{label:'C',count:150},{label:'D',count:378,image_id:'poll-4'}],total:765,final:true,ends_at:'2026-09-23T06:54:54Z'};
const media=[{id:'p',kind:'photo',status:'done'},{id:'poll-1',kind:'photo',status:'done',version:'v1'},{id:'poll-2',kind:'photo',status:'pending'},{id:'poll-4',kind:'photo',status:'done'}];
test('poll renders choices, percentages, images and the final result',()=>{
 const html=context().pollHTML({id:'9',poll,media});
 assert.equal((html.match(/<li class="poll-choice/g)||[]).length,4);
 assert.match(html,/A &lt;b&gt;/);
 assert.match(html,/>6\.8%</);
 assert.match(html,/>49\.4%</);
 assert.match(html,/data-image="\/media\/9\/poll-1\?v=v1"/);
 assert.match(html,/poll-thumb-pending/);
 assert.match(html,/<li class="poll-choice leading"><button[^>]*poll-4/);
 assert.match(html,/765 次投票 · 最终结果/);
 assert.equal((html.match(/class="poll-thumb/g)||[]).length,3,'text-only choice has no thumbnail');
});
test('poll images stay out of the media grid and pending notices',()=>{
 const html=context().mediaHTML({id:'9',username:'alice',poll,media});
 assert.match(html,/\/media\/9\/p"/);
 assert.doesNotMatch(html,/poll-/);
 assert.doesNotMatch(html,/media-pending/);
});
test('posts without a poll render nothing; open polls show the deadline',()=>{
 const ctx=context();
 assert.equal(ctx.pollHTML({id:'1',media:[]}),'');
 const html=ctx.pollHTML({id:'1',media:[],poll:{choices:[{label:'x',count:0},{label:'y',count:0}],total:0,final:false,ends_at:'2999-01-01T00:00:00Z'}});
 assert.match(html,/截止 2999-01-01T00:00:00Z/);
 assert.match(html,/>0%</);
 assert.doesNotMatch(html,/leading/);
});
