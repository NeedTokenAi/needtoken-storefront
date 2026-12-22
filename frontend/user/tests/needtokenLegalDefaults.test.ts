import { test } from 'node:test'
import assert from 'node:assert/strict'
import {
  buildDefaultLegalHtml,
  normalizeLegalLocale,
  resolveLegalRuntimeContext,
  type LegalLocale,
  type LegalType,
} from '../src/templates/needtoken/lib/legalDefaults.ts'

const ALL_TYPES: LegalType[] = ['terms', 'privacy', 'user_agreement', 'refund']
const ALL_LOCALES: LegalLocale[] = ['zh-CN', 'zh-TW', 'en-US']

const mainSiteConfig = {
  brand: {
    site_name: 'NeedToken.AI',
    site_url: 'https://needtoken.ai',
  },
  needtoken_support: {
    enabled: true,
    business_email: 'support@example-main.test',
    service_hours: '每天 9:00–24:00（Asia/Shanghai）',
    contact_url: 'https://needtoken.ai/faq',
    telegram_url: 'https://t.me/ExampleMainSupport',
  },
}

test('generates non-empty compliance copy for all 4 legal types across all 3 locales', () => {
  const ctx = resolveLegalRuntimeContext(mainSiteConfig, {
    isReseller: false,
    consoleUrl: 'https://api.needtoken.ai',
  })

  for (const type of ALL_TYPES) {
    for (const locale of ALL_LOCALES) {
      const html = buildDefaultLegalHtml(type, locale, ctx)
      assert.ok(html.length > 500, `${type} (${locale}) should contain substantive policy copy`)
      assert.ok(html.includes('NeedToken.AI'), `${type} (${locale}) should inject dynamic brand name`)
      assert.ok(html.includes('support@example-main.test'), `${type} (${locale}) should inject dynamic support email`)
      assert.ok(html.includes('/me/orders'), `${type} (${locale}) should reference member order portal`)
      assert.ok(html.includes('/guest/orders'), `${type} (${locale}) should reference guest order portal`)
      assert.ok(!html.includes('暂无内容') && !html.includes('No content'), `${type} (${locale}) must not show empty placeholder`)
    }
  }
})

test('payment card acquiring compliance clauses are present across all 3 locales', () => {
  const ctx = resolveLegalRuntimeContext(mainSiteConfig, {
    isReseller: false,
    consoleUrl: 'https://api.needtoken.ai',
  })

  for (const locale of ALL_LOCALES) {
    const terms = buildDefaultLegalHtml('terms', locale, ctx)
    assert.ok(terms.includes('/refund-policy'), `terms (${locale}) must link to /refund-policy`)
    assert.ok(terms.includes('https://api.needtoken.ai'), `terms (${locale}) should include main-site console URL`)

    const privacy = buildDefaultLegalHtml('privacy', locale, ctx)
    assert.match(privacy, /CVV\/CVC/i, `privacy (${locale}) must explicitly state non-storage of CVV/CVC`)
    assert.ok(privacy.includes('nt_trusted_device'), `privacy (${locale}) must document nt_trusted_device cookie`)
    assert.match(privacy, /绝不出售|絕不出售|NEVER sell/i, `privacy (${locale}) must include no-sale data commitment`)

    const userAgreement = buildDefaultLegalHtml('user_agreement', locale, ctx)
    assert.match(userAgreement, /Google/i, `user_agreement (${locale}) must cover Google quick sign-in`)
    assert.match(userAgreement, /Telegram/i, `user_agreement (${locale}) must cover Telegram quick sign-in`)
    assert.match(userAgreement, /2FA/i, `user_agreement (${locale}) must cover 2FA security recommendation`)
    assert.match(userAgreement, /Friendly Fraud|friendly fraud/i, `user_agreement (${locale}) must address friendly fraud`)

    const refund = buildDefaultLegalHtml('refund', locale, ctx)
    assert.match(refund, /100%/, `refund (${locale}) must state 100% refund for undelivered/duplicate charges`)
    assert.match(refund, /原路退回|original payment method/i, `refund (${locale}) must specify original-method refunds`)
    assert.match(refund, /5–15/, `refund (${locale}) must state 5–15 business days card settlement window`)
    assert.match(refund, /1–3/, `refund (${locale}) must state 1–3 business days review timeframe`)
    assert.match(refund, /24/, `refund (${locale}) must state 24-hour response SLA`)
    assert.match(refund, /Chargeback|chargeback/i, `refund (${locale}) must encourage contacting support before chargeback`)
    assert.ok(!refund.includes('概不退款') && !/all sales are final/i.test(refund), `refund (${locale}) must never use blanket no-refund wording`)
  }
})

test('reseller storefronts are strictly isolated from main-site contact details and brand', () => {
  const resellerConfig = {
    tenant: { mode: 'reseller' },
    brand: {
      site_name: 'Partner Cloud Shop',
      site_url: 'https://partner.example.org',
    },
    contact: {
      email: 'help@partner.example.org',
      support_url: 'https://partner.example.org/support',
      telegram: 'https://t.me/PartnerSupport',
    },
    // Even if main-site fields are accidentally present in raw config, reseller mode must ignore them.
    needtoken_support: {
      enabled: true,
      business_email: 'business@needtoken.ai',
      service_hours: '9:00-24:00',
      contact_url: 'https://needtoken.ai/faq',
      telegram_url: 'https://t.me/NeedTokenAI',
    },
  }

  const ctx = resolveLegalRuntimeContext(resellerConfig, {
    fallbackOrigin: 'https://partner.example.org',
    consoleUrl: 'https://api.needtoken.ai',
  })

  assert.equal(ctx.isReseller, true)
  assert.equal(ctx.brandName, 'Partner Cloud Shop')
  assert.equal(ctx.supportEmail, 'help@partner.example.org')
  assert.equal(ctx.serviceHours, '')
  assert.equal(ctx.contactUrl, 'https://partner.example.org/support')
  assert.equal(ctx.telegramUrl, 'https://t.me/PartnerSupport')
  assert.equal(ctx.consoleUrl, '')

  for (const type of ALL_TYPES) {
    for (const locale of ALL_LOCALES) {
      const html = buildDefaultLegalHtml(type, locale, ctx)
      assert.ok(html.includes('Partner Cloud Shop'))
      assert.ok(html.includes('help@partner.example.org'))
      assert.ok(!html.includes('business@needtoken.ai'), `reseller ${type} (${locale}) must never leak main-site email`)
      assert.ok(!html.includes('NeedToken'), `reseller ${type} (${locale}) must never leak main-site brand`)
      assert.ok(!html.includes('api.needtoken.ai'), `reseller ${type} (${locale}) must never leak main-site console`)
      assert.ok(!html.includes('t.me/NeedTokenAI'), `reseller ${type} (${locale}) must never leak main-site Telegram`)
    }
  }
})

test('reseller without configured email stays clean and escapes untrusted brand/url values', () => {
  const ctx = resolveLegalRuntimeContext(
    {
      tenant: { mode: 'reseller' },
      brand: {
        site_name: '<script>alert(1)</script>SafeShop',
        site_url: 'javascript:alert(1)',
      },
      contact: {
        email: 'invalid-email',
        support_url: 'javascript:void(0)',
      },
    },
    { fallbackOrigin: 'https://shop.example.net' },
  )

  assert.equal(ctx.supportEmail, '')
  assert.equal(ctx.contactUrl, '')
  assert.equal(ctx.siteUrl, 'https://shop.example.net')

  const html = buildDefaultLegalHtml('refund', 'zh-CN', ctx)
  assert.ok(!html.includes('<script>'), 'brand name must be HTML-escaped')
  assert.ok(html.includes('&lt;script&gt;alert(1)&lt;/script&gt;SafeShop'))
  assert.ok(!html.includes('business@needtoken.ai'))
  assert.ok(!html.includes('javascript:'))
})

test('normalizeLegalLocale maps supported locales and defaults safely', () => {
  assert.equal(normalizeLegalLocale('zh-CN'), 'zh-CN')
  assert.equal(normalizeLegalLocale('zh-TW'), 'zh-TW')
  assert.equal(normalizeLegalLocale('en-US'), 'en-US')
  assert.equal(normalizeLegalLocale('fr-FR'), 'zh-CN')
  assert.equal(normalizeLegalLocale(undefined), 'zh-CN')
})
