import test from 'node:test'
import assert from 'node:assert/strict'
import {homeModule} from './homeModule.mjs'

const {appOpenUrl,appOpenPath}=await homeModule('../src/home/appOpenUrl.ts')

test('Quickstart open URL contains only a bounded application identity',()=>{
 assert.equal(appOpenUrl('demo-app_1.2+test'),appOpenPath+'?id=demo-app_1.2%2Btest')
 for(const id of ['','../store','other?url=https://evil.test','user-link:test','a'.repeat(129)])assert.throws(()=>appOpenUrl(id))
})
