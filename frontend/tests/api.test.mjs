import { test } from 'node:test'
import assert from 'node:assert/strict'
import { api, download } from '../src/api.ts'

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
