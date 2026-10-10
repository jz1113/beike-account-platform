export let csrf = ''
export const setCSRF = (value: string) => {
  csrf = value
}
const DEFAULT_TIMEOUT_MS = 45_000
const DOWNLOAD_TIMEOUT_MS = 180_000
// 导出创建要等查重事务结束，但必须短于数据库 statement_timeout（120 秒）。
export const EXPORT_TIMEOUT_MS = 90_000

// Keep export requests usable on plain-HTTP IP addresses, where older browsers
// do not expose crypto.randomUUID(). These keys provide request idempotency,
// not authentication, so a Math.random fallback is sufficient when Web Crypto
// is unavailable altogether.
export function createIdempotencyKey(
  source: Pick<Crypto, 'randomUUID' | 'getRandomValues'> | null = globalThis.crypto
): string {
  if (typeof source?.randomUUID === 'function') return source.randomUUID()
  const bytes = new Uint8Array(16)
  if (typeof source?.getRandomValues === 'function') source.getRandomValues(bytes)
  else for (let i = 0; i < bytes.length; i++) bytes[i] = Math.floor(Math.random() * 256)
  bytes[6] = (bytes[6] & 0x0f) | 0x40
  bytes[8] = (bytes[8] & 0x3f) | 0x80
  const hex = Array.from(bytes, (value) => value.toString(16).padStart(2, '0')).join('')
  return `${hex.slice(0, 8)}-${hex.slice(8, 12)}-${hex.slice(12, 16)}-${hex.slice(16, 20)}-${hex.slice(20)}`
}

async function request<T>(
  path: string,
  init: RequestInit,
  timeoutMs: number,
  consume: (response: Response) => Promise<T>,
  fallback = '请求失败'
): Promise<T> {
  const controller = new AbortController()
  let timeout: ReturnType<typeof setTimeout> | undefined
  const operation = (async () => {
    const response = await fetch('/api' + path, { ...init, signal: controller.signal })
    if (!response.ok) throw await responseError(response, fallback)
    return consume(response)
  })()
  const deadline = new Promise<never>((_, reject) => {
    timeout = setTimeout(() => {
      controller.abort()
      reject(new Error('请求超时，请检查网络后重试'))
    }, timeoutMs)
  })
  try {
    return await Promise.race([operation, deadline])
  } catch (error) {
    if (controller.signal.aborted) throw new Error('请求超时，请检查网络后重试')
    if (error instanceof TypeError) throw new Error('网络连接失败，请检查网络后重试')
    throw error
  } finally {
    if (timeout) clearTimeout(timeout)
  }
}

async function responseError(response: Response, fallback: string): Promise<Error> {
  if (response.status === 401) window.dispatchEvent(new Event('unauthorized'))
  const data = await response.json().catch(() => null)
  return new Error(data?.error || `${fallback}（${response.status}）`)
}

export async function api(
  path: string,
  method = 'GET',
  body?: unknown,
  key?: string,
  timeoutMs = DEFAULT_TIMEOUT_MS
): Promise<any> {
  const headers: Record<string, string> = {}
  if (method !== 'GET') headers['X-CSRF-Token'] = csrf
  if (body !== undefined && !(body instanceof FormData))
    headers['Content-Type'] = 'application/json'
  if (key) headers['Idempotency-Key'] = key
  return request(
    path,
    {
      method,
      headers,
      credentials: 'include',
      body: body instanceof FormData ? body : body === undefined ? undefined : JSON.stringify(body)
    },
    timeoutMs,
    (response) => (response.status === 204 ? Promise.resolve(null) : response.json())
  )
}

export async function download(path: string, name: string, timeoutMs = DOWNLOAD_TIMEOUT_MS) {
  const url = URL.createObjectURL(
    await request(
      path,
      { credentials: 'include' },
      timeoutMs,
      (response) => response.blob(),
      '下载失败'
    )
  )
  const anchor = document.createElement('a')
  anchor.href = url
  anchor.download = name
  document.body.appendChild(anchor)
  try {
    anchor.click()
  } finally {
    anchor.remove()
    setTimeout(() => URL.revokeObjectURL(url), 1000)
  }
}

export async function downloadPost(
  path: string,
  name: string,
  body: unknown,
  timeoutMs = DOWNLOAD_TIMEOUT_MS
) {
  const headers: Record<string, string> = {
    'Content-Type': 'application/json',
    'X-CSRF-Token': csrf
  }
  const url = URL.createObjectURL(
    await request(
      path,
      {
        method: 'POST',
        headers,
        credentials: 'include',
        body: JSON.stringify(body)
      },
      timeoutMs,
      (response) => response.blob(),
      '下载失败'
    )
  )
  const anchor = document.createElement('a')
  anchor.href = url
  anchor.download = name
  document.body.appendChild(anchor)
  try {
    anchor.click()
  } finally {
    anchor.remove()
    setTimeout(() => URL.revokeObjectURL(url), 1000)
  }
}
