import { requiresOnlinePayment } from '../utils/subscriptionAuthorization'
import { isAfterPaymentManualFormSchema } from '../utils/postPayManualForm'
import {
  computeRegionDiscountPreview,
  findEnabledRegionDiscountOption,
  isRegionCouponStackBlocked,
  localizeRegionDiscountError,
  normalizeRegionCode,
  parseRegionDiscountsConfig,
} from '../templates/needtoken/lib/regionDiscounts'
import { computed, onMounted, onUnmounted, ref, watch } from 'vue'
import { useRouter, useRoute } from 'vue-router'
import { useI18n } from 'vue-i18n'
import { useCartStore, type CartItem } from '../stores/cart'
import { useBuyNowStore } from '../stores/buyNow'
import { useInvoiceRequestStore } from '../stores/invoiceRequest'
import { getActiveTemplate } from '../templates/registry'
import { useAppStore } from '../stores/app'
import { useUserAuthStore } from '../stores/userAuth'
import { guestOrderAPI, userOrderAPI, walletAPI, type CaptchaPayload, type CreateOrderAndPayResult } from '../api'
import { debounceAsync } from '../utils/debounce'
import { type PageAlert } from '../utils/alerts'
import { amountToCents, basisPointsToPercent, centsToAmount, parseInteger, rateToBasisPoints } from '../utils/money'
import { buildSkuDisplayText, normalizeSkuId } from '../utils/sku'
import { refreshCartStockSnapshots, cartItemPurchaseLimit as itemPurchaseLimit, cartItemPurchaseMin as itemPurchaseMin } from '../utils/cartStock'
import { resolveCartItemAvailableStock } from '../utils/publicStock'
import { getImageUrl } from '../utils/image'
import { getAffiliateCode, getAffiliateVisitorKey } from '../utils/affiliate'
import {
  clearGuestOrderAutoPasswordIssued,
  generateAutoGuestPassword,
  markGuestOrderAutoPasswordIssued,
  saveGuestOrderAuth,
} from '../utils/guestOrderAuth'
import { checkoutSourceItems, resolveCheckoutSource } from '../utils/checkoutSource'
import ImageCaptcha from '../components/captcha/ImageCaptcha.vue'
import TurnstileCaptcha from '../components/captcha/TurnstileCaptcha.vue'
import { useLocalized, useProductLabels } from './useProduct'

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

/**
 * 结算页共享逻辑（classic + vault 双模板共用）。
 * 完整保留原 views/Checkout.vue 的行为，仅抽离为 composable。
 */
export function useCheckout(options: {
  source?: 'buynow'
  autoSelectFirstChannel?: boolean
  guestAutoPassword?: boolean
  onCreateAndPayResult?: (ctx: {
    responseData: CreateOrderAndPayResult
    isGuest: boolean
    guestAuth?: { email: string; order_password: string }
    paymentRoute: string
    selectedChannelId?: number | null
    selectedPaymentMethod?: string
  }) => boolean | Promise<boolean>
} = {}) {
  const router = useRouter()
  const route = useRoute()
  const cartStore = useCartStore()
  const buyNowStore = useBuyNowStore()
  const appStore = useAppStore()
  const userAuthStore = useUserAuthStore()
  const invoiceStore = useInvoiceRequestStore()
  const invoiceEnabled = computed(() => getActiveTemplate() === 'needtoken')
  const { t } = useI18n()

  const { getLocalizedText, siteCurrency, formatPrice } = useLocalized()
  const { resolveWholesalePriceAmount } = useProductLabels()

  const source = computed(() => resolveCheckoutSource(route.query.mode, options.source))
  const isBuyNowMode = computed(() => source.value === 'buynow')
  const cartItems = computed<CartItem[]>(() => checkoutSourceItems(source.value, cartStore.items, buyNowStore.item))
  const totalItems = computed(() => cartItems.value.reduce((sum, item) => sum + item.quantity, 0))
  const couponCode = ref('')
  const normalizedCouponCode = computed(() => couponCode.value.trim())
  const submitting = ref(false)
  const paymentTarget = ref('')
  const paymentNavigationFailed = ref(false)
  const error = ref('')
  const preview = ref<any>(null)
  const previewLoading = ref(false)
  const previewError = ref('')
  const previewRequestId = ref(0)
  const couponRefreshing = ref(false)
  const syncingStock = ref(false)
  const orderPaymentChannels = ref<any[]>([])
  const orderPaymentChannelsRequestId = ref(0)

  // Payment state
  const selectedChannelId = ref<number | null>(null)
  const selectedPaymentMethod = ref<string>('')
  const useBalance = ref(false)
  const walletLoading = ref(false)
  const walletBalance = ref('0')

  // Payment channels
  const paymentChannels = computed(() => {
    const list = userAuthStore.isAuthenticated
      ? orderPaymentChannels.value
      : appStore.config?.payment_channels
    if (!Array.isArray(list)) return []
    let filtered = list.filter((channel: any) => {
      const providerType = String(channel?.provider_type || '').toLowerCase()
      const channelType = String(channel?.channel_type || '').toLowerCase()
      if (providerType === 'epay') {
        return ['wechat', 'wxpay', 'alipay', 'qqpay'].includes(channelType)
      }
      return true
    })
    // 按购物车中商品允许的支付渠道交集过滤
    const items = cartItems.value
    if (items.length > 0) {
      let intersectionArr: number[] | null = null
      for (const item of items) {
        const ids = item.paymentChannelIds
        if (!Array.isArray(ids) || ids.length === 0) continue
        const idSet = new Set(ids.map(Number))
        if (intersectionArr === null) {
          intersectionArr = [...idSet]
        } else {
          intersectionArr = intersectionArr.filter((id) => idSet.has(id))
        }
      }
      if (intersectionArr !== null && intersectionArr.length > 0) {
        const allowedSet = new Set(intersectionArr)
        filtered = filtered.filter((ch: any) => allowedSet.has(Number(ch?.id)))
      } else if (intersectionArr !== null) {
        filtered = []
      }
    }
    return filtered.filter((ch: any) => !isChannelHiddenForAmount(ch))
  })

  const walletOnlyPayment = computed(() => !!appStore.config?.wallet_only_payment)
  // 分销白标店内后端会清零优惠券/促销/会员/批发等所有折扣（reseller 定价为固定加价），
  // 据此在结算页隐藏优惠券输入与恒为 0 的折扣预览行，避免买家填了无效优惠码。
  const isResellerTenant = computed(() => appStore.isResellerTenant)
  const showBalanceOption = computed(() => userAuthStore.isAuthenticated && !requiresOnlinePayment(preview.value))
  const expectedWalletPaidCents = computed(() => {
    if (!showBalanceOption.value || !useBalance.value) return 0
    const balance = amountToCents(walletBalance.value)
    const total = amountToCents(previewTotal.value)
    if (balance === null || total === null) return 0
    return Math.min(balance, total)
  })
  const expectedOnlinePayCents = computed(() => {
    const total = amountToCents(previewTotal.value)
    if (total === null) return 0
    return Math.max(total - expectedWalletPaidCents.value, 0)
  })
  const expectedWalletPaidDisplay = computed(() => formatPrice(centsToAmount(expectedWalletPaidCents.value), previewCurrency.value))
  const expectedOnlinePayDisplay = computed(() => formatPrice(centsToAmount(expectedOnlinePayCents.value), previewCurrency.value))
  const requiresOnlineChannel = computed(() => {
    if (!showBalanceOption.value || !useBalance.value) return true
    return expectedOnlinePayCents.value > 0
  })

  const channelLimitMeta = (channel?: any) => {
    const minCents = amountToCents(String(channel?.min_amount ?? ''))
    const maxCents = amountToCents(String(channel?.max_amount ?? ''))
    return {
      minCents,
      maxCents,
      hasMin: minCents !== null && minCents > 0,
      hasMax: maxCents !== null && maxCents > 0,
      hideAmountOutRange: Boolean(channel?.hide_amount_out_range),
    }
  }

  const isChannelHiddenForAmount = (channel?: any) => {
    if (!channel?.hide_amount_out_range) return false
    if (!requiresOnlineChannel.value) return false
    const targetAmount = expectedOnlinePayCents.value
    if (targetAmount <= 0) return false
    const meta = channelLimitMeta(channel)
    const lessThanMin = meta.hasMin && meta.minCents !== null && targetAmount < meta.minCents
    const greaterThanMax = meta.hasMax && meta.maxCents !== null && targetAmount > meta.maxCents
    return lessThanMin || greaterThanMax
  }

  const isChannelDisabledForAmount = (channel?: any) => {
    if (!requiresOnlineChannel.value) return false
    const targetAmount = expectedOnlinePayCents.value
    if (targetAmount <= 0) return false

    const meta = channelLimitMeta(channel)
    if (!meta.hasMin && !meta.hasMax) return false

    const lessThanMin = meta.hasMin && meta.minCents !== null && targetAmount < meta.minCents
    const greaterThanMax = meta.hasMax && meta.maxCents !== null && targetAmount > meta.maxCents
    if (!lessThanMin && !greaterThanMax) return false

    // 仅在“超出区间隐藏”未开启时，展示但置灰。
    return !meta.hideAmountOutRange
  }

  const channelAmountLimitHint = (channel?: any) => {
    const meta = channelLimitMeta(channel)
    if (meta.hasMin && meta.hasMax && meta.minCents !== null && meta.maxCents !== null) {
      return t('checkout.channelAmountLimitHint', {
        min: formatPrice(centsToAmount(meta.minCents), previewCurrency.value),
        max: formatPrice(centsToAmount(meta.maxCents), previewCurrency.value),
      })
    }
    if (meta.hasMin && meta.minCents !== null) {
      return t('checkout.channelAmountMinHint', {
        min: formatPrice(centsToAmount(meta.minCents), previewCurrency.value),
      })
    }
    if (meta.hasMax && meta.maxCents !== null) {
      return t('checkout.channelAmountMaxHint', {
        max: formatPrice(centsToAmount(meta.maxCents), previewCurrency.value),
      })
    }
    return ''
  }

  const handleSelectChannel = (channel?: any, paymentMethod?: string) => {
    if (!channel || isChannelDisabledForAmount(channel)) return
    const nextId = Number(channel.id) || null
    const channelChanged = nextId !== selectedChannelId.value
    selectedChannelId.value = nextId
    if (paymentMethod !== undefined) {
      selectedPaymentMethod.value = String(paymentMethod || '').trim().toLowerCase()
    } else if (channelChanged) {
      selectedPaymentMethod.value = ''
    }
  }

  const handleSelectPaymentOption = (channelId: number | null, paymentMethod = '') => {
    selectedChannelId.value = channelId && Number.isFinite(channelId) && channelId > 0 ? channelId : null
    selectedPaymentMethod.value = selectedChannelId.value ? String(paymentMethod || '').trim().toLowerCase() : ''
  }

  const selectedChannelAmountHint = computed(() => {
    const channel = paymentChannels.value.find((item: any) => Number(item?.id) === Number(selectedChannelId.value))
    if (!channel) return ''
    if (!isChannelDisabledForAmount(channel)) return ''
    return channelAmountLimitHint(channel)
  })

  const formatChannelFeeRate = (channel?: any) => {
    const bp = rateToBasisPoints(channel?.fee_rate)
    if (bp === null) return '0.00%'
    return `${basisPointsToPercent(bp)}%`
  }

  const formatChannelFixedFee = (channel?: any) => {
    const fixed = channel?.fixed_fee
    if (fixed === null || fixed === undefined || fixed === '' || Number(fixed) === 0) {
      return formatPrice('0.00', previewCurrency.value)
    }
    return formatPrice(String(fixed), previewCurrency.value)
  }

  const totalAmount = computed(() => {
    const totalCents = cartItems.value.reduce((sum, item) => {
      const amountCents = amountToCents(item.priceAmount)
      const qty = parseInteger(item.quantity)
      if (amountCents === null || qty === null) return sum
      return sum + amountCents * qty
    }, 0)
    return centsToAmount(totalCents)
  })

  const totalCurrency = computed(() => siteCurrency.value || 'CNY')

  const hasPreview = computed(() => preview.value !== null)
  const previewCurrency = computed(() => preview.value?.currency || totalCurrency.value)
  const previewOriginal = computed(() => preview.value?.original_amount ?? totalAmount.value)
  const previewCoupon = computed(() => preview.value?.discount_amount ?? '0')
  const previewPromotion = computed(() => preview.value?.promotion_discount_amount ?? '0')
  const previewWholesale = computed(() => preview.value?.wholesale_discount_amount ?? '0')
  const previewMemberDiscount = computed(() => preview.value?.member_discount_amount ?? '0')
  const previewRegionDiscount = computed(() => preview.value?.region_discount_amount ?? '0')
  const previewRegionCode = computed(() => {
    const items = Array.isArray(preview.value?.items) ? preview.value.items : []
    return normalizeRegionCode(items[0]?.region_code)
  })
  const previewTotal = computed(() => preview.value?.total_amount ?? totalAmount.value)
  const checkoutItemCurrency = computed(() => previewCurrency.value)

  const previewItemsByKey = computed(() => {
    const map = new Map<string, any>()
    const items = Array.isArray(preview.value?.items) ? preview.value.items : []
    for (const item of items) {
      const baseKey = `${item.product_id}:${normalizeSkuId(item.sku_id)}`
      const regionKey = `${baseKey}:${normalizeRegionCode(item.region_code)}`
      map.set(regionKey, item)
      if (!map.has(baseKey)) {
        map.set(baseKey, item)
      }
    }
    return map
  })

  const cartProductQuantities = computed(() => {
    const map = new Map<number, number>()
    for (const item of cartItems.value) {
      const productId = Number(item.productId || 0)
      const qty = parseInteger(item.quantity)
      if (!Number.isFinite(productId) || productId <= 0 || qty === null || qty <= 0) continue
      map.set(productId, (map.get(productId) || 0) + qty)
    }
    return map
  })

  const hasPositiveAmount = (amount: any) => {
    const cents = amountToCents(amount)
    return cents !== null && cents > 0
  }

  const formatDiscountPrice = (amount: any, currency?: any) => {
    return hasPositiveAmount(amount) ? `-${formatPrice(amount, currency)}` : formatPrice(amount, currency)
  }

  const checkoutMode = ref<'guest' | 'member'>('guest')
  const guestEmail = ref('')
  const guestPassword = ref('')
  const GUEST_PASSWORD_MIN_LENGTH = 6
  const autoGuestPassword = ref(options.guestAutoPassword ? generateAutoGuestPassword() : '')
  const usingAutoGuestPassword = computed(() => Boolean(
    options.guestAutoPassword && !guestPassword.value.trim() && autoGuestPassword.value.length >= GUEST_PASSWORD_MIN_LENGTH
  ))
  const effectiveGuestPassword = computed(() => {
    const manual = guestPassword.value.trim()
    if (manual) return manual
    return options.guestAutoPassword ? autoGuestPassword.value : ''
  })
  const guestPasswordValid = computed(() => effectiveGuestPassword.value.length >= GUEST_PASSWORD_MIN_LENGTH)
  const guestCaptchaPayload = ref<CaptchaPayload>({})
  const guestTurnstileToken = ref('')
  const guestImageCaptchaRef = ref<InstanceType<typeof ImageCaptcha> | null>(null)
  const guestTurnstileRef = ref<InstanceType<typeof TurnstileCaptcha> | null>(null)

  const manualFieldTypes = new Set(['text', 'textarea', 'phone', 'email', 'number', 'select', 'radio', 'checkbox'])
  const emailPattern = /^[^\s@]+@[^\s@]+\.[^\s@]+$/
  const phonePattern = /^\+?[0-9\-()\s]{6,20}$/
  const findLastUnescapedSlash = (value: string) => {
    for (let index = value.length - 1; index > 0; index -= 1) {
      if (value[index] !== '/') {
        continue
      }
      let backslashes = 0
      for (let cursor = index - 1; cursor >= 0 && value[cursor] === '\\'; cursor -= 1) {
        backslashes += 1
      }
      if (backslashes % 2 === 0) {
        return index
      }
    }
    return -1
  }

  const compileManualRegex = (rawRegex?: string) => {
    const text = String(rawRegex || '').trim()
    if (!text) {
      return null
    }

    if (text.startsWith('/')) {
      const lastSlashIndex = findLastUnescapedSlash(text)
      if (lastSlashIndex > 0) {
        const pattern = text.slice(1, lastSlashIndex)
        const flags = text.slice(lastSlashIndex + 1)
        if (/^[gimsuy]*$/.test(flags)) {
          try {
            return new RegExp(pattern, flags)
          } catch {
            return null
          }
        }
      }
    }

    try {
      return new RegExp(text)
    } catch {
      return null
    }
  }

  const manualFormData = ref<Record<string, Record<string, any>>>({})
  const submitAttempted = ref(false)

  const normalizeManualFormSchema = (rawSchema: any): ManualFormField[] => {
    const rawFields = Array.isArray(rawSchema?.fields) ? rawSchema.fields : []
    return rawFields
      .map((rawField: any) => {
        const key = String(rawField?.key || '').trim()
        const type = String(rawField?.type || '').trim()
        if (!key || !manualFieldTypes.has(type)) {
          return null
        }
        const options = Array.isArray(rawField?.options)
          ? rawField.options.map((item: any) => String(item || '').trim()).filter(Boolean)
          : []
        const minValue = Number(rawField?.min)
        const maxValue = Number(rawField?.max)
        const maxLenValue = Number(rawField?.max_len)
        return {
          key,
          type,
          required: Boolean(rawField?.required),
          label: rawField?.label || undefined,
          placeholder: rawField?.placeholder || undefined,
          regex: String(rawField?.regex || '').trim() || undefined,
          min: Number.isFinite(minValue) ? minValue : undefined,
          max: Number.isFinite(maxValue) ? maxValue : undefined,
          max_len: Number.isFinite(maxLenValue) ? maxLenValue : undefined,
          options: Array.from(new Set(options)),
        } as ManualFormField
      })
      .filter(Boolean) as ManualFormField[]
  }

  const manualFormProducts = computed<ManualFormProduct[]>(() => {
    const grouped = new Map<number, ManualFormProduct>()
    cartItems.value.forEach((item) => {
      // 付款后填写（collect_timing === 'after_payment'）的商品不在下单前采集，留至订单详情页填写
      if (isAfterPaymentManualFormSchema(item.manualFormSchema)) {
        return
      }
      // 按 schema 而非交付类型判断：对接商品对外展示为 auto 时也可能需要交付资料
      const fields = normalizeManualFormSchema(item.manualFormSchema)
      if (fields.length === 0) {
        return
      }
      const productId = Number(item.productId)
      if (!Number.isFinite(productId) || productId <= 0) {
        return
      }
      const normalizedProductId = Math.trunc(productId)
      const existing = grouped.get(normalizedProductId)
      if (existing) {
        existing.skuCount += 1
        return
      }
      grouped.set(normalizedProductId, {
        itemKey: String(normalizedProductId),
        productId: normalizedProductId,
        title: item.title,
        fields,
        skuCount: 1,
      })
    })
    return Array.from(grouped.values())
  })

  const hasPostPayManualFormProducts = computed(() =>
    cartItems.value.some(
      (item) =>
        isAfterPaymentManualFormSchema(item.manualFormSchema) &&
        normalizeManualFormSchema(item.manualFormSchema).length > 0,
    ),
  )

  watch(manualFormProducts, (products) => {
    const nextData: Record<string, Record<string, any>> = {}
    products.forEach((product) => {
      const key = product.itemKey
      const current = manualFormData.value[key] || {}
      const formValues: Record<string, any> = {}
      product.fields.forEach((field) => {
        const currentValue = current[field.key]
        if (field.type === 'checkbox') {
          formValues[field.key] = Array.isArray(currentValue)
            ? currentValue.map((item: any) => String(item)).filter(Boolean)
            : []
        } else {
          formValues[field.key] = currentValue == null ? '' : String(currentValue)
        }
      })
      nextData[key] = formValues
    })
    manualFormData.value = nextData
  }, { immediate: true, deep: true })

  const resolveLocalizedText = (jsonData?: Record<string, string>, fallback = '') => {
    if (!jsonData) return fallback
    const locale = appStore.locale
    return jsonData[locale] || jsonData['zh-CN'] || jsonData['en-US'] || fallback
  }

  const getManualFieldLabel = (field: ManualFormField) => {
    return resolveLocalizedText(field.label, field.key)
  }

  const getManualFieldPlaceholder = (field: ManualFormField) => {
    return resolveLocalizedText(field.placeholder, '')
  }

  const manualFieldErrorKey = (itemKey: string, fieldKey: string) => `${itemKey}:${fieldKey}`

  const manualFormValidation = computed(() => {
    const errors: Record<string, string> = {}
    let firstError = ''

    const setError = (itemKey: string, field: ManualFormField, message: string) => {
      const errorKey = manualFieldErrorKey(itemKey, field.key)
      if (!errors[errorKey]) {
        errors[errorKey] = message
        if (!firstError) {
          firstError = message
        }
      }
    }

    manualFormProducts.value.forEach((product) => {
      const values = manualFormData.value[product.itemKey] || {}
      product.fields.forEach((field) => {
        const fieldLabel = getManualFieldLabel(field)
        const rawValue = values[field.key]
        if (field.type === 'checkbox') {
          const list = Array.isArray(rawValue)
            ? rawValue.map((item: any) => String(item).trim()).filter(Boolean)
            : []
          if (field.required && list.length === 0) {
            setError(product.itemKey, field, t('checkout.manualFormFieldRequired', { name: fieldLabel }))
            return
          }
          if (list.length > 0 && field.options.length > 0 && list.some((item) => !field.options.includes(item))) {
            setError(product.itemKey, field, t('checkout.manualFormFieldOptionInvalid', { name: fieldLabel }))
          }
          return
        }

        const text = rawValue == null ? '' : String(rawValue).trim()
        if (field.required && !text) {
          setError(product.itemKey, field, t('checkout.manualFormFieldRequired', { name: fieldLabel }))
          return
        }
        if (!text) {
          return
        }

        if ((field.type === 'text' || field.type === 'textarea' || field.type === 'phone' || field.type === 'email') && field.max_len && text.length > field.max_len) {
          setError(product.itemKey, field, t('checkout.manualFormFieldMaxLength', { name: fieldLabel, max: field.max_len }))
          return
        }
        if ((field.type === 'phone' && !phonePattern.test(text)) || (field.type === 'email' && !emailPattern.test(text))) {
          setError(product.itemKey, field, t('checkout.manualFormFieldInvalid', { name: fieldLabel }))
          return
        }
        if (field.type === 'number') {
          const numberValue = Number(text)
          if (!Number.isFinite(numberValue)) {
            setError(product.itemKey, field, t('checkout.manualFormFieldNumberInvalid', { name: fieldLabel }))
            return
          }
          if ((field.min !== undefined && numberValue < field.min) || (field.max !== undefined && numberValue > field.max)) {
            setError(product.itemKey, field, t('checkout.manualFormFieldNumberRange', { name: fieldLabel }))
            return
          }
        }
        if ((field.type === 'select' || field.type === 'radio') && field.options.length > 0 && !field.options.includes(text)) {
          setError(product.itemKey, field, t('checkout.manualFormFieldOptionInvalid', { name: fieldLabel }))
          return
        }
        if (field.regex) {
          const regex = compileManualRegex(field.regex)
          if (!regex || !regex.test(text)) {
            setError(product.itemKey, field, t('checkout.manualFormFieldInvalid', { name: fieldLabel }))
          }
        }
      })
    })

    return {
      valid: Object.keys(errors).length === 0,
      errors,
      firstError,
    }
  })

  const manualFieldError = (itemKey: string, fieldKey: string) => {
    return manualFormValidation.value.errors[manualFieldErrorKey(itemKey, fieldKey)] || ''
  }

  const buildManualFormDataPayload = () => {
    const payload: Record<string, any> = {}
    manualFormProducts.value.forEach((product) => {
      const values = manualFormData.value[product.itemKey] || {}
      const row: Record<string, any> = {}
      product.fields.forEach((field) => {
        const rawValue = values[field.key]
        if (field.type === 'checkbox') {
          const list = Array.isArray(rawValue)
            ? rawValue.map((item: any) => String(item).trim()).filter(Boolean)
            : []
          if (list.length > 0) {
            row[field.key] = list
          }
          return
        }
        const text = rawValue == null ? '' : String(rawValue).trim()
        if (text) {
          row[field.key] = text
        }
      })
      payload[product.itemKey] = row
    })
    return payload
  }

  const manualFormFingerprint = computed(() => JSON.stringify(manualFormData.value))

  const isGuestCheckout = computed(() => !userAuthStore.isAuthenticated && checkoutMode.value === 'guest')
  const guestEmailValid = computed(() => {
    if (!isGuestCheckout.value) return true
    return /^[^\s@]+@[^\s@]+\.[^\s@]+$/.test(guestEmail.value.trim())
  })

  const captchaConfig = computed(() => appStore.config?.captcha || null)
  const captchaProvider = computed(() => String(captchaConfig.value?.provider || 'none'))
  const guestCaptchaEnabled = computed(() => {
    if (!isGuestCheckout.value) return false
    return !!captchaConfig.value?.scenes?.guest_create_order && captchaProvider.value !== 'none'
  })
  const guestTurnstileSiteKey = computed(() => String(captchaConfig.value?.turnstile?.site_key || ''))

  const getGuestCaptchaPayload = (): CaptchaPayload | undefined => {
    if (!guestCaptchaEnabled.value) return undefined
    if (captchaProvider.value === 'image') {
      return {
        captcha_id: guestCaptchaPayload.value.captcha_id || '',
        captcha_code: guestCaptchaPayload.value.captcha_code || '',
      }
    }
    if (captchaProvider.value === 'turnstile') {
      return guestTurnstileRef.value?.getPayload() ?? {
        turnstile_token: guestTurnstileToken.value,
      }
    }
    return undefined
  }

  const handleGuestCaptchaConfigStale = async () => {
    await appStore.loadConfig(true)
    guestCaptchaPayload.value = {}
    guestTurnstileToken.value = ''
  }

  const missingRequiredRegion = computed(() => (
    !isResellerTenant.value &&
    cartItems.value.some((item) => {
      const cfg = parseRegionDiscountsConfig(item.regionDiscounts)
      if (!cfg || cfg.mode !== 'required') return false
      return !findEnabledRegionDiscountOption(cfg, item.regionCode)
    })
  ))

  const hasNonStackableRegionDiscount = computed(() => (
    !isResellerTenant.value &&
    cartItems.value.some((item) =>
      isRegionCouponStackBlocked(parseRegionDiscountsConfig(item.regionDiscounts), item.regionCode),
    )
  ))

  const canSubmit = computed(() => {
    if (syncingStock.value) return false
    if (submitting.value) return false
    if (cartItems.value.length === 0) return false
    if (missingRequiredRegion.value) return false
    if (hasNonStackableRegionDiscount.value && normalizedCouponCode.value !== '') return false
    if (!manualFormValidation.value.valid) return false
    if (cartItems.value.some((item) => itemStockExceeded(item))) return false
    if (cartItems.value.some((item) => itemMinNotMet(item))) return false
    if (walletOnlyPayment.value && expectedOnlinePayCents.value > 0) return false
    if (!walletOnlyPayment.value && requiresOnlineChannel.value && !selectedChannelId.value) return false
    if (requiresOnlineChannel.value && selectedChannelAmountHint.value) return false
    if (userAuthStore.isAuthenticated) return true
    if (checkoutMode.value !== 'guest') return false
    if (!guestEmail.value.trim() || !effectiveGuestPassword.value || !guestEmailValid.value || !guestPasswordValid.value) return false
    if (!guestCaptchaEnabled.value) return true
    if (captchaProvider.value === 'image') {
      return Boolean(guestCaptchaPayload.value.captcha_id && guestCaptchaPayload.value.captcha_code)
    }
    if (captchaProvider.value === 'turnstile') {
      return Boolean(guestTurnstileRef.value?.hasPayload() ?? guestTurnstileToken.value)
    }
    return false
  })

  const submitBlockedReason = computed(() => {
    if (invoiceEnabled.value && !invoiceStore.ready) return t('needtoken.invoice.blocked')
    if (syncingStock.value) return t('checkout.stockSyncing')
    if (cartItems.value.length === 0) return t('checkout.errors.emptyCart')
    if (missingRequiredRegion.value) return t('error.region_discount_required')
    if (hasNonStackableRegionDiscount.value && normalizedCouponCode.value) return t('error.region_discount_coupon_not_stackable')
    if (!manualFormValidation.value.valid) {
      return manualFormValidation.value.firstError || t('checkout.errors.manualFormInvalid')
    }
    const stockBlockedItem = cartItems.value.find((item) => itemStockExceeded(item))
    if (stockBlockedItem) {
      return itemStockHint(stockBlockedItem) || t('cart.stockOut')
    }
    const minBlockedItem = cartItems.value.find((item) => itemMinNotMet(item))
    if (minBlockedItem) {
      return t('cart.minPurchaseNotMet', { count: itemPurchaseMin(minBlockedItem) })
    }
    if (walletOnlyPayment.value && expectedOnlinePayCents.value > 0) return t('payment.walletInsufficientHint')
    if (!walletOnlyPayment.value && requiresOnlineChannel.value && !selectedChannelId.value) return t('checkout.errors.selectPayment')
    if (requiresOnlineChannel.value && selectedChannelAmountHint.value) return selectedChannelAmountHint.value
    if (userAuthStore.isAuthenticated) return ''
    if (checkoutMode.value !== 'guest') return t('checkout.errors.loginOrGuest')
    if (!guestEmail.value.trim() || !effectiveGuestPassword.value) return t('checkout.errors.missingGuest')
    if (!guestEmailValid.value) return t('error.email_invalid')
    if (!guestPasswordValid.value) return t('checkout.errors.guestPasswordTooShort')
    if (guestCaptchaEnabled.value) {
      if (captchaProvider.value === 'image' && (!guestCaptchaPayload.value.captcha_id || !guestCaptchaPayload.value.captcha_code)) {
        return t('auth.common.captchaRequired')
      }
      if (captchaProvider.value === 'turnstile' && !guestTurnstileToken.value) {
        return t('auth.common.captchaRequired')
      }
    }
    return ''
  })

  const previewStatusText = computed(() => couponRefreshing.value
    ? t('checkout.couponRefreshing')
    : t('checkout.previewLoading'))

  const checkoutAlert = computed<PageAlert | null>(() => {
    if (error.value) {
      return { level: 'error' as const, message: error.value }
    }
    if (previewError.value) {
      return { level: 'error' as const, message: previewError.value }
    }
    if (!canSubmit.value && submitBlockedReason.value) {
      return { level: 'warning' as const, message: submitBlockedReason.value }
    }
    return null
  })

  const buildItemsPayload = () => cartItems.value.map(item => {
    const regionCode = normalizeRegionCode(item.regionCode)
    return {
      product_id: item.productId,
      sku_id: normalizeSkuId(item.skuId) || undefined,
      quantity: item.quantity,
      fulfillment_type: item.fulfillmentType || undefined,
      ...(regionCode ? { region_code: regionCode } : {}),
    }
  })

  const buildOrderPayload = () => ({
    coupon_code: normalizedCouponCode.value || undefined,
    affiliate_code: getAffiliateCode() || undefined,
    affiliate_visitor_key: getAffiliateVisitorKey() || undefined,
    items: buildItemsPayload(),
    manual_form_data: buildManualFormDataPayload(),
    ...(invoiceEnabled.value && invoiceStore.request ? { invoice_request: invoiceStore.request } : {}),
  })

  const loadOrderPaymentChannels = async () => {
    if (!userAuthStore.isAuthenticated) {
      orderPaymentChannels.value = []
      return
    }
    if (!requiresOnlineChannel.value) {
      orderPaymentChannels.value = []
      return
    }
    if (cartItems.value.length === 0 || !preview.value) {
      orderPaymentChannels.value = []
      return
    }
    const requestId = ++orderPaymentChannelsRequestId.value
    try {
      const response = await userOrderAPI.getPaymentChannels({
        amount: centsToAmount(expectedOnlinePayCents.value),
        items: buildItemsPayload(),
      })
      if (requestId !== orderPaymentChannelsRequestId.value) return
      const channels = response.data.data
      orderPaymentChannels.value = Array.isArray(channels) ? channels : []
    } catch {
      if (requestId !== orderPaymentChannelsRequestId.value) return
      const fallback = preview.value?.payment_channels
      orderPaymentChannels.value = Array.isArray(fallback) ? fallback : []
    }
  }

  const debouncedLoadOrderPaymentChannels = debounceAsync(loadOrderPaymentChannels, 250)

  const syncCartStockSnapshots = async () => {
    if (isBuyNowMode.value) return
    if (syncingStock.value) return
    syncingStock.value = true
    try {
      await refreshCartStockSnapshots(cartStore)
    } finally {
      syncingStock.value = false
    }
  }

  const loadPreview = async () => {
    if (syncingStock.value) {
      preview.value = null
      orderPaymentChannels.value = []
      previewError.value = ''
      couponRefreshing.value = false
      return
    }
    if (cartItems.value.length === 0) {
      preview.value = null
      orderPaymentChannels.value = []
      previewError.value = ''
      couponRefreshing.value = false
      return
    }
    if (missingRequiredRegion.value) {
      preview.value = null
      orderPaymentChannels.value = []
      previewError.value = ''
      couponRefreshing.value = false
      return
    }
    if (hasNonStackableRegionDiscount.value && normalizedCouponCode.value) {
      preview.value = null
      orderPaymentChannels.value = []
      previewError.value = t('error.region_discount_coupon_not_stackable')
      couponRefreshing.value = false
      return
    }
    if (isGuestCheckout.value && (!guestEmail.value.trim() || !effectiveGuestPassword.value || !guestEmailValid.value || !guestPasswordValid.value)) {
      preview.value = null
      orderPaymentChannels.value = []
      previewError.value = ''
      couponRefreshing.value = false
      return
    }

    if (cartItems.value.some((item) => itemStockExceeded(item))) {
      preview.value = null
      orderPaymentChannels.value = []
      previewError.value = ''
      couponRefreshing.value = false
      return
    }
    if (cartItems.value.some((item) => itemMinNotMet(item))) {
      preview.value = null
      orderPaymentChannels.value = []
      previewError.value = ''
      couponRefreshing.value = false
      return
    }

    const requestId = ++previewRequestId.value
    previewLoading.value = true
    previewError.value = ''

    try {
      const payload: any = buildOrderPayload()

      let response
      if (userAuthStore.isAuthenticated) {
        response = await userOrderAPI.preview(payload)
      } else {
        response = await guestOrderAPI.preview({
          ...payload,
          email: guestEmail.value.trim(),
          order_password: effectiveGuestPassword.value,
        })
      }

      if (requestId !== previewRequestId.value) return
      preview.value = response.data.data
      if (userAuthStore.isAuthenticated) {
        debouncedLoadOrderPaymentChannels()
      } else {
        orderPaymentChannels.value = []
      }
    } catch (err: any) {
      if (requestId !== previewRequestId.value) return
      preview.value = null
      orderPaymentChannels.value = []
      previewError.value = localizeRegionDiscountError(err?.message, t) || t('checkout.previewFailed')
    } finally {
      if (requestId === previewRequestId.value) {
        previewLoading.value = false
        couponRefreshing.value = false
      }
    }
  }

  const debouncedLoadPreview = debounceAsync(loadPreview, 300)

  const loadPreviewNow = async () => {
    debouncedLoadPreview.cancel()
    debouncedLoadOrderPaymentChannels.cancel()
    await loadPreview()
  }

  const clearSourceStore = () => {
    if (isBuyNowMode.value) {
      buyNowStore.clear()
    } else {
      cartStore.clear()
    }
  }

  // Order creation has already completed before this navigation helper is called.
  // Retrying a failed route load must never create a second order.
  const openCreatedPayment = async () => {
    if (!paymentTarget.value) return
    paymentNavigationFailed.value = false
    try {
      const failure = await router.push(paymentTarget.value)
      if (failure) throw new Error('payment route not opened')
    } catch {
      paymentNavigationFailed.value = true
      error.value = t('checkout.paymentNavigationFailed')
    }
  }
  const retryPaymentNavigation = () => {
    if (submitting.value || !paymentTarget.value || !paymentNavigationFailed.value) return
    submitting.value = true
    // A failed lazy import can remain cached for this document. Reload the saved,
    // internally generated payment route without submitting the order again.
    try {
      window.location.assign(paymentTarget.value)
      paymentNavigationFailed.value = false
    } catch {
      submitting.value = false
      error.value = t('checkout.paymentNavigationFailed')
    }
  }

  const handleSubmit = async () => {
    if (submitting.value || paymentTarget.value) return
    submitAttempted.value = true
    error.value = ''
    previewError.value = ''
    if (!canSubmit.value) {
      error.value = submitBlockedReason.value || t('checkout.errors.submitFailed')
      return
    }

    submitting.value = true
    try {
      await loadPreviewNow()
      if (previewError.value) {
        error.value = previewError.value
        return
      }

      if (requiresOnlinePayment(preview.value) && !selectedChannelId.value) {
        error.value = t('checkout.errors.selectPayment')
        return
      }
      if (invoiceEnabled.value && !invoiceStore.ready) {
        error.value = t('needtoken.invoice.blocked')
        return
      }

      const normalizedPaymentMethod = requiresOnlineChannel.value
        ? selectedPaymentMethod.value.trim().toLowerCase()
        : ''
      const payload = {
        ...buildOrderPayload(),
        channel_id: requiresOnlineChannel.value ? (selectedChannelId.value || undefined) : undefined,
        ...(normalizedPaymentMethod ? { payment_method: normalizedPaymentMethod } : {}),
        use_balance: showBalanceOption.value && useBalance.value,
      }

      let responseData: CreateOrderAndPayResult | undefined
      let submittedGuestAuth: { email: string; order_password: string } | undefined

      if (userAuthStore.isAuthenticated) {
        const response = await userOrderAPI.createAndPay(payload)
        responseData = response.data.data
      } else {
        const submittedEmail = guestEmail.value.trim()
        const submittedPassword = effectiveGuestPassword.value
        const usedAutoPassword = usingAutoGuestPassword.value
        const response = await guestOrderAPI.createAndPay({
          ...payload,
          email: submittedEmail,
          order_password: submittedPassword,
          captcha_payload: getGuestCaptchaPayload(),
        })
        submittedGuestAuth = {
          email: submittedEmail,
          order_password: submittedPassword,
        }
        saveGuestOrderAuth(submittedGuestAuth)
        responseData = response.data.data
        if (responseData?.order_no) {
          if (usedAutoPassword) {
            markGuestOrderAutoPasswordIssued(responseData.order_no)
          } else {
            clearGuestOrderAutoPasswordIssued()
          }
        }
      }

      if (!responseData?.order_no) {
        throw new Error(t('checkout.errors.submitFailed'))
      }

      clearSourceStore()
      invoiceStore.clear()

      // Redirect to the existing Payment page which handles all payment display
      let payErrParam = ''
      if (typeof responseData?.payment_error === 'string' && responseData.payment_error.trim() !== '') {
        const upperErr = responseData.payment_error.toUpperCase()
        if (upperErr.includes('NO_METHODS') || upperErr.includes('NO_MATCHING_METHODS') || upperErr.includes('NO MATCHING METHODS')) {
          payErrParam = '&pay_err=no_methods'
        } else if (upperErr.includes('SANDBOX_NOT_CONFIGURED') || upperErr.includes('KYC_REQUIRED') || upperErr.includes('UNAVAILABLE') || upperErr.includes('CONFIG INVALID')) {
          payErrParam = '&pay_err=unavailable'
        } else {
          payErrParam = '&pay_err=failed'
        }
      }
      const query = userAuthStore.isAuthenticated
        ? `order_no=${encodeURIComponent(responseData.order_no)}${payErrParam}`
        : `guest=1&order_no=${encodeURIComponent(responseData.order_no)}${payErrParam}`
      const paymentRoute = `/pay?${query}`
      if (typeof options.onCreateAndPayResult === 'function') {
        const handled = await options.onCreateAndPayResult({
          responseData,
          isGuest: !userAuthStore.isAuthenticated,
          guestAuth: submittedGuestAuth,
          paymentRoute,
          selectedChannelId: selectedChannelId.value,
          selectedPaymentMethod: normalizedPaymentMethod,
        })
        if (handled) {
          return
        }
      }
      paymentTarget.value = paymentRoute
      await openCreatedPayment()
    } catch (err: any) {
      error.value = localizeRegionDiscountError(err?.message, t) || t('checkout.errors.submitFailed')
      if (guestCaptchaEnabled.value && captchaProvider.value === 'image') {
        guestImageCaptchaRef.value?.refresh()
      }
      if (guestCaptchaEnabled.value && captchaProvider.value === 'turnstile') {
        guestTurnstileRef.value?.reset()
        guestTurnstileToken.value = ''
      }
    } finally {
      submitting.value = false
    }
  }

  watch(
    () => [cartItems.value, manualFormFingerprint.value, invoiceEnabled.value ? invoiceStore.request : null, normalizedCouponCode.value, checkoutMode.value, guestEmail.value, effectiveGuestPassword.value, userAuthStore.isAuthenticated],
    () => {
      debouncedLoadPreview()
    },
    { deep: true }
  )

  watch(walletOnlyPayment, (v) => {
    if (v) useBalance.value = true
  }, { immediate: true })

  watch(normalizedCouponCode, (value, previous) => {
    if (value === previous) return
    couponRefreshing.value = true
    error.value = ''
    previewError.value = ''
  })

  watch(
    () => [userAuthStore.isAuthenticated, requiresOnlineChannel.value, expectedOnlinePayCents.value, preview.value?.total_amount],
    () => {
      debouncedLoadOrderPaymentChannels()
    }
  )

  watch(
    () => [paymentChannels.value, expectedOnlinePayCents.value, requiresOnlineChannel.value, walletOnlyPayment.value],
    () => {
      const channels = paymentChannels.value
      if (selectedChannelId.value) {
        const selected = channels.find((item: any) => Number(item?.id) === Number(selectedChannelId.value))
        if (!selected || isChannelDisabledForAmount(selected)) {
          selectedChannelId.value = null
          selectedPaymentMethod.value = ''
        }
      }
      if (options.autoSelectFirstChannel && !selectedChannelId.value && !walletOnlyPayment.value && requiresOnlineChannel.value) {
        const firstAvailable = channels.find((item: any) => !isChannelDisabledForAmount(item))
        if (firstAvailable?.id) {
          selectedChannelId.value = Number(firstAvailable.id) || null
        }
      }
    },
    { immediate: true, deep: true }
  )

  const loadWalletBalance = async () => {
    if (!userAuthStore.isAuthenticated) return
    walletLoading.value = true
    try {
      const response = await walletAPI.account()
      walletBalance.value = String(response.data.data?.balance || '0')
    } catch {
      walletBalance.value = '0'
    } finally {
      walletLoading.value = false
    }
  }

  onMounted(async () => {
    if (!appStore.config) {
      await appStore.loadConfig()
    }
    await syncCartStockSnapshots()
    debouncedLoadPreview()
    loadWalletBalance()
  })

  onUnmounted(() => {
    debouncedLoadPreview.cancel()
    debouncedLoadOrderPaymentChannels.cancel()
  })

  const cartItemKey = (item: CartItem) => `${item.productId}:${normalizeSkuId(item.skuId)}`

  const itemSkuDisplay = (item: CartItem) => buildSkuDisplayText({
    skuCode: item.skuCode,
    specValues: item.skuSpecValues,
    fallback: t('productDetail.skuFallback'),
    locale: appStore.locale,
  })

  const checkoutItemImage = (item: CartItem) => {
    const rawImage = String(item.image || '').trim()
    if (!rawImage) return ''
    return getImageUrl(rawImage)
  }

  const cartItemSubtotalCents = (item: CartItem) => {
    const amountCents = amountToCents(item.priceAmount)
    const qty = parseInteger(item.quantity)
    if (amountCents === null || qty === null) {
      return null
    }
    return amountCents * qty
  }

  const cartItemWholesaleSubtotalCents = (item: CartItem) => {
    const qty = parseInteger(item.quantity)
    if (qty === null || qty <= 0 || !Array.isArray(item.wholesalePrices)) {
      return null
    }
    const productId = Number(item.productId || 0)
    const matchQuantity = cartProductQuantities.value.get(productId) || qty
    const matchedPriceCents = amountToCents(resolveWholesalePriceAmount(
      item,
      item.priceAmount,
      matchQuantity,
      item.skuId,
      item.skuCode,
      qty,
    ))
    if (matchedPriceCents === null) return null
    return matchedPriceCents * qty
  }

  const checkoutItemPreview = (item: CartItem) => (
    previewItemsByKey.value.get(`${cartItemKey(item)}:${normalizeRegionCode(item.regionCode)}`)
    ?? previewItemsByKey.value.get(cartItemKey(item))
  )

  const checkoutItemOriginalCents = (item: CartItem) => {
    const previewItem = checkoutItemPreview(item)
    const previewOriginalCents = amountToCents(previewItem?.original_total_price)
    if (previewOriginalCents !== null) return previewOriginalCents
    return cartItemSubtotalCents(item)
  }

  const checkoutItemPayableCents = (item: CartItem) => {
    const previewItem = checkoutItemPreview(item)
    const previewPayableCents = amountToCents(previewItem?.total_price)
    if (previewPayableCents !== null) {
      const couponDiscountCents = amountToCents(previewItem?.coupon_discount_amount) || 0
      return Math.max(0, previewPayableCents - couponDiscountCents)
    }
    const wholesaleSubtotal = cartItemWholesaleSubtotalCents(item)
    const baseSubtotalCents = wholesaleSubtotal !== null ? wholesaleSubtotal : checkoutItemOriginalCents(item)
    if (baseSubtotalCents !== null && !isResellerTenant.value) {
      const qty = parseInteger(item.quantity) || 1
      const unitCents = Math.max(1, Math.round(baseSubtotalCents / Math.max(1, qty)))
      const cfg = parseRegionDiscountsConfig(item.regionDiscounts)
      const opt = findEnabledRegionDiscountOption(cfg, item.regionCode)
      const localPreview = computeRegionDiscountPreview({
        unitPrice: centsToAmount(unitCents),
        quantity: qty,
        option: opt,
      })
      if (localPreview?.hasDiscount) {
        return amountToCents(localPreview.payableTotal)
      }
    }
    return baseSubtotalCents
  }

  const pricePartsFromCents = (cents: number | null) => {
    if (cents === null) return { integer: '-', decimal: '' }
    const amount = centsToAmount(Math.max(0, cents))
    const [integer, decimal = ''] = amount.split('.')
    return {
      integer,
      decimal: decimal ? `.${decimal}` : '',
    }
  }

  const checkoutItemPriceParts = (item: CartItem) => pricePartsFromCents(checkoutItemPayableCents(item))

  const checkoutItemOriginalPriceParts = (item: CartItem) => pricePartsFromCents(checkoutItemOriginalCents(item))

  const checkoutItemHasPriceDiscount = (item: CartItem) => {
    const originalCents = checkoutItemOriginalCents(item)
    const payableCents = checkoutItemPayableCents(item)
    return originalCents !== null && payableCents !== null && originalCents > payableCents
  }

  const itemAvailableStock = (item: CartItem) => resolveCartItemAvailableStock(item)

  const itemMaxQuantity = (item: CartItem) => {
    const available = itemAvailableStock(item)
    const purchaseLimit = itemPurchaseLimit(item)
    if (available === null && purchaseLimit === null) return Number.MAX_SAFE_INTEGER
    if (available === null) return purchaseLimit || 0
    if (purchaseLimit === null) return Math.max(available, 0)
    return Math.max(Math.min(available, purchaseLimit), 0)
  }

  const itemStockExceeded = (item: CartItem) => {
    const qty = parseInteger(item.quantity)
    if (qty === null) return true
    return qty > itemMaxQuantity(item)
  }

  const itemMinNotMet = (item: CartItem) => {
    const qty = parseInteger(item.quantity)
    if (qty === null) return false
    return qty < itemPurchaseMin(item)
  }

  const itemStockHint = (item: CartItem) => {
    const available = itemAvailableStock(item)
    const purchaseLimit = itemPurchaseLimit(item)
    const maxQuantity = itemMaxQuantity(item)
    if (itemMinNotMet(item)) {
      return t('cart.minPurchaseNotMet', { count: itemPurchaseMin(item) })
    }
    if (available === null && purchaseLimit === null) return ''
    if (maxQuantity <= 0) return t('cart.stockOut')
    if (itemStockExceeded(item)) {
      if (purchaseLimit !== null && maxQuantity === purchaseLimit && (available === null || purchaseLimit < available)) {
        return t('cart.maxPurchaseExceeded', { count: purchaseLimit })
      }
      return t('cart.stockExceeded', { count: maxQuantity })
    }
    if (available === null) return ''
    if (available <= 0) return t('cart.stockOut')
    return t('cart.stockRemaining', { count: available })
  }

  return {
    // stores / helpers
    userAuthStore,
    getLocalizedText,
    formatPrice,
    getImageUrl,
    // mode / items
    isBuyNowMode,
    cartItems,
    totalItems,
    cartItemKey,
    checkoutItemImage,
    itemSkuDisplay,
    itemStockExceeded,
    itemStockHint,
    checkoutItemCurrency,
    checkoutItemPriceParts,
    checkoutItemOriginalPriceParts,
    checkoutItemHasPriceDiscount,
    // manual form
    manualFormProducts,
    hasPostPayManualFormProducts,
    manualFormData,
    submitAttempted,
    getManualFieldLabel,
    getManualFieldPlaceholder,
    manualFieldError,
    // coupon
    couponCode,
    isResellerTenant,
    // mode select / guest
    checkoutMode,
    guestEmail,
    guestPassword,
    guestEmailValid,
    guestPasswordValid,
    usingAutoGuestPassword,
    guestCaptchaEnabled,
    captchaProvider,
    guestCaptchaPayload,
    guestTurnstileToken,
    guestTurnstileSiteKey,
    guestImageCaptchaRef,
    guestTurnstileRef,
    handleGuestCaptchaConfigStale,
    // preview amounts
    hasPreview,
    previewCurrency,
    previewOriginal,
    previewCoupon,
    previewPromotion,
    previewWholesale,
    previewMemberDiscount,
    previewRegionDiscount,
    previewRegionCode,
    hasNonStackableRegionDiscount,
    previewTotal,
    previewLoading,
    couponRefreshing,
    previewStatusText,
    hasPositiveAmount,
    formatDiscountPrice,
    checkoutAlert,
    // wallet / balance
    showBalanceOption,
    walletLoading,
    walletBalance,
    useBalance,
    walletOnlyPayment,
    loadWalletBalance,
    expectedWalletPaidDisplay,
    expectedOnlinePayDisplay,
    expectedOnlinePayCents,
    // payment channels
    requiresOnlineChannel,
    paymentChannels,
    selectedChannelId,
    selectedPaymentMethod,
    isChannelDisabledForAmount,
    channelAmountLimitHint,
    handleSelectChannel,
    handleSelectPaymentOption,
    formatChannelFeeRate,
    formatChannelFixedFee,
    // submit
    submitting,
    paymentTarget,
    paymentNavigationFailed,
    retryPaymentNavigation,
    canSubmit,
    handleSubmit,
  }
}
