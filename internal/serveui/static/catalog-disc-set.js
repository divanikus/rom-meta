// A release set orders references to separately registered physical discs.
function registerDiscSetBlocker(release) {
 const {edition,name,fields}=release;
 if (fields.mame||fields.scummvm||fields.other) return "This release already has a specialist payload.";
 const hasFiles=catalogRegister.fingerprints.some(fp=>!fp.deleted&&fp.fields.edition===edition&&fp.fields.release===name);
 return hasFiles?"Move this release’s files to their physical discs before creating the set.":"";
}

function registerDiscSet(index) {
 const release=catalogRegister.releases[index], set=release.fields.disc_set;
 if (release.deleted) return "";
 if (!set) {
  const blocker=registerDiscSetBlocker(release);
  return '<section class="register-disc-set" data-register-disc-set="'+index+'">'+
   registerDiscButton("create",-1,"Create disc set",!!blocker)+
   (blocker?'<p class="secondary register-hint">'+cEscape(blocker)+'</p>':"")+'</section>';
 }
 const start=set.discs[0]?.number??1;
 const bootOptions=registerDiscOption("","Automatic",set.boot??"")+
  set.discs.filter(slot=>!slot.optional||slot.number===set.boot)
   .map(slot=>registerDiscOption(slot.number,"Disc "+slot.number,set.boot??"",slot.optional)).join("");
 const required=set.discs.filter(slot=>!slot.optional).length;
 return '<section class="register-disc-set" data-register-disc-set="'+index+'">'+
  '<div class="register-heading"><h4>Disc set</h4>'+registerDiscButton("remove-set",-1,"Remove disc set")+'</div>'+
  '<div class="register-fields">'+
   registerDiscSelect("First slot number","start",-1,registerDiscOption(0,"0",start)+registerDiscOption(1,"1",start))+
   registerDiscSelect("Boot disc","boot",-1,bootOptions)+'</div>'+
  '<div class="register-disc-slots">'+set.discs.map((slot,i)=>registerDiscSlot(slot,i,set.discs.length,required)).join("")+'</div>'+
  registerDiscButton("add",-1,"+ Add slot",set.discs.length>=32)+'</section>';
}

function registerDiscSlot(slot,index,count,required) {
 const number=cEscape(slot.number);
 return '<section class="register-disc-slot" aria-label="Disc slot '+number+'">'+
  '<div class="register-heading"><strong>Disc '+number+'</strong><div class="register-disc-actions">'+
   registerDiscButton("up",index,"Move up",index===0)+
   registerDiscButton("down",index,"Move down",index===count-1)+
   registerDiscButton("remove",index,"Remove slot",count<=1)+'</div></div>'+
  '<div class="register-fields">'+
   registerDiscInput("Companion card folder","card",index,slot.card,"Leave blank for a local disc")+
   '<div data-register-disc-preferred="'+index+'">'+registerDiscReference(slot,index)+'</div>'+
   registerDiscInput("Label","label",index,slot.label)+registerDiscInput("Role","role",index,slot.role)+
   '<label class="register-disc-optional"><input type="checkbox"'+registerDiscField("optional",index)+
    (slot.optional?' checked':'')+registerDiscDisabled(!slot.optional&&required===1)+'>Optional</label>'+
  '</div><div class="register-disc-alternatives">'+
   '<div data-register-disc-alternatives="'+index+'">'+registerDiscAlternatives(slot,index)+'</div>'+
   registerDiscButton("add-alternative",index,"+ Add alternative")+'</div></section>';
}

function registerDiscAlternatives(slot,index) {
 return (slot.alternatives||[]).map((_,alternative)=>
  '<div class="register-disc-alternative">'+registerDiscReference(slot,index,alternative)+
  registerDiscButton("remove-alternative",index,"Remove alternative",false,alternative)+'</div>').join("");
}

function registerDiscReference(slot,index,alternative) {
 const field=alternative===undefined?"disc":"alternative";
 const label=alternative===undefined?"Preferred disc":"Alternative "+(alternative+1);
 const selected=alternative===undefined?slot.disc:slot.alternatives[alternative];
 if (slot.card) return registerDiscInput(label+" key",field,index,selected,"",alternative);
 const discs=catalogRegister.discs.filter(disc=>!disc.deleted&&disc.name);
 const missing=selected&&!discs.some(disc=>disc.name===selected);
 const options=registerDiscOption("","Choose a local disc",selected)+
  (missing?registerDiscOption(selected,"Missing · "+selected,selected):"")+
  discs.map(disc=>registerDiscOption(disc.name,disc.title&&disc.title!==disc.name?disc.title+" · "+disc.name:disc.name,selected)).join("");
 return registerDiscSelect(label,field,index,options,alternative);
}

function registerDiscDisabled(disabled=false) {
 return disabled||catalogInline.saving?' disabled':'';
}

function registerDiscButton(action,slot,label,disabled=false,alternative) {
 return '<button type="button" class="tab-button'+(action.startsWith("remove")?' register-delete':'')+
  '" data-register-disc-action="'+action+'" data-register-disc-slot="'+slot+'"'+
  (alternative===undefined?'':' data-register-disc-alternative="'+alternative+'"')+
  registerDiscDisabled(disabled)+'>'+cEscape(label)+'</button>';
}

function registerDiscField(field,slot,alternative) {
 return ' data-register-disc-field="'+field+'" data-register-disc-slot="'+slot+'"'+
  (alternative===undefined?'':' data-register-disc-alternative="'+alternative+'"');
}

function registerDiscInput(label,field,slot,value,placeholder="",alternative) {
 return '<label><span>'+cEscape(label)+'</span><input type="text"'+registerDiscField(field,slot,alternative)+
  ' value="'+escapeAttr(value??"")+'"'+(placeholder?' placeholder="'+escapeAttr(placeholder)+'"':'')+
  registerDiscDisabled()+'></label>';
}

function registerDiscSelect(label,field,slot,options,alternative) {
 return '<label><span>'+cEscape(label)+'</span><select'+registerDiscField(field,slot,alternative)+
  registerDiscDisabled()+'>'+options+'</select></label>';
}

function registerDiscOption(value,label,current,disabled=false) {
 return '<option value="'+escapeAttr(value)+'"'+(value===current?' selected':'')+
  (disabled?' disabled':'')+'>'+cEscape(label)+'</option>';
}

// Keep the chosen boot disc when changing position numbers or ordering.
function registerDiscNumberSlots(set,start,bootSlot) {
 set.discs.forEach((slot,index)=>{slot.number=start+index;});
 if (set.discs.includes(bootSlot)) set.boot=bootSlot.number;
 else delete set.boot;
}

function registerDiscAction(index,action,slotIndex=-1,alternativeIndex) {
 const release=catalogRegister.releases[index];
 if (catalogInline.saving||!release||release.deleted) return;
 const set=release.fields.disc_set;
 let focus='[data-register-disc-action="add"]';
 if (action==="create") {
  if (set||registerDiscSetBlocker(release)) return;
  release.fields.disc_set={discs:[{number:1,disc:""}]};
  focus='[data-register-disc-field="disc"]';
 } else if (!set) return;
 else if (action==="remove-set") {
  delete release.fields.disc_set;
  focus='[data-register-disc-action="create"]';
 } else if (action==="add") {
  if (set.discs.length>=32) return;
  const number=(set.discs.at(-1)?.number??0)+1;
  focus='[data-register-disc-field="disc"][data-register-disc-slot="'+set.discs.length+'"]';
  set.discs.push({number,disc:""});
 } else {
  const slot=set.discs[slotIndex];
  if (!slot) return;
  if (action==="add-alternative") {
   slot.alternatives??=[];
   focus='[data-register-disc-field="alternative"][data-register-disc-slot="'+slotIndex+'"][data-register-disc-alternative="'+slot.alternatives.length+'"]';
   slot.alternatives.push("");
  } else if (action==="remove-alternative") {
   if (!Number.isInteger(alternativeIndex)||alternativeIndex<0||alternativeIndex>=(slot.alternatives?.length||0)) return;
   slot.alternatives.splice(alternativeIndex,1);
   if (!slot.alternatives.length) delete slot.alternatives;
   focus='[data-register-disc-action="add-alternative"][data-register-disc-slot="'+slotIndex+'"]';
  } else {
   const bootSlot=set.discs.find(item=>item.number===set.boot), start=set.discs[0].number;
   if (action==="remove") {
    if (set.discs.length<=1) return;
    set.discs.splice(slotIndex,1);
   } else if (action==="up"||action==="down") {
    const destination=slotIndex+(action==="up"?-1:1);
    if (!set.discs[destination]) return;
    [set.discs[slotIndex],set.discs[destination]]=[set.discs[destination],slot];
    focus='[data-register-disc-field="disc"][data-register-disc-slot="'+destination+'"]';
   } else return;
   registerDiscNumberSlots(set,start,bootSlot);
  }
 }
 catalogRegisterChanged();
 registerDiscRerender(index,focus);
}

function registerDiscRerender(index,selector) {
 catalogInlineRender();
 document.querySelector?.('[data-register-disc-set="'+index+'"] '+selector)?.focus?.();
}

function registerDiscChange(index,slotIndex,field,value,alternativeIndex) {
 const release=catalogRegister.releases[index], set=release?.fields.disc_set;
 if (catalogInline.saving||!set||release.deleted) return;
 const slot=set.discs[slotIndex];
 let focus="";
 if (field==="start") {
  if (![0,1,"0","1"].includes(value)) return;
  const bootSlot=set.discs.find(item=>item.number===set.boot);
  registerDiscNumberSlots(set,Number(value),bootSlot);
  focus='[data-register-disc-field="start"]';
 } else if (field==="boot") {
  if (value==="") delete set.boot;
  else if (set.discs.some(item=>String(item.number)===String(value)&&!item.optional)) set.boot=Number(value);
  else return;
 } else if (!slot) return;
 else if (field==="optional") {
  if (value) {
   if (!slot.optional&&set.discs.filter(item=>!item.optional).length===1) return;
   slot.optional=true;
   if (set.boot===slot.number) delete set.boot;
  } else delete slot.optional;
  focus='[data-register-disc-field="optional"][data-register-disc-slot="'+slotIndex+'"]';
 } else if (field==="alternative") {
  if (!Number.isInteger(alternativeIndex)||alternativeIndex<0||alternativeIndex>=(slot.alternatives?.length||0)) return;
  slot.alternatives[alternativeIndex]=value;
 } else if (["disc","card","role","label"].includes(field)) {
  if (field==="disc"||value!=="") slot[field]=value;
  else delete slot[field];
 } else return;
 catalogRegisterChanged();
 if (focus) registerDiscRerender(index,focus);
}

function bindRegisterDiscSets() {
 document.querySelectorAll("[data-register-disc-set]").forEach(section=>{
  const index=Number(section.dataset.registerDiscSet);
  section.addEventListener("click",event=>{
   const button=event.target.closest("[data-register-disc-action]");
   if (!button||button.disabled) return;
   const data=button.dataset;
   registerDiscAction(index,data.registerDiscAction,Number(data.registerDiscSlot),Number(data.registerDiscAlternative));
  });
  const update=event=>{
   const input=event.target, data=input.dataset;
   if (!data.registerDiscField) return;
   const usesChange=input.tagName==="SELECT"||input.type==="checkbox";
   if (event.type!==(usesChange?"change":"input")) return;
   const slotIndex=Number(data.registerDiscSlot), field=data.registerDiscField;
   const slot=catalogRegister.releases[index].fields.disc_set?.discs[slotIndex];
   const wasCompanion=!!slot?.card;
   registerDiscChange(index,slotIndex,field,input.type==="checkbox"?input.checked:input.value,Number(data.registerDiscAlternative));
   // Update the reference controls in place so typing a folder keeps focus.
   if (field==="card"&&slot&&wasCompanion!==!!slot.card) {
    section.querySelector('[data-register-disc-preferred="'+slotIndex+'"]').innerHTML=registerDiscReference(slot,slotIndex);
    section.querySelector('[data-register-disc-alternatives="'+slotIndex+'"]').innerHTML=registerDiscAlternatives(slot,slotIndex);
   }
  };
  section.addEventListener("input",update);
  section.addEventListener("change",update);
 });
}
