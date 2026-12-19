// One draft for game.yaml and fingerprints.yaml; the server validates both.
const catalogRegister={base:null,revision:"",raw:null,releases:[],fingerprints:[],defaultRelease:"",pages:{},open:{},query:"",loaded:false};
const registerClone=value=>JSON.parse(JSON.stringify(value));
function catalogRegisterInstall(snapshot,baseline=false){
 const r=catalogRegister;
 if(baseline){r.base=snapshot?registerClone(snapshot):null;r.revision=snapshot?.revision||"";r.raw=null;r.query="";r.pages={};r.open={};}
 r.loaded=!!snapshot;
 r.releases=(snapshot?.releases||[]).map(x=>({edition:x.edition,originalEdition:x.edition,original:x.name,name:x.name,fields:registerClone(x.fields),base:registerClone(x.fields)}));
 r.fingerprints=(snapshot?.fingerprints||[]).map(x=>({index:x.index,fields:registerClone(x.fields),base:registerClone(x.fields)}));
 r.defaultRelease=snapshot?.default_release||"";r.snapshot=snapshot;
 r.defaultEdition=snapshot?.default_edition||"";
 r.defaultReleases=Object.assign(Object.create(null),snapshot?.default_releases);
 const entries=(keys,titles)=>keys.map(name=>{
  const title=Object.hasOwn(titles||{},name)?titles[name]:"";
  return {original:name,name,title,baseTitle:title};
 });
 r.editions=entries(Object.keys(r.defaultReleases),snapshot?.edition_titles);
 r.discs=entries(snapshot?.discs||[],snapshot?.disc_titles);
 r.newKeys={edition:"",disc:""};
 r.slotOrigins=new Map();
 for(const x of r.releases)x.fields.disc_set?.discs?.forEach((slot,i)=>r.slotOrigins.set(slot,i));
}
function registerDiff(base,fields){
 const patch={};
 for(const key of new Set([...Object.keys(base),...Object.keys(fields)])){
  if(catalogEqualValue(base[key],fields[key]))continue;
  if(key==="file"&&base[key]&&fields[key])patch[key]=registerDiff(base[key],fields[key]);
  else patch[key]=fields[key]??null;
 }
 return patch;
}
function catalogRegisterPatch(){
 const r=catalogRegister,patch={};
 const releases=r.releases.filter(x=>x.original||!x.deleted).map(x=>{
  if(x.deleted&&x.originalEdition)return {edition:x.originalEdition,original:x.original,name:x.original,delete:true};
  const row={original:x.original,name:x.name,fields:registerDiff(x.base,x.fields)};
  if(x.edition)row.edition=x.edition;
  if(x.edition&&row.fields.disc_set)row.slot_origins=row.fields.disc_set.discs.map(slot=>r.slotOrigins.get(slot)??-1);
  if(x.originalEdition&&x.originalEdition!==x.edition)row.original_edition=x.originalEdition;
  if(x.deleted){row.delete=true;if(x.replacement)row.replacement=x.replacement;}
  return row;
 }).filter(x=>x.delete||!x.original||x.original_edition||x.name!==x.original||Object.keys(x.fields).length);
 const fingerprints=r.fingerprints.filter(x=>x.index>=0||!x.deleted).map(x=>{
  const fields=registerDiff(x.base,x.fields);
  // A rename in this same draft may also rewrite the previous owner.
  // Keep both keys of an explicitly selected release together.
  if(x.fields.edition&&x.fields.release&&("edition" in fields||"release" in fields)){
   fields.edition=x.fields.edition;fields.release=x.fields.release;
  }
  return {index:x.index,fields,...(x.deleted?{delete:true}:{})};
 }).filter(x=>x.delete||x.index<0||Object.keys(x.fields).length);
 if(releases.length)patch.releases=releases;
 if(fingerprints.length)patch.fingerprints=fingerprints;
 if(r.snapshot?.schema_version===2){
  if(r.defaultEdition!==(r.snapshot.default_edition||""))patch.default_edition=r.defaultEdition;
  for(const key of ["editions","discs"]){
   const rows=r[key].filter(x=>x.original?x.deleted||x.baseTitle!==x.title:!x.deleted).map(x=>({
    original:x.original,name:x.name,...(x.deleted?{delete:true}:x.title!==x.baseTitle?{title:x.title}:{})
   }));
   if(rows.length)patch[key]=rows;
  }
  const changed=r.editions.filter(x=>!x.deleted).map(x=>[x.name,r.defaultReleases[x.name]]).filter(([ed,key])=>key!==(r.snapshot.default_releases?.[ed]||""));
  if(changed.length)patch.default_releases=Object.fromEntries(changed);
 }else if(r.defaultRelease!==(r.snapshot?.default_release||""))patch.default_release=r.defaultRelease;
 return patch;
}
function catalogRegisterDirty(){return catalogRegister.loaded&&(catalogRegister.raw!==null||Object.keys(catalogRegisterPatch()).length>0);}
function catalogRegisterPayload(){
 const r=catalogRegister;return r.loaded?{register:{revision:r.revision,...(r.raw!==null?{yaml:r.raw}:{}),patch:catalogRegisterPatch()}}:{};
}
function catalogRegisterChanged(){
 const f=catalogInline;f.materialized=false;f.dirty=f.raw!==null||f.edits.size>0||catalogRegisterDirty();f.error="";f.message="";catalogEditorActions();
}
async function catalogEnsureRegister(){
 const f=catalogInline,r=catalogRegister;if(r.loaded)return true;if(f.busy||f.loading)return false;
 const version=f.version;f.activity="Loading…";catalogInlineRender();
 try{
  const card=await fetchJSON("/api/catalog/edit?"+new URLSearchParams({platform:f.platform,game:f.folder,register:"1"}));
  if(version!==f.version||!catalogInlineCurrent())return false;
  if(card.revision!==f.baseRevision)throw new Error("Card changed since it was opened. Discard and reopen it before editing releases.");
  if(!card.register)throw new Error("Release editing is unavailable on this server.");
  catalogRegisterInstall(card.register,true);
  // A legacy Raw draft may predate the first load of the register.
  f.materialized=false;
 }catch(error){if(version===f.version){f.error=error.message;catalogEditorActions();}return false;}
 finally{if(version===f.version){f.activity="";catalogInlineRender();}}
 return true;
}
function catalogRegisterPreview(card,dirty){
 if(!card.register||!catalogRegister.loaded)return;
 if(dirty){catalogRegister.raw=card.register.yaml;catalogRegisterInstall(card.register);}
}
function catalogRegisterAdd(kind,owner){
 if(catalogInline.busy)return;
 const r=catalogRegister;
 if(kind==="release")r.releases.push({edition:owner,original:"",name:"",fields:{},base:{}});
 else if(r.snapshot?.schema_version===2){
  const fields={...JSON.parse(owner),file:{name:""}};
  r.fingerprints.push({index:-1,fields,base:{}});r.open[r.fingerprints.length-1]=true;r.query="";
  r.pages[owner]=Math.floor((r.fingerprints.filter(x=>registerOwner(x)===owner).length-1)/20);
 }
 else {const target=owner??("release:"+ (r.releases.find(x=>!x.deleted)?.name||""));const [type,...name]=target.split(":");const fields={file:{name:"",size:0}};if(type==="release"||type==="variant")fields[type]=name.join(":");r.fingerprints.push({index:-1,fields,base:{}});r.query="";r.open[r.fingerprints.length-1]=true;r.pages[target]=Math.floor((r.fingerprints.filter(x=>registerOwner(x)===target).length-1)/20);}
 catalogRegisterChanged();catalogInlineRender();
 const selector=kind==="release"?'[data-register-field="name"]':'[data-register-field="file.name"]';
 const index=kind==="release"?r.releases.length-1:r.fingerprints.length-1;document.querySelector?.('[data-register-record="'+kind+'-'+index+'"] '+selector)?.focus?.();
}
function catalogRegisterDelete(kind,index){
 if(catalogInline.busy)return;
 const entry=(kind==="release"?catalogRegister.releases:catalogRegister.fingerprints)[index];
 if(kind==="release"&&entry.edition&&!entry.deleted&&catalogRegister.defaultReleases[entry.edition]===entry.name)catalogRegister.defaultReleases[entry.edition]="";
 entry.deleted=!entry.deleted;if(kind==="fingerprint"&&entry.deleted)catalogInline.invalid.delete("register:"+index+":size");catalogRegisterChanged();catalogInlineRender();
}
function catalogRegisterChange(kind,index,key,text){
 if(catalogInline.busy)return;
 const r=catalogRegister,entry=(kind==="release"?r.releases:r.fingerprints)[index];
 if(kind==="release"&&entry.edition&&(key==="name"||key==="edition")){
  registerMoveRelease(index,key==="edition"?text:entry.edition,key==="name"?text:entry.name);
  return;
 }
 if(key==="replacement"){entry.replacement=text.replace(/^release:/,"");}
 else if(key==="name"){
  const previous=entry.name;entry.name=text;
  if(previous){
   if(entry.edition && r.defaultReleases[entry.edition]===previous)r.defaultReleases[entry.edition]=text;
   else if(!entry.edition && r.defaultRelease===previous)r.defaultRelease=text;
   r.fingerprints.forEach(fp=>{if(fp.fields.edition===entry.edition&&fp.fields.release===previous)fp.fields.release=text;});
  }
 }else if(key==="target"){
  if(r.snapshot?.schema_version===2&&!text)return;
  delete entry.fields.release;delete entry.fields.variant;delete entry.fields.edition;delete entry.fields.disc;
  if(r.snapshot?.schema_version===2)Object.assign(entry.fields,JSON.parse(text));
  const [type,...name]=text.split(":");if(type==="release"||type==="variant")entry.fields[type]=name.join(":");
 }else {
  let value=text;
  if(["regions","languages"].includes(key))value=text.split(",").map(v=>v.trim()).filter(Boolean);
  if(key==="file.size"){value=text===""?null:Number(text);if(value!==null&&(!Number.isSafeInteger(value)||value<0)){catalogInline.invalid.set("register:"+index+":size",text);catalogInline.error="File size must be a nonnegative whole number of bytes.";catalogEditorActions();return;}catalogInline.invalid.delete("register:"+index+":size");}
  if(key.startsWith("file.")){
   entry.fields.file={...(entry.fields.file||{})};const field=key.slice(5);
   if(value===""||value===null)delete entry.fields.file[field];else entry.fields.file[field]=value;
  }else if(value==="")delete entry.fields[key];else entry.fields[key]=value;
 }
 catalogRegisterChanged();
}
function registerInput(kind,index,key,label,value,type="text"){
 const text=key==="file.size"&&catalogInline.invalid.has("register:"+index+":size")?catalogInline.invalid.get("register:"+index+":size"):Array.isArray(value)?value.join(", "):value??"";
 return '<label><span>'+cEscape(label)+'</span><input type="'+type+'" data-register-kind="'+kind+'" data-register-index="'+index+'" data-register-field="'+key+'" aria-label="'+escapeAttr(label)+'" value="'+escapeAttr(text)+'"'+(key==="file.size"?' min="0" step="1"':'')+(catalogInline.busy?' disabled':'')+'></label>';
}
function registerOptions(value,variant=false){
 const r=catalogRegister,options=r.snapshot?.schema_version===2?registerNativeOwners():[...r.releases.filter(x=>!x.deleted&&x.name).map(x=>["release:"+x.name,x.name]),...(variant?(r.snapshot?.variants||[]).map(x=>["variant:"+x.name,"Variant · "+x.name]):[])];
 return '<option value="">Choose a release'+(variant?' or variant':'')+'</option>'+(!options.some(([id])=>id===value)&&value?'<option value="'+escapeAttr(value)+'" selected>Missing · '+cEscape(value.replace(/^(release|variant):/,""))+'</option>':'')+options.map(([id,name])=>'<option value="'+escapeAttr(id)+'" '+(id===value?'selected':'')+'>'+cEscape(name)+'</option>').join("");
}
function registerOwner(fp){
 if(catalogRegister.snapshot?.schema_version===2){
  const {edition,release,disc,variant}=fp.fields;
  return JSON.stringify({edition,release,disc,variant});
 }
 return fp.fields.variant?"variant:"+fp.fields.variant:fp.fields.release?"release:"+fp.fields.release:"unassigned";}
function registerRemove(kind,index,deleted){
 return '<button type="button" class="tab-button '+(deleted?'':'register-delete')+'" data-register-delete="'+kind+'" data-register-index="'+index+'" '+(catalogInline.busy?'disabled':'')+'>'+(deleted?'Undo removal':'Remove')+'</button>';
}
function registerFiles(owner){
 const r=catalogRegister,all=r.fingerprints.map((x,i)=>({x,i})).filter(({x})=>registerOwner(x)===owner),filtered=all.filter(({x})=>!r.query||JSON.stringify(x.fields).toLowerCase().includes(r.query.toLowerCase()));
 const page=r.pages[owner]=Math.max(0,Math.min(r.pages[owner]||0,Math.ceil(filtered.length/20)-1));
 return '<div class="register-files"><div class="register-heading"><h4>Files / fingerprints <span>'+all.filter(({x})=>!x.deleted).length+'</span></h4>'+
 (owner!=="unassigned"?'<button type="button" class="tab-button" data-register-add="fingerprint" data-register-owner="'+escapeAttr(owner)+'" '+(owner==="release:"?'disabled title="Name the release first"':'')+'>+ Add file</button>':'')+'</div>'+
 (!filtered.length?'<p class="secondary">'+(r.query?'No matching files.':'No registered files yet.')+'</p>':'')+
 filtered.slice(page*20,page*20+20).map(({x,i})=>'<details class="register-file" data-register-open="'+i+'" '+(r.open[i]?'open':'')+'><summary><span>'+cEscape(x.fields.file?.name||"New fingerprint")+'</span><small>'+ (x.deleted?'Removal pending':cEscape(x.fields.file?.size??"Unknown size")+" bytes")+'</small></summary><fieldset class="register-record" data-register-record="fingerprint-'+i+'" '+(catalogInline.busy?'disabled':'')+'><div class="register-heading"><strong>File identity</strong>'+registerRemove("fingerprint",i,x.deleted)+'</div>'+
 (x.deleted?'<p class="register-removal">Will be removed on Save. The ROM file is not deleted.</p>':'<div class="register-fields">'+registerInput("fingerprint",i,"file.name","File name",x.fields.file?.name)+
 '<label><span>'+(r.snapshot?.schema_version===2?'File owner':'Move to release or variant')+'</span><select aria-label="'+(r.snapshot?.schema_version===2?'File owner':'Move to release or variant')+'" data-register-kind="fingerprint" data-register-index="'+i+'" data-register-field="target">'+registerOptions(registerOwner(x),true)+'</select></label>'+
 registerInput("fingerprint",i,"file.size","Size in bytes",x.fields.file?.size,"number")+registerInput("fingerprint",i,"file.crc32","CRC32 · 8 hex characters",x.fields.file?.crc32)+registerInput("fingerprint",i,"file.md5","MD5 · 32 hex characters",x.fields.file?.md5)+registerInput("fingerprint",i,"file.sha1","SHA1 · 40 hex characters",x.fields.file?.sha1)+registerInput("fingerprint",i,"file.sha256","SHA256 · 64 hex characters",x.fields.file?.sha256)+'</div>'+
 (x.fields.file?.kind?'<p class="secondary">Identity kind: '+cEscape(x.fields.file.kind)+'</p>':'')+'<p class="secondary register-hint">'+(r.snapshot?.schema_version===2?'A name without hashes is an unverified hint.':'At least one hash is required.')+' Source provenance and additional fields are retained.</p>')+'</fieldset></details>').join("")+
 (filtered.length>20?'<div class="register-heading register-pages"><button type="button" class="tab-button" data-register-page="-1" data-register-owner="'+escapeAttr(owner)+'" '+(!page?'disabled':'')+'>Previous</button><span>Page '+(page+1)+' of '+Math.ceil(filtered.length/20)+'</span><button type="button" class="tab-button" data-register-page="1" data-register-owner="'+escapeAttr(owner)+'" '+((page+1)*20>=filtered.length?'disabled':'')+'>Next</button></div>':'')+'</div>';
}
function catalogRenderRegister(){
 const r=catalogRegister;
 if(!r.loaded)return '<p class="secondary">Open the release editor to load these records.</p><button class="tab-button" id="register-load">Load releases & fingerprints</button>';
 if(r.snapshot?.schema_version===2)return renderNativeRegister();
 const owners=new Set(r.releases.map(x=>"release:"+x.name));
 const extra=[...new Set(r.fingerprints.map(registerOwner))].filter(owner=>!owners.has(owner));
 return '<div class="register-editor"><div class="register-heading"><p class="secondary">Each release contains its registered files. Changes are saved together; ROM files stay unchanged.</p><button class="tab-button" id="register-validate" '+(catalogInline.busy?'disabled':'')+'>Validate changes</button></div>'+
 '<div class="register-heading"><h3>Releases <span>'+r.releases.filter(x=>!x.deleted).length+'</span></h3><button type="button" class="tab-button" data-register-add="release">+ Add release</button></div>'+
 '<div class="register-fields"><label class="register-default">Default release<select id="register-default" aria-label="Default release" '+(catalogInline.busy?'disabled':'')+'>'+registerOptions(r.defaultRelease?'release:'+r.defaultRelease:'')+'</select></label><label class="register-search">Find a file or hash<input id="register-search" aria-label="Find a file or hash" value="'+escapeAttr(r.query)+'" type="search"></label></div>'+
 '<div class="register-release-list">'+r.releases.map((x,i)=>'<section class="register-record register-release" data-register-record="release-'+i+'"><div class="register-heading"><h3>'+cEscape(x.name||"New release")+'</h3>'+registerRemove("release",i,x.deleted)+'</div>'+
 (x.deleted?'<p class="register-removal">Release removal pending. Remove its files below or reassign its references before saving.</p><label>Reassign its references to<select aria-label="Reassign its references to" data-register-kind="release" data-register-index="'+i+'" data-register-field="replacement">'+registerOptions(x.replacement?'release:'+x.replacement:'')+'</select></label>':'<div class="register-fields">'+registerInput("release",i,"name","Release name",x.name)+registerInput("release",i,"title","Display title",x.fields.title)+registerInput("release",i,"regions","Regions · comma separated",x.fields.regions)+registerInput("release",i,"languages","Languages · comma separated",x.fields.languages)+registerInput("release",i,"release_date","Release date",x.fields.release_date)+'</div>')+
 registerFiles("release:"+x.name)+'</section>').join("")+
 extra.map(owner=>'<section class="register-record"><h3>'+cEscape(owner.startsWith("variant:")?"Variant · "+owner.slice(8):owner==="unassigned"?"Unassigned files":"Missing release · "+owner.slice(8))+'</h3><p class="secondary">'+(owner.startsWith("variant:")?'These files belong to a derived variant, not to an official release.':'Assign these files to a release or variant before saving.')+'</p>'+registerFiles(owner)+'</section>').join("")+'</div></div>';
}
function catalogBindRegister(){
 if(state.detailTab!=="files")return;
 $("register-load")?.addEventListener("click",async()=>{await catalogEnsureRegister();catalogInlineRender();});
 $("register-validate")?.addEventListener("click",catalogMaterializeDraft);
 if(catalogRegister.snapshot?.schema_version===2){bindNativeRegister();bindRegisterDiscSets();}
 document.querySelectorAll("[data-register-add]").forEach(el=>el.addEventListener("click",()=>catalogRegisterAdd(el.dataset.registerAdd,el.dataset.registerOwner)));
 document.querySelectorAll("[data-register-delete]").forEach(el=>el.addEventListener("click",()=>catalogRegisterDelete(el.dataset.registerDelete,Number(el.dataset.registerIndex))));
 document.querySelectorAll("[data-register-open]").forEach(el=>el.addEventListener("toggle",()=>{catalogRegister.open[el.dataset.registerOpen]=el.open;}));
 document.querySelectorAll("[data-register-field]").forEach(el=>{
  const onChange=el.tagName==="SELECT"||(catalogRegister.snapshot?.schema_version===2&&el.dataset.registerField==="name");
  el.addEventListener(onChange?"change":"input",()=>catalogRegisterChange(el.dataset.registerKind,Number(el.dataset.registerIndex),el.dataset.registerField,el.value));
  if(["name","target","edition"].includes(el.dataset.registerField))el.addEventListener("change",catalogInlineRender);
 });
 $("register-edition")?.addEventListener("change",e=>{catalogRegister.defaultEdition=e.target.value;catalogRegisterChanged();});
 document.querySelectorAll("[data-register-edition]").forEach(el=>el.addEventListener("change",()=>{
  catalogRegister.defaultReleases[el.dataset.registerEdition]=el.value;catalogRegisterChanged();
 }));
 $("register-default")?.addEventListener("change",e=>{catalogRegister.defaultRelease=e.target.value.replace(/^release:/,"");catalogRegisterChanged();});
 $("register-search")?.addEventListener("input",e=>{catalogRegister.query=e.target.value;catalogRegister.pages={};catalogInlineRender();$("register-search")?.focus?.();});
 document.querySelectorAll("[data-register-page]").forEach(el=>el.addEventListener("click",()=>{catalogRegister.pages[el.dataset.registerOwner]+=Number(el.dataset.registerPage);catalogInlineRender();}));
}

// JSON is used only as a select value. Catalog keys can contain punctuation,
// and two editions may legitimately use the same release name.
function registerNativeOwners(){
 const r=catalogRegister;
 return [
  ...r.releases.filter(x=>!x.deleted&&x.name&&!x.fields.disc_set).map(x=>[JSON.stringify({edition:x.edition,release:x.name}),x.edition+" / "+x.name]),
  ...r.discs.filter(x=>!x.deleted).map(({name:disc})=>[JSON.stringify({disc}),"Disc · "+disc]),
  ...(r.snapshot.variants||[]).filter(v=>!r.snapshot.composite_variants?.includes(v.name)).map(v=>[JSON.stringify({variant:v.name}),"Variant · "+v.name])
 ];
}
function registerStructureError(message){
 catalogInline.error=message;catalogEditorActions();return false;
}
function registerMoveRelease(index,edition,name){
 const r=catalogRegister,x=r.releases[index];
 if(catalogInline.busy||x.deleted)return false;
 if(!name.trim()||name.trim()!==name)return registerStructureError("Enter a release key without leading or trailing spaces.");
 if(!r.editions.some(e=>!e.deleted&&e.name===edition))return registerStructureError("Choose an existing edition.");
 if(r.releases.some(other=>other!==x&&other.edition===edition&&other.name===name))
  return registerStructureError("That release key is already in this edition. Choose another key or edition.");
 if(x.fields.mame)return registerStructureError("MAME keys are managed by snapshot bindings.");
 if(x.name){
  if(r.defaultReleases[x.edition]===x.name)r.defaultReleases[x.edition]=edition===x.edition?name:"";
  for(const fp of r.fingerprints){
   if(fp.fields.edition===x.edition&&fp.fields.release===x.name)Object.assign(fp.fields,{edition,release:name});
  }
 }
 Object.assign(x,{edition,name});catalogRegisterChanged();return true;
}
function registerNewGroup(kind,key){
 if(catalogInline.busy)return false;
 const r=catalogRegister,rows=kind==="disc"?r.discs:r.editions,name=key.trim();
 if(!name)return registerStructureError("Enter the "+kind+" key.");
 if(rows.some(row=>row.name===name))return registerStructureError("That key already exists. Restore the original row if it was removed.");
 rows.push({original:"",name,title:"",baseTitle:""});
 if(kind==="edition")r.defaultReleases[name]="";
 r.newKeys[kind]="";catalogRegisterChanged();catalogInlineRender();
 document.querySelector?.('[data-group-title="'+kind+'"][data-row="'+(rows.length-1)+'"]')?.focus?.();
 return true;
}
function registerToggleGroup(kind,index){
 if(catalogInline.busy)return;
 const r=catalogRegister,x=(kind==="edition"?r.editions:r.discs)[index];
 if(!x.deleted&&kind==="edition"){
  if(r.releases.some(y=>y.edition===x.name&&!y.deleted))return registerStructureError("Move or remove this edition’s releases first.");
  if(r.defaultEdition===x.name)r.defaultEdition="";
 }
 x.deleted=!x.deleted;catalogRegisterChanged();catalogInlineRender();
}
function bindNativeRegister(){
 const r=catalogRegister;
 document.querySelectorAll("[data-new-group]").forEach(form=>{
  const kind=form.dataset.newGroup,input=form.querySelector("input");
  input.addEventListener("input",()=>{r.newKeys[kind]=input.value;});
  form.addEventListener("submit",event=>{event.preventDefault();registerNewGroup(kind,input.value);});
 });
 document.querySelectorAll("[data-group-title]").forEach(el=>el.addEventListener("input",()=>{
  if(catalogInline.busy)return;
  (el.dataset.groupTitle==="edition"?r.editions:r.discs)[Number(el.dataset.row)].title=el.value;
  catalogRegisterChanged();
 }));
 document.querySelectorAll("[data-toggle-group]").forEach(el=>el.addEventListener("click",()=>registerToggleGroup(el.dataset.toggleGroup,Number(el.dataset.row))));
}
function renderNativeRegister(){
 const r=catalogRegister,editions=r.editions.filter(x=>!x.deleted).map(x=>x.name),disabled=catalogInline.busy?" disabled":"";
 const choices=(keys,current,automatic=true)=>(automatic?'<option value="">Automatic if unique</option>':'')+keys.map(k=>'<option value="'+escapeAttr(k)+'" '+(k===current?'selected':'')+'>'+cEscape(k)+'</option>').join("");
 const addGroup=kind=>'<form class="register-new-group" data-new-group="'+kind+'"><input aria-label="New '+kind+' key" placeholder="New '+kind+' key" value="'+escapeAttr(r.newKeys[kind])+'" maxlength="1024" required'+disabled+'><button type="submit" class="tab-button"'+disabled+'>+ Add '+kind+'</button></form>';
 const groupTitle=(kind,x,i)=>'<label><span>Display title</span><input data-group-title="'+kind+'" data-row="'+i+'" placeholder="'+escapeAttr(x.name)+'" value="'+escapeAttr(x.title)+'"'+disabled+'></label>';
 const toggle=(kind,x,i)=>'<button type="button" class="tab-button '+(x.deleted?"":"register-delete")+'" data-toggle-group="'+kind+'" data-row="'+i+'"'+disabled+'>'+(x.deleted?"Undo removal":"Remove "+kind)+'</button>';
 const releaseRows=ed=>r.releases.map((x,i)=>{
  if(x.edition!==ed)return "";
  const identity=x.fields.mame?"":registerInput("release",i,"name","Release key",x.name)+
   '<label><span>Edition</span><select data-register-kind="release" data-register-index="'+i+'" data-register-field="edition"'+disabled+'>'+choices(editions,ed,false)+'</select></label>';
  const fields=x.deleted?'<p class="register-removal">Removal pending. Update references and files before saving.</p>':
   '<div class="register-fields">'+identity+registerInput("release",i,"title","Display title",x.fields.title)+registerInput("release",i,"regions","Regions · comma separated",x.fields.regions)+
   registerInput("release",i,"languages","Languages · comma separated",x.fields.languages)+registerInput("release",i,"release_date","Release date",x.fields.release_date)+'</div>';
  const owner=JSON.stringify({edition:ed,release:x.name});
  return '<section class="register-record register-release" data-register-record="release-'+i+'"><div class="register-heading"><h4>'+cEscape(x.name||"New release")+'</h4>'+(x.fields.mame?"":registerRemove("release",i,x.deleted))+'</div>'+fields+
   (x.name?registerDiscSet(i):"")+(x.fields.disc_set?'<p class="secondary">Files belong to the individual discs.</p>':x.name?registerFiles(owner):'')+'</section>';
 }).join("");
 const sections=r.editions.map((x,i)=>{
  const ed=x.name,keys=r.releases.filter(y=>y.edition===ed&&!y.deleted&&y.name).map(y=>y.name);
  return '<section class="register-edition"><div class="register-heading"><h3>Edition · '+cEscape(ed)+'</h3>'+toggle("edition",x,i)+'</div>'+
   (x.deleted?'<p class="register-removal">Edition removal pending.</p>':'<div class="register-fields">'+groupTitle("edition",x,i)+
    '<label>Default release<select data-register-edition="'+escapeAttr(ed)+'"'+disabled+'>'+choices(keys,r.defaultReleases[ed])+'</select></label></div>'+
    releaseRows(ed)+(keys.length?"":'<p class="secondary">Add a release here or move one from another edition.</p>')+
    '<button type="button" class="tab-button" data-register-add="release" data-register-owner="'+escapeAttr(ed)+'"'+disabled+'>+ Add release</button>')+'</section>';
 }).join("");
 const discs=r.discs.map((x,i)=>'<section class="register-record"><div class="register-heading"><h4>'+cEscape(x.name)+'</h4>'+toggle("disc",x,i)+'</div>'+
   (x.deleted?'<p class="register-removal">Remove this disc from sets and reassign its files before saving.</p>':groupTitle("disc",x,i))+registerFiles(JSON.stringify({disc:x.name}))+'</section>').join("");
 const variants=registerNativeOwners().filter(([owner])=>JSON.parse(owner).variant).map(([owner,label])=>'<section class="register-record"><h3>'+cEscape(label)+'</h3>'+registerFiles(owner)+'</section>').join("");
 return '<div class="register-editor"><div class="register-heading"><h3>Editions & releases</h3><button type="button" class="tab-button" id="register-validate"'+disabled+'>Validate changes</button></div>'+
  '<div class="register-fields"><label>Default edition<select id="register-edition"'+disabled+'>'+choices(editions,r.defaultEdition)+'</select></label>'+
  '<label>Find a file or hash<input id="register-search" value="'+escapeAttr(r.query)+'" type="search"'+disabled+'></label></div>'+
  addGroup("edition")+'<div class="register-release-list">'+sections+'</div>'+
  '<section><div class="register-heading"><h3>Physical discs</h3>'+addGroup("disc")+'</div>'+
  '<p class="secondary">Register a disc once, then select it in one or more release sets.</p><div class="register-release-list">'+discs+'</div></section>'+variants+'</div>';
}
