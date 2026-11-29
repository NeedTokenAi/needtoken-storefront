import { userApi } from './client'
import type {
    UpdateUserProfilePayload,
    UpdateUsernamePayload,
    DecideLoginNoticePayload,
    SendChangeEmailCodePayload,
    ChangeEmailPayload,
    ChangeUserPasswordPayload,
    GoogleCredentialPayload,
    TelegramAuthPayload,
    TelegramMiniAppAuthPayload,
} from './types'
import { GOOGLE_REDIRECT_API_PATHS } from '../utils/googleRedirect'

export const userProfileAPI = {
    current: () => userApi.get('/me'),
    productPrices: () => userApi.get('/me/product-prices'),
    loginLogs: (params?: any) => userApi.get('/me/login-logs', { params }),
    updateProfile: (data: UpdateUserProfilePayload) => userApi.put('/me/profile', data),
    updateUsername: (data: UpdateUsernamePayload) => userApi.put('/me/username', data),
    getDevices: () => userApi.get('/me/devices', { silentBusinessError: true }),
    heartbeatDevice: (event?: string) =>
        userApi.post('/me/devices/heartbeat', { event: event || '' }, { silentBusinessError: true }),
    kickOtherDevices: () => userApi.post('/me/devices/kick-others', {}),
    kickDevice: (deviceId: string) =>
        userApi.post(`/me/devices/${encodeURIComponent(deviceId)}/kick`, {}),
    blockDevice: (deviceId: string, reason?: string) =>
        userApi.post(`/me/devices/${encodeURIComponent(deviceId)}/block`, { reason: reason || '' }),
    unblockDevice: (deviceId: string) =>
        userApi.post(`/me/devices/${encodeURIComponent(deviceId)}/unblock`, {}),
    decideLoginNotice: (noticeId: string, data: DecideLoginNoticePayload) =>
        userApi.post(`/me/login-notices/${encodeURIComponent(noticeId)}/decide`, data),
    sendChangeEmailCode: (data: SendChangeEmailCodePayload) => userApi.post('/me/email/send-verify-code', data),
    changeEmail: (data: ChangeEmailPayload) => userApi.post('/me/email/change', data),
    changePassword: (data: ChangeUserPasswordPayload) => userApi.put('/me/password', data),
    getTelegramBinding: () => userApi.get('/me/telegram'),
    bindTelegram: (data: TelegramAuthPayload) => userApi.post('/me/telegram/bind', data),
    bindTelegramMiniApp: (data: TelegramMiniAppAuthPayload) =>
        userApi.post('/me/telegram/miniapp/bind', data),
    telegramOidcBindStart: () => userApi.get('/me/telegram/oidc/start'),
    telegramOidcBindCallback: (data: { code: string; state: string }) =>
        userApi.post('/me/telegram/oidc/callback', data),
    unbindTelegram: () => userApi.delete('/me/telegram/unbind'),
    getGoogleBinding: () => userApi.get('/me/google'),
    bindGoogle: (data: GoogleCredentialPayload) => userApi.post('/me/google/bind', data),
    googleRedirectBindIntent: () =>
        userApi.post(GOOGLE_REDIRECT_API_PATHS.bindIntent, {}, { credentials: 'include' }),
    googleRedirectBindExchange: () =>
        userApi.post(GOOGLE_REDIRECT_API_PATHS.bindExchange, {}, { credentials: 'include' }),
    unbindGoogle: () => userApi.delete('/me/google/unbind'),
}
