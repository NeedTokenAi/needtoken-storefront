<template>
  <!-- Modal 形态：原生 <dialog>（遵循 Modern Web Guidance，支持 Esc / Light-dismiss / Safari 回退，自身永不滚动以根治顶部截断） -->
  <dialog
    v-if="mode === 'modal'"
    ref="dialogEl"
    class="nt-moin-dialog"
    :class="{ 'is-split': isDesktopSplitLayout }"
    closedby="any"
    :aria-labelledby="dialogTitleId"
    data-moin-embed-dialog
    :data-moin-embed-layout="isDesktopSplitLayout ? 'split' : 'single'"
  >
    <div
      ref="dialogCardEl"
      tabindex="-1"
      class="nt-moin-dialog-card"
      :class="{ 'is-split': isDesktopSplitLayout }"
    >
      <!-- 态 A：桌面端游客态 840px 左右分栏（左 300px 订单+游客凭证栏 + 右 ~540px 纯享收银台） -->
      <template v-if="isDesktopSplitLayout">
        <aside class="nt-moin-sidebar" data-moin-embed-sidebar>
          <div class="nt-moin-sidebar-head">
            <div class="nt-moin-dialog-heading">
              <span class="nt-moin-lock-badge" aria-hidden="true">
                <LockKeyhole :size="15" />
              </span>
              <div class="min-w-0">
                <h1 :id="dialogTitleId" class="nt-moin-dialog-title">
                  {{ t('payment.moincashEmbed.modalTitle') }}
                </h1>
                <p v-if="orderNo" class="nt-moin-dialog-sub" data-moin-embed-meta>
                  <span class="nt-moin-dialog-order-no">{{ orderNo }}</span>
                </p>
              </div>
            </div>
            <div v-if="statusPill" class="nt-moin-sidebar-status">
              <span class="nt-moin-status-pill" :class="`is-${statusPill.tone}`" role="status">
                <LoaderCircle v-if="statusPill.spin" :size="12" class="nt-moin-spin" aria-hidden="true" />
                <CheckCircle2 v-else-if="statusPill.tone === 'success'" :size="12" aria-hidden="true" />
                <AlertTriangle v-else-if="statusPill.tone === 'warn'" :size="12" aria-hidden="true" />
                <span>{{ statusPill.text }}</span>
              </span>
            </div>
          </div>

          <div class="nt-moin-sidebar-banner">
            <slot name="banner" :variant="'embedded'" />
          </div>

          <p
            v-if="orderAmountDisplay"
            class="nt-moin-origin-note"
            data-moin-embed-origin-amount
          >
            {{ t('payment.moincashEmbed.originOrderAmountHint', { amount: orderAmountDisplay }) }}
          </p>

          <footer class="nt-moin-sidebar-footer">
            <span class="nt-moin-footer-secure">
              <ShieldCheck :size="13" aria-hidden="true" />
              <span>{{ t('payment.moincashEmbed.poweredByHint') }}</span>
            </span>
            <button
              v-if="showChangeMethod"
              type="button"
              class="nt-moin-link-btn"
              data-moin-embed-change-method
              @click="handleChangeMethod"
            >
              <span>{{ t('payment.moincashEmbed.changeMethodCta') }}</span>
            </button>
          </footer>
        </aside>

        <div class="nt-moin-main" data-moin-embed-main>
          <div class="nt-moin-main-topbar">
            <button
              type="button"
              class="nt-moin-close-btn"
              data-moin-embed-close
              :aria-label="t('payment.moincashEmbed.closeModal')"
              @click="requestModalClose('dismiss')"
            >
              <X :size="17" aria-hidden="true" />
            </button>
          </div>

          <div class="nt-moin-main-scroll">
            <div class="nt-moin-stage-wrap">
              <!-- 核对入账 Banner（绝不凭前端事件直接入账） -->
              <div v-if="isVerifyingState" class="nt-moin-verify-banner" role="status" aria-live="polite" data-moin-embed-verifying>
                <LoaderCircle :size="18" class="nt-moin-spin" aria-hidden="true" />
                <div class="min-w-0 flex-1">
                  <strong>{{ t('payment.moincashEmbed.verifyingTitle') }}</strong>
                  <p>{{ verifyError || t('payment.moincashEmbed.verifyingDesc') }}</p>
                </div>
              </div>

              <!-- 微信内置容器选支付宝引导 -->
              <div v-if="wechatGuideUrl" class="nt-moin-fallback" role="region" data-moin-embed-wechat-guide>
                <div class="nt-moin-fallback-icon is-info" aria-hidden="true">
                  <ExternalLink :size="20" />
                </div>
                <h2 class="nt-moin-fallback-title">{{ t('payment.moincashEmbed.wechatAlipayGuideTitle') }}</h2>
                <p class="nt-moin-fallback-desc">{{ t('payment.moincashEmbed.wechatAlipayGuideDesc') }}</p>
                <div class="nt-moin-fallback-actions">
                  <button
                    type="button"
                    class="nt-moin-btn nt-moin-btn--primary"
                    data-moin-embed-copy-redirect
                    @click="copyWechatGuideUrl"
                  >
                    <Check v-if="wechatGuideCopied" :size="14" aria-hidden="true" />
                    <Copy v-else :size="14" aria-hidden="true" />
                    <span>{{ wechatGuideCopied ? t('payment.copied') : t('payment.copyPayLink') }}</span>
                  </button>
                  <button
                    v-if="showChangeMethod"
                    type="button"
                    class="nt-moin-btn nt-moin-btn--ghost"
                    @click="handleChangeMethod"
                  >
                    <span>{{ t('payment.moincashEmbed.changeMethodCta') }}</span>
                  </button>
                </div>
              </div>

              <!-- 外部法币直跳过渡态 -->
              <div v-else-if="redirectingExternal" class="nt-moin-redirect-state" role="status" aria-live="polite" data-moin-embed-redirecting>
                <LoaderCircle :size="22" class="nt-moin-spin" aria-hidden="true" />
                <strong>{{ t('payment.moincashEmbed.redirectingTitle') }}</strong>
                <p>{{ t('payment.moincashEmbed.redirectingDesc') }}</p>
              </div>

              <!-- 降级 / 终态失效卡片 -->
              <div v-else-if="fallbackState" class="nt-moin-fallback" role="alert" data-moin-embed-fallback>
                <div class="nt-moin-fallback-icon" aria-hidden="true">
                  <AlertTriangle :size="22" />
                </div>
                <h2 class="nt-moin-fallback-title">{{ fallbackTitle }}</h2>
                <p class="nt-moin-fallback-desc">{{ fallbackDescription }}</p>
                <div class="nt-moin-fallback-actions">
                  <button
                    v-if="canRecreateFromFallback"
                    type="button"
                    class="nt-moin-btn nt-moin-btn--primary"
                    data-moin-embed-recreate
                    @click="handleRecreateSession"
                  >
                    <RotateCw :size="14" aria-hidden="true" />
                    <span>{{ t('payment.moincashEmbed.recreateCheckout') }}</span>
                  </button>
                  <button
                    v-else-if="hasPayUrl"
                    type="button"
                    class="nt-moin-btn nt-moin-btn--primary"
                    data-moin-embed-fallback-hosted
                    @click="handleOpenHostedFallback"
                  >
                    <span>{{ t('payment.moincashEmbed.goHostedCta') }}</span>
                    <ExternalLink :size="14" aria-hidden="true" />
                  </button>
                  <button
                    v-if="canRetryEmbed"
                    type="button"
                    class="nt-moin-btn nt-moin-btn--secondary"
                    data-moin-embed-retry
                    @click="retryLoad"
                  >
                    <RotateCw :size="14" aria-hidden="true" />
                    <span>{{ t('payment.moincashEmbed.retryEmbed') }}</span>
                  </button>
                  <button
                    v-if="showChangeMethod"
                    type="button"
                    class="nt-moin-btn nt-moin-btn--ghost"
                    data-moin-embed-change-method
                    @click="handleChangeMethod"
                  >
                    <span>{{ t('payment.moincashEmbed.changeMethodCta') }}</span>
                  </button>
                </div>
              </div>

              <!-- 嵌入式 iframe 主舞台 + 优雅骨架屏（路径 A+ 预调期间保持骨架展示） -->
              <div v-else class="nt-moin-stage" data-moin-embed-stage>
                <div v-if="!ready || pretriggering" class="nt-moin-skeleton" role="status" aria-live="polite" data-moin-embed-skeleton>
                  <div class="nt-moin-skel-bar nt-moin-skel-bar--lg" />
                  <div class="nt-moin-skel-row">
                    <div class="nt-moin-skel-chip" />
                    <div class="nt-moin-skel-chip" />
                    <div class="nt-moin-skel-chip" />
                  </div>
                  <div class="nt-moin-skel-box" />
                  <div class="nt-moin-skel-bar nt-moin-skel-bar--sm" />
                  <p class="nt-moin-skel-caption">
                    <LoaderCircle :size="14" class="nt-moin-spin" aria-hidden="true" />
                    <span>{{ t('payment.moincashEmbed.loading') }}</span>
                  </p>
                </div>

                <iframe
                  v-if="shouldMountIframe && iframeSrc && !pretriggering"
                  ref="iframeEl"
                  :key="iframeKey"
                  :src="iframeSrc"
                  :title="t('payment.moincashEmbed.iframeTitle')"
                  :sandbox="MOIN_EMBED_IFRAME_SANDBOX"
                  allow="clipboard-write"
                  referrerpolicy="strict-origin-when-cross-origin"
                  scrolling="no"
                  class="nt-moin-iframe"
                  :class="{ 'is-ready': ready }"
                  :style="{ height: `${frameHeight}px` }"
                  data-moin-embed-iframe
                />
              </div>
            </div>
          </div>
        </div>
      </template>

      <!-- 态 B（桌面登录态 480px 紧凑单栏） & 态 C（移动端单栏 + 顶部 44px 折叠凭证条） -->
      <template v-else>
        <header class="nt-moin-dialog-head">
          <div class="nt-moin-dialog-head-top">
            <div class="nt-moin-dialog-heading">
              <span class="nt-moin-lock-badge" aria-hidden="true">
                <LockKeyhole :size="15" />
              </span>
              <div class="min-w-0">
                <h1 :id="dialogTitleId" class="nt-moin-dialog-title">
                  {{ t('payment.moincashEmbed.modalTitle') }}
                </h1>
                <p v-if="orderNo || orderAmountDisplay" class="nt-moin-dialog-sub" data-moin-embed-meta>
                  <span v-if="orderNo" class="nt-moin-dialog-order-no">{{ orderNo }}</span>
                  <span
                    v-if="orderAmountDisplay"
                    class="nt-moin-dialog-origin-inline"
                    :class="{ 'has-order-no': Boolean(orderNo) }"
                    data-moin-embed-origin-amount
                  >
                    {{ t('payment.moincashEmbed.originOrderAmountHint', { amount: orderAmountDisplay }) }}
                  </span>
                </p>
              </div>
            </div>
            <div class="nt-moin-dialog-head-actions">
              <span v-if="statusPill" class="nt-moin-status-pill" :class="`is-${statusPill.tone}`" role="status">
                <LoaderCircle v-if="statusPill.spin" :size="12" class="nt-moin-spin" aria-hidden="true" />
                <CheckCircle2 v-else-if="statusPill.tone === 'success'" :size="12" aria-hidden="true" />
                <AlertTriangle v-else-if="statusPill.tone === 'warn'" :size="12" aria-hidden="true" />
                <span>{{ statusPill.text }}</span>
              </span>
              <button
                type="button"
                class="nt-moin-close-btn"
                data-moin-embed-close
                :aria-label="t('payment.moincashEmbed.closeModal')"
                @click="requestModalClose('dismiss')"
              >
                <X :size="17" aria-hidden="true" />
              </button>
            </div>
          </div>
        </header>

        <!-- 移动端游客凭证默认折叠为顶部一行 44px 紧凑条 -->
        <div v-if="showMobileBanner" class="nt-moin-mobile-banner" data-moin-embed-mobile-banner>
          <slot name="banner" :variant="'compact-bar'" />
        </div>

        <div class="nt-moin-body">
          <div v-if="isVerifyingState" class="nt-moin-verify-banner" role="status" aria-live="polite" data-moin-embed-verifying>
            <LoaderCircle :size="18" class="nt-moin-spin" aria-hidden="true" />
            <div class="min-w-0 flex-1">
              <strong>{{ t('payment.moincashEmbed.verifyingTitle') }}</strong>
              <p>{{ verifyError || t('payment.moincashEmbed.verifyingDesc') }}</p>
            </div>
          </div>

          <div v-if="wechatGuideUrl" class="nt-moin-fallback" role="region" data-moin-embed-wechat-guide>
            <div class="nt-moin-fallback-icon is-info" aria-hidden="true">
              <ExternalLink :size="20" />
            </div>
            <h2 class="nt-moin-fallback-title">{{ t('payment.moincashEmbed.wechatAlipayGuideTitle') }}</h2>
            <p class="nt-moin-fallback-desc">{{ t('payment.moincashEmbed.wechatAlipayGuideDesc') }}</p>
            <div class="nt-moin-fallback-actions">
              <button
                type="button"
                class="nt-moin-btn nt-moin-btn--primary"
                data-moin-embed-copy-redirect
                @click="copyWechatGuideUrl"
              >
                <Check v-if="wechatGuideCopied" :size="14" aria-hidden="true" />
                <Copy v-else :size="14" aria-hidden="true" />
                <span>{{ wechatGuideCopied ? t('payment.copied') : t('payment.copyPayLink') }}</span>
              </button>
              <button
                v-if="showChangeMethod"
                type="button"
                class="nt-moin-btn nt-moin-btn--ghost"
                @click="handleChangeMethod"
              >
                <span>{{ t('payment.moincashEmbed.changeMethodCta') }}</span>
              </button>
            </div>
          </div>

          <div v-else-if="redirectingExternal" class="nt-moin-redirect-state" role="status" aria-live="polite" data-moin-embed-redirecting>
            <LoaderCircle :size="22" class="nt-moin-spin" aria-hidden="true" />
            <strong>{{ t('payment.moincashEmbed.redirectingTitle') }}</strong>
            <p>{{ t('payment.moincashEmbed.redirectingDesc') }}</p>
          </div>

          <div v-else-if="fallbackState" class="nt-moin-fallback" role="alert" data-moin-embed-fallback>
            <div class="nt-moin-fallback-icon" aria-hidden="true">
              <AlertTriangle :size="22" />
            </div>
            <h2 class="nt-moin-fallback-title">{{ fallbackTitle }}</h2>
            <p class="nt-moin-fallback-desc">{{ fallbackDescription }}</p>
            <div class="nt-moin-fallback-actions">
              <button
                v-if="canRecreateFromFallback"
                type="button"
                class="nt-moin-btn nt-moin-btn--primary"
                data-moin-embed-recreate
                @click="handleRecreateSession"
              >
                <RotateCw :size="14" aria-hidden="true" />
                <span>{{ t('payment.moincashEmbed.recreateCheckout') }}</span>
              </button>
              <button
                v-else-if="hasPayUrl"
                type="button"
                class="nt-moin-btn nt-moin-btn--primary"
                data-moin-embed-fallback-hosted
                @click="handleOpenHostedFallback"
              >
                <span>{{ t('payment.moincashEmbed.goHostedCta') }}</span>
                <ExternalLink :size="14" aria-hidden="true" />
              </button>
              <button
                v-if="canRetryEmbed"
                type="button"
                class="nt-moin-btn nt-moin-btn--secondary"
                data-moin-embed-retry
                @click="retryLoad"
              >
                <RotateCw :size="14" aria-hidden="true" />
                <span>{{ t('payment.moincashEmbed.retryEmbed') }}</span>
              </button>
              <button
                v-if="showChangeMethod"
                type="button"
                class="nt-moin-btn nt-moin-btn--ghost"
                data-moin-embed-change-method
                @click="handleChangeMethod"
              >
                <span>{{ t('payment.moincashEmbed.changeMethodCta') }}</span>
              </button>
            </div>
          </div>

          <div v-else class="nt-moin-stage" data-moin-embed-stage>
            <div v-if="!ready || pretriggering" class="nt-moin-skeleton" role="status" aria-live="polite" data-moin-embed-skeleton>
              <div class="nt-moin-skel-bar nt-moin-skel-bar--lg" />
              <div class="nt-moin-skel-row">
                <div class="nt-moin-skel-chip" />
                <div class="nt-moin-skel-chip" />
                <div class="nt-moin-skel-chip" />
              </div>
              <div class="nt-moin-skel-box" />
              <div class="nt-moin-skel-bar nt-moin-skel-bar--sm" />
              <p class="nt-moin-skel-caption">
                <LoaderCircle :size="14" class="nt-moin-spin" aria-hidden="true" />
                <span>{{ t('payment.moincashEmbed.loading') }}</span>
              </p>
            </div>

            <iframe
              v-if="shouldMountIframe && iframeSrc && !pretriggering"
              ref="iframeEl"
              :key="iframeKey"
              :src="iframeSrc"
              :title="t('payment.moincashEmbed.iframeTitle')"
              :sandbox="MOIN_EMBED_IFRAME_SANDBOX"
              allow="clipboard-write"
              referrerpolicy="strict-origin-when-cross-origin"
              scrolling="no"
              class="nt-moin-iframe"
              :class="{ 'is-ready': ready }"
              :style="{ height: `${frameHeight}px` }"
              data-moin-embed-iframe
            />
          </div>
        </div>

        <footer class="nt-moin-footer">
          <span class="nt-moin-footer-secure">
            <ShieldCheck :size="13" aria-hidden="true" />
            <span>{{ t('payment.moincashEmbed.poweredByHint') }}</span>
          </span>
          <div class="nt-moin-footer-links">
            <button
              v-if="showChangeMethod && !fallbackState"
              type="button"
              class="nt-moin-link-btn"
              data-moin-embed-change-method
              @click="handleChangeMethod"
            >
              <span>{{ t('payment.moincashEmbed.changeMethodCta') }}</span>
            </button>
          </div>
        </footer>
      </template>
    </div>
  </dialog>

  <!-- Inline 形态：直接无缝嵌入容器（用于 /pay 页面，去除重复大字号金额，右侧 PaymentAmountBreakdown 已有明细） -->
  <section
    v-else
    class="nt-moin-inline"
    :aria-label="t('payment.moincashEmbed.iframeTitle')"
    data-moin-embed-inline
  >
    <div v-if="inlineHeaderVisible" class="nt-moin-inline-bar" data-moin-embed-inline-bar>
      <div class="nt-moin-inline-title-group">
        <span class="nt-moin-lock-badge nt-moin-lock-badge--sm" aria-hidden="true">
          <LockKeyhole :size="13" />
        </span>
        <span class="nt-moin-inline-label">{{ channelName || t('needtoken.offerPage.paymentGroups.onlineCheckout') }}</span>
        <span
          v-if="orderAmountDisplay"
          class="nt-moin-inline-origin-amount"
          data-moin-embed-origin-amount
        >
          ({{ t('payment.moincashEmbed.originOrderAmountHint', { amount: orderAmountDisplay }) }})
        </span>
      </div>
      <span v-if="statusPill" class="nt-moin-status-pill" :class="`is-${statusPill.tone}`" role="status">
        <LoaderCircle v-if="statusPill.spin" :size="12" class="nt-moin-spin" aria-hidden="true" />
        <CheckCircle2 v-else-if="statusPill.tone === 'success'" :size="12" aria-hidden="true" />
        <AlertTriangle v-else-if="statusPill.tone === 'warn'" :size="12" aria-hidden="true" />
        <span>{{ statusPill.text }}</span>
      </span>
    </div>

    <div v-if="hasSidebarPanel && $slots.banner" class="nt-moin-slot-banner nt-moin-slot-banner--inline">
      <slot name="banner" :variant="'default'" />
    </div>

    <div v-if="isVerifyingState" class="nt-moin-verify-banner" role="status" aria-live="polite" data-moin-embed-verifying>
      <LoaderCircle :size="18" class="nt-moin-spin" aria-hidden="true" />
      <div class="min-w-0 flex-1">
        <strong>{{ t('payment.moincashEmbed.verifyingTitle') }}</strong>
        <p>{{ verifyError || t('payment.moincashEmbed.verifyingDesc') }}</p>
      </div>
    </div>

    <div v-if="wechatGuideUrl" class="nt-moin-fallback" role="region" data-moin-embed-wechat-guide>
      <div class="nt-moin-fallback-icon is-info" aria-hidden="true">
        <ExternalLink :size="20" />
      </div>
      <h3 class="nt-moin-fallback-title">{{ t('payment.moincashEmbed.wechatAlipayGuideTitle') }}</h3>
      <p class="nt-moin-fallback-desc">{{ t('payment.moincashEmbed.wechatAlipayGuideDesc') }}</p>
      <div class="nt-moin-fallback-actions">
        <button
          type="button"
          class="nt-moin-btn nt-moin-btn--primary"
          data-moin-embed-copy-redirect
          @click="copyWechatGuideUrl"
        >
          <Check v-if="wechatGuideCopied" :size="14" aria-hidden="true" />
          <Copy v-else :size="14" aria-hidden="true" />
          <span>{{ wechatGuideCopied ? t('payment.copied') : t('payment.copyPayLink') }}</span>
        </button>
      </div>
    </div>

    <div v-else-if="redirectingExternal" class="nt-moin-redirect-state" role="status" aria-live="polite" data-moin-embed-redirecting>
      <LoaderCircle :size="22" class="nt-moin-spin" aria-hidden="true" />
      <strong>{{ t('payment.moincashEmbed.redirectingTitle') }}</strong>
      <p>{{ t('payment.moincashEmbed.redirectingDesc') }}</p>
    </div>

    <div v-else-if="fallbackState" class="nt-moin-fallback" role="alert" data-moin-embed-fallback>
      <div class="nt-moin-fallback-icon" aria-hidden="true">
        <AlertTriangle :size="22" />
      </div>
      <h3 class="nt-moin-fallback-title">{{ fallbackTitle }}</h3>
      <p class="nt-moin-fallback-desc">{{ fallbackDescription }}</p>
      <div class="nt-moin-fallback-actions">
        <button
          v-if="canRecreateFromFallback"
          type="button"
          class="nt-moin-btn nt-moin-btn--primary"
          data-moin-embed-recreate
          @click="handleRecreateSession"
        >
          <RotateCw :size="14" aria-hidden="true" />
          <span>{{ t('payment.moincashEmbed.recreateCheckout') }}</span>
        </button>
        <button
          v-else-if="hasPayUrl"
          type="button"
          class="nt-moin-btn nt-moin-btn--primary"
          data-moin-embed-fallback-hosted
          @click="handleOpenHostedFallback"
        >
          <span>{{ t('payment.moincashEmbed.goHostedCta') }}</span>
          <ExternalLink :size="14" aria-hidden="true" />
        </button>
        <button
          v-if="canRetryEmbed"
          type="button"
          class="nt-moin-btn nt-moin-btn--secondary"
          data-moin-embed-retry
          @click="retryLoad"
        >
          <RotateCw :size="14" aria-hidden="true" />
          <span>{{ t('payment.moincashEmbed.retryEmbed') }}</span>
        </button>
        <button
          v-if="showChangeMethod"
          type="button"
          class="nt-moin-btn nt-moin-btn--ghost"
          data-moin-embed-change-method
          @click="handleChangeMethod"
        >
          <span>{{ t('payment.moincashEmbed.changeMethodCta') }}</span>
        </button>
      </div>
    </div>

    <div v-else class="nt-moin-stage" data-moin-embed-stage>
      <div v-if="!ready || pretriggering" class="nt-moin-skeleton" role="status" aria-live="polite" data-moin-embed-skeleton>
        <div class="nt-moin-skel-bar nt-moin-skel-bar--lg" />
        <div class="nt-moin-skel-row">
          <div class="nt-moin-skel-chip" />
          <div class="nt-moin-skel-chip" />
          <div class="nt-moin-skel-chip" />
        </div>
        <div class="nt-moin-skel-box" />
        <div class="nt-moin-skel-bar nt-moin-skel-bar--sm" />
        <p class="nt-moin-skel-caption">
          <LoaderCircle :size="14" class="nt-moin-spin" aria-hidden="true" />
          <span>{{ t('payment.moincashEmbed.loading') }}</span>
        </p>
      </div>

      <iframe
        v-if="shouldMountIframe && iframeSrc && !pretriggering"
        ref="iframeEl"
        :key="iframeKey"
        :src="iframeSrc"
        :title="t('payment.moincashEmbed.iframeTitle')"
        :sandbox="MOIN_EMBED_IFRAME_SANDBOX"
        allow="clipboard-write"
        referrerpolicy="strict-origin-when-cross-origin"
        scrolling="no"
        class="nt-moin-iframe"
        :class="{ 'is-ready': ready }"
        :style="{ height: `${frameHeight}px` }"
        data-moin-embed-iframe
      />
    </div>

    <footer class="nt-moin-footer nt-moin-footer--inline">
      <span class="nt-moin-footer-secure">
        <ShieldCheck :size="13" aria-hidden="true" />
        <span>{{ t('payment.moincashEmbed.poweredByHint') }}</span>
      </span>
    </footer>
  </section>
</template>

<script setup lang="ts">
import { computed, nextTick, onMounted, onUnmounted, ref, useId, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import {
  AlertTriangle,
  Check,
  CheckCircle2,
  Copy,
  ExternalLink,
  LoaderCircle,
  LockKeyhole,
  RotateCw,
  ShieldCheck,
  X,
} from 'lucide-vue-next'
import { copyText } from '../../../utils/clipboard'
import {
  detectPaymentClientDevice,
  resolveExternalRedirectStrategy,
  type ExternalRedirectAction,
} from '../../../utils/paymentDevice'
import { useTheme } from '../../../utils/theme'
import {
  buildMoinCashEmbedUrl,
  buildMoinCashThemePayload,
  buildMoinHostCommand,
  isTrustedMoinOrigin,
  isValidMoinClientSecret,
  MOIN_EMBED_IFRAME_SANDBOX,
  MOIN_EMBED_LOAD_TIMEOUT_MS,
  MOIN_EMBED_MIN_HEIGHT,
  normalizeMoinLocale,
  normalizeMoinPaymentMethod,
  parseMoinEmbedMessage,
  pretriggerMoinCashIntent,
  resolveMoinEmbedOrigin,
  sanitizeMoinVisualTheme,
  type MoinAttemptCreatedDetail,
  type MoinBridgeStatus,
  type MoinCancelDetail,
  type MoinDensity,
  type MoinEmbedMode,
  type MoinErrorDetail,
  type MoinMethodSelectedDetail,
  type MoinPaidDetail,
  type MoinReadyDetail,
  type MoinSessionInvalidatedReason,
  type MoinStatusDetail,
  type MoinUnavailableDetail,
  type MoinVisualTheme,
} from '../lib/moinCashEmbedProtocol'

type FallbackKind = 'timeout' | 'unavailable' | 'cancelled' | 'expired' | 'error' | 'invalid_token'

interface FallbackState {
  kind: FallbackKind
  detailMessage?: string
}

const props = withDefaults(defineProps<{
  clientSecret: string
  embedOrigin?: string
  payUrl?: string
  mode?: MoinEmbedMode
  open?: boolean
  orderNo?: string
  paymentId?: number
  selectedMethod?: string
  pretriggerIntent?: boolean
  hasSidebarPanel?: boolean
  canRecreateSession?: boolean
  amountDisplay?: string
  orderAmountDisplay?: string
  channelName?: string
  verifying?: boolean
  verifyError?: string
  loadTimeoutMs?: number
  density?: MoinDensity
  frameless?: boolean
  hideHeader?: boolean
  showChangeMethod?: boolean
}>(), {
  embedOrigin: '',
  payUrl: '',
  mode: 'inline',
  open: false,
  orderNo: '',
  paymentId: 0,
  selectedMethod: '',
  pretriggerIntent: true,
  hasSidebarPanel: false,
  canRecreateSession: false,
  amountDisplay: '',
  orderAmountDisplay: '',
  channelName: '',
  verifying: false,
  verifyError: '',
  loadTimeoutMs: MOIN_EMBED_LOAD_TIMEOUT_MS,
  density: undefined,
  frameless: true,
  hideHeader: true,
  showChangeMethod: true,
})

const emit = defineEmits<{
  ready: [detail: MoinReadyDetail]
  methodSelected: [detail: MoinMethodSelectedDetail]
  attemptCreated: [detail: MoinAttemptCreatedDetail]
  status: [detail: MoinStatusDetail]
  paid: [detail: MoinPaidDetail]
  cancel: [detail: MoinCancelDetail]
  unavailable: [detail: MoinUnavailableDetail]
  error: [detail: MoinErrorDetail]
  sessionInvalidated: [detail: { reason: MoinSessionInvalidatedReason; message?: string }]
  externalRedirect: [detail: { url: string; strategy: ExternalRedirectAction; method: string }]
  recreateSession: []
  fallbackHosted: [payUrl: string]
  changeMethod: []
  close: [reason: string]
}>()

defineSlots<{
  banner?: (props: { variant: 'default' | 'embedded' | 'compact-bar' }) => unknown
}>()

const { t, locale } = useI18n()
const { theme } = useTheme()
const dialogTitleId = useId()

const dialogEl = ref<HTMLDialogElement | null>(null)
const dialogCardEl = ref<HTMLElement | null>(null)
const iframeEl = ref<HTMLIFrameElement | null>(null)
const ready = ref(false)
const paidEmitted = ref(false)
const invalidatedEmitted = ref(false)
const pretriggering = ref(false)
const redirectingExternal = ref(false)
const wechatGuideUrl = ref('')
const wechatGuideCopied = ref(false)
const frameHeight = ref(340)
const bridgeStatus = ref<MoinBridgeStatus | null>(null)
const statusConfirmations = ref<number | null>(null)
const statusRequiredConfirmations = ref<number | null>(null)
const fallbackState = ref<FallbackState | null>(null)
const reloadNonce = ref(0)
const iframeSrc = ref('')
const isMobileViewport = ref(false)

let loadTimer: number | null = null
let copyGuideTimer: number | null = null
let programmaticClose = false
let cleanupDialogListeners: (() => void) | null = null
let cleanupViewportListener: (() => void) | null = null
let pretriggerAbortController: AbortController | null = null
let pretriggeredKey = ''
let loadGeneration = 0

const effectiveDensity = computed<MoinDensity>(() => props.density ?? (props.mode === 'modal' ? 'compact' : 'comfortable'))
const resolvedOrigin = computed(() => resolveMoinEmbedOrigin(props.embedOrigin, props.payUrl))
const normalizedPayUrl = computed(() => String(props.payUrl || '').trim())
const normalizedSelectedMethod = computed(() => normalizeMoinPaymentMethod(props.selectedMethod))
const hasPayUrl = computed(() => /^https?:\/\//i.test(normalizedPayUrl.value))
const shouldMountIframe = computed(() => (props.mode === 'modal' ? props.open : true))
const iframeKey = computed(() => `${props.clientSecret}-${reloadNonce.value}`)

const isDesktopSplitLayout = computed(() => Boolean(props.hasSidebarPanel && !isMobileViewport.value))
const showMobileBanner = computed(() => Boolean(props.hasSidebarPanel && isMobileViewport.value))

const currentThemeTokens = computed<MoinVisualTheme>(() => (
  buildMoinCashThemePayload(theme.value, effectiveDensity.value, {
    frameless: props.frameless,
    hideHeader: props.hideHeader,
  })
))

const isVerifyingState = computed(() => Boolean(props.verifying || paidEmitted.value))

const inlineHeaderVisible = computed(() => Boolean(
  statusPill.value || props.orderAmountDisplay || props.channelName,
))

const statusPill = computed(() => {
  if (isVerifyingState.value) {
    return {
      tone: 'success' as const,
      spin: true,
      text: t('payment.moincashEmbed.statusVerifying'),
    }
  }
  switch (bridgeStatus.value) {
    case 'seen': {
      const hasConfirmations =
        typeof statusConfirmations.value === 'number' &&
        typeof statusRequiredConfirmations.value === 'number' &&
        statusRequiredConfirmations.value > 0
      return {
        tone: 'info' as const,
        spin: true,
        text: hasConfirmations
          ? t('payment.moincashEmbed.statusConfirmingProgress', {
            current: statusConfirmations.value,
            total: statusRequiredConfirmations.value,
          })
          : t('payment.moincashEmbed.statusSeen'),
      }
    }
    case 'paid':
    case 'settled':
      return {
        tone: 'success' as const,
        spin: false,
        text: t('payment.moincashEmbed.statusVerifying'),
      }
    case 'expired':
      return {
        tone: 'warn' as const,
        spin: false,
        text: t('payment.moincashEmbed.statusExpired'),
      }
    case 'cancelled':
      return {
        tone: 'warn' as const,
        spin: false,
        text: t('payment.moincashEmbed.statusCancelled'),
      }
    case 'pending':
      return {
        tone: 'neutral' as const,
        spin: false,
        text: t('payment.moincashEmbed.statusPending'),
      }
    default:
      return null
  }
})

const fallbackTitle = computed(() => {
  switch (fallbackState.value?.kind) {
    case 'timeout':
      return t('payment.moincashEmbed.fallbackTimeoutTitle')
    case 'expired':
      return t('payment.moincashEmbed.statusExpired')
    case 'cancelled':
      return t('payment.moincashEmbed.fallbackCancelledTitle')
    case 'unavailable':
      return t('payment.moincashEmbed.fallbackUnavailableTitle')
    default:
      return t('payment.moincashEmbed.fallbackErrorTitle')
  }
})

const fallbackDescription = computed(() => {
  if (fallbackState.value?.detailMessage) return fallbackState.value.detailMessage
  switch (fallbackState.value?.kind) {
    case 'timeout':
      return t('payment.moincashEmbed.fallbackTimeoutDesc')
    case 'expired':
      return t('payment.moincashEmbed.fallbackExpiredDesc')
    case 'cancelled':
      return t('payment.moincashEmbed.fallbackCancelledDesc')
    case 'unavailable':
      return t('payment.moincashEmbed.fallbackUnavailableDesc')
    default:
      return t('payment.moincashEmbed.fallbackErrorDesc')
  }
})

const canRetryEmbed = computed(() => (
  fallbackState.value?.kind === 'timeout' || fallbackState.value?.kind === 'error'
))

const canRecreateFromFallback = computed(() => Boolean(
  props.canRecreateSession &&
  (fallbackState.value?.kind === 'expired' ||
    fallbackState.value?.kind === 'cancelled' ||
    fallbackState.value?.kind === 'unavailable'),
))

function emitSessionInvalidatedOnce(reason: MoinSessionInvalidatedReason, message?: string) {
  if (invalidatedEmitted.value) return
  invalidatedEmitted.value = true
  emit('sessionInvalidated', { reason, message })
}

function abortPendingPretrigger() {
  if (pretriggerAbortController) {
    pretriggerAbortController.abort()
    pretriggerAbortController = null
  }
  pretriggering.value = false
}

function clearLoadTimeout() {
  if (loadTimer !== null && typeof window !== 'undefined') {
    window.clearTimeout(loadTimer)
    loadTimer = null
  }
}

function startLoadTimeout() {
  clearLoadTimeout()
  if (typeof window === 'undefined') return
  const timeoutMs = Number(props.loadTimeoutMs)
  if (!Number.isFinite(timeoutMs) || timeoutMs <= 0) return
  loadTimer = window.setTimeout(() => {
    if (ready.value || fallbackState.value || pretriggering.value || redirectingExternal.value || wechatGuideUrl.value) return
    fallbackState.value = { kind: 'timeout' }
    emit('error', {
      code: 'EMBED_LOAD_TIMEOUT',
      message: t('payment.moincashEmbed.fallbackTimeoutDesc'),
    })
  }, timeoutMs)
}

function postCommandToIframe(type: 'set_theme' | 'set_locale' | 'refresh', payload: Record<string, unknown> = {}) {
  const win = iframeEl.value?.contentWindow
  if (!win) return
  try {
    win.postMessage(buildMoinHostCommand(type, payload), resolvedOrigin.value)
  } catch {
    // iframe 卸载或跨域不可达时静默忽略
  }
}

function setTheme(override?: MoinVisualTheme) {
  const safeTheme = sanitizeMoinVisualTheme({ ...currentThemeTokens.value, ...(override || {}) })
  if (ready.value) {
    postCommandToIframe('set_theme', safeTheme as Record<string, unknown>)
  }
}

function setLocale(nextLocale: string) {
  const normalized = normalizeMoinLocale(nextLocale, 'en')
  if (ready.value) {
    postCommandToIframe('set_locale', { locale: normalized })
  }
}

function refresh() {
  if (ready.value) {
    postCommandToIframe('refresh', {})
  } else {
    retryLoad()
  }
}

function mountEmbedIframe() {
  try {
    iframeSrc.value = buildMoinCashEmbedUrl({
      embedOrigin: props.embedOrigin,
      payUrl: props.payUrl,
      locale: locale.value,
      clientSecret: props.clientSecret,
      theme: currentThemeTokens.value,
      frameless: props.frameless,
      hideHeader: props.hideHeader,
    })
    startLoadTimeout()
  } catch {
    clearLoadTimeout()
    iframeSrc.value = ''
    fallbackState.value = { kind: 'invalid_token' }
  }
}

async function rebuildIframeUrl(forceSkipPretrigger = false) {
  loadGeneration += 1
  const currentGeneration = loadGeneration

  abortPendingPretrigger()
  clearLoadTimeout()
  ready.value = false
  fallbackState.value = null
  redirectingExternal.value = false
  wechatGuideUrl.value = ''
  bridgeStatus.value = null
  statusConfirmations.value = null
  statusRequiredConfirmations.value = null

  if (!shouldMountIframe.value) {
    iframeSrc.value = ''
    return
  }

  if (!isValidMoinClientSecret(props.clientSecret)) {
    iframeSrc.value = ''
    fallbackState.value = { kind: 'invalid_token' }
    emit('error', { code: 'INVALID_CLIENT_SECRET', message: t('payment.moincashEmbed.fallbackErrorDesc') })
    return
  }

  const method = normalizedSelectedMethod.value
  const intentKey = `${props.clientSecret.trim()}:${method}`
  const shouldPretrigger = Boolean(
    !forceSkipPretrigger &&
    props.pretriggerIntent &&
    method &&
    pretriggeredKey !== intentKey,
  )

  if (!shouldPretrigger) {
    mountEmbedIframe()
    return
  }

  // 路径 A+：先展示骨架，由买家浏览器发起公开 CORS POST /intents，再按 nextAction 决定 0 点击直达或法币直跳
  iframeSrc.value = ''
  pretriggering.value = true
  const controller = new AbortController()
  pretriggerAbortController = controller

  const outcome = await pretriggerMoinCashIntent({
    embedOrigin: props.embedOrigin,
    payUrl: props.payUrl,
    clientSecret: props.clientSecret,
    method,
    orderNo: props.orderNo,
    paymentId: props.paymentId,
    locale: locale.value,
    signal: controller.signal,
  })

  if (currentGeneration !== loadGeneration || controller.signal.aborted) {
    return
  }
  pretriggerAbortController = null
  pretriggering.value = false

  if (outcome.kind === 'aborted') {
    return
  }

  if (outcome.kind === 'session_invalidated') {
    if (outcome.reason === 'already_paid') {
      bridgeStatus.value = 'paid'
      if (!paidEmitted.value) {
        paidEmitted.value = true
        emit('paid', { status: 'paid' })
      }
      return
    }
    bridgeStatus.value = outcome.reason === 'cancelled' ? 'cancelled' : 'expired'
    fallbackState.value = {
      kind: outcome.reason === 'cancelled' ? 'cancelled' : (outcome.reason === 'expired' ? 'expired' : 'unavailable'),
      detailMessage: outcome.message,
    }
    emitSessionInvalidatedOnce(outcome.reason, outcome.message)
    return
  }

  if (outcome.kind === 'redirect') {
    const device = detectPaymentClientDevice()
    const strategy = resolveExternalRedirectStrategy({
      device,
      method: outcome.method,
      redirectUrl: outcome.redirectUrl,
    })
    if (strategy?.action === 'wechat_open_in_browser_guide') {
      wechatGuideUrl.value = strategy.url
      return
    }
    if (strategy) {
      redirectingExternal.value = true
      emit('externalRedirect', {
        url: strategy.url,
        strategy: strategy.action,
        method: outcome.method,
      })
      return
    }
  }

  // crypto_transfer / qr_code / stripe_copy / cash_popup 或任意异常无损平滑降级：直接挂载 iframe
  pretriggeredKey = intentKey
  mountEmbedIframe()
}

function retryLoad() {
  reloadNonce.value += 1
  void rebuildIframeUrl(true)
}

function handleRecreateSession() {
  emit('recreateSession')
}

async function copyWechatGuideUrl() {
  if (!wechatGuideUrl.value) return
  try {
    await copyText(wechatGuideUrl.value)
    wechatGuideCopied.value = true
    if (copyGuideTimer !== null) window.clearTimeout(copyGuideTimer)
    copyGuideTimer = window.setTimeout(() => {
      wechatGuideCopied.value = false
      copyGuideTimer = null
    }, 2000)
  } catch {
    // 忽略剪贴板权限错误
  }
}

function requestModalClose(reason = 'dismiss') {
  const dialog = dialogEl.value
  if (!dialog || !dialog.open) {
    emit('close', reason)
    return
  }
  if (typeof dialog.close === 'function') {
    dialog.close(reason)
  } else {
    dialog.removeAttribute('open')
    emit('close', reason)
  }
}

function syncDialogOpenState(shouldOpen: boolean) {
  const dialog = dialogEl.value
  if (!dialog) return
  if (shouldOpen) {
    if (!dialog.open) {
      if (typeof dialog.showModal === 'function') {
        dialog.showModal()
      } else {
        dialog.setAttribute('open', '')
      }
      // 聚焦到 tabindex="-1" 的弹窗主卡片容器，保持键盘/Esc 可访问性且避免关闭按钮右上角焦框贴顶被切
      void nextTick(() => {
        dialogCardEl.value?.focus({ preventScroll: true })
      })
    }
  } else if (dialog.open) {
    programmaticClose = true
    if (typeof dialog.close === 'function') {
      dialog.close()
    } else {
      dialog.removeAttribute('open')
    }
    programmaticClose = false
  }
}

function bindDialogEvents(dialog: HTMLDialogElement) {
  const onClose = () => {
    const returnVal = dialog.returnValue
    dialog.returnValue = ''
    if (programmaticClose) return
    emit('close', returnVal || 'modal_closed')
  }
  dialog.addEventListener('close', onClose)

  // Safari fallback: when HTMLDialogElement.prototype.closedBy is unavailable,
  // support light-dismiss only when both press and release happen outside the dialog box.
  const supportsClosedBy = typeof HTMLDialogElement !== 'undefined' && 'closedBy' in HTMLDialogElement.prototype
  let pressedOutside = false
  const isOutside = (event: PointerEvent) => {
    const rect = dialog.getBoundingClientRect()
    return (
      event.clientX < rect.left ||
      event.clientX > rect.right ||
      event.clientY < rect.top ||
      event.clientY > rect.bottom
    )
  }
  const onPointerDown = (event: PointerEvent) => {
    pressedOutside = isOutside(event)
  }
  const onPointerUp = (event: PointerEvent) => {
    if (pressedOutside && isOutside(event)) {
      dialog.close('backdrop')
    }
    pressedOutside = false
  }
  if (!supportsClosedBy) {
    dialog.addEventListener('pointerdown', onPointerDown)
    dialog.addEventListener('pointerup', onPointerUp)
  }

  return () => {
    dialog.removeEventListener('close', onClose)
    if (!supportsClosedBy) {
      dialog.removeEventListener('pointerdown', onPointerDown)
      dialog.removeEventListener('pointerup', onPointerUp)
    }
  }
}

function handleMessage(event: MessageEvent) {
  const frameWindow = iframeEl.value?.contentWindow
  if (!frameWindow || event.source !== frameWindow) return
  if (!isTrustedMoinOrigin(event, resolvedOrigin.value)) return

  const parsed = parseMoinEmbedMessage(event.data, props.clientSecret)
  if (!parsed) return

  switch (parsed.type) {
    case 'ready': {
      clearLoadTimeout()
      ready.value = true
      fallbackState.value = null
      postCommandToIframe('set_theme', currentThemeTokens.value as Record<string, unknown>)
      emit('ready', parsed.payload)
      break
    }
    case 'resize': {
      frameHeight.value = Math.max(MOIN_EMBED_MIN_HEIGHT, parsed.height)
      break
    }
    case 'method_selected': {
      emit('methodSelected', parsed.payload)
      break
    }
    case 'attempt_created': {
      emit('attemptCreated', parsed.payload)
      break
    }
    case 'status': {
      bridgeStatus.value = parsed.payload.status
      statusConfirmations.value =
        typeof parsed.payload.confirmations === 'number' ? parsed.payload.confirmations : null
      statusRequiredConfirmations.value =
        typeof parsed.payload.requiredConfirmations === 'number' ? parsed.payload.requiredConfirmations : null
      emit('status', parsed.payload)
      if ((parsed.payload.status === 'paid' || parsed.payload.status === 'settled') && !paidEmitted.value) {
        paidEmitted.value = true
        emit('paid', {
          status: parsed.payload.status,
          attemptId: parsed.payload.attemptId ?? null,
          orderNo: parsed.payload.orderNo ?? null,
        })
      } else if (parsed.payload.status === 'expired' || parsed.payload.status === 'cancelled') {
        clearLoadTimeout()
        fallbackState.value = { kind: parsed.payload.status === 'expired' ? 'expired' : 'cancelled' }
        emitSessionInvalidatedOnce(parsed.payload.status)
      }
      break
    }
    case 'paid': {
      bridgeStatus.value = parsed.payload.status === 'settled' ? 'settled' : 'paid'
      if (!paidEmitted.value) {
        paidEmitted.value = true
        emit('paid', parsed.payload)
      }
      break
    }
    case 'cancel': {
      clearLoadTimeout()
      bridgeStatus.value = 'cancelled'
      fallbackState.value = { kind: 'cancelled' }
      emit('cancel', parsed.payload)
      emitSessionInvalidatedOnce('cancelled')
      break
    }
    case 'unavailable': {
      clearLoadTimeout()
      const reasonRaw = String(parsed.payload?.reason || '').trim().toLowerCase()
      const invReason: MoinSessionInvalidatedReason =
        reasonRaw === 'expired' ? 'expired' : (reasonRaw === 'cancelled' || reasonRaw === 'canceled' ? 'cancelled' : 'unavailable')
      fallbackState.value = { kind: invReason === 'expired' ? 'expired' : (invReason === 'cancelled' ? 'cancelled' : 'unavailable') }
      emit('unavailable', parsed.payload)
      emitSessionInvalidatedOnce(invReason)
      break
    }
    case 'error': {
      clearLoadTimeout()
      const detailMessage = typeof parsed.payload.message === 'string' && parsed.payload.message.trim()
        ? parsed.payload.message.trim()
        : undefined
      fallbackState.value = { kind: 'error', detailMessage }
      emit('error', parsed.payload)
      break
    }
    case 'dismiss_requested': {
      if (props.mode === 'modal') {
        requestModalClose('escape')
      }
      break
    }
  }
}

function handleOpenHostedFallback() {
  if (!hasPayUrl.value) return
  emit('fallbackHosted', normalizedPayUrl.value)
}

function handleChangeMethod() {
  if (props.mode === 'modal') {
    syncDialogOpenState(false)
  }
  emit('changeMethod')
}

watch(
  () => [props.clientSecret, props.embedOrigin, props.selectedMethod, props.mode, props.open] as const,
  ([nextSecret, , nextMethod], prev) => {
    const prevSecret = prev?.[0] ?? ''
    const prevMethod = prev?.[2] ?? ''
    if (nextSecret !== prevSecret || nextMethod !== prevMethod) {
      paidEmitted.value = false
      invalidatedEmitted.value = false
      pretriggeredKey = ''
      frameHeight.value = 340
    }
    if (props.mode === 'modal') {
      void nextTick(() => {
        syncDialogOpenState(props.open)
      })
    }
    void rebuildIframeUrl(false)
  },
  { immediate: true },
)

watch(currentThemeTokens, (nextTheme) => {
  if (ready.value) {
    postCommandToIframe('set_theme', nextTheme as Record<string, unknown>)
  }
})

watch(locale, (nextLocale) => {
  if (ready.value) {
    postCommandToIframe('set_locale', { locale: normalizeMoinLocale(nextLocale, 'en') })
  } else if (shouldMountIframe.value && !fallbackState.value && !pretriggering.value) {
    void rebuildIframeUrl(true)
  }
})

watch(dialogEl, (nextDialog) => {
  cleanupDialogListeners?.()
  cleanupDialogListeners = null
  if (nextDialog) {
    cleanupDialogListeners = bindDialogEvents(nextDialog)
    if (props.mode === 'modal' && props.open) {
      syncDialogOpenState(true)
    }
  }
})

onMounted(() => {
  if (typeof window !== 'undefined') {
    window.addEventListener('message', handleMessage)
    if (typeof window.matchMedia === 'function') {
      const mql = window.matchMedia('(max-width: 768px)')
      isMobileViewport.value = mql.matches
      const onViewportChange = (ev: MediaQueryListEvent) => {
        isMobileViewport.value = ev.matches
      }
      if (typeof mql.addEventListener === 'function') {
        mql.addEventListener('change', onViewportChange)
        cleanupViewportListener = () => mql.removeEventListener('change', onViewportChange)
      } else if (typeof mql.addListener === 'function') {
        mql.addListener(onViewportChange)
        cleanupViewportListener = () => mql.removeListener(onViewportChange)
      }
    }
  }
})

onUnmounted(() => {
  abortPendingPretrigger()
  clearLoadTimeout()
  if (copyGuideTimer !== null && typeof window !== 'undefined') {
    window.clearTimeout(copyGuideTimer)
    copyGuideTimer = null
  }
  cleanupDialogListeners?.()
  cleanupDialogListeners = null
  cleanupViewportListener?.()
  cleanupViewportListener = null
  if (typeof window !== 'undefined') {
    window.removeEventListener('message', handleMessage)
  }
  syncDialogOpenState(false)
})

defineExpose({
  refresh,
  setTheme,
  setLocale,
  retryLoad,
})
</script>

<style scoped>
/* 原生 <dialog> 顶层模态容器（遵循 Modern Web Guidance：自身永不滚动，子栏独立滚动根治顶部截断） */
dialog.nt-moin-dialog {
  width: min(480px, calc(100vw - 32px));
  max-width: 100%;
  max-height: calc(100dvh - 32px);
  margin: auto;
  padding: 0;
  border: 0;
  border-radius: 18px;
  background: transparent;
  color: var(--ui-text-primary, #0f1714);
  text-align: left;
  overflow: hidden;
}

dialog.nt-moin-dialog.is-split {
  width: min(840px, calc(100vw - 32px));
}

dialog.nt-moin-dialog[open] {
  display: flex;
}

dialog.nt-moin-dialog:modal {
  overscroll-behavior: contain;
}

dialog.nt-moin-dialog::backdrop {
  background: rgba(7, 12, 10, 0.62);
  backdrop-filter: blur(4px);
  overflow: hidden;
  overscroll-behavior: contain;
}

.nt-moin-dialog-card {
  width: 100%;
  max-height: 100%;
  display: flex;
  flex-direction: column;
  overflow: hidden;
  border: 1px solid var(--nt-offer-shell-border, rgba(15, 23, 20, 0.12));
  border-radius: 18px;
  background: var(--ui-bg-elevated, #ffffff);
  box-shadow: 0 24px 64px -18px rgba(7, 12, 10, 0.36);
}

.nt-moin-dialog-card:focus {
  outline: none;
}

.nt-moin-dialog-card.is-split {
  display: grid;
  grid-template-columns: 300px minmax(0, 1fr);
  min-height: 0;
}

:global(.dark) .nt-moin-dialog-card {
  border-color: var(--nt-offer-shell-border, rgba(148, 179, 165, 0.18));
  background: var(--ui-bg-elevated, #0e1218);
  color: var(--ui-text-primary, #e8edf3);
}

/* 桌面端游客态 300px 左栏 */
.nt-moin-sidebar {
  display: flex;
  flex-direction: column;
  gap: 14px;
  min-width: 0;
  min-height: 0;
  padding: 20px 18px 16px;
  border-right: 1px solid var(--nt-offer-divider, rgba(15, 23, 20, 0.08));
  background: var(--nt-offer-note-bg, #f4f7f5);
  overflow-y: auto;
  overscroll-behavior: contain;
}

:global(.dark) .nt-moin-sidebar {
  border-right-color: var(--nt-offer-divider, rgba(148, 179, 165, 0.12));
  background: #11161d;
}

.nt-moin-sidebar-head {
  display: grid;
  gap: 10px;
}

.nt-moin-sidebar-status {
  display: flex;
  align-items: center;
}

.nt-moin-sidebar-banner {
  min-width: 0;
}

.nt-moin-origin-note {
  margin: 0;
  font-size: 12px;
  line-height: 1.45;
  color: var(--ui-text-muted, #667770);
  font-variant-numeric: tabular-nums;
}

:global(.dark) .nt-moin-origin-note {
  color: var(--ui-text-muted, #94a3b8);
}

.nt-moin-sidebar-footer {
  margin-top: auto;
  padding-top: 12px;
  border-top: 1px solid var(--nt-offer-divider, rgba(15, 23, 20, 0.08));
  display: grid;
  gap: 8px;
  justify-items: start;
  font-size: 11px;
}

:global(.dark) .nt-moin-sidebar-footer {
  border-top-color: var(--nt-offer-divider, rgba(148, 179, 165, 0.12));
}

/* 桌面端游客态右栏（~540px 纯白/暗色收银台舞台） */
.nt-moin-main {
  display: flex;
  flex-direction: column;
  min-width: 0;
  min-height: 0;
  overflow: hidden;
  background: var(--ui-bg-elevated, #ffffff);
}

:global(.dark) .nt-moin-main {
  background: var(--ui-bg-elevated, #0e1218);
}

.nt-moin-main-topbar {
  flex: none;
  display: flex;
  align-items: center;
  justify-content: flex-end;
  padding: 12px 14px 4px;
}

.nt-moin-main-scroll {
  flex: 1 1 auto;
  min-height: 0;
  overflow-y: auto;
  overscroll-behavior: contain;
  padding: 0 22px 20px;
}

.nt-moin-stage-wrap {
  width: 100%;
  max-width: 480px;
  margin: 0 auto;
}

/* 单栏固定顶栏（flex: none 永不随内容滚动裁切） */
.nt-moin-dialog-head {
  flex: none;
  display: flex;
  flex-direction: column;
  padding: 10px 16px;
  border-bottom: 1px solid var(--nt-offer-divider, rgba(15, 23, 20, 0.08));
}

:global(.dark) .nt-moin-dialog-head {
  border-bottom-color: var(--nt-offer-divider, rgba(148, 179, 165, 0.12));
}

.nt-moin-dialog-head-top {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
}

.nt-moin-dialog-heading {
  display: flex;
  align-items: center;
  gap: 10px;
  min-width: 0;
}

.nt-moin-dialog-title {
  margin: 0;
  font-size: 14.5px;
  font-weight: 650;
  line-height: 1.3;
  color: var(--ui-text-primary, #0f1714);
}

:global(.dark) .nt-moin-dialog-title {
  color: var(--ui-text-primary, #e8edf3);
}

.nt-moin-dialog-sub {
  display: flex;
  align-items: baseline;
  flex-wrap: wrap;
  gap: 2px 6px;
  margin: 2px 0 0;
  font-size: 11.5px;
  color: var(--ui-text-muted, #667770);
  font-variant-numeric: tabular-nums;
}

.nt-moin-dialog-order-no {
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.nt-moin-dialog-origin-inline {
  font-size: 11.5px;
  color: var(--ui-text-muted, #667770);
  opacity: 0.92;
  white-space: nowrap;
}

.nt-moin-dialog-origin-inline.has-order-no::before {
  content: '·';
  margin-right: 6px;
}

:global(.dark) .nt-moin-dialog-sub,
:global(.dark) .nt-moin-dialog-origin-inline {
  color: var(--ui-text-muted, #94a3b8);
}

.nt-moin-dialog-head-actions {
  display: inline-flex;
  align-items: center;
  gap: 8px;
  flex: none;
}

.nt-moin-lock-badge {
  display: inline-grid;
  place-items: center;
  width: 32px;
  height: 32px;
  flex: none;
  border-radius: 10px;
  background: var(--ui-accent-soft, rgba(5, 150, 105, 0.12));
  color: var(--ui-accent, #059669);
}

.nt-moin-lock-badge--sm {
  width: 24px;
  height: 24px;
  border-radius: 7px;
}

:global(.dark) .nt-moin-lock-badge {
  background: var(--ui-accent-soft, rgba(16, 185, 129, 0.15));
  color: var(--ui-accent, #10b981);
}

.nt-moin-close-btn {
  display: inline-grid;
  place-items: center;
  width: 32px;
  height: 32px;
  border: 1px solid var(--ui-border, rgba(15, 23, 20, 0.12));
  border-radius: 10px;
  background: transparent;
  color: var(--ui-text-secondary, #43524c);
  cursor: pointer;
}

.nt-moin-close-btn:hover {
  background: var(--ui-bg-soft, #eef2f0);
  color: var(--ui-text-primary, #0f1714);
}

:global(.dark) .nt-moin-close-btn {
  border-color: var(--ui-border, rgba(148, 163, 184, 0.2));
  color: var(--ui-text-secondary, #b4bfcc);
}

:global(.dark) .nt-moin-close-btn:hover {
  background: var(--ui-bg-soft, #141a22);
  color: var(--ui-text-primary, #e8edf3);
}

.nt-moin-close-btn:focus-visible {
  outline: 2px solid var(--ui-accent, #059669);
  outline-offset: 2px;
}

.nt-moin-mobile-banner {
  flex: none;
}

.nt-moin-slot-banner--inline {
  padding: 0 0 12px;
}

.nt-moin-body {
  flex: 1 1 auto;
  min-height: 0;
  overflow-y: auto;
  overscroll-behavior: contain;
  padding: 12px 18px 14px;
}

/* Inline 外壳（贴合 moin.cash v1.1.0 无框模式，去除冗余结算金额） */
.nt-moin-inline {
  display: flex;
  flex-direction: column;
  gap: 10px;
  width: 100%;
  min-width: 0;
  padding: 14px 16px;
  border: 1px solid var(--nt-offer-shell-border, rgba(15, 23, 20, 0.1));
  border-radius: 16px;
  background: var(--ui-bg-elevated, #ffffff);
  text-align: left;
}

:global(.dark) .nt-moin-inline {
  border-color: var(--nt-offer-shell-border, rgba(148, 179, 165, 0.16));
  background: var(--ui-bg-elevated, #0e1218);
}

.nt-moin-inline-bar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  flex-wrap: wrap;
  gap: 8px;
  padding-bottom: 10px;
  border-bottom: 1px solid var(--nt-offer-divider, rgba(15, 23, 20, 0.08));
}

:global(.dark) .nt-moin-inline-bar {
  border-bottom-color: var(--nt-offer-divider, rgba(148, 179, 165, 0.12));
}

.nt-moin-inline-title-group {
  display: inline-flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 6px 8px;
  min-width: 0;
}

.nt-moin-inline-label {
  font-size: 13.5px;
  font-weight: 620;
  color: var(--ui-text-primary, #0f1714);
}

:global(.dark) .nt-moin-inline-label {
  color: var(--ui-text-primary, #e8edf3);
}

.nt-moin-inline-origin-amount {
  font-size: 12px;
  font-weight: 450;
  color: var(--ui-text-muted, #667770);
  font-variant-numeric: tabular-nums;
  opacity: 0.9;
}

:global(.dark) .nt-moin-inline-origin-amount {
  color: var(--ui-text-muted, #94a3b8);
}

/* 状态胶囊 */
.nt-moin-status-pill {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  padding: 4px 10px;
  border-radius: 999px;
  font-size: 11.5px;
  font-weight: 600;
  line-height: 1.2;
  white-space: nowrap;
}

.nt-moin-status-pill.is-neutral {
  background: rgba(15, 23, 20, 0.06);
  color: var(--ui-text-secondary, #43524c);
}

:global(.dark) .nt-moin-status-pill.is-neutral {
  background: rgba(148, 163, 184, 0.14);
  color: #cbd5e1;
}

.nt-moin-status-pill.is-info {
  background: rgba(14, 165, 233, 0.12);
  color: #0369a1;
}

:global(.dark) .nt-moin-status-pill.is-info {
  background: rgba(56, 189, 248, 0.16);
  color: #7dd3fc;
}

.nt-moin-status-pill.is-success {
  background: rgba(5, 150, 105, 0.12);
  color: #047857;
}

:global(.dark) .nt-moin-status-pill.is-success {
  background: rgba(16, 185, 129, 0.16);
  color: #6ee7b7;
}

.nt-moin-status-pill.is-warn {
  background: rgba(217, 119, 6, 0.12);
  color: #b45309;
}

:global(.dark) .nt-moin-status-pill.is-warn {
  background: rgba(245, 158, 11, 0.16);
  color: #fcd34d;
}

/* 核对入账 Banner */
.nt-moin-verify-banner {
  display: flex;
  align-items: flex-start;
  gap: 10px;
  margin-bottom: 12px;
  padding: 12px 14px;
  border: 1px solid rgba(5, 150, 105, 0.3);
  border-radius: 12px;
  background: rgba(5, 150, 105, 0.09);
  color: #065f46;
}

:global(.dark) .nt-moin-verify-banner {
  border-color: rgba(16, 185, 129, 0.32);
  background: rgba(16, 185, 129, 0.12);
  color: #a7f3d0;
}

.nt-moin-verify-banner strong {
  display: block;
  font-size: 13px;
  font-weight: 650;
}

.nt-moin-verify-banner p {
  margin: 2px 0 0;
  font-size: 12px;
  line-height: 1.5;
  opacity: 0.92;
}

/* 外部跳转过渡态 */
.nt-moin-redirect-state {
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  text-align: center;
  gap: 8px;
  min-height: 240px;
  padding: 28px 20px;
  color: var(--ui-accent, #059669);
}

.nt-moin-redirect-state strong {
  font-size: 15px;
  font-weight: 650;
  color: var(--ui-text-primary, #0f1714);
}

.nt-moin-redirect-state p {
  margin: 0;
  max-width: 36ch;
  font-size: 12.5px;
  line-height: 1.55;
  color: var(--ui-text-secondary, #43524c);
}

:global(.dark) .nt-moin-redirect-state strong {
  color: #e8edf3;
}

:global(.dark) .nt-moin-redirect-state p {
  color: #b4bfcc;
}

/* iframe 舞台 + 骨架屏（去掉灰底圆角套娃外框，与弹窗面板无缝融边） */
.nt-moin-stage {
  position: relative;
  width: 100%;
  min-height: 240px;
  border-radius: 0;
  overflow: hidden;
  background: transparent;
}

:global(.dark) .nt-moin-stage {
  background: transparent;
}

.nt-moin-iframe {
  display: block;
  width: 100%;
  min-height: 240px;
  border: 0;
  background: transparent;
  overflow: hidden;
  opacity: 0;
  transition: height 140ms ease, opacity 180ms ease;
}

.nt-moin-iframe.is-ready {
  opacity: 1;
}

.nt-moin-skeleton {
  position: absolute;
  inset: 0;
  z-index: 2;
  display: flex;
  flex-direction: column;
  justify-content: center;
  gap: 14px;
  padding: 20px;
  background: var(--ui-bg-elevated, #ffffff);
}

:global(.dark) .nt-moin-skeleton {
  background: var(--ui-bg-elevated, #0e1218);
}

.nt-moin-skel-bar,
.nt-moin-skel-chip,
.nt-moin-skel-box {
  border-radius: 10px;
  background: linear-gradient(
    90deg,
    var(--nt-skeleton-base, #e4ebe7) 25%,
    var(--nt-skeleton-sheen, rgba(255, 255, 255, 0.72)) 50%,
    var(--nt-skeleton-base, #e4ebe7) 75%
  );
  background-size: 220% 100%;
  animation: nt-moin-shimmer 1.4s ease-in-out infinite;
}

:global(.dark) .nt-moin-skel-bar,
:global(.dark) .nt-moin-skel-chip,
:global(.dark) .nt-moin-skel-box {
  background: linear-gradient(90deg, #161f1c 25%, #202d28 50%, #161f1c 75%);
  background-size: 220% 100%;
}

.nt-moin-skel-bar--lg {
  height: 22px;
  width: 58%;
}

.nt-moin-skel-bar--sm {
  height: 14px;
  width: 42%;
}

.nt-moin-skel-row {
  display: grid;
  grid-template-columns: repeat(3, minmax(0, 1fr));
  gap: 8px;
}

.nt-moin-skel-chip {
  height: 36px;
}

.nt-moin-skel-box {
  height: 120px;
}

.nt-moin-skel-caption {
  display: inline-flex;
  align-items: center;
  gap: 7px;
  margin: 4px 0 0;
  font-size: 12.5px;
  color: var(--ui-text-muted, #667770);
}

:global(.dark) .nt-moin-skel-caption {
  color: #94a3b8;
}

/* 降级卡片 */
.nt-moin-fallback {
  display: flex;
  flex-direction: column;
  align-items: center;
  text-align: center;
  gap: 10px;
  padding: 28px 20px;
  border: 1px dashed var(--ui-border-strong, rgba(15, 23, 20, 0.2));
  border-radius: 14px;
  background: var(--nt-offer-note-bg, #f4f7f5);
}

:global(.dark) .nt-moin-fallback {
  border-color: rgba(148, 179, 165, 0.24);
  background: rgba(255, 255, 255, 0.03);
}

.nt-moin-fallback-icon {
  display: grid;
  place-items: center;
  width: 44px;
  height: 44px;
  border-radius: 50%;
  background: rgba(217, 119, 6, 0.14);
  color: #b45309;
}

.nt-moin-fallback-icon.is-info {
  background: rgba(5, 150, 105, 0.14);
  color: #059669;
}

:global(.dark) .nt-moin-fallback-icon {
  background: rgba(245, 158, 11, 0.16);
  color: #fcd34d;
}

:global(.dark) .nt-moin-fallback-icon.is-info {
  background: rgba(16, 185, 129, 0.16);
  color: #6ee7b7;
}

.nt-moin-fallback-title {
  margin: 0;
  font-size: 15.5px;
  font-weight: 650;
  color: var(--ui-text-primary, #0f1714);
}

:global(.dark) .nt-moin-fallback-title {
  color: #e8edf3;
}

.nt-moin-fallback-desc {
  margin: 0;
  max-width: 42ch;
  font-size: 13px;
  line-height: 1.6;
  color: var(--ui-text-secondary, #43524c);
}

:global(.dark) .nt-moin-fallback-desc {
  color: #b4bfcc;
}

.nt-moin-fallback-actions {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  justify-content: center;
  gap: 8px;
  margin-top: 6px;
}

.nt-moin-btn {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  gap: 6px;
  min-height: 38px;
  padding: 0 15px;
  border-radius: 999px;
  font-size: 13px;
  font-weight: 600;
  cursor: pointer;
}

.nt-moin-btn--primary {
  border: 1px solid #059669;
  background: #059669;
  color: #ffffff;
}

.nt-moin-btn--primary:hover {
  background: #047857;
}

:global(.dark) .nt-moin-btn--primary {
  border-color: #10b981;
  background: #10b981;
  color: #04110d;
}

:global(.dark) .nt-moin-btn--primary:hover {
  background: #34d399;
}

.nt-moin-btn--secondary {
  border: 1px solid var(--ui-border-strong, rgba(15, 23, 20, 0.18));
  background: var(--ui-bg-elevated, #ffffff);
  color: var(--ui-text-primary, #0f1714);
}

:global(.dark) .nt-moin-btn--secondary {
  border-color: rgba(148, 163, 184, 0.28);
  background: #141a22;
  color: #e8edf3;
}

.nt-moin-btn--ghost {
  border: 1px solid transparent;
  background: transparent;
  color: var(--ui-text-secondary, #43524c);
}

:global(.dark) .nt-moin-btn--ghost {
  color: #b4bfcc;
}

.nt-moin-btn--ghost:hover {
  color: var(--ui-text-primary, #0f1714);
}

:global(.dark) .nt-moin-btn--ghost:hover {
  color: #ffffff;
}

/* 底部极简栏（flex: none） */
.nt-moin-footer {
  flex: none;
  display: flex;
  align-items: center;
  justify-content: space-between;
  flex-wrap: wrap;
  gap: 5px 10px;
  padding: 9px 16px;
  border-top: 1px solid var(--nt-offer-divider, rgba(15, 23, 20, 0.08));
  background: var(--nt-offer-note-bg, #f4f7f5);
  font-size: 11px;
}

:global(.dark) .nt-moin-footer {
  border-top-color: var(--nt-offer-divider, rgba(148, 179, 165, 0.12));
  background: rgba(255, 255, 255, 0.025);
}

.nt-moin-footer--inline {
  padding: 10px 4px 0;
  background: transparent;
}

:global(.dark) .nt-moin-footer--inline {
  background: transparent;
}

.nt-moin-footer-secure {
  display: inline-flex;
  align-items: flex-start;
  gap: 5px;
  color: var(--ui-text-muted, #667770);
  line-height: 1.45;
}

.nt-moin-footer-secure svg {
  flex: none;
  margin-top: 1.5px;
}

:global(.dark) .nt-moin-footer-secure {
  color: #94a3b8;
}

.nt-moin-footer-links {
  display: inline-flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 12px;
}

.nt-moin-link-btn {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  padding: 0;
  border: 0;
  background: transparent;
  color: var(--ui-accent, #059669);
  font-size: 11.5px;
  font-weight: 600;
  cursor: pointer;
}

:global(.dark) .nt-moin-link-btn {
  color: var(--ui-accent, #10b981);
}

.nt-moin-link-btn:hover {
  text-decoration: underline;
}

.nt-moin-spin {
  animation: nt-moin-rotate 0.9s linear infinite;
}

@keyframes nt-moin-rotate {
  to { transform: rotate(360deg); }
}

@keyframes nt-moin-shimmer {
  0% { background-position: 200% 0; }
  100% { background-position: -200% 0; }
}

@media (max-width: 768px) {
  dialog.nt-moin-dialog,
  dialog.nt-moin-dialog.is-split {
    width: calc(100vw - 16px);
    max-height: calc(100dvh - 16px);
    border-radius: 16px;
  }

  .nt-moin-dialog-card,
  .nt-moin-dialog-card.is-split {
    display: flex;
    flex-direction: column;
    border-radius: 16px;
  }

  .nt-moin-dialog-head {
    min-height: 44px;
    padding: 8px 12px;
  }

  .nt-moin-dialog-title {
    font-size: 13.5px;
  }

  .nt-moin-dialog-origin-inline.has-order-no::before {
    content: none;
  }

  .nt-moin-lock-badge {
    width: 28px;
    height: 28px;
    border-radius: 8px;
  }

  .nt-moin-close-btn {
    width: 28px;
    height: 28px;
    border-radius: 8px;
  }

  .nt-moin-body {
    padding: 10px 12px 12px;
  }

  .nt-moin-footer {
    padding: 8px 12px;
  }
}

@media (prefers-reduced-motion: reduce) {
  .nt-moin-spin,
  .nt-moin-skel-bar,
  .nt-moin-skel-chip,
  .nt-moin-skel-box {
    animation: none !important;
  }

  .nt-moin-iframe {
    transition: none;
  }
}
</style>
