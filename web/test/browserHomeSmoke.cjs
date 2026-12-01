// Test-only loopback static/UDS gateway and fresh headless Firefox profile.
// Uses synthetic rpcd credentials; never install this gateway in a device package.
const http=require('node:http'),fs=require('node:fs'),path=require('node:path'),os=require('node:os'),{spawn}=require('node:child_process')
const socketPath=process.argv[2],output=process.argv[3]
if(!socketPath||!output)throw Error('socket path and evidence path required')
const dist=path.resolve('dist/rust-lite'),profile=fs.mkdtempSync(path.join(os.tmpdir(),'qsr-firefox-'))
const requests=[],logs=[];let firefox,complete,timer
const finished=new Promise(resolve=>complete=resolve)
async function harness(){
 const errors=[];window.addEventListener('error',e=>{if(errors.length<8)errors.push(e.message)})
 const wait=async predicate=>{const deadline=Date.now()+20000;while(!predicate()){if(Date.now()>deadline)throw Error('DOM readiness deadline');await new Promise(r=>setTimeout(r,25))}}
 const button=(root,text)=>[...root.querySelectorAll('button')].find(b=>b.textContent.trim()===text)
 const field=name=>[...document.querySelectorAll('fieldset')].find(f=>f.querySelector('legend')?.textContent.trim()===name)
 try{
  await wait(()=>field('Layout')&&button(field('Layout'),'Save')&&field('Layout').textContent.includes('missing'))
  const layout=field('Layout'),row=layout.querySelectorAll('ol li')[1]
  button(row,'↑').click();await wait(()=>!button(layout,'Save').disabled)
  button(layout,'Save').click()
  await wait(()=>layout.textContent.includes('saved')&&!layout.textContent.includes('Unsaved changes'))
  const savedLayout=await fetch('/cgi-bin/luci/istore/home/v1/layout/').then(r=>r.json())
  if(savedLayout.result.value.rows[0].id!=='traffic')throw Error('row order was not saved through UI')
  const launcher=field('Favorites and links'),name=launcher.querySelector('input[maxlength="64"]'),url=launcher.querySelector('input[type="url"]')
  name.value='Example';name.dispatchEvent(new Event('input',{bubbles:true}))
  url.value='https://example.com/test';url.dispatchEvent(new Event('input',{bubbles:true}))
  button(launcher,'Add link').click()
  await wait(()=>[...launcher.querySelectorAll('li')].some(li=>li.textContent.includes('Example')))
  const link=[...launcher.querySelectorAll('li')].find(li=>li.textContent.includes('https://example.com/test'))
  button(link,'Pin').click();button(launcher,'Save').click()
  await wait(()=>launcher.textContent.includes('saved')&&!launcher.textContent.includes('Unsaved changes'))
  await wait(()=>[...document.querySelectorAll('a')].some(a=>a.textContent==='Example'&&a.href==='https://example.com/test'))
  const savedLauncher=await fetch('/cgi-bin/luci/istore/home/v1/launcher/').then(r=>r.json())
  const custom=savedLauncher.result.value.links.find(l=>l.name==='Example')
  if(!custom||!savedLauncher.result.value.favorites.includes(custom.id))throw Error('custom favorite not persisted')
  await fetch('/__test/result',{method:'POST',body:JSON.stringify({passed:true,checks:['DOM row reorder/save','link add/pin/save','persisted favorite display'],errors})})
 }catch(error){
  await fetch('/__test/result',{method:'POST',body:JSON.stringify({passed:false,error:String(error),errors,text:document.body.innerText.slice(0,3000)})})
 }
}
const script='('+harness.toString()+')()'
const server=http.createServer((req,res)=>{
 const url=new URL(req.url,'http://localhost')
 if(requests.length<256)requests.push({method:req.method,path:url.pathname})
 if(url.pathname==='/__test/result'){
  let data='';req.on('data',chunk=>{data+=chunk;if(data.length>8192)req.destroy()})
  req.on('end',()=>{try{complete(JSON.parse(data))}catch(error){complete({passed:false,error:String(error)})}res.end('ok')});return
 }
 if(url.pathname.startsWith('/cgi-bin/luci/istore/')){
  const proxy=http.request({socketPath,path:req.url,method:req.method,headers:{...req.headers,'x-forwarded-sid':'aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa','x-forwarded-token':'fixture-token'}},upstream=>{res.writeHead(upstream.statusCode,upstream.headers);upstream.pipe(res)})
  proxy.on('error',error=>{res.writeHead(502);res.end(String(error))});req.pipe(proxy);return
 }
 if(url.pathname==='/cgi-bin/luci/admin/quickstart'){
  let html=fs.readFileSync(path.join(dist,'index.html'),'utf8')
  html=html.replace('<head>','<head><script>window.vue_lang="en";window.vue_base="/cgi-bin/luci/admin/quickstart";</script>')
  html=html.replace('</body>','<script type="module">'+script+'</script></body>')
  res.setHeader('Content-Type','text/html');res.end(html);return
 }
 const target=path.resolve(dist,'.'+url.pathname)
 if(!target.startsWith(dist+path.sep)||!url.pathname.startsWith('/luci-static/quickstart/')||!fs.existsSync(target)){res.writeHead(404);res.end();return}
 res.setHeader('Content-Type',target.endsWith('.js')?'application/javascript':target.endsWith('.css')?'text/css':'application/octet-stream');fs.createReadStream(target).pipe(res)
})
;(async()=>{
 try{
  await new Promise(resolve=>server.listen(0,'127.0.0.1',resolve))
  const url='http://127.0.0.1:'+server.address().port+'/cgi-bin/luci/admin/quickstart'
  firefox=spawn('/bin/firefox',['--headless','--no-remote','--profile',profile,url],{detached:true,env:{...process.env,MOZ_HEADLESS:'1'},stdio:['ignore','pipe','pipe']})
  for(const stream of [firefox.stdout,firefox.stderr])stream.on('data',chunk=>{if(logs.join('').length<8192)logs.push(chunk.toString())})
  firefox.on('error',error=>complete({passed:false,error:String(error)}))
  timer=setTimeout(()=>complete({passed:false,error:'browser deadline'}),30000)
  const result=await finished;clearTimeout(timer)
  result.requests=requests;result.environment='fresh headless Firefox, loopback test gateway, Rust UDS, synthetic rpcd fixtures'
  result.logs=logs.join('').slice(0,8192)
  if(requests.some(r=>/\/(raid|docker|dhns|lvm|sandbox)\//.test(r.path))){result.passed=false;result.error='unsupported business request'}
  fs.mkdirSync(path.dirname(output),{recursive:true});fs.writeFileSync(output,JSON.stringify(result,null,2)+'\n')
  console.log(result.passed?'PASS browser DOM edit/save/favorites':'FAIL browser: '+result.error)
  if(!result.passed)process.exitCode=1
 }finally{
  clearTimeout(timer)
  if(firefox&&firefox.exitCode===null&&firefox.signalCode===null){
   const exited=new Promise(resolve=>firefox.once('close',resolve))
   firefox.kill('SIGTERM')
   let killTimer=setTimeout(()=>{if(firefox.exitCode===null&&firefox.signalCode===null){try{process.kill(-firefox.pid,'SIGKILL')}catch{}}},5000)
   await exited;clearTimeout(killTimer)
  }
  await new Promise(resolve=>{server.close(resolve);server.closeAllConnections()})
  fs.rmSync(profile,{recursive:true,force:true})
 }
})().catch(error=>{console.error(error);process.exitCode=1})
