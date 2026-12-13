<template>
  <div class="nt-purchase-page" :class="{ 'is-inline-checkout': inlineCheckout }">
    <div v-if="loading" class="purchase-loading" role="status" :aria-label="t('needtoken.common.loading')">
      <div class="purchase-skeleton title-skeleton"></div>
      <div class="purchase-skeleton panel-skeleton"></div>
    </div>

    <template v-else-if="product">
      <div class="purchase-hero-bar">
        <div class="purchase-topline">
          <button v-if="inlineCheckout" type="button" class="purchase-back" data-purchase-back :disabled="inlineSubmitting || inlineOrderCreated" @click="backToSelection"><ArrowLeft :size="15" aria-hidden="true" />{{ t('needtoken.purchaseFlow.backToPlans') }}</button>
          <RouterLink v-else :to="backToListTo" class="purchase-back"><ArrowLeft :size="15" aria-hidden="true" />{{ t('productDetail.backToProducts') }}</RouterLink>

          <ol class="purchase-steps" :aria-label="t('needtoken.purchaseServices.stepsLabel')">
            <li :class="{ current: !inlineCheckout, done: inlineCheckout }" :aria-current="!inlineCheckout ? 'step' : undefined">
              <span class="step-badge" aria-hidden="true"><Check v-if="inlineCheckout" :size="11" /><template v-else>1</template></span>
              <span class="step-text">{{ t('needtoken.purchaseServices.stepChoose') }}</span>
            </li>
            <li class="step-connector" :class="{ active: inlineCheckout }" aria-hidden="true" />
            <li :class="{ current: inlineCheckout }" :aria-current="inlineCheckout ? 'step' : undefined">
              <span class="step-badge" aria-hidden="true">2</span>
              <span class="step-text">{{ t('needtoken.purchaseCompact.stepPayShort') }}</span>
            </li>
            <li class="step-connector" aria-hidden="true" />
            <li>
              <span class="step-badge" aria-hidden="true">3</span>
              <span class="step-text">{{ t('needtoken.purchaseCompact.stepDeliveryShort') }}</span>
            </li>
          </ol>
        </div>

        <header class="purchase-heading">
          <img v-if="images[0]" class="purchase-product-image" :src="images[0]" :alt="getLocalizedText(product.title)" />
          <div class="purchase-heading-copy">
            <div class="purchase-title-row">
              <h1>{{ selectedTitle }}</h1>
              <span class="purchase-category-pill">{{ categoryName || t('needtoken.purchaseServices.eyebrow') }}</span>
            </div>
            <p v-if="descriptionSlots.headerSubtitle" class="purchase-intro" :title="descriptionSlots.headerSubtitle">{{ descriptionSlots.headerSubtitle }}</p>
          </div>
        </header>
      </div>

      <Transition :name="stepTransitionName">
        <div v-show="!inlineCheckout" class="purchase-grid">
          <section class="purchase-main">
            <div class="purchase-section-head">
              <h2>{{ t('needtoken.purchaseServices.selectPlan') }}</h2>
              <div class="purchase-display-controls"><DisplayCurrencySelector compact /><span class="purchase-count">{{ t('needtoken.purchaseServices.optionCount', { count: activeSkus.length }) }}</span></div>
            </div>

            <p v-if="requestedSkuInvalid" class="purchase-message warning" role="alert"><Info :size="16" aria-hidden="true" />{{ t('needtoken.purchaseServices.expiredSelection') }}</p>

            <div id="purchase-plan-options" class="purchase-options" tabindex="-1" role="group" :aria-label="t('productDetail.skuTitle')">
              <button
                v-for="sku in activeSkus"
                :key="sku.id"
                type="button"
                class="purchase-option"
                :class="{ selected: normalizeSkuId(sku.id) === selectedSkuId, unavailable: !isOptionPurchasable(sku) }"
                :aria-pressed="normalizeSkuId(sku.id) === selectedSkuId"
                @click="selectSku(sku)"
              >
                <div class="option-top"><span :title="skuDisplayText(sku)">{{ skuDisplayText(sku) }}</span><span class="option-check"><Check v-if="normalizeSkuId(sku.id) === selectedSkuId" :size="12" aria-hidden="true" /></span></div>
                <div class="option-price" :class="{ unconfirmed: !isKnownPurchasePrice(skuCatalogPrice(sku)) }">{{ isKnownPurchasePrice(skuCatalogPrice(sku)) ? formatDisplayPrice(skuCatalogPrice(sku)) : t('needtoken.purchaseServices.priceUnavailable') }}</div>
                <div v-if="hasSkuPromotionPrice(sku) && isKnownPurchasePrice(sku.price_amount)" class="option-original">{{ formatDisplayPrice(sku.price_amount) }}</div>
                <div class="option-stock">{{ optionStockText(sku) }}</div>
              </button>
            </div>
            <p v-if="!activeSkus.length" class="purchase-message" role="status">{{ t('productDetail.stockUnavailable') }}</p>

            <section v-if="selectedSku && selectedPresentation.features.length" class="purchase-highlights" aria-live="polite" aria-atomic="true">
              <div class="highlights-head">{{ t('needtoken.purchaseCompact.highlightsTitle') }}</div>
              <ul class="purchase-variant-features">
                <li v-for="(feature, index) in selectedPresentation.features" :key="index"><Check :size="13" aria-hidden="true" /><span>{{ feature }}</span></li>
              </ul>
            </section>

            <div v-if="hasPromotionRules(product)" class="purchase-promotion">
              <h3>{{ t('products.promotionRulesTitle') }}</h3>
              <ul><li v-for="rule in getPromotionRules(product)" :key="rule.id">{{ formatPromotionRule(rule) }}</li></ul>
            </div>

            <div v-if="selectedSkuWholesaleRules.length" class="purchase-promotion">
              <h3>{{ t('products.wholesaleTag') }}</h3>
              <ul><li v-for="(tier, index) in selectedSkuWholesaleRules" :key="index">{{ formatWholesaleTier(tier) }}</li></ul>
            </div>

            <section class="purchase-fulfillment-strip" :aria-label="t('needtoken.purchaseCompact.fulfillmentPreviewTitle')">
              <span class="fulfillment-strip-label"><ShieldCheck :size="14" aria-hidden="true" />{{ t('needtoken.purchaseCompact.fulfillmentPreviewTitle') }}</span>
              <ol class="fulfillment-strip-steps">
                <li v-for="(stepText, idx) in fulfillmentPreviewSteps" :key="idx">
                  <span class="fulfillment-step-num">{{ idx + 1 }}</span>
                  <span>{{ stepText }}</span>
                  <ChevronRight v-if="idx < fulfillmentPreviewSteps.length - 1" :size="13" class="fulfillment-step-arrow" aria-hidden="true" />
                </li>
              </ol>
            </section>

            <details class="purchase-collapsible">
              <summary>
                <span>{{ t('needtoken.purchaseCompact.detailsToggle') }}</span>
                <ChevronRight :size="16" aria-hidden="true" />
              </summary>
              <div class="purchase-collapsible-body">
                <section class="purchase-guidance">
                  <h3><ShieldCheck :size="15" aria-hidden="true" />{{ t('needtoken.purchaseServices.beforeOrder') }}</h3>
                  <p>{{ t('needtoken.purchaseServices.orderHint') }}</p>
                  <p v-if="product.fulfillment_type === 'upstream'">{{ t('needtoken.purchaseServices.serviceHint') }}</p>
                  <p v-else-if="product.fulfillment_type === 'auto'">{{ t('needtoken.purchaseServices.digitalHint') }}</p>
                  <div class="guidance-links"><RouterLink to="/notice">{{ t('needtoken.purchaseServices.notices') }}<ArrowUpRight :size="13" aria-hidden="true" /></RouterLink><RouterLink to="/terms">{{ t('footer.terms') }}<ArrowUpRight :size="13" aria-hidden="true" /></RouterLink></div>
                </section>

                <section v-if="getLocalizedText(product.content)" class="purchase-content">
                  <h3>{{ t('needtoken.purchaseServices.productInfo') }}</h3>
                  <div class="prose dark:prose-invert max-w-none theme-prose" v-html="processHtmlForDisplay(getLocalizedText(product.content))"></div>
                </section>

                <section class="purchase-related">
                  <div class="purchase-resources">
                    <section class="resource-group">
                      <div class="resource-heading"><h3>{{ t('productDetail.relatedPosts') }}</h3><RouterLink to="/blog">{{ t('needtoken.purchaseServices.allGuides') }}<ArrowUpRight :size="13" aria-hidden="true" /></RouterLink></div>
                      <p v-if="!relatedPosts.length" class="resource-state" role="status">{{ t('needtoken.purchaseServices.noProductGuides') }}</p>
                      <div v-else class="related-grid"><RouterLink v-for="post in relatedPosts" :key="post.id" :to="`/blog/${post.slug}`" class="related-card">
                        <img v-if="post.thumbnail" :src="getImageUrl(post.thumbnail)" :alt="getLocalizedText(post.title)" loading="lazy" />
                        <div><h4>{{ getLocalizedText(post.title) }}<ArrowUpRight :size="14" aria-hidden="true" /></h4><p v-if="post.summary">{{ getLocalizedText(post.summary) }}</p><time v-if="post.published_at">{{ formatRelatedPostDate(post.published_at) }}</time></div>
                      </RouterLink></div>
                    </section>
                    <section class="resource-group notice-group">
                      <div class="resource-heading"><h3><Bell :size="14" aria-hidden="true" />{{ t('needtoken.purchaseServices.siteNotices') }}</h3><RouterLink to="/notice">{{ t('needtoken.purchaseServices.allNotices') }}<ArrowUpRight :size="13" aria-hidden="true" /></RouterLink></div>
                      <p v-if="siteNoticeState === 'idle' || siteNoticeState === 'loading'" class="resource-state" role="status">{{ t('needtoken.common.loading') }}</p>
                      <div v-else-if="siteNoticeState === 'error'" class="resource-state notice-error" role="status"><p>{{ t('needtoken.purchaseServices.noticeLoadFailed') }}</p><button type="button" @click="loadSiteNotices"><RotateCw :size="12" aria-hidden="true" />{{ t('errorBoundary.retry') }}</button></div>
                      <p v-else-if="!siteNotices.length" class="resource-state" role="status">{{ t('needtoken.purchaseServices.noSiteNotices') }}</p>
                      <div v-else class="notice-list"><RouterLink v-for="post in siteNotices" :key="post.id" :to="`/blog/${post.slug}`" class="notice-card">
                        <div><h4>{{ getLocalizedText(post.title) || t('nav.notice') }}</h4><p v-if="post.summary">{{ getLocalizedText(post.summary) }}</p><time v-if="post.published_at">{{ formatRelatedPostDate(post.published_at) }}</time></div><ArrowUpRight :size="14" aria-hidden="true" />
                      </RouterLink></div>
                    </section>
                  </div>
                </section>
              </div>
            </details>
          </section>

          <aside class="purchase-summary">
            <div class="summary-head">
              <div class="summary-label">{{ t('needtoken.purchaseServices.orderSummary') }}</div>
              <span v-if="showSelectedSkuMemberBadge" class="summary-badge">{{ t('products.memberPriceTag') }}</span>
            </div>
            <p class="summary-option">{{ selectedSku ? skuDisplayText(selectedSku) : t('productDetail.skuRequired') }}</p>

            <div class="summary-price-block">
              <div class="summary-price" :class="{ unconfirmed: !selectedSku || !isKnownPurchasePrice(currentUnitPrice) }">
                <span :key="`${selectedSkuId}-${currentUnitPrice ?? ''}`" class="summary-price-value">{{ !selectedSku ? t('productDetail.skuRequired') : isKnownPurchasePrice(currentUnitPrice) ? formatDisplayPrice(currentUnitPrice) : t('needtoken.purchaseServices.priceUnavailable') }}</span>
                <span class="summary-price-unit">{{ selectedPresentation.priceSuffix || t('needtoken.purchaseServices.unitPrice') }}</span>
              </div>
              <div v-if="hasSelectedDiscount" class="summary-original">{{ formatDisplayPrice(selectedSku?.price_amount) }}</div>
              <div v-if="(isConverted && selectedSku && isKnownPurchasePrice(currentUnitPrice)) || officialReference" class="summary-references">
                <span v-if="isConverted && selectedSku && isKnownPurchasePrice(currentUnitPrice)">{{ t('needtoken.variants.settlementPrice', { price: formatSettlement(currentUnitPrice) }) }}</span>
                <span v-if="officialReference">{{ t('needtoken.variants.officialReference', { price: officialReference }) }}</span>
              </div>
            </div>

            <div class="quantity-row">
              <div>
                <label for="nt-purchase-quantity">{{ t('productDetail.quantity') }}</label>
                <p class="summary-stock">{{ selectedSku ? optionStockText(selectedSku) : t('productDetail.skuRequired') }}</p>
              </div>
              <div class="quantity-control">
                <button type="button" :aria-label="t('needtoken.purchaseServices.decreaseQuantity')" :disabled="quantity <= quantityEffectiveMin" @click="quantity = Math.max(quantityEffectiveMin, quantity - 1)"><Minus :size="14" aria-hidden="true" /></button>
                <input id="nt-purchase-quantity" type="text" inputmode="numeric" :value="quantity" @change="handleQuantityInput($event)" @keydown.enter.prevent="($event.target as HTMLInputElement)?.blur()" />
                <button type="button" :aria-label="t('needtoken.purchaseServices.increaseQuantity')" :disabled="quantityEffectiveLimit !== null && quantity >= quantityEffectiveLimit" @click="quantity += 1"><Plus :size="14" aria-hidden="true" /></button>
              </div>
            </div>

            <InvoiceRequestEditor v-if="!inlineCheckout" />

            <p v-if="cannotPurchaseReason" class="purchase-message warning" role="alert">{{ cannotPurchaseReason }}</p>
            <p v-if="purchaseWarning" class="purchase-message warning" role="alert">{{ purchaseWarning }}</p>

            <button type="button" class="purchase-primary nt-button-purchase" :disabled="!requiresLogin && !canOrder" @click="submitPurchase">
              {{ requiresLogin ? t('productDetail.loginToBuy') : t('needtoken.purchaseCompact.confirmAndCheckout') }}<ArrowRight :size="16" aria-hidden="true" />
            </button>
            <div class="summary-secure"><LockKeyhole :size="12" aria-hidden="true" />{{ t('needtoken.purchaseServices.secureOrder') }}</div>
          </aside>
        </div>
      </Transition>

      <Transition :name="stepTransitionName">
        <div v-if="checkoutReady" v-show="inlineCheckout" ref="inlineRegion" class="inline-checkout" tabindex="-1" :aria-label="t('needtoken.purchaseServices.stepPay')">
          <CheckoutPanel embedded :active="inlineCheckout" @pending-change="inlineSubmitting = $event" @order-created="inlineOrderCreated = $event">
            <template #details>
              <div class="inline-plan-review">
                <span class="inline-plan-summary">{{ t('needtoken.purchaseCompact.selectedPlanSummary', { plan: selectedSku ? skuDisplayText(selectedSku) : selectedTitle, count: quantity }) }}</span>
                <button type="button" data-purchase-edit :disabled="inlineSubmitting || inlineOrderCreated" @click="backToSelection"><ArrowLeft :size="13" aria-hidden="true" />{{ t('needtoken.purchaseFlow.changePlan') }}</button>
              </div>

              <section class="purchase-fulfillment-strip is-checkout" :aria-label="t('needtoken.purchaseCompact.fulfillmentPreviewTitle')">
                <span class="fulfillment-strip-label"><ShieldCheck :size="14" aria-hidden="true" />{{ t('needtoken.purchaseCompact.fulfillmentPreviewTitle') }}</span>
                <ol class="fulfillment-strip-steps">
                  <li v-for="(stepText, idx) in fulfillmentPreviewSteps" :key="idx">
                    <span class="fulfillment-step-num">{{ idx + 1 }}</span>
                    <span>{{ stepText }}</span>
                    <ChevronRight v-if="idx < fulfillmentPreviewSteps.length - 1" :size="13" class="fulfillment-step-arrow" aria-hidden="true" />
                  </li>
                </ol>
              </section>

              <ul v-if="selectedPresentation.features.length" class="purchase-variant-features is-inline">
                <li v-for="(feature, index) in selectedPresentation.features" :key="index"><Check :size="13" aria-hidden="true" /><span>{{ feature }}</span></li>
              </ul>

              <details class="purchase-collapsible inline-product-content">
                <summary><span>{{ t('needtoken.purchaseCompact.checkoutDetailsToggle') }}</span><ChevronRight :size="16" aria-hidden="true" /></summary>
                <div class="purchase-collapsible-body">
                  <section class="purchase-guidance">
                    <h3><ShieldCheck :size="15" aria-hidden="true" />{{ t('needtoken.purchaseServices.beforeOrder') }}</h3>
                    <p>{{ t('needtoken.purchaseServices.orderHint') }}</p>
                    <p v-if="product.fulfillment_type === 'upstream'">{{ t('needtoken.purchaseServices.serviceHint') }}</p>
                    <p v-else-if="product.fulfillment_type === 'auto'">{{ t('needtoken.purchaseServices.digitalHint') }}</p>
                    <div class="guidance-links"><RouterLink to="/notice">{{ t('needtoken.purchaseServices.notices') }}<ArrowUpRight :size="13" aria-hidden="true" /></RouterLink><RouterLink to="/terms">{{ t('footer.terms') }}<ArrowUpRight :size="13" aria-hidden="true" /></RouterLink></div>
                  </section>
                  <div v-if="getLocalizedText(product.content)" class="purchase-content">
                    <div class="prose dark:prose-invert max-w-none theme-prose" v-html="processHtmlForDisplay(getLocalizedText(product.content))"></div>
                  </div>
                </div>
              </details>
            </template>
          </CheckoutPanel>
        </div>
      </Transition>

      <Teleport to="body">
        <div v-if="!inlineCheckout" class="nt-purchase-mobile-bar" data-purchase-mobile-bar :aria-label="t('needtoken.purchaseServices.orderSummary')">
          <div class="nt-mobile-purchase-info">
            <strong>{{ !selectedSku ? t('productDetail.skuRequired') : isKnownPurchasePrice(currentUnitPrice) ? formatDisplayPrice(currentUnitPrice) : t('needtoken.purchaseServices.priceUnavailable') }}</strong>
            <span v-if="selectedSku">{{ skuDisplayText(selectedSku) }} × {{ quantity }}</span>
          </div>
          <button type="button" class="nt-mobile-purchase-action nt-button-purchase" :disabled="!requiresLogin && !canOrder" @click="submitPurchase">
            {{ requiresLogin ? t('productDetail.loginToBuy') : t('needtoken.purchaseCompact.confirmAndCheckout') }}<ArrowRight :size="15" aria-hidden="true" />
          </button>
        </div>
      </Teleport>
    </template>

    <div v-else class="purchase-empty" role="status"><CircleHelp :size="34" /><h1>{{ t('productDetail.notFound') }}</h1><button type="button" class="purchase-secondary" @click="loadProduct"><RotateCw :size="15" />{{ t('errorBoundary.retry') }}</button></div>
  </div>
</template>

<script setup lang="ts">
import { computed, nextTick, onUnmounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute, useRouter } from 'vue-router'
import { ArrowLeft, ArrowRight, ArrowUpRight, Bell, Check, ChevronRight, CircleHelp, Info, LockKeyhole, Minus, Plus, RotateCw, ShieldCheck } from 'lucide-vue-next'
import { postAPI } from '../../../api/product'
import { useAppStore } from '../../../stores/app'
import { useProductDetail } from '../../../composables/useProductDetail'
import { usePageSeo } from '../../../composables/usePageSeo'
import { getImageUrl } from '../../../utils/image'
import { amountToCents } from '../../../utils/money'
import { processHtmlForDisplay } from '../../../utils/content'
import { isKnownPurchasePrice, resolveRequestedSku } from '../lib/purchaseSelection'
import { formatServiceMoney } from '../lib/displayMoney'
import { serviceDescriptionText } from '../lib/serviceCatalog'
import { serviceSkuPresentation, serviceVariantLabel } from '../lib/serviceVariants'
import { resolveFulfillmentPreviewKind, resolvePurchaseDescriptionSlots } from '../lib/purchaseFlowPresentation'
import { useDisplayCurrency } from '../composables/useDisplayCurrency'
import DisplayCurrencySelector from './DisplayCurrencySelector.vue'
import InvoiceRequestEditor from './InvoiceRequestEditor.vue'
import CheckoutPanel from './CheckoutPanel.vue'
import { useInvoiceRequestStore } from '../../../stores/invoiceRequest'

const { t } = useI18n()
const route = useRoute()
const router = useRouter()
const appStore = useAppStore()
const requestedSkuInvalid = ref(false)
const inlineCheckout = ref(false)
const stepDirection = ref<'forward' | 'backward'>('forward')
const stepTransitionName = computed(() => stepDirection.value === 'forward' ? 'nt-step-forward' : 'nt-step-backward')
const checkoutReady = ref(false)
const inlineSubmitting = ref(false)
const inlineOrderCreated = ref(false)
const inlineRegion = ref<HTMLElement | null>(null)
const siteNotices = ref<any[]>([])
const siteNoticeState = ref<'idle' | 'loading' | 'ready' | 'error'>('idle')
let noticeGeneration = 0
let pageActive = true

async function loadSiteNotices() {
  if (!pageActive) return
  const generation = ++noticeGeneration
  siteNoticeState.value = 'loading'
  try {
    // These are explicitly site-wide notices, not product associations. Use
    // the same public endpoint and type contract as the native Notice page.
    const response = await postAPI.list({ type: 'notice', page: 1, page_size: 3 })
    const rows = response.data?.data
    if (!Array.isArray(rows) || rows.some((row) => !row || row.type !== 'notice' || typeof row.slug !== 'string' || !row.slug.trim())) {
      throw new Error('invalid public notice response')
    }
    if (!pageActive || generation !== noticeGeneration) return
    siteNotices.value = rows.slice(0, 3)
    siteNoticeState.value = 'ready'
  } catch {
    if (!pageActive || generation !== noticeGeneration) return
    siteNoticeState.value = 'error'
  }
}

onUnmounted(() => {
  pageActive = false
  noticeGeneration += 1
})

// Keep native purchase/pricing/stock/authentication logic shared with the
// original storefront. This view only changes presentation and link selection.
const {
  getLocalizedText, formatRelatedPostDate,
  hasSkuPromotionPrice, getSkuPromotionPriceAmount, hasPromotionRules, getPromotionRules,
  formatPromotionRule, normalizeSkuId,
  loading, product, relatedPosts, selectedSkuId, quantity, purchaseWarning, activeSkus, selectedSku,
  selectedSkuMemberPrice, hasMemberPrice, hasSelectedSkuWholesalePrice, selectedSkuWholesaleFinalPrice,
  selectedSkuWholesaleRules, selectedSkuPromotionFinalPrice, showSelectedSkuMemberBadge,
  isSkuPurchasable, skuStockText, quantityEffectiveLimit, quantityEffectiveMin, handleQuantityInput,
  requiresLogin, canPurchase, cannotPurchaseReason, categoryName, backToListTo, images,
  prepareBuyNow, loadProduct,
} = useProductDetail({ onLoaded: () => {
  applyRequestedSku()
  void loadSiteNotices()
  if (route.query.checkout === '1') void nextTick(() => resumeInlineCheckout())
} })

const { format, formatSettlement, isConverted } = useDisplayCurrency()
const formatDisplayPrice = (amount: unknown) => {
  const result = format(amount)
  return result === null ? t('needtoken.purchaseServices.priceUnavailable') : `${isConverted.value ? '≈ ' : ''}${result}`
}
const skuPresentation = (sku: any) => serviceSkuPresentation(sku, appStore.locale)
const selectedPresentation = computed(() => skuPresentation(selectedSku.value))
const selectedTitle = computed(() => selectedPresentation.value.title || getLocalizedText(product.value?.title))
const selectedDescription = computed(() => selectedPresentation.value.description || serviceDescriptionText(getLocalizedText(product.value?.description)))
const descriptionSlots = computed(() => resolvePurchaseDescriptionSlots(selectedDescription.value))
const fulfillmentPreviewKind = computed(() => resolveFulfillmentPreviewKind(product.value))
const fulfillmentPreviewSteps = computed(() => [
  t(`needtoken.purchaseCompact.fulfillmentSteps.${fulfillmentPreviewKind.value}.s1`),
  t(`needtoken.purchaseCompact.fulfillmentSteps.${fulfillmentPreviewKind.value}.s2`),
  t(`needtoken.purchaseCompact.fulfillmentSteps.${fulfillmentPreviewKind.value}.s3`),
])
const officialReference = computed(() => selectedPresentation.value.officialPriceUsd ? formatServiceMoney(selectedPresentation.value.officialPriceUsd, 'USD', appStore.locale) : null)
const skuDisplayText = (sku: any) => serviceVariantLabel(sku, appStore.locale, t('needtoken.variants.optionNumber', { number: activeSkus.value.findIndex((item: any) => normalizeSkuId(item.id) === normalizeSkuId(sku.id)) + 1 }))
const formatWholesaleTier = (tier: any) => t('products.wholesaleTier', { count: Number(tier?.min_quantity || 0), price: formatDisplayPrice(tier?.unit_price) })

usePageSeo({
  title: () => getLocalizedText(product.value?.title),
  description: () => getLocalizedText(product.value?.seo_meta?.description) || getLocalizedText(product.value?.description),
  image: () => images.value[0],
  canonicalPath: () => `/products/${product.value?.slug || String(route.params.slug || '')}`,
  type: () => 'product',
})

function applyRequestedSku() {
  const requested = resolveRequestedSku(route.query.sku, activeSkus.value)
  requestedSkuInvalid.value = requested.kind === 'invalid'
  if (requested.kind === 'valid') selectedSkuId.value = requested.id
  if (requested.kind === 'invalid') selectedSkuId.value = 0
}

watch(() => route.query.sku, () => {
  if (loading.value || !product.value) return
  applyRequestedSku()
  // A URL-driven SKU change must update the native draft before checkout can continue.
  if (inlineCheckout.value) void nextTick(() => {
    if (canOrder.value) void showInlineCheckout(false, false)
    else inlineCheckout.value = false
  })
})

const selectSku = (sku: any) => {
  if (inlineSubmitting.value || inlineOrderCreated.value) return
  if (!activeSkus.value.some((item: any) => normalizeSkuId(item.id) === normalizeSkuId(sku.id))) return
  selectedSkuId.value = normalizeSkuId(sku.id)
  requestedSkuInvalid.value = false
  void router.replace({ query: { ...route.query, sku: String(selectedSkuId.value) } })
}

// Public sold-out flags remain authoritative even when exact stock is hidden.
const isOptionPurchasable = (sku: any) => isKnownPurchasePrice(sku?.price_amount) && isKnownPurchasePrice(skuCatalogPrice(sku)) && sku?.is_sold_out !== true && sku?.stock_status !== 'out_of_stock' && isSkuPurchasable(sku)
const optionStockText = (sku: any) => sku?.is_sold_out === true ? t('productDetail.skuStockOut') : skuStockText(sku)
const skuCatalogPrice = (sku: any) => hasSkuPromotionPrice(sku) ? getSkuPromotionPriceAmount(sku) : sku.price_amount
const currentUnitPrice = computed(() => {
  if (!selectedSku.value) return null
  if (hasSelectedSkuWholesalePrice.value) return selectedSkuWholesaleFinalPrice.value
  if (hasSkuPromotionPrice(selectedSku.value)) return selectedSkuPromotionFinalPrice.value
  if (hasMemberPrice.value) return selectedSkuMemberPrice.value
  return selectedSku.value.price_amount
})
const hasSelectedDiscount = computed(() => {
  const current = amountToCents(currentUnitPrice.value)
  const original = amountToCents(selectedSku.value?.price_amount)
  return current !== null && original !== null && current < original
})
const canOrder = computed(() => canPurchase.value && !!selectedSku.value && isKnownPurchasePrice(currentUnitPrice.value) && isOptionPurchasable(selectedSku.value) && !requestedSkuInvalid.value)
const invoiceStore = useInvoiceRequestStore()
const stepRoute = (checkout: boolean) => ({
  path: route.path,
  query: { ...route.query, sku: String(selectedSkuId.value), checkout: checkout ? '1' : undefined },
  hash: route.hash,
})
async function showInlineCheckout(updateRoute = true, focus = true) {
  if (inlineSubmitting.value || inlineOrderCreated.value || !canOrder.value || requiresLogin.value) return
  if (!prepareBuyNow()) return
  stepDirection.value = 'forward'
  checkoutReady.value = true
  inlineCheckout.value = true
  if (updateRoute) await router.replace(stepRoute(true))
  if (focus) {
    await nextTick()
    inlineRegion.value?.focus({ preventScroll: true })
    window.scrollTo({ top: 0, behavior: window.matchMedia('(prefers-reduced-motion: reduce)').matches ? 'auto' : 'smooth' })
  }
}
function resumeInlineCheckout() {
  if (route.query.checkout === '1' && !inlineCheckout.value && !requiresLogin.value && canOrder.value) void showInlineCheckout(false, false)
}
async function backToSelection() {
  if (inlineSubmitting.value || inlineOrderCreated.value) return
  stepDirection.value = 'backward'
  inlineCheckout.value = false
  await router.replace(stepRoute(false))
  await nextTick()
  document.getElementById('purchase-plan-options')?.querySelector<HTMLButtonElement>('button.selected')?.focus({ preventScroll: true })
}
const submitPurchase = async () => {
  if (inlineSubmitting.value || inlineOrderCreated.value) return
  if (requiresLogin.value) {
    const redirect = router.resolve(stepRoute(true)).fullPath
    await router.push({ path: '/auth/login', query: { redirect } })
    return
  }
  if (!invoiceStore.ready) { invoiceStore.openEditor(); return }
  await showInlineCheckout()
}
watch(() => route.query.checkout, value => {
  if (inlineSubmitting.value || inlineOrderCreated.value) return
  if (value === '1') resumeInlineCheckout()
  else inlineCheckout.value = false
})
</script>

<style scoped>
.nt-purchase-page { max-width: 1200px; margin: 0 auto; padding: 12px 24px 44px; animation: purchase-in var(--nt-motion-enter, 180ms) var(--nt-motion-ease, ease-out); }

/* 紧凑 2 行顶带（目标总高 <= 88px） */
.purchase-hero-bar { padding-bottom: 10px; }
.purchase-topline { display: flex; align-items: center; justify-content: space-between; gap: 16px; min-width: 0; min-height: 24px; }
.purchase-back { display: inline-flex; align-items: center; gap: 6px; min-height: 24px; color: var(--ui-text-muted); font-size: 13px; white-space: nowrap; transition: color var(--nt-motion-fast, 120ms) var(--nt-motion-ease, ease-out); }
.purchase-back:hover { color: var(--ui-text-primary); }
.purchase-back:disabled { opacity: .5; cursor: not-allowed; }

/* 显式横向 3 步进度条（带连接线与高亮实心圆环） */
.purchase-steps { display: flex; align-items: center; justify-content: flex-end; gap: 8px; font-size: 12px; color: var(--ui-text-muted); min-width: 0; }
.purchase-steps li { display: inline-flex; align-items: center; gap: 6px; white-space: nowrap; transition: color 200ms var(--nt-motion-ease); }
.purchase-steps .step-badge { display: grid; place-items: center; width: 20px; height: 20px; flex: none; border: 1.5px solid var(--ui-border-strong); border-radius: 50%; font-size: 11px; font-weight: 600; font-variant-numeric: tabular-nums; transition: border-color 200ms var(--nt-motion-ease), background-color 200ms var(--nt-motion-ease), color 200ms var(--nt-motion-ease), box-shadow 200ms var(--nt-motion-ease); }
.purchase-steps .current { color: var(--ui-text-primary); font-weight: 600; }
.purchase-steps .current .step-badge { border-color: var(--ui-accent); background: var(--ui-accent); color: var(--ui-text-on-accent); box-shadow: 0 0 0 3px color-mix(in srgb, var(--ui-accent) 18%, transparent); }
.purchase-steps .done { color: var(--ui-accent); font-weight: 500; }
.purchase-steps .done .step-badge { border-color: var(--ui-accent); background: var(--ui-accent-soft); color: var(--ui-accent); }
.purchase-steps .step-connector { width: 24px; height: 1.5px; border-radius: 999px; background: var(--ui-border-strong); transition: background-color 200ms var(--nt-motion-ease); }
.purchase-steps .step-connector.active { background: var(--ui-accent); }

.purchase-heading { display: flex; align-items: center; gap: 12px; margin-top: 3px; min-width: 0; }
.purchase-product-image { width: 40px; height: 40px; flex: none; object-fit: contain; border-radius: 10px; border: 1px solid var(--ui-border); background: var(--ui-bg-elevated); transition: transform var(--nt-motion-enter, 180ms) var(--nt-motion-ease, ease-out); }
.purchase-heading-copy { min-width: 0; flex: 1; }
.purchase-title-row { display: flex; align-items: center; flex-wrap: wrap; gap: 8px 10px; min-width: 0; }
.purchase-heading h1 { font-size: clamp(20px, 2vw, 24px); font-weight: 600; line-height: 1.25; overflow-wrap: anywhere; color: var(--ui-text-primary); }
.purchase-category-pill { display: inline-flex; align-items: center; padding: 2px 8px; border-radius: 999px; border: 1px solid var(--ui-border); background: var(--ui-bg-soft); color: var(--ui-text-secondary); font-size: 11px; font-weight: 500; white-space: nowrap; }
.purchase-intro { margin-top: 2px; font-size: 12.5px; line-height: 1.45; color: var(--ui-text-secondary); overflow: hidden; display: -webkit-box; -webkit-line-clamp: 1; -webkit-box-orient: vertical; }

.purchase-grid { display: grid; grid-template-columns: minmax(0, 1fr) minmax(320px, 376px); gap: 20px; align-items: start; }
.purchase-main, .purchase-summary { border: 1px solid var(--ui-border); border-radius: 18px; background: var(--ui-bg-elevated); box-shadow: var(--nt-card-shadow); }
.purchase-main { padding: 18px 20px; min-width: 0; }
.purchase-section-head { display: flex; gap: 12px; justify-content: space-between; align-items: center; margin-bottom: 14px; }
.purchase-section-head h2 { font-size: 16px; font-weight: 600; color: var(--ui-text-primary); }
.purchase-count { flex: none; font-size: 12px; color: var(--ui-text-muted); font-variant-numeric: tabular-nums; }
.purchase-display-controls { display: flex; flex-wrap: wrap; justify-content: flex-end; align-items: center; gap: 10px; min-width: 0; }

.purchase-options { display: grid; grid-template-columns: repeat(auto-fit, minmax(170px, 1fr)); gap: 10px; }
.purchase-option { padding: 12px 14px; border-radius: 12px; border: 1px solid var(--ui-border); background: transparent; color: var(--ui-text-primary); text-align: left; min-width: 0; transition: border-color var(--nt-motion-enter, 180ms) var(--nt-motion-ease), background-color var(--nt-motion-enter, 180ms) var(--nt-motion-ease), box-shadow var(--nt-motion-enter, 180ms) var(--nt-motion-ease), transform var(--nt-duration-rebound, 480ms) var(--nt-ease-spring); }
@media (hover: hover) {
  .purchase-option:not(.selected):hover { border-color: var(--ui-border-strong); background: var(--nt-surface-subtle); transform: translateY(-1px); }
}
.purchase-option.selected { border-color: var(--ui-accent); background: var(--ui-accent-soft); box-shadow: 0 0 0 1px var(--nt-accent-border); }
.purchase-option:active { transform: scale(0.985); transition-duration: var(--nt-duration-press, 80ms); }
.purchase-option.unavailable { border-style: dashed; }
.purchase-option.unavailable:not(.selected) { color: var(--ui-text-muted); }
.option-top { display: flex; justify-content: space-between; align-items: start; gap: 8px; font-size: 13px; line-height: 1.45; font-weight: 500; overflow-wrap: anywhere; }
.option-top > span:first-child { display: -webkit-box; -webkit-line-clamp: 2; -webkit-box-orient: vertical; overflow: hidden; }
.option-check { width: 18px; height: 18px; border-radius: 50%; border: 1px solid var(--ui-border-strong); display: grid; place-items: center; flex: none; transition: border-color 180ms var(--nt-motion-ease), background-color 180ms var(--nt-motion-ease); }
.selected .option-check { border-color: var(--ui-accent); background: var(--ui-accent); color: var(--ui-text-on-accent); }
.selected .option-check svg { animation: nt-check-pop 280ms var(--nt-ease-spring) backwards; }
@keyframes nt-check-pop { from { opacity: 0; transform: scale(0.45); } to { opacity: 1; transform: scale(1); } }
.option-price { margin-top: 8px; font-size: 20px; line-height: 1.2; font-weight: 600; font-variant-numeric: tabular-nums; overflow-wrap: anywhere; }
.option-price.unconfirmed, .summary-price.unconfirmed { font-size: 15px; font-weight: 400; color: var(--ui-text-muted); }
.option-original { font-size: 11.5px; color: var(--ui-text-muted); text-decoration: line-through; margin-top: 2px; font-variant-numeric: tabular-nums; }
.option-stock { margin-top: 4px; font-size: 11.5px; line-height: 1.5; color: var(--ui-text-secondary); }

/* 核心权益短点（去除与页头重复的简介文本） */
.purchase-highlights { margin-top: 14px; padding: 12px 14px; border: 1px solid var(--ui-border); border-radius: 12px; background: var(--ui-bg-soft); }
.highlights-head { font-size: 12px; font-weight: 600; color: var(--ui-text-secondary); margin-bottom: 8px; }
.purchase-variant-features { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 6px 14px; }
.purchase-variant-features.is-inline { margin-top: 12px; padding: 10px 12px; border: 1px solid var(--ui-border); border-radius: 10px; background: var(--ui-bg-soft); }
.purchase-variant-features li { display: flex; align-items: flex-start; gap: 6px; font-size: 12px; line-height: 1.55; color: var(--ui-text-secondary); min-width: 0; overflow-wrap: anywhere; }
.purchase-variant-features svg { flex: none; margin-top: 3px; color: var(--ui-accent); }

.purchase-promotion { margin-top: 12px; padding: 10px 14px; border: 1px solid var(--ui-border); border-radius: 10px; background: var(--ui-bg-soft); }
.purchase-promotion h3 { font-size: 12px; font-weight: 600; color: var(--ui-text-primary); }
.purchase-promotion ul { margin-top: 4px; font-size: 12px; line-height: 1.6; color: var(--ui-text-secondary); }

/* 极简 3 步履约预览条 */
.purchase-fulfillment-strip { display: flex; flex-wrap: wrap; align-items: center; gap: 8px 12px; margin-top: 14px; padding: 10px 14px; border: 1px solid color-mix(in srgb, var(--ui-accent) 22%, var(--ui-border)); border-radius: 12px; background: color-mix(in srgb, var(--ui-accent-soft) 55%, var(--ui-bg-elevated)); }
.purchase-fulfillment-strip.is-checkout { margin-top: 0; }
.fulfillment-strip-label { display: inline-flex; align-items: center; gap: 5px; font-size: 12px; font-weight: 600; color: var(--ui-accent); white-space: nowrap; }
.fulfillment-strip-steps { display: flex; flex-wrap: wrap; align-items: center; gap: 6px 8px; min-width: 0; flex: 1; font-size: 12px; color: var(--ui-text-primary); }
.fulfillment-strip-steps li { display: inline-flex; align-items: center; gap: 5px; line-height: 1.45; }
.fulfillment-step-num { display: inline-grid; place-items: center; width: 17px; height: 17px; flex: none; border-radius: 50%; background: var(--ui-bg-elevated); border: 1px solid color-mix(in srgb, var(--ui-accent) 36%, var(--ui-border)); color: var(--ui-accent); font-size: 10.5px; font-weight: 650; font-variant-numeric: tabular-nums; }
.fulfillment-step-arrow { color: var(--ui-text-muted); flex: none; }

/* 默认折叠的商品说明与使用须知 */
.purchase-collapsible { margin-top: 14px; border: 1px solid var(--ui-border); border-radius: 12px; background: var(--ui-bg-soft); overflow: hidden; }
.purchase-collapsible > summary { display: flex; align-items: center; justify-content: space-between; gap: 12px; min-height: 40px; padding: 8px 14px; color: var(--ui-text-secondary); cursor: pointer; list-style: none; font-size: 13px; font-weight: 500; transition: color var(--nt-motion-fast, 120ms) var(--nt-motion-ease); }
.purchase-collapsible > summary::-webkit-details-marker { display: none; }
.purchase-collapsible > summary:hover { color: var(--ui-text-primary); }
.purchase-collapsible > summary > svg { flex: none; transition: transform 260ms var(--nt-ease-spring); }
.purchase-collapsible[open] > summary { border-bottom: 1px solid var(--ui-border); color: var(--ui-text-primary); }
.purchase-collapsible[open] > summary > svg { transform: rotate(90deg); }
.purchase-collapsible-body { padding: 14px; background: var(--ui-bg-elevated); display: grid; gap: 16px; }

.purchase-guidance h3, .purchase-content h3 { display: flex; gap: 6px; align-items: center; font-size: 13.5px; font-weight: 600; color: var(--ui-text-primary); margin-bottom: 8px; }
.purchase-guidance h3 svg { color: var(--ui-accent); }
.purchase-guidance p { font-size: 12.5px; line-height: 1.7; color: var(--ui-text-secondary); margin-top: 6px; }
.guidance-links { display: flex; flex-wrap: wrap; gap: 10px 20px; margin-top: 10px; }
.guidance-links a { display: inline-flex; align-items: center; gap: 4px; font-size: 12px; color: var(--ui-accent); }

/* 右侧订单摘要卡（一屏紧凑预算） */
.purchase-summary { position: sticky; top: 76px; padding: 18px 20px; min-width: 0; }
.summary-head { display: flex; align-items: center; justify-content: space-between; gap: 8px; }
.summary-label { font-size: 12px; font-weight: 500; color: var(--ui-text-muted); }
.summary-badge { display: inline-flex; background: var(--ui-accent-soft); color: var(--ui-accent); font-size: 11px; font-weight: 600; border-radius: 999px; padding: 2px 8px; }
.summary-option { font-size: 14px; font-weight: 500; color: var(--ui-text-primary); margin-top: 6px; line-height: 1.45; overflow-wrap: anywhere; }
.summary-price-block { margin-top: 12px; }
.summary-price { font-size: clamp(28px, 2.6vw, 34px); line-height: 1.15; font-weight: 650; font-variant-numeric: tabular-nums; overflow-wrap: anywhere; }
.summary-price-value { display: inline-block; animation: nt-summary-tick 200ms var(--nt-ease-spring-soft) backwards; }
@keyframes nt-summary-tick { from { opacity: 0.45; transform: translateY(4px); } to { opacity: 1; transform: translateY(0); } }
.summary-price > .summary-price-unit { margin-left: 6px; color: var(--ui-text-muted); font-size: 13px; font-weight: 400; }
.summary-original { font-size: 12px; color: var(--ui-text-muted); text-decoration: line-through; margin-top: 4px; font-variant-numeric: tabular-nums; }
.summary-references { display: flex; flex-wrap: wrap; gap: 4px 12px; margin-top: 6px; color: var(--ui-text-muted); font-size: 11.5px; line-height: 1.5; }

.quantity-row { margin-top: 14px; border-top: 1px solid var(--ui-border); padding-top: 14px; display: flex; align-items: center; justify-content: space-between; gap: 12px; font-size: 13px; }
.quantity-row label { display: block; font-weight: 500; color: var(--ui-text-primary); }
.summary-stock { margin-top: 2px; font-size: 11.5px; color: var(--ui-text-muted); }
.quantity-control { display: flex; min-height: 40px; overflow: hidden; border: 1px solid var(--ui-border-strong); border-radius: 8px; transition: border-color var(--nt-motion-fast, 120ms) var(--nt-motion-ease, ease-out), box-shadow var(--nt-motion-fast, 120ms) var(--nt-motion-ease, ease-out); }
.quantity-control:focus-within { border-color: var(--ui-accent); box-shadow: 0 0 0 3px color-mix(in srgb, var(--ui-accent) 18%, transparent); }
.quantity-control button { display: grid; place-items: center; width: 38px; border-radius: 0; transition: background-color var(--nt-motion-fast, 120ms) var(--nt-motion-ease, ease-out), color var(--nt-motion-fast, 120ms) var(--nt-motion-ease, ease-out); }
.quantity-control button:hover:not(:disabled) { background: var(--ui-bg-soft); }
.quantity-control button:active:not(:disabled) { background: var(--ui-bg-muted); }
.quantity-control button:focus-visible { outline: none; background: var(--ui-accent-soft); color: var(--ui-accent); }
.quantity-control button:disabled { color: var(--ui-text-muted); opacity: .5; cursor: not-allowed; }
.quantity-control input { width: 40px; text-align: center; background: transparent; border: 0; border-left: 1px solid var(--ui-border); border-right: 1px solid var(--ui-border); font-size: 13px; font-variant-numeric: tabular-nums; }
.quantity-control input:focus-visible { outline: none; box-shadow: none; border-color: var(--ui-border); }

.purchase-primary, .purchase-secondary { width: 100%; min-height: 44px; display: flex; align-items: center; justify-content: center; gap: 8px; border-radius: 10px; font-size: 14px; font-weight: 600; transition: background-color var(--nt-motion-fast, 120ms) var(--nt-motion-ease, ease-out), border-color var(--nt-motion-fast, 120ms) var(--nt-motion-ease, ease-out), color var(--nt-motion-fast, 120ms) var(--nt-motion-ease, ease-out), transform var(--nt-duration-rebound, 480ms) var(--nt-ease-spring); }
.purchase-primary { margin-top: 14px; }
.purchase-secondary { border: 1px solid var(--ui-border-strong); color: var(--ui-text-secondary); margin-top: 10px; }
.purchase-secondary:hover:not(:disabled) { background: var(--ui-bg-soft); color: var(--ui-text-primary); }
.purchase-primary:active:not(:disabled), .purchase-secondary:active:not(:disabled) { transform: scale(0.985); transition-duration: var(--nt-duration-press, 80ms); }
.purchase-primary:disabled, .purchase-secondary:disabled { cursor: not-allowed; }
.purchase-secondary:disabled { color: var(--ui-text-muted); background: var(--ui-bg-soft); border-color: var(--ui-border); opacity: .6; }
.summary-secure { display: flex; align-items: center; justify-content: center; gap: 6px; margin-top: 10px; font-size: 11.5px; color: var(--ui-text-muted); }

.purchase-message { display: flex; gap: 8px; align-items: start; padding: 10px 12px; border-radius: 8px; border: 1px solid var(--ui-border); font-size: 12px; line-height: 1.6; margin: 12px 0 0; color: var(--ui-text-muted); }
.purchase-message svg { flex: none; margin-top: 2px; }
.purchase-message.warning { color: var(--nt-warning-ink); background: var(--nt-warning-bg); border-color: var(--nt-warning-border); }

.purchase-content { padding-top: 12px; border-top: 1px solid var(--ui-border); }
.purchase-content :deep(.prose) { font-size: 13.5px; line-height: 1.75; }
.purchase-content :deep(img) { max-width: 100%; height: auto; border-radius: 8px; }
.purchase-content :deep(pre) { overflow-x: auto; }
.purchase-content :deep(table) { display: block; overflow-x: auto; }
.purchase-content :deep(a) { overflow-wrap: anywhere; }
.purchase-related { padding-top: 12px; border-top: 1px solid var(--ui-border); }
.purchase-resources { display: grid; grid-template-columns: minmax(0, 1fr) minmax(0, 1fr); gap: 16px; }
.resource-group { min-width: 0; }
.resource-heading { display: flex; justify-content: space-between; align-items: center; gap: 8px; margin-bottom: 10px; }
.resource-heading h3 { display: flex; align-items: center; gap: 6px; font-size: 13px; font-weight: 600; }
.resource-heading h3 svg { color: var(--ui-text-secondary); }
.resource-heading > a { display: inline-flex; align-items: center; gap: 3px; color: var(--ui-accent); font-size: 12px; flex: none; }
.resource-state { border: 1px solid var(--ui-border); border-radius: 8px; padding: 12px; color: var(--ui-text-muted); font-size: 12px; line-height: 1.6; }
.related-grid { display: grid; grid-template-columns: minmax(0, 1fr); gap: 10px; }
.notice-list { display: flex; flex-direction: column; gap: 8px; }
.notice-card, .related-card { border: 1px solid var(--ui-border); border-radius: 8px; background: transparent; transition: border-color var(--nt-motion-fast, 120ms) var(--nt-motion-ease, ease-out), background-color var(--nt-motion-fast, 120ms) var(--nt-motion-ease, ease-out); }
.notice-card { display: flex; justify-content: space-between; align-items: start; gap: 12px; padding: 12px; }
.notice-card:hover, .related-card:hover { border-color: var(--ui-border-strong); background: var(--ui-bg-soft); }
.notice-card h4, .related-card h4 { color: var(--ui-text-primary); font-size: 13px; line-height: 1.5; font-weight: 500; overflow-wrap: anywhere; }
.notice-card p, .related-card p { font-size: 12px; line-height: 1.6; margin-top: 4px; color: var(--ui-text-muted); }
.notice-card time, .related-card time { display: block; font-size: 11.5px; color: var(--ui-text-muted); margin-top: 6px; }
.notice-card > svg { flex: none; color: var(--ui-text-muted); margin-top: 2px; }
.notice-error button { display: inline-flex; align-items: center; gap: 4px; min-height: 32px; font-size: 12px; color: var(--ui-accent); margin-top: 6px; }
.related-card { overflow: hidden; display: flex; }
.related-card > img { width: 84px; height: auto; object-fit: cover; flex: none; }
.related-card > div { padding: 12px; min-width: 0; }
.related-card h4 { display: flex; gap: 6px; align-items: start; }
.related-card h4 svg { flex: none; margin-top: 2px; color: var(--ui-text-muted); }

.purchase-empty { display: flex; flex-direction: column; align-items: center; padding: 80px 24px; gap: 16px; color: var(--ui-text-muted); text-align: center; }
.purchase-empty h1 { font-size: 20px; font-weight: 500; color: var(--ui-text-primary); }
.purchase-empty button { max-width: 192px; }
.purchase-skeleton { border-radius: 12px; background: var(--ui-bg-soft); animation: purchase-pulse 1.4s ease-in-out infinite; }
.title-skeleton { width: 48%; height: 32px; margin: 16px 0 20px; }
.panel-skeleton { height: 380px; }

.nt-purchase-page :deep(svg) { stroke-width: 1.6; }
button:focus-visible, a:focus-visible, summary:focus-visible { outline: 2px solid var(--ui-accent); outline-offset: 2px; }
@media (forced-colors: active) { .quantity-control:focus-within { outline: 2px solid Highlight; outline-offset: 1px; box-shadow: none; } }
@keyframes purchase-pulse { 50% { opacity: .6; } }
@keyframes purchase-in { from { opacity: 0; transform: translateY(4px); } to { opacity: 1; transform: none; } }

.inline-checkout { scroll-margin-top: 76px; }
.inline-checkout:focus { outline: none; }
.inline-plan-review { display: flex; align-items: center; justify-content: space-between; flex-wrap: wrap; gap: 8px 12px; padding-bottom: 12px; margin-bottom: 12px; border-bottom: 1px solid var(--ui-border); font-size: 13px; line-height: 1.5; }
.inline-plan-summary { font-weight: 500; color: var(--ui-text-primary); min-width: 0; overflow-wrap: anywhere; }
.inline-plan-review button { display: inline-flex; align-items: center; gap: 5px; min-height: 32px; padding: 2px 8px; border-radius: 8px; color: var(--ui-accent); font-size: 12.5px; font-weight: 500; }
.inline-plan-review button:hover:not(:disabled) { background: var(--ui-accent-soft); }
.inline-plan-review button:disabled { opacity: .5; cursor: not-allowed; }

.nt-step-forward-enter-active,
.nt-step-backward-enter-active { transition: opacity 200ms var(--nt-ease-emphasized), transform 240ms var(--nt-ease-spring-soft); }
.nt-step-forward-leave-active,
.nt-step-backward-leave-active { display: none; }
.nt-step-forward-enter-from { opacity: 0; transform: translateX(14px); }
.nt-step-backward-enter-from { opacity: 0; transform: translateX(-14px); }

@media (max-width: 1050px) and (min-width: 851px) {
  .purchase-grid { grid-template-columns: minmax(0, 1fr) 320px; gap: 16px; }
  .purchase-main, .purchase-summary { padding: 16px; }
  .purchase-options { grid-template-columns: repeat(2, minmax(0, 1fr)); }
}
@media (max-width: 850px) {
  .purchase-grid { grid-template-columns: minmax(0, 1fr); gap: 16px; }
  .purchase-summary { position: static; }
  .purchase-resources { grid-template-columns: minmax(0, 1fr); }
}
@media (max-width: 768px) {
  .nt-purchase-page { padding: 12px 16px calc(92px + env(safe-area-inset-bottom)); }
  .purchase-topline { flex-wrap: wrap; gap: 8px 12px; }
  .purchase-steps { width: 100%; justify-content: flex-start; gap: 6px; font-size: 11.5px; }
  .purchase-steps .step-connector { flex: 1; min-width: 10px; max-width: 36px; }
  .purchase-heading h1 { font-size: 20px; }
  .purchase-product-image { width: 36px; height: 36px; border-radius: 8px; }
  .purchase-main, .purchase-summary { padding: 16px; border-radius: 16px; }
  .purchase-variant-features { grid-template-columns: minmax(0, 1fr); }
  .purchase-collapsible > summary { min-height: 44px; }
  .quantity-control { min-height: 44px; }
  .quantity-control button { width: 44px; }
  .inline-plan-review button { min-height: 44px; }
}
@media (max-width: 480px) {
  .purchase-options { grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 8px; }
  .purchase-option { padding: 12px; }
  .option-price { font-size: 18px; }
  .purchase-count { display: none; }
  .purchase-fulfillment-strip { flex-direction: column; align-items: flex-start; gap: 6px; }
  .fulfillment-strip-steps { flex-direction: column; align-items: flex-start; gap: 5px; }
  .fulfillment-step-arrow { display: none; }
}
@media (max-width: 360px) {
  .purchase-options { grid-template-columns: minmax(0, 1fr); }
}
@media (prefers-reduced-motion: reduce) {
  .nt-purchase-page, .summary-price-value, .selected .option-check svg, .purchase-skeleton { animation: none; }
  .purchase-option, .purchase-primary, .purchase-secondary, .purchase-steps li, .purchase-steps .step-badge, .purchase-steps .step-connector, .purchase-product-image, .purchase-collapsible > summary > svg, .nt-step-forward-enter-active, .nt-step-backward-enter-active { transition: none; }
  .nt-step-forward-enter-from, .nt-step-backward-enter-from, .purchase-option:hover, .purchase-option:active, .purchase-primary:active, .purchase-secondary:active { transform: none; }
}
</style>

<style>
.nt-purchase-mobile-bar { display: none; }
@media (max-width: 768px) {
  .nt-purchase-mobile-bar {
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
  .nt-mobile-purchase-info { min-width: 0; flex: 1; }
  .nt-mobile-purchase-info strong { display: block; font-size: 19px; line-height: 1.2; font-weight: 650; color: var(--ui-text-primary); overflow-wrap: anywhere; font-variant-numeric: tabular-nums; }
  .nt-mobile-purchase-info span { display: block; margin-top: 2px; font-size: 11.5px; color: var(--ui-text-muted); overflow: hidden; white-space: nowrap; text-overflow: ellipsis; }
  .nt-mobile-purchase-action { display: inline-flex; align-items: center; justify-content: center; gap: 6px; min-height: 44px; max-width: 58%; flex: none; padding: 10px 16px; border-radius: 10px; font-size: 13.5px; font-weight: 600; white-space: nowrap; }
  .nt-mobile-purchase-action:disabled { cursor: not-allowed; }
}
</style>
