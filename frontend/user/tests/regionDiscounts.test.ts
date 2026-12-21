import test from 'node:test'
import assert from 'node:assert/strict'
import fs from 'node:fs'
import path from 'node:path'
import { fileURLToPath } from 'node:url'
import {
  computeRegionDiscountPreview,
  extractEnabledRegionDiscountOptions,
  findEnabledRegionDiscountOption,
  formatRegionDiscountBadgeAmount,
  isRegionCouponStackBlocked,
  localizeRegionDiscountError,
  parseRegionDiscountsConfig,
  resolveDefaultRegionCode,
  resolveOrderItemRegionTag,
  resolveRegionDiscountLabel,
  toggleRegionSelection,
} from '../src/templates/needtoken/lib/regionDiscounts.ts'

const __dirname = path.dirname(fileURLToPath(import.meta.url))
const USER_ROOT = path.resolve(__dirname, '..')

const sampleOptionalConfig = {
  mode: 'optional',
  default_region: '',
  allow_coupon_stack: false,
  options: [
    {
      region_code: 'PH',
      label: { 'zh-CN': '菲区', 'zh-TW': '菲區', 'en-US': 'Philippines' },
      discount_type: 'fixed',
      discount_amount: '20.00',
      enabled: true,
      sort_order: 2,
    },
    {
      region_code: 'CL',
      label: { 'zh-CN': '智利区', 'zh-TW': '智利區', 'en-US': 'Chile' },
      discount_type: 'fixed',
      discount_amount: '50.00',
      enabled: true,
      sort_order: 1,
    },
    {
      region_code: 'TR',
      label: { 'zh-CN': '土区', 'zh-TW': '土區', 'en-US': 'Turkey' },
      discount_type: 'fixed',
      discount_amount: '30.00',
      enabled: false,
      sort_order: 0,
    },
    {
      region_code: 'GLOBAL',
      label: { 'zh-CN': '全球不限区', 'zh-TW': '全球不限區', 'en-US': 'Global' },
      discount_type: 'fixed',
      discount_amount: '15.00',
      enabled: true,
      sort_order: 3,
    },
  ],
}

test('extractEnabledRegionDiscountOptions filters disabled, sorts by sort_order, and zeroes GLOBAL', () => {
  const options = extractEnabledRegionDiscountOptions(sampleOptionalConfig)
  assert.deepEqual(
    options.map((opt) => [opt.region_code, opt.discount_amount]),
    [
      ['CL', '50.00'],
      ['PH', '20.00'],
      ['GLOBAL', '0.00'],
    ],
  )
  assert.equal(parseRegionDiscountsConfig({ mode: 'optional', options: [] }), null)
  assert.equal(parseRegionDiscountsConfig(null), null)
})

test('optional mode resolves default_region when enabled and allows toggling off selection', () => {
  const optionalNoDefault = parseRegionDiscountsConfig(sampleOptionalConfig)
  assert.ok(optionalNoDefault)
  assert.equal(resolveDefaultRegionCode(optionalNoDefault), '')

  const optionalWithDefault = parseRegionDiscountsConfig({
    ...sampleOptionalConfig,
    default_region: 'cl',
  })
  assert.ok(optionalWithDefault)
  assert.equal(resolveDefaultRegionCode(optionalWithDefault), 'CL')

  // 点击选 CL，再次点击取消恢复原价
  const selected = toggleRegionSelection(optionalNoDefault, '', 'cl')
  assert.equal(selected, 'CL')
  assert.equal(toggleRegionSelection(optionalNoDefault, selected, 'CL'), '')
  // 切换至 PH
  assert.equal(toggleRegionSelection(optionalNoDefault, 'CL', 'PH'), 'PH')
})

test('required mode defaults to default_region or first enabled option and keeps single selection', () => {
  const requiredNoDefault = parseRegionDiscountsConfig({
    ...sampleOptionalConfig,
    mode: 'required',
    default_region: '',
  })
  assert.ok(requiredNoDefault)
  assert.equal(resolveDefaultRegionCode(requiredNoDefault), 'CL')
  // 再次点击不可取消
  assert.equal(toggleRegionSelection(requiredNoDefault, 'CL', 'CL'), 'CL')
  // 切换有效地区
  assert.equal(toggleRegionSelection(requiredNoDefault, 'CL', 'PH'), 'PH')

  const requiredWithDefault = parseRegionDiscountsConfig({
    ...sampleOptionalConfig,
    mode: 'required',
    default_region: 'PH',
  })
  assert.equal(resolveDefaultRegionCode(requiredWithDefault), 'PH')
  // currentCode 命中启用项时保持原选择
  assert.equal(resolveDefaultRegionCode(requiredWithDefault, 'CL'), 'CL')
})

test('resolveRegionDiscountLabel falls back gracefully across zh-CN, zh-TW, en-US and region_code', () => {
  const label = { 'zh-CN': '智利区', 'zh-TW': '智利區', 'en-US': 'Chile' }
  assert.equal(resolveRegionDiscountLabel(label, 'zh-CN', 'CL'), '智利区')
  assert.equal(resolveRegionDiscountLabel(label, 'zh-TW', 'CL'), '智利區')
  assert.equal(resolveRegionDiscountLabel(label, 'en-US', 'CL'), 'Chile')
  assert.equal(resolveRegionDiscountLabel({ 'zh-CN': '智利区' }, 'zh-TW', 'CL'), '智利区')
  assert.equal(resolveRegionDiscountLabel({ 'en-US': 'Chile' }, 'zh-CN', 'CL'), 'Chile')
  assert.equal(resolveRegionDiscountLabel(undefined, 'zh-CN', 'cl'), 'CL')
})

test('computeRegionDiscountPreview calculates local instant price with 0.01 floor and quantity', () => {
  const config = parseRegionDiscountsConfig(sampleOptionalConfig)
  const chile = findEnabledRegionDiscountOption(config, 'CL')
  const globalOpt = findEnabledRegionDiscountOption(config, 'GLOBAL')

  const single = computeRegionDiscountPreview({ unitPrice: '149.00', quantity: 1, option: chile })
  assert.deepEqual(single, {
    originalTotal: '149.00',
    unitDiscount: '50.00',
    totalDiscount: '50.00',
    payableUnitPrice: '99.00',
    payableTotal: '99.00',
    hasDiscount: true,
  })

  const multi = computeRegionDiscountPreview({ unitPrice: '149.00', quantity: 2, option: chile })
  assert.deepEqual(multi, {
    originalTotal: '298.00',
    unitDiscount: '50.00',
    totalDiscount: '100.00',
    payableUnitPrice: '99.00',
    payableTotal: '198.00',
    hasDiscount: true,
  })

  // 底价保护：减免额 >= 单价时保留 0.01
  const floorProtected = computeRegionDiscountPreview({ unitPrice: '30.00', quantity: 1, option: chile })
  assert.equal(floorProtected?.unitDiscount, '29.99')
  assert.equal(floorProtected?.payableTotal, '0.01')

  // GLOBAL 0 减免
  const globalPreview = computeRegionDiscountPreview({ unitPrice: '149.00', quantity: 1, option: globalOpt })
  assert.equal(globalPreview?.hasDiscount, false)
  assert.equal(globalPreview?.payableTotal, '149.00')
})

test('formatRegionDiscountBadgeAmount formats CNY integers/decimals, omits zero, and converts USD', () => {
  assert.equal(
    formatRegionDiscountBadgeAmount('50.00', {
      settlementCurrency: 'CNY',
      displayCurrency: 'CNY',
      locale: 'zh-CN',
    }),
    '-¥50',
  )
  assert.equal(
    formatRegionDiscountBadgeAmount('20.50', {
      settlementCurrency: 'CNY',
      displayCurrency: 'CNY',
      locale: 'zh-CN',
    }),
    '-¥20.50',
  )
  assert.equal(
    formatRegionDiscountBadgeAmount('0.00', {
      settlementCurrency: 'CNY',
      displayCurrency: 'CNY',
      locale: 'zh-CN',
    }),
    '',
  )
  assert.equal(
    formatRegionDiscountBadgeAmount('50.00', {
      settlementCurrency: 'CNY',
      displayCurrency: 'USD',
      rate: '7.2',
      locale: 'en-US',
    }),
    '≈ -$6.94',
  )
  assert.equal(
    formatRegionDiscountBadgeAmount('72.00', {
      settlementCurrency: 'CNY',
      displayCurrency: 'USD',
      rate: '7.2',
      locale: 'zh-CN',
    }),
    '≈ -$10',
  )
})

test('isRegionCouponStackBlocked and localizeRegionDiscountError guard non-stackable coupons', () => {
  const nonStackable = parseRegionDiscountsConfig({ ...sampleOptionalConfig, allow_coupon_stack: false })
  const stackable = parseRegionDiscountsConfig({ ...sampleOptionalConfig, allow_coupon_stack: true })

  assert.equal(isRegionCouponStackBlocked(nonStackable, 'CL'), true)
  assert.equal(isRegionCouponStackBlocked(nonStackable, 'GLOBAL'), false)
  assert.equal(isRegionCouponStackBlocked(nonStackable, ''), false)
  assert.equal(isRegionCouponStackBlocked(stackable, 'CL'), false)

  const t = (key: string) => `[translated:${key}]`
  assert.equal(
    localizeRegionDiscountError('error.region_discount_coupon_not_stackable', t),
    '[translated:error.region_discount_coupon_not_stackable]',
  )
  assert.equal(
    localizeRegionDiscountError('error.region_discount_required', t),
    '[translated:error.region_discount_required]',
  )
  assert.equal(
    localizeRegionDiscountError('当前地区优惠不可与优惠券叠加使用', t),
    '当前地区优惠不可与优惠券叠加使用',
  )
})

test('resolveOrderItemRegionTag prefers sku_snapshot.region_discount label and falls back to region_code', () => {
  const withSnapshot = resolveOrderItemRegionTag(
    {
      region_code: 'CL',
      region_discount_amount: '50.00',
      sku_snapshot: {
        region_discount: {
          region_code: 'CL',
          label: { 'zh-CN': '智利区', 'zh-TW': '智利區', 'en-US': 'Chile' },
          discount_amount: '50.00',
        },
      },
    },
    'zh-CN',
    'CNY',
  )
  assert.equal(withSnapshot?.text, '智利区 · -¥50')

  const enSnapshot = resolveOrderItemRegionTag(
    {
      region_code: 'CL',
      region_discount_amount: '50.00',
      sku_snapshot: {
        region_discount: {
          region_code: 'CL',
          label: { 'zh-CN': '智利区', 'en-US': 'Chile' },
          discount_amount: '50.00',
        },
      },
    },
    'en-US',
    'CNY',
  )
  assert.equal(enSnapshot?.text, 'Chile · -¥50')

  const codeFallback = resolveOrderItemRegionTag(
    {
      region_code: 'PH',
      region_discount_amount: '20.50',
      sku_snapshot: {},
    },
    'zh-CN',
    'CNY',
  )
  assert.equal(codeFallback?.text, 'PH · -¥20.50')

  const globalOnly = resolveOrderItemRegionTag(
    {
      region_code: 'GLOBAL',
      region_discount_amount: '0.00',
      sku_snapshot: {
        region_discount: {
          region_code: 'GLOBAL',
          label: { 'zh-CN': '全球不限区' },
          discount_amount: '0.00',
        },
      },
    },
    'zh-CN',
    'CNY',
  )
  assert.equal(globalOnly?.text, '全球不限区')

  assert.equal(resolveOrderItemRegionTag({ sku_snapshot: {} }, 'zh-CN', 'CNY'), null)
})

test('checkout, payment, order detail views and tri-locale i18n wire region discounts completely', () => {
  const offerSrc = fs.readFileSync(
    path.join(USER_ROOT, 'src/templates/needtoken/components/OfferCheckoutPane.vue'),
    'utf8',
  )
  assert.ok(offerSrc.includes('data-offer-region-row'), 'OfferCheckoutPane must render region row')
  assert.ok(offerSrc.includes('data-offer-region-discount-tag'), 'OfferCheckoutPane must render region discount tag')
  assert.ok(offerSrc.includes('data-offer-original-price'), 'OfferCheckoutPane must render inline strikethrough original price')
  assert.ok(offerSrc.includes('data-offer-region-coupon-hint'), 'OfferCheckoutPane must render non-stackable coupon hint')

  const useCheckoutSrc = fs.readFileSync(path.join(USER_ROOT, 'src/composables/useCheckout.ts'), 'utf8')
  assert.ok(useCheckoutSrc.includes('region_code:'), 'useCheckout must forward region_code in buildItemsPayload')
  assert.ok(useCheckoutSrc.includes('previewRegionDiscount'), 'useCheckout must expose previewRegionDiscount')
  assert.ok(useCheckoutSrc.includes('missingRequiredRegion'), 'useCheckout must validate required region')
  assert.ok(useCheckoutSrc.includes('localizeRegionDiscountError'), 'useCheckout must translate raw region discount errors')

  const helpersSrc = fs.readFileSync(path.join(USER_ROOT, 'src/composables/useOrderDisplayHelpers.ts'), 'utf8')
  assert.ok(helpersSrc.includes('item?.region_discount_amount'), 'useOrderDisplayHelpers must include region_discount_amount in item discount total')
  assert.ok(helpersSrc.includes('orderItemRegionTag'), 'useOrderDisplayHelpers must expose orderItemRegionTag')

  const paymentViews = [
    'src/components/payment/PaymentAmountBreakdown.vue',
    'src/views/Payment.vue',
    'src/templates/vault/Payment.vue',
    'src/templates/atelier/Payment.vue',
  ]
  for (const rel of paymentViews) {
    const src = fs.readFileSync(path.join(USER_ROOT, rel), 'utf8')
    assert.ok(src.includes('order.region_discount_amount'), `${rel} must render order.region_discount_amount`)
    assert.ok(src.includes('data-payment-region-discount'), `${rel} must mark region discount row`)
  }

  const orderDetailViews = [
    'src/views/OrderDetail.vue',
    'src/views/GuestOrderDetail.vue',
    'src/templates/vault/components/VaultOrderBody.vue',
    'src/templates/atelier/components/AtelierOrderBody.vue',
  ]
  for (const rel of orderDetailViews) {
    const src = fs.readFileSync(path.join(USER_ROOT, rel), 'utf8')
    assert.ok(src.includes('order.region_discount_amount'), `${rel} must render order.region_discount_amount`)
    assert.ok(src.includes('data-order-amount-region-discount'), `${rel} must mark order amount region discount`)
  }

  const orderItemTagViews = [
    'src/views/OrderDetail.vue',
    'src/views/GuestOrderDetail.vue',
    'src/templates/vault/components/VaultOrderItem.vue',
    'src/templates/atelier/components/AtelierOrderBody.vue',
  ]
  for (const rel of orderItemTagViews) {
    const src = fs.readFileSync(path.join(USER_ROOT, rel), 'utf8')
    assert.ok(src.includes('data-order-item-region-tag'), `${rel} must render order item region pill`)
  }

  for (const locale of ['zh-CN', 'zh-TW', 'en-US']) {
    const json = JSON.parse(fs.readFileSync(path.join(USER_ROOT, `src/i18n/locales/${locale}.json`), 'utf8'))
    assert.ok(json.error?.region_discount_invalid, `${locale} missing error.region_discount_invalid`)
    assert.ok(json.error?.region_discount_required, `${locale} missing error.region_discount_required`)
    assert.ok(json.error?.region_discount_coupon_not_stackable, `${locale} missing error.region_discount_coupon_not_stackable`)
    assert.ok(json.checkout?.previewRegionDiscount, `${locale} missing checkout.previewRegionDiscount`)
    assert.ok(json.orderDetail?.amountRegionDiscount, `${locale} missing orderDetail.amountRegionDiscount`)
    assert.ok(json.orderDetail?.regionDiscountLabel, `${locale} missing orderDetail.regionDiscountLabel`)
    assert.ok(json.needtoken?.offerPage?.regionLabel, `${locale} missing needtoken.offerPage.regionLabel`)
    assert.ok(json.needtoken?.offerPage?.regionCouponNotStackable, `${locale} missing needtoken.offerPage.regionCouponNotStackable`)
    assert.ok(json.needtoken?.offerPage?.regionCouponNotStackableOptional, `${locale} missing needtoken.offerPage.regionCouponNotStackableOptional`)
    assert.ok(json.needtoken?.offerPage?.regionClearAction, `${locale} missing needtoken.offerPage.regionClearAction`)
    assert.ok(json.needtoken?.offerPage?.regionTagLabel, `${locale} missing needtoken.offerPage.regionTagLabel`)
  }
})
