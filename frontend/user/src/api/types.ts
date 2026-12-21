export interface UserProfileData {
    id: number
    email: string
    username?: string
    nickname: string
    email_verified_at?: string | null
    locale: string
    member_level_id?: number
    total_recharged?: number | string
    total_spent?: number | string
    email_change_mode?: 'bind_only' | 'change_with_old_and_new'
    password_change_mode?: 'set_without_old' | 'change_with_old'
}

export interface PublicMemberLevel {
    id: number
    name: Record<string, string>
    slug: string
    icon: string
    discount_rate: number
    recharge_threshold: number
    spend_threshold: number
    is_default: boolean
    sort_order: number
}

export interface UpdateUserProfilePayload {
    nickname?: string
    locale?: string
}

export interface UserLoginLogItem {
    id: number
    user_id: number
    email: string
    status: string
    fail_reason?: string
    client_ip?: string
    user_agent?: string
    login_source?: string
    created_at?: string
}

export interface SendChangeEmailCodePayload {
    kind: 'old' | 'new'
    new_email?: string
}

export interface ChangeEmailPayload {
    new_email: string
    old_code?: string
    new_code: string
}

export interface ChangeUserPasswordPayload {
    old_password?: string
    new_password: string
}

export interface TelegramAuthPayload {
    id: number
    first_name?: string
    last_name?: string
    username?: string
    photo_url?: string
    auth_date: number
    hash: string
}

export interface TelegramMiniAppAuthPayload {
    init_data: string
}

export interface GoogleCredentialPayload {
    credential: string
}

export interface TelegramBindingData {
    bound: boolean
    provider?: string
    provider_user_id?: string
    username?: string
    avatar_url?: string
    auth_at?: string | null
    updated_at?: string | null
    can_unbind?: boolean
}

export interface GoogleBindingData extends TelegramBindingData {
    email?: string
    display_name?: string
}

export interface WalletAccountData {
    balance: string
}

export interface WalletTransactionData {
    id: number
    type: string
    direction: string
    amount: string
    balance_after: string
    remark: string
    created_at: string
}

export interface WalletRechargePayload {
    amount: string
    channel_id: number
    currency?: string
    remark?: string
}

export interface WalletRechargeOrderData {
    id: number
    recharge_no: string
    amount: string
    payable_amount: string
    fee_amount: string
    refunded_amount: string
    currency: string
    status: string
    remark: string
    paid_at?: string
    created_at: string
}

export interface WalletRechargeResult {
    recharge?: WalletRechargeOrderData
    recharge_no?: string
    recharge_status?: string
    account?: WalletAccountData
    payment_id?: number
    provider_type?: string
    channel_type?: string
    interaction_mode?: string
    pay_url?: string
    qr_code?: string
    wallet_address?: string
    chain_amount?: string
    chain?: string
    token_id?: string
    expires_at?: string
    status?: string
}

export interface GiftCardData {
    id: number
    name: string
    code: string
    amount: string
    currency: string
    status: string
    redeemed_at?: string
}

export interface GiftCardPreviewResult {
    code: string
    name: string
    amount: string
    currency: string
    face_usd_cents?: number
    expires_at?: string | null
}

export interface GiftCardRedeemResult {
    gift_card: GiftCardData
    wallet: WalletAccountData
    transaction: WalletTransactionData
    wallet_delta: string
}

// 推广员对某个商品生效的返利比例（0 表示不参与返利）
export interface AffiliateProductRatesData {
    rate_percent: string
    skus: Array<{ sku_id: number; rate_percent: string }>
}

export interface AffiliateDashboardData {
    opened: boolean
    affiliate_code: string
    // 推广账号状态：disabled 时推广不再产生佣金（旧后端无此字段，视为 active）
    status?: string
    promotion_path: string
    click_count: number
    valid_order_count: number
    conversion_rate: number
    pending_commission: string
    available_commission: string
    withdrawn_commission: string
}

export interface AffiliateCommissionData {
    id: number
    order_no?: string
    commission_type: string
    commission_amount: string
    status: string
    confirm_at?: string
    available_at?: string
    created_at: string
}

export interface AffiliateWithdrawData {
    id: number
    amount: string
    channel: string
    account: string
    status: string
    reject_reason?: string
    created_at: string
}

export interface AffiliateWithdrawApplyPayload {
    amount: string
    channel: string
    account: string
}

export interface ResellerProfileSummaryData {
    id: number
    status: string
    settlement_status: string
    created_at: string
}

export interface ResellerManagementProfileData {
    id: number
    status: string
    apply_reason?: string
    reject_reason?: string
    default_markup_percent: string
    max_markup_percent: string
    settlement_status: string
    reviewed_at?: string
    created_at: string
    updated_at: string
}

export interface ResellerDomainData {
    id: number
    domain: string
    type: string
    verification_token?: string
    verification_status: string
    status: string
    is_primary: boolean
    verified_at?: string
    created_at: string
    updated_at: string
}

export interface ResellerManagementSnapshotData {
    opened: boolean
    can_apply: boolean
    profile?: ResellerManagementProfileData
    domains: ResellerDomainData[]
}

export interface ResellerApplyPayload {
    reason?: string
}

export interface ResellerCustomDomainPayload {
    domain: string
}

export interface ResellerLocalizedText {
    'zh-CN': string
    'zh-TW': string
    'en-US': string
}

export interface ResellerSiteConfigPayload {
    site_name: string
    logo?: string
    favicon?: string
    announcement?: {
        enabled: boolean
        type: string
        title: ResellerLocalizedText
        content: ResellerLocalizedText
    }
    support?: {
        telegram?: string
        whatsapp?: string
        email?: string
        support_url?: string
    }
    seo?: {
        title: ResellerLocalizedText
        keywords: ResellerLocalizedText
        description: ResellerLocalizedText
        default_og_image?: string
    }
    footer_links?: Array<{ name: ResellerLocalizedText; url: string }>
    nav_config?: {
        builtin: Record<string, boolean>
        custom_items: Array<{ name: ResellerLocalizedText; url: string }>
    }
}

export interface ResellerSiteConfigData extends ResellerSiteConfigPayload {
    id: number
    updated_at: string
}

export interface ResellerSiteConfigSnapshotData {
    opened: boolean
    can_edit: boolean
    config?: ResellerSiteConfigData
}

export type ResellerPricingMode = 'inherit' | 'markup_percent' | 'fixed_markup' | 'fixed_price'

export interface ResellerProductSettingData {
    id?: number
    product_id: number
    sku_id: number
    is_listed: boolean
    pricing_mode: ResellerPricingMode | string
    markup_percent: string
    fixed_markup_amount: string
    fixed_price_amount: string
    effective_price_amount?: string
    rule_source?: string
    sort_order: number
    updated_at?: string
}

export interface ResellerProductSettingSKUData {
    id: number
    sku_code: string
    spec_values: Record<string, unknown>
    base_price_amount: string
    is_active: boolean
    setting?: ResellerProductSettingData
    effective_price_amount?: string
}

export interface ResellerProductSettingProductData {
    id: number
    slug: string
    title: Record<string, string>
    price_amount: string
    is_active: boolean
}

export interface ResellerProductSettingDetailData {
    product: ResellerProductSettingProductData
    product_setting?: ResellerProductSettingData
    skus: ResellerProductSettingSKUData[]
}

export interface ResellerProductSettingPayloadItem {
    sku_id: number
    is_listed: boolean
    pricing_mode: ResellerPricingMode | string
    markup_percent: string
    fixed_markup_amount: string
    fixed_price_amount: string
    sort_order: number
}

export interface ResellerProductSettingUpdatePayload {
    settings: ResellerProductSettingPayloadItem[]
}

export interface ResellerProductSettingPreviewItem {
    sku_id: number
    is_listed: boolean
    base_price_amount: string
    effective_price_amount: string
    valid: boolean
    error_code?: string
}

export interface ResellerProductSettingPreviewData {
    items: ResellerProductSettingPreviewItem[]
}

export interface ResellerBalanceData {
    id: number
    currency: string
    status: string
    available_amount: string
    locked_amount: string
    negative_amount: string
    updated_at: string
}

export interface ResellerLedgerData {
    id: number
    order_id?: number
    type: string
    amount: string
    currency: string
    status: string
    available_at?: string
    withdraw_request_id?: number
    created_at: string
}

export interface ResellerWithdrawData {
    id: number
    amount: string
    currency: string
    channel: string
    account: string
    status: string
    reject_reason?: string
    processed_at?: string
    created_at: string
}

export interface ResellerDashboardData {
    opened: boolean
    profile?: ResellerProfileSummaryData
    balances?: ResellerBalanceData[]
    withdraw_enabled: boolean
    withdraw_disabled_reason?: string
}

export interface ResellerOrderListParams {
    page?: number
    page_size?: number
    status?: string
    order_no?: string
    created_from?: string
    created_to?: string
    paid_from?: string
    paid_to?: string
}

export type ResellerOrderStatsParams = ResellerOrderListParams

export interface ResellerOrderData {
    order_no: string
    status: string
    currency: string
    total_amount: string
    base_amount: string
    profit_amount: string
    profit_status: 'credited' | 'pending' | 'unavailable' | string
    domain: string
    buyer_label: string
    items_count: number
    created_at: string
    paid_at?: string | null
}

export interface ResellerOrderItemData {
    title: Record<string, string>
    sku_snapshot: Record<string, unknown>
    quantity: number
    unit_price: string
    total_price: string
    base_unit_amount?: string
    reseller_unit_amount?: string
    base_total_amount?: string
    reseller_total_amount?: string
    profit_amount?: string
}

export interface ResellerOrderDetailData extends ResellerOrderData {
    items: ResellerOrderItemData[]
}

export interface ResellerOrderStatsData {
    total: number
    by_status: Record<string, number>
    by_currency: Record<string, number>
}

export interface ResellerWithdrawApplyPayload {
    amount: string
    currency: string
    channel: string
    account: string
}

export interface PaymentChannelSupportedMethod {
    method: string
    category?: string
    display_name?: string
    symbol?: string | null
    network?: string | null
    min_amount?: string | null
    max_amount?: string | null
    currencies?: string[] | null
    requires_kyc?: boolean
}

export interface CreatePaymentPayload {
    order_no: string
    channel_id?: number
    payment_method?: string
    use_balance?: boolean
}

export interface PaymentCreateResult {
    order_paid?: boolean
    wallet_paid_amount?: string
    online_pay_amount?: string
    payable_amount?: string
    // currency 是 payable_amount 的实际币种；换汇渠道下与订单币种不同，
    // 展示 payable_amount 必须搭配这个字段，不能直接套用订单币种。
    currency?: string
    fee_amount?: string
    fee_policy?: string
    payment_id?: number
    order_no?: string
    channel_id?: number
    provider_type?: string
    channel_type?: string
    interaction_mode?: string
    pay_url?: string
    qr_code?: string
    wallet_address?: string
    chain_amount?: string
    chain?: string
    token_id?: string
    expires_at?: string
    client_secret?: string
    checkout_ui_mode?: string
    embed_origin?: string
    selected_method?: string
}

export type ProductRegionDiscountMode = 'optional' | 'required'
export type ProductRegionDiscountType = 'fixed'

export interface ProductRegionDiscountOption {
    region_code: string
    label: Record<string, string>
    discount_type: ProductRegionDiscountType | string
    discount_amount: string
    enabled: boolean
    sort_order: number
}

export interface ProductRegionDiscountsConfig {
    mode: ProductRegionDiscountMode | string
    default_region?: string
    allow_coupon_stack?: boolean
    options: ProductRegionDiscountOption[]
}

export interface OrderItemRegionDiscountSnapshot {
    region_code: string
    label?: Record<string, string>
    discount_amount?: string
}

export interface OrderItemSKUSnapshot {
    sku_id?: number
    sku_code?: string
    spec_values?: Record<string, unknown>
    image?: string
    region_discount?: OrderItemRegionDiscountSnapshot
    manual_form_submitted_at?: string
    [key: string]: unknown
}

export interface OrderPreviewItem {
    product_id: number
    sku_id: number
    title: Record<string, string>
    sku_snapshot?: OrderItemSKUSnapshot
    tags?: string[]
    original_unit_price: string
    unit_price: string
    quantity: number
    original_total_price: string
    total_price: string
    member_discount_amount: string
    coupon_discount_amount: string
    promotion_discount_amount: string
    wholesale_discount_amount: string
    region_code?: string
    region_discount_amount: string
    fulfillment_type: string
}

export interface OrderPreview {
    currency: string
    original_amount: string
    member_discount_amount: string
    discount_amount: string
    promotion_discount_amount: string
    wholesale_discount_amount: string
    region_discount_amount: string
    total_amount: string
    items: OrderPreviewItem[]
    [key: string]: unknown
}

export interface OrderItem {
    id?: number
    product_id?: number
    sku_id?: number
    title: Record<string, string>
    sku_snapshot?: OrderItemSKUSnapshot
    tags?: string[]
    original_unit_price?: string
    unit_price: string
    quantity: number
    original_total_price?: string
    total_price: string
    coupon_discount_amount?: string
    promotion_discount_amount?: string
    wholesale_discount_amount?: string
    member_discount_amount?: string
    region_code?: string
    region_discount_amount?: string
    fulfillment_type?: string
    manual_form_key?: string
    manual_form_schema_snapshot?: Record<string, unknown>
    manual_form_submission?: Record<string, unknown>
    [key: string]: unknown
}

export interface OrderDetail {
    id?: number
    order_no: string
    status: string
    currency: string
    original_amount: string
    discount_amount: string
    member_discount_amount?: string
    promotion_discount_amount?: string
    wholesale_discount_amount?: string
    region_discount_amount?: string
    total_amount: string
    wallet_paid_amount?: string
    online_paid_amount?: string
    refunded_amount?: string
    items?: OrderItem[]
    children?: OrderDetail[]
    [key: string]: unknown
}

export interface CreateOrderAndPayOrderSummary {
    order_no?: string
    currency?: string
    total_amount?: string
    region_discount_amount?: string
    [key: string]: any
}

export interface CreateOrderAndPayResult extends PaymentCreateResult {
    order?: CreateOrderAndPayOrderSummary
    payment_error?: string
}

export interface CaptchaPayload {
    captcha_id?: string
    captcha_code?: string
    turnstile_token?: string
}

export interface UpdateUsernamePayload {
    username: string
    current_password?: string
    totp_code?: string
}

export interface UserDeviceItem {
    device_id: string
    device_name: string
    online: boolean
    is_current: boolean
    is_blocked: boolean
    blocked_at?: string | null
    blocked_reason?: string
    last_ip: string
    last_location?: string
    last_event: string
    first_seen_at: string
    last_seen_at: string
    current_session_id?: string
    session_started_at?: string | null
    session_expires_at?: string | null
    allowed_minutes?: number
    current_online_seconds: number
    total_online_seconds: number
    active_session_count: number
}

export interface UserAccessEventItem {
    session_id: string
    device_id: string
    device_name: string
    client_ip: string
    location?: string
    login_source: string
    status: string
    last_event: string
    online_seconds: number
    created_at: string
    last_seen_at: string
    expires_at: string
}

export interface UserLoginNoticeItem {
    notice_id: string
    target_session_id: string
    target_device_id: string
    device_name: string
    client_ip: string
    location?: string
    status: string
    allowed_minutes?: number
    created_at: string
}

export interface UserDevicesOverview {
    current_ip: string
    current_device_id?: string
    online_count: number
    total_count: number
    blocked_count: number
    devices: UserDeviceItem[]
    recent_events: UserAccessEventItem[]
    pending_notices: UserLoginNoticeItem[]
}

export interface DecideLoginNoticePayload {
    action: 'allow' | 'reject' | 'block'
    duration_minutes?: number
}

export interface UserSessionEvent {
    type: 'login_notice' | 'session_revoked' | 'session_updated' | string
    session_id?: string
    device_id?: string
    reason?: string
    expires_at?: string | null
    notice?: UserLoginNoticeItem | null
}
