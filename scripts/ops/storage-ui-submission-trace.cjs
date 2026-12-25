// Verification helper only. Slice by the boundary captured BEFORE submission,
// never by matching keys: a foreign key inside this window must remain visible.
const assert=require('node:assert/strict');
function assertUnknownLookup({history,start,key,submittedKey,appliesBefore,appliesAfter}){
 assert.match(key,/^[a-f0-9]{32}$/,'receipt must be a valid submission key');
 assert.equal(submittedKey,key,'receipt must belong to the original apply');
 assert.ok(Number.isInteger(start)&&start>=0&&start<=history.length,'submission boundary must precede lookup history');
 const current=history.slice(start);
 assert.ok(current.length>=2,'original automatic and explicit lookups must both complete');
 assert.ok(current.every(k=>k===key),'foreign key inside the current submission window');
 assert.equal(appliesAfter,appliesBefore+1,'lookup must not issue another apply');
 return {key,submittedKey,boundary:start,previousKeys:history.slice(0,start),currentKeys:current,appliesBefore,appliesAfter};
}
module.exports={assertUnknownLookup};
