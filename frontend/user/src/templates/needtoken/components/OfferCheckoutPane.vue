<template>
  <aside class="nt-offer-checkout" :aria-label="t('checkout.submitTitle')" data-offer-checkout-pane>
    <section
      v-if="embeddedSession"
      class="nt-offer-embedded-handoff"
      role="status"
      aria-live="polite"
      data-offer-embedded-session
    >
      <div class="nt-offer-handoff-icon" aria-hidden="true">
        <LoaderCircle v-if="embeddedVerifying" :size="24" class="nt-spin" />
        <LockKeyhole v-else :size="24" />
      </div>
      <h2>{{ embeddedVerifying ? t('payment.moincashEmbed.verifyingTitle') : t('payment.moincashEmbed.offerSessionTitle') }}</h2>
      <p>{{ embeddedVerifyError || (embeddedVerifying ? t('payment.moincashEmbed.verifyingDesc') : t('payment.moincashEmbed.offerSessionDesc')) }}</p>

      <div class="nt-offer-embedded-meta">
        <div>
          <span>{{ t('payment.orderNo') }}</span>
          <code>{{ embeddedSession.orderNo }}</code>
        </div>
        <div v-if="embeddedSession.amountDisplay">
          <span>{{ t('payment.payableAmountLabel') }}</span>
          <strong>{{ embeddedSession.amountDisplay }}</strong>
        </div>
        <div v-if="embeddedSession.orderAmountDisplay" class="nt-offer-embedded-origin-row">
          <span>{{ t('payment.moincashEmbed.orderAmountLabel') }}</span>
          <small>{{ embeddedSession.orderAmountDisplay }}</small>
        </div>
      </div>

      <GuestAutoPasswordBanner
        v-if="!embeddedModalOpen"
        :order-no="embeddedSession.orderNo"
        class="w-full text-left"
      />

      <div class="nt-offer-embedded-actions">
        <button
          type="button"
          class="nt-offer-cta nt-button-purchase"
          data-offer-embedded-reopen
          :disabled="embeddedRecreating"
          @click="handleReopenOrRecreateEmbedded"
        >
          <LoaderCircle v-if="embeddedRecreating" :size="16" class="nt-spin" aria-hidden="true" />
          <span>{{ embeddedNeedsRecreate ? t('payment.moincashEmbed.recreateCheckout') : t('payment.moincashEmbed.reopenCheckout') }}</span>
          <ArrowRight v-if="!embeddedRecreating" :size="16" aria-hidden="true" />
        </button>
        <div class="nt-offer-embedded-subactions">
          <button
            v-if="embeddedSession.payUrl && !embeddedNeedsRecreate"
            type="button"
            class="nt-offer-embedded-secondary"
            data-offer-embedded-hosted
            @click="openEmbeddedHostedFallback(embeddedSession.payUrl)"
          >
            <span>{{ t('payment.moincashEmbed.goHostedCta') }}</span>
            <ExternalLink :size="13" aria-hidden="true" />
          </button>
          <button
            type="button"
            class="nt-offer-embedded-link"
            data-offer-embedded-change-method
            @click="goToEmbeddedPaymentPage"
          >
            <span>{{ t('payment.moincashEmbed.changeMethodCta') }}</span>
          </button>
        </div>
      </div>

      <MoinCashEmbed
        mode="modal"
        :open="embeddedModalOpen"
        :client-secret="embeddedSession.clientSecret"
        :embed-origin="embeddedSession.embedOrigin"
        :pay-url="embeddedSession.payUrl"
        :order-no="embeddedSession.orderNo"
        :payment-id="embeddedSession.paymentId"
        :selected-method="embeddedSession.paymentMethod"
        :has-sidebar-panel="hasVisibleGuestBanner"
        :can-recreate-session="true"
        :amount-display="embeddedSession.amountDisplay"
        :order-amount-display="embeddedSession.orderAmountDisplay"
        :channel-name="embeddedSession.channelName"
        :verifying="embeddedVerifying"
        :verify-error="embeddedVerifyError"
        @paid="handleEmbeddedPaid"
        @session-invalidated="handleEmbeddedSessionInvalidated"
        @external-redirect="handleEmbeddedExternalRedirect"
        @recreate-session="recreateEmbeddedPayment"
        @fallback-hosted="openEmbeddedHostedFallback"
        @change-method="goToEmbeddedPaymentPage"
        @close="embeddedModalOpen = false"
      >
        <template #banner="{ variant }">
          <GuestAutoPasswordBanner
            :order-no="embeddedSession.orderNo"
            :variant="variant"
            @visible-change="handleGuestBannerVisibleChange"
          />
        </template>
      </MoinCashEmbed>
    </section>

    <section v-else-if="paymentTarget" class="nt-offer-handoff" role="status" aria-live="polite" :aria-busy="submitting">
      <div class="nt-offer-handoff-icon" aria-hidden="true">
        <LoaderCircle v-if="submitting" :size="26" class="nt-spin" />
        <LockKeyhole v-else :size="26" />
      </div>
      <h2>{{ t('needtoken.purchaseFlow.orderCreated') }}</h2>
      <p>{{ t(paymentNavigationFailed ? 'needtoken.purchaseFlow.paymentRouteFailed' : 'needtoken.purchaseFlow.openingPayment') }}</p>
      <button
        v-if="paymentNavigationFailed"
        type="button"
        class="nt-offer-cta nt-button-purchase"
        :disabled="submitting"
        @click="retryPaymentNavigation"
      >
        <span>{{ t('needtoken.purchaseFlow.continuePayment') }}</span>
        <ArrowRight :size="16" aria-hidden="true" />
      </button>
    </section>

    <fieldset v-else class="nt-offer-form" :disabled="submitting" :aria-busy="submitting">
      <!-- 1. 大号单价 / 币种切换 / 同行紧凑数量步进器 -->
      <div class="nt-offer-price-section">
        <div class="nt-offer-price-head">
          <span class="nt-offer-price-caption">
            {{ quantity > 1 ? t('needtoken.offerPage.orderTotalLabel') : t('needtoken.offerPage.unitPriceLabel') }}
          </span>
          <DisplayCurrencySelector compact hide-label mobile-code />
        </div>

        <div class="nt-offer-price-main" :class="{ 'is-refreshing': previewLoading || couponRefreshing }">
          <div class="nt-offer-price-figures" aria-live="polite">
            <strong :key="priceAnimKey" class="nt-offer-price-value" :class="{ 'is-unconfirmed': !hasKnownPrice }">
              {{ displayAmountText }}
            </strong>
            <span v-if="hasKnownPrice" class="nt-offer-price-unit">
              {{ quantity > 1 ? t('needtoken.offerPage.totalUnitSuffix', { count: quantity }) : `/ ${unitSuffixText}` }}
            </span>
            <s v-if="displayOriginalText" class="nt-offer-price-original" data-offer-original-price>{{ displayOriginalText }}</s>
          </div>

          <div v-if="showQuantityStepper && canOrder" class="nt-offer-qty" data-offer-quantity-control>
            <button
              type="button"
              :aria-label="t('needtoken.purchaseServices.decreaseQuantity')"
              :disabled="quantity <= quantityEffectiveMin"
              @click="emit('update:quantity', Math.max(quantityEffectiveMin, quantity - 1))"
            >
              <Minus :size="13" aria-hidden="true" />
            </button>
            <input
              id="nt-offer-quantity"
              type="text"
              inputmode="numeric"
              :aria-label="t('productDetail.quantity')"
              :value="quantity"
              @change="emit('quantityInput', $event)"
              @keydown.enter.prevent="($event.target as HTMLInputElement)?.blur()"
            />
            <button
              type="button"
              :aria-label="t('needtoken.purchaseServices.increaseQuantity')"
              :disabled="quantityEffectiveLimit !== null && quantity >= quantityEffectiveLimit"
              @click="emit('update:quantity', quantity + 1)"
            >
              <Plus :size="13" aria-hidden="true" />
            </button>
          </div>
        </div>

        <div v-if="hasDiscountMeta || isConverted || quantity > 1" class="nt-offer-price-meta">
          <span
            v-if="activeRegionDiscountTagText"
            class="nt-offer-price-tag is-region"
            data-offer-region-discount-tag
          >
            {{ activeRegionDiscountTagText }}
          </span>
          <span v-if="showMemberBadge" class="nt-offer-price-tag">{{ t('products.memberPriceTag') }}</span>
          <span v-else-if="hasWholesaleActive" class="nt-offer-price-tag">{{ t('products.wholesaleTag') }}</span>
          <span v-if="discountSavedText" class="nt-offer-price-tag">{{ discountSavedText }}</span>
          <span v-if="quantity > 1 && unitPriceText" class="nt-offer-price-note">
            {{ t('needtoken.offerPage.unitMultiplyHint', { unit: unitPriceText, count: quantity }) }}
          </span>
          <span v-if="isConverted && settlementAmountText" class="nt-offer-price-note">
            {{ t('needtoken.variants.settlementPrice', { price: settlementAmountText }) }}
          </span>
        </div>
      </div>

      <!-- 2. 多 SKU（2~4 个）滑动胶囊分段条 -->
      <div v-if="skuLayoutMode === 'inline_segmented' && activeSkus.length > 1" class="nt-offer-sku-block">
        <div
          ref="skuRailEl"
          class="nt-offer-sku-rail"
          :class="{ 'has-thumb': skuThumbVisible }"
          role="radiogroup"
          :aria-label="t('productDetail.skuTitle')"
        >
          <span
            class="nt-sliding-thumb nt-offer-sku-thumb"
            :class="{ 'is-ready': skuThumbReady }"
            :style="skuThumbStyle"
            aria-hidden="true"
          />
          <button
            v-for="(sku, idx) in activeSkus"
            :key="sku.id"
            type="button"
            role="radio"
            class="nt-offer-sku-btn"
            :class="{ 'is-selected': normalizeSkuId(sku.id) === selectedSkuId, 'is-unavailable': !isOptionPurchasable(sku) }"
            :aria-checked="normalizeSkuId(sku.id) === selectedSkuId"
            :data-sku-active="normalizeSkuId(sku.id) === selectedSkuId ? 'true' : undefined"
            @click="emit('selectSku', sku)"
            @keydown="onSkuRailKeydown($event, idx)"
          >
            <span class="truncate">{{ skuDisplayText(sku) }}</span>
          </button>
        </div>
      </div>

      <!-- 3. 会员专属商品未登录态 -->
      <div v-if="requiresLogin" class="nt-offer-login-gate" data-offer-login-gate>
        <p class="nt-offer-login-gate-copy">{{ t('needtoken.offerPage.memberOnlyHint') }}</p>
        <router-link :to="loginRedirectTarget" class="nt-offer-cta nt-button-purchase">
          <span>{{ t('productDetail.loginToBuy') }}</span>
          <ArrowRight :size="16" class="nt-offer-cta-arrow" aria-hidden="true" />
        </router-link>
        <p class="nt-offer-secure">
          <LockKeyhole :size="12" aria-hidden="true" />
          <span>{{ t('needtoken.offerPage.secureHint') }}</span>
        </p>
      </div>

      <!-- 4. 一体化即时结账主体 -->
      <template v-else>
        <!-- 支付方式滑动下划线 Tab + 方式说明条 + 严格守卫的余额抵扣 -->
        <section class="nt-offer-payment" :aria-label="t('checkout.paymentMethod')">
          <div v-if="showNeedtokenBalanceOption" class="nt-offer-wallet" data-offer-wallet-box>
            <label class="nt-offer-wallet-toggle">
              <input v-model="useBalance" type="checkbox" :disabled="walletOnlyPayment" />
              <span>{{ t('payment.useBalance') }}</span>
              <strong class="nt-offer-wallet-amount">{{ walletLoading ? t('common.loading') : formatPrice(walletBalance, previewCurrency) }}</strong>
            </label>
            <div v-if="walletOnlyPayment || useBalance" class="nt-offer-wallet-meta">
              <span v-if="walletOnlyPayment">{{ t('payment.walletOnlyHint') }}</span>
              <span v-if="useBalance">{{ t('payment.walletDeductLabel') }}：{{ expectedWalletPaidDisplay }}</span>
              <span v-if="useBalance && !walletOnlyPayment">{{ t('payment.onlinePayLabel') }}：{{ expectedOnlinePayDisplay }}</span>
              <span v-if="walletOnlyPayment && expectedOnlinePayCents > 0" class="is-warn">{{ t('payment.walletInsufficientHint') }}</span>
            </div>
          </div>

          <template v-if="!walletOnlyPayment && requiresOnlineChannel">
            <div v-if="paymentGroups.length" class="nt-offer-pay-tabs-wrap" data-offer-payment-catalog>
              <div
                ref="payTabsEl"
                class="nt-offer-pay-tabs"
                :class="{ 'is-scrollable': paymentGroups.length > 3, 'has-indicator': payThumbVisible }"
                role="tablist"
                :aria-label="t('checkout.paymentMethod')"
              >
                <button
                  v-for="(group, idx) in paymentGroups"
                  :key="group.key"
                  type="button"
                  role="tab"
                  class="nt-offer-pay-tab"
                  :class="{
                    'is-selected': activePayGroup?.key === group.key && !group.allDisabled,
                    'is-disabled': group.allDisabled,
                  }"
                  :disabled="group.allDisabled"
                  :aria-selected="activePayGroup?.key === group.key && !group.allDisabled"
                  :data-pay-active="activePayGroup?.key === group.key && !group.allDisabled ? 'true' : undefined"
                  :data-pay-group="group.key"
                  :title="group.allDisabled ? groupDisabledHint(group) : groupLabel(group)"
                  @click="selectPaymentGroupTab(group, $event)"
                  @keydown="onPayGroupKeydown($event, idx)"
                >
                  <img
                    v-if="group.iconSrc"
                    :src="group.iconSrc"
                    alt=""
                    class="nt-offer-pay-icon"
                    width="18"
                    height="18"
                  />
                  <Coins v-else-if="group.fallbackIconKind === 'coins'" :size="15" class="nt-offer-pay-icon-fallback" aria-hidden="true" />
                  <Wallet v-else-if="group.fallbackIconKind === 'wallet'" :size="15" class="nt-offer-pay-icon-fallback" aria-hidden="true" />
                  <ShieldCheck v-else-if="group.fallbackIconKind === 'checkout'" :size="15" class="nt-offer-pay-icon-fallback" aria-hidden="true" />
                  <CreditCard v-else :size="15" class="nt-offer-pay-icon-fallback" aria-hidden="true" />
                  <span class="nt-offer-pay-name">{{ groupLabel(group) }}</span>
                  <span
                    v-if="group.badgeText"
                    class="nt-offer-pay-badge"
                    :class="`is-${group.badgeTone}`"
                  >
                    {{ group.badgeText }}
                  </span>
                </button>
                <span
                  class="nt-offer-pay-indicator"
                  :class="{ 'is-ready': payThumbReady }"
                  :style="payIndicatorStyle"
                  aria-hidden="true"
                />
              </div>

              <!-- 第二行（复刻图 3 浅灰圆角容器）：多链加密货币展示网络胶囊，单网络大类仅极简说明一行；下方以 1px 分隔线衔接地区优惠胶囊行 -->
              <div
                class="nt-offer-pay-panel"
                :class="{
                  'is-warn': Boolean(activeChannelWarnText),
                  'has-network-row': Boolean(activePayGroup?.showNetworkRow),
                  'has-region-row': hasRegionOptions,
                }"
                role="tabpanel"
              >
                <template v-if="activePayGroup?.showNetworkRow">
                  <div class="nt-offer-network-row" data-offer-network-row>
                    <span class="nt-offer-network-label">{{ t('needtoken.offerPage.networkLabel') }}</span>
                    <div
                      class="nt-offer-network-pills"
                      role="radiogroup"
                      :aria-label="t('needtoken.offerPage.networkLabel')"
                    >
                      <button
                        v-for="opt in activePayGroup.options"
                        :key="opt.key"
                        type="button"
                        role="radio"
                        class="nt-offer-network-pill"
                        :class="{
                          'is-selected': activePayOption?.key === opt.key && !opt.disabled,
                          'is-disabled': opt.disabled,
                        }"
                        :disabled="opt.disabled"
                        :aria-checked="activePayOption?.key === opt.key && !opt.disabled"
                        :data-network-option="opt.networkKey || opt.paymentMethod"
                        :title="opt.disabled ? opt.disabledHint : opt.networkLabel"
                        @click="selectPaymentNetworkOption(opt)"
                      >
                        <img
                          v-if="opt.networkIconSrc"
                          :src="opt.networkIconSrc"
                          alt=""
                          class="nt-offer-network-icon"
                          width="16"
                          height="16"
                        />
                        <span>{{ opt.networkLabel }}</span>
                      </button>
                    </div>
                    <span
                      v-if="showInlineNetworkSandbox"
                      class="nt-offer-sandbox-pill"
                      data-offer-sandbox-badge
                    >
                      {{ t('needtoken.offerPage.sandboxBadge') }}
                    </span>
                  </div>
                </template>

                <Transition v-else name="nt-fade-shift" mode="out-in">
                  <div :key="activeChannelNoteKey" class="nt-offer-pay-note-inner">
                    <span class="nt-offer-pay-note-label">{{ t('needtoken.offerPage.paymentModePrefix') }}</span>
                    <span class="nt-offer-pay-note-text">{{ activeChannelWarnText || activeChannelDescText }}</span>
                    <span v-if="activePayOption?.isSandbox" class="nt-offer-sandbox-pill" data-offer-sandbox-badge>
                      {{ t('needtoken.offerPage.sandboxBadge') }}
                    </span>
                  </div>
                </Transition>

                <!-- 复刻图 3：1px hairline 分隔线自然衔接「地区」优惠胶囊行 -->
                <div v-if="hasRegionOptions" class="nt-offer-region-row" data-offer-region-row>
                  <span class="nt-offer-region-label">{{ t('needtoken.offerPage.regionLabel') }}</span>
                  <div
                    ref="regionPillsEl"
                    class="nt-offer-region-pills"
                    :role="isRegionRequired ? 'radiogroup' : 'group'"
                    :aria-label="t('needtoken.offerPage.regionLabel')"
                  >
                    <button
                      v-for="(opt, rIdx) in enabledRegionOptions"
                      :key="opt.region_code"
                      type="button"
                      :role="isRegionRequired ? 'radio' : undefined"
                      class="nt-offer-region-pill"
                      :class="{ 'is-selected': normalizedSelectedRegionCode === opt.region_code }"
                      :aria-checked="isRegionRequired ? normalizedSelectedRegionCode === opt.region_code : undefined"
                      :aria-pressed="!isRegionRequired ? normalizedSelectedRegionCode === opt.region_code : undefined"
                      :data-region-option="opt.region_code"
                      :data-region-selected="normalizedSelectedRegionCode === opt.region_code ? 'true' : undefined"
                      @click="handleSelectRegion(opt.region_code)"
                      @keydown="onRegionPillKeydown($event, rIdx)"
                    >
                      <span class="nt-offer-region-name">{{ regionOptionLabel(opt) }}</span>
                      <span v-if="regionOptionDiscountText(opt)" class="nt-offer-region-off">{{ regionOptionDiscountText(opt) }}</span>
                    </button>
                  </div>
                </div>

                <div
                  v-if="showPaySubmeta"
                  class="nt-offer-pay-submeta"
                >
                  <span v-if="activeChannelWarnText" class="nt-offer-pay-submeta-text is-warn">
                    {{ activeChannelWarnText }}
                  </span>
                  <span v-else-if="activeOptionFeeText" class="nt-offer-pay-submeta-text">
                    {{ t('needtoken.offerPage.paymentFeeSuffix', { fee: activeOptionFeeText }) }}
                  </span>
                  <span v-if="activePayOption?.isSandbox" class="nt-offer-sandbox-pill" data-offer-sandbox-badge>
                    {{ t('needtoken.offerPage.sandboxBadge') }}
                  </span>
                </div>
              </div>
            </div>

            <div v-else class="nt-offer-no-channels" data-offer-no-channels role="status">
              <p>{{ t('needtoken.offerPage.noChannelsHint') }}</p>
              <button type="button" class="nt-offer-no-channels-btn" @click="emit('openSupport')">
                <MessageCircle :size="13" aria-hidden="true" />
                <span>{{ t('needtoken.offerPage.contactSupportAction') }}</span>
              </button>
            </div>
          </template>

          <p v-else-if="!requiresOnlineChannel" class="nt-offer-wallet-covered" role="status">
            <Check :size="14" aria-hidden="true" />
            <span>{{ t('checkout.walletCoversAll') }}</span>
          </p>

          <!-- 无在线渠道卡片时（如钱包全额支付/仅余额支付/暂无在线渠道）独立展示紧凑地区优惠块 -->
          <div
            v-if="hasRegionOptions && (walletOnlyPayment || !requiresOnlineChannel || paymentGroups.length === 0)"
            class="nt-offer-pay-panel is-region-only"
          >
            <div class="nt-offer-region-row is-standalone" data-offer-region-row>
              <span class="nt-offer-region-label">{{ t('needtoken.offerPage.regionLabel') }}</span>
              <div
                ref="regionPillsEl"
                class="nt-offer-region-pills"
                :role="isRegionRequired ? 'radiogroup' : 'group'"
                :aria-label="t('needtoken.offerPage.regionLabel')"
              >
                <button
                  v-for="(opt, rIdx) in enabledRegionOptions"
                  :key="opt.region_code"
                  type="button"
                  :role="isRegionRequired ? 'radio' : undefined"
                  class="nt-offer-region-pill"
                  :class="{ 'is-selected': normalizedSelectedRegionCode === opt.region_code }"
                  :aria-checked="isRegionRequired ? normalizedSelectedRegionCode === opt.region_code : undefined"
                  :aria-pressed="!isRegionRequired ? normalizedSelectedRegionCode === opt.region_code : undefined"
                  :data-region-option="opt.region_code"
                  :data-region-selected="normalizedSelectedRegionCode === opt.region_code ? 'true' : undefined"
                  @click="handleSelectRegion(opt.region_code)"
                  @keydown="onRegionPillKeydown($event, rIdx)"
                >
                  <span class="nt-offer-region-name">{{ regionOptionLabel(opt) }}</span>
                  <span v-if="regionOptionDiscountText(opt)" class="nt-offer-region-off">{{ regionOptionDiscountText(opt) }}</span>
                </button>
              </div>
            </div>
          </div>
        </section>

        <!-- 联系方式区（游客极简单邮箱 + 悬浮提示气泡 + 折叠可选自定义密码；已登录极简账号胶囊） -->
        <section v-if="!userAuthStore.isAuthenticated" class="nt-offer-guest" :aria-label="t('needtoken.offerPage.contactEmailLabel')">
          <div class="nt-offer-field-head">
            <div class="nt-offer-field-label-group">
              <label for="nt-offer-email">{{ t('needtoken.offerPage.contactEmailLabel') }}</label>
              <Popover :open="emailHintOpen" :modal="false" @update:open="handleEmailHintOpenChange">
                <PopoverAnchor as-child>
                  <button
                    ref="emailHintTriggerEl"
                    type="button"
                    class="nt-offer-email-hint-trigger"
                    data-offer-email-hint-trigger
                    :aria-label="t('needtoken.offerPage.contactEmailHintAria')"
                    :aria-expanded="emailHintOpen"
                    :aria-controls="EMAIL_HINT_POPOVER_ID"
                    :aria-describedby="emailHintOpen ? EMAIL_HINT_POPOVER_ID : undefined"
                    @pointerenter="handleEmailHintPointerEnter"
                    @pointerleave="handleEmailHintPointerLeave"
                    @focus="handleEmailHintFocus"
                    @blur="handleEmailHintBlur"
                    @click="handleEmailHintClick"
                    @keydown.escape="handleEmailHintEscape"
                  >
                    <CircleHelp :size="14" aria-hidden="true" />
                  </button>
                </PopoverAnchor>
                <PopoverContent
                  :id="EMAIL_HINT_POPOVER_ID"
                  role="tooltip"
                  side="top"
                  align="start"
                  :side-offset="8"
                  :collision-padding="12"
                  class="nt-offer-email-hint-popover"
                  data-offer-email-hint-popover
                  @pointerenter="handleEmailHintContentEnter"
                  @pointerleave="handleEmailHintContentLeave"
                  @open-auto-focus.prevent
                  @close-auto-focus.prevent
                  @pointer-down-outside="handleEmailHintPointerDownOutside"
                  @interact-outside="handleEmailHintInteractOutside"
                >
                  <Info :size="14" class="nt-offer-email-hint-icon" aria-hidden="true" />
                  <span>{{ t('needtoken.offerPage.contactEmailHint') }}</span>
                </PopoverContent>
              </Popover>
            </div>
            <router-link :to="loginRedirectTarget" class="nt-offer-login-link">
              {{ t('needtoken.offerPage.haveAccountLogin') }}
              <ChevronRight :size="13" aria-hidden="true" />
            </router-link>
          </div>
          <input
            id="nt-offer-email"
            ref="guestEmailInputEl"
            v-model="guestEmail"
            type="email"
            autocomplete="email"
            inputmode="email"
            class="nt-offer-input"
            :aria-invalid="(Boolean(guestEmail) && !guestEmailValid) || (submitAttempted && !guestEmailValid)"
            :placeholder="t('needtoken.offerPage.contactEmailPlaceholder')"
          />
          <p v-if="(guestEmail && !guestEmailValid) || (submitAttempted && !guestEmailValid)" class="nt-offer-field-error" role="alert">
            {{ guestEmail.trim() ? t('error.email_invalid') : t('needtoken.offerPage.contactEmailRequired') }}
          </p>

          <details class="nt-offer-optional-pwd" data-offer-optional-password>
            <summary>
              <span>{{ t('needtoken.offerPage.customPasswordToggle') }}</span>
              <ChevronRight :size="13" aria-hidden="true" />
            </summary>
            <div class="nt-offer-optional-pwd-body">
              <input
                id="nt-offer-guest-password"
                v-model="guestPassword"
                type="password"
                autocomplete="new-password"
                minlength="6"
                class="nt-offer-input nt-offer-input--sm"
                :aria-invalid="Boolean(guestPassword.trim()) && !guestPasswordValid"
                :placeholder="t('needtoken.offerPage.customPasswordPlaceholder')"
              />
              <p v-if="guestPassword.trim() && !guestPasswordValid" class="nt-offer-field-error" role="alert">
                {{ t('checkout.errors.guestPasswordTooShort') }}
              </p>
            </div>
          </details>

          <div
            v-if="guestCaptchaEnabled"
            class="nt-offer-captcha"
            role="group"
            :aria-label="t('auth.common.captchaLabel')"
            data-offer-captcha
          >
            <ImageCaptcha
              v-if="captchaProvider === 'image'"
              ref="guestImageCaptchaRef"
              v-model="guestCaptchaPayload"
              :disabled="submitting"
              @config-stale="handleGuestCaptchaConfigStale"
            />
            <TurnstileCaptcha
              v-else-if="captchaProvider === 'turnstile'"
              ref="guestTurnstileRef"
              v-model="guestTurnstileToken"
              :site-key="guestTurnstileSiteKey"
            />
          </div>
        </section>

        <div v-else class="nt-offer-member-bar">
          <div class="nt-offer-member-pill">
            <span class="nt-offer-member-avatar" aria-hidden="true">{{ memberInitial }}</span>
            <span class="nt-offer-member-label">{{ t('needtoken.offerPage.signedInAs') }}</span>
            <strong class="nt-offer-member-email">{{ memberAccountLabel }}</strong>
          </div>
          <ApiAccountLinkBanner v-if="!isResellerTenant" next-path="/checkout" compact only-when-action-needed />
        </div>

        <!-- 手工交付表单（仅商品配置了 manual_form_schema 时渲染） -->
        <div v-if="manualFormProducts.length > 0" ref="manualFormWrapEl" class="nt-offer-manual-form">
          <CheckoutManualForm
            :manual-form-products="manualFormProducts"
            v-model="manualFormData"
            :submit-attempted="submitAttempted"
            :get-manual-field-label="getManualFieldLabel"
            :get-manual-field-placeholder="getManualFieldPlaceholder"
            :manual-field-error="manualFieldError"
            compact
          />
        </div>

        <!-- 极简「有优惠码？」展开行（严格遵守 requiresOnlinePayment 与分销门禁） -->
        <details v-if="voucherUi.visible" class="nt-offer-voucher" data-checkout-vouchers>
          <summary class="nt-offer-voucher-trigger">
            <span class="nt-offer-voucher-left">
              <TicketPercent :size="14" aria-hidden="true" />
              <span>{{ t(voucherUi.allowGiftCard ? 'needtoken.offerPage.voucherTriggerBoth' : 'needtoken.offerPage.voucherTriggerCoupon') }}</span>
            </span>
            <span class="nt-offer-voucher-right">
              <span v-if="voucherAppliedBadge" class="nt-offer-voucher-badge">{{ voucherAppliedBadge }}</span>
              <ChevronRight :size="14" class="nt-offer-voucher-chevron" aria-hidden="true" />
            </span>
          </summary>

          <div class="nt-offer-voucher-body">
            <div v-if="voucherUi.allowGiftCard" class="nt-offer-voucher-tabs" role="tablist" :aria-label="t('needtoken.checkoutVouchers.tabsLabel')">
              <button
                type="button"
                role="tab"
                data-voucher-tab="coupon"
                :aria-selected="voucherTab === 'coupon'"
                :class="{ active: voucherTab === 'coupon' }"
                @click="voucherTab = 'coupon'"
              >
                <TicketPercent :size="13" aria-hidden="true" />
                <span>{{ t('needtoken.checkoutVouchers.tabCoupon') }}</span>
              </button>
              <button
                type="button"
                role="tab"
                data-voucher-tab="giftcard"
                :aria-selected="voucherTab === 'giftcard'"
                :class="{ active: voucherTab === 'giftcard' }"
                @click="voucherTab = 'giftcard'"
              >
                <Gift :size="13" aria-hidden="true" />
                <span>{{ t('needtoken.checkoutVouchers.tabGiftCard') }}</span>
              </button>
            </div>

            <div v-if="voucherTab === 'coupon' || !voucherUi.allowGiftCard" class="nt-offer-coupon-panel" role="tabpanel" data-voucher-panel="coupon">
              <div class="nt-offer-coupon-row">
                <input
                  v-model="couponDraft"
                  type="text"
                  class="nt-offer-input nt-offer-input--sm"
                  :placeholder="t('checkout.couponPlaceholder')"
                  :aria-label="t('checkout.couponTitle')"
                  @keydown.enter.prevent="applyCouponDraft"
                />
                <button
                  type="button"
                  class="nt-offer-voucher-apply"
                  :disabled="couponRefreshing || !couponDraft.trim()"
                  @click="applyCouponDraft"
                >
                  {{ t('needtoken.checkoutVouchers.applyAction') }}
                </button>
                <button v-if="couponCode.trim()" type="button" class="nt-offer-voucher-clear" @click="clearCoupon">
                  {{ t('needtoken.checkoutVouchers.clearAction') }}
                </button>
              </div>
              <div
                v-if="regionCouponBlocked"
                class="nt-offer-region-coupon-hint"
                role="status"
                data-offer-region-coupon-hint
              >
                <span>{{ t(isRegionRequired ? 'needtoken.offerPage.regionCouponNotStackable' : 'needtoken.offerPage.regionCouponNotStackableOptional') }}</span>
                <button
                  v-if="!isRegionRequired"
                  type="button"
                  class="nt-offer-region-clear-btn"
                  data-offer-region-clear
                  @click="emit('clearRegion')"
                >
                  {{ t('needtoken.offerPage.regionClearAction') }}
                </button>
              </div>
            </div>

            <div v-else class="nt-offer-giftcard" role="tabpanel" data-voucher-panel="giftcard">
              <p class="nt-offer-giftcard-hint">{{ t('needtoken.checkoutGiftCard.hint') }}</p>
              <input
                v-model="giftCardCode"
                type="text"
                maxlength="80"
                autocomplete="off"
                :disabled="giftCardBusy"
                :placeholder="t('needtoken.checkoutGiftCard.placeholder')"
                :aria-label="t('needtoken.checkoutGiftCard.title')"
                class="nt-offer-input nt-offer-input--sm nt-offer-giftcard-input"
                @keydown.enter.prevent="handleRedeemGiftCard"
              />
              <div v-if="giftCardCaptchaEnabled && normalizedGiftCardCode" class="nt-offer-captcha">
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
              <div class="nt-offer-giftcard-actions">
                <button
                  type="button"
                  class="nt-offer-voucher-apply"
                  :disabled="giftCardBusy || !normalizedGiftCardCode"
                  @click="handlePreviewGiftCard"
                >
                  {{ giftCardPreviewing ? t('common.loading') : t('needtoken.checkoutGiftCard.previewAction') }}
                </button>
                <button
                  type="button"
                  class="nt-offer-voucher-apply is-primary"
                  :disabled="giftCardBusy || !normalizedGiftCardCode"
                  @click="handleRedeemGiftCard"
                >
                  {{ giftCardRedeeming ? t('needtoken.checkoutGiftCard.redeeming') : t('needtoken.checkoutGiftCard.redeemAction') }}
                </button>
              </div>
              <p v-if="giftCardPreview" class="nt-offer-giftcard-msg is-info" role="status">
                {{ t('needtoken.checkoutGiftCard.previewResult', { amount: formatPrice(giftCardPreview.amount, giftCardPreview.currency || previewCurrency), name: giftCardPreview.name || giftCardPreview.code }) }}
              </p>
              <p v-if="giftCardSuccess" class="nt-offer-giftcard-msg is-success" role="status">{{ giftCardSuccess }}</p>
              <p v-if="giftCardError" class="nt-offer-giftcard-msg is-error" role="alert">{{ giftCardError }}</p>
            </div>
          </div>
        </details>

        <!-- 实质错误 / 阻断提示 -->
        <p v-if="visibleAlertMessage" class="nt-offer-alert" :class="`is-${visibleAlertLevel}`" role="alert">
          {{ visibleAlertMessage }}
        </p>

        <!-- 全宽主按钮 + 安全微提示 -->
        <div class="nt-offer-submit-wrap">
          <button
            type="button"
            class="nt-offer-cta nt-button-purchase"
            data-offer-submit
            :disabled="submitting || !canOrder"
            :aria-busy="submitting"
            @click="onClickSubmit"
          >
            <LoaderCircle v-if="submitting" :size="17" class="nt-spin" aria-hidden="true" />
            <span>{{ submitting ? t('checkout.submitting') : t('needtoken.offerPage.submitOrder') }}</span>
            <ArrowRight v-if="!submitting" :size="16" class="nt-offer-cta-arrow" aria-hidden="true" />
          </button>
          <p class="nt-offer-secure">
            <LockKeyhole :size="12" aria-hidden="true" />
            <span>{{ t('needtoken.offerPage.secureHint') }}</span>
          </p>
        </div>
      </template>
    </fieldset>

    <!-- 移动端单套吸底提交栏 -->
    <Teleport to="body">
      <div v-if="!paymentTarget && !embeddedSession" class="nt-offer-mobile-bar" data-offer-mobile-bar :aria-label="t('checkout.submitTitle')">
        <div class="nt-offer-mobile-info">
          <strong>{{ displayAmountText }}</strong>
          <span>{{ mobileSubtext }}</span>
        </div>
        <router-link v-if="requiresLogin" :to="loginRedirectTarget" class="nt-offer-mobile-cta nt-button-purchase">
          <span>{{ t('productDetail.loginToBuy') }}</span>
          <ArrowRight :size="15" aria-hidden="true" />
        </router-link>
        <button
          v-else
          type="button"
          class="nt-offer-mobile-cta nt-button-purchase"
          :disabled="submitting || !canOrder"
          :aria-busy="submitting"
          @click="onClickSubmit"
        >
          <LoaderCircle v-if="submitting" :size="15" class="nt-spin" aria-hidden="true" />
          <span>{{ submitting ? t('checkout.submitting') : t('needtoken.offerPage.submitOrder') }}</span>
          <ArrowRight v-if="!submitting" :size="15" aria-hidden="true" />
        </button>
      </div>
    </Teleport>
  </aside>
</template>

<script setup lang="ts">
import { computed, nextTick, onMounted, onUnmounted, ref, watch } from 'vue'
import { onBeforeRouteLeave, onBeforeRouteUpdate, useRouter } from 'vue-router'
import { useI18n } from 'vue-i18n'
import {
  ArrowRight,
  Check,
  ChevronRight,
  CircleHelp,
  Coins,
  CreditCard,
  ExternalLink,
  Gift,
  Info,
  LoaderCircle,
  LockKeyhole,
  MessageCircle,
  Minus,
  Plus,
  ShieldCheck,
  TicketPercent,
  Wallet,
} from 'lucide-vue-next'
import { Popover, PopoverAnchor, PopoverContent } from '@/components/ui/popover'
import {
  giftCardAPI,
  guestOrderAPI,
  paymentAPI,
  userOrderAPI,
  type CaptchaPayload,
  type GiftCardPreviewResult,
  type GiftCardRedeemResult,
  type ProductRegionDiscountOption,
  type ProductRegionDiscountsConfig,
} from '../../../api'
import GuestAutoPasswordBanner from '../../../components/GuestAutoPasswordBanner.vue'
import ImageCaptcha from '../../../components/captcha/ImageCaptcha.vue'
import TurnstileCaptcha from '../../../components/captcha/TurnstileCaptcha.vue'
import CheckoutManualForm from '../../../components/checkout/CheckoutManualForm.vue'
import { useCheckout } from '../../../composables/useCheckout'
import { useAppStore } from '../../../stores/app'
import { useTelegramMiniAppStore } from '../../../stores/telegramMiniApp'
import { useUserProfileStore } from '../../../stores/userProfile'
import { useInvoiceRequestStore } from '../../../stores/invoiceRequest'
import { amountToCents } from '../../../utils/money'
import { isGuestOrderAutoPasswordIssued } from '../../../utils/guestOrderAuth'
import { isSafePaymentRedirectUrl } from '../../../utils/paymentDevice'
import { normalizeSkuId } from '../../../utils/sku'
import { useDisplayCurrency } from '../composables/useDisplayCurrency'
import { useSlidingIndicator } from '../composables/useSlidingIndicator'
import {
  isEmbeddedMoinCashPayment,
  isMoinCashSessionExpired,
  normalizeMoinPaymentMethod,
  resolveEmbeddedCheckoutAmounts,
  resolveMoinEmbedOrigin,
  type MoinSessionInvalidatedReason,
} from '../lib/moinCashEmbedProtocol'
import {
  buildCheckoutPaymentGroups,
  formatPaymentMethodDisplayName,
  pickDefaultOptionInGroup,
  readPreferredPaymentNetwork,
  rememberPreferredPaymentNetwork,
  resolvePaymentCatalogSelection,
  type CheckoutPaymentGroup,
  type CheckoutPaymentOption,
} from '../lib/offerPaymentCatalog'
import { isKnownPurchasePrice } from '../lib/purchaseSelection'
import {
  normalizeCheckoutVoucherTab,
  resolveCheckoutVoucherUiState,
  type CheckoutVoucherTab,
  type FulfillmentPreviewKind,
} from '../lib/purchaseFlowPresentation'
import {
  computeFallbackTotalAmount,
  shouldShowOfferQuantityStepper,
  type OfferSkuLayoutMode,
} from '../lib/offerCardPresentation'
import {
  computeRegionDiscountPreview,
  findEnabledRegionDiscountOption,
  formatRegionDiscountBadgeAmount,
  isRegionCouponStackBlocked,
  normalizeRegionCode,
  resolveRegionDiscountLabel,
} from '../lib/regionDiscounts'
import { shouldShowCheckoutWalletBox } from '../lib/walletVisibility'
import DisplayCurrencySelector from './DisplayCurrencySelector.vue'
import ApiAccountLinkBanner from './ApiAccountLinkBanner.vue'
import MoinCashEmbed from './MoinCashEmbed.vue'

const props = defineProps<{
  selectedSkuId: number
  activeSkus: any[]
  skuLayoutMode: OfferSkuLayoutMode
  skuDisplayText: (sku: any) => string
  isOptionPurchasable: (sku: any) => boolean
  currentUnitPrice: unknown
  originalUnitPrice: unknown
  hasSelectedDiscount: boolean
  showMemberBadge: boolean
  hasWholesaleActive: boolean
  priceSuffix: string
  quantity: number
  quantityEffectiveMin: number
  quantityEffectiveLimit: number | null
  requiresLogin: boolean
  canOrder: boolean
  cannotPurchaseReason: string
  purchaseWarning: string
  loginRedirectTarget: string | Record<string, any>
  fulfillmentKind: FulfillmentPreviewKind
  regionDiscounts?: ProductRegionDiscountsConfig | null
  selectedRegionCode?: string
}>()

const emit = defineEmits<{
  selectSku: [sku: any]
  selectRegion: [regionCode: string]
  clearRegion: []
  'update:quantity': [qty: number]
  quantityInput: [event: Event]
  openSupport: []
  pendingChange: [pending: boolean]
  orderCreated: [created: boolean]
  guestEmailChange: [email: string]
}>()

const { t, locale } = useI18n()
const router = useRouter()
const appStore = useAppStore()
const telegramMiniAppStore = useTelegramMiniAppStore()
const userProfileStore = useUserProfileStore()
const invoiceStore = useInvoiceRequestStore()
const { currency: displayCurrency, settlementCurrency, rate: displayCurrencyRate, format, formatSettlement, isConverted } = useDisplayCurrency()

interface EmbeddedCheckoutSession {
  orderNo: string
  paymentId: number
  channelId: number
  paymentMethod: string
  clientSecret: string
  embedOrigin: string
  payUrl: string
  expiresAt?: string
  invalidatedReason?: string
  paymentRoute: string
  isGuest: boolean
  guestAuth?: { email: string; order_password: string }
  channelName: string
  amountDisplay: string
  orderAmountDisplay: string
}

const PAID_ORDER_STATUSES = new Set(['paid', 'fulfilling', 'partially_delivered', 'delivered', 'completed'])
const embeddedSession = ref<EmbeddedCheckoutSession | null>(null)
const embeddedModalOpen = ref(false)
const embeddedVerifying = ref(false)
const embeddedRecreating = ref(false)
const embeddedVerifyError = ref('')
const hasVisibleGuestBanner = ref(false)
let embeddedPollTimer: number | null = null
let embeddedCaptureInFlight = false
let embeddedRedirecting = false
let embeddedFastPollRemaining = 0
let lastEmbeddedResumeAt = 0

const embeddedNeedsRecreate = computed(() => {
  const session = embeddedSession.value
  if (!session) return false
  return Boolean(
    !session.clientSecret ||
    session.invalidatedReason ||
    isMoinCashSessionExpired(session.expiresAt, appStore.getServerTime()),
  )
})

function handleGuestBannerVisibleChange(visible: boolean) {
  hasVisibleGuestBanner.value = visible
}

function stopEmbeddedPolling() {
  if (embeddedPollTimer !== null && typeof window !== 'undefined') {
    window.clearInterval(embeddedPollTimer)
    embeddedPollTimer = null
  }
}

function redirectToEmbeddedOrderDetail(session: EmbeddedCheckoutSession) {
  if (embeddedRedirecting) return
  embeddedRedirecting = true
  stopEmbeddedPolling()
  embeddedModalOpen.value = false
  const target = session.isGuest
    ? { name: 'guest-order-detail', params: { order_no: session.orderNo } }
    : { name: 'order-detail', params: { order_no: session.orderNo } }
  const fallbackPath = session.isGuest
    ? `/guest/orders/${encodeURIComponent(session.orderNo)}`
    : `/orders/${encodeURIComponent(session.orderNo)}`
  void router.push(target).catch(() => {
    window.location.assign(fallbackPath)
  })
}

async function pollEmbeddedOrderStatus() {
  const session = embeddedSession.value
  if (!session || embeddedRedirecting) return
  try {
    const response = session.isGuest && session.guestAuth
      ? await guestOrderAPI.detail(session.orderNo, session.guestAuth, { silentBusinessError: true })
      : await userOrderAPI.detail(session.orderNo, { silentBusinessError: true })
    const status = String(response.data?.data?.status || '').trim().toLowerCase()
    if (PAID_ORDER_STATUSES.has(status)) {
      redirectToEmbeddedOrderDetail(session)
      return
    }
    if (status === 'canceled' || status === 'expired') {
      stopEmbeddedPolling()
      embeddedVerifying.value = false
      embeddedVerifyError.value = status === 'canceled' ? t('payment.orderCanceled') : t('payment.orderExpired')
    }
  } catch {
    // 轮询遇临时网络抖动时静默等待下一次轮询
  }
}

function startEmbeddedPolling(intervalMs = 4000) {
  stopEmbeddedPolling()
  if (typeof window === 'undefined') return
  embeddedPollTimer = window.setInterval(() => {
    if (embeddedFastPollRemaining > 0) {
      embeddedFastPollRemaining -= 1
      if (embeddedFastPollRemaining === 0) {
        startEmbeddedPolling(4000)
      }
    }
    void pollEmbeddedOrderStatus()
  }, intervalMs)
}

async function captureEmbeddedPaymentSilently(session: EmbeddedCheckoutSession, reportError = false) {
  if (session.paymentId <= 0 || embeddedCaptureInFlight) return
  embeddedCaptureInFlight = true
  try {
    if (session.isGuest && session.guestAuth) {
      await guestOrderAPI.capturePayment(session.paymentId, session.guestAuth)
    } else {
      await paymentAPI.capture(session.paymentId)
    }
  } catch (err: any) {
    if (reportError) {
      embeddedVerifyError.value = err?.message || t('payment.captureFailed')
    }
  } finally {
    embeddedCaptureInFlight = false
  }
}

async function handleEmbeddedPaid() {
  const session = embeddedSession.value
  if (!session || embeddedRedirecting) return
  embeddedVerifying.value = true
  embeddedVerifyError.value = ''

  await captureEmbeddedPaymentSilently(session, true)
  await pollEmbeddedOrderStatus()
  if (!embeddedRedirecting) {
    embeddedFastPollRemaining = 20
    startEmbeddedPolling(1500)
  }
}

function handleEmbeddedSessionInvalidated(detail: { reason: MoinSessionInvalidatedReason; message?: string }) {
  const session = embeddedSession.value
  if (!session) return
  session.clientSecret = ''
  session.payUrl = ''
  session.invalidatedReason = detail.reason
  embeddedVerifyError.value = detail.message || (
    detail.reason === 'cancelled'
      ? t('payment.moincashEmbed.fallbackCancelledDesc')
      : t('payment.moincashEmbed.fallbackExpiredDesc')
  )
}

function handleEmbeddedExternalRedirect(detail: { url: string; strategy: string; method: string }) {
  const target = String(detail?.url || '').trim()
  if (!isSafePaymentRedirectUrl(target)) return
  if (detail.strategy === 'telegram_open_link' || (telegramMiniAppStore.isMiniApp && telegramMiniAppStore.isReady)) {
    telegramMiniAppStore.openLink(target)
    return
  }
  embeddedModalOpen.value = false
  window.location.assign(target)
}

async function recreateEmbeddedPayment() {
  const session = embeddedSession.value
  if (!session || embeddedRecreating.value || embeddedRedirecting) return
  embeddedRecreating.value = true
  embeddedVerifyError.value = ''
  try {
    const normalizedMethod = normalizeMoinPaymentMethod(session.paymentMethod)
    let created: any
    if (session.isGuest && session.guestAuth) {
      const response = await guestOrderAPI.createPayment({
        email: session.guestAuth.email,
        order_password: session.guestAuth.order_password,
        order_no: session.orderNo,
        channel_id: session.channelId,
        ...(normalizedMethod ? { payment_method: normalizedMethod } : {}),
      })
      created = response.data?.data
    } else {
      const response = await paymentAPI.create({
        order_no: session.orderNo,
        channel_id: session.channelId,
        ...(normalizedMethod ? { payment_method: normalizedMethod } : {}),
      })
      created = response.data?.data
    }
    if (!created || !isEmbeddedMoinCashPayment(created)) {
      if (created?.pay_url && isSafePaymentRedirectUrl(created.pay_url)) {
        openEmbeddedHostedFallback(created.pay_url)
        return
      }
      goToEmbeddedPaymentPage()
      return
    }
    const amounts = resolveEmbeddedCheckoutAmounts(created, previewCurrency.value, formatPrice)
    session.paymentId = Number(created.payment_id || session.paymentId || 0)
    session.clientSecret = String(created.client_secret || '').trim()
    session.payUrl = String(created.pay_url || '').trim()
    session.embedOrigin = resolveMoinEmbedOrigin(created.embed_origin, session.payUrl)
    session.paymentMethod = normalizeMoinPaymentMethod(created.selected_method) || normalizedMethod
    session.expiresAt = typeof created.expires_at === 'string' ? created.expires_at : undefined
    session.invalidatedReason = ''
    session.amountDisplay = amounts.amountDisplay || session.amountDisplay
    session.orderAmountDisplay = amounts.orderAmountDisplay || session.orderAmountDisplay
    embeddedVerifying.value = false
    embeddedModalOpen.value = true
    startEmbeddedPolling(4000)
  } catch (err: any) {
    embeddedVerifyError.value = err?.message || t('payment.createFailed')
  } finally {
    embeddedRecreating.value = false
  }
}

function handleReopenOrRecreateEmbedded() {
  if (embeddedNeedsRecreate.value) {
    void recreateEmbeddedPayment()
    return
  }
  embeddedModalOpen.value = true
}

function handlePageVisibilityResume() {
  if (typeof document !== 'undefined' && document.visibilityState !== 'visible') return
  const session = embeddedSession.value
  if (!session || embeddedRedirecting || session.paymentId <= 0) return
  const nowTs = Date.now()
  if (nowTs - lastEmbeddedResumeAt < 1500) return
  lastEmbeddedResumeAt = nowTs
  void captureEmbeddedPaymentSilently(session, false).then(() => pollEmbeddedOrderStatus())
  embeddedFastPollRemaining = Math.max(embeddedFastPollRemaining, 10)
  startEmbeddedPolling(1500)
}

function openEmbeddedHostedFallback(url: string) {
  const target = String(url || '').trim()
  if (!/^https?:\/\//i.test(target)) return
  if (telegramMiniAppStore.isMiniApp && telegramMiniAppStore.isReady) {
    telegramMiniAppStore.openLink(target)
    return
  }
  const paymentWindow = window.open('', '_blank')
  if (paymentWindow) {
    paymentWindow.opener = null
    paymentWindow.location.replace(target)
    return
  }
  window.location.assign(target)
}

function goToEmbeddedPaymentPage() {
  const session = embeddedSession.value
  if (!session) return
  stopEmbeddedPolling()
  embeddedModalOpen.value = false
  void router.push(session.paymentRoute)
}

const {
  userAuthStore, formatPrice, getImageUrl,
  manualFormProducts, manualFormData, submitAttempted, getManualFieldLabel, getManualFieldPlaceholder, manualFieldError,
  couponCode, isResellerTenant,
  guestEmail, guestPassword, guestEmailValid, guestPasswordValid,
  guestCaptchaEnabled, captchaProvider, guestCaptchaPayload, guestTurnstileToken, guestTurnstileSiteKey,
  guestImageCaptchaRef, guestTurnstileRef, handleGuestCaptchaConfigStale,
  hasPreview, previewCurrency, previewOriginal, previewCoupon, previewRegionDiscount, previewRegionCode, previewTotal,
  previewLoading, couponRefreshing, checkoutAlert,
  showBalanceOption, walletLoading, walletBalance, useBalance, walletOnlyPayment, loadWalletBalance,
  expectedWalletPaidDisplay, expectedOnlinePayDisplay, expectedOnlinePayCents,
  requiresOnlineChannel, paymentChannels, selectedChannelId, selectedPaymentMethod, isChannelDisabledForAmount, channelAmountLimitHint,
  handleSelectPaymentOption, formatChannelFeeRate, formatChannelFixedFee,
  submitting, paymentTarget, paymentNavigationFailed, retryPaymentNavigation, canSubmit, handleSubmit,
} = useCheckout({
  source: 'buynow',
  autoSelectFirstChannel: true,
  guestAutoPassword: true,
  onCreateAndPayResult: ({ responseData, isGuest, guestAuth, paymentRoute, selectedChannelId: usedChannelId, selectedPaymentMethod: usedMethod }) => {
    if (responseData?.order_paid || responseData?.payment_error || !isEmbeddedMoinCashPayment(responseData)) {
      return false
    }
    const orderNo = String(responseData.order_no || '').trim()
    const clientSecret = String(responseData.client_secret || '').trim()
    const payUrl = String(responseData.pay_url || '').trim()
    const embedOrigin = resolveMoinEmbedOrigin(responseData.embed_origin, payUrl)
    const paymentId = Number(responseData.payment_id || 0)
    const channelId = Number(responseData.channel_id || usedChannelId || selectedChannelId.value || 0)
    const paymentMethod = normalizeMoinPaymentMethod(responseData.selected_method) || normalizeMoinPaymentMethod(usedMethod)
    const amounts = resolveEmbeddedCheckoutAmounts(responseData, previewCurrency.value, formatPrice)
    embeddedRedirecting = false
    embeddedVerifying.value = false
    embeddedVerifyError.value = ''
    hasVisibleGuestBanner.value = Boolean(isGuest && isGuestOrderAutoPasswordIssued(orderNo))
    embeddedSession.value = {
      orderNo,
      paymentId: Number.isFinite(paymentId) && paymentId > 0 ? paymentId : 0,
      channelId: Number.isFinite(channelId) && channelId > 0 ? channelId : 0,
      paymentMethod,
      clientSecret,
      embedOrigin,
      payUrl,
      expiresAt: typeof responseData.expires_at === 'string' ? responseData.expires_at : undefined,
      invalidatedReason: '',
      paymentRoute,
      isGuest,
      guestAuth,
      channelName: activePayDisplayName.value || t('needtoken.offerPage.paymentGroups.onlineCheckout'),
      amountDisplay: amounts.amountDisplay || displayAmountText.value,
      orderAmountDisplay: amounts.orderAmountDisplay,
    }
    embeddedModalOpen.value = true
    startEmbeddedPolling(4000)
    return true
  },
})

watch(guestEmail, (val) => emit('guestEmailChange', val), { immediate: true })

const showQuantityStepper = computed(() => shouldShowOfferQuantityStepper(props.quantityEffectiveLimit, props.quantityEffectiveMin))

const fallbackTotalAmount = computed(() => computeFallbackTotalAmount(props.currentUnitPrice, props.quantity))
const fallbackOriginalTotal = computed(() => computeFallbackTotalAmount(props.originalUnitPrice, props.quantity))

const enabledRegionOptions = computed<ProductRegionDiscountOption[]>(() => (
  isResellerTenant.value ? [] : (props.regionDiscounts?.options ?? [])
))
const hasRegionOptions = computed(() => enabledRegionOptions.value.length > 0)
const isRegionRequired = computed(() => props.regionDiscounts?.mode === 'required')
const normalizedSelectedRegionCode = computed(() => normalizeRegionCode(props.selectedRegionCode))
const selectedRegionOption = computed(() => (
  isResellerTenant.value
    ? null
    : findEnabledRegionDiscountOption(props.regionDiscounts, normalizedSelectedRegionCode.value)
))
const regionCouponBlocked = computed(() => (
  !isResellerTenant.value &&
  isRegionCouponStackBlocked(props.regionDiscounts, normalizedSelectedRegionCode.value)
))

const localRegionPreview = computed(() => (
  computeRegionDiscountPreview({
    unitPrice: props.currentUnitPrice,
    quantity: props.quantity,
    option: selectedRegionOption.value,
  })
))

const isServerPreviewFreshForRegion = computed(() => (
  hasPreview.value &&
  !previewLoading.value &&
  previewRegionCode.value === normalizedSelectedRegionCode.value
))

const effectiveTotalAmount = computed(() => {
  if (!isKnownPurchasePrice(props.currentUnitPrice)) return null
  if (isServerPreviewFreshForRegion.value && amountToCents(previewTotal.value) !== null) {
    return previewTotal.value
  }
  if (localRegionPreview.value) {
    return localRegionPreview.value.payableTotal
  }
  return fallbackTotalAmount.value
})

const hasKnownPrice = computed(() => effectiveTotalAmount.value !== null)
const formatDisplayMoney = (amount: unknown) => {
  const result = format(amount)
  if (result === null) return t('needtoken.purchaseServices.priceUnavailable')
  return `${isConverted.value ? '≈ ' : ''}${result}`
}
const displayAmountText = computed(() => (
  hasKnownPrice.value
    ? formatDisplayMoney(effectiveTotalAmount.value)
    : t('needtoken.purchaseServices.priceUnavailable')
))
const unitPriceText = computed(() => (
  isKnownPurchasePrice(props.currentUnitPrice) ? formatDisplayMoney(props.currentUnitPrice) : ''
))
const settlementAmountText = computed(() => (
  hasKnownPrice.value ? formatSettlement(effectiveTotalAmount.value) : ''
))
const unitSuffixText = computed(() => props.priceSuffix || t('needtoken.offerPage.defaultUnit'))
const priceAnimKey = computed(() => `${props.selectedSkuId}-${normalizedSelectedRegionCode.value}-${props.quantity}-${effectiveTotalAmount.value ?? ''}-${locale.value}`)

const regionOptionLabel = (opt: ProductRegionDiscountOption) => (
  resolveRegionDiscountLabel(opt.label, locale.value, opt.region_code)
)

const regionOptionDiscountText = (opt: ProductRegionDiscountOption) => (
  formatRegionDiscountBadgeAmount(opt.discount_amount, {
    settlementCurrency: settlementCurrency.value,
    displayCurrency: displayCurrency.value,
    rate: displayCurrencyRate.value,
    locale: locale.value,
  })
)

const activeRegionDiscountAmount = computed(() => {
  if (!selectedRegionOption.value) return '0.00'
  if (isServerPreviewFreshForRegion.value) {
    const serverCents = amountToCents(previewRegionDiscount.value)
    if (serverCents !== null && serverCents > 0) return previewRegionDiscount.value
  }
  return localRegionPreview.value?.totalDiscount ?? '0.00'
})

const activeRegionDiscountTagText = computed(() => {
  const opt = selectedRegionOption.value
  if (!opt) return ''
  const offText = formatRegionDiscountBadgeAmount(activeRegionDiscountAmount.value, {
    settlementCurrency: settlementCurrency.value,
    displayCurrency: displayCurrency.value,
    rate: displayCurrencyRate.value,
    locale: locale.value,
  })
  if (!offText) return ''
  return t('needtoken.offerPage.regionTagLabel', {
    label: regionOptionLabel(opt),
    amount: offText,
  })
})

const displayOriginalText = computed(() => {
  const currentCents = amountToCents(effectiveTotalAmount.value)
  if (currentCents === null) return ''
  const previewOrigCents = isServerPreviewFreshForRegion.value ? amountToCents(previewOriginal.value) : null
  const fallbackOrigCents = amountToCents(fallbackOriginalTotal.value)
  const localOrigCents = amountToCents(localRegionPreview.value?.originalTotal)
  let origCents: number | null = null
  if (previewOrigCents !== null && previewOrigCents > currentCents) {
    origCents = previewOrigCents
  } else if (fallbackOrigCents !== null && fallbackOrigCents > currentCents) {
    origCents = fallbackOrigCents
  } else if (localOrigCents !== null && localOrigCents > currentCents) {
    origCents = localOrigCents
  }
  if (origCents === null) return ''
  return formatDisplayMoney((origCents / 100).toFixed(2))
})

const discountSavedText = computed(() => {
  const couponCents = amountToCents(previewCoupon.value) || 0
  if (couponCents > 0) {
    return t('needtoken.checkoutVouchers.savedBadge', { amount: formatPrice(previewCoupon.value, previewCurrency.value) })
  }
  return ''
})

const hasDiscountMeta = computed(() => Boolean(activeRegionDiscountTagText.value || props.showMemberBadge || props.hasWholesaleActive || discountSavedText.value))

const regionPillsEl = ref<HTMLElement | null>(null)

function handleSelectRegion(regionCode: string) {
  emit('selectRegion', regionCode)
}

function onRegionPillKeydown(event: KeyboardEvent, currentIndex: number) {
  const list = enabledRegionOptions.value
  if (list.length <= 1) return
  let nextIdx = -1
  if (event.key === 'ArrowRight' || event.key === 'ArrowDown') nextIdx = (currentIndex + 1) % list.length
  else if (event.key === 'ArrowLeft' || event.key === 'ArrowUp') nextIdx = (currentIndex - 1 + list.length) % list.length
  else if (event.key === 'Home') nextIdx = 0
  else if (event.key === 'End') nextIdx = list.length - 1
  if (nextIdx < 0) return
  event.preventDefault()
  const target = list[nextIdx]
  if (target) {
    if (isRegionRequired.value) {
      handleSelectRegion(target.region_code)
    }
    void nextTick(() => {
      regionPillsEl.value?.querySelectorAll<HTMLButtonElement>('button')[nextIdx]?.focus()
    })
  }
}

// 多 SKU 滑动分段指示器
const skuRailEl = ref<HTMLElement | null>(null)
const {
  indicatorStyle: skuThumbStyle,
  indicatorReady: skuThumbReady,
  indicatorVisible: skuThumbVisible,
} = useSlidingIndicator(
  skuRailEl,
  '[data-sku-active="true"]',
  [() => props.selectedSkuId, () => props.activeSkus.length, locale],
)

function onSkuRailKeydown(event: KeyboardEvent, currentIndex: number) {
  const len = props.activeSkus.length
  if (len <= 1) return
  let nextIdx = -1
  if (event.key === 'ArrowRight' || event.key === 'ArrowDown') nextIdx = (currentIndex + 1) % len
  else if (event.key === 'ArrowLeft' || event.key === 'ArrowUp') nextIdx = (currentIndex - 1 + len) % len
  else if (event.key === 'Home') nextIdx = 0
  else if (event.key === 'End') nextIdx = len - 1
  if (nextIdx < 0) return
  event.preventDefault()
  const targetSku = props.activeSkus[nextIdx]
  if (targetSku) {
    emit('selectSku', targetSku)
    void nextTick(() => {
      skuRailEl.value?.querySelectorAll<HTMLButtonElement>('[role="radio"]')[nextIdx]?.focus()
    })
  }
}

// 统一支付方式目录（大类 Tab + 多链网络胶囊）
const preferredPayGroupKey = ref<string>('')

const formatCatalogChannelFeeText = (channel: any) => {
  if (channel?.fee_policy !== 'customer_surcharge') return ''
  const parts: string[] = []
  const rateNum = Number(channel?.fee_rate ?? 0)
  if (Number.isFinite(rateNum) && rateNum > 0) {
    parts.push(formatChannelFeeRate(channel))
  }
  const fixedCents = amountToCents(String(channel?.fixed_fee ?? ''))
  if (fixedCents !== null && fixedCents > 0) {
    parts.push(formatChannelFixedFee(channel))
  }
  return parts.join(' + ')
}

const paymentGroups = computed(() =>
  buildCheckoutPaymentGroups(paymentChannels.value, {
    targetAmountCents: expectedOnlinePayCents.value > 0 ? expectedOnlinePayCents.value : null,
    targetCurrency: previewCurrency.value,
    isChannelDisabled: channel => isChannelDisabledForAmount(channel),
    getChannelLimitHint: channel => channelAmountLimitHint(channel),
    formatMethodLimitHint: ({ minAmount, maxAmount, currency }) => {
      const fmt = (val?: string) => (val ? formatPrice(val, currency || previewCurrency.value) : '')
      if (minAmount && maxAmount) return t('checkout.channelAmountLimitHint', { min: fmt(minAmount), max: fmt(maxAmount) })
      if (minAmount) return t('checkout.channelAmountMinHint', { min: fmt(minAmount) })
      if (maxAmount) return t('checkout.channelAmountMaxHint', { max: fmt(maxAmount) })
      return ''
    },
    formatChannelFeeText: formatCatalogChannelFeeText,
    resolveIconUrl: icon => getImageUrl(icon),
  }),
)

const resolvedPaySelection = computed(() =>
  resolvePaymentCatalogSelection(paymentGroups.value, {
    currentChannelId: selectedChannelId.value,
    currentPaymentMethod: selectedPaymentMethod.value,
    preferredGroupKey: preferredPayGroupKey.value,
    autoSelectFirst: !walletOnlyPayment.value && requiresOnlineChannel.value,
  }),
)

const activePayGroup = computed<CheckoutPaymentGroup | null>(() => resolvedPaySelection.value.group)
const activePayOption = computed<CheckoutPaymentOption | null>(() => resolvedPaySelection.value.option)

watch(
  resolvedPaySelection,
  (selection) => {
    if (selection.groupKey) {
      preferredPayGroupKey.value = selection.groupKey
    }
    if (walletOnlyPayment.value || !requiresOnlineChannel.value) return
    if (
      selection.channelId !== selectedChannelId.value ||
      selection.paymentMethod !== selectedPaymentMethod.value
    ) {
      handleSelectPaymentOption(selection.channelId, selection.paymentMethod)
    }
  },
  { immediate: true },
)

// 支付方式大类滑动下划线指示器
const payTabsEl = ref<HTMLElement | null>(null)
const {
  indicatorStyle: payRawStyle,
  indicatorReady: payThumbReady,
  indicatorVisible: payThumbVisible,
} = useSlidingIndicator(
  payTabsEl,
  '[data-pay-active="true"]',
  [() => activePayGroup.value?.key ?? '', () => paymentGroups.value.length, locale, useBalance],
)

const payIndicatorStyle = computed(() => ({
  width: payRawStyle.value.width,
  transform: `translate3d(${payRawStyle.value.transform.replace(/^translate3d\(([^,]+),.*$/, '$1')}, 0, 0)`,
  opacity: payRawStyle.value.opacity,
}))

const showNeedtokenBalanceOption = computed(() => (
  showBalanceOption.value && shouldShowCheckoutWalletBox(appStore.config, walletBalance.value)
))

const groupLabel = (group: CheckoutPaymentGroup) => (
  group.labelKey ? t(group.labelKey) : group.fallbackLabel
)

const groupDisabledHint = (group: CheckoutPaymentGroup) => (
  group.options.find(opt => opt.disabledHint)?.disabledHint || ''
)

const activeOptionFeeText = computed(() => (
  activePayOption.value ? formatCatalogChannelFeeText(activePayOption.value.channel) : ''
))

const activeChannelWarnText = computed(() => {
  const opt = activePayOption.value
  if (!opt || !opt.disabled) return ''
  return opt.disabledHint
})

const showPaySubmeta = computed(() => (
  Boolean(activePayGroup.value?.showNetworkRow && (activeChannelWarnText.value || activeOptionFeeText.value))
))

const showInlineNetworkSandbox = computed(() => (
  Boolean(activePayGroup.value?.showNetworkRow && activePayOption.value?.isSandbox && !showPaySubmeta.value)
))

const activeChannelDescText = computed(() => {
  const opt = activePayOption.value
  if (!opt) return ''
  const base = opt.descriptionParams
    ? t(opt.descriptionKey, opt.descriptionParams)
    : t(opt.descriptionKey)
  if (activeOptionFeeText.value) {
    return `${base} · ${t('needtoken.offerPage.paymentFeeSuffix', { fee: activeOptionFeeText.value })}`
  }
  return base
})

const activePayDisplayName = computed(() => (
  formatPaymentMethodDisplayName(activePayOption.value, activePayGroup.value, t)
))

const activeChannelNoteKey = computed(() => `${activePayOption.value?.key ?? 'none'}-${activeChannelWarnText.value ? 'warn' : 'desc'}`)

function selectPaymentNetworkOption(option: CheckoutPaymentOption) {
  if (option.disabled) return
  preferredPayGroupKey.value = option.groupKey
  if (option.networkKey) {
    rememberPreferredPaymentNetwork(option.groupKey, option.networkKey)
  }
  handleSelectPaymentOption(option.channelId, option.paymentMethod)
}

function selectPaymentGroupTab(group: CheckoutPaymentGroup, event?: MouseEvent) {
  if (group.allDisabled) return
  preferredPayGroupKey.value = group.key
  const picked = pickDefaultOptionInGroup(group, readPreferredPaymentNetwork(group.key))
  if (picked && !picked.disabled) {
    if (picked.networkKey) {
      rememberPreferredPaymentNetwork(group.key, picked.networkKey)
    }
    handleSelectPaymentOption(picked.channelId, picked.paymentMethod)
  }
  const target = event?.currentTarget as HTMLElement | null
  if (target && typeof target.scrollIntoView === 'function') {
    target.scrollIntoView({ block: 'nearest', inline: 'nearest' })
  }
}

function onPayGroupKeydown(event: KeyboardEvent, currentIndex: number) {
  const list = paymentGroups.value
  if (list.length <= 1) return
  let nextIdx = -1
  if (event.key === 'ArrowRight') nextIdx = (currentIndex + 1) % list.length
  else if (event.key === 'ArrowLeft') nextIdx = (currentIndex - 1 + list.length) % list.length
  else if (event.key === 'Home') nextIdx = 0
  else if (event.key === 'End') nextIdx = list.length - 1
  if (nextIdx < 0) return
  event.preventDefault()
  const targetGroup = list[nextIdx]
  if (targetGroup && !targetGroup.allDisabled) {
    selectPaymentGroupTab(targetGroup)
    void nextTick(() => {
      const btn = payTabsEl.value?.querySelectorAll<HTMLButtonElement>('[role="tab"]')[nextIdx]
      btn?.focus()
      btn?.scrollIntoView({ block: 'nearest', inline: 'nearest' })
    })
  }
}

// 会员摘要
const memberAccountLabel = computed(() => {
  const email = String(userAuthStore.user?.email || '').trim()
  if (email) return email
  const nick = String(userAuthStore.user?.nickname || userAuthStore.user?.display_name || '').trim()
  return nick || t('navbar.personalCenter')
})
const memberInitial = computed(() => memberAccountLabel.value.slice(0, 1).toUpperCase() || 'N')

// 优惠码与礼品卡严格门禁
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
const applyCouponDraft = () => { couponCode.value = couponDraft.value.trim() }
const clearCoupon = () => { couponDraft.value = ''; couponCode.value = '' }
const voucherAppliedBadge = computed(() => {
  if (Number(previewCoupon.value) > 0) {
    return t('needtoken.checkoutVouchers.savedBadge', { amount: formatPrice(previewCoupon.value, previewCurrency.value) })
  }
  if (couponCode.value.trim()) {
    return t('needtoken.checkoutVouchers.appliedBadge')
  }
  return ''
})

// 礼品卡充余额（仅 allowGiftCard 时启用）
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
    return giftCardTurnstileRef.value?.getPayload() ?? { turnstile_token: giftCardTurnstileToken.value || '' }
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
    if (captchaProvider.value === 'image') giftCardImageCaptchaRef.value?.refresh()
    if (captchaProvider.value === 'turnstile') {
      giftCardTurnstileRef.value?.reset()
      giftCardTurnstileToken.value = ''
    }
  } finally {
    giftCardRedeeming.value = false
  }
}

// 联系邮箱悬浮/点击说明气泡（桌面 hover/focus-visible，触屏点击切换，Esc/外部收起）
const EMAIL_HINT_POPOVER_ID = 'nt-offer-email-hint-popover'
const emailHintTriggerEl = ref<HTMLButtonElement | null>(null)
const emailHintOpen = ref(false)
let emailHintPinned = false
let emailHintOpenedByHover = false
let emailHintHovered = false
let emailHintFocused = false
let emailHintHoverTimer: ReturnType<typeof setTimeout> | null = null

function clearEmailHintTimer() {
  if (emailHintHoverTimer !== null) {
    clearTimeout(emailHintHoverTimer)
    emailHintHoverTimer = null
  }
}

function closeEmailHint() {
  clearEmailHintTimer()
  emailHintOpen.value = false
  emailHintPinned = false
  emailHintOpenedByHover = false
  emailHintHovered = false
}

function scheduleEmailHintClose() {
  clearEmailHintTimer()
  emailHintHoverTimer = setTimeout(() => {
    emailHintHoverTimer = null
    if (!emailHintPinned && !emailHintHovered && !emailHintFocused) {
      emailHintOpen.value = false
      emailHintOpenedByHover = false
    }
  }, 130)
}

function handleEmailHintPointerEnter(event: PointerEvent) {
  if (event.pointerType === 'touch') return
  clearEmailHintTimer()
  emailHintHovered = true
  if (!emailHintOpen.value) {
    emailHintOpen.value = true
    emailHintOpenedByHover = true
  }
}

function handleEmailHintPointerLeave(event: PointerEvent) {
  if (event.pointerType === 'touch') return
  emailHintHovered = false
  scheduleEmailHintClose()
}

function handleEmailHintContentEnter(event: PointerEvent) {
  if (event.pointerType === 'touch') return
  clearEmailHintTimer()
  emailHintHovered = true
}

function handleEmailHintContentLeave(event: PointerEvent) {
  if (event.pointerType === 'touch') return
  emailHintHovered = false
  scheduleEmailHintClose()
}

function handleEmailHintFocus() {
  let isKeyboardFocus = false
  try {
    isKeyboardFocus = Boolean(emailHintTriggerEl.value?.matches(':focus-visible'))
  } catch {
    isKeyboardFocus = true
  }
  if (!isKeyboardFocus) return
  clearEmailHintTimer()
  emailHintFocused = true
  if (!emailHintOpen.value) {
    emailHintOpen.value = true
    emailHintOpenedByHover = false
  }
}

function handleEmailHintBlur() {
  emailHintFocused = false
  if (!emailHintPinned && !emailHintHovered) {
    emailHintOpen.value = false
    emailHintOpenedByHover = false
  }
}

function handleEmailHintClick() {
  clearEmailHintTimer()
  if (emailHintOpen.value && emailHintOpenedByHover && !emailHintPinned) {
    emailHintPinned = true
    emailHintOpenedByHover = false
    return
  }
  const next = !emailHintOpen.value
  emailHintOpen.value = next
  emailHintPinned = next
  emailHintOpenedByHover = false
}

function handleEmailHintEscape(event: KeyboardEvent) {
  if (!emailHintOpen.value) return
  event.preventDefault()
  event.stopPropagation()
  closeEmailHint()
}

function handleEmailHintOpenChange(nextOpen: boolean) {
  if (!nextOpen) {
    closeEmailHint()
    return
  }
  emailHintOpen.value = true
}

function isEmailHintTriggerTarget(event: any): boolean {
  const target = (event?.detail?.originalEvent?.target ?? event?.target) as Node | null
  return Boolean(target && emailHintTriggerEl.value?.contains(target))
}

function handleEmailHintPointerDownOutside(event: any) {
  if (isEmailHintTriggerTarget(event)) {
    event.preventDefault()
  }
}

function handleEmailHintInteractOutside(event: any) {
  if (isEmailHintTriggerTarget(event)) {
    event.preventDefault()
  }
}

// 智能提示与聚焦：未填邮箱时静默不吵，点击提交时精准聚焦
const guestEmailInputEl = ref<HTMLInputElement | null>(null)
const manualFormWrapEl = ref<HTMLElement | null>(null)

const visibleAlertMessage = computed(() => {
  if (props.cannotPurchaseReason) return props.cannotPurchaseReason
  if (props.purchaseWarning) return props.purchaseWarning
  if (checkoutAlert.value?.level === 'error') return checkoutAlert.value.message
  if (submitAttempted.value && checkoutAlert.value?.message) return checkoutAlert.value.message
  return ''
})

const visibleAlertLevel = computed(() => {
  if (checkoutAlert.value?.level === 'error') return 'error'
  return 'warning'
})

const mobileSubtext = computed(() => {
  if (activeRegionDiscountTagText.value) return activeRegionDiscountTagText.value
  if (voucherAppliedBadge.value) return voucherAppliedBadge.value
  const label = activePayDisplayName.value
  if (label && requiresOnlineChannel.value) return `${label} · ×${props.quantity}`
  return `× ${props.quantity}`
})

async function onClickSubmit() {
  if (submitting.value || !props.canOrder) return
  if (!invoiceStore.ready) {
    invoiceStore.openEditor()
    return
  }
  if (!userAuthStore.isAuthenticated && !guestEmailValid.value) {
    submitAttempted.value = true
    await nextTick()
    guestEmailInputEl.value?.scrollIntoView({ block: 'center', behavior: window.matchMedia('(prefers-reduced-motion: reduce)').matches ? 'auto' : 'smooth' })
    guestEmailInputEl.value?.focus({ preventScroll: true })
    return
  }
  if (!canSubmit.value) {
    submitAttempted.value = true
    if (manualFormProducts.value.length > 0) {
      await nextTick()
      const firstInvalid = manualFormWrapEl.value?.querySelector<HTMLElement>('[aria-invalid="true"], input, textarea, select')
      firstInvalid?.scrollIntoView({ block: 'center', behavior: window.matchMedia('(prefers-reduced-motion: reduce)').matches ? 'auto' : 'smooth' })
      firstInvalid?.focus?.({ preventScroll: true })
    }
    return
  }
  await handleSubmit()
}

watch(submitting, value => emit('pendingChange', value), { immediate: true, flush: 'sync' })
watch([paymentTarget, embeddedSession], ([target, embed]) => emit('orderCreated', Boolean(target || embed)), { immediate: true, flush: 'sync' })
onBeforeRouteUpdate(() => !submitting.value && !paymentTarget.value && !embeddedSession.value)
onBeforeRouteLeave(to => !submitting.value || to.path === '/pay' || to.path.startsWith('/orders/') || to.path.startsWith('/guest/orders/'))

onMounted(() => {
  if (typeof document !== 'undefined') {
    document.addEventListener('visibilitychange', handlePageVisibilityResume)
  }
  if (typeof window !== 'undefined') {
    window.addEventListener('pageshow', handlePageVisibilityResume)
  }
})

onUnmounted(() => {
  if (typeof document !== 'undefined') {
    document.removeEventListener('visibilitychange', handlePageVisibilityResume)
  }
  if (typeof window !== 'undefined') {
    window.removeEventListener('pageshow', handlePageVisibilityResume)
  }
  clearEmailHintTimer()
  stopEmbeddedPolling()
})

void guestImageCaptchaRef
void guestTurnstileRef
void giftCardImageCaptchaRef
void giftCardTurnstileRef
</script>

<style scoped>
.nt-offer-checkout {
  display: flex;
  flex-direction: column;
  min-width: 0;
  padding: 20px 22px 18px;
  background: var(--nt-offer-checkout-bg);
}

.nt-offer-form {
  display: flex;
  flex-direction: column;
  gap: 12px;
  min-width: 0;
  margin: 0;
  padding: 0;
  border: 0;
}

.nt-offer-handoff {
  display: flex;
  flex: 1;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  gap: 12px;
  min-height: 320px;
  text-align: center;
  padding: 16px 8px;
}
.nt-offer-handoff-icon {
  display: grid;
  place-items: center;
  width: 52px;
  height: 52px;
  border-radius: 50%;
  background: var(--ui-accent-soft);
  color: var(--ui-accent);
}
.nt-offer-handoff h2 { font-size: 18px; font-weight: 650; color: var(--ui-text-primary); }
.nt-offer-handoff p { max-width: 34ch; color: var(--ui-text-secondary); font-size: 13px; line-height: 1.65; }

.nt-offer-embedded-handoff {
  display: flex;
  flex: 1;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  gap: 12px;
  min-height: 340px;
  text-align: center;
  padding: 12px 4px;
}
.nt-offer-embedded-handoff h2 { font-size: 17px; font-weight: 650; color: var(--ui-text-primary); }
.nt-offer-embedded-handoff p { max-width: 36ch; color: var(--ui-text-secondary); font-size: 12.5px; line-height: 1.6; }
.nt-offer-embedded-meta {
  width: 100%;
  display: grid;
  gap: 7px;
  padding: 11px 13px;
  border: 1px solid var(--nt-offer-divider);
  border-radius: 12px;
  background: var(--nt-offer-note-bg);
  text-align: left;
}
.nt-offer-embedded-meta > div {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
  font-size: 12px;
}
.nt-offer-embedded-meta span { color: var(--ui-text-muted); flex: none; }
.nt-offer-embedded-meta code,
.nt-offer-embedded-meta strong {
  color: var(--ui-text-primary);
  font-family: var(--nt-font-mono);
  font-weight: 600;
  font-variant-numeric: tabular-nums;
  overflow-wrap: anywhere;
  text-align: right;
}
.nt-offer-embedded-meta small {
  color: var(--ui-text-secondary);
  font-family: var(--nt-font-mono);
  font-size: 11.5px;
  font-variant-numeric: tabular-nums;
  overflow-wrap: anywhere;
  text-align: right;
}
.nt-offer-embedded-actions {
  width: 100%;
  display: grid;
  gap: 10px;
  margin-top: 4px;
}
.nt-offer-embedded-subactions {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  justify-content: center;
  gap: 8px 14px;
}
.nt-offer-embedded-secondary {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  min-height: 34px;
  padding: 0 13px;
  border: 1px solid var(--ui-border-strong);
  border-radius: 999px;
  background: var(--ui-bg-elevated);
  color: var(--ui-text-primary);
  font-size: 12px;
  font-weight: 600;
  cursor: pointer;
}
.nt-offer-embedded-secondary:hover {
  border-color: var(--ui-accent);
  color: var(--ui-accent);
}
.nt-offer-embedded-link {
  border: 0;
  background: transparent;
  color: var(--ui-text-muted);
  font-size: 12px;
  font-weight: 500;
  cursor: pointer;
}
.nt-offer-embedded-link:hover { color: var(--ui-text-primary); }

/* 1. 价格区 */
.nt-offer-price-section {
  display: grid;
  gap: 4px;
}
.nt-offer-price-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
}
.nt-offer-price-caption {
  color: var(--ui-text-muted);
  font-size: 12.5px;
  font-weight: 500;
}
.nt-offer-price-main {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  min-width: 0;
  transition: opacity var(--nt-motion-fast, 120ms) var(--nt-motion-ease);
}
.nt-offer-price-main.is-refreshing { opacity: 0.6; }

.nt-offer-price-figures {
  display: flex;
  align-items: baseline;
  flex-wrap: wrap;
  gap: 3px 6px;
  min-width: 0;
}
.nt-offer-price-value {
  display: inline-block;
  color: var(--ui-text-primary);
  font-size: clamp(26px, 2.3vw, 32px);
  font-weight: 680;
  line-height: 1.08;
  letter-spacing: -0.02em;
  font-variant-numeric: tabular-nums lining-nums;
  animation: nt-offer-price-tick 190ms var(--nt-ease-spring-soft) backwards;
}
.nt-offer-price-value.is-unconfirmed {
  font-size: 16px;
  font-weight: 500;
  color: var(--ui-text-muted);
}
@keyframes nt-offer-price-tick {
  from { opacity: 0.45; transform: translateY(3px); }
  to { opacity: 1; transform: none; }
}
.nt-offer-price-unit {
  color: var(--ui-text-muted);
  font-size: 13px;
  font-weight: 400;
  white-space: nowrap;
}

/* 同行紧凑数量步进器（保留单层焦框规范） */
.nt-offer-qty {
  display: inline-flex;
  align-items: center;
  height: 32px;
  flex: none;
  overflow: hidden;
  border: 1px solid var(--ui-border-strong);
  border-radius: 9px;
  background: var(--nt-surface-input);
  transition: border-color var(--nt-motion-fast, 120ms) var(--nt-motion-ease), box-shadow var(--nt-motion-fast, 120ms) var(--nt-motion-ease);
}
.nt-offer-qty:focus-within {
  border-color: var(--ui-accent);
  box-shadow: 0 0 0 3px color-mix(in srgb, var(--ui-accent) 18%, transparent);
}
.nt-offer-qty button {
  display: grid;
  place-items: center;
  width: 28px;
  height: 100%;
  color: var(--ui-text-secondary);
}
.nt-offer-qty button:hover:not(:disabled) {
  background: var(--ui-bg-soft);
  color: var(--ui-text-primary);
}
.nt-offer-qty button:disabled {
  color: var(--ui-text-muted);
  opacity: 0.45;
  cursor: not-allowed;
}
.nt-offer-qty input {
  width: 34px;
  height: 100%;
  border: 0;
  border-inline: 1px solid var(--ui-border);
  background: transparent;
  color: var(--ui-text-primary);
  text-align: center;
  font-size: 13px;
  font-weight: 550;
  font-variant-numeric: tabular-nums;
}
.nt-offer-qty input:focus-visible {
  outline: none;
  box-shadow: none;
}

.nt-offer-price-meta {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 4px 7px;
  font-size: 11.5px;
  color: var(--ui-text-muted);
}
.nt-offer-price-original {
  margin-left: 3px;
  color: var(--ui-text-muted);
  font-size: 14px;
  font-weight: 480;
  font-variant-numeric: tabular-nums;
  text-decoration-thickness: 1.25px;
  opacity: 0.78;
}
.nt-offer-price-tag {
  display: inline-flex;
  align-items: center;
  padding: 1.5px 8px;
  border-radius: 999px;
  background: var(--ui-accent-soft);
  color: var(--ui-accent);
  font-size: 11px;
  font-weight: 600;
  font-variant-numeric: tabular-nums;
}
.nt-offer-price-tag.is-region {
  border: 1px solid color-mix(in srgb, var(--ui-accent) 26%, transparent);
}
.nt-offer-price-note {
  font-variant-numeric: tabular-nums;
}

/* 2. 多 SKU 滑动分段条 */
.nt-offer-sku-block {
  min-width: 0;
}
.nt-offer-sku-rail {
  position: relative;
  display: grid;
  grid-auto-flow: column;
  grid-auto-columns: minmax(0, 1fr);
  gap: 3px;
  padding: 3px;
  border: 1px solid var(--nt-offer-divider);
  border-radius: 11px;
  background: var(--nt-offer-note-bg);
}
.nt-offer-sku-thumb {
  border-radius: 8px;
  background: var(--ui-bg-elevated);
  border: 1px solid var(--nt-accent-border);
  box-shadow: var(--nt-card-shadow);
}
.nt-offer-sku-btn {
  position: relative;
  z-index: 1;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  min-width: 0;
  min-height: 30px;
  padding: 4px 8px;
  border-radius: 8px;
  color: var(--ui-text-secondary);
  font-size: 12px;
  font-weight: 500;
  cursor: pointer;
  transition: color var(--nt-motion-fast, 120ms) var(--nt-motion-ease);
}
.nt-offer-sku-btn:hover:not(.is-selected) { color: var(--ui-text-primary); }
.nt-offer-sku-btn.is-selected { color: var(--ui-accent); font-weight: 600; }
.nt-offer-sku-rail:not(.has-thumb) .nt-offer-sku-btn.is-selected {
  background: var(--ui-bg-elevated);
}
.nt-offer-sku-btn.is-unavailable:not(.is-selected) {
  color: var(--ui-text-muted);
  opacity: 0.6;
}

/* 3. 会员专属拦截 */
.nt-offer-login-gate {
  display: grid;
  gap: 12px;
  padding-top: 8px;
  border-top: 1px solid var(--nt-offer-divider);
}
.nt-offer-login-gate-copy {
  color: var(--ui-text-secondary);
  font-size: 12.5px;
  line-height: 1.65;
}

/* 4. 支付方式滑动下划线 Tab + 说明框 */
.nt-offer-payment {
  display: grid;
  gap: 8px;
}

.nt-offer-wallet {
  display: grid;
  gap: 5px;
  padding: 9px 12px;
  border: 1px solid var(--nt-offer-divider);
  border-radius: 10px;
  background: var(--nt-offer-note-bg);
  font-size: 12.5px;
}
.nt-offer-wallet-toggle {
  display: flex;
  align-items: center;
  gap: 8px;
  cursor: pointer;
  color: var(--ui-text-primary);
  font-weight: 500;
}
.nt-offer-wallet-toggle input {
  width: 15px;
  height: 15px;
  accent-color: var(--ui-accent);
}
.nt-offer-wallet-amount {
  margin-left: auto;
  font-weight: 600;
  font-variant-numeric: tabular-nums;
}
.nt-offer-wallet-meta {
  display: flex;
  flex-wrap: wrap;
  gap: 4px 12px;
  color: var(--ui-text-muted);
  font-size: 11.5px;
}
.nt-offer-wallet-meta .is-warn { color: var(--nt-warning-ink); }

.nt-offer-pay-tabs-wrap {
  display: grid;
  gap: 8px;
  min-width: 0;
}

.nt-offer-pay-tabs {
  position: relative;
  display: flex;
  align-items: stretch;
  border-bottom: 1px solid var(--nt-offer-divider);
  min-width: 0;
}
.nt-offer-pay-tabs.is-scrollable {
  overflow-x: auto;
  scrollbar-width: none;
  scroll-snap-type: x proximity;
}
.nt-offer-pay-tabs.is-scrollable::-webkit-scrollbar { display: none; }

.nt-offer-pay-tab {
  position: relative;
  display: inline-flex;
  flex: 1 1 0;
  align-items: center;
  justify-content: center;
  gap: 6px;
  min-height: 36px;
  min-width: 0;
  padding: 4px 8px 8px;
  color: var(--ui-text-secondary);
  font-size: 13px;
  font-weight: 500;
  white-space: nowrap;
  cursor: pointer;
  transition: color var(--nt-motion-fast, 120ms) var(--nt-motion-ease);
}
.nt-offer-pay-tabs.is-scrollable .nt-offer-pay-tab {
  flex: 0 0 auto;
  padding-inline: 12px;
  scroll-snap-align: start;
}
.nt-offer-pay-tab:hover:not(:disabled) { color: var(--ui-text-primary); }
.nt-offer-pay-tab[aria-selected="true"] { color: var(--ui-text-primary); }
.nt-offer-pay-tabs:not(.has-indicator) .nt-offer-pay-tab[aria-selected="true"]::after {
  content: '';
  position: absolute;
  inset: auto 0 -1px;
  border-bottom: 2px solid var(--ui-accent);
}
.nt-offer-pay-tab:disabled {
  color: var(--ui-text-muted);
  opacity: 0.5;
  cursor: not-allowed;
}

.nt-offer-pay-icon {
  width: 18px;
  height: 18px;
  flex: none;
  object-fit: contain;
}
.nt-offer-pay-icon-fallback {
  flex: none;
  color: var(--ui-text-muted);
}
.nt-offer-pay-name {
  overflow: hidden;
  text-overflow: ellipsis;
}
.nt-offer-pay-badge {
  flex: none;
  font-size: 11px;
  font-weight: 650;
  font-variant-numeric: tabular-nums;
  line-height: 1;
}
.nt-offer-pay-badge.is-promo { color: var(--ui-accent); }
.nt-offer-pay-badge.is-fee { color: var(--nt-warning-ink); font-weight: 500; }

.nt-offer-pay-indicator {
  position: absolute;
  left: 0;
  bottom: -1px;
  height: 2px;
  border-radius: 999px;
  border-bottom: 2px solid var(--ui-accent);
  pointer-events: none;
  will-change: transform, width;
}
.nt-offer-pay-indicator.is-ready {
  transition:
    transform var(--nt-duration-slide, 380ms) var(--nt-ease-spring-soft),
    width var(--nt-duration-slide, 380ms) var(--nt-ease-spring-soft),
    opacity 160ms ease;
}

.nt-offer-pay-panel {
  padding: 8px 11px;
  border: 1px solid var(--nt-offer-divider);
  border-radius: 12px;
  background: var(--nt-offer-note-bg);
  min-height: 38px;
  display: flex;
  flex-direction: column;
  justify-content: center;
  gap: 6px;
}
.nt-offer-pay-panel.has-network-row {
  padding: 7px 11px;
}
.nt-offer-pay-panel.is-warn {
  border-color: var(--nt-warning-border);
  background: var(--nt-warning-bg);
}

.nt-offer-network-row {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 6px 10px;
  min-width: 0;
}
.nt-offer-network-label {
  flex: none;
  min-width: 2.25em;
  color: var(--ui-text-muted);
  font-size: 12px;
  font-weight: 500;
}
.nt-offer-network-pills {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 5px;
  min-width: 0;
  flex: 1 1 auto;
}
.nt-offer-network-pill {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  min-height: 29px;
  padding: 0 10px;
  border: 1.5px solid transparent;
  border-radius: 999px;
  background: transparent;
  color: var(--ui-text-secondary);
  font-size: 12px;
  font-weight: 550;
  white-space: nowrap;
  cursor: pointer;
  transition:
    background-color var(--nt-motion-fast, 120ms) var(--nt-motion-ease),
    border-color var(--nt-motion-fast, 120ms) var(--nt-motion-ease),
    color var(--nt-motion-fast, 120ms) var(--nt-motion-ease);
}
.nt-offer-network-pill:hover:not(:disabled):not(.is-selected) {
  background: color-mix(in srgb, var(--ui-bg-elevated) 72%, transparent);
  color: var(--ui-text-primary);
}
.nt-offer-network-pill.is-selected {
  border-color: var(--ui-accent);
  background: var(--ui-bg-elevated);
  color: var(--ui-accent);
  font-weight: 650;
  box-shadow: 0 1px 3px rgba(13, 148, 115, 0.12);
}
.nt-offer-network-pill.is-disabled,
.nt-offer-network-pill:disabled {
  opacity: 0.45;
  cursor: not-allowed;
}
.nt-offer-network-icon {
  width: 15px;
  height: 15px;
  flex: none;
  border-radius: 999px;
  object-fit: contain;
}

/* 地区优惠胶囊行（复刻图 3：与网络行共享灰卡，以 1px hairline 自然衔接） */
.nt-offer-pay-panel.is-region-only {
  padding: 7px 11px;
}
.nt-offer-region-row {
  display: flex;
  align-items: center;
  gap: 8px;
  min-width: 0;
  padding-top: 7px;
  border-top: 1px solid var(--nt-offer-divider);
}
.nt-offer-region-row.is-standalone {
  padding-top: 0;
  border-top: 0;
}
.nt-offer-region-label {
  flex: none;
  min-width: 2.25em;
  color: var(--ui-text-muted);
  font-size: 12px;
  font-weight: 500;
}
.nt-offer-region-pills {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 5px 6px;
  min-width: 0;
}
.nt-offer-region-pill {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  min-height: 30px;
  padding: 3px 10px;
  border: 1px solid transparent;
  border-radius: 9px;
  background: transparent;
  color: var(--ui-text-secondary);
  font-size: 12px;
  font-weight: 550;
  line-height: 1.2;
  white-space: nowrap;
  cursor: pointer;
  transition:
    background-color var(--nt-motion-fast, 120ms) var(--nt-motion-ease),
    border-color var(--nt-motion-fast, 120ms) var(--nt-motion-ease),
    color var(--nt-motion-fast, 120ms) var(--nt-motion-ease);
}
.nt-offer-region-pill:hover:not(:disabled):not(.is-selected) {
  background: color-mix(in srgb, var(--ui-bg-elevated) 72%, transparent);
  color: var(--ui-text-primary);
}
.nt-offer-region-pill:focus-visible {
  outline: 2px solid var(--ui-accent);
  outline-offset: 2px;
}
.nt-offer-region-pill.is-selected {
  border-color: color-mix(in srgb, var(--ui-accent) 40%, transparent);
  background: color-mix(in srgb, var(--ui-accent) 11%, var(--ui-bg-elevated));
  color: var(--ui-text-primary);
  font-weight: 650;
}
:global(.dark) .nt-offer-region-pill.is-selected {
  border-color: color-mix(in srgb, var(--ui-accent) 48%, transparent);
  background: color-mix(in srgb, var(--ui-accent) 16%, var(--ui-bg-elevated));
}
.nt-offer-region-name {
  color: inherit;
}
.nt-offer-region-off {
  color: color-mix(in srgb, var(--ui-accent) 84%, var(--ui-text-secondary));
  font-size: 12px;
  font-weight: 650;
  font-variant-numeric: tabular-nums;
}
.nt-offer-region-pill.is-selected .nt-offer-region-off {
  color: var(--ui-accent);
  font-weight: 700;
}

.nt-offer-pay-submeta {
  display: flex;
  align-items: center;
  justify-content: space-between;
  flex-wrap: wrap;
  gap: 5px 8px;
  padding-top: 6px;
  border-top: 1px solid var(--nt-offer-divider);
  font-size: 11.5px;
}
.nt-offer-pay-submeta-text {
  color: var(--ui-text-muted);
}
.nt-offer-pay-submeta-text.is-warn {
  color: var(--nt-warning-ink);
}

.nt-offer-sandbox-pill {
  display: inline-flex;
  align-items: center;
  flex: none;
  margin-left: auto;
  padding: 2px 7px;
  border: 1px solid var(--nt-warning-border);
  border-radius: 999px;
  background: var(--nt-warning-bg);
  color: var(--nt-warning-ink);
  font-size: 10.5px;
  font-weight: 600;
  line-height: 1.25;
  white-space: nowrap;
}

.nt-offer-pay-note-inner {
  display: flex;
  align-items: center;
  gap: 8px;
  min-width: 0;
  font-size: 12.5px;
  line-height: 1.45;
}
.nt-offer-pay-note-label {
  flex: none;
  color: var(--ui-text-muted);
  font-size: 12px;
}
.nt-offer-pay-note-text {
  color: var(--ui-text-secondary);
  overflow-wrap: anywhere;
}
.nt-offer-pay-panel.is-warn .nt-offer-pay-note-text {
  color: var(--nt-warning-ink);
}

.nt-fade-shift-enter-active,
.nt-fade-shift-leave-active {
  transition: opacity 140ms var(--nt-motion-ease), transform 160ms var(--nt-motion-ease);
}
.nt-fade-shift-enter-from { opacity: 0; transform: translateY(3px); }
.nt-fade-shift-leave-to { opacity: 0; transform: translateY(-2px); }

.nt-offer-no-channels {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
  padding: 11px 13px;
  border: 1px dashed var(--ui-border-strong);
  border-radius: 11px;
  background: var(--nt-offer-note-bg);
  color: var(--ui-text-secondary);
  font-size: 12px;
  line-height: 1.5;
}
.nt-offer-no-channels-btn {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  flex: none;
  padding: 5px 10px;
  border: 1px solid var(--nt-accent-border);
  border-radius: 8px;
  background: var(--ui-accent-soft);
  color: var(--ui-accent);
  font-size: 12px;
  font-weight: 600;
  white-space: nowrap;
}
.nt-offer-no-channels-btn:hover { background: color-mix(in srgb, var(--ui-accent-soft) 140%, transparent); }

.nt-offer-wallet-covered {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  padding: 9px 12px;
  border: 1px solid var(--nt-accent-border);
  border-radius: 10px;
  background: var(--nt-accent-subtle);
  color: var(--ui-accent);
  font-size: 12.5px;
  font-weight: 550;
}

/* 5. 联系方式区 */
.nt-offer-guest {
  display: grid;
  gap: 6px;
}
.nt-offer-field-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
}
.nt-offer-field-label-group {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  min-width: 0;
}
.nt-offer-field-head label {
  color: var(--ui-text-primary);
  font-size: 13px;
  font-weight: 550;
}
.nt-offer-email-hint-trigger {
  position: relative;
  display: inline-grid;
  place-items: center;
  width: 18px;
  height: 18px;
  padding: 0;
  border: 0;
  border-radius: 50%;
  background: transparent;
  color: var(--ui-text-muted);
  cursor: pointer;
  flex: none;
  transition: color var(--nt-motion-fast, 120ms) var(--nt-motion-ease), background-color var(--nt-motion-fast, 120ms) var(--nt-motion-ease);
}
.nt-offer-email-hint-trigger::after {
  content: '';
  position: absolute;
  inset: -7px;
  border-radius: 50%;
}
.nt-offer-email-hint-trigger:hover,
.nt-offer-email-hint-trigger[aria-expanded="true"] {
  color: var(--ui-accent);
  background: var(--ui-accent-soft);
}
.nt-offer-email-hint-trigger:focus-visible {
  outline: 2px solid var(--ui-accent);
  outline-offset: 2px;
  color: var(--ui-accent);
  background: var(--ui-accent-soft);
}
.nt-offer-login-link {
  display: inline-flex;
  align-items: center;
  gap: 2px;
  color: var(--ui-text-muted);
  font-size: 12px;
  transition: color var(--nt-motion-fast, 120ms) var(--nt-motion-ease);
}
.nt-offer-login-link:hover { color: var(--ui-accent); }

/* 统一单层翠绿焦框规范（继承 PR #92） */
.nt-offer-input {
  width: 100%;
  min-width: 0;
  height: 38px;
  padding: 0 12px;
  border: 1px solid var(--ui-border-strong);
  border-radius: 10px;
  background: var(--nt-surface-input);
  color: var(--ui-text-primary);
  font-size: 13px;
  box-shadow: none;
  transition: border-color var(--nt-motion-fast, 120ms) var(--nt-motion-ease), background-color var(--nt-motion-fast, 120ms) var(--nt-motion-ease), box-shadow var(--nt-motion-fast, 120ms) var(--nt-motion-ease);
}
.nt-offer-input--sm {
  height: 34px;
  padding: 0 10px;
  border-radius: 9px;
  font-size: 12.5px;
}
.nt-offer-input::placeholder { color: var(--ui-text-muted); opacity: 0.78; }
.nt-offer-input:hover:not(:disabled):not(:focus-visible) { border-color: color-mix(in srgb, var(--ui-border-strong) 130%, var(--ui-text-primary)); }
.nt-offer-input:focus-visible {
  outline: none;
  border-color: var(--ui-accent);
  --tw-ring-shadow: 0 0 #0000;
  box-shadow: 0 0 0 3px color-mix(in srgb, var(--ui-accent) 18%, transparent);
}
.nt-offer-input[aria-invalid="true"] { border-color: var(--nt-warning-ink); }
.nt-offer-input:disabled { color: var(--ui-text-muted); cursor: not-allowed; }

.nt-offer-field-error {
  color: var(--nt-warning-ink);
  font-size: 11.5px;
  line-height: 1.45;
}

.nt-offer-optional-pwd {
  margin-top: 0;
}
.nt-offer-optional-pwd > summary {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  color: var(--ui-text-muted);
  font-size: 11.5px;
  cursor: pointer;
  list-style: none;
  user-select: none;
}
.nt-offer-optional-pwd > summary::-webkit-details-marker { display: none; }
.nt-offer-optional-pwd > summary:hover { color: var(--ui-text-secondary); }
.nt-offer-optional-pwd[open] > summary > svg { transform: rotate(90deg); }
.nt-offer-optional-pwd-body {
  display: grid;
  gap: 5px;
  margin-top: 6px;
}

.nt-offer-captcha {
  display: grid;
  gap: 4px;
  margin-top: 1px;
}

.nt-offer-member-bar {
  display: grid;
  gap: 8px;
}
.nt-offer-member-pill {
  display: flex;
  align-items: center;
  gap: 8px;
  min-width: 0;
  padding: 8px 11px;
  border: 1px solid var(--nt-offer-divider);
  border-radius: 10px;
  background: var(--nt-offer-note-bg);
  font-size: 12.5px;
}
.nt-offer-member-avatar {
  display: grid;
  place-items: center;
  width: 22px;
  height: 22px;
  flex: none;
  border-radius: 50%;
  background: var(--ui-accent-soft);
  color: var(--ui-accent);
  font-size: 11px;
  font-weight: 700;
}
.nt-offer-member-label { color: var(--ui-text-muted); flex: none; }
.nt-offer-member-email {
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  color: var(--ui-text-primary);
  font-weight: 550;
}

.nt-offer-manual-form {
  padding-top: 2px;
}
.nt-offer-manual-form :deep(.nt-manual-form-compact) {
  border-color: var(--nt-offer-divider);
  background: var(--ui-bg-elevated);
}
.nt-offer-manual-form :deep(.nt-manual-compact-control) {
  border-radius: 10px;
  border-color: var(--ui-border-strong);
  background: var(--nt-surface-input);
  color: var(--ui-text-primary);
  box-shadow: none;
  transition: border-color var(--nt-motion-fast, 120ms) var(--nt-motion-ease), box-shadow var(--nt-motion-fast, 120ms) var(--nt-motion-ease);
}
.nt-offer-manual-form :deep(.nt-manual-compact-control:hover:not(:disabled):not(:focus-visible)) {
  border-color: color-mix(in srgb, var(--ui-border-strong) 130%, var(--ui-text-primary));
}
.nt-offer-manual-form :deep(.nt-manual-compact-control:focus-visible) {
  outline: none;
  border-color: var(--ui-accent);
  --tw-ring-shadow: 0 0 #0000;
  box-shadow: 0 0 0 3px color-mix(in srgb, var(--ui-accent) 18%, transparent);
}
.nt-offer-manual-form :deep(.nt-manual-compact-control[aria-invalid="true"]) {
  border-color: var(--nt-warning-ink);
}

/* 6. 极简无框「有优惠码？」展开行 */
.nt-offer-voucher {
  --nt-disclosure-radius: 8px;
}
.nt-offer-voucher-trigger {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  min-height: 24px;
  color: var(--ui-text-muted);
  font-size: 12px;
  cursor: pointer;
  list-style: none;
  user-select: none;
  transition: color var(--nt-motion-fast, 120ms) var(--nt-motion-ease);
}
.nt-offer-voucher-trigger::-webkit-details-marker { display: none; }
.nt-offer-voucher-trigger:hover,
.nt-offer-voucher[open] > .nt-offer-voucher-trigger {
  color: var(--ui-text-primary);
}
.nt-offer-voucher-left {
  display: inline-flex;
  align-items: center;
  gap: 6px;
}
.nt-offer-voucher-left svg { color: var(--ui-text-muted); }
.nt-offer-voucher[open] .nt-offer-voucher-left svg { color: var(--ui-accent); }
.nt-offer-voucher-right {
  display: inline-flex;
  align-items: center;
  gap: 6px;
}
.nt-offer-voucher-badge {
  padding: 1px 7px;
  border-radius: 999px;
  background: var(--ui-accent-soft);
  color: var(--ui-accent);
  font-size: 11px;
  font-weight: 600;
  font-variant-numeric: tabular-nums;
}
.nt-offer-voucher-chevron { color: var(--ui-text-muted); }
.nt-offer-voucher[open] .nt-offer-voucher-chevron { transform: rotate(90deg); }

.nt-offer-voucher-body {
  display: grid;
  gap: 8px;
  margin-top: 8px;
  padding: 10px 11px;
  border: 1px solid var(--nt-offer-divider);
  border-radius: 11px;
  background: var(--nt-offer-note-bg);
}

.nt-offer-voucher-tabs {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 4px;
  padding: 2px;
  border: 1px solid var(--nt-offer-divider);
  border-radius: 8px;
  background: var(--ui-bg-elevated);
}
.nt-offer-voucher-tabs button {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  gap: 5px;
  min-height: 30px;
  border-radius: 6px;
  color: var(--ui-text-secondary);
  font-size: 12px;
  font-weight: 500;
}
.nt-offer-voucher-tabs button.active {
  background: var(--ui-accent-soft);
  color: var(--ui-accent);
  font-weight: 600;
}

.nt-offer-coupon-panel {
  display: grid;
  gap: 7px;
}
.nt-offer-coupon-row {
  display: flex;
  align-items: center;
  gap: 6px;
}
.nt-offer-region-coupon-hint {
  display: flex;
  align-items: center;
  justify-content: space-between;
  flex-wrap: wrap;
  gap: 4px 8px;
  padding: 6px 9px;
  border-radius: 8px;
  background: color-mix(in srgb, var(--ui-accent) 8%, var(--ui-bg-elevated));
  border: 1px solid color-mix(in srgb, var(--ui-accent) 22%, transparent);
  color: var(--ui-text-secondary);
  font-size: 11.5px;
  line-height: 1.45;
}
.nt-offer-region-clear-btn {
  flex: none;
  padding: 0;
  border: 0;
  background: transparent;
  color: var(--ui-accent);
  font-size: 11.5px;
  font-weight: 600;
  cursor: pointer;
}
.nt-offer-region-clear-btn:hover {
  text-decoration: underline;
  text-underline-offset: 3px;
}
.nt-offer-voucher-apply,
.nt-offer-voucher-clear {
  flex: none;
  min-height: 36px;
  padding: 0 12px;
  border-radius: 9px;
  font-size: 12px;
  font-weight: 600;
  white-space: nowrap;
}
.nt-offer-voucher-apply {
  border: 1px solid var(--ui-border-strong);
  background: var(--ui-bg-elevated);
  color: var(--ui-text-primary);
}
.nt-offer-voucher-apply:hover:not(:disabled) {
  border-color: var(--ui-accent);
  color: var(--ui-accent);
}
.nt-offer-voucher-apply.is-primary {
  border-color: var(--nt-purchase-border);
  background: var(--nt-purchase-bg);
  color: var(--nt-purchase-fg);
}
.nt-offer-voucher-apply:disabled { opacity: 0.5; cursor: not-allowed; }
.nt-offer-voucher-clear {
  color: var(--ui-text-muted);
  padding-inline: 8px;
}
.nt-offer-voucher-clear:hover { color: var(--ui-text-primary); }

.nt-offer-giftcard { display: grid; gap: 7px; }
.nt-offer-giftcard-hint { color: var(--ui-text-muted); font-size: 11.5px; line-height: 1.5; }
.nt-offer-giftcard-input {
  font-family: var(--nt-font-mono);
  text-transform: uppercase;
  letter-spacing: 0.04em;
}
.nt-offer-giftcard-actions { display: flex; gap: 6px; }
.nt-offer-giftcard-actions button { flex: 1 1 0; }
.nt-offer-giftcard-msg { font-size: 11.5px; line-height: 1.5; }
.nt-offer-giftcard-msg.is-info { color: var(--ui-text-secondary); }
.nt-offer-giftcard-msg.is-success { color: var(--ui-accent); font-weight: 550; }
.nt-offer-giftcard-msg.is-error { color: var(--nt-warning-ink); }

.nt-offer-alert {
  padding: 9px 12px;
  border-radius: 10px;
  font-size: 12px;
  line-height: 1.5;
}
.nt-offer-alert.is-warning {
  border: 1px solid var(--nt-warning-border);
  background: var(--nt-warning-bg);
  color: var(--nt-warning-ink);
}
.nt-offer-alert.is-error {
  border: 1px solid var(--nt-danger-border);
  background: var(--nt-danger-bg);
  color: var(--nt-danger-ink);
}

/* 7. 全宽胶囊主按钮 + 光泽扫过微动效 */
.nt-offer-submit-wrap {
  display: grid;
  gap: 7px;
  margin-top: auto;
  padding-top: 0;
}

.nt-offer-cta {
  position: relative;
  overflow: hidden;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  gap: 7px;
  width: 100%;
  min-height: 43px;
  padding: 0 20px;
  border-radius: 999px;
  background: var(--nt-offer-cta-bg);
  border-color: var(--nt-offer-cta-bg);
  color: var(--nt-purchase-fg);
  font-size: 14px;
  font-weight: 650;
  letter-spacing: 0.01em;
  box-shadow: var(--nt-offer-cta-shadow);
  cursor: pointer;
}

.nt-offer-cta::after {
  content: '';
  position: absolute;
  inset-block: -20%;
  left: -45%;
  width: 38%;
  background: linear-gradient(90deg, transparent, rgba(255, 255, 255, 0.36), transparent);
  transform: skewX(-22deg) translateX(0);
  opacity: 0;
  pointer-events: none;
}

.nt-offer-cta-arrow {
  transition: transform 280ms var(--nt-ease-spring);
}

@media (hover: hover) {
  .nt-offer-cta:hover:not(:disabled)::after {
    opacity: 1;
    animation: nt-cta-sheen 560ms var(--nt-motion-ease) forwards;
  }
  .nt-offer-cta:hover:not(:disabled) .nt-offer-cta-arrow {
    transform: translateX(3px);
  }
}

@keyframes nt-cta-sheen {
  from { transform: skewX(-22deg) translateX(0); opacity: 0.85; }
  to { transform: skewX(-22deg) translateX(460%); opacity: 0; }
}

.nt-offer-secure {
  display: flex;
  align-items: center;
  justify-content: center;
  gap: 6px;
  color: var(--ui-text-muted);
  font-size: 11.5px;
  line-height: 1.45;
  text-align: center;
}
.nt-offer-secure svg { flex: none; opacity: 0.85; }

.nt-spin { animation: nt-offer-spin 0.8s linear infinite; }
@keyframes nt-offer-spin { to { transform: rotate(360deg); } }

@media (max-width: 1320px) and (min-width: 961px) {
  .nt-offer-checkout {
    padding: 18px 20px 16px;
  }
  .nt-offer-form {
    gap: 10px;
  }
}

@media (max-width: 960px) {
  .nt-offer-checkout {
    padding: 16px 18px 16px;
  }
  .nt-offer-submit-wrap > .nt-offer-cta,
  .nt-offer-login-gate > .nt-offer-cta {
    display: none;
  }
  .nt-offer-secure {
    justify-content: flex-start;
    text-align: left;
    padding-right: 48px;
  }
}

@media (max-width: 640px) {
  .nt-offer-checkout {
    padding: 14px 16px 16px;
  }
  .nt-offer-input {
    height: 42px;
    font-size: 14px;
  }
  .nt-offer-qty {
    height: 36px;
  }
  .nt-offer-qty button {
    width: 32px;
  }
}

@media (forced-colors: active) {
  .nt-offer-pay-tab[aria-selected="true"] {
    border-bottom: 3px solid Highlight;
  }
  .nt-offer-region-pill.is-selected {
    border-color: Highlight;
  }
  .nt-offer-input:focus-visible,
  .nt-offer-qty:focus-within {
    outline: 2px solid Highlight;
    outline-offset: 1px;
    box-shadow: none;
  }
}

@media (prefers-reduced-motion: reduce) {
  .nt-offer-price-value,
  .nt-spin,
  .nt-offer-cta::after {
    animation: none !important;
  }
  .nt-offer-pay-indicator,
  .nt-offer-cta-arrow,
  .nt-fade-shift-enter-active,
  .nt-fade-shift-leave-active {
    transition: none !important;
  }
  .nt-offer-cta:hover .nt-offer-cta-arrow {
    transform: none;
  }
}
</style>

<style>
.nt-offer-email-hint-popover {
  z-index: 95;
  display: flex;
  align-items: flex-start;
  gap: 7px;
  width: min(286px, calc(100vw - 24px));
  padding: 10px 12px;
  border: 1px solid var(--nt-accent-border);
  border-radius: 12px;
  background: var(--ui-bg-elevated);
  color: var(--ui-text-secondary);
  font-size: 12px;
  line-height: 1.6;
  box-shadow: var(--nt-popover-shadow);
}

.nt-offer-email-hint-icon {
  flex: none;
  margin-top: 2px;
  color: var(--ui-accent);
}

.nt-offer-mobile-bar { display: none; }

@media (max-width: 960px) {
  .nt-offer-mobile-bar {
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
    background: color-mix(in srgb, var(--ui-bg-elevated) 95%, transparent);
    backdrop-filter: blur(12px);
    box-shadow: 0 -6px 24px rgba(15, 23, 20, 0.12);
    font: inherit;
  }
  .nt-offer-mobile-info {
    min-width: 0;
    flex: 1;
  }
  .nt-offer-mobile-info strong {
    display: block;
    color: var(--ui-text-primary);
    font-size: 19px;
    font-weight: 680;
    line-height: 1.2;
    font-variant-numeric: tabular-nums;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .nt-offer-mobile-info span {
    display: block;
    margin-top: 2px;
    color: var(--ui-text-muted);
    font-size: 11.5px;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .nt-offer-mobile-cta {
    display: inline-flex;
    align-items: center;
    justify-content: center;
    gap: 6px;
    flex: none;
    min-height: 44px;
    max-width: 56%;
    padding: 0 18px;
    border-radius: 999px;
    font-size: 14px;
    font-weight: 650;
    white-space: nowrap;
  }
}
</style>
