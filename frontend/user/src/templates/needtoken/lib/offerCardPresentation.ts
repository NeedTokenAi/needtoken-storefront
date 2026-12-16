import { amountToCents, centsToAmount } from '../../../utils/money.ts'
import { resolveSkuStockDisplay } from '../../../utils/publicStock.ts'
import type { ProductBrand } from './homeCardPresentation.ts'
import { paymentMarks, type PaymentMark } from './paymentMarks.ts'
import type { FulfillmentPreviewKind } from './purchaseFlowPresentation.ts'

export type OfferSkuLayoutMode = 'single' | 'inline_segmented' | 'left_chips'

export interface OfferInlineLink {
  labelKey: string
  to: string
}

export interface OfferNoticeItem {
  key: string
  icon: 'info' | 'check' | 'tool' | 'shield'
  links?: OfferInlineLink[]
}

export interface OfferDescriptionSplitResult {
  items: string[]
  truncated: boolean
}

export interface OfferPaymentMethodMeta {
  mark: PaymentMark | null
  fallbackIconSrc: string
  descriptionKey: string
  networkLabel: string
  feeText: string
  badgeText: string
  badgeTone: 'promo' | 'fee' | 'neutral'
}

export interface OfferStockBadgeState {
  state: 'available' | 'low' | 'sold_out' | 'pending'
  showCount: boolean
}

const FALLBACK_PAYMENT_ASSETS: Partial<Record<PaymentMark, string>> = {
  alipay: '/payment/alipay.svg',
  wechat: '/payment/wechat.svg',
  usdt: '/payment/usdt.svg',
  paypal: '/payment/paypal.svg',
}

/**
 * 决定多 SKU 规格的展示落点：
 * - 单 SKU：完全融入标题元信息，不占额外规格块；
 * - 2~4 个 SKU 且非二维轴：放右侧单价正上方极紧凑滑动分段条；
 * - 5 个及以上或二维轴：放左侧标题下方紧凑 Chip 栏，避免挤爆右侧 38% 窄栏。
 */
export function resolveOfferSkuLayoutMode(skuCount: number, axisCount: number): OfferSkuLayoutMode {
  if (skuCount <= 1) return 'single'
  if (skuCount <= 4 && axisCount <= 1) return 'inline_segmented'
  return 'left_chips'
}

/**
 * 限购 1 份（或库存仅剩 1 份）时隐藏数量步进器，仅在单价旁展示 /份 或周期单位。
 */
export function shouldShowOfferQuantityStepper(limit: number | null, minQuantity: number): boolean {
  const safeMin = Number.isFinite(minQuantity) && minQuantity > 0 ? Math.floor(minQuantity) : 1
  if (limit === null) return true
  return limit > safeMin
}

/**
 * 将历史商品纯文本 description 拆分为适合首屏键值表的短要点；
 * 避免长段落把一屏大卡撑破，超出部分标记 truncated 引导查看完整说明。
 */
export function splitDescriptionToBullets(
  rawDescription: string | null | undefined,
  maxItems = 3,
  maxItemChars = 76,
): OfferDescriptionSplitResult {
  const cleaned = String(rawDescription ?? '')
    .replace(/<[^>]*>/g, ' ')
    .replace(/\r\n?/g, '\n')
    .trim()
  if (!cleaned) return { items: [], truncated: false }

  const rawParts = cleaned
    .split(/\n+|[；;。]+/)
    .map(part => part.replace(/^[\s•·\-*✓✔✦▪]+/, '').replace(/\s+/g, ' ').trim())
    .filter(Boolean)

  const items: string[] = []
  let truncated = rawParts.length > maxItems

  for (const part of rawParts.slice(0, maxItems)) {
    if (part.length > maxItemChars) {
      items.push(`${part.slice(0, maxItemChars - 1).trimEnd()}…`)
      truncated = true
    } else {
      items.push(part)
    }
  }

  return { items, truncated }
}

/**
 * 按业务类型 × 品牌解析左侧「买家须知」结构化条目与站内直达工具链接。
 * 分销白标租户严格不露出 NeedToken 专属站内工具链，保持白标洁净度。
 */
export function resolveOfferNotices(
  kind: FulfillmentPreviewKind,
  brand: ProductBrand,
  isResellerTenant: boolean,
): OfferNoticeItem[] {
  if (kind === 'recharge') {
    const items: OfferNoticeItem[] = [
      { key: `needtoken.offerPage.notices.recharge.${brand === 'gpt' || brand === 'claude' || brand === 'gemini' || brand === 'grok' ? brand : 'generic'}.eligibility`, icon: 'info' },
      { key: 'needtoken.offerPage.notices.recharge.deliveryTiming', icon: 'check' },
    ]
    if (!isResellerTenant) {
      if (brand === 'gpt') {
        items.push({
          key: 'needtoken.offerPage.notices.recharge.gpt.tools',
          icon: 'tool',
          links: [
            { labelKey: 'needtoken.offerPage.tools.accountCheck', to: '/tools/codex-account' },
            { labelKey: 'needtoken.offerPage.tools.resetRadar', to: '/tools/radar' },
          ],
        })
      } else if (brand === 'claude') {
        items.push({
          key: 'needtoken.offerPage.notices.recharge.claude.tools',
          icon: 'tool',
          links: [
            { labelKey: 'needtoken.offerPage.tools.envCheck', to: '/tools/environment' },
          ],
        })
      }
    }
    return items
  }

  if (kind === 'account') {
    const items: OfferNoticeItem[] = [
      { key: 'needtoken.offerPage.notices.account.claim', icon: 'info' },
      { key: 'needtoken.offerPage.notices.account.security', icon: 'check' },
    ]
    if (!isResellerTenant) {
      items.push({
        key: 'needtoken.offerPage.notices.account.tools',
        icon: 'tool',
        links: [
          { labelKey: 'needtoken.offerPage.tools.appleId', to: '/free-apple-id' },
        ],
      })
    }
    return items
  }

  const autoItems: OfferNoticeItem[] = [
    { key: 'needtoken.offerPage.notices.auto.instant', icon: 'check' },
    { key: 'needtoken.offerPage.notices.auto.usage', icon: 'info' },
  ]
  if (!isResellerTenant) {
    autoItems.push({
      key: 'needtoken.offerPage.notices.auto.tools',
      icon: 'tool',
      links: [
        { labelKey: 'needtoken.offerPage.tools.apiDocs', to: '/docs' },
      ],
    })
  }
  return autoItems
}

/**
 * 解析售后条款列表与是否显示 NeedToken 原创克制签名。
 */
export function resolveOfferAfterSales(
  kind: FulfillmentPreviewKind,
  isResellerTenant: boolean,
): { keys: string[]; showBrandSignature: boolean } {
  return {
    keys: [`needtoken.offerPage.afterSales.${kind}`],
    showBrandSignature: !isResellerTenant,
  }
}

/**
 * 提取实时库存展示语义，完全尊重后端 stock_display_mode 与 stock_quantity_hidden。
 */
export function resolveOfferStockBadgeState(product: unknown, sku: unknown): OfferStockBadgeState {
  if (!product || !sku) return { state: 'pending', showCount: false }
  const productObj = product as Record<string, unknown>
  const skuObj = sku as Record<string, unknown>
  if (productObj.is_sold_out === true || productObj.stock_status === 'out_of_stock') {
    return { state: 'sold_out', showCount: false }
  }
  if (skuObj.is_sold_out === true || skuObj.stock_status === 'out_of_stock') {
    return { state: 'sold_out', showCount: false }
  }
  const display = resolveSkuStockDisplay(productObj as any, skuObj as any)
  if (display.kind === 'out') return { state: 'sold_out', showCount: false }
  if (display.kind === 'low_stock' || (display.kind === 'range' && display.max <= 5)) {
    return { state: 'low', showCount: display.kind !== 'low_stock' }
  }
  if (display.kind === 'remaining') {
    return { state: display.count <= 5 ? 'low' : 'available', showCount: true }
  }
  return { state: 'available', showCount: false }
}

/**
 * 识别加密货币渠道的精确链名称，避免笼统写错网络。
 */
function resolveCryptoNetworkLabel(channelType: string, channelName: string): string {
  const combined = `${channelType} ${channelName}`.toLowerCase()
  const networks: string[] = []
  if (/(trc20|tron)/.test(combined)) networks.push('TRC20')
  if (/(bep20|bsc|bnb)/.test(combined)) networks.push('BEP20')
  if (/(erc20|ethereum)/.test(combined)) networks.push('ERC20')
  if (/(polygon)/.test(combined)) networks.push('Polygon')
  if (/(arbitrum)/.test(combined)) networks.push('Arbitrum')
  if (/(solana)/.test(combined)) networks.push('Solana')
  if (/(base)/.test(combined)) networks.push('Base')
  return networks.join(' / ')
}

function sanitizeOptionalPromoBadge(channel: Record<string, unknown>): string {
  const candidate = channel.promo_badge ?? channel.discount_badge
  if (typeof candidate !== 'string') return ''
  return candidate.replace(/[\u0000-\u001f\u007f]/g, '').trim().slice(0, 24)
}

function hasPositiveFee(rate: unknown, fixed: unknown): boolean {
  const rateNum = Number(rate ?? 0)
  const fixedCents = amountToCents(String(fixed ?? ''))
  return (Number.isFinite(rateNum) && rateNum > 0) || (fixedCents !== null && fixedCents > 0)
}

/**
 * 解析支付 Tab 图标回落、单行说明文案与徽标槽位（绝不伪造任何后端未提供的立减数字）。
 */
export function resolveOfferPaymentMethodMeta(
  channel: Record<string, unknown> | null | undefined,
  options: { feeRateText?: string; fixedFeeText?: string } = {},
): OfferPaymentMethodMeta {
  if (!channel || typeof channel !== 'object') {
    return {
      mark: null,
      fallbackIconSrc: '',
      descriptionKey: 'needtoken.offerPage.paymentDesc.generic',
      networkLabel: '',
      feeText: '',
      badgeText: '',
      badgeTone: 'neutral',
    }
  }

  const rawType = String(channel.channel_type || '').trim().toLowerCase()
  const rawProvider = String(channel.provider_type || '').trim().toLowerCase()
  const rawName = String(channel.name || '').trim()
  const detectedMark = paymentMarks([{ id: channel.id, name: rawName, provider_type: rawProvider, channel_type: rawType, is_active: true }])[0] || null
  const fallbackIconSrc = detectedMark ? (FALLBACK_PAYMENT_ASSETS[detectedMark] || '') : ''
  const networkLabel = detectedMark === 'usdt' || detectedMark === 'crypto'
    ? resolveCryptoNetworkLabel(rawType, rawName)
    : ''

  const explicitMark = rawType
    ? paymentMarks([{ id: channel.id, name: rawName, provider_type: '', channel_type: rawType, is_active: true }])[0] || null
    : null
  const isGenericMoinCashChannel =
    rawType === 'moincash' ||
    rawType === 'moin_cash' ||
    rawType === 'unified' ||
    (rawProvider === 'moincash' && !explicitMark)
  const isUsdcChannel =
    rawType === 'usdc' ||
    rawType.startsWith('usdc-') ||
    rawType.endsWith('-usdc')

  let descriptionKey = 'needtoken.offerPage.paymentDesc.generic'
  if (isGenericMoinCashChannel) {
    descriptionKey = 'needtoken.offerPage.paymentDesc.moincash'
  } else if (detectedMark === 'alipay') {
    descriptionKey = 'needtoken.offerPage.paymentDesc.alipay'
  } else if (detectedMark === 'wechat') {
    descriptionKey = 'needtoken.offerPage.paymentDesc.wechat'
  } else if (detectedMark === 'usdt') {
    descriptionKey = networkLabel
      ? 'needtoken.offerPage.paymentDesc.usdtNetwork'
      : 'needtoken.offerPage.paymentDesc.usdt'
  } else if (isUsdcChannel) {
    descriptionKey = networkLabel
      ? 'needtoken.offerPage.paymentDesc.usdcNetwork'
      : 'needtoken.offerPage.paymentDesc.usdc'
  } else if (detectedMark === 'crypto') {
    descriptionKey = networkLabel
      ? 'needtoken.offerPage.paymentDesc.cryptoNetwork'
      : 'needtoken.offerPage.paymentDesc.crypto'
  } else if (detectedMark === 'paypal') {
    descriptionKey = 'needtoken.offerPage.paymentDesc.paypal'
  } else if (detectedMark === 'card') {
    descriptionKey = 'needtoken.offerPage.paymentDesc.card'
  } else if (detectedMark === 'unionpay') {
    descriptionKey = 'needtoken.offerPage.paymentDesc.unionpay'
  } else if (rawProvider === 'moincash') {
    descriptionKey = 'needtoken.offerPage.paymentDesc.moincash'
  }

  const hasCustomerFee = channel.fee_policy === 'customer_surcharge' && hasPositiveFee(channel.fee_rate, channel.fixed_fee)
  const feeParts: string[] = []
  if (hasCustomerFee) {
    const rateNum = Number(channel.fee_rate ?? 0)
    if (Number.isFinite(rateNum) && rateNum > 0 && options.feeRateText) {
      feeParts.push(options.feeRateText)
    }
    const fixedCents = amountToCents(String(channel.fixed_fee ?? ''))
    if (fixedCents !== null && fixedCents > 0 && options.fixedFeeText) {
      feeParts.push(options.fixedFeeText)
    }
  }
  const feeText = feeParts.join(' + ')

  // 扩展槽：仅展示后端显式返回的优惠徽标或真实客户承担手续费，绝不凭空编造立减金额
  const promoBadge = sanitizeOptionalPromoBadge(channel)
  let badgeText = ''
  let badgeTone: OfferPaymentMethodMeta['badgeTone'] = 'neutral'
  if (promoBadge) {
    badgeText = promoBadge
    badgeTone = 'promo'
  } else if (feeText) {
    badgeText = `+${feeText}`
    badgeTone = 'fee'
  }

  return {
    mark: detectedMark,
    fallbackIconSrc,
    descriptionKey,
    networkLabel,
    feeText,
    badgeText,
    badgeTone,
  }
}

/**
 * 格式化前端预览阶段的小计金额，避免游客未输入邮箱前总价闪白或显示 0。
 */
export function computeFallbackTotalAmount(unitPrice: unknown, quantity: number): string | null {
  const unitCents = amountToCents(unitPrice)
  const qty = Number.isFinite(quantity) && quantity > 0 ? Math.floor(quantity) : 0
  if (unitCents === null || qty <= 0) return null
  return centsToAmount(unitCents * qty)
}
