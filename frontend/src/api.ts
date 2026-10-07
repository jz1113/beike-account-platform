export let csrf = ''
export const setCSRF = (value: string) => { csrf = value }

async function responseError(response: Response, fallback: string): Promise<Error> {
  if (response.status === 401) window.dispatchEvent(new Event('unauthorized'))
  const data = await response.json().catch(() => null)
  return new Error(data?.error || `${fallback}（${response.status}）`)
}

export async function api(path: string, method = 'GET', body?: unknown, key?: string): Promise<any> {
  const headers: Record<string, string> = {}
  if (method !== 'GET') headers['X-CSRF-Token'] = csrf
  if (body !== undefined && !(body instanceof FormData)) headers['Content-Type'] = 'application/json'
  if (key) headers['Idempotency-Key'] = key
  const response = await fetch('/api' + path, {
    method, headers, credentials: 'include',
    body: body instanceof FormData ? body : body === undefined ? undefined : JSON.stringify(body),
  })
  if (!response.ok) throw await responseError(response, '请求失败')
  return response.status === 204 ? null : response.json()
}

export async function download(path: string, name: string) {
  const response = await fetch('/api' + path, { credentials: 'include' })
  if (!response.ok) throw await responseError(response, '下载失败')
  const url = URL.createObjectURL(await response.blob())
  const anchor = document.createElement('a')
  anchor.href = url
  anchor.download = name
  document.body.appendChild(anchor)
  try { anchor.click() } finally {
    anchor.remove()
    setTimeout(() => URL.revokeObjectURL(url), 1000)
  }
}
