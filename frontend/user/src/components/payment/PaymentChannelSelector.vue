<template>
  <div v-if="paymentGroups.length > 0" class="space-y-3" data-payment-channel-selector>
    <!-- 支付大类选择网格（与商品页共享 offerPaymentCatalog 归一化逻辑） -->
    <div class="grid grid-cols-1 md:grid-cols-2 gap-3" role="radiogroup" :aria-label="t('payment.channelTitle')">
      <button
        v-for="group in paymentGroups"
        :key="group.key"
        type="button"
        role="radio"
        :disabled="group.allDisabled"
        :aria-checked="activeGroup?.key === group.key && !group.allDisabled"
        :title="group.allDisabled ? groupDisabledHint(group) : groupLabel(group)"
        :data-payment-group="group.key"
        class="text-left p-3.5 transition-colors disabled:cursor-not-allowed disabled:opacity-60"
        :class="groupCardClass(activeGroup?.key === group.key && !group.allDisabled)"
        @click="handleSelectGroup(group)"
      >
        <div class="flex items-center justify-between gap-2">
          <div class="flex items-center gap-2.5 min-w-0">
            <img
              v-if="group.iconSrc"
              :src="group.iconSrc"
              alt=""
              loading="lazy"
              class="h-5 w-5 rounded object-contain shrink-0"
            />
            <Coins v-else-if="group.fallbackIconKind === 'coins'" class="h-4.5 w-4.5 text-muted-foreground shrink-0" aria-hidden="true" />
            <CreditCard v-else-if="group.fallbackIconKind === 'card'" class="h-4.5 w-4.5 text-muted-foreground shrink-0" aria-hidden="true" />
            <Wallet v-else-if="group.fallbackIconKind === 'wallet'" class="h-4.5 w-4.5 text-muted-foreground shrink-0" aria-hidden="true" />
            <ShieldCheck v-else class="h-4.5 w-4.5 text-muted-foreground shrink-0" aria-hidden="true" />
            <span class="text-foreground font-medium truncate">{{ groupLabel(group) }}</span>
            <Badge v-if="group.badgeText && group.badgeTone === 'promo'" variant="accent" size="xs">
              {{ group.badgeText }}
            </Badge>
          </div>
          <Check
            v-if="props.ink && activeGroup?.key === group.key && !group.allDisabled"
            class="h-4 w-4 shrink-0"
            :stroke-width="3"
            :aria-label="t('payment.selected')"
          />
          <Badge v-else-if="activeGroup?.key === group.key && !group.allDisabled" variant="accent" size="xs">
            {{ t('payment.selected') }}
          </Badge>
        </div>

        <div v-if="group.badgeText && group.badgeTone === 'fee'" class="mt-2 text-xs font-medium text-warning">
          {{ t('payment.feeLabel') }}：{{ group.badgeText.replace(/^\+/, '') }}
        </div>
        <div v-if="group.allDisabled && groupDisabledHint(group)" class="mt-2 text-xs text-warning">
          {{ groupDisabledHint(group) }}
        </div>
      </button>
    </div>

    <!-- 多链加密大类网络胶囊（复刻图 3 视觉与顺序：BEP20 / Polygon / TRC20 ...） -->
    <div
      v-if="activeGroup && activeGroup.showNetworkRow"
      class="rounded-xl border border-border bg-secondary/50 px-3.5 py-2.5 space-y-2"
      data-payment-network-row
    >
      <div class="flex flex-wrap items-center gap-2">
        <span class="text-xs font-medium text-muted-foreground shrink-0 mr-1">
          {{ t('needtoken.offerPage.networkLabel') }}
        </span>
        <div class="flex flex-wrap items-center gap-2" role="radiogroup" :aria-label="t('needtoken.offerPage.networkLabel')">
          <button
            v-for="option in activeGroup.options"
            :key="option.key"
            type="button"
            role="radio"
            :disabled="option.disabled"
            :aria-checked="activeOption?.key === option.key && !option.disabled"
            :title="option.disabled ? option.disabledHint : option.networkLabel"
            :data-payment-network="option.networkKey || option.paymentMethod"
            class="inline-flex items-center gap-1.5 rounded-full px-3 py-1.5 text-xs font-semibold transition-all disabled:opacity-45 disabled:cursor-not-allowed cursor-pointer"
            :class="networkPillClass(activeOption?.key === option.key && !option.disabled)"
            @click="handleSelectOption(option)"
          >
            <img
              v-if="option.networkIconSrc"
              :src="option.networkIconSrc"
              alt=""
              class="h-4 w-4 rounded-full object-contain shrink-0"
            />
            <span>{{ option.networkLabel }}</span>
          </button>
        </div>
      </div>
      <div v-if="activeOption && (activeOption.disabledHint || activeOption.isSandbox)" class="flex flex-wrap items-center justify-between gap-2 text-xs">
        <span v-if="activeOption.disabledHint" class="text-warning">{{ activeOption.disabledHint }}</span>
        <span
          v-if="activeOption.isSandbox"
          class="inline-flex items-center rounded-full border border-warning/35 bg-warning/10 px-2 py-0.5 text-[11px] font-medium text-warning"
          data-payment-sandbox-badge
        >
          {{ t('needtoken.offerPage.sandboxBadge') }}
        </span>
      </div>
    </div>

    <!-- 单网络大类的简洁说明条（附沙箱柔和微标签） -->
    <div
      v-else-if="activeOption"
      class="flex flex-wrap items-center justify-between gap-2 rounded-xl border border-border/80 bg-secondary/40 px-3.5 py-2 text-xs text-muted-foreground"
    >
      <span>{{ activeOptionDescription }}</span>
      <span
        v-if="activeOption.isSandbox"
        class="inline-flex items-center rounded-full border border-warning/35 bg-warning/10 px-2 py-0.5 text-[11px] font-medium text-warning"
        data-payment-sandbox-badge
      >
        {{ t('needtoken.offerPage.sandboxBadge') }}
      </span>
    </div>
  </div>
  <div v-else-if="props.showBalanceOption" class="text-sm text-muted-foreground">
    {{ t('payment.channelEmptyUseBalance') }}
  </div>
  <div v-else class="text-sm text-muted-foreground">
    {{ t('payment.channelEmpty') }}
  </div>
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { Check, Coins, CreditCard, ShieldCheck, Wallet } from 'lucide-vue-next'
import { getImageUrl } from '../../utils/image'
import { Badge } from '@/components/ui/badge'
import {
  buildCheckoutPaymentGroups,
  pickDefaultOptionInGroup,
  readPreferredPaymentNetwork,
  rememberPreferredPaymentNetwork,
  resolvePaymentCatalogSelection,
  type CheckoutPaymentGroup,
  type CheckoutPaymentOption,
  type RawPaymentChannel,
} from '../../templates/needtoken/lib/offerPaymentCatalog'

const emit = defineEmits<{
  'update:modelValue': [value: number]
  'update:paymentMethod': [value: string]
}>()

const { t } = useI18n()

const props = defineProps<{
  channels: any[]
  modelValue: number | null
  paymentMethod?: string
  showBalanceOption: boolean
  // 默认模板用：选中态为墨色描边而非主题色
  ink?: boolean
  targetAmountCents?: number | null
  targetCurrency?: string
  isChannelDisabledForAmount?: (channel?: any) => boolean
  channelAmountLimitHint?: (channel?: any) => string
}>()

const selectedGroupKey = ref<string>('')

const customerFeeDescription = (channel?: RawPaymentChannel) => {
  if (channel?.fee_policy !== 'customer_surcharge') return ''
  const parts: string[] = []
  const rate = Number(channel?.fee_rate || 0)
  const fixed = Number(channel?.fixed_fee || 0)
  if (rate > 0) parts.push(`${rate.toFixed(2)}%`)
  if (fixed > 0) parts.push(fixed.toFixed(2))
  return parts.join(' + ')
}

const paymentGroups = computed(() =>
  buildCheckoutPaymentGroups(props.channels, {
    targetAmountCents: props.targetAmountCents ?? null,
    targetCurrency: props.targetCurrency,
    isChannelDisabled: channel => Boolean(props.isChannelDisabledForAmount?.(channel)),
    getChannelLimitHint: channel => String(props.channelAmountLimitHint?.(channel) || ''),
    formatMethodLimitHint: ({ minAmount, maxAmount, currency }) => {
      const fmt = (val?: string) => (val ? (currency ? `${val} ${currency}` : val) : '')
      if (minAmount && maxAmount) return t('payment.channelAmountLimitHint', { min: fmt(minAmount), max: fmt(maxAmount) })
      if (minAmount) return t('payment.channelAmountMinHint', { min: fmt(minAmount) })
      if (maxAmount) return t('payment.channelAmountMaxHint', { max: fmt(maxAmount) })
      return ''
    },
    formatChannelFeeText: channel => customerFeeDescription(channel),
    resolveIconUrl: icon => getImageUrl(icon),
  }),
)

const resolvedSelection = computed(() =>
  resolvePaymentCatalogSelection(paymentGroups.value, {
    currentChannelId: props.modelValue,
    currentPaymentMethod: props.paymentMethod,
    preferredGroupKey: selectedGroupKey.value,
    autoSelectFirst: false,
  }),
)

const activeGroup = computed<CheckoutPaymentGroup | null>(() => {
  if (resolvedSelection.value.group) return resolvedSelection.value.group
  if (selectedGroupKey.value) {
    return paymentGroups.value.find(group => group.key === selectedGroupKey.value) || null
  }
  return null
})

const activeOption = computed<CheckoutPaymentOption | null>(() => resolvedSelection.value.option)

watch(
  resolvedSelection,
  (sel) => {
    if (sel.groupKey) {
      selectedGroupKey.value = sel.groupKey
    }
    // 当父级仅传入 channelId 但该渠道已展开具体 paymentMethod（如 moincash 选默认网络）时，自动对齐 paymentMethod
    if (sel.channelId && props.modelValue === sel.channelId && sel.paymentMethod && !props.paymentMethod) {
      emit('update:paymentMethod', sel.paymentMethod)
    }
  },
  { immediate: true },
)

const groupLabel = (group: CheckoutPaymentGroup) => (
  group.labelKey ? t(group.labelKey) : group.fallbackLabel
)

const groupDisabledHint = (group: CheckoutPaymentGroup) => (
  group.options.find(opt => opt.disabledHint)?.disabledHint || ''
)

const activeOptionDescription = computed(() => {
  const opt = activeOption.value
  if (!opt) return ''
  return opt.descriptionParams ? t(opt.descriptionKey, opt.descriptionParams) : t(opt.descriptionKey)
})

const groupCardClass = (selected: boolean) => {
  if (props.ink) {
    return [
      'rounded-2xl border-2 cursor-pointer',
      selected ? 'border-foreground bg-card' : 'border-transparent bg-secondary hover:border-foreground/40',
    ]
  }
  return [
    'border rounded-xl cursor-pointer',
    selected ? 'border-primary/45 bg-primary/10' : 'bg-card hover:border-foreground/25',
  ]
}

const networkPillClass = (selected: boolean) => {
  if (selected) {
    return 'border-[1.5px] border-emerald-600 dark:border-emerald-400 bg-background text-emerald-700 dark:text-emerald-300 shadow-xs'
  }
  return 'border border-transparent bg-transparent text-muted-foreground hover:bg-background/70 hover:text-foreground'
}

const applyOption = (option: CheckoutPaymentOption) => {
  if (option.disabled) return
  selectedGroupKey.value = option.groupKey
  if (option.networkKey) {
    rememberPreferredPaymentNetwork(option.groupKey, option.networkKey)
  }
  emit('update:modelValue', option.channelId)
  emit('update:paymentMethod', option.paymentMethod)
}

const handleSelectGroup = (group: CheckoutPaymentGroup) => {
  if (group.allDisabled) return
  const nextOption = pickDefaultOptionInGroup(group, readPreferredPaymentNetwork(group.key))
  if (!nextOption || nextOption.disabled) return
  applyOption(nextOption)
}

const handleSelectOption = (option: CheckoutPaymentOption) => {
  if (option.disabled) return
  applyOption(option)
}
</script>
