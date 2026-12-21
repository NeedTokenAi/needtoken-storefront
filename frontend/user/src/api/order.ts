import { userApi } from './client'
import type { CreatePaymentPayload } from './types'

type GuestAuthInput = {
    email?: string
    order_password?: string
    [key: string]: any
}

function encodeGuestAuthorization(email: string, orderPassword: string): string {
    const bytes = new TextEncoder().encode(`${email.trim().toLowerCase()}\n${orderPassword.trim()}`)
    let binary = ''
    for (const byte of bytes) {
        binary += String.fromCharCode(byte)
    }
    const token = btoa(binary)
        .replace(/\+/g, '-')
        .replace(/\//g, '_')
        .replace(/=+$/g, '')
    return `Guest ${token}`
}

function splitGuestAuth(input: GuestAuthInput = {}) {
    const { email = '', order_password = '', ...payload } = input
    return {
        payload,
        headers: {
            Authorization: encodeGuestAuthorization(String(email), String(order_password)),
        },
    }
}

function withGuestAuth(input: GuestAuthInput, options: Record<string, any> = {}) {
    const { payload, headers } = splitGuestAuth(input)
    return {
        payload,
        options: {
            ...options,
            headers: { ...(options.headers || {}), ...headers },
        },
    }
}

export const userOrderAPI = {
    preview: (data: any) => userApi.post('/orders/preview', data),
    getPaymentChannels: (data: any) => userApi.post('/order/payment-channels', data),
    create: (data: any) => userApi.post('/orders', data),
    createAndPay: (data: any) => userApi.post('/orders/create-and-pay', data),
    list: (params?: any) => userApi.get('/orders', { params }),
    stats: (params?: any) => userApi.get('/orders/stats', { params }),
    detail: (orderNo: string, options?: any) => userApi.get(`/orders/${encodeURIComponent(orderNo)}`, options),
    cancel: (orderNo: string) => userApi.post(`/orders/${encodeURIComponent(orderNo)}/cancel`),
    submitManualForm: (orderNo: string, manualFormData: Record<string, Record<string, any>>) =>
        userApi.post(`/orders/${encodeURIComponent(orderNo)}/manual-form`, { manual_form_data: manualFormData }, { silentBusinessError: true }),
    subscriptionAuthorization: (orderNo: string) => userApi.get(`/orders/${encodeURIComponent(orderNo)}/subscription-authorization`, { silentBusinessError: true }),
    openSubscriptionAuthorization: (orderNo: string, data: any) => userApi.post(`/orders/${encodeURIComponent(orderNo)}/subscription-authorization/session`, data, { silentBusinessError: true }),
    assetClaimStatus: (orderNo: string) => userApi.get(`/orders/${encodeURIComponent(orderNo)}/asset-claim`, { silentBusinessError: true }),
    revealAssetClaim: (orderNo: string) => userApi.post(`/orders/${encodeURIComponent(orderNo)}/asset-claim/reveal`, {}, { silentBusinessError: true }),
    afterSalesList: (orderNo: string) => userApi.get(`/orders/${encodeURIComponent(orderNo)}/after-sales`, { silentBusinessError: true }),
    afterSalesCreate: (orderNo: string, data: { category: string; summary: string; idempotency_key?: string }) =>
        userApi.post(`/orders/${encodeURIComponent(orderNo)}/after-sales`, data, { silentBusinessError: true }),
    afterSalesSupplement: (orderNo: string, ticketID: string, data: { message: string }) =>
        userApi.post(`/orders/${encodeURIComponent(orderNo)}/after-sales/${encodeURIComponent(ticketID)}/supplement`, data, { silentBusinessError: true }),
    downloadFulfillment: (orderNo: string) => userApi.get(`/orders/${encodeURIComponent(orderNo)}/fulfillment/download`, { blob: true }),
}

export const guestOrderAPI = {
    subscriptionAuthorization: (orderNo: string, auth: GuestAuthInput) => {
        const request = withGuestAuth(auth, { silentBusinessError: true })
        return userApi.get(`/guest/orders/${encodeURIComponent(orderNo)}/subscription-authorization`, request.options)
    },
    challengeSubscriptionAuthorization: (orderNo: string, auth: GuestAuthInput, operationID: string) => {
        const request = withGuestAuth(auth, { silentBusinessError: true })
        return userApi.post(`/guest/orders/${encodeURIComponent(orderNo)}/subscription-authorization/challenge`, { operation_id: operationID }, request.options)
    },
    openSubscriptionAuthorization: (orderNo: string, auth: GuestAuthInput, data: any) => {
        const request = withGuestAuth(auth, { silentBusinessError: true })
        return userApi.post(`/guest/orders/${encodeURIComponent(orderNo)}/subscription-authorization/session`, data, request.options)
    },
    assetClaimStatus: (orderNo: string, auth: GuestAuthInput) => {
        const request = withGuestAuth(auth, { silentBusinessError: true })
        return userApi.get(`/guest/orders/${encodeURIComponent(orderNo)}/asset-claim`, request.options)
    },
    revealAssetClaim: (orderNo: string, auth: GuestAuthInput) => {
        const request = withGuestAuth(auth, { silentBusinessError: true })
        return userApi.post(`/guest/orders/${encodeURIComponent(orderNo)}/asset-claim/reveal`, {}, request.options)
    },
    afterSalesList: (orderNo: string, auth: GuestAuthInput) => {
        const request = withGuestAuth(auth, { silentBusinessError: true })
        return userApi.get(`/guest/orders/${encodeURIComponent(orderNo)}/after-sales`, request.options)
    },
    afterSalesCreate: (orderNo: string, auth: GuestAuthInput, data: { category: string; summary: string; idempotency_key?: string }) => {
        const request = withGuestAuth(auth, { silentBusinessError: true })
        return userApi.post(`/guest/orders/${encodeURIComponent(orderNo)}/after-sales`, data, request.options)
    },
    afterSalesSupplement: (orderNo: string, auth: GuestAuthInput, ticketID: string, data: { message: string }) => {
        const request = withGuestAuth(auth, { silentBusinessError: true })
        return userApi.post(`/guest/orders/${encodeURIComponent(orderNo)}/after-sales/${encodeURIComponent(ticketID)}/supplement`, data, request.options)
    },
    preview: (data: any) => userApi.post('/guest/orders/preview', data),
    create: (data: any) => userApi.post('/guest/orders', data),
    createAndPay: (data: any) => userApi.post('/guest/orders/create-and-pay', data),
    list: (params: GuestAuthInput) => {
        const request = withGuestAuth(params)
        return userApi.get('/guest/orders', { ...request.options, params: request.payload })
    },
    detail: (orderNo: string, params: GuestAuthInput, options?: any) => {
        const request = withGuestAuth(params, options)
        return userApi.get(`/guest/orders/${encodeURIComponent(orderNo)}`, { ...request.options, params: request.payload })
    },
    submitManualForm: (orderNo: string, auth: GuestAuthInput, manualFormData: Record<string, Record<string, any>>) => {
        const request = withGuestAuth(auth, { silentBusinessError: true })
        return userApi.post(`/guest/orders/${encodeURIComponent(orderNo)}/manual-form`, { manual_form_data: manualFormData }, request.options)
    },
    downloadFulfillment: (orderNo: string, params: GuestAuthInput) => {
        const request = withGuestAuth(params, { blob: true })
        return userApi.get(`/guest/orders/${encodeURIComponent(orderNo)}/fulfillment/download`, { ...request.options, params: request.payload })
    },
    createPayment: (data: GuestAuthInput) => {
        const request = withGuestAuth(data)
        return userApi.post('/guest/payments', request.payload, request.options)
    },
    capturePayment: (id: number, data: GuestAuthInput) => {
        const request = withGuestAuth(data)
        return userApi.post(`/guest/payments/${id}/capture`, request.payload, request.options)
    },
    latestPayment: (params: GuestAuthInput) => {
        const request = withGuestAuth(params, { silentBusinessError: true })
        return userApi.get('/guest/payments/latest', { ...request.options, params: request.payload })
    },
}

export const paymentAPI = {
    create: (data: CreatePaymentPayload) => userApi.post('/payments', data),
    capture: (id: number) => userApi.post(`/payments/${id}/capture`),
    latest: (params: any) => userApi.get('/payments/latest', { params, silentBusinessError: true }),
}
