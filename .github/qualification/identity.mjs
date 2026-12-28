// Disconnected test driver. No deployment, signing or authority changes.
import assert from 'node:assert/strict'
import {execFileSync, spawnSync} from 'node:child_process'
import {createHash} from 'node:crypto'
import {mkdirSync, readFileSync, writeFileSync} from 'node:fs'
import {join} from 'node:path'
import {pathToFileURL} from 'node:url'
import {Connection, Keypair, PublicKey} from '@solana/web3.js'

const root = process.env.RUNNER_TEMP
const work = join(root, 'isolated')
const accounts = join(work, 'initial-accounts')
const url = 'http://127.0.0.1:8899'
const loader = new PublicKey('BPFLoaderUpgradeab1e11111111111111111111111')
const authority = new PublicKey(Buffer.alloc(32, 42))
const names = ['ferry', 'solzen']
const key = (name, kind) => kind === 'default'
  ? Keypair.fromSecretKey(Uint8Array.from(JSON.parse(readFileSync(join(work, name + '.json'))))).publicKey
  : new PublicKey(createHash('sha256').update(name + '-' + kind).digest())
const dataKey = id => PublicKey.findProgramAddressSync([id.toBuffer()], loader)[0]
const bytes = name => readFileSync(join(root, 'build-' + name + '_htlc', 'out', name + '_htlc.so'))
const digest = data => createHash('sha256').update(data).digest('hex')
const save = (pubkey, data, executable) => {
  const account = {lamports: 10000000000, data: [data.toString('base64'), 'base64'],
    owner: loader.toBase58(), executable, rentEpoch: 0, space: data.length}
  writeFileSync(join(accounts, pubkey.toBase58() + '.json'), JSON.stringify({pubkey, account}), {flag: 'wx'})
}

// Only test genesis uses these synthetic states. The validator separately
// installs both original programs with its own default authority encoding.
if (process.argv[2] === 'prepare') {
  mkdirSync(accounts)
  for (const name of names) {
    for (const kind of ['fixed', 'managed', 'padded']) {
      const id = key(name, kind)
      const pd = dataKey(id)
      save(id, Buffer.concat([Buffer.from([2, 0, 0, 0]), pd.toBuffer()]), true)
      const header = Buffer.alloc(45)
      header[0] = 3
      header[12] = Number(kind === 'managed')
      authority.toBuffer().copy(header, 13)
      save(pd, Buffer.concat([header, bytes(name), Buffer.alloc(kind === 'padded' ? 16 : 0)]), false)
    }
  }
  process.exit(0)
}

const rpc = new Connection(url, 'finalized')
const genesis = await rpc.getGenesisHash()
const mode = process.argv[2]
assert.ok(names.includes(mode))
const other = names.find(name => name !== mode)
const expected = digest(bytes(mode))
const base = {SOLANA_RPC_URL: url, EXPECTED_PROGRAM_SHA256: expected, EXPECTED_GENESIS_HASH: genesis}
function native(id, status, reason, extra = {}) {
  const result = spawnSync(join(root, mode + '-check'), [], {
    env: {...base, EXPECTED_PROGRAM_ID: id.toBase58(), ...extra}, encoding: 'utf8', timeout: 45000,
  })
  assert.equal(result.status, status)
  if (reason) assert.ok(result.stderr.includes(reason))
  else assert.equal(result.stderr, '')
  return result.stdout ? JSON.parse(result.stdout) : null
}

const store = new Map()
globalThis.window = globalThis
globalThis.localStorage = {
  getItem: k => store.get(k) ?? null,
  setItem: (k, v) => store.set(k, String(v)),
  removeItem: k => store.delete(k),
  key: i => [...store.keys()][i] ?? null,
  get length() { return store.size },
}
const goroot = execFileSync('go', ['env', 'GOROOT'], {encoding: 'utf8'}).trim()
await import(pathToFileURL(join(goroot, 'lib/wasm/wasm_exec.js')).href)
const go = new globalThis.Go()
const path = mode === 'ferry' ? join(root, 'ferry.wasm') : 'public/solzen.wasm'
const {instance} = await WebAssembly.instantiate(readFileSync(path), go.importObject)
void go.run(instance)
for (let i = 0; i < 200 && !globalThis.ferryWasm && !globalThis.solzen; i++) {
  await new Promise(resolve => setTimeout(resolve, 5))
}
async function inspect(id) {
  const solProgram = id.toBase58()
  if (mode === 'ferry') {
    const settings = {network: 'mainnet', solRpc: url, solProgram}
    return JSON.parse(await globalThis.ferryWasm.call('solProgram', JSON.stringify({settings})))
  }
  const call = async (method, params) => {
    const response = JSON.parse(await globalThis.solzen.call(JSON.stringify({method, params})))
    assert.ok(!response.error)
    return response.result
  }
  await call('config.set', {solanaUrl: url, zenonUrl: 'http://127.0.0.1:35997', solProgram})
  const check = await call('config.check')
  assert.equal(check.solana.genesis, genesis)
  return check.solana.program
}

// Exercise the actual browser builds on the disposable validator. Keep
// generated IDs and all browser diagnostics inside the isolated job.
import puppeteer from 'puppeteer-core'
import {extname} from 'node:path'
import {readdirSync} from 'node:fs'
import {createServer} from 'node:http'

async function browserChecks(name, fixed, alternate) {
  const project = join(work, 'fixture')
  const ferry = name === 'ferry'
  const addr = ferry ? 'FERRY_SOL_PROGRAM' : 'SOLZEN_PROGRAM'
  const chain = ferry ? 'FERRY_SOL_GENESIS' : 'SOLZEN_GENESIS'
  const args = ferry ? ['scripts/build.mjs', '--dev'] : ['solzen/ui/scripts/build-wasm.mjs']
  const pins = {[chain]: genesis, [addr]: fixed}
  // Test-only genesis comes from the disposable validator. Release pins must
  // come from independent records.
  const build = values => spawnSync(process.execPath, args, {
    cwd: project, env: {...process.env, ...values}, encoding: 'utf8', timeout: 90000,
  })
  for (const [values, marker] of [
    [{[chain]: genesis}, 'requires explicit'],
    [{...pins, [addr]: 'bad'}, 'canonical'],
    [{...pins, [chain]: 'bad'}, 'canonical'],
    [{...pins, [addr]: PublicKey.default.toBase58()}, 'canonical'],
  ]) {
    const refused = build(values)
    assert.equal(refused.status, 1)
    assert.ok(refused.stderr.includes(marker))
  }
  console.log('ok', name, 'build pin checks')
  const output = build(pins)
  assert.equal(output.status, 0)
  if (!ferry) execFileSync(process.execPath, ['node_modules/vite/bin/vite.js', 'build'], {stdio: 'pipe'})
  const baseDir = join(project, ferry ? 'dist-dev' : 'solzen/ui/dist')
  const types = {'.js': 'text/javascript', '.html': 'text/html', '.css': 'text/css',
    '.wasm': 'application/wasm', '.svg': 'image/svg+xml', '.woff2': 'font/woff2'}
  const files = new Map()
  for (const file of readdirSync(baseDir, {recursive: true})) {
    const type = types[extname(file)]
    if (type) files.set('/' + file, [type, readFileSync(join(baseDir, file))])
  }
  console.log('ok', name, 'pinned build')
  const server = createServer((request, response) => {
    const resource = new URL(request.url, 'http://127.0.0.1').pathname
    const file = files.get(resource === '/' ? '/index.html' : resource)
    if (!file) return response.writeHead(404).end()
    response.writeHead(200, {'Content-Type': file[0], 'Content-Length': file[1].length}).end(file[1])
  })
  await new Promise(resolve => server.listen(0, '127.0.0.1', resolve))
  const browser = await puppeteer.launch({executablePath: process.env.CHROME_PATH, headless: true,
    pipe: true, args: ['--disable-extensions', '--disable-background-networking']})
  try {
    const page = await browser.newPage()
    const failures = []
    page.on('pageerror', () => failures.push('page error'))
    await page.setViewport({width: 1280, height: 1000})
    const text = (s) => page.waitForFunction(needle => document.body.innerText.includes(needle),
      {timeout: 20000}, s)
    const click = async (label) => {
      await page.waitForFunction(wanted => [...document.querySelectorAll('button')].some(
        b => !b.matches(':disabled') && b.innerText.trim() === wanted), {timeout: 20000}, label)
      await page.evaluate(wanted => [...document.querySelectorAll('button')].find(
        b => !b.matches(':disabled') && b.innerText.trim() === wanted).click(), label)
    }
    const selector = ferry ? '#ns-solprog' : '#solzen-program'
    const change = async value => {
      await page.$eval(selector, (input, next) => {
        input.value = next
        input.dispatchEvent(new Event('input', {bubbles: true}))
      }, value)
      await page.waitForFunction(() => !document.body.innerText.includes('RPC observation only.'))
    }
    await page.goto('http://127.0.0.1:' + server.address().port + '/', {waitUntil: 'domcontentloaded'})
    await page.waitForFunction(() => globalThis.ferryWasm?.ready || !!globalThis.solzen)
    await click('Nodes')
    await page.waitForSelector(selector)
    if (ferry) await click('Check Solana program')
    await text('Matches the build pins at this slot.')
    await text('No upgrade authority in this snapshot.')
    await text('Expected program · ' + fixed)
    await text('Expected genesis · ' + genesis)
    console.log('ok', name, 'browser matched')
    await change(alternate)
    await click(ferry ? 'Check Solana program' : 'Save')
    await text('Build check failed')
    await text('program ID mismatch')
    await text('Upgrade authority present · ' + authority.toBase58())
    assert.ok(!(await page.evaluate(() => document.body.innerText.includes('Matches the build pins'))))
    console.log('ok', name, 'browser authority warning')
    await change(key(other, 'fixed').toBase58())
    await click(ferry ? 'Check Solana program' : 'Save')
    await text('Bytes differ from the')
    await text('program ID mismatch')
    await change('bad')
    await click(ferry ? 'Check Solana program' : 'Save')
    await text('set a valid Solana program ID')
    assert.deepEqual(failures, [])
    console.log('ok', name, 'browser invalidated stale observations')
  } finally {
    await browser.close()
    server.close()
  }
}

for (const kind of ['default', 'fixed', 'managed', 'padded', 'other']) {
  const cross = kind === 'other'
  const id = cross ? key(other, 'fixed') : key(mode, kind)
  const pd = dataKey(id)
  const pair = await rpc.getMultipleAccountsInfo([id, pd], 'finalized')
  assert.ok(pair.every(account => account.owner.equals(loader)))
  assert.ok(pair[0].executable && !pair[1].executable)
  assert.equal(pair[0].data.readUInt32LE(), 2)
  assert.ok(pair[0].data.subarray(4).equals(pd.toBuffer()))
  assert.equal(pair[1].data.readUInt32LE(), 3)
  const code = pair[1].data.subarray(45)
  const auth = kind === 'managed' ? authority.toBase58() : kind === 'default' ? PublicKey.default.toBase58() : ''
  assert.equal(pair[1].data[12], Number(!!auth))
  if (auth) assert.equal(new PublicKey(pair[1].data.subarray(13, 45)).toBase58(), auth)
  const reason = auth ? 'upgrade authority is present' : kind === 'fixed' ? '' : 'program bytes do not match'
  const observation = await inspect(id)
  assert.equal(observation.deploymentStatus, 'unbound')
  const command = native(id, reason ? 1 : 0, reason)
  assert.equal(command.deploymentStatus, reason ? 'rejected' : 'matched')
  for (const result of [command, observation]) {
    assert.ok(result.ok && result.executable && result.slot > 0)
    assert.equal(result.owner, loader.toBase58())
    assert.equal(result.address, id.toBase58())
    assert.equal(result.programData, pd.toBase58())
    assert.equal(result.deploymentSlot, Number(pair[1].data.readBigUInt64LE(4)))
    assert.equal(result.genesis, genesis)
    assert.equal(result.upgradeable, !!auth)
    assert.equal(result.authority, auth)
    assert.equal(result.codeBytes, code.length)
    assert.equal(result.codeSha256, digest(code))
    assert.equal(result.referenceSha256, expected)
    assert.equal(result.codeMatches, !cross && kind !== 'padded')
  }
  console.log('ok', mode, kind)
}
const fixed = key(mode, 'fixed')
native(fixed, 1, 'cluster genesis mismatch', {EXPECTED_GENESIS_HASH: authority.toBase58()})
native(fixed, 1, 'reviewed build digest', {EXPECTED_PROGRAM_SHA256: digest(bytes(other))})
native(fixed, 1, 'set SOLANA_RPC_URL', {EXPECTED_PROGRAM_ID: ''})
console.log('ok', mode, 'negative pins')
await browserChecks(mode, fixed.toBase58(), key(mode, 'managed').toBase58())
console.log('identity checks complete')
process.exit(0)
