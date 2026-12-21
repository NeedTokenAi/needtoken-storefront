export interface PostPayManualFormField {
  key: string
  type: string
  required: boolean
  suggest_order_email?: boolean
  label?: Record<string, string>
  placeholder?: Record<string, string>
  regex?: string
  min?: number
  max?: number
  max_len?: number
  options: string[]
}

export interface PendingPostPayManualFormItem {
  formKey: string
  title: any
  fields: PostPayManualFormField[]
  childOrderNo?: string
}

export const MANUAL_FORM_COLLECT_TIMING_BEFORE = 'before_payment'
export const MANUAL_FORM_COLLECT_TIMING_AFTER = 'after_payment'

const SUPPORTED_FIELD_TYPES = new Set([
  'text',
  'textarea',
  'phone',
  'email',
  'number',
  'select',
  'radio',
  'checkbox',
])

const LOCKED_ORDER_STATUSES = new Set([
  'pending_payment',
  'canceled',
  'refunded',
  'partially_refunded',
  'delivered',
  'completed',
])

const EMAIL_PATTERN = /^[^\s@]+@[^\s@]+\.[^\s@]+$/
const PHONE_PATTERN = /^\+?[0-9\-()\s]{6,20}$/

export function getManualFormCollectTiming(schema: any): 'before_payment' | 'after_payment' {
  const raw = typeof schema?.collect_timing === 'string' ? schema.collect_timing.trim().toLowerCase() : ''
  return raw === MANUAL_FORM_COLLECT_TIMING_AFTER
    ? MANUAL_FORM_COLLECT_TIMING_AFTER
    : MANUAL_FORM_COLLECT_TIMING_BEFORE
}

export function isAfterPaymentManualFormSchema(schema: any): boolean {
  return getManualFormCollectTiming(schema) === MANUAL_FORM_COLLECT_TIMING_AFTER
}

export function normalizeManualFormFields(schema: any): PostPayManualFormField[] {
  const rawFields = Array.isArray(schema?.fields) ? schema.fields : []
  return rawFields
    .map((rawField: any) => {
      const key = String(rawField?.key || '').trim()
      const type = String(rawField?.type || '').trim()
      if (!key || !SUPPORTED_FIELD_TYPES.has(type)) {
        return null
      }
      const options = Array.isArray(rawField?.options)
        ? rawField.options.map((item: any) => String(item || '').trim()).filter(Boolean)
        : []
      const minValue = Number(rawField?.min)
      const maxValue = Number(rawField?.max)
      const maxLenValue = Number(rawField?.max_len)
      const suggestOrderEmail =
        typeof rawField?.suggest_order_email === 'boolean' ? rawField.suggest_order_email : undefined
      return {
        key,
        type,
        required: Boolean(rawField?.required),
        suggest_order_email: suggestOrderEmail,
        label: rawField?.label && typeof rawField.label === 'object' ? rawField.label : undefined,
        placeholder: rawField?.placeholder && typeof rawField.placeholder === 'object' ? rawField.placeholder : undefined,
        regex: String(rawField?.regex || '').trim() || undefined,
        min: Number.isFinite(minValue) ? minValue : undefined,
        max: Number.isFinite(maxValue) ? maxValue : undefined,
        max_len: Number.isFinite(maxLenValue) && maxLenValue > 0 ? Math.trunc(maxLenValue) : undefined,
        options: Array.from(new Set(options)),
      } as PostPayManualFormField
    })
    .filter(Boolean) as PostPayManualFormField[]
}

export function shouldSuggestOrderEmail(field: PostPayManualFormField): boolean {
  if (!field || field.type !== 'email') {
    return false
  }
  return field.suggest_order_email !== false
}

export function hasSubmittedManualFormMarker(item: any): boolean {
  const raw = item?.sku_snapshot?.manual_form_submitted_at
  return typeof raw === 'string' && raw.trim().length > 0
}

function hasSatisfiedSubmissionWithoutMarker(fields: PostPayManualFormField[], submission: any): boolean {
  if (!submission || typeof submission !== 'object' || Object.keys(submission).length === 0) {
    return false
  }
  for (const field of fields) {
    if (!field.required) continue
    const val = submission[field.key]
    if (field.type === 'checkbox') {
      if (!Array.isArray(val) || val.filter((v) => String(v || '').trim()).length === 0) {
        return false
      }
    } else if (val === null || val === undefined || String(val).trim() === '') {
      return false
    }
  }
  return true
}

export function itemNeedsPostPayManualForm(item: any): boolean {
  if (!item || typeof item !== 'object') return false
  const schema = item.manual_form_schema_snapshot
  if (!isAfterPaymentManualFormSchema(schema)) return false
  const fields = normalizeManualFormFields(schema)
  if (fields.length === 0) return false
  if (hasSubmittedManualFormMarker(item)) return false
  if (hasSatisfiedSubmissionWithoutMarker(fields, item.manual_form_submission)) return false
  return true
}

function resolveItemFormKey(item: any, fallbackIndex: number): string {
  const explicitKey = typeof item?.manual_form_key === 'string' ? item.manual_form_key.trim() : ''
  if (explicitKey) return explicitKey
  const productId = Number(item?.product_id || 0)
  if (Number.isFinite(productId) && productId > 0) {
    return String(Math.trunc(productId))
  }
  const itemId = Number(item?.id || 0)
  if (Number.isFinite(itemId) && itemId > 0) {
    return `item:${Math.trunc(itemId)}`
  }
  return `item_${fallbackIndex}`
}

export function extractPendingPostPayItems(order: any): PendingPostPayManualFormItem[] {
  if (!order || typeof order !== 'object') return []
  const result: PendingPostPayManualFormItem[] = []
  const seenKeys = new Set<string>()
  let fallbackIndex = 0

  const collectFromOwner = (owner: any, childOrderNo?: string) => {
    const ownerStatus = String(owner?.status || '').trim().toLowerCase()
    if (ownerStatus && LOCKED_ORDER_STATUSES.has(ownerStatus)) {
      return
    }
    const items = Array.isArray(owner?.items) ? owner.items : []
    for (const item of items) {
      fallbackIndex += 1
      if (!itemNeedsPostPayManualForm(item)) continue
      const fields = normalizeManualFormFields(item.manual_form_schema_snapshot)
      if (fields.length === 0) continue
      const formKey = resolveItemFormKey(item, fallbackIndex)
      if (seenKeys.has(formKey)) continue
      seenKeys.add(formKey)
      result.push({
        formKey,
        title: item.title,
        fields,
        childOrderNo,
      })
    }
  }

  if (Array.isArray(order.children) && order.children.length > 0) {
    for (const child of order.children) {
      collectFromOwner(child, String(child?.order_no || '').trim() || undefined)
    }
  } else {
    collectFromOwner(order)
  }

  return result
}

export function shouldShowPostPayManualFormPanel(order: any): boolean {
  if (!order || typeof order !== 'object') return false
  if (!order.paid_at) return false
  const status = String(order.status || '').trim().toLowerCase()
  if (LOCKED_ORDER_STATUSES.has(status)) return false
  return extractPendingPostPayItems(order).length > 0
}

export function resolveOrderContactEmail(
  order?: { guest_email?: string; buyer_email?: string } | null,
  guestAuth?: { email?: string } | null,
  userEmail?: string | null,
): string {
  const candidates = [order?.guest_email, guestAuth?.email, order?.buyer_email, userEmail]
  for (const raw of candidates) {
    const text = typeof raw === 'string' ? raw.trim() : ''
    if (text && EMAIL_PATTERN.test(text)) {
      return text
    }
  }
  return ''
}

function findLastUnescapedSlash(value: string): number {
  for (let index = value.length - 1; index > 0; index -= 1) {
    if (value[index] !== '/') continue
    let backslashes = 0
    for (let cursor = index - 1; cursor >= 0 && value[cursor] === '\\'; cursor -= 1) {
      backslashes += 1
    }
    if (backslashes % 2 === 0) return index
  }
  return -1
}

export function compilePostPayManualRegex(rawRegex?: string): RegExp | null {
  const text = String(rawRegex || '').trim()
  if (!text) return null
  if (text.startsWith('/')) {
    const lastSlashIndex = findLastUnescapedSlash(text)
    if (lastSlashIndex > 0) {
      const pattern = text.slice(1, lastSlashIndex)
      const flags = text.slice(lastSlashIndex + 1)
      if (/^[gimsuy]*$/.test(flags)) {
        try {
          return new RegExp(pattern, flags)
        } catch {
          return null
        }
      }
    }
  }
  try {
    return new RegExp(text)
  } catch {
    return null
  }
}

export function postPayFieldErrorKey(formKey: string, fieldKey: string): string {
  return `${formKey}:${fieldKey}`
}

export function validatePostPayFormValues(
  items: PendingPostPayManualFormItem[],
  formValues: Record<string, Record<string, any>>,
  resolveLabel: (field: PostPayManualFormField) => string,
  t: (key: string, params?: Record<string, any>) => string,
): { valid: boolean; errors: Record<string, string>; firstError: string } {
  const errors: Record<string, string> = {}
  let firstError = ''

  const setError = (formKey: string, field: PostPayManualFormField, message: string) => {
    const errorKey = postPayFieldErrorKey(formKey, field.key)
    if (!errors[errorKey]) {
      errors[errorKey] = message
      if (!firstError) firstError = message
    }
  }

  for (const item of items) {
    const values = formValues[item.formKey] || {}
    for (const field of item.fields) {
      const label = resolveLabel(field)
      const rawValue = values[field.key]

      if (field.type === 'checkbox') {
        const list = Array.isArray(rawValue)
          ? rawValue.map((v: any) => String(v).trim()).filter(Boolean)
          : []
        if (field.required && list.length === 0) {
          setError(item.formKey, field, t('checkout.manualFormFieldRequired', { name: label }))
          continue
        }
        if (list.length > 0 && field.options.length > 0 && list.some((v) => !field.options.includes(v))) {
          setError(item.formKey, field, t('checkout.manualFormFieldOptionInvalid', { name: label }))
        }
        continue
      }

      const text = rawValue == null ? '' : String(rawValue).trim()
      if (field.required && !text) {
        setError(item.formKey, field, t('checkout.manualFormFieldRequired', { name: label }))
        continue
      }
      if (!text) continue

      if (
        (field.type === 'text' || field.type === 'textarea' || field.type === 'phone' || field.type === 'email') &&
        field.max_len &&
        text.length > field.max_len
      ) {
        setError(item.formKey, field, t('checkout.manualFormFieldMaxLength', { name: label, max: field.max_len }))
        continue
      }
      if (field.type === 'phone' && !PHONE_PATTERN.test(text)) {
        setError(item.formKey, field, t('checkout.manualFormFieldInvalid', { name: label }))
        continue
      }
      if (field.type === 'email' && !EMAIL_PATTERN.test(text)) {
        setError(item.formKey, field, t('checkout.manualFormFieldInvalid', { name: label }))
        continue
      }
      if (field.type === 'number') {
        const num = Number(text)
        if (!Number.isFinite(num)) {
          setError(item.formKey, field, t('checkout.manualFormFieldNumberInvalid', { name: label }))
          continue
        }
        if ((field.min !== undefined && num < field.min) || (field.max !== undefined && num > field.max)) {
          setError(item.formKey, field, t('checkout.manualFormFieldNumberRange', { name: label }))
          continue
        }
      }
      if ((field.type === 'select' || field.type === 'radio') && field.options.length > 0 && !field.options.includes(text)) {
        setError(item.formKey, field, t('checkout.manualFormFieldOptionInvalid', { name: label }))
        continue
      }
      if (field.regex) {
        const regex = compilePostPayManualRegex(field.regex)
        if (!regex || !regex.test(text)) {
          setError(item.formKey, field, t('checkout.manualFormFieldInvalid', { name: label }))
        }
      }
    }
  }

  return {
    valid: Object.keys(errors).length === 0,
    errors,
    firstError,
  }
}

export function buildPostPayManualFormPayload(
  items: PendingPostPayManualFormItem[],
  formValues: Record<string, Record<string, any>>,
): Record<string, Record<string, any>> {
  const payload: Record<string, Record<string, any>> = {}
  for (const item of items) {
    const values = formValues[item.formKey] || {}
    const row: Record<string, any> = {}
    for (const field of item.fields) {
      const rawValue = values[field.key]
      if (field.type === 'checkbox') {
        const list = Array.isArray(rawValue)
          ? rawValue.map((v: any) => String(v).trim()).filter(Boolean)
          : []
        if (list.length > 0) {
          row[field.key] = list
        }
        continue
      }
      const text = rawValue == null ? '' : String(rawValue).trim()
      if (text) {
        row[field.key] = text
      }
    }
    payload[item.formKey] = row
  }
  return payload
}
