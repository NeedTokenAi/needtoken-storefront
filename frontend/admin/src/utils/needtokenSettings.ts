export const needtokenLanguages = ['zh-CN', 'zh-TW', 'en-US'] as const
export type NeedtokenLanguage = typeof needtokenLanguages[number]
export type NeedtokenLocalized = Record<NeedtokenLanguage, string>
export const siteLegalKeys = ['terms', 'privacy', 'user_agreement', 'refund'] as const
export type SiteLegalKey = typeof siteLegalKeys[number]
export type SiteLegalSettings = Record<SiteLegalKey, NeedtokenLocalized>
export interface NeedtokenSupportSettings {
  enabled: boolean
  business_email: string
  service_hours: string
  contact_url: string
  wecom_qr: string
  qq_qr: string
}
export interface NeedtokenPublicResource {
  id: string
  title: NeedtokenLocalized
  region: string
  description: NeedtokenLocalized
  url: string
  enabled: boolean
  updated_at: string
}
export interface NeedtokenFooterDisplaySettings {
  footer_copyright: NeedtokenLocalized
  footer_legal_entity: NeedtokenLocalized
}
const record = (raw: unknown): Record<string, unknown> => raw && typeof raw === 'object' && !Array.isArray(raw) ? raw as Record<string, unknown> : {}
const text = (raw: unknown) => typeof raw === 'string' ? raw : ''
const localized = (raw: unknown): NeedtokenLocalized => {
  const value = record(raw)
  return { 'zh-CN': text(value['zh-CN']), 'zh-TW': text(value['zh-TW']), 'en-US': text(value['en-US']) }
}
export function createEmptySiteLegal(): SiteLegalSettings {
  return {
    terms: localized(null),
    privacy: localized(null),
    user_agreement: localized(null),
    refund: localized(null),
  }
}
export function normalizeRichTextForLegalSave(raw: unknown): string {
  const value = text(raw).trim()
  if (!value) return ''
  if (/<(?:img|iframe|video|audio|svg|hr|table)\b/i.test(value)) return value
  const plainText = value
    .replace(/<[^>]*>/g, '')
    .replace(/&nbsp;|&#160;|&#xA0;/gi, ' ')
    .replace(/[\s\u200B\uFEFF]+/g, '')
  return plainText ? value : ''
}
export function normalizeSiteLegalForForm(raw: unknown): SiteLegalSettings {
  const value = record(raw)
  return {
    terms: localized(value.terms),
    privacy: localized(value.privacy),
    user_agreement: localized(value.user_agreement),
    refund: localized(value.refund),
  }
}
export function serializeSiteLegalForSave(raw: SiteLegalSettings): SiteLegalSettings {
  const result = createEmptySiteLegal()
  for (const key of siteLegalKeys) {
    const item = raw[key]
    for (const lang of needtokenLanguages) {
      result[key][lang] = normalizeRichTextForLegalSave(item?.[lang])
    }
  }
  return result
}
export function normalizeNeedtokenSupport(raw: unknown): NeedtokenSupportSettings {
  const value = record(raw)
  return {
    enabled: value.enabled !== false,
    business_email: typeof value.business_email === 'string' ? value.business_email : 'business@needtoken.ai',
    service_hours: text(value.service_hours),
    contact_url: text(value.contact_url),
    wecom_qr: text(value.wecom_qr),
    qq_qr: text(value.qq_qr),
  }
}
export function normalizeNeedtokenResources(raw: unknown): NeedtokenPublicResource[] {
  const entries = record(raw).apple_ids
  if (!Array.isArray(entries)) return []
  return entries.map((rawItem) => {
    const item = record(rawItem)
    return {
      id: text(item.id), title: localized(item.title), region: text(item.region),
      description: localized(item.description), url: text(item.url), enabled: item.enabled === true,
      updated_at: text(item.updated_at),
    }
  })
}
export function normalizeNeedtokenFooterDisplay(raw: unknown): NeedtokenFooterDisplaySettings {
  const value = record(raw)
  return {
    footer_copyright: localized(value.footer_copyright),
    footer_legal_entity: localized(value.footer_legal_entity),
  }
}
// Merge sub-keys inside site_config.needtoken_display so saving footer fields
// never clobbers OPS-managed keys such as home_payment_badges_mode.
export function mergeNeedtokenDisplayPatch(
  latestSiteConfig: unknown,
  displayPatch: Record<string, unknown>,
): Record<string, unknown> {
  const latest = record(latestSiteConfig)
  const latestDisplay = record(latest.needtoken_display)
  return {
    ...latest,
    needtoken_display: {
      ...latestDisplay,
      ...displayPatch,
    },
  }
}
// The generic settings API replaces the complete value. Preserve every field
// fetched immediately before saving, including extensions from other modules.
export function mergeSiteSettingPatch(latest: unknown, patch: Record<string, unknown>): Record<string, unknown> {
  return { ...record(latest), ...patch }
}
