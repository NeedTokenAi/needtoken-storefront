<template>
  <section
    v-if="visible"
    class="nt-postpay-card my-4 min-w-0 max-w-full overflow-x-hidden rounded-2xl border-2 border-emerald-500/45 bg-card p-4 text-card-foreground shadow-sm sm:p-5 dark:border-emerald-400/40"
    data-postpay-manual-form-panel
    :aria-label="t('postPayManualForm.title')"
  >
    <!-- 顶部 3 步状态条 -->
    <ol
      class="mb-3.5 flex flex-wrap gap-1.5 sm:mb-4 sm:grid sm:grid-cols-3 sm:gap-2"
      :aria-label="t('postPayManualForm.stepsAriaLabel')"
      data-postpay-steps
    >
      <li
        class="flex min-w-0 items-center gap-1.5 rounded-xl border border-emerald-500/35 bg-emerald-500/10 px-2.5 py-1.5 text-xs font-medium text-emerald-800 sm:gap-2 sm:px-3 sm:py-2 dark:text-emerald-200"
      >
        <span class="inline-flex h-5 w-5 shrink-0 items-center justify-center rounded-full bg-emerald-600 text-white dark:bg-emerald-500">
          <Check class="h-3 w-3" aria-hidden="true" />
        </span>
        <span class="truncate">{{ t('postPayManualForm.steps.paid') }}</span>
      </li>
      <li
        :aria-current="submittedSuccess ? undefined : 'step'"
        class="flex min-w-0 items-center gap-1.5 rounded-xl border px-2.5 py-1.5 text-xs transition-colors sm:gap-2 sm:px-3 sm:py-2"
        :class="
          submittedSuccess
            ? 'border-emerald-500/35 bg-emerald-500/10 font-medium text-emerald-800 dark:text-emerald-200'
            : 'border-emerald-600/60 bg-emerald-500/[0.08] font-semibold text-emerald-900 dark:border-emerald-400/60 dark:text-emerald-100'
        "
      >
        <span
          class="inline-flex h-5 w-5 shrink-0 items-center justify-center rounded-full text-[11px] font-bold"
          :class="
            submittedSuccess
              ? 'bg-emerald-600 text-white dark:bg-emerald-500'
              : 'bg-emerald-600 text-white ring-4 ring-emerald-500/20 dark:bg-emerald-500'
          "
        >
          <Check v-if="submittedSuccess" class="h-3 w-3" aria-hidden="true" />
          <PencilLine v-else class="h-3 w-3" aria-hidden="true" />
        </span>
        <span class="truncate">{{ t('postPayManualForm.steps.fillInfo') }}</span>
      </li>
      <li
        :aria-current="submittedSuccess ? 'step' : undefined"
        class="flex min-w-0 items-center gap-1.5 rounded-xl border px-2.5 py-1.5 text-xs transition-colors sm:gap-2 sm:px-3 sm:py-2"
        :class="
          submittedSuccess
            ? 'border-emerald-600/60 bg-emerald-500/[0.08] font-semibold text-emerald-900 dark:border-emerald-400/60 dark:text-emerald-100'
            : 'border-border/80 bg-secondary/40 text-muted-foreground'
        "
      >
        <span
          class="inline-flex h-5 w-5 shrink-0 items-center justify-center rounded-full text-[11px] font-semibold"
          :class="
            submittedSuccess
              ? 'bg-emerald-600 text-white dark:bg-emerald-500'
              : 'bg-muted text-muted-foreground'
          "
        >
          <Zap class="h-3 w-3" aria-hidden="true" />
        </span>
        <span class="truncate">{{ t('postPayManualForm.steps.fulfill') }}</span>
      </li>
    </ol>

    <!-- 已提交确认态 -->
    <div
      v-if="submittedSuccess"
      role="status"
      aria-live="polite"
      class="flex items-start gap-3 rounded-xl border border-emerald-500/35 bg-emerald-500/10 px-4 py-3.5 text-sm text-emerald-900 dark:text-emerald-100"
      data-postpay-submitted-banner
    >
      <CheckCircle2 class="mt-0.5 h-5 w-5 shrink-0 text-emerald-600 dark:text-emerald-400" aria-hidden="true" />
      <div class="min-w-0 space-y-1">
        <p class="font-semibold">{{ t('postPayManualForm.submittedTitle') }}</p>
        <p class="text-xs leading-relaxed text-emerald-800/90 dark:text-emerald-200/90">
          {{ t('postPayManualForm.submittedDescription') }}
        </p>
      </div>
    </div>

    <!-- 填写主表单 -->
    <form v-else class="space-y-4" novalidate @submit.prevent="handleSubmit">
      <div class="flex flex-wrap items-start justify-between gap-2.5">
        <div class="min-w-0 space-y-1">
          <h2 class="text-base font-bold tracking-tight text-foreground sm:text-lg">
            {{ t('postPayManualForm.title') }}
          </h2>
          <p class="text-xs leading-relaxed text-muted-foreground sm:text-[13px]">
            {{ t('postPayManualForm.subtitle') }}
          </p>
        </div>
        <span
          class="inline-flex shrink-0 items-center gap-1.5 rounded-full border border-emerald-500/35 bg-emerald-500/10 px-2.5 py-1 text-xs font-semibold text-emerald-700 dark:text-emerald-300"
        >
          <span class="h-1.5 w-1.5 rounded-full bg-emerald-500" aria-hidden="true"></span>
          {{ t('postPayManualForm.statusBadge') }}
        </span>
      </div>

      <div class="space-y-4">
        <div
          v-for="item in pendingItems"
          :key="item.formKey"
          class="min-w-0 space-y-3.5 rounded-xl border border-border/80 bg-secondary/35 p-3.5 sm:p-4"
          data-postpay-form-item
        >
          <div v-if="pendingItems.length > 1 || getLocalizedText(item.title)" class="flex flex-wrap items-center justify-between gap-2">
            <h3 class="text-sm font-semibold text-foreground">
              {{ getLocalizedText(item.title) }}
            </h3>
            <span v-if="item.childOrderNo" class="font-mono text-[11px] text-muted-foreground">
              {{ item.childOrderNo }}
            </span>
          </div>

          <div class="space-y-3.5">
            <div
              v-for="field in item.fields"
              :key="`${item.formKey}-${field.key}`"
              class="min-w-0 space-y-2"
              :data-postpay-field="field.key"
            >
              <label
                :for="isGroupOrEmailSuggestField(item.formKey, field) ? undefined : fieldInputId(item.formKey, field.key)"
                class="block text-[13px] font-semibold leading-snug text-foreground"
              >
                {{ getFieldLabel(field) }}
                <span v-if="field.required" class="ml-1 text-destructive" aria-hidden="true">*</span>
              </label>

              <!-- 邮箱字段 + 一键复用下单联系邮箱二选一单选卡片 -->
              <template v-if="canSuggestOrderEmail(field)">
                <div
                  role="radiogroup"
                  :aria-label="getFieldLabel(field)"
                  class="grid grid-cols-1 gap-2.5"
                  data-postpay-email-mode-group
                >
                  <!-- 选项 1：使用下单联系邮箱（默认选中） -->
                  <label
                    class="flex min-w-0 cursor-pointer items-start gap-3 rounded-xl border p-3 transition-all"
                    :class="
                      getEmailMode(item.formKey, field.key) === 'reuse'
                        ? 'border-emerald-600/70 bg-emerald-500/[0.07] ring-1 ring-emerald-500/25 dark:border-emerald-400/70'
                        : 'border-border/80 bg-card hover:border-emerald-500/40'
                    "
                    data-postpay-email-option="reuse"
                  >
                    <input
                      type="radio"
                      :name="emailModeGroupName(item.formKey, field.key)"
                      value="reuse"
                      :checked="getEmailMode(item.formKey, field.key) === 'reuse'"
                      class="mt-0.5 h-4 w-4 shrink-0 accent-emerald-600"
                      @change="selectEmailMode(item.formKey, field.key, 'reuse')"
                    />
                    <div class="min-w-0 flex-1 space-y-1.5">
                      <div class="flex flex-wrap items-center gap-2">
                        <span class="text-sm font-semibold text-foreground">
                          {{ t('postPayManualForm.useOrderEmailOption') }}
                        </span>
                        <span
                          class="rounded-full bg-emerald-500/15 px-2 py-0.5 text-[11px] font-medium text-emerald-700 dark:text-emerald-300"
                        >
                          {{ t('postPayManualForm.recommendedBadge') }}
                        </span>
                      </div>
                      <div class="flex flex-wrap items-center gap-2">
                        <code
                          class="inline-flex max-w-full items-center break-all rounded-lg border border-emerald-500/30 bg-background px-2.5 py-1 font-mono text-xs font-medium text-foreground"
                          data-postpay-order-email-pill
                        >
                          {{ contactEmail }}
                        </code>
                      </div>
                    </div>
                  </label>

                  <!-- 选项 2：更换为其他充值邮箱 -->
                  <div
                    class="min-w-0 rounded-xl border transition-all"
                    :class="
                      getEmailMode(item.formKey, field.key) === 'custom'
                        ? 'border-emerald-600/70 bg-emerald-500/[0.05] ring-1 ring-emerald-500/25 dark:border-emerald-400/70'
                        : 'border-border/80 bg-card hover:border-emerald-500/40'
                    "
                    data-postpay-email-option="custom"
                  >
                    <label class="flex min-w-0 cursor-pointer items-start gap-3 p-3">
                      <input
                        type="radio"
                        :name="emailModeGroupName(item.formKey, field.key)"
                        value="custom"
                        :checked="getEmailMode(item.formKey, field.key) === 'custom'"
                        class="mt-0.5 h-4 w-4 shrink-0 accent-emerald-600"
                        @change="selectEmailMode(item.formKey, field.key, 'custom')"
                      />
                      <div class="min-w-0 flex-1">
                        <span class="block text-sm font-semibold text-foreground">
                          {{ t('postPayManualForm.useOtherEmailOption') }}
                        </span>
                        <span class="mt-0.5 block text-xs text-muted-foreground">
                          {{ t('postPayManualForm.useOtherEmailHint') }}
                        </span>
                      </div>
                    </label>

                    <div
                      v-if="getEmailMode(item.formKey, field.key) === 'custom'"
                      class="space-y-1.5 border-t border-border/60 px-3 pb-3 pt-2.5"
                      data-postpay-custom-email-wrap
                    >
                      <input
                        :id="fieldInputId(item.formKey, field.key)"
                        :ref="(el) => setCustomEmailInputRef(item.formKey, field.key, el)"
                        :value="getFieldValue(item.formKey, field.key)"
                        type="email"
                        inputmode="email"
                        autocomplete="email"
                        autocapitalize="none"
                        spellcheck="false"
                        :placeholder="getFieldPlaceholder(field) || t('postPayManualForm.customEmailPlaceholder')"
                        :aria-invalid="hasFieldError(item.formKey, field.key) ? 'true' : undefined"
                        class="h-10 w-full min-w-0 rounded-lg border border-input bg-background px-3 text-sm text-foreground outline-none transition focus:border-emerald-600 focus:ring-2 focus:ring-emerald-500/20"
                        @input="onCustomEmailInput(item.formKey, field.key, ($event.target as HTMLInputElement).value)"
                      />
                      <p class="flex items-start gap-1.5 text-xs leading-relaxed text-amber-700 dark:text-amber-300">
                        <LockKeyhole class="mt-0.5 h-3.5 w-3.5 shrink-0" aria-hidden="true" />
                        <span>{{ t('postPayManualForm.neverSharePasswordHint') }}</span>
                      </p>
                    </div>
                  </div>
                </div>
              </template>

              <!-- 其他字段类型：textarea -->
              <Textarea
                v-else-if="field.type === 'textarea'"
                :id="fieldInputId(item.formKey, field.key)"
                :model-value="getFieldValue(item.formKey, field.key)"
                rows="2"
                class="min-w-0 bg-background"
                :aria-invalid="hasFieldError(item.formKey, field.key) ? 'true' : undefined"
                :placeholder="getFieldPlaceholder(field)"
                @update:model-value="updateFieldValue(item.formKey, field.key, $event)"
              />

              <!-- select -->
              <Select
                v-else-if="field.type === 'select'"
                :model-value="getFieldValue(item.formKey, field.key)"
                @update:model-value="updateFieldValue(item.formKey, field.key, $event)"
              >
                <SelectTrigger :id="fieldInputId(item.formKey, field.key)" class="h-10 w-full bg-background">
                  <SelectValue :placeholder="t('checkout.manualFormSelectPlaceholder')" />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem v-for="option in field.options" :key="option" :value="option">
                    {{ option }}
                  </SelectItem>
                </SelectContent>
              </Select>

              <!-- radio -->
              <div v-else-if="field.type === 'radio'" class="flex flex-wrap gap-2">
                <label
                  v-for="option in field.options"
                  :key="option"
                  class="inline-flex h-9 cursor-pointer items-center gap-2 rounded-full border border-border/80 bg-background px-3.5 text-sm text-foreground"
                >
                  <input
                    :checked="getFieldValue(item.formKey, field.key) === option"
                    type="radio"
                    :name="`postpay-radio-${item.formKey}-${field.key}`"
                    :value="option"
                    class="h-4 w-4 shrink-0 accent-emerald-600"
                    @change="updateFieldValue(item.formKey, field.key, option)"
                  />
                  <span>{{ option }}</span>
                </label>
              </div>

              <!-- checkbox -->
              <div v-else-if="field.type === 'checkbox'" class="flex flex-wrap gap-2">
                <label
                  v-for="option in field.options"
                  :key="option"
                  class="inline-flex h-9 cursor-pointer items-center gap-2 rounded-full border border-border/80 bg-background px-3.5 text-sm text-foreground"
                >
                  <Checkbox
                    :model-value="isCheckboxChecked(item.formKey, field.key, option)"
                    @update:model-value="toggleCheckboxValue(item.formKey, field.key, option, $event === true)"
                  />
                  <span>{{ option }}</span>
                </label>
              </div>

              <!-- 标准输入（text / phone / email 无建议 / number） -->
              <template v-else>
                <Input
                  :id="fieldInputId(item.formKey, field.key)"
                  :model-value="getFieldValue(item.formKey, field.key)"
                  :type="field.type === 'number' ? 'number' : field.type === 'email' ? 'email' : field.type === 'phone' ? 'tel' : 'text'"
                  :inputmode="field.type === 'email' ? 'email' : field.type === 'phone' ? 'tel' : field.type === 'number' ? 'decimal' : undefined"
                  :autocomplete="field.type === 'email' ? 'email' : field.type === 'phone' ? 'tel' : undefined"
                  :autocapitalize="field.type === 'email' ? 'none' : undefined"
                  :spellcheck="field.type === 'email' ? false : undefined"
                  :aria-invalid="hasFieldError(item.formKey, field.key) ? 'true' : undefined"
                  :placeholder="getFieldPlaceholder(field)"
                  class="h-10 min-w-0 bg-background"
                  @update:model-value="updateFieldValue(item.formKey, field.key, $event)"
                />
                <p
                  v-if="field.type === 'email'"
                  class="flex items-start gap-1.5 text-xs leading-relaxed text-amber-700 dark:text-amber-300"
                >
                  <LockKeyhole class="mt-0.5 h-3.5 w-3.5 shrink-0" aria-hidden="true" />
                  <span>{{ t('postPayManualForm.neverSharePasswordHint') }}</span>
                </p>
              </template>

              <p
                v-if="hasFieldError(item.formKey, field.key)"
                class="text-xs font-medium text-destructive"
                role="alert"
              >
                {{ fieldError(item.formKey, field.key) }}
              </p>
            </div>
          </div>
        </div>
      </div>

      <div
        v-if="submitError"
        role="alert"
        class="rounded-xl border border-destructive/40 bg-destructive/10 px-3.5 py-2.5 text-xs font-medium text-destructive"
      >
        {{ submitError }}
      </div>

      <div class="flex flex-col gap-3 sm:flex-row sm:items-center sm:justify-between">
        <p class="flex items-start gap-1.5 text-xs leading-relaxed text-muted-foreground">
          <LockKeyhole class="mt-0.5 h-3.5 w-3.5 shrink-0 text-emerald-600 dark:text-emerald-400" aria-hidden="true" />
          <span>{{ t('postPayManualForm.lockNotice') }}</span>
        </p>
        <Button
          type="submit"
          size="lg"
          :disabled="submitting"
          class="w-full shrink-0 rounded-xl bg-emerald-600 px-6 font-semibold text-white hover:bg-emerald-700 sm:w-auto dark:bg-emerald-500 dark:text-slate-950 dark:hover:bg-emerald-400"
          data-postpay-submit-btn
        >
          <LoaderCircle v-if="submitting" class="mr-2 h-4 w-4 animate-spin" aria-hidden="true" />
          <span>{{ submitting ? t('postPayManualForm.submittingAction') : t('postPayManualForm.submitAction') }}</span>
        </Button>
      </div>
    </form>
  </section>
</template>

<script setup lang="ts">
import { computed, nextTick, ref, useId, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { Check, CheckCircle2, LoaderCircle, LockKeyhole, PencilLine, Zap } from 'lucide-vue-next'
import { guestOrderAPI, userOrderAPI } from '@/api/order'
import { useAppStore } from '@/stores/app'
import { useUserAuthStore } from '@/stores/userAuth'
import { useLocalized } from '@/composables/useProduct'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { Input } from '@/components/ui/input'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select'
import { Textarea } from '@/components/ui/textarea'
import {
  buildPostPayManualFormPayload,
  extractPendingPostPayItems,
  postPayFieldErrorKey,
  resolveOrderContactEmail,
  shouldShowPostPayManualFormPanel,
  shouldSuggestOrderEmail,
  validatePostPayFormValues,
  type PostPayManualFormField,
} from '@/utils/postPayManualForm'

const props = defineProps<{
  order: any
  guestAuth?: { email: string; order_password: string }
}>()

const emit = defineEmits<{
  (e: 'submitted', updatedOrder: any): void
}>()

const { t } = useI18n()
const appStore = useAppStore()
const userAuthStore = useUserAuthStore()
const { getLocalizedText } = useLocalized()
const idPrefix = useId()

const formValues = ref<Record<string, Record<string, any>>>({})
const emailModes = ref<Record<string, 'reuse' | 'custom'>>({})
const customEmailDrafts = ref<Record<string, string>>({})
const customEmailInputEls = new Map<string, HTMLInputElement>()
const submitAttempted = ref(false)
const submitting = ref(false)
const submitError = ref('')
const submittedSuccess = ref(false)

const pendingItems = computed(() => extractPendingPostPayItems(props.order))
const contactEmail = computed(() =>
  resolveOrderContactEmail(props.order, props.guestAuth, userAuthStore.user?.email),
)
const visible = computed(() => submittedSuccess.value || shouldShowPostPayManualFormPanel(props.order))

const emailModeKey = (formKey: string, fieldKey: string) => `${formKey}:${fieldKey}`
const emailModeGroupName = (formKey: string, fieldKey: string) => `${idPrefix}-email-mode-${formKey}-${fieldKey}`
const fieldInputId = (formKey: string, fieldKey: string) =>
  `${idPrefix}-${`${formKey}-${fieldKey}`.replace(/[^a-zA-Z0-9_-]/g, '_')}`

const canSuggestOrderEmail = (field: PostPayManualFormField) =>
  shouldSuggestOrderEmail(field) && Boolean(contactEmail.value)

const isGroupOrEmailSuggestField = (_formKey: string, field: PostPayManualFormField) =>
  field.type === 'radio' || field.type === 'checkbox' || canSuggestOrderEmail(field)

const getEmailMode = (formKey: string, fieldKey: string): 'reuse' | 'custom' =>
  emailModes.value[emailModeKey(formKey, fieldKey)] || 'reuse'

const setCustomEmailInputRef = (formKey: string, fieldKey: string, el: any) => {
  const key = emailModeKey(formKey, fieldKey)
  if (el && el instanceof HTMLInputElement) {
    customEmailInputEls.set(key, el)
  } else {
    customEmailInputEls.delete(key)
  }
}

const syncFormState = () => {
  const nextValues: Record<string, Record<string, any>> = {}
  const nextModes: Record<string, 'reuse' | 'custom'> = {}

  for (const item of pendingItems.value) {
    const existingRow = formValues.value[item.formKey] || {}
    const row: Record<string, any> = {}
    for (const field of item.fields) {
      const mKey = emailModeKey(item.formKey, field.key)
      if (canSuggestOrderEmail(field)) {
        const mode = emailModes.value[mKey] || 'reuse'
        nextModes[mKey] = mode
        if (mode === 'reuse') {
          row[field.key] = contactEmail.value
        } else {
          row[field.key] = customEmailDrafts.value[mKey] ?? (existingRow[field.key] === contactEmail.value ? '' : String(existingRow[field.key] ?? ''))
        }
      } else if (field.type === 'checkbox') {
        const cur = existingRow[field.key]
        row[field.key] = Array.isArray(cur) ? cur.map((v: any) => String(v)).filter(Boolean) : []
      } else {
        row[field.key] = existingRow[field.key] == null ? '' : String(existingRow[field.key])
      }
    }
    nextValues[item.formKey] = row
  }

  emailModes.value = nextModes
  formValues.value = nextValues
}

watch(
  [pendingItems, contactEmail],
  () => {
    syncFormState()
  },
  { immediate: true, deep: true },
)

watch(
  () => props.order?.order_no,
  () => {
    submittedSuccess.value = false
    submitAttempted.value = false
    submitError.value = ''
    emailModes.value = {}
    customEmailDrafts.value = {}
    syncFormState()
  },
)

const resolveLocalized = (map?: Record<string, string>, fallback = '') => {
  if (!map) return fallback
  const loc = appStore.locale
  return map[loc] || map['zh-CN'] || map['en-US'] || fallback
}

const getFieldLabel = (field: PostPayManualFormField) => resolveLocalized(field.label, field.key)
const getFieldPlaceholder = (field: PostPayManualFormField) => resolveLocalized(field.placeholder, '')

const getFieldValue = (formKey: string, fieldKey: string) => formValues.value[formKey]?.[fieldKey] ?? ''

const updateFieldValue = (formKey: string, fieldKey: string, value: any) => {
  formValues.value = {
    ...formValues.value,
    [formKey]: {
      ...(formValues.value[formKey] || {}),
      [fieldKey]: value,
    },
  }
  submitError.value = ''
}

const selectEmailMode = async (formKey: string, fieldKey: string, mode: 'reuse' | 'custom') => {
  const mKey = emailModeKey(formKey, fieldKey)
  emailModes.value = { ...emailModes.value, [mKey]: mode }
  if (mode === 'reuse') {
    updateFieldValue(formKey, fieldKey, contactEmail.value)
    return
  }
  const draft = customEmailDrafts.value[mKey] ?? ''
  updateFieldValue(formKey, fieldKey, draft)
  await nextTick()
  customEmailInputEls.get(mKey)?.focus()
}

const onCustomEmailInput = (formKey: string, fieldKey: string, value: string) => {
  const mKey = emailModeKey(formKey, fieldKey)
  customEmailDrafts.value = { ...customEmailDrafts.value, [mKey]: value }
  updateFieldValue(formKey, fieldKey, value)
}

const isCheckboxChecked = (formKey: string, fieldKey: string, option: string) => {
  const value = formValues.value[formKey]?.[fieldKey]
  return Array.isArray(value) && value.includes(option)
}

const toggleCheckboxValue = (formKey: string, fieldKey: string, option: string, checked: boolean) => {
  const current = formValues.value[formKey]?.[fieldKey]
  const list = Array.isArray(current) ? [...current] : []
  if (checked) {
    if (!list.includes(option)) list.push(option)
  } else {
    const idx = list.indexOf(option)
    if (idx !== -1) list.splice(idx, 1)
  }
  updateFieldValue(formKey, fieldKey, list)
}

const validation = computed(() =>
  validatePostPayFormValues(pendingItems.value, formValues.value, getFieldLabel, t),
)

const fieldError = (formKey: string, fieldKey: string) =>
  validation.value.errors[postPayFieldErrorKey(formKey, fieldKey)] || ''

const hasFieldError = (formKey: string, fieldKey: string) =>
  submitAttempted.value && Boolean(fieldError(formKey, fieldKey))

const handleSubmit = async () => {
  if (submitting.value || !props.order?.order_no) return
  submitAttempted.value = true
  submitError.value = ''

  if (!validation.value.valid) {
    submitError.value = validation.value.firstError || t('checkout.errors.manualFormInvalid')
    return
  }

  const payload = buildPostPayManualFormPayload(pendingItems.value, formValues.value)
  submitting.value = true
  try {
    const response = props.guestAuth
      ? await guestOrderAPI.submitManualForm(props.order.order_no, props.guestAuth, payload)
      : await userOrderAPI.submitManualForm(props.order.order_no, payload)
    const updatedOrder = response?.data?.data
    submittedSuccess.value = true
    emit('submitted', updatedOrder)
  } catch (err: any) {
    submitError.value = err?.message || t('postPayManualForm.submitFailed')
  } finally {
    submitting.value = false
  }
}
</script>
