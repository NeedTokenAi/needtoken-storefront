import test from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import {
  CLOUD_LOGIN_WS_OPEN,
  GOOGLE_CLOUD_LOGIN_MOUSE_MOVE_THROTTLE_MS,
  GOOGLE_CLOUD_LOGIN_PING_INTERVAL_MS,
  GOOGLE_CLOUD_LOGIN_WS_PROTOCOL,
  GoogleCloudLoginHttpError,
  buildGoogleCloudLoginWsProtocols,
  canSubmitAuthorizationStage,
  cancelGoogleCloudLogin,
  createGeminiCloudLoginController,
  createThrottleGate,
  deriveSubscriptionProgressSteps,
  encodeKeyboardModifiers,
  fetchGoogleCloudLoginCapabilities,
  mapClientPointToCanvasCoords,
  parseGoogleCloudLoginServerFrame,
  reconnectGoogleCloudLogin,
  resolveFulfillmentActionMessageKey,
  resolveFulfillmentStageNotice,
  resolveGeminiPreferredAuthMode,
  resolveGoogleCloudLoginEndpoints,
  resolveGoogleCloudLoginWsUrl,
  sanitizeCloudLoginMessage,
  sanitizeCloudLoginTextPayload,
  serializeGoogleCloudLoginClientFrame,
  shouldPollFulfillmentOrder,
  startGoogleCloudLogin,
  type CloudLoginWebSocketLike,
  type SubscriptionSession,
} from '../src/utils/subscriptionAuthorization.ts'

const sampleSession: SubscriptionSession = {
  authorization_id: 'auth_gemini_cloud_1',
  consent_ref: 'auth_gemini_cloud_1',
  session_token: 'c'.repeat(43),
  credential_url: 'https://glue.example.test/api/authorization/v1/credential',
  expires_at: '2026-12-30T16:00:00Z',
  execution_scope: 'inspection_only',
}

class MockCloudWebSocket implements CloudLoginWebSocketLike {
  readyState = 0
  onopen: ((ev?: unknown) => void) | null = null
  onmessage: ((ev: { data: unknown }) => void) | null = null
  onerror: ((ev?: unknown) => void) | null = null
  onclose: ((ev: { code?: number; reason?: string }) => void) | null = null
  readonly url: string
  readonly protocols: string[]
  readonly sent: string[] = []
  closed = false

  constructor(url: string, protocols: string[]) {
    this.url = url
    this.protocols = protocols
  }

  send(data: string) {
    this.sent.push(data)
  }

  close() {
    this.closed = true
    this.readyState = 3
  }

  emitOpen() {
    this.readyState = CLOUD_LOGIN_WS_OPEN
    this.onopen?.({})
  }

  emitMessage(payload: unknown) {
    const data = typeof payload === 'string' ? payload : JSON.stringify(payload)
    this.onmessage?.({ data })
  }

  emitDrop(code = 1006, reason = 'abnormal') {
    this.readyState = 3
    this.onclose?.({ code, reason })
  }
}

test('derives all 5 white-label cloud login endpoints and rejects non-origin or query-bearing ws_url', () => {
  const endpoints = resolveGoogleCloudLoginEndpoints(sampleSession.credential_url)
  assert.deepEqual(endpoints, {
    origin: 'https://glue.example.test',
    capabilitiesUrl: 'https://glue.example.test/api/authorization/v1/google-cloud-login/capabilities',
    startUrl: 'https://glue.example.test/api/authorization/v1/google-cloud-login/start',
    reconnectUrl: 'https://glue.example.test/api/authorization/v1/google-cloud-login/reconnect',
    cancelUrl: 'https://glue.example.test/api/authorization/v1/google-cloud-login/cancel',
    wsUrl: 'wss://glue.example.test/api/authorization/v1/google-cloud-login/ws',
  })

  for (const badCredentialUrl of [
    'http://glue.example.test/api/authorization/v1/credential',
    'https://user:pass@glue.example.test/api/authorization/v1/credential',
    'https://glue.example.test/api/authorization/v1/credential?x=1',
    'https://glue.example.test/other',
  ]) {
    assert.equal(resolveGoogleCloudLoginEndpoints(badCredentialUrl), null)
  }

  // Same-origin wss:// and safe relative paths are accepted; cross-origin, ws://, or query tickets are rejected
  assert.equal(
    resolveGoogleCloudLoginWsUrl('wss://glue.example.test/api/authorization/v1/google-cloud-login/ws', sampleSession.credential_url),
    'wss://glue.example.test/api/authorization/v1/google-cloud-login/ws',
  )
  assert.equal(
    resolveGoogleCloudLoginWsUrl('/api/authorization/v1/google-cloud-login/ws', sampleSession.credential_url),
    'wss://glue.example.test/api/authorization/v1/google-cloud-login/ws',
  )
  for (const badWsUrl of [
    'ws://glue.example.test/api/authorization/v1/google-cloud-login/ws',
    'wss://other-host.example.test/api/authorization/v1/google-cloud-login/ws',
    'wss://glue.example.test/api/authorization/v1/google-cloud-login/ws?ticket=leak',
    'wss://glue.example.test/ws/orders/123',
    '/api/authorization/v1/google-cloud-login/ws?ticket=leak',
  ]) {
    assert.equal(resolveGoogleCloudLoginWsUrl(badWsUrl, sampleSession.credential_url), null, `should reject ${badWsUrl}`)
  }

  // Sec-WebSocket-Protocol subprotocol formatting
  assert.deepEqual(
    buildGoogleCloudLoginWsProtocols(GOOGLE_CLOUD_LOGIN_WS_PROTOCOL, 'tkt_1234567890abcdef'),
    ['nt-cloud-login.v1', 'ticket.tkt_1234567890abcdef'],
  )
  assert.equal(buildGoogleCloudLoginWsProtocols('nt-cloud-login.v1', 'short'), null)
  assert.equal(buildGoogleCloudLoginWsProtocols('nt-cloud-login.v1', 'bad ticket with space'), null)
})

test('cloud login API client handles start/reconnect/cancel/capabilities and 409/429/503 graceful degradation', async () => {
  const calls: Array<{ url: string; method: string; auth: string }> = []
  const mockFetch = (async (input: string | URL | Request, init?: RequestInit) => {
    const url = String(input)
    const headers = (init?.headers ?? {}) as Record<string, string>
    calls.push({ url, method: init?.method || 'GET', auth: headers.Authorization || '' })

    if (url.endsWith('/capabilities')) {
      return new Response(
        JSON.stringify({
          ok: true,
          available: true,
          timeout_sec: 180,
          active: false,
          attempt_no: 0,
          max_attempts: 3,
        }),
        { status: 200, headers: { 'Content-Type': 'application/json' } },
      )
    }
    if (url.endsWith('/start')) {
      return new Response(
        JSON.stringify({
          ws_url: 'wss://glue.example.test/api/authorization/v1/google-cloud-login/ws',
          ws_protocol: 'nt-cloud-login.v1',
          ws_ticket: 'ticket_start_abcdef123456',
          expires_at: '2026-12-30T16:03:00Z',
          timeout_sec: 180,
          attempt_no: 1,
          max_attempts: 3,
        }),
        { status: 200, headers: { 'Content-Type': 'application/json' } },
      )
    }
    if (url.endsWith('/reconnect')) {
      return new Response(
        JSON.stringify({
          ws_url: '/api/authorization/v1/google-cloud-login/ws',
          ws_protocol: 'nt-cloud-login.v1',
          ws_ticket: 'ticket_reconn_abcdef123456',
          expires_at: 1798646580000,
          timeout_sec: 180,
        }),
        { status: 200, headers: { 'Content-Type': 'application/json' } },
      )
    }
    if (url.endsWith('/cancel')) {
      return new Response(JSON.stringify({ ok: true, status: 'cancelled' }), {
        status: 200,
        headers: { 'Content-Type': 'application/json' },
      })
    }
    return new Response('{}', { status: 404 })
  }) as typeof fetch

  const caps = await fetchGoogleCloudLoginCapabilities(sampleSession, { fetchImpl: mockFetch })
  assert.equal(caps.available, true)
  assert.equal(caps.timeout_sec, 180)

  const started = await startGoogleCloudLogin(sampleSession, { fetchImpl: mockFetch })
  assert.equal(started.ws_url, 'wss://glue.example.test/api/authorization/v1/google-cloud-login/ws')
  assert.equal(started.ws_protocol, 'nt-cloud-login.v1')
  assert.equal(started.ws_ticket, 'ticket_start_abcdef123456')
  assert.equal(started.attempt_no, 1)
  assert.equal(started.max_attempts, 3)

  const reconnected = await reconnectGoogleCloudLogin(sampleSession, { fetchImpl: mockFetch })
  assert.equal(reconnected.ws_url, 'wss://glue.example.test/api/authorization/v1/google-cloud-login/ws')
  assert.equal(reconnected.ws_ticket, 'ticket_reconn_abcdef123456')

  const cancelled = await cancelGoogleCloudLogin(sampleSession, { fetchImpl: mockFetch })
  assert.deepEqual(cancelled, { ok: true, status: 'cancelled' })

  assert.equal(calls.length, 4)
  for (const call of calls) {
    assert.equal(call.auth, `Bearer ${sampleSession.session_token}`)
  }

  // 409 / 429 / 503 degradation responses parse retry_after_sec & fallback_to_extension while stripping leaked hosts
  for (const tc of [
    {
      status: 409,
      body: {
        error: 'CLOUD_LOGIN_ALREADY_ACTIVE',
        message: 'Busy on node-01 upstream.eu.cc',
        retry_after_sec: 30,
        fallback_to_extension: true,
      },
      expectMessage: '',
    },
    {
      status: 429,
      body: {
        error: 'CLOUD_LOGIN_COOLDOWN',
        message: 'Please wait a moment before retrying',
        retry_after_sec: 15,
        fallback_to_extension: true,
      },
      expectMessage: 'Please wait a moment before retrying',
    },
    {
      status: 503,
      body: {
        error: 'CLOUD_NODE_OFFLINE',
        message: 'https://internal.example/fail',
        retry_after_sec: 0,
        fallback_to_extension: true,
      },
      expectMessage: '',
    },
  ]) {
    await assert.rejects(
      () =>
        startGoogleCloudLogin(sampleSession, {
          fetchImpl: (async () =>
            new Response(JSON.stringify(tc.body), {
              status: tc.status,
              headers: { 'Content-Type': 'application/json' },
            })) as typeof fetch,
        }),
      (err: unknown) => {
        assert.ok(err instanceof GoogleCloudLoginHttpError)
        assert.equal(err.status, tc.status)
        assert.equal(err.errorCode, tc.body.error)
        assert.equal(err.retryAfterSec, tc.body.retry_after_sec)
        assert.equal(err.fallbackToExtension, true)
        assert.equal(err.serverMessage, tc.expectMessage)
        return true
      },
    )
  }
})

test('coordinate mapping handles fit-to-screen and 1.6x zoomed canvas rects with boundary clamp and 45ms throttle', () => {
  // Fit-to-screen 640x400 rendering a 1280x800 remote canvas
  assert.deepEqual(
    mapClientPointToCanvasCoords(420, 250, { left: 100, top: 50, width: 640, height: 400 }, 1280, 800),
    { x: 640, y: 400 },
  )

  // 1.6x zoomed/panned mobile canvas rect (390px viewport zoomed to 624x390 shifted left/up)
  assert.deepEqual(
    mapClientPointToCanvasCoords(195, 220, { left: -117, top: 25, width: 624, height: 390 }, 1280, 800),
    { x: 640, y: 400 },
  )

  // Out-of-bounds points clamp inside [0, width-1] x [0, height-1]
  assert.deepEqual(
    mapClientPointToCanvasCoords(-50, 9999, { left: 0, top: 0, width: 390, height: 244 }, 1280, 800),
    { x: 0, y: 799 },
  )
  assert.equal(mapClientPointToCanvasCoords(10, 10, { left: 0, top: 0, width: 0, height: 100 }, 1280, 800), null)

  // Mouse move throttle gate enforces >= 45ms interval
  let now = 1000
  const gate = createThrottleGate(GOOGLE_CLOUD_LOGIN_MOUSE_MOVE_THROTTLE_MS, () => now)
  assert.equal(gate.allow(), true)
  now += 20
  assert.equal(gate.allow(), false)
  now += 24
  assert.equal(gate.allow(), false)
  now += 1
  assert.equal(gate.allow(), true)

  // Keyboard modifier bitmask Alt=1, Ctrl=2, Meta=4, Shift=8
  assert.equal(encodeKeyboardModifiers({}), 0)
  assert.equal(encodeKeyboardModifiers({ altKey: true }), 1)
  assert.equal(encodeKeyboardModifiers({ ctrlKey: true, shiftKey: true }), 10)
  assert.equal(encodeKeyboardModifiers({ altKey: true, ctrlKey: true, metaKey: true, shiftKey: true }), 15)

  // Text payload sanitization enforces 512 UTF-8 bytes & rejects NUL
  assert.equal(sanitizeCloudLoginTextPayload('user@gmail.com'), 'user@gmail.com')
  assert.equal(sanitizeCloudLoginTextPayload(''), null)
  assert.equal(sanitizeCloudLoginTextPayload('abc\x00def'), null)
  assert.equal(sanitizeCloudLoginTextPayload('a'.repeat(512)), 'a'.repeat(512))
  assert.equal(sanitizeCloudLoginTextPayload('a'.repeat(513)), null)
  assert.equal(sanitizeCloudLoginTextPayload('密'.repeat(171)), null) // 513 UTF-8 bytes
})

test('dual-mode resolution, stage guards, and server/client frame white-label parsing', () => {
  // Default preferred cloud_login when available
  assert.deepEqual(
    resolveGeminiPreferredAuthMode({ cloud_login_available: true, preferred_auth_mode: 'cloud_login' }),
    { cloudLoginAvailable: true, defaultMode: 'cloud_login', showCloudLoginPrimary: true },
  )
  assert.deepEqual(
    resolveGeminiPreferredAuthMode({ cloud_login_available: true }),
    { cloudLoginAvailable: true, defaultMode: 'cloud_login', showCloudLoginPrimary: true },
  )
  // Respects explicit extension preference even when cloud_login is available
  assert.deepEqual(
    resolveGeminiPreferredAuthMode({ cloud_login_available: true, preferred_auth_mode: 'extension' }),
    { cloudLoginAvailable: true, defaultMode: 'extension', showCloudLoginPrimary: false },
  )
  // Smooth fallback to extension when unavailable or omitted
  assert.deepEqual(
    resolveGeminiPreferredAuthMode({ cloud_login_available: false, preferred_auth_mode: 'cloud_login' }),
    { cloudLoginAvailable: false, defaultMode: 'extension', showCloudLoginPrimary: false },
  )
  assert.deepEqual(resolveGeminiPreferredAuthMode(null), {
    cloudLoginAvailable: false,
    defaultMode: 'extension',
    showCloudLoginPrimary: false,
  })

  // awaiting_cloud_login & cloud_login_timeout stage support
  assert.equal(canSubmitAuthorizationStage('awaiting_cloud_login'), true)
  assert.equal(canSubmitAuthorizationStage('cloud_login_timeout'), true)
  assert.deepEqual(resolveFulfillmentStageNotice('awaiting_cloud_login'), {
    stage: 'awaiting_cloud_login',
    tone: 'info',
    messageKey: 'subscriptionAuthorization.stageNotices.awaiting_cloud_login',
  })
  assert.deepEqual(resolveFulfillmentStageNotice('cloud_login_timeout'), {
    stage: 'cloud_login_timeout',
    tone: 'warning',
    messageKey: 'subscriptionAuthorization.stageNotices.cloud_login_timeout',
  })
  assert.equal(
    resolveFulfillmentActionMessageKey('complete_cloud_login'),
    'subscriptionAuthorization.actions.complete_cloud_login',
  )
  for (const stage of ['awaiting_cloud_login', 'cloud_login_timeout'] as const) {
    assert.deepEqual(
      deriveSubscriptionProgressSteps('paid', true, {
        stage,
        authorization_submitted: false,
        next_action: 'complete_cloud_login',
        terminal: false,
      }).map(s => `${s.key}:${s.state}`),
      ['paid:done', 'authorize:active', 'checkout:pending', 'verified:pending'],
    )
    assert.equal(
      shouldPollFulfillmentOrder('paid', {
        stage,
        authorization_submitted: false,
        next_action: 'complete_cloud_login',
        terminal: false,
      }),
      true,
    )
  }

  // White-label message sanitizer strips upstream domains, URLs, IPs, and node IDs
  assert.equal(sanitizeCloudLoginMessage('Waiting for 2FA approval'), 'Waiting for 2FA approval')
  assert.equal(sanitizeCloudLoginMessage('Failed on https://upstream.example/ws'), '')
  assert.equal(sanitizeCloudLoginMessage('Timeout on hk-node-01'), '')
  assert.equal(sanitizeCloudLoginMessage('Error from 192.168.1.10'), '')

  // Server frame validation
  assert.deepEqual(
    parseGoogleCloudLoginServerFrame(
      JSON.stringify({ type: 'frame', data: 'AAAA', width: 1280, height: 800 }),
    ),
    { type: 'frame', data: 'AAAA', width: 1280, height: 800 },
  )
  assert.equal(
    parseGoogleCloudLoginServerFrame(
      JSON.stringify({ type: 'frame', data: 'not!valid!base64', width: 1280, height: 800 }),
    ),
    null,
  )
  assert.equal(
    parseGoogleCloudLoginServerFrame(JSON.stringify({ type: 'unknown_frame', foo: 1 })),
    null,
  )

  // Client frame serializer enforces bounds
  assert.equal(
    serializeGoogleCloudLoginClientFrame({ type: 'wheel', x: 500, y: 300, deltaX: 0, deltaY: 9999 }),
    JSON.stringify({ type: 'wheel', x: 500, y: 300, deltaX: 0, deltaY: 2000 }),
  )
  assert.equal(
    serializeGoogleCloudLoginClientFrame({ type: 'text', text: 'x'.repeat(600) }),
    null,
  )
})

test('WS controller authenticates via Sec-WebSocket-Protocol, sends 20s ping, handles reconnects & visibilitychange resume', async () => {
  const sockets: MockCloudWebSocket[] = []
  let now = Date.parse('2026-12-30T12:00:00Z')
  let reconnectCalls = 0
  let resumeResult = { done: false, stillAwaiting: true, email: '' }
  let doneEmail = ''
  const states: string[] = []

  const controller = createGeminiCloudLoginController({
    wsUrl: 'wss://glue.example.test/api/authorization/v1/google-cloud-login/ws',
    wsProtocol: 'nt-cloud-login.v1',
    wsTicket: 'ticket_initial_12345678',
    expiresAt: '2026-12-30T12:03:00Z',
    pingIntervalMs: 30,
    reconnectBackoffBaseMs: 15,
    mouseMoveThrottleMs: 45,
    nowFn: () => now,
    webSocketFactory: (url, protocols) => {
      const sock = new MockCloudWebSocket(url, protocols)
      sockets.push(sock)
      return sock
    },
    reconnectSession: async () => {
      reconnectCalls += 1
      return {
        ws_url: 'wss://glue.example.test/api/authorization/v1/google-cloud-login/ws',
        ws_protocol: 'nt-cloud-login.v1',
        ws_ticket: `ticket_reconn_${reconnectCalls}_12345678`,
        expires_at: '2026-12-30T12:03:00Z',
        timeout_sec: 180,
      }
    },
    checkResumeStatus: async () => resumeResult,
    onStateChange: (st) => { states.push(st) },
    onLoginDone: ({ email }) => { doneEmail = email },
  })

  // 1. Handshake passes subprotocols [ws_protocol, "ticket." + ws_ticket] with zero query params
  controller.start()
  assert.equal(sockets.length, 1)
  assert.equal(sockets[0].url, 'wss://glue.example.test/api/authorization/v1/google-cloud-login/ws')
  assert.deepEqual(sockets[0].protocols, ['nt-cloud-login.v1', 'ticket.ticket_initial_12345678'])
  sockets[0].emitOpen()
  assert.equal(controller.getState(), 'connected')

  // 2. Periodic ping frame fires on interval
  assert.equal(GOOGLE_CLOUD_LOGIN_PING_INTERVAL_MS, 20_000)
  await new Promise(r => setTimeout(r, 75))
  const pings = sockets[0].sent
    .map(raw => JSON.parse(raw))
    .filter(msg => msg.type === 'ping')
  assert.ok(pings.length >= 1, 'expected periodic ping frames')

  // 3. Mouse move is throttled >= 45ms and text frame is delivered cleanly
  assert.equal(controller.sendMouse('move', 100, 120), true)
  now += 20
  assert.equal(controller.sendMouse('move', 110, 130), false)
  now += 30
  assert.equal(controller.sendMouse('move', 120, 140), true)
  assert.equal(controller.sendText('secret-password'), true)
  const sentTypes = sockets[0].sent.map(raw => JSON.parse(raw))
  assert.equal(sentTypes.filter(m => m.type === 'mouse' && m.action === 'move').length, 2)
  assert.deepEqual(sentTypes.find(m => m.type === 'text'), { type: 'text', text: 'secret-password' })

  // 4. Visibility resume when socket is still open sends refresh frame
  await controller.handleVisibilityResume()
  assert.ok(sockets[0].sent.some(raw => JSON.parse(raw).type === 'refresh'))

  // 5. Abnormal drop triggers auto-reconnect and sends refresh on open
  sockets[0].emitDrop(1006, 'network_drop')
  await new Promise(r => setTimeout(r, 40))
  assert.equal(reconnectCalls, 1)
  assert.equal(sockets.length, 2)
  assert.deepEqual(sockets[1].protocols, ['nt-cloud-login.v1', 'ticket.ticket_reconn_1_12345678'])
  sockets[1].emitOpen()
  assert.ok(sockets[1].sent.some(raw => JSON.parse(raw).type === 'refresh'))

  // 6. Visibility resume while disconnected calls /reconnect + refresh
  sockets[1].readyState = 3
  await controller.handleVisibilityResume()
  assert.equal(reconnectCalls, 2)
  assert.equal(sockets.length, 3)
  sockets[2].emitOpen()
  assert.ok(sockets[2].sent.some(raw => JSON.parse(raw).type === 'refresh'))

  // 7. Visibility resume after completing 2FA in background app immediately closes and fires onLoginDone
  resumeResult = { done: true, stillAwaiting: false, email: 'u***@gmail.com' }
  await controller.handleVisibilityResume()
  assert.equal(controller.getState(), 'done')
  assert.equal(doneEmail, 'u***@gmail.com')
  assert.equal(sockets[2].closed, true)
  assert.ok(states.includes('reconnecting'))

  controller.destroy()
})

test('WS controller caps auto-reconnect at 3 attempts before entering disconnected_failed', async () => {
  const sockets: MockCloudWebSocket[] = []
  let reconnectAttempts = 0

  const controller = createGeminiCloudLoginController({
    wsUrl: 'wss://glue.example.test/api/authorization/v1/google-cloud-login/ws',
    wsProtocol: 'nt-cloud-login.v1',
    wsTicket: 'ticket_fail_1234567890',
    expiresAt: new Date(Date.now() + 180_000).toISOString(),
    reconnectBackoffBaseMs: 10,
    webSocketFactory: (url, protocols) => {
      const sock = new MockCloudWebSocket(url, protocols)
      sockets.push(sock)
      return sock
    },
    reconnectSession: async () => {
      reconnectAttempts += 1
      throw new Error('temporary_unavailable')
    },
  })

  controller.start()
  sockets[0].emitDrop(1006)
  await new Promise(r => setTimeout(r, 140))
  assert.equal(reconnectAttempts, 3)
  assert.equal(controller.getState(), 'disconnected_failed')
  controller.destroy()
})

test('source-level white-label guardrails, immediate assist input clear, and tri-lingual cloud login i18n coverage', () => {
  const modalSource = readFileSync(
    resolve(import.meta.dirname, '../src/components/order/GeminiCloudLoginModal.vue'),
    'utf8',
  )
  const panelSource = readFileSync(
    resolve(import.meta.dirname, '../src/components/SubscriptionAuthorizationPanel.vue'),
    'utf8',
  )
  const utilSource = readFileSync(
    resolve(import.meta.dirname, '../src/utils/subscriptionAuthorization.ts'),
    'utf8',
  )

  // Immediate clear of local assistText on submit, and zero console/storage/upstream domain leakage
  assert.match(modalSource, /const raw = assistText\.value\s+assistText\.value = ''/)
  assert.equal(modalSource.includes('visualViewport'), true)
  assert.equal(modalSource.includes('visibilitychange'), true)
  assert.equal(modalSource.includes('touch-none'), true)
  assert.equal(modalSource.includes('overscroll-behavior: contain'), true)
  assert.equal(modalSource.includes('isComposing'), true)

  for (const [name, src] of [
    ['GeminiCloudLoginModal.vue', modalSource],
    ['SubscriptionAuthorizationPanel.vue', panelSource],
    ['subscriptionAuthorization.ts', utilSource],
  ] as const) {
    for (const forbidden of [
      'vpss',
      'localStorage',
      'sessionStorage',
      'document.cookie',
      'console.log',
      'console.error',
      'console.warn',
    ]) {
      assert.equal(src.toLowerCase().includes(forbidden.toLowerCase()), false, `${name} must not contain ${forbidden}`)
    }
    const urls = src.match(/https?:\/\/[^\s'"`<>]+/gi) ?? []
    for (const u of urls) {
      assert.equal(u, 'https://chatgpt.com/api/auth/session', `${name} must not hardcode unexpected URL: ${u}`)
    }
  }

  // Tri-lingual cloudLogin copy completeness & zero URL/upstream leakage
  const requiredCloudKeys = [
    'cardTitle',
    'recommendedBadge',
    'cardDescription',
    'privacyPromise',
    'startButton',
    'openingWindow',
    'startFailed',
    'resumeFailed',
    'guestVerifyFirst',
    'degradedBusy',
    'degradedUnavailable',
    'retryCloudLoginLater',
    'retryAfterSeconds',
    'switchExtensionNow',
    'extensionFallbackSummary',
    'switchExtensionViewButton',
    'switchBackHint',
    'switchBackButton',
    'resumeBannerTitle',
    'resumeBannerBody',
    'resumeCountdown',
    'resumeOpenButton',
    'cancelAndSwitchButton',
    'modalTitle',
    'isolatedBadge',
    'refreshFrame',
    'minimizeWindow',
    'cancelLogin',
    'cancelling',
    'statusConnecting',
    'statusReconnecting',
    'skeletonConnecting',
    'skeletonLoadingPage',
    'readyHint',
    'mobilePanHint',
    'desktopKeyboardHint',
    'zoomFocusBox',
    'zoomFitScreen',
    'canvasAriaLabel',
    'disconnectedTitle',
    'disconnectedBody',
    'reconnectButton',
    'cancelAndSwitchExtension',
    'timeoutTitle',
    'timeoutBody',
    'timeoutNotice',
    'closeToRetry',
    'assistInputLabel',
    'assistInputPlaceholder',
    'showPlainText',
    'maskPassword',
    'fillButton',
    'assistTooLong',
    'keyBackspace',
    'keyBackspaceShort',
    'keyEnter',
    'keyEnterShort',
    'scrollUp',
    'scrollUpShort',
    'scrollDown',
    'scrollDownShort',
  ]
  for (const locale of ['zh-CN', 'zh-TW', 'en-US']) {
    const raw = readFileSync(resolve(import.meta.dirname, `../src/i18n/locales/${locale}.json`), 'utf8')
    const data = JSON.parse(raw).subscriptionAuthorization
    for (const key of requiredCloudKeys) {
      const value = data.gemini?.cloudLogin?.[key]
      assert.ok(typeof value === 'string' && value.trim().length > 0, `${locale} missing gemini.cloudLogin.${key}`)
      assert.equal(/https?:\/\//i.test(value), false, `${locale} gemini.cloudLogin.${key} must not contain URL`)
      assert.equal(/vpss/i.test(value), false, `${locale} gemini.cloudLogin.${key} must not expose upstream brand`)
    }
    for (const stage of ['awaiting_cloud_login', 'cloud_login_timeout']) {
      assert.ok(data.stages?.[stage], `${locale} missing stages.${stage}`)
      assert.ok(data.stageNotices?.[stage], `${locale} missing stageNotices.${stage}`)
    }
    for (const action of ['awaiting_cloud_login', 'complete_cloud_login', 'retry_cloud_login']) {
      assert.ok(data.actions?.[action], `${locale} missing actions.${action}`)
    }
  }
})
