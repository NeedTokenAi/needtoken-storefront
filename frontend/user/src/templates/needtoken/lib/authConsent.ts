export type AuthConsentStage =
  | 'login'
  | 'login_email_verify'
  | 'totp'
  | 'register_email'
  | 'register_complete'
  | 'register_direct'

export interface AuthConsentPolicyLink {
  type: 'terms' | 'user_agreement' | 'privacy' | 'refund'
  to: string
  labelKey: string
}

export const AUTH_CONSENT_POLICY_LINKS: readonly AuthConsentPolicyLink[] = [
  { type: 'terms', to: '/terms', labelKey: 'footer.terms' },
  { type: 'user_agreement', to: '/user-agreement', labelKey: 'footer.userAgreement' },
  { type: 'privacy', to: '/privacy', labelKey: 'footer.privacy' },
  { type: 'refund', to: '/refund-policy', labelKey: 'footer.refundPolicy' },
]

export function shouldShowAuthConsent(stage: AuthConsentStage): boolean {
  return (
    stage === 'login' ||
    stage === 'register_email' ||
    stage === 'register_complete' ||
    stage === 'register_direct'
  )
}

export interface AuthConsentState {
  accepted: boolean
  errorVisible: boolean
  attentionCount: number
}

export interface AuthConsentController {
  readonly state: Readonly<AuthConsentState>
  setAccepted(next: boolean): void
  clearFeedback(): void
  requireConsent(): boolean
  guardAction<T>(action: () => T): T | undefined
  shouldMountSocialOverlay(loading?: boolean): boolean
}

export function createAuthConsentController(onBlocked?: () => void): AuthConsentController {
  const state: AuthConsentState = {
    accepted: false,
    errorVisible: false,
    attentionCount: 0,
  }

  const setAccepted = (next: boolean) => {
    state.accepted = Boolean(next)
    if (state.accepted) {
      state.errorVisible = false
    }
  }

  const clearFeedback = () => {
    state.errorVisible = false
  }

  const requireConsent = (): boolean => {
    if (state.accepted) {
      state.errorVisible = false
      return true
    }
    state.errorVisible = true
    state.attentionCount += 1
    onBlocked?.()
    return false
  }

  const guardAction = <T>(action: () => T): T | undefined => {
    if (!requireConsent()) return undefined
    return action()
  }

  const shouldMountSocialOverlay = (loading = false): boolean => {
    return !state.accepted && !loading
  }

  return {
    get state() {
      return state
    },
    setAccepted,
    clearFeedback,
    requireConsent,
    guardAction,
    shouldMountSocialOverlay,
  }
}
