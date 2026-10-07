import fs from 'node:fs/promises';
import assert from 'node:assert/strict';
const dir='/tmp/tide-link-261007-myf', origin='http://127.0.0.1:5173', old='http://127.0.0.1:8102';
const inventory=await (await fetch(origin+'/api/v1/projects')).json();
const project=inventory.find(p=>p.name==='repository-a01-two-1791152957');
assert(project?.uid); const other=inventory.find(p=>p.uid!==project.uid);
const params={project:project.name,namespace:project.namespace,projectUid:project.uid};
const query=new URLSearchParams({namespace:project.namespace,projectUid:project.uid});
const scopes=await (await fetch(`${origin}/api/v1/projects/${project.name}/scopes?${query}`)).json();
const dispatches=await (await fetch(`${origin}/api/v1/projects/${project.name}/dispatches?${query}`)).json();
const task=scopes.scopes.find(s=>s.uid==='b0d051ff-7d3b-4681-9131-37ae42395194');
const stage=scopes.scopes.find(s=>s.kind==='Stage');
const executor=dispatches.dispatches.find(d=>d.role==='executor'&&d.owner.uid===task.uid);
assert(executor?.pods[0]?.uid);
const version=await (await fetch('http://127.0.0.1:9444/json/version')).json();
const ws=new WebSocket(version.webSocketDebuggerUrl); await new Promise((r,j)=>{ws.onopen=r;ws.onerror=j});
let seq=0;const pending=new Map(), events={exceptions:[],consoleErrors:[],responses:[]};
ws.onmessage=({data})=>{const x=JSON.parse(data);if(x.id){const q=pending.get(x.id);pending.delete(x.id);x.error?q.reject(Error(JSON.stringify(x.error))):q.resolve(x.result)}else if(x.method==='Runtime.exceptionThrown')events.exceptions.push(x.params.exceptionDetails);else if(x.method==='Runtime.consoleAPICalled'&&x.params.type==='error')events.consoleErrors.push(x.params.args.map(a=>a.value??a.description));else if(x.method==='Network.responseReceived')events.responses.push({url:x.params.response.url,status:x.params.response.status})};
const call=(method,params={},sessionId)=>new Promise((resolve,reject)=>{const id=++seq;pending.set(id,{resolve,reject});ws.send(JSON.stringify({id,method,params,...sessionId?{sessionId}:{}}))});
const {browserContextId}=await call('Target.createBrowserContext');
const {targetId}=await call('Target.createTarget',{url:'about:blank',browserContextId});
const {sessionId}=await call('Target.attachToTarget',{targetId,flatten:true});
for(const method of ['Page.enable','Runtime.enable','Network.enable'])await call(method,{},sessionId);
const evaluate=async expression=>{const x=await call('Runtime.evaluate',{expression,returnByValue:true,awaitPromise:true},sessionId);if(x.exceptionDetails)throw Error(JSON.stringify(x.exceptionDetails));return x.result.value};
const wait=async(expression,label)=>{for(let i=0;i<100;i++){if(await evaluate(expression))return;await new Promise(r=>setTimeout(r,200))}throw Error('timed out: '+label)};
const snapshot=()=>evaluate(`({url:location.href,text:document.body.innerText,selection:document.querySelector('[aria-label="Project and namespace"]')?.value,summary:document.querySelector('.tide-run-summary')?.innerText,alert:document.querySelector('[role="alert"]')?.innerText,panes:[...document.querySelectorAll('.tide-panel header select')].map(e=>e.value),agents:document.querySelectorAll('.tide-agent-table tbody tr').length,scrollWidth:document.documentElement.scrollWidth,width:innerWidth})`);
const shot=async name=>{const x=await call('Page.captureScreenshot',{format:'png'},sessionId);await fs.writeFile(dir+'/'+name+'.png',Buffer.from(x.data,'base64'))};
const navigate=async(url,condition,label)=>{await call('Page.navigate',{url},sessionId);await wait(condition,label);await new Promise(r=>setTimeout(r,250));return snapshot()};
const url=(fields,base=origin)=>base+'/workbench?'+new URLSearchParams(fields);
const result={date:new Date().toISOString(),frontend:'2ff3fa12 production bundle; Vite preview',backend:'installed retained fd50bfe2; no rollout',browser:version.Browser,inventoryCount:inventory.length,project,other,cases:[],views:[],events};
try {
await call('Emulation.setDeviceMetricsOverride',{width:1440,height:960,deviceScaleFactor:1,mobile:false},sessionId);
const before=await navigate(url(params,old),`document.querySelectorAll('[aria-label="Project and namespace"] option').length>1`,'installed inventory');
assert(before.summary.includes('No Project selected')); assert.equal(before.agents,0); await shot('before-project-link');result.before=before;
for(const fields of [params,{project:project.name,namespace:project.namespace,layout:'review'},{project:project.name}]){
 const view=await navigate(url(fields),'document.querySelectorAll(".tide-agent-table tbody tr").length===6','resolved Project');
 const actual=new URL(view.url);assert.equal(actual.searchParams.get('projectUid'),project.uid);assert.equal(actual.searchParams.get('kind'),'Project');assert.equal(actual.searchParams.get('uid'),project.uid);assert(!view.alert);if(fields.layout)assert.equal(actual.searchParams.get('layout'),'review');result.cases.push({input:fields,view});
}
for(const [width,height] of [[1440,960],[1280,800],[390,844]]){
 await call('Emulation.setDeviceMetricsOverride',{width,height,deviceScaleFactor:1,mobile:width===390},sessionId);await new Promise(r=>setTimeout(r,350));const view=await snapshot();assert.equal(view.width,view.scrollWidth);assert.equal(view.agents,6);await shot('after-project-'+width);result.views.push({type:'resolved',height,...view});
}
for(const [fields,message] of [[{...params,projectUid:'stale-run'},'UID does not match'],[{...params,container:'subagent'},'invalid resource/dispatch'],[{...params,kind:'Task'},'invalid resource/dispatch']]){
 const view=await navigate(url(fields),'!!document.querySelector("[role=alert]")','invalid link');assert(view.alert.includes(message));assert(view.summary.includes('No Project selected'));assert.equal(view.selection,'');assert.equal(view.agents,0);result.cases.push({input:fields,view});
 for(const [width,height] of [[1440,960],[1280,800],[390,844]]){await call('Emulation.setDeviceMetricsOverride',{width,height,deviceScaleFactor:1,mobile:width===390},sessionId);await new Promise(r=>setTimeout(r,150));const error=await snapshot();assert.equal(error.width,error.scrollWidth);if(fields.projectUid==='stale-run'){await shot('stale-link-'+width);result.views.push({type:'stale',height,...error})}}
}
await call('Emulation.setDeviceMetricsOverride',{width:1440,height:960,deviceScaleFactor:1,mobile:false},sessionId);
for(const resource of [stage,task]){
 const fields={...params,kind:resource.kind,resource:resource.name,uid:resource.uid}; const view=await navigate(url(fields),`document.querySelectorAll('.tide-agent-table tbody tr').length===${resource.kind==='Task'?2:6}`,'exact scope');assert.equal(new URL(view.url).searchParams.get('uid'),resource.uid);assert(!view.alert);result.cases.push({input:fields,view});
}
const dispatch={...params,kind:'Task',resource:task.name,uid:task.uid,job:executor.name,jobUid:executor.uid,pod:executor.pods[0].name,podUid:executor.pods[0].uid,container:'worktree-checkout'};
const dispatchView=await navigate(url(dispatch),'document.querySelector(".tide-log-console")?.innerText.includes("Ended")','exact dispatch');assert.equal(new URL(dispatchView.url).searchParams.get('podUid'),executor.pods[0].uid);assert(dispatchView.text.includes('worktree-checkout'));assert(dispatchView.text.includes('tide-push: task-attempt-checkout'));assert(!dispatchView.alert);await shot('exact-dispatch');result.cases.push({input:dispatch,view:dispatchView});
await navigate(url({...params,layout:'review'}),'document.querySelectorAll(".tide-agent-table tbody tr").length===6','history initial');
const historyLength=await evaluate('history.length');
await evaluate(`document.querySelector('[aria-label="Pin explorer scope"]').click();document.querySelector('[aria-label="Column 1 width"]').dispatchEvent(new KeyboardEvent('keydown',{key:'ArrowRight',bubbles:true}));`);
const beforeNavigation=await evaluate(`({style:document.querySelector('.tide-dock').getAttribute('style'),layout:localStorage.getItem('tide.workbench.layout.v1'),pin:document.querySelector('[aria-label="Unpin explorer scope"]').innerText})`);
await evaluate(`(()=>{const e=document.querySelector('[aria-label="Search scopes"]');Object.getOwnPropertyDescriptor(HTMLInputElement.prototype,'value').set.call(e,${JSON.stringify(project.name)});e.dispatchEvent(new Event('input',{bubbles:true}));e.dispatchEvent(new Event('change',{bubbles:true}));const p=document.querySelector('[aria-label="Project and namespace"]');p.value=${JSON.stringify(JSON.stringify([other.namespace,other.uid]))};p.dispatchEvent(new Event('change',{bubbles:true}));})()`);
await wait(`new URL(location.href).searchParams.get('projectUid')===${JSON.stringify(other.uid)}`,'Project switch');
assert.equal(await evaluate('history.length'),historyLength+1);
await evaluate('history.back()');await wait(`new URL(location.href).searchParams.get('projectUid')===${JSON.stringify(project.uid)}&&document.querySelector('.tide-run-summary')?.innerText.includes(${JSON.stringify(project.name)})`,'Back');
const restored=await evaluate(`({style:document.querySelector('.tide-dock').getAttribute('style'),layout:localStorage.getItem('tide.workbench.layout.v1'),pin:document.querySelector('[aria-label="Unpin explorer scope"]').innerText,search:document.querySelector('[aria-label="Search scopes"]').value,url:location.href})`);assert.equal(restored.style,beforeNavigation.style);assert.equal(restored.layout,beforeNavigation.layout);assert.equal(restored.pin,beforeNavigation.pin);assert.equal(restored.search,project.name);assert.equal(new URL(restored.url).searchParams.get('layout'),'review');
await wait('document.querySelectorAll(".tide-agent-table tbody tr").length===6','Back dispatch inventory');await wait(`document.querySelector('#pane-0 .tide-panel__body')?.innerText.includes(${JSON.stringify(project.name)})`,'pinned content');await shot('back-preserves-pin-layout');await evaluate('history.forward()');await wait(`new URL(location.href).searchParams.get('projectUid')===${JSON.stringify(other.uid)}`,'Forward');assert.equal(await evaluate(`document.querySelector('[aria-label="Unpin explorer scope"]').innerText`),beforeNavigation.pin);assert(await evaluate(`document.querySelector('#pane-0 .tide-panel__body')?.innerText.includes(${JSON.stringify(project.name)})`));await shot('forward-retains-pinned-run');
result.history={beforeNavigation,restored,historyLength,forwardUID:other.uid};
assert.equal(events.exceptions.length,0);assert.equal(events.consoleErrors.length,0);assert.equal(events.responses.filter(r=>r.status>=400&&new URL(r.url).pathname.startsWith('/api/')).length,0);
result.pass=true;
}catch(e){result.pass=false;result.failure=String(e);await shot('failure');throw e}finally{await fs.writeFile(dir+'/browser-private.json',JSON.stringify(result,null,2));await call('Target.disposeBrowserContext',{browserContextId});ws.close();console.log(JSON.stringify({pass:result.pass,failure:result.failure,cases:result.cases.length,views:result.views.length,exceptions:events.exceptions.length,consoleErrors:events.consoleErrors.length,httpErrors:events.responses.filter(r=>r.status>=400).length}))}
