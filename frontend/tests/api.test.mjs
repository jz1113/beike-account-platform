import { test } from 'node:test'
import assert from 'node:assert/strict'
import { api, createIdempotencyKey, download } from '../src/api.ts'

test('export idempotency keys work without Web Crypto', () => {
  const key = createIdempotencyKey(null)
  assert.match(key, /^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$/)
  assert.notEqual(createIdempotencyKey(null), createIdempotencyKey(null))
})

test('API and downloads notify session expiry even for non-JSON errors', async () => {
  let expired = 0
  globalThis.window = { dispatchEvent(event) { if (event.type === 'unauthorized') expired++ } }
  globalThis.fetch = async () => new Response('session expired', { status: 401 })
  await assert.rejects(api('/me'), /401/)
  await assert.rejects(download('/history-valid.xlsx', 'test.xlsx'), /401/)
  assert.equal(expired, 2)
})

test('gateway errors remain meaningful and empty success is supported', async () => {
  globalThis.fetch = async () => new Response('Bad gateway', { status: 502 })
  await assert.rejects(api('/dashboard'), /请求失败（502）/)
  globalThis.fetch = async () => new Response(null, { status: 204 })
  assert.equal(await api('/profile', 'PUT', {}), null)
})

test('review requests abort and return an error instead of leaving the screen loading forever', async () => {
  let signal
  globalThis.fetch = (_url, options) => {
    signal = options.signal
    return new Promise(() => {})
  }

  await assert.rejects(api('/reviews', 'GET', undefined, undefined, 20), /请求超时/)
  assert.equal(signal.aborted, true)
})
