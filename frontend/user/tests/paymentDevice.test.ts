import test from 'node:test'
import assert from 'node:assert/strict'
import {
  detectPaymentClientDevice,
  isSafePaymentRedirectUrl,
  resolveExternalRedirectStrategy,
} from '../src/utils/paymentDevice.ts'

test('detectPaymentClientDevice prioritizes built-in containers before responsive mobile detection', () => {
  assert.equal(
    detectPaymentClientDevice({
      isTelegramMiniApp: true,
      userAgent: 'Mozilla/5.0 (iPhone; CPU iPhone OS 18_0 like Mac OS X) MicroMessenger/8.0',
    }),
    'telegram_miniapp',
  )

  assert.equal(
    detectPaymentClientDevice({
      isTelegramMiniApp: false,
      userAgent: 'Mozilla/5.0 (iPhone; CPU iPhone OS 18_0 like Mac OS X) MicroMessenger/8.0.50',
      matchesCoarseMobile: true,
    }),
    'wechat_inapp',
  )

  assert.equal(
    detectPaymentClientDevice({
      isTelegramMiniApp: false,
      userAgent: 'Mozilla/5.0 (Linux; Android 14) AlipayClient/10.5.0',
      matchesCoarseMobile: true,
    }),
    'alipay_inapp',
  )

  assert.equal(
    detectPaymentClientDevice({
      isTelegramMiniApp: false,
      userAgent: 'Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7)',
      matchesCoarseMobile: true,
    }),
    'mobile_browser',
  )

  assert.equal(
    detectPaymentClientDevice({
      isTelegramMiniApp: false,
      userAgent: 'Mozilla/5.0 (iPhone; CPU iPhone OS 18_0 like Mac OS X) Safari/604.1',
      matchesCoarseMobile: false,
    }),
    'mobile_browser',
  )

  assert.equal(
    detectPaymentClientDevice({
      isTelegramMiniApp: false,
      userAgent: 'Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 Chrome/135.0.0.0 Safari/537.36',
      matchesCoarseMobile: false,
      viewportWidth: 1440,
    }),
    'desktop',
  )
})

test('isSafePaymentRedirectUrl and resolveExternalRedirectStrategy enforce protocol safety and device routing', () => {
  assert.equal(isSafePaymentRedirectUrl('https://checkout.stripe.com/c/pay/cs_test_123'), true)
  assert.equal(isSafePaymentRedirectUrl('http://127.0.0.1:4123/pay'), true)
  assert.equal(isSafePaymentRedirectUrl('javascript:alert(1)'), false)
  assert.equal(isSafePaymentRedirectUrl('http://evil.example.com/pay'), false)
  assert.equal(isSafePaymentRedirectUrl('https://user:pass@checkout.stripe.com/pay'), false)

  assert.deepEqual(
    resolveExternalRedirectStrategy({
      device: 'desktop',
      method: 'card',
      redirectUrl: 'https://checkout.stripe.com/c/pay/cs_123',
    }),
    {
      action: 'current_tab_assign',
      url: 'https://checkout.stripe.com/c/pay/cs_123',
    },
  )

  assert.deepEqual(
    resolveExternalRedirectStrategy({
      device: 'telegram_miniapp',
      method: 'alipay',
      redirectUrl: 'https://checkout.stripe.com/c/pay/cs_123',
    }),
    {
      action: 'telegram_open_link',
      url: 'https://checkout.stripe.com/c/pay/cs_123',
    },
  )

  assert.deepEqual(
    resolveExternalRedirectStrategy({
      device: 'wechat_inapp',
      method: 'alipay',
      redirectUrl: 'https://checkout.stripe.com/c/pay/cs_123',
    }),
    {
      action: 'wechat_open_in_browser_guide',
      url: 'https://checkout.stripe.com/c/pay/cs_123',
    },
  )

  assert.deepEqual(
    resolveExternalRedirectStrategy({
      device: 'wechat_inapp',
      method: 'wechat_pay',
      redirectUrl: 'https://checkout.stripe.com/c/pay/cs_123',
    }),
    {
      action: 'current_tab_assign',
      url: 'https://checkout.stripe.com/c/pay/cs_123',
    },
  )

  assert.equal(
    resolveExternalRedirectStrategy({
      device: 'mobile_browser',
      method: 'card',
      redirectUrl: 'javascript:alert(1)',
    }),
    null,
  )
})
