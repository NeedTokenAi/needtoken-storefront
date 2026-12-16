/**
 * Moin.Cash 嵌入式收银台桥接协议（严格对齐 cash-project `moincash:embed:v1`）。
 *
 * - 零外部脚本依赖，彻底消除第三方 CDN 单点故障与白屏风险；
 * - 严格按 Origin + event.source + protocol + token 四重校验 postMessage；
 * - 视觉主题仅允许 cash-project 白名单内的 10 个纯视觉 Token。
 */

export const MOIN_EMBED_PROTOCOL = 'moincash:embed:v1' as const
export const DEFAULT_MOIN_EMBED_ORIGIN = 'https://moin.cash' as const
export const MOIN_EMBED_MIN_HEIGHT = 240
export const MOIN_EMBED_MAX_HEIGHT = 2400
export const MOIN_EMBED_LOAD_TIMEOUT_MS = 10_000

/**
 * 与 `@moincash/checkout-js` 保持完全一致的 iframe 沙箱权限集合：
 * - allow-scripts / allow-same-origin / allow-forms：收银台交互与 Stripe-copy 沙箱模拟器
 * - allow-popups / allow-popups-to-escape-sandbox：Moin 余额/卡包安全同源弹窗
 * - allow-top-navigation-by-user-activation：外部法币/银行卡用户主动点击跳转
 */
export const MOIN_EMBED_IFRAME_SANDBOX =
  'allow-scripts allow-same-origin allow-forms allow-popups allow-popups-to-escape-sandbox allow-top-navigation-by-user-activation'

export const STRICT_HEX_COLOR_RE = /^#(?:[0-9a-fA-F]{3,4}|[0-9a-fA-F]{6}|[0-9a-fA-F]{8})$/
const CLIENT_SECRET_RE = /^[a-zA-Z0-9_-]{8,128}$/

export type MoinEmbedLocale = 'zh-CN' | 'zh-TW' | 'en' | 'es' | 'ru'
export type MoinEmbedMode = 'inline' | 'modal'
export type MoinColorScheme = 'light' | 'dark' | 'auto'
export type MoinButtonRadius = 'rounded' | 'pill' | 'square'
export type MoinFontFamily = 'system' | 'inter' | 'noto-sans' | 'mono'
export type MoinDensity = 'compact' | 'comfortable'
export type MoinBridgeStatus = 'pending' | 'seen' | 'paid' | 'settled' | 'expired' | 'cancelled'

export interface MoinVisualTheme {
  colorScheme?: MoinColorScheme
  themeColor?: string
  backgroundColor?: string
  surfaceColor?: string
  textColor?: string
  mutedTextColor?: string
  borderColor?: string
  buttonRadius?: MoinButtonRadius
  fontFamily?: MoinFontFamily
  density?: MoinDensity
}

export interface MoinReadyDetail {
  locale?: string
  uiMode?: string
  theme?: 'light' | 'dark'
  state?: string
  methodCount?: number
  defaultMethod?: string | null
  [key: string]: unknown
}

export interface MoinStatusDetail {
  status: MoinBridgeStatus
  rawStatus?: string
  attemptId?: string | null
  orderNo?: string | null
  confirmations?: number
  requiredConfirmations?: number
  txHash?: string | null
  [key: string]: unknown
}

export interface MoinPaidDetail {
  status?: 'paid' | 'settled'
  attemptId?: string | null
  orderNo?: string | null
  returnUrl?: string | null
  [key: string]: unknown
}

export interface MoinCancelDetail {
  reason?: string
  attemptId?: string | null
  cancelUrl?: string | null
  [key: string]: unknown
}

export interface MoinUnavailableDetail {
  reason?: string
  [key: string]: unknown
}

export interface MoinErrorDetail {
  code?: string
  message?: string
  [key: string]: unknown
}

export type ParsedMoinEmbedEvent =
  | { type: 'ready'; payload: MoinReadyDetail }
  | { type: 'resize'; height: number; payload: Record<string, unknown> }
  | { type: 'status'; payload: MoinStatusDetail }
  | { type: 'paid'; payload: MoinPaidDetail }
  | { type: 'cancel'; payload: MoinCancelDetail }
  | { type: 'unavailable'; payload: MoinUnavailableDetail }
  | { type: 'error'; payload: MoinErrorDetail }
  | { type: 'dismiss_requested'; payload: Record<string, unknown> }

export type MoinHostCommandType = 'set_theme' | 'set_locale' | 'refresh'

export interface MoinHostCommandEnvelope {
  protocol: typeof MOIN_EMBED_PROTOCOL
  type: MoinHostCommandType
  payload: Record<string, unknown>
}

export interface EmbeddedPaymentCandidate {
  provider_type?: unknown
  checkout_ui_mode?: unknown
  client_secret?: unknown
  embed_origin?: unknown
  pay_url?: unknown
}

export interface EmbeddedCheckoutAmountSource {
  payable_amount?: string | number | null
  online_pay_amount?: string | number | null
  currency?: string | null
  fee_amount?: string | number | null
  fee_policy?: string | null
  order?: {
    total_amount?: string | number | null
    currency?: string | null
  } | null
}

export interface ResolvedEmbeddedCheckoutAmounts {
  settlementAmountRaw: string
  settlementCurrency: string
  orderAmountRaw: string
  orderCurrency: string
  isCrossCurrency: boolean
  amountDisplay: string
  orderAmountDisplay: string
}

function readNonEmptyAmount(value: unknown): string {
  if (value === null || value === undefined) return ''
  return String(value).trim()
}

function normalizeCurrencyCode(value: unknown): string {
  if (typeof value !== 'string') return ''
  return value.trim().toUpperCase()
}

/**
 * 解析嵌入式收银台弹窗与摘要的结算金额和原订单金额。
 * - 主结算金额优先读取 `payable_amount`（回落 `online_pay_amount` / `order.total_amount`），
 *   币种优先读取 `currency`（回落 `order.currency` / `fallbackCurrency`）；
 * - 仅在发生跨币种换汇（例如订单 33.28 CNY 换汇为 4.66 USD）时返回原订单金额用于柔和辅显。
 */
export function resolveEmbeddedCheckoutAmounts(
  source: EmbeddedCheckoutAmountSource | null | undefined,
  fallbackCurrency: string,
  formatPrice: (amount: string, currency?: string) => string,
): ResolvedEmbeddedCheckoutAmounts {
  const fallbackCur = normalizeCurrencyCode(fallbackCurrency)
  const orderCurrency = normalizeCurrencyCode(source?.order?.currency) || fallbackCur
  const settlementCurrency = normalizeCurrencyCode(source?.currency) || orderCurrency

  const payableRaw = readNonEmptyAmount(source?.payable_amount)
  const onlineRaw = readNonEmptyAmount(source?.online_pay_amount)
  const orderTotalRaw = readNonEmptyAmount(source?.order?.total_amount)

  const settlementAmountRaw = payableRaw || onlineRaw || orderTotalRaw
  const orderAmountRaw = onlineRaw || orderTotalRaw

  const isCrossCurrency = Boolean(
    settlementAmountRaw &&
    orderAmountRaw &&
    settlementCurrency &&
    orderCurrency &&
    settlementCurrency !== orderCurrency,
  )

  return {
    settlementAmountRaw,
    settlementCurrency,
    orderAmountRaw,
    orderCurrency,
    isCrossCurrency,
    amountDisplay: settlementAmountRaw ? formatPrice(settlementAmountRaw, settlementCurrency) : '',
    orderAmountDisplay: isCrossCurrency ? formatPrice(orderAmountRaw, orderCurrency) : '',
  }
}

const VALID_COLOR_SCHEMES = new Set<MoinColorScheme>(['light', 'dark', 'auto'])
const VALID_RADII = new Set<MoinButtonRadius>(['rounded', 'pill', 'square'])
const VALID_FONTS = new Set<MoinFontFamily>(['system', 'inter', 'noto-sans', 'mono'])
const VALID_DENSITIES = new Set<MoinDensity>(['compact', 'comfortable'])
const VALID_STATUSES = new Set<MoinBridgeStatus>(['pending', 'seen', 'paid', 'settled', 'expired', 'cancelled'])
const LOOPBACK_HOSTS = new Set(['localhost', '127.0.0.1', '[::1]', '::1'])

export function isValidMoinClientSecret(value: unknown): value is string {
  return typeof value === 'string' && CLIENT_SECRET_RE.test(value.trim())
}

export function isEmbeddedMoinCashPayment(payment?: EmbeddedPaymentCandidate | null): boolean {
  if (!payment || typeof payment !== 'object') return false
  const uiMode = String(payment.checkout_ui_mode || '').trim().toLowerCase()
  if (uiMode !== 'embedded') return false
  const provider = String(payment.provider_type || '').trim().toLowerCase()
  if (provider !== '' && provider !== 'moincash') return false
  return isValidMoinClientSecret(payment.client_secret)
}

/**
 * 将 Storefront 语言代码（zh-CN / zh-TW / en-US）精确映射为 moin.cash 支持的白名单 locale。
 */
export function normalizeMoinLocale(value: unknown, fallback: MoinEmbedLocale = 'en'): MoinEmbedLocale {
  if (typeof value !== 'string') return fallback
  const trimmed = value.trim()
  if (!trimmed) return fallback
  const lower = trimmed.toLowerCase().replace(/_/g, '-')
  if (lower === 'zh-cn' || lower === 'zh-hans' || lower === 'zh-sg' || lower === 'zh') return 'zh-CN'
  if (lower === 'zh-tw' || lower === 'zh-hk' || lower === 'zh-mo' || lower === 'zh-hant') return 'zh-TW'
  if (lower === 'en' || lower.startsWith('en-')) return 'en'
  if (lower === 'es' || lower.startsWith('es-')) return 'es'
  if (lower === 'ru' || lower.startsWith('ru-')) return 'ru'
  return fallback
}

function tryParseSafeOrigin(candidate?: string | null): string | null {
  const raw = typeof candidate === 'string' ? candidate.trim() : ''
  if (!raw) return null
  try {
    const parsed = new URL(raw)
    if (parsed.origin === 'null') return null
    if (parsed.username || parsed.password) return null
    if (parsed.protocol === 'https:') return parsed.origin
    if (parsed.protocol === 'http:' && LOOPBACK_HOSTS.has(parsed.hostname.toLowerCase())) {
      return parsed.origin
    }
    return null
  } catch {
    return null
  }
}

/**
 * 解析可信嵌入 Origin：优先显式 embedOrigin，其次从 payUrl 派生，最后回落 `https://moin.cash`。
 */
export function resolveMoinEmbedOrigin(
  embedOrigin?: string | null,
  payUrl?: string | null,
  fallback: string = DEFAULT_MOIN_EMBED_ORIGIN,
): string {
  return (
    tryParseSafeOrigin(embedOrigin) ||
    tryParseSafeOrigin(payUrl) ||
    tryParseSafeOrigin(fallback) ||
    DEFAULT_MOIN_EMBED_ORIGIN
  )
}

interface OriginLike {
  opaque?: boolean
  isSameOrigin(other: OriginLike): boolean
}

interface OriginCtor {
  from(value: unknown): OriginLike
}

/**
 * 严格比对跨窗口 postMessage 的发送方 Origin，显式拒绝 opaque `"null"` 与伪造来源。
 */
export function isTrustedMoinOrigin(
  eventOrOrigin: { origin?: unknown } | string,
  expectedOrigin: string,
): boolean {
  const trustedOrigin = tryParseSafeOrigin(expectedOrigin)
  if (!trustedOrigin) return false

  const OriginApi = (globalThis as unknown as { Origin?: OriginCtor }).Origin
  if (OriginApi && typeof OriginApi.from === 'function') {
    try {
      const trusted = OriginApi.from(trustedOrigin)
      let sender: OriginLike
      try {
        sender = OriginApi.from(eventOrOrigin)
      } catch {
        const rawOrigin = typeof eventOrOrigin === 'string' ? eventOrOrigin : eventOrOrigin?.origin
        if (typeof rawOrigin !== 'string' || !rawOrigin || rawOrigin === 'null') return false
        sender = OriginApi.from(rawOrigin)
      }
      if (sender.opaque) return false
      return sender.isSameOrigin(trusted)
    } catch {
      return false
    }
  }

  const rawOrigin = typeof eventOrOrigin === 'string' ? eventOrOrigin : eventOrOrigin?.origin
  if (typeof rawOrigin !== 'string' || !rawOrigin || rawOrigin === 'null') return false
  try {
    const parsedSender = new URL(rawOrigin)
    return parsedSender.origin !== 'null' && parsedSender.origin === trustedOrigin
  } catch {
    return false
  }
}

function cleanHexColor(value: unknown): string | undefined {
  if (typeof value !== 'string') return undefined
  const trimmed = value.trim()
  return STRICT_HEX_COLOR_RE.test(trimmed) ? trimmed : undefined
}

/**
 * 严格白名单消毒纯视觉 Theme Token，拒绝非 Hex 颜色、CSS 注入及品牌身份字段。
 */
export function sanitizeMoinVisualTheme(input: unknown): MoinVisualTheme {
  if (!input || typeof input !== 'object' || Array.isArray(input)) return {}
  const src = input as Record<string, unknown>
  const out: MoinVisualTheme = {}

  if (typeof src.colorScheme === 'string' && VALID_COLOR_SCHEMES.has(src.colorScheme.trim() as MoinColorScheme)) {
    out.colorScheme = src.colorScheme.trim() as MoinColorScheme
  }
  const themeColor = cleanHexColor(src.themeColor)
  if (themeColor) out.themeColor = themeColor
  const backgroundColor = cleanHexColor(src.backgroundColor)
  if (backgroundColor) out.backgroundColor = backgroundColor
  const surfaceColor = cleanHexColor(src.surfaceColor)
  if (surfaceColor) out.surfaceColor = surfaceColor
  const textColor = cleanHexColor(src.textColor)
  if (textColor) out.textColor = textColor
  const mutedTextColor = cleanHexColor(src.mutedTextColor)
  if (mutedTextColor) out.mutedTextColor = mutedTextColor
  const borderColor = cleanHexColor(src.borderColor)
  if (borderColor) out.borderColor = borderColor

  if (typeof src.buttonRadius === 'string' && VALID_RADII.has(src.buttonRadius.trim() as MoinButtonRadius)) {
    out.buttonRadius = src.buttonRadius.trim() as MoinButtonRadius
  }
  if (typeof src.fontFamily === 'string' && VALID_FONTS.has(src.fontFamily.trim() as MoinFontFamily)) {
    out.fontFamily = src.fontFamily.trim() as MoinFontFamily
  }
  if (typeof src.density === 'string' && VALID_DENSITIES.has(src.density.trim() as MoinDensity)) {
    out.density = src.density.trim() as MoinDensity
  }
  return out
}

/**
 * 将 NeedToken 浅/暗双主题映射为 moin.cash 嵌入式白名单纯视觉 Token（严格 6 位 #RRGGBB 安全 Hex）。
 * - `backgroundColor` / `surfaceColor` / `borderColor` 均与外层弹窗面板色保持一致（亮色 `#ffffff`、暗色 `#0e1218`），
 *   消除四层套娃边框并实现无缝隐边融合，同时避免 8 位透明 Hex 在部分边界场景下的兼容风险。
 */
export function buildNeedtokenMoinTheme(
  resolvedTheme: 'light' | 'dark',
  density: MoinDensity = 'comfortable',
): MoinVisualTheme {
  if (resolvedTheme === 'dark') {
    return sanitizeMoinVisualTheme({
      colorScheme: 'dark',
      themeColor: '#10b981',
      backgroundColor: '#0e1218',
      surfaceColor: '#0e1218',
      textColor: '#e8edf3',
      mutedTextColor: '#94a3b8',
      borderColor: '#0e1218',
      buttonRadius: 'rounded',
      fontFamily: 'system',
      density,
    })
  }
  return sanitizeMoinVisualTheme({
    colorScheme: 'light',
    themeColor: '#059669',
    backgroundColor: '#ffffff',
    surfaceColor: '#ffffff',
    textColor: '#0f1714',
    mutedTextColor: '#52645c',
    borderColor: '#ffffff',
    buttonRadius: 'rounded',
    fontFamily: 'system',
    density,
  })
}

export function buildMoinEmbedUrl(options: {
  embedOrigin?: string | null
  payUrl?: string | null
  locale?: unknown
  clientSecret: string
  theme?: MoinVisualTheme
}): string {
  const token = typeof options.clientSecret === 'string' ? options.clientSecret.trim() : ''
  if (!isValidMoinClientSecret(token)) {
    throw new Error('Invalid Moin.Cash client_secret format')
  }
  const origin = resolveMoinEmbedOrigin(options.embedOrigin, options.payUrl)
  const locale = normalizeMoinLocale(options.locale, 'en')
  const url = new URL(`/${encodeURIComponent(locale)}/embed/checkout/${encodeURIComponent(token)}`, origin)

  const safeTheme = sanitizeMoinVisualTheme(options.theme)
  for (const [key, value] of Object.entries(safeTheme)) {
    if (value) {
      url.searchParams.set(key, value)
    }
  }
  return url.toString()
}

export function clampMoinIframeHeight(rawHeight: unknown): number | null {
  const value = typeof rawHeight === 'number' ? rawHeight : Number(rawHeight)
  if (!Number.isFinite(value) || value <= 0) return null
  return Math.max(MOIN_EMBED_MIN_HEIGHT, Math.min(MOIN_EMBED_MAX_HEIGHT, Math.ceil(value)))
}

export function buildMoinHostCommand(
  type: MoinHostCommandType,
  payload: Record<string, unknown> = {},
): MoinHostCommandEnvelope {
  return {
    protocol: MOIN_EMBED_PROTOCOL,
    type,
    payload,
  }
}

/**
 * 严格解析来自 moin.cash 嵌入页的 `moincash:embed:v1` 事件信封。
 */
export function parseMoinEmbedMessage(
  data: unknown,
  expectedClientSecret: string,
): ParsedMoinEmbedEvent | null {
  if (!data || typeof data !== 'object' || Array.isArray(data)) return null
  const msg = data as {
    protocol?: unknown
    type?: unknown
    token?: unknown
    payload?: unknown
  }
  if (msg.protocol !== MOIN_EMBED_PROTOCOL) return null

  const secret = expectedClientSecret.trim()
  if (secret && (typeof msg.token !== 'string' || msg.token !== secret)) {
    return null
  }

  const payload =
    msg.payload && typeof msg.payload === 'object' && !Array.isArray(msg.payload)
      ? (msg.payload as Record<string, unknown>)
      : {}

  switch (msg.type) {
    case 'ready':
      return { type: 'ready', payload: payload as MoinReadyDetail }
    case 'resize': {
      const height = clampMoinIframeHeight(payload.height)
      if (height === null) return null
      return { type: 'resize', height, payload }
    }
    case 'status_changed': {
      const rawStatus = typeof payload.status === 'string' ? payload.status.trim().toLowerCase() : ''
      if (!VALID_STATUSES.has(rawStatus as MoinBridgeStatus)) return null
      return {
        type: 'status',
        payload: {
          ...payload,
          status: rawStatus as MoinBridgeStatus,
        },
      }
    }
    case 'completed':
      return { type: 'paid', payload: payload as MoinPaidDetail }
    case 'cancelled':
      return { type: 'cancel', payload: payload as MoinCancelDetail }
    case 'unavailable':
      return { type: 'unavailable', payload: payload as MoinUnavailableDetail }
    case 'error':
      return { type: 'error', payload: payload as MoinErrorDetail }
    case 'dismiss_requested':
      return { type: 'dismiss_requested', payload }
    default:
      return null
  }
}
