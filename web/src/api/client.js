const TOKEN_KEY = 'canteen_token'

// 客户端标识由构建时注入，默认 web。
// 服务端开启严格校验后，缺少这个请求头的调用会被拒绝。
const CLIENT_ID = (import.meta.env.VITE_CLIENT_ID || 'web').trim()

export function getToken() {
  try {
    return localStorage.getItem(TOKEN_KEY) || ''
  } catch {
    return ''
  }
}

export function setToken(token) {
  try {
    localStorage.setItem(TOKEN_KEY, token)
  } catch {
    // 隐私模式下写入失败，退化为仅当前页面有效
  }
}

export function clearToken() {
  try {
    localStorage.removeItem(TOKEN_KEY)
  } catch {
    // 忽略
  }
}

export class ApiError extends Error {
  constructor(message, status = 0, code = '') {
    super(message)
    this.name = 'ApiError'
    this.status = status
    this.code = code
  }
}

/**
 * 统一请求封装。
 * 401 时清除本地 token，让界面回到未登录状态。
 */
export async function api(path, options = {}) {
  const { method = 'GET', body, auth = true, timeout = 15000, raw = false } = options

  const headers = { 'X-Client-Id': CLIENT_ID }
  if (body !== undefined) headers['Content-Type'] = 'application/json'
  const token = getToken()
  if (auth && token) headers['Authorization'] = `Bearer ${token}`

  const controller = new AbortController()
  const timer = setTimeout(() => controller.abort(), timeout)

  let res
  try {
    res = await fetch(path, {
      method,
      headers,
      body: body === undefined ? undefined : JSON.stringify(body),
      signal: controller.signal,
      credentials: 'same-origin',
    })
  } catch (err) {
    throw new ApiError('网络连接失败，请检查网络', 0)
  } finally {
    clearTimeout(timer)
  }

  if (res.status === 204) return null

  let data = null
  try {
    data = await res.json()
  } catch {
    data = null
  }

  if (!res.ok) {
    if (res.status === 401) clearToken()
    const msg = (data && data.error) || '请求失败，请稍后重试'
    throw new ApiError(msg, res.status, (data && data.code) || '')
  }

  if (raw) return res
  return data
}
