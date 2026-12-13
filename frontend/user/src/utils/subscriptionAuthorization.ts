export interface SubscriptionSession {
  authorization_id: string
  session_token: string
  credential_url: string
  expires_at: string
  execution_scope: 'inspection_only'
  consent_ref: string
}

export const MAX_CREDENTIAL_BYTES = 64 * 1024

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

export type SubscriptionProgressStepState = 'done' | 'active' | 'pending'

export type FulfillmentProgressStage =
  | 'awaiting_authorization'
  | 'queued'
  | 'executing'
  | 'awaiting_captcha'
  | 'captcha_submitted'
  | 'credential_expired'
  | 'payment_unknown'
  | 'manual_review'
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
  stage: 'credential_expired' | 'payment_unknown' | 'manual_review' | 'awaiting_captcha' | 'captcha_submitted'
  tone: 'warning' | 'info'
  messageKey: string
}

export function resolveFulfillmentStageNotice(stage?: string | null): FulfillmentStageNotice | null {
  switch (String(stage || '').trim().toLowerCase()) {
    case 'credential_expired':
      return { stage: 'credential_expired', tone: 'warning', messageKey: 'subscriptionAuthorization.stageNotices.credential_expired' }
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
  if (stage === 'completed' || status === 'delivered' || status === 'completed') {
    return [
      { key: 'paid', state: 'done' },
      { key: 'authorize', state: 'done' },
      { key: 'checkout', state: 'done' },
      { key: 'verified', state: 'done' },
    ]
  }
  if (
    stage === 'executing' ||
    stage === 'awaiting_captcha' ||
    stage === 'captcha_submitted' ||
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
  if (stage === 'queued' || (submitted && stage !== 'credential_expired')) {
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

export function supportsSubscriptionAuthorization(info?: { platform?: string; route?: string } | null): boolean {
  if (!info?.platform || !info.route) return false
  if (info.platform === 'openai') {
    return info.route === 'web_card' || info.route === 'policy_routed' || info.route === 'third_party_topup'
  }
  if (info.platform === 'xai') {
    return info.route === 'policy_routed' || info.route === 'third_party_topup' || info.route === 'xai_web'
  }
  return false
}
