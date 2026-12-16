export type HomePaymentBadgesMode = 'fiat_cards_only' | 'all' | 'hidden'

export const DEFAULT_HOME_PAYMENT_BADGES_MODE: HomePaymentBadgesMode = 'fiat_cards_only'

export interface HomePaymentBadgeMethod {
  key: 'visa' | 'mastercard' | 'alipay' | 'wechat' | 'usdt'
  asset: string
  width: number
  height: number
  isCard?: boolean
  noTranslate?: boolean
}

export interface HomePaymentBadgeNetwork {
  label: 'BEP20' | 'TRC20'
  asset: string
}

export const HOME_FIAT_CARD_METHODS: readonly HomePaymentBadgeMethod[] = [
  { key: 'visa', asset: '/payment/visa.svg', width: 28, height: 18, isCard: true, noTranslate: true },
  { key: 'mastercard', asset: '/payment/mastercard.svg', width: 28, height: 18, isCard: true, noTranslate: true },
  { key: 'alipay', asset: '/payment/alipay.svg', width: 20, height: 20 },
  { key: 'wechat', asset: '/payment/wechat.svg', width: 20, height: 20 },
] as const

export const HOME_ALL_METHODS: readonly HomePaymentBadgeMethod[] = [
  { key: 'alipay', asset: '/payment/alipay.svg', width: 20, height: 20 },
  { key: 'usdt', asset: '/payment/usdt.svg', width: 20, height: 20, noTranslate: true },
] as const

export const HOME_ALL_NETWORKS: readonly HomePaymentBadgeNetwork[] = [
  { label: 'BEP20', asset: '/payment/bnb.svg' },
  { label: 'TRC20', asset: '/payment/tron.svg' },
] as const

export function resolveHomePaymentBadgesMode(config: unknown): HomePaymentBadgesMode {
  if (!config || typeof config !== 'object' || Array.isArray(config)) {
    return DEFAULT_HOME_PAYMENT_BADGES_MODE
  }
  const display = (config as Record<string, unknown>).needtoken_display
  if (!display || typeof display !== 'object' || Array.isArray(display)) {
    return DEFAULT_HOME_PAYMENT_BADGES_MODE
  }
  const raw = (display as Record<string, unknown>).home_payment_badges_mode
  if (typeof raw !== 'string') {
    return DEFAULT_HOME_PAYMENT_BADGES_MODE
  }
  const normalized = raw.trim().toLowerCase()
  if (normalized === 'fiat_cards_only' || normalized === 'all' || normalized === 'hidden') {
    return normalized
  }
  return DEFAULT_HOME_PAYMENT_BADGES_MODE
}

export function resolveHomePaymentBadgesView(config: unknown): {
  mode: HomePaymentBadgesMode
  visible: boolean
  methods: readonly HomePaymentBadgeMethod[]
  networks: readonly HomePaymentBadgeNetwork[]
} {
  const mode = resolveHomePaymentBadgesMode(config)
  if (mode === 'hidden') {
    return { mode, visible: false, methods: [], networks: [] }
  }
  if (mode === 'all') {
    return { mode, visible: true, methods: HOME_ALL_METHODS, networks: HOME_ALL_NETWORKS }
  }
  return { mode, visible: true, methods: HOME_FIAT_CARD_METHODS, networks: [] }
}
