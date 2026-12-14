<template>
  <section
    v-if="visible"
    class="nt-guest-cred-banner"
    data-guest-auto-password-banner
    role="region"
    :aria-label="t('needtoken.offerPage.guestCredBanner.title')"
  >
    <div class="nt-guest-cred-head">
      <div class="nt-guest-cred-title-group">
        <span class="nt-guest-cred-icon" aria-hidden="true">
          <KeyRound :size="16" />
        </span>
        <div class="min-w-0">
          <h2>{{ t('needtoken.offerPage.guestCredBanner.title') }}</h2>
          <p>{{ t('needtoken.offerPage.guestCredBanner.hint') }}</p>
        </div>
      </div>
      <div class="nt-guest-cred-actions">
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
    </div>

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
import { Check, Copy, KeyRound, X } from 'lucide-vue-next'
import { copyText } from '../utils/clipboard'
import {
  clearGuestOrderAutoPasswordIssued,
  isGuestOrderAutoPasswordIssued,
  loadGuestOrderAuth,
  type GuestOrderAuth,
} from '../utils/guestOrderAuth'

const props = defineProps<{ orderNo?: string | null }>()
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

.nt-guest-cred-head {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 12px;
  flex-wrap: wrap;
}

.nt-guest-cred-title-group {
  display: flex;
  align-items: flex-start;
  gap: 11px;
  min-width: 0;
  flex: 1 1 260px;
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

.nt-guest-cred-title-group h2 {
  margin: 0;
  font-size: 14px;
  font-weight: 650;
  line-height: 1.35;
  color: var(--ui-text-primary, inherit);
}

.nt-guest-cred-title-group p {
  margin: 3px 0 0;
  font-size: 12px;
  line-height: 1.55;
  color: var(--ui-text-secondary, inherit);
  opacity: 0.9;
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

.nt-guest-cred-dismiss {
  display: grid;
  place-items: center;
  width: 30px;
  height: 30px;
  border-radius: 8px;
  color: var(--ui-text-muted, inherit);
  cursor: pointer;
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

.nt-guest-cred-cell {
  display: grid;
  gap: 3px;
  min-width: 0;
  padding: 9px 11px;
  border: 1px solid var(--ui-border, rgba(128, 128, 128, 0.2));
  border-radius: 10px;
  background: var(--ui-bg-elevated, transparent);
}

.nt-guest-cred-cell span {
  font-size: 11px;
  color: var(--ui-text-muted, inherit);
}

.nt-guest-cred-cell code {
  font-family: var(--nt-font-mono, ui-monospace, SFMono-Regular, Menlo, Consolas, monospace);
  font-size: 12.5px;
  font-weight: 600;
  color: var(--ui-text-primary, inherit);
  overflow-wrap: anywhere;
  user-select: all;
}

@media (max-width: 720px) {
  .nt-guest-cred-grid {
    grid-template-columns: minmax(0, 1fr);
  }
}
</style>
