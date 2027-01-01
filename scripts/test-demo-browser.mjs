// Optional local qualification with an already installed Chrome and Node.
// The server exposes only the four allowlisted static demo files.
import { createServer } from 'node:http';
import { spawn } from 'node:child_process';
import { mkdtemp, readFile, writeFile, rm, readdir } from 'node:fs/promises';
import { tmpdir } from 'node:os';
import path from 'node:path';
import assert from 'node:assert/strict';

const [chrome, evidence] = process.argv.slice(2);
if (!chrome || !evidence) throw new Error('usage: node scripts/test-demo-browser.mjs CHROME EVIDENCE_DIRECTORY');
const site=path.resolve('site');
const allowed=new Map([['index.html','text/html'],['style.css','text/css'],['demo.js','text/javascript'],['cases.js','text/javascript']]);
assert.deepEqual((await readdir(site)).sort(),[...allowed.keys()].sort());
const server=createServer(async(req,res)=>{
 const name=req.url==='/'?'index.html':req.url.slice(1);
 if(name==='favicon.ico'){res.writeHead(204);res.end();return;}
 if(!allowed.has(name)){res.writeHead(404);res.end();return;}
 try{res.writeHead(200,{'Content-Type':allowed.get(name),'Cache-Control':'no-store'});res.end(await readFile(path.join(site,name)));}catch{res.writeHead(500);res.end();}
});
await new Promise(resolve=>server.listen(0,'127.0.0.1',resolve));
const url=`http://127.0.0.1:${server.address().port}/`;
const profile=await mkdtemp(path.join(tmpdir(),'stratum-chrome-'));
const browser=spawn(chrome,['--headless=new','--disable-gpu','--no-first-run','--no-default-browser-check','--disable-background-networking','--disable-component-update','--disable-sync','--remote-debugging-port=0',`--user-data-dir=${profile}`,'about:blank'],{stdio:'ignore'});
let socket;
const pause=ms=>new Promise(r=>setTimeout(r,ms));
try {
 let port;
 for(let i=0;i<100;i++){try{port=Number((await readFile(path.join(profile,'DevToolsActivePort'),'utf8')).split('\n')[0]);if(port)break;}catch{} await pause(100);}
 assert(port,'Chrome DevTools port not available');
 const targets=await (await fetch(`http://127.0.0.1:${port}/json/list`)).json();
 const target=targets.find(x=>x.type==='page');assert(target);
 socket=new WebSocket(target.webSocketDebuggerUrl);await new Promise((resolve,reject)=>{socket.addEventListener('open',resolve,{once:true});socket.addEventListener('error',reject,{once:true});});
 let next=0;const pending=new Map(),exceptions=[];
 socket.addEventListener('message',ev=>{const msg=JSON.parse(ev.data);if(msg.id){const p=pending.get(msg.id);pending.delete(msg.id);if(p){if(msg.error)p.reject(new Error(msg.error.message));else p.resolve(msg.result);}}else if(msg.method==='Runtime.exceptionThrown'||(msg.method==='Log.entryAdded'&&msg.params.entry.level==='error'))exceptions.push(msg.params);});
 const cdp=(method,params={})=>new Promise((resolve,reject)=>{const id=++next;pending.set(id,{resolve,reject});socket.send(JSON.stringify({id,method,params}));});
 const evaluate=async expression=>{const r=await cdp('Runtime.evaluate',{expression,returnByValue:true,awaitPromise:true});if(r.exceptionDetails)throw new Error('browser expression failed');return r.result.value;};
 await cdp('Runtime.enable');await cdp('Log.enable');await cdp('Page.enable');await cdp('Page.bringToFront');await cdp('Emulation.setFocusEmulationEnabled',{enabled:true}).catch(()=>{});
 await cdp('Page.navigate',{url});
 for(let i=0;i<100;i++){if(await evaluate('document.readyState === "complete" && !!document.querySelector("[data-case]")'))break;await pause(50);}
 assert.equal(await evaluate('document.querySelectorAll("[data-case]").length'),5);
 for(const size of [{width:1280,height:900},{width:375,height:812},{width:320,height:720}]){
  await cdp('Emulation.setDeviceMetricsOverride',{...size,deviceScaleFactor:1,mobile:false});
  assert(await evaluate('document.documentElement.scrollWidth <= innerWidth'),'page horizontal overflow');
  for(const [id,expected,code] of [['scale','Allowed',0],['logging','Denied',1],['sensitive','Denied',1],['schema','Incomplete / error',2],['same','Allowed',0]]){
   await evaluate(`document.querySelector('[data-case="${id}"]').click()`);
   assert.equal(await evaluate('document.getElementById("status").textContent'),`${expected} · exit ${code}`);
   await evaluate('document.querySelector(\'[data-view="json"]\').click()');
   const shown=await evaluate('document.getElementById("output").textContent');
   if(code===2)assert.equal(shown,'(empty stdout)');else assert.equal(JSON.parse(shown).status,code===0?'allowed':'denied');
   await evaluate('document.querySelector(\'[data-view="markdown"]\').click()');
   assert(await evaluate('document.getElementById("output").textContent.includes("Configuration review")'));
   assert(await evaluate('document.documentElement.scrollWidth <= innerWidth'));
  }
  await evaluate('document.querySelector(\'[data-case="logging"]\').focus()');
  assert.equal(await evaluate('document.activeElement.dataset.case'),'logging');
  await cdp('Input.dispatchKeyEvent',{type:'rawKeyDown',key:' ',code:'Space',windowsVirtualKeyCode:32,nativeVirtualKeyCode:32});
  await cdp('Input.dispatchKeyEvent',{type:'keyUp',key:' ',code:'Space',windowsVirtualKeyCode:32,nativeVirtualKeyCode:32});
  await pause(80);
  assert.equal(await evaluate('document.querySelector(\'[aria-pressed="true"][data-case]\').dataset.case'),'logging');
  await evaluate('document.getElementById("output").textContent = "/"+"longpointer".repeat(400)');
  assert(await evaluate('document.documentElement.scrollWidth <= innerWidth'));
  await evaluate('document.querySelector(\'[data-view="explanation"]\').click()');
  await evaluate('document.querySelector(\'[data-case="scale"]\').click()');
  const png=await cdp('Page.captureScreenshot',{format:'png'});await writeFile(path.join(evidence,`demo-${size.width}.png`),Buffer.from(png.data,'base64'));
  console.log(`PASS viewport ${size.width}x${size.height}: cases, all views, keyboard, long pointer and overflow`);
 }
 await cdp('Browser.grantPermissions',{permissions:['clipboardReadWrite','clipboardSanitizedWrite'],origin:new URL(url).origin}).catch(()=>{});
 await evaluate('document.getElementById("copy-command").click()');
 for(let i=0;i<40;i++){if(await evaluate('document.getElementById("copy-status").textContent.length > 0'))break;await pause(50);}
 const copy=await evaluate('document.getElementById("copy-status").textContent');assert(/copied|selected/.test(copy));
 if(copy.includes('copied')){const text=await evaluate('navigator.clipboard.readText()');assert.equal(text,await evaluate('document.getElementById("command").textContent'));}else assert.equal(await evaluate('getSelection().toString()'),await evaluate('document.getElementById("command").textContent'));
 console.log('PASS copy behavior:',copy);
 const contrast=await evaluate(`(() => {const rgb=s=>s.match(/\\d+/g).slice(0,3).map(x=>Number(x)/255); const l=x=>x.map(c=>c<=.04045?c/12.92:((c+.055)/1.055)**2.4).reduce((a,c,i)=>a+c*[.2126,.7152,.0722][i],0);const ratio=(a,b)=>(Math.max(a,b)+.05)/(Math.min(a,b)+.05);return ['status','output'].map(id=>{let s=getComputedStyle(document.getElementById(id));return ratio(l(rgb(s.color)),l(rgb(s.backgroundColor)));});})()`);
 assert(contrast.every(x=>x>=4.5));console.log('PASS visible status/code contrast',contrast);
 const links=await evaluate('Array.from(document.querySelectorAll("nav a")).every(a=>document.querySelector(a.getAttribute("href")))');assert(links);
 await cdp('Emulation.setScriptExecutionDisabled',{value:true});await cdp('Page.navigate',{url});await pause(200);
 const fallback=await evaluate('document.querySelector("noscript")?.textContent.includes("recorded allowed example") && document.getElementById("output").textContent.includes("allowed changes=1")');assert(fallback);
 assert.equal(exceptions.length,0,JSON.stringify(exceptions));console.log('PASS relative links, no-script fallback, zero observed console errors');
} finally {
 socket?.close();browser.kill();await new Promise(resolve=>{if(browser.exitCode!==null||browser.signalCode!==null)resolve();else browser.once('exit',resolve);});server.close();await rm(profile,{recursive:true,force:true});
}
