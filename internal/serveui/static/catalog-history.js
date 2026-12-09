/* History is read from the server. Never persist approval or retry an apply. */
const historyUI={entries:[],usage:null,expiration:null,platform:"",card:"",entry:null,preview:false,busy:"",applying:false,error:"",notice:""};
function libraryOpenHistory(){
 librarySettingsUI.selected="history";
 historyUI.platform="";historyUI.card="";
 libraryNavigate("settings");
 if(state.view==="settings")libraryLoadHistory();
}
function historyVisible(){return state.view==="settings"&&librarySettingsUI.selected==="history";}
function historyAction(entry){return entry.action==="redo"?"redo":"undo";}
function historyTime(entry){
 return entry.created&&!entry.created.startsWith("0001-")?new Date(entry.created).toLocaleString():"Time unknown";
}
function historyBackup(entry){
 return entry.backup?((entry.keep_backup?"Retained":"Recovery copy")+" · "+entry.backup):(entry.keep_backup?"No longer present":"None");
}
function historyTitle(entry){
 const kind=({merge:"Merge",separate:"Keep separate",split:"Split",mixed:"Multiple changes",edit:"Card edit",raw:"Raw YAML",fingerprints:"Fingerprints","disc-set":"Disc set",dat:"DAT import",variants:"Variant staging",provider:"Provider update",media:"Media update",mame:"MAME",undo:"Undo",redo:"Redo"})[entry.kind]||entry.kind||"Transaction";
 return escapeHTML(kind)+" · "+escapeHTML(entry.platform||"Unknown platform");
}
function historyListHTML(){
 const h=historyUI;
 if(!h.entries.length)return '<p class="secondary">'+(h.card||h.platform?"No transactions match these filters.":"No local history yet. Enable recording on a supported catalog change.")+'</p>';
 const groups=new Map();
 for(const row of h.entries){
  const key=row.operation_id||row.id;
  if(!groups.has(key))groups.set(key,[]);
  groups.get(key).push(row);
 }
 return [...groups].map(([key,rows])=>'<section class="history-group"><h3>Operation <code>'+escapeHTML(key)+'</code></h3>'+rows.map(row=>{
  const cards=row.cards||[],extra=cards.length>3?" +"+formatNumber(cards.length-3):"";
  return '<article class="backup-row"><div><strong>'+historyTitle(row)+'</strong><small>'+escapeHTML(historyTime(row))+' · '+escapeHTML(row.origin||"Unknown origin")+' · '+escapeHTML(row.state)+'</small>'+
   '<span>'+escapeHTML(cards.slice(0,3).join(" · ")+extra)+'</span><small>Backup · '+escapeHTML(historyBackup(row))+'</small>'+
   '<small>'+escapeHTML(row.state==="expired"?"Recovery data expired":row.hold||row.detail||(row.eligible?"Can preview "+historyAction(row):"Unavailable"))+'</small></div>'+
   '<button type="button" class="tab-button" data-history-id="'+escapeAttr(row.id)+'" aria-label="Details for '+escapeAttr(row.id)+'">Details</button></article>';
 }).join("")+'</section>').join("");
}
function historyDiff(entry,preview){
 const files=entry.files||[];
 function evidence(value,mode){
  const text=value==="absent"?"Absent":value==="directory"?"Directory":value;
  return (mode?'<small>Mode '+escapeHTML(mode)+'</small>':'')+'<code>'+escapeHTML(text)+'</code>';
 }
 return '<div class="history-diff" tabindex="0" role="region" aria-label="Changed paths"><table><caption>'+formatNumber(files.length)+' changed paths · SHA-256</caption>'+
  '<thead><tr><th scope="col">Path</th><th scope="col">'+(preview?"Current":"Before")+'</th><th scope="col">'+(preview?"Proposed":"After")+'</th></tr></thead><tbody>'+
  files.map(f=>{
   const [from,to]=preview?[f.after,f.before]:[f.before,f.after];
   const change=from==="absent"?"Create":to==="absent"?"Remove":"Change";
   return '<tr><th scope="row"><small>'+change+'</small>'+escapeHTML(f.path)+'</th><td>'+evidence(from,preview?f.after_mode:f.before_mode)+'</td><td>'+evidence(to,preview?f.before_mode:f.after_mode)+'</td></tr>';
  }).join("")+'</tbody></table></div>';
}
function historyDetailHTML(entry,preview){
 const action=historyAction(entry);
 const facts=[["Transaction",entry.id],["Operation",entry.operation_id],["Reverses",entry.reverses],["Recorded",historyTime(entry)+" · "+(entry.origin||"Unknown origin")],["Status",entry.state],["Cards",(entry.cards||[]).join(" · ")],["Backup",historyBackup(entry)],["Stage",entry.stage],["New data",operationBytes(entry.stored_bytes)]];
 const hold=entry.state==="expired"?"Recovery data expired. The audit record remains.":entry.hold||(!entry.eligible&&(entry.detail||"This transaction cannot be reversed."));
 return '<button type="button" class="tab-button" id="history-back">← All results</button>'+
  '<h3 class="history-title">'+(preview&&!hold?"Preview "+action+" · ":"")+historyTitle(entry)+'</h3>'+
  '<dl class="operation-facts">'+facts.filter(([,value])=>value).map(([label,value])=>'<dt>'+label+'</dt><dd>'+escapeHTML(value)+'</dd>').join("")+'</dl>'+
  (entry.detail&&entry.detail!==hold?'<p>'+escapeHTML(entry.detail)+'</p>':"")+
  (hold?'<p class="operation-error" role="status">'+escapeHTML(hold)+'</p>':"")+
  (preview&&!hold?'<p>Check all paths below. Confirming will '+action+' this entire transaction and record the result as a new transaction.</p>':"")+
  historyDiff(entry,preview&&!hold)+
  (hold?"":preview&&entry.revision?
   '<label class="history-backup"><input type="checkbox" id="history-keep">Keep a backup of this platform</label><div class="operation-actions"><button type="button" class="catalog-primary" id="history-confirm">Confirm '+action+'</button><button type="button" class="tab-button" id="history-cancel">Cancel</button></div>':
   '<div class="operation-actions"><button type="button" class="catalog-primary" id="history-preview">Preview '+action+'</button></div>');
}
function libraryRenderHistory(){
 const h=historyUI,pane=$("settings-pane");
 const filters='<form id="history-filters"><label>Platform<input name="platform" value="'+escapeAttr(h.platform)+'" list="history-platforms" placeholder="All platforms"></label>'+
  '<datalist id="history-platforms">'+state.platforms.map(p=>'<option value="'+escapeAttr(p.platform)+'"></option>').join("")+'</datalist>'+
  '<label>Card folder<input name="card" value="'+escapeAttr(h.card)+'" placeholder="All cards"></label><button class="tab-button" type="submit">Filter</button><button class="tab-button" type="button" id="history-reset">Reset</button></form>';
 pane.innerHTML='<div class="management-heading"><h1>Settings</h1></div><div class="settings-layout">'+librarySettingsNavigation()+'<section class="operation-detail history-panel">'+
  '<div class="management-heading"><h2 id="history-heading" tabindex="-1">Catalog history</h2><button type="button" class="tab-button" id="history-storage" '+(h.busy?'disabled':'')+'>Manage storage</button><button type="button" class="tab-button" id="history-refresh" '+(h.busy?'disabled':'')+'>Refresh</button></div>'+
  (h.notice?'<p role="status">'+escapeHTML(h.notice)+'</p>':"")+(h.error?'<p role="alert" class="operation-error">'+escapeHTML(h.error)+'</p>':"")+
  (h.busy?'<p role="status">'+escapeHTML(h.busy)+'</p>':h.usage?historyStorageHTML(h.usage,h.expiration):h.entry?historyDetailHTML(h.entry,h.preview):filters+(h.error&&!h.entries.length?"":historyListHTML()))+'</section></div>';
 libraryBindSettingsNavigation(pane);
 $("history-storage").onclick=()=>libraryHistoryStorage();
 $("history-storage-cancel")?.addEventListener("click",()=>libraryHistoryStorage());
 $("history-cutoff")?.addEventListener("submit",event=>{event.preventDefault();libraryHistoryStorage(new FormData(event.currentTarget).get("before"));});
 $("history-expire")?.addEventListener("click",()=>libraryHistoryStorage(h.expiration.before,h.expiration));
 $("history-refresh").onclick=()=>libraryLoadHistory();
 $("history-filters")?.addEventListener("submit",event=>{
  event.preventDefault();
  const fields=new FormData(event.currentTarget);
  h.platform=fields.get("platform").trim();h.card=fields.get("card").trim();libraryLoadHistory();
 });
 $("history-reset")?.addEventListener("click",()=>{h.card="";h.platform="";libraryLoadHistory();});
 pane.querySelectorAll("[data-history-id]").forEach(button=>button.onclick=()=>libraryLoadHistory(button.dataset.historyId));
 $("history-back")?.addEventListener("click",()=>libraryLoadHistory());
 $("history-cancel")?.addEventListener("click",()=>libraryLoadHistory(h.entry.id));
 $("history-preview")?.addEventListener("click",()=>libraryLoadHistory(h.entry.id,true));
 $("history-confirm")?.addEventListener("click",()=>libraryApplyHistory(h.entry,$("history-keep").checked));
}
async function libraryLoadHistory(id="",preview=false,notice="",error=""){
 const h=historyUI;
 if(h.busy){if(historyVisible())libraryRenderHistory();return;}
 h.busy=preview?"Checking paths and recovery data…":"Reading catalog history…";
 h.error=error;h.notice=notice;h.usage=null;h.expiration=null;h.entry=null;h.preview=false;h.entries=[];
 if(historyVisible())libraryRenderHistory();
 try{
  if(id){
   h.entry=preview?await catalogPost("/api/catalog/history-preview",{id}):await fetchJSON("/api/catalog/history?id="+encodeURIComponent(id));
   h.preview=preview;
  }else{
   const query=new URLSearchParams({platform:h.platform,card:h.card});
   h.entries=(await fetchJSON("/api/catalog/history?"+query)).entries;
  }
 }catch(e){h.error=[h.error,e.message].filter(Boolean).join(" ");}
 finally{
  h.busy="";
  if(historyVisible()){libraryRenderHistory();$("history-heading").focus();}
 }
}
async function libraryApplyHistory(entry,keepBackup){
 const h=historyUI;
 if(h.busy||!h.preview||entry!==h.entry||!entry?.eligible||!entry.revision)return;
 const {id,action,revision}=entry;
 h.busy="Applying "+action+"…";h.applying=true;h.entry=null;h.preview=false;h.error="";h.notice="";libraryRenderHistory();
 let result,error="";
 try{
  ({result}=await catalogPost("/api/catalog/history-apply",{id,action,revision,confirm:true,keep_backup:keepBackup}));
 }catch(e){result=e.result;error=e.message+" Check the latest history before trying again.";}
 const notice=result?.published?"Published "+action+" on "+result.platform+" · "+result.id:"";
 if(result?.published){
  state.stats=null;catalogUI.compare.clear();
  if(state.platform===result.platform){
   // setView reloads the platform when the user returns to the library.
   if(state.view==="browse")selectPlatform(state.platform);
   else{
    state.platformController?.abort();state.gameController?.abort();
    state.platformRequestID++;state.gameRequestID++;
    state.games=[];state.game=null;state.selectedFolder="";
   }
  }
  if(state.view==="settings")loadPlatforms();
 }
 h.applying=false;h.busy="";
 await libraryLoadHistory("",false,notice,error);
}

// Expiration operates on the entire catalog. Keep its confirmation separate
// from card filters, ordinary reversals and backup management.
function historyStorageHTML(usage,plan){
 const facts=[["Recovery objects",operationBytes(usage.object_bytes)+" in "+formatNumber(usage.objects)+" files"],["Audit records",operationBytes(usage.manifest_bytes)+" in "+formatNumber(usage.records)+" files"],["Before deduplication",operationBytes(usage.logical_bytes)],["Saved by sharing",operationBytes(usage.deduplicated_bytes)],["Unreferenced objects",operationBytes(usage.orphan_bytes)],["Expired transactions",formatNumber(usage.expired)]];
 const heading='<button type="button" class="tab-button" id="history-back">← All results</button><h3>History storage</h3><dl class="operation-facts">'+facts.map(([label,value])=>'<dt>'+label+'</dt><dd>'+escapeHTML(value)+'</dd>').join("")+'</dl>'+
  '<p>Recording is optional. No automatic expiration or quota. Cleanup covers all platforms and ignores card filters. Catalog files and backups stay intact.</p>';
 if(!plan)return heading+'<form id="history-cutoff"><label>Expire before midnight UTC <input type="date" required name="before"></label> <button type="submit" class="tab-button">Preview cleanup</button></form>';
 const count=plan.ids.length;
 return heading+'<h3>Cleanup preview</h3><p>Before '+escapeHTML(plan.before)+' · '+formatNumber(count)+' transactions · '+formatNumber(plan.objects)+' objects · '+escapeHTML(operationBytes(plan.bytes))+' to reclaim · '+formatNumber(plan.protected)+' transactions protected</p>'+
  (count?'<details><summary>Transactions losing undo and redo</summary><ul>'+plan.ids.map(id=>'<li><code>'+escapeHTML(id)+'</code></li>').join("")+'</ul></details>':"")+
  (count||plan.objects?'<p class="operation-error">This permanently removes the selected recovery data. You cannot undo cleanup.</p><button type="button" class="tab-button" id="history-expire">Confirm permanent cleanup</button> ':'<p>Nothing to expire.</p>')+
  '<button type="button" class="tab-button" id="history-storage-cancel">Back to storage</button>';
}
async function libraryHistoryStorage(before="",approval=null){
 const h=historyUI;
 if(h.busy||approval&&(!approval.revision||approval!==h.expiration||before!==approval.before))return;
 h.busy=approval?"Removing expired history…":"Checking history storage…";
 h.applying=!!approval;h.usage=null;h.expiration=null;h.entry=null;h.preview=false;h.error="";h.notice="";
 libraryRenderHistory();
 try{
  if(!before)h.usage=await fetchJSON("/api/catalog/history-usage");
  else{
   const request=approval?{before,revision:approval.revision,apply:true,confirm:true}:{before};
   const plan=await catalogPost("/api/catalog/history-expire",request);
   if(approval)h.notice="Expired "+formatNumber(plan.ids.length)+" transactions and removed "+formatNumber(plan.objects)+" recovery objects.";
   else{h.expiration=plan;h.usage=plan.usage;}
  }
 }catch(e){h.error=e.message+(approval?" Review current storage before trying again.":"");}
 h.busy="";h.applying=false;
 if(!h.usage){await libraryLoadHistory("",false,h.notice,h.error);return;}
 if(historyVisible()){libraryRenderHistory();$("history-heading").focus();}
}
