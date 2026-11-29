<template>
  <dialog
    ref="dialogEl"
    class="nt-login-notice-dialog m-auto w-[calc(100%-2rem)] max-w-md rounded-2xl border border-border bg-card p-0 text-foreground shadow-2xl outline-none"
    aria-labelledby="nt-login-notice-title"
    @cancel.prevent="dismissCurrent"
  >
    <div v-if="activeNotice" class="space-y-4 p-6">
      <div class="flex items-start justify-between gap-3">
        <div class="flex items-center gap-3">
          <span class="grid h-10 w-10 shrink-0 place-items-center rounded-xl border border-amber-500/35 bg-amber-500/12 text-amber-600 dark:text-amber-400">
            <ShieldAlert class="h-5 w-5" />
          </span>
          <div>
            <h2 id="nt-login-notice-title" class="text-base font-bold text-foreground">
              {{ t('needtoken.deviceGuard.alertTitle') }}
            </h2>
            <p class="mt-0.5 text-xs text-muted-foreground">
              {{ t('needtoken.deviceGuard.alertSubtitle') }}
            </p>
          </div>
        </div>
        <span
          v-if="pendingQueue.length > 1"
          class="shrink-0 rounded-full bg-primary/10 px-2 py-0.5 font-mono text-[11px] font-semibold text-primary"
        >
          1 / {{ pendingQueue.length }}
        </span>
      </div>

      <div class="space-y-2 rounded-xl border bg-muted/30 p-3.5 text-xs">
        <div class="flex items-center justify-between gap-2">
          <span class="text-muted-foreground">{{ t('needtoken.deviceGuard.deviceLabel') }}</span>
          <span class="font-semibold text-foreground">{{ activeNotice.device_name || t('needtoken.deviceGuard.unknownDevice') }}</span>
        </div>
        <div class="flex items-center justify-between gap-2">
          <span class="text-muted-foreground">{{ t('needtoken.deviceGuard.ipLocationLabel') }}</span>
          <span class="font-mono font-medium text-foreground">
            {{ activeNotice.client_ip || '-' }}
            <template v-if="activeNotice.location"> · {{ activeNotice.location }}</template>
          </span>
        </div>
        <div class="flex items-center justify-between gap-2">
          <span class="text-muted-foreground">{{ t('needtoken.deviceGuard.loginTimeLabel') }}</span>
          <span class="text-foreground">{{ formatNoticeTime(activeNotice.created_at) }}</span>
        </div>
      </div>

      <div class="space-y-2">
        <span class="block text-xs font-semibold text-foreground">
          {{ t('needtoken.deviceGuard.allowDurationLabel') }}
        </span>
        <div class="grid grid-cols-2 gap-2 sm:grid-cols-4">
          <button
            v-for="opt in durationOptions"
            :key="opt.minutes"
            type="button"
            class="rounded-xl border px-2.5 py-2 text-xs font-semibold transition-colors"
            :class="selectedMinutes === opt.minutes
              ? 'border-primary bg-primary/12 text-primary'
              : 'border-border bg-background text-muted-foreground hover:border-primary/40 hover:text-foreground'"
            :disabled="submitting"
            @click="selectedMinutes = opt.minutes"
          >
            {{ opt.label }}
          </button>
        </div>
      </div>

      <div v-if="actionError" class="rounded-xl border border-destructive/30 bg-destructive/5 px-3 py-2 text-xs text-destructive">
        {{ actionError }}
      </div>

      <div class="space-y-2 pt-1">
        <Button
          type="button"
          class="h-10 w-full font-bold"
          :disabled="submitting"
          @click="submitDecision('allow')"
        >
          <Check class="mr-1.5 h-4 w-4" />
          {{ t('needtoken.deviceGuard.allowBtn', { duration: selectedDurationLabel }) }}
        </Button>

        <div class="grid grid-cols-2 gap-2">
          <Button
            type="button"
            variant="outline"
            class="h-10 font-semibold"
            :disabled="submitting"
            @click="submitDecision('reject')"
          >
            <LogOut class="mr-1.5 h-3.5 w-3.5" />
            {{ t('needtoken.deviceGuard.rejectBtn') }}
          </Button>
          <Button
            type="button"
            variant="destructive"
            class="h-10 font-semibold"
            :disabled="submitting"
            @click="submitDecision('block')"
          >
            <Ban class="mr-1.5 h-3.5 w-3.5" />
            {{ t('needtoken.deviceGuard.blockBtn') }}
          </Button>
        </div>

        <button
          type="button"
          class="block w-full pt-1 text-center text-xs text-muted-foreground transition-colors hover:text-foreground"
          :disabled="submitting"
          @click="dismissCurrent"
        >
          {{ t('needtoken.deviceGuard.dismissLater') }}
        </button>
      </div>
    </div>
  </dialog>
</template>

<script setup lang="ts">
import { computed, nextTick, onMounted, onUnmounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRouter } from 'vue-router'
import { Ban, Check, LogOut, ShieldAlert } from 'lucide-vue-next'
import { Button } from '@/components/ui/button'
import { userProfileAPI, type UserLoginNoticeItem, type UserSessionEvent } from '../../../api'
import { useUserAuthStore } from '../../../stores/userAuth'

const { t, locale } = useI18n()
const router = useRouter()
const userAuthStore = useUserAuthStore()

const dialogEl = ref<HTMLDialogElement | null>(null)
const pendingQueue = ref<UserLoginNoticeItem[]>([])
const dismissedIds = new Set<string>()
const selectedMinutes = ref(120)
const submitting = ref(false)
const actionError = ref('')

let heartbeatTimer: ReturnType<typeof setInterval> | null = null
let reconnectTimer: ReturnType<typeof setTimeout> | null = null
let streamAbort: AbortController | null = null
let disposed = false

const durationOptions = computed(() => [
  { minutes: 30, label: t('needtoken.deviceGuard.duration30m') },
  { minutes: 120, label: t('needtoken.deviceGuard.duration2h') },
  { minutes: 720, label: t('needtoken.deviceGuard.duration12h') },
  { minutes: 10080, label: t('needtoken.deviceGuard.duration7d') },
])

const selectedDurationLabel = computed(() => {
  const hit = durationOptions.value.find(o => o.minutes === selectedMinutes.value)
  return hit ? hit.label : t('needtoken.deviceGuard.duration2h')
})

const activeNotice = computed<UserLoginNoticeItem | null>(() => pendingQueue.value[0] || null)

const syncDialogVisibility = async () => {
  await nextTick()
  const el = dialogEl.value
  if (!el) return
  if (activeNotice.value) {
    if (!el.open) {
      try {
        el.showModal()
      } catch {
        /* ignore if already open or detached */
      }
    }
  } else if (el.open) {
    el.close()
  }
}

watch(activeNotice, () => {
  actionError.value = ''
  void syncDialogVisibility()
})

const formatNoticeTime = (raw?: string) => {
  if (!raw) return '-'
  const d = new Date(raw)
  if (Number.isNaN(d.getTime())) return raw
  try {
    return new Intl.DateTimeFormat(String(locale.value || 'zh-CN'), {
      month: '2-digit',
      day: '2-digit',
      hour: '2-digit',
      minute: '2-digit',
      second: '2-digit',
    }).format(d)
  } catch {
    return d.toLocaleString()
  }
}

const enqueueNotices = (items?: UserLoginNoticeItem[] | null) => {
  if (!Array.isArray(items) || !items.length) return
  let changed = false
  for (const item of items) {
    if (!item?.notice_id || dismissedIds.has(item.notice_id)) continue
    if (item.status && item.status !== 'pending') continue
    if (pendingQueue.value.some(existing => existing.notice_id === item.notice_id)) continue
    pendingQueue.value.push(item)
    changed = true
  }
  if (changed) {
    window.dispatchEvent(new CustomEvent('nt:devices-updated'))
  }
}

const handleForcedRevoke = () => {
  pendingQueue.value = []
  stopRealtimeWatch()
  if (!userAuthStore.token) return
  userAuthStore.clearAuth()
  void router.push('/auth/login?reason=session_revoked')
}

const dismissCurrent = () => {
  const cur = activeNotice.value
  if (!cur) return
  dismissedIds.add(cur.notice_id)
  pendingQueue.value.shift()
}

const submitDecision = async (action: 'allow' | 'reject' | 'block') => {
  const cur = activeNotice.value
  if (!cur || submitting.value) return
  submitting.value = true
  actionError.value = ''
  try {
    await userProfileAPI.decideLoginNotice(cur.notice_id, {
      action,
      duration_minutes: action === 'allow' ? selectedMinutes.value : undefined,
    })
    dismissedIds.add(cur.notice_id)
    pendingQueue.value.shift()
    window.dispatchEvent(new CustomEvent('nt:devices-updated'))
  } catch (err: any) {
    actionError.value = err?.message || t('needtoken.memberConsole.actionFailed')
  } finally {
    submitting.value = false
  }
}

const runHeartbeat = async (eventName = 'online') => {
  if (!userAuthStore.token) return
  try {
    const res = await userProfileAPI.heartbeatDevice(eventName)
    const pending = res?.data?.data?.pending_notices as UserLoginNoticeItem[] | undefined
    enqueueNotices(pending)
  } catch {
    // 401 handled centrally by client.ts or SSE stream
  }
}

const stopStreamOnly = () => {
  if (reconnectTimer) {
    clearTimeout(reconnectTimer)
    reconnectTimer = null
  }
  if (streamAbort) {
    streamAbort.abort()
    streamAbort = null
  }
}

const stopRealtimeWatch = () => {
  stopStreamOnly()
  if (heartbeatTimer) {
    clearInterval(heartbeatTimer)
    heartbeatTimer = null
  }
}

const handleStreamPayload = (rawData: string) => {
  if (!rawData) return
  try {
    const evt = JSON.parse(rawData) as UserSessionEvent
    if (evt.type === 'session_revoked') {
      handleForcedRevoke()
      return
    }
    if (evt.type === 'login_notice' && evt.notice) {
      enqueueNotices([evt.notice])
      return
    }
    if (evt.type === 'session_updated') {
      window.dispatchEvent(new CustomEvent('nt:devices-updated'))
    }
  } catch {
    /* ignore malformed keepalive payload */
  }
}

const connectEventStream = async (authToken: string) => {
  stopStreamOnly()
  if (disposed || !authToken || typeof window === 'undefined') return

  const controller = new AbortController()
  streamAbort = controller
  const base = import.meta.env.VITE_API_BASE_URL || ''

  try {
    const response = await fetch(`${base}/api/v1/me/session-events`, {
      method: 'GET',
      headers: {
        Accept: 'text/event-stream',
        Authorization: `Bearer ${authToken}`,
      },
      credentials: 'include',
      cache: 'no-store',
      signal: controller.signal,
    })

    if (response.status === 401) {
      handleForcedRevoke()
      return
    }
    if (!response.ok || !response.body) {
      throw new Error(`SSE status ${response.status}`)
    }

    const reader = response.body.getReader()
    const decoder = new TextDecoder()
    let buffer = ''

    while (!disposed && !controller.signal.aborted) {
      const { value, done } = await reader.read()
      if (done) break
      buffer += decoder.decode(value, { stream: true })
      let sepIndex = buffer.indexOf('\n\n')
      while (sepIndex !== -1) {
        const block = buffer.slice(0, sepIndex)
        buffer = buffer.slice(sepIndex + 2)
        sepIndex = buffer.indexOf('\n\n')

        const dataLines: string[] = []
        for (const line of block.split('\n')) {
          if (line.startsWith('data:')) {
            dataLines.push(line.slice(5).trim())
          }
        }
        if (dataLines.length > 0) {
          handleStreamPayload(dataLines.join('\n'))
        }
      }
    }
  } catch {
    /* stream closed or network interrupted */
  }

  if (!disposed && userAuthStore.token === authToken && !controller.signal.aborted) {
    reconnectTimer = setTimeout(() => {
      void connectEventStream(authToken)
    }, 4000)
  }
}

const startRealtimeWatch = (authToken: string) => {
  stopRealtimeWatch()
  if (!authToken || typeof window === 'undefined') return
  void runHeartbeat('online')
  heartbeatTimer = setInterval(() => {
    if (document.visibilityState === 'visible') {
      void runHeartbeat('online')
    }
  }, 20_000)
  void connectEventStream(authToken)
}

const onVisibilityChange = () => {
  if (document.visibilityState === 'visible' && userAuthStore.token) {
    void runHeartbeat('online')
  }
}

watch(
  () => userAuthStore.token,
  (nextToken) => {
    if (nextToken) {
      startRealtimeWatch(nextToken)
    } else {
      pendingQueue.value = []
      dismissedIds.clear()
      stopRealtimeWatch()
    }
  },
  { immediate: true },
)

onMounted(() => {
  document.addEventListener('visibilitychange', onVisibilityChange)
})

onUnmounted(() => {
  disposed = true
  document.removeEventListener('visibilitychange', onVisibilityChange)
  stopRealtimeWatch()
})
</script>

<style scoped>
.nt-login-notice-dialog:modal {
  overscroll-behavior: contain;
}
.nt-login-notice-dialog::backdrop {
  background: rgba(0, 0, 0, 0.52);
  backdrop-filter: blur(3px);
  overflow: hidden;
  overscroll-behavior: contain;
}
</style>
