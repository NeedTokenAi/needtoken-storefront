<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref, useId, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import {
  ArrowDown,
  ArrowUp,
  CornerDownLeft,
  Delete,
  Eye,
  EyeOff,
  Loader2,
  Maximize2,
  Minimize2,
  RefreshCw,
  ShieldCheck,
  X,
  ZoomIn,
} from 'lucide-vue-next'
import {
  GOOGLE_CLOUD_LOGIN_DEFAULT_TIMEOUT_SEC,
  GOOGLE_CLOUD_LOGIN_MAX_RECONNECT_ATTEMPTS,
  GOOGLE_CLOUD_LOGIN_WARNING_THRESHOLD_SEC,
  createGeminiCloudLoginController,
  encodeKeyboardModifiers,
  formatRemainingCountdown,
  mapClientPointToCanvasCoords,
  sanitizeCloudLoginTextPayload,
  type CloudLoginConnectionState,
  type CloudLoginResumeCheckResult,
  type CloudLoginWebSocketLike,
  type GoogleCloudLoginMouseButton,
  type GoogleCloudLoginReconnectResult,
} from '../../utils/subscriptionAuthorization'

const props = withDefaults(
  defineProps<{
    open: boolean
    wsUrl: string
    wsProtocol: string
    wsTicket: string
    expiresAt: string
    timeoutSec?: number
    reconnectSession: () => Promise<GoogleCloudLoginReconnectResult>
    cancelSession: () => Promise<void>
    checkResumeStatus?: () => Promise<CloudLoginResumeCheckResult>
    webSocketFactory?: (url: string, protocols: string[]) => CloudLoginWebSocketLike
  }>(),
  {
    timeoutSec: GOOGLE_CLOUD_LOGIN_DEFAULT_TIMEOUT_SEC,
  },
)

const emit = defineEmits<{
  minimize: []
  'login-done': [payload: { email: string }]
  timeout: []
  cancelled: []
  'switch-extension': []
  ended: []
  'update-expires': [payload: { expiresAt: string; timeoutSec?: number }]
}>()

const { t } = useI18n()
const idPrefix = useId()
const titleId = `${idPrefix}-title`
const assistInputId = `${idPrefix}-assist-input`

const dialogRef = ref<HTMLDialogElement | null>(null)
const canvasStageRef = ref<HTMLDivElement | null>(null)
const canvasRef = ref<HTMLCanvasElement | null>(null)

const connectionState = ref<CloudLoginConnectionState>('idle')
const hasFirstFrame = ref(false)
const canvasWidth = ref(1280)
const canvasHeight = ref(800)
const effectiveExpiresAt = ref(props.expiresAt)
const effectiveTimeoutSec = ref(props.timeoutSec || GOOGLE_CLOUD_LOGIN_DEFAULT_TIMEOUT_SEC)
const nowMs = ref(Date.now())
const statusMessage = ref('')
const errorNotice = ref('')
const cancelling = ref(false)
const reconnectingAttempt = ref(0)

// Mobile 1.6x focus zoom & pan state
const zoomedFocus = ref(false)
const panX = ref(0)
const panY = ref(0)
const viewportHeightPx = ref<number | null>(null)

// Tap ripple visual confirmation
interface TapRipple {
  id: number
  x: number
  y: number
}
const ripples = ref<TapRipple[]>([])
let rippleSeq = 0

// Bottom input assist bar (cleared immediately on submit; never logged)
const assistText = ref('')
const assistPasswordMasked = ref(false)
const assistNotice = ref('')

let controller: ReturnType<typeof createGeminiCloudLoginController> | null = null
let countdownTimer: ReturnType<typeof setInterval> | undefined
let frameDecodeSeq = 0
let lastImage: HTMLImageElement | null = null
let activeTouchPointerId: number | null = null
let touchStartClientX = 0
let touchStartClientY = 0
let touchStartPanX = 0
let touchStartPanY = 0
let touchMovedAsPan = false

const FOCUS_ZOOM_SCALE = 1.6
const TOUCH_DRAG_THRESHOLD_PX = 8

const countdown = computed(() => formatRemainingCountdown(effectiveExpiresAt.value, nowMs.value))
const remainingSec = computed(() => Math.ceil(countdown.value.remainingMs / 1000))
const progressPercent = computed(() => {
  const totalMs = Math.max(1, effectiveTimeoutSec.value) * 1000
  return Math.max(0, Math.min(100, (countdown.value.remainingMs / totalMs) * 100))
})
const countdownSeverity = computed<'normal' | 'warning' | 'danger'>(() => {
  if (remainingSec.value <= 15) return 'danger'
  if (remainingSec.value <= GOOGLE_CLOUD_LOGIN_WARNING_THRESHOLD_SEC) return 'warning'
  return 'normal'
})

const dialogInlineStyle = computed(() => {
  if (viewportHeightPx.value && viewportHeightPx.value > 240) {
    return { '--cloud-login-vh': `${viewportHeightPx.value}px` }
  }
  return {}
})

const canvasTransformStyle = computed(() => {
  if (!zoomedFocus.value) return {}
  return {
    transform: `translate3d(${panX.value}px, ${panY.value}px, 0) scale(${FOCUS_ZOOM_SCALE})`,
    transformOrigin: 'center center',
  }
})

const statusDotClass = computed(() => {
  switch (connectionState.value) {
    case 'connected':
      return 'bg-emerald-500'
    case 'connecting':
    case 'reconnecting':
      return 'bg-amber-500 animate-pulse'
    case 'disconnected_failed':
    case 'timeout':
      return 'bg-destructive'
    default:
      return 'bg-muted-foreground'
  }
})

const headerStatusText = computed(() => {
  if (connectionState.value === 'reconnecting') {
    return t('subscriptionAuthorization.gemini.cloudLogin.statusReconnecting', {
      attempt: Math.max(1, reconnectingAttempt.value),
      max: GOOGLE_CLOUD_LOGIN_MAX_RECONNECT_ATTEMPTS,
    })
  }
  if (connectionState.value === 'connecting') {
    return hasFirstFrame.value
      ? t('subscriptionAuthorization.gemini.cloudLogin.statusConnecting')
      : t('subscriptionAuthorization.gemini.cloudLogin.skeletonConnecting')
  }
  if (connectionState.value === 'connected') {
    if (statusMessage.value) return statusMessage.value
    if (!hasFirstFrame.value) return t('subscriptionAuthorization.gemini.cloudLogin.skeletonLoadingPage')
    return zoomedFocus.value
      ? t('subscriptionAuthorization.gemini.cloudLogin.mobilePanHint')
      : t('subscriptionAuthorization.gemini.cloudLogin.readyHint')
  }
  if (connectionState.value === 'timeout') {
    return t('subscriptionAuthorization.gemini.cloudLogin.timeoutTitle')
  }
  if (connectionState.value === 'disconnected_failed') {
    return errorNotice.value || t('subscriptionAuthorization.gemini.cloudLogin.disconnectedTitle')
  }
  return t('subscriptionAuthorization.gemini.cloudLogin.readyHint')
})

const canSendInteractiveInput = computed(
  () => connectionState.value === 'connected' && !cancelling.value && !countdown.value.expired,
)

const clampPan = (nextX: number, nextY: number): { x: number; y: number } => {
  const stage = canvasStageRef.value
  if (!stage || !zoomedFocus.value) return { x: 0, y: 0 }
  const rect = stage.getBoundingClientRect()
  const maxX = Math.max(0, ((FOCUS_ZOOM_SCALE - 1) * rect.width) / 2 + 24)
  const maxY = Math.max(0, ((FOCUS_ZOOM_SCALE - 1) * rect.height) / 2 + 24)
  return {
    x: Math.max(-maxX, Math.min(maxX, Math.round(nextX))),
    y: Math.max(-maxY, Math.min(maxY, Math.round(nextY))),
  }
}

const toggleZoomFocus = () => {
  zoomedFocus.value = !zoomedFocus.value
  panX.value = 0
  panY.value = 0
}

const addTapRipple = (clientX: number, clientY: number) => {
  const stage = canvasStageRef.value
  if (!stage) return
  const rect = stage.getBoundingClientRect()
  const id = ++rippleSeq
  ripples.value.push({
    id,
    x: Math.round(clientX - rect.left),
    y: Math.round(clientY - rect.top),
  })
  setTimeout(() => {
    ripples.value = ripples.value.filter(item => item.id !== id)
  }, 320)
}

const drawBase64JpegFrame = (base64Data: string, width: number, height: number) => {
  const seq = ++frameDecodeSeq
  const img = new Image()
  lastImage = img
  img.onload = () => {
    if (seq !== frameDecodeSeq) return
    const canvas = canvasRef.value
    if (!canvas) return
    const targetW = width || img.naturalWidth || canvasWidth.value
    const targetH = height || img.naturalHeight || canvasHeight.value
    if (canvas.width !== targetW) canvas.width = targetW
    if (canvas.height !== targetH) canvas.height = targetH
    canvasWidth.value = targetW
    canvasHeight.value = targetH
    const ctx = canvas.getContext('2d')
    if (ctx) {
      ctx.drawImage(img, 0, 0, targetW, targetH)
    }
    hasFirstFrame.value = true
  }
  img.src = `data:image/jpeg;base64,${base64Data}`
}

const mapMouseButton = (button: number): GoogleCloudLoginMouseButton => {
  if (button === 1) return 'middle'
  if (button === 2) return 'right'
  return 'left'
}

const resolveCanvasCoords = (clientX: number, clientY: number) => {
  const canvas = canvasRef.value
  if (!canvas) return null
  return mapClientPointToCanvasCoords(
    clientX,
    clientY,
    canvas.getBoundingClientRect(),
    canvas.width || canvasWidth.value,
    canvas.height || canvasHeight.value,
  )
}

const onCanvasPointerDown = (event: PointerEvent) => {
  if (!canSendInteractiveInput.value) return
  if (event.pointerType === 'touch' || event.pointerType === 'pen') {
    activeTouchPointerId = event.pointerId
    touchStartClientX = event.clientX
    touchStartClientY = event.clientY
    touchStartPanX = panX.value
    touchStartPanY = panY.value
    touchMovedAsPan = false
    try {
      canvasRef.value?.setPointerCapture(event.pointerId)
    } catch {
      // ignore pointer capture failures in synthetic tests
    }
    return
  }
  canvasRef.value?.focus({ preventScroll: true })
  const pt = resolveCanvasCoords(event.clientX, event.clientY)
  if (!pt) return
  controller?.sendMouse('down', pt.x, pt.y, mapMouseButton(event.button), Math.min(3, Math.max(1, event.detail || 1)))
}

const onCanvasPointerMove = (event: PointerEvent) => {
  if (!canSendInteractiveInput.value) return
  if (event.pointerType === 'touch' || event.pointerType === 'pen') {
    if (activeTouchPointerId !== event.pointerId) return
    const dx = event.clientX - touchStartClientX
    const dy = event.clientY - touchStartClientY
    if (zoomedFocus.value && (touchMovedAsPan || Math.hypot(dx, dy) > TOUCH_DRAG_THRESHOLD_PX)) {
      touchMovedAsPan = true
      const clamped = clampPan(touchStartPanX + dx, touchStartPanY + dy)
      panX.value = clamped.x
      panY.value = clamped.y
    }
    return
  }
  const pt = resolveCanvasCoords(event.clientX, event.clientY)
  if (!pt) return
  controller?.sendMouse('move', pt.x, pt.y)
}

const onCanvasPointerUp = (event: PointerEvent) => {
  if (!canSendInteractiveInput.value) return
  if (event.pointerType === 'touch' || event.pointerType === 'pen') {
    if (activeTouchPointerId !== event.pointerId) return
    activeTouchPointerId = null
    try {
      canvasRef.value?.releasePointerCapture(event.pointerId)
    } catch {
      // ignore
    }
    if (touchMovedAsPan) {
      touchMovedAsPan = false
      return
    }
    const pt = resolveCanvasCoords(event.clientX, event.clientY)
    if (!pt) return
    addTapRipple(event.clientX, event.clientY)
    controller?.sendMouse('down', pt.x, pt.y, 'left', 1)
    controller?.sendMouse('up', pt.x, pt.y, 'left', 1)
    return
  }
  const pt = resolveCanvasCoords(event.clientX, event.clientY)
  if (!pt) return
  controller?.sendMouse('up', pt.x, pt.y, mapMouseButton(event.button), 1)
}

const onCanvasPointerCancel = (event: PointerEvent) => {
  if (activeTouchPointerId === event.pointerId) {
    activeTouchPointerId = null
    touchMovedAsPan = false
  }
}

const onCanvasWheel = (event: WheelEvent) => {
  if (!canSendInteractiveInput.value) return
  const pt = resolveCanvasCoords(event.clientX, event.clientY)
  if (!pt) return
  controller?.sendWheel(pt.x, pt.y, event.deltaX, event.deltaY)
}

const handleDesktopPaste = (text: string) => {
  if (!canSendInteractiveInput.value) return
  const sanitized = sanitizeCloudLoginTextPayload(text)
  if (!sanitized) return
  controller?.sendPaste(sanitized)
}

const onCanvasPaste = (event: ClipboardEvent) => {
  if (!props.open || !canSendInteractiveInput.value) return
  if (typeof document !== 'undefined' && document.activeElement !== canvasRef.value) return
  const text = event.clipboardData?.getData('text/plain') || ''
  if (text) {
    event.preventDefault()
    handleDesktopPaste(text)
  }
}

const onCanvasKeyDown = (event: KeyboardEvent) => {
  if (!canSendInteractiveInput.value) return
  if (event.isComposing || event.keyCode === 229) return
  const isPasteShortcut = (event.ctrlKey || event.metaKey) && !event.altKey && event.key.toLowerCase() === 'v'
  if (isPasteShortcut) {
    // Allow native browser paste event to fire so clipboardData is delivered via paste frame without permission prompts
    return
  }
  if (
    event.key === 'Tab' ||
    event.key === 'Backspace' ||
    event.key === 'Enter' ||
    event.key === ' ' ||
    event.key.startsWith('Arrow')
  ) {
    event.preventDefault()
  }
  controller?.sendKey('down', event.key, encodeKeyboardModifiers(event))
}

const onCanvasKeyUp = (event: KeyboardEvent) => {
  if (!canSendInteractiveInput.value) return
  if (event.isComposing || event.keyCode === 229) return
  const isPasteShortcut = (event.ctrlKey || event.metaKey) && !event.altKey && event.key.toLowerCase() === 'v'
  if (isPasteShortcut) return
  controller?.sendKey('up', event.key, encodeKeyboardModifiers(event))
}

// Bottom assist input submission: clears local value immediately, never logs input
const submitAssistInput = () => {
  const raw = assistText.value
  assistText.value = ''
  assistNotice.value = ''
  if (!canSendInteractiveInput.value || !raw) return
  const clean = sanitizeCloudLoginTextPayload(raw)
  if (!clean) {
    assistNotice.value = t('subscriptionAuthorization.gemini.cloudLogin.assistTooLong')
    return
  }
  controller?.sendText(clean)
}

const onAssistInputKeydown = (event: KeyboardEvent) => {
  if (event.key === 'Enter') {
    event.preventDefault()
    if (event.isComposing || event.keyCode === 229) return
    submitAssistInput()
  }
}

const sendQuickKey = (key: 'Backspace' | 'Enter') => {
  if (!canSendInteractiveInput.value) return
  controller?.sendKey('down', key, 0)
  controller?.sendKey('up', key, 0)
}

const sendQuickScroll = (deltaY: number) => {
  if (!canSendInteractiveInput.value) return
  controller?.sendWheel(Math.round(canvasWidth.value / 2), Math.round(canvasHeight.value / 2), 0, deltaY)
}

const requestFrameRefresh = () => {
  if (!canSendInteractiveInput.value) return
  controller?.sendRefresh()
}

const handleManualReconnect = async () => {
  errorNotice.value = ''
  await controller?.manualReconnect()
}

const handleCancelLogin = async (switchToExtension = false) => {
  if (cancelling.value) return
  cancelling.value = true
  assistText.value = ''
  try {
    controller?.destroy()
    controller = null
    await props.cancelSession()
  } catch {
    // Even if cancel request fails (already ended/expired), leave modal cleanly
  } finally {
    cancelling.value = false
    if (switchToExtension) {
      emit('switch-extension')
    } else {
      emit('cancelled')
    }
  }
}

const handleMinimize = () => {
  assistText.value = ''
  emit('minimize')
}

const onDialogCancel = (event: Event) => {
  // Keep remote session open on Escape; forward Escape when focused on canvas
  event.preventDefault()
  if (document.activeElement === canvasRef.value && canSendInteractiveInput.value) {
    controller?.sendKey('down', 'Escape', 0)
    controller?.sendKey('up', 'Escape', 0)
  }
}

const syncVisualViewport = () => {
  if (typeof window === 'undefined') return
  const vv = window.visualViewport
  if (vv && Number.isFinite(vv.height) && vv.height > 0) {
    viewportHeightPx.value = Math.round(vv.height)
  } else {
    viewportHeightPx.value = null
  }
}

const onVisibilityOrFocus = () => {
  if (!props.open) return
  if (typeof document !== 'undefined' && document.visibilityState === 'hidden') return
  void controller?.handleVisibilityResume()
}

const stopCountdown = () => {
  if (countdownTimer !== undefined) {
    clearInterval(countdownTimer)
    countdownTimer = undefined
  }
}

const startCountdown = () => {
  stopCountdown()
  nowMs.value = Date.now()
  countdownTimer = setInterval(() => {
    nowMs.value = Date.now()
    if (
      countdown.value.expired &&
      connectionState.value !== 'done' &&
      connectionState.value !== 'timeout' &&
      connectionState.value !== 'cancelled'
    ) {
      connectionState.value = 'timeout'
      controller?.destroy()
      controller = null
      emit('timeout')
    }
  }, 1000)
}

const teardownRuntime = () => {
  stopCountdown()
  controller?.destroy()
  controller = null
  assistText.value = ''
  assistNotice.value = ''
  if (lastImage) {
    lastImage.onload = null
    lastImage = null
  }
  frameDecodeSeq += 1
  if (typeof document !== 'undefined') {
    document.removeEventListener('visibilitychange', onVisibilityOrFocus)
  }
  if (typeof window !== 'undefined') {
    window.removeEventListener('focus', onVisibilityOrFocus)
    window.removeEventListener('paste', onCanvasPaste)
    window.visualViewport?.removeEventListener('resize', syncVisualViewport)
    window.visualViewport?.removeEventListener('scroll', syncVisualViewport)
  }
}

const startRuntime = () => {
  teardownRuntime()
  effectiveExpiresAt.value = props.expiresAt
  effectiveTimeoutSec.value = props.timeoutSec || GOOGLE_CLOUD_LOGIN_DEFAULT_TIMEOUT_SEC
  hasFirstFrame.value = false
  statusMessage.value = ''
  errorNotice.value = ''
  assistText.value = ''
  assistNotice.value = ''
  zoomedFocus.value = false
  panX.value = 0
  panY.value = 0
  reconnectingAttempt.value = 0
  connectionState.value = 'connecting'

  syncVisualViewport()
  if (typeof document !== 'undefined') {
    document.addEventListener('visibilitychange', onVisibilityOrFocus)
  }
  if (typeof window !== 'undefined') {
    window.addEventListener('focus', onVisibilityOrFocus)
    window.addEventListener('paste', onCanvasPaste)
    window.visualViewport?.addEventListener('resize', syncVisualViewport)
    window.visualViewport?.addEventListener('scroll', syncVisualViewport)
  }
  startCountdown()

  controller = createGeminiCloudLoginController({
    wsUrl: props.wsUrl,
    wsProtocol: props.wsProtocol,
    wsTicket: props.wsTicket,
    expiresAt: props.expiresAt,
    timeoutSec: effectiveTimeoutSec.value,
    reconnectSession: props.reconnectSession,
    checkResumeStatus: props.checkResumeStatus,
    webSocketFactory: props.webSocketFactory,
    onStateChange: (next) => {
      connectionState.value = next
      if (next === 'reconnecting' && controller) {
        reconnectingAttempt.value = controller.getReconnectAttempts()
      }
    },
    onFrame: (frame) => {
      drawBase64JpegFrame(frame.data, frame.width, frame.height)
    },
    onConnectedMeta: (meta) => {
      if (meta.expiresAt) {
        effectiveExpiresAt.value = meta.expiresAt
        emit('update-expires', { expiresAt: meta.expiresAt, timeoutSec: meta.timeoutSec })
      }
      if (meta.timeoutSec && meta.timeoutSec > 0) {
        effectiveTimeoutSec.value = meta.timeoutSec
      }
      if (meta.message) statusMessage.value = meta.message
    },
    onStatusMessage: (msg) => {
      statusMessage.value = msg
    },
    onLoginDone: ({ email }) => {
      assistText.value = ''
      stopCountdown()
      emit('login-done', { email })
    },
    onTimeout: () => {
      assistText.value = ''
      stopCountdown()
      emit('timeout')
    },
    onCancelled: () => {
      assistText.value = ''
      stopCountdown()
      emit('cancelled')
    },
    onError: ({ message }) => {
      errorNotice.value = message || t('subscriptionAuthorization.gemini.cloudLogin.disconnectedBody')
    },
    onEnded: () => {
      assistText.value = ''
      stopCountdown()
      emit('ended')
    },
  })
  controller.start()
}

const syncDialogVisibility = async (isOpen: boolean) => {
  await nextTick()
  const dialog = dialogRef.value
  if (!dialog) return
  if (isOpen) {
    if (!dialog.open) {
      if (typeof dialog.showModal === 'function') {
        dialog.showModal()
      } else {
        dialog.setAttribute('open', '')
      }
    }
    startRuntime()
  } else {
    teardownRuntime()
    if (dialog.open) {
      if (typeof dialog.close === 'function') {
        dialog.close()
      } else {
        dialog.removeAttribute('open')
      }
    }
  }
}

watch(
  () => [props.open, props.wsUrl, props.wsTicket] as const,
  ([isOpen]) => {
    void syncDialogVisibility(isOpen)
  },
)

onMounted(() => {
  if (props.open) {
    void syncDialogVisibility(true)
  }
})

onBeforeUnmount(() => {
  teardownRuntime()
  const dialog = dialogRef.value
  if (dialog?.open) {
    dialog.close()
  }
})
</script>

<template>
  <dialog
    ref="dialogRef"
    closedby="none"
    :aria-labelledby="titleId"
    :style="dialogInlineStyle"
    class="nt-cloud-login-dialog m-0 w-screen max-w-none flex-col overflow-hidden border-0 bg-card p-0 text-card-foreground shadow-2xl md:m-auto md:w-[min(94vw,56rem)] md:max-w-4xl md:rounded-2xl md:border md:border-border"
    data-gemini-cloud-login-modal
    @cancel="onDialogCancel"
  >
    <!-- Top Status Header -->
    <header class="shrink-0 border-b border-border bg-card">
      <div class="flex min-h-12 items-center justify-between gap-2 px-3 py-2 md:px-4">
        <div class="flex min-w-0 items-center gap-2">
          <span
            aria-hidden="true"
            class="inline-block h-2.5 w-2.5 shrink-0 rounded-full"
            :class="statusDotClass"
          />
          <h1
            :id="titleId"
            class="truncate text-sm font-semibold tracking-tight text-foreground md:text-base"
          >
            {{ t('subscriptionAuthorization.gemini.cloudLogin.modalTitle') }}
          </h1>
          <span
            class="hidden items-center gap-1 rounded-full border border-emerald-500/35 bg-emerald-500/10 px-2 py-0.5 text-[11px] font-medium text-emerald-700 md:inline-flex dark:text-emerald-300"
          >
            <ShieldCheck class="h-3 w-3 shrink-0" aria-hidden="true" />
            {{ t('subscriptionAuthorization.gemini.cloudLogin.isolatedBadge') }}
          </span>
        </div>

        <div class="flex shrink-0 items-center gap-1.5 md:gap-2">
          <span
            role="timer"
            aria-live="off"
            data-cloud-login-countdown
            class="inline-flex h-8 items-center rounded-full border px-2.5 font-mono text-xs font-semibold tabular-nums"
            :class="
              countdownSeverity === 'danger'
                ? 'animate-pulse border-destructive/60 bg-destructive/15 text-destructive'
                : countdownSeverity === 'warning'
                  ? 'animate-pulse border-amber-500/60 bg-amber-500/15 text-amber-800 dark:text-amber-300'
                  : 'border-border bg-secondary text-foreground'
            "
          >
            {{ countdown.formatted }}
          </span>

          <button
            type="button"
            class="inline-flex h-10 min-w-10 items-center justify-center gap-1.5 rounded-lg border border-border bg-background px-2.5 text-xs font-medium text-foreground transition-colors hover:bg-secondary disabled:opacity-50"
            :disabled="!canSendInteractiveInput"
            :aria-label="t('subscriptionAuthorization.gemini.cloudLogin.refreshFrame')"
            :title="t('subscriptionAuthorization.gemini.cloudLogin.refreshFrame')"
            data-cloud-login-refresh
            @click="requestFrameRefresh"
          >
            <RefreshCw class="h-4 w-4 shrink-0" aria-hidden="true" />
            <span class="hidden md:inline">{{ t('subscriptionAuthorization.gemini.cloudLogin.refreshFrame') }}</span>
          </button>

          <button
            type="button"
            class="hidden h-10 min-w-10 items-center justify-center rounded-lg border border-border bg-background px-2.5 text-xs font-medium text-muted-foreground transition-colors hover:bg-secondary hover:text-foreground md:inline-flex"
            :aria-label="t('subscriptionAuthorization.gemini.cloudLogin.minimizeWindow')"
            :title="t('subscriptionAuthorization.gemini.cloudLogin.minimizeWindow')"
            data-cloud-login-minimize
            @click="handleMinimize"
          >
            <X class="h-4 w-4" aria-hidden="true" />
          </button>

          <button
            type="button"
            class="inline-flex h-10 min-w-10 items-center justify-center rounded-lg border border-destructive/40 bg-destructive/10 px-2.5 text-xs font-medium text-destructive transition-colors hover:bg-destructive/15 disabled:opacity-50 md:px-3"
            :disabled="cancelling"
            data-cloud-login-cancel
            @click="handleCancelLogin(false)"
          >
            {{ t(cancelling ? 'subscriptionAuthorization.gemini.cloudLogin.cancelling' : 'subscriptionAuthorization.gemini.cloudLogin.cancelLogin') }}
          </button>
        </div>
      </div>

      <!-- Thin Countdown Progress Bar -->
      <div class="h-1 w-full overflow-hidden bg-secondary" aria-hidden="true">
        <div
          class="h-full transition-[width,background-color] duration-700 ease-linear"
          :class="
            countdownSeverity === 'danger'
              ? 'bg-destructive'
              : countdownSeverity === 'warning'
                ? 'bg-amber-500'
                : 'bg-emerald-500'
          "
          :style="{ width: `${progressPercent}%` }"
        />
      </div>

      <!-- Guidance & Mobile 1.6x Focus Toggle Strip -->
      <div class="flex items-center justify-between gap-2 bg-secondary/50 px-3 py-1.5 text-xs text-muted-foreground md:px-4">
        <p role="status" aria-live="polite" class="min-w-0 truncate">
          {{ headerStatusText }}
        </p>
        <button
          type="button"
          class="inline-flex h-10 shrink-0 items-center gap-1.5 rounded-lg border border-border bg-background px-2.5 text-xs font-medium text-foreground transition-colors hover:bg-secondary md:hidden"
          :aria-pressed="zoomedFocus"
          data-cloud-login-zoom-toggle
          @click="toggleZoomFocus"
        >
          <Minimize2 v-if="zoomedFocus" class="h-3.5 w-3.5 shrink-0" aria-hidden="true" />
          <ZoomIn v-else class="h-3.5 w-3.5 shrink-0" aria-hidden="true" />
          <span>{{
            t(
              zoomedFocus
                ? 'subscriptionAuthorization.gemini.cloudLogin.zoomFitScreen'
                : 'subscriptionAuthorization.gemini.cloudLogin.zoomFocusBox',
            )
          }}</span>
        </button>
        <span class="hidden shrink-0 items-center gap-1 text-[11px] text-muted-foreground md:inline-flex">
          <Maximize2 class="h-3 w-3 shrink-0" aria-hidden="true" />
          {{ t('subscriptionAuthorization.gemini.cloudLogin.desktopKeyboardHint') }}
        </span>
      </div>
    </header>

    <!-- Canvas Stage -->
    <div
      ref="canvasStageRef"
      class="relative flex min-h-0 flex-1 items-center justify-center overflow-hidden bg-slate-950 select-none md:aspect-[16/10] md:flex-initial"
      data-cloud-login-stage
    >
      <div
        class="relative flex h-full w-full items-center justify-center transition-transform duration-150 ease-out"
        :style="canvasTransformStyle"
      >
        <canvas
          ref="canvasRef"
          :width="canvasWidth"
          :height="canvasHeight"
          tabindex="0"
          :aria-label="t('subscriptionAuthorization.gemini.cloudLogin.canvasAriaLabel')"
          class="block max-h-full max-w-full touch-none object-contain outline-none focus-visible:ring-2 focus-visible:ring-primary/60"
          :class="zoomedFocus ? 'cursor-grab active:cursor-grabbing' : 'cursor-pointer'"
          data-cloud-login-canvas
          @pointerdown="onCanvasPointerDown"
          @pointermove="onCanvasPointerMove"
          @pointerup="onCanvasPointerUp"
          @pointercancel="onCanvasPointerCancel"
          @wheel.prevent="onCanvasWheel"
          @keydown="onCanvasKeyDown"
          @keyup="onCanvasKeyUp"
          @paste="onCanvasPaste"
          @contextmenu.prevent
        />
      </div>

      <!-- Tap Ripple Feedback Rings (300ms) -->
      <span
        v-for="ripple in ripples"
        :key="ripple.id"
        aria-hidden="true"
        class="nt-tap-ripple pointer-events-none absolute -translate-x-1/2 -translate-y-1/2 rounded-full border-2 border-emerald-400 bg-emerald-400/25"
        :style="{ left: `${ripple.x}px`, top: `${ripple.y}px` }"
      />

      <!-- Initial Frame Skeleton Overlay -->
      <div
        v-if="!hasFirstFrame && (connectionState === 'connecting' || connectionState === 'connected')"
        class="absolute inset-0 flex flex-col items-center justify-center gap-3 bg-slate-950/92 px-6 text-center text-slate-100"
        data-cloud-login-skeleton
      >
        <Loader2 class="h-8 w-8 animate-spin text-emerald-400" aria-hidden="true" />
        <p class="text-sm font-semibold">
          {{
            t(
              connectionState === 'connecting'
                ? 'subscriptionAuthorization.gemini.cloudLogin.skeletonConnecting'
                : 'subscriptionAuthorization.gemini.cloudLogin.skeletonLoadingPage',
            )
          }}
        </p>
        <p class="max-w-sm text-xs leading-relaxed text-slate-400">
          {{ t('subscriptionAuthorization.gemini.cloudLogin.privacyPromise') }}
        </p>
      </div>

      <!-- Auto-Reconnecting Overlay -->
      <div
        v-else-if="connectionState === 'reconnecting'"
        role="status"
        aria-live="polite"
        class="absolute inset-0 flex flex-col items-center justify-center gap-2.5 bg-slate-950/78 px-6 text-center text-slate-100 backdrop-blur-[2px]"
        data-cloud-login-reconnecting
      >
        <Loader2 class="h-7 w-7 animate-spin text-amber-400" aria-hidden="true" />
        <p class="text-sm font-semibold">
          {{
            t('subscriptionAuthorization.gemini.cloudLogin.statusReconnecting', {
              attempt: Math.max(1, reconnectingAttempt),
              max: GOOGLE_CLOUD_LOGIN_MAX_RECONNECT_ATTEMPTS,
            })
          }}
        </p>
      </div>

      <!-- Disconnected / Error Recovery Overlay -->
      <div
        v-else-if="connectionState === 'disconnected_failed'"
        role="alert"
        class="absolute inset-0 flex flex-col items-center justify-center gap-3 bg-slate-950/88 px-5 text-center text-slate-100 backdrop-blur-xs"
        data-cloud-login-disconnected
      >
        <p class="text-base font-semibold">
          {{ t('subscriptionAuthorization.gemini.cloudLogin.disconnectedTitle') }}
        </p>
        <p class="max-w-md text-xs leading-relaxed text-slate-300">
          {{ errorNotice || t('subscriptionAuthorization.gemini.cloudLogin.disconnectedBody') }}
        </p>
        <div class="mt-1 flex flex-wrap items-center justify-center gap-2.5">
          <button
            type="button"
            class="inline-flex h-10 min-w-28 items-center justify-center rounded-lg bg-emerald-600 px-4 text-xs font-semibold text-white transition-colors hover:bg-emerald-500"
            data-cloud-login-reconnect-btn
            @click="handleManualReconnect"
          >
            {{ t('subscriptionAuthorization.gemini.cloudLogin.reconnectButton') }}
          </button>
          <button
            type="button"
            class="inline-flex h-10 min-w-28 items-center justify-center rounded-lg border border-slate-500/70 bg-slate-800 px-4 text-xs font-medium text-slate-100 transition-colors hover:bg-slate-700"
            data-cloud-login-switch-ext-btn
            @click="handleCancelLogin(true)"
          >
            {{ t('subscriptionAuthorization.gemini.cloudLogin.cancelAndSwitchExtension') }}
          </button>
        </div>
      </div>

      <!-- Timeout Overlay -->
      <div
        v-else-if="connectionState === 'timeout'"
        role="alert"
        class="absolute inset-0 flex flex-col items-center justify-center gap-3 bg-slate-950/90 px-5 text-center text-slate-100"
        data-cloud-login-timeout
      >
        <p class="text-base font-semibold text-amber-300">
          {{ t('subscriptionAuthorization.gemini.cloudLogin.timeoutTitle') }}
        </p>
        <p class="max-w-md text-xs leading-relaxed text-slate-300">
          {{ t('subscriptionAuthorization.gemini.cloudLogin.timeoutBody') }}
        </p>
        <div class="mt-1 flex flex-wrap items-center justify-center gap-2.5">
          <button
            type="button"
            class="inline-flex h-10 items-center justify-center rounded-lg bg-primary px-4 text-xs font-semibold text-primary-foreground"
            @click="emit('timeout')"
          >
            {{ t('subscriptionAuthorization.gemini.cloudLogin.closeToRetry') }}
          </button>
          <button
            type="button"
            class="inline-flex h-10 items-center justify-center rounded-lg border border-slate-500/70 bg-slate-800 px-4 text-xs font-medium text-slate-100"
            @click="emit('switch-extension')"
          >
            {{ t('subscriptionAuthorization.gemini.cloudLogin.switchExtensionNow') }}
          </button>
        </div>
      </div>
    </div>

    <!-- Bottom Input Assist Bar (Always visible on mobile, compact optional helper on desktop) -->
    <footer
      class="shrink-0 border-t border-border bg-card px-2.5 pt-2 pb-[max(0.625rem,env(safe-area-inset-bottom))] md:px-4 md:py-2.5"
      data-cloud-login-assist-bar
    >
      <div class="flex flex-col gap-2 md:flex-row md:items-center">
        <form
          class="flex min-w-0 flex-1 items-center gap-1.5"
          @submit.prevent="submitAssistInput"
        >
          <label :for="assistInputId" class="sr-only">
            {{ t('subscriptionAuthorization.gemini.cloudLogin.assistInputLabel') }}
          </label>
          <div class="relative min-w-0 flex-1">
            <input
              :id="assistInputId"
              v-model="assistText"
              :type="assistPasswordMasked ? 'password' : 'text'"
              :placeholder="t('subscriptionAuthorization.gemini.cloudLogin.assistInputPlaceholder')"
              autocomplete="off"
              autocorrect="off"
              autocapitalize="off"
              spellcheck="false"
              :disabled="!canSendInteractiveInput"
              data-cloud-login-assist-input
              class="block h-10 w-full rounded-lg border border-border bg-background pr-10 pl-3 text-sm text-foreground placeholder:text-muted-foreground focus:border-primary focus:outline-none disabled:opacity-50"
              @keydown="onAssistInputKeydown"
            />
            <button
              type="button"
              class="absolute top-0 right-0 inline-flex h-10 w-10 items-center justify-center rounded-r-lg text-muted-foreground transition-colors hover:text-foreground"
              :aria-pressed="assistPasswordMasked"
              :aria-label="
                t(
                  assistPasswordMasked
                    ? 'subscriptionAuthorization.gemini.cloudLogin.showPlainText'
                    : 'subscriptionAuthorization.gemini.cloudLogin.maskPassword',
                )
              "
              data-cloud-login-mask-toggle
              @click="assistPasswordMasked = !assistPasswordMasked"
            >
              <EyeOff v-if="assistPasswordMasked" class="h-4 w-4" aria-hidden="true" />
              <Eye v-else class="h-4 w-4" aria-hidden="true" />
            </button>
          </div>

          <button
            type="submit"
            class="inline-flex h-10 min-w-14 shrink-0 items-center justify-center rounded-lg bg-primary px-3 text-xs font-semibold text-primary-foreground transition-opacity hover:opacity-90 disabled:opacity-50"
            :disabled="!canSendInteractiveInput || !assistText"
            data-cloud-login-assist-submit
          >
            {{ t('subscriptionAuthorization.gemini.cloudLogin.fillButton') }}
          </button>
        </form>

        <div class="grid grid-cols-4 gap-1.5 md:flex md:shrink-0 md:items-center">
          <button
            type="button"
            class="inline-flex h-10 min-w-10 items-center justify-center gap-1 rounded-lg border border-border bg-secondary/70 px-2 text-xs font-medium text-foreground transition-colors hover:bg-secondary disabled:opacity-50"
            :disabled="!canSendInteractiveInput"
            :aria-label="t('subscriptionAuthorization.gemini.cloudLogin.keyBackspace')"
            data-cloud-login-key-backspace
            @click="sendQuickKey('Backspace')"
          >
            <Delete class="h-4 w-4 shrink-0" aria-hidden="true" />
            <span>{{ t('subscriptionAuthorization.gemini.cloudLogin.keyBackspaceShort') }}</span>
          </button>
          <button
            type="button"
            class="inline-flex h-10 min-w-10 items-center justify-center gap-1 rounded-lg border border-border bg-secondary/70 px-2 text-xs font-medium text-foreground transition-colors hover:bg-secondary disabled:opacity-50"
            :disabled="!canSendInteractiveInput"
            :aria-label="t('subscriptionAuthorization.gemini.cloudLogin.keyEnter')"
            data-cloud-login-key-enter
            @click="sendQuickKey('Enter')"
          >
            <CornerDownLeft class="h-4 w-4 shrink-0" aria-hidden="true" />
            <span>{{ t('subscriptionAuthorization.gemini.cloudLogin.keyEnterShort') }}</span>
          </button>
          <button
            type="button"
            class="inline-flex h-10 min-w-10 items-center justify-center gap-1 rounded-lg border border-border bg-secondary/70 px-2 text-xs font-medium text-foreground transition-colors hover:bg-secondary disabled:opacity-50"
            :disabled="!canSendInteractiveInput"
            :aria-label="t('subscriptionAuthorization.gemini.cloudLogin.scrollUp')"
            data-cloud-login-scroll-up
            @click="sendQuickScroll(-240)"
          >
            <ArrowUp class="h-4 w-4 shrink-0" aria-hidden="true" />
            <span class="md:hidden">{{ t('subscriptionAuthorization.gemini.cloudLogin.scrollUpShort') }}</span>
          </button>
          <button
            type="button"
            class="inline-flex h-10 min-w-10 items-center justify-center gap-1 rounded-lg border border-border bg-secondary/70 px-2 text-xs font-medium text-foreground transition-colors hover:bg-secondary disabled:opacity-50"
            :disabled="!canSendInteractiveInput"
            :aria-label="t('subscriptionAuthorization.gemini.cloudLogin.scrollDown')"
            data-cloud-login-scroll-down
            @click="sendQuickScroll(240)"
          >
            <ArrowDown class="h-4 w-4 shrink-0" aria-hidden="true" />
            <span class="md:hidden">{{ t('subscriptionAuthorization.gemini.cloudLogin.scrollDownShort') }}</span>
          </button>
        </div>
      </div>

      <p v-if="assistNotice" role="alert" class="mt-1.5 text-xs text-destructive">
        {{ assistNotice }}
      </p>
    </footer>
  </dialog>
</template>

<style scoped>
.nt-cloud-login-dialog {
  height: var(--cloud-login-vh, 100dvh);
  max-height: var(--cloud-login-vh, 100dvh);
}

@media (min-width: 768px) {
  .nt-cloud-login-dialog {
    height: fit-content;
    max-height: 92dvh;
  }
}

.nt-cloud-login-dialog[open] {
  display: flex;
}

.nt-cloud-login-dialog:modal {
  overscroll-behavior: contain;
}

.nt-cloud-login-dialog::backdrop {
  background: rgba(9, 12, 20, 0.74);
  backdrop-filter: blur(4px);
  overflow: hidden;
  overscroll-behavior: contain;
}

.nt-tap-ripple {
  width: 36px;
  height: 36px;
  animation: nt-cloud-tap-ripple 300ms ease-out forwards;
}

@keyframes nt-cloud-tap-ripple {
  0% {
    opacity: 0.95;
    transform: translate(-50%, -50%) scale(0.45);
  }
  100% {
    opacity: 0;
    transform: translate(-50%, -50%) scale(1.65);
  }
}
</style>
