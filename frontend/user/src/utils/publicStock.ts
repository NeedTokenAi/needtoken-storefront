const STOCK_DISPLAY_EXACT = 'exact'
const STOCK_DISPLAY_HIDDEN = 'hidden'
const STOCK_STATUS_UNLIMITED = 'unlimited'
const STOCK_STATUS_IN_STOCK = 'in_stock'
const STOCK_STATUS_LOW_STOCK = 'low_stock'
const STOCK_STATUS_OUT_OF_STOCK = 'out_of_stock'

export type PublicStockDisplay =
  | { kind: 'unlimited' }
  | { kind: 'out' }
  | { kind: 'remaining'; count: number }
  | { kind: 'in_stock' }
  | { kind: 'low_stock' }
  | { kind: 'hidden' }
  | { kind: 'range'; min: number; max: number }
  | { kind: 'range_plus'; min: number }

const normalizeStockNumber = (value: unknown) => {
  const numberValue = Number(value)
  if (!Number.isFinite(numberValue)) return 0
  return Math.max(Math.floor(numberValue), 0)
}

export const normalizeUnlimitedStockNumber = (value: unknown) => {
  const numberValue = Number(value)
  if (!Number.isFinite(numberValue)) return 0
  const integerValue = Math.floor(numberValue)
  if (integerValue < 0) return -1
  return integerValue
}

const normalizeManualStockTotal = (value: unknown) => normalizeUnlimitedStockNumber(value)

const normalizeStockStatus = (value: unknown, fallbackQuantity: number | null) => {
  const status = String(value || '').trim()
  if (
    status === STOCK_STATUS_UNLIMITED ||
    status === STOCK_STATUS_IN_STOCK ||
    status === STOCK_STATUS_LOW_STOCK ||
    status === STOCK_STATUS_OUT_OF_STOCK
  ) {
    return status
  }
  if (fallbackQuantity === null || fallbackQuantity === -1) return STOCK_STATUS_UNLIMITED
  if (fallbackQuantity <= 0) return STOCK_STATUS_OUT_OF_STOCK
  if (fallbackQuantity <= 5) return STOCK_STATUS_LOW_STOCK
  return STOCK_STATUS_IN_STOCK
}

const isQuantityHidden = (product: any, sku: any) => {
  if (sku?.stock_quantity_hidden === true) return true
  if (product?.stock_quantity_hidden === true) return true
  return String(product?.stock_display_mode || sku?.stock_display_mode || STOCK_DISPLAY_EXACT).trim() !== STOCK_DISPLAY_EXACT
}

export const resolveSkuAvailableStock = (product: any, sku: any): number | null => {
  if (!sku) return 0
  if (isQuantityHidden(product, sku)) {
    const status = normalizeStockStatus(sku?.stock_status, null)
    if (status === STOCK_STATUS_OUT_OF_STOCK) return 0
    return null
  }
  if (product?.fulfillment_type === 'upstream') {
    const upstreamStock = Number(sku?.upstream_stock ?? 0)
    if (upstreamStock === -1) return null
    return Math.max(Math.floor(upstreamStock), 0)
  }
  if (product?.fulfillment_type === 'auto') {
    const autoStock = Number(sku?.auto_stock_available ?? 0)
    if (autoStock < 0) return null
    return normalizeStockNumber(autoStock)
  }
  const total = normalizeManualStockTotal(sku?.manual_stock_total)
  if (total === -1) return null
  return total
}

export const resolveSkuStockDisplay = (product: any, sku: any): PublicStockDisplay => {
  const available = resolveSkuAvailableStock(product, sku)
  const hidden = isQuantityHidden(product, sku)
  const status = normalizeStockStatus(sku?.stock_status, available)

  if (status === STOCK_STATUS_UNLIMITED) return { kind: 'unlimited' }
  if (status === STOCK_STATUS_OUT_OF_STOCK) return { kind: 'out' }

  if (!hidden) {
    return { kind: 'remaining', count: Math.max(available ?? 0, 0) }
  }

  const display = String(sku?.stock_display || '').trim()
  const min = Number(sku?.stock_range_min)
  const max = Number(sku?.stock_range_max)
  if (display.startsWith('range_') && Number.isFinite(min) && min > 0) {
    if (Number.isFinite(max) && max >= min) {
      return { kind: 'range', min: Math.floor(min), max: Math.floor(max) }
    }
    return { kind: 'range_plus', min: Math.floor(min) }
  }
  if (display === STOCK_DISPLAY_HIDDEN) return { kind: 'hidden' }
  if (status === STOCK_STATUS_LOW_STOCK) return { kind: 'low_stock' }
  return { kind: 'in_stock' }
}

export interface CartStockItemLike {
  fulfillmentType?: string
  skuStockStatus?: string
  skuStockQuantityHidden?: boolean
  skuStockEnforced?: boolean
  skuStockSnapshotAt?: string
  skuManualStockTotal?: number
  skuAutoStockAvailable?: number
  skuUpstreamStock?: number
}

const hasCartItemStockSnapshot = (item: CartStockItemLike) => Boolean(String(item.skuStockSnapshotAt || '').trim())

export const shouldEnforceCartItemStock = (item: CartStockItemLike): boolean => {
  if (item.skuStockQuantityHidden === true) return false
  if (String(item.skuStockStatus || '').trim() === STOCK_STATUS_UNLIMITED) return false
  if (item.fulfillmentType === 'auto') return true
  if (item.fulfillmentType === 'upstream') return true
  if (item.fulfillmentType !== 'manual') return false
  if (!hasCartItemStockSnapshot(item)) return false
  const total = normalizeManualStockTotal(item.skuManualStockTotal)
  if (total === -1) return false
  if (item.skuStockEnforced === true) return true
  if (item.skuStockEnforced === false) return false
  return true
}

/**
 * 与详情页 resolveSkuAvailableStock 保持同一无限库存口径：
 * - 上游对接重写为 auto 时 auto_stock_available < 0 或 stock_status === 'unlimited' 均表示无限库存（返回 null）；
 * - 兼容历史持久化缓存中曾被钳成 0 但带有 skuStockStatus === 'unlimited' 的条目；
 * - 有限库存为 0 或 out_of_stock 仍严格返回 0 判售罄。
 */
export const resolveCartItemAvailableStock = (item: CartStockItemLike): number | null => {
  const status = String(item.skuStockStatus || '').trim()
  if (item.skuStockQuantityHidden === true) {
    return status === STOCK_STATUS_OUT_OF_STOCK ? 0 : null
  }
  if (status === STOCK_STATUS_UNLIMITED) return null
  if (!shouldEnforceCartItemStock(item)) return null
  if (item.fulfillmentType === 'upstream') {
    const upstreamStock = Number(item.skuUpstreamStock ?? 0)
    if (Number.isFinite(upstreamStock) && upstreamStock < 0) return null
    return normalizeStockNumber(upstreamStock)
  }
  if (item.fulfillmentType === 'auto') {
    const autoStock = Number(item.skuAutoStockAvailable ?? 0)
    if (Number.isFinite(autoStock) && autoStock < 0) return null
    return normalizeStockNumber(autoStock)
  }
  const total = normalizeManualStockTotal(item.skuManualStockTotal)
  if (total === -1) return null
  return total
}
