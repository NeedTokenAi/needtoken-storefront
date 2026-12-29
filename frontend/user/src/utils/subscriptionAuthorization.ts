export interface SubscriptionSession {
  authorization_id: string
  session_token: string
  credential_url: string
  expires_at: string
  execution_scope: 'inspection_only'
  consent_ref: string
}

export const MAX_CREDENTIAL_BYTES = 64 * 1024
export const MAX_GOOGLE_COOKIE_JSON_BYTES = 256 * 1024
export const GOOGLE_SESSION_POLL_INTERVAL_MS = 2500
export const GOOGLE_EXTENSION_PAGE_SOURCE = 'gp-platform-page'
export const GOOGLE_EXTENSION_EXT_SOURCE = 'gp-platform-ext'
export const GOOGLE_EXTENSION_PING_TYPE = 'GP_EXT_PING'
export const GOOGLE_EXTENSION_READY_TYPE = 'GP_EXT_READY'
export const GOOGLE_EXTENSION_PING_TIMEOUT_MS = 1500

const GEMINI_PLAN_TIERS = new Set(['plus', 'pro', 'ultra', 'ultra-5x', 'ultra-20x'])

const utf8Encoder = new TextEncoder()

function utf8ByteLength(value: string): number {
  return utf8Encoder.encode(value).byteLength
}

function isPlainRecord(value: unknown): value is Record<string, unknown> {
  return Boolean(value) && typeof value === 'object' && !Array.isArray(value)
}

export function isGrokAuthorizationPlatform(platform?: string | null): boolean {
  return platform === 'xai'
}

export function isGeminiAuthorizationPlatform(
  info?: string | { platform?: string | null; authorization_mode?: string | null } | null,
): boolean {
  if (typeof info === 'string') return info === 'gemini'
  if (!info) return false
  return info.platform === 'gemini' || info.authorization_mode === 'google_session_slot'
}

export function isAllowedGeminiPlan(plan?: string | null, period?: string | null): boolean {
  const normalizedPlan = String(plan || '').trim()
  const normalizedPeriod = String(period || '').trim()
  if (!normalizedPlan) return false
  if (normalizedPlan === 'upgrade-annual' || normalizedPlan === 'upgrade-ultra') {
    return !normalizedPeriod || normalizedPeriod === 'month' || normalizedPeriod === 'year'
  }
  if (normalizedPlan.endsWith('-monthly')) {
    if (normalizedPeriod && normalizedPeriod !== 'month') return false
    return GEMINI_PLAN_TIERS.has(normalizedPlan.slice(0, -'-monthly'.length))
  }
  if (normalizedPlan.endsWith('-yearly')) {
    if (normalizedPeriod && normalizedPeriod !== 'year' && normalizedPeriod !== 'month') return false
    return GEMINI_PLAN_TIERS.has(normalizedPlan.slice(0, -'-yearly'.length))
  }
  if (normalizedPlan.endsWith('-annual')) {
    if (normalizedPeriod && normalizedPeriod !== 'year' && normalizedPeriod !== 'month') return false
    return GEMINI_PLAN_TIERS.has(normalizedPlan.slice(0, -'-annual'.length))
  }
  return false
}

// Caller credentials remain in component memory and go only to the endpoint
// supplied by the authenticated order service, never to the storefront API.
export function validateSubscriptionSession(value: unknown, now = Date.now()): SubscriptionSession | null {
  if (!value || typeof value !== 'object') return null
  const session = value as Record<string, unknown>
  if (session.execution_scope !== 'inspection_only' || typeof session.authorization_id !== 'string' ||
      typeof session.session_token !== 'string' || !/^[A-Za-z0-9_-]{43}$/.test(session.session_token) ||
      typeof session.credential_url !== 'string' || typeof session.expires_at !== 'string' ||
      session.consent_ref !== session.authorization_id) return null
  try {
    const endpoint = new URL(session.credential_url)
    const expires = Date.parse(session.expires_at)
    if (endpoint.protocol !== 'https:' || !endpoint.hostname || endpoint.username || endpoint.password ||
        endpoint.pathname !== '/api/authorization/v1/credential' || endpoint.search || endpoint.hash ||
        !Number.isFinite(expires) || expires <= now || expires > now + 30 * 60 * 1000) return null
  } catch { return null }
  return session as unknown as SubscriptionSession
}

export type CredentialValidationResult =
  | { ok: true; credential: string }
  | { ok: false; reason: 'too_large' | 'invalid'; errorKey: string }

function validateOpenAICredential(trimmed: string): CredentialValidationResult {
  const invalid: CredentialValidationResult = {
    ok: false,
    reason: 'invalid',
    errorKey: 'subscriptionAuthorization.invalidCredential',
  }
  if (trimmed.startsWith('{')) {
    let parsed: unknown
    try {
      parsed = JSON.parse(trimmed)
    } catch {
      return invalid
    }
    if (!isPlainRecord(parsed) || typeof parsed.accessToken !== 'string') return invalid
    const token = parsed.accessToken.trim()
    if (token.length < 8 || /[\s\x00]/.test(token)) return invalid
    return { ok: true, credential: trimmed }
  }
  if (trimmed.startsWith('[') || trimmed.length < 8 || /[\s\x00]/.test(trimmed)) return invalid
  return { ok: true, credential: trimmed }
}

function validateGrokCredential(trimmed: string): CredentialValidationResult {
  const invalid: CredentialValidationResult = {
    ok: false,
    reason: 'invalid',
    errorKey: 'subscriptionAuthorization.grok.invalidCredential',
  }
  if (trimmed.startsWith('{')) {
    let parsed: unknown
    try {
      parsed = JSON.parse(trimmed)
    } catch {
      return invalid
    }
    if (!isPlainRecord(parsed)) return invalid
    let hasValidField = false
    for (const key of ['sso', 'sso-rw'] as const) {
      if (!(key in parsed) || parsed[key] === undefined || parsed[key] === null || parsed[key] === '') continue
      if (typeof parsed[key] !== 'string') return invalid
      const val = (parsed[key] as string).trim()
      if (val.length < 8 || /[\s\x00]/.test(val)) return invalid
      hasValidField = true
    }
    if ('cookieHeader' in parsed && parsed.cookieHeader !== undefined && parsed.cookieHeader !== null && parsed.cookieHeader !== '') {
      if (typeof parsed.cookieHeader !== 'string') return invalid
      const cookie = parsed.cookieHeader.trim()
      if (cookie.length < 8 || /[\r\n\x00]/.test(cookie)) return invalid
      hasValidField = true
    }
    return hasValidField ? { ok: true, credential: trimmed } : invalid
  }
  if (trimmed.startsWith('[') || trimmed.length < 8 || /[\s\x00]/.test(trimmed)) return invalid
  return { ok: true, credential: trimmed }
}

export function validatePlatformCredential(input: string, platform = 'openai'): CredentialValidationResult {
  const invalidKey = isGrokAuthorizationPlatform(platform)
    ? 'subscriptionAuthorization.grok.invalidCredential'
    : 'subscriptionAuthorization.invalidCredential'
  if (typeof input !== 'string') return { ok: false, reason: 'invalid', errorKey: invalidKey }
  const trimmed = input.trim()
  if (!trimmed || trimmed.includes('\x00')) return { ok: false, reason: 'invalid', errorKey: invalidKey }
  if (trimmed.length > MAX_CREDENTIAL_BYTES || utf8ByteLength(trimmed) > MAX_CREDENTIAL_BYTES) {
    return { ok: false, reason: 'too_large', errorKey: 'subscriptionAuthorization.credentialTooLarge' }
  }
  if (platform === 'openai') return validateOpenAICredential(trimmed)
  if (platform === 'xai') return validateGrokCredential(trimmed)
  return { ok: false, reason: 'invalid', errorKey: invalidKey }
}

export function extractPlatformCredential(input: string, platform = 'openai'): string | null {
  const result = validatePlatformCredential(input, platform)
  return result.ok ? result.credential : null
}

export interface GoogleSessionEndpoints {
  origin: string
  slotUrl: string
  statusUrl: string
  cookiesUrl: string
}

export interface GoogleSessionSlot {
  session_id: string
  session_token: string
  expires_at: string
  has_session: boolean
  extension_download_url: string
}

export interface GoogleSessionStatus {
  session_id: string
  has_session: boolean
  expired: boolean
  expires_at: string
  email_masked: string
}

export type GoogleCookieValidationResult =
  | { ok: true; cookies: Record<string, unknown>[]; rawJson: string }
  | { ok: false; reason: 'too_large' | 'invalid'; errorKey: string }

export class GoogleSessionHttpError extends Error {
  readonly status: number
  constructor(status: number, message = 'google_session_request_failed') {
    super(message)
    this.name = 'GoogleSessionHttpError'
    this.status = status
  }
}

export function resolveGoogleSessionEndpoints(credentialUrl: string): GoogleSessionEndpoints | null {
  try {
    const endpoint = new URL(credentialUrl)
    if (
      endpoint.protocol !== 'https:' ||
      !endpoint.hostname ||
      endpoint.username ||
      endpoint.password ||
      endpoint.pathname !== '/api/authorization/v1/credential' ||
      endpoint.search ||
      endpoint.hash
    ) {
      return null
    }
    const origin = endpoint.origin
    return {
      origin,
      slotUrl: `${origin}/api/authorization/v1/google-session/slot`,
      statusUrl: `${origin}/api/authorization/v1/google-session/status`,
      cookiesUrl: `${origin}/api/authorization/v1/google-session/cookies`,
    }
  } catch {
    return null
  }
}

export function sanitizeExtensionDownloadUrl(raw: unknown): string {
  if (typeof raw !== 'string') return ''
  const trimmed = raw.trim()
  if (!trimmed) return ''
  try {
    const parsed = new URL(trimmed)
    if (parsed.protocol !== 'https:' || !parsed.hostname || parsed.username || parsed.password) {
      return ''
    }
    return parsed.toString()
  } catch {
    return ''
  }
}

function isOpaqueSlotToken(value: unknown): value is string {
  if (typeof value !== 'string') return false
  const trimmed = value.trim()
  return trimmed.length > 0 && trimmed === value && !/[\s\x00]/.test(trimmed)
}

export function validateGoogleSessionSlot(value: unknown): GoogleSessionSlot | null {
  if (!isPlainRecord(value) || value.ok !== true) return null
  if (!isOpaqueSlotToken(value.session_id) || !isOpaqueSlotToken(value.session_token)) return null
  if (typeof value.expires_at !== 'string' || !Number.isFinite(Date.parse(value.expires_at))) return null
  return {
    session_id: value.session_id,
    session_token: value.session_token,
    expires_at: value.expires_at,
    has_session: value.has_session === true,
    extension_download_url: sanitizeExtensionDownloadUrl(value.extension_download_url),
  }
}

export function validateGoogleSessionStatus(value: unknown): GoogleSessionStatus | null {
  if (!isPlainRecord(value) || value.ok !== true) return null
  return {
    session_id: typeof value.session_id === 'string' ? value.session_id : '',
    has_session: value.has_session === true,
    expired: value.expired === true,
    expires_at: typeof value.expires_at === 'string' ? value.expires_at : '',
    email_masked: typeof value.email_masked === 'string' ? value.email_masked.trim() : '',
  }
}

export function validateGoogleCookieJson(input: string): GoogleCookieValidationResult {
  const invalid: GoogleCookieValidationResult = {
    ok: false,
    reason: 'invalid',
    errorKey: 'subscriptionAuthorization.gemini.invalidCookieJson',
  }
  if (typeof input !== 'string') return invalid
  const trimmed = input.trim()
  if (!trimmed || trimmed.includes('\x00')) return invalid
  if (trimmed.length > MAX_GOOGLE_COOKIE_JSON_BYTES || utf8ByteLength(trimmed) > MAX_GOOGLE_COOKIE_JSON_BYTES) {
    return {
      ok: false,
      reason: 'too_large',
      errorKey: 'subscriptionAuthorization.gemini.cookieTooLarge',
    }
  }
  let parsed: unknown
  try {
    parsed = JSON.parse(trimmed)
  } catch {
    return invalid
  }
  if (!Array.isArray(parsed) || parsed.length === 0) return invalid
  const cookies: Record<string, unknown>[] = []
  for (const item of parsed) {
    if (!isPlainRecord(item)) return invalid
    if (typeof item.name !== 'string' || !item.name.trim() || typeof item.value !== 'string') {
      return invalid
    }
    cookies.push(item)
  }
  return { ok: true, cookies, rawJson: trimmed }
}

export function validateGoogleCookiesSubmitResponse(value: unknown, expectedSessionId: string): boolean {
  if (!isPlainRecord(value)) return false
  return value.ok === true && value.has_session === true && value.session_id === expectedSessionId
}

export async function requestGoogleSessionSlot(
  session: SubscriptionSession,
  options: { forceNew?: boolean; fetchImpl?: typeof fetch; signal?: AbortSignal } = {},
): Promise<GoogleSessionSlot> {
  const endpoints = resolveGoogleSessionEndpoints(session.credential_url)
  if (!endpoints) throw new Error('invalid_google_session_endpoint')
  const fetchFn = options.fetchImpl ?? fetch
  const response = await fetchFn(endpoints.slotUrl, {
    method: 'POST',
    credentials: 'omit',
    redirect: 'error',
    referrerPolicy: 'no-referrer',
    signal: options.signal,
    headers: {
      'Content-Type': 'application/json',
      Accept: 'application/json',
      Authorization: `Bearer ${session.session_token}`,
    },
    body: JSON.stringify({ force_new: options.forceNew === true }),
  })
  if (!response.ok) {
    throw new GoogleSessionHttpError(response.status, 'google_session_slot_http_error')
  }
  const parsed = validateGoogleSessionSlot(await response.json())
  if (!parsed) throw new Error('invalid_google_session_slot')
  return parsed
}

export async function fetchGoogleSessionStatus(
  session: SubscriptionSession,
  options: { fetchImpl?: typeof fetch; signal?: AbortSignal } = {},
): Promise<GoogleSessionStatus> {
  const endpoints = resolveGoogleSessionEndpoints(session.credential_url)
  if (!endpoints) throw new Error('invalid_google_session_endpoint')
  const fetchFn = options.fetchImpl ?? fetch
  const response = await fetchFn(endpoints.statusUrl, {
    method: 'GET',
    credentials: 'omit',
    redirect: 'error',
    referrerPolicy: 'no-referrer',
    signal: options.signal,
    headers: {
      Accept: 'application/json',
      Authorization: `Bearer ${session.session_token}`,
    },
  })
  if (!response.ok) {
    throw new GoogleSessionHttpError(response.status, 'google_session_status_http_error')
  }
  const parsed = validateGoogleSessionStatus(await response.json())
  if (!parsed) throw new Error('invalid_google_session_status')
  return parsed
}

export async function submitGoogleSessionCookies(
  session: SubscriptionSession,
  sessionId: string,
  cookies: Record<string, unknown>[],
  options: { fetchImpl?: typeof fetch; signal?: AbortSignal } = {},
): Promise<{ ok: true; has_session: true; session_id: string }> {
  const endpoints = resolveGoogleSessionEndpoints(session.credential_url)
  if (!endpoints) throw new Error('invalid_google_session_endpoint')
  const fetchFn = options.fetchImpl ?? fetch
  const response = await fetchFn(endpoints.cookiesUrl, {
    method: 'POST',
    credentials: 'omit',
    redirect: 'error',
    referrerPolicy: 'no-referrer',
    signal: options.signal,
    headers: {
      'Content-Type': 'application/json',
      Accept: 'application/json',
      Authorization: `Bearer ${session.session_token}`,
    },
    body: JSON.stringify({ session_id: sessionId, cookies }),
  })
  if (!response.ok) {
    throw new GoogleSessionHttpError(response.status, 'google_session_cookies_http_error')
  }
  const body = await response.json()
  if (!validateGoogleCookiesSubmitResponse(body, sessionId)) {
    throw new Error('google_session_cookies_unverified')
  }
  return { ok: true, has_session: true, session_id: sessionId }
}

export interface HistoryWindowLike {
  location: { href: string }
  history: {
    state: unknown
    replaceState: (data: unknown, unused: string, url?: string | URL | null) => void
  }
}

export function syncGoogleSessionUrlParams(
  slot: { session_id: string; session_token: string } | null,
  win: HistoryWindowLike | undefined = typeof window !== 'undefined' ? window : undefined,
): string | null {
  if (!win?.location?.href || !win?.history?.replaceState) return null
  try {
    const current = new URL(win.location.href)
    const next = new URL(win.location.href)
    if (slot) {
      next.searchParams.set('s', slot.session_id)
      next.searchParams.set('t', slot.session_token)
    } else {
      next.searchParams.delete('s')
      next.searchParams.delete('t')
    }
    const currentRel = `${current.pathname}${current.search}${current.hash}`
    const nextRel = `${next.pathname}${next.search}${next.hash}`
    if (nextRel !== currentRel) {
      win.history.replaceState(win.history.state, '', nextRel)
    }
    return nextRel
  } catch {
    return null
  }
}

export interface ExtensionMessageWindowLike {
  location?: { origin?: string }
  addEventListener: (type: 'message', listener: (event: MessageEvent) => void) => void
  removeEventListener: (type: 'message', listener: (event: MessageEvent) => void) => void
  postMessage: (message: unknown, targetOrigin: string) => void
}

export interface GoogleExtensionInfo {
  installed: true
  name?: string
  version?: string
  autoMatch?: boolean
}

export interface GoogleExtensionMessageMatchOptions {
  expectedOrigin?: string | null
  pendingRequestIds?: ReadonlySet<string> | ReadonlyMap<string, unknown> | string | null
}

export interface GoogleExtensionDetectorOptions {
  timeoutMs?: number
}

let googleExtensionRequestSeq = 0

function normalizeMessageOrigin(raw: unknown): string | null {
  if (typeof raw !== 'string') return null
  const trimmed = raw.trim()
  if (!trimmed || trimmed === 'null') return null
  try {
    const parsed = new URL(trimmed)
    return parsed.origin && parsed.origin !== 'null' ? parsed.origin : null
  } catch {
    return null
  }
}

function readWindowLocationOrigin(win: unknown): unknown {
  if (!win || typeof win !== 'object') return undefined
  try {
    const loc = (win as ExtensionMessageWindowLike).location
    return loc && typeof loc === 'object' ? loc.origin : undefined
  } catch {
    return undefined
  }
}

export function resolveExtensionPostMessageTargetOrigin(
  win?: { location?: { origin?: string } },
): string {
  return normalizeMessageOrigin(win?.location?.origin) ?? '*'
}

export function createGoogleExtensionRequestId(): string {
  googleExtensionRequestSeq += 1
  const randomPart = typeof globalThis.crypto?.randomUUID === 'function'
    ? globalThis.crypto.randomUUID().replace(/-/g, '').slice(0, 12)
    : Math.random().toString(36).slice(2, 10)
  return `req_${Date.now()}_${googleExtensionRequestSeq}_${randomPart}`
}

function matchesPendingRequestId(
  requestId: unknown,
  pendingRequestIds?: ReadonlySet<string> | ReadonlyMap<string, unknown> | string | null,
): boolean {
  if (typeof requestId !== 'string' || !requestId) return false
  if (typeof pendingRequestIds === 'string') return requestId === pendingRequestIds
  if (pendingRequestIds && typeof pendingRequestIds.has === 'function') {
    return pendingRequestIds.has(requestId)
  }
  return false
}

function extractGoogleExtensionInfo(data: Record<string, unknown>): GoogleExtensionInfo {
  const payload = isPlainRecord(data.payload) ? data.payload : null
  const rawName = typeof payload?.name === 'string' ? payload.name : typeof data.name === 'string' ? data.name : ''
  const rawVersion = typeof payload?.version === 'string' ? payload.version : typeof data.version === 'string' ? data.version : ''
  const rawAutoMatch = typeof payload?.autoMatch === 'boolean'
    ? payload.autoMatch
    : typeof data.autoMatch === 'boolean'
      ? data.autoMatch
      : undefined
  const info: GoogleExtensionInfo = { installed: true }
  const name = rawName.trim()
  const version = rawVersion.trim()
  if (name) info.name = name
  if (version) info.version = version
  if (rawAutoMatch !== undefined) info.autoMatch = rawAutoMatch
  return info
}

export function parseGoogleExtensionReadyMessage(
  event: { source?: unknown; origin?: unknown; data?: unknown },
  expectedWindow?: unknown,
  options?: GoogleExtensionMessageMatchOptions,
): GoogleExtensionInfo | null {
  if (expectedWindow !== undefined && event.source !== undefined && event.source !== expectedWindow) {
    return null
  }
  let expectedOrigin: string | null = null
  if (options?.expectedOrigin !== undefined) {
    if (options.expectedOrigin !== null) {
      expectedOrigin = normalizeMessageOrigin(options.expectedOrigin)
      if (!expectedOrigin) return null
    }
  } else {
    expectedOrigin = normalizeMessageOrigin(readWindowLocationOrigin(expectedWindow))
  }
  if (expectedOrigin !== null) {
    if (normalizeMessageOrigin(event.origin) !== expectedOrigin) {
      return null
    }
  } else if (event.origin !== undefined && normalizeMessageOrigin(event.origin) !== null) {
    return null
  }
  if (!isPlainRecord(event.data)) return null
  const data = event.data
  const source = data.source
  const payload = data.payload

  if (source === GOOGLE_EXTENSION_EXT_SOURCE) {
    if (data.type === GOOGLE_EXTENSION_READY_TYPE) {
      if (payload === false || (isPlainRecord(payload) && payload.installed === false)) {
        return null
      }
      return extractGoogleExtensionInfo(data)
    }
    if (
      matchesPendingRequestId(data.requestId, options?.pendingRequestIds) &&
      isPlainRecord(payload) &&
      payload.installed !== false
    ) {
      return extractGoogleExtensionInfo(data)
    }
    return null
  }

  const hasNoSource = source === undefined || source === null || source === ''
  if (hasNoSource && data.type === GOOGLE_EXTENSION_READY_TYPE) {
    if (payload === false || (isPlainRecord(payload) && payload.installed === false)) {
      return null
    }
    return extractGoogleExtensionInfo(data)
  }

  return null
}

export function isGoogleExtensionReadyMessage(
  event: { source?: unknown; origin?: unknown; data?: unknown },
  expectedWindow?: unknown,
  options?: GoogleExtensionMessageMatchOptions,
): boolean {
  return parseGoogleExtensionReadyMessage(event, expectedWindow, options) !== null
}

export function createGoogleExtensionDetector(
  onReady: (info: GoogleExtensionInfo) => void,
  win: ExtensionMessageWindowLike | undefined = typeof window !== 'undefined' ? window : undefined,
  options: GoogleExtensionDetectorOptions = {},
): { ping: () => string | null; stop: () => void } {
  if (!win) {
    return { ping: () => null, stop: () => {} }
  }
  const timeoutMs =
    typeof options.timeoutMs === 'number' && Number.isFinite(options.timeoutMs) && options.timeoutMs > 0
      ? options.timeoutMs
      : GOOGLE_EXTENSION_PING_TIMEOUT_MS
  let stopped = false
  const pendingRequests = new Map<string, ReturnType<typeof setTimeout>>()

  const clearPendingRequest = (requestId: unknown) => {
    if (typeof requestId !== 'string') return
    const timer = pendingRequests.get(requestId)
    if (timer !== undefined) {
      clearTimeout(timer)
      pendingRequests.delete(requestId)
    }
  }

  const clearAllPendingRequests = () => {
    for (const timer of pendingRequests.values()) {
      clearTimeout(timer)
    }
    pendingRequests.clear()
  }

  const listener = (event: MessageEvent) => {
    if (stopped) return
    const info = parseGoogleExtensionReadyMessage(event, win, { pendingRequestIds: pendingRequests })
    if (!info) return
    if (isPlainRecord(event.data)) {
      clearPendingRequest(event.data.requestId)
    }
    onReady(info)
  }
  win.addEventListener('message', listener)
  const ping = (): string | null => {
    if (stopped) return null
    const requestId = createGoogleExtensionRequestId()
    const timer = setTimeout(() => {
      pendingRequests.delete(requestId)
    }, timeoutMs)
    pendingRequests.set(requestId, timer)
    try {
      win.postMessage(
        {
          source: GOOGLE_EXTENSION_PAGE_SOURCE,
          type: GOOGLE_EXTENSION_PING_TYPE,
          requestId,
          payload: {},
        },
        resolveExtensionPostMessageTargetOrigin(win),
      )
      return requestId
    } catch {
      clearPendingRequest(requestId)
      return null
    }
  }
  const stop = () => {
    if (stopped) return
    stopped = true
    clearAllPendingRequests()
    win.removeEventListener('message', listener)
  }
  return { ping, stop }
}

export function probeGoogleExtension(
  win: ExtensionMessageWindowLike | undefined = typeof window !== 'undefined' ? window : undefined,
  timeoutMs = GOOGLE_EXTENSION_PING_TIMEOUT_MS,
): Promise<boolean> {
  if (!win) return Promise.resolve(false)
  const effectiveTimeout =
    typeof timeoutMs === 'number' && Number.isFinite(timeoutMs) && timeoutMs > 0
      ? timeoutMs
      : GOOGLE_EXTENSION_PING_TIMEOUT_MS
  return new Promise<boolean>((resolve) => {
    let settled = false
    let timer: ReturnType<typeof setTimeout> | undefined
    const finish = (detected: boolean) => {
      if (settled) return
      settled = true
      if (timer !== undefined) {
        clearTimeout(timer)
        timer = undefined
      }
      detector.stop()
      resolve(detected)
    }
    const detector = createGoogleExtensionDetector(
      () => finish(true),
      win,
      { timeoutMs: effectiveTimeout },
    )
    timer = setTimeout(() => finish(false), effectiveTimeout)
    const requestId = detector.ping()
    if (!requestId) {
      finish(false)
    }
  })
}

export function resolveGoogleExtensionPanelMode(
  extensionDownloadUrl: string,
  extensionReady: boolean,
): { mode: 'extension_ready' | 'extension_install' | 'manual_fallback'; defaultManualExpanded: boolean } {
  const safeUrl = sanitizeExtensionDownloadUrl(extensionDownloadUrl)
  if (!safeUrl) {
    return {
      mode: extensionReady ? 'extension_ready' : 'manual_fallback',
      defaultManualExpanded: true,
    }
  }
  return {
    mode: extensionReady ? 'extension_ready' : 'extension_install',
    defaultManualExpanded: false,
  }
}

export function formatRemainingCountdown(
  expiresAtIso: string,
  nowMs = Date.now(),
): { remainingMs: number; expired: boolean; formatted: string } {
  const expiresMs = Date.parse(expiresAtIso)
  if (!Number.isFinite(expiresMs)) {
    return { remainingMs: 0, expired: true, formatted: '00:00' }
  }
  const remainingMs = Math.max(0, expiresMs - nowMs)
  const totalSeconds = Math.ceil(remainingMs / 1000)
  const hours = Math.floor(totalSeconds / 3600)
  const minutes = Math.floor((totalSeconds % 3600) / 60)
  const seconds = totalSeconds % 60
  const mm = String(minutes).padStart(2, '0')
  const ss = String(seconds).padStart(2, '0')
  const formatted = hours > 0 ? `${String(hours).padStart(2, '0')}:${mm}:${ss}` : `${mm}:${ss}`
  return { remainingMs, expired: remainingMs <= 0, formatted }
}

export type SubscriptionProgressStepState = 'done' | 'active' | 'pending'

export type FulfillmentProgressStage =
  | 'awaiting_authorization'
  | 'awaiting_google_session'
  | 'google_session_expired'
  | 'queued'
  | 'processing'
  | 'executing'
  | 'awaiting_captcha'
  | 'captcha_submitted'
  | 'awaiting_3ds'
  | 'awaiting_region_confirm'
  | 'credential_expired'
  | 'payment_unknown'
  | 'manual_review'
  | 'delivered'
  | 'completed'
  | 'canceled'
  | 'refunded'
  | string

export interface FulfillmentProgress {
  stage: FulfillmentProgressStage
  authorization_submitted: boolean
  next_action: string
  updated_at?: string
  terminal: boolean
}

export interface FulfillmentStageNotice {
  stage:
    | 'credential_expired'
    | 'google_session_expired'
    | 'awaiting_google_session'
    | 'processing'
    | 'awaiting_3ds'
    | 'awaiting_region_confirm'
    | 'delivered'
    | 'payment_unknown'
    | 'manual_review'
    | 'awaiting_captcha'
    | 'captcha_submitted'
  tone: 'warning' | 'info' | 'success'
  messageKey: string
}

export function canSubmitAuthorizationStage(stage?: string | null): boolean {
  const st = String(stage || '').trim().toLowerCase()
  return !st || st === 'awaiting_authorization' || st === 'awaiting_google_session' || st === 'credential_expired' || st === 'google_session_expired'
}

export function resolveFulfillmentStageNotice(stage?: string | null): FulfillmentStageNotice | null {
  switch (String(stage || '').trim().toLowerCase()) {
    case 'awaiting_google_session':
      return { stage: 'awaiting_google_session', tone: 'info', messageKey: 'subscriptionAuthorization.stageNotices.awaiting_google_session' }
    case 'google_session_expired':
      return { stage: 'google_session_expired', tone: 'warning', messageKey: 'subscriptionAuthorization.stageNotices.google_session_expired' }
    case 'credential_expired':
      return { stage: 'credential_expired', tone: 'warning', messageKey: 'subscriptionAuthorization.stageNotices.credential_expired' }
    case 'processing':
      return { stage: 'processing', tone: 'info', messageKey: 'subscriptionAuthorization.stageNotices.processing' }
    case 'awaiting_3ds':
      return { stage: 'awaiting_3ds', tone: 'info', messageKey: 'subscriptionAuthorization.stageNotices.awaiting_3ds' }
    case 'awaiting_region_confirm':
      return { stage: 'awaiting_region_confirm', tone: 'warning', messageKey: 'subscriptionAuthorization.stageNotices.awaiting_region_confirm' }
    case 'delivered':
      return { stage: 'delivered', tone: 'success', messageKey: 'subscriptionAuthorization.stageNotices.delivered' }
    case 'payment_unknown':
      return { stage: 'payment_unknown', tone: 'warning', messageKey: 'subscriptionAuthorization.stageNotices.payment_unknown' }
    case 'manual_review':
      return { stage: 'manual_review', tone: 'warning', messageKey: 'subscriptionAuthorization.stageNotices.manual_review' }
    case 'awaiting_captcha':
      return { stage: 'awaiting_captcha', tone: 'info', messageKey: 'subscriptionAuthorization.stageNotices.awaiting_captcha' }
    case 'captcha_submitted':
      return { stage: 'captcha_submitted', tone: 'info', messageKey: 'subscriptionAuthorization.stageNotices.captcha_submitted' }
    default:
      return null
  }
}

const KNOWN_FULFILLMENT_ACTIONS = new Set([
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
])

export function resolveFulfillmentActionMessageKey(nextAction?: string | null): string | null {
  const action = String(nextAction || '').trim().toLowerCase()
  if (!action || action === 'none' || !KNOWN_FULFILLMENT_ACTIONS.has(action)) {
    return null
  }
  return `subscriptionAuthorization.actions.${action}`
}

export interface SubscriptionProgressStep {
  key: 'paid' | 'authorize' | 'checkout' | 'verified'
  state: SubscriptionProgressStepState
}

const TERMINAL_ORDER_STATUSES = new Set(['delivered', 'completed', 'canceled', 'refunded', 'expired'])

export function shouldPollFulfillmentOrder(
  orderStatus: string | undefined,
  progress?: FulfillmentProgress | null,
): boolean {
  if (progress?.terminal) return false
  const stage = String(progress?.stage || '').trim().toLowerCase()
  if (stage === 'delivered' || stage === 'completed' || stage === 'canceled' || stage === 'refunded') return false
  const st = String(orderStatus || '').trim().toLowerCase()
  if (st && TERMINAL_ORDER_STATUSES.has(st)) return false
  return true
}

export function deriveSubscriptionProgressSteps(
  orderStatus: string | undefined,
  submitted: boolean,
  progress?: FulfillmentProgress | null,
): SubscriptionProgressStep[] {
  const stage = String(progress?.stage || '').trim().toLowerCase()
  const status = String(orderStatus || '').trim().toLowerCase()
  if (stage === 'completed' || stage === 'delivered' || status === 'delivered' || status === 'completed') {
    return [
      { key: 'paid', state: 'done' },
      { key: 'authorize', state: 'done' },
      { key: 'checkout', state: 'done' },
      { key: 'verified', state: 'done' },
    ]
  }
  if (
    stage === 'processing' ||
    stage === 'executing' ||
    stage === 'awaiting_captcha' ||
    stage === 'captcha_submitted' ||
    stage === 'awaiting_3ds' ||
    stage === 'awaiting_region_confirm' ||
    stage === 'payment_unknown' ||
    stage === 'manual_review'
  ) {
    return [
      { key: 'paid', state: 'done' },
      { key: 'authorize', state: 'done' },
      { key: 'checkout', state: 'active' },
      { key: 'verified', state: 'pending' },
    ]
  }
  if (stage === 'queued' || (submitted && stage !== 'credential_expired' && stage !== 'google_session_expired')) {
    return [
      { key: 'paid', state: 'done' },
      { key: 'authorize', state: 'done' },
      { key: 'checkout', state: 'active' },
      { key: 'verified', state: 'pending' },
    ]
  }
  return [
    { key: 'paid', state: 'done' },
    { key: 'authorize', state: 'active' },
    { key: 'checkout', state: 'pending' },
    { key: 'verified', state: 'pending' },
  ]
}

interface OrderPaymentTerms {
  items?: { sku_snapshot?: { requires_online_payment?: boolean } }[]
  children?: OrderPaymentTerms[]
}

export function requiresOnlinePayment(order?: OrderPaymentTerms | null): boolean {
  return order?.items?.some(item => item.sku_snapshot?.requires_online_payment === true) === true ||
    order?.children?.some(requiresOnlinePayment) === true
}

export function supportsSubscriptionAuthorization(
  info?: { platform?: string; route?: string; plan?: string; period?: string; authorization_mode?: string } | null,
): boolean {
  if (!info?.platform || !info.route) return false
  if (info.platform === 'openai') {
    return info.route === 'web_card' || info.route === 'policy_routed' || info.route === 'third_party_topup'
  }
  if (info.platform === 'xai') {
    return info.route === 'policy_routed' || info.route === 'third_party_topup' || info.route === 'xai_web'
  }
  if (info.platform === 'gemini') {
    if (info.authorization_mode && info.authorization_mode !== 'google_session_slot') {
      return false
    }
    if (info.route !== 'policy_routed' && info.route !== 'third_party_topup' && info.route !== 'gemini_web') {
      return false
    }
    if (info.plan) {
      return isAllowedGeminiPlan(info.plan, info.period)
    }
    return true
  }
  return false
}
