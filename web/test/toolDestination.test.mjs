import test from 'node:test'
import assert from 'node:assert/strict'
import {homeModule} from './homeModule.mjs'

const {terminalDestination}=await homeModule('../src/home/toolDestination.ts')

test('terminal target follows router host and configured protocol and port',()=>{
 assert.equal(terminalDestination('router.local'), 'http://router.local:7681/')
 assert.equal(terminalDestination('192.0.2.1',{port:8022,ssl:true}), 'https://192.0.2.1:8022/')
 assert.equal(terminalDestination('[fd00::1]',{port:7681,ssl:false}), 'http://[fd00::1]:7681/')
})
