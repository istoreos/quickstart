const test = require('node:test');
const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const vm = require('node:vm');
const ts = require('typescript');
const baseline = require('../../docs/contracts/storage-raid-baseline.json');

function client() {
  const requests = [];
  const module = {exports: {}};
  const source = fs.readFileSync(path.join(__dirname, '../src/request/request.ts'), 'utf8');
  vm.runInNewContext(ts.transpileModule(source, {
    compilerOptions: {module: ts.ModuleKind.CommonJS},
  }).outputText, {
    module, exports: module.exports, Headers,
    require(name) {
      if (name === './do') return {Do: async (url, init) => {
        requests.push({url, init});
        return {data: {success: 0}};
      }};
      return {useGettextLazy: () => ({$gettext: x => x, $ngettext: x => x})};
    },
  });
  return {api: module.exports.Raid, requests};
}

for (const expected of baseline.requests) {
  test(`RAID compatibility: ${expected.method} ${expected.path}`, async () => {
    const {api, requests} = client();
    await api[expected.client][expected.method](expected.body ?? undefined);
    assert.equal(requests.length, 1);
    const {url, init} = requests[0];
    assert.equal(url, '/cgi-bin/luci/istore' + expected.path);
    assert.equal(init.method, expected.method);
    assert.deepEqual(init.body === undefined ? null : JSON.parse(init.body), expected.body);
    if (init.method === 'POST') {
      assert.match(new Headers(init.headers).get('Content-Type'), /^application\/json/);
    }
  });
}

test('RAID client preserves optional recovery and deletion fields', async () => {
  const {api, requests} = client();
  const recovery = {path: '/dev/md0', memberPath: '/dev/sde', checkRaidPartition: true};
  const deletion = {path: '/dev/md0', members: ['/dev/sdb1'], mountPath: '/mnt/array'};
  await api.Recover.POST(recovery);
  await api.Delete.POST(deletion);
  assert.deepEqual(JSON.parse(requests[0].init.body), recovery);
  assert.deepEqual(JSON.parse(requests[1].init.body), deletion);
});

 test('confirmation and idempotency headers are optional additions to unchanged RAID requests',async()=>{const {api,requests}=client();const headers={'X-Storage-Confirmation':'ticket','Idempotency-Key':'key'};await api.Create.POST({level:'raid1',devicePaths:['/dev/a','/dev/b']},headers);await api.Autofix.POST(headers);for(const {init} of requests){assert.equal(new Headers(init.headers).get('X-Storage-Confirmation'),'ticket');assert.equal(new Headers(init.headers).get('Idempotency-Key'),'key')}assert.equal(requests[1].init.body,undefined)});

test('native CGI transports real RAID metadata without changing the legacy body', async () => {
  const {api, requests} = client(), key = 'a'.repeat(32), ticket = 'b'.repeat(64);
  const body = {level:'raid1',devicePaths:['/dev/a','/dev/b']};
  await api.Create.POST(body, {'Idempotency-Key':key,'X-Storage-Confirmation':ticket});
  const h = new Headers(requests[0].init.headers);
  assert.equal(h.get('Authorization'), `QuickStart-Storage ${key}.${ticket}`);
  assert.equal(h.get('Idempotency-Key'), key);
  assert.equal(h.get('X-Storage-Confirmation'), ticket);
  assert.deepEqual(JSON.parse(requests[0].init.body), body);
  await api.Create.POST(body);
  assert.equal(new Headers(requests[1].init.headers).get('Authorization'), null);
});
