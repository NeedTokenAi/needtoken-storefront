<template>
  <div
    v-if="manualFormProducts.length"
    :class="
      compact
        ? 'nt-manual-form-compact rounded-xl border border-border/80 bg-card/90 p-3.5 text-card-foreground'
        : 'rounded-2xl border bg-card p-6 text-card-foreground'
    "
    :aria-label="compact ? t('checkout.manualFormTitle') : undefined"
    :data-manual-form-compact="compact ? 'true' : undefined"
  >
    <h2 v-if="!compact" class="mb-2 text-lg font-bold text-foreground">
      {{ t('checkout.manualFormTitle') }}
    </h2>
    <p v-if="!compact" class="mb-4 text-xs text-muted-foreground">
      {{ t('checkout.manualFormTip') }}
    </p>
    <div :class="compact ? 'space-y-3' : 'space-y-5'">
      <div
        v-for="manualItem in manualFormProducts"
        :key="manualItem.itemKey"
        :class="
          compact
            ? '@container border-t border-border/60 pt-3 first:border-t-0 first:pt-0'
            : '@container rounded-2xl bg-secondary/60 p-4'
        "
        data-manual-form-item
      >
        <h3
          v-if="!compact || manualFormProducts.length > 1"
          :class="compact ? 'mb-2 text-[13px] font-semibold text-foreground' : 'mb-3 text-sm font-semibold text-foreground'"
        >
          {{ manualItemTitle(manualItem) }}
        </h3>
        <div
          :class="[
            'grid grid-cols-1 gap-x-4 @[480px]:grid-cols-2',
            compact ? 'gap-y-3' : 'gap-y-4',
          ]"
          data-manual-form-grid
        >
          <div
            v-for="field in manualItem.fields"
            :key="`${manualItem.itemKey}-${field.key}`"
            class="min-w-0 space-y-1.5"
            :class="{ 'col-span-full': isFullWidthField(field.type) }"
            :data-manual-field-type="field.type"
          >
            <label
              :for="isGroupField(field.type) ? undefined : fieldInputId(manualItem.itemKey, field.key)"
              class="block text-[13px] font-medium leading-snug text-muted-foreground"
            >
              {{ getManualFieldLabel(field) }}
              <span v-if="field.required" class="ml-1 text-destructive" aria-hidden="true">*</span>
            </label>

            <Textarea
              v-if="field.type === 'textarea'"
              :id="fieldInputId(manualItem.itemKey, field.key)"
              :model-value="getFieldValue(manualItem.itemKey, field.key)"
              @update:model-value="updateFieldValue(manualItem.itemKey, field.key, $event)"
              rows="3"
              :aria-invalid="hasFieldError(manualItem.itemKey, field.key) ? 'true' : undefined"
              :class="compact ? 'nt-manual-compact-control bg-card focus-visible:ring-0' : 'bg-card'"
              :placeholder="getManualFieldPlaceholder(field)"
            />

            <Select
              v-else-if="field.type === 'select'"
              :model-value="getFieldValue(manualItem.itemKey, field.key)"
              @update:model-value="updateFieldValue(manualItem.itemKey, field.key, $event)"
            >
              <SelectTrigger
                :id="fieldInputId(manualItem.itemKey, field.key)"
                :class="compact ? 'nt-manual-compact-control h-10 w-full bg-card focus-visible:ring-0' : 'h-10 w-full bg-card'"
              >
                <SelectValue :placeholder="t('checkout.manualFormSelectPlaceholder')" />
              </SelectTrigger>
              <SelectContent>
                <SelectItem v-for="option in field.options" :key="option" :value="option">{{ option }}</SelectItem>
              </SelectContent>
            </Select>

            <div v-else-if="field.type === 'radio'" class="flex flex-wrap gap-2">
              <label
                v-for="option in field.options"
                :key="option"
                :class="
                  compact
                    ? 'inline-flex h-9 cursor-pointer items-center gap-2 rounded-full border border-border/70 bg-secondary/50 px-3.5 text-sm text-foreground'
                    : 'inline-flex h-9 cursor-pointer items-center gap-2 rounded-full bg-card px-3.5 text-sm text-foreground'
                "
              >
                <input
                  :checked="getFieldValue(manualItem.itemKey, field.key) === option"
                  @change="updateFieldValue(manualItem.itemKey, field.key, option)"
                  type="radio"
                  :name="`manual-radio-${manualItem.itemKey}-${field.key}`"
                  :value="option"
                  class="h-4 w-4 shrink-0 appearance-none rounded-full border border-input bg-card transition-[border-width] checked:border-[5px] checked:border-foreground focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary [.vault-tokens_&]:checked:border-primary"
                />
                <span>{{ option }}</span>
              </label>
            </div>

            <div v-else-if="field.type === 'checkbox'" class="flex flex-wrap gap-2">
              <label
                v-for="option in field.options"
                :key="option"
                :class="
                  compact
                    ? 'inline-flex h-9 cursor-pointer items-center gap-2 rounded-full border border-border/70 bg-secondary/50 px-3.5 text-sm text-foreground'
                    : 'inline-flex h-9 cursor-pointer items-center gap-2 rounded-full bg-card px-3.5 text-sm text-foreground'
                "
              >
                <Checkbox
                  :model-value="isCheckboxChecked(manualItem.itemKey, field.key, option)"
                  @update:model-value="toggleCheckboxValue(manualItem.itemKey, field.key, option, $event === true)"
                />
                <span>{{ option }}</span>
              </label>
            </div>

            <Input
              v-else
              :id="fieldInputId(manualItem.itemKey, field.key)"
              :model-value="getFieldValue(manualItem.itemKey, field.key)"
              @update:model-value="updateFieldValue(manualItem.itemKey, field.key, $event)"
              :type="field.type === 'number' ? 'number' : field.type === 'email' ? 'email' : field.type === 'phone' ? 'tel' : 'text'"
              :inputmode="field.type === 'email' ? 'email' : field.type === 'phone' ? 'tel' : field.type === 'number' ? 'decimal' : undefined"
              :autocomplete="field.type === 'email' ? 'email' : field.type === 'phone' ? 'tel' : undefined"
              :autocapitalize="field.type === 'email' ? 'none' : undefined"
              :spellcheck="field.type === 'email' ? false : undefined"
              :aria-invalid="hasFieldError(manualItem.itemKey, field.key) ? 'true' : undefined"
              :placeholder="getManualFieldPlaceholder(field)"
              :class="compact ? 'nt-manual-compact-control h-10 bg-card focus-visible:ring-0' : 'h-10 bg-card'"
            />

            <p
              v-if="hasFieldError(manualItem.itemKey, field.key)"
              class="text-xs text-destructive"
              role="alert"
            >
              {{ manualFieldError(manualItem.itemKey, field.key) }}
            </p>
          </div>
        </div>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { useId } from 'vue'
import { useI18n } from 'vue-i18n'
import { useLocalized } from '../../composables/useProduct'
import { Input } from '@/components/ui/input'
import { Checkbox } from '@/components/ui/checkbox'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select'
import { Textarea } from '@/components/ui/textarea'

interface ManualFormField {
  key: string
  type: string
  required: boolean
  label?: Record<string, string>
  placeholder?: Record<string, string>
  regex?: string
  min?: number
  max?: number
  max_len?: number
  options: string[]
}

interface ManualFormProduct {
  itemKey: string
  productId: number
  title: any
  fields: ManualFormField[]
  skuCount: number
}

const props = withDefaults(defineProps<{
  manualFormProducts: ManualFormProduct[]
  modelValue: Record<string, Record<string, any>>
  submitAttempted: boolean
  getManualFieldLabel: (field: ManualFormField) => string
  getManualFieldPlaceholder: (field: ManualFormField) => string
  manualFieldError: (itemKey: string, fieldKey: string) => string
  compact?: boolean
}>(), {
  compact: false,
})

const emit = defineEmits<{
  (e: 'update:modelValue', value: Record<string, Record<string, any>>): void
}>()

const { t } = useI18n()
const { getLocalizedText } = useLocalized()
const formIdPrefix = useId()

const FULL_WIDTH_FIELD_TYPES = new Set(['textarea', 'radio', 'checkbox'])
const GROUP_FIELD_TYPES = new Set(['radio', 'checkbox'])

const isFullWidthField = (type: string) => FULL_WIDTH_FIELD_TYPES.has(type)
const isGroupField = (type: string) => GROUP_FIELD_TYPES.has(type)

const fieldInputId = (itemKey: string, fieldKey: string) => {
  const safeKey = `${itemKey}-${fieldKey}`.replace(/[^a-zA-Z0-9_-]/g, '_')
  return `${formIdPrefix}-${safeKey}`
}

const hasFieldError = (itemKey: string, fieldKey: string) =>
  props.submitAttempted && Boolean(props.manualFieldError(itemKey, fieldKey))

const manualItemTitle = (manualItem: ManualFormProduct) => {
  const productTitle = getLocalizedText(manualItem.title)
  if (manualItem.skuCount <= 1) return productTitle
  return `${productTitle} (${t('checkout.manualFormAppliesToSkuCount', { count: manualItem.skuCount })})`
}

const getFieldValue = (itemKey: string, fieldKey: string) => {
  return props.modelValue[itemKey]?.[fieldKey] ?? ''
}

const updateFieldValue = (itemKey: string, fieldKey: string, value: any) => {
  const updated = { ...props.modelValue }
  if (!updated[itemKey]) {
    updated[itemKey] = {}
  }
  updated[itemKey] = { ...updated[itemKey], [fieldKey]: value }
  emit('update:modelValue', updated)
}

const isCheckboxChecked = (itemKey: string, fieldKey: string, option: string) => {
  const value = props.modelValue[itemKey]?.[fieldKey]
  return Array.isArray(value) && value.includes(option)
}

const toggleCheckboxValue = (itemKey: string, fieldKey: string, option: string, checked: boolean) => {
  const current = props.modelValue[itemKey]?.[fieldKey]
  const list = Array.isArray(current) ? [...current] : []
  if (checked) {
    if (!list.includes(option)) list.push(option)
  } else {
    const idx = list.indexOf(option)
    if (idx !== -1) list.splice(idx, 1)
  }
  updateFieldValue(itemKey, fieldKey, list)
}
</script>
