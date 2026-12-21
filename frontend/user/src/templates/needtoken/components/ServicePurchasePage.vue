<template>
  <div class="nt-offer-page" data-offer-onescreen>
    <div v-if="loading" class="nt-offer-loading" role="status" :aria-label="t('needtoken.common.loading')">
      <div class="nt-offer-skeleton nt-offer-skeleton--back" />
      <div class="nt-offer-skeleton nt-offer-skeleton--card" />
    </div>

    <template v-else-if="product">
      <!-- 顶部极简返回栏 -->
      <div class="nt-offer-topbar">
        <RouterLink :to="backToListTo" class="nt-offer-back">
          <ArrowLeft :size="15" aria-hidden="true" />
          <span>{{ t('needtoken.offerPage.backToCatalog') }}</span>
        </RouterLink>
      </div>

      <!-- 居中统一宽体圆角一体大卡（桌面左 62% 商品详情与流程 + 右 38% 一体化即时结账） -->
      <div class="nt-offer-shell" data-offer-card>
        <span class="nt-offer-shell-sheen" aria-hidden="true" />

        <!-- 移动端精简顶部标题条（仅 <=960px 呈现，使标题→结账区→详情流程自然连贯） -->
        <header class="nt-offer-mobile-header">
          <div class="nt-offer-title-row">
            <span class="nt-offer-brand-mark" aria-hidden="true">
              <ProductBrandMark :brand="brand" />
            </span>
            <h2 class="nt-offer-title nt-offer-title--mobile">
              {{ titleParts.before }}<span v-if="titleParts.tier" class="nt-offer-tier" :data-tier="titleParts.plan">{{ titleParts.tier }}</span>{{ titleParts.after }}
            </h2>
          </div>
          <div class="nt-offer-meta-row">
            <span class="nt-offer-meta-primary">{{ metaSummaryText }}</span>
            <span v-if="officialChipText" class="nt-offer-official-chip">
              {{ t('needtoken.homeLibrary.officialChip', { price: officialChipText }) }}
            </span>
            <span class="nt-offer-stock-badge" :class="`is-${stockBadge.state}`">
              <CheckCircle2 v-if="stockBadge.state === 'available'" :size="13" aria-hidden="true" />
              <AlertCircle v-else-if="stockBadge.state === 'low'" :size="13" aria-hidden="true" />
              <XCircle v-else :size="13" aria-hidden="true" />
              <span>{{ stockBadgeText }}</span>
            </span>
          </div>
        </header>

        <!-- 左侧：标题氛围舞台 + 多规格 Chip（>4 规格时）+ 键值表 + 信任保障条 + 3 步流光流程胶囊 -->
        <section class="nt-offer-detail" :aria-label="t('needtoken.purchaseServices.productInfo')">
          <!-- 顶部标题 + 元信息胶囊 + 右上点阵微光 & 原创 PlanArtwork 舞台 -->
          <header class="nt-offer-hero">
            <div class="nt-offer-hero-copy">
              <div class="nt-offer-title-row">
                <span class="nt-offer-brand-mark" aria-hidden="true">
                  <ProductBrandMark :brand="brand" />
                </span>
                <h1 class="nt-offer-title">
                  {{ titleParts.before }}<span v-if="titleParts.tier" class="nt-offer-tier" :data-tier="titleParts.plan">{{ titleParts.tier }}</span>{{ titleParts.after }}
                </h1>
              </div>

              <div class="nt-offer-meta-row">
                <span class="nt-offer-meta-primary">{{ metaSummaryText }}</span>
                <span v-if="officialChipText" class="nt-offer-official-chip">
                  {{ t('needtoken.homeLibrary.officialChip', { price: officialChipText }) }}
                </span>
                <span class="nt-offer-stock-badge" :class="`is-${stockBadge.state}`">
                  <CheckCircle2 v-if="stockBadge.state === 'available'" :size="13" aria-hidden="true" />
                  <AlertCircle v-else-if="stockBadge.state === 'low'" :size="13" aria-hidden="true" />
                  <XCircle v-else :size="13" aria-hidden="true" />
                  <span>{{ stockBadgeText }}</span>
                </span>
              </div>
            </div>

            <div class="nt-offer-stage" aria-hidden="true">
              <span class="nt-offer-stage-dots" />
              <span class="nt-offer-stage-glow" />
              <div class="nt-offer-stage-art">
                <img
                  v-if="brand === 'unknown' && images[0] && !imageFailed"
                  :src="images[0]"
                  alt=""
                  class="nt-offer-stage-img"
                  @error="imageFailed = true"
                />
                <PlanArtwork v-else :plan="plan" :brand="brand" />
              </div>
            </div>
          </header>

          <!-- 失效 SKU 提示 -->
          <p v-if="requestedSkuInvalid" class="nt-offer-warning-banner" role="alert">
            <Info :size="15" aria-hidden="true" />
            <span>{{ t('needtoken.purchaseServices.expiredSelection') }}</span>
          </p>

          <!-- >4 规格或二维轴时，在左侧标题下方呈现极紧凑规格 Chip 栏 -->
          <div v-if="skuLayoutMode === 'left_chips' && activeSkus.length > 1" class="nt-offer-left-skus" role="group" :aria-label="t('productDetail.skuTitle')">
            <button
              v-for="sku in activeSkus"
              :key="sku.id"
              type="button"
              class="nt-offer-sku-chip"
              :class="{ 'is-selected': normalizeSkuId(sku.id) === selectedSkuId, 'is-unavailable': !isOptionPurchasable(sku) }"
              :disabled="checkoutLocked"
              :aria-pressed="normalizeSkuId(sku.id) === selectedSkuId"
              @click="selectSku(sku)"
            >
              <span>{{ skuDisplayText(sku) }}</span>
              <small v-if="isKnownPurchasePrice(skuCatalogPrice(sku))">{{ formatCompactPrice(skuCatalogPrice(sku)) }}</small>
            </button>
          </div>

          <!-- 左标签右要点：3 组高密度结构化键值表 -->
          <dl class="nt-offer-specs" data-offer-specs>
            <!-- 行 1：套餐权益 -->
            <div class="nt-offer-spec-row">
              <dt>{{ t('needtoken.offerPage.labels.benefits') }}</dt>
              <dd>
                <ul class="nt-offer-bullet-list">
                  <li v-for="(item, idx) in benefitBullets" :key="`b-${idx}`">
                    <Sparkles :size="14" class="nt-offer-bullet-icon is-accent" aria-hidden="true" />
                    <span>{{ item }}</span>
                  </li>
                  <li v-if="extraBenefitCount > 0 || descriptionSplit.truncated" class="nt-offer-bullet-more">
                    <button type="button" class="nt-offer-inline-trigger" @click="detailsModalOpen = true">
                      <span>{{ t('needtoken.offerPage.viewMoreBenefits') }}</span>
                      <ArrowUpRight :size="12" aria-hidden="true" />
                    </button>
                  </li>
                </ul>
              </dd>
            </div>

            <!-- 行 2：买家须知 -->
            <div class="nt-offer-spec-row">
              <dt>{{ t('needtoken.offerPage.labels.notices') }}</dt>
              <dd>
                <ul class="nt-offer-bullet-list">
                  <li v-for="notice in offerNotices" :key="notice.key">
                    <Info v-if="notice.icon === 'info'" :size="14" class="nt-offer-bullet-icon is-warn" aria-hidden="true" />
                    <CheckCircle2 v-else-if="notice.icon === 'check'" :size="14" class="nt-offer-bullet-icon is-accent" aria-hidden="true" />
                    <Wrench v-else :size="14" class="nt-offer-bullet-icon is-muted" aria-hidden="true" />
                    <span class="nt-offer-notice-copy">
                      <span>{{ t(notice.key) }}</span>
                      <template v-if="notice.links?.length">
                        <RouterLink
                          v-for="tool in notice.links"
                          :key="tool.to"
                          :to="tool.to"
                          class="nt-offer-tool-chip"
                        >
                          <span>{{ t(tool.labelKey) }}</span>
                          <ArrowUpRight :size="11" aria-hidden="true" />
                        </RouterLink>
                      </template>
                    </span>
                  </li>
                </ul>
              </dd>
            </div>

            <!-- 行 3：售后条款 -->
            <div class="nt-offer-spec-row">
              <dt>{{ t('needtoken.offerPage.labels.afterSales') }}</dt>
              <dd>
                <ul class="nt-offer-bullet-list">
                  <li v-for="afterKey in offerAfterSales.keys" :key="afterKey">
                    <ShieldCheck :size="14" class="nt-offer-bullet-icon is-warn" aria-hidden="true" />
                    <span>{{ t(afterKey) }}</span>
                  </li>
                </ul>
                <p v-if="offerAfterSales.showBrandSignature" class="nt-offer-signature">
                  <span class="nt-offer-signature-dash" aria-hidden="true">—</span>
                  <span>{{ t('needtoken.offerPage.brandSignature') }}</span>
                  <Sparkles :size="13" class="nt-offer-signature-icon" aria-hidden="true" />
                </p>
              </dd>
            </div>
          </dl>

          <!-- 底部 3 项横向信任保障条 -->
          <div class="nt-offer-trust-bar" data-offer-trust-bar>
            <RouterLink to="/terms" class="nt-offer-trust-item">
              <ShieldCheck :size="15" class="nt-offer-trust-icon" aria-hidden="true" />
              <strong>{{ t('needtoken.offerPage.trust.warrantyTitle') }}</strong>
              <span>{{ t('needtoken.offerPage.trust.warrantySub') }}</span>
            </RouterLink>

            <button
              type="button"
              class="nt-offer-trust-item is-interactive"
              :class="{ 'is-filled': Boolean(invoiceStore.request) }"
              data-offer-invoice-trigger
              :disabled="checkoutLocked"
              @click="invoiceStore.openEditor()"
            >
              <CheckCircle2 v-if="invoiceStore.request" :size="15" class="nt-offer-trust-icon" aria-hidden="true" />
              <ReceiptText v-else :size="15" class="nt-offer-trust-icon" aria-hidden="true" />
              <strong>{{ invoiceStore.request ? t('needtoken.offerPage.trust.invoiceFilled') : t('needtoken.offerPage.trust.invoiceTitle') }}</strong>
              <span class="nt-offer-trust-sub" :title="invoiceStore.request?.title || undefined">
                {{ invoiceStore.request ? invoiceStore.request.title : t('needtoken.offerPage.trust.invoiceSub') }}
              </span>
            </button>

            <button
              type="button"
              class="nt-offer-trust-item is-interactive"
              data-offer-support-trigger
              @click="openSupport"
            >
              <MessageCircle :size="15" class="nt-offer-trust-icon" aria-hidden="true" />
              <strong>{{ t('needtoken.offerPage.trust.supportTitle') }}</strong>
              <span>{{ t('needtoken.offerPage.trust.supportSub') }}</span>
            </button>
          </div>

          <!-- 最下方独立圆角 3 步动效流程胶囊条 -->
          <OfferFlowStrip :kind="fulfillmentPreviewKind" />
        </section>

        <!-- 右侧：一体化即时结账栏 -->
        <OfferCheckoutPane
          :selected-sku-id="selectedSkuId"
          :active-skus="activeSkus"
          :sku-layout-mode="skuLayoutMode"
          :sku-display-text="skuDisplayText"
          :is-option-purchasable="isOptionPurchasable"
          :current-unit-price="currentUnitPrice"
          :original-unit-price="selectedSku?.price_amount"
          :has-selected-discount="hasSelectedDiscount"
          :show-member-badge="showSelectedSkuMemberBadge"
          :has-wholesale-active="hasSelectedSkuWholesalePrice"
          :price-suffix="priceSuffixClean"
          :quantity="quantity"
          :quantity-effective-min="quantityEffectiveMin"
          :quantity-effective-limit="quantityEffectiveLimit"
          :requires-login="requiresLogin"
          :can-order="canOrder"
          :cannot-purchase-reason="cannotPurchaseReason"
          :purchase-warning="purchaseWarning"
          :login-redirect-target="loginRedirectTarget"
          :fulfillment-kind="fulfillmentPreviewKind"
          :region-discounts="regionDiscountsConfig"
          :selected-region-code="selectedRegionCode"
          @select-sku="selectSku"
          @select-region="selectRegion"
          @clear-region="clearRegionSelection"
          @update:quantity="quantity = $event"
          @quantity-input="handleQuantityInput"
          @open-support="openSupport"
          @pending-change="inlineSubmitting = $event"
          @order-created="inlineOrderCreated = $event"
          @guest-email-change="checkoutGuestEmail = $event"
        />
      </div>

      <!-- 大卡外下方极简一行「相关说明」链接条 -->
      <nav class="nt-offer-footer-links" :aria-label="t('needtoken.offerPage.relatedBarLabel')">
        <span class="nt-offer-footer-label">{{ t('needtoken.offerPage.relatedBarLabel') }}</span>
        <RouterLink v-for="post in relatedPosts.slice(0, 3)" :key="post.id" :to="`/blog/${post.slug}`" class="nt-offer-footer-link">
          {{ getLocalizedText(post.title) }}
        </RouterLink>
        <button v-if="hasRichDetails" type="button" class="nt-offer-footer-link is-emphasis" data-offer-rich-details-trigger @click="detailsModalOpen = true">
          {{ t('needtoken.offerPage.fullProductDetails') }}
        </button>
        <RouterLink to="/blog" class="nt-offer-footer-link">{{ t('needtoken.purchaseServices.allGuides') }}</RouterLink>
        <RouterLink to="/faq" class="nt-offer-footer-link">{{ t('needtoken.nav.faq') }}</RouterLink>
        <RouterLink to="/notice" class="nt-offer-footer-link">{{ t('needtoken.purchaseServices.notices') }}</RouterLink>
        <RouterLink to="/guest/orders" class="nt-offer-footer-link">{{ t('needtoken.catalogServices.orders') }}</RouterLink>
      </nav>

      <!-- Headless 发票弹窗（由左侧信任条「可开发票」直接唤起，零占右侧结账区高度） -->
      <InvoiceRequestEditor headless :email="checkoutGuestEmail || userAuthStore.user?.email" :disabled="checkoutLocked" />

      <!-- 完整商品富文本说明弹窗（安全收纳历史长图文与完整权益列表，不撑爆首屏大卡） -->
      <DialogRoot v-model:open="detailsModalOpen">
        <DialogPortal>
          <DialogOverlay class="nt-offer-modal-overlay" />
          <DialogContent class="nt-offer-modal-dialog">
            <div class="nt-offer-modal-head">
              <DialogTitle>{{ selectedTitle }} · {{ t('needtoken.purchaseServices.productInfo') }}</DialogTitle>
              <DialogClose :aria-label="t('needtoken.offerPage.closeDetails')"><X :size="18" /></DialogClose>
            </div>
            <div class="nt-offer-modal-body">
              <section v-if="selectedPresentation.features.length" class="nt-offer-modal-section">
                <h3>{{ t('needtoken.offerPage.labels.benefits') }}</h3>
                <ul class="nt-offer-modal-features">
                  <li v-for="(feat, idx) in selectedPresentation.features" :key="idx">
                    <Check :size="14" aria-hidden="true" />
                    <span>{{ feat }}</span>
                  </li>
                </ul>
              </section>
              <section v-if="selectedDescription" class="nt-offer-modal-section">
                <p class="nt-offer-modal-desc">{{ selectedDescription }}</p>
              </section>
              <section v-if="localizedRichContent" class="nt-offer-modal-section">
                <div class="prose dark:prose-invert max-w-none theme-prose" v-html="processHtmlForDisplay(localizedRichContent)" />
              </section>
            </div>
          </DialogContent>
        </DialogPortal>
      </DialogRoot>
    </template>

    <div v-else class="nt-offer-empty" role="status">
      <CircleHelp :size="34" />
      <h1>{{ t('productDetail.notFound') }}</h1>
      <button type="button" class="nt-offer-retry" @click="loadProduct">
        <RotateCw :size="15" />
        <span>{{ t('errorBoundary.retry') }}</span>
      </button>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute, useRouter } from 'vue-router'
import { DialogClose, DialogContent, DialogOverlay, DialogPortal, DialogRoot, DialogTitle } from 'reka-ui'
import {
  AlertCircle,
  ArrowLeft,
  ArrowUpRight,
  Check,
  CheckCircle2,
  CircleHelp,
  Info,
  MessageCircle,
  ReceiptText,
  RotateCw,
  ShieldCheck,
  Sparkles,
  Wrench,
  X,
  XCircle,
} from 'lucide-vue-next'
import { useAppStore } from '../../../stores/app'
import { useBuyNowStore } from '../../../stores/buyNow'
import { useInvoiceRequestStore } from '../../../stores/invoiceRequest'
import { useUserAuthStore } from '../../../stores/userAuth'
import { useProductDetail } from '../../../composables/useProductDetail'
import { usePageSeo } from '../../../composables/usePageSeo'
import { amountToCents } from '../../../utils/money'
import { processHtmlForDisplay } from '../../../utils/content'
import { useDisplayCurrency } from '../composables/useDisplayCurrency'
import { formatServiceMoney } from '../lib/displayMoney'
import { homeCardBrand, homeCardPlan, homeCardPriceSuffix, homeCardTitle } from '../lib/homeCardPresentation'
import {
  resolveOfferAfterSales,
  resolveOfferNotices,
  resolveOfferSkuLayoutMode,
  resolveOfferStockBadgeState,
  splitDescriptionToBullets,
} from '../lib/offerCardPresentation'
import { resolveFulfillmentPreviewKind } from '../lib/purchaseFlowPresentation'
import { isKnownPurchasePrice, resolveRequestedSku } from '../lib/purchaseSelection'
import { serviceDescriptionText } from '../lib/serviceCatalog'
import { serviceSkuPresentation, serviceVariantAxes, serviceVariantLabel } from '../lib/serviceVariants'
import { normalizeNeedtokenSupport } from '../lib/supportConfig'
import ProductBrandMark from './ProductBrandMark.vue'
import PlanArtwork from './PlanArtwork.vue'
import OfferFlowStrip from './OfferFlowStrip.vue'
import OfferCheckoutPane from './OfferCheckoutPane.vue'
import InvoiceRequestEditor from './InvoiceRequestEditor.vue'

const { t } = useI18n()
const route = useRoute()
const router = useRouter()
const appStore = useAppStore()
const userAuthStore = useUserAuthStore()
const buyNowStore = useBuyNowStore()
const invoiceStore = useInvoiceRequestStore()

const requestedSkuInvalid = ref(false)
const inlineSubmitting = ref(false)
const inlineOrderCreated = ref(false)
const checkoutGuestEmail = ref('')
const detailsModalOpen = ref(false)
const imageFailed = ref(false)

const checkoutLocked = computed(() => inlineSubmitting.value || inlineOrderCreated.value)

const {
  getLocalizedText,
  hasSkuPromotionPrice, getSkuPromotionPriceAmount, hasPromotionRules, getPromotionRules,
  formatPromotionRule, normalizeSkuId,
  loading, product, relatedPosts, selectedSkuId, selectedRegionCode, quantity, purchaseWarning, activeSkus, selectedSku,
  regionDiscountsConfig, selectRegion, clearRegionSelection,
  selectedSkuMemberPrice, hasMemberPrice, hasSelectedSkuWholesalePrice, selectedSkuWholesaleFinalPrice,
  selectedSkuWholesaleRules, selectedSkuPromotionFinalPrice, showSelectedSkuMemberBadge,
  isSkuPurchasable, skuStockText, quantityEffectiveLimit, quantityEffectiveMin, handleQuantityInput,
  requiresLogin, canPurchase, cannotPurchaseReason, backToListTo, images,
  prepareBuyNow, loadProduct,
} = useProductDetail({
  onLoaded: () => {
    applyRequestedSku()
  },
})

const { format, isConverted } = useDisplayCurrency()
const formatCompactPrice = (amount: unknown) => {
  const result = format(amount)
  return result === null ? '' : `${isConverted.value ? '≈' : ''}${result}`
}

const skuPresentation = (sku: any) => serviceSkuPresentation(sku, appStore.locale)
const selectedPresentation = computed(() => skuPresentation(selectedSku.value))
const selectedTitle = computed(() => selectedPresentation.value.title || getLocalizedText(product.value?.title))
const titleParts = computed(() => homeCardTitle(selectedTitle.value))
const brand = computed(() => product.value ? homeCardBrand(product.value, selectedSku.value, appStore.locale) : 'unknown')
const plan = computed(() => homeCardPlan(selectedTitle.value, selectedSku.value, appStore.locale))
const priceSuffixClean = computed(() => homeCardPriceSuffix(selectedPresentation.value.priceSuffix))
const selectedDescription = computed(() => selectedPresentation.value.description || serviceDescriptionText(getLocalizedText(product.value?.description)))
const localizedRichContent = computed(() => getLocalizedText(product.value?.content))
const fulfillmentPreviewKind = computed(() => resolveFulfillmentPreviewKind(product.value))

const variantAxes = computed(() => serviceVariantAxes(activeSkus.value, appStore.locale))
const skuLayoutMode = computed(() => resolveOfferSkuLayoutMode(activeSkus.value.length, variantAxes.value.length))

const skuDisplayText = (sku: any) => serviceVariantLabel(
  sku,
  appStore.locale,
  t('needtoken.variants.optionNumber', {
    number: activeSkus.value.findIndex((item: any) => normalizeSkuId(item.id) === normalizeSkuId(sku.id)) + 1,
  }),
)

// 左侧元信息行（周期/规格 · 交付模式 + 官方参考价 + 实时库存状态）
const metaSummaryText = computed(() => {
  const modeText = t(`needtoken.offerPage.deliveryModes.${fulfillmentPreviewKind.value}`)
  const skuLabel = selectedSku.value ? serviceVariantLabel(selectedSku.value, appStore.locale, '') : ''
  const parts: string[] = []
  if (skuLabel && !selectedTitle.value.toLowerCase().includes(skuLabel.toLowerCase())) {
    parts.push(skuLabel)
  } else if (priceSuffixClean.value) {
    parts.push(t('needtoken.offerPage.perPeriodTag', { unit: priceSuffixClean.value }))
  }
  parts.push(modeText)
  return parts.join(' · ')
})

const officialReference = computed(() => (
  selectedPresentation.value.officialPriceUsd
    ? formatServiceMoney(selectedPresentation.value.officialPriceUsd, 'USD', appStore.locale)
    : ''
))
const officialChipText = computed(() => (
  officialReference.value && priceSuffixClean.value
    ? `${officialReference.value}/${priceSuffixClean.value}`
    : officialReference.value
))

const stockBadge = computed(() => resolveOfferStockBadgeState(product.value, selectedSku.value))
const stockBadgeText = computed(() => {
  if (!selectedSku.value) return t('productDetail.skuRequired')
  if (stockBadge.value.state === 'sold_out') return t('productDetail.skuStockOut')
  if (stockBadge.value.showCount || stockBadge.value.state === 'low') {
    return skuStockText(selectedSku.value)
  }
  return t('needtoken.offerPage.stockPurchasable')
})

// 左侧结构化键值表数据（严格去重、不撑破首屏）
const descriptionSplit = computed(() => splitDescriptionToBullets(selectedDescription.value, 3, 76))
const benefitBullets = computed(() => {
  const list: string[] = []
  if (selectedPresentation.value.features.length > 0) {
    list.push(...selectedPresentation.value.features.slice(0, 3))
  } else if (descriptionSplit.value.items.length > 0) {
    list.push(...descriptionSplit.value.items)
  } else {
    list.push(t(`needtoken.offerPage.defaultBenefits.${fulfillmentPreviewKind.value}`))
  }

  if (product.value && hasPromotionRules(product.value)) {
    const firstRule = getPromotionRules(product.value)[0]
    if (firstRule && list.length < 4) list.push(formatPromotionRule(firstRule))
  } else if (selectedSkuWholesaleRules.value.length > 0 && list.length < 4) {
    const firstTier = selectedSkuWholesaleRules.value[0]
    if (firstTier) {
      list.push(t('products.wholesaleTier', {
        count: Number(firstTier.min_quantity || 0),
        price: formatCompactPrice(firstTier.unit_price) || String(firstTier.unit_price || ''),
      }))
    }
  }
  return list
})

const extraBenefitCount = computed(() => Math.max(0, selectedPresentation.value.features.length - 3))
const hasRichDetails = computed(() => Boolean(localizedRichContent.value || extraBenefitCount.value > 0 || descriptionSplit.value.truncated))

const offerNotices = computed(() => resolveOfferNotices(
  fulfillmentPreviewKind.value,
  brand.value,
  appStore.isResellerTenant,
))
const offerAfterSales = computed(() => resolveOfferAfterSales(
  fulfillmentPreviewKind.value,
  appStore.isResellerTenant,
))

// 价格与可购性计算
const isOptionPurchasable = (sku: any) => (
  isKnownPurchasePrice(sku?.price_amount) &&
  isKnownPurchasePrice(skuCatalogPrice(sku)) &&
  sku?.is_sold_out !== true &&
  sku?.stock_status !== 'out_of_stock' &&
  isSkuPurchasable(sku)
)
const skuCatalogPrice = (sku: any) => (hasSkuPromotionPrice(sku) ? getSkuPromotionPriceAmount(sku) : sku.price_amount)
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
const canOrder = computed(() => (
  canPurchase.value &&
  Boolean(selectedSku.value) &&
  isKnownPurchasePrice(currentUnitPrice.value) &&
  isOptionPurchasable(selectedSku.value) &&
  !requestedSkuInvalid.value
))

const loginRedirectTarget = computed(() => ({
  path: '/auth/login',
  query: {
    redirect: router.resolve({
      path: route.path,
      query: { ...route.query, sku: selectedSkuId.value ? String(selectedSkuId.value) : undefined },
    }).fullPath,
  },
}))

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
  if (loading.value || !product.value || checkoutLocked.value) return
  applyRequestedSku()
})

watch(images, () => { imageFailed.value = false })

const selectSku = (sku: any) => {
  if (checkoutLocked.value) return
  if (!activeSkus.value.some((item: any) => normalizeSkuId(item.id) === normalizeSkuId(sku.id))) return
  selectedSkuId.value = normalizeSkuId(sku.id)
  requestedSkuInvalid.value = false
  void router.replace({ query: { ...route.query, sku: String(selectedSkuId.value) } })
}

// 一屏一体核心联动：只要处于可购且非会员拦截状态，自动实时同步单品草稿到 buyNowStore
watch(
  () => [product.value?.id, selectedSkuId.value, selectedRegionCode.value, quantity.value, canOrder.value, requiresLogin.value, checkoutLocked.value],
  () => {
    if (checkoutLocked.value) return
    if (product.value && !requiresLogin.value && canOrder.value) {
      prepareBuyNow()
    } else if (!loading.value) {
      buyNowStore.clear()
    }
  },
  { immediate: true },
)

const supportConfig = computed(() => normalizeNeedtokenSupport(
  appStore.isResellerTenant ? undefined : appStore.config?.needtoken_support,
  !appStore.isResellerTenant,
))

function openSupport() {
  if (supportConfig.value.enabled && typeof window !== 'undefined') {
    window.dispatchEvent(new CustomEvent('nt:open-support'))
    return
  }
  void router.push('/faq')
}
</script>

<style scoped>
.nt-offer-page {
  width: min(1140px, 100%);
  margin: 0 auto;
  padding: 16px 24px 36px;
}

/* 顶部极简返回链 */
.nt-offer-topbar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  margin-bottom: 14px;
}
.nt-offer-back {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  min-height: 28px;
  color: var(--ui-text-muted);
  font-size: 13px;
  font-weight: 500;
  transition: color var(--nt-motion-fast, 120ms) var(--nt-motion-ease);
}
.nt-offer-back:hover { color: var(--ui-text-primary); }

/* 统一宽体圆角一体大卡（左 62% 右 38%，共用外框与极细竖分隔线） */
.nt-offer-shell {
  position: relative;
  display: grid;
  grid-template-columns: minmax(0, 1.58fr) minmax(356px, 1fr);
  overflow: hidden;
  border: 1px solid var(--nt-offer-shell-border);
  border-radius: 20px;
  background: var(--nt-offer-shell-bg);
  box-shadow: var(--nt-card-shadow);
  animation: nt-offer-enter 260ms var(--nt-ease-spring-soft) backwards;
}
@keyframes nt-offer-enter {
  from { opacity: 0; transform: translateY(10px); }
  to { opacity: 1; transform: none; }
}

.nt-offer-shell-sheen {
  position: absolute;
  top: 0;
  left: 12%;
  right: 12%;
  height: 1px;
  background: var(--nt-offer-top-sheen);
  pointer-events: none;
  z-index: 2;
}

.nt-offer-mobile-header {
  display: none;
}

.nt-offer-detail {
  display: flex;
  flex-direction: column;
  min-width: 0;
  padding: 26px 28px 24px;
  border-right: 1px solid var(--nt-offer-divider);
}

/* 左侧顶部标题 + 点阵微光氛围舞台 */
.nt-offer-hero {
  position: relative;
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 16px;
  padding-bottom: 18px;
  border-bottom: 1px solid var(--nt-offer-divider);
}

.nt-offer-hero-copy {
  position: relative;
  z-index: 1;
  min-width: 0;
  flex: 1;
}

.nt-offer-title-row {
  display: flex;
  align-items: center;
  gap: 10px;
  min-width: 0;
}

.nt-offer-brand-mark {
  display: inline-grid;
  place-items: center;
  width: 26px;
  height: 26px;
  flex: none;
}

.nt-offer-title {
  margin: 0;
  color: var(--ui-text-primary);
  font-size: clamp(21px, 2.1vw, 26px);
  font-weight: 660;
  line-height: 1.25;
  letter-spacing: -0.02em;
  overflow-wrap: anywhere;
}
.nt-offer-tier { color: var(--nt-tier-default); font-weight: 560; }
.nt-offer-tier[data-tier="5x"] { color: var(--nt-tier-5x); }
.nt-offer-tier[data-tier="20x"] { color: var(--nt-tier-20x); }
.nt-offer-tier[data-tier="50x"] { color: var(--nt-tier-50x); }

.nt-offer-meta-row {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 8px 10px;
  margin-top: 10px;
  font-size: 12.5px;
  color: var(--ui-text-secondary);
}
.nt-offer-meta-primary {
  color: var(--ui-text-secondary);
}
.nt-offer-official-chip {
  display: inline-flex;
  align-items: center;
  padding: 2px 8px;
  border: 1px solid var(--nt-offer-divider);
  border-radius: 7px;
  background: var(--nt-offer-note-bg);
  color: var(--ui-text-secondary);
  font-size: 11.5px;
  font-weight: 500;
  font-variant-numeric: tabular-nums;
}
.nt-offer-stock-badge {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  font-size: 12px;
  font-weight: 550;
}
.nt-offer-stock-badge.is-available { color: var(--ui-text-primary); }
.nt-offer-stock-badge.is-available svg { color: var(--ui-accent); }
.nt-offer-stock-badge.is-low { color: var(--nt-warning-ink); }
.nt-offer-stock-badge.is-sold_out,
.nt-offer-stock-badge.is-pending { color: var(--nt-danger-ink); }

/* 右上氛围舞台（原创 PlanArtwork + 极淡点阵微光） */
.nt-offer-stage {
  position: relative;
  flex: none;
  width: 156px;
  height: 78px;
  margin: -10px -8px -12px 0;
  pointer-events: none;
  overflow: visible;
}
.nt-offer-stage-dots {
  position: absolute;
  inset: -12px -18px -8px -48px;
  background-image: radial-gradient(circle, var(--nt-offer-dot-color) 1.1px, transparent 1.1px);
  background-size: 12px 12px;
  mask-image: radial-gradient(ellipse 82% 85% at 72% 45%, #000 18%, transparent 78%);
  -webkit-mask-image: radial-gradient(ellipse 82% 85% at 72% 45%, #000 18%, transparent 78%);
}
.nt-offer-stage-glow {
  position: absolute;
  inset: -18px -10px -6px -16px;
  background: radial-gradient(circle at 68% 45%, var(--nt-offer-ambient-glow), transparent 70%);
}
.nt-offer-stage-art {
  position: relative;
  z-index: 1;
  width: 118px;
  margin-left: auto;
  transform: translateY(-2px);
  transition: transform 440ms var(--nt-ease-spring);
}
@media (hover: hover) {
  .nt-offer-hero:hover .nt-offer-stage-art {
    transform: translateY(-5px) rotate(-1.5deg);
  }
}
.nt-offer-stage-img {
  width: 78px;
  height: 70px;
  margin-left: auto;
  object-fit: contain;
  border-radius: 12px;
}

.nt-offer-warning-banner {
  display: flex;
  align-items: center;
  gap: 7px;
  margin-top: 12px;
  padding: 9px 12px;
  border: 1px solid var(--nt-warning-border);
  border-radius: 10px;
  background: var(--nt-warning-bg);
  color: var(--nt-warning-ink);
  font-size: 12px;
}

/* >4 SKU 左侧紧凑 Chip 栏 */
.nt-offer-left-skus {
  display: flex;
  flex-wrap: wrap;
  gap: 7px;
  padding: 12px 0;
  border-bottom: 1px solid var(--nt-offer-divider);
}
.nt-offer-sku-chip {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  min-height: 30px;
  padding: 4px 10px;
  border: 1px solid var(--nt-offer-divider);
  border-radius: 9px;
  background: var(--nt-offer-note-bg);
  color: var(--ui-text-secondary);
  font-size: 12px;
  font-weight: 500;
  cursor: pointer;
}
.nt-offer-sku-chip small {
  color: var(--ui-text-muted);
  font-size: 11px;
  font-variant-numeric: tabular-nums;
}
.nt-offer-sku-chip:hover:not(:disabled):not(.is-selected) {
  border-color: var(--ui-border-strong);
  color: var(--ui-text-primary);
}
.nt-offer-sku-chip.is-selected {
  border-color: var(--ui-accent);
  background: var(--ui-accent-soft);
  color: var(--ui-accent);
  font-weight: 600;
}
.nt-offer-sku-chip.is-selected small { color: var(--ui-accent); }
.nt-offer-sku-chip.is-unavailable {
  border-style: dashed;
  opacity: 0.58;
}

/* 左标签右要点：结构化键值表 */
.nt-offer-specs {
  display: grid;
  gap: 14px;
  margin: 18px 0 0;
  padding: 0;
}

.nt-offer-spec-row {
  display: grid;
  grid-template-columns: 76px minmax(0, 1fr);
  gap: 14px;
  align-items: start;
}

.nt-offer-spec-row + .nt-offer-spec-row {
  padding-top: 13px;
  border-top: 1px solid color-mix(in srgb, var(--nt-offer-divider) 65%, transparent);
}

.nt-offer-spec-row dt {
  color: var(--ui-text-muted);
  font-size: 12.5px;
  font-weight: 500;
  line-height: 1.65;
}

.nt-offer-spec-row dd {
  margin: 0;
  min-width: 0;
}

.nt-offer-bullet-list {
  display: grid;
  gap: 7px;
  margin: 0;
  padding: 0;
  list-style: none;
}

.nt-offer-bullet-list li {
  display: flex;
  align-items: flex-start;
  gap: 8px;
  color: var(--ui-text-secondary);
  font-size: 13px;
  line-height: 1.6;
  overflow-wrap: anywhere;
}

.nt-offer-bullet-icon {
  flex: none;
  margin-top: 3.5px;
}
.nt-offer-bullet-icon.is-accent { color: var(--ui-accent); }
.nt-offer-bullet-icon.is-warn { color: var(--nt-warning-ink); }
.nt-offer-bullet-icon.is-muted { color: var(--ui-text-muted); }

.nt-offer-notice-copy {
  display: inline-flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 4px 6px;
}

.nt-offer-tool-chip {
  display: inline-flex;
  align-items: center;
  gap: 3px;
  padding: 1px 7px;
  border: 1px solid var(--nt-accent-border);
  border-radius: 6px;
  background: var(--nt-accent-subtle);
  color: var(--ui-accent);
  font-size: 11.5px;
  font-weight: 600;
  line-height: 1.5;
  white-space: nowrap;
  transition: background-color var(--nt-motion-fast, 120ms) var(--nt-motion-ease), border-color var(--nt-motion-fast, 120ms) var(--nt-motion-ease);
}
.nt-offer-tool-chip:hover {
  background: var(--ui-accent-soft);
  border-color: var(--ui-accent);
}

.nt-offer-bullet-more {
  padding-left: 22px;
}
.nt-offer-inline-trigger {
  display: inline-flex;
  align-items: center;
  gap: 3px;
  color: var(--ui-accent);
  font-size: 12px;
  font-weight: 550;
  cursor: pointer;
}
.nt-offer-inline-trigger:hover { text-decoration: underline; text-underline-offset: 3px; }

.nt-offer-signature {
  display: flex;
  align-items: center;
  gap: 6px;
  margin-top: 8px;
  padding-left: 22px;
  color: var(--ui-accent);
  font-size: 12.5px;
  font-weight: 500;
  line-height: 1.5;
}
.nt-offer-signature-dash { opacity: 0.65; }
.nt-offer-signature-icon { flex: none; opacity: 0.85; }

/* 底部 3 项横向信任保障条 */
.nt-offer-trust-bar {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 10px 20px;
  margin: 18px 0 16px;
  padding-top: 14px;
  border-top: 1px solid color-mix(in srgb, var(--nt-offer-divider) 65%, transparent);
}

.nt-offer-trust-item {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  min-width: 0;
  padding: 3px 6px;
  margin: -3px -6px;
  border-radius: 8px;
  color: var(--ui-text-primary);
  font-size: 12.5px;
  line-height: 1.4;
  transition: background-color var(--nt-motion-fast, 120ms) var(--nt-motion-ease), color var(--nt-motion-fast, 120ms) var(--nt-motion-ease);
}
.nt-offer-trust-item strong {
  font-weight: 600;
  white-space: nowrap;
}
.nt-offer-trust-item span {
  color: var(--ui-text-muted);
  font-size: 12px;
  white-space: nowrap;
}
.nt-offer-trust-sub {
  max-width: 118px;
  overflow: hidden;
  text-overflow: ellipsis;
}
.nt-offer-trust-icon {
  flex: none;
  color: var(--ui-accent);
}
.nt-offer-trust-item:hover:not(:disabled) {
  background: var(--nt-surface-subtle);
}
.nt-offer-trust-item.is-interactive { cursor: pointer; }
.nt-offer-trust-item.is-filled {
  padding-inline: 8px;
  margin-inline: -2px;
  background: var(--ui-accent-soft);
  color: var(--ui-accent);
}
.nt-offer-trust-item.is-filled span { color: var(--ui-accent); opacity: 0.88; }
.nt-offer-trust-item:disabled { opacity: 0.55; cursor: not-allowed; }

/* 大卡外下方极简单行链接条 */
.nt-offer-footer-links {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 8px 18px;
  margin-top: 14px;
  padding: 0 4px;
  font-size: 12px;
  color: var(--ui-text-muted);
}
.nt-offer-footer-label {
  color: var(--ui-text-muted);
  opacity: 0.78;
}
.nt-offer-footer-link {
  color: var(--ui-text-secondary);
  cursor: pointer;
  transition: color var(--nt-motion-fast, 120ms) var(--nt-motion-ease);
}
.nt-offer-footer-link:hover { color: var(--ui-accent); }
.nt-offer-footer-link.is-emphasis {
  color: var(--ui-text-primary);
  font-weight: 550;
}

/* 加载骨架与空态 */
.nt-offer-loading { display: grid; gap: 14px; }
.nt-offer-skeleton {
  border-radius: 16px;
  background: var(--nt-skeleton-base);
  animation: nt-offer-pulse 1.4s ease-in-out infinite;
}
.nt-offer-skeleton--back { width: 112px; height: 26px; border-radius: 8px; }
.nt-offer-skeleton--card { height: 540px; border-radius: 20px; }
@keyframes nt-offer-pulse { 50% { opacity: 0.58; } }

.nt-offer-empty {
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: 14px;
  padding: 72px 24px;
  color: var(--ui-text-muted);
  text-align: center;
}
.nt-offer-empty h1 { font-size: 20px; font-weight: 600; color: var(--ui-text-primary); }
.nt-offer-retry {
  display: inline-flex;
  align-items: center;
  gap: 7px;
  min-height: 40px;
  padding: 0 18px;
  border: 1px solid var(--ui-border-strong);
  border-radius: 10px;
  color: var(--ui-text-primary);
  font-size: 13px;
  font-weight: 550;
}
.nt-offer-retry:hover { border-color: var(--ui-accent); color: var(--ui-accent); }

/* 1280 宽中等屏幕紧凑呼吸 */
@media (max-width: 1320px) and (min-width: 961px) {
  .nt-offer-page { padding: 12px 20px 28px; }
  .nt-offer-topbar { margin-bottom: 10px; }
  .nt-offer-detail { padding: 22px 24px 20px; }
  .nt-offer-hero { padding-bottom: 14px; }
  .nt-offer-specs { gap: 11px; margin-top: 14px; }
  .nt-offer-spec-row + .nt-offer-spec-row { padding-top: 10px; }
  .nt-offer-trust-bar { margin: 14px 0 13px; padding-top: 12px; gap: 8px 16px; }
}

/* 移动端响应式（≤960px 单栏统一大卡，标题头→结账区→详情流程） */
@media (max-width: 960px) {
  .nt-offer-page {
    padding: 12px 16px calc(92px + env(safe-area-inset-bottom));
  }
  .nt-offer-shell {
    grid-template-columns: minmax(0, 1fr);
    border-radius: 18px;
  }
  .nt-offer-mobile-header {
    display: block;
    order: 0;
    padding: 16px 18px 14px;
    border-bottom: 1px solid var(--nt-offer-divider);
  }
  .nt-offer-title--mobile {
    font-size: 20px;
  }
  .nt-offer-detail {
    order: 2;
    padding: 16px 18px 20px;
    border-right: 0;
    border-top: 1px solid var(--nt-offer-divider);
  }
  .nt-offer-detail > .nt-offer-hero {
    display: none;
  }
  .nt-offer-detail > .nt-offer-specs {
    margin-top: 4px;
  }
  .nt-offer-shell :deep(.nt-offer-checkout) {
    order: 1;
  }
}

@media (max-width: 600px) {
  .nt-offer-detail { padding: 16px 15px 18px; }
  .nt-offer-spec-row {
    grid-template-columns: minmax(0, 1fr);
    gap: 6px;
  }
  .nt-offer-signature { padding-left: 0; }
  .nt-offer-trust-bar { gap: 10px 14px; }
  .nt-offer-stage { display: none; }
}

@media (prefers-reduced-motion: reduce) {
  .nt-offer-shell,
  .nt-offer-skeleton { animation: none; }
  .nt-offer-stage-art { transition: none; }
  .nt-offer-hero:hover .nt-offer-stage-art { transform: none; }
}
</style>

<style>
.nt-offer-modal-overlay {
  position: fixed;
  inset: 0;
  z-index: 120;
  background: var(--nt-overlay-scrim, rgba(15, 23, 20, 0.48));
  backdrop-filter: blur(3px);
}
.nt-offer-modal-dialog {
  position: fixed;
  z-index: 121;
  left: 50%;
  top: 50%;
  transform: translate(-50%, -50%);
  width: min(680px, calc(100vw - 32px));
  max-height: min(86dvh, 780px);
  display: flex;
  flex-direction: column;
  overflow: hidden;
  border: 1px solid var(--ui-border-strong);
  border-radius: 20px;
  background: var(--ui-bg-elevated);
  color: var(--ui-text-primary);
  box-shadow: var(--nt-popover-shadow);
}
.nt-offer-modal-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 14px;
  padding: 18px 22px;
  border-bottom: 1px solid var(--ui-border);
  font-size: 16px;
  font-weight: 650;
}
.nt-offer-modal-head button {
  display: grid;
  place-items: center;
  width: 34px;
  height: 34px;
  border-radius: 9px;
  background: var(--ui-bg-soft);
  color: var(--ui-text-secondary);
}
.nt-offer-modal-head button:hover { color: var(--ui-text-primary); }
.nt-offer-modal-body {
  padding: 18px 22px 24px;
  overflow-y: auto;
  display: grid;
  gap: 16px;
}
.nt-offer-modal-section h3 {
  font-size: 13.5px;
  font-weight: 650;
  margin-bottom: 8px;
}
.nt-offer-modal-features {
  display: grid;
  gap: 6px;
  font-size: 13px;
  color: var(--ui-text-secondary);
}
.nt-offer-modal-features li {
  display: flex;
  align-items: flex-start;
  gap: 7px;
  line-height: 1.55;
}
.nt-offer-modal-features svg {
  flex: none;
  margin-top: 3px;
  color: var(--ui-accent);
}
.nt-offer-modal-desc {
  color: var(--ui-text-secondary);
  font-size: 13.5px;
  line-height: 1.75;
}
</style>
