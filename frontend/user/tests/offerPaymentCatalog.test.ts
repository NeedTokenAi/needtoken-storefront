import test from 'node:test'
import assert from 'node:assert/strict'
import {
  buildCheckoutPaymentGroups,
  formatPaymentMethodDisplayName,
  pickDefaultOptionInGroup,
  readPreferredPaymentNetwork,
  rememberPreferredPaymentNetwork,
  resolvePaymentCatalogSelection,
} from '../src/templates/needtoken/lib/offerPaymentCatalog.ts'

function createMemoryStorage() {
  const store = new Map<string, string>()
  return {
    getItem(key: string) {
      return store.has(key) ? store.get(key)! : null
    },
    setItem(key: string, value: string) {
      store.set(key, String(value))
    },
  }
}

test('buildCheckoutPaymentGroups expands MoinCash supported_methods into standard groups and sorts crypto networks', () => {
  const groups = buildCheckoutPaymentGroups([
    {
      id: 12,
      name: 'MoinCash 沙盒 (sandbox)',
      provider_type: 'moincash',
      channel_type: 'usdt',
      payment_environment: 'sandbox',
      ui_mode: 'embedded',
      supported_methods: [
        { method: 'usdt-erc20', category: 'crypto', symbol: 'USDT', network: 'ethereum' },
        { method: 'usdt-trc20', category: 'crypto', symbol: 'USDT', network: 'tron' },
        { method: 'usdt-polygon', category: 'crypto', symbol: 'USDT', network: 'polygon' },
        { method: 'usdt-bep20', category: 'crypto', symbol: 'USDT', network: 'bsc' },
        { method: 'usdt-arbitrum', category: 'crypto', symbol: 'USDT', network: 'arbitrum' },
        { method: 'usdt-sol', category: 'crypto', symbol: 'USDT', network: 'solana' },
        { method: 'usdc-base', category: 'crypto', symbol: 'USDC', network: 'base' },
        { method: 'wechat_pay', category: 'fiat' },
        { method: 'alipay', category: 'fiat' },
        { method: 'card', category: 'fiat' },
        { method: 'balance', category: 'balance' },
      ],
    },
  ])

  assert.deepEqual(
    groups.map(g => g.key),
    ['alipay', 'usdt', 'wechat', 'card', 'usdc', 'balance'],
  )

  // Standard i18n label keys never leak ops internal channel names like "MoinCash 沙盒 (sandbox)"
  for (const group of groups) {
    assert.ok(group.labelKey.startsWith('needtoken.offerPage.paymentGroups.'))
    assert.equal(group.labelKey.includes('沙盒'), false)
  }

  const usdt = groups.find(g => g.key === 'usdt')!
  assert.equal(usdt.showNetworkRow, true)
  assert.deepEqual(
    usdt.options.map(o => o.networkLabel),
    ['BEP20', 'Polygon', 'TRC20', 'Arbitrum', 'Solana', 'ERC20'],
  )
  assert.deepEqual(
    usdt.options.map(o => o.networkIconSrc),
    [
      '/payment/bnb.svg',
      '/payment/polygon.svg',
      '/payment/tron.svg',
      '/payment/arbitrum.svg',
      '/payment/solana.svg',
      '/payment/eth.svg',
    ],
  )
  assert.equal(usdt.options[0]?.isSandbox, true)
  assert.equal(usdt.options[0]?.paymentMethod, 'usdt-bep20')

  const usdc = groups.find(g => g.key === 'usdc')!
  assert.equal(usdc.showNetworkRow, true)
  assert.equal(usdc.iconSrc, '/payment/usdc.svg')
  assert.deepEqual(usdc.options.map(o => o.networkLabel), ['Base'])

  const card = groups.find(g => g.key === 'card')!
  assert.equal(card.showNetworkRow, false)
  assert.equal(card.options[0]?.paymentMethod, 'card')
  assert.equal(card.options[0]?.isSandbox, true)

  const alipay = groups.find(g => g.key === 'alipay')!
  assert.equal(alipay.showNetworkRow, false)
  assert.equal(alipay.iconSrc, '/payment/alipay.svg')

  const wechat = groups.find(g => g.key === 'wechat')!
  assert.equal(wechat.showNetworkRow, false)
  assert.equal(wechat.iconSrc, '/payment/wechat.svg')
})

test('direct channels take precedence over MoinCash for identical group and network slots without duplicating tabs', () => {
  const groups = buildCheckoutPaymentGroups([
    {
      id: 20,
      name: 'MoinCash Live',
      provider_type: 'moincash',
      channel_type: 'unified',
      payment_environment: 'live',
      ui_mode: 'embedded',
      supported_methods: [
        { method: 'alipay', category: 'fiat' },
        { method: 'usdt-trc20', category: 'crypto', symbol: 'USDT', network: 'tron' },
        { method: 'usdt-bep20', category: 'crypto', symbol: 'USDT', network: 'bsc' },
        { method: 'card', category: 'fiat' },
      ],
    },
    {
      id: 3,
      name: '官方支付宝',
      provider_type: 'official',
      channel_type: 'alipay',
    },
    {
      id: 5,
      name: 'DujiaoPay TRC20',
      provider_type: 'dujiaopay',
      channel_type: 'tron-usdt',
    },
  ])

  const alipayGroups = groups.filter(g => g.key === 'alipay')
  assert.equal(alipayGroups.length, 1)
  assert.equal(alipayGroups[0]!.options.length, 1)
  assert.equal(alipayGroups[0]!.options[0]!.channelId, 3)
  assert.equal(alipayGroups[0]!.options[0]!.isDirectChannel, true)
  assert.equal(alipayGroups[0]!.options[0]!.paymentMethod, '')

  const usdt = groups.find(g => g.key === 'usdt')!
  assert.deepEqual(usdt.options.map(o => o.networkLabel), ['BEP20', 'TRC20'])
  const bep20 = usdt.options.find(o => o.networkKey === 'bep20')!
  const trc20 = usdt.options.find(o => o.networkKey === 'trc20')!
  assert.equal(bep20.channelId, 20)
  assert.equal(bep20.paymentMethod, 'usdt-bep20')
  assert.equal(trc20.channelId, 5)
  assert.equal(trc20.isDirectChannel, true)
  assert.equal(trc20.paymentMethod, '')
})

test('MoinCash with empty supported_methods degrades smoothly to neutral Online Checkout without USDT mismatch', () => {
  const groups = buildCheckoutPaymentGroups([
    {
      id: 42,
      name: 'MoinCash 沙盒 (sandbox)',
      provider_type: 'moincash',
      channel_type: 'usdt',
      payment_environment: 'sandbox',
      ui_mode: 'embedded',
      supported_methods: [],
    },
  ])

  assert.equal(groups.length, 1)
  const fallback = groups[0]!
  assert.equal(fallback.key, 'online_checkout')
  assert.equal(fallback.labelKey, 'needtoken.offerPage.paymentGroups.onlineCheckout')
  assert.equal(fallback.iconSrc, '')
  assert.equal(fallback.fallbackIconKind, 'checkout')
  assert.equal(fallback.showNetworkRow, false)
  assert.equal(fallback.options[0]?.paymentMethod, '')
  assert.equal(fallback.options[0]?.descriptionKey, 'needtoken.offerPage.paymentDesc.moincash')
  assert.equal(fallback.options[0]?.isSandbox, true)
})

test('network memory and amount limit gating preserve valid selections and disable out-of-range methods', () => {
  const storage = createMemoryStorage()
  rememberPreferredPaymentNetwork('usdt', 'trc20', storage)
  assert.equal(readPreferredPaymentNetwork('usdt', storage), 'trc20')

  const groups = buildCheckoutPaymentGroups(
    [
      {
        id: 12,
        name: 'MoinCash',
        provider_type: 'moincash',
        channel_type: 'unified',
        payment_environment: 'live',
        ui_mode: 'embedded',
        supported_methods: [
          { method: 'usdt-bep20', category: 'crypto', symbol: 'USDT', network: 'bsc', min_amount: '1', max_amount: '500', currencies: ['USD'] },
          { method: 'usdt-trc20', category: 'crypto', symbol: 'USDT', network: 'tron', min_amount: '20', max_amount: '500', currencies: ['USD'] },
          { method: 'usdt-polygon', category: 'crypto', symbol: 'USDT', network: 'polygon', min_amount: '1', max_amount: '500', currencies: ['USD'] },
        ],
      },
    ],
    {
      targetAmountCents: 1000, // 10.00 USD -> below TRC20 min_amount 20 USD
      targetCurrency: 'USD',
    },
  )

  const usdt = groups[0]!
  const trc20 = usdt.options.find(o => o.networkKey === 'trc20')!
  const bep20 = usdt.options.find(o => o.networkKey === 'bep20')!
  assert.equal(trc20.disabled, true)
  assert.equal(bep20.disabled, false)

  // Remembered TRC20 is disabled for 10 USD, so default picker gracefully selects BEP20
  const picked = pickDefaultOptionInGroup(usdt, readPreferredPaymentNetwork('usdt', storage))
  assert.equal(picked?.networkKey, 'bep20')

  // For 50 USD, remembered TRC20 is enabled and selected automatically
  const higherGroups = buildCheckoutPaymentGroups(
    [
      {
        id: 12,
        name: 'MoinCash',
        provider_type: 'moincash',
        channel_type: 'unified',
        payment_environment: 'live',
        ui_mode: 'embedded',
        supported_methods: [
          { method: 'usdt-bep20', category: 'crypto', symbol: 'USDT', network: 'bsc', min_amount: '1', max_amount: '500', currencies: ['USD'] },
          { method: 'usdt-trc20', category: 'crypto', symbol: 'USDT', network: 'tron', min_amount: '20', max_amount: '500', currencies: ['USD'] },
        ],
      },
    ],
    {
      targetAmountCents: 5000,
      targetCurrency: 'USD',
    },
  )
  const selection = resolvePaymentCatalogSelection(higherGroups, {
    autoSelectFirst: true,
    readNetwork: key => readPreferredPaymentNetwork(key, storage),
  })
  assert.equal(selection.channelId, 12)
  assert.equal(selection.paymentMethod, 'usdt-trc20')
  assert.equal(
    formatPaymentMethodDisplayName(selection.option, selection.group, key => (key.endsWith('.usdt') ? 'USDT' : key)),
    'USDT (TRC20)',
  )
})
