<template>
  <!-- Modal 形态：原生 <dialog>（遵循 Modern Web Guidance，支持 Esc / Light-dismiss / Safari 回退） -->
  <dialog
    v-if="mode === 'modal'"
    ref="dialogEl"
    class="nt-moin-dialog"
    closedby="any"
    :aria-labelledby="dialogTitleId"
    data-moin-embed-dialog
  >
    <div class="nt-moin-dialog-card">
      <header class="nt-moin-dialog-head">
        <div class="nt-moin-dialog-head-top">
          <div class="nt-moin-dialog-heading">
            <span class="nt-moin-lock-badge" aria-hidden="true">
              <LockKeyhole :size="15" />
            </span>
            <div class="min-w-0">
              <h1 :id="dialogTitleId" class="nt-moin-dialog-title">
                {{ t('payment.moincashEmbed.modalTitle') }}
              </h1>
              <p v-if="orderNo" class="nt-moin-dialog-sub" data-moin-embed-meta>
                <span class="nt-moin-dialog-order-no">{{ orderNo }}</span>
              </p>
            </div>
          </div>
          <div class="nt-moin-dialog-head-actions">
            <span v-if="statusPill" class="nt-moin-status-pill" :class="`is-${statusPill.tone}`" role="status">
              <LoaderCircle v-if="statusPill.spin" :size="12" class="nt-moin-spin" aria-hidden="true" />
              <CheckCircle2 v-else-if="statusPill.tone === 'success'" :size="12" aria-hidden="true" />
              <AlertTriangle v-else-if="statusPill.tone === 'warn'" :size="12" aria-hidden="true" />
              <span>{{ statusPill.text }}</span>
            </span>
            <button
              type="button"
              class="nt-moin-close-btn"
              autofocus
              data-moin-embed-close
              :aria-label="t('payment.moincashEmbed.closeModal')"
              @click="requestModalClose('dismiss')"
            >
              <X :size="17" aria-hidden="true" />
            </button>
          </div>
        </div>
        <div v-if="modalAmountVisible" class="nt-moin-dialog-amount-row" data-moin-embed-amount-row>
          <strong v-if="amountDisplay" class="nt-moin-dialog-amount" data-moin-embed-amount>{{ amountDisplay }}</strong>
          <span
            v-if="orderAmountDisplay"
            class="nt-moin-dialog-origin-amount"
            data-moin-embed-origin-amount
          >
            ({{ t('payment.moincashEmbed.originOrderAmountHint', { amount: orderAmountDisplay }) }})
          </span>
        </div>
      </header>

      <!-- 插槽：商品页游客单邮箱自动密码防丢凭证条可在此保持常驻可见 -->
      <div v-if="$slots.banner" class="nt-moin-slot-banner">
        <slot name="banner" />
      </div>

      <div class="nt-moin-body">
        <!-- 核对入账 Banner（绝不凭前端事件直接入账） -->
        <div v-if="isVerifyingState" class="nt-moin-verify-banner" role="status" aria-live="polite" data-moin-embed-verifying>
          <LoaderCircle :size="18" class="nt-moin-spin" aria-hidden="true" />
          <div class="min-w-0 flex-1">
            <strong>{{ t('payment.moincashEmbed.verifyingTitle') }}</strong>
            <p>{{ verifyError || t('payment.moincashEmbed.verifyingDesc') }}</p>
          </div>
        </div>

        <!-- 降级卡片（超时 / 不可用 / 取消 / 错误） -->
        <div v-if="fallbackState" class="nt-moin-fallback" role="alert" data-moin-embed-fallback>
          <div class="nt-moin-fallback-icon" aria-hidden="true">
            <AlertTriangle :size="22" />
          </div>
          <h2 class="nt-moin-fallback-title">{{ fallbackTitle }}</h2>
          <p class="nt-moin-fallback-desc">{{ fallbackDescription }}</p>
          <div class="nt-moin-fallback-actions">
            <button
              v-if="hasPayUrl"
              type="button"
              class="nt-moin-btn nt-moin-btn--primary"
              data-moin-embed-fallback-hosted
              @click="handleOpenHostedFallback"
            >
              <span>{{ t('payment.moincashEmbed.goHostedCta') }}</span>
              <ExternalLink :size="14" aria-hidden="true" />
            </button>
            <button
              v-if="canRetryEmbed"
              type="button"
              class="nt-moin-btn nt-moin-btn--secondary"
              data-moin-embed-retry
              @click="retryLoad"
            >
              <RotateCw :size="14" aria-hidden="true" />
              <span>{{ t('payment.moincashEmbed.retryEmbed') }}</span>
            </button>
            <button
              v-if="showChangeMethod"
              type="button"
              class="nt-moin-btn nt-moin-btn--ghost"
              data-moin-embed-change-method
              @click="handleChangeMethod"
            >
              <span>{{ t('payment.moincashEmbed.changeMethodCta') }}</span>
            </button>
          </div>
        </div>

        <!-- 嵌入式 iframe 主舞台 + 优雅骨架屏 -->
        <div v-else class="nt-moin-stage" data-moin-embed-stage>
          <div v-if="!ready" class="nt-moin-skeleton" role="status" aria-live="polite" data-moin-embed-skeleton>
            <div class="nt-moin-skel-bar nt-moin-skel-bar--lg" />
            <div class="nt-moin-skel-row">
              <div class="nt-moin-skel-chip" />
              <div class="nt-moin-skel-chip" />
              <div class="nt-moin-skel-chip" />
            </div>
            <div class="nt-moin-skel-box" />
            <div class="nt-moin-skel-bar nt-moin-skel-bar--sm" />
            <p class="nt-moin-skel-caption">
              <LoaderCircle :size="14" class="nt-moin-spin" aria-hidden="true" />
              <span>{{ t('payment.moincashEmbed.loading') }}</span>
            </p>
          </div>

          <iframe
            v-if="shouldMountIframe && iframeSrc"
            ref="iframeEl"
            :key="iframeKey"
            :src="iframeSrc"
            :title="t('payment.moincashEmbed.iframeTitle')"
            :sandbox="MOIN_EMBED_IFRAME_SANDBOX"
            allow="clipboard-write"
            referrerpolicy="strict-origin-when-cross-origin"
            scrolling="no"
            class="nt-moin-iframe"
            :class="{ 'is-ready': ready }"
            :style="{ height: `${frameHeight}px` }"
            data-moin-embed-iframe
          />
        </div>
      </div>

      <footer class="nt-moin-footer">
        <span class="nt-moin-footer-secure">
          <ShieldCheck :size="13" aria-hidden="true" />
          <span>{{ t('payment.moincashEmbed.poweredByHint') }}</span>
        </span>
        <div class="nt-moin-footer-links">
          <button
            v-if="hasPayUrl && !fallbackState"
            type="button"
            class="nt-moin-link-btn"
            data-moin-embed-footer-hosted
            @click="handleOpenHostedFallback"
          >
            <span>{{ t('payment.moincashEmbed.slowFallbackLink') }}</span>
            <ExternalLink :size="12" aria-hidden="true" />
          </button>
          <button
            v-if="showChangeMethod && !fallbackState"
            type="button"
            class="nt-moin-link-btn"
            @click="handleChangeMethod"
          >
            <span>{{ t('payment.moincashEmbed.changeMethodCta') }}</span>
          </button>
        </div>
      </footer>
    </div>
  </dialog>

  <!-- Inline 形态：直接无缝嵌入容器（用于 /pay 等桌面/移动内嵌场景） -->
  <section
    v-else
    class="nt-moin-inline"
    :aria-label="t('payment.moincashEmbed.iframeTitle')"
    data-moin-embed-inline
  >
    <div v-if="inlineHeaderVisible" class="nt-moin-inline-bar" data-moin-embed-inline-bar>
      <div class="nt-moin-inline-title-group">
        <span class="nt-moin-lock-badge nt-moin-lock-badge--sm" aria-hidden="true">
          <LockKeyhole :size="13" />
        </span>
        <span class="nt-moin-inline-label">{{ channelName || t('payment.channelTypes.moincash') }}</span>
        <strong v-if="amountDisplay" class="nt-moin-inline-amount" data-moin-embed-amount>{{ amountDisplay }}</strong>
        <span
          v-if="orderAmountDisplay"
          class="nt-moin-inline-origin-amount"
          data-moin-embed-origin-amount
        >
          ({{ t('payment.moincashEmbed.originOrderAmountHint', { amount: orderAmountDisplay }) }})
        </span>
      </div>
      <span v-if="statusPill" class="nt-moin-status-pill" :class="`is-${statusPill.tone}`" role="status">
        <LoaderCircle v-if="statusPill.spin" :size="12" class="nt-moin-spin" aria-hidden="true" />
        <CheckCircle2 v-else-if="statusPill.tone === 'success'" :size="12" aria-hidden="true" />
        <AlertTriangle v-else-if="statusPill.tone === 'warn'" :size="12" aria-hidden="true" />
        <span>{{ statusPill.text }}</span>
      </span>
    </div>

    <div v-if="$slots.banner" class="nt-moin-slot-banner nt-moin-slot-banner--inline">
      <slot name="banner" />
    </div>

    <div v-if="isVerifyingState" class="nt-moin-verify-banner" role="status" aria-live="polite" data-moin-embed-verifying>
      <LoaderCircle :size="18" class="nt-moin-spin" aria-hidden="true" />
      <div class="min-w-0 flex-1">
        <strong>{{ t('payment.moincashEmbed.verifyingTitle') }}</strong>
        <p>{{ verifyError || t('payment.moincashEmbed.verifyingDesc') }}</p>
      </div>
    </div>

    <div v-if="fallbackState" class="nt-moin-fallback" role="alert" data-moin-embed-fallback>
      <div class="nt-moin-fallback-icon" aria-hidden="true">
        <AlertTriangle :size="22" />
      </div>
      <h3 class="nt-moin-fallback-title">{{ fallbackTitle }}</h3>
      <p class="nt-moin-fallback-desc">{{ fallbackDescription }}</p>
      <div class="nt-moin-fallback-actions">
        <button
          v-if="hasPayUrl"
          type="button"
          class="nt-moin-btn nt-moin-btn--primary"
          data-moin-embed-fallback-hosted
          @click="handleOpenHostedFallback"
        >
          <span>{{ t('payment.moincashEmbed.goHostedCta') }}</span>
          <ExternalLink :size="14" aria-hidden="true" />
        </button>
        <button
          v-if="canRetryEmbed"
          type="button"
          class="nt-moin-btn nt-moin-btn--secondary"
          data-moin-embed-retry
          @click="retryLoad"
        >
          <RotateCw :size="14" aria-hidden="true" />
          <span>{{ t('payment.moincashEmbed.retryEmbed') }}</span>
        </button>
        <button
          v-if="showChangeMethod"
          type="button"
          class="nt-moin-btn nt-moin-btn--ghost"
          data-moin-embed-change-method
          @click="handleChangeMethod"
        >
          <span>{{ t('payment.moincashEmbed.changeMethodCta') }}</span>
        </button>
      </div>
    </div>

    <div v-else class="nt-moin-stage" data-moin-embed-stage>
      <div v-if="!ready" class="nt-moin-skeleton" role="status" aria-live="polite" data-moin-embed-skeleton>
        <div class="nt-moin-skel-bar nt-moin-skel-bar--lg" />
        <div class="nt-moin-skel-row">
          <div class="nt-moin-skel-chip" />
          <div class="nt-moin-skel-chip" />
          <div class="nt-moin-skel-chip" />
        </div>
        <div class="nt-moin-skel-box" />
        <div class="nt-moin-skel-bar nt-moin-skel-bar--sm" />
        <p class="nt-moin-skel-caption">
          <LoaderCircle :size="14" class="nt-moin-spin" aria-hidden="true" />
          <span>{{ t('payment.moincashEmbed.loading') }}</span>
        </p>
      </div>

      <iframe
        v-if="shouldMountIframe && iframeSrc"
        ref="iframeEl"
        :key="iframeKey"
        :src="iframeSrc"
        :title="t('payment.moincashEmbed.iframeTitle')"
        :sandbox="MOIN_EMBED_IFRAME_SANDBOX"
        allow="clipboard-write"
        referrerpolicy="strict-origin-when-cross-origin"
        scrolling="no"
        class="nt-moin-iframe"
        :class="{ 'is-ready': ready }"
        :style="{ height: `${frameHeight}px` }"
        data-moin-embed-iframe
      />
    </div>

    <footer class="nt-moin-footer nt-moin-footer--inline">
      <span class="nt-moin-footer-secure">
        <ShieldCheck :size="13" aria-hidden="true" />
        <span>{{ t('payment.moincashEmbed.poweredByHint') }}</span>
      </span>
      <button
        v-if="hasPayUrl && !fallbackState"
        type="button"
        class="nt-moin-link-btn"
        data-moin-embed-footer-hosted
        @click="handleOpenHostedFallback"
      >
        <span>{{ t('payment.moincashEmbed.slowFallbackLink') }}</span>
        <ExternalLink :size="12" aria-hidden="true" />
      </button>
    </footer>
  </section>
</template>

<script setup lang="ts">
import { computed, nextTick, onMounted, onUnmounted, ref, useId, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import {
  AlertTriangle,
  CheckCircle2,
  ExternalLink,
  LoaderCircle,
  LockKeyhole,
  RotateCw,
  ShieldCheck,
  X,
} from 'lucide-vue-next'
import { useTheme } from '../../../utils/theme'
import {
  buildMoinCashEmbedUrl,
  buildMoinCashThemePayload,
  buildMoinHostCommand,
  isTrustedMoinOrigin,
  isValidMoinClientSecret,
  MOIN_EMBED_IFRAME_SANDBOX,
  MOIN_EMBED_LOAD_TIMEOUT_MS,
  MOIN_EMBED_MIN_HEIGHT,
  normalizeMoinLocale,
  parseMoinEmbedMessage,
  resolveMoinEmbedOrigin,
  sanitizeMoinVisualTheme,
  type MoinAttemptCreatedDetail,
  type MoinBridgeStatus,
  type MoinCancelDetail,
  type MoinDensity,
  type MoinEmbedMode,
  type MoinErrorDetail,
  type MoinMethodSelectedDetail,
  type MoinPaidDetail,
  type MoinReadyDetail,
  type MoinStatusDetail,
  type MoinUnavailableDetail,
  type MoinVisualTheme,
} from '../lib/moinCashEmbedProtocol'

type FallbackKind = 'timeout' | 'unavailable' | 'cancelled' | 'error' | 'invalid_token'

interface FallbackState {
  kind: FallbackKind
  detailMessage?: string
}

const props = withDefaults(defineProps<{
  clientSecret: string
  embedOrigin?: string
  payUrl?: string
  mode?: MoinEmbedMode
  open?: boolean
  orderNo?: string
  amountDisplay?: string
  orderAmountDisplay?: string
  channelName?: string
  verifying?: boolean
  verifyError?: string
  loadTimeoutMs?: number
  density?: MoinDensity
  frameless?: boolean
  hideHeader?: boolean
  showChangeMethod?: boolean
}>(), {
  embedOrigin: '',
  payUrl: '',
  mode: 'inline',
  open: false,
  orderNo: '',
  amountDisplay: '',
  orderAmountDisplay: '',
  channelName: '',
  verifying: false,
  verifyError: '',
  loadTimeoutMs: MOIN_EMBED_LOAD_TIMEOUT_MS,
  density: undefined,
  frameless: true,
  hideHeader: true,
  showChangeMethod: true,
})

const emit = defineEmits<{
  ready: [detail: MoinReadyDetail]
  methodSelected: [detail: MoinMethodSelectedDetail]
  attemptCreated: [detail: MoinAttemptCreatedDetail]
  status: [detail: MoinStatusDetail]
  paid: [detail: MoinPaidDetail]
  cancel: [detail: MoinCancelDetail]
  unavailable: [detail: MoinUnavailableDetail]
  error: [detail: MoinErrorDetail]
  fallbackHosted: [payUrl: string]
  changeMethod: []
  close: [reason: string]
}>()

const { t, locale } = useI18n()
const { theme } = useTheme()
const dialogTitleId = useId()

const dialogEl = ref<HTMLDialogElement | null>(null)
const iframeEl = ref<HTMLIFrameElement | null>(null)
const ready = ref(false)
const paidEmitted = ref(false)
const frameHeight = ref(340)
const bridgeStatus = ref<MoinBridgeStatus | null>(null)
const statusConfirmations = ref<number | null>(null)
const statusRequiredConfirmations = ref<number | null>(null)
const fallbackState = ref<FallbackState | null>(null)
const reloadNonce = ref(0)
const iframeSrc = ref('')

let loadTimer: number | null = null
let programmaticClose = false
let cleanupDialogListeners: (() => void) | null = null

const effectiveDensity = computed<MoinDensity>(() => props.density ?? (props.mode === 'modal' ? 'compact' : 'comfortable'))
const resolvedOrigin = computed(() => resolveMoinEmbedOrigin(props.embedOrigin, props.payUrl))
const normalizedPayUrl = computed(() => String(props.payUrl || '').trim())
const hasPayUrl = computed(() => /^https?:\/\//i.test(normalizedPayUrl.value))
const shouldMountIframe = computed(() => (props.mode === 'modal' ? props.open : true))
const iframeKey = computed(() => `${props.clientSecret}-${reloadNonce.value}`)

const currentThemeTokens = computed<MoinVisualTheme>(() => (
  buildMoinCashThemePayload(theme.value, effectiveDensity.value, {
    frameless: props.frameless,
    hideHeader: props.hideHeader,
  })
))

const isVerifyingState = computed(() => Boolean(props.verifying || paidEmitted.value))

const modalAmountVisible = computed(() => Boolean(props.amountDisplay || props.orderAmountDisplay))

const inlineHeaderVisible = computed(() => Boolean(
  statusPill.value || props.orderNo || props.amountDisplay || props.orderAmountDisplay || props.channelName,
))

const statusPill = computed(() => {
  if (isVerifyingState.value) {
    return {
      tone: 'success' as const,
      spin: true,
      text: t('payment.moincashEmbed.statusVerifying'),
    }
  }
  switch (bridgeStatus.value) {
    case 'seen': {
      const hasConfirmations =
        typeof statusConfirmations.value === 'number' &&
        typeof statusRequiredConfirmations.value === 'number' &&
        statusRequiredConfirmations.value > 0
      return {
        tone: 'info' as const,
        spin: true,
        text: hasConfirmations
          ? t('payment.moincashEmbed.statusConfirmingProgress', {
            current: statusConfirmations.value,
            total: statusRequiredConfirmations.value,
          })
          : t('payment.moincashEmbed.statusSeen'),
      }
    }
    case 'paid':
    case 'settled':
      return {
        tone: 'success' as const,
        spin: false,
        text: t('payment.moincashEmbed.statusVerifying'),
      }
    case 'expired':
      return {
        tone: 'warn' as const,
        spin: false,
        text: t('payment.moincashEmbed.statusExpired'),
      }
    case 'cancelled':
      return {
        tone: 'warn' as const,
        spin: false,
        text: t('payment.moincashEmbed.statusCancelled'),
      }
    case 'pending':
      return {
        tone: 'neutral' as const,
        spin: false,
        text: t('payment.moincashEmbed.statusPending'),
      }
    default:
      return null
  }
})

const fallbackTitle = computed(() => {
  switch (fallbackState.value?.kind) {
    case 'timeout':
      return t('payment.moincashEmbed.fallbackTimeoutTitle')
    case 'cancelled':
      return t('payment.moincashEmbed.fallbackCancelledTitle')
    case 'unavailable':
      return t('payment.moincashEmbed.fallbackUnavailableTitle')
    default:
      return t('payment.moincashEmbed.fallbackErrorTitle')
  }
})

const fallbackDescription = computed(() => {
  if (fallbackState.value?.detailMessage) return fallbackState.value.detailMessage
  switch (fallbackState.value?.kind) {
    case 'timeout':
      return t('payment.moincashEmbed.fallbackTimeoutDesc')
    case 'cancelled':
      return t('payment.moincashEmbed.fallbackCancelledDesc')
    case 'unavailable':
      return t('payment.moincashEmbed.fallbackUnavailableDesc')
    default:
      return t('payment.moincashEmbed.fallbackErrorDesc')
  }
})

const canRetryEmbed = computed(() => (
  fallbackState.value?.kind === 'timeout' || fallbackState.value?.kind === 'error'
))

function clearLoadTimeout() {
  if (loadTimer !== null && typeof window !== 'undefined') {
    window.clearTimeout(loadTimer)
    loadTimer = null
  }
}

function startLoadTimeout() {
  clearLoadTimeout()
  if (typeof window === 'undefined') return
  const timeoutMs = Number(props.loadTimeoutMs)
  if (!Number.isFinite(timeoutMs) || timeoutMs <= 0) return
  loadTimer = window.setTimeout(() => {
    if (ready.value || fallbackState.value) return
    fallbackState.value = { kind: 'timeout' }
    emit('error', {
      code: 'EMBED_LOAD_TIMEOUT',
      message: t('payment.moincashEmbed.fallbackTimeoutDesc'),
    })
  }, timeoutMs)
}

function postCommandToIframe(type: 'set_theme' | 'set_locale' | 'refresh', payload: Record<string, unknown> = {}) {
  const win = iframeEl.value?.contentWindow
  if (!win) return
  try {
    win.postMessage(buildMoinHostCommand(type, payload), resolvedOrigin.value)
  } catch {
    // iframe 卸载或跨域不可达时静默忽略
  }
}

function setTheme(override?: MoinVisualTheme) {
  const safeTheme = sanitizeMoinVisualTheme({ ...currentThemeTokens.value, ...(override || {}) })
  if (ready.value) {
    postCommandToIframe('set_theme', safeTheme as Record<string, unknown>)
  }
}

function setLocale(nextLocale: string) {
  const normalized = normalizeMoinLocale(nextLocale, 'en')
  if (ready.value) {
    postCommandToIframe('set_locale', { locale: normalized })
  }
}

function refresh() {
  if (ready.value) {
    postCommandToIframe('refresh', {})
  } else {
    retryLoad()
  }
}

function rebuildIframeUrl() {
  ready.value = false
  fallbackState.value = null
  bridgeStatus.value = null
  statusConfirmations.value = null
  statusRequiredConfirmations.value = null

  if (!shouldMountIframe.value) {
    clearLoadTimeout()
    iframeSrc.value = ''
    return
  }

  if (!isValidMoinClientSecret(props.clientSecret)) {
    clearLoadTimeout()
    iframeSrc.value = ''
    fallbackState.value = { kind: 'invalid_token' }
    emit('error', { code: 'INVALID_CLIENT_SECRET', message: t('payment.moincashEmbed.fallbackErrorDesc') })
    return
  }

  try {
    iframeSrc.value = buildMoinCashEmbedUrl({
      embedOrigin: props.embedOrigin,
      payUrl: props.payUrl,
      locale: locale.value,
      clientSecret: props.clientSecret,
      theme: currentThemeTokens.value,
      frameless: props.frameless,
      hideHeader: props.hideHeader,
    })
    startLoadTimeout()
  } catch {
    clearLoadTimeout()
    iframeSrc.value = ''
    fallbackState.value = { kind: 'invalid_token' }
  }
}

function retryLoad() {
  reloadNonce.value += 1
  rebuildIframeUrl()
}

function requestModalClose(reason = 'dismiss') {
  const dialog = dialogEl.value
  if (!dialog || !dialog.open) {
    emit('close', reason)
    return
  }
  if (typeof dialog.close === 'function') {
    dialog.close(reason)
  } else {
    dialog.removeAttribute('open')
    emit('close', reason)
  }
}

function syncDialogOpenState(shouldOpen: boolean) {
  const dialog = dialogEl.value
  if (!dialog) return
  if (shouldOpen) {
    if (!dialog.open) {
      if (typeof dialog.showModal === 'function') {
        dialog.showModal()
      } else {
        dialog.setAttribute('open', '')
      }
    }
  } else if (dialog.open) {
    programmaticClose = true
    if (typeof dialog.close === 'function') {
      dialog.close()
    } else {
      dialog.removeAttribute('open')
    }
    programmaticClose = false
  }
}

function bindDialogEvents(dialog: HTMLDialogElement) {
  const onClose = () => {
    const returnVal = dialog.returnValue
    dialog.returnValue = ''
    if (programmaticClose) return
    emit('close', returnVal || 'modal_closed')
  }
  dialog.addEventListener('close', onClose)

  // Safari fallback: when HTMLDialogElement.prototype.closedBy is unavailable,
  // support light-dismiss only when both press and release happen outside the dialog box.
  const supportsClosedBy = typeof HTMLDialogElement !== 'undefined' && 'closedBy' in HTMLDialogElement.prototype
  let pressedOutside = false
  const isOutside = (event: PointerEvent) => {
    const rect = dialog.getBoundingClientRect()
    return (
      event.clientX < rect.left ||
      event.clientX > rect.right ||
      event.clientY < rect.top ||
      event.clientY > rect.bottom
    )
  }
  const onPointerDown = (event: PointerEvent) => {
    pressedOutside = isOutside(event)
  }
  const onPointerUp = (event: PointerEvent) => {
    if (pressedOutside && isOutside(event)) {
      dialog.close('backdrop')
    }
    pressedOutside = false
  }
  if (!supportsClosedBy) {
    dialog.addEventListener('pointerdown', onPointerDown)
    dialog.addEventListener('pointerup', onPointerUp)
  }

  return () => {
    dialog.removeEventListener('close', onClose)
    if (!supportsClosedBy) {
      dialog.removeEventListener('pointerdown', onPointerDown)
      dialog.removeEventListener('pointerup', onPointerUp)
    }
  }
}

function handleMessage(event: MessageEvent) {
  const frameWindow = iframeEl.value?.contentWindow
  if (!frameWindow || event.source !== frameWindow) return
  if (!isTrustedMoinOrigin(event, resolvedOrigin.value)) return

  const parsed = parseMoinEmbedMessage(event.data, props.clientSecret)
  if (!parsed) return

  switch (parsed.type) {
    case 'ready': {
      clearLoadTimeout()
      ready.value = true
      fallbackState.value = null
      postCommandToIframe('set_theme', currentThemeTokens.value as Record<string, unknown>)
      emit('ready', parsed.payload)
      break
    }
    case 'resize': {
      frameHeight.value = Math.max(MOIN_EMBED_MIN_HEIGHT, parsed.height)
      break
    }
    case 'method_selected': {
      emit('methodSelected', parsed.payload)
      break
    }
    case 'attempt_created': {
      emit('attemptCreated', parsed.payload)
      break
    }
    case 'status': {
      bridgeStatus.value = parsed.payload.status
      statusConfirmations.value =
        typeof parsed.payload.confirmations === 'number' ? parsed.payload.confirmations : null
      statusRequiredConfirmations.value =
        typeof parsed.payload.requiredConfirmations === 'number' ? parsed.payload.requiredConfirmations : null
      emit('status', parsed.payload)
      if ((parsed.payload.status === 'paid' || parsed.payload.status === 'settled') && !paidEmitted.value) {
        paidEmitted.value = true
        emit('paid', {
          status: parsed.payload.status,
          attemptId: parsed.payload.attemptId ?? null,
          orderNo: parsed.payload.orderNo ?? null,
        })
      }
      break
    }
    case 'paid': {
      bridgeStatus.value = parsed.payload.status === 'settled' ? 'settled' : 'paid'
      if (!paidEmitted.value) {
        paidEmitted.value = true
        emit('paid', parsed.payload)
      }
      break
    }
    case 'cancel': {
      clearLoadTimeout()
      bridgeStatus.value = 'cancelled'
      fallbackState.value = { kind: 'cancelled' }
      emit('cancel', parsed.payload)
      break
    }
    case 'unavailable': {
      clearLoadTimeout()
      fallbackState.value = { kind: 'unavailable' }
      emit('unavailable', parsed.payload)
      break
    }
    case 'error': {
      clearLoadTimeout()
      const detailMessage = typeof parsed.payload.message === 'string' && parsed.payload.message.trim()
        ? parsed.payload.message.trim()
        : undefined
      fallbackState.value = { kind: 'error', detailMessage }
      emit('error', parsed.payload)
      break
    }
    case 'dismiss_requested': {
      if (props.mode === 'modal') {
        requestModalClose('escape')
      }
      break
    }
  }
}

function handleOpenHostedFallback() {
  if (!hasPayUrl.value) return
  emit('fallbackHosted', normalizedPayUrl.value)
}

function handleChangeMethod() {
  if (props.mode === 'modal') {
    syncDialogOpenState(false)
  }
  emit('changeMethod')
}

watch(
  () => [props.clientSecret, props.embedOrigin, props.mode, props.open] as const,
  ([nextSecret], prev) => {
    const prevSecret = prev?.[0] ?? ''
    if (nextSecret !== prevSecret) {
      paidEmitted.value = false
      frameHeight.value = 340
    }
    if (props.mode === 'modal') {
      void nextTick(() => {
        syncDialogOpenState(props.open)
      })
    }
    rebuildIframeUrl()
  },
  { immediate: true },
)

watch(currentThemeTokens, (nextTheme) => {
  if (ready.value) {
    postCommandToIframe('set_theme', nextTheme as Record<string, unknown>)
  }
})

watch(locale, (nextLocale) => {
  if (ready.value) {
    postCommandToIframe('set_locale', { locale: normalizeMoinLocale(nextLocale, 'en') })
  } else if (shouldMountIframe.value && !fallbackState.value) {
    rebuildIframeUrl()
  }
})

watch(dialogEl, (nextDialog) => {
  cleanupDialogListeners?.()
  cleanupDialogListeners = null
  if (nextDialog) {
    cleanupDialogListeners = bindDialogEvents(nextDialog)
    if (props.mode === 'modal' && props.open) {
      syncDialogOpenState(true)
    }
  }
})

onMounted(() => {
  if (typeof window !== 'undefined') {
    window.addEventListener('message', handleMessage)
  }
})

onUnmounted(() => {
  clearLoadTimeout()
  cleanupDialogListeners?.()
  cleanupDialogListeners = null
  if (typeof window !== 'undefined') {
    window.removeEventListener('message', handleMessage)
  }
  syncDialogOpenState(false)
})

defineExpose({
  refresh,
  setTheme,
  setLocale,
  retryLoad,
})
</script>

<style scoped>
/* 原生 <dialog> 顶层模态容器（遵循 Modern Web Guidance，与 moin.cash v1.1.0 无框模式 460px 容器精确贴合） */
dialog.nt-moin-dialog {
  width: min(460px, calc(100vw - 24px));
  max-width: 100%;
  max-height: calc(100dvh - 32px);
  margin: auto;
  padding: 0;
  border: 0;
  border-radius: 18px;
  background: transparent;
  color: var(--ui-text-primary, #0f1714);
  text-align: left;
  overflow-y: auto;
  overscroll-behavior: contain;
}

dialog.nt-moin-dialog[open] {
  display: block;
}

dialog.nt-moin-dialog::backdrop {
  background: rgba(7, 12, 10, 0.62);
  backdrop-filter: blur(4px);
  overflow: hidden;
  overscroll-behavior: contain;
}

.nt-moin-dialog-card {
  display: flex;
  flex-direction: column;
  overflow: hidden;
  border: 1px solid var(--nt-offer-shell-border, rgba(15, 23, 20, 0.12));
  border-radius: 18px;
  background: var(--ui-bg-elevated, #ffffff);
  box-shadow: 0 24px 64px -18px rgba(7, 12, 10, 0.36);
}

:global(.dark) .nt-moin-dialog-card {
  border-color: var(--nt-offer-shell-border, rgba(148, 179, 165, 0.18));
  background: var(--ui-bg-elevated, #0e1218);
  color: var(--ui-text-primary, #e8edf3);
}

.nt-moin-dialog-head {
  display: flex;
  flex-direction: column;
  gap: 5px;
  padding: 10px 16px;
  border-bottom: 1px solid var(--nt-offer-divider, rgba(15, 23, 20, 0.08));
}

:global(.dark) .nt-moin-dialog-head {
  border-bottom-color: var(--nt-offer-divider, rgba(148, 179, 165, 0.12));
}

.nt-moin-dialog-head-top {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
}

.nt-moin-dialog-heading {
  display: flex;
  align-items: center;
  gap: 10px;
  min-width: 0;
}

.nt-moin-dialog-title {
  margin: 0;
  font-size: 14.5px;
  font-weight: 650;
  line-height: 1.3;
  color: var(--ui-text-primary, #0f1714);
}

:global(.dark) .nt-moin-dialog-title {
  color: var(--ui-text-primary, #e8edf3);
}

.nt-moin-dialog-sub {
  display: flex;
  align-items: baseline;
  gap: 6px;
  margin: 1px 0 0;
  font-size: 11.5px;
  color: var(--ui-text-muted, #667770);
  font-variant-numeric: tabular-nums;
}

.nt-moin-dialog-order-no {
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.nt-moin-dialog-amount-row {
  display: flex;
  align-items: baseline;
  flex-wrap: wrap;
  gap: 2px 8px;
  padding-left: 42px;
  font-variant-numeric: tabular-nums;
}

.nt-moin-dialog-amount {
  flex: none;
  font-size: 19px;
  font-weight: 700;
  line-height: 1.2;
  letter-spacing: -0.02em;
  color: var(--ui-text-primary, #0f1714);
}

:global(.dark) .nt-moin-dialog-amount {
  color: var(--ui-text-primary, #f1f5f9);
}

.nt-moin-dialog-origin-amount {
  flex: none;
  font-size: 12px;
  font-weight: 450;
  color: var(--ui-text-muted, #667770);
  opacity: 0.9;
}

:global(.dark) .nt-moin-dialog-sub {
  color: var(--ui-text-muted, #94a3b8);
}

:global(.dark) .nt-moin-dialog-origin-amount {
  color: var(--ui-text-muted, #94a3b8);
}

.nt-moin-dialog-head-actions {
  display: inline-flex;
  align-items: center;
  gap: 8px;
  flex: none;
}

.nt-moin-lock-badge {
  display: inline-grid;
  place-items: center;
  width: 32px;
  height: 32px;
  flex: none;
  border-radius: 10px;
  background: var(--ui-accent-soft, rgba(5, 150, 105, 0.12));
  color: var(--ui-accent, #059669);
}

.nt-moin-lock-badge--sm {
  width: 24px;
  height: 24px;
  border-radius: 7px;
}

:global(.dark) .nt-moin-lock-badge {
  background: var(--ui-accent-soft, rgba(16, 185, 129, 0.15));
  color: var(--ui-accent, #10b981);
}

.nt-moin-close-btn {
  display: inline-grid;
  place-items: center;
  width: 32px;
  height: 32px;
  border: 1px solid var(--ui-border, rgba(15, 23, 20, 0.12));
  border-radius: 10px;
  background: transparent;
  color: var(--ui-text-secondary, #43524c);
  cursor: pointer;
}

.nt-moin-close-btn:hover {
  background: var(--ui-bg-soft, #eef2f0);
  color: var(--ui-text-primary, #0f1714);
}

:global(.dark) .nt-moin-close-btn {
  border-color: var(--ui-border, rgba(148, 163, 184, 0.2));
  color: var(--ui-text-secondary, #b4bfcc);
}

:global(.dark) .nt-moin-close-btn:hover {
  background: var(--ui-bg-soft, #141a22);
  color: var(--ui-text-primary, #e8edf3);
}

.nt-moin-close-btn:focus-visible {
  outline: 2px solid var(--ui-accent, #059669);
  outline-offset: 2px;
}

.nt-moin-slot-banner {
  padding: 8px 16px 0;
  text-align: left;
}

.nt-moin-slot-banner :deep(.nt-guest-cred-banner) {
  gap: 6px;
  padding: 8px 10px;
  border-radius: 12px;
}

.nt-moin-slot-banner :deep(.nt-guest-cred-grid) {
  grid-template-columns: minmax(0, 1fr);
  gap: 4px;
}

.nt-moin-slot-banner :deep(.nt-guest-cred-cell) {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
  padding: 4px 8px;
}

.nt-moin-slot-banner :deep(.nt-guest-cred-cell span) {
  flex: none;
}

.nt-moin-slot-banner :deep(.nt-guest-cred-cell code) {
  font-size: 11.5px;
  text-align: right;
}

.nt-moin-slot-banner--inline {
  padding: 0 0 12px;
}

.nt-moin-body {
  padding: 10px 16px 12px;
}

/* Inline 外壳（贴合 moin.cash v1.1.0 无框模式，无嵌套内框与双滚动条） */
.nt-moin-inline {
  display: flex;
  flex-direction: column;
  gap: 10px;
  width: 100%;
  min-width: 0;
  padding: 14px 16px;
  border: 1px solid var(--nt-offer-shell-border, rgba(15, 23, 20, 0.1));
  border-radius: 16px;
  background: var(--ui-bg-elevated, #ffffff);
  text-align: left;
}

:global(.dark) .nt-moin-inline {
  border-color: var(--nt-offer-shell-border, rgba(148, 179, 165, 0.16));
  background: var(--ui-bg-elevated, #0e1218);
}

.nt-moin-inline-bar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  flex-wrap: wrap;
  gap: 8px;
  padding-bottom: 10px;
  border-bottom: 1px solid var(--nt-offer-divider, rgba(15, 23, 20, 0.08));
}

:global(.dark) .nt-moin-inline-bar {
  border-bottom-color: var(--nt-offer-divider, rgba(148, 179, 165, 0.12));
}

.nt-moin-inline-title-group {
  display: inline-flex;
  align-items: baseline;
  flex-wrap: wrap;
  gap: 4px 8px;
  min-width: 0;
}

.nt-moin-inline-label {
  font-size: 13.5px;
  font-weight: 620;
  color: var(--ui-text-primary, #0f1714);
}

:global(.dark) .nt-moin-inline-label {
  color: var(--ui-text-primary, #e8edf3);
}

.nt-moin-inline-amount {
  font-size: 15px;
  font-weight: 700;
  letter-spacing: -0.015em;
  color: var(--ui-accent, #059669);
  font-variant-numeric: tabular-nums;
}

:global(.dark) .nt-moin-inline-amount {
  color: var(--ui-accent, #10b981);
}

.nt-moin-inline-origin-amount {
  font-size: 12px;
  font-weight: 450;
  color: var(--ui-text-muted, #667770);
  font-variant-numeric: tabular-nums;
  opacity: 0.9;
}

:global(.dark) .nt-moin-inline-origin-amount {
  color: var(--ui-text-muted, #94a3b8);
}

/* 状态胶囊 */
.nt-moin-status-pill {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  padding: 4px 10px;
  border-radius: 999px;
  font-size: 11.5px;
  font-weight: 600;
  line-height: 1.2;
  white-space: nowrap;
}

.nt-moin-status-pill.is-neutral {
  background: rgba(15, 23, 20, 0.06);
  color: var(--ui-text-secondary, #43524c);
}

:global(.dark) .nt-moin-status-pill.is-neutral {
  background: rgba(148, 163, 184, 0.14);
  color: #cbd5e1;
}

.nt-moin-status-pill.is-info {
  background: rgba(14, 165, 233, 0.12);
  color: #0369a1;
}

:global(.dark) .nt-moin-status-pill.is-info {
  background: rgba(56, 189, 248, 0.16);
  color: #7dd3fc;
}

.nt-moin-status-pill.is-success {
  background: rgba(5, 150, 105, 0.12);
  color: #047857;
}

:global(.dark) .nt-moin-status-pill.is-success {
  background: rgba(16, 185, 129, 0.16);
  color: #6ee7b7;
}

.nt-moin-status-pill.is-warn {
  background: rgba(217, 119, 6, 0.12);
  color: #b45309;
}

:global(.dark) .nt-moin-status-pill.is-warn {
  background: rgba(245, 158, 11, 0.16);
  color: #fcd34d;
}

/* 核对入账 Banner */
.nt-moin-verify-banner {
  display: flex;
  align-items: flex-start;
  gap: 10px;
  margin-bottom: 12px;
  padding: 12px 14px;
  border: 1px solid rgba(5, 150, 105, 0.3);
  border-radius: 12px;
  background: rgba(5, 150, 105, 0.09);
  color: #065f46;
}

:global(.dark) .nt-moin-verify-banner {
  border-color: rgba(16, 185, 129, 0.32);
  background: rgba(16, 185, 129, 0.12);
  color: #a7f3d0;
}

.nt-moin-verify-banner strong {
  display: block;
  font-size: 13px;
  font-weight: 650;
}

.nt-moin-verify-banner p {
  margin: 2px 0 0;
  font-size: 12px;
  line-height: 1.5;
  opacity: 0.92;
}

/* iframe 舞台 + 骨架屏（去掉灰底圆角套娃外框，与弹窗面板无缝融边） */
.nt-moin-stage {
  position: relative;
  width: 100%;
  min-height: 240px;
  border-radius: 0;
  overflow: hidden;
  background: transparent;
}

:global(.dark) .nt-moin-stage {
  background: transparent;
}

.nt-moin-iframe {
  display: block;
  width: 100%;
  min-height: 240px;
  border: 0;
  background: transparent;
  overflow: hidden;
  opacity: 0;
  transition: height 140ms ease, opacity 180ms ease;
}

.nt-moin-iframe.is-ready {
  opacity: 1;
}

.nt-moin-skeleton {
  position: absolute;
  inset: 0;
  z-index: 2;
  display: flex;
  flex-direction: column;
  justify-content: center;
  gap: 14px;
  padding: 20px;
  background: var(--ui-bg-elevated, #ffffff);
}

:global(.dark) .nt-moin-skeleton {
  background: var(--ui-bg-elevated, #0e1218);
}

.nt-moin-skel-bar,
.nt-moin-skel-chip,
.nt-moin-skel-box {
  border-radius: 10px;
  background: linear-gradient(
    90deg,
    var(--nt-skeleton-base, #e4ebe7) 25%,
    var(--nt-skeleton-sheen, rgba(255, 255, 255, 0.72)) 50%,
    var(--nt-skeleton-base, #e4ebe7) 75%
  );
  background-size: 220% 100%;
  animation: nt-moin-shimmer 1.4s ease-in-out infinite;
}

:global(.dark) .nt-moin-skel-bar,
:global(.dark) .nt-moin-skel-chip,
:global(.dark) .nt-moin-skel-box {
  background: linear-gradient(90deg, #161f1c 25%, #202d28 50%, #161f1c 75%);
  background-size: 220% 100%;
}

.nt-moin-skel-bar--lg {
  height: 22px;
  width: 58%;
}

.nt-moin-skel-bar--sm {
  height: 14px;
  width: 42%;
}

.nt-moin-skel-row {
  display: grid;
  grid-template-columns: repeat(3, minmax(0, 1fr));
  gap: 8px;
}

.nt-moin-skel-chip {
  height: 36px;
}

.nt-moin-skel-box {
  height: 120px;
}

.nt-moin-skel-caption {
  display: inline-flex;
  align-items: center;
  gap: 7px;
  margin: 4px 0 0;
  font-size: 12.5px;
  color: var(--ui-text-muted, #667770);
}

:global(.dark) .nt-moin-skel-caption {
  color: #94a3b8;
}

/* 降级卡片 */
.nt-moin-fallback {
  display: flex;
  flex-direction: column;
  align-items: center;
  text-align: center;
  gap: 10px;
  padding: 28px 20px;
  border: 1px dashed var(--ui-border-strong, rgba(15, 23, 20, 0.2));
  border-radius: 14px;
  background: var(--nt-offer-note-bg, #f4f7f5);
}

:global(.dark) .nt-moin-fallback {
  border-color: rgba(148, 179, 165, 0.24);
  background: rgba(255, 255, 255, 0.03);
}

.nt-moin-fallback-icon {
  display: grid;
  place-items: center;
  width: 44px;
  height: 44px;
  border-radius: 50%;
  background: rgba(217, 119, 6, 0.14);
  color: #b45309;
}

:global(.dark) .nt-moin-fallback-icon {
  background: rgba(245, 158, 11, 0.16);
  color: #fcd34d;
}

.nt-moin-fallback-title {
  margin: 0;
  font-size: 15.5px;
  font-weight: 650;
  color: var(--ui-text-primary, #0f1714);
}

:global(.dark) .nt-moin-fallback-title {
  color: #e8edf3;
}

.nt-moin-fallback-desc {
  margin: 0;
  max-width: 42ch;
  font-size: 13px;
  line-height: 1.6;
  color: var(--ui-text-secondary, #43524c);
}

:global(.dark) .nt-moin-fallback-desc {
  color: #b4bfcc;
}

.nt-moin-fallback-actions {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  justify-content: center;
  gap: 8px;
  margin-top: 6px;
}

.nt-moin-btn {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  gap: 6px;
  min-height: 38px;
  padding: 0 15px;
  border-radius: 999px;
  font-size: 13px;
  font-weight: 600;
  cursor: pointer;
}

.nt-moin-btn--primary {
  border: 1px solid #059669;
  background: #059669;
  color: #ffffff;
}

.nt-moin-btn--primary:hover {
  background: #047857;
}

:global(.dark) .nt-moin-btn--primary {
  border-color: #10b981;
  background: #10b981;
  color: #04110d;
}

:global(.dark) .nt-moin-btn--primary:hover {
  background: #34d399;
}

.nt-moin-btn--secondary {
  border: 1px solid var(--ui-border-strong, rgba(15, 23, 20, 0.18));
  background: var(--ui-bg-elevated, #ffffff);
  color: var(--ui-text-primary, #0f1714);
}

:global(.dark) .nt-moin-btn--secondary {
  border-color: rgba(148, 163, 184, 0.28);
  background: #141a22;
  color: #e8edf3;
}

.nt-moin-btn--ghost {
  border: 1px solid transparent;
  background: transparent;
  color: var(--ui-text-secondary, #43524c);
}

:global(.dark) .nt-moin-btn--ghost {
  color: #b4bfcc;
}

.nt-moin-btn--ghost:hover {
  color: var(--ui-text-primary, #0f1714);
}

:global(.dark) .nt-moin-btn--ghost:hover {
  color: #ffffff;
}

/* 底部兜底栏 */
.nt-moin-footer {
  display: flex;
  align-items: center;
  justify-content: space-between;
  flex-wrap: wrap;
  gap: 5px 10px;
  padding: 8px 14px;
  border-top: 1px solid var(--nt-offer-divider, rgba(15, 23, 20, 0.08));
  background: var(--nt-offer-note-bg, #f4f7f5);
  font-size: 11px;
}

:global(.dark) .nt-moin-footer {
  border-top-color: var(--nt-offer-divider, rgba(148, 179, 165, 0.12));
  background: rgba(255, 255, 255, 0.025);
}

.nt-moin-footer--inline {
  padding: 10px 4px 0;
  background: transparent;
}

:global(.dark) .nt-moin-footer--inline {
  background: transparent;
}

.nt-moin-footer-secure {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  color: var(--ui-text-muted, #667770);
}

:global(.dark) .nt-moin-footer-secure {
  color: #94a3b8;
}

.nt-moin-footer-links {
  display: inline-flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 12px;
}

.nt-moin-link-btn {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  padding: 0;
  border: 0;
  background: transparent;
  color: var(--ui-accent, #059669);
  font-size: 11.5px;
  font-weight: 600;
  cursor: pointer;
}

:global(.dark) .nt-moin-link-btn {
  color: var(--ui-accent, #10b981);
}

.nt-moin-link-btn:hover {
  text-decoration: underline;
}

.nt-moin-spin {
  animation: nt-moin-rotate 0.9s linear infinite;
}

@keyframes nt-moin-rotate {
  to { transform: rotate(360deg); }
}

@keyframes nt-moin-shimmer {
  0% { background-position: 200% 0; }
  100% { background-position: -200% 0; }
}

@media (max-width: 640px) {
  dialog.nt-moin-dialog {
    width: min(460px, calc(100vw - 16px));
    max-height: calc(100dvh - 16px);
    border-radius: 16px;
  }

  .nt-moin-dialog-card {
    border-radius: 16px;
  }

  .nt-moin-dialog-head,
  .nt-moin-footer {
    padding-inline: 12px;
  }

  .nt-moin-dialog-amount-row {
    padding-left: 0;
  }

  .nt-moin-dialog-amount {
    font-size: 18px;
  }

  .nt-moin-body {
    padding: 10px 12px 12px;
  }

  .nt-moin-slot-banner {
    padding: 8px 12px 0;
  }

  .nt-moin-inline {
    padding: 12px;
    border-radius: 16px;
  }
}

@media (prefers-reduced-motion: reduce) {
  .nt-moin-iframe,
  .nt-moin-skel-bar,
  .nt-moin-skel-chip,
  .nt-moin-skel-box,
  .nt-moin-spin {
    animation: none;
    transition: none;
  }
}
</style>
