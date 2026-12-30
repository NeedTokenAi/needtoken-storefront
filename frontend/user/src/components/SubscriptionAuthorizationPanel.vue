<script setup lang="ts">
import { computed, onBeforeUnmount, ref, useId, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { ShieldCheck, Smartphone, Sparkles } from 'lucide-vue-next'
import { userOrderAPI, guestOrderAPI } from '../api/order'
import GeminiCloudLoginModal from './order/GeminiCloudLoginModal.vue'
import {
  GOOGLE_CLOUD_LOGIN_DEFAULT_TIMEOUT_SEC,
  GOOGLE_SESSION_POLL_INTERVAL_MS,
  GoogleCloudLoginHttpError,
  GoogleSessionHttpError,
  MAX_CREDENTIAL_BYTES,
  canSubmitAuthorizationStage,
  cancelGoogleCloudLogin,
  createGoogleExtensionDetector,
  deriveSubscriptionProgressSteps,
  fetchGoogleCloudLoginCapabilities,
  fetchGoogleSessionStatus,
  formatRemainingCountdown,
  isGeminiAuthorizationPlatform,
  isGrokAuthorizationPlatform,
  reconnectGoogleCloudLogin,
  requestGoogleSessionSlot,
  resolveFulfillmentActionMessageKey,
  resolveFulfillmentStageNotice,
  resolveGeminiPreferredAuthMode,
  resolveGoogleExtensionPanelMode,
  shouldPollFulfillmentOrder,
  startGoogleCloudLogin,
  submitGoogleSessionCookies,
  supportsSubscriptionAuthorization,
  syncGoogleSessionUrlParams,
  validateGoogleCookieJson,
  validatePlatformCredential,
  validateSubscriptionSession,
  type CloudLoginResumeCheckResult,
  type FulfillmentProgress,
  type GoogleCloudLoginReconnectResult,
  type GoogleSessionSlot,
  type SubscriptionSession,
} from '../utils/subscriptionAuthorization'

const props = defineProps<{ order: { order_no: string; status?: string; children?: any[] }; guestAuth?: { email: string; order_password: string } }>()
const { t } = useI18n()
const fieldPrefix = useId()
const emailCodeInputId = `${fieldPrefix}-email-code`
const credentialInputId = `${fieldPrefix}-credential`
const credentialGuideId = `${fieldPrefix}-guide`
const credentialErrorId = `${fieldPrefix}-error`
const googleCookieInputId = `${fieldPrefix}-google-cookies`
const googleCookieGuideId = `${fieldPrefix}-google-cookies-guide`
const googleCookieErrorId = `${fieldPrefix}-google-cookies-error`
const eligibility = ref<{
  eligible: boolean
  platform?: string
  authorization_mode?: string
  route?: string
  guest_proof_required: boolean
  plan?: string
  period?: string
  cloud_login_available?: boolean
  preferred_auth_mode?: 'cloud_login' | 'extension'
  cloud_login_timeout_sec?: number
  fulfillment_progress?: FulfillmentProgress | null
} | null>(null)
const consent = ref(false)
const nonRefundableConsent = ref(false)
const credential = ref('')
const code = ref('')
const operationID = ref('')
const challengeSent = ref(false)
const cooldown = ref(false)
const busy = ref(false)
const submitted = ref(false)
const failure = ref('')

// Gemini 30-minute session slot state
const googleSlot = ref<GoogleSessionSlot | null>(null)
const slotNowMs = ref(Date.now())
const slotExpired = ref(false)
const slotLoading = ref(false)
const extensionReady = ref(false)
const manualCookieExpanded = ref(false)
const cookieJson = ref('')
const cookieSubmitting = ref(false)
const cookieFailure = ref('')
const receivedGoogleEmailMasked = ref('')

// Gemini plugin-free cloud login dual-mode state
const cloudLoginSession = ref<{
  wsUrl: string
  wsProtocol: string
  wsTicket: string
  expiresAt: string
  timeoutSec: number
  attemptNo: number
  maxAttempts: number
} | null>(null)
const cloudLoginModalOpen = ref(false)
const cloudLoginStarting = ref(false)
const cloudLoginCancelling = ref(false)
const cloudLoginNowMs = ref(Date.now())
const cloudLoginServerExpiresAt = ref('')
const userSwitchedToExtension = ref(false)
const fallbackExtensionExpanded = ref(false)
const cloudLoginDegraded = ref<{
  messageKey: string
  retryAfterSec: number
  serverMessage: string
} | null>(null)
const cloudLoginRetryRemainingSec = ref(0)

const fulfillmentProgress = computed(() => eligibility.value?.fulfillment_progress ?? null)
const nextActionMessageKey = computed(() => resolveFulfillmentActionMessageKey(fulfillmentProgress.value?.next_action))
const effectiveSubmitted = computed(() => submitted.value || fulfillmentProgress.value?.authorization_submitted === true)
const usesAuthorization = computed(() => supportsSubscriptionAuthorization(eligibility.value))
const isGrok = computed(() => isGrokAuthorizationPlatform(eligibility.value?.platform))
const isGemini = computed(() => isGeminiAuthorizationPlatform(eligibility.value))
const cloudLoginModeDecision = computed(() => resolveGeminiPreferredAuthMode(eligibility.value))
const cloudLoginAvailable = computed(() => isGemini.value && cloudLoginModeDecision.value.cloudLoginAvailable)
const showCloudLoginPrimary = computed(
  () => cloudLoginAvailable.value && cloudLoginModeDecision.value.showCloudLoginPrimary && !userSwitchedToExtension.value,
)
const isAwaitingCloudLoginStage = computed(() => fulfillmentProgress.value?.stage === 'awaiting_cloud_login')
const cloudLoginBannerExpiresAt = computed(() => {
  if (cloudLoginSession.value?.expiresAt) return cloudLoginSession.value.expiresAt
  if (cloudLoginServerExpiresAt.value) return cloudLoginServerExpiresAt.value
  if (isAwaitingCloudLoginStage.value && fulfillmentProgress.value?.updated_at) {
    const updatedMs = Date.parse(fulfillmentProgress.value.updated_at)
    if (Number.isFinite(updatedMs)) {
      const timeoutSec = eligibility.value?.cloud_login_timeout_sec || GOOGLE_CLOUD_LOGIN_DEFAULT_TIMEOUT_SEC
      return new Date(updatedMs + timeoutSec * 1000).toISOString()
    }
  }
  return ''
})
const cloudLoginBannerCountdown = computed(() => {
  if (!cloudLoginBannerExpiresAt.value) return { remainingMs: 0, expired: true, formatted: '00:00' }
  return formatRemainingCountdown(cloudLoginBannerExpiresAt.value, cloudLoginNowMs.value)
})
const showCloudLoginResumeBanner = computed(
  () =>
    canSubmitForm.value &&
    isGemini.value &&
    !cloudLoginModalOpen.value &&
    !googleSlot.value &&
    (isAwaitingCloudLoginStage.value || (cloudLoginSession.value !== null && !cloudLoginBannerCountdown.value.expired)),
)
const stageNotice = computed(() => {
  const notice = resolveFulfillmentStageNotice(fulfillmentProgress.value?.stage)
  if (!notice) return null
  if ((submitted.value || showCloudLoginPrimary.value) && notice.stage === 'awaiting_google_session') return null
  if (showCloudLoginResumeBanner.value && notice.stage === 'awaiting_cloud_login') return null
  return notice
})
const panelTitle = computed(() => {
  if (!usesAuthorization.value) return t('subscriptionAuthorization.progressTitle')
  if (isGemini.value) return t('subscriptionAuthorization.gemini.title')
  return t(isGrok.value ? 'subscriptionAuthorization.grok.title' : 'subscriptionAuthorization.title')
})
const credentialLabel = computed(() =>
  t(isGrok.value ? 'subscriptionAuthorization.grok.credential' : 'subscriptionAuthorization.credential'),
)
const credentialPlaceholder = computed(() =>
  t(isGrok.value ? 'subscriptionAuthorization.grok.credentialPlaceholder' : 'subscriptionAuthorization.openai.credentialPlaceholder'),
)
const consentLabel = computed(() => {
  if (isGemini.value) return t('subscriptionAuthorization.gemini.consent')
  return t(isGrok.value ? 'subscriptionAuthorization.grok.consent' : 'subscriptionAuthorization.consent')
})
const progressSteps = computed(() =>
  deriveSubscriptionProgressSteps(props.order.status, effectiveSubmitted.value, fulfillmentProgress.value)
    .filter(step => usesAuthorization.value || step.key !== 'authorize'),
)
const canSubmitForm = computed(() => {
  if (!usesAuthorization.value || !eligibility.value?.eligible || submitted.value) return false
  return canSubmitAuthorizationStage(fulfillmentProgress.value?.stage)
})
const slotCountdown = computed(() => {
  if (!googleSlot.value) return { remainingMs: 0, expired: true, formatted: '00:00' }
  return formatRemainingCountdown(googleSlot.value.expires_at, slotNowMs.value)
})
const isSlotExpired = computed(() => slotExpired.value || slotCountdown.value.expired)
const googleExtensionPanel = computed(() =>
  resolveGoogleExtensionPanelMode(googleSlot.value?.extension_download_url || '', extensionReady.value),
)
const submittedStatusMessage = computed(() => {
  if (isGemini.value) {
    if (receivedGoogleEmailMasked.value) {
      return t('subscriptionAuthorization.gemini.sessionReceivedWithEmail', { email: receivedGoogleEmailMasked.value })
    }
    return t('subscriptionAuthorization.gemini.sessionReceived')
  }
  return t('subscriptionAuthorization.submitted')
})

let session: SubscriptionSession | null = null
let expiry: ReturnType<typeof setTimeout> | undefined
let resend: ReturnType<typeof setTimeout> | undefined
let pollTimer: ReturnType<typeof setTimeout> | undefined
let request: AbortController | null = null
let slotCountdownTimer: ReturnType<typeof setInterval> | undefined
let slotPollTimer: ReturnType<typeof setTimeout> | undefined
let slotPollInFlight = false
let slotRequest: AbortController | null = null
let cloudLoginRequest: AbortController | null = null
let cloudLoginCountdownTimer: ReturnType<typeof setInterval> | undefined
let cloudLoginRetryTimer: ReturnType<typeof setInterval> | undefined
let extDetector: { ping: () => void; stop: () => void } | null = null
let extPingTimers: ReturnType<typeof setTimeout>[] = []
let extFocusListener: (() => void) | null = null
let generation = 0

const clearPollTimer = () => {
  if (pollTimer) {
    clearTimeout(pollTimer)
    pollTimer = undefined
  }
}
const clearCloudLoginTimers = () => {
  if (cloudLoginCountdownTimer) {
    clearInterval(cloudLoginCountdownTimer)
    cloudLoginCountdownTimer = undefined
  }
  if (cloudLoginRetryTimer) {
    clearInterval(cloudLoginRetryTimer)
    cloudLoginRetryTimer = undefined
  }
}
const clearCloudLoginRuntime = (options: { clearFallbackNotice?: boolean; resetModeSwitch?: boolean } = {}) => {
  cloudLoginRequest?.abort()
  cloudLoginRequest = null
  clearCloudLoginTimers()
  cloudLoginModalOpen.value = false
  cloudLoginSession.value = null
  cloudLoginStarting.value = false
  cloudLoginCancelling.value = false
  cloudLoginServerExpiresAt.value = ''
  if (options.clearFallbackNotice) {
    cloudLoginDegraded.value = null
    cloudLoginRetryRemainingSec.value = 0
  }
  if (options.resetModeSwitch) {
    userSwitchedToExtension.value = false
    fallbackExtensionExpanded.value = false
  }
}
const clearExtPingTimers = () => {
  for (const timer of extPingTimers) clearTimeout(timer)
  extPingTimers = []
}
const clearGoogleSlotRuntime = (options: { clearUrl?: boolean; clearState?: boolean } = {}) => {
  slotRequest?.abort()
  slotRequest = null
  if (slotCountdownTimer) {
    clearInterval(slotCountdownTimer)
    slotCountdownTimer = undefined
  }
  if (slotPollTimer) {
    clearTimeout(slotPollTimer)
    slotPollTimer = undefined
  }
  slotPollInFlight = false
  if (extDetector) {
    extDetector.stop()
    extDetector = null
  }
  clearExtPingTimers()
  if (extFocusListener && typeof window !== 'undefined') {
    window.removeEventListener('focus', extFocusListener)
    extFocusListener = null
  }
  if (options.clearUrl !== false) {
    syncGoogleSessionUrlParams(null)
  }
  if (options.clearState) {
    googleSlot.value = null
    slotExpired.value = false
    slotLoading.value = false
    extensionReady.value = false
    manualCookieExpanded.value = false
    cookieJson.value = ''
    cookieSubmitting.value = false
    cookieFailure.value = ''
    receivedGoogleEmailMasked.value = ''
  }
}
const reset = () => {
  generation++
  request?.abort(); request = null
  if (expiry) { clearTimeout(expiry); expiry = undefined }
  if (resend) { clearTimeout(resend); resend = undefined }
  clearPollTimer()
  clearGoogleSlotRuntime({ clearUrl: true, clearState: true })
  clearCloudLoginRuntime({ clearFallbackNotice: true, resetModeSwitch: true })
  session = null; credential.value = ''; code.value = ''; operationID.value = ''
  challengeSent.value = false; cooldown.value = false; consent.value = false; nonRefundableConsent.value = false; submitted.value = false; failure.value = ''; busy.value = false
}
const ensureCloudLoginBannerTicker = () => {
  if (cloudLoginCountdownTimer) return
  cloudLoginNowMs.value = Date.now()
  cloudLoginCountdownTimer = setInterval(() => {
    cloudLoginNowMs.value = Date.now()
    if (!showCloudLoginResumeBanner.value && !cloudLoginModalOpen.value) {
      if (cloudLoginCountdownTimer) {
        clearInterval(cloudLoginCountdownTimer)
        cloudLoginCountdownTimer = undefined
      }
    }
  }, 1000)
}
const fetchEligibility = async (targetGen = generation) => {
  if (props.order.children?.length) return
  try {
    const result = props.guestAuth
      ? await guestOrderAPI.subscriptionAuthorization(props.order.order_no, props.guestAuth)
      : await userOrderAPI.subscriptionAuthorization(props.order.order_no)
    if (targetGen !== generation) return
    eligibility.value = result.data.data
    const stage = fulfillmentProgress.value?.stage
    if (
      submitted.value &&
      eligibility.value?.eligible &&
      (stage === 'credential_expired' || stage === 'google_session_expired' || stage === 'cloud_login_timeout')
    ) {
      reset()
      targetGen = generation
    }
    if (!canSubmitForm.value) {
      if (googleSlot.value) {
        clearGoogleSlotRuntime({ clearUrl: true, clearState: true })
      }
      if (cloudLoginSession.value || cloudLoginModalOpen.value) {
        clearCloudLoginRuntime({ clearFallbackNotice: true })
      }
    } else if (stage === 'awaiting_cloud_login') {
      ensureCloudLoginBannerTicker()
    }
    clearPollTimer()
    if (shouldPollFulfillmentOrder(props.order.status, eligibility.value?.fulfillment_progress)) {
      pollTimer = setTimeout(() => {
        if (targetGen === generation) void fetchEligibility(targetGen)
      }, 5000)
    }
  } catch {
    if (targetGen !== generation) return
    eligibility.value = null
    if (shouldPollFulfillmentOrder(props.order.status)) {
      clearPollTimer()
      pollTimer = setTimeout(() => void fetchEligibility(targetGen), 5000)
    }
  }
}
// Order polling replaces the object while a buyer is typing the email code.
// Reset sensitive input only when the order or its access identity changes.
watch([() => props.order.order_no, () => props.guestAuth?.email, () => props.guestAuth?.order_password], async () => {
  reset(); eligibility.value = null
  if (props.order.children?.length) return
  await fetchEligibility(generation)
}, { immediate: true })

const ensureOperation = () => {
  if (!operationID.value) operationID.value = `auth_${crypto.randomUUID().replace(/-/g, '')}`
  return operationID.value
}
const openStorefrontAuthorizationSession = async (current: number): Promise<SubscriptionSession> => {
  const payload = { operation_id: ensureOperation(), code: code.value.trim(), consent_purchase: true, consent_cancel_renewal: true }
  const result = props.guestAuth
    ? await guestOrderAPI.openSubscriptionAuthorization(props.order.order_no, props.guestAuth, payload)
    : await userOrderAPI.openSubscriptionAuthorization(props.order.order_no, payload)
  if (current !== generation) throw new Error('stale_generation')
  const validated = validateSubscriptionSession(result.data.data)
  if (!validated) throw new Error('invalid_session')
  session = validated
  if (expiry) clearTimeout(expiry)
  expiry = setTimeout(() => {
    if (current !== generation) return
    if (isGemini.value && googleSlot.value) {
      session = null
      slotExpired.value = true
      clearGoogleSlotRuntime({ clearUrl: true, clearState: false })
      return
    }
    if (isGemini.value && cloudLoginModalOpen.value) {
      session = null
      return
    }
    reset()
    failure.value = t('subscriptionAuthorization.expired')
  }, Math.max(0, Date.parse(validated.expires_at) - Date.now()))
  return validated
}
const sendCode = async () => {
  if (!canSubmitForm.value || !props.guestAuth || busy.value || slotLoading.value || cooldown.value) return
  const current = generation
  busy.value = true; failure.value = ''
  try {
    if (challengeSent.value) { operationID.value = ''; session = null; code.value = '' }
    await guestOrderAPI.challengeSubscriptionAuthorization(props.order.order_no, props.guestAuth, ensureOperation())
    if (current === generation) {
      challengeSent.value = true; cooldown.value = true
      resend = setTimeout(() => { cooldown.value = false }, 60000)
    }
  } catch { if (current === generation) failure.value = t('subscriptionAuthorization.failed') }
  finally { if (current === generation) busy.value = false }
}
const submit = async () => {
  if (busy.value || !consent.value || !nonRefundableConsent.value || !canSubmitForm.value) return
  const validation = validatePlatformCredential(credential.value, eligibility.value?.platform || '')
  if (!validation.ok) { failure.value = t(validation.errorKey); return }
  const platformCredential = validation.credential
  const current = generation
  busy.value = true; failure.value = ''
  try {
    if (!session) {
      await openStorefrontAuthorizationSession(current)
    }
    if (!session || current !== generation) return
    const controller = new AbortController()
    request = controller
    const timeout = setTimeout(() => controller.abort(), 15000)
    let response: Response
    try {
      response = await fetch(session.credential_url, {
        method: 'POST', credentials: 'omit', redirect: 'error', referrerPolicy: 'no-referrer', signal: controller.signal,
        headers: { 'Content-Type': 'application/json', Authorization: `Bearer ${session.session_token}` },
        body: JSON.stringify({ credential: platformCredential }),
      })
    } finally { clearTimeout(timeout) }
    const result = await response.json()
    if (!response.ok || result.ok !== true || result.accepted !== true || result.authorization_id !== session.authorization_id ||
        result.authorization?.credential_present !== true || result.authorization?.execution_scope !== 'inspection_only') throw new Error('submission_unverified')
    if (current === generation) {
      submitted.value = true; session = null; code.value = ''; if (expiry) { clearTimeout(expiry); expiry = undefined }
      void fetchEligibility(current)
    }
  } catch { if (current === generation) failure.value = t('subscriptionAuthorization.failed') }
  finally { if (current === generation) { credential.value = ''; busy.value = false; request = null } }
}

const markGoogleSessionReceived = (current: number, emailMasked = '') => {
  if (current !== generation) return
  receivedGoogleEmailMasked.value = emailMasked
  submitted.value = true
  session = null
  code.value = ''
  if (expiry) { clearTimeout(expiry); expiry = undefined }
  clearGoogleSlotRuntime({ clearUrl: true, clearState: false })
  googleSlot.value = null
  cookieJson.value = ''
  cookieFailure.value = ''
  void fetchEligibility(current)
}

const markGoogleSlotExpired = () => {
  slotExpired.value = true
  clearGoogleSlotRuntime({ clearUrl: true, clearState: false })
}

const startGoogleExtensionDetection = (current: number) => {
  if (extDetector) {
    extDetector.stop()
    extDetector = null
  }
  clearExtPingTimers()
  extDetector = createGoogleExtensionDetector(() => {
    if (current !== generation) return
    extensionReady.value = true
    clearExtPingTimers()
  })
  extDetector.ping()
  for (const delay of [800, 2500]) {
    extPingTimers.push(setTimeout(() => {
      if (current === generation && !extensionReady.value) extDetector?.ping()
    }, delay))
  }
  if (typeof window !== 'undefined') {
    if (extFocusListener) window.removeEventListener('focus', extFocusListener)
    extFocusListener = () => {
      if (current === generation && !extensionReady.value && googleSlot.value && !isSlotExpired.value) {
        extDetector?.ping()
      }
    }
    window.addEventListener('focus', extFocusListener)
  }
}

const recheckGoogleExtension = () => {
  if (!googleSlot.value || isSlotExpired.value) return
  if (!extDetector) {
    startGoogleExtensionDetection(generation)
    return
  }
  extDetector.ping()
}

const scheduleGoogleSlotStatusPoll = (current: number) => {
  if (slotPollTimer) clearTimeout(slotPollTimer)
  slotPollTimer = setTimeout(() => {
    void pollGoogleSessionStatus(current)
  }, GOOGLE_SESSION_POLL_INTERVAL_MS)
}

const pollGoogleSessionStatus = async (current: number) => {
  if (slotPollInFlight || current !== generation || !session || !googleSlot.value || isSlotExpired.value || submitted.value) {
    return
  }
  slotPollInFlight = true
  const controller = new AbortController()
  slotRequest = controller
  const timeout = setTimeout(() => controller.abort(), 15000)
  try {
    const status = await fetchGoogleSessionStatus(session, { signal: controller.signal })
    if (current !== generation || submitted.value) return
    if (status.has_session) {
      markGoogleSessionReceived(current, status.email_masked)
      return
    }
    if (status.expired) {
      markGoogleSlotExpired()
      return
    }
    if (status.expires_at && Number.isFinite(Date.parse(status.expires_at)) && googleSlot.value) {
      googleSlot.value = { ...googleSlot.value, expires_at: status.expires_at }
    }
  } catch (err) {
    if (current !== generation) return
    if (err instanceof GoogleSessionHttpError && (err.status === 401 || err.status === 403)) {
      session = null
      markGoogleSlotExpired()
      return
    }
  } finally {
    clearTimeout(timeout)
    if (slotRequest === controller) slotRequest = null
    slotPollInFlight = false
    if (current === generation && session && googleSlot.value && !isSlotExpired.value && !submitted.value) {
      scheduleGoogleSlotStatusPoll(current)
    }
  }
}

const activateGoogleSlot = (current: number, slot: GoogleSessionSlot) => {
  if (current !== generation) return
  if (slot.has_session) {
    markGoogleSessionReceived(current)
    return
  }
  clearGoogleSlotRuntime({ clearUrl: false, clearState: false })
  googleSlot.value = slot
  slotExpired.value = false
  slotNowMs.value = Date.now()
  cookieFailure.value = ''
  syncGoogleSessionUrlParams(slot)
  const panelMode = resolveGoogleExtensionPanelMode(slot.extension_download_url, extensionReady.value)
  manualCookieExpanded.value = panelMode.defaultManualExpanded
  startGoogleExtensionDetection(current)
  slotCountdownTimer = setInterval(() => {
    if (current !== generation || !googleSlot.value) return
    slotNowMs.value = Date.now()
    if (formatRemainingCountdown(googleSlot.value.expires_at, slotNowMs.value).expired) {
      markGoogleSlotExpired()
    }
  }, 1000)
  scheduleGoogleSlotStatusPoll(current)
}

const startGoogleSessionSlot = async (forceNew = false) => {
  if (slotLoading.value || cookieSubmitting.value || !canSubmitForm.value) return
  const hasUsableSession = Boolean(session && Date.parse(session.expires_at) > Date.now() + 5000)
  if (!hasUsableSession) {
    if (forceNew && eligibility.value?.guest_proof_required) {
      clearGoogleSlotRuntime({ clearUrl: true, clearState: false })
      googleSlot.value = null
      slotExpired.value = false
      operationID.value = ''
      code.value = ''
      challengeSent.value = false
      failure.value = t('subscriptionAuthorization.expired')
      return
    }
    if (!consent.value || !nonRefundableConsent.value) return
    if (eligibility.value?.guest_proof_required && (!challengeSent.value || code.value.trim().length !== 6)) {
      googleSlot.value = null
      slotExpired.value = false
      failure.value = t('subscriptionAuthorization.expired')
      return
    }
  }
  const current = generation
  slotLoading.value = true
  failure.value = ''
  cookieFailure.value = ''
  try {
    if (!hasUsableSession) {
      if (!eligibility.value?.guest_proof_required) operationID.value = ''
      await openStorefrontAuthorizationSession(current)
    }
    if (!session || current !== generation) return
    const fetchSlot = async (activeSession: SubscriptionSession) => {
      const controller = new AbortController()
      slotRequest = controller
      const timeout = setTimeout(() => controller.abort(), 15000)
      try {
        return await requestGoogleSessionSlot(activeSession, { forceNew, signal: controller.signal })
      } finally {
        clearTimeout(timeout)
        if (slotRequest === controller) slotRequest = null
      }
    }
    let slot: GoogleSessionSlot
    try {
      slot = await fetchSlot(session)
    } catch (err) {
      if (
        err instanceof GoogleSessionHttpError &&
        (err.status === 401 || err.status === 403) &&
        !eligibility.value?.guest_proof_required &&
        current === generation
      ) {
        session = null
        operationID.value = ''
        const refreshed = await openStorefrontAuthorizationSession(current)
        slot = await fetchSlot(refreshed)
      } else {
        throw err
      }
    }
    if (current === generation) {
      activateGoogleSlot(current, slot)
    }
  } catch {
    if (current === generation) {
      failure.value = t('subscriptionAuthorization.gemini.slotFailed')
    }
  } finally {
    if (current === generation) slotLoading.value = false
  }
}

const submitGoogleCookies = async () => {
  if (cookieSubmitting.value || slotLoading.value || !googleSlot.value || isSlotExpired.value || !session) return
  const validation = validateGoogleCookieJson(cookieJson.value)
  if (!validation.ok) {
    cookieFailure.value = t(validation.errorKey)
    return
  }
  const current = generation
  const activeSession = session
  const activeSlotId = googleSlot.value.session_id
  cookieSubmitting.value = true
  cookieFailure.value = ''
  const controller = new AbortController()
  slotRequest = controller
  const timeout = setTimeout(() => controller.abort(), 15000)
  try {
    await submitGoogleSessionCookies(activeSession, activeSlotId, validation.cookies, { signal: controller.signal })
    if (current === generation) {
      markGoogleSessionReceived(current)
    }
  } catch (err) {
    if (current !== generation) return
    if (err instanceof GoogleSessionHttpError && (err.status === 401 || err.status === 403 || err.status === 410)) {
      if (err.status === 401 || err.status === 403) session = null
      markGoogleSlotExpired()
      cookieFailure.value = t('subscriptionAuthorization.gemini.slotExpiredNotice')
    } else {
      cookieFailure.value = t('subscriptionAuthorization.gemini.cookieSubmitFailed')
    }
  } finally {
    clearTimeout(timeout)
    if (slotRequest === controller) slotRequest = null
    if (current === generation) {
      cookieJson.value = ''
      cookieSubmitting.value = false
    }
  }
}

const onManualCookieToggle = (event: Event) => {
  manualCookieExpanded.value = (event.currentTarget as HTMLDetailsElement).open
}

const onFallbackExtensionToggle = (event: Event) => {
  fallbackExtensionExpanded.value = (event.currentTarget as HTMLDetailsElement).open
}

const startCloudLoginRetryTimer = (seconds: number) => {
  if (cloudLoginRetryTimer) {
    clearInterval(cloudLoginRetryTimer)
    cloudLoginRetryTimer = undefined
  }
  cloudLoginRetryRemainingSec.value = Math.max(0, Math.ceil(seconds))
  if (cloudLoginRetryRemainingSec.value <= 0) return
  cloudLoginRetryTimer = setInterval(() => {
    if (cloudLoginRetryRemainingSec.value <= 1) {
      cloudLoginRetryRemainingSec.value = 0
      if (cloudLoginRetryTimer) {
        clearInterval(cloudLoginRetryTimer)
        cloudLoginRetryTimer = undefined
      }
      return
    }
    cloudLoginRetryRemainingSec.value -= 1
  }, 1000)
}

const resolveCloudLoginDegradedMessageKey = (err: GoogleCloudLoginHttpError): string => {
  const codeUpper = err.errorCode.toUpperCase()
  if (
    err.status === 409 ||
    codeUpper.includes('ALREADY_ACTIVE') ||
    codeUpper.includes('BUSY') ||
    codeUpper.includes('COOLDOWN') ||
    err.status === 429
  ) {
    return 'subscriptionAuthorization.gemini.cloudLogin.degradedBusy'
  }
  return 'subscriptionAuthorization.gemini.cloudLogin.degradedUnavailable'
}

const ensureActiveAuthorizationSessionForCloudLogin = async (
  current: number,
  options: { autoConsentMemberOnResume?: boolean } = {},
): Promise<SubscriptionSession | null> => {
  const hasUsableSession = Boolean(session && Date.parse(session.expires_at) > Date.now() + 5000)
  if (hasUsableSession && session) return session
  if (eligibility.value?.guest_proof_required) {
    if (!consent.value || !nonRefundableConsent.value || !challengeSent.value || code.value.trim().length !== 6) {
      failure.value = t('subscriptionAuthorization.gemini.cloudLogin.guestVerifyFirst')
      return null
    }
  } else {
    if (options.autoConsentMemberOnResume) {
      consent.value = true
      nonRefundableConsent.value = true
    }
    if (!consent.value || !nonRefundableConsent.value) {
      return null
    }
    operationID.value = ''
  }
  return openStorefrontAuthorizationSession(current)
}

const startGeminiCloudLogin = async () => {
  if (cloudLoginStarting.value || cloudLoginCancelling.value || slotLoading.value || !canSubmitForm.value) return
  if (cloudLoginRetryRemainingSec.value > 0) return
  const current = generation
  cloudLoginStarting.value = true
  failure.value = ''
  cloudLoginDegraded.value = null
  try {
    const activeSession = await ensureActiveAuthorizationSessionForCloudLogin(current)
    if (!activeSession || current !== generation) return
    const runStart = async (targetSession: SubscriptionSession) => {
      const controller = new AbortController()
      cloudLoginRequest = controller
      const timeout = setTimeout(() => controller.abort(), 15000)
      try {
        return await startGoogleCloudLogin(targetSession, { signal: controller.signal })
      } finally {
        clearTimeout(timeout)
        if (cloudLoginRequest === controller) cloudLoginRequest = null
      }
    }
    let started
    try {
      started = await runStart(activeSession)
    } catch (err) {
      if (
        err instanceof GoogleCloudLoginHttpError &&
        (err.status === 401 || err.status === 403) &&
        !err.fallbackToExtension &&
        !eligibility.value?.guest_proof_required &&
        current === generation
      ) {
        session = null
        operationID.value = ''
        const refreshed = await openStorefrontAuthorizationSession(current)
        started = await runStart(refreshed)
      } else {
        throw err
      }
    }
    if (current !== generation) return
    cloudLoginSession.value = {
      wsUrl: started.ws_url,
      wsProtocol: started.ws_protocol,
      wsTicket: started.ws_ticket,
      expiresAt: started.expires_at,
      timeoutSec: started.timeout_sec,
      attemptNo: started.attempt_no,
      maxAttempts: started.max_attempts,
    }
    cloudLoginServerExpiresAt.value = started.expires_at
    cloudLoginModalOpen.value = true
    ensureCloudLoginBannerTicker()
  } catch (err) {
    if (current !== generation) return
    if (err instanceof GoogleCloudLoginHttpError && (err.status === 409 || err.status === 429 || err.status === 503 || err.fallbackToExtension)) {
      cloudLoginDegraded.value = {
        messageKey: resolveCloudLoginDegradedMessageKey(err),
        retryAfterSec: err.retryAfterSec,
        serverMessage: err.serverMessage,
      }
      startCloudLoginRetryTimer(err.retryAfterSec)
    } else {
      failure.value = t('subscriptionAuthorization.gemini.cloudLogin.startFailed')
    }
  } finally {
    if (current === generation) cloudLoginStarting.value = false
  }
}

const reconnectGeminiCloudLoginTicket = async (): Promise<GoogleCloudLoginReconnectResult> => {
  const current = generation
  const activeSession = await ensureActiveAuthorizationSessionForCloudLogin(current, {
    autoConsentMemberOnResume: true,
  })
  if (!activeSession || current !== generation) {
    throw new Error('cloud_login_session_unavailable')
  }
  const runReconnect = async (targetSession: SubscriptionSession) => {
    const controller = new AbortController()
    cloudLoginRequest = controller
    const timeout = setTimeout(() => controller.abort(), 15000)
    try {
      return await reconnectGoogleCloudLogin(targetSession, { signal: controller.signal })
    } finally {
      clearTimeout(timeout)
      if (cloudLoginRequest === controller) cloudLoginRequest = null
    }
  }
  try {
    return await runReconnect(activeSession)
  } catch (err) {
    if (
      err instanceof GoogleCloudLoginHttpError &&
      (err.status === 401 || err.status === 403) &&
      !eligibility.value?.guest_proof_required &&
      current === generation
    ) {
      session = null
      operationID.value = ''
      const refreshed = await openStorefrontAuthorizationSession(current)
      return runReconnect(refreshed)
    }
    throw err
  }
}

const resumeGeminiCloudLogin = async () => {
  if (cloudLoginStarting.value || cloudLoginCancelling.value || !canSubmitForm.value) return
  const current = generation
  cloudLoginStarting.value = true
  failure.value = ''
  cloudLoginDegraded.value = null
  try {
    const reconnected = await reconnectGeminiCloudLoginTicket()
    if (current !== generation) return
    cloudLoginSession.value = {
      wsUrl: reconnected.ws_url,
      wsProtocol: reconnected.ws_protocol,
      wsTicket: reconnected.ws_ticket,
      expiresAt: reconnected.expires_at,
      timeoutSec: reconnected.timeout_sec,
      attemptNo: cloudLoginSession.value?.attemptNo ?? 1,
      maxAttempts: cloudLoginSession.value?.maxAttempts ?? 3,
    }
    cloudLoginServerExpiresAt.value = reconnected.expires_at
    cloudLoginModalOpen.value = true
    ensureCloudLoginBannerTicker()
  } catch (err) {
    if (current !== generation) return
    if (err instanceof GoogleCloudLoginHttpError && (err.status === 409 || err.status === 429 || err.status === 503)) {
      cloudLoginDegraded.value = {
        messageKey: resolveCloudLoginDegradedMessageKey(err),
        retryAfterSec: err.retryAfterSec,
        serverMessage: err.serverMessage,
      }
      startCloudLoginRetryTimer(err.retryAfterSec)
    } else {
      cloudLoginSession.value = null
      failure.value = t('subscriptionAuthorization.gemini.cloudLogin.resumeFailed')
      void fetchEligibility(current)
    }
  } finally {
    if (current === generation) cloudLoginStarting.value = false
  }
}

const cancelGeminiCloudLogin = async (switchToExtension = false) => {
  if (cloudLoginCancelling.value) return
  const current = generation
  cloudLoginCancelling.value = true
  cloudLoginModalOpen.value = false
  failure.value = ''
  try {
    const activeSession = await ensureActiveAuthorizationSessionForCloudLogin(current, {
      autoConsentMemberOnResume: true,
    })
    if (activeSession && current === generation) {
      const controller = new AbortController()
      cloudLoginRequest = controller
      const timeout = setTimeout(() => controller.abort(), 15000)
      try {
        await cancelGoogleCloudLogin(activeSession, { signal: controller.signal })
      } finally {
        clearTimeout(timeout)
        if (cloudLoginRequest === controller) cloudLoginRequest = null
      }
    }
  } catch {
    // Ignore cancel errors if already timed out or finished
  } finally {
    if (current === generation) {
      clearCloudLoginRuntime({ clearFallbackNotice: switchToExtension })
      if (switchToExtension) {
        userSwitchedToExtension.value = true
        fallbackExtensionExpanded.value = true
      }
      void fetchEligibility(current)
    }
  }
}

const checkCloudLoginResumeStatus = async (): Promise<CloudLoginResumeCheckResult> => {
  const current = generation
  try {
    const result = props.guestAuth
      ? await guestOrderAPI.subscriptionAuthorization(props.order.order_no, props.guestAuth)
      : await userOrderAPI.subscriptionAuthorization(props.order.order_no)
    if (current !== generation) return { done: false, stillAwaiting: false }
    eligibility.value = result.data.data
    const progress = result.data.data?.fulfillment_progress as FulfillmentProgress | null | undefined
    const stage = String(progress?.stage || '').trim().toLowerCase()
    if (
      progress?.authorization_submitted === true ||
      stage === 'queued' ||
      stage === 'processing' ||
      stage === 'executing' ||
      stage === 'awaiting_3ds' ||
      stage === 'awaiting_region_confirm' ||
      stage === 'delivered' ||
      stage === 'completed'
    ) {
      return { done: true, stillAwaiting: false }
    }
    if (stage === 'cloud_login_timeout') {
      return { done: false, stillAwaiting: false, expired: true }
    }
  } catch {
    // Ignore transient eligibility check failures and fall through to capabilities/reconnect
  }
  if (session && Date.parse(session.expires_at) > Date.now() + 5000) {
    try {
      const caps = await fetchGoogleCloudLoginCapabilities(session)
      if (caps.expires_at) {
        cloudLoginServerExpiresAt.value = caps.expires_at
      }
    } catch {
      // Ignore transient capability check errors
    }
  }
  return { done: false, stillAwaiting: true }
}

const onCloudLoginModalDone = ({ email }: { email: string }) => {
  const current = generation
  clearCloudLoginRuntime({ clearFallbackNotice: true })
  markGoogleSessionReceived(current, email)
}

const onCloudLoginModalTimeout = () => {
  const current = generation
  clearCloudLoginRuntime({ clearFallbackNotice: false })
  failure.value = t('subscriptionAuthorization.gemini.cloudLogin.timeoutNotice')
  void fetchEligibility(current)
}

const onCloudLoginModalCancelled = () => {
  const current = generation
  clearCloudLoginRuntime({ clearFallbackNotice: false })
  void fetchEligibility(current)
}

const onCloudLoginModalSwitchExtension = () => {
  const current = generation
  clearCloudLoginRuntime({ clearFallbackNotice: true })
  userSwitchedToExtension.value = true
  fallbackExtensionExpanded.value = true
  void fetchEligibility(current)
}

const onCloudLoginModalEnded = () => {
  const current = generation
  clearCloudLoginRuntime({ clearFallbackNotice: false })
  void fetchEligibility(current)
}

const onCloudLoginModalMinimize = () => {
  cloudLoginModalOpen.value = false
  ensureCloudLoginBannerTicker()
}

const onCloudLoginUpdateExpires = ({ expiresAt, timeoutSec }: { expiresAt: string; timeoutSec?: number }) => {
  cloudLoginServerExpiresAt.value = expiresAt
  if (cloudLoginSession.value) {
    cloudLoginSession.value = {
      ...cloudLoginSession.value,
      expiresAt,
      timeoutSec: timeoutSec || cloudLoginSession.value.timeoutSec,
    }
  }
}

const switchToExtensionModeNow = () => {
  cloudLoginDegraded.value = null
  cloudLoginRetryRemainingSec.value = 0
  failure.value = ''
  userSwitchedToExtension.value = true
  fallbackExtensionExpanded.value = true
}

const switchBackToCloudLoginMode = () => {
  failure.value = ''
  userSwitchedToExtension.value = false
  fallbackExtensionExpanded.value = false
}

onBeforeUnmount(reset)
</script>

<template>
  <template v-if="order.children?.length">
    <SubscriptionAuthorizationPanel v-for="child in order.children" :key="child.order_no" :order="child" :guest-auth="guestAuth" />
  </template>
  <section v-else-if="canSubmitForm || fulfillmentProgress || submitted" class="my-4 rounded-xl border bg-card p-5" :aria-label="panelTitle">
    <div class="flex flex-wrap items-center justify-between gap-2">
      <h2 class="text-base font-semibold">{{ panelTitle }}</h2>
      <span v-if="fulfillmentProgress" class="rounded-full border px-2.5 py-0.5 text-xs font-medium">
        {{ t(`subscriptionAuthorization.stages.${fulfillmentProgress.stage}`, fulfillmentProgress.stage) }}
      </span>
    </div>
    <p v-if="usesAuthorization" class="mt-2 text-sm text-muted-foreground">{{ t('subscriptionAuthorization.description', { order: order.order_no }) }}</p>
    <p v-if="fulfillmentProgress && (nextActionMessageKey || fulfillmentProgress.updated_at)" class="mt-1 text-xs text-muted-foreground">
      <template v-if="nextActionMessageKey">{{ t(nextActionMessageKey) }}</template>
      <span v-if="fulfillmentProgress.updated_at" :class="nextActionMessageKey ? 'ml-2 font-mono' : 'font-mono'">
        {{ t('subscriptionAuthorization.updatedAt', { time: new Date(fulfillmentProgress.updated_at).toLocaleString() }) }}
      </span>
    </p>
    <ol class="mt-4 grid gap-2" :class="usesAuthorization ? 'sm:grid-cols-4' : 'sm:grid-cols-3'" :aria-label="t('subscriptionAuthorization.progressTitle')">
      <li
        v-for="(step, idx) in progressSteps"
        :key="step.key"
        :aria-current="step.state === 'active' ? 'step' : undefined"
        class="rounded-lg border px-3 py-2 text-xs"
        :class="step.state === 'done' ? 'border-emerald-500/40 bg-emerald-500/5 text-emerald-700 dark:text-emerald-300' : step.state === 'active' ? 'border-primary/50 bg-primary/5 font-medium text-foreground' : 'border-border text-muted-foreground'"
      >
        <span class="mr-1 font-mono">{{ idx + 1 }}.</span>{{ t(`subscriptionAuthorization.steps.${step.key}`) }}
      </li>
    </ol>
    <div v-if="canSubmitForm" class="mt-4 rounded-lg border border-amber-500/40 bg-amber-500/5 px-3.5 py-2.5 text-xs text-amber-800 dark:text-amber-300">
      {{ t('subscriptionAuthorization.nonRefundableNotice') }}
    </div>
    <p
      v-if="stageNotice"
      role="status"
      aria-live="polite"
      class="mt-4 rounded-lg border px-3.5 py-2.5 text-sm"
      :class="stageNotice.tone === 'info'
        ? 'border-sky-500/40 bg-sky-500/5 text-sky-900 dark:text-sky-200'
        : stageNotice.tone === 'success'
          ? 'border-emerald-500/40 bg-emerald-500/5 text-emerald-800 dark:text-emerald-200'
          : 'border-amber-500/40 bg-amber-500/5 text-amber-800 dark:text-amber-300'"
    >
      {{ t(stageNotice.messageKey) }}
    </p>

    <!-- Gemini dual-mode authorization (Plugin-free Cloud Login preferred + automatic Extension/Cookie fallback) -->
    <div v-if="canSubmitForm && isGemini" class="mt-4 space-y-4">
      <!-- Active Cloud Login Recovery Banner (refresh / minimized state) -->
      <div
        v-if="showCloudLoginResumeBanner"
        role="status"
        aria-live="polite"
        data-cloud-login-resume-banner
        class="rounded-xl border border-emerald-500/45 bg-emerald-500/10 px-4 py-3.5 text-sm text-emerald-950 dark:text-emerald-100"
      >
        <div class="flex flex-wrap items-center justify-between gap-2">
          <div class="flex items-center gap-2 font-semibold">
            <span aria-hidden="true" class="inline-block h-2.5 w-2.5 animate-pulse rounded-full bg-emerald-500" />
            <span>{{ t('subscriptionAuthorization.gemini.cloudLogin.resumeBannerTitle') }}</span>
          </div>
          <span
            v-if="cloudLoginBannerExpiresAt && !cloudLoginBannerCountdown.expired"
            class="rounded-full border border-emerald-500/40 bg-background/80 px-2.5 py-0.5 font-mono text-xs font-semibold tabular-nums text-emerald-800 dark:text-emerald-200"
          >
            {{ t('subscriptionAuthorization.gemini.cloudLogin.resumeCountdown', { time: cloudLoginBannerCountdown.formatted }) }}
          </span>
        </div>
        <p class="mt-1.5 text-xs leading-relaxed opacity-90">
          {{ t('subscriptionAuthorization.gemini.cloudLogin.resumeBannerBody') }}
        </p>
        <div class="mt-3 flex flex-wrap items-center gap-2">
          <button
            type="button"
            class="inline-flex h-10 items-center justify-center rounded-lg bg-emerald-600 px-4 text-xs font-semibold text-white transition-colors hover:bg-emerald-500 disabled:opacity-50"
            :disabled="cloudLoginStarting || cloudLoginCancelling"
            data-cloud-login-resume-open
            @click="resumeGeminiCloudLogin"
          >
            {{ t(cloudLoginStarting ? 'subscriptionAuthorization.gemini.cloudLogin.openingWindow' : 'subscriptionAuthorization.gemini.cloudLogin.resumeOpenButton') }}
          </button>
          <button
            type="button"
            class="inline-flex h-10 items-center justify-center rounded-lg border border-border bg-background px-3.5 text-xs font-medium text-foreground transition-colors hover:bg-secondary disabled:opacity-50"
            :disabled="cloudLoginStarting || cloudLoginCancelling"
            data-cloud-login-resume-cancel
            @click="cancelGeminiCloudLogin(true)"
          >
            {{ t(cloudLoginCancelling ? 'subscriptionAuthorization.gemini.cloudLogin.cancelling' : 'subscriptionAuthorization.gemini.cloudLogin.cancelAndSwitchButton') }}
          </button>
        </div>
      </div>

      <!-- Mode 1: Plugin-Free Cloud Login Primary Card (when cloud_login_available === true and preferred) -->
      <template v-if="!googleSlot && showCloudLoginPrimary">
        <div
          class="rounded-xl border-2 border-emerald-500/45 bg-emerald-500/[0.04] p-4 dark:border-emerald-400/40"
          data-gemini-cloud-login-primary
        >
          <div class="flex flex-wrap items-start justify-between gap-2">
            <div class="space-y-1">
              <div class="flex flex-wrap items-center gap-2">
                <h3 class="inline-flex items-center gap-1.5 text-sm font-bold text-foreground sm:text-base">
                  <Sparkles class="h-4 w-4 text-emerald-600 dark:text-emerald-400" aria-hidden="true" />
                  <span>{{ t('subscriptionAuthorization.gemini.cloudLogin.cardTitle') }}</span>
                </h3>
                <span
                  class="inline-flex items-center gap-1 rounded-full border border-emerald-500/40 bg-emerald-500/15 px-2.5 py-0.5 text-[11px] font-semibold text-emerald-800 dark:text-emerald-200"
                >
                  <Smartphone class="h-3 w-3 shrink-0" aria-hidden="true" />
                  {{ t('subscriptionAuthorization.gemini.cloudLogin.recommendedBadge') }}
                </span>
              </div>
              <p class="text-xs leading-relaxed text-muted-foreground">
                {{ t('subscriptionAuthorization.gemini.cloudLogin.cardDescription') }}
              </p>
            </div>
          </div>

          <div class="mt-3 flex items-start gap-2 rounded-lg border border-emerald-500/30 bg-background/70 px-3 py-2 text-xs text-emerald-900 dark:text-emerald-200">
            <ShieldCheck class="mt-0.5 h-4 w-4 shrink-0 text-emerald-600 dark:text-emerald-400" aria-hidden="true" />
            <span>{{ t('subscriptionAuthorization.gemini.cloudLogin.privacyPromise') }}</span>
          </div>

          <!-- Runtime 409 / 429 / 503 Graceful Degradation Banner -->
          <div
            v-if="cloudLoginDegraded"
            role="alert"
            data-cloud-login-degraded-alert
            class="mt-3 rounded-lg border border-amber-500/50 bg-amber-500/10 px-3.5 py-3 text-xs text-amber-950 dark:text-amber-200"
          >
            <p class="font-semibold">{{ t(cloudLoginDegraded.messageKey) }}</p>
            <p v-if="cloudLoginDegraded.serverMessage" class="mt-1 opacity-90">
              {{ cloudLoginDegraded.serverMessage }}
            </p>
            <div class="mt-2.5 flex flex-wrap items-center gap-2">
              <button
                type="button"
                class="inline-flex h-10 items-center justify-center rounded-lg border border-amber-500/50 bg-background px-3 text-xs font-medium text-foreground transition-colors hover:bg-secondary disabled:opacity-50"
                :disabled="cloudLoginStarting || cloudLoginRetryRemainingSec > 0"
                data-cloud-login-degraded-retry
                @click="startGeminiCloudLogin"
              >
                {{
                  cloudLoginRetryRemainingSec > 0
                    ? t('subscriptionAuthorization.gemini.cloudLogin.retryAfterSeconds', { seconds: cloudLoginRetryRemainingSec })
                    : t('subscriptionAuthorization.gemini.cloudLogin.retryCloudLoginLater')
                }}
              </button>
              <button
                type="button"
                class="inline-flex h-10 items-center justify-center rounded-lg bg-primary px-3.5 text-xs font-semibold text-primary-foreground"
                data-cloud-login-degraded-switch
                @click="switchToExtensionModeNow"
              >
                {{ t('subscriptionAuthorization.gemini.cloudLogin.switchExtensionNow') }}
              </button>
            </div>
          </div>

          <form class="mt-4 space-y-3.5" @submit.prevent="startGeminiCloudLogin">
            <div v-if="eligibility?.guest_proof_required" class="flex flex-wrap items-end gap-3">
              <div class="text-sm">
                <label :for="emailCodeInputId" class="block">{{ t('subscriptionAuthorization.emailCode') }}</label>
                <input :id="emailCodeInputId" v-model="code" class="mt-1 block h-10 rounded-md border bg-background px-3" inputmode="numeric" autocomplete="one-time-code" maxlength="6" :disabled="busy || cloudLoginStarting || slotLoading" />
              </div>
              <button type="button" class="h-10 rounded-md border px-3 text-sm" :disabled="busy || cloudLoginStarting || slotLoading || cooldown" @click="sendCode">{{ t(cooldown ? 'subscriptionAuthorization.codeSent' : 'subscriptionAuthorization.sendCode') }}</button>
            </div>
            <label class="flex items-start gap-2 text-sm">
              <input v-model="consent" type="checkbox" class="mt-1" :disabled="cloudLoginStarting || slotLoading" />
              <span>{{ consentLabel }}</span>
            </label>
            <label class="flex items-start gap-2 text-sm">
              <input v-model="nonRefundableConsent" type="checkbox" class="mt-1" :disabled="cloudLoginStarting || slotLoading" />
              <span>{{ t('subscriptionAuthorization.nonRefundableConsent') }}</span>
            </label>
            <p v-if="failure" role="alert" class="text-sm text-destructive">{{ failure }}</p>
            <div class="flex flex-wrap items-center gap-2.5">
              <button
                type="submit"
                class="inline-flex h-10 items-center justify-center rounded-lg bg-emerald-600 px-4 text-sm font-semibold text-white transition-colors hover:bg-emerald-500 disabled:opacity-50"
                data-gemini-cloud-login-start-btn
                :disabled="cloudLoginStarting || cloudLoginRetryRemainingSec > 0 || !consent || !nonRefundableConsent || (eligibility?.guest_proof_required && (!challengeSent || code.length !== 6))"
              >
                {{ t(cloudLoginStarting ? 'subscriptionAuthorization.gemini.cloudLogin.openingWindow' : 'subscriptionAuthorization.gemini.cloudLogin.startButton') }}
              </button>
            </div>
          </form>
        </div>

        <!-- Collapsed Alternative: Browser Extension / Manual Cookie Import -->
        <details
          :open="fallbackExtensionExpanded"
          class="rounded-xl border border-border bg-background/60 px-4 py-3"
          data-gemini-extension-fallback-details
          @toggle="onFallbackExtensionToggle"
        >
          <summary class="cursor-pointer text-sm font-medium text-foreground">
            {{ t('subscriptionAuthorization.gemini.cloudLogin.extensionFallbackSummary') }}
          </summary>
          <div class="mt-3 space-y-3 border-t border-border/70 pt-3">
            <p class="text-xs leading-relaxed text-muted-foreground">
              {{ t('subscriptionAuthorization.gemini.guideBody') }}
            </p>
            <div class="flex flex-wrap items-center gap-2.5">
              <button
                type="button"
                class="inline-flex h-10 items-center justify-center rounded-md bg-primary px-4 text-xs font-semibold text-primary-foreground disabled:opacity-50"
                data-gemini-fallback-start-slot-btn
                :disabled="slotLoading || cloudLoginStarting || !consent || !nonRefundableConsent || (eligibility?.guest_proof_required && (!challengeSent || code.length !== 6))"
                @click="startGoogleSessionSlot(false)"
              >
                {{ t(slotLoading ? 'subscriptionAuthorization.gemini.startingSlot' : 'subscriptionAuthorization.gemini.startSlot') }}
              </button>
              <button
                type="button"
                class="inline-flex h-10 items-center justify-center rounded-md border border-border bg-background px-3 text-xs font-medium text-foreground"
                @click="switchToExtensionModeNow"
              >
                {{ t('subscriptionAuthorization.gemini.cloudLogin.switchExtensionViewButton') }}
              </button>
            </div>
          </div>
        </details>
      </template>

      <!-- Mode 2: Existing 30-Minute Session Slot / Extension & Manual Cookie Mode (smooth fallback & zero regression) -->
      <template v-else>
        <div
          v-if="cloudLoginAvailable && !googleSlot"
          class="flex flex-wrap items-center justify-between gap-2 rounded-lg border border-emerald-500/35 bg-emerald-500/5 px-3.5 py-2.5 text-xs text-emerald-900 dark:text-emerald-200"
        >
          <span>{{ t('subscriptionAuthorization.gemini.cloudLogin.switchBackHint') }}</span>
          <button
            type="button"
            class="font-semibold text-emerald-700 underline underline-offset-2 dark:text-emerald-300"
            @click="switchBackToCloudLoginMode"
          >
            {{ t('subscriptionAuthorization.gemini.cloudLogin.switchBackButton') }}
          </button>
        </div>

        <div class="rounded-lg border border-border bg-muted/30 px-3.5 py-2.5 text-xs leading-relaxed text-muted-foreground">
          <p class="font-medium text-foreground">{{ t('subscriptionAuthorization.gemini.guideTitle') }}</p>
          <p class="mt-1">{{ t('subscriptionAuthorization.gemini.guideBody') }}</p>
        </div>

        <form v-if="!googleSlot" class="space-y-4" @submit.prevent="startGoogleSessionSlot(false)">
          <div v-if="eligibility?.guest_proof_required" class="flex flex-wrap items-end gap-3">
            <div class="text-sm">
              <label :for="emailCodeInputId" class="block">{{ t('subscriptionAuthorization.emailCode') }}</label>
              <input :id="emailCodeInputId" v-model="code" class="mt-1 block h-10 rounded-md border bg-background px-3" inputmode="numeric" autocomplete="one-time-code" maxlength="6" :disabled="busy || slotLoading" />
            </div>
            <button type="button" class="h-10 rounded-md border px-3 text-sm" :disabled="busy || slotLoading || cooldown" @click="sendCode">{{ t(cooldown ? 'subscriptionAuthorization.codeSent' : 'subscriptionAuthorization.sendCode') }}</button>
          </div>
          <label class="flex items-start gap-2 text-sm">
            <input v-model="consent" type="checkbox" class="mt-1" :disabled="slotLoading" />
            <span>{{ consentLabel }}</span>
          </label>
          <label class="flex items-start gap-2 text-sm">
            <input v-model="nonRefundableConsent" type="checkbox" class="mt-1" :disabled="slotLoading" />
            <span>{{ t('subscriptionAuthorization.nonRefundableConsent') }}</span>
          </label>
          <p v-if="failure" role="alert" class="text-sm text-destructive">{{ failure }}</p>
          <button
            type="submit"
            class="h-10 rounded-md bg-primary px-4 text-sm text-primary-foreground disabled:opacity-50"
            :disabled="slotLoading || !consent || !nonRefundableConsent || (eligibility?.guest_proof_required && (!challengeSent || code.length !== 6))"
          >
            {{ t(slotLoading ? 'subscriptionAuthorization.gemini.startingSlot' : 'subscriptionAuthorization.gemini.startSlot') }}
          </button>
        </form>

        <div v-else class="space-y-4">
          <!-- Session slot status & 30-minute countdown -->
          <div
            class="flex flex-wrap items-center justify-between gap-3 rounded-lg border px-3.5 py-3 text-sm"
            :class="isSlotExpired
              ? 'border-amber-500/40 bg-amber-500/5 text-amber-800 dark:text-amber-300'
              : 'border-emerald-500/40 bg-emerald-500/5 text-emerald-900 dark:text-emerald-200'"
          >
            <div class="space-y-0.5">
              <p v-if="isSlotExpired" role="alert" class="font-medium">
                {{ t('subscriptionAuthorization.gemini.slotExpiredNotice') }}
              </p>
              <template v-else>
                <p class="font-medium">
                  {{ t('subscriptionAuthorization.gemini.slotActiveLabel') }}
                  <span class="ml-2 font-mono tabular-nums">{{ t('subscriptionAuthorization.gemini.slotCountdown', { time: slotCountdown.formatted }) }}</span>
                </p>
                <p class="text-xs opacity-80">{{ t('subscriptionAuthorization.gemini.slotPollingHint') }}</p>
              </template>
            </div>
            <button
              v-if="isSlotExpired"
              type="button"
              class="h-9 rounded-md bg-primary px-3.5 text-xs font-medium text-primary-foreground disabled:opacity-50"
              :disabled="slotLoading"
              @click="startGoogleSessionSlot(true)"
            >
              {{ t(slotLoading ? 'subscriptionAuthorization.gemini.reapplyingSlot' : 'subscriptionAuthorization.gemini.reapplySlot') }}
            </button>
          </div>

          <p v-if="failure" role="alert" class="text-sm text-destructive">{{ failure }}</p>

          <!-- Method B: Custom browser extension real-time status or installation guide -->
          <div v-if="!isSlotExpired && googleExtensionPanel.mode === 'extension_ready'" role="status" aria-live="polite" class="rounded-lg border border-emerald-500/40 bg-emerald-500/5 px-3.5 py-3 text-sm text-emerald-900 dark:text-emerald-200">
            <div class="flex items-center gap-2 font-medium">
              <span aria-hidden="true" class="inline-block h-2.5 w-2.5 rounded-full bg-emerald-500" />
              <span>{{ t('subscriptionAuthorization.gemini.extensionConnectedBadge') }}</span>
            </div>
            <p class="mt-1 text-xs leading-relaxed">{{ t('subscriptionAuthorization.gemini.extensionConnectedHint') }}</p>
          </div>

          <div v-else-if="!isSlotExpired && googleExtensionPanel.mode === 'extension_install'" class="rounded-lg border border-border bg-muted/30 px-3.5 py-3 text-xs leading-relaxed text-muted-foreground">
            <p class="font-medium text-foreground">{{ t('subscriptionAuthorization.gemini.extensionGuideTitle') }}</p>
            <p class="mt-1">{{ t('subscriptionAuthorization.gemini.extensionGuideSteps') }}</p>
            <div class="mt-3 flex flex-wrap items-center gap-2.5">
              <a
                :href="googleSlot.extension_download_url"
                target="_blank"
                rel="noopener noreferrer"
                class="inline-flex h-9 items-center rounded-md bg-primary px-3.5 text-xs font-medium text-primary-foreground"
              >
                {{ t('subscriptionAuthorization.gemini.extensionDownloadButton') }}
              </a>
              <button
                type="button"
                class="inline-flex h-9 items-center rounded-md border bg-background px-3 text-xs font-medium text-foreground"
                @click="recheckGoogleExtension"
              >
                {{ t('subscriptionAuthorization.gemini.extensionRecheckButton') }}
              </button>
            </div>
          </div>

          <p
            v-else-if="!isSlotExpired && googleExtensionPanel.mode === 'manual_fallback'"
            class="rounded-lg border border-border bg-muted/30 px-3.5 py-2.5 text-xs text-muted-foreground"
          >
            {{ t('subscriptionAuthorization.gemini.manualFallbackDefaultNotice') }}
          </p>

          <!-- Method A: Manual Google Cookie JSON fallback disclosure -->
          <details
            v-if="!isSlotExpired"
            :open="manualCookieExpanded"
            class="rounded-lg border border-border bg-background/60 px-3.5 py-3"
            @toggle="onManualCookieToggle"
          >
            <summary class="cursor-pointer text-sm font-medium text-foreground">
              {{ t('subscriptionAuthorization.gemini.manualFallbackTitle') }}
            </summary>
            <form class="mt-3 space-y-3" @submit.prevent="submitGoogleCookies">
              <p :id="googleCookieGuideId" class="text-xs leading-relaxed text-muted-foreground">
                {{ t('subscriptionAuthorization.gemini.manualFallbackIntro') }}
              </p>
              <div class="text-sm">
                <label :for="googleCookieInputId" class="block">{{ t('subscriptionAuthorization.gemini.cookieLabel') }}</label>
                <textarea
                  :id="googleCookieInputId"
                  v-model="cookieJson"
                  rows="5"
                  :placeholder="t('subscriptionAuthorization.gemini.cookiePlaceholder')"
                  :aria-describedby="cookieFailure ? `${googleCookieGuideId} ${googleCookieErrorId}` : googleCookieGuideId"
                  :aria-invalid="cookieFailure ? 'true' : undefined"
                  class="mt-1 block w-full rounded-md border bg-background p-3 font-mono text-xs"
                  autocomplete="off"
                  autocorrect="off"
                  autocapitalize="none"
                  spellcheck="false"
                  :disabled="cookieSubmitting"
                  @input="cookieFailure = ''"
                />
              </div>
              <p v-if="cookieFailure" :id="googleCookieErrorId" role="alert" class="text-sm text-destructive">{{ cookieFailure }}</p>
              <button
                type="submit"
                class="h-10 rounded-md bg-primary px-4 text-sm text-primary-foreground disabled:opacity-50"
                :disabled="cookieSubmitting || !cookieJson.trim()"
              >
                {{ t(cookieSubmitting ? 'subscriptionAuthorization.gemini.submittingCookies' : 'subscriptionAuthorization.gemini.submitCookies') }}
              </button>
            </form>
          </details>
        </div>
      </template>

      <!-- Cloud Login Canvas Modal -->
      <GeminiCloudLoginModal
        v-if="cloudLoginSession"
        :open="cloudLoginModalOpen"
        :ws-url="cloudLoginSession.wsUrl"
        :ws-protocol="cloudLoginSession.wsProtocol"
        :ws-ticket="cloudLoginSession.wsTicket"
        :expires-at="cloudLoginSession.expiresAt"
        :timeout-sec="cloudLoginSession.timeoutSec"
        :reconnect-session="reconnectGeminiCloudLoginTicket"
        :cancel-session="() => cancelGeminiCloudLogin(false)"
        :check-resume-status="checkCloudLoginResumeStatus"
        @minimize="onCloudLoginModalMinimize"
        @login-done="onCloudLoginModalDone"
        @timeout="onCloudLoginModalTimeout"
        @cancelled="onCloudLoginModalCancelled"
        @switch-extension="onCloudLoginModalSwitchExtension"
        @ended="onCloudLoginModalEnded"
        @update-expires="onCloudLoginUpdateExpires"
      />
    </div>

    <!-- OpenAI & Grok credential authorization form (zero regression) -->
    <form v-else-if="canSubmitForm" class="mt-4 space-y-4" @submit.prevent="submit">
      <div :id="credentialGuideId" class="rounded-lg border border-border bg-muted/30 px-3.5 py-2.5 text-xs leading-relaxed text-muted-foreground">
        <p class="font-medium text-foreground">
          {{ t(isGrok ? 'subscriptionAuthorization.grok.guideTitle' : 'subscriptionAuthorization.openai.guideTitle') }}
        </p>
        <p class="mt-1">
          {{ t(isGrok ? 'subscriptionAuthorization.grok.guideBody' : 'subscriptionAuthorization.openai.guideBody') }}
        </p>
        <a
          v-if="!isGrok"
          href="https://chatgpt.com/api/auth/session"
          target="_blank"
          rel="noopener noreferrer"
          class="mt-1.5 inline-flex items-center font-medium text-primary underline underline-offset-2"
        >
          {{ t('subscriptionAuthorization.openai.guideLinkLabel') }}
        </a>
      </div>
      <div v-if="eligibility?.guest_proof_required" class="flex flex-wrap items-end gap-3">
        <div class="text-sm">
          <label :for="emailCodeInputId" class="block">{{ t('subscriptionAuthorization.emailCode') }}</label>
          <input :id="emailCodeInputId" v-model="code" class="mt-1 block h-10 rounded-md border bg-background px-3" inputmode="numeric" autocomplete="one-time-code" maxlength="6" :disabled="busy" />
        </div>
        <button type="button" class="h-10 rounded-md border px-3 text-sm" :disabled="busy || cooldown" @click="sendCode">{{ t(cooldown ? 'subscriptionAuthorization.codeSent' : 'subscriptionAuthorization.sendCode') }}</button>
      </div>
      <div class="text-sm">
        <label :for="credentialInputId" class="block">{{ credentialLabel }}</label>
        <textarea
          :id="credentialInputId"
          v-model="credential"
          rows="4"
          :maxlength="MAX_CREDENTIAL_BYTES"
          :placeholder="credentialPlaceholder"
          :aria-describedby="failure ? `${credentialGuideId} ${credentialErrorId}` : credentialGuideId"
          :aria-invalid="failure ? 'true' : undefined"
          class="mt-1 block w-full rounded-md border bg-background p-3 font-mono text-sm"
          autocomplete="off"
          autocorrect="off"
          autocapitalize="none"
          spellcheck="false"
          :disabled="busy"
          @input="failure = ''"
        />
      </div>
      <label class="flex items-start gap-2 text-sm">
        <input v-model="consent" type="checkbox" class="mt-1" :disabled="busy" />
        <span>{{ consentLabel }}</span>
      </label>
      <label class="flex items-start gap-2 text-sm">
        <input v-model="nonRefundableConsent" type="checkbox" class="mt-1" :disabled="busy" />
        <span>{{ t('subscriptionAuthorization.nonRefundableConsent') }}</span>
      </label>
      <p v-if="failure" :id="credentialErrorId" role="alert" class="text-sm text-destructive">{{ failure }}</p>
      <button type="submit" class="h-10 rounded-md bg-primary px-4 text-sm text-primary-foreground disabled:opacity-50" :disabled="busy || !consent || !nonRefundableConsent || !credential || (eligibility?.guest_proof_required && (!challengeSent || code.length !== 6))">{{ t(busy ? 'subscriptionAuthorization.submitting' : 'subscriptionAuthorization.submit') }}</button>
    </form>
    <p v-else-if="effectiveSubmitted && !stageNotice && !fulfillmentProgress?.terminal" role="status" aria-live="polite" class="mt-4 text-sm">{{ submittedStatusMessage }}</p>
  </section>
</template>
