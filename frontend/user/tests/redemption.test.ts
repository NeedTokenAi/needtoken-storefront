import test from 'node:test'
import assert from 'node:assert/strict'
import fs from 'node:fs'
import path from 'node:path'
import { fileURLToPath } from 'node:url'
import {
  MAX_REDEMPTION_LOOKUP_CODES,
  buildRedeemLoginRedirectTarget,
  createRedemptionIdempotencyKey,
  extractGuestOrderAuthFromRedeem,
  isBalanceGiftCardCode,
  isValidRedemptionEmail,
  normalizeRedemptionCodeInput,
  parseLookupCodesInput,
  resolveDeliverySummaryKey,
  resolvePreviewActionState,
  resolveRedemptionStep3Mode,
  sanitizeRedemptionNextPath,
} from '../src/templates/needtoken/lib/redemptionFlow.ts'
import { buildNeedtokenNavNodes } from '../src/templates/needtoken/lib/navigation.ts'
import {
  clearGuestOrderAuth,
  loadGuestOrderAuth,
  saveGuestOrderAuth,
} from '../src/utils/guestOrderAuth.ts'

const __dirname = path.dirname(fileURLToPath(import.meta.url))
const USER_ROOT = path.resolve(__dirname, '..')

function createMemoryStorage() {
  const store = new Map<string, string>()
  return {
    getItem(key: string) { return store.has(key) ? store.get(key)! : null },
    setItem(key: string, value: string) { store.set(key, String(value)) },
    removeItem(key: string) { store.delete(key) },
    clear() { store.clear() },
  }
}

test('normalizes voucher codes, detects NTGC balance gift cards and resolves redeemed resume paths', () => {
  assert.equal(normalizeRedemptionCodeInput('  ntcd - 8f2k - ab34 - 9q4p \n'), 'NTCD-8F2K-AB34-9Q4P')
  assert.equal(isBalanceGiftCardCode(' ntgc-1234-5678-9012 '), true)
  assert.equal(isBalanceGiftCardCode('NTCD-1234-5678-9012'), false)

  // 已核销且登录本人匹配返回 resume_path → 直达原单继续授权/交付
  assert.equal(
    resolvePreviewActionState(
      { status: 'redeemed', requires_login: false, can_resume_order: true, resume_path: '/me/orders/ORD2026001' },
      true,
    ),
    'redeemed_resume',
  )

  // 已核销但游客态无 resume_path → 引导前往游客查单页
  assert.equal(
    resolvePreviewActionState(
      { status: 'redeemed', requires_login: false, can_resume_order: true, resume_path: '' },
      false,
    ),
    'redeemed_guest_lookup',
  )

  // 作废与过期状态明确区分
  assert.equal(resolvePreviewActionState({ status: 'voided', requires_login: false, can_resume_order: false }, false), 'voided')
  assert.equal(resolvePreviewActionState({ status: 'expired', requires_login: false, can_resume_order: false }, false), 'expired')
})

test('API plan requires_login blocks unauthenticated users and builds safe login redirect target', () => {
  assert.equal(
    resolvePreviewActionState(
      { status: 'unused', requires_login: true, can_resume_order: false },
      false,
    ),
    'login_required',
  )
  assert.equal(
    resolvePreviewActionState(
      { status: 'unused', requires_login: true, can_resume_order: false },
      true,
    ),
    'ready',
  )

  const target = buildRedeemLoginRedirectTarget(' ntcd-1111-2222-3333 ')
  assert.deepEqual(target, {
    path: '/auth/login',
    query: { redirect: '/redeem?code=NTCD-1111-2222-3333' },
  })
  assert.equal(sanitizeRedemptionNextPath('/me/orders/ORD-1'), '/me/orders/ORD-1')
  assert.equal(sanitizeRedemptionNextPath('https://evil.example/steal', '/guest/orders'), '/guest/orders')
  assert.equal(sanitizeRedemptionNextPath('//evil.example/steal', '/guest/orders'), '/guest/orders')
})

test('guest email validation, stable idempotency keys and guest session credential persistence work end-to-end', () => {
  assert.equal(isValidRedemptionEmail('buyer@needtoken.ai'), true)
  assert.equal(isValidRedemptionEmail('invalid-email'), false)

  const keyA = createRedemptionIdempotencyKey()
  const keyB = createRedemptionIdempotencyKey()
  assert.match(keyA, /^rdm_[a-z0-9_]+$/i)
  assert.notEqual(keyA, keyB)

  const extracted = extractGuestOrderAuthFromRedeem({
    guest_email: 'guest@needtoken.ai',
    guest_password: 'auto-issued-password',
  })
  assert.deepEqual(extracted, {
    email: 'guest@needtoken.ai',
    order_password: 'auto-issued-password',
  })
  assert.equal(extractGuestOrderAuthFromRedeem({ guest_email: 'guest@needtoken.ai' }), null)

  const sessionStorage = createMemoryStorage()
  const localStorage = createMemoryStorage()
  const prevWindow = (globalThis as any).window
  ;(globalThis as any).window = { sessionStorage, localStorage }
  try {
    clearGuestOrderAuth()
    saveGuestOrderAuth(extracted!)
    assert.deepEqual(loadGuestOrderAuth(), extracted)
    assert.equal(localStorage.getItem('guest_order_auth'), null)
  } finally {
    clearGuestOrderAuth()
    if (prevWindow === undefined) delete (globalThis as any).window
    else (globalThis as any).window = prevWindow
  }
})

test('Step 3 routing selects authorization panel for recharge, asset panel for ready accounts and redirect for others', () => {
  assert.equal(resolveRedemptionStep3Mode({ requires_authorization: true, order_kind: 'recharge' }), 'authorization')
  assert.equal(resolveRedemptionStep3Mode({ requires_authorization: false, order_kind: 'asset' }), 'asset')
  assert.equal(resolveRedemptionStep3Mode({ requires_authorization: false, order_kind: 'api_plan' }), 'redirect')
  assert.equal(resolveRedemptionStep3Mode({ requires_authorization: false, order_kind: 'card_secret' }), 'redirect')

  assert.equal(resolveDeliverySummaryKey('recharge_authorization'), 'needtoken.redeem.delivery.recharge_authorization')
  assert.equal(resolveDeliverySummaryKey('asset_vault_claim'), 'needtoken.redeem.delivery.asset_vault_claim')
  assert.equal(resolveDeliverySummaryKey('api_plan_grant'), 'needtoken.redeem.delivery.api_plan_grant')
  assert.equal(resolveDeliverySummaryKey('unknown_mode'), 'needtoken.redeem.delivery.manual_fulfillment')
})

test('batch lookup parser enforces 10-code cap and strips whitespace cleanly', () => {
  assert.equal(MAX_REDEMPTION_LOOKUP_CODES, 10)
  const twelve = Array.from({ length: 12 }, (_, idx) => ` ntcd-0000-0000-${String(idx).padStart(4, '0')} `).join('\n')
  const parsed = parseLookupCodesInput(twelve)
  assert.equal(parsed.totalCount, 12)
  assert.equal(parsed.exceededLimit, true)
  assert.equal(parsed.codes.length, 10)
  assert.equal(parsed.codes[0], 'NTCD-0000-0000-0000')

  const mixed = parseLookupCodesInput('ntcd-a, ntcd-b;\n\n  ntcd-c ')
  assert.equal(mixed.exceededLimit, false)
  assert.deepEqual(mixed.codes, ['NTCD-A', 'NTCD-B', 'NTCD-C'])
})

test('Redeem.vue, api/redemption.ts, router and NeedtokenLayout satisfy integration & security contracts', () => {
  const redeemSrc = fs.readFileSync(path.join(USER_ROOT, 'src/templates/needtoken/Redeem.vue'), 'utf8')
  const apiSrc = fs.readFileSync(path.join(USER_ROOT, 'src/api/redemption.ts'), 'utf8')
  const routerSrc = fs.readFileSync(path.join(USER_ROOT, 'src/router/index.ts'), 'utf8')
  const layoutSrc = fs.readFileSync(path.join(USER_ROOT, 'src/templates/needtoken/layout/NeedtokenLayout.vue'), 'utf8')

  // Step 3 直接挂载复用授权面板与成品领号面板，并调用 saveGuestOrderAuth，且绝不打印明文日志
  assert.equal(redeemSrc.includes('<SubscriptionAuthorizationPanel'), true)
  assert.equal(redeemSrc.includes('<AssetVaultClaimPanel'), true)
  assert.equal(redeemSrc.includes('saveGuestOrderAuth('), true)
  assert.equal(redeemSrc.includes('console.log'), false)

  // API client 对接 PR #93 全部 3 条公开路由，且不将 403 误判为强制登出
  assert.equal(apiSrc.includes('/public/redemptions/preview'), true)
  assert.equal(apiSrc.includes('/public/redemptions/redeem'), true)
  assert.equal(apiSrc.includes('/public/redemptions/lookup'), true)
  assert.equal(apiSrc.includes('window.location.href'), false)
  assert.equal(apiSrc.includes('removeItem(\'user_token\')'), false)

  // 路由与顶栏导航接入
  assert.equal(routerSrc.includes("path: '/redeem'"), true)
  assert.equal(routerSrc.includes("templateView('Redeem'"), true)
  assert.equal(layoutSrc.includes('buildNeedtokenNavNodes'), true)
  const redeemNode = buildNeedtokenNavNodes(key => key).find(node => node.key === 'redeem')
  assert.equal(redeemNode?.kind, 'link')
  if (redeemNode?.kind === 'link') {
    assert.equal(redeemNode.path, '/redeem')
    assert.equal(redeemNode.label, 'needtoken.nav.redeem')
  }
})

test('all three locale files contain complete needtoken.nav.redeem, homeServices.redeemBanner and needtoken.redeem keys', () => {
  for (const localeFile of ['zh-CN.json', 'zh-TW.json', 'en-US.json']) {
    const data = JSON.parse(fs.readFileSync(path.join(USER_ROOT, 'src/i18n/locales', localeFile), 'utf8'))
    assert.ok(data?.needtoken?.nav?.redeem, `${localeFile} missing needtoken.nav.redeem`)
    assert.ok(data?.needtoken?.homeServices?.redeemBanner?.hint, `${localeFile} missing homeServices.redeemBanner.hint`)
    assert.ok(data?.needtoken?.homeServices?.redeemBanner?.action, `${localeFile} missing homeServices.redeemBanner.action`)

    const redeem = data?.needtoken?.redeem
    assert.ok(redeem?.title, `${localeFile} missing needtoken.redeem.title`)
    assert.ok(redeem?.steps?.verify && redeem?.steps?.confirm && redeem?.steps?.deliver, `${localeFile} missing steps`)
    assert.ok(redeem?.giftCardNotice?.action, `${localeFile} missing giftCardNotice.action`)
    assert.ok(redeem?.redeemedNotice?.resumeAction && redeem?.redeemedNotice?.guestAction, `${localeFile} missing redeemedNotice`)
    assert.ok(redeem?.loginGate?.action, `${localeFile} missing loginGate.action`)
    assert.ok(redeem?.step3?.preparingAuthTitle && redeem?.step3?.viewFullOrder, `${localeFile} missing step3 keys`)
    assert.ok(redeem?.selfService?.lookupToggle && redeem?.selfService?.faqToggle, `${localeFile} missing selfService keys`)
  }
})
