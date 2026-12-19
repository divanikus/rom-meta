// No browser/build dependencies: exercise the shipped script with controlled
// fetch timing, so stale responses and a slow summary pass are reproducible.
const {test} = require('node:test');
const assert = require('node:assert/strict');
const {readFileSync} = require('node:fs');
const vm = require('node:vm');
const html = readFileSync(require('node:path').join(__dirname, 'static/index.html'), 'utf8');
const script = html.match(/<script>([\s\S]*)<\/script>/)[1].replace(/\s+loadPlatforms\(\);\s*$/, '');

function browser(fetch, withEditor = false) {
  const elements = new Map();
  const element = (id) => {
    if (!elements.has(id)) elements.set(id, {
      value: '', checked: false, textContent: '', innerHTML: '', scrollTop: 0,
      listeners: {}, addEventListener(name, handler) { this.listeners[name] = handler; }, querySelectorAll() { return []; },
      attributes: {}, setAttribute(name, value) { this.attributes[name] = value; },
      focus() {}, click() { this.clicked = true; }, replaceChildren() {},
      classList: {toggle() {}, add() {}, remove() {}}
    });
    return elements.get(id);
  };
  const context = vm.createContext({
    fetch, AbortController, URLSearchParams, Map, console, TextDecoder, Blob,
    URL: {createObjectURL: () => "blob:test-profile", revokeObjectURL() {}},
    document: {getElementById: element, addEventListener() {}, querySelectorAll() {return [];}}
  });
  vm.runInContext(script, context);
  if (withEditor) {
    context.MutationObserver = class { observe() {} };
    context.window = {confirm: () => true};
    for (const names of [['catalog-disc-set.js','catalog-register.js'],['catalog-fold.js','catalog-edit.js']]) {
      vm.runInContext(names.map(name=>readFileSync(require('node:path').join(__dirname,'static',name),'utf8')).join('').replace(/catalogCapabilities\(\);\s*$/, ''),context);
    }
  }
  return {context, element, run: (code) => vm.runInContext(code, context)};
}
const json = (value) => ({ok: true, json: async () => value});
const tick = () => new Promise(setImmediate);
function aborted(signal) {
  return new Promise((resolve,reject) => signal.addEventListener('abort', () => reject(Object.assign(new Error('aborted'), {name:'AbortError'})), {once:true}));
}

test('first card renders before summaries finish; list rows are bounded and selection preserves them', async () => {
  const calls = [];
  const b = browser(async (path, {signal}) => {
    calls.push(path);
    if (path.includes('names=1')) return json({games:Array.from({length:2000},(_,i)=>({folder:`Game ${i}`}))});
    if (path.startsWith('/api/game?')) return json({game:{folder:'Game 0',title:'First card'}, profile:{}, source_blocks:[],local_media:[]});
    return aborted(signal);
  });
  const loading = b.run('selectPlatform("Arcade")');
  await tick();
  assert.equal(b.element('detail-title').textContent, 'First card');
  assert.equal((b.element('game-list').innerHTML.match(/data-game=/g)||[]).length, 100);
  assert.equal(calls.filter((path)=>path.startsWith('/api/games?platform=')).length, 1);
  const list = b.element('game-list').innerHTML;
  b.element('game-list').scrollTop = 280;
  await b.run('selectGame("Game 1")');
  assert.equal(b.element('game-list').innerHTML, list);
  assert.equal(b.element('game-list').scrollTop, 280);
  b.run('state.platformController.abort()');
  await loading;
});

test('Show more appends only the next matching rows and keeps scroll and selection', () => {
  const b = browser(async () => { throw Error('paging should use the existing list'); });
  const list = b.element('game-list');
  b.run('state.games=Array.from({length:405}, (_,i)=>({folder:(i%2?"Other ":"Match ")+i})); state.selectedFolder="Match 204"');
  b.element('game-search').value = 'match ';
  b.run('filterGames()');
  const first = list.innerHTML;
  list.scrollTop = 500;
  function showMore() {
    const button = {hasAttribute: name => name === 'data-more-games'};
    list.listeners.click({target:{closest:()=>button}});
    return button.outerHTML;
  }
  const next = showMore();
  assert.equal(list.innerHTML, first);
  assert.equal(list.scrollTop, 500);
  assert.equal((next.match(/data-game=/g)||[]).length,100);
  assert.match(next,/game-item active" type="button" data-game="Match 204"/);
  assert.doesNotMatch(next,/Other|data-game="Match 0"/);
  assert.match(next,/3 remaining/);
  const last = showMore();
  assert.equal((last.match(/data-game=/g)||[]).length,3);
  assert.doesNotMatch(last,/data-more-games/);
  assert.equal(b.run('state.visibleGames.length'),203);
  b.element('game-search').value='Other';
  b.run('filterGames()');
  assert.equal(b.run('state.visibleGames.length'),100);
  assert.doesNotMatch(list.innerHTML,/data-game="Match/);
});

test('summaries prioritize filtered games and update only affected rows', async () => {
  const batches = [];
  const b = browser(async path => {
    const folders = new URLSearchParams(path.split('?')[1]).getAll('game');
    batches.push(folders);
    return json({games:folders.map(folder=>({folder,summary_loaded:true,release_count:7}))});
  });
  const list = b.element('game-list');
  b.element('game-search').value='Card 099';
  b.run('state.games=Array.from({length:100},(_,i)=>({folder:"Card "+String(i).padStart(3,"0")}));filterGames()');
  const row = {dataset:{game:'Card 099'}};
  list.children = [row];
  await b.run('loadGameSummaries("Test",0,new AbortController().signal)');
  assert.equal(batches[0][0],'Card 099');
  assert.equal(batches.flat().length,100);
  assert.equal(new Set(batches.flat()).size,100);
  assert.ok(batches.every(batch=>batch.length<=32));
  assert.match(row.outerHTML,/7 releases/);
  b.element('game-search').value='';
  b.element('missing-only').checked=true;
  b.run('filterGames();state.games[0].missing_metadata=true;refreshGameRows([state.games[0]])');
  assert.match(list.innerHTML,/data-game="Card 000"/);
});

test('switching platform cancels old work and stale results cannot replace the new list', async () => {
  let oldSignal, oldResult;
  const b = browser(async (path,{signal}) => {
    if (path.includes('platform=Old')) { oldSignal=signal; return new Promise(resolve=>{oldResult=resolve;}); }
    return json({games:[]});
  });
  const oldLoad = b.run('selectPlatform("Old")');
  await b.run('selectPlatform("New")');
  assert.equal(oldSignal.aborted, true);
  oldResult(json({games:[{folder:'Stale'}]}));
  await oldLoad;
  assert.equal(b.run('state.platform'), 'New');
  assert.equal(b.run('state.games.length'), 0);
});

test('search covers undisplayed rows and missing filter excludes unknown/error summaries', () => {
  const b = browser(async()=>json({}));
  b.run('state.games = Array.from({length:2000}, (_,i)=>({folder:"Game "+i})); renderGames()');
  b.element('game-search').value='1999';
  b.run('filterGames()');
  assert.match(b.element('game-list').innerHTML, /Game 1999/);
  b.element('game-search').value=''; b.element('missing-only').checked=true;
  b.run('state.games = [{folder:"Unknown"},{folder:"Broken",summary_error:"read error"},{folder:"Missing",summary_loaded:true,missing_metadata:true}]; renderGames()');
  assert.match(b.element('game-list').innerHTML, /data-game="Missing"/);
  assert.doesNotMatch(b.element('game-list').innerHTML, /data-game="(?:Unknown|Broken)"/);
});


test('stats merges platform totals progressively without duplicate requests', async () => {
  let calls=0;
  const b=browser(async(path)=>{
    if(path==='/api/platforms') return json([{platform:'One'},{platform:'Two'}]);
    calls++;
    assert.match(path,/^\/api\/stats\?platform=/);
    return json({DataRoot:'/catalog',PlatformCount:1,GameCount:3,Platforms:[{Platform:path}],SourceCounts:[{Source:'launchbox',GameCount:3,MatchedGameCount:2}]});
  });
  await b.run('loadStats(true)');
  assert.equal(calls,2);
  assert.equal(b.run('state.stats.GameCount'),6);
  assert.equal(b.run('state.stats.SourceCounts[0].MatchedGameCount'),4);
  assert.match(b.element('stats-pane').innerHTML,/Catalog scan complete/);
});

test('leaving stats cancels the request and stale responses cannot publish totals', async () => {
  let pending,signal;
  const b=browser(async(path,options)=>{
    if(path==='/api/platforms') return json([{platform:'One'}]);
    signal=options.signal;
    return new Promise(resolve=>{pending=resolve;});
  });
  const loading=b.run('loadStats()'); await tick();
  b.run('setView("browse")');
  assert.equal(signal.aborted,true);
  pending(json({GameCount:99})); await loading;
  assert.equal(b.run('state.stats.GameCount || 0'),0);
});


test('video inventory does not fetch or decompress videos before an explicit preview', () => {
 const b=browser(async()=>json({}));
 const markup=b.run('renderMediaSection({local_media:[{type:"video",url:"/media?path=large.mp4",name:"large.mp4",kind:"video"}]})');
 assert.match(markup,/data-lightbox-src="\/media\?path=large.mp4"/);
 assert.match(markup,/Play video/);
 assert.doesNotMatch(markup,/<video|<source|preload=/);
});


test('stats streaming parses UTF-8 split across chunks and rejects incomplete/error streams', async () => {
 function stream(frames) {
  const bytes=new TextEncoder().encode(frames);let index=0;
  return {ok:true,body:{getReader(){return {async read(){if(index===bytes.length)return {done:true};return {done:false,value:bytes.slice(index,index+=1)}} ,async cancel(){}}}}};
 }
 const updates=[];
 const b=browser(async()=>stream(JSON.stringify({progress:{Stage:'reading',Item:'\u30b2\u30fc\u30e0'}})+'\n'+JSON.stringify({result:{GameCount:7}})+'\n'));
 b.context.updates=updates;
 assert.equal((await b.run('fetchStats("Example", new AbortController().signal, p=>updates.push(p))')).GameCount,7);
 assert.equal(updates[0].Item,'\u30b2\u30fc\u30e0');
 b.context.fetch=async()=>stream('{"progress":{}}\n');
 await assert.rejects(b.run('fetchStats("Example", new AbortController().signal, ()=>{})'),/before completion/);
 b.context.fetch=async()=>stream('{"error":"read failed"}\n');
 await assert.rejects(b.run('fetchStats("Example", new AbortController().signal, ()=>{})'),/read failed/);
});


test('stats defaults to the selected platform; a whole catalog scan is explicit', async () => {
 const calls=[];
 const b=browser(async(path)=>{
  if(path==='/api/platforms') return json([{platform:'One'},{platform:'Two'}]);
  calls.push(path); return json({PlatformCount:1,GameCount:3,Platforms:[],SourceCounts:[]});
 });
 b.run('state.platform="Two"'); await b.run('loadStats()');
 assert.equal(calls.length,1); assert.match(calls[0],/platform=Two/);
 assert.match(b.element('stats-pane').innerHTML,/Platform scan complete/);
});


test('empty platform and filtered-out games have distinct guidance', () => {
 const b=browser(async()=>json({}));
 b.run('state.platform=""; state.games=[]; renderGames()');
 assert.match(b.element('game-list').innerHTML,/Select a platform to browse games/);
 b.run('state.platform="Empty"; renderGames()');
 assert.match(b.element('game-list').innerHTML,/No games in this platform/);
 b.run('state.games=[{folder:"Example"}]');
 b.element('game-search').value='absent';
 b.run('renderGames()');
 assert.match(b.element('game-list').innerHTML,/No games match the filter/);
});

test('browser labels source coverage separately from resolved export metadata', () => {
 const b=browser(async()=>json({}));
 b.run('state.game={game:{folder:"Example",releases:[]},profile:{},source_blocks:[],local_media:[],has_metadata:false}; renderDetails()');
 assert.match(b.element('detail-chips').innerHTML,/no source metadata found/);
 assert.match(b.element('detail-body').innerHTML,/game-overview/);
 b.run('state.game.has_metadata=true; renderDetails()');
 assert.match(b.element('detail-chips').innerHTML,/source metadata matched/);
});


test('export mode projects only visible cards in bounded batches and keeps one policy across navigation', async () => {
  const previewCalls=[];
  const b=browser(async(path,options)=>{
    if(path==='/api/export-preview') {
      const input=JSON.parse(options.body); previewCalls.push(input);
      return json({games:input.games.map(game=>({folder:game.folder,preview:{fields:{title:{value:'Projected '+game.folder},description:{value:'Selected description',source:'local'}},media:{}}}))});
    }
    if(path.includes('names=1')) return json({games:Array.from({length:150},(_,i)=>({folder:'Card '+i}))});
    if(path.startsWith('/api/game?')) return json({game:{folder:'Card 0',title:'Stored title',platform:'New'},profile:{title:'Stored title'},source_blocks:[],local_media:[]});
    return json({games:[]});
  });
  await b.run('state.exportMode=true; state.exportSettings.language="ru"; state.platform="Old"; state.games=Array.from({length:2000},(_,i)=>({folder:"Card "+i})); renderGames()');
  for(let i=0;i<8;i++) await tick();
  assert.equal(previewCalls.reduce((sum,input)=>sum+input.games.length,0),100);
  assert.ok(previewCalls.every(input=>input.games.length<=32 && input.settings.language==='ru'));
  assert.match(b.element('game-list').innerHTML,/Projected Card 0/);
  b.element('game-search').value='Projected Card 0'; b.run('filterGames()');
  assert.match(b.element('game-list').innerHTML,/Projected Card 0/);
  b.element('game-search').value=''; b.run('filterGames()');
  await b.run('selectPlatform("New")');
  for(let i=0;i<10;i++) await tick();
  assert.ok(previewCalls.filter(input=>input.platform==='New').every(input=>input.settings.language==='ru'));
  assert.equal(b.run('state.exportSettings.language'),'ru');
  assert.match(b.element('detail-body').innerHTML,/overview-description/);
  b.run('state.exportMode=false; resetPreviews(); renderDetails()');
  assert.equal(b.element('detail-title').textContent,'Stored title');
  assert.match(b.element('detail-body').innerHTML,/game-overview/);
});

test('stale policy and edition requests cannot overwrite current export view', async () => {
  const pending=[];
  const b=browser(async(path,options)=>new Promise(resolve=>pending.push({resolve,signal:options.signal,input:JSON.parse(options.body)})));
  b.run('state.exportMode=true; state.platform="Test"; state.selectedFolder="Card"; state.game={game:{folder:"Card",releases:[{name:"USA"},{name:"Europe"}]}}');
  const old=b.run('loadDetailPreview()');
  b.run('state.edition="release:Europe"');
  const current=b.run('loadDetailPreview()');
  assert.equal(pending[0].signal.aborted,true);
  assert.equal(pending[1].input.games[0].release,'Europe');
  pending[1].resolve(json({games:[{folder:'Card',preview:{release:'Europe',fields:{title:{value:'European title'}},media:{}}}]})); await current;
  pending[0].resolve(json({games:[{folder:'Card',preview:{fields:{title:{value:'Stale title'}},media:{}}}]})); await old;
  assert.equal(b.element('detail-title').textContent,'European title');
  const obsolete=b.run('loadDetailPreview()');
  b.run('resetPreviews(); state.exportMode=false; renderDetails()');
  assert.equal(pending[2].signal.aborted,true);
  pending[2].resolve(json({games:[{preview:{fields:{title:{value:'Wrong policy'}},media:{}}}]})); await obsolete;
  assert.equal(b.run('state.detailPreview'),null);
});

test('saved profile downloads server-validated YAML and keeps paths out of the main view', async () => {
  let input;
  const b=browser(async(path,options)=>{ input=JSON.parse(options.body); return json({target:'launchbox',profile_yaml:'schema_version: 1\nselection:\n  media: {}\n',games:[]}); });
  await b.run('state.exportSettings.target="launchbox"; state.exportSettings.media="none"; saveProfile()');
  assert.equal(input.games.length,0);
  assert.equal(input.settings.media,'none');
  assert.equal(b.element('profile-download').clicked,true);
  assert.equal(b.element('profile-download').href,'blob:test-profile');
  assert.match(b.element('profile-yaml').textContent,/media: \{\}/);
  assert.match(b.element('profile-command').textContent,/--target launchbox/);
  assert.doesNotMatch(b.element('detail-body').innerHTML,/--rom-root/);
});


test('game-level export rows never display an implicit default edition', () => {
  const b=browser(async()=>json({}));
  b.run('state.exportMode=true; state.games=[{folder:"Card",default_release:"Implicit USA",previewRevision:0,preview:{fields:{title:{value:"Card"}},media:{}}}]; renderGames()');
  assert.match(b.element('game-list').innerHTML,/Game-level selection/);
  assert.doesNotMatch(b.element('game-list').innerHTML,/Implicit USA/);
});


test('explicit modes keep provider descriptions outside export preview', () => {
  const b=browser(async()=>json({}));
  b.run(`state.game={game:{folder:"Card"},profile:{description:"Stored prose"},source_blocks:[{source:"launchbox",match_count:1,profile:{descriptions:[{language:"en",text:"Unselected provider prose"}]}}],local_media:[]}; state.detailPreview={fields:{title:{value:"Card",source:"catalog"},description:{value:"Chosen prose",source:"screenscraper",language:"ru"}},media:{}}; state.exportMode=true; renderDetails()`);
  assert.match(b.element('detail-body').innerHTML,/Chosen prose/);
  assert.match(b.element('detail-body').innerHTML,/ScreenScraper/);
  assert.doesNotMatch(b.element('detail-body').innerHTML,/Unselected provider prose|Stored source evidence|data-source-index/);
  b.run('setExportMode(false)');
  assert.match(b.element('detail-body').innerHTML,/Stored prose/);
  assert.match(b.element('detail-body').innerHTML,/Unselected provider prose/);
  assert.doesNotMatch(b.element('detail-body').innerHTML,/data-detail-tab="(?:media|sources)"/);
  assert.equal(b.element('library-mode').attributes['aria-pressed'],'true');
  assert.equal(b.run('state.exportMode'),false);
  assert.doesNotMatch(html,/id="export-mode"/);
});

test('visual source chooser loads catalog defaults, reorders, disables all and resets without text input', async () => {
  const b=browser(async(path)=>{ assert.equal(path,'/api/export-options');return json({metadata_sources:['launchbox','screenscraper'],artwork_sources:['emumovies','launchbox'],video_sources:['emumovies']}); });
  await b.run('loadExportSources()');
  assert.match(b.element('export-source-controls').innerHTML,/ScreenScraper/);
  assert.doesNotMatch(html,/comma-separated override|id="export-metadata-sources"/);
  b.element('export-source-controls').listeners.click({target:{closest:()=>({dataset:{sourceCategory:'metadata_sources',sourceId:'screenscraper',sourceAction:'up'}})}});
  assert.equal(b.run('state.exportSettings.metadata_sources.join(",")'),'screenscraper,launchbox');
  b.run('changeSourcePreference("metadata_sources","screenscraper","disable"); changeSourcePreference("metadata_sources","launchbox","disable")');
  assert.equal(b.run('JSON.stringify(state.exportSettings.metadata_sources)'),'[]');
  assert.match(b.element('export-source-controls').innerHTML,/Automatic sources are off/);
  b.run('changeSourcePreference("metadata_sources",null,"reset")');
  assert.equal(b.run('Object.hasOwn(state.exportSettings,"metadata_sources")'),false);
  assert.equal(b.run('sourcePreference("metadata_sources").join(",")'),'launchbox,screenscraper');
});

test('release inspection says what changed and explains equal shared output', async () => {
  let name='Europe';
  const b=browser(async(path,options)=>{
    const input=JSON.parse(options.body).games[0];assert.equal(input.release,name);
    assert.equal(input.edition,undefined);
    return json({games:[{preview:{release:name,fields:{title:{value:'European title',source:'release'},description:{value:'Shared prose',source:'launchbox'}},media:{cover:{source_path:'cover.png'}}}}]});
  });
  b.run(`state.exportMode=true; state.selectedFolder="Card"; state.game={game:{folder:"Card",releases:[{name:"USA"},{name:"Europe"}]}}; state.detailPreview={release:"USA",fields:{title:{value:"American title",source:"release"},description:{value:"Shared prose",source:"launchbox"}},media:{cover:{source_path:"cover.png"}}}`);
  await b.run('inspectEdition("release:Europe")');
  assert.match(b.element('detail-body').innerHTML,/Updated for this release: title/);
  name='USA'; // Different edition, identical selected output.
  await b.run('inspectEdition("release:USA")');
  assert.match(b.element('detail-body').innerHTML,/unchanged under this profile/);
  assert.equal(b.element('export-edition').value,'release:USA');
  assert.match(b.element('detail-body').innerHTML,/Shared game data can be reused/);
});

test('release inspection keeps equal release keys in different editions independently selectable', async () => {
  const requests = [];
  const titles = {standard:'Standard release', deluxe:'Deluxe release'};
  const b = browser(async (path, options) => {
    assert.equal(path, '/api/export-preview');
    const input = JSON.parse(options.body).games[0];
    requests.push(input);
    return json({games:[{preview:{edition:input.edition,release:input.release,fields:{title:{value:titles[input.edition]}},media:{}}}]});
  });
  b.run(`state.exportMode=true; state.selectedFolder="Card"; state.game={game:{folder:"Card",default_edition:"standard",default_release:"retail",releases:[{edition:"standard",name:"retail"},{edition:"deluxe",name:"retail"}]}}; renderDetails()`);
  const markup = b.element('detail-body').innerHTML;
  assert.match(markup, /Default · standard \/ retail/);
  const options = [...markup.matchAll(/<option value="([^"]+)">((?:standard|deluxe) \/ retail)<\/option>/g)];
  assert.deepEqual(options.map(([, , label]) => label), ['standard / retail', 'deluxe / retail']);
  for (const [, value, label] of options) {
    const [edition] = label.split(' / ');
    const select = b.element('export-edition');
    const optionValue = value.replaceAll('&quot;', '"');
    select.value = optionValue;
    await select.listeners.change();
    assert.equal(b.element('detail-title').textContent, titles[edition]);
    assert.equal(select.value, optionValue);
  }
  assert.deepEqual(requests, [
    {folder:'Card',edition:'standard',release:'retail'},
    {folder:'Card',edition:'deluxe',release:'retail'}
  ]);
});


test('translation labels use title, language, author and version while duplicate identities remain selectable', () => {
 const b=browser(async()=>json({}));
 b.run(`state.game={game:{folder:'Card',variants:[
  {name:'translation-1111111111111111111111111111111111111111',kind:'translation',title:'Translated title',languages:['en'],group:'Test team',version:'1.1'},
  {name:'translation-2222222222222222222222222222222222222222',kind:'translation',title:'Translated title',languages:['en'],group:'Test team',version:'1.1'},
  {name:'translation-3333333333333333333333333333333333333333',kind:'translation',title:'Other translation',languages:['ru'],group:'Another team',version:'2.0'}
 ]}}; state.detailPreview={variant:state.game.game.variants[0].name};`);
 const labels=b.run('state.game.game.variants.map((v)=>variantLabel(v,state.game.game.variants))');
 assert.match(labels[0],/Translation · EN · Test team · v1.1 · Translated title · 11111111/);
 assert.notEqual(labels[0],labels[1]); assert.doesNotMatch(labels[2],/33333333/);
 const html=b.run('renderExportEdition(state.game)');
 assert.match(html,/value="variant:translation-1111111111111111111111111111111111111111"/);
 assert.match(html,/Translation · EN · Test team/);
});

test('registered and newly observed gamelists appear unchecked without knowing their names in advance', async () => {
 const b=browser(async()=>json({metadata_sources:['launchbox'],artwork_sources:['emumovies'],video_sources:['emumovies'],available_sources:['gamelist.registered'],media_roles:{}}));
 await b.run('loadExportSources()');
 assert.match(b.element('export-source-controls').innerHTML,/Imported gamelist: registered/);
 assert.doesNotMatch(b.element('export-source-controls').innerHTML,/data-source-id="gamelist.registered" checked/);
 b.run('state.games=[{folder:"Card"}]; state.platformRequestID=4');
 b.context.fetch=async()=>json({games:[{folder:'Card',sources:['gamelist.fresh'],source_stats:[{source:'gamelist.fresh'}]}]});
 await b.run('loadGameSummaries("Test",4,new AbortController().signal)');
 assert.match(b.element('export-source-controls').innerHTML,/Imported gamelist: fresh/);
 assert.equal(b.run('sourcePreference("metadata_sources").join(",")'),'launchbox');
});

test('media checkboxes preserve explicit empty selection and filter frontend-only roles on target change', () => {
 const b=browser(async()=>json({}));
 b.run(`state.sourceDefaults={media_roles:{'es-de':[{id:'cover',label:'Box front'}],launchbox:[{id:'cover',label:'Box front'},{id:'cart-front',label:'Cartridge front'}]}}; state.exportSettings.target='launchbox';state.exportSettings.media='expanded'; renderMediaControls()`);
 assert.match(b.element('export-media-roles').innerHTML,/data-media-role="cart-front" checked/);
 b.run(`state.exportSettings.media_roles=['cover','cart-front']; state.exportSettings.media='custom'`);
 b.element('export-target').value='es-de'; b.run('updateExportSettings({target:{id:"export-target"}})');
 assert.equal(b.run('state.exportSettings.media_roles.join(",")'),'cover');
 b.run(`state.exportSettings.media_roles=[]; renderMediaControls()`);
 assert.doesNotMatch(b.element('export-media-roles').innerHTML,/ checked/);
 b.element('export-media').value='cover';b.run('updateExportSettings({target:{id:"export-media"}})');
 assert.equal(b.run('state.exportSettings.media_roles'),undefined);
});

test('Raw uses server XML, escapes markup and follows edition changes without stale XML', async () => {
 const pending=[];
 const b=browser(async(path,options)=>new Promise(resolve=>pending.push({resolve,input:JSON.parse(options.body)})));
 b.run(`state.exportMode=true;state.detailTab='raw';state.platform='Test';state.selectedFolder='Card';state.game={game:{folder:'Card',releases:[{name:'USA'},{name:'Europe'}]}}`);
 const old=b.run('loadDetailPreview()'); b.run('state.edition="release:Europe"'); const current=b.run('loadDetailPreview()');
 assert.equal(pending[0].input.include_raw,true);
 pending[1].resolve(json({games:[{preview:{fields:{title:{value:'Europe'}},media:{}},raw:{xml:'<game><desc>A &amp; B</desc></game>',media_paths:{cover:'Images/Example/Box - Front/example.png'}}}]})); await current;
 assert.match(b.element('detail-body').innerHTML,/&lt;game&gt;/);assert.doesNotMatch(b.element('detail-body').innerHTML,/<game>/);
 assert.match(b.element('detail-body').innerHTML,/ROM_FILE/); assert.match(b.element('detail-body').innerHTML,/Box - Front/);
 pending[0].resolve(json({games:[{preview:{fields:{title:{value:'Old'}},media:{}},raw:{xml:'Old XML'}}]}));await old;
 assert.doesNotMatch(b.element('detail-body').innerHTML,/Old XML/);
 b.run('state.detailTab="preview";renderDetails()');assert.match(b.element('detail-body').innerHTML,/overview-description/);
});


test('artwork preference is global, refreshed and included in saved profile requests', async () => {
 const requests=[];
 const b=browser(async(path,options)=>{requests.push(JSON.parse(options.body));return json({profile_yaml:'selection: {}',games:[]});});
 b.element('export-artwork-preference').value='original';
 b.run('updateExportSettings({target:{id:"export-artwork-preference"}})');
 assert.equal(b.run('state.exportSettings.artwork_preference'),'original');
 await b.run('requestPreview([{folder:"Card"}],undefined)');
 await b.run('saveProfile()');
 assert.ok(requests.every(input=>input.settings.artwork_preference==='original'));
 b.run('state.platform="Another platform"');
 assert.equal(b.run('state.exportSettings.artwork_preference'),'original');
 b.element('export-artwork-preference').value='auto'; b.run('updateExportSettings({target:{id:"export-artwork-preference"}})');
 assert.equal(b.run('state.exportSettings.artwork_preference'),'auto');
});

test('selected media explains actual server choice, escapes details and keeps reasons out of Library', () => {
 const b=browser(async()=>json({}));
 b.run(`state.exportMode=true;state.detailPreview={media:{cover:{source_path:'media/box-front-01.jpg',source:'launchbox'}},media_reasons:{cover:{variant:'original',summary:'Original artwork is preferred to reconstructed artwork. <unsafe>',details:['Region matches the selected release: USA.','<unsafe>'],compared_with:'box-front-04.png',order:['Release region','Artwork type','Source','Format','File number']}}}`);
 const files=b.run('selectedMedia(state.detailPreview)');assert.equal(files[0].choice.variant,'original');
 const html=b.run('renderMediaSection({local_media:selectedMedia(state.detailPreview)})');
 assert.match(html,/Alternative/);assert.match(html,/Original artwork/);assert.match(html,/box-front-04.png/);assert.match(html,/&lt;unsafe&gt;/);assert.doesNotMatch(html,/<unsafe>/);
 b.run('state.exportMode=false');assert.doesNotMatch(b.run('renderMediaSection({local_media:selectedMedia(state.detailPreview)})'),/Why this file/);
 assert.equal(b.run('renderMediaReason(null)'),'');
 const single=b.run('renderMediaReason({summary:"No other usable candidate under this profile.",details:["Shared game artwork."],order:["Region","Format"]})');
 assert.match(single,/Only eligible file/);assert.doesNotMatch(single,/<details|Shared game artwork|Priority order/);
 assert.doesNotMatch(html,/Priority order|Why this file/);
});


test('main card combines overview media and sources while fingerprints and raw stay separate', () => {
 const calls=[];const b=browser(async(path)=>{calls.push(path);return json({});});
 b.run(`state.game={game:{folder:'Card',releases:[{name:'USA'}],aliases:Array.from({length:20},(_,i)=>'Alias '+i)},profile:{description:'Overview prose',developer:'Studio',genres:['Adventure'],themes:['Fantasy'],alternate_titles:[{title:'<Alternate name>',region:'Japan',language:'ja'}]},catalog_yaml:'private_catalog_field: sample',source_blocks:[{source:'launchbox',match_count:1,profile:{description:'Provider evidence'}}],local_media:[{type:'image',kind:'screenshot',name:'shot.png',url:'/media?path=shot.png'}]};renderDetails()`);
 assert.match(b.element('detail-body').innerHTML,/Overview prose/);assert.match(b.element('detail-body').innerHTML,/Studio/);
 const overview=b.element('detail-body').innerHTML;
 const facts=overview.match(/<aside class="side-panel profile-facts">([\s\S]*?)<\/aside>/)[1];
 assert.match(facts,/Studio/);assert.match(facts,/Adventure/);assert.match(facts,/Fantasy/);
 const content=overview.match(/<div class="profile-content">([\s\S]*)<\/div><\/div><\/section>/)[1];
 assert.match(content,/Overview prose/);assert.match(content,/Alternate Names/);
 assert.doesNotMatch(content,/class="fact-list"/);
 assert.ok(overview.indexOf('Alternate Names')>overview.indexOf('overview-description'));
 assert.doesNotMatch(overview,/<h3>Game details<\/h3>/);
 assert.match(overview,/&lt;Alternate name&gt;/);assert.match(overview,/Japan \/ ja/);assert.match(overview,/Alias 19/);
 assert.doesNotMatch(overview,/More game details|<Alternate name>/);
 assert.match(overview,/media-grid/);assert.match(overview,/Provider evidence/);
 assert.ok(overview.indexOf('Provider evidence')>overview.indexOf('profile-layout'));
 assert.ok(overview.indexOf('media-grid')>overview.indexOf('Provider evidence'));
 assert.doesNotMatch(overview,/private_catalog_field|data-detail-tab="(?:media|sources)"/);
 b.run('setDetailTab("raw")');assert.match(b.element('detail-body').innerHTML,/private_catalog_field/);
 assert.doesNotMatch(b.element('detail-body').innerHTML,/media-grid|Provider evidence|Overview prose/);
 b.run('setDetailTab("preview")');assert.match(b.element('detail-body').innerHTML,/media-grid/);assert.match(b.element('detail-body').innerHTML,/Provider evidence/);
 assert.equal(calls.length,0);
});

test('fingerprints load lazily, page in bounded requests and stay cached across modes', async () => {
 const calls=[];const b=browser(async(path)=>{const q=new URLSearchParams(path.split('?')[1]);calls.push(q);const offset=Number(q.get('offset'));return json({total:101,registered_total:101,fingerprints:Array.from({length:offset?1:100},(_,i)=>({name:'file'+(offset+i)+'.zip',release:'USA',size:512,sha1:'0123456789abcdef'}))});});
 b.run('state.platform="Test";state.selectedFolder="Card";state.game={game:{folder:"Card",releases:[{name:"USA"}]},profile:{}};renderDetails()');
 assert.equal(calls.length,0);b.run('setDetailTab("files")');await tick();
 assert.equal(calls.length,1);assert.equal(calls[0].get('limit'),'100');assert.match(b.element('detail-body').innerHTML,/file0.zip/);assert.match(b.element('detail-body').innerHTML,/Show more fingerprints/);
 await b.run('loadFingerprints(true)');assert.equal(calls[1].get('offset'),'100');assert.equal(b.run('state.fingerprints.fingerprints.length'),101);
 b.run('state.exportMode=true;renderDetails()');assert.match(b.element('detail-body').innerHTML,/file100.zip/);assert.equal(calls.length,2);
});

test('leaving the release editor loads fingerprints even without visiting the read-only tab first', async () => {
 const pending=[];
 const card={revision:'card-1',fields:{title:'Orbit'},profile:{},records:[],registry:{sources:[]},register:{revision:'fp-1',releases:[{name:'World',fields:{}}],fingerprints:[{index:0,fields:{release:'World',file:{name:'Orbit.bin',size:1024}}}],default_release:'World'}};
 const b=browser(async(path)=>{
  if(path.startsWith('/api/fingerprints?'))return new Promise(resolve=>pending.push(resolve));
  return json(card);
 },true);
 b.run('catalogUI.enabled=true;state.platform="Console";state.selectedFolder="Orbit";state.game={game:{folder:"Orbit",releases:[{name:"World"}]},profile:{}}');
 await b.run('catalogStartInline();');await b.run('setDetailTab("files")');
 assert.match(b.element('detail-body').innerHTML,/Orbit.bin/);
 assert.equal(pending.length,0);
 b.element('catalog-inline-cancel').listeners.click();
 assert.equal(pending.length,1);
 assert.match(b.element('detail-body').innerHTML,/Reading registered fingerprints/);
 assert.doesNotMatch(b.element('detail-body').innerHTML,/No fingerprints registered/);
 b.run('renderDetails()');assert.equal(pending.length,1);
 pending[0](json({total:1,registered_total:1,fingerprints:[{name:'Orbit.bin',release:'World',size:1024}]}));await tick();
 assert.match(b.element('detail-body').innerHTML,/Orbit.bin/);
 assert.match(b.element('detail-body').innerHTML,/1 registered/);
});

test('saved register changes refresh cached fingerprints when Done returns to the open tab', async () => {
 let saved=false,reads=0;
 const register=name=>({revision:'fp-1',releases:[{name:'World',fields:{}}],fingerprints:[{index:0,fields:{release:'World',file:{name,size:1024}}}],default_release:'World'});
 const card=()=>({revision:'card-1',fields:{title:'Orbit'},profile:{},records:[],registry:{sources:[]},register:register(saved?'Updated.bin':'Orbit.bin')});
 const game={game:{folder:'Orbit',releases:[{name:'World'}]},profile:{}};
 const b=browser(async(path)=>{
  if(path.startsWith('/api/fingerprints?')){reads++;return json({total:1,registered_total:1,fingerprints:[{name:saved?'Updated.bin':'Orbit.bin',release:'World'}]});}
  if(path==='/api/catalog/edit'){saved=true;return json({card:card()});}
  if(path.startsWith('/api/catalog/edit?'))return json(card());
  if(path.startsWith('/api/game?'))return json(game);
  return json({});
 },true);
 b.context.cardGame=game;
 b.run('catalogUI.enabled=true;state.platform="Console";state.selectedFolder="Orbit";state.game=cardGame');
 await b.run('setDetailTab("files")');await tick();assert.equal(reads,1);
 await b.run('catalogStartInline()');
 b.run('catalogRegister.fingerprints[0].fields.file.name="Updated.bin";catalogRegisterChanged()');
 await b.run('catalogSaveInline()');
 assert.equal(saved,true);assert.equal(reads,1);
 b.element('catalog-inline-cancel').listeners.click();await tick();
 assert.equal(reads,2);assert.match(b.element('detail-body').innerHTML,/Updated.bin/);
 assert.doesNotMatch(b.element('detail-body').innerHTML,/Orbit.bin|No fingerprints registered/);
});

test('unloaded, empty, filtered and failed fingerprint lists remain distinct', async () => {
 let calls=0;
 const b=browser(async()=>{calls++;return {ok:false,json:async()=>({error:'Cannot read fingerprints'})};});
 b.run('state.platform="Console";state.selectedFolder="Orbit";state.game={game:{folder:"Orbit"},profile:{}}');
 assert.doesNotMatch(b.run('renderFingerprintSection(state.game.game)'),/No fingerprints registered/);
 await b.run('setDetailTab("files")');await tick();
 assert.match(b.element('detail-body').innerHTML,/Cannot read fingerprints/);
 assert.doesNotMatch(b.element('detail-body').innerHTML,/No fingerprints registered/);
 b.run('renderDetails()');await tick();assert.equal(calls,1);
 b.run('state.fingerprintError="";state.fingerprints={total:0,registered_total:0,fingerprints:[]};renderDetails()');
 assert.match(b.element('detail-body').innerHTML,/No fingerprints registered/);
 b.run('state.fingerprints={total:0,registered_total:3,fingerprints:[]};renderDetails()');
 assert.match(b.element('detail-body').innerHTML,/No fingerprints match this filter/);
 assert.equal(calls,1);
});

test('fingerprint filters cancel stale requests and escape registered file evidence', async () => {
 const pending=[];const b=browser(async(path,options)=>new Promise(resolve=>pending.push({path,signal:options.signal,resolve})));
 b.run(`state.platform='Test';state.selectedFolder='Card';state.detailTab='files';state.game={game:{folder:'Card',variants:[{name:'translation-key',kind:'translation',title:'<Translated>',languages:['en']}]},profile:{}}`);
 const old=b.run('loadFingerprints()');b.run(`state.fingerprintEdition='variant:translation-key';state.fingerprintQuery='abc123'`);const current=b.run('loadFingerprints()');
 assert.equal(pending[0].signal.aborted,true);assert.match(pending[1].path,/variant=translation-key/);assert.match(pending[1].path,/q=abc123/);
 pending[1].resolve(json({total:1,registered_total:2,fingerprints:[{name:'<file>.zip',variant:'translation-key',size:1024,sha1:'<hash>',sha256:'abcd'}]}));await current;
 const html=b.element('detail-body').innerHTML;assert.match(html,/&lt;file&gt;/);assert.match(html,/&lt;hash&gt;/);assert.match(html,/&lt;Translated&gt;/);assert.doesNotMatch(html,/<file>|<hash>|<Translated>/);
 pending[0].resolve(json({total:1,fingerprints:[{name:'stale.zip'}]}));await old;assert.doesNotMatch(b.element('detail-body').innerHTML,/stale.zip/);
 const abandoned=b.run('loadFingerprints()');b.run('resetFingerprints();state.gameRequestID++;state.selectedFolder="Other"');assert.equal(pending[2].signal.aborted,true);pending[2].resolve(json({total:1,fingerprints:[{name:'wrong-card.zip'}]}));await abandoned;assert.equal(b.run('state.fingerprints'),null);
});


test('region priorities reorder visually, follow preview and download, and survive target changes', async () => {
 const requests=[];
 const b=browser(async(path,options)=>{requests.push(JSON.parse(options.body));return json({target:'launchbox',profile_yaml:'launchbox: {regions: [USA, Europe]}',games:[]});});
 b.run(`state.exportSettings.target='launchbox';state.sourceDefaults={regions:['USA','Europe','Japan','Korea']};renderRegionControls();changeRegionPreference('Europe','enable');changeRegionPreference('USA','enable');changeRegionPreference('USA','up')`);
 assert.equal(b.run('state.exportSettings.launchbox_regions.join(",")'),'USA,Europe');
 assert.equal(b.element('export-region-summary').textContent,'Regions: USA → Europe');
 const markup=b.element('export-region-controls').innerHTML;
 assert.ok(markup.indexOf('data-region="USA"')<markup.indexOf('data-region="Europe"'));
 assert.match(markup,/Add another region/);assert.match(markup,/Korea/);
 await b.run('requestPreview([{folder:"Card"}],undefined)');await b.run('saveProfile()');
 assert.ok(requests.every(input=>input.settings.launchbox_regions.join(',')==='USA,Europe'));
 assert.equal(b.element('profile-yaml').textContent,'launchbox: {regions: [USA, Europe]}');
 let hidden;
 b.element('export-regions').classList.toggle=(name,value)=>{hidden=value};
 b.run(`state.exportSettings.target='es-de';renderRegionControls()`);assert.equal(hidden,true);
 b.run(`state.exportSettings.target='launchbox';state.platform='Another';renderRegionControls()`);assert.equal(hidden,false);
 assert.equal(b.run('state.exportSettings.launchbox_regions.join(",")'),'USA,Europe');
 b.run(`changeRegionPreference(null,'reset')`);
 assert.equal(b.run('state.exportSettings.launchbox_regions.length'),0);
 assert.match(b.element('export-region-controls').innerHTML,/alphabetical order/);
 await b.run('saveProfile()');assert.deepEqual(requests.at(-1).settings.launchbox_regions,[]);
});

test('automatic Edition names region selection and escapes catalog release text', () => {
 const b=browser(async()=>json({}));
 b.run(`state.exportSettings.target='launchbox';state.exportSettings.launchbox_regions=['USA'];state.detailPreview={release:'Game <USA>'};state.edition=''`);
 const html=b.run(`renderExportEdition({game:{releases:[{name:'Game <USA>'},{name:'Japan'}]}})`);
 assert.match(html,/Region preference · Game &lt;USA&gt;/);assert.doesNotMatch(html,/<USA>/);
 b.run(`state.edition='release:Japan';state.detailPreview.release='Japan'`);
 assert.doesNotMatch(b.run(`renderExportEdition({game:{releases:[{name:'USA'},{name:'Japan'}]}})`),/Region preference · Japan/);
});

test('separate-tab snapshot preview sends exact YAML for cards and XML downloads',async()=>{
 const calls=[],b=browser(async(path,options)=>{calls.push(JSON.parse(options.body));return json({profile_yaml:'same',games:[]})});
 b.run('state.exportMode=true;state.previewProfileYAML="schema_version: 1\\ntitles:\\n  mode: release\\n";state.platform="Console"');
 await b.run('requestPreview([{folder:"One"}],undefined,state.exportSettings,true)');
 assert.equal(calls[0].profile_yaml,'schema_version: 1\ntitles:\n  mode: release\n');assert.equal(calls[0].include_raw,true);
 b.run('state.exportMode=false');await b.run('requestPreview([])');
 assert.equal(calls[1].profile_yaml,undefined);
});

test('statistics distinguishes platform totals, zero progress and unknown game totals',()=>{
 const b=browser(async()=>json({}));
 assert.equal(b.run('statsStageProgress({Stage:"scanning catalog",Current:1,Total:4})'),' | 1 / 4 platforms');
 assert.equal(b.run('statsStageProgress({Stage:"checking media",Current:0,Total:200})'),' | 0 / 200 games');
 assert.equal(b.run('statsStageProgress({Stage:"counting games",Current:18,Total:0})'),' | 18 games');
});
