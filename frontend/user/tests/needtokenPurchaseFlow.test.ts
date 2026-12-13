import test from 'node:test'
import assert from 'node:assert/strict'
import fs from 'node:fs'
import path from 'node:path'
import { fileURLToPath } from 'node:url'
import { requiresOnlinePayment } from '../src/utils/subscriptionAuthorization.ts'
import {
  normalizeCheckoutVoucherTab,
  resolveCheckoutVoucherUiState,
  resolveFulfillmentPreviewKind,
  resolvePurchaseDescriptionSlots,
} from '../src/templates/needtoken/lib/purchaseFlowPresentation.ts'

const __dirname = path.dirname(fileURLToPath(import.meta.url))
const USER_ROOT = path.resolve(__dirname, '..')

test('checkout voucher state hides gift card tab when requiresOnlinePayment is true and enables both tabs when balance is allowed', () => {
  const onlineOnlyPreview = {
    items: [{ sku_snapshot: { requires_online_payment: true } }],
  }
  const balanceAllowedPreview = {
    items: [{ sku_snapshot: { requires_online_payment: false } }],
  }

  assert.equal(requiresOnlinePayment(onlineOnlyPreview), true)
  assert.equal(requiresOnlinePayment(balanceAllowedPreview), false)

  // 强制在线支付（如代充商品）：已登录也必须同时关闭余额与礼品卡充余额 Tab，仅保留折叠优惠券
  const onlineOnlyState = resolveCheckoutVoucherUiState({
    isAuthenticated: true,
    isResellerTenant: false,
    showBalanceOption: !requiresOnlinePayment(onlineOnlyPreview),
    hasAppliedCoupon: false,
  })
  assert.deepEqual(onlineOnlyState, {
    visible: true,
    allowGiftCard: false,
    summaryKey: 'needtoken.checkoutVouchers.summaryCouponOnly',
    defaultTab: 'coupon',
    hasAppliedCoupon: false,
  })
  assert.equal(normalizeCheckoutVoucherTab('giftcard', onlineOnlyState.allowGiftCard), 'coupon')

  // 支持余额抵扣的普通商品：折叠行提供优惠券与礼品卡充余额双 Tab 切换
  const balanceAllowedState = resolveCheckoutVoucherUiState({
    isAuthenticated: true,
    isResellerTenant: false,
    showBalanceOption: !requiresOnlinePayment(balanceAllowedPreview),
    hasAppliedCoupon: true,
  })
  assert.deepEqual(balanceAllowedState, {
    visible: true,
    allowGiftCard: true,
    summaryKey: 'needtoken.checkoutVouchers.summaryBoth',
    defaultTab: 'coupon',
    hasAppliedCoupon: true,
  })
  assert.equal(normalizeCheckoutVoucherTab('giftcard', balanceAllowedState.allowGiftCard), 'giftcard')
  assert.equal(normalizeCheckoutVoucherTab('coupon', balanceAllowedState.allowGiftCard), 'coupon')

  // 游客态：仅折叠优惠券，不显示礼品卡充余额 Tab
  const guestState = resolveCheckoutVoucherUiState({
    isAuthenticated: false,
    isResellerTenant: false,
    showBalanceOption: false,
  })
  assert.equal(guestState.visible, true)
  assert.equal(guestState.allowGiftCard, false)
  assert.equal(guestState.summaryKey, 'needtoken.checkoutVouchers.summaryCouponOnly')

  // 分销白标店：完全隐藏辅助码区域
  const resellerState = resolveCheckoutVoucherUiState({
    isAuthenticated: true,
    isResellerTenant: true,
    showBalanceOption: true,
  })
  assert.equal(resellerState.visible, false)
  assert.equal(resellerState.allowGiftCard, false)
})

test('resolveFulfillmentPreviewKind classifies recharge, ready account and auto products reliably', () => {
  assert.equal(
    resolveFulfillmentPreviewKind({
      slug: 'chatgpt-pro-200-recharge',
      fulfillment_type: 'auto',
      category: { slug: 'chatgpt-recharge' },
      tags: ['recharge'],
    }),
    'recharge',
  )
  assert.equal(
    resolveFulfillmentPreviewKind({
      slug: 'chatgpt-plus-ready-account',
      fulfillment_type: 'auto',
      category: { slug: 'chatgpt-accounts' },
      tags: ['rental', 'ready-account'],
    }),
    'account',
  )
  assert.equal(
    resolveFulfillmentPreviewKind({
      slug: 'gpt-api-credit-pack',
      fulfillment_type: 'auto',
      category: { slug: 'api-credits' },
      tags: ['credit'],
    }),
    'auto',
  )
  assert.equal(
    resolveFulfillmentPreviewKind({
      slug: 'custom-service',
      fulfillment_type: 'upstream',
    }),
    'recharge',
  )
})

test('resolvePurchaseDescriptionSlots deduplicates description so detail card never repeats header subtitle', () => {
  const slots = resolvePurchaseDescriptionSlots('  官方直充  \n  无需账号密码  ')
  assert.equal(slots.headerSubtitle, '官方直充 无需账号密码')
  assert.equal(slots.showDetailDescription, false)

  const emptySlots = resolvePurchaseDescriptionSlots('')
  assert.equal(emptySlots.headerSubtitle, '')
  assert.equal(emptySlots.showDetailDescription, false)
})

test('ServicePurchasePage and CheckoutPanel enforce deduplicated description, default-collapsed notes and gated gift card UI', () => {
  const purchaseSrc = fs.readFileSync(
    path.join(USER_ROOT, 'src/templates/needtoken/components/ServicePurchasePage.vue'),
    'utf8',
  )
  const checkoutSrc = fs.readFileSync(
    path.join(USER_ROOT, 'src/templates/needtoken/components/CheckoutPanel.vue'),
    'utf8',
  )

  // 描述绝不在 SKU 详情区复读
  assert.equal(purchaseSrc.includes('selected-description'), false)
  assert.equal(purchaseSrc.includes('descriptionSlots.headerSubtitle'), true)

  // 所有商品说明与须知 <details> 默认折叠，不再受 compactCheckout 强制桌面展开
  assert.equal(purchaseSrc.includes(':open="!compactCheckout"'), false)
  assert.equal(purchaseSrc.includes('<details class="purchase-collapsible">'), true)
  assert.equal(purchaseSrc.includes('<details class="purchase-collapsible inline-product-content">'), true)

  // CheckoutPanel 不再存在绕过 showBalanceOption 的裸礼品卡块，且必须具备折叠双码与移动端吸底支付栏
  assert.equal(checkoutSrc.includes('v-if="userAuthStore.isAuthenticated && !isResellerTenant" class="nt-checkout-giftcard"'), false)
  assert.equal(checkoutSrc.includes('v-if="voucherUi.allowGiftCard" class="nt-voucher-tabs"'), true)
  assert.equal(checkoutSrc.includes('data-checkout-vouchers'), true)
  assert.equal(checkoutSrc.includes('data-checkout-mobile-bar'), true)
})

test('all three locale files define complete checkoutVouchers and purchaseCompact keys', () => {
  const requiredVoucherKeys = [
    'summaryBoth',
    'summaryCouponOnly',
    'tabCoupon',
    'tabGiftCard',
    'tabsLabel',
    'applyAction',
    'clearAction',
    'appliedBadge',
    'savedBadge',
  ]
  const requiredCompactKeys = [
    'confirmAndCheckout',
    'payNow',
    'stepPayShort',
    'stepDeliveryShort',
    'highlightsTitle',
    'fulfillmentPreviewTitle',
    'detailsToggle',
    'checkoutDetailsToggle',
    'selectedPlanSummary',
    'securePaymentHint',
    'invoiceRequestShort',
  ]

  for (const localeFile of ['zh-CN.json', 'zh-TW.json', 'en-US.json']) {
    const data = JSON.parse(
      fs.readFileSync(path.join(USER_ROOT, 'src/i18n/locales', localeFile), 'utf8'),
    )
    const vouchers = data?.needtoken?.checkoutVouchers
    const compact = data?.needtoken?.purchaseCompact
    assert.ok(vouchers, `${localeFile} missing needtoken.checkoutVouchers`)
    assert.ok(compact, `${localeFile} missing needtoken.purchaseCompact`)

    for (const key of requiredVoucherKeys) {
      assert.equal(typeof vouchers[key], 'string', `${localeFile} checkoutVouchers.${key} must be string`)
      assert.ok(vouchers[key].trim().length > 0, `${localeFile} checkoutVouchers.${key} must not be empty`)
    }
    for (const key of requiredCompactKeys) {
      assert.equal(typeof compact[key], 'string', `${localeFile} purchaseCompact.${key} must be string`)
      assert.ok(compact[key].trim().length > 0, `${localeFile} purchaseCompact.${key} must not be empty`)
    }
    for (const kind of ['recharge', 'account', 'auto']) {
      for (const step of ['s1', 's2', 's3']) {
        const text = compact?.fulfillmentSteps?.[kind]?.[step]
        assert.equal(typeof text, 'string', `${localeFile} fulfillmentSteps.${kind}.${step} must be string`)
        assert.ok(text.trim().length > 0, `${localeFile} fulfillmentSteps.${kind}.${step} must not be empty`)
      }
    }
  }
})
