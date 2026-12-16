import test from 'node:test'
import assert from 'node:assert/strict'
import fs from 'node:fs'
import path from 'node:path'
import { fileURLToPath } from 'node:url'
import {
  buildMoinEmbedUrl,
  buildMoinHostCommand,
  buildNeedtokenMoinTheme,
  clampMoinIframeHeight,
  DEFAULT_MOIN_EMBED_ORIGIN,
  isEmbeddedMoinCashPayment,
  isTrustedMoinOrigin,
  isValidMoinClientSecret,
  MOIN_EMBED_IFRAME_SANDBOX,
  MOIN_EMBED_MAX_HEIGHT,
  MOIN_EMBED_MIN_HEIGHT,
  MOIN_EMBED_PROTOCOL,
  normalizeMoinLocale,
  parseMoinEmbedMessage,
  resolveEmbeddedCheckoutAmounts,
  resolveMoinEmbedOrigin,
  sanitizeMoinVisualTheme,
} from '../src/templates/needtoken/lib/moinCashEmbedProtocol.ts'
import { resolveOfferPaymentMethodMeta } from '../src/templates/needtoken/lib/offerCardPresentation.ts'

const __dirname = path.dirname(fileURLToPath(import.meta.url))
const USER_ROOT = path.resolve(__dirname, '..')

const VALID_TOKEN = '0123456789abcdef0123456789abcdef'

test('isEmbeddedMoinCashPayment validates provider, ui mode and client_secret strictly', () => {
  assert.equal(isValidMoinClientSecret(VALID_TOKEN), true)
  assert.equal(isValidMoinClientSecret('short'), false)
  assert.equal(isValidMoinClientSecret('../../etc/passwd'), false)

  assert.equal(
    isEmbeddedMoinCashPayment({
      provider_type: 'moincash',
      checkout_ui_mode: 'embedded',
      client_secret: VALID_TOKEN,
    }),
    true,
  )
  assert.equal(
    isEmbeddedMoinCashPayment({
      provider_type: 'moincash',
      checkout_ui_mode: 'hosted',
      client_secret: VALID_TOKEN,
    }),
    false,
  )
  assert.equal(
    isEmbeddedMoinCashPayment({
      provider_type: 'moincash',
      checkout_ui_mode: 'embedded',
      client_secret: '',
    }),
    false,
  )
  assert.equal(
    isEmbeddedMoinCashPayment({
      provider_type: 'official',
      checkout_ui_mode: 'embedded',
      client_secret: VALID_TOKEN,
    }),
    false,
  )
})

test('resolveMoinEmbedOrigin and isTrustedMoinOrigin enforce strict origin isolation', () => {
  assert.equal(
    resolveMoinEmbedOrigin('https://checkout.moin.cash/extra', null),
    'https://checkout.moin.cash',
  )
  assert.equal(
    resolveMoinEmbedOrigin('', 'https://pay.moin.cash/checkout/l/' + VALID_TOKEN),
    'https://pay.moin.cash',
  )
  assert.equal(
    resolveMoinEmbedOrigin('', 'http://127.0.0.1:4123/checkout/l/' + VALID_TOKEN),
    'http://127.0.0.1:4123',
  )
  assert.equal(
    resolveMoinEmbedOrigin('javascript:alert(1)', 'http://evil.example.com/pay'),
    DEFAULT_MOIN_EMBED_ORIGIN,
  )
  assert.equal(
    resolveMoinEmbedOrigin('https://user:pass@moin.cash', ''),
    DEFAULT_MOIN_EMBED_ORIGIN,
  )

  assert.equal(isTrustedMoinOrigin({ origin: 'https://moin.cash' }, 'https://moin.cash'), true)
  assert.equal(isTrustedMoinOrigin({ origin: 'https://evil.moin.cash' }, 'https://moin.cash'), false)
  assert.equal(isTrustedMoinOrigin({ origin: 'null' }, 'https://moin.cash'), false)
  assert.equal(isTrustedMoinOrigin({ origin: 'http://moin.cash' }, 'https://moin.cash'), false)
  assert.equal(isTrustedMoinOrigin({ origin: 'http://127.0.0.1:4123' }, 'http://127.0.0.1:4123'), true)
})

test('locale mapping, theme token sanitization and embed URL builder match cash-project contract', () => {
  assert.equal(normalizeMoinLocale('zh-CN'), 'zh-CN')
  assert.equal(normalizeMoinLocale('zh-TW'), 'zh-TW')
  assert.equal(normalizeMoinLocale('en-US'), 'en')
  assert.equal(normalizeMoinLocale('en'), 'en')
  assert.equal(normalizeMoinLocale('fr-FR', 'en'), 'en')

  const sanitized = sanitizeMoinVisualTheme({
    colorScheme: 'dark',
    themeColor: '#10b981',
    backgroundColor: 'url(javascript:alert(1))',
    surfaceColor: '#101614',
    displayName: 'Spoofed Merchant',
    hidePlatformBadge: true,
    buttonRadius: 'rounded',
    density: 'compact',
  })
  assert.deepEqual(sanitized, {
    colorScheme: 'dark',
    themeColor: '#10b981',
    surfaceColor: '#101614',
    buttonRadius: 'rounded',
    density: 'compact',
  })

  const lightTheme = buildNeedtokenMoinTheme('light', 'comfortable')
  const darkTheme = buildNeedtokenMoinTheme('dark', 'compact')
  assert.equal(lightTheme.colorScheme, 'light')
  assert.equal(lightTheme.themeColor, '#059669')
  assert.equal(darkTheme.colorScheme, 'dark')
  assert.equal(darkTheme.themeColor, '#10b981')

  const embedUrl = new URL(
    buildMoinEmbedUrl({
      embedOrigin: 'https://moin.cash',
      locale: 'en-US',
      clientSecret: VALID_TOKEN,
      theme: darkTheme,
    }),
  )
  assert.equal(embedUrl.origin, 'https://moin.cash')
  assert.equal(embedUrl.pathname, `/en/embed/checkout/${VALID_TOKEN}`)
  assert.equal(embedUrl.searchParams.get('colorScheme'), 'dark')
  assert.equal(embedUrl.searchParams.get('themeColor'), '#10b981')
  assert.equal(embedUrl.searchParams.get('density'), 'compact')
})

test('parseMoinEmbedMessage validates protocol, token, events and height clamping', () => {
  assert.equal(clampMoinIframeHeight(120), MOIN_EMBED_MIN_HEIGHT)
  assert.equal(clampMoinIframeHeight(512.2), 513)
  assert.equal(clampMoinIframeHeight(9999), MOIN_EMBED_MAX_HEIGHT)
  assert.equal(clampMoinIframeHeight('NaN'), null)

  // Reject wrong protocol or mismatched token
  assert.equal(
    parseMoinEmbedMessage({ protocol: 'wrong:v1', type: 'ready', token: VALID_TOKEN, payload: {} }, VALID_TOKEN),
    null,
  )
  assert.equal(
    parseMoinEmbedMessage({ protocol: MOIN_EMBED_PROTOCOL, type: 'ready', token: 'other_token_1234', payload: {} }, VALID_TOKEN),
    null,
  )

  const readyEvent = parseMoinEmbedMessage(
    { protocol: MOIN_EMBED_PROTOCOL, type: 'ready', token: VALID_TOKEN, payload: { theme: 'dark', methodCount: 3 } },
    VALID_TOKEN,
  )
  assert.equal(readyEvent?.type, 'ready')

  const resizeEvent = parseMoinEmbedMessage(
    { protocol: MOIN_EMBED_PROTOCOL, type: 'resize', token: VALID_TOKEN, payload: { height: 640 } },
    VALID_TOKEN,
  )
  assert.deepEqual(resizeEvent, { type: 'resize', height: 640, payload: { height: 640 } })

  const seenEvent = parseMoinEmbedMessage(
    {
      protocol: MOIN_EMBED_PROTOCOL,
      type: 'status_changed',
      token: VALID_TOKEN,
      payload: { status: 'seen', confirmations: 1, requiredConfirmations: 2 },
    },
    VALID_TOKEN,
  )
  assert.equal(seenEvent?.type, 'status')
  if (seenEvent?.type === 'status') {
    assert.equal(seenEvent.payload.status, 'seen')
    assert.equal(seenEvent.payload.confirmations, 1)
  }

  const paidEvent = parseMoinEmbedMessage(
    { protocol: MOIN_EMBED_PROTOCOL, type: 'completed', token: VALID_TOKEN, payload: { status: 'settled' } },
    VALID_TOKEN,
  )
  assert.equal(paidEvent?.type, 'paid')

  const cancelEvent = parseMoinEmbedMessage(
    { protocol: MOIN_EMBED_PROTOCOL, type: 'cancelled', token: VALID_TOKEN, payload: { reason: 'user_cancelled' } },
    VALID_TOKEN,
  )
  assert.equal(cancelEvent?.type, 'cancel')

  const unavailableEvent = parseMoinEmbedMessage(
    { protocol: MOIN_EMBED_PROTOCOL, type: 'unavailable', token: VALID_TOKEN, payload: { reason: 'expired' } },
    VALID_TOKEN,
  )
  assert.equal(unavailableEvent?.type, 'unavailable')

  const errorEvent = parseMoinEmbedMessage(
    { protocol: MOIN_EMBED_PROTOCOL, type: 'error', token: VALID_TOKEN, payload: { code: 'NETWORK', message: 'boom' } },
    VALID_TOKEN,
  )
  assert.equal(errorEvent?.type, 'error')

  const dismissEvent = parseMoinEmbedMessage(
    { protocol: MOIN_EMBED_PROTOCOL, type: 'dismiss_requested', token: VALID_TOKEN, payload: { source: 'escape' } },
    VALID_TOKEN,
  )
  assert.equal(dismissEvent?.type, 'dismiss_requested')

  assert.deepEqual(buildMoinHostCommand('set_locale', { locale: 'zh-CN' }), {
    protocol: MOIN_EMBED_PROTOCOL,
    type: 'set_locale',
    payload: { locale: 'zh-CN' },
  })
})

test('iframe sandbox attribute grants required checkout permissions without unsafe wildcards', () => {
  for (const token of [
    'allow-scripts',
    'allow-same-origin',
    'allow-forms',
    'allow-popups',
    'allow-popups-to-escape-sandbox',
    'allow-top-navigation-by-user-activation',
  ]) {
    assert.equal(MOIN_EMBED_IFRAME_SANDBOX.includes(token), true, `missing sandbox token: ${token}`)
  }
})

test('resolveEmbeddedCheckoutAmounts prioritizes settlement payable_amount/currency and exposes origin order amount on FX conversion', () => {
  const formatPrice = (amount: string, currency?: string) => (currency ? `${amount} ${currency}` : amount)

  // 1. CNY 订单 33.28 换汇为 USD 4.66：弹窗标题与收银台严格展示 4.66 USD，并柔和保留原金额 33.28 CNY
  const fx = resolveEmbeddedCheckoutAmounts(
    {
      payable_amount: '4.66',
      currency: 'USD',
      online_pay_amount: '33.28',
      fee_amount: '0.00',
      fee_policy: 'none',
      order: { total_amount: '33.28', currency: 'CNY' },
    },
    'CNY',
    formatPrice,
  )
  assert.equal(fx.isCrossCurrency, true)
  assert.equal(fx.settlementAmountRaw, '4.66')
  assert.equal(fx.settlementCurrency, 'USD')
  assert.equal(fx.amountDisplay, '4.66 USD')
  assert.equal(fx.orderAmountDisplay, '33.28 CNY')

  // 2. 余额部分抵扣 + 换汇：原金额展示本次在线折算部分 online_pay_amount
  const partialWalletFx = resolveEmbeddedCheckoutAmounts(
    {
      payable_amount: '3.26',
      currency: 'USD',
      online_pay_amount: '23.28',
      order: { total_amount: '33.28', currency: 'CNY' },
    },
    'CNY',
    formatPrice,
  )
  assert.equal(partialWalletFx.isCrossCurrency, true)
  assert.equal(partialWalletFx.amountDisplay, '3.26 USD')
  assert.equal(partialWalletFx.orderAmountDisplay, '23.28 CNY')

  // 3. 同币种含客户承担手续费：主展示 payable_amount（含手续费），不重复展示原金额
  const sameCurrencyFee = resolveEmbeddedCheckoutAmounts(
    {
      payable_amount: '10.30',
      currency: 'USD',
      fee_amount: '0.30',
      fee_policy: 'customer_surcharge',
      online_pay_amount: '10.00',
      order: { total_amount: '10.00', currency: 'USD' },
    },
    'USD',
    formatPrice,
  )
  assert.equal(sameCurrencyFee.isCrossCurrency, false)
  assert.equal(sameCurrencyFee.amountDisplay, '10.30 USD')
  assert.equal(sameCurrencyFee.orderAmountDisplay, '')

  // 4. 向后兼容旧接口（缺少 payable_amount 与 currency）
  const legacy = resolveEmbeddedCheckoutAmounts(
    {
      online_pay_amount: '19.99',
      order: { total_amount: '19.99', currency: 'USD' },
    },
    'CNY',
    formatPrice,
  )
  assert.equal(legacy.isCrossCurrency, false)
  assert.equal(legacy.amountDisplay, '19.99 USD')
  assert.equal(legacy.orderAmountDisplay, '')
})

test('OfferCheckoutPane, Payment.vue and MoinCashEmbed wire embedded checkout, guest banner and i18n cleanly', () => {
  const embedVue = fs.readFileSync(
    path.join(USER_ROOT, 'src/templates/needtoken/components/MoinCashEmbed.vue'),
    'utf8',
  )
  const offerPane = fs.readFileSync(
    path.join(USER_ROOT, 'src/templates/needtoken/components/OfferCheckoutPane.vue'),
    'utf8',
  )
  const paymentView = fs.readFileSync(
    path.join(USER_ROOT, 'src/views/Payment.vue'),
    'utf8',
  )
  const usePaymentSrc = fs.readFileSync(
    path.join(USER_ROOT, 'src/composables/usePayment.ts'),
    'utf8',
  )

  // Native <dialog> without redundant role/aria-modal, strict origin check, timeout fallback
  assert.equal(embedVue.includes('<dialog'), true)
  assert.equal(embedVue.includes('closedby="any"'), true)
  assert.equal(embedVue.includes('role="dialog"'), false)
  assert.equal(embedVue.includes('aria-modal'), false)
  assert.equal(embedVue.includes('overscroll-behavior: contain'), true)
  assert.equal(embedVue.includes('isTrustedMoinOrigin'), true)
  assert.equal(embedVue.includes('EMBED_LOAD_TIMEOUT'), true)

  // Offer page keeps GuestAutoPasswordBanner visible, aligns FX payable_amount/currency and verifies via server capture/detail
  assert.equal(offerPane.includes('MoinCashEmbed'), true)
  assert.equal(offerPane.includes('GuestAutoPasswordBanner'), true)
  assert.equal(offerPane.includes('isEmbeddedMoinCashPayment'), true)
  assert.equal(offerPane.includes('resolveEmbeddedCheckoutAmounts'), true)
  assert.equal(offerPane.includes(':order-amount-display="embeddedSession.orderAmountDisplay"'), true)
  assert.equal(offerPane.includes('capturePayment'), true)
  assert.equal(embedVue.includes('data-moin-embed-amount'), true)
  assert.equal(embedVue.includes('data-moin-embed-origin-amount'), true)

  // /pay mounts inline MoinCashEmbed and triggers server capture on paid
  assert.equal(paymentView.includes('<MoinCashEmbed'), true)
  assert.equal(paymentView.includes('mode="inline"'), true)
  assert.equal(usePaymentSrc.includes('handleMoinCashEmbeddedPaid'), true)
  assert.equal(usePaymentSrc.includes('showMoinCashEmbed'), true)

  // MoinCash channel metadata on offer page
  const moinMeta = resolveOfferPaymentMethodMeta({
    id: 9,
    name: 'Moin.Cash',
    provider_type: 'moincash',
    channel_type: 'moincash',
  })
  assert.equal(moinMeta.descriptionKey, 'needtoken.offerPage.paymentDesc.moincash')

  // All 3 locale files include complete payment.moincashEmbed and paymentDesc.moincash keys
  const expectedEmbedKeys = [
    'modalTitle',
    'closeModal',
    'iframeTitle',
    'pageTitle',
    'pageTip',
    'loading',
    'poweredByHint',
    'slowFallbackLink',
    'inlineFallbackHint',
    'goHostedCta',
    'retryEmbed',
    'changeMethodCta',
    'reopenCheckout',
    'offerSessionTitle',
    'offerSessionDesc',
    'orderAmountLabel',
    'verifyingTitle',
    'verifyingDesc',
    'statusPending',
    'statusSeen',
    'statusConfirmingProgress',
    'statusVerifying',
    'statusExpired',
    'statusCancelled',
    'fallbackTimeoutTitle',
    'fallbackTimeoutDesc',
    'fallbackCancelledTitle',
    'fallbackCancelledDesc',
    'fallbackUnavailableTitle',
    'fallbackUnavailableDesc',
    'fallbackErrorTitle',
    'fallbackErrorDesc',
  ]
  for (const localeFile of ['zh-CN.json', 'zh-TW.json', 'en-US.json']) {
    const json = JSON.parse(
      fs.readFileSync(path.join(USER_ROOT, 'src/i18n/locales', localeFile), 'utf8'),
    )
    const embedDict = json?.payment?.moincashEmbed
    assert.ok(embedDict, `${localeFile} missing payment.moincashEmbed`)
    for (const key of expectedEmbedKeys) {
      assert.equal(
        typeof embedDict[key] === 'string' && embedDict[key].trim().length > 0,
        true,
        `${localeFile} missing payment.moincashEmbed.${key}`,
      )
    }
    const desc = json?.needtoken?.offerPage?.paymentDesc?.moincash
    assert.equal(
      typeof desc === 'string' && desc.trim().length > 0,
      true,
      `${localeFile} missing needtoken.offerPage.paymentDesc.moincash`,
    )
  }
})
