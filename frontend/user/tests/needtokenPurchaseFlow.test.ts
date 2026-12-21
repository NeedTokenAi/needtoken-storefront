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
import {
  computeFallbackTotalAmount,
  resolveOfferAfterSales,
  resolveOfferNotices,
  resolveOfferPaymentMethodMeta,
  resolveOfferSkuLayoutMode,
  resolveOfferStockBadgeState,
  shouldShowOfferQuantityStepper,
  splitDescriptionToBullets,
} from '../src/templates/needtoken/lib/offerCardPresentation.ts'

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

test('offerCardPresentation handles SKU layout modes, quantity stepper gating and long description truncation', () => {
  assert.equal(resolveOfferSkuLayoutMode(1, 0), 'single')
  assert.equal(resolveOfferSkuLayoutMode(2, 1), 'inline_segmented')
  assert.equal(resolveOfferSkuLayoutMode(4, 0), 'inline_segmented')
  assert.equal(resolveOfferSkuLayoutMode(5, 1), 'left_chips')
  assert.equal(resolveOfferSkuLayoutMode(4, 2), 'left_chips')

  assert.equal(shouldShowOfferQuantityStepper(1, 1), false)
  assert.equal(shouldShowOfferQuantityStepper(null, 1), true)
  assert.equal(shouldShowOfferQuantityStepper(5, 1), true)
  assert.equal(shouldShowOfferQuantityStepper(2, 2), false)

  const shortSplit = splitDescriptionToBullets('正规开通；支持续费。数分钟到账')
  assert.deepEqual(shortSplit.items, ['正规开通', '支持续费', '数分钟到账'])
  assert.equal(shortSplit.truncated, false)

  const longSplit = splitDescriptionToBullets(
    '• 第一条特别长的内容' + '测试'.repeat(50) + '\n第二条\n第三条\n第四条被收纳到完整弹窗',
    3,
    40,
  )
  assert.equal(longSplit.items.length, 3)
  assert.equal(longSplit.items[0]?.endsWith('…'), true)
  assert.equal(longSplit.truncated, true)

  assert.equal(computeFallbackTotalAmount('1588.00', 2), '3176.00')
  assert.equal(computeFallbackTotalAmount('invalid', 1), null)
})

test('offerCardPresentation injects platform tool links for NeedToken and strips them for reseller white-label tenants', () => {
  const gptRecharge = resolveOfferNotices('recharge', 'gpt', false)
  const gptTools = gptRecharge.flatMap(item => item.links ?? []).map(link => link.to)
  assert.deepEqual(gptTools, ['/tools/codex-account', '/tools/radar'])

  const claudeRecharge = resolveOfferNotices('recharge', 'claude', false)
  assert.deepEqual(
    claudeRecharge.flatMap(item => item.links ?? []).map(link => link.to),
    ['/tools/environment'],
  )

  const accountNotices = resolveOfferNotices('account', 'gpt', false)
  assert.deepEqual(
    accountNotices.flatMap(item => item.links ?? []).map(link => link.to),
    ['/free-apple-id'],
  )

  const resellerGpt = resolveOfferNotices('recharge', 'gpt', true)
  assert.deepEqual(resellerGpt.flatMap(item => item.links ?? []), [])

  assert.equal(resolveOfferAfterSales('recharge', false).showBrandSignature, true)
  assert.equal(resolveOfferAfterSales('recharge', true).showBrandSignature, false)
})

test('resolveOfferPaymentMethodMeta maps real channel data without fabricating discounts', () => {
  const alipay = resolveOfferPaymentMethodMeta({
    id: 1,
    name: '支付宝',
    channel_type: 'alipay',
    provider_type: 'epay',
  })
  assert.equal(alipay.mark, 'alipay')
  assert.equal(alipay.fallbackIconSrc, '/payment/alipay.svg')
  assert.equal(alipay.descriptionKey, 'needtoken.offerPage.paymentDesc.alipay')
  assert.equal(alipay.badgeText, '')

  const usdt = resolveOfferPaymentMethodMeta({
    id: 2,
    name: 'USDT (TRC20)',
    channel_type: 'tron-usdt',
    provider_type: 'dujiaopay',
  })
  assert.equal(usdt.mark, 'usdt')
  assert.equal(usdt.networkLabel, 'TRC20')
  assert.equal(usdt.descriptionKey, 'needtoken.offerPage.paymentDesc.usdtNetwork')
  assert.equal(usdt.badgeText, '')

  const withFee = resolveOfferPaymentMethodMeta(
    {
      id: 3,
      name: 'Stripe',
      channel_type: 'stripe',
      fee_policy: 'customer_surcharge',
      fee_rate: '2.5',
      fixed_fee: '0.00',
    },
    { feeRateText: '2.50%' },
  )
  assert.equal(withFee.badgeTone, 'fee')
  assert.equal(withFee.badgeText, '+2.50%')

  const hiddenStock = resolveOfferStockBadgeState(
    { stock_status: 'in_stock', stock_quantity_hidden: true },
    { stock_status: 'in_stock', stock_quantity_hidden: true, auto_stock_available: 3 },
  )
  assert.equal(hiddenStock.state, 'available')
  assert.equal(hiddenStock.showCount, false)
})

test('one-screen offer page, CheckoutPanel and guest credential banner enforce all architecture invariants', () => {
  const purchaseSrc = fs.readFileSync(
    path.join(USER_ROOT, 'src/templates/needtoken/components/ServicePurchasePage.vue'),
    'utf8',
  )
  const offerCheckoutSrc = fs.readFileSync(
    path.join(USER_ROOT, 'src/templates/needtoken/components/OfferCheckoutPane.vue'),
    'utf8',
  )
  const offerFlowSrc = fs.readFileSync(
    path.join(USER_ROOT, 'src/templates/needtoken/components/OfferFlowStrip.vue'),
    'utf8',
  )
  const checkoutPanelSrc = fs.readFileSync(
    path.join(USER_ROOT, 'src/templates/needtoken/components/CheckoutPanel.vue'),
    'utf8',
  )
  const paymentViewSrc = fs.readFileSync(path.join(USER_ROOT, 'src/views/Payment.vue'), 'utf8')
  const guestOrderViewSrc = fs.readFileSync(path.join(USER_ROOT, 'src/views/GuestOrderDetail.vue'), 'utf8')
  const bannerSrc = fs.readFileSync(path.join(USER_ROOT, 'src/components/GuestAutoPasswordBanner.vue'), 'utf8')
  const manualFormSrc = fs.readFileSync(path.join(USER_ROOT, 'src/components/checkout/CheckoutManualForm.vue'), 'utf8')

  // ServicePurchasePage 彻底取消两步拆页，合为单张一屏一体大卡
  assert.equal(purchaseSrc.includes('data-offer-onescreen'), true)
  assert.equal(purchaseSrc.includes('data-offer-card'), true)
  assert.equal(purchaseSrc.includes('inlineCheckout'), false)
  assert.equal(purchaseSrc.includes('<InvoiceRequestEditor headless'), true)
  assert.equal(purchaseSrc.includes('data-offer-invoice-trigger'), true)
  assert.equal(purchaseSrc.includes('data-offer-support-trigger'), true)

  // OfferCheckoutPane 启用自动预选渠道 + 游客单邮箱自动签发密码 + 严格礼品卡门禁 + 紧凑交付表单
  assert.equal(offerCheckoutSrc.includes('autoSelectFirstChannel: true'), true)
  assert.equal(offerCheckoutSrc.includes('guestAutoPassword: true'), true)
  assert.equal(offerCheckoutSrc.includes('v-if="voucherUi.allowGiftCard"'), true)
  assert.equal(offerCheckoutSrc.includes('data-offer-optional-password'), true)
  assert.equal(offerCheckoutSrc.includes('data-offer-mobile-bar'), true)
  assert.match(offerCheckoutSrc, /<CheckoutManualForm[\s\S]*?\bcompact\b/)
  assert.equal(offerCheckoutSrc.includes('<Coins'), true)

  // OfferCheckoutPane 紧凑精修不变量：邮箱说明收敛为悬浮/点击气泡、隐藏可见验证码文案行保留无障碍、沙箱标签按需并入网络行
  assert.equal(offerCheckoutSrc.includes('data-offer-email-hint-trigger'), true)
  assert.equal(offerCheckoutSrc.includes('data-offer-email-hint-popover'), true)
  assert.equal(offerCheckoutSrc.includes('role="tooltip"'), true)
  assert.equal(offerCheckoutSrc.includes('nt-offer-field-hint'), false)
  assert.equal(offerCheckoutSrc.includes('nt-offer-captcha-label'), false)
  assert.equal(offerCheckoutSrc.includes('data-offer-captcha'), true)
  assert.equal(offerCheckoutSrc.includes(':aria-label="t(\'auth.common.captchaLabel\')"'), true)
  assert.equal(offerCheckoutSrc.includes('showInlineNetworkSandbox'), true)

  // CheckoutManualForm 使用 @container 容器查询而非视口断点，textarea/radio/checkbox 跨整行，支持 compact 紧凑模式
  assert.equal(manualFormSrc.includes('@container'), true)
  assert.equal(manualFormSrc.includes('@[480px]:grid-cols-2'), true)
  assert.equal(manualFormSrc.includes('md:grid-cols-2'), false)
  assert.equal(manualFormSrc.includes("'col-span-full': isFullWidthField(field.type)"), true)
  assert.equal(manualFormSrc.includes("new Set(['textarea', 'radio', 'checkbox'])"), true)
  assert.equal(manualFormSrc.includes('compact?: boolean'), true)
  assert.equal(manualFormSrc.includes('p-3.5'), true)
  // compact 一屏商品页移除占高度的 h2 主标题与说明文案，单商品隐藏重复商品名 h3（非 compact 与多商品仍保留）
  assert.match(manualFormSrc, /<h2\s+v-if="!compact"/)
  assert.match(manualFormSrc, /<p\s+v-if="!compact"/)
  assert.match(manualFormSrc, /<h3[\s\S]*?v-if="!compact \|\| manualFormProducts\.length > 1"/)
  assert.equal(manualFormSrc.includes(`:aria-label="compact ? t('checkout.manualFormTitle') : undefined"`), true)

  // OfferFlowStrip 具备授权安全气泡
  assert.equal(offerFlowSrc.includes('data-offer-auth-help-trigger'), true)
  assert.equal(offerFlowSrc.includes('data-offer-auth-popover'), true)

  // CheckoutPanel 仍保留给 /checkout 独立路由使用并守卫礼品卡门禁
  assert.equal(checkoutPanelSrc.includes('v-if="voucherUi.allowGiftCard" class="nt-voucher-tabs"'), true)
  assert.equal(checkoutPanelSrc.includes('data-checkout-vouchers'), true)

  // /pay 与 /guest/orders/:order_no 均接入游客自动查单密码防丢横幅，且绝不写 localStorage 或 console.log
  assert.equal(paymentViewSrc.includes('GuestAutoPasswordBanner'), true)
  assert.equal(guestOrderViewSrc.includes('GuestAutoPasswordBanner'), true)
  assert.equal(bannerSrc.includes('localStorage'), false)
  assert.equal(bannerSrc.includes('console.log'), false)
})

test('all three locale files define complete checkoutVouchers, purchaseCompact and offerPage keys', () => {
  const requiredVoucherKeys = [
    'summaryBoth', 'summaryCouponOnly', 'tabCoupon', 'tabGiftCard',
    'tabsLabel', 'applyAction', 'clearAction', 'appliedBadge', 'savedBadge',
  ]
  const requiredCompactKeys = [
    'confirmAndCheckout', 'payNow', 'stepPayShort', 'stepDeliveryShort',
    'highlightsTitle', 'fulfillmentPreviewTitle', 'detailsToggle', 'checkoutDetailsToggle',
    'selectedPlanSummary', 'securePaymentHint', 'invoiceRequestShort',
  ]
  const requiredOfferLeafPaths = [
    'backToCatalog', 'unitPriceLabel', 'orderTotalLabel', 'defaultUnit',
    'totalUnitSuffix', 'unitMultiplyHint', 'perPeriodTag', 'stockPurchasable',
    'memberOnlyHint', 'secureHint', 'submitOrder', 'paymentModePrefix',
    'paymentFeeSuffix', 'noChannelsHint', 'contactSupportAction',
    'contactEmailLabel', 'contactEmailPlaceholder', 'contactEmailHint', 'contactEmailHintAria',
    'contactEmailRequired', 'haveAccountLogin', 'customPasswordToggle',
    'customPasswordPlaceholder', 'signedInAs', 'voucherTriggerCoupon',
    'voucherTriggerBoth', 'viewMoreBenefits', 'fullProductDetails',
    'closeDetails', 'relatedBarLabel', 'brandSignature',
    'labels.benefits', 'labels.notices', 'labels.afterSales',
    'deliveryModes.recharge', 'deliveryModes.account', 'deliveryModes.auto',
    'defaultBenefits.recharge', 'defaultBenefits.account', 'defaultBenefits.auto',
    'tools.accountCheck', 'tools.resetRadar', 'tools.envCheck', 'tools.appleId', 'tools.apiDocs',
    'afterSales.recharge', 'afterSales.account', 'afterSales.auto',
    'trust.warrantyTitle', 'trust.warrantySub', 'trust.invoiceTitle',
    'trust.invoiceSub', 'trust.invoiceFilled', 'trust.supportTitle', 'trust.supportSub',
    'flow.recharge.s1', 'flow.recharge.s2', 'flow.recharge.s3',
    'flow.account.s1', 'flow.account.s2', 'flow.account.s3',
    'flow.auto.s1', 'flow.auto.s2', 'flow.auto.s3',
    'authHelp.triggerAria', 'authHelp.title', 'authHelp.body', 'authHelp.note',
    'paymentDesc.alipay', 'paymentDesc.wechat', 'paymentDesc.usdt',
    'paymentDesc.usdtNetwork', 'paymentDesc.crypto', 'paymentDesc.cryptoNetwork',
    'paymentDesc.paypal', 'paymentDesc.card', 'paymentDesc.unionpay', 'paymentDesc.generic',
    'guestCredBanner.title', 'guestCredBanner.hint', 'guestCredBanner.copyAction',
    'guestCredBanner.copied', 'guestCredBanner.dismiss',
    'guestCredBanner.orderNoLabel', 'guestCredBanner.emailLabel', 'guestCredBanner.passwordLabel',
  ]

  const getPath = (obj: any, dotPath: string): unknown => dotPath.split('.').reduce((acc, seg) => acc?.[seg], obj)

  for (const localeFile of ['zh-CN.json', 'zh-TW.json', 'en-US.json']) {
    const data = JSON.parse(
      fs.readFileSync(path.join(USER_ROOT, 'src/i18n/locales', localeFile), 'utf8'),
    )
    const vouchers = data?.needtoken?.checkoutVouchers
    const compact = data?.needtoken?.purchaseCompact
    const offerPage = data?.needtoken?.offerPage
    assert.ok(vouchers, `${localeFile} missing needtoken.checkoutVouchers`)
    assert.ok(compact, `${localeFile} missing needtoken.purchaseCompact`)
    assert.ok(offerPage, `${localeFile} missing needtoken.offerPage`)

    for (const key of requiredVoucherKeys) {
      assert.equal(typeof vouchers[key], 'string', `${localeFile} checkoutVouchers.${key} must be string`)
      assert.ok(vouchers[key].trim().length > 0)
    }
    for (const key of requiredCompactKeys) {
      assert.equal(typeof compact[key], 'string', `${localeFile} purchaseCompact.${key} must be string`)
      assert.ok(compact[key].trim().length > 0)
    }
    for (const kind of ['recharge', 'account', 'auto']) {
      for (const step of ['s1', 's2', 's3']) {
        const text = compact?.fulfillmentSteps?.[kind]?.[step]
        assert.equal(typeof text, 'string')
        assert.ok(text.trim().length > 0)
      }
    }
    for (const leaf of requiredOfferLeafPaths) {
      const value = getPath(offerPage, leaf)
      assert.equal(typeof value, 'string', `${localeFile} offerPage.${leaf} must be string`)
      assert.ok((value as string).trim().length > 0, `${localeFile} offerPage.${leaf} must not be empty`)
    }
  }
})
