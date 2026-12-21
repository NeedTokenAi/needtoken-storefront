import test from 'node:test'
import assert from 'node:assert/strict'
import fs from 'node:fs'
import path from 'node:path'
import { fileURLToPath } from 'node:url'
import {
  buildMoinCashEmbedUrl,
  buildMoinCashThemePayload,
  buildMoinEmbedUrl,
  buildMoinHostCommand,
  buildMoinIntentIdempotencyKey,
  buildNeedtokenMoinTheme,
  clampMoinIframeHeight,
  DEFAULT_MOIN_EMBED_ORIGIN,
  isEmbeddedMoinCashPayment,
  isMoinCashSessionExpired,
  isTrustedMoinOrigin,
  isValidMoinClientSecret,
  MOIN_EMBED_IFRAME_SANDBOX,
  MOIN_EMBED_MAX_HEIGHT,
  MOIN_EMBED_MIN_HEIGHT,
  MOIN_EMBED_PROTOCOL,
  normalizeMoinLocale,
  normalizeMoinPaymentMethod,
  parseMoinEmbedMessage,
  pretriggerMoinCashIntent,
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
    frameless: '1',
    'hide-header': 'true',
  })
  assert.deepEqual(sanitized, {
    colorScheme: 'dark',
    themeColor: '#10b981',
    surfaceColor: '#101614',
    buttonRadius: 'rounded',
    density: 'compact',
    frameless: true,
    hideHeader: true,
  })

  // Own-property check blocks prototype-inherited theme overrides (cash-project v1.1.0 [P1-1])
  const protoCarrier = Object.create({
    colorScheme: 'dark',
    themeColor: '#ff0000',
    frameless: true,
    hideHeader: true,
  }) as Record<string, unknown>
  protoCarrier.density = 'compact'
  assert.deepEqual(sanitizeMoinVisualTheme(protoCarrier), { density: 'compact' })

  const lightTheme = buildMoinCashThemePayload('light', 'comfortable')
  const darkTheme = buildNeedtokenMoinTheme('dark', 'compact')
  const SIX_DIGIT_HEX_RE = /^#[0-9a-fA-F]{6}$/
  assert.equal(lightTheme.colorScheme, 'light')
  assert.equal(lightTheme.themeColor, '#059669')
  assert.equal(lightTheme.backgroundColor, '#ffffff')
  assert.equal(lightTheme.surfaceColor, '#ffffff')
  assert.equal(lightTheme.borderColor, '#e2e8f0')
  assert.equal(lightTheme.frameless, true)
  assert.equal(lightTheme.hideHeader, true)
  assert.equal(darkTheme.colorScheme, 'dark')
  assert.equal(darkTheme.themeColor, '#10b981')
  assert.equal(darkTheme.backgroundColor, '#0e1218')
  assert.equal(darkTheme.surfaceColor, '#0e1218')
  assert.equal(darkTheme.borderColor, '#243041')
  assert.equal(darkTheme.frameless, true)
  assert.equal(darkTheme.hideHeader, true)

  const setThemeCommand = buildMoinHostCommand('set_theme', darkTheme as Record<string, unknown>)
  assert.equal(setThemeCommand.protocol, MOIN_EMBED_PROTOCOL)
  assert.equal(setThemeCommand.type, 'set_theme')
  assert.equal(setThemeCommand.payload.frameless, true)
  assert.equal(setThemeCommand.payload.hideHeader, true)
  assert.equal(setThemeCommand.payload.surfaceColor, '#0e1218')

  for (const themeObj of [lightTheme, darkTheme]) {
    for (const colorKey of ['themeColor', 'backgroundColor', 'surfaceColor', 'textColor', 'mutedTextColor', 'borderColor'] as const) {
      assert.match(
        themeObj[colorKey] ?? '',
        SIX_DIGIT_HEX_RE,
        `${themeObj.colorScheme} ${colorKey} must be strict 6-digit #RRGGBB hex`,
      )
    }
  }

  const embedUrl = new URL(
    buildMoinCashEmbedUrl({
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
  assert.equal(embedUrl.searchParams.get('frameless'), '1')
  assert.equal(embedUrl.searchParams.get('hideHeader'), '1')

  // Even without an explicit theme object, buildMoinEmbedUrl defaults to v1.1.0 frameless=1&hideHeader=1
  const defaultEmbedUrl = new URL(
    buildMoinEmbedUrl({
      embedOrigin: 'https://moin.cash',
      locale: 'zh-CN',
      clientSecret: VALID_TOKEN,
    }),
  )
  assert.equal(defaultEmbedUrl.searchParams.get('frameless'), '1')
  assert.equal(defaultEmbedUrl.searchParams.get('hideHeader'), '1')

  // Explicit opt-out serializes 0
  const framedEmbedUrl = new URL(
    buildMoinCashEmbedUrl({
      embedOrigin: 'https://moin.cash',
      locale: 'zh-TW',
      clientSecret: VALID_TOKEN,
      frameless: false,
      hideHeader: false,
    }),
  )
  assert.equal(framedEmbedUrl.searchParams.get('frameless'), '0')
  assert.equal(framedEmbedUrl.searchParams.get('hideHeader'), '0')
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

  const methodSelectedEvent = parseMoinEmbedMessage(
    { protocol: MOIN_EMBED_PROTOCOL, type: 'method_selected', token: VALID_TOKEN, payload: { method: 'usdt-trc20', category: 'crypto' } },
    VALID_TOKEN,
  )
  assert.equal(methodSelectedEvent?.type, 'method_selected')

  const attemptCreatedEvent = parseMoinEmbedMessage(
    { protocol: MOIN_EMBED_PROTOCOL, type: 'attempt_created', token: VALID_TOKEN, payload: { attemptId: 'att_1', orderNo: 'DJ202612170001' } },
    VALID_TOKEN,
  )
  assert.equal(attemptCreatedEvent?.type, 'attempt_created')

  // Reject prototype-inherited protocol/type/token fields
  const spoofedProtoMsg = Object.create({
    protocol: MOIN_EMBED_PROTOCOL,
    type: 'completed',
    token: VALID_TOKEN,
    payload: { status: 'paid' },
  })
  assert.equal(parseMoinEmbedMessage(spoofedProtoMsg, VALID_TOKEN), null)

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

  // Offer page keeps GuestAutoPasswordBanner visible with explicit hasSidebarPanel prop (avoiding $slots.banner pitfall)
  assert.equal(offerPane.includes('MoinCashEmbed'), true)
  assert.equal(offerPane.includes('GuestAutoPasswordBanner'), true)
  assert.equal(offerPane.includes('isEmbeddedMoinCashPayment'), true)
  assert.equal(offerPane.includes('resolveEmbeddedCheckoutAmounts'), true)
  assert.equal(offerPane.includes(':has-sidebar-panel="hasVisibleGuestBanner"'), true)
  assert.equal(offerPane.includes(':selected-method="embeddedSession.paymentMethod"'), true)
  assert.equal(offerPane.includes('@session-invalidated="handleEmbeddedSessionInvalidated"'), true)
  assert.equal(offerPane.includes('visibilitychange'), true)
  assert.equal(offerPane.includes('pageshow'), true)
  assert.equal(offerPane.includes(':order-amount-display="embeddedSession.orderAmountDisplay"'), true)
  assert.equal(offerPane.includes('capturePayment'), true)
  assert.equal(embedVue.includes('data-moin-embed-origin-amount'), true)

  // Split 840px guest modal + 480px compact single modal + no autofocus green ring on close button + no redundant large amount header
  assert.equal(embedVue.includes('width: min(840px, calc(100vw - 32px))'), true)
  assert.equal(embedVue.includes('width: min(480px, calc(100vw - 32px))'), true)
  assert.equal(embedVue.includes('grid-template-columns: 300px minmax(0, 1fr)'), true)
  assert.equal(embedVue.includes('hasSidebarPanel'), true)
  assert.equal(embedVue.includes('Boolean($slots.banner)'), false)
  assert.equal(embedVue.includes('autofocus'), false, 'close button must not set autofocus to prevent clipped green focus outline')
  assert.equal(embedVue.includes('data-moin-embed-amount'), false, 'header must omit redundant large settlement amount (Figure 7)')
  assert.equal(embedVue.includes('sessionInvalidated'), true)
  assert.equal(embedVue.includes('pretriggerMoinCashIntent'), true)
  assert.equal(embedVue.includes('frameless: true'), true)
  assert.equal(embedVue.includes('hideHeader: true'), true)
  const stageBlockMatch = embedVue.match(/\.nt-moin-stage\s*\{[\s\S]*?\}/)
  assert.ok(stageBlockMatch, 'MoinCashEmbed .nt-moin-stage style block should exist')
  assert.equal(stageBlockMatch[0].includes('background: transparent;'), true)
  assert.equal(stageBlockMatch[0].includes('border-radius: 0;'), true)

  // /pay mounts inline MoinCashEmbed with selected method, session invalidation and visibility wakeup
  assert.equal(paymentView.includes('<MoinCashEmbed'), true)
  assert.equal(paymentView.includes('mode="inline"'), true)
  assert.equal(paymentView.includes(':selected-method="moinCashSelectedMethod"'), true)
  assert.equal(paymentView.includes('@session-invalidated="handleMoinCashSessionInvalidated"'), true)
  assert.equal(paymentView.includes(':order-amount-display="moinCashOrderAmountDisplay"'), true)
  assert.equal(usePaymentSrc.includes('moinCashOrderAmountDisplay'), true)
  assert.equal(usePaymentSrc.includes('handleMoinCashEmbeddedPaid'), true)
  assert.equal(usePaymentSrc.includes('handleMoinCashSessionInvalidated'), true)
  assert.equal(usePaymentSrc.includes('visibilitychange'), true)
  assert.equal(usePaymentSrc.includes('pageshow'), true)
  assert.equal(usePaymentSrc.includes('showMoinCashEmbed'), true)

  // MoinCash split channels resolve specific icons & descriptions; only unified/moincash/unknown fall back to paymentDesc.moincash
  const moinMeta = resolveOfferPaymentMethodMeta({
    id: 9,
    name: 'Moin.Cash',
    provider_type: 'moincash',
    channel_type: 'moincash',
  })
  assert.equal(moinMeta.descriptionKey, 'needtoken.offerPage.paymentDesc.moincash')

  const moinUnified = resolveOfferPaymentMethodMeta({
    id: 10,
    name: 'Moin.Cash 聚合',
    provider_type: 'moincash',
    channel_type: 'unified',
  })
  assert.equal(moinUnified.descriptionKey, 'needtoken.offerPage.paymentDesc.moincash')

  const moinUnknown = resolveOfferPaymentMethodMeta({
    id: 11,
    name: 'Moin.Cash Custom',
    provider_type: 'moincash',
    channel_type: 'future-rail',
  })
  assert.equal(moinUnknown.descriptionKey, 'needtoken.offerPage.paymentDesc.moincash')

  const moinUsdtTrc20 = resolveOfferPaymentMethodMeta({
    id: 12,
    name: 'USDT (TRC20)',
    provider_type: 'moincash',
    channel_type: 'usdt-trc20',
  })
  assert.equal(moinUsdtTrc20.mark, 'usdt')
  assert.equal(moinUsdtTrc20.fallbackIconSrc, '/payment/usdt.svg')
  assert.equal(moinUsdtTrc20.networkLabel, 'TRC20')
  assert.equal(moinUsdtTrc20.descriptionKey, 'needtoken.offerPage.paymentDesc.usdtNetwork')

  const moinUsdtErc20 = resolveOfferPaymentMethodMeta({
    id: 13,
    name: 'USDT (ERC20)',
    provider_type: 'moincash',
    channel_type: 'usdt-erc20',
  })
  assert.equal(moinUsdtErc20.mark, 'usdt')
  assert.equal(moinUsdtErc20.fallbackIconSrc, '/payment/usdt.svg')
  assert.equal(moinUsdtErc20.networkLabel, 'ERC20')
  assert.equal(moinUsdtErc20.descriptionKey, 'needtoken.offerPage.paymentDesc.usdtNetwork')

  const moinUsdcErc20 = resolveOfferPaymentMethodMeta({
    id: 14,
    name: 'USDC (ERC20)',
    provider_type: 'moincash',
    channel_type: 'usdc-erc20',
  })
  assert.equal(moinUsdcErc20.mark, 'crypto')
  assert.equal(moinUsdcErc20.networkLabel, 'ERC20')
  assert.equal(moinUsdcErc20.descriptionKey, 'needtoken.offerPage.paymentDesc.usdcNetwork')

  const moinCrypto = resolveOfferPaymentMethodMeta({
    id: 15,
    name: '加密货币',
    provider_type: 'moincash',
    channel_type: 'crypto',
  })
  assert.equal(moinCrypto.mark, 'crypto')
  assert.equal(moinCrypto.descriptionKey, 'needtoken.offerPage.paymentDesc.crypto')

  const moinCard = resolveOfferPaymentMethodMeta({
    id: 16,
    name: '银行卡',
    provider_type: 'moincash',
    channel_type: 'card',
  })
  assert.equal(moinCard.mark, 'card')
  assert.equal(moinCard.descriptionKey, 'needtoken.offerPage.paymentDesc.card')

  const moinAlipay = resolveOfferPaymentMethodMeta({
    id: 17,
    name: '支付宝',
    provider_type: 'moincash',
    channel_type: 'alipay',
  })
  assert.equal(moinAlipay.mark, 'alipay')
  assert.equal(moinAlipay.fallbackIconSrc, '/payment/alipay.svg')
  assert.equal(moinAlipay.descriptionKey, 'needtoken.offerPage.paymentDesc.alipay')

  const moinWechat = resolveOfferPaymentMethodMeta({
    id: 18,
    name: '微信支付',
    provider_type: 'moincash',
    channel_type: 'wechat',
  })
  assert.equal(moinWechat.mark, 'wechat')
  assert.equal(moinWechat.fallbackIconSrc, '/payment/wechat.svg')
  assert.equal(moinWechat.descriptionKey, 'needtoken.offerPage.paymentDesc.wechat')

  // All 3 locale files include complete payment.moincashEmbed, channelTypes and paymentDesc keys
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
    'recreateCheckout',
    'redirectingTitle',
    'redirectingDesc',
    'wechatAlipayGuideTitle',
    'wechatAlipayGuideDesc',
    'offerSessionTitle',
    'offerSessionDesc',
    'orderAmountLabel',
    'originOrderAmountHint',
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
    'fallbackExpiredDesc',
    'fallbackCancelledTitle',
    'fallbackCancelledDesc',
    'fallbackUnavailableTitle',
    'fallbackUnavailableDesc',
    'fallbackErrorTitle',
    'fallbackErrorDesc',
  ]
  const expectedChannelTypeKeys = [
    'card',
    'unified',
    'usdtErc20',
    'usdcErc20',
    'usdtBep20',
    'usdcBep20',
  ]
  const expectedDescKeys = ['moincash', 'usdt', 'usdtNetwork', 'usdc', 'usdcNetwork', 'crypto', 'cryptoNetwork', 'card']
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
    const channelTypesDict = json?.payment?.channelTypes
    for (const key of expectedChannelTypeKeys) {
      assert.equal(
        typeof channelTypesDict?.[key] === 'string' && channelTypesDict[key].trim().length > 0,
        true,
        `${localeFile} missing payment.channelTypes.${key}`,
      )
    }
    const descDict = json?.needtoken?.offerPage?.paymentDesc
    for (const key of expectedDescKeys) {
      assert.equal(
        typeof descDict?.[key] === 'string' && descDict[key].trim().length > 0,
        true,
        `${localeFile} missing needtoken.offerPage.paymentDesc.${key}`,
      )
    }
    const groupsDict = json?.needtoken?.offerPage?.paymentGroups
    for (const key of ['alipay', 'wechat', 'usdt', 'usdc', 'card', 'paypal', 'balance', 'onlineCheckout']) {
      assert.equal(
        typeof groupsDict?.[key] === 'string' && groupsDict[key].trim().length > 0,
        true,
        `${localeFile} missing needtoken.offerPage.paymentGroups.${key}`,
      )
    }
    for (const key of ['networkLabel', 'sandboxBadge']) {
      assert.equal(
        typeof json?.needtoken?.offerPage?.[key] === 'string' && json.needtoken.offerPage[key].trim().length > 0,
        true,
        `${localeFile} missing needtoken.offerPage.${key}`,
      )
    }
    for (const key of ['compactTitle', 'compactCopyAction', 'compactToggle']) {
      assert.equal(
        typeof json?.needtoken?.offerPage?.guestCredBanner?.[key] === 'string' && json.needtoken.offerPage.guestCredBanner[key].trim().length > 0,
        true,
        `${localeFile} missing needtoken.offerPage.guestCredBanner.${key}`,
      )
    }
  }
})

test('Path A+ pretriggerMoinCashIntent sends public CORS request without auth/cookies and routes outcomes accurately', async () => {
  assert.equal(normalizeMoinPaymentMethod(' USDT-TRC20 '), 'usdt-trc20')
  assert.equal(normalizeMoinPaymentMethod('../bad'), '')
  assert.equal(
    buildMoinIntentIdempotencyKey('DJ202612210001', 88, 'usdt-trc20'),
    'nt_intent_DJ202612210001_88_usdt-trc20',
  )
  assert.equal(isMoinCashSessionExpired('2020-01-01T00:00:00Z', Date.parse('2026-12-21T00:00:00Z')), true)
  assert.equal(isMoinCashSessionExpired('2099-01-01T00:00:00Z', Date.parse('2026-12-21T00:00:00Z')), false)

  // 1. crypto_transfer -> mount_embed (0-click to Figure 5 QR) with strict credentials:'omit' and no Authorization header
  let capturedUrl = ''
  let capturedInit: RequestInit | undefined
  const cryptoResult = await pretriggerMoinCashIntent({
    embedOrigin: 'https://moin.cash',
    clientSecret: VALID_TOKEN,
    method: 'usdt-bep20',
    orderNo: 'DJ202612210001',
    paymentId: 91,
    locale: 'zh-CN',
    fetchImpl: (async (url: string | URL | Request, init?: RequestInit) => {
      capturedUrl = String(url)
      capturedInit = init
      return new Response(
        JSON.stringify({
          attemptId: 'att_crypto_1',
          nextAction: { type: 'crypto_transfer', address: '0xabc' },
        }),
        { status: 200, headers: { 'Content-Type': 'application/json' } },
      )
    }) as typeof fetch,
  })
  assert.equal(capturedUrl, `https://moin.cash/cash/v1/checkout/headless/${VALID_TOKEN}/intents`)
  assert.equal(capturedInit?.method, 'POST')
  assert.equal(capturedInit?.credentials, 'omit')
  const headers = capturedInit?.headers as Record<string, string>
  assert.equal(headers['Content-Type'], 'application/json')
  assert.equal(headers['Idempotency-Key'], 'nt_intent_DJ202612210001_91_usdt-bep20')
  assert.equal(headers['X-Cash-Locale'], 'zh-CN')
  assert.equal('Authorization' in headers, false)
  assert.equal(capturedInit?.body, JSON.stringify({ method: 'usdt-bep20' }))
  assert.deepEqual(cryptoResult, {
    kind: 'mount_embed',
    nextActionType: 'crypto_transfer',
    attemptId: 'att_crypto_1',
  })

  // 2. redirect (non-sandbox Stripe) -> direct redirect outcome
  const redirectResult = await pretriggerMoinCashIntent({
    embedOrigin: 'https://moin.cash',
    clientSecret: VALID_TOKEN,
    method: 'card',
    orderNo: 'DJ202612210002',
    paymentId: 92,
    locale: 'en-US',
    fetchImpl: (async () =>
      new Response(
        JSON.stringify({
          attemptId: 'att_card_1',
          nextAction: { type: 'redirect', redirectUrl: 'https://checkout.stripe.com/c/pay/cs_live_1' },
        }),
        { status: 200, headers: { 'Content-Type': 'application/json' } },
      )) as typeof fetch,
  })
  assert.deepEqual(redirectResult, {
    kind: 'redirect',
    redirectUrl: 'https://checkout.stripe.com/c/pay/cs_live_1',
    method: 'card',
    attemptId: 'att_card_1',
  })

  // 3. sandbox stripe_copy stays embedded instead of external redirect
  const sandboxStripeResult = await pretriggerMoinCashIntent({
    embedOrigin: 'https://moin.cash',
    clientSecret: VALID_TOKEN,
    method: 'card',
    orderNo: 'DJ202612210003',
    paymentId: 93,
    fetchImpl: (async () =>
      new Response(
        JSON.stringify({
          attemptId: 'att_stripe_copy',
          kind: 'stripe_copy',
          nextAction: { type: 'redirect', provider: 'stripe_copy', redirectUrl: 'https://moin.cash/mock-stripe' },
        }),
        { status: 200, headers: { 'Content-Type': 'application/json' } },
      )) as typeof fetch,
  })
  assert.equal(sandboxStripeResult.kind, 'mount_embed')

  // 4. cash_popup stays embedded
  const cashPopupResult = await pretriggerMoinCashIntent({
    embedOrigin: 'https://moin.cash',
    clientSecret: VALID_TOKEN,
    method: 'balance',
    orderNo: 'DJ202612210004',
    paymentId: 94,
    fetchImpl: (async () =>
      new Response(
        JSON.stringify({ nextAction: { type: 'cash_popup', popupUrl: 'https://moin.cash/popup' } }),
        { status: 200, headers: { 'Content-Type': 'application/json' } },
      )) as typeof fetch,
  })
  assert.equal(cashPopupResult.kind, 'mount_embed')
  if (cashPopupResult.kind === 'mount_embed') {
    assert.equal(cashPopupResult.nextActionType, 'cash_popup')
  }

  // 5. Network failure / 5xx degrades seamlessly to mount_embed without blocking payment
  const degraded500 = await pretriggerMoinCashIntent({
    embedOrigin: 'https://moin.cash',
    clientSecret: VALID_TOKEN,
    method: 'usdt-trc20',
    fetchImpl: (async () => new Response('upstream error', { status: 502 })) as typeof fetch,
  })
  assert.equal(degraded500.kind, 'mount_embed')
  if (degraded500.kind === 'mount_embed') {
    assert.equal(degraded500.degraded, true)
  }

  const degradedNet = await pretriggerMoinCashIntent({
    embedOrigin: 'https://moin.cash',
    clientSecret: VALID_TOKEN,
    method: 'usdt-trc20',
    fetchImpl: (async () => {
      throw new TypeError('Failed to fetch')
    }) as typeof fetch,
  })
  assert.equal(degradedNet.kind, 'mount_embed')
  if (degradedNet.kind === 'mount_embed') {
    assert.equal(degradedNet.degraded, true)
    assert.equal(degradedNet.degradeReason, 'network_error')
  }

  // 6. Explicit terminal errors emit session_invalidated
  const expiredResult = await pretriggerMoinCashIntent({
    embedOrigin: 'https://moin.cash',
    clientSecret: VALID_TOKEN,
    method: 'usdt-trc20',
    fetchImpl: (async () =>
      new Response(
        JSON.stringify({ code: 'CASH_PAYMENT_REQUEST_EXPIRED', message: 'Session expired' }),
        { status: 410, headers: { 'Content-Type': 'application/json' } },
      )) as typeof fetch,
  })
  assert.deepEqual(expiredResult, {
    kind: 'session_invalidated',
    reason: 'expired',
    code: 'CASH_PAYMENT_REQUEST_EXPIRED',
    message: 'Session expired',
  })

  const alreadyPaidResult = await pretriggerMoinCashIntent({
    embedOrigin: 'https://moin.cash',
    clientSecret: VALID_TOKEN,
    method: 'usdt-trc20',
    fetchImpl: (async () =>
      new Response(
        JSON.stringify({ code: 'CASH_PAYMENT_REQUEST_ALREADY_PAID', message: 'Already paid' }),
        { status: 409, headers: { 'Content-Type': 'application/json' } },
      )) as typeof fetch,
  })
  assert.equal(alreadyPaidResult.kind, 'session_invalidated')
  if (alreadyPaidResult.kind === 'session_invalidated') {
    assert.equal(alreadyPaidResult.reason, 'already_paid')
  }
})
