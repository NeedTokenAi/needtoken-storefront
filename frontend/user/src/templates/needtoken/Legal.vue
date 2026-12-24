<template>
  <div class="nt-legal mx-auto w-full max-w-[920px] px-4 sm:px-6">
    <header class="nt-legal-header">
      <span class="nt-legal-eyebrow">
        <Scale :size="15" aria-hidden="true" />
        <span>{{ t('needtoken.legal.eyebrow') }}</span>
      </span>
      <h1>{{ title }}</h1>
      <p class="nt-legal-subtitle">{{ subtitle }}</p>

      <nav class="nt-legal-tabs" :aria-label="t('needtoken.legal.navLabel')">
        <RouterLink
          v-for="item in policyLinks"
          :key="item.type"
          :to="item.path"
          class="nt-legal-tab"
          :class="{ 'is-active': item.type === props.type }"
          :aria-current="item.type === props.type ? 'page' : undefined"
        >
          {{ item.label }}
        </RouterLink>
      </nav>
    </header>

    <div v-if="loading && !renderedHtml" class="nt-legal-loading" role="status">
      <LoaderCircle class="animate-spin" :size="24" aria-hidden="true" />
      <span>{{ t('needtoken.common.loading') }}</span>
    </div>

    <article v-else class="nt-legal-card" @click="handleProseClick">
      <div class="nt-legal-prose" v-html="renderedHtml"></div>
    </article>

    <aside class="nt-legal-support" :aria-label="t('needtoken.legal.supportTitle')">
      <div class="nt-legal-support-copy">
        <h2>{{ t('needtoken.legal.supportTitle') }}</h2>
        <p>{{ t('needtoken.legal.supportDescription', { brand: runtimeContext.brandName }) }}</p>
      </div>

      <div class="nt-legal-support-meta">
        <a
          v-if="emailHref"
          :href="emailHref"
          class="nt-legal-support-chip"
        >
          <Mail :size="15" aria-hidden="true" />
          <span>{{ runtimeContext.supportEmail }}</span>
        </a>
        <span v-if="runtimeContext.serviceHours" class="nt-legal-support-chip is-static">
          <Clock3 :size="15" aria-hidden="true" />
          <span>{{ runtimeContext.serviceHours }}</span>
        </span>
        <a
          v-if="runtimeContext.contactUrl"
          :href="runtimeContext.contactUrl"
          target="_blank"
          rel="noopener noreferrer"
          class="nt-legal-support-chip"
        >
          <LifeBuoy :size="15" aria-hidden="true" />
          <span>{{ t('needtoken.legal.helpCenter') }}</span>
          <ArrowUpRight :size="13" aria-hidden="true" />
        </a>
        <a
          v-if="runtimeContext.telegramUrl"
          :href="runtimeContext.telegramUrl"
          target="_blank"
          rel="noopener noreferrer"
          class="nt-legal-support-chip"
        >
          <MessageCircle :size="15" aria-hidden="true" />
          <span>Telegram</span>
          <ArrowUpRight :size="13" aria-hidden="true" />
        </a>
        <RouterLink to="/me/orders" class="nt-legal-support-chip">
          <ClipboardList :size="15" aria-hidden="true" />
          <span>{{ t('needtoken.legal.memberOrders') }}</span>
        </RouterLink>
        <RouterLink to="/guest/orders" class="nt-legal-support-chip">
          <Search :size="15" aria-hidden="true" />
          <span>{{ t('navbar.guestOrders') }}</span>
        </RouterLink>
      </div>
    </aside>
  </div>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRouter } from 'vue-router'
import {
  ArrowUpRight,
  ClipboardList,
  Clock3,
  LifeBuoy,
  LoaderCircle,
  Mail,
  MessageCircle,
  Scale,
  Search,
} from 'lucide-vue-next'
import {
  LEGAL_ROUTE_MAP,
  LEGAL_TITLE_KEY_MAP,
  LEGAL_TYPES,
  useLegal,
  type LegalType,
} from '../../composables/useLegal'
import { useAppStore } from '../../stores/app'
import { processHtmlForDisplay } from '../../utils/content'
import { CONSOLE_URL, NEEDTOKEN_BRAND_NAME } from './config'
import { buildDefaultLegalHtml, resolveLegalRuntimeContext } from './lib/legalDefaults'
import { supportEmailHref } from './lib/supportConfig'

const props = defineProps<{
  type: LegalType
}>()

const { t } = useI18n()
const router = useRouter()
const appStore = useAppStore()

const { loading, title, content: customContent } = useLegal(() => props.type)

const policyLinks = computed(() =>
  LEGAL_TYPES.map((itemType) => ({
    type: itemType,
    path: LEGAL_ROUTE_MAP[itemType],
    label: t(LEGAL_TITLE_KEY_MAP[itemType]),
  })),
)

const subtitleKeyMap: Record<LegalType, string> = {
  terms: 'needtoken.legal.subtitles.terms',
  privacy: 'needtoken.legal.subtitles.privacy',
  user_agreement: 'needtoken.legal.subtitles.userAgreement',
  refund: 'needtoken.legal.subtitles.refund',
}

const subtitle = computed(() => t(subtitleKeyMap[props.type]))

const runtimeContext = computed(() =>
  resolveLegalRuntimeContext(appStore.config, {
    isReseller: appStore.isResellerTenant,
    fallbackOrigin: typeof window !== 'undefined' ? window.location.origin : '',
    defaultBrandName: appStore.isResellerTenant ? '' : NEEDTOKEN_BRAND_NAME,
    consoleUrl: appStore.isResellerTenant ? '' : CONSOLE_URL,
    locale: appStore.locale,
  }),
)

const emailHref = computed(() => supportEmailHref(runtimeContext.value.supportEmail))

// 当前语种后台有自定义富文本则优先使用，否则回落对应语种合规默认文案（避免英文字段混入中文条款）
const renderedHtml = computed(() => {
  if (customContent.value) return customContent.value
  return processHtmlForDisplay(buildDefaultLegalHtml(props.type, appStore.locale, runtimeContext.value))
})

const INTERNAL_LEGAL_PATHS = new Set([
  '/terms',
  '/privacy',
  '/user-agreement',
  '/agreement',
  '/refund-policy',
  '/refund',
  '/me/orders',
  '/guest/orders',
])

function handleProseClick(event: MouseEvent) {
  if (event.defaultPrevented || event.button !== 0 || event.metaKey || event.ctrlKey || event.shiftKey || event.altKey) {
    return
  }
  const anchor = event.target instanceof Element ? event.target.closest<HTMLAnchorElement>('a[href]') : null
  if (!anchor || anchor.target === '_blank') return
  const href = anchor.getAttribute('href') || ''
  if (INTERNAL_LEGAL_PATHS.has(href)) {
    event.preventDefault()
    void router.push(href)
  }
}
</script>

<style scoped>
.nt-legal {
  padding-top: 48px;
  padding-bottom: 72px;
}

.nt-legal-header {
  margin-bottom: 28px;
}

.nt-legal-eyebrow {
  display: inline-flex;
  align-items: center;
  gap: 7px;
  padding: 5px 12px;
  border: 1px solid var(--nt-accent-border);
  border-radius: 999px;
  background: var(--nt-accent-subtle);
  color: var(--ui-accent);
  font-size: 12px;
  font-weight: 600;
}

.nt-legal-header h1 {
  margin: 14px 0 8px;
  color: var(--ui-text-primary);
  font-size: clamp(26px, 3.6vw, 38px);
  font-weight: 760;
  line-height: 1.2;
  letter-spacing: -0.03em;
}

.nt-legal-subtitle {
  margin: 0;
  max-width: 66ch;
  color: var(--ui-text-secondary);
  font-size: 14.5px;
  line-height: 1.65;
}

.nt-legal-tabs {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
  margin-top: 22px;
  padding: 6px;
  border: 1px solid var(--nt-card-border);
  border-radius: 14px;
  background: var(--ui-bg-elevated);
  box-shadow: var(--nt-card-shadow);
}

.nt-legal-tab {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  min-height: 36px;
  padding: 7px 14px;
  border: 1px solid transparent;
  border-radius: 10px;
  color: var(--ui-text-secondary);
  font-size: 13.5px;
  font-weight: 600;
  line-height: 1.3;
  white-space: nowrap;
}

.nt-legal-tab:hover {
  background: var(--nt-surface-subtle);
  color: var(--ui-text-primary);
}

.nt-legal-tab.is-active {
  border-color: var(--nt-accent-border);
  background: var(--ui-accent-soft);
  color: var(--ui-accent);
}

.nt-legal-loading {
  display: flex;
  align-items: center;
  justify-content: center;
  gap: 10px;
  min-height: 220px;
  border: 1px solid var(--nt-card-border);
  border-radius: 18px;
  background: var(--ui-bg-elevated);
  color: var(--ui-text-muted);
  font-size: 14px;
}

.nt-legal-card {
  padding: 32px 36px;
  border: 1px solid var(--nt-card-border);
  border-radius: 18px;
  background: var(--ui-bg-elevated);
  box-shadow: var(--nt-card-shadow);
}

.nt-legal-prose {
  color: var(--ui-text-secondary);
  font-size: 14.5px;
  line-height: 1.82;
  overflow-wrap: anywhere;
}

.nt-legal-prose :deep(h1),
.nt-legal-prose :deep(h2),
.nt-legal-prose :deep(h3) {
  color: var(--ui-text-primary);
  font-weight: 700;
  letter-spacing: -0.02em;
}

.nt-legal-prose :deep(h2) {
  margin-top: 28px;
  margin-bottom: 10px;
  padding-top: 20px;
  border-top: 1px solid var(--ui-border);
  font-size: 18px;
  line-height: 1.4;
}

.nt-legal-prose :deep(h2:first-child) {
  margin-top: 0;
  padding-top: 0;
  border-top: 0;
}

.nt-legal-prose :deep(h3) {
  margin-top: 18px;
  margin-bottom: 8px;
  font-size: 15.5px;
}

.nt-legal-prose :deep(p) {
  margin: 0 0 12px;
}

.nt-legal-prose :deep(p:last-child) {
  margin-bottom: 0;
}

.nt-legal-prose :deep(ul),
.nt-legal-prose :deep(ol) {
  margin: 8px 0 14px;
  padding-left: 1.35rem;
}

.nt-legal-prose :deep(ul) {
  list-style: disc;
}

.nt-legal-prose :deep(ol) {
  list-style: decimal;
}

.nt-legal-prose :deep(li) {
  margin-bottom: 7px;
}

.nt-legal-prose :deep(strong) {
  color: var(--ui-text-primary);
  font-weight: 650;
}

.nt-legal-prose :deep(a) {
  color: var(--ui-accent);
  text-decoration: underline;
  text-underline-offset: 3px;
}

.nt-legal-prose :deep(a:hover) {
  color: var(--ui-accent-hover);
}

.nt-legal-prose :deep(code) {
  padding: 1px 6px;
  border: 1px solid var(--ui-border);
  border-radius: 6px;
  background: var(--ui-bg-soft);
  color: var(--ui-text-primary);
  font-size: 0.9em;
}

.nt-legal-support {
  margin-top: 20px;
  padding: 22px 26px;
  border: 1px solid var(--nt-accent-border);
  border-radius: 16px;
  background: linear-gradient(135deg, var(--nt-accent-subtle), var(--ui-bg-elevated));
  box-shadow: var(--nt-card-shadow);
}

.nt-legal-support-copy h2 {
  margin: 0;
  color: var(--ui-text-primary);
  font-size: 15.5px;
  font-weight: 680;
}

.nt-legal-support-copy p {
  margin: 6px 0 0;
  color: var(--ui-text-secondary);
  font-size: 13.5px;
  line-height: 1.65;
}

.nt-legal-support-meta {
  display: flex;
  flex-wrap: wrap;
  gap: 10px;
  margin-top: 16px;
}

.nt-legal-support-chip {
  display: inline-flex;
  align-items: center;
  gap: 7px;
  min-height: 36px;
  padding: 6px 13px;
  border: 1px solid var(--nt-card-border);
  border-radius: 999px;
  background: var(--ui-bg-elevated);
  color: var(--ui-text-primary);
  font-size: 12.5px;
  font-weight: 550;
  max-width: 100%;
  overflow-wrap: anywhere;
}

.nt-legal-support-chip > svg:first-child {
  flex-shrink: 0;
  color: var(--ui-accent);
}

.nt-legal-support-chip:not(.is-static):hover {
  border-color: var(--nt-accent-border-strong);
  color: var(--ui-accent);
}

@media (max-width: 640px) {
  .nt-legal {
    padding-top: 30px;
    padding-bottom: 48px;
  }

  .nt-legal-tabs {
    padding: 5px;
    gap: 6px;
  }

  .nt-legal-tab {
    flex: 1 1 calc(50% - 6px);
    padding: 8px 10px;
    font-size: 12.5px;
    white-space: normal;
    text-align: center;
  }

  .nt-legal-card {
    padding: 22px 18px;
    border-radius: 16px;
  }

  .nt-legal-support {
    padding: 18px;
    border-radius: 14px;
  }
}
</style>
