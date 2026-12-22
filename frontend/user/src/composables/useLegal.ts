import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import { useAppStore } from '../stores/app'
import { usePageSeo } from './usePageSeo'
import { processHtmlForDisplay } from '../utils/content'

export type LegalType = 'terms' | 'privacy' | 'user_agreement' | 'refund'

export const LEGAL_TYPES: readonly LegalType[] = ['terms', 'privacy', 'user_agreement', 'refund']

export const LEGAL_ROUTE_MAP: Record<LegalType, string> = {
  terms: '/terms',
  privacy: '/privacy',
  user_agreement: '/user-agreement',
  refund: '/refund-policy',
}

export const LEGAL_TITLE_KEY_MAP: Record<LegalType, string> = {
  terms: 'footer.terms',
  privacy: 'footer.privacy',
  user_agreement: 'footer.userAgreement',
  refund: 'footer.refundPolicy',
}

/**
 * 判断清洗后的富文本 HTML 是否包含可见内容，避免编辑器空段落（如 <p></p>）遮蔽默认文案。
 */
export function hasMeaningfulHtmlContent(html: string): boolean {
  const trimmed = html.trim()
  if (!trimmed) return false
  if (/<(?:img|hr|table|svg|video|audio|iframe)\b/i.test(trimmed)) return true
  const plainText = trimmed
    .replace(/<[^>]*>/g, '')
    .replace(/&nbsp;|&#160;|&#xA0;/gi, ' ')
    .replace(/[\s\u200B\uFEFF]+/g, '')
  return plainText.length > 0
}

/**
 * 法律政策页共享逻辑（classic / vault / atelier / needtoken 共用）。
 * type 以 getter 传入以保持响应性（来源于组件 props）。
 */
export function useLegal(type: () => LegalType) {
  const { t } = useI18n()
  const appStore = useAppStore()

  usePageSeo({
    title: () => t(LEGAL_TITLE_KEY_MAP[type()]),
    canonicalPath: () => LEGAL_ROUTE_MAP[type()],
  })

  const loading = computed(() => appStore.loading)
  const locale = computed(() => appStore.locale)

  const title = computed(() => t(LEGAL_TITLE_KEY_MAP[type()]))

  const content = computed(() => {
    const config = appStore.config
    if (!config?.legal) return ''

    const legal = config.legal as Record<string, Record<string, string> | undefined>
    const currentType = type()
    const localized = legal[currentType]
    if (!localized) return ''

    const raw = localized[locale.value] || ''
    if (!raw) return ''

    const processed = processHtmlForDisplay(raw)
    return hasMeaningfulHtmlContent(processed) ? processed : ''
  })

  return {
    loading,
    title,
    content,
  }
}
