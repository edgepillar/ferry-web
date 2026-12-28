import assert from 'node:assert/strict'
import { test } from 'node:test'
import vm from 'node:vm'
import { fileURLToPath } from 'node:url'
import { build } from 'vite'

// Exercise the browser entry of web3.js and Jayson, including the bundle's
// request ID handling. No Node transport or network fallback is available.
test('the wallet balance adapter handles both RPC responses and errors', async () => {
  const entry = fileURLToPath(new URL('../src/core/solana.js', import.meta.url))
  const result = await build({
    configFile: false,
    logLevel: 'error',
    define: { 'process.env.NODE_ENV': JSON.stringify('production') },
    build: {
      write: false,
      target: 'es2022',
      lib: { entry, name: 'SolzenWallet', formats: ['iife'] },
    },
  })
  const output = [result].flat().flatMap(r => r.output).filter(item => item.type === 'chunk')
  assert.equal(output.length, 1)
  const endpoint = 'https://rpc.invalid/test'
  const address = '11111111111111111111111111111111'
  const calls = []
  const fetch = async (url, init) => {
    const { id, method, params, jsonrpc } = JSON.parse(init.body)
    assert.equal(jsonrpc, '2.0')
    assert.equal(typeof id, 'string')
    calls.push({ url, method, params })
    if (calls.length === 3) return new Response('{invalid')
    const data = calls.length === 1
      ? { result: { context: { slot: 1 }, value: 123456789 } }
      : { error: { code: -32000, message: 'fixture failure' } }
    return Response.json({ jsonrpc: '2.0', id, ...data })
  }
  const context = {
    Uint8Array, Uint16Array, Uint32Array, Int32Array, ArrayBuffer, DataView,
    TextEncoder, TextDecoder, URL, URLSearchParams, Headers, Request, Response,
    atob, btoa, setTimeout, clearTimeout, setInterval, clearInterval, queueMicrotask,
    crypto: globalThis.crypto, console, fetch,
    WebSocket: class { constructor() { throw new Error('unexpected WebSocket') } },
  }
  context.window = context
  context.self = context
  vm.runInNewContext(output[0].code, context)
  const { balance } = context.SolzenWallet
  assert.equal(await balance(endpoint, address), 123456789)
  await assert.rejects(balance(endpoint, address), /fixture failure/)
  await assert.rejects(balance(endpoint, address))
  const request = { url: endpoint, method: 'getBalance', params: [address, { commitment: 'confirmed' }] }
  assert.deepEqual(calls, [request, request, request])
})

test('the browser test driver exports the launch API', async () => {
  const { default: puppeteer } = await import('puppeteer-core')
  assert.equal(typeof puppeteer.launch, 'function')
})
