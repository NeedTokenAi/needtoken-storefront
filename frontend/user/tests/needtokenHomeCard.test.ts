import test from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import {
  homeCardBrand, homeCardPlan, homeCardPriceSuffix, homeCardSku, homeCardTitle,
  resolveHomeCardCta, resolveHomeCardCtaKey, sortHomeProductsByPrice,
} from '../src/templates/needtoken/lib/homeCardPresentation.ts'
import type { ServiceProduct, ServiceSku } from '../src/templates/needtoken/lib/serviceCatalog.ts'
import { serviceAvailability, serviceCardKey, serviceCardProducts, serviceSkuPrice } from '../src/templates/needtoken/lib/serviceCatalog.ts'
import { serviceCardTitle } from '../src/templates/needtoken/lib/serviceVariants.ts'
import { productBrandMarks } from '../src/templates/needtoken/lib/productBrandMarks.ts'

const option = (id: number, price: unknown, extra: Partial<ServiceSku> = {}): ServiceSku => ({
  id, is_active: true, stock_status: 'in_stock', price_amount: price, ...extra,
})
const product = (id: number, skus: ServiceSku[], extra: Partial<ServiceProduct> = {}): ServiceProduct => ({
  id, slug: `product-${id}`, category_id: 2, skus, ...extra,
})

test('homepage order uses the exact displayed SKU final amount in cents, with stable ties and unknown last', () => {
  const rows = [
    product(1, [option(11, '200', { promotion_price_amount: '150', member_price_amount: '120' })]),
    product(2, [option(21, '100')]),
    product(3, [option(31, '100')], { is_sold_out: true }),
    product(4, [option(41, 'bad')]),
    product(5, []),
    product(6, [option(61, '0.00')]),
    product(7, [option(71, '100.01')]),
    product(8, [option(81, '90', { is_active: false }), option(82, '160')]),
  ]
  assert.deepEqual(sortHomeProductsByPrice(rows).map(row => row.id), [6, 2, 3, 7, 1, 8, 4, 5])
  assert.deepEqual(rows.map(row => row.id), [1, 2, 3, 4, 5, 6, 7, 8], 'does not reorder API data in place')
  assert.equal(homeCardSku(rows[7]!)?.id, 82)
})

test('sorting does not substitute a cheaper unavailable SKU for the linked purchase option', () => {
  const first = product(1, [option(10, '1', { stock_status: 'out_of_stock' }), option(11, '300'), option(12, '20')])
  const second = product(2, [option(20, '200')])
  assert.equal(homeCardSku(first)?.id, 11, 'preserves first available native SKU')
  assert.deepEqual(sortHomeProductsByPrice([first, second]).map(row => row.id), [2, 1])
  assert.equal(homeCardSku({ ...first, is_sold_out: true })?.id, 10, 'sold-out card still presents a real active SKU')
})

test('brand comes from explicit SKU copy, exact category slug or actual product title', () => {
  const base = product(1, [], { category: { id: 2, slug: 'chatgpt-recharge' }, title: { 'zh-CN': 'NeedToken Pro 5x' } })
  assert.equal(homeCardBrand(base, null, 'zh-CN'), 'gpt')
  assert.equal(homeCardBrand(base, option(1, '20', { display_meta: { title: { 'en-US': 'Claude Pro' } } }), 'en-US'), 'claude')
  assert.equal(homeCardBrand(base, option(1, '20', { display_meta: { label: { 'en-US': 'Claude monthly' } } }), 'en-US'), 'claude')
  assert.equal(homeCardBrand({ ...base, category: { id: 2, slug: 'claude-accounts' } }, null, 'zh-TW'), 'claude')
  assert.equal(homeCardBrand({ ...base, category: undefined, title: { 'en-US': 'OpenAI GPT-4 subscription' } }, null, 'en-US'), 'gpt')
  assert.equal(homeCardBrand({ ...base, category: undefined, title: { 'zh-CN': 'Claude 原号充值' } }, null, 'zh-CN'), 'claude')
})

test('unknown, ambiguous and substring lookalike brands stay neutral regardless of price or unsupported fields', () => {
  for (const title of ['NeedToken Pro 50x', 'MyChatGPTish', 'Claudeish', 'ChatGPT + Claude bundle', 'Pro 500']) {
    assert.equal(homeCardBrand(product(1, [], { title }), option(1, '500', { display_meta: { brand: 'gpt', provider: 'claude' } }), 'en-US'), 'unknown')
  }
  assert.equal(homeCardBrand(product(1, [], { category: { id: 2, slug: 'not-chatgpt-recharge' } }), null, 'en-US'), 'unknown')
  assert.equal(homeCardBrand(product(1, [], { category: { id: 2, slug: 'chatgpt-recharge' } }), option(1, '100', { display_meta: { title: 'ChatGPT Claude' } }), 'en-US'), 'unknown')
})

test('plan typography preserves all title text and recognizes explicit multipliers without price guesses', () => {
  for (const [title, tier, plan] of [
    ['ChatGPT Pro 5x', '5x', '5x'], ['ChatGPT Pro20x 月度', '20x', '20x'],
    ['Claude Pro 50× annual', '50×', '50x'], ['NeedToken Pro 5 X', '5 X', '5x'],
  ] as const) {
    const parts = homeCardTitle(title)
    assert.equal(parts.before + parts.tier + parts.after, title)
    assert.equal(parts.tier, tier)
    assert.equal(parts.plan, plan)
  }
  for (const title of ['Pro 500', 'Pro 50xlarge', 'Pro 205x', 'MyPlusish']) assert.equal(homeCardTitle(title).plan, 'neutral')
  assert.equal(homeCardTitle('ChatGPT Plus').plan, 'plus')
  assert.equal(homeCardPlan('ChatGPT Plus', option(1, '500', { display_meta: { label: { 'en-US': 'Pro 20x' } } }), 'en-US'), '20x')
  assert.equal(homeCardPlan('Product', option(1, '500', { display_meta: { tier: '50x', illustration: 'book' } }), 'en-US'), 'neutral')
})

test('price suffix accepts editor slash prefixes without duplicating the separator', () => {
  for (const [raw, clean] of [['/月', '月'], [' / / 月 ', '月'], ['／ 年', '年'], ['month', 'month'], [' / ', ''], ['', '']]) {
    assert.equal(homeCardPriceSuffix(raw!), clean)
  }
})

test('each published recharge option has its own stable purchase card without tier or period whitelists', () => {
  const legacy = product(1, [
    option(11, '100', { spec_values: { tier: 'Pro 100', period: 'Monthly' } }),
    option(12, '200', { display_meta: { title: 'ChatGPT Pro 200 annual' }, spec_values: { period: 'year' } }),
    option(13, '500', { is_active: false }),
    option(14, '300', { spec_values: { tier: 'Future Plan', period: '2 years' }, stock_status: 'out_of_stock' }),
  ], { title: { 'en-US': 'ChatGPT Pro' } })
  const independent = product(2, [option(21, '20')], { title: { 'en-US': 'Gemini monthly' } })
  const cards = serviceCardProducts([legacy, independent], 'recharge')
  assert.deepEqual(cards.map(serviceCardKey), ['1:11', '1:12', '1:14', '2:product'])
  assert.deepEqual(cards.map(card => homeCardSku(card)?.id), [11, 12, 14, 21])
  assert.deepEqual(cards.map(card => serviceSkuPrice(homeCardSku(card))?.amount), ['100.00', '200.00', '300.00', '20.00'])
  assert.equal(serviceCardTitle(cards[0]!, homeCardSku(cards[0]!), 'en-US'), 'ChatGPT Pro · Pro 100 · Monthly')
  assert.equal(serviceCardTitle(cards[1]!, homeCardSku(cards[1]!), 'en-US'), 'ChatGPT Pro 200 annual')
  assert.equal(serviceCardTitle(cards[2]!, homeCardSku(cards[2]!), 'en-US'), 'ChatGPT Pro · Future Plan · 2 years')
  assert.equal(serviceAvailability(cards[2]!, homeCardSku(cards[2]!)), 'sold_out')
  assert.equal(legacy.skus?.length, 4, 'projection never changes the native catalogue')
  assert.deepEqual(serviceCardProducts([legacy], 'rental'), [legacy], 'rental choices keep their native selector')
})

test('Meta, Gemini and Grok are explicit brands with local, immediately renderable vectors', () => {
  for (const [title, category, brand] of [
    ['Meta AI Pro', 'meta-recharge', 'meta'], ['Google Gemini', 'gemini-recharge', 'gemini'], ['SuperGrok', 'grok-recharge', 'grok'],
  ] as const) {
    assert.equal(homeCardBrand(product(1, [], { title, category: { id: 1, slug: category } }), null, 'en-US'), brand)
    assert.equal(productBrandMarks[brand].viewBox, '0 0 24 24')
    assert.ok(productBrandMarks[brand].paths.every(path => path.length > 100))
  }
  assert.equal(homeCardBrand(product(1, [], { title: 'Gemini Advanced' }), null, 'en-US'), 'gemini')
  assert.equal(homeCardBrand(product(1, [], { title: 'Grok subscription' }), null, 'en-US'), 'grok')
  assert.equal(homeCardBrand(product(1, [], { title: 'Meta + ChatGPT bundle' }), null, 'en-US'), 'unknown')
  assert.equal(homeCardBrand(product(1, [], { title: 'Metaverse Grokking Geminish' }), null, 'en-US'), 'unknown')
})

test('resolveHomeCardCtaKey classifies recharge, credits/quota, accounts, sold-out, pending and fallback deterministically', () => {
  // 1. Recharge & top-up products (ignoring fulfillment_type='auto')
  assert.equal(
    resolveHomeCardCtaKey(
      product(1, [], { slug: 'chatgpt-pro-200-recharge', fulfillment_type: 'auto', category: { id: 3, slug: 'chatgpt-recharge' }, tags: ['chatgpt', 'recharge'] }),
      'recharge',
      'available',
    ),
    'recharge',
  )
  // 2. Credit / quota / plans products even without explicit kind
  assert.equal(
    resolveHomeCardCtaKey(
      product(2, [], { slug: 'gpt-credits-pack', tags: ['gpt', 'credit'] }),
      undefined,
      'available',
    ),
    'recharge',
  )
  assert.equal(
    resolveHomeCardCtaKey(
      product(3, [], { slug: 'api-quota-pack', tags: ['quota'] }),
      undefined,
      'available',
    ),
    'recharge',
  )
  assert.equal(
    resolveHomeCardCtaKey(
      product(4, [], { slug: 'starter-tier', category: { id: 9, slug: 'plans' } }),
      undefined,
      'available',
    ),
    'recharge',
  )
  // 3. Ready account products (including null/empty tags like chatgpt-pro-500, and fulfillment_type='auto')
  assert.equal(
    resolveHomeCardCtaKey(
      product(5, [], { slug: 'chatgpt-pro-500', fulfillment_type: 'auto', category: { id: 6, slug: 'chatgpt-accounts' }, tags: undefined }),
      'rental',
      'available',
    ),
    'buy',
  )
  assert.equal(
    resolveHomeCardCtaKey(
      product(6, [], { slug: 'claude-ready-seat', tags: ['ready-account'] }),
      undefined,
      'available',
    ),
    'buy',
  )
  // 4. Sold out & pending always take precedence
  assert.equal(
    resolveHomeCardCtaKey(
      product(7, [], { slug: 'chatgpt-plus-recharge', category: { id: 3, slug: 'chatgpt-recharge' } }),
      'recharge',
      'sold_out',
    ),
    'sold_out',
  )
  assert.equal(
    resolveHomeCardCtaKey(
      product(8, [], { slug: 'chatgpt-plus-accounts', category: { id: 6, slug: 'chatgpt-accounts' } }),
      'rental',
      'unknown',
    ),
    'pending',
  )
  // 5. Fallback for uncategorized / generic items
  assert.equal(
    resolveHomeCardCtaKey(
      product(9, [], { slug: 'custom-consulting', tags: undefined }),
      undefined,
      'available',
    ),
    'default',
  )
})

test('resolveHomeCardCta honors explicit display_meta.cta_label only when available and locale files include all CTA keys', () => {
  const skuWithCustomCta = option(11, '133.40', {
    display_meta: {
      cta_label: { 'zh-CN': '极速代充', 'zh-TW': '極速代儲', 'en-US': 'Express top up' },
    },
  })
  const prod = product(1, [skuWithCustomCta], { slug: 'chatgpt-plus-recharge', category: { id: 3, slug: 'chatgpt-recharge' } })
  assert.deepEqual(resolveHomeCardCta(prod, skuWithCustomCta, 'recharge', 'available', 'zh-CN'), {
    key: 'recharge',
    customLabel: '极速代充',
  })
  assert.deepEqual(resolveHomeCardCta(prod, skuWithCustomCta, 'recharge', 'available', 'en-US'), {
    key: 'recharge',
    customLabel: 'Express top up',
  })
  assert.deepEqual(resolveHomeCardCta(prod, skuWithCustomCta, 'recharge', 'sold_out', 'zh-CN'), {
    key: 'sold_out',
    customLabel: '',
  })

  for (const locale of ['zh-CN', 'zh-TW', 'en-US']) {
    const raw = JSON.parse(readFileSync(new URL(`../src/i18n/locales/${locale}.json`, import.meta.url), 'utf8'))
    const cta = raw?.needtoken?.homeLibrary?.cta
    assert.ok(cta && typeof cta === 'object', `${locale} missing needtoken.homeLibrary.cta`)
    for (const key of ['recharge', 'buy', 'default', 'soldOut', 'pending']) {
      assert.equal(typeof cta[key], 'string', `${locale} missing cta.${key}`)
      assert.ok(cta[key].trim().length > 0, `${locale} empty cta.${key}`)
    }
  }
})
