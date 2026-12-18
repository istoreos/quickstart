const test=require('node:test'),assert=require('node:assert/strict'),http=require('node:http');
const {chromium}=require('/config/playwright-runner/node_modules/playwright');
const {captureReadJSON}=require('./storage-ui-response-capture.cjs');
const executablePath='/config/.cache/ms-playwright/chromium_headless_shell-1200/chrome-headless-shell-linux64/chrome-headless-shell';
const result={result:{name:'luci-app-linkease',status:'installed'}};
test('package state capture survives the requesting document and preserves legacy response bytes',async()=>{
 const server=http.createServer((req,res)=>{
  if(req.url==='/check'){res.setHeader('Content-Type','application/json');res.end(JSON.stringify(result));return}
  res.setHeader('Content-Type','text/html');res.end(req.url==='/next'?'<h1>file destination</h1>':`<button onclick="fetch('/check',{method:'POST'}).then(r=>r.json()).then(()=>location.href='/next')">open files</button>`);
 });
 await new Promise(resolve=>server.listen(0,'127.0.0.1',resolve));
 const browser=await chromium.launch({executablePath,args:['--no-sandbox']});
 try{
  const page=await browser.newPage(),base='http://127.0.0.1:'+server.address().port;
  let captured;
  await page.route('**/check',route=>captureReadJSON(route,value=>{captured=value}));
  await page.goto(base);const pending=page.waitForResponse(r=>r.url()===base+'/check');
  await page.getByRole('button',{name:'open files'}).click();const response=await pending;
  await page.waitForURL(base+'/next');assert.equal(await page.locator('h1').innerText(),'file destination');
  await page.close();
  // Force disposal as a deterministic control for the previously captured CDP error.
  await assert.rejects(()=>response.json(),/closed|No resource|not available/i);
  assert.deepEqual(captured,{status:200,body:result});
  assert.equal(Object.hasOwn(captured.body,'success'),false,'do not rewrite legacy response shape');
 }finally{await browser.close();await new Promise(resolve=>server.close(resolve))}
});
