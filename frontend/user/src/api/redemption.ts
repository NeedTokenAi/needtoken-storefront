import i18n from '../i18n'
import type { CaptchaPayload } from './types'

export type RedemptionOrderKind = 'recharge' | 'asset' | 'api_plan' | 'card_secret' | 'manual' | string

export type RedemptionVoucherStatus =
    | 'unused'
    | 'locked'
    | 'redeemed'
    | 'voided'
    | 'expired'
    | 'invalid'
    | 'gift_card'
    | string

export type RedemptionLocalizedMap = Record<string, string>

export interface RedemptionPreviewProduct {
    id: number
    slug: string
    title?: RedemptionLocalizedMap
    category_slug?: string
    icon?: string
    fulfillment_kind?: RedemptionOrderKind
}

export interface RedemptionPreviewSKU {
    id: number
    sku_code?: string
    title?: RedemptionLocalizedMap
    price_amount?: string
    currency?: string
}

export interface RedemptionPreviewResult {
    status: RedemptionVoucherStatus
    code_masked: string
    product?: RedemptionPreviewProduct
    sku?: RedemptionPreviewSKU
    requires_login: boolean
    requires_authorization: boolean
    authorization_platform?: string
    expires_at?: string | null
    delivery_summary: string
    order_no_masked?: string
    can_resume_order: boolean
    resume_path?: string
}

export interface RedemptionRedeemPayload {
    code: string
    email?: string
    guest_password?: string
    idempotency_key: string
    captcha_payload?: CaptchaPayload
}

export interface RedemptionRedeemResult {
    order_no: string
    guest_email?: string
    guest_password?: string
    order_kind: RedemptionOrderKind
    requires_authorization: boolean
    authorization_platform?: string
    next_path: string
    idempotent: boolean
}

export interface RedemptionLookupItem {
    code_masked: string
    status: RedemptionVoucherStatus
    product_title?: RedemptionLocalizedMap
    sku_title?: RedemptionLocalizedMap
    order_no_masked?: string
    expires_at?: string | null
    redeemed_at?: string | null
}

export interface RedemptionLookupSummary {
    total: number
    unused: number
    redeemed: number
    voided: number
    expired: number
    invalid: number
    gift_card: number
}

export interface RedemptionLookupResult {
    items: RedemptionLookupItem[]
    summary: RedemptionLookupSummary
}

export interface RedemptionRequestOptions {
    signal?: AbortSignal
    fetchImpl?: typeof fetch
    baseUrl?: string
    token?: string | null
    locale?: string
}

export class RedemptionApiError extends Error {
    readonly statusCode: number
    readonly errorCode: string
    readonly requestId: string

    constructor(message: string, statusCode: number, errorCode = '', requestId = '') {
        super(message)
        this.name = 'RedemptionApiError'
        this.statusCode = statusCode
        this.errorCode = errorCode
        this.requestId = requestId
    }
}

interface RawRedemptionEnvelope<T> {
    status_code?: number
    msg?: string
    data?: T & {
        error_code?: string
        request_id?: string
    }
}

const API_BASE_URL = (import.meta as any)?.env?.VITE_API_BASE_URL || ''
const API_PREFIX = '/api/v1'

function readCurrentLocale(override?: string): string {
    if (override !== undefined) return override
    const globalLocale = (i18n?.global?.locale as any)?.value ?? (i18n?.global?.locale as any)
    return typeof globalLocale === 'string' ? globalLocale : ''
}

function readOptionalUserToken(override?: string | null): string {
    if (override !== undefined) return String(override || '').trim()
    if (typeof window === 'undefined') return ''
    try {
        return String(localStorage.getItem('user_token') || '').trim()
    } catch {
        return ''
    }
}

function translateFallback(key: string): string {
    try {
        return String(i18n.global.t(key))
    } catch {
        return key
    }
}

async function postRedemption<T>(
    endpoint: string,
    payload: Record<string, unknown>,
    options: RedemptionRequestOptions = {},
): Promise<T> {
    const fetchFn = options.fetchImpl ?? fetch
    const base = options.baseUrl !== undefined ? options.baseUrl : API_BASE_URL
    const url = `${base}${API_PREFIX}${endpoint}`

    const headers: Record<string, string> = {
        'Content-Type': 'application/json',
    }
    const locale = readCurrentLocale(options.locale)
    if (locale) {
        headers['X-Lang'] = locale
    }
    // 透传可选登录态 token，但公开核销接口绝不把 403 redemption_login_required 等业务码误判为强制登出。
    const token = readOptionalUserToken(options.token)
    if (token) {
        headers['Authorization'] = `Bearer ${token}`
    }

    const controller = options.signal ? null : new AbortController()
    const timer = controller ? setTimeout(() => controller.abort(), 60000) : null

    let response: Response
    try {
        response = await fetchFn(url, {
            method: 'POST',
            headers,
            body: JSON.stringify(payload),
            signal: options.signal ?? controller?.signal,
        })
    } catch (err: any) {
        if (err?.name === 'AbortError') {
            throw new RedemptionApiError(translateFallback('common.api.timeout'), 408, 'timeout')
        }
        throw new RedemptionApiError(translateFallback('common.api.networkError'), 0, 'network_error')
    } finally {
        if (timer) clearTimeout(timer)
    }

    let envelope: RawRedemptionEnvelope<T>
    try {
        envelope = (await response.json()) as RawRedemptionEnvelope<T>
    } catch {
        throw new RedemptionApiError(
            translateFallback(response.ok ? 'common.api.responseMissing' : 'common.api.requestFailed'),
            response.status || 500,
            'invalid_response',
        )
    }

    const bizCode = typeof envelope?.status_code === 'number' ? envelope.status_code : (response.ok ? 0 : response.status)
    if (!response.ok || bizCode !== 0) {
        const errorCode = typeof envelope?.data?.error_code === 'string' ? envelope.data.error_code : ''
        const requestId = typeof envelope?.data?.request_id === 'string' ? envelope.data.request_id : ''
        const message = String(envelope?.msg || '').trim() || translateFallback('common.api.requestFailed')
        throw new RedemptionApiError(message, bizCode || response.status || 400, errorCode, requestId)
    }

    if (envelope.data === undefined || envelope.data === null) {
        throw new RedemptionApiError(translateFallback('common.api.responseMissing'), 500, 'empty_data')
    }

    return envelope.data
}

export function previewRedemption(
    code: string,
    options?: RedemptionRequestOptions,
): Promise<RedemptionPreviewResult> {
    return postRedemption<RedemptionPreviewResult>('/public/redemptions/preview', { code }, options)
}

export function submitRedemption(
    payload: RedemptionRedeemPayload,
    options?: RedemptionRequestOptions,
): Promise<RedemptionRedeemResult> {
    return postRedemption<RedemptionRedeemResult>(
        '/public/redemptions/redeem',
        {
            code: payload.code,
            ...(payload.email ? { email: payload.email } : {}),
            ...(payload.guest_password ? { guest_password: payload.guest_password } : {}),
            idempotency_key: payload.idempotency_key,
            ...(payload.captcha_payload ? { captcha_payload: payload.captcha_payload } : {}),
        },
        options,
    )
}

export function lookupRedemptions(
    codes: string[],
    options?: RedemptionRequestOptions,
): Promise<RedemptionLookupResult> {
    return postRedemption<RedemptionLookupResult>('/public/redemptions/lookup', { codes }, options)
}

export const redemptionAPI = {
    preview: previewRedemption,
    redeem: submitRedemption,
    lookup: lookupRedemptions,
}
