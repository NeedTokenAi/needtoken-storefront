export type NeedtokenFooterLocale = 'zh-CN' | 'zh-TW' | 'en-US'

export interface NeedtokenFooterLegal {
  copyright: string
  entityLines: string[]
}

export const NEEDTOKEN_FOOTER_COPYRIGHT_MAX_RUNES = 200
export const NEEDTOKEN_FOOTER_LEGAL_ENTITY_MAX_RUNES = 300
export const NEEDTOKEN_FOOTER_LEGAL_ENTITY_MAX_LINES = 2

const FALLBACK_ORDERS: Record<NeedtokenFooterLocale, readonly NeedtokenFooterLocale[]> = {
  'zh-CN': ['zh-CN', 'en-US', 'zh-TW'],
  'zh-TW': ['zh-TW', 'zh-CN', 'en-US'],
  'en-US': ['en-US', 'zh-CN', 'zh-TW'],
}

// Disallow C0/DEL/C1 control chars (excluding whitespace handled per field).
const DISALLOWED_SINGLE_LINE_CONTROL_RE = /[\u0000-\u0008\u000b\u000c\u000e-\u001f\u007f-\u009f]/g
const DISALLOWED_MULTI_LINE_CONTROL_RE = /[\u0000-\u0009\u000b-\u001f\u007f-\u009f]/g

function asRecord(value: unknown): Record<string, unknown> {
  return value && typeof value === 'object' && !Array.isArray(value)
    ? (value as Record<string, unknown>)
    : {}
}

function sliceByRunes(text: string, maxRunes: number): string {
  const chars = Array.from(text)
  return chars.length <= maxRunes ? text : chars.slice(0, maxRunes).join('')
}

export function normalizeNeedtokenFooterLocale(locale: unknown): NeedtokenFooterLocale {
  if (locale === 'zh-TW') return 'zh-TW'
  if (locale === 'en-US') return 'en-US'
  return 'zh-CN'
}

export function getNeedtokenLocaleFallbackOrder(locale: unknown): readonly NeedtokenFooterLocale[] {
  return FALLBACK_ORDERS[normalizeNeedtokenFooterLocale(locale)]
}

export function isResellerStorefrontConfig(config: unknown, isResellerFlag?: boolean): boolean {
  if (isResellerFlag === true) return true
  const tenant = asRecord(asRecord(config).tenant)
  return typeof tenant.mode === 'string' && tenant.mode.trim().toLowerCase() === 'reseller'
}

export function sanitizeFooterCopyrightLine(raw: unknown): string {
  if (typeof raw !== 'string') return ''
  const cleaned = raw
    .replace(DISALLOWED_SINGLE_LINE_CONTROL_RE, '')
    .replace(/[\r\n\t]+/g, ' ')
    .trim()
  return sliceByRunes(cleaned, NEEDTOKEN_FOOTER_COPYRIGHT_MAX_RUNES)
}

export function splitFooterLegalEntityLines(raw: unknown): string[] {
  if (typeof raw !== 'string') return []
  const unified = raw
    .replace(/\r\n/g, '\n')
    .replace(/\r/g, '\n')
    .replace(DISALLOWED_MULTI_LINE_CONTROL_RE, '')
  const lines = unified
    .split('\n')
    .map((line) => line.trim())
    .filter((line) => line.length > 0)
    .slice(0, NEEDTOKEN_FOOTER_LEGAL_ENTITY_MAX_LINES)
  if (lines.length === 0) return []
  const joined = sliceByRunes(lines.join('\n'), NEEDTOKEN_FOOTER_LEGAL_ENTITY_MAX_RUNES)
  return joined
    .split('\n')
    .map((line) => line.trim())
    .filter((line) => line.length > 0)
    .slice(0, NEEDTOKEN_FOOTER_LEGAL_ENTITY_MAX_LINES)
}

/**
 * 按三语智能回退顺序挑选首个非空值：
 * - zh-CN: zh-CN -> en-US -> zh-TW
 * - zh-TW: zh-TW -> zh-CN -> en-US
 * - en-US: en-US -> zh-CN -> zh-TW
 */
export function pickNeedtokenLocalizedValue<T>(
  rawMap: unknown,
  locale: unknown,
  extract: (raw: unknown) => T,
  isNonEmpty: (value: T) => boolean,
): T | null {
  const map = asRecord(rawMap)
  for (const lang of getNeedtokenLocaleFallbackOrder(locale)) {
    const candidate = extract(map[lang])
    if (isNonEmpty(candidate)) {
      return candidate
    }
  }
  return null
}

/**
 * 解析主站页脚法定实体（按三语智能回退，返回最多 2 行纯文本数组；分销站恒返回空数组）。
 */
export function resolveNeedtokenLegalEntityLines(
  config: unknown,
  locale: unknown,
  isReseller = false,
): string[] {
  if (isResellerStorefrontConfig(config, isReseller)) {
    return []
  }
  const display = asRecord(asRecord(config).needtoken_display)
  return (
    pickNeedtokenLocalizedValue(
      display.footer_legal_entity,
      locale,
      splitFooterLegalEntityLines,
      (lines) => lines.length > 0,
    ) ?? []
  )
}

/**
 * 解析 NeedToken 官网页脚版权行与法定实体行（100% 纯文本）。
 * - 分销站恒回退默认 `© {year} {brandName}` 且不展示法定实体。
 * - 主站按三语智能回退读取 `footer_copyright`（支持 `{year}` 全部替换为当前年份）与 `footer_legal_entity`（最多 2 行）。
 */
export function resolveNeedtokenFooterLegal(
  config: unknown,
  locale: unknown,
  brandName: string,
  year: number | string,
  isReseller = false,
): NeedtokenFooterLegal {
  const safeYear = String(year).trim()
  const safeBrand = typeof brandName === 'string' ? brandName.trim() : ''
  const defaultCopyright = safeBrand ? `© ${safeYear} ${safeBrand}` : `© ${safeYear}`

  if (isResellerStorefrontConfig(config, isReseller)) {
    return {
      copyright: defaultCopyright,
      entityLines: [],
    }
  }

  const display = asRecord(asRecord(config).needtoken_display)
  const rawCopyright = pickNeedtokenLocalizedValue(
    display.footer_copyright,
    locale,
    sanitizeFooterCopyrightLine,
    (text) => text.length > 0,
  )
  const copyright = rawCopyright
    ? rawCopyright.replace(/\{year\}/g, safeYear)
    : defaultCopyright
  const entityLines = resolveNeedtokenLegalEntityLines(config, locale, false)

  return {
    copyright,
    entityLines,
  }
}
