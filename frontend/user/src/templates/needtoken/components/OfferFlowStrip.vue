<template>
  <section class="nt-offer-flow" :aria-label="t('needtoken.purchaseCompact.fulfillmentPreviewTitle')" data-offer-flow-strip>
    <ol class="nt-offer-flow-list">
      <li class="nt-offer-flow-step">
        <span class="nt-offer-flow-icon" aria-hidden="true">
          <QrCode v-if="kind === 'recharge'" :size="15" />
          <CreditCard v-else :size="15" />
        </span>
        <span class="nt-offer-flow-label">{{ t(`needtoken.offerPage.flow.${kind}.s1`) }}</span>
      </li>

      <li class="nt-offer-flow-line" aria-hidden="true">
        <span class="nt-offer-flow-pulse nt-offer-flow-pulse--1" />
      </li>

      <li class="nt-offer-flow-step">
        <span class="nt-offer-flow-icon" aria-hidden="true">
          <KeyRound v-if="kind === 'recharge'" :size="15" />
          <ShieldCheck v-else-if="kind === 'account'" :size="15" />
          <Sparkles v-else :size="15" />
        </span>
        <span class="nt-offer-flow-label">{{ t(`needtoken.offerPage.flow.${kind}.s2`) }}</span>
        <Popover v-if="kind === 'recharge'" v-model:open="helpOpen">
          <PopoverTrigger as-child>
            <button
              type="button"
              class="nt-offer-flow-help"
              data-offer-auth-help-trigger
              :aria-label="t('needtoken.offerPage.authHelp.triggerAria')"
              :aria-expanded="helpOpen"
            >
              <CircleHelp :size="14" aria-hidden="true" />
            </button>
          </PopoverTrigger>
          <PopoverContent
            side="top"
            align="center"
            :side-offset="10"
            class="nt-offer-auth-popover"
            data-offer-auth-popover
          >
            <div class="nt-offer-auth-popover-head">
              <ShieldCheck :size="15" aria-hidden="true" />
              <strong>{{ t('needtoken.offerPage.authHelp.title') }}</strong>
            </div>
            <p class="nt-offer-auth-popover-body">{{ t('needtoken.offerPage.authHelp.body') }}</p>
            <p class="nt-offer-auth-popover-note">{{ t('needtoken.offerPage.authHelp.note') }}</p>
          </PopoverContent>
        </Popover>
      </li>

      <li class="nt-offer-flow-line" aria-hidden="true">
        <span class="nt-offer-flow-pulse nt-offer-flow-pulse--2" />
      </li>

      <li class="nt-offer-flow-step">
        <span class="nt-offer-flow-icon" aria-hidden="true">
          <Zap v-if="kind === 'recharge'" :size="15" />
          <LockKeyhole v-else-if="kind === 'account'" :size="15" />
          <CheckCircle2 v-else :size="15" />
        </span>
        <span class="nt-offer-flow-label">{{ t(`needtoken.offerPage.flow.${kind}.s3`) }}</span>
      </li>
    </ol>
  </section>
</template>

<script setup lang="ts">
import { ref } from 'vue'
import { useI18n } from 'vue-i18n'
import {
  CheckCircle2,
  CircleHelp,
  CreditCard,
  KeyRound,
  LockKeyhole,
  QrCode,
  ShieldCheck,
  Sparkles,
  Zap,
} from 'lucide-vue-next'
import { Popover, PopoverContent, PopoverTrigger } from '@/components/ui/popover'
import type { FulfillmentPreviewKind } from '../lib/purchaseFlowPresentation'

defineProps<{ kind: FulfillmentPreviewKind }>()
const { t } = useI18n()
const helpOpen = ref(false)
</script>

<style scoped>
.nt-offer-flow {
  margin-top: auto;
  padding: 13px 18px;
  border: 1px solid var(--nt-offer-divider);
  border-radius: 14px;
  background: var(--nt-offer-flow-bg);
}

.nt-offer-flow-list {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
  margin: 0;
  padding: 0;
  list-style: none;
}

.nt-offer-flow-step {
  display: inline-flex;
  align-items: center;
  gap: 8px;
  min-width: 0;
  flex: none;
  color: var(--ui-text-primary);
  font-size: 13px;
  font-weight: 500;
  line-height: 1.35;
}

.nt-offer-flow-icon {
  display: inline-grid;
  place-items: center;
  width: 30px;
  height: 30px;
  flex: none;
  border-radius: 50%;
  border: 1px solid color-mix(in srgb, var(--ui-accent) 30%, var(--nt-offer-divider));
  background: color-mix(in srgb, var(--ui-accent-soft) 72%, var(--ui-bg-elevated));
  color: var(--ui-accent);
  transition: border-color var(--nt-motion-enter, 180ms) var(--nt-motion-ease), transform var(--nt-duration-rebound, 480ms) var(--nt-ease-spring), box-shadow var(--nt-motion-enter, 180ms) var(--nt-motion-ease);
}

@media (hover: hover) {
  .nt-offer-flow-step:hover .nt-offer-flow-icon {
    border-color: var(--ui-accent);
    box-shadow: 0 0 0 3px color-mix(in srgb, var(--ui-accent) 16%, transparent);
    transform: translateY(-1px);
  }
}

.nt-offer-flow-label {
  white-space: nowrap;
}

.nt-offer-flow-help {
  display: inline-grid;
  place-items: center;
  width: 22px;
  height: 22px;
  margin-left: -3px;
  border-radius: 50%;
  color: var(--ui-text-muted);
  cursor: pointer;
  transition: color var(--nt-motion-fast, 120ms) var(--nt-motion-ease), background-color var(--nt-motion-fast, 120ms) var(--nt-motion-ease);
}

.nt-offer-flow-help:hover,
.nt-offer-flow-help[aria-expanded="true"] {
  color: var(--ui-accent);
  background: var(--ui-accent-soft);
}

.nt-offer-flow-line {
  position: relative;
  flex: 1 1 28px;
  min-width: 18px;
  height: 1px;
  background: var(--nt-offer-flow-line);
  overflow: hidden;
  border-radius: 999px;
}

.nt-offer-flow-pulse {
  position: absolute;
  inset-block: -0.5px;
  left: 0;
  width: 38%;
  height: 2px;
  background: var(--nt-offer-flow-pulse);
  opacity: 0;
  will-change: transform, opacity;
  animation: nt-flow-beam 4.2s var(--nt-motion-ease) infinite;
}

.nt-offer-flow-pulse--2 {
  animation-delay: 2.1s;
}

@keyframes nt-flow-beam {
  0% {
    opacity: 0;
    transform: translateX(-110%);
  }
  16% {
    opacity: 0.78;
  }
  42% {
    opacity: 0.78;
  }
  58% {
    opacity: 0;
    transform: translateX(280%);
  }
  100% {
    opacity: 0;
    transform: translateX(280%);
  }
}

@media (max-width: 600px) {
  .nt-offer-flow {
    padding: 12px 14px;
  }
  .nt-offer-flow-list {
    flex-direction: column;
    align-items: flex-start;
    gap: 8px;
  }
  .nt-offer-flow-line {
    width: 1px;
    height: 14px;
    min-width: 0;
    flex: none;
    margin-left: 14px;
  }
  .nt-offer-flow-pulse {
    display: none;
  }
  .nt-offer-flow-label {
    white-space: normal;
  }
}

@media (prefers-reduced-motion: reduce) {
  .nt-offer-flow-icon {
    transition: none;
  }
  .nt-offer-flow-step:hover .nt-offer-flow-icon {
    transform: none;
  }
  .nt-offer-flow-pulse {
    animation: none;
    display: none;
  }
}
</style>

<style>
.nt-offer-auth-popover {
  z-index: 95;
  width: min(304px, calc(100vw - 32px));
  padding: 13px 15px;
  border: 1px solid var(--nt-accent-border);
  border-radius: 14px;
  background: var(--ui-bg-elevated);
  color: var(--ui-text-primary);
  box-shadow: var(--nt-popover-shadow);
}

.nt-offer-auth-popover-head {
  display: flex;
  align-items: center;
  gap: 7px;
  color: var(--ui-text-primary);
  font-size: 13px;
}

.nt-offer-auth-popover-head svg {
  color: var(--ui-accent);
  flex: none;
}

.nt-offer-auth-popover-body {
  margin-top: 7px;
  color: var(--ui-text-secondary);
  font-size: 12px;
  line-height: 1.65;
}

.nt-offer-auth-popover-note {
  margin-top: 7px;
  padding-top: 7px;
  border-top: 1px solid var(--ui-border);
  color: var(--ui-accent);
  font-size: 11.5px;
  font-weight: 500;
  line-height: 1.5;
}
</style>
