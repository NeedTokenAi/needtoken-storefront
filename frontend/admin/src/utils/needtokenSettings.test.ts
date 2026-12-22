import { describe, expect, it } from 'vitest'
import {
  createEmptySiteLegal,
  mergeSiteSettingPatch,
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
