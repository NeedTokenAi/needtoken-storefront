// Re-export client instances and ApiResponse
export { api, userApi } from './client'
export type { ApiResponse } from './client'

// Re-export all types
export type {
    UserProfileData,
    PublicMemberLevel,
    UpdateUserProfilePayload,
    UserLoginLogItem,
    SendChangeEmailCodePayload,
    ChangeEmailPayload,
    ChangeUserPasswordPayload,
    TelegramAuthPayload,
    TelegramMiniAppAuthPayload,
    TelegramBindingData,
    GoogleCredentialPayload,
    GoogleBindingData,
    WalletAccountData,
    WalletTransactionData,
    WalletRechargePayload,
    WalletRechargeOrderData,
    WalletRechargeResult,
    GiftCardPreviewResult,
    GiftCardRedeemResult,
    AffiliateDashboardData,
    AffiliateCommissionData,
    AffiliateWithdrawData,
    AffiliateWithdrawApplyPayload,
    ResellerProfileSummaryData,
    ResellerManagementProfileData,
    ResellerDomainData,
    ResellerManagementSnapshotData,
    ResellerApplyPayload,
    ResellerCustomDomainPayload,
    ResellerLocalizedText,
    ResellerSiteConfigPayload,
    ResellerSiteConfigData,
    ResellerSiteConfigSnapshotData,
    ResellerBalanceData,
    ResellerLedgerData,
    ResellerWithdrawData,
    ResellerDashboardData,
    ResellerOrderListParams,
    ResellerOrderStatsParams,
    ResellerOrderData,
    ResellerOrderItemData,
    ResellerOrderDetailData,
    ResellerOrderStatsData,
    ResellerWithdrawApplyPayload,
    CreatePaymentPayload,
    PaymentCreateResult,
    ProductRegionDiscountMode,
    ProductRegionDiscountType,
    ProductRegionDiscountOption,
    ProductRegionDiscountsConfig,
    OrderItemRegionDiscountSnapshot,
    OrderItemSKUSnapshot,
    OrderPreviewItem,
    OrderPreview,
    OrderItem,
    OrderDetail,
    CreateOrderAndPayOrderSummary,
    CreateOrderAndPayResult,
    CaptchaPayload,
    UpdateUsernamePayload,
    UserDeviceItem,
    UserAccessEventItem,
    UserLoginNoticeItem,
    UserDevicesOverview,
    DecideLoginNoticePayload,
    UserSessionEvent,
} from './types'

// Re-export domain APIs
export { productAPI, postAPI, bannerAPI, categoryAPI, memberLevelAPI } from './product'
export { userAuthAPI, captchaAPI, configAPI } from './auth'
export { userProfileAPI } from './user'
export { userOrderAPI, guestOrderAPI, paymentAPI } from './order'
export { walletAPI, giftCardAPI } from './wallet'
export { affiliateAPI } from './affiliate'
export { resellerAPI } from './reseller'
export { apiCredentialAPI } from './credential'
export {
    redemptionAPI,
    previewRedemption,
    submitRedemption,
    lookupRedemptions,
    RedemptionApiError,
} from './redemption'
export type {
    RedemptionOrderKind,
    RedemptionVoucherStatus,
    RedemptionPreviewProduct,
    RedemptionPreviewSKU,
    RedemptionPreviewResult,
    RedemptionRedeemPayload,
    RedemptionRedeemResult,
    RedemptionLookupItem,
    RedemptionLookupSummary,
    RedemptionLookupResult,
} from './redemption'

// Default export for backward compatibility
export { default } from './client'
