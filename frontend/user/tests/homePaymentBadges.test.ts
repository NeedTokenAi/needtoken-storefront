import test from 'node:test'
import assert from 'node:assert/strict'
import fs from 'node:fs'
import path from 'node:path'
import { fileURLToPath } from 'node:url'
import * as Vue from 'vue'
import { createSSRApp, defineComponent } from 'vue'
import { compileTemplate, parse } from 'vue/compiler-sfc'
import { renderToString } from 'vue/server-renderer'
import {
  DEFAULT_HOME_PAYMENT_BADGES_MODE,
  resolveHomePaymentBadgesMode,
  resolveHomePaymentBadgesView,
} from '../src/templates/needtoken/lib/homePaymentBadges.ts'

const USER_ROOT = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '..')
const STRIP_PATH = path.join(USER_ROOT, 'src/templates/needtoken/components/PaymentMethodStrip.vue')
const stripSource = fs.readFileSync(STRIP_PATH, 'utf8')
const zhCN = JSON.parse(fs.readFileSync(path.join(USER_ROOT, 'src/i18n/locales/zh-CN.json'), 'utf8'))
const zhTW = JSON.parse(fs.readFileSync(path.join(USER_ROOT, 'src/i18n/locales/zh-TW.json'), 'utf8'))
const enUS = JSON.parse(fs.readFileSync(path.join(USER_ROOT, 'src/i18n/locales/en-US.json'), 'utf8'))

function lookupLocale(messages: Record<string, any>, key: string): string {
  return key.split('.').reduce<any>((acc, part) => (acc && typeof acc === 'object' ? acc[part] : undefined), messages) ?? key
}

const parsedSfc = parse(stripSource, { filename: STRIP_PATH })
assert.ok(parsedSfc.descriptor.template, 'PaymentMethodStrip.vue must have a <template>')
const compiled = compileTemplate({
  id: 'payment-method-strip-test',
  filename: STRIP_PATH,
  source: parsedSfc.descriptor.template.content,
  compilerOptions: { mode: 'function' },
})
assert.equal(compiled.errors.length, 0, `template compile errors: ${compiled.errors.join('; ')}`)

// Execute the real compiled Vue template render function in-memory.
const compiledRender = new Function('Vue', compiled.code)(Vue)

async function renderPaymentMethodStrip(config: unknown, localeMessages: Record<string, any> = zhCN, props = { compact: true, mobileInline: true }) {
  const Component = defineComponent({
    name: 'PaymentMethodStripHarness',
    props: {
      compact: Boolean,
      mobileInline: Boolean,
    },
    setup() {
      return {
        t: (key: string) => lookupLocale(localeMessages, key),
        view: resolveHomePaymentBadgesView(config),
      }
    },
    render: compiledRender,
  })
  const app = createSSRApp(Component, props)
  return renderToString(app)
}

test('defaults to fiat_cards_only on initial null config, legacy servers, and invalid inputs', () => {
  assert.equal(DEFAULT_HOME_PAYMENT_BADGES_MODE, 'fiat_cards_only')
  for (const config of [
    null,
    undefined,
    {},
    [],
    'all',
    { needtoken_display: null },
    { needtoken_display: {} },
    { needtoken_display: { home_payment_badges_mode: '' } },
    { needtoken_display: { home_payment_badges_mode: '   ' } },
    { needtoken_display: { home_payment_badges_mode: 'crypto_only' } },
    { needtoken_display: { home_payment_badges_mode: 123 } },
  ]) {
    assert.equal(resolveHomePaymentBadgesMode(config), 'fiat_cards_only')
  }

  assert.equal(resolveHomePaymentBadgesMode({ needtoken_display: { home_payment_badges_mode: 'fiat_cards_only' } }), 'fiat_cards_only')
  assert.equal(resolveHomePaymentBadgesMode({ needtoken_display: { home_payment_badges_mode: ' ALL ' } }), 'all')
  assert.equal(resolveHomePaymentBadgesMode({ needtoken_display: { home_payment_badges_mode: 'hidden' } }), 'hidden')
})

test('PaymentMethodStrip wires useAppStore().config through resolveHomePaymentBadgesView', () => {
  assert.equal(stripSource.includes("useAppStore"), true)
  assert.equal(stripSource.includes("resolveHomePaymentBadgesView(appStore.config)"), true)
})

test('initial null config and fiat_cards_only render Visa, Mastercard, Alipay, WeChat with zero crypto DOM nodes', async () => {
  for (const cfg of [null, {}, { needtoken_display: { home_payment_badges_mode: 'fiat_cards_only' } }]) {
    const html = await renderPaymentMethodStrip(cfg, zhCN)
    assert.equal(html.includes('data-payment-badges-mode="fiat_cards_only"'), true)
    for (const expected of [
      '/payment/visa.svg',
      '/payment/mastercard.svg',
      '/payment/alipay.svg',
      '/payment/wechat.svg',
      'Visa',
      'Mastercard',
      '支付宝',
      '微信支付',
    ]) {
      assert.equal(html.includes(expected), true, `expected ${expected} in fiat_cards_only DOM`)
    }
    const lower = html.toLowerCase()
    for (const forbidden of ['usdt', 'bnb', 'tron', 'bep20', 'trc20']) {
      assert.equal(lower.includes(forbidden), false, `fiat_cards_only DOM must not contain ${forbidden}: ${html}`)
    }
  }
})

test('hidden mode renders empty DOM with no payment-method-strip node', async () => {
  const html = await renderPaymentMethodStrip({
    needtoken_display: { home_payment_badges_mode: 'hidden' },
  })
  const stripped = html.replace(/<!--.*?-->/gs, '').trim()
  assert.equal(stripped, '', `hidden mode must render empty DOM, got: ${html}`)
})

test('all mode preserves legacy Alipay + USDT + BEP20 · TRC20 presentation', async () => {
  const html = await renderPaymentMethodStrip({
    needtoken_display: { home_payment_badges_mode: 'all' },
  })
  assert.equal(html.includes('data-payment-badges-mode="all"'), true)
  for (const expected of [
    '/payment/alipay.svg',
    '/payment/usdt.svg',
    '/payment/bnb.svg',
    '/payment/tron.svg',
    '支付宝',
    'USDT',
    'BEP20 · TRC20',
  ]) {
    assert.equal(html.includes(expected), true, `expected ${expected} in all DOM`)
  }
  assert.equal(html.includes('/payment/visa.svg'), false)
  assert.equal(html.includes('/payment/mastercard.svg'), false)
})

test('SVG assets and trilingual i18n labels for Visa, Mastercard, Alipay, WeChat exist', () => {
  for (const file of ['visa.svg', 'mastercard.svg', 'alipay.svg', 'wechat.svg', 'NOTICE.txt']) {
    const full = path.join(USER_ROOT, 'public/payment', file)
    assert.equal(fs.existsSync(full), true, `missing asset ${full}`)
  }
  const visaSvg = fs.readFileSync(path.join(USER_ROOT, 'public/payment/visa.svg'), 'utf8')
  const mastercardSvg = fs.readFileSync(path.join(USER_ROOT, 'public/payment/mastercard.svg'), 'utf8')
  assert.equal(visaSvg.includes('viewBox="0 0 32 20"'), true)
  assert.equal(visaSvg.includes('#1434CB'), true)
  assert.equal(mastercardSvg.includes('viewBox="0 0 30 20"'), true)
  assert.equal(mastercardSvg.includes('#EB001B'), true)
  assert.equal(mastercardSvg.includes('#F79E1B'), true)
  assert.equal(mastercardSvg.includes('#FF5F00'), true)

  for (const [name, locale] of [['zh-CN', zhCN], ['zh-TW', zhTW], ['en-US', enUS]] as const) {
    const marks = locale?.needtoken?.paymentMarks ?? {}
    for (const key of ['visa', 'mastercard', 'alipay', 'wechat', 'usdt']) {
      assert.equal(typeof marks[key] === 'string' && marks[key].trim().length > 0, true, `${name} missing needtoken.paymentMarks.${key}`)
    }
  }
})
