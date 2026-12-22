<template>
  <div ref="rootRef" class="consent-block">
    <div
      class="agreement"
      :class="{ 'is-error': errorVisible, 'is-attention': shaking }"
    >
      <input
        :id="checkboxId"
        ref="checkboxRef"
        type="checkbox"
        :checked="modelValue"
        :disabled="disabled"
        :aria-labelledby="labelId"
        :aria-invalid="errorVisible ? 'true' : undefined"
        :aria-describedby="errorVisible ? errorId : undefined"
        @change="handleChange"
      />
      <span :id="labelId" class="agreement-text">
        <label :for="checkboxId" class="agreement-prefix">{{ t('needtoken.emailAuth.consentPrefix') }}</label><template v-for="(item, index) in policyLinks" :key="item.to"><template v-if="index > 0 && index < policyLinks.length - 1">{{ t('needtoken.emailAuth.consentComma') }}</template><template v-else-if="index === policyLinks.length - 1">{{ t('needtoken.emailAuth.consentAnd') }}</template>{{ t('needtoken.emailAuth.consentQuoteOpen') }}<router-link :to="item.to" target="_blank" rel="noopener noreferrer">{{ item.label }}</router-link>{{ t('needtoken.emailAuth.consentQuoteClose') }}</template>{{ t('needtoken.emailAuth.consentSuffix') }}
      </span>
    </div>
    <p v-if="errorVisible" :id="errorId" role="alert" class="consent-error">
      <CircleAlert :size="13" aria-hidden="true" />
      <span>{{ t('needtoken.emailAuth.consentRequired') }}</span>
    </p>
  </div>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, ref, useId, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { CircleAlert } from 'lucide-vue-next'
import { AUTH_CONSENT_POLICY_LINKS } from '../lib/authConsent'

const props = withDefaults(defineProps<{
  modelValue: boolean
  errorVisible?: boolean
  attentionTick?: number
  disabled?: boolean
}>(), {
  errorVisible: false,
  attentionTick: 0,
  disabled: false,
})

const emit = defineEmits<{
  'update:modelValue': [value: boolean]
}>()

const { t } = useI18n()
const uid = useId()
const checkboxId = `nt-auth-consent-${uid}`
const labelId = `nt-auth-consent-label-${uid}`
const errorId = `nt-auth-consent-error-${uid}`

const rootRef = ref<HTMLElement | null>(null)
const checkboxRef = ref<HTMLInputElement | null>(null)
const shaking = ref(false)
let shakeTimer: ReturnType<typeof setTimeout> | null = null

const policyLinks = computed(() =>
  AUTH_CONSENT_POLICY_LINKS.map((item) => ({
    to: item.to,
    label: t(item.labelKey),
  })),
)

function handleChange(event: Event) {
  const input = event.target as HTMLInputElement
  emit('update:modelValue', input.checked)
}

function triggerShake() {
  if (shakeTimer) {
    clearTimeout(shakeTimer)
    shakeTimer = null
  }
  shaking.value = false
  if (typeof window !== 'undefined' && window.matchMedia?.('(prefers-reduced-motion: reduce)').matches) {
    return
  }
  if (typeof requestAnimationFrame === 'function') {
    requestAnimationFrame(() => {
      shaking.value = true
      shakeTimer = setTimeout(() => {
        shaking.value = false
        shakeTimer = null
      }, 360)
    })
  } else {
    shaking.value = true
    shakeTimer = setTimeout(() => {
      shaking.value = false
      shakeTimer = null
    }, 360)
  }
}

function focusAndReveal() {
  const reducedMotion =
    typeof window !== 'undefined' &&
    window.matchMedia?.('(prefers-reduced-motion: reduce)').matches
  rootRef.value?.scrollIntoView({
    behavior: reducedMotion ? 'auto' : 'smooth',
    block: 'nearest',
  })
  checkboxRef.value?.focus({ preventScroll: true })
  triggerShake()
}

watch(
  () => props.attentionTick,
  (tick, prev) => {
    if (tick > 0 && tick !== prev) {
      focusAndReveal()
    }
  },
)

onBeforeUnmount(() => {
  if (shakeTimer) clearTimeout(shakeTimer)
})

defineExpose({ focusAndReveal })
</script>

<style scoped>
.consent-block {
  display: flex;
  flex-direction: column;
  gap: 4px;
}

.agreement {
  display: flex;
  align-items: flex-start;
  gap: 8px;
  padding: 5px 7px;
  margin: -2px -7px;
  border: 1px solid transparent;
  border-radius: 8px;
  font-size: 12px;
  line-height: 1.45;
  color: var(--ui-text-secondary);
  transition: border-color 160ms ease, background-color 160ms ease;
}

.agreement.is-error {
  border-color: var(--nt-danger-border);
  background: var(--nt-danger-bg);
}

.agreement.is-attention {
  animation: nt-consent-shake 340ms cubic-bezier(0.36, 0.07, 0.19, 0.97) both;
}

.agreement input[type='checkbox'] {
  accent-color: var(--ui-accent);
  width: 15px;
  height: 15px;
  margin-top: 2px;
  flex-shrink: 0;
  cursor: pointer;
}

.agreement-text {
  min-width: 0;
  flex: 1;
}

.agreement-prefix {
  cursor: pointer;
  color: inherit;
  font-weight: 400;
}

.agreement-text a {
  color: var(--ui-accent);
  font-weight: 500;
  text-decoration: none;
}

.agreement-text a:hover {
  text-decoration: underline;
  text-underline-offset: 2px;
}

.consent-error {
  display: flex;
  align-items: flex-start;
  gap: 5px;
  margin: 0;
  color: var(--nt-danger-ink);
  font-size: 11.5px;
  line-height: 1.4;
}

.consent-error > svg {
  flex-shrink: 0;
  margin-top: 2px;
}

@keyframes nt-consent-shake {
  0%, 100% {
    transform: translateX(0);
  }
  20%, 60% {
    transform: translateX(-4px);
  }
  40%, 80% {
    transform: translateX(4px);
  }
}

@media (prefers-reduced-motion: reduce) {
  .agreement {
    transition: none;
  }

  .agreement.is-attention {
    animation: none;
  }
}
</style>
