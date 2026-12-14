<template>
  <section v-if="!props.headless" class="nt-invoice-editor" :aria-label="t('needtoken.invoice.title')">
    <div class="nt-invoice-choice">
      <label><input type="checkbox" :disabled="props.disabled" :checked="!!store.request || store.editorOpen" @change="toggleRequest" /><ReceiptText :size="14" aria-hidden="true" /><span>{{ t('needtoken.purchaseCompact.invoiceRequestShort') }}</span></label>
      <div v-if="store.request" class="nt-invoice-summary">
        <span class="nt-invoice-saved" :title="store.request.title">{{ t(`needtoken.invoice.${store.request.type}`) }} · {{ store.request.title }}</span>
        <button :disabled="props.disabled" type="button" @click="store.openEditor()">{{ t('needtoken.invoice.edit') }}</button>
      </div>
    </div>
  </section>
  <DialogRoot :open="store.editorOpen" @update:open="store.editorOpen = $event">
    <DialogPortal>
      <DialogOverlay class="nt-invoice-overlay" />
      <DialogContent class="nt-invoice-dialog" @close-auto-focus="restoreFocus">
        <div class="nt-invoice-dialog-head"><DialogTitle>{{ t('needtoken.invoice.fillTitle') }}</DialogTitle><DialogClose :aria-label="t('needtoken.invoice.close')"><X :size="18" /></DialogClose></div>
        <DialogDescription class="nt-invoice-description">{{ t('needtoken.invoice.formHint') }}</DialogDescription>
        <form @submit.prevent="save">
          <fieldset class="nt-invoice-types"><legend class="sr-only">{{ t('needtoken.invoice.type') }}</legend><label v-for="type in types" :key="type"><input v-model="form.type" type="radio" name="nt-invoice-type" :value="type" @change="setType(type)" />{{ t(`needtoken.invoice.${type}`) }}</label></fieldset>
          <fieldset v-if="form.type === 'ordinary'" class="nt-invoice-types"><legend class="sr-only">{{ t('needtoken.invoice.titleType') }}</legend><label v-for="type in titleTypes" :key="type"><input v-model="form.title_type" type="radio" name="nt-invoice-title-type" :value="type" />{{ t(`needtoken.invoice.${type}`) }}</label></fieldset>
          <div class="nt-invoice-fields">
            <label>{{ t(form.title_type === 'company' ? 'needtoken.invoice.companyTitle' : 'needtoken.invoice.personalTitle') }}<input v-model="form.title" required maxlength="120" autocomplete="organization" /></label>
            <label v-if="form.title_type === 'company'">{{ t('needtoken.invoice.taxId') }}<input v-model="form.tax_id" required maxlength="20" autocapitalize="characters" autocomplete="off" /></label>
            <label>{{ t('needtoken.invoice.email') }}<input v-model="form.email" required type="email" maxlength="254" autocomplete="email" /></label>
          </div>
          <details v-if="form.type === 'special_vat'" class="nt-invoice-extra"><summary>{{ t('needtoken.invoice.extra') }}</summary><div class="nt-invoice-fields"><label v-for="field in extraFields" :key="field">{{ t(`needtoken.invoice.${field}`) }}<input v-model="form[field]" :maxlength="extraLimits[field]" autocomplete="off" /></label></div></details>
          <p v-if="error" class="nt-invoice-error" role="alert">{{ t(`needtoken.invoice.errors.${error}`) }}</p>
          <div class="nt-invoice-actions">
            <button v-if="store.request && props.headless" type="button" class="nt-invoice-clear" @click="store.clear()">{{ t('needtoken.checkoutVouchers.clearAction') }}</button>
            <DialogClose>{{ t('common.cancel') }}</DialogClose>
            <button type="submit">{{ t('needtoken.invoice.save') }}</button>
          </div>
        </form>
      </DialogContent>
    </DialogPortal>
  </DialogRoot>
</template>

<script setup lang="ts">
import { reactive, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { DialogRoot, DialogPortal, DialogOverlay, DialogContent, DialogTitle, DialogDescription, DialogClose } from 'reka-ui'
import { ReceiptText, X } from 'lucide-vue-next'
import { useInvoiceRequestStore } from '../../../stores/invoiceRequest'
import { useUserAuthStore } from '../../../stores/userAuth'
import { invoiceContactEmail, invoiceRequestError, type InvoiceRequest, type InvoiceType } from '../../../utils/invoiceRequest'
const props = withDefaults(defineProps<{ email?: string; disabled?: boolean; headless?: boolean }>(), { headless: false })
const { t } = useI18n()
const store = useInvoiceRequestStore(), auth = useUserAuthStore()
const types = ['ordinary', 'special_vat'] as const
const titleTypes = ['personal', 'company'] as const
const extraFields = ['company_address', 'company_phone', 'bank_name', 'bank_account'] as const
const extraLimits = { company_address: 300, company_phone: 32, bank_name: 120, bank_account: 40 }
const error = ref('')
const form = reactive<InvoiceRequest>({ type: 'ordinary', title_type: 'personal', title: '', email: '' })
let previousFocus: HTMLElement | null = null
watch(() => store.editorOpen, open => {
  if (!open) {
    Object.assign(form, { type: 'ordinary', title_type: 'personal', title: '', email: '', tax_id: '', company_address: '', company_phone: '', bank_name: '', bank_account: '' })
    error.value = ''
    return
  }
  previousFocus = document.activeElement instanceof HTMLElement ? document.activeElement : null
  Object.assign(form, { type: store.editorType, title_type: store.editorType === 'special_vat' ? 'company' : 'personal', title: '', email: invoiceContactEmail(props.email) || invoiceContactEmail(auth.user?.email), tax_id: '', company_address: '', company_phone: '', bank_name: '', bank_account: '' }, store.request || {})
  setType(store.editorType)
  error.value = ''
}, { immediate: true })
function setType(type: InvoiceType) { form.type = type; if (type === 'special_vat') form.title_type = 'company' }
function toggleRequest(event: Event) { if ((event.target as HTMLInputElement).checked) store.openEditor(); else store.clear() }
function save() { error.value = invoiceRequestError(form) || ''; if (!error.value) store.save(form) }
function restoreFocus(event: Event) { if (previousFocus?.isConnected) { event.preventDefault(); previousFocus.focus() } }
</script>

<style>
.nt-invoice-editor { border-top: 1px solid var(--ui-border); margin-top: 12px; padding-top: 10px; font-size: 12.5px; }
.nt-invoice-choice { display: flex; align-items: center; justify-content: space-between; gap: 8px; min-height: 28px; }
.nt-invoice-choice label { display: inline-flex; align-items: center; gap: 7px; cursor: pointer; flex: none; color: var(--ui-text-secondary); transition: color var(--nt-motion-fast, 120ms) var(--nt-motion-ease); }
.nt-invoice-choice label:hover { color: var(--ui-text-primary); }
.nt-invoice-choice input, .nt-invoice-types input { accent-color: var(--ui-accent); width: 15px; height: 15px; }
.nt-invoice-summary { display: inline-flex; align-items: center; gap: 6px; min-width: 0; justify-content: flex-end; }
.nt-invoice-saved { min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; color: var(--ui-text-primary); font-size: 12px; max-width: 160px; }
.nt-invoice-choice button { flex: none; color: var(--ui-accent); padding: 2px 6px; border-radius: 6px; font-size: 12px; font-weight: 500; }
.nt-invoice-choice button:hover:not(:disabled) { background: var(--ui-accent-soft); }
.nt-invoice-overlay { position: fixed; inset: 0; z-index: 120; background: var(--nt-overlay-scrim, rgba(15, 23, 20, 0.45)); backdrop-filter: blur(3px); animation: nt-invoice-fade 180ms var(--nt-ease-emphasized) backwards; }
.nt-invoice-dialog { position: fixed; z-index: 121; left: 50%; top: 50%; transform: translate(-50%, -50%); width: min(480px, calc(100vw - 32px)); max-height: min(90dvh, 760px); overflow-y: auto; padding: 23px; border: 1px solid var(--ui-border-strong); border-radius: 20px; color: var(--ui-text-primary); background: var(--ui-bg-elevated); box-shadow: var(--nt-popover-shadow); font: inherit; animation: nt-invoice-pop 240ms var(--nt-ease-spring-soft) backwards; }
@keyframes nt-invoice-fade { from { opacity: 0; } to { opacity: 1; } }
@keyframes nt-invoice-pop { from { opacity: 0; transform: translate(-50%, calc(-50% + 10px)) scale(0.96); } to { opacity: 1; transform: translate(-50%, -50%) scale(1); } }
.nt-invoice-dialog-head { display: flex; align-items: center; justify-content: space-between; gap: 16px; font-size: 18px; font-weight: 650; }.nt-invoice-dialog-head button { display: grid; place-items: center; min-width: 36px; min-height: 36px; border-radius: 9px; background: var(--ui-bg-soft); color: var(--ui-text-secondary); }.nt-invoice-dialog-head button:hover { color: var(--ui-text-primary); }.nt-invoice-description { margin: 8px 0 16px; color: var(--ui-text-secondary); font-size: 12px; line-height: 1.75; }.nt-invoice-types { display: flex; flex-wrap: wrap; gap: 13px; padding: 10px 0; font-size: 13px; }.nt-invoice-types label { display: inline-flex; align-items: center; gap: 7px; cursor: pointer; }.nt-invoice-fields { display: grid; gap: 13px; margin-top: 12px; }.nt-invoice-fields label { display: grid; gap: 7px; font-size: 12px; color: var(--ui-text-secondary); }.nt-invoice-fields input { width: 100%; min-width: 0; height: 42px; padding: 9px 11px; border: 1px solid var(--ui-border-strong); border-radius: 9px; background: var(--nt-surface-input); color: var(--ui-text-primary); font-size: 14px; transition: border-color var(--nt-motion-fast, 120ms) var(--nt-motion-ease, ease-out), box-shadow var(--nt-motion-fast, 120ms) var(--nt-motion-ease, ease-out); }.nt-invoice-fields input:focus-visible { outline: none; border-color: var(--ui-accent); box-shadow: 0 0 0 3px color-mix(in srgb, var(--ui-accent) 18%, transparent); }.nt-invoice-extra { margin-top: 17px; font-size: 12px; color: var(--ui-text-secondary); }.nt-invoice-extra summary { cursor: pointer; padding: 5px 0; }.nt-invoice-error { color: var(--nt-warning-ink); margin-top: 14px; font-size: 12px; }.nt-invoice-actions { display: flex; justify-content: flex-end; gap: 10px; margin-top: 21px; }.nt-invoice-actions .nt-invoice-clear { margin-right: auto; color: var(--ui-text-muted); background: transparent; border-color: var(--ui-border); }.nt-invoice-actions .nt-invoice-clear:hover { color: var(--nt-danger-ink); border-color: var(--nt-danger-border); }.nt-invoice-actions button { min-height: 40px; border: 1px solid var(--ui-border-strong); border-radius: 9px; padding: 9px 15px; font-size: 13px; color: var(--ui-text-primary); background: var(--ui-bg-soft); }.nt-invoice-actions button[type=submit] { color: var(--nt-purchase-fg); background: var(--nt-purchase-bg); border-color: var(--nt-purchase-border); font-weight: 650; }.nt-invoice-dialog :is(button, summary, input[type="radio"], input[type="checkbox"]):focus-visible { outline: 2px solid var(--ui-accent); outline-offset: 2px; }
@media (forced-colors: active) { .nt-invoice-fields input:focus-visible { outline: 2px solid Highlight; outline-offset: 1px; box-shadow: none; } }
@media (prefers-reduced-motion: reduce) { .nt-invoice-overlay, .nt-invoice-dialog { animation: none; } }
@media (max-width: 768px), (pointer: coarse) { .nt-invoice-choice label, .nt-invoice-choice button, .nt-invoice-dialog-head button, .nt-invoice-types label, .nt-invoice-actions button { min-height: 44px; } }
</style>
