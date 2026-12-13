export type FulfillmentPreviewKind = 'recharge' | 'account' | 'auto'

export interface PurchaseFlowProductLike {
  slug?: string | null
  fulfillment_type?: string | null
  tags?: string[] | null
  category?: { slug?: string | null } | null
}

export interface PurchaseDescriptionSlots {
  headerSubtitle: string
  showDetailDescription: boolean
}

export interface CheckoutVoucherUiInput {
  isAuthenticated: boolean
  isResellerTenant: boolean
  showBalanceOption: boolean
  hasAppliedCoupon?: boolean
}

export type CheckoutVoucherTab = 'coupon' | 'giftcard'

export interface CheckoutVoucherUiState {
  visible: boolean
  allowGiftCard: boolean
  summaryKey: 'needtoken.checkoutVouchers.summaryBoth' | 'needtoken.checkoutVouchers.summaryCouponOnly'
  defaultTab: CheckoutVoucherTab
  hasAppliedCoupon: boolean
}

const ACCOUNT_TOKEN_PATTERN = /(?:^|[-_])(account|accounts|rental|ready-account)(?:$|[-_])/i
const RECHARGE_TOKEN_PATTERN = /(?:^|[-_])(recharge|topup|plans)(?:$|[-_])/i

function collectTokens(product?: PurchaseFlowProductLike | null): string[] {
  if (!product || typeof product !== 'object') return []
  const tokens: string[] = []
  const slug = String(product.slug || '').trim().toLowerCase()
  if (slug) tokens.push(slug)
  const categorySlug = String(product.category?.slug || '').trim().toLowerCase()
  if (categorySlug) tokens.push(categorySlug)
  if (Array.isArray(product.tags)) {
    for (const raw of product.tags) {
      const tag = String(raw || '').trim().toLowerCase()
      if (tag) tokens.push(tag)
    }
  }
  return tokens
}

/**
 * 为选方案页与确认付款页解析极简 3 步履约预览类型：
 * - account: 成品账号（付款 → 订单页加密一次性领号 → 修改密码独享）
 * - recharge: 订阅代充（付款 → 订单页提交短期授权 → 自动核验到账）
 * - auto: 额度/卡密/常规自动发卡（付款 → 自动发放/入账 → 订单页查看回执）
 */
export function resolveFulfillmentPreviewKind(product?: PurchaseFlowProductLike | null): FulfillmentPreviewKind {
  const tokens = collectTokens(product)
  if (tokens.some(token => ACCOUNT_TOKEN_PATTERN.test(token))) {
    return 'account'
  }
  if (
    tokens.some(token => RECHARGE_TOKEN_PATTERN.test(token)) ||
    String(product?.fulfillment_type || '').trim().toLowerCase() === 'upstream'
  ) {
    return 'recharge'
  }
  return 'auto'
}

/**
 * 统一规范商品简介渲染位置，确保页头与左侧 SKU 详情区永不复读同一段描述文本。
 */
export function resolvePurchaseDescriptionSlots(selectedDescription: string | null | undefined): PurchaseDescriptionSlots {
  const normalized = String(selectedDescription ?? '').replace(/\s+/g, ' ').trim()
  return {
    headerSubtitle: normalized,
    showDetailDescription: false,
  }
}

/**
 * 收拢结算页辅助码（优惠券 + 礼品卡充余额）显示与互斥策略：
 * - 分销白标店隐藏全部辅助码入口；
 * - 礼品卡充余额仅在「已登录且当前订单允许余额抵扣（showBalanceOption === true，即非 requiresOnlinePayment）」时展示；
 * - 强制在线支付（代充）或游客态仅展示折叠优惠券单行，彻底消除「兑完入账余额却无法抵扣本单」的逻辑矛盾。
 */
export function resolveCheckoutVoucherUiState(input: CheckoutVoucherUiInput): CheckoutVoucherUiState {
  const visible = !input.isResellerTenant
  const allowGiftCard = visible && Boolean(input.isAuthenticated) && Boolean(input.showBalanceOption)
  return {
    visible,
    allowGiftCard,
    summaryKey: allowGiftCard
      ? 'needtoken.checkoutVouchers.summaryBoth'
      : 'needtoken.checkoutVouchers.summaryCouponOnly',
    defaultTab: 'coupon',
    hasAppliedCoupon: Boolean(input.hasAppliedCoupon),
  }
}

export function normalizeCheckoutVoucherTab(
  currentTab: CheckoutVoucherTab,
  allowGiftCard: boolean,
): CheckoutVoucherTab {
  if (!allowGiftCard) return 'coupon'
  return currentTab === 'giftcard' ? 'giftcard' : 'coupon'
}
