import type {
  OrderItemRegionDiscountSnapshot,
  ProductRegionDiscountMode,
  ProductRegionDiscountOption,
  ProductRegionDiscountsConfig,
} from '../../../api/types.ts'
import { amountToCents, centsToAmount } from '../../../utils/money.ts'
import { convertDisplayAmount } from './currencyDisplay.ts'
import { formatServiceMoney } from './displayMoney.ts'

export const REGION_CODE_GLOBAL = 'GLOBAL'

const REGION_ERROR_KEYS = new Set([
  'error.region_discounts_invalid',
  'error.region_discount_invalid',
  'error.region_discount_required',
  'error.region_discount_coupon_not_stackable',
])

export function normalizeRegionCode(raw: unknown): string {
  if (typeof raw !== 'string') return ''
  return raw.trim().toUpperCase()
}

function normalizeLabelRecord(raw: unknown): Record<string, string> {
  if (!raw || typeof raw !== 'object' || Array.isArray(raw)) return {}
  const out: Record<string, string> = {}
  for (const [locale, value] of Object.entries(raw as Record<string, unknown>)) {
    const key = locale.trim()
    if (!key || typeof value !== 'string') continue
    const text = value.trim()
    if (text) out[key] = text
  }
  return out
}

function normalizeDiscountAmountString(raw: unknown, isGlobal: boolean): string {
  if (isGlobal) return '0.00'
  const cents = amountToCents(raw as string | number | null | undefined)
  if (cents === null || cents <= 0) return '0.00'
  return centsToAmount(cents)
}

function normalizeSortOrder(raw: unknown): number {
  const num = Number(raw)
  return Number.isFinite(num) ? Math.trunc(num) : 0
}

/**
 * 提取并排序已启用的商品地区优惠选项。
 * 按 sort_order 升序稳定排序，去重同 region_code，GLOBAL 强制 0 减免。
 */
export function extractEnabledRegionDiscountOptions(rawConfig: unknown): ProductRegionDiscountOption[] {
  if (!rawConfig || typeof rawConfig !== 'object') return []
  const rawOptions = (rawConfig as { options?: unknown }).options
  if (!Array.isArray(rawOptions)) return []

  const seen = new Set<string>()
  const indexed: Array<{ option: ProductRegionDiscountOption; index: number }> = []

  rawOptions.forEach((entry, index) => {
    if (!entry || typeof entry !== 'object') return
    const row = entry as Record<string, unknown>
    if (row.enabled === false) return
    const code = normalizeRegionCode(row.region_code)
    if (!code || seen.has(code)) return
    seen.add(code)

    const isGlobal = code === REGION_CODE_GLOBAL
    const discountType = typeof row.discount_type === 'string' && row.discount_type.trim()
      ? row.discount_type.trim().toLowerCase()
      : 'fixed'

    indexed.push({
      index,
      option: {
        region_code: code,
        label: normalizeLabelRecord(row.label),
        discount_type: discountType,
        discount_amount: normalizeDiscountAmountString(row.discount_amount, isGlobal),
        enabled: true,
        sort_order: normalizeSortOrder(row.sort_order),
      },
    })
  })

  indexed.sort((a, b) => (a.option.sort_order - b.option.sort_order) || (a.index - b.index))
  return indexed.map((entry) => entry.option)
}

/**
 * 规范化解析商品地区优惠配置；无启用选项时返回 null。
 */
export function parseRegionDiscountsConfig(rawConfig: unknown): ProductRegionDiscountsConfig | null {
  const options = extractEnabledRegionDiscountOptions(rawConfig)
  if (options.length === 0) return null

  const row = rawConfig as Record<string, unknown>
  const rawMode = typeof row.mode === 'string' ? row.mode.trim().toLowerCase() : ''
  const mode: ProductRegionDiscountMode = rawMode === 'required' ? 'required' : 'optional'
  const rawDefault = normalizeRegionCode(row.default_region)
  const hasDefault = rawDefault !== '' && options.some((opt) => opt.region_code === rawDefault)

  return {
    mode,
    default_region: hasDefault ? rawDefault : '',
    allow_coupon_stack: row.allow_coupon_stack === true,
    options,
  }
}

export function findEnabledRegionDiscountOption(
  config: ProductRegionDiscountsConfig | null | undefined,
  regionCode: unknown,
): ProductRegionDiscountOption | null {
  if (!config || !Array.isArray(config.options) || config.options.length === 0) return null
  const target = normalizeRegionCode(regionCode)
  if (!target) return null
  return config.options.find((opt) => opt.enabled !== false && normalizeRegionCode(opt.region_code) === target) || null
}

/**
 * 解析默认选中的 region_code：
 * - currentCode 命中启用项时优先保持；
 * - 否则若 default_region 命中启用项则选中它；
 * - mode === 'required' 时兜底选中首个启用项；
 * - mode === 'optional' 时无默认则为空。
 */
export function resolveDefaultRegionCode(
  config: ProductRegionDiscountsConfig | null | undefined,
  currentCode?: unknown,
): string {
  if (!config || config.options.length === 0) return ''
  const existing = findEnabledRegionDiscountOption(config, currentCode)
  if (existing) return existing.region_code
  const defaultOpt = findEnabledRegionDiscountOption(config, config.default_region)
  if (defaultOpt) return defaultOpt.region_code
  if (config.mode === 'required') {
    return config.options[0]?.region_code || ''
  }
  return ''
}

/**
 * 处理地区胶囊点击：
 * - optional 模式再次点击已选中项可取消选择；
 * - required 模式保持单选。
 */
export function toggleRegionSelection(
  config: ProductRegionDiscountsConfig | null | undefined,
  currentCode: unknown,
  targetCode: unknown,
): string {
  if (!config) return ''
  const option = findEnabledRegionDiscountOption(config, targetCode)
  if (!option) return normalizeRegionCode(currentCode)
  const normalizedCurrent = normalizeRegionCode(currentCode)
  if (normalizedCurrent === option.region_code) {
    return config.mode === 'required' ? option.region_code : ''
  }
  return option.region_code
}

/**
 * 按站点语言优雅回落解析地区标签。
 */
export function resolveRegionDiscountLabel(
  label: Record<string, string> | string | null | undefined,
  locale: string,
  fallbackCode = '',
): string {
  if (typeof label === 'string') {
    const trimmed = label.trim()
    return trimmed || normalizeRegionCode(fallbackCode)
  }
  if (!label || typeof label !== 'object') {
    return normalizeRegionCode(fallbackCode)
  }
  const normalizedLocale = String(locale || '').trim()
  const candidates: string[] = []
  if (normalizedLocale) candidates.push(normalizedLocale)
  if (normalizedLocale === 'zh-TW' || normalizedLocale === 'zh-HK') {
    candidates.push('zh-CN', 'en-US')
  } else if (normalizedLocale.startsWith('zh')) {
    candidates.push('zh-CN', 'zh-TW', 'en-US')
  } else if (normalizedLocale.startsWith('en')) {
    candidates.push('en-US', 'en', 'zh-CN', 'zh-TW')
  } else {
    candidates.push('zh-CN', 'en-US', 'zh-TW')
  }

  for (const key of candidates) {
    const value = label[key]
    if (typeof value === 'string' && value.trim()) {
      return value.trim()
    }
  }
  for (const value of Object.values(label)) {
    if (typeof value === 'string' && value.trim()) {
      return value.trim()
    }
  }
  return normalizeRegionCode(fallbackCode)
}

export interface LocalRegionDiscountPreview {
  originalTotal: string
  unitDiscount: string
  totalDiscount: string
  payableUnitPrice: string
  payableTotal: string
  hasDiscount: boolean
}

/**
 * 计算本地即时预览价（对齐后端底价保护 >= 0.01，用于防抖 preview 返回前零闪烁过渡）。
 */
export function computeRegionDiscountPreview(params: {
  unitPrice: unknown
  quantity: number
  option: ProductRegionDiscountOption | null | undefined
}): LocalRegionDiscountPreview | null {
  const unitCents = amountToCents(params.unitPrice as string | number | null | undefined)
  if (unitCents === null || unitCents <= 0) return null
  const qty = Number.isFinite(params.quantity) && params.quantity > 0 ? Math.trunc(params.quantity) : 1

  let effectiveUnitDiscountCents = 0
  const opt = params.option
  if (
    opt &&
    normalizeRegionCode(opt.region_code) !== REGION_CODE_GLOBAL &&
    String(opt.discount_type || 'fixed').toLowerCase() === 'fixed'
  ) {
    const rawDiscountCents = amountToCents(opt.discount_amount)
    if (rawDiscountCents !== null && rawDiscountCents > 0) {
      const maxDiscountCents = Math.max(0, unitCents - 1)
      effectiveUnitDiscountCents = Math.min(rawDiscountCents, maxDiscountCents)
    }
  }

  const payableUnitCents = Math.max(1, unitCents - effectiveUnitDiscountCents)
  const originalTotalCents = unitCents * qty
  const totalDiscountCents = effectiveUnitDiscountCents * qty
  const payableTotalCents = payableUnitCents * qty

  return {
    originalTotal: centsToAmount(originalTotalCents),
    unitDiscount: centsToAmount(effectiveUnitDiscountCents),
    totalDiscount: centsToAmount(totalDiscountCents),
    payableUnitPrice: centsToAmount(payableUnitCents),
    payableTotal: centsToAmount(payableTotalCents),
    hasDiscount: totalDiscountCents > 0,
  }
}

export interface FormatRegionBadgeOptions {
  settlementCurrency: string
  displayCurrency: string
  rate?: string | null
  locale: string
}

/**
 * 格式化减免金额标签（如 CNY 下 -¥50 / -¥20.50；切换 USD 时按汇率换算并带约等于前缀）。
 * 0 减免（含 GLOBAL）返回空字符串。
 */
export function formatRegionDiscountBadgeAmount(
  discountAmount: unknown,
  options: FormatRegionBadgeOptions,
): string {
  const cents = amountToCents(discountAmount as string | number | null | undefined)
  if (cents === null || cents <= 0) return ''

  const settlement = String(options.settlementCurrency || 'CNY').trim().toUpperCase() || 'CNY'
  const display = String(options.displayCurrency || settlement).trim().toUpperCase() || settlement
  const isConverted = display !== settlement
  const amountForDisplay = isConverted
    ? convertDisplayAmount(centsToAmount(cents), settlement, display, options.rate ?? null)
    : centsToAmount(cents)

  if (!amountForDisplay) return ''
  const targetCurrency = isConverted ? display : settlement
  const formatted = formatCompactCurrency(amountForDisplay, targetCurrency, options.locale)
  if (!formatted) return ''
  return isConverted ? `≈ -${formatted}` : `-${formatted}`
}

/**
 * 将金额按指定币种格式化为紧凑货币文案（整数去 .00，非整数保留两位；CNY/USD 用清晰货币符号）。
 */
export function formatCompactCurrency(amount: unknown, currency: string, locale: string): string {
  const cents = amountToCents(amount as string | number | null | undefined)
  if (cents === null || cents < 0) return ''
  const normalizedCurrency = String(currency || '').trim().toUpperCase()
  const amountText = cents % 100 === 0 ? String(cents / 100) : centsToAmount(cents)

  // CNY 在 zh-TW/en-US 下 Intl 会输出 CN¥50，胶囊内统一保留清晰简洁的 ¥50 / $50，其余币种走 Intl 格式化
  if (normalizedCurrency === 'CNY') {
    return `¥${amountText}`
  }
  if (normalizedCurrency === 'USD') {
    return `$${amountText}`
  }
  const intl = formatServiceMoney(centsToAmount(cents), normalizedCurrency, locale)
  if (intl) return intl
  return normalizedCurrency ? `${amountText} ${normalizedCurrency}` : amountText
}

/**
 * 判断当前选中的地区优惠是否阻断优惠码叠加（与后端口径严格对齐：
 * 仅当选中带正减免额的地区且 allow_coupon_stack !== true 时不可叠加）。
 */
export function isRegionCouponStackBlocked(
  config: ProductRegionDiscountsConfig | null | undefined,
  selectedRegionCode: unknown,
): boolean {
  if (!config || config.allow_coupon_stack === true) return false
  const option = findEnabledRegionDiscountOption(config, selectedRegionCode)
  if (!option || normalizeRegionCode(option.region_code) === REGION_CODE_GLOBAL) return false
  const cents = amountToCents(option.discount_amount)
  return cents !== null && cents > 0
}

/**
 * 将后端可能透传的 raw region discount error key 翻译为三语文案，已翻译文案原样保留。
 */
export function localizeRegionDiscountError(
  message: unknown,
  t: (key: string) => string,
): string {
  const text = typeof message === 'string' ? message.trim() : ''
  if (!text) return ''
  if (REGION_ERROR_KEYS.has(text)) {
    return t(text)
  }
  return text
}

export interface OrderItemRegionTag {
  code: string
  label: string
  discountAmount: string
  discountText: string
  text: string
}

/**
 * 从订单商品项提取柔和地区标签（优先取 sku_snapshot.region_discount，兜底 region_code 与 region_discount_amount）。
 */
export function resolveOrderItemRegionTag(
  item: any,
  locale: string,
  currency?: string,
): OrderItemRegionTag | null {
  if (!item || typeof item !== 'object') return null
  const snapshot = (item.sku_snapshot && typeof item.sku_snapshot === 'object'
    ? (item.sku_snapshot as { region_discount?: OrderItemRegionDiscountSnapshot }).region_discount
    : undefined)

  const code = normalizeRegionCode(snapshot?.region_code ?? item.region_code)
  if (!code) return null

  const label = resolveRegionDiscountLabel(snapshot?.label, locale, code)
  const rawDiscount = item.region_discount_amount ?? snapshot?.discount_amount
  const discountCents = amountToCents(rawDiscount as string | number | null | undefined)
  const hasDiscount = discountCents !== null && discountCents > 0
  const discountAmount = hasDiscount ? centsToAmount(discountCents) : '0.00'

  let discountText = ''
  if (hasDiscount) {
    const formatted = formatCompactCurrency(discountAmount, currency || 'CNY', locale)
    discountText = formatted ? `-${formatted}` : `-${discountAmount}`
  }

  return {
    code,
    label,
    discountAmount,
    discountText,
    text: discountText ? `${label} · ${discountText}` : label,
  }
}
