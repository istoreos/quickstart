const assert=require('node:assert/strict')
const {chromium}=require('/config/playwright-runner/node_modules/playwright')

const base=process.env.QUICKSTART_DESIGN_URL||'http://127.0.0.1:11000'
const executablePath='/config/.cache/ms-playwright/chromium_headless_shell-1200/chrome-headless-shell-linux64/chrome-headless-shell'

;(async()=>{
 const browser=await chromium.launch({executablePath,args:['--no-sandbox']})
 const report={status:'failed',requests:[],errors:[]}
 try{
  const page=await browser.newPage({viewport:{width:1440,height:1000},locale:'zh-CN'})
  page.setDefaultTimeout(12000)
  page.on('pageerror',error=>report.errors.push(error.message))
  page.on('request',request=>{const url=new URL(request.url());if(url.pathname.startsWith('/cgi-bin/'))report.requests.push(url.pathname)})
  await page.goto(base+'/?presentation=1&theme=light')
  await page.locator('[data-favorite-app="tool-sandbox"]').click()
  const dialog=page.getByRole('dialog',{name:'沙箱模式'})
  await dialog.waitFor()
  await page.waitForTimeout(800)
  const text=await dialog.innerText()
  assert.doesNotMatch(text,/沙箱实际状态读取失败|正在核对系统沙箱/)
  assert.equal(await dialog.locator('[data-sandbox-prototype]').count(),1)
  assert.match(text,/选择未格式化的卷[\s\S]*未格式化/)
  assert.deepEqual(report.requests,[])
  assert.deepEqual(report.errors,[])
  await page.screenshot({path:'/tmp/quickstart-default-home-sandbox-wizard.png',fullPage:false})
  report.status='passed'
  console.log(JSON.stringify(report,null,2))
 }catch(error){report.error=error.stack||String(error);console.error(JSON.stringify(report,null,2));process.exitCode=1}
 finally{await browser.close()}
})()
