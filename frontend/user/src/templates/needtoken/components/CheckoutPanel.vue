<template>
  <div class="nt-checkout" :class="{ 'is-embedded': embedded }">
    <header v-if="!embedded" class="nt-checkout-head">
      <div><h1>{{ t('checkout.title') }}</h1><p>{{ t('checkout.subtitle') }}</p></div>
      <CheckoutSteps current-step="checkout" :step-keys="isBuyNowMode ? ['checkout', 'payment'] : ['cart', 'checkout', 'payment']" />
    </header>

    <section v-if="paymentTarget" class="nt-checkout-handoff" role="status" aria-live="polite" :aria-busy="submitting">
      <LoaderCircle v-if="submitting" :size="28" class="nt-checkout-spinner" aria-hidden="true" /><LockKeyhole v-else :size="28" aria-hidden="true" />
      <h2>{{ t('needtoken.purchaseFlow.orderCreated') }}</h2>
      <p>{{ t(paymentNavigationFailed ? 'needtoken.purchaseFlow.paymentRouteFailed' : 'needtoken.purchaseFlow.openingPayment') }}</p>
      <Button v-if="paymentNavigationFailed" type="button" class="nt-button-purchase" :disabled="submitting" @click="retryPaymentNavigation">{{ t('needtoken.purchaseFlow.continuePayment') }}<ArrowRight :size="16" aria-hidden="true" /></Button>
    </section>
    <EmptyState v-else-if="cartItems.length === 0" icon="cart" :title="t('checkout.empty')" :action-label="t('checkout.emptyAction')" action-to="/products" />

    <fieldset v-else class="nt-checkout-grid" :disabled="submitting" :aria-busy="submitting" :aria-label="t('checkout.submitTitle')">
      <section class="nt-checkout-detail" :aria-label="t('checkout.itemsTitle')">
        <h2 v-if="!embedded">{{ t('checkout.itemsTitle') }}</h2>
        <slot name="details" />
        <article v-for="item in embedded ? [] : cartItems" :key="cartItemKey(item)" class="nt-checkout-item" :class="{ 'is-warning': itemStockExceeded(item) }">
          <div class="nt-checkout-item-image"><SmartImage :src="checkoutItemImage(item)" :alt="getLocalizedText(item.title)" img-class="h-full w-full object-contain" /></div>
          <div class="nt-checkout-item-copy">
            <router-link :to="`/products/${item.slug}`">{{ getLocalizedText(item.title) }}</router-link>
            <p v-if="itemSkuDisplay(item)">{{ t('checkout.skuLabel') }}：{{ itemSkuDisplay(item) }}</p>
            <p>{{ t('checkout.quantityLabel') }}：{{ item.quantity }}</p>
            <p v-if="itemStockHint(item)" class="nt-checkout-stock">{{ itemStockHint(item) }}</p>
            <p class="nt-checkout-item-price">{{ checkoutItemPriceParts(item).integer }}{{ checkoutItemPriceParts(item).decimal }} <small>{{ checkoutItemCurrency }}</small></p>
          </div>
        </article>

        <div class="nt-checkout-manual">
          <CheckoutManualForm :manual-form-products="manualFormProducts" v-model="manualFormData" :submit-attempted="submitAttempted" :get-manual-field-label="getManualFieldLabel" :get-manual-field-placeholder="getManualFieldPlaceholder" :manual-field-error="manualFieldError" />
        </div>

        <details v-if="!embedded" class="nt-checkout-guidance-collapsible">
          <summary><span><ShieldCheck :size="15" aria-hidden="true" />{{ t('needtoken.purchaseServices.beforeOrder') }}</span><ChevronRight :size="15" aria-hidden="true" /></summary>
          <div class="nt-checkout-guidance">
            <p>{{ t('needtoken.purchaseServices.orderHint') }}</p>
            <div class="nt-checkout-guidance-links">
              <router-link to="/notice">{{ t('needtoken.purchaseServices.notices') }}<ArrowUpRight :size="13" aria-hidden="true" /></router-link>
              <router-link to="/terms">{{ t('footer.terms') }}<ArrowUpRight :size="13" aria-hidden="true" /></router-link>
            </div>
          </div>
        </details>
      </section>

      <aside class="nt-checkout-order" :aria-label="t('checkout.submitTitle')">
        <div class="nt-checkout-total" :class="{ 'is-refreshing': previewLoading || couponRefreshing }" :aria-busy="previewLoading || couponRefreshing">
          <h2>{{ t('checkout.previewTotal') }}</h2>
          <p>{{ formatPrice(previewTotal, previewCurrency) }}</p>
        </div>

        <dl class="nt-checkout-breakdown">
          <div class="nt-breakdown-summary">
            <dt>{{ t('cart.itemsCount') }} {{ totalItems }}</dt>
            <dd>{{ t('checkout.previewOriginal') }} {{ formatPrice(previewOriginal, previewCurrency) }}</dd>
          </div>
          <template v-if="!isResellerTenant">
            <div v-if="Number(previewCoupon) > 0" class="is-discount"><dt>{{ t('checkout.previewCoupon') }}</dt><dd>{{ formatDiscountPrice(previewCoupon, previewCurrency) }}</dd></div>
            <div v-if="Number(previewPromotion) > 0" class="is-discount"><dt>{{ t('checkout.previewPromotion') }}</dt><dd>{{ formatDiscountPrice(previewPromotion, previewCurrency) }}</dd></div>
            <div v-if="Number(previewWholesale) > 0" class="is-discount"><dt>{{ t('checkout.previewWholesale') }}</dt><dd>{{ formatDiscountPrice(previewWholesale, previewCurrency) }}</dd></div>
            <div v-if="Number(previewRegionDiscount) > 0" class="is-discount"><dt>{{ t('checkout.previewRegionDiscount') }}</dt><dd>{{ formatDiscountPrice(previewRegionDiscount, previewCurrency) }}</dd></div>
          </template>
          <div v-if="Number(previewMemberDiscount) > 0" class="is-discount"><dt>{{ t('checkout.previewMemberDiscount') }}</dt><dd>-{{ formatPrice(previewMemberDiscount, previewCurrency) }}</dd></div>
        </dl>

        <p v-if="previewLoading || couponRefreshing" class="nt-checkout-status" role="status">{{ previewStatusText }}</p>
        <ApiAccountLinkBanner v-if="userAuthStore.isAuthenticated && !isResellerTenant" class="mb-3" next-path="/checkout" compact only-when-action-needed />
        <Alert v-if="checkoutAlert" class="nt-checkout-alert" :variant="pageAlertVariant(checkoutAlert.level)"><AlertDescription>{{ checkoutAlert.message }}</AlertDescription></Alert>

        <section class="nt-checkout-payment" :aria-label="t('checkout.paymentMethod')">
          <div class="nt-checkout-section-head">
            <h3>{{ t('checkout.paymentMethod') }}</h3>
          </div>

          <div v-if="showNeedtokenBalanceOption" class="nt-checkout-wallet">
            <div class="nt-checkout-wallet-row">
              <label><input v-model="useBalance" type="checkbox" :disabled="walletOnlyPayment" /><span>{{ t('payment.useBalance') }}</span></label>
              <strong>{{ walletLoading ? t('common.loading') : formatPrice(walletBalance, previewCurrency) }}</strong>
            </div>
            <div v-if="walletOnlyPayment || useBalance" class="nt-checkout-wallet-meta">
              <span v-if="walletOnlyPayment">{{ t('payment.walletOnlyHint') }}</span>
              <span v-if="useBalance">{{ t('payment.walletDeductLabel') }}：{{ expectedWalletPaidDisplay }}</span>
              <span v-if="useBalance && !walletOnlyPayment">{{ t('payment.onlinePayLabel') }}：{{ expectedOnlinePayDisplay }}</span>
              <span v-if="walletOnlyPayment && expectedOnlinePayCents > 0" class="is-warn">{{ t('payment.walletInsufficientHint') }}</span>
            </div>
          </div>

          <div v-if="!walletOnlyPayment && requiresOnlineChannel && paymentChannels.length" class="nt-checkout-channels">
            <button
              v-for="channel in paymentChannels"
              :key="channel.id"
              type="button"
              :disabled="isChannelDisabledForAmount(channel)"
              :aria-pressed="selectedChannelId === channel.id && !isChannelDisabledForAmount(channel)"
              :title="isChannelDisabledForAmount(channel) ? channelAmountLimitHint(channel) : ''"
              :class="{ selected: selectedChannelId === channel.id && !isChannelDisabledForAmount(channel) }"
              @click="handleSelectChannel(channel)"
            >
              <span class="nt-checkout-channel-name">
                <img v-if="channel.icon" :src="getImageUrl(channel.icon)" alt="" />
                <span>{{ channel.name }}</span>
                <Check v-if="selectedChannelId === channel.id && !isChannelDisabledForAmount(channel)" :size="14" class="nt-checkout-channel-check" aria-hidden="true" />
              </span>
              <small v-if="channel.fee_policy === 'customer_surcharge'">{{ t('payment.feeLabel') }} {{ formatChannelFeeRate(channel) }} · {{ t('payment.fixedFeeLabel') }} {{ formatChannelFixedFee(channel) }}</small>
              <small v-if="isChannelDisabledForAmount(channel)">{{ channelAmountLimitHint(channel) }}</small>
            </button>
          </div>
          <p v-else-if="!walletOnlyPayment && requiresOnlineChannel" class="nt-checkout-status">{{ t('checkout.noPaymentChannels') }}</p>
          <p v-if="!requiresOnlineChannel" class="nt-checkout-status is-covered">{{ t('checkout.walletCoversAll') }}</p>
        </section>

        <section v-if="!userAuthStore.isAuthenticated" class="nt-checkout-guest" :aria-label="t('checkout.modeTitle')">
          <div class="nt-checkout-guest-head">
            <h3>{{ t('checkout.modeTitle') }}</h3>
            <div class="nt-checkout-modes">
              <button type="button" class="nt-mode-pill" :class="{ active: checkoutMode === 'guest' }" :aria-pressed="checkoutMode === 'guest'" @click="checkoutMode = 'guest'">{{ t('checkout.guestPurchase') }}</button>
              <router-link :to="memberLoginTarget" class="nt-mode-pill">{{ t('checkout.memberPurchase') }}</router-link>
            </div>
          </div>
          <div v-if="checkoutMode === 'guest'" class="nt-checkout-guest-fields">
            <label for="nt-checkout-email">
              <span>{{ t('checkout.guestEmailPlaceholder') }}</span>
              <Input id="nt-checkout-email" v-model="guestEmail" type="email" autocomplete="email" :aria-invalid="!!guestEmail && !guestEmailValid" :placeholder="t('checkout.guestEmailPlaceholder')" />
            </label>
            <label for="nt-checkout-password">
              <span>{{ t('checkout.guestPasswordPlaceholder') }}</span>
              <Input id="nt-checkout-password" v-model="guestPassword" type="password" autocomplete="new-password" :placeholder="t('checkout.guestPasswordPlaceholder')" />
            </label>
            <p v-if="guestEmail && !guestEmailValid" class="nt-checkout-field-error" role="alert">{{ t('error.email_invalid') }}</p>
          </div>
          <div v-if="checkoutMode === 'guest' && guestCaptchaEnabled" class="nt-checkout-captcha">
            <p>{{ t('auth.common.captchaLabel') }}</p>
            <ImageCaptcha v-if="captchaProvider === 'image'" ref="guestImageCaptchaRef" v-model="guestCaptchaPayload" :disabled="submitting" @config-stale="handleGuestCaptchaConfigStale" />
            <TurnstileCaptcha v-else-if="captchaProvider === 'turnstile'" ref="guestTurnstileRef" v-model="guestTurnstileToken" :site-key="guestTurnstileSiteKey" />
          </div>
        </section>

        <p v-if="hasPostPayManualFormProducts" class="nt-checkout-postpay-hint mt-2.5" data-postpay-manual-form-hint>
          <LockKeyhole :size="13" aria-hidden="true" />
          <span>{{ t('checkout.postPayManualFormHint') }}</span>
        </p>

        <details v-if="voucherUi.visible" class="nt-checkout-vouchers" data-checkout-vouchers>
          <summary>
            <span class="nt-vouchers-summary-left">
              <TicketPercent :size="14" aria-hidden="true" />
              <span>{{ t(voucherUi.summaryKey) }}</span>
            </span>
            <span class="nt-vouchers-summary-right">
              <span v-if="voucherAppliedBadge" class="nt-vouchers-badge">{{ voucherAppliedBadge }}</span>
              <ChevronRight :size="15" class="nt-vouchers-chevron" aria-hidden="true" />
            </span>
          </summary>

          <div class="nt-checkout-vouchers-body">
            <div v-if="voucherUi.allowGiftCard" class="nt-voucher-tabs" role="tablist" :aria-label="t('needtoken.checkoutVouchers.tabsLabel')">
              <button
                type="button"
                role="tab"
                data-voucher-tab="coupon"
                :aria-selected="voucherTab === 'coupon'"
                :class="{ active: voucherTab === 'coupon' }"
                @click="voucherTab = 'coupon'"
              >
                <TicketPercent :size="13" aria-hidden="true" />{{ t('needtoken.checkoutVouchers.tabCoupon') }}
              </button>
              <button
                type="button"
                role="tab"
                data-voucher-tab="giftcard"
                :aria-selected="voucherTab === 'giftcard'"
                :class="{ active: voucherTab === 'giftcard' }"
                @click="voucherTab = 'giftcard'"
              >
                <Gift :size="13" aria-hidden="true" />{{ t('needtoken.checkoutVouchers.tabGiftCard') }}
              </button>
            </div>

            <div v-if="voucherTab === 'coupon' || !voucherUi.allowGiftCard" class="nt-voucher-panel" role="tabpanel" data-voucher-panel="coupon">
              <div class="nt-coupon-row">
                <Input
                  v-model="couponDraft"
                  type="text"
                  :placeholder="t('checkout.couponPlaceholder')"
                  :aria-label="t('checkout.couponTitle')"
                  @keydown.enter.prevent="applyCouponDraft"
                />
                <Button type="button" size="sm" variant="secondary" :disabled="couponRefreshing || !couponDraft.trim()" @click="applyCouponDraft">
                  {{ t('needtoken.checkoutVouchers.applyAction') }}
                </Button>
                <Button v-if="couponCode.trim()" type="button" size="sm" variant="ghost" @click="clearCoupon">
                  {{ t('needtoken.checkoutVouchers.clearAction') }}
                </Button>
              </div>
            </div>

            <div v-else class="nt-voucher-panel nt-checkout-giftcard" role="tabpanel" data-voucher-panel="giftcard">
              <p class="nt-giftcard-hint">{{ t('needtoken.checkoutGiftCard.hint') }}</p>
              <div class="nt-checkout-giftcard-row">
                <Input
                  v-model="giftCardCode"
                  type="text"
                  maxlength="80"
                  autocomplete="off"
                  :disabled="giftCardBusy"
                  :placeholder="t('needtoken.checkoutGiftCard.placeholder')"
                  :aria-label="t('needtoken.checkoutGiftCard.title')"
                  class="nt-checkout-giftcard-input"
                  @keydown.enter.prevent="handleRedeemGiftCard"
                />
              </div>
              <div v-if="giftCardCaptchaEnabled && normalizedGiftCardCode" class="nt-checkout-captcha">
                <p>{{ t('auth.common.captchaLabel') }}</p>
                <ImageCaptcha
                  v-if="captchaProvider === 'image'"
                  ref="giftCardImageCaptchaRef"
                  v-model="giftCardCaptchaPayload"
                  :disabled="giftCardBusy"
                  @config-stale="handleGiftCardCaptchaConfigStale"
                />
                <TurnstileCaptcha
                  v-else-if="captchaProvider === 'turnstile'"
                  ref="giftCardTurnstileRef"
                  v-model="giftCardTurnstileToken"
                  :site-key="giftCardTurnstileSiteKey"
                />
              </div>
              <div class="nt-checkout-giftcard-actions">
                <Button
                  type="button"
                  variant="secondary"
                  size="sm"
                  :disabled="giftCardBusy || !normalizedGiftCardCode"
                  @click="handlePreviewGiftCard"
                >
                  {{ giftCardPreviewing ? t('common.loading') : t('needtoken.checkoutGiftCard.previewAction') }}
                </Button>
                <Button
                  type="button"
                  size="sm"
                  :disabled="giftCardBusy || !normalizedGiftCardCode"
                  @click="handleRedeemGiftCard"
                >
                  {{ giftCardRedeeming ? t('needtoken.checkoutGiftCard.redeeming') : t('needtoken.checkoutGiftCard.redeemAction') }}
                </Button>
              </div>
              <p v-if="giftCardPreview" class="nt-checkout-giftcard-msg is-info" role="status">
                {{ t('needtoken.checkoutGiftCard.previewResult', { amount: formatPrice(giftCardPreview.amount, giftCardPreview.currency || previewCurrency), name: giftCardPreview.name || giftCardPreview.code }) }}
              </p>
              <p v-if="giftCardSuccess" class="nt-checkout-giftcard-msg is-success" role="status">{{ giftCardSuccess }}</p>
              <p v-if="giftCardError" class="nt-checkout-giftcard-msg is-error" role="alert">{{ giftCardError }}</p>
            </div>
          </div>
        </details>

        <InvoiceRequestEditor v-if="active" :email="guestEmail || userAuthStore.user?.email" :disabled="submitting" />

        <Button size="lg" class="nt-button-purchase nt-checkout-submit w-full" data-checkout-submit :disabled="!canSubmit" :aria-busy="submitting" @click="handleSubmit">
          {{ submitting ? t('checkout.submitting') : t('needtoken.purchaseCompact.payNow') }}
          <LoaderCircle v-if="submitting" :size="17" class="nt-checkout-spinner" aria-hidden="true" />
          <ArrowRight v-else :size="17" aria-hidden="true" />
        </Button>
        <p class="nt-checkout-secure"><LockKeyhole :size="12" aria-hidden="true" />{{ t('needtoken.purchaseCompact.securePaymentHint') }}</p>
      </aside>
    </fieldset>

    <Teleport to="body">
      <div v-if="!paymentTarget && cartItems.length > 0 && active" class="nt-checkout-mobile-bar" data-checkout-mobile-bar :aria-label="t('checkout.submitTitle')">
        <div class="nt-checkout-mobile-info">
          <strong>{{ formatPrice(previewTotal, previewCurrency) }}</strong>
          <span>{{ voucherAppliedBadge || `${t('cart.itemsCount')} ${totalItems}` }}</span>
        </div>
        <button type="button" class="nt-checkout-mobile-action nt-button-purchase" :disabled="!canSubmit" :aria-busy="submitting" @click="handleSubmit">
          {{ submitting ? t('checkout.submitting') : t('needtoken.purchaseCompact.payNow') }}
          <LoaderCircle v-if="submitting" :size="15" class="nt-checkout-spinner" aria-hidden="true" />
          <ArrowRight v-else :size="15" aria-hidden="true" />
        </button>
      </div>
    </Teleport>
  </div>
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { onBeforeRouteLeave, onBeforeRouteUpdate, useRoute } from 'vue-router'
import { useI18n } from 'vue-i18n'
import { ArrowRight, ArrowUpRight, Check, ChevronRight, Gift, LoaderCircle, LockKeyhole, ShieldCheck, TicketPercent } from 'lucide-vue-next'
import { giftCardAPI, type CaptchaPayload, type GiftCardPreviewResult, type GiftCardRedeemResult } from '../../../api'
import { pageAlertVariant } from '../../../utils/alerts'
import ImageCaptcha from '../../../components/captcha/ImageCaptcha.vue'
import TurnstileCaptcha from '../../../components/captcha/TurnstileCaptcha.vue'
import CheckoutManualForm from '../../../components/checkout/CheckoutManualForm.vue'
import EmptyState from '../../../components/EmptyState.vue'
import SmartImage from '../../../components/SmartImage.vue'
import CheckoutSteps from '../../../components/checkout/CheckoutSteps.vue'
import { Input } from '@/components/ui/input'
import { Button } from '@/components/ui/button'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { useCheckout } from '../../../composables/useCheckout'
import { useAppStore } from '../../../stores/app'
import { useUserProfileStore } from '../../../stores/userProfile'
import { shouldShowCheckoutWalletBox } from '../lib/walletVisibility'
import {
  normalizeCheckoutVoucherTab,
  resolveCheckoutVoucherUiState,
  type CheckoutVoucherTab,
} from '../lib/purchaseFlowPresentation'
import InvoiceRequestEditor from './InvoiceRequestEditor.vue'
import ApiAccountLinkBanner from './ApiAccountLinkBanner.vue'

const props = withDefaults(defineProps<{ embedded?: boolean; active?: boolean }>(), { embedded: false, active: true })
const emit = defineEmits<{ pendingChange: [pending: boolean]; orderCreated: [created: boolean] }>()
const route = useRoute()
const { t } = useI18n()
const appStore = useAppStore()
const userProfileStore = useUserProfileStore()
const memberLoginTarget = computed(() => ({ path: '/auth/login', query: { redirect: route.fullPath } }))
const {
  userAuthStore, getLocalizedText, formatPrice, getImageUrl,
  isBuyNowMode, cartItems, totalItems, cartItemKey, checkoutItemImage, itemSkuDisplay,
  itemStockExceeded, itemStockHint,
  checkoutItemCurrency, checkoutItemPriceParts,
  manualFormProducts, hasPostPayManualFormProducts, manualFormData, submitAttempted, getManualFieldLabel, getManualFieldPlaceholder, manualFieldError,
  couponCode, isResellerTenant,
  checkoutMode, guestEmail, guestPassword, guestEmailValid,
  guestCaptchaEnabled, captchaProvider, guestCaptchaPayload, guestTurnstileToken, guestTurnstileSiteKey,
  guestImageCaptchaRef, guestTurnstileRef, handleGuestCaptchaConfigStale,
  previewCurrency, previewOriginal, previewCoupon, previewPromotion, previewWholesale, previewMemberDiscount, previewRegionDiscount, previewTotal,
  previewLoading, couponRefreshing, previewStatusText, formatDiscountPrice, checkoutAlert,
  showBalanceOption, walletLoading, walletBalance, useBalance, walletOnlyPayment, loadWalletBalance,
  expectedWalletPaidDisplay, expectedOnlinePayDisplay, expectedOnlinePayCents,
  requiresOnlineChannel, paymentChannels, selectedChannelId, isChannelDisabledForAmount, channelAmountLimitHint,
  handleSelectChannel, formatChannelFeeRate, formatChannelFixedFee,
  submitting, paymentTarget, paymentNavigationFailed, retryPaymentNavigation, canSubmit, handleSubmit,
} = useCheckout({ source: props.embedded ? 'buynow' : undefined })

const showNeedtokenBalanceOption = computed(() => showBalanceOption.value && shouldShowCheckoutWalletBox(appStore.config, walletBalance.value))

const voucherUi = computed(() => resolveCheckoutVoucherUiState({
  isAuthenticated: userAuthStore.isAuthenticated,
  isResellerTenant: isResellerTenant.value,
  showBalanceOption: showBalanceOption.value,
  hasAppliedCoupon: Boolean(couponCode.value.trim()),
}))
const voucherTab = ref<CheckoutVoucherTab>('coupon')
watch(() => voucherUi.value.allowGiftCard, (allowed) => {
  voucherTab.value = normalizeCheckoutVoucherTab(voucherTab.value, allowed)
}, { immediate: true })

const couponDraft = ref(couponCode.value)
watch(couponCode, (next) => {
  if (next !== couponDraft.value) couponDraft.value = next
})
const applyCouponDraft = () => {
  couponCode.value = couponDraft.value.trim()
}
const clearCoupon = () => {
  couponDraft.value = ''
  couponCode.value = ''
}
const voucherAppliedBadge = computed(() => {
  if (Number(previewCoupon.value) > 0) {
    return t('needtoken.checkoutVouchers.savedBadge', { amount: formatPrice(previewCoupon.value, previewCurrency.value) })
  }
  if (couponCode.value.trim()) {
    return t('needtoken.checkoutVouchers.appliedBadge')
  }
  return ''
})

const giftCardCode = ref('')
const normalizedGiftCardCode = computed(() => giftCardCode.value.trim().toUpperCase())
const giftCardPreviewing = ref(false)
const giftCardRedeeming = ref(false)
const giftCardBusy = computed(() => giftCardPreviewing.value || giftCardRedeeming.value)
const giftCardPreview = ref<GiftCardPreviewResult | null>(null)
const giftCardSuccess = ref('')
const giftCardError = ref('')
const giftCardCaptchaPayload = ref<CaptchaPayload>({})
const giftCardTurnstileToken = ref('')
const giftCardImageCaptchaRef = ref<InstanceType<typeof ImageCaptcha> | null>(null)
const giftCardTurnstileRef = ref<InstanceType<typeof TurnstileCaptcha> | null>(null)

const giftCardCaptchaEnabled = computed(() => {
  const cfg = appStore.config?.captcha
  return Boolean(cfg?.scenes?.gift_card_redeem && String(cfg?.provider || 'none') !== 'none')
})
const giftCardTurnstileSiteKey = computed(() => String(appStore.config?.captcha?.turnstile?.site_key || ''))

watch(normalizedGiftCardCode, () => {
  giftCardPreview.value = null
  giftCardError.value = ''
})

const handleGiftCardCaptchaConfigStale = async () => {
  await appStore.loadConfig(true)
  giftCardCaptchaPayload.value = {}
  giftCardTurnstileToken.value = ''
}

const getGiftCardCaptchaPayload = (): CaptchaPayload | undefined => {
  if (!giftCardCaptchaEnabled.value) return undefined
  if (captchaProvider.value === 'image') {
    return {
      captcha_id: giftCardCaptchaPayload.value.captcha_id || '',
      captcha_code: giftCardCaptchaPayload.value.captcha_code || '',
    }
  }
  if (captchaProvider.value === 'turnstile') {
    return giftCardTurnstileRef.value?.getPayload() ?? {
      turnstile_token: giftCardTurnstileToken.value || '',
    }
  }
  return undefined
}

const isGiftCardCaptchaReady = () => {
  if (!giftCardCaptchaEnabled.value) return true
  if (captchaProvider.value === 'image') {
    return Boolean(giftCardCaptchaPayload.value.captcha_id && giftCardCaptchaPayload.value.captcha_code)
  }
  if (captchaProvider.value === 'turnstile') {
    return Boolean(giftCardTurnstileRef.value?.hasPayload() ?? giftCardTurnstileToken.value)
  }
  return false
}

const handlePreviewGiftCard = async () => {
  const code = normalizedGiftCardCode.value
  if (!voucherUi.value.allowGiftCard || !code || giftCardBusy.value) return
  giftCardPreviewing.value = true
  giftCardPreview.value = null
  giftCardError.value = ''
  giftCardSuccess.value = ''
  try {
    const response = await giftCardAPI.preview(code)
    giftCardPreview.value = (response.data?.data || null) as GiftCardPreviewResult | null
  } catch (err: any) {
    giftCardError.value = err?.message || t('needtoken.checkoutGiftCard.previewFailed')
  } finally {
    giftCardPreviewing.value = false
  }
}

const handleRedeemGiftCard = async () => {
  const code = normalizedGiftCardCode.value
  if (!voucherUi.value.allowGiftCard || !code || giftCardBusy.value) return
  giftCardError.value = ''
  giftCardSuccess.value = ''
  if (!isGiftCardCaptchaReady()) {
    giftCardError.value = t('auth.common.captchaRequired')
    return
  }
  giftCardRedeeming.value = true
  try {
    const response = await giftCardAPI.redeem({
      code,
      captcha_payload: getGiftCardCaptchaPayload(),
    })
    const payload = (response.data?.data || {}) as Partial<GiftCardRedeemResult>
    await loadWalletBalance()
    if (payload.wallet) {
      userProfileStore.syncWalletAccount({
        balance: String(payload.wallet.balance ?? walletBalance.value),
        currency: String(payload.gift_card?.currency || previewCurrency.value || appStore.config?.currency || 'CNY'),
      })
    } else {
      void userProfileStore.loadWalletAccount()
    }
    if (showBalanceOption.value) {
      useBalance.value = true
    }
    const creditedAmount = String(payload.wallet_delta || payload.gift_card?.amount || '')
    const creditedCurrency = String(payload.gift_card?.currency || previewCurrency.value || appStore.config?.currency || 'CNY')
    giftCardSuccess.value = t('needtoken.checkoutGiftCard.redeemSuccess', {
      amount: formatPrice(creditedAmount, creditedCurrency),
    })
    giftCardCode.value = ''
    giftCardPreview.value = null
    giftCardCaptchaPayload.value = {}
    giftCardTurnstileToken.value = ''
    giftCardImageCaptchaRef.value?.refresh()
    giftCardTurnstileRef.value?.reset()
  } catch (err: any) {
    giftCardError.value = err?.message || t('personalCenter.giftCard.errors.redeemFailed')
    if (captchaProvider.value === 'image') {
      giftCardImageCaptchaRef.value?.refresh()
    }
    if (captchaProvider.value === 'turnstile') {
      giftCardTurnstileRef.value?.reset()
      giftCardTurnstileToken.value = ''
    }
  } finally {
    giftCardRedeeming.value = false
  }
}

watch(submitting, value => emit('pendingChange', value), { immediate: true, flush: 'sync' })
watch(paymentTarget, value => emit('orderCreated', !!value), { immediate: true, flush: 'sync' })
onBeforeRouteUpdate(() => !props.embedded || (!submitting.value && !paymentTarget.value))
onBeforeRouteLeave(to => !props.embedded || !submitting.value || to.path === '/pay')

void guestImageCaptchaRef
void guestTurnstileRef
void giftCardImageCaptchaRef
void giftCardTurnstileRef
</script>

<style scoped>
.nt-checkout-handoff { display: flex; flex-direction: column; align-items: center; justify-content: center; gap: 16px; min-height: 280px; padding: 32px 24px; border: 1px solid var(--ui-border); border-radius: 18px; background: var(--ui-bg-elevated); text-align: center; }
.nt-checkout-handoff > svg { color: var(--ui-accent); }
.nt-checkout-handoff h2 { font-size: 22px; font-weight: 600; }
.nt-checkout-handoff > p { max-width: 52ch; color: var(--ui-text-secondary); font-size: 13.5px; line-height: 1.7; }

.nt-checkout { width: min(1200px, 100%); margin: 0 auto; padding: 20px 24px 48px; animation: checkout-in var(--nt-motion-enter, 180ms) var(--nt-motion-ease, ease-out); }
.nt-checkout.is-embedded { width: 100%; padding: 0; }
.nt-checkout-head { display: flex; align-items: center; justify-content: space-between; gap: 20px; margin-bottom: 18px; }
.nt-checkout-head h1 { font-size: 24px; font-weight: 600; line-height: 1.25; }
.nt-checkout-head p { margin-top: 4px; color: var(--ui-text-secondary); font-size: 13px; line-height: 1.5; }

.nt-checkout-grid { display: grid; min-width: 0; margin: 0; padding: 0; border: 0; grid-template-columns: minmax(0, 1fr) minmax(350px, 420px); gap: 20px; align-items: start; }
.nt-checkout-detail, .nt-checkout-order { min-width: 0; padding: 18px 20px; border: 1px solid var(--ui-border); border-radius: 18px; background: var(--ui-bg-elevated); box-shadow: var(--nt-card-shadow); }
.nt-checkout-order { position: sticky; top: 76px; }
.nt-checkout-detail h2 { font-size: 16px; font-weight: 600; }
.nt-checkout-order h3 { font-size: 13px; font-weight: 600; color: var(--ui-text-primary); }

.nt-checkout-item { display: flex; align-items: flex-start; gap: 14px; padding: 14px 0; border-bottom: 1px solid var(--ui-border); }
.nt-checkout-item-image { width: 60px; height: 60px; flex: none; overflow: hidden; border-radius: 10px; background: var(--ui-bg-soft); }
.nt-checkout-item-copy { min-width: 0; flex: 1; }
.nt-checkout-item a { font-size: 15px; font-weight: 600; line-height: 1.4; overflow-wrap: anywhere; transition: color var(--nt-motion-fast, 120ms) var(--nt-motion-ease, ease-out); }
.nt-checkout-item a:hover { color: var(--ui-accent); }
.nt-checkout-item p { margin-top: 4px; color: var(--ui-text-secondary); font-size: 12.5px; line-height: 1.5; overflow-wrap: anywhere; }
.nt-checkout-item.is-warning .nt-checkout-stock { color: var(--nt-warning-ink); }
.nt-checkout-item .nt-checkout-item-price { margin-top: 6px; color: var(--ui-text-primary); font-size: 18px; font-weight: 600; font-variant-numeric: tabular-nums; }
.nt-checkout-item-price small { color: var(--ui-text-muted); font-size: 11.5px; font-weight: 400; }
.nt-checkout-manual:has(> *) { margin-top: 14px; }

.nt-checkout-guidance-collapsible { margin-top: 14px; border: 1px solid var(--ui-border); border-radius: 12px; background: var(--ui-bg-soft); overflow: hidden; }
.nt-checkout-guidance-collapsible > summary { display: flex; align-items: center; justify-content: space-between; gap: 10px; min-height: 40px; padding: 8px 12px; cursor: pointer; list-style: none; font-size: 13px; font-weight: 500; color: var(--ui-text-secondary); }
.nt-checkout-guidance-collapsible > summary::-webkit-details-marker { display: none; }
.nt-checkout-guidance-collapsible > summary > span { display: inline-flex; align-items: center; gap: 6px; }
.nt-checkout-guidance-collapsible > summary > svg { transition: transform 240ms var(--nt-ease-spring); }
.nt-checkout-guidance-collapsible[open] > summary { border-bottom: 1px solid var(--ui-border); color: var(--ui-text-primary); }
.nt-checkout-guidance-collapsible[open] > summary > svg { transform: rotate(90deg); }
.nt-checkout-guidance { padding: 12px; background: var(--ui-bg-elevated); }
.nt-checkout-guidance p { color: var(--ui-text-secondary); font-size: 12.5px; line-height: 1.65; }
.nt-checkout-guidance-links { display: flex; flex-wrap: wrap; gap: 8px 18px; margin-top: 8px; }
.nt-checkout-guidance-links a { display: inline-flex; align-items: center; gap: 4px; color: var(--ui-accent); font-size: 12px; }
.nt-checkout-guidance-links a:hover { text-decoration: underline; text-underline-offset: 4px; }

/* 应付总额 + 紧凑明细 */
.nt-checkout-total { display: flex; align-items: baseline; justify-content: space-between; gap: 12px; }
.nt-checkout-total h2 { color: var(--ui-text-secondary); font-size: 13px; font-weight: 500; }
.nt-checkout-total > p { font-size: clamp(24px, 2.2vw, 30px); line-height: 1.15; font-weight: 650; font-variant-numeric: tabular-nums; overflow-wrap: anywhere; transition: opacity var(--nt-motion-fast, 120ms) var(--nt-motion-ease, ease-out); }
.nt-checkout-total.is-refreshing > p { opacity: .55; }
.nt-checkout-breakdown { display: grid; gap: 5px; margin: 10px 0 12px; padding-bottom: 10px; border-bottom: 1px solid var(--ui-border); font-size: 12px; color: var(--ui-text-secondary); }
.nt-checkout-breakdown div { display: flex; justify-content: space-between; gap: 12px; }
.nt-checkout-breakdown dt { min-width: 0; }
.nt-checkout-breakdown dd { flex: none; color: var(--ui-text-primary); text-align: right; font-variant-numeric: tabular-nums; }
.nt-checkout-breakdown .nt-breakdown-summary dd { color: var(--ui-text-secondary); }
.nt-checkout-breakdown .is-discount dd { color: var(--ui-accent); font-weight: 500; }
.nt-checkout-alert { margin-bottom: 10px; padding: 8px 12px; font-size: 12px; }

/* 支付方式区（2 列紧凑网格） */
.nt-checkout-section-head { display: flex; align-items: center; justify-content: space-between; gap: 8px; }
.nt-checkout-wallet { display: grid; gap: 6px; margin-top: 8px; padding: 10px 12px; border: 1px solid var(--ui-border); border-radius: 10px; background: var(--ui-bg-soft); font-size: 12.5px; }
.nt-checkout-wallet-row { display: flex; align-items: center; justify-content: space-between; gap: 10px; }
.nt-checkout-wallet-row label { display: inline-flex; align-items: center; gap: 7px; min-height: 24px; cursor: pointer; font-weight: 500; color: var(--ui-text-primary); }
.nt-checkout-wallet-row input { accent-color: var(--ui-accent); width: 15px; height: 15px; }
.nt-checkout-wallet-row strong { font-weight: 600; font-variant-numeric: tabular-nums; color: var(--ui-text-primary); }
.nt-checkout-wallet-meta { display: flex; flex-wrap: wrap; gap: 4px 12px; color: var(--ui-text-muted); font-size: 11.5px; line-height: 1.5; }
.nt-checkout-wallet-meta .is-warn { color: var(--nt-warning-ink); }

.nt-checkout-channels { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 8px; margin-top: 8px; }
.nt-checkout-channels button { display: grid; align-content: center; gap: 3px; min-width: 0; min-height: 44px; padding: 8px 10px; border: 1px solid var(--ui-border); border-radius: 10px; background: transparent; text-align: left; font-size: 12.5px; font-weight: 500; transition: border-color var(--nt-motion-enter, 180ms) var(--nt-motion-ease), background-color var(--nt-motion-enter, 180ms) var(--nt-motion-ease), color var(--nt-motion-fast, 120ms) var(--nt-motion-ease), box-shadow var(--nt-motion-enter, 180ms) var(--nt-motion-ease), transform var(--nt-duration-rebound, 480ms) var(--nt-ease-spring); }
.nt-checkout-channel-name { display: flex; align-items: center; gap: 7px; }
.nt-checkout-channel-name > span { min-width: 0; overflow-wrap: anywhere; }
@media (hover: hover) {
  .nt-checkout-channels button:hover:not(:disabled):not(.selected) { border-color: var(--ui-border-strong); background: var(--ui-bg-soft); transform: translateY(-1px); }
}
.nt-checkout-channels button.selected { border-color: var(--ui-accent); background: var(--ui-accent-soft); box-shadow: 0 0 0 1px var(--nt-accent-border); }
.nt-checkout-channels button:active:not(:disabled) { transform: scale(0.98); transition-duration: var(--nt-duration-press, 80ms); }
.nt-checkout-channels button:disabled { color: var(--ui-text-muted); background: var(--ui-bg-soft); opacity: .6; cursor: not-allowed; }
.nt-checkout-channel-check { margin-left: auto; color: var(--ui-accent); flex: none; animation: nt-checkout-check-pop 240ms var(--nt-ease-spring) backwards; }
@keyframes nt-checkout-check-pop { from { opacity: 0; transform: scale(0.5); } to { opacity: 1; transform: scale(1); } }
.nt-checkout-channels img { width: 20px; height: 20px; object-fit: contain; flex: none; }
.nt-checkout-channels small { color: var(--ui-text-muted); font-size: 11px; line-height: 1.4; }
.nt-checkout-status { margin: 8px 0; color: var(--ui-text-muted); font-size: 12px; line-height: 1.5; }
.nt-checkout-status.is-covered { color: var(--ui-accent); font-weight: 500; }

/* 游客态紧凑双列 */
.nt-checkout-guest { display: grid; gap: 8px; margin-top: 12px; padding-top: 12px; border-top: 1px solid var(--ui-border); font-size: 12.5px; }
.nt-checkout-guest-head { display: flex; align-items: center; justify-content: space-between; gap: 8px; flex-wrap: wrap; }
.nt-checkout-modes { display: inline-flex; gap: 4px; padding: 2px; border: 1px solid var(--ui-border); border-radius: 9px; background: var(--ui-bg-soft); }
.nt-mode-pill { display: inline-flex; align-items: center; justify-content: center; min-height: 28px; padding: 0 10px; border-radius: 7px; font-size: 11.5px; font-weight: 500; color: var(--ui-text-secondary); white-space: nowrap; transition: background-color var(--nt-motion-fast, 120ms) var(--nt-motion-ease), color var(--nt-motion-fast, 120ms) var(--nt-motion-ease); }
.nt-mode-pill:hover { color: var(--ui-text-primary); }
.nt-mode-pill.active { background: var(--ui-bg-elevated); color: var(--ui-text-primary); font-weight: 600; box-shadow: 0 1px 2px rgba(15, 23, 20, 0.08); }
.nt-checkout-guest-fields { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 8px; animation: nt-panel-reveal 200ms var(--nt-ease-emphasized) backwards; }
@keyframes nt-panel-reveal { from { opacity: 0; transform: translateY(4px); } to { opacity: 1; transform: translateY(0); } }
.nt-checkout-guest-fields label { display: grid; gap: 4px; font-size: 11.5px; color: var(--ui-text-secondary); min-width: 0; }
.nt-checkout-guest-fields label > span { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.nt-checkout-field-error { grid-column: 1 / -1; color: var(--nt-warning-ink); font-size: 11.5px; line-height: 1.4; }
.nt-checkout-postpay-hint { display: flex; align-items: center; gap: 6px; padding: 7px 10px; border: 1px solid color-mix(in srgb, var(--ui-accent) 26%, var(--ui-border)); border-radius: 9px; background: color-mix(in srgb, var(--ui-accent) 7%, var(--ui-bg-soft)); color: var(--ui-text-secondary); font-size: 12px; line-height: 1.45; }
.nt-checkout-postpay-hint > svg { flex: none; color: var(--ui-accent); }
.nt-checkout-captcha > p { color: var(--ui-text-muted); font-size: 11.5px; margin-bottom: 6px; }

/* 默认折叠辅助码行（优惠券 / 礼品卡充余额收拢） */
.nt-checkout-vouchers { margin-top: 10px; border: 1px solid var(--ui-border); border-radius: 10px; background: var(--ui-bg-soft); overflow: hidden; }
.nt-checkout-vouchers > summary { display: flex; align-items: center; justify-content: space-between; gap: 8px; min-height: 38px; padding: 6px 11px; cursor: pointer; list-style: none; font-size: 12.5px; font-weight: 500; color: var(--ui-text-secondary); transition: color var(--nt-motion-fast, 120ms) var(--nt-motion-ease); }
.nt-checkout-vouchers > summary::-webkit-details-marker { display: none; }
.nt-checkout-vouchers > summary:hover { color: var(--ui-text-primary); }
.nt-vouchers-summary-left { display: inline-flex; align-items: center; gap: 6px; min-width: 0; }
.nt-vouchers-summary-left svg { color: var(--ui-accent); flex: none; }
.nt-vouchers-summary-right { display: inline-flex; align-items: center; gap: 6px; flex: none; }
.nt-vouchers-badge { display: inline-flex; align-items: center; padding: 1px 7px; border-radius: 999px; background: var(--ui-accent-soft); color: var(--ui-accent); font-size: 11px; font-weight: 600; font-variant-numeric: tabular-nums; }
.nt-vouchers-chevron { color: var(--ui-text-muted); transition: transform 240ms var(--nt-ease-spring); }
.nt-checkout-vouchers[open] > summary { border-bottom: 1px solid var(--ui-border); color: var(--ui-text-primary); }
.nt-checkout-vouchers[open] .nt-vouchers-chevron { transform: rotate(90deg); }
.nt-checkout-vouchers-body { padding: 10px 11px; background: var(--ui-bg-elevated); display: grid; gap: 8px; }

.nt-voucher-tabs { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 4px; padding: 3px; border: 1px solid var(--ui-border); border-radius: 9px; background: var(--ui-bg-soft); }
.nt-voucher-tabs button { display: inline-flex; align-items: center; justify-content: center; gap: 5px; min-height: 32px; padding: 0 8px; border-radius: 6px; font-size: 12px; font-weight: 500; color: var(--ui-text-secondary); transition: background-color var(--nt-motion-fast, 120ms) var(--nt-motion-ease), color var(--nt-motion-fast, 120ms) var(--nt-motion-ease); }
.nt-voucher-tabs button:hover { color: var(--ui-text-primary); }
.nt-voucher-tabs button.active { background: var(--ui-bg-elevated); color: var(--ui-accent); font-weight: 600; box-shadow: 0 1px 2px rgba(15, 23, 20, 0.08); }

.nt-coupon-row { display: flex; align-items: center; gap: 6px; }
.nt-coupon-row :deep(input) { flex: 1 1 auto; min-width: 0; }
.nt-coupon-row :deep(button) { flex: none; min-height: 38px; border-radius: 8px; font-size: 12px; padding-inline: 12px; }

.nt-checkout-giftcard { display: grid; gap: 8px; font-size: 12px; }
.nt-giftcard-hint { color: var(--ui-text-muted); font-size: 11.5px; line-height: 1.5; }
.nt-checkout-giftcard-input { font-family: ui-monospace, SFMono-Regular, Menlo, Monaco, Consolas, monospace; text-transform: uppercase; letter-spacing: 0.04em; }
.nt-checkout-giftcard-actions { display: flex; gap: 6px; }
.nt-checkout-giftcard-actions :deep(button) { flex: 1 1 0; min-height: 36px; border-radius: 8px; font-size: 12px; }
.nt-checkout-giftcard-msg { font-size: 11.5px; line-height: 1.5; }
.nt-checkout-giftcard-msg.is-info { color: var(--ui-text-secondary); }
.nt-checkout-giftcard-msg.is-success { color: var(--ui-accent); font-weight: 500; }
.nt-checkout-giftcard-msg.is-error { color: var(--nt-warning-ink); }

/* 统一单层焦框规范（继承 PR #92） */
.nt-checkout-order :deep(input:not([type=checkbox])) { min-height: 38px; height: 38px; border-radius: 8px; font-size: 13px; box-shadow: none; transition: border-color var(--nt-motion-fast, 120ms) var(--nt-motion-ease, ease-out), background-color var(--nt-motion-fast, 120ms) var(--nt-motion-ease, ease-out), color var(--nt-motion-fast, 120ms) var(--nt-motion-ease, ease-out), box-shadow var(--nt-motion-fast, 120ms) var(--nt-motion-ease, ease-out); }
.nt-checkout-order :deep(input:not([type=checkbox]):hover:not(:disabled):not(:focus-visible)) { border-color: var(--ui-border-strong); }
.nt-checkout-order :deep(input:not([type=checkbox]):focus-visible) { outline: none; border-color: var(--ui-accent); --tw-ring-shadow: 0 0 #0000; box-shadow: 0 0 0 3px color-mix(in srgb, var(--ui-accent) 18%, transparent); }
.nt-checkout-order :deep(input[aria-invalid="true"]) { border-color: var(--nt-warning-ink); }
.nt-checkout-order :deep(input:disabled) { color: var(--ui-text-muted); cursor: not-allowed; }
.nt-checkout-order :deep(.nt-invoice-editor) { margin-top: 10px; padding-top: 10px; }
.nt-checkout-order :deep(.nt-checkout-submit) { display: flex; align-items: center; justify-content: center; gap: 8px; min-height: 44px; margin-top: 12px; border-radius: 10px; font-size: 14px; font-weight: 600; transition: background-color var(--nt-motion-fast, 120ms) var(--nt-motion-ease, ease-out), color var(--nt-motion-fast, 120ms) var(--nt-motion-ease, ease-out), transform var(--nt-motion-fast, 120ms) var(--nt-motion-ease, ease-out); }
.nt-checkout-order :deep(.nt-checkout-submit[aria-busy="true"]) { cursor: progress; }
.nt-checkout-spinner { animation: checkout-spin .8s linear infinite; }
.nt-checkout-secure { display: flex; align-items: center; justify-content: center; gap: 6px; margin-top: 8px; color: var(--ui-text-muted); font-size: 11.5px; text-align: center; line-height: 1.45; }

.nt-checkout :deep(svg) { stroke-width: 1.6; }
.nt-checkout :is(button, a, summary, input[type="checkbox"]):focus-visible { outline: 2px solid var(--ui-accent); outline-offset: 2px; }
@media (forced-colors: active) { .nt-checkout-order :deep(input:not([type=checkbox]):focus-visible) { outline: 2px solid Highlight; outline-offset: 1px; box-shadow: none; } }
@keyframes checkout-in { from { opacity: 0; transform: translateY(4px); } to { opacity: 1; transform: none; } }
@keyframes checkout-spin { to { transform: rotate(360deg); } }

@media (max-width: 1000px) and (min-width: 801px) {
  .nt-checkout-grid { grid-template-columns: minmax(0, 1fr) 344px; gap: 16px; }
  .nt-checkout-detail, .nt-checkout-order { padding: 16px; }
}
@media (max-width: 800px) {
  .nt-checkout { padding: 16px 16px 48px; }
  .nt-checkout-head { align-items: flex-start; flex-direction: column; gap: 12px; }
  .nt-checkout-grid { grid-template-columns: minmax(0, 1fr); gap: 16px; }
  .nt-checkout-order { position: static; }
}
@media (max-width: 768px) {
  .nt-checkout:not(.is-embedded) { padding-bottom: calc(96px + env(safe-area-inset-bottom)); }
  .nt-checkout-detail, .nt-checkout-order { padding: 16px; border-radius: 16px; }
  .nt-checkout-vouchers > summary { min-height: 44px; }
  .nt-voucher-tabs button { min-height: 40px; }
  .nt-mode-pill { min-height: 36px; padding: 0 12px; }
  .nt-checkout-order :deep(input:not([type=checkbox])) { min-height: 44px; height: 44px; font-size: 14px; }
  .nt-coupon-row :deep(button), .nt-checkout-giftcard-actions :deep(button) { min-height: 44px; }
}
@media (max-width: 520px) {
  .nt-checkout-guest-fields { grid-template-columns: minmax(0, 1fr); }
}
@media (max-width: 360px) {
  .nt-checkout-channels { grid-template-columns: minmax(0, 1fr); }
}
@media (prefers-reduced-motion: reduce) {
  .nt-checkout, .nt-checkout-spinner, .nt-checkout-guest-fields, .nt-checkout-channel-check { animation: none; }
  .nt-checkout :deep(button), .nt-checkout :deep(a), .nt-checkout :deep(input), .nt-checkout-total > p, .nt-checkout-channels button, .nt-vouchers-chevron, .nt-checkout-guidance-collapsible > summary > svg { transition: none; }
  .nt-checkout :deep(button:active), .nt-checkout :deep(a:active), .nt-checkout-channels button:hover, .nt-checkout-channels button:active { transform: none; }
}
</style>

<style>
.nt-checkout-mobile-bar { display: none; }
@media (max-width: 768px) {
  .nt-checkout-mobile-bar {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 12px;
    position: fixed;
    inset-inline: 0;
    bottom: 0;
    z-index: 60;
    padding: 10px 16px calc(10px + env(safe-area-inset-bottom));
    border-top: 1px solid var(--ui-border-strong);
    background: color-mix(in srgb, var(--ui-bg-elevated) 96%, transparent);
    backdrop-filter: blur(12px);
    box-shadow: 0 -6px 24px rgba(15, 23, 20, 0.08);
    font: inherit;
  }
  .nt-checkout-mobile-info { min-width: 0; flex: 1; }
  .nt-checkout-mobile-info strong { display: block; font-size: 19px; line-height: 1.2; font-weight: 650; color: var(--ui-text-primary); font-variant-numeric: tabular-nums; overflow-wrap: anywhere; }
  .nt-checkout-mobile-info span { display: block; margin-top: 2px; font-size: 11.5px; color: var(--ui-text-muted); overflow: hidden; white-space: nowrap; text-overflow: ellipsis; }
  .nt-checkout-mobile-action { display: inline-flex; align-items: center; justify-content: center; gap: 6px; min-height: 44px; max-width: 58%; flex: none; padding: 10px 16px; border-radius: 10px; font-size: 13.5px; font-weight: 600; white-space: nowrap; }
  .nt-checkout-mobile-action:disabled { cursor: not-allowed; }
}
</style>
