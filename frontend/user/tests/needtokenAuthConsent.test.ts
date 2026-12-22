import { test } from 'node:test'
import assert from 'node:assert/strict'
import fs from 'node:fs'
import path from 'node:path'
import { fileURLToPath } from 'node:url'
import {
  AUTH_CONSENT_POLICY_LINKS,
  createAuthConsentController,
  shouldShowAuthConsent,
} from '../src/templates/needtoken/lib/authConsent.ts'

const __dirname = path.dirname(fileURLToPath(import.meta.url))
const USER_ROOT = path.resolve(__dirname, '..')

test('auth consent defaults to unchecked and blocks all entry actions with escalating attention ticks', () => {
  let blockedCalls = 0
  const consent = createAuthConsentController(() => {
    blockedCalls += 1
  })

  assert.equal(consent.state.accepted, false)
  assert.equal(consent.state.errorVisible, false)
  assert.equal(consent.state.attentionCount, 0)
  assert.equal(consent.shouldMountSocialOverlay(false), true)
  assert.equal(consent.shouldMountSocialOverlay(true), false)

  let executed = 0
  const runAction = () => {
    executed += 1
    return 'ok'
  }

  // Simulate login, sendRegisterCode, submitRegister, Telegram, and Google overlay clicks while unchecked.
  for (let i = 1; i <= 5; i++) {
    assert.equal(consent.guardAction(runAction), undefined)
    assert.equal(executed, 0)
    assert.equal(blockedCalls, i)
    assert.equal(consent.state.errorVisible, true)
    assert.equal(consent.state.attentionCount, i)
  }
})

test('accepting consent clears errors, unmounts social overlay, persists across tab/step changes, and allows actions', () => {
  const consent = createAuthConsentController()

  assert.equal(consent.requireConsent(), false)
  assert.equal(consent.state.errorVisible, true)

  consent.setAccepted(true)
  assert.equal(consent.state.accepted, true)
  assert.equal(consent.state.errorVisible, false)
  assert.equal(consent.shouldMountSocialOverlay(false), false)

  // Switching login <-> register tabs or step 1 -> step 2 clears feedback without dropping acceptance.
  consent.clearFeedback()
  assert.equal(consent.state.accepted, true)

  let submittedPayload: { agreement_accepted: boolean } | null = null
  const result = consent.guardAction(() => {
    submittedPayload = { agreement_accepted: consent.state.accepted }
    return 'submitted'
  })
  assert.equal(result, 'submitted')
  assert.deepEqual(submittedPayload, { agreement_accepted: true })

  // Unchecking re-enables the guard and overlay.
  consent.setAccepted(false)
  assert.equal(consent.shouldMountSocialOverlay(false), true)
  assert.equal(consent.requireConsent(), false)
  assert.equal(consent.state.errorVisible, true)
})

test('consent visibility covers login and register entry stages but excludes secondary verification challenges', () => {
  assert.equal(shouldShowAuthConsent('login'), true)
  assert.equal(shouldShowAuthConsent('register_email'), true)
  assert.equal(shouldShowAuthConsent('register_complete'), true)
  assert.equal(shouldShowAuthConsent('register_direct'), true)
  assert.equal(shouldShowAuthConsent('login_email_verify'), false)
  assert.equal(shouldShowAuthConsent('totp'), false)
})

test('policy link list, checkbox component, auth entry, footer, and routes stay aligned across all 4 policies', () => {
  assert.deepEqual(
    AUTH_CONSENT_POLICY_LINKS.map((item) => item.to),
    ['/terms', '/user-agreement', '/privacy', '/refund-policy'],
  )

  const checkboxSrc = fs.readFileSync(
    path.join(USER_ROOT, 'src/templates/needtoken/components/AuthConsentCheckbox.vue'),
    'utf8',
  )
  assert.ok(checkboxSrc.includes('target="_blank"'), 'consent links must open in new tab')
  assert.ok(checkboxSrc.includes('rel="noopener noreferrer"'), 'consent links must include noopener noreferrer')
  assert.ok(checkboxSrc.includes('prefers-reduced-motion: reduce'), 'shake animation must respect reduced motion')
  assert.ok(checkboxSrc.includes('role="alert"'), 'consent error must be announced as alert')

  const authEntrySrc = fs.readFileSync(
    path.join(USER_ROOT, 'src/templates/needtoken/components/EmailAuthEntry.vue'),
    'utf8',
  )
  assert.equal(
    (authEntrySrc.match(/<AuthConsentCheckbox/g) || []).length,
    4,
    'EmailAuthEntry must render AuthConsentCheckbox in login, register_email, register_complete, and register_direct',
  )
  assert.equal(
    (authEntrySrc.match(/class="social-consent-overlay"/g) || []).length,
    2,
    'EmailAuthEntry must guard both Google GIS iframe and fallback Telegram widget iframe with transparent overlays',
  )
  assert.ok(authEntrySrc.includes(':inert="!consentAccepted"'), 'underlying social iframes must be inert while unchecked')
  assert.ok(!authEntrySrc.includes('!registration.agreed'), 'submit buttons must stay enabled for soft intercept instead of greying out')

  const footerSrc = fs.readFileSync(
    path.join(USER_ROOT, 'src/templates/needtoken/components/NeedtokenFooter.vue'),
    'utf8',
  )
  for (const routePath of ['/terms', '/privacy', '/user-agreement', '/refund-policy']) {
    assert.ok(footerSrc.includes(`to="${routePath}"`), `footer must link to ${routePath}`)
  }

  const routerSrc = fs.readFileSync(path.join(USER_ROOT, 'src/router/index.ts'), 'utf8')
  assert.ok(routerSrc.includes("path: '/user-agreement'"))
  assert.ok(routerSrc.includes("alias: '/agreement'"))
  assert.ok(routerSrc.includes("path: '/refund-policy'"))
  assert.ok(routerSrc.includes("alias: '/refund'"))
})
