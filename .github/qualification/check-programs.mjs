// Compare the ledger's executable bytes with both frozen builds and check
// recorded compute consumption for successful create, redeem and refund calls.
import assert from 'node:assert/strict'
import {readFileSync} from 'node:fs'
import {join} from 'node:path'
import {Connection, Keypair, PublicKey} from '@solana/web3.js'

const rpc = new Connection('http://127.0.0.1:8899', 'confirmed')
const loader = new PublicKey('BPFLoaderUpgradeab1e11111111111111111111111')
const dir = process.env.RUNNER_TEMP
for (const name of ['ferry', 'solzen']) {
  const id = Keypair.fromSecretKey(Uint8Array.from(JSON.parse(
    readFileSync(join(dir, 'isolated', name + '.json'), 'utf8'),
  ))).publicKey
  const stub = await rpc.getAccountInfo(id)
  assert.ok(stub?.executable && stub.owner.equals(loader))
  assert.equal(stub.data.readUInt32LE(), 2)
  const [address] = PublicKey.findProgramAddressSync([id.toBuffer()], loader)
  assert.ok(stub.data.subarray(4).equals(address.toBuffer()))
  const stored = await rpc.getAccountInfo(address)
  assert.ok(stored?.owner.equals(loader) && !stored.executable)
  assert.equal(stored.data.readUInt32LE(), 3)
  // Agave's test genesis encodes the default public key in the option field.
  assert.equal(stored.data[12], 1)
  assert.ok(stored.data.subarray(13, 45).equals(Buffer.alloc(32)))
  const file = name + '_htlc'
  assert.ok(stored.data.subarray(45).equals(readFileSync(join(dir, 'build-' + file, 'out', file + '.so'))))
  const history = await rpc.getSignaturesForAddress(id, {limit: 64}, 'confirmed')
  const seen = new Set()
  let peak = 0, count = 0
  for (const item of history) {
    if (item.err) continue
    const tx = await rpc.getTransaction(item.signature, {maxSupportedTransactionVersion: 0})
    assert.ok(tx?.meta && !tx.meta.err)
    const message = tx.transaction.message
    const used = tx.meta.computeUnitsConsumed
    assert.ok(Number.isSafeInteger(used) && used > 0 && used <= 200000)
    for (const ix of message.compiledInstructions) {
      if (message.staticAccountKeys[ix.programIdIndex].equals(id)) seen.add(ix.data[0])
    }
    peak = Math.max(peak, used)
    count++
  }
  assert.deepEqual(seen, new Set([0, 1, 2]))
  console.log(name, count, peak)
}
console.log('programs verified')
