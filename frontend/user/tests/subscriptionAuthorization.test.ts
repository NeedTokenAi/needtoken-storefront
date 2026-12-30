import test from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import {
  GOOGLE_EXTENSION_EXT_SOURCE,
  GOOGLE_EXTENSION_PAGE_SOURCE,
  GOOGLE_EXTENSION_PING_TYPE,
  GOOGLE_EXTENSION_READY_TYPE,
  MAX_CREDENTIAL_BYTES,
  MAX_GOOGLE_COOKIE_JSON_BYTES,
  canSubmitAuthorizationStage,
  createGoogleExtensionDetector,
  deriveSubscriptionProgressSteps,
  extractPlatformCredential,
  fetchGoogleSessionStatus,
  formatRemainingCountdown,
  isAllowedGeminiPlan,
  isGeminiAuthorizationPlatform,
  isGoogleExtensionReadyMessage,
  isGrokAuthorizationPlatform,
  parseGoogleExtensionReadyMessage,
  probeGoogleExtension,
  requestGoogleSessionSlot,
  requiresOnlinePayment,
  resolveExtensionPostMessageTargetOrigin,
  resolveFulfillmentActionMessageKey,
  resolveFulfillmentStageNotice,
  resolveGoogleExtensionPanelMode,
  resolveGoogleSessionEndpoints,
  sanitizeExtensionDownloadUrl,
  shouldPollFulfillmentOrder,
  submitGoogleSessionCookies,
  supportsSubscriptionAuthorization,
  syncGoogleSessionUrlParams,
  validateGoogleCookieJson,
  validatePlatformCredential,
  validateSubscriptionSession,
  type GoogleExtensionInfo,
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

test('supported OpenAI, Grok, and Gemini offers open authorization while unsupported platforms and empty contexts stay closed', () => {
  for (const route of ['web_card', 'policy_routed', 'third_party_topup']) {
    assert.equal(supportsSubscriptionAuthorization({ platform: 'openai', route }), true)
    assert.equal(supportsSubscriptionAuthorization({ platform: 'claude', route }), false)
    assert.equal(supportsSubscriptionAuthorization({ platform: 'cursor', route }), false)
  }
  for (const route of ['policy_routed', 'third_party_topup', 'xai_web']) {
    assert.equal(supportsSubscriptionAuthorization({ platform: 'xai', route }), true)
  }
  for (const route of ['policy_routed', 'third_party_topup', 'gemini_web']) {
    assert.equal(supportsSubscriptionAuthorization({ platform: 'gemini', route }), true)
    assert.equal(supportsSubscriptionAuthorization({ platform: 'gemini', route, authorization_mode: 'google_session_slot' }), true)
    for (const tier of ['plus', 'pro', 'ultra', 'ultra-5x', 'ultra-20x']) {
      assert.equal(supportsSubscriptionAuthorization({ platform: 'gemini', route, plan: `${tier}-monthly`, period: 'month' }), true)
      assert.equal(supportsSubscriptionAuthorization({ platform: 'gemini', route, plan: `${tier}-yearly`, period: 'year' }), true)
      assert.equal(supportsSubscriptionAuthorization({ platform: 'gemini', route, plan: `${tier}-annual`, period: 'year' }), true)
      assert.equal(supportsSubscriptionAuthorization({ platform: 'gemini', route, plan: `${tier}-annual`, period: 'month' }), true)
    }
    assert.equal(supportsSubscriptionAuthorization({ platform: 'gemini', route, plan: 'upgrade-annual', period: 'year' }), true)
    assert.equal(supportsSubscriptionAuthorization({ platform: 'gemini', route, plan: 'upgrade-ultra', period: 'month' }), true)
  }
  assert.equal(supportsSubscriptionAuthorization({ platform: 'gemini', route: 'web_card', plan: 'pro-monthly', period: 'month' }), false)
  assert.equal(supportsSubscriptionAuthorization({ platform: 'gemini', route: 'xai_web', plan: 'pro-monthly', period: 'month' }), false)
  assert.equal(supportsSubscriptionAuthorization({ platform: 'gemini', route: 'policy_routed', plan: 'pro-monthly', period: 'year' }), false)
  assert.equal(supportsSubscriptionAuthorization({ platform: 'gemini', route: 'policy_routed', plan: 'unknown-monthly', period: 'month' }), false)
  assert.equal(supportsSubscriptionAuthorization({ platform: 'gemini', route: 'policy_routed', authorization_mode: 'unsupported_mode' }), false)
  assert.equal(isAllowedGeminiPlan('upgrade-annual', 'day'), false)
  assert.equal(isGeminiAuthorizationPlatform('gemini'), true)
  assert.equal(isGeminiAuthorizationPlatform({ platform: 'gemini' }), true)
  assert.equal(isGeminiAuthorizationPlatform({ authorization_mode: 'google_session_slot' }), true)
  assert.equal(isGeminiAuthorizationPlatform('openai'), false)

  assert.equal(supportsSubscriptionAuthorization({ platform: 'xai', route: 'web_card' }), false)
  assert.equal(supportsSubscriptionAuthorization({ platform: 'openai', route: 'xai_web' }), false)
  assert.equal(supportsSubscriptionAuthorization({ platform: 'openai', route: 'apple_iap' }), false)
  assert.equal(supportsSubscriptionAuthorization({ platform: '', route: 'policy_routed' }), false)
  assert.equal(supportsSubscriptionAuthorization({}), false)
})

test('Gemini session slot client calls white-label Glue endpoints and syncs/cleans URL ?s=&t= params', async () => {
  const session = {
    authorization_id: 'auth_gemini_1',
    consent_ref: 'auth_gemini_1',
    session_token: 'g'.repeat(43),
    credential_url: 'https://glue.example.test/api/authorization/v1/credential',
    expires_at: '2026-12-13T16:00:00Z',
    execution_scope: 'inspection_only' as const,
  }
  const endpoints = resolveGoogleSessionEndpoints(session.credential_url)
  assert.deepEqual(endpoints, {
    origin: 'https://glue.example.test',
    slotUrl: 'https://glue.example.test/api/authorization/v1/google-session/slot',
    statusUrl: 'https://glue.example.test/api/authorization/v1/google-session/status',
    cookiesUrl: 'https://glue.example.test/api/authorization/v1/google-session/cookies',
  })
  assert.equal(resolveGoogleSessionEndpoints('http://glue.example.test/api/authorization/v1/credential'), null)
  assert.equal(resolveGoogleSessionEndpoints('https://glue.example.test/other'), null)

  const calls: Array<{ url: string; init: RequestInit }> = []
  const mockFetch = (async (input: string | URL | Request, init?: RequestInit) => {
    const url = String(input)
    calls.push({ url, init: init ?? {} })
    if (url.endsWith('/google-session/slot')) {
      return new Response(JSON.stringify({
        ok: true,
        session_id: 'sess_12345',
        session_token: 'st_abcdef',
        expires_at: '2026-12-13T16:30:00Z',
        has_session: false,
        extension_download_url: 'https://downloads.example.test/ext.zip',
      }), { status: 200, headers: { 'Content-Type': 'application/json' } })
    }
    if (url.endsWith('/google-session/status')) {
      return new Response(JSON.stringify({
        ok: true,
        session_id: 'sess_12345',
        has_session: true,
        expired: false,
        expires_at: '2026-12-13T16:30:00Z',
        email_masked: 'u***@gmail.com',
      }), { status: 200, headers: { 'Content-Type': 'application/json' } })
    }
    if (url.endsWith('/google-session/cookies')) {
      return new Response(JSON.stringify({
        ok: true,
        has_session: true,
        session_id: 'sess_12345',
      }), { status: 200, headers: { 'Content-Type': 'application/json' } })
    }
    return new Response('{}', { status: 404 })
  }) as typeof fetch

  const slot = await requestGoogleSessionSlot(session, { forceNew: false, fetchImpl: mockFetch })
  assert.deepEqual(slot, {
    session_id: 'sess_12345',
    session_token: 'st_abcdef',
    expires_at: '2026-12-13T16:30:00Z',
    has_session: false,
    extension_download_url: 'https://downloads.example.test/ext.zip',
  })
  assert.equal(calls[0].url, 'https://glue.example.test/api/authorization/v1/google-session/slot')
  assert.equal(calls[0].init.method, 'POST')
  assert.equal(calls[0].init.credentials, 'omit')
  assert.equal(calls[0].init.referrerPolicy, 'no-referrer')
  assert.equal((calls[0].init.headers as Record<string, string>).Authorization, `Bearer ${session.session_token}`)
  assert.equal(calls[0].init.body, JSON.stringify({ force_new: false }))

  await requestGoogleSessionSlot(session, { forceNew: true, fetchImpl: mockFetch })
  assert.equal(calls[1].init.body, JSON.stringify({ force_new: true }))

  const status = await fetchGoogleSessionStatus(session, { fetchImpl: mockFetch })
  assert.deepEqual(status, {
    session_id: 'sess_12345',
    has_session: true,
    expired: false,
    expires_at: '2026-12-13T16:30:00Z',
    email_masked: 'u***@gmail.com',
  })
  assert.equal(calls[2].url, 'https://glue.example.test/api/authorization/v1/google-session/status')
  assert.equal(calls[2].init.method, 'GET')
  assert.equal(calls[2].init.credentials, 'omit')
  assert.equal(calls[2].init.referrerPolicy, 'no-referrer')

  const submitRes = await submitGoogleSessionCookies(session, 'sess_12345', [{ name: 'SID', value: 'v1' }], { fetchImpl: mockFetch })
  assert.deepEqual(submitRes, { ok: true, has_session: true, session_id: 'sess_12345' })
  assert.equal(calls[3].url, 'https://glue.example.test/api/authorization/v1/google-session/cookies')
  assert.equal(calls[3].init.body, JSON.stringify({ session_id: 'sess_12345', cookies: [{ name: 'SID', value: 'v1' }] }))

  // URL ?s=&t= silent sync via history.replaceState and cleanup on completion/leave
  const replaced: Array<{ state: unknown; url: string }> = []
  const fakeWin = {
    location: { href: 'https://shop.example.test/orders/ORD-1?tab=detail#auth' },
    history: {
      state: { routerKey: 'k1' },
      replaceState(data: unknown, _unused: string, url?: string | URL | null) {
        const nextRel = String(url ?? '')
        replaced.push({ state: data, url: nextRel })
        fakeWin.location.href = `https://shop.example.test${nextRel}`
      },
    },
  }
  const written = syncGoogleSessionUrlParams({ session_id: slot.session_id, session_token: slot.session_token }, fakeWin)
  assert.equal(written, '/orders/ORD-1?tab=detail&s=sess_12345&t=st_abcdef#auth')
  assert.deepEqual(replaced[0], { state: { routerKey: 'k1' }, url: '/orders/ORD-1?tab=detail&s=sess_12345&t=st_abcdef#auth' })

  const cleaned = syncGoogleSessionUrlParams(null, fakeWin)
  assert.equal(cleaned, '/orders/ORD-1?tab=detail#auth')
  assert.deepEqual(replaced[1], { state: { routerKey: 'k1' }, url: '/orders/ORD-1?tab=detail#auth' })

  // Countdown formatting
  assert.deepEqual(formatRemainingCountdown('2026-12-13T16:30:00Z', Date.parse('2026-12-13T16:00:00Z')), {
    remainingMs: 30 * 60 * 1000,
    expired: false,
    formatted: '30:00',
  })
  assert.deepEqual(formatRemainingCountdown('2026-12-13T16:30:00Z', Date.parse('2026-12-13T16:30:01Z')), {
    remainingMs: 0,
    expired: true,
    formatted: '00:00',
  })
})

test('Gemini extension postMessage GP_EXT_PING/GP_EXT_READY protocol, origin validation, timeout cleanup, and URL fallback', async () => {
  const origin = 'https://shop.example.test'
  const createMockWindow = (winOrigin?: string) => {
    const listeners = new Set<(event: MessageEvent) => void>()
    const posted: Array<{ message: unknown; targetOrigin: string }> = []
    const fakeWin = {
      ...(winOrigin !== undefined ? { location: { origin: winOrigin } } : {}),
      addEventListener(_type: 'message', listener: (event: MessageEvent) => void) {
        listeners.add(listener)
      },
      removeEventListener(_type: 'message', listener: (event: MessageEvent) => void) {
        listeners.delete(listener)
      },
      postMessage(message: unknown, targetOrigin: string) {
        posted.push({ message, targetOrigin })
      },
    }
    const dispatch = (event: Record<string, unknown>) => {
      for (const l of Array.from(listeners)) {
        l(event as unknown as MessageEvent)
      }
    }
    return { fakeWin, listeners, posted, dispatch }
  }

  // Target origin resolution uses valid location.origin and falls back to '*' only for opaque/missing origin
  assert.equal(resolveExtensionPostMessageTargetOrigin({ location: { origin } }), origin)
  assert.equal(resolveExtensionPostMessageTargetOrigin({ location: { origin: 'https://shop.example.test:443' } }), origin)
  assert.equal(resolveExtensionPostMessageTargetOrigin({ location: { origin: 'null' } }), '*')
  assert.equal(resolveExtensionPostMessageTargetOrigin({ location: { origin: '' } }), '*')
  assert.equal(resolveExtensionPostMessageTargetOrigin(undefined), '*')

  // 1) GP_EXT_PING sends canonical payload with source, unique requestId, empty payload, and location.origin
  const env = createMockWindow(origin)
  const receivedInfos: GoogleExtensionInfo[] = []
  const detector = createGoogleExtensionDetector((info) => { receivedInfos.push(info) }, env.fakeWin)
  const req1 = detector.ping()
  const req2 = detector.ping()
  assert.ok(typeof req1 === 'string' && req1.length > 0)
  assert.ok(typeof req2 === 'string' && req2.length > 0)
  assert.notEqual(req1, req2)
  assert.deepEqual(env.posted, [
    {
      message: {
        source: GOOGLE_EXTENSION_PAGE_SOURCE,
        type: GOOGLE_EXTENSION_PING_TYPE,
        requestId: req1,
        payload: {},
      },
      targetOrigin: origin,
    },
    {
      message: {
        source: GOOGLE_EXTENSION_PAGE_SOURCE,
        type: GOOGLE_EXTENSION_PING_TYPE,
        requestId: req2,
        payload: {},
      },
      targetOrigin: origin,
    },
  ])

  // 2) Spoofed source, forged/missing/opaque origin, loopback echo, mismatched requestId, or installed:false are ignored
  for (const ignored of [
    { source: {}, origin, data: { source: GOOGLE_EXTENSION_EXT_SOURCE, type: GOOGLE_EXTENSION_READY_TYPE } },
    { source: env.fakeWin, origin: 'https://evil.example', data: { source: GOOGLE_EXTENSION_EXT_SOURCE, requestId: req1, payload: { installed: true } } },
    { source: env.fakeWin, origin: 'http://shop.example.test', data: { source: GOOGLE_EXTENSION_EXT_SOURCE, type: GOOGLE_EXTENSION_READY_TYPE } },
    { source: env.fakeWin, origin: 'null', data: { source: GOOGLE_EXTENSION_EXT_SOURCE, requestId: req1, payload: { installed: true } } },
    { source: env.fakeWin, data: { source: GOOGLE_EXTENSION_EXT_SOURCE, requestId: req1, payload: { installed: true } } },
    { source: env.fakeWin, origin, data: { source: GOOGLE_EXTENSION_PAGE_SOURCE, type: GOOGLE_EXTENSION_PING_TYPE, requestId: req1, payload: {} } },
    { source: env.fakeWin, origin, data: { source: GOOGLE_EXTENSION_PAGE_SOURCE, type: GOOGLE_EXTENSION_READY_TYPE } },
    { source: env.fakeWin, origin, data: { source: 'other-ext', type: GOOGLE_EXTENSION_READY_TYPE } },
    { source: env.fakeWin, origin, data: { source: GOOGLE_EXTENSION_EXT_SOURCE, requestId: 'req_mismatched', payload: { installed: true } } },
    { source: env.fakeWin, origin, data: { source: GOOGLE_EXTENSION_EXT_SOURCE, requestId: req1, payload: { installed: false } } },
    { source: env.fakeWin, origin, data: { source: GOOGLE_EXTENSION_EXT_SOURCE, requestId: req1 } },
    { source: env.fakeWin, origin, data: { source: GOOGLE_EXTENSION_EXT_SOURCE, type: GOOGLE_EXTENSION_READY_TYPE, payload: { installed: false } } },
    { source: env.fakeWin, origin, data: { type: 'OTHER_EVENT' } },
  ]) {
    env.dispatch(ignored)
  }
  assert.equal(receivedInfos.length, 0)

  // 3a) Matching requestId response (KC-GPAY-HH v1.4.4 without type field) succeeds and parses metadata
  env.dispatch({
    source: env.fakeWin,
    origin,
    data: {
      source: GOOGLE_EXTENSION_EXT_SOURCE,
      requestId: req1,
      payload: { installed: true, name: 'KC-GPAY-HH', version: '1.4.4', autoMatch: true },
    },
  })
  assert.deepEqual(receivedInfos, [
    { installed: true, name: 'KC-GPAY-HH', version: '1.4.4', autoMatch: true },
  ])

  // Replaying an already-consumed requestId is ignored
  env.dispatch({
    source: env.fakeWin,
    origin,
    data: { source: GOOGLE_EXTENSION_EXT_SOURCE, requestId: req1, payload: { installed: true } },
  })
  assert.equal(receivedInfos.length, 1)

  // Matching requestId response where payload omits installed (installed !== false) also succeeds
  env.dispatch({
    source: env.fakeWin,
    origin,
    data: { source: GOOGLE_EXTENSION_EXT_SOURCE, requestId: req2, payload: { name: 'KC-GPAY-HH', version: '1.4.4' } },
  })
  assert.deepEqual(receivedInfos[1], { installed: true, name: 'KC-GPAY-HH', version: '1.4.4' })

  // 3b) New GP_EXT_READY broadcast with source='gp-platform-ext' succeeds
  env.dispatch({
    source: env.fakeWin,
    origin,
    data: {
      source: GOOGLE_EXTENSION_EXT_SOURCE,
      type: GOOGLE_EXTENSION_READY_TYPE,
      payload: { installed: true, name: 'KC-GPAY-HH', version: '1.4.4', autoMatch: false },
    },
  })
  assert.deepEqual(receivedInfos[2], { installed: true, name: 'KC-GPAY-HH', version: '1.4.4', autoMatch: false })

  // 3c) Legacy GP_EXT_READY broadcast without source remains 100% compatible
  env.dispatch({
    source: env.fakeWin,
    origin,
    data: { type: GOOGLE_EXTENSION_READY_TYPE },
  })
  assert.deepEqual(receivedInfos[3], { installed: true })

  detector.stop()
  assert.equal(env.listeners.size, 0)
  assert.equal(detector.ping(), null)

  // Direct parser/predicate checks
  assert.equal(
    isGoogleExtensionReadyMessage(
      { source: env.fakeWin, origin, data: { source: GOOGLE_EXTENSION_EXT_SOURCE, requestId: 'req_direct', payload: { installed: true } } },
      env.fakeWin,
      { pendingRequestIds: 'req_direct' },
    ),
    true,
  )
  assert.equal(
    parseGoogleExtensionReadyMessage(
      { source: env.fakeWin, origin: 'https://evil.example', data: { type: GOOGLE_EXTENSION_READY_TYPE } },
      env.fakeWin,
    ),
    null,
  )

  // 4) Pending requestId expires after timeoutMs and late reply is ignored
  const expireEnv = createMockWindow(origin)
  let expiredReadyCount = 0
  const expiringDetector = createGoogleExtensionDetector(() => { expiredReadyCount++ }, expireEnv.fakeWin, { timeoutMs: 25 })
  const expiringReq = expiringDetector.ping()
  assert.ok(expiringReq)
  await new Promise((r) => setTimeout(r, 50))
  expireEnv.dispatch({
    source: expireEnv.fakeWin,
    origin,
    data: { source: GOOGLE_EXTENSION_EXT_SOURCE, requestId: expiringReq, payload: { installed: true } },
  })
  assert.equal(expiredReadyCount, 0)
  expiringDetector.stop()
  assert.equal(expireEnv.listeners.size, 0)

  // 5) probeGoogleExtension resolves true on matching requestId reply and cleans up listener immediately
  const probeHitEnv = createMockWindow(origin)
  const hitPromise = probeGoogleExtension(probeHitEnv.fakeWin, 200)
  assert.equal(probeHitEnv.listeners.size, 1)
  const hitPosted = probeHitEnv.posted[0]?.message as { requestId: string }
  probeHitEnv.dispatch({
    source: probeHitEnv.fakeWin,
    origin,
    data: { source: GOOGLE_EXTENSION_EXT_SOURCE, requestId: hitPosted.requestId, payload: { installed: true, version: '1.4.4' } },
  })
  assert.equal(await hitPromise, true)
  assert.equal(probeHitEnv.listeners.size, 0)

  // 6) probeGoogleExtension resolves false on timeout and cleans up listener with zero leak
  const probeTimeoutEnv = createMockWindow(origin)
  const timeoutPromise = probeGoogleExtension(probeTimeoutEnv.fakeWin, 30)
  assert.equal(probeTimeoutEnv.listeners.size, 1)
  assert.equal(await timeoutPromise, false)
  assert.equal(probeTimeoutEnv.listeners.size, 0)

  // 7) probeGoogleExtension resolves false cleanly when window is absent or opaque origin falls back to '*'
  assert.equal(await probeGoogleExtension(undefined, 30), false)
  const opaqueEnv = createMockWindow('null')
  const opaquePromise = probeGoogleExtension(opaqueEnv.fakeWin, 30)
  assert.equal(opaqueEnv.posted[0]?.targetOrigin, '*')
  assert.equal(await opaquePromise, false)
  assert.equal(opaqueEnv.listeners.size, 0)

  // Mode transitions & graceful degradation when extension_download_url is empty or unsafe
  assert.deepEqual(resolveGoogleExtensionPanelMode('https://downloads.example.test/ext.zip', false), {
    mode: 'extension_install',
    defaultManualExpanded: false,
  })
  assert.deepEqual(resolveGoogleExtensionPanelMode('https://downloads.example.test/ext.zip', true), {
    mode: 'extension_ready',
    defaultManualExpanded: false,
  })
  assert.deepEqual(resolveGoogleExtensionPanelMode('', false), {
    mode: 'manual_fallback',
    defaultManualExpanded: true,
  })
  assert.deepEqual(resolveGoogleExtensionPanelMode('javascript:alert(1)', false), {
    mode: 'manual_fallback',
    defaultManualExpanded: true,
  })
  assert.equal(sanitizeExtensionDownloadUrl('http://insecure.example.test/ext.zip'), '')
  assert.equal(sanitizeExtensionDownloadUrl('https://user:pass@downloads.example.test/ext.zip'), '')
})

test('Gemini Cookie JSON validation accepts valid non-empty arrays and enforces 256 KiB UTF-8 limit', () => {
  const validPayload = JSON.stringify([
    { name: 'SID', value: 'cookie_val_1', domain: '.google.com', path: '/', secure: true, httpOnly: true },
    { name: 'HSID', value: 'cookie_val_2', domain: '.google.com' },
  ])
  const ok = validateGoogleCookieJson(`  ${validPayload}  `)
  assert.equal(ok.ok, true)
  if (ok.ok) {
    assert.equal(ok.cookies.length, 2)
    assert.equal(ok.cookies[0].name, 'SID')
  }

  for (const bad of [
    '',
    '   ',
    '[]',
    '{}',
    '{"name":"SID","value":"123"}',
    'not-json',
    '[1, 2, 3]',
    '[{}]',
    '[{"name":"","value":"abc"}]',
    '[{"name":"SID","value":123}]',
    '[{"name":"SID","value":"bad\x00value"}]',
  ]) {
    const res = validateGoogleCookieJson(bad)
    assert.deepEqual(res, {
      ok: false,
      reason: 'invalid',
      errorKey: 'subscriptionAuthorization.gemini.invalidCookieJson',
    }, `expected invalid cookie JSON rejected: ${bad}`)
  }

  // Exact 256 KiB boundary passes
  const prefix = '[{"name":"SID","value":"'
  const suffix = '"}]'
  const exactValueLen = MAX_GOOGLE_COOKIE_JSON_BYTES - prefix.length - suffix.length
  const exactJson = `${prefix}${'a'.repeat(exactValueLen)}${suffix}`
  assert.equal(Buffer.byteLength(exactJson, 'utf8'), MAX_GOOGLE_COOKIE_JSON_BYTES)
  assert.equal(validateGoogleCookieJson(exactJson).ok, true)

  // Over 256 KiB ASCII rejected
  const overAscii = `${prefix}${'a'.repeat(exactValueLen + 1)}${suffix}`
  assert.deepEqual(validateGoogleCookieJson(overAscii), {
    ok: false,
    reason: 'too_large',
    errorKey: 'subscriptionAuthorization.gemini.cookieTooLarge',
  })

  // UTF-8 multi-byte characters: char length < 256 KiB, byte length > 256 KiB
  const multiByteValue = '测'.repeat(90000) // 90,000 chars, 270,000 bytes > 262,144
  const overUtf8 = JSON.stringify([{ name: 'SID', value: multiByteValue }])
  assert.ok(overUtf8.length < MAX_GOOGLE_COOKIE_JSON_BYTES)
  assert.deepEqual(validateGoogleCookieJson(overUtf8), {
    ok: false,
    reason: 'too_large',
    errorKey: 'subscriptionAuthorization.gemini.cookieTooLarge',
  })
})

test('Gemini lifecycle stages, submit guards, tri-lingual copy, and strict domain/storage isolation', () => {
  // Submit guards
  assert.equal(canSubmitAuthorizationStage('awaiting_google_session'), true)
  assert.equal(canSubmitAuthorizationStage('awaiting_authorization'), true)
  assert.equal(canSubmitAuthorizationStage('credential_expired'), true)
  assert.equal(canSubmitAuthorizationStage('google_session_expired'), true)
  for (const blocked of ['processing', 'awaiting_3ds', 'awaiting_region_confirm', 'delivered', 'completed']) {
    assert.equal(canSubmitAuthorizationStage(blocked), false, `stage ${blocked} must block reopening form`)
  }

  // Progress steps & polling
  assert.deepEqual(
    deriveSubscriptionProgressSteps('paid', false, {
      stage: 'awaiting_google_session',
      authorization_submitted: false,
      next_action: 'submit_google_session',
      terminal: false,
    }).map(s => `${s.key}:${s.state}`),
    ['paid:done', 'authorize:active', 'checkout:pending', 'verified:pending'],
  )
  for (const activeStage of ['processing', 'awaiting_3ds', 'awaiting_region_confirm'] as const) {
    assert.deepEqual(
      deriveSubscriptionProgressSteps('processing', false, {
        stage: activeStage,
        authorization_submitted: true,
        next_action: 'wait',
        terminal: false,
      }).map(s => `${s.key}:${s.state}`),
      ['paid:done', 'authorize:done', 'checkout:active', 'verified:pending'],
    )
    assert.equal(
      shouldPollFulfillmentOrder('processing', {
        stage: activeStage,
        authorization_submitted: true,
        next_action: 'wait',
        terminal: false,
      }),
      true,
    )
  }
  assert.deepEqual(
    deriveSubscriptionProgressSteps('processing', true, {
      stage: 'delivered',
      authorization_submitted: true,
      next_action: 'none',
      terminal: true,
    }).map(s => `${s.key}:${s.state}`),
    ['paid:done', 'authorize:done', 'checkout:done', 'verified:done'],
  )
  assert.equal(
    shouldPollFulfillmentOrder('processing', {
      stage: 'delivered',
      authorization_submitted: true,
      next_action: 'none',
      terminal: false,
    }),
    false,
  )

  // Stage notices across all Gemini stages
  assert.deepEqual(resolveFulfillmentStageNotice('awaiting_google_session'), {
    stage: 'awaiting_google_session',
    tone: 'info',
    messageKey: 'subscriptionAuthorization.stageNotices.awaiting_google_session',
  })
  assert.deepEqual(resolveFulfillmentStageNotice('processing'), {
    stage: 'processing',
    tone: 'info',
    messageKey: 'subscriptionAuthorization.stageNotices.processing',
  })
  assert.deepEqual(resolveFulfillmentStageNotice('awaiting_3ds'), {
    stage: 'awaiting_3ds',
    tone: 'info',
    messageKey: 'subscriptionAuthorization.stageNotices.awaiting_3ds',
  })
  assert.deepEqual(resolveFulfillmentStageNotice('awaiting_region_confirm'), {
    stage: 'awaiting_region_confirm',
    tone: 'warning',
    messageKey: 'subscriptionAuthorization.stageNotices.awaiting_region_confirm',
  })
  assert.deepEqual(resolveFulfillmentStageNotice('delivered'), {
    stage: 'delivered',
    tone: 'success',
    messageKey: 'subscriptionAuthorization.stageNotices.delivered',
  })

  // Tri-lingual locale completeness & zero upstream URL exposure
  const requiredGeminiKeys = [
    'title',
    'guideTitle',
    'guideBody',
    'consent',
    'startSlot',
    'startingSlot',
    'reapplySlot',
    'reapplyingSlot',
    'slotActiveLabel',
    'slotCountdown',
    'slotPollingHint',
    'slotExpiredNotice',
    'slotFailed',
    'extensionConnectedBadge',
    'extensionConnectedHint',
    'extensionGuideTitle',
    'extensionGuideSteps',
    'extensionDownloadButton',
    'extensionRecheckButton',
    'manualFallbackTitle',
    'manualFallbackIntro',
    'manualFallbackDefaultNotice',
    'cookieLabel',
    'cookiePlaceholder',
    'submitCookies',
    'submittingCookies',
    'invalidCookieJson',
    'cookieTooLarge',
    'cookieSubmitFailed',
    'sessionReceivedWithEmail',
    'sessionReceived',
  ]
  const requiredStages = ['awaiting_google_session', 'processing', 'awaiting_3ds', 'awaiting_region_confirm', 'delivered']
  for (const locale of ['zh-CN', 'zh-TW', 'en-US']) {
    const raw = readFileSync(resolve(import.meta.dirname, `../src/i18n/locales/${locale}.json`), 'utf8')
    const data = JSON.parse(raw).subscriptionAuthorization
    for (const key of requiredGeminiKeys) {
      const value: string = data.gemini?.[key]
      assert.ok(value && value.length > 0, `${locale} missing gemini.${key}`)
      assert.equal(/https?:\/\//i.test(value), false, `${locale} gemini.${key} must not expose URLs`)
    }
    for (const stage of requiredStages) {
      const stageLabel: string = data.stages?.[stage]
      const notice: string = data.stageNotices?.[stage]
      assert.ok(stageLabel && stageLabel.length > 0, `${locale} missing stages.${stage}`)
      assert.ok(notice && notice.length > 0, `${locale} missing stageNotices.${stage}`)
      assert.equal(/https?:\/\//i.test(notice), false, `${locale} stageNotices.${stage} must not expose URLs`)
    }
  }

  const zhCN = JSON.parse(readFileSync(resolve(import.meta.dirname, '../src/i18n/locales/zh-CN.json'), 'utf8')).subscriptionAuthorization
  assert.match(zhCN.stageNotices.awaiting_google_session, /Google 会话推送/)
  assert.match(zhCN.stageNotices.processing, /绑卡与开通订阅/)
  assert.match(zhCN.stageNotices.awaiting_3ds, /3DS 验证/)
  assert.match(zhCN.stageNotices.awaiting_3ds, /无需重复下单/)
  assert.match(zhCN.stageNotices.awaiting_region_confirm, /地区校验/)
  assert.match(zhCN.stageNotices.delivered, /关闭自动续费/)

  // Source-level security & white-label guardrails
  const panelSource = readFileSync(resolve(import.meta.dirname, '../src/components/SubscriptionAuthorizationPanel.vue'), 'utf8')
  const utilSource = readFileSync(resolve(import.meta.dirname, '../src/utils/subscriptionAuthorization.ts'), 'utf8')
  for (const [name, src] of [
    ['SubscriptionAuthorizationPanel.vue', panelSource],
    ['subscriptionAuthorization.ts', utilSource],
  ] as const) {
    for (const forbidden of ['localStorage', 'sessionStorage', 'document.cookie', 'console.log', 'console.error', 'console.warn']) {
      assert.equal(src.includes(forbidden), false, `${name} must not contain ${forbidden}`)
    }
    // Only chatgpt.com/api/auth/session is permitted as a hardcoded https:// URL in these files
    const urls = src.match(/https?:\/\/[^\s'"`<>]+/gi) ?? []
    for (const u of urls) {
      assert.equal(u, 'https://chatgpt.com/api/auth/session', `${name} must not hardcode unexpected URL: ${u}`)
    }
  }
})

test('online-only items disable the wallet on preview and split-order retry', () => {
  const preview = { items: [{ sku_snapshot: { requires_online_payment: true } }] }
  assert.equal(requiresOnlinePayment(preview), true)
  assert.equal(requiresOnlinePayment({ children: [{ items: [] }, preview] }), true)
  assert.equal(requiresOnlinePayment({ items: [{ sku_snapshot: {} }] }), false)
  assert.equal(requiresOnlinePayment(null), false)
})

test('fulfillment next_action allowlist never leaks raw i18n keys when missing, none, or unknown', () => {
  const validActions = [
    'submit_authorization',
    'submit_google_session',
    'awaiting_google_session',
    'resubmit_authorization',
    'wait',
    'processing',
    'awaiting_captcha',
    'captcha_submitted',
    'awaiting_3ds',
    'awaiting_region_confirm',
    'delivered',
    'contact_support',
  ]
  for (const action of validActions) {
    assert.equal(
      resolveFulfillmentActionMessageKey(action),
      `subscriptionAuthorization.actions.${action}`,
    )
    assert.equal(
      resolveFulfillmentActionMessageKey(`  ${action.toUpperCase()}  `),
      `subscriptionAuthorization.actions.${action}`,
    )
  }

  for (const invalid of [undefined, null, '', '   ', 'none', 'NONE', 'undefined', 'unknown_action']) {
    assert.equal(resolveFulfillmentActionMessageKey(invalid), null)
  }

  for (const locale of ['zh-CN', 'zh-TW', 'en-US']) {
    const actions = JSON.parse(
      readFileSync(resolve(import.meta.dirname, `../src/i18n/locales/${locale}.json`), 'utf8'),
    ).subscriptionAuthorization.actions
    for (const action of validActions) {
      assert.ok(typeof actions[action] === 'string' && actions[action].trim().length > 0, `${locale} missing actions.${action}`)
    }
  }

  const panelSource = readFileSync(resolve(import.meta.dirname, '../src/components/SubscriptionAuthorizationPanel.vue'), 'utf8')
  assert.equal(panelSource.includes('resolveFulfillmentActionMessageKey'), true)
  assert.equal(panelSource.includes('subscriptionAuthorization.actions.${'), false)
})
