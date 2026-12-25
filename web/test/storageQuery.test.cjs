const test = require('node:test');
const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const vm = require('node:vm');
const ts = require('typescript');
const fixture = require('../../docs/contracts/storage-v1.json');
const sample = () => ({...structuredClone(fixture), sampledAt: new Date().toISOString()});

function load(file, fetcher = fetch, cache = new Map(), globals = {}) {
  const absolute = path.resolve(__dirname, '../src/storage', file);
  if (cache.has(absolute)) return cache.get(absolute);
  const module = {exports: {}};
  cache.set(absolute, module.exports);
  vm.runInNewContext(ts.transpileModule(fs.readFileSync(absolute, 'utf8'), {
    compilerOptions: {module: ts.ModuleKind.CommonJS, target: ts.ScriptTarget.ES2022},
  }).outputText, {
    module, exports: module.exports, setTimeout, clearTimeout, AbortController, Error, fetch: fetcher,
    ...globals,
    require(name) { return name.startsWith('.') ? load(name + '.ts', fetcher, cache, globals) : require(name); },
  });
  return module.exports;
}

test('storage decoder preserves unknown capacities and rejects duplicate or incomplete writable facts', () => {
  const {decodeSnapshot, capacityLabel} = load('types.ts');
  assert.equal(decodeSnapshot(sample()).resources[0].capacity.filesystemBytes, null);
  assert.equal(capacityLabel(null), '未知');
  const duplicate = sample(); duplicate.resources.push(duplicate.resources[0]);
  assert.throws(() => decodeSnapshot(duplicate));
  const malformed = sample(); delete malformed.resources[0].capacity.availableBytes;
  assert.throws(() => decodeSnapshot(malformed));
  const missingQualification = sample(); delete missingQualification.resources[0].operations[0].allowed;
  assert.throws(() => decodeSnapshot(missingQualification));
  assert.throws(() => decodeSnapshot({resources: []}));
  assert.throws(() => decodeSnapshot({...sample(), sampledAt: 'not-a-date'}));
  assert.throws(() => decodeSnapshot({...sample(), usageRevision: {bad: true}}));
});

function virtualBrowser() {
  let now = Date.now(), sequence = 0;
  const timers = new Map(), document = new EventTarget(); document.hidden = false;
  class ClockDate extends Date { constructor(...args) { super(...(args.length ? args : [now])); } static now() { return now; } }
  const globals = {Date: ClockDate, document, setTimeout(fn, delay) { const id = ++sequence; timers.set(id, {at: now + delay, fn}); return id; }, clearTimeout(id) { timers.delete(id); }};
  const flush = async () => { for (let i = 0; i < 20; i++) await Promise.resolve(); };
  return {globals, document, sample: () => ({...sample(), sampledAt: new Date(now).toISOString()}), flush,
    async advance(ms) { const end = now + ms; while (true) { const entry = [...timers.entries()].filter(([, t]) => t.at <= end).sort((a,b) => a[1].at-b[1].at)[0]; if (!entry) break; now = entry[1].at; timers.delete(entry[0]); entry[1].fn(); await flush(); } now = end; await flush(); }};
}

test('background inventory keeps trusted facts usable; a manual force queues after an ordinary read', async () => {
  const {createStorageQuery} = load('query.ts');
  const calls = [], resolvers = [];
  const query = createStorageQuery((signal, force) => {calls.push(force); return new Promise(resolve => resolvers.push(resolve));});
  const first = query.refresh(); assert.equal(query.state.loading, true); resolvers.shift()(sample()); await first;
  const background = query.refresh(); assert.equal(query.state.loading, false); assert.equal(query.state.readState, 'fresh');
  const manual = query.refresh(true, true), repeated = query.refresh(true, true);
  assert.equal(query.state.refreshing, true); assert.deepEqual(calls, [false, false]);
  resolvers.shift()(sample()); for(let i=0;i<20;i++)await Promise.resolve();
  assert.deepEqual(calls, [false, false, true]); resolvers.shift()(sample());
  await Promise.all([background, manual, repeated]); assert.equal(query.state.refreshing, false);
});

test('idle inventory uses one 30s schedule, fresh subscribers and short visibility changes do not reread', async () => {
  const clock=virtualBrowser(), {createStorageQuery}=load('query.ts',fetch,new Map(),clock.globals);let calls=0;
  const query=createStorageQuery(async()=>{calls++;return clock.sample()});const release=query.acquire();await clock.flush();
  await clock.advance(2000);const releaseNested=query.acquire();await clock.flush();assert.equal(calls,1);
  clock.document.hidden=true;clock.document.dispatchEvent(new Event('visibilitychange'));await clock.advance(10000);
  clock.document.hidden=false;clock.document.dispatchEvent(new Event('visibilitychange'));await clock.flush();assert.equal(calls,1);
  await clock.advance(17999);assert.equal(calls,1);await clock.advance(1);assert.equal(calls,2);
  clock.document.hidden=true;clock.document.dispatchEvent(new Event('visibilitychange'));await clock.advance(40000);assert.equal(calls,2);
  clock.document.hidden=false;clock.document.dispatchEvent(new Event('visibilitychange'));await clock.flush();assert.equal(calls,3);
  releaseNested();release();
});

test('repeated cached samples expire, failures back off, and a verified sample restores usability', async () => {
  const clock=virtualBrowser(), {createStorageQuery}=load('query.ts',fetch,new Map(),clock.globals);let calls=0, mode='cached', captured=clock.sample();
  const query=createStorageQuery(async()=>{calls++;if(mode==='fail')throw Error('offline');return mode==='fresh'?clock.sample():captured});
  const release=query.acquire();await clock.flush();await clock.advance(90001);
  assert.equal(query.state.readState,'stale');assert.match(query.state.error,/过期/);
  mode='fail';await query.refresh();const failed=calls;await clock.advance(30000);assert.equal(calls,failed+1);
  await clock.advance(30000);assert.equal(calls,failed+1);await clock.advance(30000);assert.equal(calls,failed+2);
  mode='fresh';await query.refresh(true);assert.equal(query.state.readState,'fresh');assert.equal(query.state.error,'');release();
});

test('permission loss during refresh clears cached data and discards a queued force on release', async () => {
  const clock=virtualBrowser(), {createStorageQuery,StoragePermissionError}=load('query.ts',fetch,new Map(),clock.globals);
  let resolve, deny=false;const query=createStorageQuery(async()=>{if(deny)throw new StoragePermissionError('expired');return clock.sample()});
  const release=query.acquire();await clock.flush();deny=true;await query.refresh();assert.equal(query.state.snapshot,null);assert.equal(query.state.readState,'unavailable');release();
  let calls=0;const late=createStorageQuery(()=>{calls++;return new Promise(done=>{resolve=done})});const drop=late.acquire();const pending=late.refresh(true,true);drop();resolve(clock.sample());await pending;
  assert.equal(calls,1);assert.equal(late.state.snapshot,null);assert.equal(late.state.refreshing,false);
});

test('a background deadline retains the last snapshot and reports timeout without replay', async () => {
  const clock=virtualBrowser(), {createStorageQuery}=load('query.ts',fetch,new Map(),clock.globals);let stalled=false;
  const query=createStorageQuery(signal=>stalled?new Promise((resolve,reject)=>signal.addEventListener('abort',()=>reject(Error('aborted')))):Promise.resolve(clock.sample()));
  await query.refresh();stalled=true;const pending=query.refresh();await clock.advance(25000);await pending;
  assert.equal(query.state.loading,false);assert.equal(query.state.updating,false);assert.equal(query.state.readState,'stale');assert.ok(query.state.snapshot);assert.match(query.state.error,/超时/);
});

test('review keys ignore sampling and progress but bind source failures, operation qualification and ownership facts', () => {
  const {storageReviewKey}=load('types.ts');const first=sample(),next=structuredClone(first);
  next.sampledAt='2030-01-01T00:00:00Z';next.resources[0].capacity.usedBytes='42';next.resources[0].capacity.sampledAt=next.sampledAt;next.resources[0].details={syncProgress:'55%'};
  assert.equal(storageReviewKey(first),storageReviewKey(next));
  for(const change of [s=>{s.sources[0].readState='stale'},s=>{s.resources[0].readState='stale'},s=>{s.resources[0].operations[0].allowed=true},s=>{s.capabilityRevision+='x'},s=>{s.usageRevision='new-owner'},s=>{s.topologyRevision+='x'}]){
    const changed=structuredClone(first);change(changed);assert.notEqual(storageReviewKey(first),storageReviewKey(changed));
  }
});

test('storage query deduplicates readers and retains a stale snapshot after transport failure', async () => {
  const {createStorageQuery} = load('query.ts');
  let calls = 0, succeed;
  const query = createStorageQuery(() => { calls++; return new Promise(resolve => { succeed = resolve; }); });
  const releaseHome = query.acquire(60000), releasePage = query.acquire(5000);
  const completion = query.refresh(); assert.equal(calls, 1);
  succeed(sample()); await completion;
  releaseHome(); releasePage();
  assert.equal(query.state.readState, 'fresh');
  let fail = false;
  const retained = createStorageQuery(async () => { if (fail) throw new Error('offline'); return sample(); });
  await retained.refresh(); fail = true; await retained.refresh();
  assert.equal(retained.state.readState, 'stale');
  assert.equal(retained.state.snapshot.resources[0].id, 'disk:example');
  assert.equal(retained.state.error, 'offline');
});

test('released storage readers cannot apply late responses; permission failures clear prior account data', async () => {
  const {createStorageQuery, StoragePermissionError} = load('query.ts');
  let resolve;
  const query = createStorageQuery(() => new Promise(done => { resolve = done; }));
  const release = query.acquire(); const pending = query.refresh(); release(); resolve(sample()); await pending;
  assert.equal(query.state.snapshot, null);
  let permitted = true;
  const secured = createStorageQuery(async () => { if (!permitted) throw new StoragePermissionError('expired'); return sample(); });
  await secured.refresh(); permitted = false; await secured.refresh();
  assert.equal(secured.state.snapshot, null); assert.equal(secured.state.readState, 'unavailable');
});

test('storage client validates the real envelope and does not infer an old backend is an empty disk list', async () => {
  let response = {success: 0, result: sample()}; const requests = [];
  const {readStorage} = load('query.ts', async (url, init) => {requests.push({url, init}); return new Response(JSON.stringify(response));});
  await readStorage(new AbortController().signal, true);
  assert.equal(requests[0].url, '/cgi-bin/luci/istore/storage/v1/inventory/?refresh=1');
  assert.equal(requests[0].init.credentials, 'same-origin');
  response = {success: 0, result: {disks: []}};
  await assert.rejects(() => readStorage(new AbortController().signal, false));
});

test('malformed array members never replace a trusted storage snapshot', async () => {
  const {createStorageQuery} = load('query.ts');
  for (const corrupt of [
    s => {s.capabilities = [null];}, s => {s.sources = [null];},
    s => {s.resources[0].operations[0].reasons = [null];},
    s => {s.resources[0].consumers = [null];}, s => {s.resources[0].mounts = [null];},
  ]) {
    let response = sample(); const query = createStorageQuery(async () => response);
    await query.refresh(); response = sample(); corrupt(response); await query.refresh();
    assert.equal(query.state.readState, 'stale');
    assert.equal(query.state.snapshot.resources[0].id, 'disk:example');
    assert.ok(query.state.snapshot.capabilities[0]);
  }
});

test('shared projection counts physical disks separately and preserves standalone file stores', () => {
  const {projectStorage} = load('projection.ts');
  const snapshot = sample(), disk = snapshot.resources[0];
  snapshot.resources.push({...structuredClone(disk), id: 'loop', name: 'loop0', details: {blockType: 'loop'}});
  snapshot.resources.push({...structuredClone(disk), id: 'files', kind: 'filesystem', owner: 'system', filesystem: 'ext4', parents: [disk.id]});
  snapshot.resources.push({...structuredClone(disk), id: 'loop-files', kind: 'filesystem', owner: 'system', filesystem: 'ext4', parents: ['loop']});
  snapshot.resources.push({...structuredClone(disk), id: 'system-files', kind: 'filesystem', owner: 'system', filesystem: 'ext4', protected: true, parents: [disk.id]});
  const projection = projectStorage(snapshot);
  assert.equal(projection.drives.length, 2); assert.equal(projection.physicalDisks.length, 1);
  assert.equal(projection.files.length, 2); assert.deepEqual(Array.from(projection.files,r=>r.id), ['files','loop-files']);
});
