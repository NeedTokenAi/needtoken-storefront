import test from 'node:test'
import assert from 'node:assert/strict'
import fs from 'node:fs'
import path from 'node:path'
import { fileURLToPath } from 'node:url'
import {
  buildPostPayManualFormPayload,
  extractPendingPostPayItems,
  getManualFormCollectTiming,
  hasSubmittedManualFormMarker,
  isAfterPaymentManualFormSchema,
  itemNeedsPostPayManualForm,
  normalizeManualFormFields,
  resolveOrderContactEmail,
  shouldShowPostPayManualFormPanel,
  shouldSuggestOrderEmail,
  validatePostPayFormValues,
} from '../src/utils/postPayManualForm.ts'

const __dirname = path.dirname(fileURLToPath(import.meta.url))
const USER_ROOT = path.resolve(__dirname, '..')

const postPaySchema = {
  collect_timing: 'after_payment',
  fields: [
    {
      key: 'target_account_email',
      type: 'email',
      required: true,
      suggest_order_email: true,
      label: { 'zh-CN': 'Google / Gemini 目标账号邮箱', 'en-US': 'Target email' },
    },
    {
      key: 'fulfillment_note',
      type: 'textarea',
      required: false,
      max_len: 300,
      label: { 'zh-CN': '代充备注', 'en-US': 'Notes' },
    },
  ],
}

test('collect_timing defaults to before_payment and identifies after_payment', () => {
  assert.equal(getManualFormCollectTiming(undefined), 'before_payment')
  assert.equal(getManualFormCollectTiming({}), 'before_payment')
  assert.equal(getManualFormCollectTiming({ collect_timing: 'before_payment' }), 'before_payment')
  assert.equal(isAfterPaymentManualFormSchema({ fields: [] }), false)

  assert.equal(getManualFormCollectTiming({ collect_timing: 'after_payment' }), 'after_payment')
  assert.equal(isAfterPaymentManualFormSchema(postPaySchema), true)
})

test('shouldSuggestOrderEmail defaults true for email fields unless explicitly false', () => {
  const fields = normalizeManualFormFields({
    collect_timing: 'after_payment',
    fields: [
      { key: 'email_default', type: 'email', required: true },
      { key: 'email_off', type: 'email', required: true, suggest_order_email: false },
      { key: 'note', type: 'textarea', required: false },
    ],
  })
  assert.equal(shouldSuggestOrderEmail(fields[0]), true)
  assert.equal(shouldSuggestOrderEmail(fields[1]), false)
  assert.equal(shouldSuggestOrderEmail(fields[2]), false)
})

test('shouldShowPostPayManualFormPanel handles single order, split children, submitted marker and terminal status', () => {
  const unpaidOrder = {
    order_no: 'DJ-UNPAID',
    status: 'pending_payment',
    paid_at: null,
    items: [{ manual_form_key: '101', title: { 'zh-CN': 'Gemini' }, manual_form_schema_snapshot: postPaySchema, manual_form_submission: {}, sku_snapshot: {} }],
  }
  assert.equal(shouldShowPostPayManualFormPanel(unpaidOrder), false)

  const paidOrder = {
    order_no: 'DJ-PAID',
    status: 'paid',
    paid_at: '2026-12-21T08:00:00Z',
    guest_email: 'buyer@example.com',
    children: [
      {
        order_no: 'DJ-PAID-01',
        status: 'paid',
        items: [
          {
            manual_form_key: '101',
            title: { 'zh-CN': 'Gemini Pro 代充' },
            manual_form_schema_snapshot: postPaySchema,
            manual_form_submission: {},
            sku_snapshot: {},
          },
        ],
      },
    ],
  }
  assert.equal(shouldShowPostPayManualFormPanel(paidOrder), true)
  const pending = extractPendingPostPayItems(paidOrder)
  assert.equal(pending.length, 1)
  assert.equal(pending[0].formKey, '101')
  assert.equal(pending[0].childOrderNo, 'DJ-PAID-01')

  // 提交时间戳落库后隐藏
  const submittedItem = {
    ...paidOrder.children[0].items[0],
    sku_snapshot: { manual_form_submitted_at: '2026-12-21T08:01:00Z' },
  }
  assert.equal(hasSubmittedManualFormMarker(submittedItem), true)
  assert.equal(itemNeedsPostPayManualForm(submittedItem), false)
  assert.equal(
    shouldShowPostPayManualFormPanel({
      ...paidOrder,
      children: [{ ...paidOrder.children[0], items: [submittedItem] }],
    }),
    false,
  )

  // 已取消或已退款订单不展示
  assert.equal(shouldShowPostPayManualFormPanel({ ...paidOrder, status: 'canceled' }), false)
  assert.equal(shouldShowPostPayManualFormPanel({ ...paidOrder, status: 'refunded' }), false)
  assert.equal(shouldShowPostPayManualFormPanel({ ...paidOrder, status: 'completed' }), false)
})

test('resolveOrderContactEmail prioritizes guest_email, guestAuth.email, buyer_email, then userEmail', () => {
  assert.equal(
    resolveOrderContactEmail(
      { guest_email: 'guest@example.com', buyer_email: 'buyer@example.com' },
      { email: 'auth@example.com' },
      'store@example.com',
    ),
    'guest@example.com',
  )
  assert.equal(
    resolveOrderContactEmail(
      { buyer_email: 'buyer@example.com' },
      { email: 'auth@example.com' },
      'store@example.com',
    ),
    'auth@example.com',
  )
  assert.equal(
    resolveOrderContactEmail({ buyer_email: 'buyer@example.com' }, undefined, 'store@example.com'),
    'buyer@example.com',
  )
  assert.equal(resolveOrderContactEmail({}, undefined, 'store@example.com'), 'store@example.com')
  assert.equal(resolveOrderContactEmail({}, undefined, 'invalid-email'), '')
})

test('validatePostPayFormValues and buildPostPayManualFormPayload validate and trim values', () => {
  const items = extractPendingPostPayItems({
    order_no: 'DJ-VAL',
    status: 'paid',
    paid_at: '2026-12-21T08:00:00Z',
    items: [
      {
        manual_form_key: '202',
        title: { 'zh-CN': 'Gemini Pro' },
        manual_form_schema_snapshot: postPaySchema,
        manual_form_submission: {},
        sku_snapshot: {},
      },
    ],
  })
  const t = (key: string, params?: Record<string, any>) => `${key}:${JSON.stringify(params || {})}`
  const label = (f: { key: string }) => f.key

  const emptyCheck = validatePostPayFormValues(items, { '202': { target_account_email: '' } }, label, t)
  assert.equal(emptyCheck.valid, false)
  assert.ok(emptyCheck.errors['202:target_account_email']?.includes('manualFormFieldRequired'))

  const badEmail = validatePostPayFormValues(items, { '202': { target_account_email: 'not-an-email' } }, label, t)
  assert.equal(badEmail.valid, false)
  assert.ok(badEmail.errors['202:target_account_email']?.includes('manualFormFieldInvalid'))

  const goodCheck = validatePostPayFormValues(
    items,
    { '202': { target_account_email: '  buyer@example.com ', fulfillment_note: '  智利区账号  ' } },
    label,
    t,
  )
  assert.equal(goodCheck.valid, true)
  const payload = buildPostPayManualFormPayload(items, {
    '202': { target_account_email: '  buyer@example.com ', fulfillment_note: '  智利区账号  ' },
  })
  assert.deepEqual(payload, {
    '202': {
      target_account_email: 'buyer@example.com',
      fulfillment_note: '智利区账号',
    },
  })
})

test('PostPayManualFormPanel is mounted on all order detail views and tri-locale i18n keys exist', () => {
  const mountedFiles = [
    'src/views/OrderDetail.vue',
    'src/views/GuestOrderDetail.vue',
    'src/templates/vault/OrderDetail.vue',
    'src/templates/vault/GuestOrderDetail.vue',
    'src/templates/atelier/OrderDetail.vue',
    'src/templates/atelier/GuestOrderDetail.vue',
  ]
  for (const rel of mountedFiles) {
    const src = fs.readFileSync(path.join(USER_ROOT, rel), 'utf8')
    assert.ok(src.includes('PostPayManualFormPanel'), `${rel} must mount PostPayManualFormPanel`)
    const postPayIdx = src.indexOf('<PostPayManualFormPanel')
    const authIdx = src.indexOf('<SubscriptionAuthorizationPanel')
    assert.ok(postPayIdx !== -1 && authIdx !== -1 && postPayIdx < authIdx, `${rel} must mount PostPayManualFormPanel above SubscriptionAuthorizationPanel`)
  }

  const offerSrc = fs.readFileSync(path.join(USER_ROOT, 'src/templates/needtoken/components/OfferCheckoutPane.vue'), 'utf8')
  const checkoutPanelSrc = fs.readFileSync(path.join(USER_ROOT, 'src/templates/needtoken/components/CheckoutPanel.vue'), 'utf8')
  const classicCheckoutSrc = fs.readFileSync(path.join(USER_ROOT, 'src/views/Checkout.vue'), 'utf8')
  assert.equal(offerSrc.includes('data-postpay-manual-form-hint'), false, 'OfferCheckoutPane must not render redundant pre-payment post-pay hint banner')
  assert.equal(checkoutPanelSrc.includes('data-postpay-manual-form-hint'), false, 'CheckoutPanel must not render redundant pre-payment post-pay hint banner')
  assert.equal(classicCheckoutSrc.includes('data-postpay-manual-form-hint'), false, 'classic Checkout must not render redundant pre-payment post-pay hint banner')

  for (const locale of ['zh-CN', 'zh-TW', 'en-US']) {
    const json = JSON.parse(fs.readFileSync(path.join(USER_ROOT, `src/i18n/locales/${locale}.json`), 'utf8'))
    assert.ok(json.postPayManualForm?.title, `${locale} missing postPayManualForm.title`)
    assert.ok(json.postPayManualForm?.useOrderEmailOption, `${locale} missing postPayManualForm.useOrderEmailOption`)
    assert.ok(json.postPayManualForm?.useOtherEmailOption, `${locale} missing postPayManualForm.useOtherEmailOption`)
    assert.ok(json.needtoken?.offerPage?.postPayManualFormHint, `${locale} missing needtoken.offerPage.postPayManualFormHint`)
    assert.ok(json.checkout?.postPayManualFormHint, `${locale} missing checkout.postPayManualFormHint`)
  }
})
