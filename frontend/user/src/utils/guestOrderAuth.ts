export interface GuestOrderAuth {
  email: string
  order_password: string
}

const GUEST_ORDER_AUTH_KEY = 'guest_order_auth'
const GUEST_ORDER_AUTO_ISSUED_KEY = 'guest_order_auto_auth_order'
const AUTO_PASSWORD_ALPHABET = 'ABCDEFGHJKLMNPQRSTUVWXYZ23456789'
const AUTO_PASSWORD_DEFAULT_LENGTH = 12
const EMPTY_GUEST_ORDER_AUTH: GuestOrderAuth = {
  email: '',
  order_password: '',
}

type GuestOrderAuthStorage = 'sessionStorage' | 'localStorage'

let volatileGuestOrderAuth: GuestOrderAuth | null = null
let volatileAutoIssuedOrderNo = ''

const normalizeGuestOrderAuth = (auth: Partial<GuestOrderAuth>): GuestOrderAuth => ({
  email: typeof auth.email === 'string' ? auth.email : '',
  order_password: typeof auth.order_password === 'string' ? auth.order_password : '',
})

const cloneGuestOrderAuth = (auth: GuestOrderAuth): GuestOrderAuth => ({ ...auth })

const parseGuestOrderAuth = (raw: string | null): GuestOrderAuth | null => {
  if (!raw) return null
  try {
    const parsed = JSON.parse(raw) as Partial<GuestOrderAuth>
    return normalizeGuestOrderAuth(parsed)
  } catch {
    return null
  }
}

const readStorage = (storageName: GuestOrderAuthStorage, key: string): string | null => {
  try {
    return window[storageName].getItem(key)
  } catch {
    return null
  }
}

const writeStorage = (storageName: GuestOrderAuthStorage, key: string, value: string) => {
  try {
    window[storageName].setItem(key, value)
  } catch {
    // 浏览器禁用存储时由当前页面内存状态继续承接。
  }
}

const removeStorage = (storageName: GuestOrderAuthStorage, key: string) => {
  try {
    window[storageName].removeItem(key)
  } catch {
    // 浏览器禁用存储时只保留当前页面内存状态。
  }
}

// loadGuestOrderAuth 优先读取当前标签页的 sessionStorage，并执行一次旧版
// localStorage -> sessionStorage 迁移。迁移后立即删除长期存储中的游客凭据。
export const loadGuestOrderAuth = (): GuestOrderAuth => {
  if (typeof window === 'undefined') {
    return cloneGuestOrderAuth(EMPTY_GUEST_ORDER_AUTH)
  }
  if (volatileGuestOrderAuth) {
    return cloneGuestOrderAuth(volatileGuestOrderAuth)
  }

  const sessionRaw = readStorage('sessionStorage', GUEST_ORDER_AUTH_KEY)
  const legacyRaw = readStorage('localStorage', GUEST_ORDER_AUTH_KEY)
  const sessionAuth = parseGuestOrderAuth(sessionRaw)
  const legacyAuth = parseGuestOrderAuth(legacyRaw)
  const parsed = sessionAuth || legacyAuth

  if (parsed) {
    volatileGuestOrderAuth = cloneGuestOrderAuth(parsed)
  }
  if (!sessionAuth && legacyAuth) {
    writeStorage('sessionStorage', GUEST_ORDER_AUTH_KEY, JSON.stringify(legacyAuth))
  }
  if (legacyRaw !== null) {
    removeStorage('localStorage', GUEST_ORDER_AUTH_KEY)
  }
  return cloneGuestOrderAuth(volatileGuestOrderAuth || EMPTY_GUEST_ORDER_AUTH)
}

export const saveGuestOrderAuth = (auth: GuestOrderAuth) => {
  if (typeof window === 'undefined') return
  const normalized = normalizeGuestOrderAuth(auth)
  volatileGuestOrderAuth = cloneGuestOrderAuth(normalized)
  writeStorage('sessionStorage', GUEST_ORDER_AUTH_KEY, JSON.stringify(normalized))
  // 不回退到 localStorage，避免把游客订单凭据重新变成长生命周期数据。
  removeStorage('localStorage', GUEST_ORDER_AUTH_KEY)
}

export const clearGuestOrderAuth = () => {
  volatileGuestOrderAuth = null
  volatileAutoIssuedOrderNo = ''
  if (typeof window === 'undefined') return
  removeStorage('sessionStorage', GUEST_ORDER_AUTH_KEY)
  removeStorage('localStorage', GUEST_ORDER_AUTH_KEY)
  removeStorage('sessionStorage', GUEST_ORDER_AUTO_ISSUED_KEY)
  removeStorage('localStorage', GUEST_ORDER_AUTO_ISSUED_KEY)
}

/**
 * 使用浏览器 CSPRNG 生成无歧义高强度游客查单密码（默认 12 位，排除 0/O/1/I/l）。
 * 字符表长度恰为 32（2^5），按位掩码采样零模偏差；仅驻留内存与 sessionStorage。
 */
export const generateAutoGuestPassword = (
  length = AUTO_PASSWORD_DEFAULT_LENGTH,
  fillRandomBytes?: (bytes: Uint8Array) => void,
): string => {
  const safeLength = Math.max(8, Math.min(32, Math.floor(length) || AUTO_PASSWORD_DEFAULT_LENGTH))
  const bytes = new Uint8Array(safeLength)
  if (typeof fillRandomBytes === 'function') {
    fillRandomBytes(bytes)
  } else if (typeof globalThis !== 'undefined' && globalThis.crypto && typeof globalThis.crypto.getRandomValues === 'function') {
    globalThis.crypto.getRandomValues(bytes)
  } else {
    throw new Error('secure random generator unavailable')
  }
  let output = ''
  for (let i = 0; i < safeLength; i += 1) {
    output += AUTO_PASSWORD_ALPHABET[bytes[i]! & 31]!
  }
  return output
}

/**
 * 标记当前浏览器标签页会话中该订单使用了前端自动签发的查单密码，
 * 用于在 /pay 与 /guest/orders/:order_no 顶部渲染一次性复制横幅。
 * 严格仅存内存与 sessionStorage，绝不写入 localStorage。
 */
export const markGuestOrderAutoPasswordIssued = (orderNo: string) => {
  const normalized = String(orderNo || '').trim()
  volatileAutoIssuedOrderNo = normalized
  if (typeof window === 'undefined') return
  if (normalized) {
    writeStorage('sessionStorage', GUEST_ORDER_AUTO_ISSUED_KEY, normalized)
  } else {
    removeStorage('sessionStorage', GUEST_ORDER_AUTO_ISSUED_KEY)
  }
  removeStorage('localStorage', GUEST_ORDER_AUTO_ISSUED_KEY)
}

export const isGuestOrderAutoPasswordIssued = (orderNo: string): boolean => {
  const normalized = String(orderNo || '').trim()
  if (!normalized) return false
  const auth = loadGuestOrderAuth()
  if (!auth.email || !auth.order_password) return false
  if (volatileAutoIssuedOrderNo === normalized) return true
  if (typeof window === 'undefined') return false
  const stored = String(readStorage('sessionStorage', GUEST_ORDER_AUTO_ISSUED_KEY) || '').trim()
  if (stored === normalized) {
    volatileAutoIssuedOrderNo = stored
    return true
  }
  return false
}

export const clearGuestOrderAutoPasswordIssued = (orderNo?: string) => {
  const normalized = String(orderNo || '').trim()
  if (!normalized || volatileAutoIssuedOrderNo === normalized) {
    volatileAutoIssuedOrderNo = ''
  }
  if (typeof window === 'undefined') return
  if (!normalized || String(readStorage('sessionStorage', GUEST_ORDER_AUTO_ISSUED_KEY) || '').trim() === normalized) {
    removeStorage('sessionStorage', GUEST_ORDER_AUTO_ISSUED_KEY)
  }
  removeStorage('localStorage', GUEST_ORDER_AUTO_ISSUED_KEY)
}
