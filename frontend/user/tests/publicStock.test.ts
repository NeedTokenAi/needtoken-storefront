import test from 'node:test'
import assert from 'node:assert/strict'
import {
  normalizeUnlimitedStockNumber,
  resolveCartItemAvailableStock,
  resolveSkuAvailableStock,
  resolveSkuStockDisplay,
} from '../src/utils/publicStock.ts'

test('hidden public stock does not expose exact sku purchase limit or count', () => {
  const product = { fulfillment_type: 'manual', stock_display_mode: 'status' }
  const sku = {
    manual_stock_total: 37,
    stock_status: 'in_stock',
    stock_display: 'in_stock',
    stock_quantity_hidden: true,
  }

  assert.equal(resolveSkuAvailableStock(product, sku), null)
  assert.deepEqual(resolveSkuStockDisplay(product, sku), { kind: 'in_stock' })
})

test('exact public stock keeps current sku quantity behavior', () => {
  const product = { fulfillment_type: 'manual', stock_display_mode: 'exact' }
  const sku = {
    manual_stock_total: 37,
    stock_status: 'in_stock',
    stock_display: 'exact',
    stock_quantity_hidden: false,
  }

  assert.equal(resolveSkuAvailableStock(product, sku), 37)
  assert.deepEqual(resolveSkuStockDisplay(product, sku), { kind: 'remaining', count: 37 })
})

test('range public stock returns bucket without exact count', () => {
  const product = { fulfillment_type: 'manual', stock_display_mode: 'range' }
  const sku = {
    manual_stock_total: 1,
    stock_status: 'in_stock',
    stock_display: 'range_21_50',
    stock_range_min: 21,
    stock_range_max: 50,
    stock_quantity_hidden: true,
  }

  assert.equal(resolveSkuAvailableStock(product, sku), null)
  assert.deepEqual(resolveSkuStockDisplay(product, sku), { kind: 'range', min: 21, max: 50 })
})

test('normalizeUnlimitedStockNumber preserves negative unlimited sentinel while flooring finite counts', () => {
  assert.equal(normalizeUnlimitedStockNumber(-1), -1)
  assert.equal(normalizeUnlimitedStockNumber(-99), -1)
  assert.equal(normalizeUnlimitedStockNumber('-1'), -1)
  assert.equal(normalizeUnlimitedStockNumber(0), 0)
  assert.equal(normalizeUnlimitedStockNumber(12.9), 12)
  assert.equal(normalizeUnlimitedStockNumber(undefined), 0)
  assert.equal(normalizeUnlimitedStockNumber(null), 0)
  assert.equal(normalizeUnlimitedStockNumber('invalid'), 0)
})

test('upstream-mapped auto sku with negative auto_stock_available is unlimited on both detail and checkout', () => {
  const product = { fulfillment_type: 'auto', stock_display_mode: 'exact', stock_quantity_hidden: false }
  const sku = {
    auto_stock_available: -1,
    upstream_stock: -1,
    stock_status: 'unlimited',
    stock_display: 'exact',
    stock_quantity_hidden: false,
  }

  assert.equal(resolveSkuAvailableStock(product, sku), null)
  assert.deepEqual(resolveSkuStockDisplay(product, sku), { kind: 'unlimited' })

  const checkoutItem = {
    fulfillmentType: 'auto',
    skuAutoStockAvailable: normalizeUnlimitedStockNumber(sku.auto_stock_available),
    skuUpstreamStock: normalizeUnlimitedStockNumber(sku.upstream_stock),
    skuStockStatus: sku.stock_status,
    skuStockQuantityHidden: false,
  }
  assert.equal(checkoutItem.skuAutoStockAvailable, -1)
  assert.equal(resolveCartItemAvailableStock(checkoutItem), null)
})

test('legacy persisted cart item with clamped auto stock 0 heals when stock status is unlimited', () => {
  assert.equal(
    resolveCartItemAvailableStock({
      fulfillmentType: 'auto',
      skuAutoStockAvailable: 0,
      skuStockStatus: 'unlimited',
      skuStockQuantityHidden: false,
    }),
    null,
  )
})

test('finite auto and upstream stock 0 still reports sold out in checkout', () => {
  assert.equal(
    resolveCartItemAvailableStock({
      fulfillmentType: 'auto',
      skuAutoStockAvailable: 0,
      skuStockStatus: 'out_of_stock',
      skuStockQuantityHidden: false,
    }),
    0,
  )
  assert.equal(
    resolveCartItemAvailableStock({
      fulfillmentType: 'auto',
      skuAutoStockAvailable: 0,
      skuStockStatus: '',
      skuStockQuantityHidden: false,
    }),
    0,
  )
  assert.equal(
    resolveCartItemAvailableStock({
      fulfillmentType: 'auto',
      skuAutoStockAvailable: 5,
      skuStockStatus: 'in_stock',
      skuStockQuantityHidden: false,
    }),
    5,
  )
  assert.equal(
    resolveCartItemAvailableStock({
      fulfillmentType: 'upstream',
      skuUpstreamStock: -1,
      skuStockStatus: 'unlimited',
      skuStockQuantityHidden: false,
    }),
    null,
  )
  assert.equal(
    resolveCartItemAvailableStock({
      fulfillmentType: 'upstream',
      skuUpstreamStock: 0,
      skuStockStatus: 'out_of_stock',
      skuStockQuantityHidden: false,
    }),
    0,
  )
})
