<template>
  <!-- 移动端顶部 44px 紧凑折叠条：默认折叠不挤占二维码首屏，一键复制不触发展开 -->
  <details
    v-if="visible && variant === 'compact-bar'"
    class="nt-guest-cred-compact"
    data-guest-auto-password-banner
    data-guest-auto-password-compact
  >
    <summary class="nt-guest-cred-compact-summary">
      <span class="nt-guest-cred-compact-left">
        <span class="nt-guest-cred-compact-icon" aria-hidden="true">
          <KeyRound :size="14" />
        </span>
        <span class="nt-guest-cred-compact-title">
          {{ t('needtoken.offerPage.guestCredBanner.compactTitle') }}
        </span>
      </span>
      <span class="nt-guest-cred-compact-right">
        <button
          type="button"
          class="nt-guest-cred-compact-copy"
          data-guest-auto-password-copy
          @click.stop.prevent="copyCredentials"
        >
          <Check v-if="copied" :size="12" aria-hidden="true" />
          <Copy v-else :size="12" aria-hidden="true" />
          <span>{{ copied ? t('needtoken.offerPage.guestCredBanner.copied') : t('needtoken.offerPage.guestCredBanner.compactCopyAction') }}</span>
        </button>
        <span class="nt-guest-cred-compact-toggle">
          <span>{{ t('needtoken.offerPage.guestCredBanner.compactToggle') }}</span>
          <ChevronDown :size="13" class="nt-guest-cred-compact-chevron" aria-hidden="true" />
        </span>
      </span>
    </summary>

    <div class="nt-guest-cred-compact-body">
      <p class="nt-guest-cred-compact-hint">{{ t('needtoken.offerPage.guestCredBanner.hint') }}</p>
      <div class="nt-guest-cred-compact-rows">
        <div class="nt-guest-cred-cell">
          <span>{{ t('needtoken.offerPage.guestCredBanner.orderNoLabel') }}</span>
          <code>{{ normalizedOrderNo }}</code>
        </div>
        <div class="nt-guest-cred-cell">
          <span>{{ t('needtoken.offerPage.guestCredBanner.emailLabel') }}</span>
          <code>{{ auth.email }}</code>
        </div>
        <div class="nt-guest-cred-cell">
          <span>{{ t('needtoken.offerPage.guestCredBanner.passwordLabel') }}</span>
          <code data-guest-auto-password-value>{{ auth.order_password }}</code>
        </div>
      </div>
    </div>
  </details>

  <!-- 默认横幅与桌面 840px 左右分栏内嵌侧栏变体 -->
  <section
    v-else-if="visible"
    class="nt-guest-cred-banner"
    :class="{ 'is-embedded': variant === 'embedded' }"
    data-guest-auto-password-banner
    :data-guest-auto-password-variant="variant"
    role="region"
    :aria-label="t('needtoken.offerPage.guestCredBanner.title')"
  >
    <div class="nt-guest-cred-head">
      <div class="nt-guest-cred-title-group">
        <span class="nt-guest-cred-icon" aria-hidden="true">
          <KeyRound :size="variant === 'embedded' ? 15 : 16" />
        </span>
        <div class="min-w-0">
          <h2>{{ t('needtoken.offerPage.guestCredBanner.title') }}</h2>
          <p>{{ t('needtoken.offerPage.guestCredBanner.hint') }}</p>
        </div>
      </div>
      <div v-if="variant !== 'embedded'" class="nt-guest-cred-actions">
        <button
          type="button"
          class="nt-guest-cred-copy"
          data-guest-auto-password-copy
          @click="copyCredentials"
        >
          <Check v-if="copied" :size="14" aria-hidden="true" />
          <Copy v-else :size="14" aria-hidden="true" />
          <span>{{ copied ? t('needtoken.offerPage.guestCredBanner.copied') : t('needtoken.offerPage.guestCredBanner.copyAction') }}</span>
        </button>
        <button
          type="button"
          class="nt-guest-cred-dismiss"
          data-guest-auto-password-dismiss
          :aria-label="t('needtoken.offerPage.guestCredBanner.dismiss')"
          @click="dismiss"
        >
          <X :size="15" aria-hidden="true" />
        </button>
      </div>
      <button
        v-else
        type="button"
        class="nt-guest-cred-dismiss nt-guest-cred-dismiss--embedded"
        data-guest-auto-password-dismiss
        :aria-label="t('needtoken.offerPage.guestCredBanner.dismiss')"
        @click="dismiss"
      >
        <X :size="14" aria-hidden="true" />
      </button>
    </div>

    <button
      v-if="variant === 'embedded'"
      type="button"
      class="nt-guest-cred-copy nt-guest-cred-copy--full"
      data-guest-auto-password-copy
      @click="copyCredentials"
    >
      <Check v-if="copied" :size="14" aria-hidden="true" />
      <Copy v-else :size="14" aria-hidden="true" />
      <span>{{ copied ? t('needtoken.offerPage.guestCredBanner.copied') : t('needtoken.offerPage.guestCredBanner.copyAction') }}</span>
    </button>

    <div class="nt-guest-cred-grid">
      <div class="nt-guest-cred-cell">
        <span>{{ t('needtoken.offerPage.guestCredBanner.orderNoLabel') }}</span>
        <code>{{ normalizedOrderNo }}</code>
      </div>
      <div class="nt-guest-cred-cell">
        <span>{{ t('needtoken.offerPage.guestCredBanner.emailLabel') }}</span>
        <code>{{ auth.email }}</code>
      </div>
      <div class="nt-guest-cred-cell">
        <span>{{ t('needtoken.offerPage.guestCredBanner.passwordLabel') }}</span>
        <code data-guest-auto-password-value>{{ auth.order_password }}</code>
      </div>
    </div>
  </section>
</template>

<script setup lang="ts">
import { computed, onUnmounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { Check, ChevronDown, Copy, KeyRound, X } from 'lucide-vue-next'
import { copyText } from '../utils/clipboard'
import {
  clearGuestOrderAutoPasswordIssued,
  isGuestOrderAutoPasswordIssued,
  loadGuestOrderAuth,
  type GuestOrderAuth,
} from '../utils/guestOrderAuth'

export type GuestCredBannerVariant = 'default' | 'embedded' | 'compact-bar'

const props = withDefaults(defineProps<{
  orderNo?: string | null
  variant?: GuestCredBannerVariant
}>(), {
  orderNo: '',
  variant: 'default',
})

const emit = defineEmits<{
  visibleChange: [visible: boolean]
}>()

const { t } = useI18n()

const dismissed = ref(false)
const copied = ref(false)
const auth = ref<GuestOrderAuth>({ email: '', order_password: '' })
const issued = ref(false)
let copyTimer: number | undefined

const normalizedOrderNo = computed(() => String(props.orderNo || '').trim())

const syncBannerState = () => {
  const orderNo = normalizedOrderNo.value
  if (!orderNo || dismissed.value) {
    issued.value = false
    return
  }
  const active = isGuestOrderAutoPasswordIssued(orderNo)
  issued.value = active
  if (active) {
    auth.value = loadGuestOrderAuth()
  }
}

watch(normalizedOrderNo, () => {
  dismissed.value = false
  syncBannerState()
}, { immediate: true })

const visible = computed(() => Boolean(!dismissed.value && issued.value && normalizedOrderNo.value && auth.value.email && auth.value.order_password))

watch(visible, (nextVisible) => {
  emit('visibleChange', nextVisible)
}, { immediate: true })

async function copyCredentials() {
  if (!visible.value) return
  const payload = [
    `${t('needtoken.offerPage.guestCredBanner.orderNoLabel')}: ${normalizedOrderNo.value}`,
    `${t('needtoken.offerPage.guestCredBanner.emailLabel')}: ${auth.value.email}`,
    `${t('needtoken.offerPage.guestCredBanner.passwordLabel')}: ${auth.value.order_password}`,
  ].join('\n')
  try {
    await copyText(payload)
  } catch {
    return
  }
  copied.value = true
  if (copyTimer !== undefined) window.clearTimeout(copyTimer)
  copyTimer = window.setTimeout(() => { copied.value = false }, 2200)
}

function dismiss() {
  dismissed.value = true
  issued.value = false
  clearGuestOrderAutoPasswordIssued(normalizedOrderNo.value)
}

onUnmounted(() => {
  if (copyTimer !== undefined) window.clearTimeout(copyTimer)
})
</script>

<style scoped>
.nt-guest-cred-banner {
  display: grid;
  gap: 14px;
  padding: 16px 18px;
  border: 1px solid var(--nt-accent-border, rgba(13, 148, 115, 0.32));
  border-radius: 16px;
  background: var(--nt-accent-subtle, rgba(13, 148, 115, 0.08));
  color: var(--ui-text-primary, inherit);
}

.nt-guest-cred-banner.is-embedded {
  gap: 10px;
  padding: 12px;
  border: 1px solid var(--nt-accent-border, rgba(13, 148, 115, 0.22));
  border-radius: 12px;
  background: var(--nt-accent-subtle, rgba(13, 148, 115, 0.06));
}

.nt-guest-cred-head {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 12px;
  flex-wrap: wrap;
}

.nt-guest-cred-banner.is-embedded .nt-guest-cred-head {
  flex-wrap: nowrap;
  gap: 8px;
}

.nt-guest-cred-title-group {
  display: flex;
  align-items: flex-start;
  gap: 11px;
  min-width: 0;
  flex: 1 1 260px;
}

.nt-guest-cred-banner.is-embedded .nt-guest-cred-title-group {
  gap: 9px;
  flex: 1 1 auto;
}

.nt-guest-cred-icon {
  display: grid;
  place-items: center;
  width: 34px;
  height: 34px;
  flex: none;
  border-radius: 10px;
  background: var(--ui-accent-soft, rgba(13, 148, 115, 0.14));
  color: var(--ui-accent, #0d9473);
}

.nt-guest-cred-banner.is-embedded .nt-guest-cred-icon {
  width: 28px;
  height: 28px;
  border-radius: 8px;
}

.nt-guest-cred-title-group h2 {
  margin: 0;
  font-size: 14px;
  font-weight: 650;
  line-height: 1.35;
  color: var(--ui-text-primary, inherit);
}

.nt-guest-cred-banner.is-embedded .nt-guest-cred-title-group h2 {
  font-size: 13px;
}

.nt-guest-cred-title-group p {
  margin: 3px 0 0;
  font-size: 12px;
  line-height: 1.55;
  color: var(--ui-text-secondary, inherit);
  opacity: 0.9;
}

.nt-guest-cred-banner.is-embedded .nt-guest-cred-title-group p {
  font-size: 11.5px;
  line-height: 1.48;
}

.nt-guest-cred-actions {
  display: inline-flex;
  align-items: center;
  gap: 8px;
  flex: none;
}

.nt-guest-cred-copy {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  gap: 6px;
  min-height: 34px;
  padding: 0 12px;
  border: 1px solid var(--nt-purchase-border, #0d9473);
  border-radius: 999px;
  background: var(--nt-purchase-bg, #0d9473);
  color: var(--nt-purchase-fg, #ffffff);
  font-size: 12px;
  font-weight: 600;
  white-space: nowrap;
  cursor: pointer;
}

.nt-guest-cred-copy:hover {
  background: var(--nt-purchase-bg-hover, #0a7a5e);
}

.nt-guest-cred-copy--full {
  width: 100%;
  min-height: 34px;
  border-radius: 10px;
}

.nt-guest-cred-dismiss {
  display: grid;
  place-items: center;
  width: 30px;
  height: 30px;
  flex: none;
  border-radius: 8px;
  color: var(--ui-text-muted, inherit);
  cursor: pointer;
}

.nt-guest-cred-dismiss--embedded {
  width: 24px;
  height: 24px;
  margin-top: -2px;
  margin-right: -2px;
}

.nt-guest-cred-dismiss:hover {
  background: var(--ui-bg-soft, rgba(128, 128, 128, 0.12));
  color: var(--ui-text-primary, inherit);
}

.nt-guest-cred-grid {
  display: grid;
  grid-template-columns: repeat(3, minmax(0, 1fr));
  gap: 10px;
}

.nt-guest-cred-banner.is-embedded .nt-guest-cred-grid {
  grid-template-columns: minmax(0, 1fr);
  gap: 6px;
}

.nt-guest-cred-cell {
  display: grid;
  gap: 3px;
  min-width: 0;
  padding: 9px 11px;
  border: 1px solid var(--ui-border, rgba(128, 128, 128, 0.2));
  border-radius: 10px;
  background: var(--ui-bg-elevated, transparent);
}

.nt-guest-cred-banner.is-embedded .nt-guest-cred-cell {
  display: flex;
  align-items: baseline;
  justify-content: space-between;
  gap: 8px;
  padding: 6px 9px;
  border-radius: 8px;
}

.nt-guest-cred-cell span {
  font-size: 11px;
  color: var(--ui-text-muted, inherit);
  flex: none;
}

.nt-guest-cred-cell code {
  font-family: var(--nt-font-mono, ui-monospace, SFMono-Regular, Menlo, Consolas, monospace);
  font-size: 12.5px;
  font-weight: 600;
  color: var(--ui-text-primary, inherit);
  overflow-wrap: anywhere;
  user-select: all;
}

.nt-guest-cred-banner.is-embedded .nt-guest-cred-cell code {
  font-size: 11.5px;
  text-align: right;
}

/* 移动端顶部 44px 一行紧凑折叠凭证条 */
.nt-guest-cred-compact {
  border-bottom: 1px solid var(--nt-accent-border, rgba(13, 148, 115, 0.22));
  background: var(--nt-accent-subtle, rgba(13, 148, 115, 0.08));
  color: var(--ui-text-primary, inherit);
}

.nt-guest-cred-compact-summary {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  min-height: 44px;
  padding: 6px 12px;
  list-style: none;
  cursor: pointer;
  user-select: none;
}

.nt-guest-cred-compact-summary::-webkit-details-marker {
  display: none;
}

.nt-guest-cred-compact-left {
  display: inline-flex;
  align-items: center;
  gap: 7px;
  min-width: 0;
}

.nt-guest-cred-compact-icon {
  display: inline-grid;
  place-items: center;
  width: 24px;
  height: 24px;
  flex: none;
  border-radius: 7px;
  background: var(--ui-accent-soft, rgba(13, 148, 115, 0.16));
  color: var(--ui-accent, #0d9473);
}

.nt-guest-cred-compact-title {
  font-size: 12.5px;
  font-weight: 600;
  color: var(--ui-text-primary, inherit);
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}

.nt-guest-cred-compact-right {
  display: inline-flex;
  align-items: center;
  gap: 8px;
  flex: none;
}

.nt-guest-cred-compact-copy {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  min-height: 26px;
  padding: 0 9px;
  border: 1px solid var(--nt-purchase-border, #0d9473);
  border-radius: 999px;
  background: var(--nt-purchase-bg, #0d9473);
  color: var(--nt-purchase-fg, #ffffff);
  font-size: 11px;
  font-weight: 600;
  white-space: nowrap;
  cursor: pointer;
}

.nt-guest-cred-compact-toggle {
  display: inline-flex;
  align-items: center;
  gap: 2px;
  font-size: 11.5px;
  font-weight: 500;
  color: var(--ui-text-secondary, inherit);
  white-space: nowrap;
}

.nt-guest-cred-compact-chevron {
  transition: transform 0.2s ease;
}

.nt-guest-cred-compact[open] .nt-guest-cred-compact-chevron {
  transform: rotate(180deg);
}

.nt-guest-cred-compact-body {
  display: grid;
  gap: 8px;
  padding: 0 12px 10px;
}

.nt-guest-cred-compact-hint {
  margin: 0;
  font-size: 11.5px;
  line-height: 1.45;
  color: var(--ui-text-secondary, inherit);
}

.nt-guest-cred-compact-rows {
  display: grid;
  gap: 5px;
}

.nt-guest-cred-compact-rows .nt-guest-cred-cell {
  display: flex;
  align-items: baseline;
  justify-content: space-between;
  gap: 8px;
  padding: 5px 8px;
  border-radius: 8px;
}

.nt-guest-cred-compact-rows .nt-guest-cred-cell code {
  font-size: 11.5px;
  text-align: right;
}

@media (max-width: 720px) {
  .nt-guest-cred-grid {
    grid-template-columns: minmax(0, 1fr);
  }
}

@media (prefers-reduced-motion: reduce) {
  .nt-guest-cred-compact-chevron {
    transition: none;
  }
}
</style>
