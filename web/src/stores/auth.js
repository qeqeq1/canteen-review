import { reactive } from 'vue'
import { api, getToken, setToken, clearToken } from '../api/client'

export const authState = reactive({
  ready: false,
  loggedIn: false,
  nickname: '',
})

export async function refreshMe() {
  if (!getToken()) {
    authState.loggedIn = false
    authState.nickname = ''
    authState.ready = true
    return
  }
  try {
    const data = await api('/api/auth/me')
    authState.loggedIn = !!data.logged_in
    authState.nickname = (data.user && data.user.nickname) || ''
  } catch {
    authState.loggedIn = false
    authState.nickname = ''
  } finally {
    authState.ready = true
  }
}

/**
 * App WebView 免登：用一次性 ticket 换本系统 token。
 * 返回值用于区分「票据失效」与「网络失败」。
 */
export async function consumeTicket(ticket) {
  const data = await api('/api/auth/webview-ticket', {
    method: 'POST',
    body: { ticket },
    auth: false,
  })
  setToken(data.token)
  authState.loggedIn = true
  authState.nickname = (data.user && data.user.nickname) || ''
  authState.ready = true
  return data
}

export function applyToken(token) {
  setToken(token)
  authState.ready = false
  return refreshMe()
}

export function goLogin(redirect) {
  const target = redirect ? `${location.pathname}${location.search}#${redirect}` : ''
  if (target) sessionStorage.setItem('login_redirect', target)
  location.href = '/api/auth/login'
}

export async function logout() {
  try {
    await api('/api/auth/logout', { method: 'POST', auth: false })
  } catch {
    // 忽略网络错误，本地状态照常清理
  }
  clearToken()
  authState.loggedIn = false
  authState.nickname = ''
}

export function takeLoginRedirect() {
  const target = sessionStorage.getItem('login_redirect')
  if (target) sessionStorage.removeItem('login_redirect')
  return target || ''
}
