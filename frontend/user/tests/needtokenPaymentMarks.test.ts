import test from 'node:test'
import assert from 'node:assert/strict'
import { displayPaymentChannels, paymentDisplayState, publicPaymentMethods, paymentMarks, paymentNetworks } from '../src/templates/needtoken/lib/paymentMarks.ts'

test('payment logos require recognized public channel metadata, not display-name guesses', () => {
  for (const rows of [null, undefined, {}, [], [{ name: 'Alipay UnionPay crypto credit card' }]]) assert.deepEqual(paymentMarks(rows), [])
  assert.deepEqual(paymentMarks([{ channel_type: 'unknown' }, { channel_type: 'balance' }, null]), [])
})

test('aliases are deduplicated and disabled channels are not advertised', () => {
  assert.deepEqual(paymentMarks([
    { channel_type: 'wxpay' }, { channel_type: 'WECHAT' },
    { channel_type: 'stripe' }, { channel_type: 'alipay', is_active: false },
  ]), ['wechat', 'card'])
})

test('configured UnionPay, crypto, and cards stay distinct', () => {
  assert.deepEqual(paymentMarks([
    { channel_type: 'unionpay' }, { channel_type: 'usdt-trc20' },
    { channel_type: 'usdc-trc20' }, { channel_type: 'stripe' }, { channel_type: 'alipay' },
  ]), ['alipay', 'unionpay', 'usdt', 'crypto', 'card'])
})

test('crypto gateway names do not imply USDT or a supported network', () => {
  const channels = [{ channel_type: 'bepusdt', name: 'USDT BEP20 · TRC20' }, { channel_type: 'epusdt' }]
  assert.deepEqual(paymentMarks(channels), ['crypto'])
  assert.deepEqual(paymentNetworks(channels), [])
  assert.deepEqual(paymentNetworks([{ name: 'USDT TRC20' }, { channel_type: 'usdt' }]), [])
})

test('network labels require explicit public channel types and exclude disabled channels', () => {
  assert.deepEqual(paymentNetworks([
    { channel_type: 'usdt-trc20' }, { channel_type: 'USDC-TRC20' },
    { channel_type: 'usdt-bep20', is_active: false },
  ]), ['trc20'])
  assert.deepEqual(paymentNetworks([{ channel_type: 'usdt-bep20' }, { channel_type: 'usdt-trc20' }]), ['bep20', 'trc20'])
})

test('actual public config DTO and DujiaoPay token IDs render without an is_active field', () => {
  const channels = [
    { id: 1, name: 'AliPay', provider_type: 'official', channel_type: 'alipay', interaction_mode: 'qr', min_amount: '0', max_amount: '0', hide_amount_out_range: false },
    { id: 2, name: 'Tether on Tron', provider_type: 'dujiaopay', channel_type: 'tron-usdt', interaction_mode: 'redirect', min_amount: '0', max_amount: '0', hide_amount_out_range: false },
    { id: 3, name: 'Tether on BSC', provider_type: 'dujiaopay', channel_type: 'bsc-usdt', interaction_mode: 'redirect', min_amount: '0', max_amount: '0', hide_amount_out_range: false },
  ]
  assert.deepEqual(paymentMarks(channels), ['alipay', 'usdt'])
  assert.deepEqual(paymentNetworks(channels), ['bep20', 'trc20'])
  assert.equal(paymentDisplayState({ payment_channels: channels }), 'ready')
  assert.deepEqual(paymentMarks([{ channel_type: 'base-usdc' }]), ['crypto'])
  assert.deepEqual(paymentNetworks([{ channel_type: 'base-usdc' }]), [])
})

test('an unfamiliar real channel keeps its name without inventing a payment brand', () => {
  const channels = [
    { id: 9, name: 'Custom gateway', channel_type: 'future-token' },
    { id: 10, name: 'Custom gateway', channel_type: 'future-token' },
    { name: 'Alipay USDT', channel_type: 'unknown' },
    { id: 11, name: 'Disabled channel', channel_type: 'unknown', is_active: false },
    { id: 12, name: 'Wallet', channel_type: 'balance' },
  ]
  assert.deepEqual(publicPaymentMethods(channels), [{ key: 'channel-9', mark: null, label: 'Custom gateway' }])
  assert.deepEqual(paymentMarks(channels), [])
  assert.deepEqual(paymentNetworks(channels), [])
  assert.equal(paymentDisplayState({ payment_channels: channels }), 'ready')
})

test('missing, empty, loading and wallet-only public configuration remain distinguishable', () => {
  for (const config of [null, undefined, {}, { payment_channels: null }, { payment_channels: {} }]) assert.equal(paymentDisplayState(config), 'unavailable')
  assert.equal(paymentDisplayState(null, true), 'loading')
  assert.equal(paymentDisplayState({ payment_channels: [] }), 'empty')
  assert.equal(paymentDisplayState({ wallet_only_payment: true, payment_channels: [{ channel_type: 'alipay' }] }), 'wallet')
  assert.equal(paymentDisplayState({ payment_channels: [{ id: 1, name: 'Future method', channel_type: 'future' }] }), 'ready')
  assert.equal(paymentDisplayState({ payment_channels: [{ channel_type: 'alipay' }] }, true), 'loading')
})

test('configured display brands remain visible independently of guest checkout eligibility', () => {
  const channels = [
    { id: 1, name: 'Alipay', channel_type: 'alipay' },
    { id: 2, name: 'WeChat', channel_type: 'wechat' },
    { id: 3, name: 'Crypto', channel_type: 'tron-usdt' },
  ]
  const config = { display_payment_channels: channels, payment_channels: [] }
  assert.equal(paymentDisplayState(config), 'ready')
  assert.deepEqual(paymentMarks(displayPaymentChannels(config)), ['alipay', 'wechat', 'usdt'])
  assert.deepEqual(config.payment_channels, [], 'display brands must not enable an order channel')
  assert.equal(paymentDisplayState({ ...config, wallet_only_payment: true }), 'wallet')
  assert.deepEqual(displayPaymentChannels({ ...config, wallet_only_payment: true }), [])
})

test('display metadata is authoritative while older servers retain channel compatibility', () => {
  const legacy = { payment_channels: [{ channel_type: 'alipay' }] }
  assert.deepEqual(displayPaymentChannels(legacy), legacy.payment_channels)
  assert.equal(paymentDisplayState(legacy), 'ready')
  assert.equal(paymentDisplayState({ ...legacy, display_payment_channels: [] }), 'empty')
  for (const channels of [null, {}, undefined]) {
    assert.equal(paymentDisplayState({ ...legacy, display_payment_channels: channels }), 'unavailable')
  }
  assert.equal(displayPaymentChannels(null), undefined)
})

test('moincash channels map cleanly to crypto marks without guessing from display names', () => {
  assert.deepEqual(paymentMarks([
    { id: 1, name: 'MoinCash Checkout', provider_type: 'moincash', channel_type: 'moincash' },
  ]), ['crypto'])
  assert.deepEqual(paymentMarks([
    { id: 2, name: 'MoinCash USDC', provider_type: 'moincash', channel_type: 'usdc' },
  ]), ['crypto'])
  assert.deepEqual(paymentMarks([
    { id: 3, name: 'MoinCash Unified', provider_type: 'moincash', channel_type: 'unified' },
  ]), ['crypto'])
  assert.deepEqual(paymentMarks([
    { id: 4, name: 'MoinCash USDT TRC20', provider_type: 'moincash', channel_type: 'usdt-trc20' },
  ]), ['usdt'])
  assert.deepEqual(paymentMarks([
    { id: 5, name: 'MoinCash USDT ERC20', provider_type: 'moincash', channel_type: 'usdt-erc20' },
    { id: 6, name: 'MoinCash USDC ERC20', provider_type: 'moincash', channel_type: 'usdc-erc20' },
    { id: 7, name: 'MoinCash USDC BEP20', provider_type: 'moincash', channel_type: 'usdc-bep20' },
    { id: 8, name: 'MoinCash Card', provider_type: 'moincash', channel_type: 'card' },
  ]), ['usdt', 'crypto', 'card'])
  assert.deepEqual(paymentNetworks([
    { id: 7, name: 'MoinCash USDC BEP20', provider_type: 'moincash', channel_type: 'usdc-bep20' },
  ]), ['bep20'])
})
