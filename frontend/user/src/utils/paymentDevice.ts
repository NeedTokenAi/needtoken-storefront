/**
 * 统一客户端设备与宿主内置容器探测（支付链路专用）。
 *
 * 判定顺序：强语义内置容器（Telegram Mini App / 微信 / 支付宝）优先于响应式能力与 UA 探测，
 * 避免仅靠脆弱 UA 字符串误判平板或桌面浏览器。
 */

export type PaymentClientDevice =
  | 'desktop'
  | 'mobile_browser'
  | 'wechat_inapp'
  | 'alipay_inapp'
  | 'telegram_miniapp'

export interface PaymentDeviceDetectEnv {
  userAgent?: string
  isTelegramMiniApp?: boolean
  matchesCoarseMobile?: boolean
  viewportWidth?: number
}

export type ExternalRedirectAction =
  | 'current_tab_assign'
  | 'telegram_open_link'
  | 'wechat_open_in_browser_guide'

export interface ExternalRedirectStrategy {
  action: ExternalRedirectAction
  url: string
}

const LOOPBACK_HOSTS = new Set(['localhost', '127.0.0.1', '[::1]', '::1'])
const MOBILE_UA_RE = /Android|iPhone|iPod|Windows Phone|Mobile/i

function readBrowserTelegramMiniAppFlag(): boolean {
  if (typeof window === 'undefined') return false
  const tg = (window as unknown as { Telegram?: { WebApp?: { initData?: unknown } } }).Telegram
  return typeof tg?.WebApp?.initData === 'string' && tg.WebApp.initData.trim().length > 0
}

function readBrowserCoarseMobileMatch(): boolean {
  if (typeof window === 'undefined' || typeof window.matchMedia !== 'function') return false
  try {
    return window.matchMedia('(pointer: coarse) and (max-width: 768px)').matches
  } catch {
    return false
  }
}

function readBrowserUserAgent(): string {
  if (typeof navigator === 'undefined') return ''
  return String(navigator.userAgent || '')
}

/**
 * 识别当前支付客户端设备与内置容器类型。
 */
export function detectPaymentClientDevice(env: PaymentDeviceDetectEnv = {}): PaymentClientDevice {
  const isTelegram = env.isTelegramMiniApp ?? readBrowserTelegramMiniAppFlag()
  if (isTelegram) return 'telegram_miniapp'

  const ua = typeof env.userAgent === 'string' ? env.userAgent : readBrowserUserAgent()
  if (/MicroMessenger/i.test(ua)) return 'wechat_inapp'
  if (/AlipayClient/i.test(ua)) return 'alipay_inapp'

  const coarseMobile =
    typeof env.matchesCoarseMobile === 'boolean'
      ? env.matchesCoarseMobile
      : readBrowserCoarseMobileMatch()
  if (coarseMobile) return 'mobile_browser'

  if (MOBILE_UA_RE.test(ua)) return 'mobile_browser'

  if (typeof env.viewportWidth === 'number' && Number.isFinite(env.viewportWidth) && env.viewportWidth > 0 && env.viewportWidth <= 768) {
    return 'mobile_browser'
  }

  return 'desktop'
}

/**
 * 校验外部支付跳转 URL 安全性：仅放行 https: 与本地开发 loopback http:，拒绝 javascript:/data:/带凭证 URL。
 */
export function isSafePaymentRedirectUrl(rawUrl: unknown): rawUrl is string {
  if (typeof rawUrl !== 'string') return false
  const trimmed = rawUrl.trim()
  if (!trimmed) return false
  try {
    const parsed = new URL(trimmed)
    if (parsed.username || parsed.password) return false
    if (parsed.protocol === 'https:') return true
    if (parsed.protocol === 'http:' && LOOPBACK_HOSTS.has(parsed.hostname.toLowerCase())) {
      return true
    }
    return false
  } catch {
    return false
  }
}

/**
 * 依据客户端设备容器与支付方式决定外部 redirectUrl 的安全打开策略。
 */
export function resolveExternalRedirectStrategy(params: {
  device: PaymentClientDevice
  method?: string | null
  redirectUrl: string
}): ExternalRedirectStrategy | null {
  if (!isSafePaymentRedirectUrl(params.redirectUrl)) return null
  const url = params.redirectUrl.trim()
  const method = String(params.method || '').trim().toLowerCase()

  if (params.device === 'telegram_miniapp') {
    return { action: 'telegram_open_link', url }
  }

  if (params.device === 'wechat_inapp' && (method === 'alipay' || method.startsWith('alipay'))) {
    return { action: 'wechat_open_in_browser_guide', url }
  }

  return { action: 'current_tab_assign', url }
}
