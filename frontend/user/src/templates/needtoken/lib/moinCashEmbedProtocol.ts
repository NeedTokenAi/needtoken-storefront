/**
 * Moin.Cash 嵌入式收银台桥接协议（严格对齐 cash-project `moincash:embed:v1` / checkout-js v1.1.0）。
 *
 * - 零外部脚本依赖，彻底消除第三方 CDN 单点故障与白屏风险；
 * - 严格按 Origin + event.source + protocol + token 四重校验 postMessage（仅读自有属性，阻断原型链污染）；
 * - 视觉主题仅允许 cash-project v1.1.0 白名单内的 12 个纯视觉与无框融合 Token（含 `frameless` / `hideHeader`）。
 */

export const MOIN_EMBED_PROTOCOL = 'moincash:embed:v1' as const
export const DEFAULT_MOIN_EMBED_ORIGIN = 'https://moin.cash' as const
export const MOIN_EMBED_MIN_HEIGHT = 240
export const MOIN_EMBED_MAX_HEIGHT = 2400
export const MOIN_EMBED_LOAD_TIMEOUT_MS = 10_000
export const MOIN_INTENT_PRETRIGGER_TIMEOUT_MS = 6_000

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
  /** v1.1.0：去掉嵌入页内层卡片边框、圆角、阴影与冗余边距，原生融入宿主容器 */
  frameless?: boolean
  /** v1.1.0：隐藏嵌入页内部重复的「完成付款 / 应付金额」抬头（仍强制保留平台安全署名与沙箱/防误转警示） */
  hideHeader?: boolean
}

export interface MoinMethodSelectedDetail {
  method?: string
  category?: string
  [key: string]: unknown
}

export interface MoinAttemptCreatedDetail {
  attemptId?: string | null
  orderNo?: string | null
  method?: string
  [key: string]: unknown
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
  | { type: 'method_selected'; payload: MoinMethodSelectedDetail }
  | { type: 'attempt_created'; payload: MoinAttemptCreatedDetail }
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

function ownProp(obj: Record<string, unknown>, key: string): unknown {
  return Object.prototype.hasOwnProperty.call(obj, key) ? obj[key] : undefined
}

function cleanHexColor(value: unknown): string | undefined {
  if (typeof value !== 'string') return undefined
  const trimmed = value.trim()
  return STRICT_HEX_COLOR_RE.test(trimmed) ? trimmed : undefined
}

function cleanBooleanFlag(value: unknown): boolean | undefined {
  if (typeof value === 'boolean') return value
  if (typeof value !== 'string') return undefined
  const normalized = value.trim().toLowerCase()
  if (normalized === 'true' || normalized === '1') return true
  if (normalized === 'false' || normalized === '0') return false
  return undefined
}

/**
 * 严格白名单消毒纯视觉 Theme Token，仅读取对象自有属性，拒绝非 Hex 颜色、CSS 注入、原型链污染及品牌身份字段。
 */
export function sanitizeMoinVisualTheme(input: unknown): MoinVisualTheme {
  if (!input || typeof input !== 'object' || Array.isArray(input)) return {}
  const src = input as Record<string, unknown>
  const out: MoinVisualTheme = {}

  const colorScheme = ownProp(src, 'colorScheme')
  if (typeof colorScheme === 'string' && VALID_COLOR_SCHEMES.has(colorScheme.trim() as MoinColorScheme)) {
    out.colorScheme = colorScheme.trim() as MoinColorScheme
  }
  const themeColor = cleanHexColor(ownProp(src, 'themeColor'))
  if (themeColor) out.themeColor = themeColor
  const backgroundColor = cleanHexColor(ownProp(src, 'backgroundColor'))
  if (backgroundColor) out.backgroundColor = backgroundColor
  const surfaceColor = cleanHexColor(ownProp(src, 'surfaceColor'))
  if (surfaceColor) out.surfaceColor = surfaceColor
  const textColor = cleanHexColor(ownProp(src, 'textColor'))
  if (textColor) out.textColor = textColor
  const mutedTextColor = cleanHexColor(ownProp(src, 'mutedTextColor'))
  if (mutedTextColor) out.mutedTextColor = mutedTextColor
  const borderColor = cleanHexColor(ownProp(src, 'borderColor'))
  if (borderColor) out.borderColor = borderColor

  const buttonRadius = ownProp(src, 'buttonRadius')
  if (typeof buttonRadius === 'string' && VALID_RADII.has(buttonRadius.trim() as MoinButtonRadius)) {
    out.buttonRadius = buttonRadius.trim() as MoinButtonRadius
  }
  const fontFamily = ownProp(src, 'fontFamily')
  if (typeof fontFamily === 'string' && VALID_FONTS.has(fontFamily.trim() as MoinFontFamily)) {
    out.fontFamily = fontFamily.trim() as MoinFontFamily
  }
  const density = ownProp(src, 'density')
  if (typeof density === 'string' && VALID_DENSITIES.has(density.trim() as MoinDensity)) {
    out.density = density.trim() as MoinDensity
  }
  const frameless = cleanBooleanFlag(ownProp(src, 'frameless'))
  if (frameless !== undefined) out.frameless = frameless
  const hideHeader = cleanBooleanFlag(
    ownProp(src, 'hideHeader') ?? ownProp(src, 'hide_header') ?? ownProp(src, 'hide-header'),
  )
  if (hideHeader !== undefined) out.hideHeader = hideHeader
  return out
}

export interface NeedtokenMoinThemeOptions {
  /** 默认开启 v1.1.0 无框模式（从源头移除内层圆角卡片边框与冗余外边距） */
  frameless?: boolean
  /** 默认隐藏嵌入页内部重复的「完成付款 / 应付金额」抬头 */
  hideHeader?: boolean
}

/**
 * 将 NeedToken 浅/暗双主题映射为 moin.cash v1.1.0 嵌入式白名单纯视觉 Token（严格 6 位 #RRGGBB 安全 Hex）。
 * - 默认开启 `frameless: true` 与 `hideHeader: true`，从源头消除内层卡片边框与重复抬头；
 * - `backgroundColor` / `surfaceColor` 与外层弹窗/内嵌面板底色精确一致（亮色 `#ffffff`、暗色 `#0e1218`），
 *   同时在无框模式下为内部大类分组卡片与控件保留清晰柔和的 `borderColor`（亮 `#e2e8f0` / 暗 `#243041`）。
 */
export function buildNeedtokenMoinTheme(
  resolvedTheme: 'light' | 'dark',
  density: MoinDensity = 'comfortable',
  options: NeedtokenMoinThemeOptions = {},
): MoinVisualTheme {
  const frameless = options.frameless ?? true
  const hideHeader = options.hideHeader ?? true
  if (resolvedTheme === 'dark') {
    return sanitizeMoinVisualTheme({
      colorScheme: 'dark',
      themeColor: '#10b981',
      backgroundColor: '#0e1218',
      surfaceColor: '#0e1218',
      textColor: '#e8edf3',
      mutedTextColor: '#94a3b8',
      borderColor: frameless ? '#243041' : '#0e1218',
      buttonRadius: 'rounded',
      fontFamily: 'system',
      density,
      frameless,
      hideHeader,
    })
  }
  return sanitizeMoinVisualTheme({
    colorScheme: 'light',
    themeColor: '#059669',
    backgroundColor: '#ffffff',
    surfaceColor: '#ffffff',
    textColor: '#0f1714',
    mutedTextColor: '#52645c',
    borderColor: frameless ? '#e2e8f0' : '#ffffff',
    buttonRadius: 'rounded',
    fontFamily: 'system',
    density,
    frameless,
    hideHeader,
  })
}

/** `buildNeedtokenMoinTheme` 的协议载荷别名（用于 `postMessage set_theme` 与首帧 URL 参数对齐）。 */
export const buildMoinCashThemePayload = buildNeedtokenMoinTheme

export function buildMoinEmbedUrl(options: {
  embedOrigin?: string | null
  payUrl?: string | null
  locale?: unknown
  clientSecret: string
  theme?: MoinVisualTheme
  frameless?: boolean
  hideHeader?: boolean
}): string {
  const token = typeof options.clientSecret === 'string' ? options.clientSecret.trim() : ''
  if (!isValidMoinClientSecret(token)) {
    throw new Error('Invalid Moin.Cash client_secret format')
  }
  const origin = resolveMoinEmbedOrigin(options.embedOrigin, options.payUrl)
  const locale = normalizeMoinLocale(options.locale, 'en')
  const url = new URL(`/${encodeURIComponent(locale)}/embed/checkout/${encodeURIComponent(token)}`, origin)

  const sanitizedInputTheme = sanitizeMoinVisualTheme(options.theme)
  const safeTheme = sanitizeMoinVisualTheme({
    ...sanitizedInputTheme,
    frameless: sanitizedInputTheme.frameless ?? options.frameless ?? true,
    hideHeader: sanitizedInputTheme.hideHeader ?? options.hideHeader ?? true,
  })
  for (const [key, value] of Object.entries(safeTheme)) {
    if (typeof value === 'boolean') {
      url.searchParams.set(key, value ? '1' : '0')
    } else if (typeof value === 'string' && value) {
      url.searchParams.set(key, value)
    }
  }
  return url.toString()
}

/** `buildMoinEmbedUrl` 的协议命名别名，默认附加 `frameless=1&hideHeader=1`。 */
export const buildMoinCashEmbedUrl = buildMoinEmbedUrl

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
 * 严格解析来自 moin.cash 嵌入页的 `moincash:embed:v1` 事件信封（仅读自有属性）。
 */
export function parseMoinEmbedMessage(
  data: unknown,
  expectedClientSecret: string,
): ParsedMoinEmbedEvent | null {
  if (!data || typeof data !== 'object' || Array.isArray(data)) return null
  const msg = data as Record<string, unknown>
  if (ownProp(msg, 'protocol') !== MOIN_EMBED_PROTOCOL) return null

  const secret = expectedClientSecret.trim()
  const rawToken = ownProp(msg, 'token')
  if (secret && (typeof rawToken !== 'string' || rawToken !== secret)) {
    return null
  }

  const rawPayload = ownProp(msg, 'payload')
  const payload =
    rawPayload && typeof rawPayload === 'object' && !Array.isArray(rawPayload)
      ? (rawPayload as Record<string, unknown>)
      : {}

  switch (ownProp(msg, 'type')) {
    case 'ready':
      return { type: 'ready', payload: payload as MoinReadyDetail }
    case 'resize': {
      const height = clampMoinIframeHeight(ownProp(payload, 'height'))
      if (height === null) return null
      return { type: 'resize', height, payload }
    }
    case 'method_selected':
      return { type: 'method_selected', payload: payload as MoinMethodSelectedDetail }
    case 'attempt_created':
      return { type: 'attempt_created', payload: payload as MoinAttemptCreatedDetail }
    case 'status_changed': {
      const statusVal = ownProp(payload, 'status')
      const rawStatus = typeof statusVal === 'string' ? statusVal.trim().toLowerCase() : ''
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

export type MoinSessionInvalidatedReason = 'expired' | 'cancelled' | 'unavailable' | 'already_paid'

export type MoinIntentPretriggerOutcome =
  | {
      kind: 'mount_embed'
      nextActionType?: string
      attemptId?: string | null
      degraded?: boolean
      degradeReason?: string
    }
  | {
      kind: 'redirect'
      redirectUrl: string
      method: string
      attemptId?: string | null
    }
  | {
      kind: 'session_invalidated'
      reason: MoinSessionInvalidatedReason
      code?: string
      message?: string
    }
  | {
      kind: 'aborted'
    }

export interface PretriggerMoinIntentOptions {
  embedOrigin?: string | null
  payUrl?: string | null
  clientSecret: string
  method: string
  orderNo?: string | null
  paymentId?: number | string | null
  locale?: unknown
  timeoutMs?: number
  signal?: AbortSignal
  fetchImpl?: typeof fetch
}

const SELECTED_METHOD_RE = /^[a-z0-9][a-z0-9_-]{0,63}$/

function isSafeRedirectHttpUrl(rawUrl: unknown): rawUrl is string {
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

function sanitizeIdempotencySegment(raw: unknown, fallback: string, maxLen = 36): string {
  const cleaned = String(raw ?? '')
    .trim()
    .replace(/[^a-zA-Z0-9_-]/g, '_')
    .replace(/_+/g, '_')
    .replace(/^_|_$/g, '')
    .slice(0, maxLen)
  return cleaned || fallback
}

/**
 * 构造路径 A+ `POST /intents` 的确定性幂等键：`nt_intent_<orderNo>_<paymentId>_<method>`。
 */
export function buildMoinIntentIdempotencyKey(
  orderNo: string | null | undefined,
  paymentId: number | string | null | undefined,
  method: string,
): string {
  const safeOrder = sanitizeIdempotencySegment(orderNo, 'order', 40)
  const safePayment = sanitizeIdempotencySegment(paymentId, '0', 20)
  const safeMethod = sanitizeIdempotencySegment(method.toLowerCase(), 'method', 40)
  return `nt_intent_${safeOrder}_${safePayment}_${safeMethod}`.slice(0, 128)
}

/**
 * 校验客户端预选支付方式码是否合法（严格对齐后端 `NormalizePaymentMethod`）。
 */
export function normalizeMoinPaymentMethod(raw: unknown): string {
  if (typeof raw !== 'string') return ''
  const normalized = raw.trim().toLowerCase()
  return SELECTED_METHOD_RE.test(normalized) ? normalized : ''
}

/**
 * 判断本地保存的嵌入式会话 `expiresAt` 是否已过有效期。
 */
export function isMoinCashSessionExpired(expiresAt?: string | null, nowMs: number = Date.now()): boolean {
  if (!expiresAt) return false
  const ts = new Date(expiresAt).getTime()
  if (Number.isNaN(ts)) return false
  return ts <= nowMs
}

function readNestedObject(root: Record<string, unknown>, ...keys: string[]): Record<string, unknown> | null {
  for (const key of keys) {
    const candidate = ownProp(root, key)
    if (candidate && typeof candidate === 'object' && !Array.isArray(candidate)) {
      return candidate as Record<string, unknown>
    }
  }
  return null
}

function readFirstString(sources: Array<Record<string, unknown> | null | undefined>, keys: string[]): string {
  for (const src of sources) {
    if (!src) continue
    for (const key of keys) {
      const value = ownProp(src, key)
      if (typeof value === 'string' && value.trim()) {
        return value.trim()
      }
    }
  }
  return ''
}

function classifyTerminalIntentError(
  status: number,
  body: Record<string, unknown> | null,
): { reason: MoinSessionInvalidatedReason; code?: string; message?: string } | null {
  if (!body) return null
  const errObj = readNestedObject(body, 'error', 'data')
  const code = readFirstString([body, errObj], ['code', 'errorCode', 'error_code'])
  const message = readFirstString([body, errObj], ['message', 'detail', 'error'])
  const combined = `${code} ${message}`.toUpperCase()

  if (!combined.trim() && status >= 500) return null

  if (
    combined.includes('ALREADY_PAID') ||
    combined.includes('PAYMENT_REQUEST_PAID') ||
    combined.includes('SESSION_PAID') ||
    combined.includes('ALREADY_SETTLED') ||
    combined.includes('ALREADY_COMPLETED')
  ) {
    return { reason: 'already_paid', code: code || undefined, message: message || undefined }
  }

  if (
    combined.includes('EXPIRED') ||
    combined.includes('SESSION_EXPIRED') ||
    combined.includes('PAYMENT_REQUEST_EXPIRED')
  ) {
    return { reason: 'expired', code: code || undefined, message: message || undefined }
  }

  if (
    combined.includes('CANCELLED') ||
    combined.includes('CANCELED') ||
    combined.includes('VOIDED')
  ) {
    return { reason: 'cancelled', code: code || undefined, message: message || undefined }
  }

  if (status === 410) {
    return { reason: 'expired', code: code || undefined, message: message || undefined }
  }

  return null
}

function isSandboxStripeCopySimulation(
  body: Record<string, unknown>,
  dataObj: Record<string, unknown> | null,
  attemptObj: Record<string, unknown> | null,
  nextAction: Record<string, unknown> | null,
  redirectUrl: string,
): boolean {
  const kind = readFirstString([nextAction, attemptObj, dataObj, body], ['kind', 'provider', 'rail', 'flow', 'actionKind']).toLowerCase()
  if (kind === 'stripe_copy' || kind === 'stripe-copy' || kind === 'sandbox_stripe' || kind === 'mock_redirect') {
    return true
  }
  if (nextAction && ownProp(nextAction, 'simulated') === true) {
    return true
  }
  if (attemptObj && ownProp(attemptObj, 'simulated') === true && kind.includes('stripe')) {
    return true
  }
  try {
    const parsed = new URL(redirectUrl)
    if (parsed.pathname.includes('/embed/checkout/')) return true
  } catch {
    return true
  }
  return false
}

/**
 * 路径 A+：由买家浏览器直连 Moin.Cash 公开 CORS 接口
 * `POST {embedOrigin}/cash/v1/checkout/headless/{publicToken}/intents`，
 * 在挂载 iframe 前一步预建活跃 attempt：
 * - 返回 `redirect`（非沙箱 `stripe_copy`）→ 直接返回 `redirectUrl`，供宿主按设备策略直跳；
 * - 返回 `crypto_transfer` / `qr_code` / `stripe_copy` / `cash_popup` → 返回 `mount_embed`，
 *   随后挂载 iframe 由 `GET /bootstrap` 零额外 RTT 自动恢复 `activeAttempt`，0 点击直达图 5；
 * - 网络错误 / 超时 / 429 / 5xx → 无损平滑降级为 `mount_embed`（`degraded: true`），绝不阻断付款；
 * - 明确返回 `expired` / `cancelled` / `already_paid` → 返回 `session_invalidated`。
 *
 * 严禁发送 Authorization 或任何 Cookie（`credentials: 'omit'`）。
 */
export async function pretriggerMoinCashIntent(
  options: PretriggerMoinIntentOptions,
): Promise<MoinIntentPretriggerOutcome> {
  const token = typeof options.clientSecret === 'string' ? options.clientSecret.trim() : ''
  const method = normalizeMoinPaymentMethod(options.method)
  if (!isValidMoinClientSecret(token) || !method) {
    return { kind: 'mount_embed', degraded: true, degradeReason: 'invalid_params' }
  }

  const fetchFn = options.fetchImpl ?? (typeof globalThis.fetch === 'function' ? globalThis.fetch.bind(globalThis) : null)
  if (!fetchFn) {
    return { kind: 'mount_embed', degraded: true, degradeReason: 'fetch_unavailable' }
  }

  if (options.signal?.aborted) {
    return { kind: 'aborted' }
  }

  const origin = resolveMoinEmbedOrigin(options.embedOrigin, options.payUrl)
  const endpoint = new URL(
    `/cash/v1/checkout/headless/${encodeURIComponent(token)}/intents`,
    origin,
  ).toString()

  const controller = new AbortController()
  let timedOut = false
  const timeoutMs =
    typeof options.timeoutMs === 'number' && Number.isFinite(options.timeoutMs) && options.timeoutMs > 0
      ? options.timeoutMs
      : MOIN_INTENT_PRETRIGGER_TIMEOUT_MS

  const onExternalAbort = () => controller.abort()
  options.signal?.addEventListener('abort', onExternalAbort, { once: true })

  const timer = setTimeout(() => {
    timedOut = true
    controller.abort()
  }, timeoutMs)

  try {
    const response = await fetchFn(endpoint, {
      method: 'POST',
      mode: 'cors',
      credentials: 'omit',
      headers: {
        'Content-Type': 'application/json',
        'Idempotency-Key': buildMoinIntentIdempotencyKey(options.orderNo, options.paymentId, method),
        'X-Cash-Locale': normalizeMoinLocale(options.locale, 'en'),
      },
      body: JSON.stringify({ method }),
      signal: controller.signal,
    })

    let parsedBody: Record<string, unknown> | null = null
    try {
      const json = await response.json()
      if (json && typeof json === 'object' && !Array.isArray(json)) {
        parsedBody = json as Record<string, unknown>
      }
    } catch {
      parsedBody = null
    }

    if (!response.ok) {
      const terminal = classifyTerminalIntentError(response.status, parsedBody)
      if (terminal) {
        return { kind: 'session_invalidated', ...terminal }
      }
      return {
        kind: 'mount_embed',
        degraded: true,
        degradeReason: `http_${response.status}`,
      }
    }

    if (!parsedBody) {
      return { kind: 'mount_embed', degraded: true, degradeReason: 'empty_body' }
    }

    const dataObj = readNestedObject(parsedBody, 'data')
    const attemptObj = readNestedObject(dataObj ?? parsedBody, 'attempt', 'activeAttempt', 'active_attempt')
    const nextAction =
      readNestedObject(dataObj ?? parsedBody, 'nextAction', 'next_action') ||
      (attemptObj ? readNestedObject(attemptObj, 'nextAction', 'next_action') : null)

    const status = readFirstString([attemptObj, dataObj, parsedBody], ['status']).toLowerCase()
    if (status === 'paid' || status === 'settled') {
      return { kind: 'session_invalidated', reason: 'already_paid' }
    }
    if (status === 'expired') {
      return { kind: 'session_invalidated', reason: 'expired' }
    }
    if (status === 'cancelled' || status === 'canceled' || status === 'voided') {
      return { kind: 'session_invalidated', reason: 'cancelled' }
    }

    const attemptId = readFirstString([attemptObj, dataObj, parsedBody], ['attemptId', 'attempt_id', 'id']) || null
    const nextActionType = readFirstString([nextAction, dataObj, parsedBody], ['type', 'nextActionType', 'next_action_type']).toLowerCase()
    const redirectUrl = readFirstString([nextAction, dataObj, parsedBody], ['redirectUrl', 'redirect_url', 'url'])

    if (
      nextActionType === 'redirect' &&
      isSafeRedirectHttpUrl(redirectUrl) &&
      !isSandboxStripeCopySimulation(parsedBody, dataObj, attemptObj, nextAction, redirectUrl)
    ) {
      return {
        kind: 'redirect',
        redirectUrl,
        method,
        attemptId,
      }
    }

    return {
      kind: 'mount_embed',
      nextActionType: nextActionType || undefined,
      attemptId,
    }
  } catch (err: unknown) {
    if (options.signal?.aborted) {
      return { kind: 'aborted' }
    }
    if (timedOut) {
      return { kind: 'mount_embed', degraded: true, degradeReason: 'timeout' }
    }
    const name = err && typeof err === 'object' && 'name' in err ? String((err as { name?: unknown }).name) : ''
    if (name === 'AbortError') {
      return { kind: 'aborted' }
    }
    return { kind: 'mount_embed', degraded: true, degradeReason: 'network_error' }
  } finally {
    clearTimeout(timer)
    options.signal?.removeEventListener('abort', onExternalAbort)
  }
}
