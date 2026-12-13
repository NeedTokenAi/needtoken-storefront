import test from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import {
  MAX_CREDENTIAL_BYTES,
  deriveSubscriptionProgressSteps,
  extractPlatformCredential,
  isGrokAuthorizationPlatform,
  requiresOnlinePayment,
  resolveFulfillmentStageNotice,
  shouldPollFulfillmentOrder,
  supportsSubscriptionAuthorization,
  validatePlatformCredential,
  validateSubscriptionSession,
} from '../src/utils/subscriptionAuthorization.ts'

test('subscription session rejects expired, redirected or malformed credential endpoints', () => {
  const now = Date.parse('2026-11-15T08:00:00Z')
  const session = { authorization_id: 'auth_order_1', consent_ref: 'auth_order_1', session_token: 'a'.repeat(43), credential_url: 'https://integration.example.test/api/authorization/v1/credential', expires_at: '2026-11-15T08:20:00Z', execution_scope: 'inspection_only' }
  assert.ok(validateSubscriptionSession(session, now))
  for (const credential_url of ['http://integration.example.test/api/authorization/v1/credential', 'https://user:secret@integration.example.test/api/authorization/v1/credential', 'https://integration.example.test/api/authorization/v1/credential?token=secret', 'https://integration.example.test/other']) {
    assert.equal(validateSubscriptionSession({ ...session, credential_url }, now), null)
  }
  assert.equal(validateSubscriptionSession({ ...session, execution_scope: 'subscription_checkout' }, now), null)
  assert.equal(validateSubscriptionSession({ ...session, expires_at: '2026-11-15T09:00:00Z' }, now), null)
  assert.equal(validateSubscriptionSession(session, Date.parse('2026-11-15T08:21:00Z')), null)
})

test('OpenAI credential validation preserves full session JSON, supports raw accessToken, and enforces 64 KiB limit', () => {
  const fullSession = '{"user":{"id":"usr_1","email":"buyer@example.test"},"account":{"id":"acc_1"},"accessToken":"short-lived-token","sessionToken":"sess-token-1234","expires":"2026-12-31T00:00:00Z"}'
  assert.equal(extractPlatformCredential(`  ${fullSession}  `, 'openai'), fullSession)
  assert.equal(extractPlatformCredential('short-lived-token', 'openai'), 'short-lived-token')
  assert.equal(extractPlatformCredential('{"user":{"email":"private@example.test"}}', 'openai'), null)
  assert.equal(extractPlatformCredential('{"accessToken":"bad token"}', 'openai'), null)
  assert.equal(extractPlatformCredential('abc', 'openai'), null)
  assert.equal(extractPlatformCredential('token\nwith-newline', 'openai'), null)
  assert.equal(extractPlatformCredential('["short-lived-token"]', 'openai'), null)

  const exactLimitToken = 'a'.repeat(MAX_CREDENTIAL_BYTES)
  assert.equal(extractPlatformCredential(exactLimitToken, 'openai'), exactLimitToken)
  const overLimitRes = validatePlatformCredential('a'.repeat(MAX_CREDENTIAL_BYTES + 1), 'openai')
  assert.deepEqual(overLimitRes, {
    ok: false,
    reason: 'too_large',
    errorKey: 'subscriptionAuthorization.credentialTooLarge',
  })
})

test('Grok credential validation accepts raw SSO or sso/sso-rw/cookieHeader JSON and rejects > 64 KiB payloads', () => {
  assert.equal(isGrokAuthorizationPlatform('xai'), true)
  assert.equal(isGrokAuthorizationPlatform('openai'), false)

  // Raw SSO string
  assert.equal(extractPlatformCredential('  eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9.grok_sso  ', 'xai'), 'eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9.grok_sso')

  // JSON with sso / sso-rw / cookieHeader
  const ssoJson = '{"sso":"grok-sso-token-value"}'
  const ssoRwJson = '{"sso":"grok-sso-token-value","sso-rw":"grok-sso-rw-token-value"}'
  const cookieJson = '{"cookieHeader":"sso=grok-sso-token-value; sso-rw=grok-sso-rw-token-value"}'
  const ssoRwOnlyJson = '{"sso-rw":"grok-sso-rw-token-value"}'
  assert.equal(extractPlatformCredential(ssoJson, 'xai'), ssoJson)
  assert.equal(extractPlatformCredential(ssoRwJson, 'xai'), ssoRwJson)
  assert.equal(extractPlatformCredential(cookieJson, 'xai'), cookieJson)
  assert.equal(extractPlatformCredential(ssoRwOnlyJson, 'xai'), ssoRwOnlyJson)

  // Reject malformed / missing fields / control chars / wrong types
  for (const invalid of [
    '',
    'short',
    'raw sso with spaces',
    'raw\nsso',
    '["grok-sso-token"]',
    '{"other":"grok-sso-token"}',
    '{"sso":"short"}',
    '{"sso":12345678}',
    '{"sso":"grok-sso-token","sso-rw":12345678}',
    '{"sso":"grok-sso\nnewline"}',
    '{"cookieHeader":"sso=valid-token\r\nInjected: 1"}',
    '{"sso":"unclosed',
  ]) {
    assert.equal(extractPlatformCredential(invalid, 'xai'), null, `expected invalid Grok input rejected: ${invalid}`)
  }

  // Exact 64 KiB boundary & UTF-8 multi-byte > 64 KiB rejection
  const exactSso = 'g'.repeat(MAX_CREDENTIAL_BYTES)
  assert.equal(extractPlatformCredential(exactSso, 'xai'), exactSso)

  const overAscii = validatePlatformCredential('g'.repeat(MAX_CREDENTIAL_BYTES + 1), 'xai')
  assert.deepEqual(overAscii, {
    ok: false,
    reason: 'too_large',
    errorKey: 'subscriptionAuthorization.credentialTooLarge',
  })

  // UTF-8 multi-byte characters: character length < 65536, byte length > 65536
  const multiByteNote = '测'.repeat(22000) // 22000 chars, 66000 UTF-8 bytes
  const overUtf8Json = JSON.stringify({ sso: 'grok-sso-token-value', note: multiByteNote })
  assert.ok(overUtf8Json.length < MAX_CREDENTIAL_BYTES)
  assert.deepEqual(validatePlatformCredential(overUtf8Json, 'xai'), {
    ok: false,
    reason: 'too_large',
    errorKey: 'subscriptionAuthorization.credentialTooLarge',
  })

  // Unknown platform fails closed
  assert.equal(extractPlatformCredential('valid-token-value', 'claude'), null)
  assert.equal(extractPlatformCredential('valid-token-value', ''), null)
})

test('deriveSubscriptionProgressSteps tracks paid, authorized, captcha, and delivered lifecycle', () => {
  assert.deepEqual(
    deriveSubscriptionProgressSteps('paid', false).map(s => `${s.key}:${s.state}`),
    ['paid:done', 'authorize:active', 'checkout:pending', 'verified:pending'],
  )
  assert.deepEqual(
    deriveSubscriptionProgressSteps('processing', true).map(s => `${s.key}:${s.state}`),
    ['paid:done', 'authorize:done', 'checkout:active', 'verified:pending'],
  )
  assert.deepEqual(
    deriveSubscriptionProgressSteps('delivered', false).map(s => `${s.key}:${s.state}`),
    ['paid:done', 'authorize:done', 'checkout:done', 'verified:done'],
  )
  for (const stage of ['awaiting_captcha', 'captcha_submitted'] as const) {
    assert.deepEqual(
      deriveSubscriptionProgressSteps('processing', false, {
        stage,
        authorization_submitted: true,
        next_action: 'wait',
        terminal: false,
      }).map(s => `${s.key}:${s.state}`),
      ['paid:done', 'authorize:done', 'checkout:active', 'verified:pending'],
    )
    assert.equal(
      shouldPollFulfillmentOrder('processing', {
        stage,
        authorization_submitted: true,
        next_action: 'wait',
        terminal: false,
      }),
      true,
    )
  }
})

test('R16: server-side fulfillment progress prevents refresh regression and stops polling on terminal states', () => {
  // After page refresh, in-memory `submitted` is false, but server progress `queued` keeps step 3 active
  assert.deepEqual(
    deriveSubscriptionProgressSteps('processing', false, {
      stage: 'queued',
      authorization_submitted: true,
      next_action: 'wait',
      terminal: false,
    }).map(s => `${s.key}:${s.state}`),
    ['paid:done', 'authorize:done', 'checkout:active', 'verified:pending'],
  )
  // Expired credential returns user to authorization step even if local memory wasn't reset
  assert.deepEqual(
    deriveSubscriptionProgressSteps('processing', true, {
      stage: 'credential_expired',
      authorization_submitted: false,
      next_action: 'resubmit_authorization',
      terminal: false,
    }).map(s => `${s.key}:${s.state}`),
    ['paid:done', 'authorize:active', 'checkout:pending', 'verified:pending'],
  )
  // payment_unknown must never appear as verified/completed
  const unkSteps = deriveSubscriptionProgressSteps('processing', false, {
    stage: 'payment_unknown',
    authorization_submitted: true,
    next_action: 'wait',
    terminal: false,
  })
  assert.equal(unkSteps.find(s => s.key === 'verified')?.state, 'pending')

  assert.equal(shouldPollFulfillmentOrder('processing', { stage: 'executing', authorization_submitted: true, next_action: 'wait', terminal: false }), true)
  assert.equal(shouldPollFulfillmentOrder('processing', { stage: 'payment_unknown', authorization_submitted: true, next_action: 'wait', terminal: false }), true)
  assert.equal(shouldPollFulfillmentOrder('delivered', null), false)
  assert.equal(shouldPollFulfillmentOrder('canceled', null), false)
  assert.equal(shouldPollFulfillmentOrder('processing', { stage: 'completed', authorization_submitted: true, next_action: 'none', terminal: true }), false)
})

test('awaiting_captcha and captcha_submitted resolve gentle status notices across all locales without leaking upstream URLs', () => {
  assert.deepEqual(resolveFulfillmentStageNotice('awaiting_captcha'), {
    stage: 'awaiting_captcha',
    tone: 'info',
    messageKey: 'subscriptionAuthorization.stageNotices.awaiting_captcha',
  })
  assert.deepEqual(resolveFulfillmentStageNotice('captcha_submitted'), {
    stage: 'captcha_submitted',
    tone: 'info',
    messageKey: 'subscriptionAuthorization.stageNotices.captcha_submitted',
  })
  assert.deepEqual(resolveFulfillmentStageNotice('payment_unknown'), {
    stage: 'payment_unknown',
    tone: 'warning',
    messageKey: 'subscriptionAuthorization.stageNotices.payment_unknown',
  })
  assert.equal(resolveFulfillmentStageNotice('queued'), null)

  for (const locale of ['zh-CN', 'zh-TW', 'en-US']) {
    const raw = readFileSync(resolve(import.meta.dirname, `../src/i18n/locales/${locale}.json`), 'utf8')
    const data = JSON.parse(raw).subscriptionAuthorization
    assert.ok(data.credentialTooLarge, `${locale} missing credentialTooLarge`)
    assert.ok(data.openai?.guideTitle && data.openai?.guideBody && data.openai?.guideLinkLabel, `${locale} missing openai guide`)
    assert.ok(data.grok?.title && data.grok?.guideTitle && data.grok?.guideBody && data.grok?.credential && data.grok?.invalidCredential, `${locale} missing grok copy`)
    for (const stage of ['awaiting_captcha', 'captcha_submitted']) {
      const stageLabel: string = data.stages?.[stage]
      const notice: string = data.stageNotices?.[stage]
      assert.ok(stageLabel && stageLabel.length > 0, `${locale} missing stages.${stage}`)
      assert.ok(notice && notice.length > 0, `${locale} missing stageNotices.${stage}`)
      assert.equal(/https?:\/\//i.test(notice), false, `${locale} stageNotices.${stage} must not leak URLs`)
    }
  }

  const zhCN = JSON.parse(readFileSync(resolve(import.meta.dirname, '../src/i18n/locales/zh-CN.json'), 'utf8')).subscriptionAuthorization
  assert.match(zhCN.stageNotices.awaiting_captcha, /人机校验/)
  assert.match(zhCN.stageNotices.awaiting_captcha, /无需重复下单/)

  const panelSource = readFileSync(resolve(import.meta.dirname, '../src/components/SubscriptionAuthorizationPanel.vue'), 'utf8')
  assert.equal(panelSource.includes('resolveFulfillmentStageNotice'), true)
  assert.equal(panelSource.includes('validatePlatformCredential'), true)
  for (const forbidden of ['localStorage', 'sessionStorage', 'document.cookie', 'console.log', 'console.error', 'captcha.url', 'captcha_url']) {
    assert.equal(panelSource.includes(forbidden), false, `SubscriptionAuthorizationPanel.vue must not contain ${forbidden}`)
  }
})

test('supported OpenAI and Grok offers open the credential form while unsupported platforms and empty contexts stay closed', () => {
  for (const route of ['web_card', 'policy_routed', 'third_party_topup']) {
    assert.equal(supportsSubscriptionAuthorization({ platform: 'openai', route }), true)
    assert.equal(supportsSubscriptionAuthorization({ platform: 'claude', route }), false)
    assert.equal(supportsSubscriptionAuthorization({ platform: 'gemini', route }), false)
  }
  for (const route of ['policy_routed', 'third_party_topup', 'xai_web']) {
    assert.equal(supportsSubscriptionAuthorization({ platform: 'xai', route }), true)
  }
  assert.equal(supportsSubscriptionAuthorization({ platform: 'xai', route: 'web_card' }), false)
  assert.equal(supportsSubscriptionAuthorization({ platform: 'openai', route: 'xai_web' }), false)
  assert.equal(supportsSubscriptionAuthorization({ platform: 'openai', route: 'apple_iap' }), false)
  assert.equal(supportsSubscriptionAuthorization({ platform: '', route: 'policy_routed' }), false)
  assert.equal(supportsSubscriptionAuthorization({}), false)
})

test('online-only items disable the wallet on preview and split-order retry', () => {
  const preview = { items: [{ sku_snapshot: { requires_online_payment: true } }] }
  assert.equal(requiresOnlinePayment(preview), true)
  assert.equal(requiresOnlinePayment({ children: [{ items: [] }, preview] }), true)
  assert.equal(requiresOnlinePayment({ items: [{ sku_snapshot: {} }] }), false)
  assert.equal(requiresOnlinePayment(null), false)
})
