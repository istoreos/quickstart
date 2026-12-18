const test=require('node:test'),assert=require('node:assert/strict');
const {assertUnknownLookup}=require('./storage-ui-submission-trace.cjs');
const captured=require('../../docs/product/storage-production-20261130/ui-coverage-20261205/extra1/quick-flow/review.json').lookupEvidence[0];
const proof={history:captured.queriedKeys,start:1,key:captured.key,submittedKey:captured.key,appliesBefore:captured.appliesBefore-1,appliesAfter:captured.appliesAfter};
test('captured previous successful submission is outside the current unknown window',()=>{
 assert.equal(captured.queriedKeys.every(k=>k===captured.key),false,'old broad assertion reproduces the recorded failure');
 const result=assertUnknownLookup(proof);assert.deepEqual(result.currentKeys,[captured.key,captured.key]);assert.equal(result.previousKeys.length,1);
});
test('a foreign lookup inside the current window still fails',()=>{
 assert.throws(()=>assertUnknownLookup({...proof,history:[captured.queriedKeys[0],captured.key,'b'.repeat(32),captured.key]}),/foreign key/);
});
test('a missing completed lookup cannot satisfy the window',()=>{
 assert.throws(()=>assertUnknownLookup({...proof,history:[captured.queriedKeys[0],captured.key]}),/both complete/);
});
test('a repeated apply cannot hide behind correctly keyed lookups',()=>{
 assert.throws(()=>assertUnknownLookup({...proof,appliesAfter:proof.appliesAfter+1}),/another apply/);
});
test('the receipt cannot drift from the submitted apply key',()=>{
 assert.throws(()=>assertUnknownLookup({...proof,submittedKey:'c'.repeat(32)}),/original apply/);
});
