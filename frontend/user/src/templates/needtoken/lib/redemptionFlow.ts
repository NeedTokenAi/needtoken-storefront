import type {
  RedemptionPreviewResult,
  RedemptionRedeemResult,
} from '../../../api/redemption.ts'

export const MAX_REDEMPTION_LOOKUP_CODES = 10

export type RedemptionPreviewActionState =
  | 'ready'
  | 'login_required'
  | 'redeemed_resume'
  | 'redeemed_guest_lookup'
  | 'voided'
  | 'expired'
  | 'unavailable'

export type RedemptionStep3Mode = 'authorization' | 'asset' | 'redirect'

export interface ParsedLookupCodes {
  codes: string[]
  totalCount: number
  exceededLimit: boolean
}

/** 标准化单条卡密输入：去除所有空白字符并转为大写。 */
export function normalizeRedemptionCodeInput(raw: unknown): string {
  return String(raw ?? '').replace(/\s+/g, '').toUpperCase()
}

/** 识别双端余额礼品卡前缀（NTGC-），便于前端提供温和引导。 */
export function isBalanceGiftCardCode(code: string): boolean {
  const normalized = normalizeRedemptionCodeInput(code)
  return normalized.startsWith('NTGC-') || normalized.startsWith('NTGC')
}

/** 解析批量自助查卡输入（按换行、逗号或分号分隔），并校验 10 条上限。 */
export function parseLookupCodesInput(raw: string): ParsedLookupCodes {
  const tokens = String(raw ?? '')
    .split(/[\r\n,;]+/)
    .map(item => normalizeRedemptionCodeInput(item))
    .filter(Boolean)
  const totalCount = tokens.length
  return {
    codes: tokens.slice(0, MAX_REDEMPTION_LOOKUP_CODES),
    totalCount,
    exceededLimit: totalCount > MAX_REDEMPTION_LOOKUP_CODES,
  }
}

/** 校验游客核销邮箱格式。 */
export function isValidRedemptionEmail(email: string): boolean {
  return /^[^\s@]+@[^\s@]+\.[^\s@]+$/.test(String(email ?? '').trim())
}

/** 生成单次核销稳定的幂等键（防双击或网络抖动重复核销）。 */
export function createRedemptionIdempotencyKey(): string {
  if (typeof crypto !== 'undefined' && typeof crypto.randomUUID === 'function') {
    return `rdm_${crypto.randomUUID().replace(/-/g, '')}`
  }
  const rand = Math.random().toString(36).slice(2, 14)
  return `rdm_${Date.now().toString(36)}_${rand}`
}

/** 构造需登录核销时的回跳目标，登录成功后自动返回 /redeem 并带回卡密继续预检。 */
export function buildRedeemLoginRedirectTarget(code: string): { path: string; query: { redirect: string } } {
  const normalized = normalizeRedemptionCodeInput(code)
  const redirect = normalized
    ? `/redeem?code=${encodeURIComponent(normalized)}`
    : '/redeem'
  return {
    path: '/auth/login',
    query: { redirect },
  }
}

/** 根据预检响应与当前登录态计算界面交互状态。 */
export function resolvePreviewActionState(
  preview: Pick<RedemptionPreviewResult, 'status' | 'requires_login' | 'resume_path' | 'can_resume_order'> | null | undefined,
  isAuthenticated: boolean,
): RedemptionPreviewActionState {
  if (!preview) return 'unavailable'
  const status = String(preview.status || '').trim().toLowerCase()
  if (status === 'unused') {
    if (preview.requires_login && !isAuthenticated) {
      return 'login_required'
    }
    return 'ready'
  }
  if (status === 'redeemed') {
    if (preview.resume_path && String(preview.resume_path).trim().startsWith('/')) {
      return 'redeemed_resume'
    }
    return 'redeemed_guest_lookup'
  }
  if (status === 'voided') return 'voided'
  if (status === 'expired') return 'expired'
  return 'unavailable'
}

/** 将后端 delivery_summary 映射到三语说明 key。 */
export function resolveDeliverySummaryKey(summary: string | null | undefined): string {
  switch (String(summary || '').trim().toLowerCase()) {
    case 'recharge_authorization':
      return 'needtoken.redeem.delivery.recharge_authorization'
    case 'recharge_progress':
      return 'needtoken.redeem.delivery.recharge_progress'
    case 'asset_vault_claim':
      return 'needtoken.redeem.delivery.asset_vault_claim'
    case 'api_plan_grant':
      return 'needtoken.redeem.delivery.api_plan_grant'
    case 'auto_card_secret':
      return 'needtoken.redeem.delivery.auto_card_secret'
    default:
      return 'needtoken.redeem.delivery.manual_fulfillment'
  }
}

/** 计算核销成功后 Step 3 的呈现模式。 */
export function resolveRedemptionStep3Mode(
  result: Pick<RedemptionRedeemResult, 'requires_authorization' | 'order_kind'> | null | undefined,
): RedemptionStep3Mode {
  if (!result) return 'redirect'
  if (result.requires_authorization) return 'authorization'
  if (String(result.order_kind || '').trim().toLowerCase() === 'asset') return 'asset'
  return 'redirect'
}

/** 从核销结果中提取游客会话凭证（仅当同时包含邮箱与自动签发/自定义查询密码时写入 sessionStorage）。 */
export function extractGuestOrderAuthFromRedeem(
  result: Pick<RedemptionRedeemResult, 'guest_email' | 'guest_password'> | null | undefined,
): { email: string; order_password: string } | null {
  const email = String(result?.guest_email || '').trim()
  const password = String(result?.guest_password || '').trim()
  if (!email || !password) return null
  return { email, order_password: password }
}

/** 安全校验站内跳转路径（防止外部开放重定向）。 */
export function sanitizeRedemptionNextPath(path: string | null | undefined, fallback = '/guest/orders'): string {
  const trimmed = String(path || '').trim()
  if (trimmed.startsWith('/') && !trimmed.startsWith('//') && !trimmed.includes('\\')) {
    return trimmed
  }
  return fallback
}
