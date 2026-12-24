import { describe, expect, it } from 'vitest'
import {
  createEmptySiteLegal,
  mergeNeedtokenDisplayPatch,
  mergeSiteSettingPatch,
  normalizeNeedtokenFooterDisplay,
  normalizeNeedtokenResources,
  normalizeNeedtokenSupport,
  normalizeRichTextForLegalSave,
  normalizeSiteLegalForForm,
  serializeSiteLegalForSave,
  siteLegalKeys,
} from './needtokenSettings'

describe('NeedToken public settings', () => {
  it('preserves unrelated site config when saving extensions or the basic form', () => {
    const latest = { brand: { site_name: 'NeedToken.AI' }, scripts: [{ code: 'x' }], languages: ['en-US'], needtoken_support: { enabled: false } }
    expect(mergeSiteSettingPatch(latest, { needtoken_resources: { apple_ids: [] } })).toEqual({ ...latest, needtoken_resources: { apple_ids: [] } })
    const savedBasic = mergeSiteSettingPatch(latest, { brand: { site_name: 'Updated' } })
    expect(savedBasic.needtoken_support).toEqual({ enabled: false })
    expect(savedBasic.languages).toEqual(['en-US'])
    expect(latest.brand.site_name).toBe('NeedToken.AI')
  })
  it('does not invent QR codes, working hours or contact links', () => {
    expect(normalizeNeedtokenSupport(null)).toEqual({ enabled: true, business_email: 'business@needtoken.ai', service_hours: '', contact_url: '', wecom_qr: '', qq_qr: '' })
    expect(normalizeNeedtokenSupport({ enabled: false, business_email: '' })).toMatchObject({ enabled: false, business_email: '' })
  })
  it('keeps draft rows and drops unknown resource fields', () => {
    const entries = normalizeNeedtokenResources({ apple_ids: [{ id: 'draft', enabled: false, title: { 'zh-CN': '示例' }, password: 'private', token: 'private' }] })
    expect(entries[0]).toEqual({ id: 'draft', enabled: false, title: { 'zh-CN': '示例', 'zh-TW': '', 'en-US': '' }, description: { 'zh-CN': '', 'zh-TW': '', 'en-US': '' }, region: '', url: '', updated_at: '' })
  })
})

describe('Site legal policy settings', () => {
  it('supports all four legal policy keys and preserves them across site setting patches', () => {
    expect(siteLegalKeys).toEqual(['terms', 'privacy', 'user_agreement', 'refund'])
    const loaded = normalizeSiteLegalForForm({
      terms: { 'zh-CN': '<p>条款</p>' },
      privacy: { 'en-US': '<p>Privacy</p>' },
      user_agreement: { 'zh-TW': '<p>註冊協議</p>' },
      refund: { 'zh-CN': '<p>退款政策</p>', 'en-US': '<p>Refund Policy</p>' },
    })
    expect(loaded).toEqual({
      terms: { 'zh-CN': '<p>条款</p>', 'zh-TW': '', 'en-US': '' },
      privacy: { 'zh-CN': '', 'zh-TW': '', 'en-US': '<p>Privacy</p>' },
      user_agreement: { 'zh-CN': '', 'zh-TW': '<p>註冊協議</p>', 'en-US': '' },
      refund: { 'zh-CN': '<p>退款政策</p>', 'zh-TW': '', 'en-US': '<p>Refund Policy</p>' },
    })
    const merged = mergeSiteSettingPatch(
      { brand: { site_name: 'NeedToken.AI' }, legal: loaded },
      { brand: { site_name: 'NeedToken' }, legal: serializeSiteLegalForSave(loaded) },
    )
    expect(merged.legal).toEqual(loaded)
  })

  it('normalizes empty rich-editor markup to empty strings so cleared policies fall back to storefront defaults', () => {
    expect(normalizeRichTextForLegalSave('')).toBe('')
    expect(normalizeRichTextForLegalSave('   ')).toBe('')
    expect(normalizeRichTextForLegalSave('<p></p>')).toBe('')
    expect(normalizeRichTextForLegalSave('<p><br></p>')).toBe('')
    expect(normalizeRichTextForLegalSave('<p>&nbsp; &#160;</p>')).toBe('')
    expect(normalizeRichTextForLegalSave('<p>  <img src="/uploads/a.png" />  </p>')).toBe('<p>  <img src="/uploads/a.png" />  </p>')
    expect(normalizeRichTextForLegalSave('  <p>Custom Terms</p>  ')).toBe('<p>Custom Terms</p>')

    const formLegal = createEmptySiteLegal()
    formLegal.terms['zh-CN'] = '<p></p>'
    formLegal.privacy['zh-CN'] = '<p><br></p>'
    formLegal.user_agreement['en-US'] = '<p>Custom Agreement</p>'
    formLegal.refund['zh-CN'] = '<p>&nbsp;</p>'
    expect(serializeSiteLegalForSave(formLegal)).toEqual({
      terms: { 'zh-CN': '', 'zh-TW': '', 'en-US': '' },
      privacy: { 'zh-CN': '', 'zh-TW': '', 'en-US': '' },
      user_agreement: { 'zh-CN': '', 'zh-TW': '', 'en-US': '<p>Custom Agreement</p>' },
      refund: { 'zh-CN': '', 'zh-TW': '', 'en-US': '' },
    })
  })
})

describe('NeedToken footer display settings', () => {
  it('normalizes footer copyright and legal entity to complete tri-locale maps', () => {
    expect(normalizeNeedtokenFooterDisplay(undefined)).toEqual({
      footer_copyright: { 'zh-CN': '', 'zh-TW': '', 'en-US': '' },
      footer_legal_entity: { 'zh-CN': '', 'zh-TW': '', 'en-US': '' },
    })
    expect(
      normalizeNeedtokenFooterDisplay({
        home_payment_badges_mode: 'all',
        footer_copyright: { 'en-US': '© {year} NeedToken.AI' },
        footer_legal_entity: { 'zh-CN': '由 NeedToken 运营', 'zh-TW': 123 },
      }),
    ).toEqual({
      footer_copyright: { 'zh-CN': '', 'zh-TW': '', 'en-US': '© {year} NeedToken.AI' },
      footer_legal_entity: { 'zh-CN': '由 NeedToken 运营', 'zh-TW': '', 'en-US': '' },
    })
  })

  it('merges needtoken_display sub-keys without overwriting OPS-managed home_payment_badges_mode', () => {
    const latest = {
      brand: { site_name: 'NeedToken.AI' },
      needtoken_display: {
        home_payment_badges_mode: 'all',
        footer_copyright: { 'zh-CN': '旧版权', 'zh-TW': '', 'en-US': '' },
      },
      needtoken_pricing: { default_display_currency: 'USD' },
    }

    const merged = mergeNeedtokenDisplayPatch(latest, {
      footer_copyright: { 'zh-CN': '© {year} NeedToken.AI', 'zh-TW': '', 'en-US': '' },
      footer_legal_entity: { 'zh-CN': '', 'zh-TW': '', 'en-US': 'Operated by NeedToken Ltd' },
    })

    expect(merged).toEqual({
      brand: { site_name: 'NeedToken.AI' },
      needtoken_pricing: { default_display_currency: 'USD' },
      needtoken_display: {
        home_payment_badges_mode: 'all',
        footer_copyright: { 'zh-CN': '© {year} NeedToken.AI', 'zh-TW': '', 'en-US': '' },
        footer_legal_entity: { 'zh-CN': '', 'zh-TW': '', 'en-US': 'Operated by NeedToken Ltd' },
      },
    })
    // Original object remains unmutated
    expect(latest.needtoken_display.footer_copyright['zh-CN']).toBe('旧版权')

    // Clearing footer maps preserves home_payment_badges_mode
    const cleared = mergeNeedtokenDisplayPatch(merged, {
      footer_copyright: { 'zh-CN': '', 'zh-TW': '', 'en-US': '' },
      footer_legal_entity: { 'zh-CN': '', 'zh-TW': '', 'en-US': '' },
    })
    expect((cleared.needtoken_display as Record<string, unknown>).home_payment_badges_mode).toBe('all')
    expect((cleared.needtoken_display as Record<string, unknown>).footer_copyright).toEqual({
      'zh-CN': '',
      'zh-TW': '',
      'en-US': '',
    })
  })
})
