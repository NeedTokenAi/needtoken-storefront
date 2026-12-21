import { amountToCents } from '../../../utils/money.ts'
import { paymentMarks, type PaymentMark } from './paymentMarks.ts'

/**
 * 统一前台支付方式目录（商品页一屏结账 + `/pay` 支付页共用）。
 *
 * 职责：
 * 1. 将后端 `payment_channels`（含 MoinCash 动态发现的 `supported_methods` 与独立直连渠道）
 *    归一化为「支付大类 Tab + 加密网络胶囊」两级选择模型；
 * 2. 同大类 + 同网络冲突时，启用的独立直连渠道优先于聚合渠道，杜绝重复 Tab；
 * 3. Tab 名称严格走标准化三语 key，绝不把运维内部名称（如 `MoinCash 沙盒 (sandbox)`）暴露给买家；
 * 4. MoinCash `supported_methods` 为空（降级态）时，平滑回落为中性「在线收银台」，
 *    绝不因历史 `channel_type="usdt"` 错配成纯 USDT 图标与文案；
 * 5. 多链加密大类按固定优先级排序（BEP20 → Polygon → TRC20 → Arbitrum → Solana → Base → ERC20），
 *    并在 `localStorage` 记忆用户上次所选网络。
 */

export interface GatewaySupportedMethod {
  method: string
  category?: string
  display_name?: string
  symbol?: string | null
  network?: string | null
  min_amount?: string | null
  max_amount?: string | null
  currencies?: string[] | null
  requires_kyc?: boolean
}

export interface RawPaymentChannel {
  id: number
  name?: string
  provider_type?: string
  channel_type?: string
  interaction_mode?: string
  icon?: string
  min_amount?: string | number | null
  max_amount?: string | number | null
  hide_amount_out_range?: boolean
  fee_policy?: string
  fee_rate?: string | number | null
  fixed_fee?: string | number | null
  promo_badge?: string
  discount_badge?: string
  payment_environment?: string
  ui_mode?: string
  supported_methods?: GatewaySupportedMethod[]
  is_active?: boolean
  [key: string]: unknown
}

export type CheckoutPaymentStandardGroupKey =
  | 'alipay'
  | 'usdt'
  | 'wechat'
  | 'card'
  | 'usdc'
  | 'paypal'
  | 'unionpay'
  | 'balance'
  | 'crypto'
  | 'online_checkout'

export type CheckoutPaymentGroupKey = CheckoutPaymentStandardGroupKey | `custom_${string}`

export type CheckoutPaymentFallbackIconKind = 'coins' | 'card' | 'wallet' | 'checkout'

export interface CheckoutPaymentOption {
  key: string
  groupKey: CheckoutPaymentGroupKey
  channelId: number
  channel: RawPaymentChannel
  providerType: string
  /** 提交给后端 create-and-pay / payments 的精确 `payment_method`；独立直连渠道为空串 */
  paymentMethod: string
  networkKey: string
  networkLabel: string
  networkIconSrc: string
  isDirectChannel: boolean
  isSandbox: boolean
  uiMode: string
  minAmount: string
  maxAmount: string
  disabled: boolean
  disabledHint: string
  descriptionKey: string
  descriptionParams?: Record<string, string>
  feeRate: string
  fixedFee: string
  feePolicy: string
  promoBadge: string
  sortPriority: number
}

export interface CheckoutPaymentGroup {
  key: CheckoutPaymentGroupKey
  labelKey: string
  fallbackLabel: string
  iconSrc: string
  fallbackIconKind: CheckoutPaymentFallbackIconKind
  showNetworkRow: boolean
  options: CheckoutPaymentOption[]
  allDisabled: boolean
  badgeText: string
  badgeTone: 'promo' | 'fee' | 'neutral'
}

export interface BuildCheckoutPaymentCatalogOptions {
  targetAmountCents?: number | null
  targetCurrency?: string
  isChannelDisabled?: (channel: RawPaymentChannel) => boolean
  getChannelLimitHint?: (channel: RawPaymentChannel) => string
  formatMethodLimitHint?: (params: {
    minAmount?: string
    maxAmount?: string
    currency?: string
  }) => string
  formatChannelFeeText?: (channel: RawPaymentChannel) => string
  resolveIconUrl?: (rawIcon: string) => string
}

export interface CheckoutPaymentSelection {
  groupKey: CheckoutPaymentGroupKey | ''
  optionKey: string
  channelId: number | null
  paymentMethod: string
  group: CheckoutPaymentGroup | null
  option: CheckoutPaymentOption | null
}

interface NetworkVisualMeta {
  key: string
  label: string
  iconSrc: string
  order: number
}

const NETWORK_CATALOG: Record<string, NetworkVisualMeta> = {
  bsc: { key: 'bep20', label: 'BEP20', iconSrc: '/payment/bnb.svg', order: 1 },
  bep20: { key: 'bep20', label: 'BEP20', iconSrc: '/payment/bnb.svg', order: 1 },
  bnb: { key: 'bep20', label: 'BEP20', iconSrc: '/payment/bnb.svg', order: 1 },
  polygon: { key: 'polygon', label: 'Polygon', iconSrc: '/payment/polygon.svg', order: 2 },
  matic: { key: 'polygon', label: 'Polygon', iconSrc: '/payment/polygon.svg', order: 2 },
  tron: { key: 'trc20', label: 'TRC20', iconSrc: '/payment/tron.svg', order: 3 },
  trc20: { key: 'trc20', label: 'TRC20', iconSrc: '/payment/tron.svg', order: 3 },
  arbitrum: { key: 'arbitrum', label: 'Arbitrum', iconSrc: '/payment/arbitrum.svg', order: 4 },
  arb: { key: 'arbitrum', label: 'Arbitrum', iconSrc: '/payment/arbitrum.svg', order: 4 },
  solana: { key: 'solana', label: 'Solana', iconSrc: '/payment/solana.svg', order: 5 },
  sol: { key: 'solana', label: 'Solana', iconSrc: '/payment/solana.svg', order: 5 },
  base: { key: 'base', label: 'Base', iconSrc: '/payment/base.svg', order: 6 },
  ethereum: { key: 'erc20', label: 'ERC20', iconSrc: '/payment/eth.svg', order: 7 },
  erc20: { key: 'erc20', label: 'ERC20', iconSrc: '/payment/eth.svg', order: 7 },
  eth: { key: 'erc20', label: 'ERC20', iconSrc: '/payment/eth.svg', order: 7 },
  'tron-nile': { key: 'trc20-nile', label: 'TRC20 (Nile)', iconSrc: '/payment/tron.svg', order: 8 },
  'bsc-testnet': { key: 'bep20-testnet', label: 'BEP20 (Testnet)', iconSrc: '/payment/bnb.svg', order: 9 },
}

const STANDARD_GROUP_ORDER: Record<CheckoutPaymentStandardGroupKey, number> = {
  alipay: 1,
  usdt: 2,
  wechat: 3,
  card: 4,
  usdc: 5,
  paypal: 6,
  unionpay: 7,
  balance: 8,
  crypto: 9,
  online_checkout: 10,
}

const STANDARD_GROUP_META: Record<
  CheckoutPaymentStandardGroupKey,
  { labelKey: string; iconSrc: string; fallbackIconKind: CheckoutPaymentFallbackIconKind }
> = {
  alipay: {
    labelKey: 'needtoken.offerPage.paymentGroups.alipay',
    iconSrc: '/payment/alipay.svg',
    fallbackIconKind: 'checkout',
  },
  wechat: {
    labelKey: 'needtoken.offerPage.paymentGroups.wechat',
    iconSrc: '/payment/wechat.svg',
    fallbackIconKind: 'checkout',
  },
  usdt: {
    labelKey: 'needtoken.offerPage.paymentGroups.usdt',
    iconSrc: '/payment/usdt.svg',
    fallbackIconKind: 'coins',
  },
  usdc: {
    labelKey: 'needtoken.offerPage.paymentGroups.usdc',
    iconSrc: '/payment/usdc.svg',
    fallbackIconKind: 'coins',
  },
  card: {
    labelKey: 'needtoken.offerPage.paymentGroups.card',
    iconSrc: '',
    fallbackIconKind: 'card',
  },
  paypal: {
    labelKey: 'needtoken.offerPage.paymentGroups.paypal',
    iconSrc: '/payment/paypal.svg',
    fallbackIconKind: 'checkout',
  },
  unionpay: {
    labelKey: 'needtoken.offerPage.paymentGroups.unionpay',
    iconSrc: '',
    fallbackIconKind: 'card',
  },
  balance: {
    labelKey: 'needtoken.offerPage.paymentGroups.balance',
    iconSrc: '',
    fallbackIconKind: 'wallet',
  },
  crypto: {
    labelKey: 'needtoken.offerPage.paymentGroups.crypto',
    iconSrc: '',
    fallbackIconKind: 'coins',
  },
  online_checkout: {
    labelKey: 'needtoken.offerPage.paymentGroups.onlineCheckout',
    iconSrc: '',
    fallbackIconKind: 'checkout',
  },
}

const PREFERRED_NETWORK_STORAGE_PREFIX = 'nt_preferred_pay_network:'

function sanitizeText(raw: unknown, maxLen = 48): string {
  if (typeof raw !== 'string') return ''
  return raw.replace(/[\u0000-\u001f\u007f]/g, '').trim().slice(0, maxLen)
}

function normalizeToken(raw: unknown): string {
  return String(raw ?? '').trim().toLowerCase()
}

function sanitizeOptionalPromoBadge(channel: RawPaymentChannel): string {
  const candidate = channel.promo_badge ?? channel.discount_badge
  if (typeof candidate !== 'string') return ''
  return candidate.replace(/[\u0000-\u001f\u007f]/g, '').trim().slice(0, 24)
}

function resolveNetworkMeta(rawNetwork?: string | null, rawCode?: string | null, rawName?: string | null): NetworkVisualMeta | null {
  const direct = normalizeToken(rawNetwork)
  if (direct && NETWORK_CATALOG[direct]) {
    return NETWORK_CATALOG[direct]!
  }

  const code = normalizeToken(rawCode)
  if (code) {
    if (code.includes('tron-nile') || code.includes('trc20-nile')) return NETWORK_CATALOG['tron-nile']!
    if (code.includes('bsc-testnet') || code.includes('bep20-testnet')) return NETWORK_CATALOG['bsc-testnet']!
    if (/(bep20|bsc)/.test(code)) return NETWORK_CATALOG.bsc!
    if (/(polygon|matic)/.test(code)) return NETWORK_CATALOG.polygon!
    if (/(trc20|tron)/.test(code)) return NETWORK_CATALOG.tron!
    if (/(arbitrum|arb)/.test(code)) return NETWORK_CATALOG.arbitrum!
    if (/(solana|-sol$|sol-)/.test(code)) return NETWORK_CATALOG.solana!
    if (/(^base-|-base$|\bbase\b)/.test(code)) return NETWORK_CATALOG.base!
    if (/(erc20|ethereum)/.test(code)) return NETWORK_CATALOG.ethereum!
  }

  const name = normalizeToken(rawName)
  if (name) {
    if (/(bep20|bsc|bnb)/.test(name)) return NETWORK_CATALOG.bsc!
    if (/(polygon|matic)/.test(name)) return NETWORK_CATALOG.polygon!
    if (/(trc20|tron)/.test(name)) return NETWORK_CATALOG.tron!
    if (/(arbitrum)/.test(name)) return NETWORK_CATALOG.arbitrum!
    if (/(solana)/.test(name)) return NETWORK_CATALOG.solana!
    if (/\bbase\b/.test(name)) return NETWORK_CATALOG.base!
    if (/(erc20|ethereum)/.test(name)) return NETWORK_CATALOG.ethereum!
  }

  if (direct) {
    const cleaned = direct.replace(/[^a-z0-9_-]/g, '')
    if (cleaned) {
      return {
        key: cleaned,
        label: cleaned.toUpperCase(),
        iconSrc: '',
        order: 50,
      }
    }
  }
  return null
}

function classifyMoinCashMethod(method: GatewaySupportedMethod): {
  groupKey: CheckoutPaymentGroupKey
  networkMeta: NetworkVisualMeta | null
  descriptionKey: string
  descriptionParams?: Record<string, string>
  customLabel?: string
} {
  const code = normalizeToken(method.method)
  const symbol = normalizeToken(method.symbol)
  const category = normalizeToken(method.category)
  const networkMeta = resolveNetworkMeta(method.network, code, method.display_name)

  if (code === 'alipay' || code.startsWith('alipay_') || code.startsWith('alipay-')) {
    return {
      groupKey: 'alipay',
      networkMeta: null,
      descriptionKey: 'needtoken.offerPage.paymentDesc.alipay',
    }
  }

  if (code === 'wechat' || code === 'wxpay' || code === 'wechat_pay' || code.startsWith('wechat_')) {
    return {
      groupKey: 'wechat',
      networkMeta: null,
      descriptionKey: 'needtoken.offerPage.paymentDesc.wechat',
    }
  }

  if (symbol === 'usdt' || code === 'usdt' || code.startsWith('usdt-') || code.startsWith('usdt_') || code.endsWith('-usdt')) {
    return {
      groupKey: 'usdt',
      networkMeta,
      descriptionKey: networkMeta ? 'needtoken.offerPage.paymentDesc.usdtNetwork' : 'needtoken.offerPage.paymentDesc.usdt',
      descriptionParams: networkMeta ? { network: networkMeta.label } : undefined,
    }
  }

  if (symbol === 'usdc' || code === 'usdc' || code.startsWith('usdc-') || code.startsWith('usdc_') || code.endsWith('-usdc')) {
    return {
      groupKey: 'usdc',
      networkMeta,
      descriptionKey: networkMeta ? 'needtoken.offerPage.paymentDesc.usdcNetwork' : 'needtoken.offerPage.paymentDesc.usdc',
      descriptionParams: networkMeta ? { network: networkMeta.label } : undefined,
    }
  }

  if (code === 'card' || code === 'stripe' || code === 'credit_card') {
    return {
      groupKey: 'card',
      networkMeta: null,
      descriptionKey: 'needtoken.offerPage.paymentDesc.card',
    }
  }

  if (code === 'paypal') {
    return {
      groupKey: 'paypal',
      networkMeta: null,
      descriptionKey: 'needtoken.offerPage.paymentDesc.paypal',
    }
  }

  if (code === 'unionpay' || code === 'union_pay') {
    return {
      groupKey: 'unionpay',
      networkMeta: null,
      descriptionKey: 'needtoken.offerPage.paymentDesc.unionpay',
    }
  }

  if (code === 'balance' || code === 'card_pack' || category === 'balance' || category === 'card_pack') {
    return {
      groupKey: 'balance',
      networkMeta: null,
      descriptionKey: 'needtoken.offerPage.paymentDesc.balance',
    }
  }

  if (category === 'crypto' || ['btc', 'eth', 'trx', 'bnb', 'sol'].includes(code)) {
    const tokenLabel = (symbol || code).toUpperCase()
    const subMeta: NetworkVisualMeta = networkMeta || {
      key: code || 'crypto',
      label: tokenLabel,
      iconSrc: code === 'eth' ? '/payment/eth.svg' : code === 'trx' ? '/payment/tron.svg' : code === 'bnb' ? '/payment/bnb.svg' : code === 'sol' ? '/payment/solana.svg' : '',
      order: 60,
    }
    return {
      groupKey: 'crypto',
      networkMeta: subMeta,
      descriptionKey: 'needtoken.offerPage.paymentDesc.cryptoNetwork',
      descriptionParams: { network: subMeta.label },
    }
  }

  const label = sanitizeText(method.display_name || method.method, 32) || code
  return {
    groupKey: `custom_${code || 'other'}`,
    networkMeta: null,
    descriptionKey: 'needtoken.offerPage.paymentDesc.generic',
    customLabel: label,
  }
}

function classifyDirectChannel(channel: RawPaymentChannel): {
  groupKey: CheckoutPaymentGroupKey
  networkMeta: NetworkVisualMeta | null
  descriptionKey: string
  descriptionParams?: Record<string, string>
  customLabel?: string
} {
  const rawType = normalizeToken(channel.channel_type)
  const rawProvider = normalizeToken(channel.provider_type)
  const rawName = sanitizeText(channel.name, 48)
  const detectedMark: PaymentMark | null =
    paymentMarks([{ id: channel.id, name: rawName, provider_type: rawProvider, channel_type: rawType, is_active: true }])[0] || null

  if (detectedMark === 'alipay' || rawType === 'alipay') {
    return {
      groupKey: 'alipay',
      networkMeta: null,
      descriptionKey: 'needtoken.offerPage.paymentDesc.alipay',
    }
  }

  if (detectedMark === 'wechat' || rawType === 'wechat' || rawType === 'wxpay' || rawType === 'wechat_pay') {
    return {
      groupKey: 'wechat',
      networkMeta: null,
      descriptionKey: 'needtoken.offerPage.paymentDesc.wechat',
    }
  }

  if (detectedMark === 'usdt' || rawType === 'usdt' || rawType.startsWith('usdt-') || rawType.endsWith('-usdt')) {
    const networkMeta = resolveNetworkMeta(null, rawType, rawName)
    return {
      groupKey: 'usdt',
      networkMeta,
      descriptionKey: networkMeta ? 'needtoken.offerPage.paymentDesc.usdtNetwork' : 'needtoken.offerPage.paymentDesc.usdt',
      descriptionParams: networkMeta ? { network: networkMeta.label } : undefined,
    }
  }

  if (rawType === 'usdc' || rawType.startsWith('usdc-') || rawType.endsWith('-usdc')) {
    const networkMeta = resolveNetworkMeta(null, rawType, rawName)
    return {
      groupKey: 'usdc',
      networkMeta,
      descriptionKey: networkMeta ? 'needtoken.offerPage.paymentDesc.usdcNetwork' : 'needtoken.offerPage.paymentDesc.usdc',
      descriptionParams: networkMeta ? { network: networkMeta.label } : undefined,
    }
  }

  if (detectedMark === 'card' || rawType === 'stripe' || rawType === 'card' || rawType === 'credit_card') {
    return {
      groupKey: 'card',
      networkMeta: null,
      descriptionKey: 'needtoken.offerPage.paymentDesc.card',
    }
  }

  if (detectedMark === 'paypal' || rawType === 'paypal') {
    return {
      groupKey: 'paypal',
      networkMeta: null,
      descriptionKey: 'needtoken.offerPage.paymentDesc.paypal',
    }
  }

  if (detectedMark === 'unionpay' || rawType === 'unionpay' || rawType === 'union_pay') {
    return {
      groupKey: 'unionpay',
      networkMeta: null,
      descriptionKey: 'needtoken.offerPage.paymentDesc.unionpay',
    }
  }

  if (detectedMark === 'crypto') {
    const networkMeta = resolveNetworkMeta(null, rawType, rawName)
    return {
      groupKey: 'crypto',
      networkMeta,
      descriptionKey: networkMeta ? 'needtoken.offerPage.paymentDesc.cryptoNetwork' : 'needtoken.offerPage.paymentDesc.crypto',
      descriptionParams: networkMeta ? { network: networkMeta.label } : undefined,
    }
  }

  return {
    groupKey: `custom_ch_${channel.id}`,
    networkMeta: null,
    descriptionKey: 'needtoken.offerPage.paymentDesc.generic',
    customLabel: rawName || rawType || `#${channel.id}`,
  }
}

function evaluateMethodAmountLimit(
  method: GatewaySupportedMethod,
  options: BuildCheckoutPaymentCatalogOptions,
): { disabled: boolean; hint: string } {
  const targetCents = options.targetAmountCents
  if (typeof targetCents !== 'number' || !Number.isFinite(targetCents) || targetCents <= 0) {
    return { disabled: false, hint: '' }
  }

  const targetCurrency = String(options.targetCurrency || '').trim().toUpperCase()
  const methodCurrencies = Array.isArray(method.currencies)
    ? method.currencies.map(item => String(item || '').trim().toUpperCase()).filter(Boolean)
    : []

  // 若 method 明确声明支持币种列表且不含当前订单币种（例如渠道将 CNY 换汇为 USD 结算），
  // 不把 CNY 数值错拿去与 USD min/max 比较，避免跨币种误杀可用方式。
  if (targetCurrency && methodCurrencies.length > 0 && !methodCurrencies.includes(targetCurrency)) {
    return { disabled: false, hint: '' }
  }

  const minRaw = String(method.min_amount ?? '').trim()
  const maxRaw = String(method.max_amount ?? '').trim()
  const minCents = minRaw ? amountToCents(minRaw) : null
  const maxCents = maxRaw ? amountToCents(maxRaw) : null
  const hasMin = minCents !== null && minCents > 0
  const hasMax = maxCents !== null && maxCents > 0
  if (!hasMin && !hasMax) return { disabled: false, hint: '' }

  const outOfRange =
    (hasMin && minCents !== null && targetCents < minCents) ||
    (hasMax && maxCents !== null && targetCents > maxCents)
  if (!outOfRange) return { disabled: false, hint: '' }

  const hintCurrency = targetCurrency || methodCurrencies[0] || ''
  const hint = options.formatMethodLimitHint
    ? options.formatMethodLimitHint({
        minAmount: hasMin ? minRaw : undefined,
        maxAmount: hasMax ? maxRaw : undefined,
        currency: hintCurrency,
      })
    : [hasMin ? `>= ${minRaw}` : '', hasMax ? `<= ${maxRaw}` : ''].filter(Boolean).join(' / ')

  return { disabled: true, hint }
}

function isStandardGroupKey(key: CheckoutPaymentGroupKey): key is CheckoutPaymentStandardGroupKey {
  return Object.prototype.hasOwnProperty.call(STANDARD_GROUP_ORDER, key)
}

function getGroupOrder(key: CheckoutPaymentGroupKey): number {
  if (isStandardGroupKey(key)) return STANDARD_GROUP_ORDER[key]
  return 100
}

/**
 * 将后端公开渠道列表归一化为统一的「大类 Tab + 网络胶囊」目录。
 */
export function buildCheckoutPaymentGroups(
  channels: unknown,
  options: BuildCheckoutPaymentCatalogOptions = {},
): CheckoutPaymentGroup[] {
  if (!Array.isArray(channels) || channels.length === 0) return []

  const rawChannels = channels.filter(
    (row): row is RawPaymentChannel =>
      Boolean(row && typeof row === 'object' && !Array.isArray(row) && Number.isFinite(Number((row as RawPaymentChannel).id)) && Number((row as RawPaymentChannel).id) > 0),
  )
  if (rawChannels.length === 0) return []

  interface PendingOption extends CheckoutPaymentOption {
    customLabel?: string
    channelIconSrc?: string
    channelOrder: number
  }

  const groupBuckets = new Map<CheckoutPaymentGroupKey, PendingOption[]>()

  const pushOption = (opt: PendingOption) => {
    const existing = groupBuckets.get(opt.groupKey)
    if (existing) {
      existing.push(opt)
    } else {
      groupBuckets.set(opt.groupKey, [opt])
    }
  }

  rawChannels.forEach((channel, channelOrder) => {
    const channelId = Number(channel.id)
    const providerType = normalizeToken(channel.provider_type)
    const isMoinCash = providerType === 'moincash'
    const isSandbox = normalizeToken(channel.payment_environment) === 'sandbox'
    const uiMode = normalizeToken(channel.ui_mode) || 'hosted'
    const channelDisabled = Boolean(options.isChannelDisabled?.(channel))
    const channelHint = channelDisabled ? String(options.getChannelLimitHint?.(channel) || '') : ''
    const promoBadge = sanitizeOptionalPromoBadge(channel)
    const feePolicy = String(channel.fee_policy || '')
    const feeRate = String(channel.fee_rate ?? '')
    const fixedFee = String(channel.fixed_fee ?? '')
    const channelIconSrc =
      typeof channel.icon === 'string' && channel.icon.trim()
        ? (options.resolveIconUrl ? options.resolveIconUrl(channel.icon.trim()) : channel.icon.trim())
        : ''

    if (isMoinCash) {
      const supported = Array.isArray(channel.supported_methods)
        ? channel.supported_methods.filter(
            (m): m is GatewaySupportedMethod =>
              Boolean(m && typeof m === 'object' && typeof m.method === 'string' && m.method.trim()),
          )
        : []

      if (supported.length > 0) {
        supported.forEach((methodItem, idx) => {
          const methodCode = normalizeToken(methodItem.method)
          const classified = classifyMoinCashMethod(methodItem)
          const methodLimit = evaluateMethodAmountLimit(methodItem, options)
          const disabled = channelDisabled || methodLimit.disabled
          const disabledHint = channelDisabled ? channelHint : methodLimit.hint
          pushOption({
            key: `ch:${channelId}:${methodCode}`,
            groupKey: classified.groupKey,
            channelId,
            channel,
            providerType,
            paymentMethod: methodCode,
            networkKey: classified.networkMeta?.key || '',
            networkLabel: classified.networkMeta?.label || '',
            networkIconSrc: classified.networkMeta?.iconSrc || '',
            isDirectChannel: false,
            isSandbox,
            uiMode,
            minAmount: String(methodItem.min_amount ?? channel.min_amount ?? ''),
            maxAmount: String(methodItem.max_amount ?? channel.max_amount ?? ''),
            disabled,
            disabledHint,
            descriptionKey: classified.descriptionKey,
            descriptionParams: classified.descriptionParams,
            feeRate,
            fixedFee,
            feePolicy,
            promoBadge,
            sortPriority: classified.networkMeta ? classified.networkMeta.order : 50 + idx,
            customLabel: classified.customLabel,
            channelIconSrc: '',
            channelOrder,
          })
        })
      } else {
        // 降级态：supported_methods 为空时平滑回落为中性「在线收银台」，绝不因历史 channel_type="usdt" 错配
        pushOption({
          key: `ch:${channelId}:default`,
          groupKey: 'online_checkout',
          channelId,
          channel,
          providerType,
          paymentMethod: '',
          networkKey: '',
          networkLabel: '',
          networkIconSrc: '',
          isDirectChannel: false,
          isSandbox,
          uiMode,
          minAmount: String(channel.min_amount ?? ''),
          maxAmount: String(channel.max_amount ?? ''),
          disabled: channelDisabled,
          disabledHint: channelHint,
          descriptionKey: 'needtoken.offerPage.paymentDesc.moincash',
          feeRate,
          fixedFee,
          feePolicy,
          promoBadge,
          sortPriority: 100,
          channelIconSrc: '',
          channelOrder,
        })
      }
      return
    }

    // 独立直连 / 第三方非 MoinCash 渠道
    const classified = classifyDirectChannel(channel)
    pushOption({
      key: `ch:${channelId}:default`,
      groupKey: classified.groupKey,
      channelId,
      channel,
      providerType,
      paymentMethod: '',
      networkKey: classified.networkMeta?.key || '',
      networkLabel: classified.networkMeta?.label || '',
      networkIconSrc: classified.networkMeta?.iconSrc || '',
      isDirectChannel: true,
      isSandbox,
      uiMode,
      minAmount: String(channel.min_amount ?? ''),
      maxAmount: String(channel.max_amount ?? ''),
      disabled: channelDisabled,
      disabledHint: channelHint,
      descriptionKey: classified.descriptionKey,
      descriptionParams: classified.descriptionParams,
      feeRate,
      fixedFee,
      feePolicy,
      promoBadge,
      sortPriority: classified.networkMeta ? classified.networkMeta.order : 40,
      customLabel: classified.customLabel,
      channelIconSrc,
      channelOrder,
    })
  })

  const groups: CheckoutPaymentGroup[] = []

  for (const [groupKey, rawList] of groupBuckets.entries()) {
    // 冲突裁决：同一大类 + 同一网络槽位，优先可用项，其次独立直连渠道胜过 MoinCash 聚合渠道
    const bySlot = new Map<string, PendingOption>()
    for (const candidate of rawList) {
      const slotKey = candidate.networkKey || '__default__'
      const current = bySlot.get(slotKey)
      if (!current) {
        bySlot.set(slotKey, candidate)
        continue
      }
      const candidateWins =
        (current.disabled && !candidate.disabled) ||
        (current.disabled === candidate.disabled && !current.isDirectChannel && candidate.isDirectChannel)
      if (candidateWins) {
        bySlot.set(slotKey, candidate)
      }
    }

    const deduped = Array.from(bySlot.values()).sort((a, b) => {
      if (a.sortPriority !== b.sortPriority) return a.sortPriority - b.sortPriority
      if (a.isDirectChannel !== b.isDirectChannel) return a.isDirectChannel ? -1 : 1
      return a.channelOrder - b.channelOrder
    })

    if (deduped.length === 0) continue

    const hasNetworkChoices = deduped.some(opt => Boolean(opt.networkKey))
    const isCryptoGroup = groupKey === 'usdt' || groupKey === 'usdc' || groupKey === 'crypto'
    const showNetworkRow = isCryptoGroup && hasNetworkChoices

    // 若同组既有带网络的胶囊又有未标网络的独立直连渠道，为未标网络项补一个干净短标签
    if (showNetworkRow) {
      for (const opt of deduped) {
        if (!opt.networkLabel) {
          opt.networkLabel = sanitizeText(opt.channel.name, 18) || 'Default'
        }
      }
    }

    const firstOpt = deduped[0]!
    const standardMeta = isStandardGroupKey(groupKey) ? STANDARD_GROUP_META[groupKey] : null
    const iconSrc = standardMeta
      ? (standardMeta.iconSrc || firstOpt.channelIconSrc || '')
      : (firstOpt.channelIconSrc || '')

    const allDisabled = deduped.every(opt => opt.disabled)

    // 仅展示后端真实存在的优惠徽标或客户承担手续费，绝不凭空编造立减数字
    let badgeText = ''
    let badgeTone: CheckoutPaymentGroup['badgeTone'] = 'neutral'
    const promoOpt = deduped.find(opt => !opt.disabled && opt.promoBadge) || deduped.find(opt => opt.promoBadge)
    if (promoOpt?.promoBadge) {
      badgeText = promoOpt.promoBadge
      badgeTone = 'promo'
    } else if (options.formatChannelFeeText) {
      const feeText = options.formatChannelFeeText(firstOpt.channel)
      if (feeText) {
        badgeText = `+${feeText}`
        badgeTone = 'fee'
      }
    }

    groups.push({
      key: groupKey,
      labelKey: standardMeta ? standardMeta.labelKey : '',
      fallbackLabel: firstOpt.customLabel || sanitizeText(firstOpt.channel.name, 32) || String(groupKey),
      iconSrc,
      fallbackIconKind: standardMeta ? standardMeta.fallbackIconKind : 'checkout',
      showNetworkRow,
      options: deduped.map(({ customLabel: _cl, channelIconSrc: _ci, channelOrder: _co, ...opt }) => opt),
      allDisabled,
      badgeText,
      badgeTone,
    })
  }

  groups.sort((a, b) => {
    const orderDiff = getGroupOrder(a.key) - getGroupOrder(b.key)
    if (orderDiff !== 0) return orderDiff
    return a.key.localeCompare(b.key)
  })

  return groups
}

/**
 * 读取指定大类上次用户选择的加密网络（安全包裹 localStorage）。
 */
export function readPreferredPaymentNetwork(
  groupKey: string,
  storage?: Pick<Storage, 'getItem'> | null,
): string {
  const normalizedGroup = normalizeToken(groupKey)
  if (!normalizedGroup) return ''
  try {
    const store = storage ?? (typeof window !== 'undefined' ? window.localStorage : null)
    if (!store) return ''
    return normalizeToken(store.getItem(`${PREFERRED_NETWORK_STORAGE_PREFIX}${normalizedGroup}`))
  } catch {
    return ''
  }
}

/**
 * 记住用户在大类下选择的加密网络。
 */
export function rememberPreferredPaymentNetwork(
  groupKey: string,
  networkKey: string,
  storage?: Pick<Storage, 'setItem'> | null,
): void {
  const normalizedGroup = normalizeToken(groupKey)
  const normalizedNetwork = normalizeToken(networkKey)
  if (!normalizedGroup || !normalizedNetwork) return
  try {
    const store = storage ?? (typeof window !== 'undefined' ? window.localStorage : null)
    if (!store) return
    store.setItem(`${PREFERRED_NETWORK_STORAGE_PREFIX}${normalizedGroup}`, normalizedNetwork)
  } catch {
    // 隐私模式或禁用存储时静默忽略
  }
}

/**
 * 在指定大类内选取默认网络选项（优先上次记忆的可用网络，否则选第一个可用选项）。
 */
export function pickDefaultOptionInGroup(
  group: CheckoutPaymentGroup | null | undefined,
  preferredNetwork?: string,
): CheckoutPaymentOption | null {
  if (!group || group.options.length === 0) return null
  const remembered = normalizeToken(preferredNetwork)
  if (remembered) {
    const matched = group.options.find(opt => !opt.disabled && opt.networkKey === remembered)
    if (matched) return matched
  }
  return group.options.find(opt => !opt.disabled) || group.options[0] || null
}

/**
 * 解析当前有效的选中大类与选项：
 * 1. 若传入已有 `(channelId, paymentMethod)` 且仍有效可用，则精确保持；
 * 2. 若仅传入 `preferredGroupKey`（例如用户刚点了大类 Tab 或渠道刷新），则在该组内按记忆网络挑选；
 * 3. 若 `autoSelectFirst` 为 true，则自动选中第一个可用大类的默认选项（应用记忆网络）。
 */
export function resolvePaymentCatalogSelection(
  groups: CheckoutPaymentGroup[],
  params: {
    currentChannelId?: number | null
    currentPaymentMethod?: string | null
    preferredGroupKey?: string | null
    autoSelectFirst?: boolean
    readNetwork?: (groupKey: string) => string
  } = {},
): CheckoutPaymentSelection {
  const empty: CheckoutPaymentSelection = {
    groupKey: '',
    optionKey: '',
    channelId: null,
    paymentMethod: '',
    group: null,
    option: null,
  }
  if (!Array.isArray(groups) || groups.length === 0) return empty

  const readNetwork = params.readNetwork ?? readPreferredPaymentNetwork
  const targetChannelId = Number(params.currentChannelId || 0)
  const targetMethod = normalizeToken(params.currentPaymentMethod)

  if (targetChannelId > 0) {
    for (const group of groups) {
      const exact = group.options.find(
        opt =>
          !opt.disabled &&
          opt.channelId === targetChannelId &&
          (targetMethod ? opt.paymentMethod === targetMethod : true),
      )
      if (exact) {
        // 如果之前仅存了 channelId 而未指定 method（如刚加载完 capabilities），优先套用该组记忆网络
        if (!targetMethod && group.showNetworkRow) {
          const preferred = pickDefaultOptionInGroup(group, readNetwork(group.key))
          if (preferred && preferred.channelId === targetChannelId && !preferred.disabled) {
            return {
              groupKey: group.key,
              optionKey: preferred.key,
              channelId: preferred.channelId,
              paymentMethod: preferred.paymentMethod,
              group,
              option: preferred,
            }
          }
        }
        return {
          groupKey: group.key,
          optionKey: exact.key,
          channelId: exact.channelId,
          paymentMethod: exact.paymentMethod,
          group,
          option: exact,
        }
      }
    }
  }

  const preferredGroupKey = normalizeToken(params.preferredGroupKey)
  if (preferredGroupKey) {
    const group = groups.find(g => g.key === preferredGroupKey && !g.allDisabled)
    if (group) {
      const opt = pickDefaultOptionInGroup(group, readNetwork(group.key))
      if (opt && !opt.disabled) {
        return {
          groupKey: group.key,
          optionKey: opt.key,
          channelId: opt.channelId,
          paymentMethod: opt.paymentMethod,
          group,
          option: opt,
        }
      }
    }
  }

  if (params.autoSelectFirst === false) {
    return empty
  }

  const firstAvailableGroup = groups.find(g => !g.allDisabled)
  if (!firstAvailableGroup) return empty

  const firstOpt = pickDefaultOptionInGroup(firstAvailableGroup, readNetwork(firstAvailableGroup.key))
  if (!firstOpt || firstOpt.disabled) return empty

  return {
    groupKey: firstAvailableGroup.key,
    optionKey: firstOpt.key,
    channelId: firstOpt.channelId,
    paymentMethod: firstOpt.paymentMethod,
    group: firstAvailableGroup,
    option: firstOpt,
  }
}

/**
 * 格式化具体支付方式的友好展示名（如 `usdt-bep20` -> `USDT (BEP20)`），避免暴露运维内部名称。
 */
export function formatPaymentMethodDisplayName(
  option: CheckoutPaymentOption | null | undefined,
  group: CheckoutPaymentGroup | null | undefined,
  t: (key: string, params?: Record<string, unknown>) => string,
): string {
  if (!group) return ''
  const baseLabel = group.labelKey ? t(group.labelKey) : group.fallbackLabel
  if (option?.networkLabel && group.showNetworkRow) {
    return `${baseLabel} (${option.networkLabel})`
  }
  return baseLabel
}
