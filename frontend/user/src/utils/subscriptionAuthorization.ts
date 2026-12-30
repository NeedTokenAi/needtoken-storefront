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
  | 'awaiting_cloud_login'
  | 'cloud_login_timeout'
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
    | 'awaiting_cloud_login'
    | 'cloud_login_timeout'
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
  return (
    !st ||
    st === 'awaiting_authorization' ||
    st === 'awaiting_google_session' ||
    st === 'awaiting_cloud_login' ||
    st === 'credential_expired' ||
    st === 'google_session_expired' ||
    st === 'cloud_login_timeout'
  )
}

export function resolveFulfillmentStageNotice(stage?: string | null): FulfillmentStageNotice | null {
  switch (String(stage || '').trim().toLowerCase()) {
    case 'awaiting_google_session':
      return { stage: 'awaiting_google_session', tone: 'info', messageKey: 'subscriptionAuthorization.stageNotices.awaiting_google_session' }
    case 'google_session_expired':
      return { stage: 'google_session_expired', tone: 'warning', messageKey: 'subscriptionAuthorization.stageNotices.google_session_expired' }
    case 'awaiting_cloud_login':
      return { stage: 'awaiting_cloud_login', tone: 'info', messageKey: 'subscriptionAuthorization.stageNotices.awaiting_cloud_login' }
    case 'cloud_login_timeout':
      return { stage: 'cloud_login_timeout', tone: 'warning', messageKey: 'subscriptionAuthorization.stageNotices.cloud_login_timeout' }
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
  'awaiting_cloud_login',
  'complete_cloud_login',
  'retry_cloud_login',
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
  if (
    stage === 'queued' ||
    (submitted &&
      stage !== 'credential_expired' &&
      stage !== 'google_session_expired' &&
      stage !== 'cloud_login_timeout' &&
      stage !== 'awaiting_cloud_login')
  ) {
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

export const GOOGLE_CLOUD_LOGIN_WS_PROTOCOL = 'nt-cloud-login.v1'
export const GOOGLE_CLOUD_LOGIN_PING_INTERVAL_MS = 20_000
export const GOOGLE_CLOUD_LOGIN_MOUSE_MOVE_THROTTLE_MS = 45
export const GOOGLE_CLOUD_LOGIN_MAX_RECONNECT_ATTEMPTS = 3
export const GOOGLE_CLOUD_LOGIN_DEFAULT_TIMEOUT_SEC = 180
export const GOOGLE_CLOUD_LOGIN_WARNING_THRESHOLD_SEC = 30
export const GOOGLE_CLOUD_LOGIN_MAX_TEXT_BYTES = 512
export const GOOGLE_CLOUD_LOGIN_MAX_CLIENT_FRAME_BYTES = 2048
export const GOOGLE_CLOUD_LOGIN_MAX_FRAME_BASE64_BYTES = 1_500_000
export const GOOGLE_CLOUD_LOGIN_MAX_CANVAS_DIM = 4096

export type GeminiPreferredAuthMode = 'cloud_login' | 'extension'

export interface GoogleCloudLoginEndpoints {
  origin: string
  capabilitiesUrl: string
  startUrl: string
  reconnectUrl: string
  cancelUrl: string
  wsUrl: string
}

export interface GoogleCloudLoginCapabilities {
  available: boolean
  timeout_sec: number
  retry_after_sec: number
  reason: string
  active: boolean
  expires_at: string
  attempt_no: number
  max_attempts: number
}

export interface GoogleCloudLoginStartResult {
  ws_url: string
  ws_protocol: string
  ws_ticket: string
  expires_at: string
  timeout_sec: number
  attempt_no: number
  max_attempts: number
}

export interface GoogleCloudLoginReconnectResult {
  ws_url: string
  ws_protocol: string
  ws_ticket: string
  expires_at: string
  timeout_sec: number
}

export interface GoogleCloudLoginCancelResult {
  ok: true
  status: 'cancelled'
}

export interface GoogleCloudLoginErrorDetails {
  error: string
  message: string
  retry_after_sec: number
  fallback_to_extension: boolean
}

export class GoogleCloudLoginHttpError extends Error {
  readonly status: number
  readonly errorCode: string
  readonly retryAfterSec: number
  readonly fallbackToExtension: boolean
  readonly serverMessage: string

  constructor(status: number, details: Partial<GoogleCloudLoginErrorDetails> = {}) {
    const code = typeof details.error === 'string' && details.error.trim()
      ? details.error.trim()
      : 'cloud_login_request_failed'
    super(code)
    this.name = 'GoogleCloudLoginHttpError'
    this.status = status
    this.errorCode = code
    this.retryAfterSec =
      typeof details.retry_after_sec === 'number' && Number.isFinite(details.retry_after_sec) && details.retry_after_sec > 0
        ? Math.ceil(details.retry_after_sec)
        : 0
    this.fallbackToExtension =
      details.fallback_to_extension === true || status === 403 || status === 409 || status === 429 || status === 503
    this.serverMessage = sanitizeCloudLoginMessage(details.message)
  }
}

export type GoogleCloudLoginMouseButton = 'left' | 'middle' | 'right'

export type GoogleCloudLoginClientFrame =
  | {
      type: 'mouse'
      action: 'move' | 'down' | 'up'
      x: number
      y: number
      button?: GoogleCloudLoginMouseButton
      clickCount?: number
    }
  | {
      type: 'wheel'
      x: number
      y: number
      deltaX: number
      deltaY: number
    }
  | {
      type: 'key'
      action: 'down' | 'up'
      key: string
      modifiers: number
    }
  | {
      type: 'text'
      text: string
    }
  | {
      type: 'paste'
      text: string
    }
  | {
      type: 'refresh'
    }
  | {
      type: 'ping'
      t?: number
    }

export type GoogleCloudLoginServerFrame =
  | {
      type: 'connected'
      timeoutSec: number
      expiresAt: string
      status: string
      message: string
    }
  | {
      type: 'frame'
      data: string
      width: number
      height: number
    }
  | {
      type: 'login_status'
      status: string
      message: string
    }
  | {
      type: 'login_done'
      email: string
      message: string
    }
  | {
      type: 'login_timeout'
      message: string
    }
  | {
      type: 'cancelled'
      error: string
      message: string
    }
  | {
      type: 'error'
      error: string
      message: string
    }
  | {
      type: 'login_ended'
      error: string
      message: string
    }
  | {
      type: 'job_ended'
      error: string
      message: string
    }
  | {
      type: 'pong'
      t?: number
    }

const CLOUD_LOGIN_WS_PROTOCOL_RE = /^[A-Za-z0-9._-]{1,64}$/
const CLOUD_LOGIN_WS_TICKET_RE = /^[A-Za-z0-9._-]{8,256}$/
const CLOUD_LOGIN_BASE64_RE = /^[A-Za-z0-9+/=\s]+$/
const CLOUD_LOGIN_LEAK_RE = /(?:(?:https?|wss?):\/\/|\b\d{1,3}(?:\.\d{1,3}){3}\b|[a-z0-9-]+\.(?:eu\.cc|com|net|org|io|dev|app|xyz|top|cc|cloud|internal|local)\b|node[-_ ]?\d+)/i

export function sanitizeCloudLoginMessage(raw: unknown): string {
  if (typeof raw !== 'string') return ''
  const trimmed = raw.replace(/[\r\n\t\x00-\x1f]+/g, ' ').trim()
  if (!trimmed || CLOUD_LOGIN_LEAK_RE.test(trimmed)) return ''
  return trimmed.slice(0, 200)
}

function normalizeExpiresAtIso(raw: unknown): string {
  if (typeof raw === 'number' && Number.isFinite(raw) && raw > 0) {
    const ms = raw < 1e12 ? raw * 1000 : raw
    return new Date(ms).toISOString()
  }
  if (typeof raw === 'string') {
    const trimmed = raw.trim()
    if (!trimmed) return ''
    const parsed = Date.parse(trimmed)
    if (Number.isFinite(parsed)) {
      return new Date(parsed).toISOString()
    }
  }
  return ''
}

function normalizePositiveInt(raw: unknown, fallback = 0): number {
  if (typeof raw === 'number' && Number.isFinite(raw) && raw > 0) {
    return Math.floor(raw)
  }
  return fallback
}

export function resolveGeminiPreferredAuthMode(
  eligibility?: {
    cloud_login_available?: boolean | null
    preferred_auth_mode?: string | null
  } | null,
): {
  cloudLoginAvailable: boolean
  defaultMode: GeminiPreferredAuthMode
  showCloudLoginPrimary: boolean
} {
  const cloudLoginAvailable = eligibility?.cloud_login_available === true
  if (!cloudLoginAvailable) {
    return {
      cloudLoginAvailable: false,
      defaultMode: 'extension',
      showCloudLoginPrimary: false,
    }
  }
  const defaultMode: GeminiPreferredAuthMode =
    eligibility?.preferred_auth_mode === 'extension' ? 'extension' : 'cloud_login'
  return {
    cloudLoginAvailable: true,
    defaultMode,
    showCloudLoginPrimary: defaultMode === 'cloud_login',
  }
}

export function resolveGoogleCloudLoginEndpoints(credentialUrl: string): GoogleCloudLoginEndpoints | null {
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
      capabilitiesUrl: `${origin}/api/authorization/v1/google-cloud-login/capabilities`,
      startUrl: `${origin}/api/authorization/v1/google-cloud-login/start`,
      reconnectUrl: `${origin}/api/authorization/v1/google-cloud-login/reconnect`,
      cancelUrl: `${origin}/api/authorization/v1/google-cloud-login/cancel`,
      wsUrl: `wss://${endpoint.host}/api/authorization/v1/google-cloud-login/ws`,
    }
  } catch {
    return null
  }
}

export function resolveGoogleCloudLoginWsUrl(rawWsUrl: unknown, credentialUrl: string): string | null {
  const endpoints = resolveGoogleCloudLoginEndpoints(credentialUrl)
  if (!endpoints) return null
  const expectedHost = new URL(endpoints.origin).host
  if (typeof rawWsUrl !== 'string') return null
  const trimmed = rawWsUrl.trim()
  if (!trimmed) return null
  if (trimmed.startsWith('/')) {
    if (
      !trimmed.startsWith('/api/authorization/v1/google-cloud-login/') ||
      trimmed.includes('?') ||
      trimmed.includes('#') ||
      trimmed.includes('..') ||
      /[\s\x00]/.test(trimmed)
    ) {
      return null
    }
    return `wss://${expectedHost}${trimmed}`
  }
  try {
    const parsed = new URL(trimmed)
    if (
      parsed.protocol !== 'wss:' ||
      parsed.host !== expectedHost ||
      parsed.username ||
      parsed.password ||
      !parsed.pathname.startsWith('/api/authorization/v1/google-cloud-login/') ||
      parsed.search ||
      parsed.hash
    ) {
      return null
    }
    return parsed.toString()
  } catch {
    return null
  }
}

export function buildGoogleCloudLoginWsProtocols(
  wsProtocol: unknown,
  wsTicket: unknown,
): [string, string] | null {
  const proto =
    typeof wsProtocol === 'string' && wsProtocol.trim()
      ? wsProtocol.trim()
      : GOOGLE_CLOUD_LOGIN_WS_PROTOCOL
  if (!CLOUD_LOGIN_WS_PROTOCOL_RE.test(proto)) return null
  if (typeof wsTicket !== 'string') return null
  const ticket = wsTicket.trim()
  if (!CLOUD_LOGIN_WS_TICKET_RE.test(ticket)) return null
  return [proto, `ticket.${ticket}`]
}

export function validateGoogleCloudLoginCapabilities(value: unknown): GoogleCloudLoginCapabilities | null {
  if (!isPlainRecord(value) || value.ok === false) return null
  return {
    available: value.available === true || value.cloud_login_available === true,
    timeout_sec: normalizePositiveInt(value.timeout_sec, GOOGLE_CLOUD_LOGIN_DEFAULT_TIMEOUT_SEC),
    retry_after_sec: normalizePositiveInt(value.retry_after_sec, 0),
    reason: typeof value.reason === 'string' ? value.reason.trim() : '',
    active: value.active === true || value.awaiting_login === true,
    expires_at: normalizeExpiresAtIso(value.expires_at),
    attempt_no: normalizePositiveInt(value.attempt_no, 0),
    max_attempts: normalizePositiveInt(value.max_attempts, 0),
  }
}

export function validateGoogleCloudLoginStartResult(
  value: unknown,
  credentialUrl: string,
): GoogleCloudLoginStartResult | null {
  if (!isPlainRecord(value) || value.ok === false) return null
  const wsUrl = resolveGoogleCloudLoginWsUrl(value.ws_url, credentialUrl)
  const protocols = buildGoogleCloudLoginWsProtocols(value.ws_protocol, value.ws_ticket)
  const expiresAt = normalizeExpiresAtIso(value.expires_at)
  if (!wsUrl || !protocols || !expiresAt) return null
  const timeoutSec = normalizePositiveInt(value.timeout_sec, GOOGLE_CLOUD_LOGIN_DEFAULT_TIMEOUT_SEC)
  const attemptNo = normalizePositiveInt(value.attempt_no, 1)
  const maxAttempts = normalizePositiveInt(value.max_attempts, 3)
  return {
    ws_url: wsUrl,
    ws_protocol: protocols[0],
    ws_ticket: String(value.ws_ticket).trim(),
    expires_at: expiresAt,
    timeout_sec: timeoutSec,
    attempt_no: attemptNo,
    max_attempts: maxAttempts,
  }
}

export function validateGoogleCloudLoginReconnectResult(
  value: unknown,
  credentialUrl: string,
): GoogleCloudLoginReconnectResult | null {
  if (!isPlainRecord(value) || value.ok === false) return null
  const wsUrl = resolveGoogleCloudLoginWsUrl(value.ws_url, credentialUrl)
  const protocols = buildGoogleCloudLoginWsProtocols(value.ws_protocol, value.ws_ticket)
  const expiresAt = normalizeExpiresAtIso(value.expires_at)
  if (!wsUrl || !protocols || !expiresAt) return null
  return {
    ws_url: wsUrl,
    ws_protocol: protocols[0],
    ws_ticket: String(value.ws_ticket).trim(),
    expires_at: expiresAt,
    timeout_sec: normalizePositiveInt(value.timeout_sec, GOOGLE_CLOUD_LOGIN_DEFAULT_TIMEOUT_SEC),
  }
}

async function parseGoogleCloudLoginErrorResponse(response: Response): Promise<GoogleCloudLoginHttpError> {
  try {
    const raw = await response.json()
    if (isPlainRecord(raw)) {
      return new GoogleCloudLoginHttpError(response.status, {
        error: typeof raw.error === 'string' ? raw.error : undefined,
        message: typeof raw.message === 'string' ? raw.message : undefined,
        retry_after_sec: typeof raw.retry_after_sec === 'number' ? raw.retry_after_sec : undefined,
        fallback_to_extension: typeof raw.fallback_to_extension === 'boolean' ? raw.fallback_to_extension : undefined,
      })
    }
  } catch {
    // ignore malformed error JSON
  }
  return new GoogleCloudLoginHttpError(response.status)
}

export async function fetchGoogleCloudLoginCapabilities(
  session: SubscriptionSession,
  options: { fetchImpl?: typeof fetch; signal?: AbortSignal } = {},
): Promise<GoogleCloudLoginCapabilities> {
  const endpoints = resolveGoogleCloudLoginEndpoints(session.credential_url)
  if (!endpoints) throw new Error('invalid_google_cloud_login_endpoint')
  const fetchFn = options.fetchImpl ?? fetch
  const response = await fetchFn(endpoints.capabilitiesUrl, {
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
    throw await parseGoogleCloudLoginErrorResponse(response)
  }
  const parsed = validateGoogleCloudLoginCapabilities(await response.json())
  if (!parsed) throw new Error('invalid_google_cloud_login_capabilities')
  return parsed
}

export async function startGoogleCloudLogin(
  session: SubscriptionSession,
  options: { fetchImpl?: typeof fetch; signal?: AbortSignal } = {},
): Promise<GoogleCloudLoginStartResult> {
  const endpoints = resolveGoogleCloudLoginEndpoints(session.credential_url)
  if (!endpoints) throw new Error('invalid_google_cloud_login_endpoint')
  const fetchFn = options.fetchImpl ?? fetch
  const response = await fetchFn(endpoints.startUrl, {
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
    body: JSON.stringify({}),
  })
  if (!response.ok) {
    throw await parseGoogleCloudLoginErrorResponse(response)
  }
  const parsed = validateGoogleCloudLoginStartResult(await response.json(), session.credential_url)
  if (!parsed) throw new Error('invalid_google_cloud_login_start')
  return parsed
}

export async function reconnectGoogleCloudLogin(
  session: SubscriptionSession,
  options: { fetchImpl?: typeof fetch; signal?: AbortSignal } = {},
): Promise<GoogleCloudLoginReconnectResult> {
  const endpoints = resolveGoogleCloudLoginEndpoints(session.credential_url)
  if (!endpoints) throw new Error('invalid_google_cloud_login_endpoint')
  const fetchFn = options.fetchImpl ?? fetch
  const response = await fetchFn(endpoints.reconnectUrl, {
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
    body: JSON.stringify({}),
  })
  if (!response.ok) {
    throw await parseGoogleCloudLoginErrorResponse(response)
  }
  const parsed = validateGoogleCloudLoginReconnectResult(await response.json(), session.credential_url)
  if (!parsed) throw new Error('invalid_google_cloud_login_reconnect')
  return parsed
}

export async function cancelGoogleCloudLogin(
  session: SubscriptionSession,
  options: { fetchImpl?: typeof fetch; signal?: AbortSignal } = {},
): Promise<GoogleCloudLoginCancelResult> {
  const endpoints = resolveGoogleCloudLoginEndpoints(session.credential_url)
  if (!endpoints) throw new Error('invalid_google_cloud_login_endpoint')
  const fetchFn = options.fetchImpl ?? fetch
  const response = await fetchFn(endpoints.cancelUrl, {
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
    body: JSON.stringify({}),
  })
  if (!response.ok) {
    throw await parseGoogleCloudLoginErrorResponse(response)
  }
  const body = await response.json()
  if (!isPlainRecord(body) || body.ok !== true || (body.status !== 'cancelled' && body.status !== 'canceled')) {
    throw new Error('invalid_google_cloud_login_cancel')
  }
  return { ok: true, status: 'cancelled' }
}

export function encodeKeyboardModifiers(event: {
  altKey?: boolean
  ctrlKey?: boolean
  metaKey?: boolean
  shiftKey?: boolean
}): number {
  let mask = 0
  if (event.altKey) mask |= 1
  if (event.ctrlKey) mask |= 2
  if (event.metaKey) mask |= 4
  if (event.shiftKey) mask |= 8
  return mask
}

export function sanitizeCloudLoginTextPayload(raw: string): string | null {
  if (typeof raw !== 'string' || !raw || raw.includes('\x00')) return null
  if (utf8ByteLength(raw) > GOOGLE_CLOUD_LOGIN_MAX_TEXT_BYTES) return null
  return raw
}

export function mapClientPointToCanvasCoords(
  clientX: number,
  clientY: number,
  rect: { left: number; top: number; width: number; height: number },
  canvasWidth: number,
  canvasHeight: number,
): { x: number; y: number } | null {
  if (
    !Number.isFinite(clientX) ||
    !Number.isFinite(clientY) ||
    !Number.isFinite(rect.width) ||
    !Number.isFinite(rect.height) ||
    rect.width <= 0 ||
    rect.height <= 0 ||
    !Number.isFinite(canvasWidth) ||
    !Number.isFinite(canvasHeight) ||
    canvasWidth <= 0 ||
    canvasHeight <= 0
  ) {
    return null
  }
  const maxX = Math.max(0, Math.min(GOOGLE_CLOUD_LOGIN_MAX_CANVAS_DIM, Math.floor(canvasWidth)) - 1)
  const maxY = Math.max(0, Math.min(GOOGLE_CLOUD_LOGIN_MAX_CANVAS_DIM, Math.floor(canvasHeight)) - 1)
  const rawX = Math.round((clientX - rect.left) * (canvasWidth / rect.width))
  const rawY = Math.round((clientY - rect.top) * (canvasHeight / rect.height))
  return {
    x: Math.max(0, Math.min(maxX, rawX)),
    y: Math.max(0, Math.min(maxY, rawY)),
  }
}

export function createThrottleGate(
  intervalMs = GOOGLE_CLOUD_LOGIN_MOUSE_MOVE_THROTTLE_MS,
  nowFn: () => number = Date.now,
): { allow: () => boolean; reset: () => void } {
  const effectiveInterval = Math.max(0, intervalMs)
  let lastAllowed = -Infinity
  return {
    allow(): boolean {
      const now = nowFn()
      if (now - lastAllowed < effectiveInterval) return false
      lastAllowed = now
      return true
    },
    reset(): void {
      lastAllowed = -Infinity
    },
  }
}

export function parseGoogleCloudLoginServerFrame(raw: unknown): GoogleCloudLoginServerFrame | null {
  if (typeof raw !== 'string' || !raw) return null
  let parsed: unknown
  try {
    parsed = JSON.parse(raw)
  } catch {
    return null
  }
  if (!isPlainRecord(parsed) || typeof parsed.type !== 'string') return null
  switch (parsed.type) {
    case 'connected':
      return {
        type: 'connected',
        timeoutSec: normalizePositiveInt(parsed.timeoutSec ?? parsed.timeout_sec, 0),
        expiresAt: normalizeExpiresAtIso(parsed.expiresAt ?? parsed.expires_at),
        status: typeof parsed.status === 'string' ? parsed.status.trim() : '',
        message: sanitizeCloudLoginMessage(parsed.message),
      }
    case 'frame': {
      const width = normalizePositiveInt(parsed.width, 0)
      const height = normalizePositiveInt(parsed.height, 0)
      const data = typeof parsed.data === 'string' ? parsed.data.trim() : ''
      if (
        width < 1 ||
        width > GOOGLE_CLOUD_LOGIN_MAX_CANVAS_DIM ||
        height < 1 ||
        height > GOOGLE_CLOUD_LOGIN_MAX_CANVAS_DIM ||
        !data ||
        data.length > GOOGLE_CLOUD_LOGIN_MAX_FRAME_BASE64_BYTES ||
        !CLOUD_LOGIN_BASE64_RE.test(data)
      ) {
        return null
      }
      return { type: 'frame', data, width, height }
    }
    case 'login_status':
      return {
        type: 'login_status',
        status: typeof parsed.status === 'string' ? parsed.status.trim() : '',
        message: sanitizeCloudLoginMessage(parsed.message),
      }
    case 'login_done':
      return {
        type: 'login_done',
        email: typeof parsed.email === 'string' ? parsed.email.trim().slice(0, 128) : '',
        message: sanitizeCloudLoginMessage(parsed.message),
      }
    case 'login_timeout':
      return {
        type: 'login_timeout',
        message: sanitizeCloudLoginMessage(parsed.message),
      }
    case 'cancelled':
      return {
        type: 'cancelled',
        error: typeof parsed.error === 'string' ? parsed.error.trim() : '',
        message: sanitizeCloudLoginMessage(parsed.message),
      }
    case 'error':
      return {
        type: 'error',
        error: typeof parsed.error === 'string' ? parsed.error.trim() : '',
        message: sanitizeCloudLoginMessage(parsed.message),
      }
    case 'login_ended':
      return {
        type: 'login_ended',
        error: typeof parsed.error === 'string' ? parsed.error.trim() : '',
        message: sanitizeCloudLoginMessage(parsed.message),
      }
    case 'job_ended':
      return {
        type: 'job_ended',
        error: typeof parsed.error === 'string' ? parsed.error.trim() : '',
        message: sanitizeCloudLoginMessage(parsed.message),
      }
    case 'pong':
      return {
        type: 'pong',
        t: typeof parsed.t === 'number' && Number.isFinite(parsed.t) ? parsed.t : undefined,
      }
    default:
      return null
  }
}

export function serializeGoogleCloudLoginClientFrame(frame: GoogleCloudLoginClientFrame): string | null {
  let payload: Record<string, unknown>
  switch (frame.type) {
    case 'mouse': {
      const x = Math.max(0, Math.min(GOOGLE_CLOUD_LOGIN_MAX_CANVAS_DIM, Math.round(frame.x)))
      const y = Math.max(0, Math.min(GOOGLE_CLOUD_LOGIN_MAX_CANVAS_DIM, Math.round(frame.y)))
      payload = { type: 'mouse', action: frame.action, x, y }
      if (frame.button) payload.button = frame.button
      if (frame.clickCount && frame.clickCount >= 1 && frame.clickCount <= 3) {
        payload.clickCount = Math.round(frame.clickCount)
      }
      break
    }
    case 'wheel': {
      const x = Math.max(0, Math.min(GOOGLE_CLOUD_LOGIN_MAX_CANVAS_DIM, Math.round(frame.x)))
      const y = Math.max(0, Math.min(GOOGLE_CLOUD_LOGIN_MAX_CANVAS_DIM, Math.round(frame.y)))
      const deltaX = Math.max(-2000, Math.min(2000, Math.round(frame.deltaX)))
      const deltaY = Math.max(-2000, Math.min(2000, Math.round(frame.deltaY)))
      payload = { type: 'wheel', x, y, deltaX, deltaY }
      break
    }
    case 'key': {
      if (!frame.key || utf8ByteLength(frame.key) > 32) return null
      payload = {
        type: 'key',
        action: frame.action,
        key: frame.key,
        modifiers: Math.max(0, Math.min(15, Math.floor(frame.modifiers))),
      }
      break
    }
    case 'text': {
      const clean = sanitizeCloudLoginTextPayload(frame.text)
      if (!clean) return null
      payload = { type: 'text', text: clean }
      break
    }
    case 'paste': {
      const clean = sanitizeCloudLoginTextPayload(frame.text)
      if (!clean) return null
      payload = { type: 'paste', text: clean }
      break
    }
    case 'refresh':
      payload = { type: 'refresh' }
      break
    case 'ping':
      payload = frame.t !== undefined ? { type: 'ping', t: frame.t } : { type: 'ping' }
      break
    default:
      return null
  }
  const encoded = JSON.stringify(payload)
  if (utf8ByteLength(encoded) > GOOGLE_CLOUD_LOGIN_MAX_CLIENT_FRAME_BYTES) {
    return null
  }
  return encoded
}

export interface CloudLoginWebSocketLike {
  readonly readyState: number
  onopen: ((ev?: unknown) => void) | null
  onmessage: ((ev: { data: unknown }) => void) | null
  onerror: ((ev?: unknown) => void) | null
  onclose: ((ev: { code?: number; reason?: string }) => void) | null
  send: (data: string) => void
  close: (code?: number, reason?: string) => void
}

export const CLOUD_LOGIN_WS_OPEN = 1

export type CloudLoginConnectionState =
  | 'idle'
  | 'connecting'
  | 'connected'
  | 'reconnecting'
  | 'disconnected_failed'
  | 'done'
  | 'timeout'
  | 'cancelled'
  | 'ended'

export interface CloudLoginResumeCheckResult {
  done: boolean
  email?: string
  stillAwaiting: boolean
  expired?: boolean
}

export interface GeminiCloudLoginControllerOptions {
  wsUrl: string
  wsProtocol: string
  wsTicket: string
  expiresAt: string
  timeoutSec?: number
  pingIntervalMs?: number
  mouseMoveThrottleMs?: number
  maxReconnectAttempts?: number
  reconnectBackoffBaseMs?: number
  nowFn?: () => number
  webSocketFactory?: (url: string, protocols: string[]) => CloudLoginWebSocketLike
  reconnectSession: () => Promise<GoogleCloudLoginReconnectResult>
  checkResumeStatus?: () => Promise<CloudLoginResumeCheckResult>
  onStateChange?: (state: CloudLoginConnectionState) => void
  onFrame?: (frame: Extract<GoogleCloudLoginServerFrame, { type: 'frame' }>) => void
  onConnectedMeta?: (meta: { expiresAt?: string; timeoutSec?: number; message?: string }) => void
  onStatusMessage?: (message: string) => void
  onLoginDone?: (info: { email: string; message: string }) => void
  onTimeout?: (message: string) => void
  onCancelled?: (message: string) => void
  onError?: (info: { error: string; message: string }) => void
  onEnded?: (info: { type: 'login_ended' | 'job_ended'; error: string; message: string }) => void
  onPong?: (t?: number) => void
}

export function createGeminiCloudLoginController(options: GeminiCloudLoginControllerOptions) {
  const nowFn = options.nowFn ?? Date.now
  const pingIntervalMs = options.pingIntervalMs ?? GOOGLE_CLOUD_LOGIN_PING_INTERVAL_MS
  const maxReconnectAttempts = options.maxReconnectAttempts ?? GOOGLE_CLOUD_LOGIN_MAX_RECONNECT_ATTEMPTS
  const reconnectBackoffBaseMs = options.reconnectBackoffBaseMs ?? 800
  const moveGate = createThrottleGate(
    options.mouseMoveThrottleMs ?? GOOGLE_CLOUD_LOGIN_MOUSE_MOVE_THROTTLE_MS,
    nowFn,
  )
  const wsFactory =
    options.webSocketFactory ??
    ((url: string, protocols: string[]) => new WebSocket(url, protocols) as unknown as CloudLoginWebSocketLike)

  let state: CloudLoginConnectionState = 'idle'
  let ws: CloudLoginWebSocketLike | null = null
  let pingTimer: ReturnType<typeof setInterval> | undefined
  let reconnectTimer: ReturnType<typeof setTimeout> | undefined
  let reconnectAttempts = 0
  let reconnectInFlight = false
  let resumeInFlight = false
  let destroyed = false
  let intentionalClose = false
  let sendRefreshOnNextOpen = false
  let currentExpiresAt = options.expiresAt

  const setState = (next: CloudLoginConnectionState) => {
    if (state === next) return
    state = next
    options.onStateChange?.(next)
  }

  const isTerminalState = () =>
    destroyed || state === 'done' || state === 'timeout' || state === 'cancelled' || state === 'ended'

  const isCountdownExpired = () => {
    const exp = Date.parse(currentExpiresAt)
    return Number.isFinite(exp) && exp <= nowFn()
  }

  const clearPingTimer = () => {
    if (pingTimer !== undefined) {
      clearInterval(pingTimer)
      pingTimer = undefined
    }
  }

  const clearReconnectTimer = () => {
    if (reconnectTimer !== undefined) {
      clearTimeout(reconnectTimer)
      reconnectTimer = undefined
    }
  }

  const closeSocket = (code = 1000, reason = 'client_close') => {
    clearPingTimer()
    const active = ws
    ws = null
    if (!active) return
    active.onopen = null
    active.onmessage = null
    active.onerror = null
    active.onclose = null
    try {
      active.close(code, reason)
    } catch {
      // ignore close errors
    }
  }

  const sendFrame = (frame: GoogleCloudLoginClientFrame): boolean => {
    if (!ws || ws.readyState !== CLOUD_LOGIN_WS_OPEN || isTerminalState()) return false
    const encoded = serializeGoogleCloudLoginClientFrame(frame)
    if (!encoded) return false
    try {
      ws.send(encoded)
      return true
    } catch {
      return false
    }
  }

  const startPingLoop = () => {
    clearPingTimer()
    pingTimer = setInterval(() => {
      if (!ws || ws.readyState !== CLOUD_LOGIN_WS_OPEN || isTerminalState()) return
      sendFrame({ type: 'ping', t: nowFn() })
    }, pingIntervalMs)
  }

  const connectWithTicket = (wsUrl: string, wsProtocol: string, wsTicket: string, requestRefresh = false) => {
    if (destroyed) return
    const protocols = buildGoogleCloudLoginWsProtocols(wsProtocol, wsTicket)
    if (!protocols) {
      setState('disconnected_failed')
      options.onError?.({ error: 'invalid_ws_ticket', message: '' })
      return
    }
    clearReconnectTimer()
    intentionalClose = true
    closeSocket(1000, 'replacing_connection')
    intentionalClose = false
    sendRefreshOnNextOpen = requestRefresh
    if (state !== 'reconnecting') {
      setState('connecting')
    }

    let socket: CloudLoginWebSocketLike
    try {
      socket = wsFactory(wsUrl, protocols)
    } catch {
      setState('disconnected_failed')
      return
    }
    ws = socket

    socket.onopen = () => {
      if (destroyed || ws !== socket) return
      reconnectAttempts = 0
      setState('connected')
      startPingLoop()
      if (sendRefreshOnNextOpen) {
        sendRefreshOnNextOpen = false
        sendFrame({ type: 'refresh' })
      }
    }

    socket.onmessage = (event) => {
      if (destroyed || ws !== socket) return
      const frame = parseGoogleCloudLoginServerFrame(event.data)
      if (!frame) return
      switch (frame.type) {
        case 'connected':
          if (frame.expiresAt) currentExpiresAt = frame.expiresAt
          setState('connected')
          options.onConnectedMeta?.({
            expiresAt: frame.expiresAt || undefined,
            timeoutSec: frame.timeoutSec || undefined,
            message: frame.message || undefined,
          })
          break
        case 'frame':
          options.onFrame?.(frame)
          break
        case 'login_status':
          if (frame.message) options.onStatusMessage?.(frame.message)
          break
        case 'login_done':
          intentionalClose = true
          setState('done')
          closeSocket(1000, 'login_done')
          options.onLoginDone?.({ email: frame.email, message: frame.message })
          break
        case 'login_timeout':
          intentionalClose = true
          setState('timeout')
          closeSocket(1000, 'login_timeout')
          options.onTimeout?.(frame.message)
          break
        case 'cancelled':
          intentionalClose = true
          setState('cancelled')
          closeSocket(1000, 'cancelled')
          options.onCancelled?.(frame.message)
          break
        case 'error':
          intentionalClose = true
          setState('disconnected_failed')
          closeSocket(1000, 'server_error')
          options.onError?.({ error: frame.error, message: frame.message })
          break
        case 'login_ended':
        case 'job_ended':
          intentionalClose = true
          setState('ended')
          closeSocket(1000, frame.type)
          options.onEnded?.({ type: frame.type, error: frame.error, message: frame.message })
          break
        case 'pong':
          options.onPong?.(frame.t)
          break
      }
    }

    socket.onerror = () => {
      // onclose handles retry transition deterministically
    }

    socket.onclose = () => {
      if (ws === socket) {
        clearPingTimer()
        ws = null
      }
      if (intentionalClose || isTerminalState()) return
      if (isCountdownExpired()) {
        setState('timeout')
        options.onTimeout?.('')
        return
      }
      scheduleAutoReconnect(true)
    }
  }

  const executeReconnect = async (requestRefresh: boolean, manual = false) => {
    if (destroyed || isTerminalState() || reconnectInFlight) return
    if (isCountdownExpired()) {
      setState('timeout')
      options.onTimeout?.('')
      return
    }
    reconnectInFlight = true
    setState('reconnecting')
    try {
      const next = await options.reconnectSession()
      if (destroyed || isTerminalState()) return
      if (next.expires_at) currentExpiresAt = next.expires_at
      options.onConnectedMeta?.({
        expiresAt: next.expires_at,
        timeoutSec: next.timeout_sec,
      })
      connectWithTicket(next.ws_url, next.ws_protocol, next.ws_ticket, requestRefresh)
    } catch {
      if (destroyed || isTerminalState()) return
      if (!manual && reconnectAttempts < maxReconnectAttempts) {
        scheduleAutoReconnect(requestRefresh)
      } else {
        setState('disconnected_failed')
      }
    } finally {
      reconnectInFlight = false
    }
  }

  const scheduleAutoReconnect = (requestRefresh: boolean) => {
    if (destroyed || isTerminalState()) return
    if (reconnectAttempts >= maxReconnectAttempts) {
      setState('disconnected_failed')
      return
    }
    reconnectAttempts += 1
    setState('reconnecting')
    const delayMs = reconnectBackoffBaseMs * reconnectAttempts
    clearReconnectTimer()
    reconnectTimer = setTimeout(() => {
      reconnectTimer = undefined
      void executeReconnect(requestRefresh, false)
    }, delayMs)
  }

  const start = () => {
    if (destroyed) return
    connectWithTicket(options.wsUrl, options.wsProtocol, options.wsTicket, false)
  }

  const manualReconnect = async () => {
    if (destroyed) return
    if (state === 'done' || state === 'cancelled') return
    clearReconnectTimer()
    reconnectAttempts = 0
    if (state === 'disconnected_failed' || state === 'ended' || state === 'idle') {
      state = 'connecting'
    }
    await executeReconnect(true, true)
  }

  const handleVisibilityResume = async () => {
    if (destroyed || isTerminalState() || resumeInFlight) return
    resumeInFlight = true
    try {
      if (options.checkResumeStatus) {
        const status = await options.checkResumeStatus()
        if (destroyed || isTerminalState()) return
        if (status.done) {
          intentionalClose = true
          setState('done')
          closeSocket(1000, 'login_done_resume')
          options.onLoginDone?.({ email: status.email || '', message: '' })
          return
        }
        if (status.expired) {
          intentionalClose = true
          setState('timeout')
          closeSocket(1000, 'login_timeout_resume')
          options.onTimeout?.('')
          return
        }
        if (!status.stillAwaiting) {
          intentionalClose = true
          setState('ended')
          closeSocket(1000, 'login_ended_resume')
          options.onEnded?.({ type: 'login_ended', error: '', message: '' })
          return
        }
      }
      if (ws && ws.readyState === CLOUD_LOGIN_WS_OPEN) {
        sendFrame({ type: 'refresh' })
      } else if (!reconnectInFlight) {
        clearReconnectTimer()
        reconnectAttempts = 0
        await executeReconnect(true, false)
      }
    } finally {
      resumeInFlight = false
    }
  }

  const sendMouse = (
    action: 'move' | 'down' | 'up',
    x: number,
    y: number,
    button?: GoogleCloudLoginMouseButton,
    clickCount?: number,
  ): boolean => {
    if (action === 'move' && !moveGate.allow()) return false
    return sendFrame({ type: 'mouse', action, x, y, button, clickCount })
  }

  const sendWheel = (x: number, y: number, deltaX: number, deltaY: number): boolean =>
    sendFrame({ type: 'wheel', x, y, deltaX, deltaY })

  const sendKey = (action: 'down' | 'up', key: string, modifiers = 0): boolean =>
    sendFrame({ type: 'key', action, key, modifiers })

  const sendText = (text: string): boolean => sendFrame({ type: 'text', text })

  const sendPaste = (text: string): boolean => sendFrame({ type: 'paste', text })

  const sendRefresh = (): boolean => sendFrame({ type: 'refresh' })

  const destroy = () => {
    if (destroyed) return
    destroyed = true
    intentionalClose = true
    clearReconnectTimer()
    closeSocket(1000, 'modal_closed')
    moveGate.reset()
  }

  return {
    start,
    manualReconnect,
    handleVisibilityResume,
    sendMouse,
    sendWheel,
    sendKey,
    sendText,
    sendPaste,
    sendRefresh,
    destroy,
    getState: () => state,
    getReconnectAttempts: () => reconnectAttempts,
  }
}
