// Test-only loopback static/UDS gateway and fresh headless Firefox profile.
// Uses synthetic rpcd credentials; never install this gateway in a device package.
const http=require('node:http'),fs=require('node:fs'),path=require('node:path'),os=require('node:os'),{spawn}=require('node:child_process')
const socketPath=process.argv[2],output=process.argv[3]
const mode=process.argv[4]||'home'
if(!socketPath||!output)throw Error('socket path and evidence path required')
const dist=path.resolve('dist/rust-lite'),profile=fs.mkdtempSync(path.join(os.tmpdir(),'qsr-firefox-'))
const requests=[],logs=[];let firefox,complete,timer
const finished=new Promise(resolve=>complete=resolve)
async function harness(){
 const errors=[];window.addEventListener('error',e=>{if(errors.length<8)errors.push(e.message)})
 const wait=async predicate=>{const deadline=Date.now()+20000;while(!predicate()){if(Date.now()>deadline)throw Error('DOM readiness deadline');await new Promise(r=>setTimeout(r,25))}}
 const button=(root,text)=>[...(root?.querySelectorAll('button')||[])].find(b=>b.textContent.trim()===text)
 const field=name=>[...document.querySelectorAll('fieldset')].find(f=>f.querySelector('legend')?.textContent.trim()===name)
 try{
  if(window.__manufacturersTest){
    await wait(()=>document.querySelector('#devices-title')?.parentElement.innerText.includes('Final48'))
    const devices=document.querySelector('#devices-title').parentElement
    if(!devices.innerText.includes('Manufacturer'))throw Error('missing manufacturer column')
    if(!devices.innerText.includes('manufacturer-probe'))throw Error('missing observed device')
    const value=await fetch('/cgi-bin/luci/istore/devices/observed/').then(r=>r.json())
    if(value.result.manufacturers.state!=='available'||value.result.manufacturers.records!==7)throw Error('incomplete manufacturer lookup')
    await fetch('/__test/result',{method:'POST',body:JSON.stringify({passed:true,checks:['real UDS device collector','full synthetic database longest prefix','manufacturer column in observed device row'],errors})});return
  }else if(window.__systemTest){
    const checks=[]
    await wait(()=>document.querySelector('section form select'))
    const root=()=>document.querySelector('section'),select=()=>root().querySelector('select')
    const choose=async action=>{select().value=action;select().dispatchEvent(new Event('change',{bubbles:true}));await new Promise(r=>setTimeout(r,20))}
    const set=(input,value)=>{input.value=value;input.dispatchEvent(new Event('input',{bubbles:true}))}
    const confirm=async()=>{const input=root().querySelector('input[type=checkbox]');input.checked=true;input.dispatchEvent(new Event('change',{bubbles:true}));await new Promise(r=>setTimeout(r,20))}
    await choose('password');const passwords=root().querySelectorAll('input[type=password]');set(passwords[0],'browser-system-password');set(passwords[1],'browser-system-password');await confirm();button(root(),'Change administrator password').click();await new Promise(r=>setTimeout(r,20))
    await wait(()=>root().innerText.includes('Completed.'))
    if([...root().querySelectorAll('input[type=password]')].some(input=>input.value))throw Error('password remained in form')
    checks.push('administrator password submitted once and form cleared')
    await choose('modules');await wait(()=>root().querySelector('textarea')&&!root().querySelector('textarea').disabled);set(root().querySelector('textarea'),'devices\nunknown-module');await confirm();button(root(),'Save hidden modules').click();await new Promise(r=>setTimeout(r,20))
    await wait(()=>root().innerText.includes('Completed.'))
    const state=await fetch('/cgi-bin/luci/istore/system/module-settings/').then(r=>r.json())
    if(JSON.stringify(state.result.diableDisplay)!==JSON.stringify(['devices','unknown-module']))throw Error('module configuration mismatch')
    checks.push('module display configuration persisted, including unknown module')
    await choose('token');button(root(),'Read current session token').click();await wait(()=>root().querySelector('input[readonly]'))
    if(root().querySelector('input[readonly]').value!=='fixture-token')throw Error('session token mismatch')
    if(sessionStorage.length||localStorage.length)throw Error('system credentials persisted in browser storage')
    checks.push('current authenticated token read without browser persistence')
    await choose('reboot');await confirm();button(root(),'Reboot').click();await wait(()=>root().innerText.includes('System command accepted'))
    if(root().querySelector('input[type=checkbox]').checked)throw Error('power confirmation remained armed')
    checks.push('confirmed reboot helper called without automatic retry')
    await fetch('/__test/result',{method:'POST',body:JSON.stringify({passed:true,checks,errors})});return
  }else if(window.__settingsTest){
    await wait(()=>document.querySelector('.settings form'))
    const root=()=>document.querySelector('.settings')
    const checks=[]
    const input=(label,value)=>{const holder=[...root()?.querySelectorAll('fieldset label')].find(v=>v.textContent.trim().startsWith(label));if(!holder)throw Error('missing field '+label);const target=holder.querySelector('input,select');if(target.type==='checkbox'){target.checked=value;target.dispatchEvent(new Event('change',{bubbles:true}))}else{target.value=value;target.dispatchEvent(new Event(target.tagName==='SELECT'?'change':'input',{bubbles:true}))}}
    async function apply(kind,fill,reload=false){
      await wait(()=>root()?.querySelector('form>label select'));const operation=root()?.querySelector('form>label select')
      operation.value=kind;operation.dispatchEvent(new Event('change',{bubbles:true}));await new Promise(r=>setTimeout(r,30));await fill(input)
      button(root(),'Preview changes').click();await wait(()=>button(root(),'Confirm and apply'))
      if(!button(root(),'Confirm and apply').disabled)throw Error('confirmation was not required')
      const confirm=[...root()?.querySelectorAll('label')].find(v=>v.textContent.includes('I have checked')).querySelector('input');confirm.checked=true;confirm.dispatchEvent(new Event('change',{bubbles:true}))
      await wait(()=>!button(root(),'Confirm and apply').disabled);button(root(),'Confirm and apply').click()
      if(reload){await wait(()=>sessionStorage.getItem('quickstart-rust:settings:last-job'));sessionStorage.setItem('qsm5-reloaded','1');window.location.reload();return}
      await wait(()=>root()?.textContent.includes('Configuration applied and verified.')&&button(root(),'Preview changes')&&!button(root(),'Preview changes').disabled)
      checks.push(kind+' DOM preview/confirm/owned verification')
    }
    if(!sessionStorage.getItem('qsm5-reloaded')){await apply('lan',async set=>set('LAN IP','192.168.9.1'),true);return}
    await wait(()=>root()?.textContent.includes('Configuration applied and verified.'));checks.push('accepted LAN operation survives full page reload and receipt resume without resubmission')
    await apply('pppoe',async set=>{set('Account','fixture-account');set('Password','fixture-password')})
    await apply('dns',async set=>{set('DNS mode','manual');await new Promise(r=>setTimeout(r,10));set('DNS servers','1.1.1.1')})
    await apply('wifi',async set=>{set('SSID','browser-wifi');set('Wireless password','browser-password')})
    await apply('wifi_enable',async set=>set('Enable this wireless interface',false))
    await apply('dhcp',async set=>{set('Enable DHCP server',true);await new Promise(r=>setTimeout(r,10));set('Pool start','192.168.9.20');set('Pool end','192.168.9.30');set('Lease time','30m')})
    await apply('lease',async set=>{set('MAC address','02:00:00:00:00:01');set('Hostname','browser-host');set('Assigned IP','192.168.9.50')})
    await apply('finish_guide',async()=>{})
    await apply('wan',async set=>set('Protocol','dhcp'))
    const state=await fetch('/cgi-bin/luci/istore/rust/v1/settings/').then(r=>r.json())
    if(state.result.lan.lanIp!=='192.168.9.1'||state.result.lan.dhcpStart!=='192.168.9.20'||state.result.lan.dhcpEnd!=='192.168.9.30'||state.result.leases[0].assignedIP!=='192.168.9.50'||state.result.wireless.ifaces[0].ssid!=='browser-wifi'||state.result.wireless.ifaces[0].disabled!==true)throw Error('persisted settings mismatch')
    if(JSON.stringify(state).includes('fixture-password')||JSON.stringify(state).includes('browser-password'))throw Error('settings credential disclosure')
    checks.push('persisted settings and credential redaction');sessionStorage.removeItem('qsm5-reloaded')
    await fetch('/__test/result',{method:'POST',body:JSON.stringify({passed:true,checks,errors})});return
  }
  if(window.__downloadTest){
    await wait(()=>document.querySelectorAll('section[data-service]').length===3)
    for(const service of ['aria2','qbittorrent','transmission']){
      const card=document.querySelector('section[data-service="'+service+'"]')
      await wait(()=>card.textContent.includes('Installed')&&card.querySelector('select')?.options.length>1)
      const select=card.querySelector('select');select.value=select.options[1].value;select.dispatchEvent(new Event('change',{bubbles:true}))
      await wait(()=>[...card.querySelectorAll('input[maxlength="512"]')].every(input=>input.value.length>0))
      if(service==='aria2'){const trackers=card.querySelector('textarea');trackers.value='udp://browser-fixture.example:80/a';trackers.dispatchEvent(new Event('input',{bubbles:true}))}
      button(card,'Preview configuration').click()
      await wait(()=>button(card,'Confirm and restart'))
      if(!card.textContent.includes('enables at boot'))throw Error('missing explicit effect preview')
      const before=await fetch('/cgi-bin/luci/istore/rust/v1/downloads/download-service/status/').then(r=>r.json())
      if(before.result[service].enabled!==false||before.result[service].running!==false)throw Error('preview had side effects')
      button(card,'Confirm and restart').click()
      await wait(()=>card.textContent.includes('Configuration saved and service verified.'))
      const status=await fetch('/cgi-bin/luci/istore/rust/v1/downloads/download-service/status/').then(r=>r.json())
      if(status.result[service].enabled!==true||status.result[service].running!==true)throw Error('service status not verified: '+service)
      if(JSON.stringify(status).includes('synthetic-token'))throw Error('token disclosure')
    }
    for(const service of ['aria2','qbittorrent','transmission']){
      const status=await fetch('/cgi-bin/luci/istore/rust/v1/downloads/download-service/status/').then(r=>r.json())
      const input={configPath:status.result[service].configPath,downloadPath:status.result[service].downloadPath,...(service==='aria2'?{btTracker:'udp://legacy-fixture.example:80/a',rpcToken:'synthetic-token'}:{})}
      const response=await fetch('/cgi-bin/luci/istore/guide/'+service+'/init/',{method:'POST',headers:{'Content-Type':'application/json'},body:JSON.stringify(input)})
      const result=await response.json()
      if(response.status!==200||JSON.stringify(result)!==JSON.stringify({success:0}))throw Error('legacy flat synchronous contract: '+service)
    }
    const legacy=await fetch('/cgi-bin/luci/istore/guide/download-service/status/').then(r=>r.json())
    if(legacy.result.aria2.rpcPort!==6800||legacy.result.aria2.webPath!=='/ariang'||legacy.result.aria2.rpcToken!=='synthetic-token'||'port' in legacy.result.aria2)throw Error('legacy download status field contract')
    const partitions=await fetch('/cgi-bin/luci/istore/guide/download/partition/list/').then(r=>r.json())
    if(!Array.isArray(partitions.result.partitionList)||typeof partitions.result.partitionList[0]!=='string'||'partitions' in partitions.result)throw Error('legacy partitionList contract')
    await fetch('/__test/result',{method:'POST',body:JSON.stringify({passed:true,checks:['three independent DOM forms','mounted directory choice','preview without effects','explicit confirmation and owned job progress','persisted enabled/running status','token redaction in extended status','Go flat synchronous init for all services','Go rpcPort/webPath/rpcToken contract','Go partitionList contract'],errors})})
    return
  }
  await wait(()=>field('Layout')&&button(field('Layout'),'Save')&&field('Layout').textContent.includes('missing'))
  const layout=field('Layout'),row=layout.querySelectorAll('ol li')[1]
  button(row,'↑').click();await wait(()=>!button(layout,'Save').disabled)
  button(layout,'Save').click()
  await wait(()=>layout.textContent.includes('saved')&&!layout.textContent.includes('Unsaved changes'))
  const savedLayout=await fetch('/cgi-bin/luci/istore/rust/v1/home/layout/').then(r=>r.json())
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
  const savedLauncher=await fetch('/cgi-bin/luci/istore/rust/v1/home/launcher/').then(r=>r.json())
  const custom=savedLauncher.result.value.links.find(l=>l.name==='Example')
  if(!custom||!savedLauncher.result.value.favorites.includes(custom.id))throw Error('custom favorite not persisted')
  await fetch('/__test/result',{method:'POST',body:JSON.stringify({passed:true,checks:['DOM row reorder/save','link add/pin/save','persisted favorite display'],errors})})
 }catch(error){
  await fetch('/__test/result',{method:'POST',body:JSON.stringify({passed:false,error:String(error),errors,text:document.body.innerText.slice(0,3000),inputs:[...document.querySelectorAll('input[maxlength="512"]')].map(i=>i.value),selects:[...document.querySelectorAll('select')].map(s=>[...s.options].map(o=>({text:o.text,value:o.value}))),downloads:window.__downloadTest?await fetch('/cgi-bin/luci/istore/rust/v1/downloads/download/partition/list/').then(r=>r.json()):undefined})})
 }
}
const script='window.__manufacturersTest='+JSON.stringify(mode==='manufacturers')+';window.__systemTest='+JSON.stringify(mode==='system')+';window.__settingsTest='+JSON.stringify(mode==='settings')+';window.__downloadTest='+JSON.stringify(mode==='downloads')+';('+harness.toString()+')()'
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
 if(['/cgi-bin/luci/admin/quickstart','/cgi-bin/luci/admin/quickstart/downloads','/cgi-bin/luci/admin/quickstart/settings','/cgi-bin/luci/admin/quickstart/system'].includes(url.pathname)){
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
  const url='http://127.0.0.1:'+server.address().port+'/cgi-bin/luci/admin/quickstart'+(mode==='downloads'?'/downloads':mode==='settings'?'/settings':mode==='system'?'/system':'')
  firefox=spawn('/bin/firefox',['--headless','--no-remote','--profile',profile,url],{detached:true,env:{...process.env,MOZ_HEADLESS:'1'},stdio:['ignore','pipe','pipe']})
  for(const stream of [firefox.stdout,firefox.stderr])stream.on('data',chunk=>{if(logs.join('').length<8192)logs.push(chunk.toString())})
  firefox.on('error',error=>complete({passed:false,error:String(error)}))
  timer=setTimeout(()=>complete({passed:false,error:'browser deadline'}),30000)
  const result=await finished;clearTimeout(timer)
  result.requests=requests;result.environment='fresh headless Firefox, loopback test gateway, Rust UDS, synthetic rpcd fixtures'
  result.logs=logs.join('').slice(0,8192)
  if(mode==='system'&&['setPassword','module-settings','reboot'].some(name=>requests.filter(r=>r.method==='POST'&&r.path==='/cgi-bin/luci/istore/system/'+name+'/').length!==1)){result.passed=false;result.error='system operation duplicated or omitted'}
  if(mode==='settings'&&requests.filter(r=>r.method==='POST'&&r.path==='/cgi-bin/luci/istore/rust/v1/settings/apply/').length!==9){result.passed=false;result.error='settings operation was duplicated or omitted'}
  if(requests.some(r=>/\/(raid|docker|dhns|lvm|sandbox)\//.test(r.path))){result.passed=false;result.error='unsupported business request'}
  fs.mkdirSync(path.dirname(output),{recursive:true});fs.writeFileSync(output,JSON.stringify(result,null,2)+'\n')
  console.log(result.passed?'PASS browser '+mode+' DOM workflow':'FAIL browser: '+result.error)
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
