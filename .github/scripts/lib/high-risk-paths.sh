#!/usr/bin/env bash
# 判定上游同步 PR 改动路径是否命中高危路径（fail-closed）。
# 命中任意高危路径时禁止自动合并，必须人工审阅后再用 Merge Commit 合并。

is_high_risk_path() {
  local path=$1
  case "$path" in
    # CI / 工作流 / 供应链与规则文件
    .github/*)
      return 0
      ;;
    # 容器 / Cloudflare 部署边界 / 发布与示例配置
    cloudflare/* | Dockerfile | Dockerfile.* | */Dockerfile | */Dockerfile.* | \
      docker-compose*.yml | compose*.yml | .goreleaser*.yaml | config.yml.example)
      return 0
      ;;
    # 任意 SQL 脚本 / 迁移
    *.sql | */migrations/* | migrations/*)
      return 0
      ;;
    # 数据库模型、存储层、鉴权、资金/订单/钱包/上游契约与装配
    internal/models/* | internal/database/* | internal/authz/* | \
      internal/modules/payment/* | internal/modules/wallet/* | internal/modules/order/* | \
      internal/modules/upstreamapi/* | internal/upstream/* | \
      internal/bootstrap/* | internal/workflows/* | */gormstore/*)
      return 0
      ;;
    # NeedToken 二开保护区
    internal/constants/constants.go | internal/app/bootstrap.go | internal/app/paid_fulfillment_service.go | internal/app/queue_fallback_service.go | internal/app/radar_notify_service.go | \
      internal/shared/fulfillmentterms/* | internal/shared/asyncfallback/* | \
      internal/modules/procurement/application/* | internal/modules/procurement/contract/* | \
      internal/modules/procurement/domain/* | internal/modules/procurement/infrastructure/orderreader/reader.go | \
      internal/modules/procurement/infrastructure/paymentguard/* | internal/modules/procurement/infrastructure/queueadapter/enqueuer.go | \
      internal/modules/procurement/infrastructure/upstreamgateway/gateway.go | \
      internal/modules/catalog/product/manualform/* | \
      internal/modules/catalog/product/domain/pricing.go | \
      internal/modules/catalog/product/domain/product.go | \
      internal/modules/notification/infrastructure/asyncqueue/dispatch.go | \
      frontend/user/src/composables/usePayment.ts | \
      frontend/user/src/i18n/locales/en-US.json | \
      frontend/user/src/i18n/locales/zh-CN.json | \
      frontend/user/src/i18n/locales/zh-TW.json | \
      frontend/user/tests/geminiCloudLogin.test.ts | \
      frontend/user/tests/moinCashEmbed.test.ts | \
      frontend/user/tests/needtokenAuthConsent.test.ts | \
      frontend/user/tests/needtokenFooterLegal.test.ts | \
      frontend/user/tests/needtokenLegalDefaults.test.ts | \
      frontend/user/tests/offerPaymentCatalog.test.ts | \
      frontend/user/tests/paymentDevice.test.ts | \
      frontend/user/tests/postPayManualForm.test.ts | \
      frontend/user/tests/regionDiscounts.test.ts | \
      frontend/user/tests/subscriptionAuthorization.test.ts | \
      internal/app/container/services_integration.go | \
      internal/architecture/catalog_module_structure_test.go | \
      internal/modules/catalog/mapping/application/bind.go | \
      internal/modules/catalog/mapping/application/bind_test.go | \
      internal/modules/catalog/mapping/application/import.go | \
      internal/modules/catalog/mapping/application/service.go | \
      internal/modules/catalog/mapping/application/service_test.go | \
      internal/modules/catalog/mapping/application/sync.go | \
      internal/modules/catalog/mapping/application/sync_test.go | \
      internal/modules/catalog/mapping/contract/errors.go | \
      internal/modules/catalog/mapping/contract/ports.go | \
      internal/modules/catalog/mapping/contract/repository.go | \
      internal/modules/catalog/mapping/domain/mapping.go | \
      internal/modules/catalog/mapping/integrationtest/admin_http_test.go | \
      internal/modules/catalog/product/transport/http/public_view.go | \
      internal/app/container/bootstrap.go | internal/app/container/bootstrap_test.go | \
      internal/app/container/container.go | internal/app/container/repositories.go | internal/app/container/services_application.go | internal/app/container/services_wiring.go | \
      internal/modules/diagnostics/* | internal/modules/radarsubscription/* | \
      internal/modules/notification/infrastructure/smtp/radar_reset_template.go | \
      internal/modules/opsbridge/* | internal/modules/apipublic/* | internal/modules/usersession/* | \
      internal/modules/redemption/* | internal/config/config.go | internal/modules/settings/schema/security/captcha.go | \
      internal/modules/identity/user/domain/* | internal/modules/identity/userauth/* | \
      internal/modules/identity/telegramauth/application/service.go | \
      internal/modules/captcha/application/service.go | \
      internal/web/handler.go | \
      internal/modules/identity/user/contract/* | \
      internal/modules/giftcard/application/* | internal/modules/giftcard/contract/* | \
      internal/modules/giftcard/transport/http/* | \
      internal/app/httpserver/router.go | internal/app/httpserver/routes_storefront.go | internal/app/httpserver/routes_channel.go | internal/app/httpserver/middleware/* | \
      frontend/user/src/templates/needtoken/* | frontend/user/src/templates/registry.ts | frontend/user/index.html | frontend/user/src/App.vue | \
      frontend/user/public/dj.svg | frontend/user/src/main.ts | \
      frontend/user/src/stores/app.ts | frontend/user/src/utils/storefrontStartup.ts | \
      frontend/user/src/router/index.ts | frontend/user/src/api/order.ts | frontend/user/src/api/auth.ts | frontend/user/src/api/user.ts | \
      frontend/user/src/api/radar.ts | frontend/user/src/api/wallet.ts | frontend/user/src/api/redemption.ts | frontend/user/src/api/types.ts | frontend/user/src/api/index.ts | \
      frontend/user/src/style.css | frontend/user/src/components/ui/select/SelectContent.vue | \
      frontend/user/src/components/checkout/CheckoutManualForm.vue | \
      frontend/user/src/components/order/GeminiCloudLoginModal.vue | \
      frontend/user/src/components/order/PostPayManualFormPanel.vue | \
      frontend/user/src/utils/postPayManualForm.ts | \
      frontend/user/src/views/Checkout.vue | \
      frontend/user/src/composables/useCheckout.ts | \
      frontend/user/src/composables/useProductDetail.ts | \
      frontend/user/src/composables/useCart.ts | \
      frontend/user/src/stores/cart.ts | \
      frontend/user/src/utils/cartStock.ts | \
      frontend/user/src/utils/publicStock.ts | \
      frontend/user/src/components/ProductQuickBuy.vue | \
      frontend/user/src/stores/userAuth.ts | frontend/user/src/stores/userProfile.ts | \
      frontend/user/src/composables/usePersonalCenter.ts | \
      frontend/user/src/composables/useLegal.ts | \
      frontend/user/src/views/Legal.vue | \
      frontend/user/src/templates/vault/Legal.vue | \
      frontend/user/src/templates/atelier/Legal.vue | \
      frontend/user/src/composables/useForgot.ts | frontend/user/src/composables/useNotFound.ts | \
      frontend/user/src/components/Navbar.vue | frontend/user/src/components/Footer.vue | \
      frontend/user/src/components/reseller-console/ResellerConsoleTopbar.vue | \
      frontend/user/src/templates/vault/layout/VaultLayout.vue | \
      frontend/user/src/components/AssetVaultClaimPanel.vue | \
      frontend/user/src/components/SubscriptionAuthorizationPanel.vue | \
      frontend/user/src/components/OrderAfterSalesPanel.vue | \
      frontend/user/src/components/GatewayPlaygroundPanel.vue | \
      frontend/user/src/utils/subscriptionAuthorization.ts | \
      frontend/user/src/utils/playgroundRequest.ts | \
      frontend/user/src/composables/useOrderDetail.ts | \
      frontend/user/src/composables/useGuestOrderDetail.ts | \
      frontend/user/src/composables/useOrderDisplayHelpers.ts | \
      frontend/user/src/views/OrderDetail.vue | frontend/user/src/views/GuestOrderDetail.vue | \
      frontend/user/src/views/Payment.vue | frontend/user/src/utils/guestOrderAuth.ts | \
      frontend/user/src/components/GuestAutoPasswordBanner.vue | \
      frontend/user/src/components/payment/PaymentAmountBreakdown.vue | \
      frontend/user/src/templates/vault/OrderDetail.vue | frontend/user/src/templates/vault/GuestOrderDetail.vue | \
      frontend/user/src/templates/vault/Payment.vue | frontend/user/src/templates/vault/Checkout.vue | \
      frontend/user/src/templates/vault/components/VaultOrderBody.vue | frontend/user/src/templates/vault/components/VaultOrderItem.vue | \
      frontend/user/src/templates/atelier/OrderDetail.vue | frontend/user/src/templates/atelier/GuestOrderDetail.vue | \
      frontend/user/src/templates/atelier/Payment.vue | frontend/user/src/templates/atelier/Checkout.vue | \
      frontend/user/src/templates/atelier/components/AtelierOrderBody.vue | \
      frontend/user/src/views/PersonalCenter.vue | frontend/user/src/views/personal/GiftCardPanel.vue | \
      frontend/user/src/views/personal/WalletPanel.vue | \
      frontend/user/src/views/RechargeOrderDetail.vue | \
      frontend/user/src/templates/vault/RechargeOrderDetail.vue | \
      frontend/user/src/templates/atelier/RechargeOrderDetail.vue | \
      frontend/user/src/composables/useRechargeOrderDetail.ts | \
      frontend/user/src/utils/paymentResumePolicy.ts | \
      frontend/user/src/utils/paymentDevice.ts | \
      frontend/user/src/components/payment/PaymentChannelSelector.vue | \
      frontend/user/src/utils/theme.ts | frontend/user/src/utils/themeState.ts | \
      frontend/user/src/utils/chunkRecovery.ts | frontend/admin/src/utils/chunkRecovery.ts | \
      frontend/admin/src/api/admin.ts | frontend/admin/src/views/admin/components/OrderDetailDialog.vue | \
      frontend/user/src/components/captcha/TurnstileCaptcha.vue | \
      frontend/admin/src/components/captcha/TurnstileCaptcha.vue | \
      frontend/admin/src/views/Login.vue | \
      frontend/user/src/composables/useLogin.ts | frontend/user/src/composables/useRegister.ts | \
      frontend/user/src/composables/useFormValidation.ts | \
      frontend/user/src/views/auth/Login.vue | frontend/user/src/templates/vault/auth/Login.vue | frontend/user/src/templates/atelier/auth/Login.vue | \
      frontend/user/src/types/telegram-webapp.d.ts | \
      internal/modules/affiliate/transport/http/handler.go | \
      internal/modules/settings/contract/wallet_recharge_bonus.go | \
      internal/modules/settings/application/general.go | \
      internal/modules/settings/application/site_normalize.go | \
      internal/modules/settings/transport/http/admin_handler.go | \
      internal/modules/settings/transport/http/public/handler.go | \
      frontend/user/public/payment/* | \
      frontend/user/src/views/personal/SecurityPanel.vue | \
      frontend/user/src/components/security/* | \
      frontend/user/src/views/personal/AffiliatePanel.vue | \
      frontend/user/src/utils/resellerConsole.ts | \
      frontend/user/src/views/reseller/* | \
      frontend/admin/src/views/admin/Wallet.vue | \
      frontend/admin/src/views/admin/Settings.vue | \
      frontend/admin/src/views/admin/components/SettingsNeedtokenTab.vue | \
      frontend/admin/src/utils/needtokenSettings.ts | \
      frontend/admin/src/utils/needtokenSettings.test.ts)
      return 0
      ;;
    *)
      return 1
      ;;
  esac
}

filter_high_risk_paths() {
  local line
  while IFS= read -r line; do
    [[ -n $line ]] || continue
    if is_high_risk_path "$line"; then
      printf '%s\n' "$line"
    fi
  done
}
