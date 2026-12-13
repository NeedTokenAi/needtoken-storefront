<template>
  <div class="nt-redeem-page">
    <section class="nt-redeem-hero" aria-labelledby="nt-redeem-title">
      <div class="nt-redeem-hero-inner">
        <h1 id="nt-redeem-title">{{ t('needtoken.redeem.title') }}</h1>
        <p class="nt-redeem-subtitle">{{ t('needtoken.redeem.subtitle') }}</p>
        <ul class="nt-redeem-trust" :aria-label="t('needtoken.redeem.title')">
          <li><CheckCircle2 :size="14" aria-hidden="true" /><span>{{ t('needtoken.redeem.trust.official') }}</span></li>
          <li><ShieldCheck :size="14" aria-hidden="true" /><span>{{ t('needtoken.redeem.trust.encrypted') }}</span></li>
          <li><Zap :size="14" aria-hidden="true" /><span>{{ t('needtoken.redeem.trust.instant') }}</span></li>
        </ul>
      </div>
    </section>

    <div class="nt-redeem-shell" :class="{ 'is-wide-step': step === 3 && step3Mode !== 'redirect' }">
      <main class="nt-redeem-card">
        <ol class="nt-redeem-stepper" :aria-label="t('needtoken.redeem.stepsLabel')">
          <li :class="{ current: step === 1, done: step > 1 }" :aria-current="step === 1 ? 'step' : undefined">
            <span class="nt-step-circle" aria-hidden="true"><Check v-if="step > 1" :size="12" /><template v-else>1</template></span>
            <span class="nt-step-label">{{ t('needtoken.redeem.steps.verify') }}</span>
          </li>
          <li class="nt-step-line" :class="{ active: step > 1 }" aria-hidden="true" />
          <li :class="{ current: step === 2, done: step > 2 }" :aria-current="step === 2 ? 'step' : undefined">
            <span class="nt-step-circle" aria-hidden="true"><Check v-if="step > 2" :size="12" /><template v-else>2</template></span>
            <span class="nt-step-label">{{ t('needtoken.redeem.steps.confirm') }}</span>
          </li>
          <li class="nt-step-line" :class="{ active: step > 2 }" aria-hidden="true" />
          <li :class="{ current: step === 3 }" :aria-current="step === 3 ? 'step' : undefined">
            <span class="nt-step-circle" aria-hidden="true">3</span>
            <span class="nt-step-label">{{ t('needtoken.redeem.steps.deliver') }}</span>
          </li>
        </ol>

        <!-- Step 1: 验证卡密 -->
        <section v-if="step === 1" class="nt-redeem-stage" data-redeem-step="1">
          <form class="nt-redeem-verify-form" @submit.prevent="handleVerifyCode">
            <label for="nt-redeem-code-input" class="nt-field-label">{{ t('needtoken.redeem.codeLabel') }}</label>
            <div class="nt-code-input-wrap">
              <Ticket :size="18" class="nt-code-input-icon" aria-hidden="true" />
              <input
                id="nt-redeem-code-input"
                v-model="rawCode"
                type="text"
                autocomplete="off"
                spellcheck="false"
                autocapitalize="characters"
                maxlength="64"
                :disabled="verifying"
                :placeholder="t('needtoken.redeem.codePlaceholder')"
                class="nt-code-input"
                @input="onCodeInput"
              />
            </div>
            <p class="nt-field-hint">{{ t('needtoken.redeem.codeHint') }}</p>

            <button
              type="submit"
              class="nt-redeem-primary nt-button-purchase"
              data-redeem-verify-btn
              :disabled="verifying || !normalizedCode"
              :aria-busy="verifying"
            >
              <LoaderCircle v-if="verifying" :size="17" class="nt-spin" aria-hidden="true" />
              <span>{{ verifying ? t('needtoken.redeem.verifying') : t('needtoken.redeem.verifyAction') }}</span>
              <ArrowRight v-if="!verifying" :size="17" aria-hidden="true" />
            </button>
          </form>

          <!-- 智能引导：误输入 NTGC- 余额礼品卡 -->
          <div v-if="giftCardRedirectVisible" class="nt-redeem-notice is-accent" role="status" data-redeem-giftcard-notice>
            <div class="nt-notice-head">
              <Gift :size="17" aria-hidden="true" />
              <strong>{{ t('needtoken.redeem.giftCardNotice.title') }}</strong>
            </div>
            <p>{{ t('needtoken.redeem.giftCardNotice.description') }}</p>
            <RouterLink to="/me/gift-cards" class="nt-notice-link">
              {{ t('needtoken.redeem.giftCardNotice.action') }}<ArrowRight :size="14" aria-hidden="true" />
            </RouterLink>
          </div>

          <!-- 智能引导：已核销卡密（本人直达原单 / 游客查单续传） -->
          <div v-else-if="redeemedPreview && previewActionState === 'redeemed_resume'" class="nt-redeem-notice is-success" role="status" data-redeem-resume-notice>
            <div class="nt-notice-head">
              <CheckCircle2 :size="17" aria-hidden="true" />
              <strong>{{ t('needtoken.redeem.redeemedNotice.resumeTitle') }}</strong>
            </div>
            <p>{{ t('needtoken.redeem.redeemedNotice.resumeDescription', { orderNo: redeemedPreview.order_no_masked || '-' }) }}</p>
            <RouterLink :to="sanitizeRedemptionNextPath(redeemedPreview.resume_path, '/me/orders')" class="nt-notice-link">
              {{ t('needtoken.redeem.redeemedNotice.resumeAction') }}<ArrowRight :size="14" aria-hidden="true" />
            </RouterLink>
          </div>

          <div v-else-if="redeemedPreview && previewActionState === 'redeemed_guest_lookup'" class="nt-redeem-notice is-info" role="status" data-redeem-guest-lookup-notice>
            <div class="nt-notice-head">
              <Info :size="17" aria-hidden="true" />
              <strong>{{ t('needtoken.redeem.redeemedNotice.guestTitle') }}</strong>
            </div>
            <p>{{ t('needtoken.redeem.redeemedNotice.guestDescription', { orderNo: redeemedPreview.order_no_masked || '-' }) }}</p>
            <RouterLink to="/guest/orders" class="nt-notice-link">
              {{ t('needtoken.redeem.redeemedNotice.guestAction') }}<ArrowRight :size="14" aria-hidden="true" />
            </RouterLink>
          </div>

          <!-- 通用人话错误提示 -->
          <div v-else-if="verifyError" class="nt-redeem-notice is-error" role="alert" data-redeem-error>
            <div class="nt-notice-head">
              <AlertCircle :size="17" aria-hidden="true" />
              <span>{{ verifyError }}</span>
            </div>
          </div>
        </section>

        <!-- Step 2: 确认核销 -->
        <section v-else-if="step === 2 && preview" class="nt-redeem-stage" data-redeem-step="2">
          <div class="nt-redeem-product-card">
            <div class="nt-product-top">
              <div class="nt-product-identity">
                <img v-if="previewProductIcon" :src="previewProductIcon" :alt="previewProductTitle" class="nt-product-icon" />
                <span v-else class="nt-product-icon-fallback" aria-hidden="true"><Ticket :size="20" /></span>
                <div class="nt-product-titles">
                  <h2>{{ previewProductTitle }}</h2>
                  <p v-if="previewSkuTitle" class="nt-product-sku">{{ previewSkuTitle }}</p>
                </div>
              </div>
              <span class="nt-valid-pill"><Check :size="12" aria-hidden="true" />{{ t('needtoken.redeem.validBadge') }}</span>
            </div>

            <dl class="nt-product-meta">
              <div v-if="previewFaceValue">
                <dt>{{ t('needtoken.redeem.faceValueLabel') }}</dt>
                <dd>{{ previewFaceValue }}</dd>
              </div>
              <div v-if="previewExpiresAtText">
                <dt>{{ t('needtoken.redeem.expiresAtLabel') }}</dt>
                <dd>{{ previewExpiresAtText }}</dd>
              </div>
              <div class="is-full">
                <dt>{{ t('needtoken.redeem.deliveryLabel') }}</dt>
                <dd>{{ t(resolveDeliverySummaryKey(preview.delivery_summary)) }}</dd>
              </div>
            </dl>
          </div>

          <!-- 会员专属 / API 套餐未登录拦截 -->
          <div v-if="previewActionState === 'login_required'" class="nt-redeem-login-gate" data-redeem-login-gate>
            <div class="nt-notice-head">
              <LockKeyhole :size="17" aria-hidden="true" />
              <strong>{{ t('needtoken.redeem.loginGate.title') }}</strong>
            </div>
            <p>{{ t('needtoken.redeem.loginGate.description') }}</p>
            <div class="nt-redeem-actions">
              <button type="button" class="nt-redeem-secondary" @click="resetToStep1">
                <ArrowLeft :size="15" aria-hidden="true" />{{ t('needtoken.redeem.changeCode') }}
              </button>
              <RouterLink :to="loginRedirectTarget" class="nt-redeem-primary nt-button-purchase" data-redeem-login-btn>
                <span>{{ t('needtoken.redeem.loginGate.action') }}</span>
                <ArrowRight :size="16" aria-hidden="true" />
              </RouterLink>
            </div>
          </div>

          <!-- 可直接核销表单 -->
          <form v-else class="nt-redeem-confirm-form" @submit.prevent="handleSubmitRedeem">
            <div v-if="!userAuthStore.isAuthenticated" class="nt-guest-section">
              <label for="nt-redeem-guest-email" class="nt-field-label">{{ t('needtoken.redeem.guestForm.emailLabel') }}</label>
              <input
                id="nt-redeem-guest-email"
                v-model="guestEmail"
                type="email"
                required
                autocomplete="email"
                :disabled="submitting"
                :aria-invalid="Boolean(guestEmail && !guestEmailValid)"
                :placeholder="t('needtoken.redeem.guestForm.emailPlaceholder')"
                class="nt-text-input"
              />
              <p v-if="guestEmail && !guestEmailValid" class="nt-inline-error" role="alert">{{ t('needtoken.redeem.guestForm.emailInvalid') }}</p>
              <p v-else class="nt-field-hint">{{ t('needtoken.redeem.guestForm.emailHint') }}</p>

              <details class="nt-optional-password">
                <summary>
                  <span>{{ t('needtoken.redeem.guestForm.optionalPasswordToggle') }}</span>
                  <ChevronRight :size="14" aria-hidden="true" />
                </summary>
                <div class="nt-optional-password-body">
                  <label for="nt-redeem-guest-password" class="nt-field-label">{{ t('needtoken.redeem.guestForm.passwordLabel') }}</label>
                  <input
                    id="nt-redeem-guest-password"
                    v-model="guestPassword"
                    type="password"
                    autocomplete="new-password"
                    minlength="6"
                    :disabled="submitting"
                    :placeholder="t('needtoken.redeem.guestForm.passwordPlaceholder')"
                    class="nt-text-input"
                  />
                  <p v-if="guestPassword.trim().length > 0 && guestPassword.trim().length < 6" class="nt-inline-error" role="alert">
                    {{ t('needtoken.redeem.guestForm.passwordTooShort') }}
                  </p>
                </div>
              </details>
            </div>

            <div v-if="redeemCaptchaEnabled" class="nt-redeem-captcha">
              <p class="nt-field-label">{{ t('auth.common.captchaLabel') }}</p>
              <ImageCaptcha
                v-if="captchaProvider === 'image'"
                ref="imageCaptchaRef"
                v-model="captchaPayload"
                :disabled="submitting"
                @config-stale="handleCaptchaConfigStale"
              />
              <TurnstileCaptcha
                v-else-if="captchaProvider === 'turnstile'"
                ref="turnstileRef"
                v-model="turnstileToken"
                :site-key="turnstileSiteKey"
              />
            </div>

            <div v-if="redeemError" class="nt-redeem-notice is-error" role="alert" data-redeem-submit-error>
              <div class="nt-notice-head">
                <AlertCircle :size="16" aria-hidden="true" />
                <span>{{ redeemError }}</span>
              </div>
            </div>

            <div class="nt-redeem-actions">
              <button type="button" class="nt-redeem-secondary" :disabled="submitting" @click="resetToStep1">
                <ArrowLeft :size="15" aria-hidden="true" />{{ t('needtoken.redeem.changeCode') }}
              </button>
              <button
                type="submit"
                class="nt-redeem-primary nt-button-purchase"
                data-redeem-confirm-btn
                :disabled="submitting || !canSubmitRedeem"
                :aria-busy="submitting"
              >
                <LoaderCircle v-if="submitting" :size="17" class="nt-spin" aria-hidden="true" />
                <span>{{ submitting ? t('needtoken.redeem.submitting') : t('needtoken.redeem.confirmAction') }}</span>
                <ArrowRight v-if="!submitting" :size="17" aria-hidden="true" />
              </button>
            </div>
          </form>
        </section>

        <!-- Step 3: 核销成功直通交付 / 授权 -->
        <section v-else-if="step === 3 && redeemResult" class="nt-redeem-stage" data-redeem-step="3">
          <div class="nt-step3-banner">
            <div class="nt-step3-banner-left">
              <span class="nt-step3-check" aria-hidden="true"><Check :size="16" /></span>
              <div>
                <h2>{{ t('needtoken.redeem.step3.successTitle') }}</h2>
                <p class="nt-step3-order-no">{{ t('needtoken.redeem.step3.orderNoLabel') }}：<code>{{ redeemResult.order_no }}</code></p>
              </div>
            </div>
            <RouterLink :to="safeNextPath" class="nt-step3-order-link" data-redeem-order-link>
              {{ t('needtoken.redeem.step3.viewFullOrder') }}<ArrowUpRight :size="14" aria-hidden="true" />
            </RouterLink>
          </div>

          <!-- 游客自动签发查单凭证保留卡片 -->
          <div v-if="issuedGuestAuth" class="nt-guest-cred-card" data-redeem-guest-credentials>
            <div class="nt-guest-cred-head">
              <strong><ShieldCheck :size="15" aria-hidden="true" />{{ t('needtoken.redeem.step3.guestCredTitle') }}</strong>
              <button type="button" class="nt-copy-btn" @click="copyGuestCredentials">
                <Check v-if="guestCredCopied" :size="13" aria-hidden="true" />
                <Copy v-else :size="13" aria-hidden="true" />
                <span>{{ guestCredCopied ? t('needtoken.redeem.step3.copied') : t('needtoken.redeem.step3.copyCredentials') }}</span>
              </button>
            </div>
            <p class="nt-guest-cred-hint">{{ t('needtoken.redeem.step3.guestCredHint') }}</p>
            <div class="nt-guest-cred-grid">
              <div><span>{{ t('needtoken.redeem.step3.guestEmailLabel') }}</span><code>{{ issuedGuestAuth.email }}</code></div>
              <div><span>{{ t('needtoken.redeem.step3.guestPasswordLabel') }}</span><code>{{ issuedGuestAuth.order_password }}</code></div>
            </div>
          </div>

          <!-- 模式 A：代充直通授权面板 -->
          <div v-if="step3Mode === 'authorization'" class="nt-step3-panel-wrap" data-redeem-auth-stage>
            <div v-if="authChannelPreparing" class="nt-preparing-box" role="status" aria-live="polite">
              <LoaderCircle :size="24" class="nt-spin nt-accent-icon" aria-hidden="true" />
              <h3>{{ t('needtoken.redeem.step3.preparingAuthTitle') }}</h3>
              <p>{{ t('needtoken.redeem.step3.preparingAuthHint') }}</p>
            </div>
            <template v-else>
              <p v-if="authChannelFallback" class="nt-step3-hint">{{ t('needtoken.redeem.step3.authFallbackHint') }}</p>
              <SubscriptionAuthorizationPanel :order="step3OrderPayload" :guest-auth="step3GuestAuth" />
            </template>
          </div>

          <!-- 模式 B：成品账号安全领号 -->
          <div v-else-if="step3Mode === 'asset'" class="nt-step3-panel-wrap" data-redeem-asset-stage>
            <p class="nt-step3-hint">{{ t('needtoken.redeem.step3.assetReadyHint') }}</p>
            <AssetVaultClaimPanel :order="step3OrderPayload" :guest-auth="step3GuestAuth" />
          </div>

          <!-- 模式 C：自动发卡 / API 套餐 / 人工交付回执与自动平滑跳转 -->
          <div v-else class="nt-step3-redirect-box" data-redeem-redirect-stage>
            <p v-if="redirectCountdown > 0" class="nt-step3-hint" role="status">
              {{ t('needtoken.redeem.step3.redirectHint', { seconds: redirectCountdown }) }}
            </p>
            <div class="nt-redeem-actions">
              <button v-if="redirectCountdown > 0" type="button" class="nt-redeem-secondary" @click="cancelAutoRedirect">
                {{ t('needtoken.redeem.step3.cancelAutoRedirect') }}
              </button>
              <RouterLink :to="safeNextPath" class="nt-redeem-primary nt-button-purchase">
                <span>{{ t('needtoken.redeem.step3.goOrderNow') }}</span>
                <ArrowRight :size="16" aria-hidden="true" />
              </RouterLink>
            </div>
          </div>

          <div class="nt-step3-footer">
            <button type="button" class="nt-text-btn" @click="resetToStep1">
              <RotateCw :size="13" aria-hidden="true" />{{ t('needtoken.redeem.step3.redeemAnother') }}
            </button>
          </div>
        </section>
      </main>

      <!-- 主卡下方自助服务折叠区 -->
      <section class="nt-redeem-self-service" :aria-label="t('needtoken.redeem.selfService.title')">
        <h2 class="nt-self-service-heading">{{ t('needtoken.redeem.selfService.title') }}</h2>

        <details class="nt-self-collapsible" data-redeem-lookup>
          <summary>
            <span class="nt-self-summary-left"><Search :size="15" aria-hidden="true" />{{ t('needtoken.redeem.selfService.lookupToggle') }}</span>
            <ChevronRight :size="16" class="nt-self-chevron" aria-hidden="true" />
          </summary>
          <div class="nt-self-body">
            <p class="nt-field-hint">{{ t('needtoken.redeem.selfService.lookupHint') }}</p>
            <textarea
              v-model="lookupInput"
              rows="3"
              spellcheck="false"
              autocomplete="off"
              :disabled="lookupBusy"
              :placeholder="t('needtoken.redeem.selfService.lookupPlaceholder')"
              :aria-label="t('needtoken.redeem.selfService.lookupToggle')"
              class="nt-lookup-textarea"
            />
            <p v-if="lookupError" class="nt-inline-error" role="alert" data-redeem-lookup-error>{{ lookupError }}</p>
            <div class="nt-lookup-bar">
              <span class="nt-lookup-counter">{{ parsedLookup.totalCount }} / {{ MAX_REDEMPTION_LOOKUP_CODES }}</span>
              <button
                type="button"
                class="nt-lookup-submit"
                data-redeem-lookup-btn
                :disabled="lookupBusy || parsedLookup.totalCount === 0"
                @click="handleBatchLookup"
              >
                <LoaderCircle v-if="lookupBusy" :size="14" class="nt-spin" aria-hidden="true" />
                <span>{{ lookupBusy ? t('needtoken.redeem.selfService.lookupBusy') : t('needtoken.redeem.selfService.lookupAction') }}</span>
              </button>
            </div>

            <div v-if="lookupResult" class="nt-lookup-results" data-redeem-lookup-results>
              <div class="nt-lookup-chips">
                <span class="nt-chip">{{ t('needtoken.redeem.selfService.lookupSummary.total', { count: lookupResult.summary.total }) }}</span>
                <span class="nt-chip is-unused">{{ t('needtoken.redeem.selfService.lookupSummary.unused', { count: lookupResult.summary.unused }) }}</span>
                <span class="nt-chip is-redeemed">{{ t('needtoken.redeem.selfService.lookupSummary.redeemed', { count: lookupResult.summary.redeemed }) }}</span>
                <span class="nt-chip is-invalid">{{ t('needtoken.redeem.selfService.lookupSummary.invalid', { count: lookupInvalidTotal }) }}</span>
              </div>
              <ul class="nt-lookup-list">
                <li v-for="(item, idx) in lookupResult.items" :key="`${item.code_masked}-${idx}`" class="nt-lookup-row">
                  <div class="nt-lookup-row-main">
                    <code class="nt-lookup-code">{{ item.code_masked }}</code>
                    <span class="nt-status-pill" :class="`is-${item.status}`">{{ lookupStatusText(item.status) }}</span>
                  </div>
                  <div class="nt-lookup-row-sub">
                    <span v-if="item.product_title">{{ getLocalizedText(item.product_title) }}<template v-if="item.sku_title"> · {{ getLocalizedText(item.sku_title) }}</template></span>
                    <span v-if="item.order_no_masked" class="nt-lookup-order">{{ t('needtoken.redeem.selfService.orderPrefix') }}：{{ item.order_no_masked }}</span>
                  </div>
                </li>
              </ul>
            </div>
          </div>
        </details>

        <details class="nt-self-collapsible" data-redeem-faq>
          <summary>
            <span class="nt-self-summary-left"><CircleHelp :size="15" aria-hidden="true" />{{ t('needtoken.redeem.selfService.faqToggle') }}</span>
            <ChevronRight :size="16" class="nt-self-chevron" aria-hidden="true" />
          </summary>
          <div class="nt-self-body nt-faq-list">
            <article v-for="key in faqKeys" :key="key" class="nt-faq-item">
              <h3>{{ t(`needtoken.redeem.selfService.faq.${key}.question`) }}</h3>
              <p>{{ t(`needtoken.redeem.selfService.faq.${key}.answer`) }}</p>
            </article>
          </div>
        </details>
      </section>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute, useRouter } from 'vue-router'
import {
  AlertCircle,
  ArrowLeft,
  ArrowRight,
  ArrowUpRight,
  Check,
  CheckCircle2,
  ChevronRight,
  CircleHelp,
  Copy,
  Gift,
  Info,
  LoaderCircle,
  LockKeyhole,
  RotateCw,
  Search,
  ShieldCheck,
  Ticket,
  Zap,
} from 'lucide-vue-next'
import {
  RedemptionApiError,
  guestOrderAPI,
  lookupRedemptions,
  previewRedemption,
  submitRedemption,
  userOrderAPI,
  type CaptchaPayload,
  type RedemptionLookupResult,
  type RedemptionPreviewResult,
  type RedemptionRedeemResult,
} from '../../api'
import ImageCaptcha from '../../components/captcha/ImageCaptcha.vue'
import TurnstileCaptcha from '../../components/captcha/TurnstileCaptcha.vue'
import SubscriptionAuthorizationPanel from '../../components/SubscriptionAuthorizationPanel.vue'
import AssetVaultClaimPanel from '../../components/AssetVaultClaimPanel.vue'
import { useLocalized } from '../../composables/useProduct'
import { usePageSeo } from '../../composables/usePageSeo'
import { useAppStore } from '../../stores/app'
import { useUserAuthStore } from '../../stores/userAuth'
import { getImageUrl } from '../../utils/image'
import { saveGuestOrderAuth, type GuestOrderAuth } from '../../utils/guestOrderAuth'
import {
  MAX_REDEMPTION_LOOKUP_CODES,
  buildRedeemLoginRedirectTarget,
  createRedemptionIdempotencyKey,
  extractGuestOrderAuthFromRedeem,
  isBalanceGiftCardCode,
  isValidRedemptionEmail,
  normalizeRedemptionCodeInput,
  parseLookupCodesInput,
  resolveDeliverySummaryKey,
  resolvePreviewActionState,
  resolveRedemptionStep3Mode,
  sanitizeRedemptionNextPath,
} from './lib/redemptionFlow'

const { t, locale } = useI18n()
const route = useRoute()
const router = useRouter()
const appStore = useAppStore()
const userAuthStore = useUserAuthStore()
const { getLocalizedText } = useLocalized()

usePageSeo({
  title: () => t('needtoken.redeem.seoTitle'),
  description: () => t('needtoken.redeem.seoDescription'),
  canonicalPath: () => '/redeem',
})

const step = ref<1 | 2 | 3>(1)
const rawCode = ref('')
const activeCode = ref('')
const verifying = ref(false)
const verifyError = ref('')
const giftCardRedirectVisible = ref(false)
const preview = ref<RedemptionPreviewResult | null>(null)
const redeemedPreview = ref<RedemptionPreviewResult | null>(null)

const guestEmail = ref('')
const guestPassword = ref('')
const submitting = ref(false)
const redeemError = ref('')
const currentIdempotencyKey = ref('')
const captchaPayload = ref<CaptchaPayload>({})
const turnstileToken = ref('')
const imageCaptchaRef = ref<InstanceType<typeof ImageCaptcha> | null>(null)
const turnstileRef = ref<InstanceType<typeof TurnstileCaptcha> | null>(null)

const redeemResult = ref<RedemptionRedeemResult | null>(null)
const issuedGuestAuth = ref<GuestOrderAuth | null>(null)
const guestCredCopied = ref(false)
const authChannelPreparing = ref(false)
const authChannelFallback = ref(false)
const redirectCountdown = ref(0)

const lookupInput = ref('')
const lookupBusy = ref(false)
const lookupError = ref('')
const lookupResult = ref<RedemptionLookupResult | null>(null)

const faqKeys = ['q1', 'q2', 'q3', 'q4'] as const

let unmounted = false
let authPollTimer: ReturnType<typeof setTimeout> | undefined
let redirectTimer: ReturnType<typeof setInterval> | undefined
let copyTimer: ReturnType<typeof setTimeout> | undefined

const normalizedCode = computed(() => normalizeRedemptionCodeInput(rawCode.value))
const previewActionState = computed(() => resolvePreviewActionState(preview.value || redeemedPreview.value, userAuthStore.isAuthenticated))
const guestEmailValid = computed(() => isValidRedemptionEmail(guestEmail.value))

const captchaConfig = computed(() => appStore.config?.captcha || null)
const captchaProvider = computed(() => String(captchaConfig.value?.provider || 'none'))
const redeemCaptchaEnabled = computed(() => Boolean(captchaConfig.value?.scenes?.redemption_redeem && captchaProvider.value !== 'none'))
const turnstileSiteKey = computed(() => String(captchaConfig.value?.turnstile?.site_key || ''))

const previewProductIcon = computed(() => {
  const icon = String(preview.value?.product?.icon || '').trim()
  return icon ? getImageUrl(icon) : ''
})
const previewProductTitle = computed(() => getLocalizedText(preview.value?.product?.title) || preview.value?.product?.slug || '-')
const previewSkuTitle = computed(() => getLocalizedText(preview.value?.sku?.title) || preview.value?.sku?.sku_code || '')
const previewFaceValue = computed(() => {
  const amount = String(preview.value?.sku?.price_amount || '').trim()
  if (!amount || Number(amount) <= 0) return ''
  const currency = String(preview.value?.sku?.currency || appStore.config?.currency || 'CNY').trim()
  return `${amount} ${currency}`
})
const previewExpiresAtText = computed(() => {
  const raw = preview.value?.expires_at
  if (!raw) return ''
  const date = new Date(raw)
  if (Number.isNaN(date.getTime())) return ''
  try {
    return new Intl.DateTimeFormat(String(locale.value || 'zh-CN'), {
      year: 'numeric',
      month: '2-digit',
      day: '2-digit',
    }).format(date)
  } catch {
    return date.toISOString().slice(0, 10)
  }
})

const loginRedirectTarget = computed(() => buildRedeemLoginRedirectTarget(activeCode.value || normalizedCode.value))

const isCaptchaReady = computed(() => {
  if (!redeemCaptchaEnabled.value) return true
  if (captchaProvider.value === 'image') {
    return Boolean(captchaPayload.value.captcha_id && captchaPayload.value.captcha_code)
  }
  if (captchaProvider.value === 'turnstile') {
    return Boolean(turnstileRef.value?.hasPayload() ?? turnstileToken.value)
  }
  return false
})

const canSubmitRedeem = computed(() => {
  if (previewActionState.value !== 'ready') return false
  if (!userAuthStore.isAuthenticated) {
    if (!guestEmailValid.value) return false
    const pwd = guestPassword.value.trim()
    if (pwd.length > 0 && pwd.length < 6) return false
  }
  return isCaptchaReady.value
})

const step3Mode = computed(() => resolveRedemptionStep3Mode(redeemResult.value))
const safeNextPath = computed(() => sanitizeRedemptionNextPath(redeemResult.value?.next_path, userAuthStore.isAuthenticated ? '/me/orders' : '/guest/orders'))
const step3OrderPayload = computed(() => ({
  order_no: redeemResult.value?.order_no || '',
  status: 'paid',
}))
const step3GuestAuth = computed(() => issuedGuestAuth.value || undefined)

const parsedLookup = computed(() => parseLookupCodesInput(lookupInput.value))
const lookupInvalidTotal = computed(() => {
  const sum = lookupResult.value?.summary
  if (!sum) return 0
  return (sum.voided || 0) + (sum.expired || 0) + (sum.invalid || 0) + (sum.gift_card || 0)
})

function clearStep3Timers() {
  if (authPollTimer) {
    clearTimeout(authPollTimer)
    authPollTimer = undefined
  }
  if (redirectTimer) {
    clearInterval(redirectTimer)
    redirectTimer = undefined
  }
}

function onCodeInput() {
  const cleaned = normalizeRedemptionCodeInput(rawCode.value)
  if (cleaned !== rawCode.value) rawCode.value = cleaned
  verifyError.value = ''
  giftCardRedirectVisible.value = false
  redeemedPreview.value = null
}

function mapRedemptionErrorMessage(err: unknown): string {
  if (err instanceof RedemptionApiError) {
    switch (err.errorCode) {
      case 'redemption_voided':
        return t('needtoken.redeem.errors.voided')
      case 'redemption_expired':
        return t('needtoken.redeem.errors.expired')
      case 'redemption_invalid_or_unavailable':
        return t('needtoken.redeem.errors.unavailable')
      case 'redemption_product_unavailable':
        return t('needtoken.redeem.errors.productUnavailable')
      case 'redemption_stock_insufficient':
        return t('needtoken.redeem.errors.stockInsufficient')
      case 'redemption_conflict':
        return t('needtoken.redeem.errors.conflict')
      case 'captcha_required':
      case 'captcha_invalid':
        return t('needtoken.redeem.errors.captchaRequired')
      default:
        return err.message || t('needtoken.redeem.errors.unavailable')
    }
  }
  return (err as any)?.message || t('needtoken.redeem.errors.unavailable')
}

async function handleVerifyCode() {
  const code = normalizedCode.value
  verifyError.value = ''
  giftCardRedirectVisible.value = false
  redeemedPreview.value = null

  if (!code) {
    verifyError.value = t('needtoken.redeem.errors.emptyCode')
    return
  }
  if (isBalanceGiftCardCode(code)) {
    giftCardRedirectVisible.value = true
    return
  }

  verifying.value = true
  try {
    const res = await previewRedemption(code)
    if (unmounted) return
    const state = resolvePreviewActionState(res, userAuthStore.isAuthenticated)
    if (state === 'ready' || state === 'login_required') {
      preview.value = res
      activeCode.value = code
      currentIdempotencyKey.value = createRedemptionIdempotencyKey()
      redeemError.value = ''
      step.value = 2
      return
    }
    if (state === 'redeemed_resume' || state === 'redeemed_guest_lookup') {
      redeemedPreview.value = res
      return
    }
    if (state === 'voided') {
      verifyError.value = t('needtoken.redeem.errors.voided')
      return
    }
    if (state === 'expired') {
      verifyError.value = t('needtoken.redeem.errors.expired')
      return
    }
    verifyError.value = t('needtoken.redeem.errors.unavailable')
  } catch (err) {
    if (unmounted) return
    if (err instanceof RedemptionApiError && err.errorCode === 'code_is_gift_card') {
      giftCardRedirectVisible.value = true
      return
    }
    verifyError.value = mapRedemptionErrorMessage(err)
  } finally {
    if (!unmounted) verifying.value = false
  }
}

function readCaptchaSubmission(): CaptchaPayload | undefined {
  if (!redeemCaptchaEnabled.value) return undefined
  if (captchaProvider.value === 'image') {
    return {
      captcha_id: captchaPayload.value.captcha_id || '',
      captcha_code: captchaPayload.value.captcha_code || '',
    }
  }
  if (captchaProvider.value === 'turnstile') {
    return turnstileRef.value?.getPayload() ?? {
      turnstile_token: turnstileToken.value || '',
    }
  }
  return undefined
}

async function handleCaptchaConfigStale() {
  await appStore.loadConfig(true)
  captchaPayload.value = {}
  turnstileToken.value = ''
}

async function waitForAuthorizationReady(orderNo: string, guestAuth?: GuestOrderAuth) {
  authChannelPreparing.value = true
  authChannelFallback.value = false
  const maxAttempts = 6
  const pollOnce = async (attempt: number) => {
    if (unmounted || step.value !== 3 || redeemResult.value?.order_no !== orderNo) return
    try {
      const response = guestAuth
        ? await guestOrderAPI.subscriptionAuthorization(orderNo, guestAuth)
        : await userOrderAPI.subscriptionAuthorization(orderNo)
      if (unmounted || step.value !== 3) return
      if (response?.data?.data?.eligible) {
        authChannelPreparing.value = false
        authChannelFallback.value = false
        return
      }
    } catch {
      // 上游采购建单异步推进中，静默等待下次轮询
    }
    if (attempt >= maxAttempts) {
      authChannelPreparing.value = false
      authChannelFallback.value = true
      return
    }
    authPollTimer = setTimeout(() => {
      void pollOnce(attempt + 1)
    }, 650)
  }
  await pollOnce(1)
}

function startAutoRedirect(targetPath: string, seconds: number) {
  clearStep3Timers()
  redirectCountdown.value = seconds
  redirectTimer = setInterval(() => {
    if (unmounted) {
      clearStep3Timers()
      return
    }
    redirectCountdown.value -= 1
    if (redirectCountdown.value <= 0) {
      clearStep3Timers()
      void router.push(targetPath)
    }
  }, 1000)
}

function cancelAutoRedirect() {
  if (redirectTimer) {
    clearInterval(redirectTimer)
    redirectTimer = undefined
  }
  redirectCountdown.value = 0
}

async function handleSubmitRedeem() {
  if (submitting.value || !activeCode.value) return
  redeemError.value = ''

  if (!userAuthStore.isAuthenticated) {
    if (!guestEmailValid.value) {
      redeemError.value = t('needtoken.redeem.guestForm.emailInvalid')
      return
    }
    const pwd = guestPassword.value.trim()
    if (pwd.length > 0 && pwd.length < 6) {
      redeemError.value = t('needtoken.redeem.guestForm.passwordTooShort')
      return
    }
  }
  if (!isCaptchaReady.value) {
    redeemError.value = t('needtoken.redeem.errors.captchaRequired')
    return
  }
  if (!currentIdempotencyKey.value) {
    currentIdempotencyKey.value = createRedemptionIdempotencyKey()
  }

  submitting.value = true
  try {
    const result = await submitRedemption({
      code: activeCode.value,
      email: userAuthStore.isAuthenticated ? undefined : guestEmail.value.trim(),
      guest_password: userAuthStore.isAuthenticated ? undefined : (guestPassword.value.trim() || undefined),
      idempotency_key: currentIdempotencyKey.value,
      captcha_payload: readCaptchaSubmission(),
    })
    if (unmounted) return

    const guestAuth = extractGuestOrderAuthFromRedeem(result)
    if (guestAuth) {
      saveGuestOrderAuth(guestAuth)
      issuedGuestAuth.value = guestAuth
    } else {
      issuedGuestAuth.value = null
    }

    redeemResult.value = result
    step.value = 3

    const mode = resolveRedemptionStep3Mode(result)
    if (mode === 'authorization') {
      void waitForAuthorizationReady(result.order_no, guestAuth || undefined)
    } else if (mode === 'redirect') {
      const delaySec = guestAuth ? 5 : 2
      startAutoRedirect(safeNextPath.value, delaySec)
    }
  } catch (err) {
    if (unmounted) return
    if (err instanceof RedemptionApiError && err.errorCode === 'redemption_login_required' && preview.value) {
      preview.value = { ...preview.value, requires_login: true }
      return
    }
    redeemError.value = mapRedemptionErrorMessage(err)
    if (captchaProvider.value === 'image') {
      imageCaptchaRef.value?.refresh()
      captchaPayload.value = {}
    }
    if (captchaProvider.value === 'turnstile') {
      turnstileRef.value?.reset()
      turnstileToken.value = ''
    }
  } finally {
    if (!unmounted) submitting.value = false
  }
}

function resetToStep1() {
  clearStep3Timers()
  step.value = 1
  preview.value = null
  redeemedPreview.value = null
  redeemResult.value = null
  issuedGuestAuth.value = null
  authChannelPreparing.value = false
  authChannelFallback.value = false
  redirectCountdown.value = 0
  activeCode.value = ''
  currentIdempotencyKey.value = ''
  verifyError.value = ''
  redeemError.value = ''
  giftCardRedirectVisible.value = false
  captchaPayload.value = {}
  turnstileToken.value = ''
}

async function copyGuestCredentials() {
  if (!issuedGuestAuth.value || typeof navigator === 'undefined' || !navigator.clipboard) return
  const text = `${t('needtoken.redeem.step3.orderNoLabel')}: ${redeemResult.value?.order_no || ''}\n${t('needtoken.redeem.step3.guestEmailLabel')}: ${issuedGuestAuth.value.email}\n${t('needtoken.redeem.step3.guestPasswordLabel')}: ${issuedGuestAuth.value.order_password}`
  try {
    await navigator.clipboard.writeText(text)
    guestCredCopied.value = true
    if (copyTimer) clearTimeout(copyTimer)
    copyTimer = setTimeout(() => { guestCredCopied.value = false }, 2200)
  } catch {
    // 剪贴板不可用时静默忽略
  }
}

async function handleBatchLookup() {
  lookupError.value = ''
  const parsed = parsedLookup.value
  if (parsed.totalCount === 0) {
    lookupError.value = t('needtoken.redeem.errors.lookupEmpty')
    return
  }
  if (parsed.exceededLimit) {
    lookupError.value = t('needtoken.redeem.errors.lookupLimit', { max: MAX_REDEMPTION_LOOKUP_CODES })
    return
  }
  lookupBusy.value = true
  try {
    const res = await lookupRedemptions(parsed.codes)
    if (!unmounted) lookupResult.value = res
  } catch (err) {
    if (!unmounted) lookupError.value = mapRedemptionErrorMessage(err)
  } finally {
    if (!unmounted) lookupBusy.value = false
  }
}

function lookupStatusText(status: string): string {
  const known = ['unused', 'locked', 'redeemed', 'voided', 'expired', 'invalid', 'gift_card']
  const normalized = String(status || '').trim().toLowerCase()
  const key = known.includes(normalized) ? normalized : 'invalid'
  return t(`needtoken.redeem.selfService.status.${key}`)
}

onMounted(() => {
  const queryCode = typeof route.query.code === 'string' ? normalizeRedemptionCodeInput(route.query.code) : ''
  if (queryCode) {
    rawCode.value = queryCode
    // 立即清理 URL 中的明文卡密参数，防止留存在浏览器历史记录或 Referer 中
    const nextQuery = { ...route.query }
    delete nextQuery.code
    void router.replace({ path: route.path, query: nextQuery })
    void handleVerifyCode()
  }
})

onBeforeUnmount(() => {
  unmounted = true
  clearStep3Timers()
  if (copyTimer) clearTimeout(copyTimer)
})
</script>

<style scoped>
.nt-redeem-page { padding-bottom: 64px; animation: nt-redeem-fade var(--nt-motion-enter, 180ms) var(--nt-motion-ease, ease-out); }
@keyframes nt-redeem-fade { from { opacity: 0; transform: translateY(4px); } to { opacity: 1; transform: none; } }

/* 极简极光页头 */
.nt-redeem-hero {
  position: relative;
  padding: 28px 20px 58px;
  text-align: center;
  background:
    radial-gradient(640px 220px at 50% 0%, color-mix(in srgb, var(--ui-accent) 14%, transparent), transparent 72%),
    linear-gradient(180deg, color-mix(in srgb, var(--ui-accent-soft) 55%, transparent) 0%, transparent 100%);
  border-bottom: 1px solid color-mix(in srgb, var(--ui-border) 75%, transparent);
}
.nt-redeem-hero-inner { max-width: 680px; margin: 0 auto; }
.nt-redeem-hero h1 { font-size: clamp(24px, 2.8vw, 30px); font-weight: 700; letter-spacing: -0.02em; color: var(--ui-text-primary); line-height: 1.25; }
.nt-redeem-subtitle { margin-top: 8px; font-size: 14px; line-height: 1.6; color: var(--ui-text-secondary); }
.nt-redeem-trust { display: flex; flex-wrap: wrap; align-items: center; justify-content: center; gap: 8px 18px; margin-top: 14px; font-size: 12px; color: var(--ui-text-secondary); }
.nt-redeem-trust li { display: inline-flex; align-items: center; gap: 5px; }
.nt-redeem-trust svg { color: var(--ui-accent); flex: none; }

/* 600px 居中悬浮聚焦单卡 */
.nt-redeem-shell { width: min(600px, calc(100% - 32px)); margin: -34px auto 0; position: relative; z-index: 2; transition: width 240ms var(--nt-motion-ease); }
.nt-redeem-shell.is-wide-step { width: min(740px, calc(100% - 32px)); }
.nt-redeem-card { padding: 24px 26px; border: 1px solid var(--ui-border); border-radius: 20px; background: var(--ui-bg-elevated); box-shadow: var(--nt-card-shadow); }

/* 显式 3 步横向进度条 */
.nt-redeem-stepper { display: flex; align-items: center; justify-content: space-between; gap: 8px; padding-bottom: 20px; margin-bottom: 20px; border-bottom: 1px solid var(--ui-border); font-size: 12.5px; color: var(--ui-text-muted); }
.nt-redeem-stepper li { display: inline-flex; align-items: center; gap: 7px; white-space: nowrap; }
.nt-step-circle { display: grid; place-items: center; width: 22px; height: 22px; flex: none; border-radius: 50%; border: 1.5px solid var(--ui-border-strong); font-size: 11px; font-weight: 650; font-variant-numeric: tabular-nums; transition: background-color 200ms ease, border-color 200ms ease, color 200ms ease, box-shadow 200ms ease; }
.nt-redeem-stepper .current { color: var(--ui-text-primary); font-weight: 600; }
.nt-redeem-stepper .current .nt-step-circle { border-color: var(--ui-accent); background: var(--ui-accent); color: var(--ui-text-on-accent); box-shadow: 0 0 0 3px color-mix(in srgb, var(--ui-accent) 18%, transparent); }
.nt-redeem-stepper .done { color: var(--ui-accent); font-weight: 500; }
.nt-redeem-stepper .done .nt-step-circle { border-color: var(--ui-accent); background: var(--ui-accent-soft); color: var(--ui-accent); }
.nt-step-line { flex: 1; height: 1.5px; min-width: 16px; border-radius: 999px; background: var(--ui-border-strong); transition: background-color 200ms ease; }
.nt-step-line.active { background: var(--ui-accent); }

.nt-redeem-stage { display: grid; gap: 16px; }
.nt-redeem-verify-form, .nt-redeem-confirm-form { display: grid; gap: 12px; }
.nt-field-label { display: block; font-size: 13px; font-weight: 600; color: var(--ui-text-primary); }
.nt-field-hint { font-size: 12px; line-height: 1.6; color: var(--ui-text-muted); }
.nt-inline-error { font-size: 12px; line-height: 1.5; color: var(--nt-warning-ink); }

/* 大号等宽卡密输入框（遵循 PR #92 单层焦框规范） */
.nt-code-input-wrap { position: relative; display: flex; align-items: center; }
.nt-code-input-icon { position: absolute; left: 14px; color: var(--ui-accent); pointer-events: none; }
.nt-code-input {
  width: 100%;
  height: 48px;
  padding: 0 14px 0 42px;
  border: 1px solid var(--ui-border-strong);
  border-radius: 12px;
  background: var(--nt-surface-input, var(--ui-bg-elevated));
  color: var(--ui-text-primary);
  font-family: var(--nt-font-mono, ui-monospace, SFMono-Regular, Menlo, Monaco, Consolas, monospace);
  font-size: 15px;
  font-weight: 600;
  letter-spacing: 0.05em;
  text-transform: uppercase;
  transition: border-color 120ms ease, box-shadow 120ms ease;
}
.nt-code-input::placeholder { color: var(--ui-text-muted); font-weight: 400; letter-spacing: 0.04em; }
.nt-text-input, .nt-lookup-textarea {
  width: 100%;
  border: 1px solid var(--ui-border-strong);
  border-radius: 10px;
  background: var(--nt-surface-input, var(--ui-bg-elevated));
  color: var(--ui-text-primary);
  font-size: 14px;
  transition: border-color 120ms ease, box-shadow 120ms ease;
}
.nt-text-input { height: 42px; padding: 0 12px; }
.nt-lookup-textarea { padding: 10px 12px; font-family: var(--nt-font-mono, ui-monospace, monospace); font-size: 12.5px; line-height: 1.6; resize: vertical; }
.nt-code-input:focus-visible, .nt-text-input:focus-visible, .nt-lookup-textarea:focus-visible {
  outline: none;
  border-color: var(--ui-accent);
  box-shadow: 0 0 0 3px color-mix(in srgb, var(--ui-accent) 18%, transparent);
}
.nt-text-input[aria-invalid="true"] { border-color: var(--nt-warning-ink); }
@media (forced-colors: active) {
  .nt-code-input:focus-visible, .nt-text-input:focus-visible, .nt-lookup-textarea:focus-visible {
    outline: 2px solid Highlight;
    outline-offset: 1px;
    box-shadow: none;
  }
}

.nt-redeem-primary, .nt-redeem-secondary {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  gap: 8px;
  min-height: 46px;
  padding: 0 18px;
  border-radius: 12px;
  font-size: 14px;
  font-weight: 600;
  text-decoration: none;
  transition: background-color 120ms ease, border-color 120ms ease, color 120ms ease, transform 240ms var(--nt-ease-spring);
}
.nt-redeem-primary { width: 100%; }
.nt-redeem-primary:disabled, .nt-redeem-secondary:disabled { opacity: 0.58; cursor: not-allowed; }
.nt-redeem-secondary { border: 1px solid var(--ui-border-strong); background: var(--ui-bg-soft); color: var(--ui-text-primary); flex: none; }
.nt-redeem-secondary:hover:not(:disabled) { border-color: var(--ui-accent); color: var(--ui-accent); }
.nt-redeem-actions { display: flex; align-items: center; gap: 10px; margin-top: 4px; }
.nt-redeem-actions .nt-redeem-primary { flex: 1; }

/* 智能引导 / 状态提示卡 */
.nt-redeem-notice, .nt-redeem-login-gate { display: grid; gap: 8px; padding: 14px 16px; border-radius: 12px; border: 1px solid var(--ui-border); background: var(--ui-bg-soft); font-size: 13px; line-height: 1.6; }
.nt-redeem-notice.is-accent { border-color: color-mix(in srgb, #d99b18 35%, var(--ui-border)); background: color-mix(in srgb, #f5c94c 12%, var(--ui-bg-elevated)); }
.nt-redeem-notice.is-success { border-color: color-mix(in srgb, var(--ui-accent) 36%, var(--ui-border)); background: color-mix(in srgb, var(--ui-accent-soft) 65%, var(--ui-bg-elevated)); }
.nt-redeem-notice.is-error { border-color: var(--nt-warning-border); background: var(--nt-warning-bg); color: var(--nt-warning-ink); }
.nt-redeem-login-gate { border-color: color-mix(in srgb, var(--ui-accent) 30%, var(--ui-border)); background: color-mix(in srgb, var(--ui-accent-soft) 45%, var(--ui-bg-elevated)); }
.nt-notice-head { display: flex; align-items: center; gap: 7px; font-weight: 600; color: inherit; }
.nt-redeem-notice p, .nt-redeem-login-gate p { color: var(--ui-text-secondary); font-size: 12.5px; }
.nt-redeem-notice.is-error .nt-notice-head { font-weight: 500; }
.nt-notice-link { display: inline-flex; align-items: center; gap: 5px; width: fit-content; margin-top: 2px; font-size: 13px; font-weight: 600; color: var(--ui-accent); }
.nt-notice-link:hover { text-decoration: underline; text-underline-offset: 4px; }

/* Step 2 商品核销摘要卡 */
.nt-redeem-product-card { padding: 16px; border: 1px solid color-mix(in srgb, var(--ui-accent) 28%, var(--ui-border)); border-radius: 14px; background: color-mix(in srgb, var(--ui-accent-soft) 42%, var(--ui-bg-elevated)); display: grid; gap: 12px; }
.nt-product-top { display: flex; align-items: flex-start; justify-content: space-between; gap: 12px; }
.nt-product-identity { display: flex; align-items: center; gap: 12px; min-width: 0; }
.nt-product-icon, .nt-product-icon-fallback { width: 42px; height: 42px; flex: none; border-radius: 11px; border: 1px solid var(--ui-border); background: var(--ui-bg-elevated); }
.nt-product-icon { object-fit: contain; }
.nt-product-icon-fallback { display: grid; place-items: center; color: var(--ui-accent); }
.nt-product-titles { min-width: 0; }
.nt-product-titles h2 { font-size: 16px; font-weight: 650; color: var(--ui-text-primary); line-height: 1.35; overflow-wrap: anywhere; }
.nt-product-sku { margin-top: 2px; font-size: 12.5px; color: var(--ui-text-secondary); overflow-wrap: anywhere; }
.nt-valid-pill { display: inline-flex; align-items: center; gap: 4px; flex: none; padding: 3px 9px; border-radius: 999px; background: var(--ui-accent); color: var(--ui-text-on-accent); font-size: 11.5px; font-weight: 600; white-space: nowrap; }
.nt-product-meta { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 8px 14px; padding-top: 10px; border-top: 1px solid color-mix(in srgb, var(--ui-accent) 18%, var(--ui-border)); font-size: 12.5px; }
.nt-product-meta div { display: grid; gap: 2px; min-width: 0; }
.nt-product-meta div.is-full { grid-column: 1 / -1; }
.nt-product-meta dt { font-size: 11.5px; color: var(--ui-text-muted); }
.nt-product-meta dd { color: var(--ui-text-primary); font-weight: 500; line-height: 1.5; }

.nt-guest-section { display: grid; gap: 8px; }
.nt-optional-password { margin-top: 4px; border: 1px solid var(--ui-border); border-radius: 10px; background: var(--ui-bg-soft); overflow: hidden; }
.nt-optional-password > summary { display: flex; align-items: center; justify-content: space-between; gap: 8px; min-height: 38px; padding: 6px 12px; cursor: pointer; list-style: none; font-size: 12px; color: var(--ui-text-secondary); }
.nt-optional-password > summary::-webkit-details-marker { display: none; }
.nt-optional-password[open] > summary { border-bottom: 1px solid var(--ui-border); color: var(--ui-text-primary); }
.nt-optional-password[open] > summary svg { transform: rotate(90deg); }
.nt-optional-password-body { padding: 10px 12px; background: var(--ui-bg-elevated); display: grid; gap: 6px; }
.nt-redeem-captcha { display: grid; gap: 6px; }

/* Step 3 成功横幅、游客凭证与交付面板 */
.nt-step3-banner { display: flex; align-items: center; justify-content: space-between; flex-wrap: wrap; gap: 10px 14px; padding: 14px 16px; border-radius: 14px; border: 1px solid color-mix(in srgb, var(--ui-accent) 32%, var(--ui-border)); background: color-mix(in srgb, var(--ui-accent-soft) 55%, var(--ui-bg-elevated)); }
.nt-step3-banner-left { display: flex; align-items: center; gap: 10px; min-width: 0; }
.nt-step3-check { display: grid; place-items: center; width: 32px; height: 32px; flex: none; border-radius: 50%; background: var(--ui-accent); color: var(--ui-text-on-accent); }
.nt-step3-banner h2 { font-size: 15px; font-weight: 650; color: var(--ui-text-primary); }
.nt-step3-order-no { margin-top: 2px; font-size: 12px; color: var(--ui-text-secondary); }
.nt-step3-order-no code { font-family: var(--nt-font-mono, ui-monospace, monospace); font-weight: 600; color: var(--ui-text-primary); }
.nt-step3-order-link { display: inline-flex; align-items: center; gap: 4px; font-size: 12.5px; font-weight: 600; color: var(--ui-accent); white-space: nowrap; }
.nt-step3-order-link:hover { text-decoration: underline; text-underline-offset: 4px; }

.nt-guest-cred-card { display: grid; gap: 8px; padding: 12px 14px; border-radius: 12px; border: 1px dashed var(--ui-border-strong); background: var(--ui-bg-soft); font-size: 12.5px; }
.nt-guest-cred-head { display: flex; align-items: center; justify-content: space-between; gap: 8px; flex-wrap: wrap; }
.nt-guest-cred-head strong { display: inline-flex; align-items: center; gap: 6px; font-size: 12.5px; color: var(--ui-text-primary); }
.nt-guest-cred-head strong svg { color: var(--ui-accent); }
.nt-copy-btn { display: inline-flex; align-items: center; gap: 5px; min-height: 28px; padding: 0 10px; border-radius: 8px; border: 1px solid var(--ui-border-strong); background: var(--ui-bg-elevated); font-size: 11.5px; font-weight: 500; color: var(--ui-text-primary); }
.nt-copy-btn:hover { border-color: var(--ui-accent); color: var(--ui-accent); }
.nt-guest-cred-hint { font-size: 12px; color: var(--ui-text-muted); line-height: 1.5; }
.nt-guest-cred-grid { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 8px; }
.nt-guest-cred-grid > div { display: grid; gap: 2px; padding: 8px 10px; border-radius: 8px; background: var(--ui-bg-elevated); border: 1px solid var(--ui-border); min-width: 0; }
.nt-guest-cred-grid span { font-size: 11px; color: var(--ui-text-muted); }
.nt-guest-cred-grid code { font-family: var(--nt-font-mono, ui-monospace, monospace); font-size: 12.5px; font-weight: 600; color: var(--ui-text-primary); overflow-wrap: anywhere; }

.nt-preparing-box { display: flex; flex-direction: column; align-items: center; gap: 8px; padding: 28px 16px; border: 1px solid var(--ui-border); border-radius: 14px; background: var(--ui-bg-soft); text-align: center; }
.nt-preparing-box h3 { font-size: 15px; font-weight: 600; color: var(--ui-text-primary); }
.nt-preparing-box p { font-size: 12.5px; color: var(--ui-text-secondary); }
.nt-accent-icon { color: var(--ui-accent); }
.nt-step3-panel-wrap, .nt-step3-redirect-box { display: grid; gap: 12px; }
.nt-step3-hint { font-size: 12.5px; line-height: 1.6; color: var(--ui-text-secondary); }
.nt-step3-footer { display: flex; justify-content: center; padding-top: 8px; border-top: 1px solid var(--ui-border); }
.nt-text-btn { display: inline-flex; align-items: center; gap: 6px; min-height: 34px; padding: 0 10px; font-size: 12.5px; color: var(--ui-text-muted); }
.nt-text-btn:hover { color: var(--ui-accent); }

/* 主卡下方自助服务折叠区 */
.nt-redeem-self-service { margin-top: 22px; display: grid; gap: 10px; }
.nt-self-service-heading { font-size: 12.5px; font-weight: 600; color: var(--ui-text-muted); padding-left: 4px; }
.nt-self-collapsible { border: 1px solid var(--ui-border); border-radius: 14px; background: var(--ui-bg-elevated); overflow: hidden; box-shadow: var(--nt-card-shadow); }
.nt-self-collapsible > summary { display: flex; align-items: center; justify-content: space-between; gap: 12px; min-height: 46px; padding: 10px 16px; cursor: pointer; list-style: none; font-size: 13.5px; font-weight: 500; color: var(--ui-text-primary); }
.nt-self-collapsible > summary::-webkit-details-marker { display: none; }
.nt-self-summary-left { display: inline-flex; align-items: center; gap: 8px; }
.nt-self-summary-left svg { color: var(--ui-accent); flex: none; }
.nt-self-chevron { color: var(--ui-text-muted); flex: none; transition: transform 220ms var(--nt-ease-spring); }
.nt-self-collapsible[open] > summary { border-bottom: 1px solid var(--ui-border); }
.nt-self-collapsible[open] .nt-self-chevron { transform: rotate(90deg); }
.nt-self-body { padding: 14px 16px; display: grid; gap: 10px; }

.nt-lookup-bar { display: flex; align-items: center; justify-content: space-between; gap: 12px; }
.nt-lookup-counter { font-size: 12px; color: var(--ui-text-muted); font-variant-numeric: tabular-nums; }
.nt-lookup-submit { display: inline-flex; align-items: center; justify-content: center; gap: 6px; min-height: 36px; padding: 0 14px; border-radius: 9px; border: 1px solid var(--ui-accent); background: var(--ui-accent-soft); color: var(--ui-accent); font-size: 12.5px; font-weight: 600; }
.nt-lookup-submit:hover:not(:disabled) { background: var(--ui-accent); color: var(--ui-text-on-accent); }
.nt-lookup-submit:disabled { opacity: 0.5; cursor: not-allowed; }

.nt-lookup-results { display: grid; gap: 10px; padding-top: 8px; border-top: 1px solid var(--ui-border); }
.nt-lookup-chips { display: flex; flex-wrap: wrap; gap: 6px; }
.nt-chip { display: inline-flex; align-items: center; padding: 3px 9px; border-radius: 999px; border: 1px solid var(--ui-border); background: var(--ui-bg-soft); font-size: 11.5px; font-weight: 600; color: var(--ui-text-secondary); font-variant-numeric: tabular-nums; }
.nt-chip.is-unused { border-color: color-mix(in srgb, var(--ui-accent) 32%, var(--ui-border)); background: var(--ui-accent-soft); color: var(--ui-accent); }
.nt-chip.is-redeemed { color: var(--ui-text-primary); }
.nt-chip.is-invalid { color: var(--nt-warning-ink); }

.nt-lookup-list { display: grid; gap: 8px; }
.nt-lookup-row { display: grid; gap: 4px; padding: 10px 12px; border-radius: 10px; border: 1px solid var(--ui-border); background: var(--ui-bg-soft); font-size: 12px; }
.nt-lookup-row-main { display: flex; align-items: center; justify-content: space-between; gap: 8px; }
.nt-lookup-code { font-family: var(--nt-font-mono, ui-monospace, monospace); font-weight: 600; color: var(--ui-text-primary); }
.nt-status-pill { display: inline-flex; padding: 1px 8px; border-radius: 999px; font-size: 11px; font-weight: 600; background: var(--ui-bg-elevated); border: 1px solid var(--ui-border); color: var(--ui-text-secondary); }
.nt-status-pill.is-unused { border-color: color-mix(in srgb, var(--ui-accent) 35%, var(--ui-border)); background: var(--ui-accent-soft); color: var(--ui-accent); }
.nt-status-pill.is-redeemed { color: var(--ui-text-primary); }
.nt-status-pill.is-voided, .nt-status-pill.is-expired, .nt-status-pill.is-invalid { color: var(--nt-warning-ink); }
.nt-lookup-row-sub { display: flex; flex-wrap: wrap; justify-content: space-between; gap: 4px 12px; color: var(--ui-text-muted); font-size: 11.5px; }
.nt-lookup-order { font-family: var(--nt-font-mono, ui-monospace, monospace); }

.nt-faq-list { gap: 12px; }
.nt-faq-item h3 { font-size: 13px; font-weight: 600; color: var(--ui-text-primary); }
.nt-faq-item p { margin-top: 4px; font-size: 12.5px; line-height: 1.65; color: var(--ui-text-secondary); }

.nt-spin { animation: nt-redeem-spin 0.8s linear infinite; }
@keyframes nt-redeem-spin { to { transform: rotate(360deg); } }

@media (max-width: 640px) {
  .nt-redeem-hero { padding: 20px 16px 48px; }
  .nt-redeem-shell, .nt-redeem-shell.is-wide-step { width: calc(100% - 24px); margin-top: -28px; }
  .nt-redeem-card { padding: 18px 16px; border-radius: 16px; }
  .nt-redeem-stepper { font-size: 11.5px; gap: 6px; padding-bottom: 14px; margin-bottom: 16px; }
  .nt-product-meta, .nt-guest-cred-grid { grid-template-columns: minmax(0, 1fr); }
  .nt-redeem-actions { flex-direction: column-reverse; }
  .nt-redeem-actions .nt-redeem-secondary, .nt-redeem-actions .nt-redeem-primary { width: 100%; min-height: 44px; }
  .nt-self-collapsible > summary, .nt-lookup-submit { min-height: 44px; }
}
@media (prefers-reduced-motion: reduce) {
  .nt-redeem-page, .nt-spin { animation: none; }
  .nt-redeem-shell, .nt-step-circle, .nt-step-line, .nt-self-chevron { transition: none; }
}
</style>
