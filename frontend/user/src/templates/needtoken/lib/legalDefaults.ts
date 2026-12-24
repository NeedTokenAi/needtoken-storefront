import {
  resolveNeedtokenLegalEntityLines,
  splitFooterLegalEntityLines,
} from './footerLegal.ts'

export type LegalType = 'terms' | 'privacy' | 'user_agreement' | 'refund'
export type LegalLocale = 'zh-CN' | 'zh-TW' | 'en-US'

export interface LegalRuntimeContext {
  brandName: string
  siteUrl: string
  supportEmail: string
  serviceHours: string
  contactUrl: string
  telegramUrl: string
  isReseller: boolean
  consoleUrl?: string
  legalEntity?: string
  legalEntityByLocale?: Partial<Record<LegalLocale, string>>
}

export interface ResolveLegalContextOptions {
  isReseller?: boolean
  fallbackOrigin?: string
  defaultBrandName?: string
  consoleUrl?: string
  locale?: unknown
}

const EMAIL_PATTERN = /^[a-z0-9.!#$%&'*+/=?^_`{|}~-]+@[a-z0-9-]+(?:\.[a-z0-9-]+)+$/i

function asRecord(value: unknown): Record<string, unknown> {
  return value && typeof value === 'object' && !Array.isArray(value)
    ? (value as Record<string, unknown>)
    : {}
}

function cleanText(value: unknown, maxLength = 200): string {
  if (typeof value !== 'string') return ''
  return value.trim().slice(0, maxLength)
}

function safeEmail(value: unknown): string {
  const email = cleanText(value, 254)
  if (!email || /[\r\n\t\s]/.test(email) || !EMAIL_PATTERN.test(email)) return ''
  return email
}

function safeHttpLink(value: unknown): string {
  const text = cleanText(value, 2048)
  if (!text || /[\u0000-\u0020\u007f]/.test(text)) return ''
  try {
    const parsed = new URL(text)
    if (!['https:', 'http:'].includes(parsed.protocol) || parsed.username || parsed.password) {
      return ''
    }
    return parsed.href.replace(/\/+$/, '')
  } catch {
    return ''
  }
}

function isTelegramHost(url: string): boolean {
  if (!url) return false
  try {
    const host = new URL(url).hostname.toLowerCase()
    return host === 't.me' || host === 'telegram.me' || host === 'telegram.dog'
  } catch {
    return false
  }
}

function escapeHtml(value: string): string {
  return value
    .replace(/&/g, '&amp;')
    .replace(/</g, '&lt;')
    .replace(/>/g, '&gt;')
    .replace(/"/g, '&quot;')
    .replace(/'/g, '&#39;')
}

function mailtoAnchor(email: string): string {
  const clean = safeEmail(email)
  if (!clean) return ''
  return `<a href="mailto:${encodeURIComponent(clean)}">${escapeHtml(clean)}</a>`
}

function externalAnchor(url: string, label?: string): string {
  const clean = safeHttpLink(url)
  if (!clean) return ''
  return `<a href="${escapeHtml(clean)}" target="_blank" rel="noopener noreferrer">${escapeHtml(label || clean)}</a>`
}

export function normalizeLegalLocale(locale: unknown): LegalLocale {
  if (locale === 'zh-TW') return 'zh-TW'
  if (locale === 'en-US') return 'en-US'
  return 'zh-CN'
}

/**
 * 从公开配置构建法务页面运行时上下文。
 * 严格遵循主站与分销站隔离：分销站只读取自身 brand / contact 字段，绝不继承主站联系方式或控制台域名。
 */
export function resolveLegalRuntimeContext(
  rawConfig: unknown,
  options: ResolveLegalContextOptions = {},
): LegalRuntimeContext {
  const config = asRecord(rawConfig)
  const tenant = asRecord(config.tenant)
  const brand = asRecord(config.brand)
  const contact = asRecord(config.contact)
  const isReseller =
    options.isReseller === true ||
    cleanText(tenant.mode, 32).toLowerCase() === 'reseller'

  const siteUrl = safeHttpLink(brand.site_url) || safeHttpLink(options.fallbackOrigin)
  let hostFallback = ''
  if (siteUrl) {
    try {
      hostFallback = new URL(siteUrl).hostname
    } catch {
      hostFallback = ''
    }
  }

  if (isReseller) {
    return {
      brandName: cleanText(brand.site_name, 120) || hostFallback || 'Online Store',
      siteUrl,
      supportEmail: safeEmail(contact.email),
      serviceHours: '',
      contactUrl: safeHttpLink(contact.support_url),
      telegramUrl: safeHttpLink(contact.telegram),
      isReseller: true,
      consoleUrl: '',
      legalEntity: '',
    }
  }

  const ntSupport = asRecord(config.needtoken_support)
  const supportEmail = safeEmail(ntSupport.business_email) || safeEmail(contact.email)
  const contactUrl = safeHttpLink(ntSupport.contact_url) || safeHttpLink(contact.support_url)
  const telegramUrl =
    safeHttpLink(ntSupport.telegram_url) ||
    (isTelegramHost(contactUrl) ? contactUrl : '') ||
    safeHttpLink(contact.telegram)

  const legalEntityByLocale: Record<LegalLocale, string> = {
    'zh-CN': resolveNeedtokenLegalEntityLines(config, 'zh-CN', false).join('\n'),
    'zh-TW': resolveNeedtokenLegalEntityLines(config, 'zh-TW', false).join('\n'),
    'en-US': resolveNeedtokenLegalEntityLines(config, 'en-US', false).join('\n'),
  }
  const activeLocale = normalizeLegalLocale(options.locale)

  return {
    brandName:
      cleanText(brand.site_name, 120) ||
      cleanText(options.defaultBrandName, 120) ||
      hostFallback ||
      'NeedToken.AI',
    siteUrl,
    supportEmail,
    serviceHours: cleanText(ntSupport.service_hours, 160),
    contactUrl,
    telegramUrl,
    isReseller: false,
    consoleUrl: safeHttpLink(options.consoleUrl),
    legalEntity: legalEntityByLocale[activeLocale],
    legalEntityByLocale,
  }
}

interface ContactSnippets {
  brand: string
  siteLink: string
  consoleNoteZhCN: string
  consoleNoteZhTW: string
  consoleNoteEnUS: string
  contactListZhCN: string
  contactListZhTW: string
  contactListEnUS: string
  emailInlineZhCN: string
  emailInlineZhTW: string
  emailInlineEnUS: string
  hoursInlineZhCN: string
  hoursInlineZhTW: string
  hoursInlineEnUS: string
}

function formatOperatingEntityInline(ctx: LegalRuntimeContext, locale: LegalLocale): string {
  if (ctx.isReseller) return ''
  const raw =
    ctx.legalEntityByLocale && Object.prototype.hasOwnProperty.call(ctx.legalEntityByLocale, locale)
      ? ctx.legalEntityByLocale[locale]
      : ctx.legalEntity
  const lines = splitFooterLegalEntityLines(raw)
  if (lines.length === 0) return ''
  return escapeHtml(lines.join(' · '))
}

function buildContactSnippets(ctx: LegalRuntimeContext): ContactSnippets {
  const brand = escapeHtml(ctx.brandName || 'Online Store')
  const siteLink = ctx.siteUrl ? externalAnchor(ctx.siteUrl, ctx.siteUrl) : ''
  const emailLink = mailtoAnchor(ctx.supportEmail)
  const contactLink = externalAnchor(ctx.contactUrl)
  const telegramLink = externalAnchor(ctx.telegramUrl)
  const hours = ctx.serviceHours ? escapeHtml(ctx.serviceHours) : ''
  const consoleLink = !ctx.isReseller && ctx.consoleUrl ? externalAnchor(ctx.consoleUrl, ctx.consoleUrl) : ''
  const entityZhCN = formatOperatingEntityInline(ctx, 'zh-CN')
  const entityZhTW = formatOperatingEntityInline(ctx, 'zh-TW')
  const entityEnUS = formatOperatingEntityInline(ctx, 'en-US')

  const itemsZhCN: string[] = []
  const itemsZhTW: string[] = []
  const itemsEnUS: string[] = []

  if (entityZhCN) {
    itemsZhCN.push(`<li><strong>运营主体：</strong>${entityZhCN}</li>`)
  }
  if (entityZhTW) {
    itemsZhTW.push(`<li><strong>營運主體：</strong>${entityZhTW}</li>`)
  }
  if (entityEnUS) {
    itemsEnUS.push(`<li><strong>Operating Entity:</strong> ${entityEnUS}</li>`)
  }

  if (emailLink) {
    itemsZhCN.push(`<li><strong>客服与合规邮箱：</strong>${emailLink}</li>`)
    itemsZhTW.push(`<li><strong>客服與合規信箱：</strong>${emailLink}</li>`)
    itemsEnUS.push(`<li><strong>Support &amp; Compliance Email:</strong> ${emailLink}</li>`)
  }
  if (hours) {
    itemsZhCN.push(`<li><strong>服务时间：</strong>${hours}</li>`)
    itemsZhTW.push(`<li><strong>服務時間：</strong>${hours}</li>`)
    itemsEnUS.push(`<li><strong>Service Hours:</strong> ${hours}</li>`)
  }
  if (contactLink) {
    itemsZhCN.push(`<li><strong>在线支持与帮助中心：</strong>${contactLink}</li>`)
    itemsZhTW.push(`<li><strong>線上支援與說明中心：</strong>${contactLink}</li>`)
    itemsEnUS.push(`<li><strong>Online Help &amp; Support:</strong> ${contactLink}</li>`)
  }
  if (telegramLink) {
    itemsZhCN.push(`<li><strong>官方 Telegram 支持：</strong>${telegramLink}</li>`)
    itemsZhTW.push(`<li><strong>官方 Telegram 支援：</strong>${telegramLink}</li>`)
    itemsEnUS.push(`<li><strong>Official Telegram Support:</strong> ${telegramLink}</li>`)
  }
  itemsZhCN.push(
    '<li><strong>订单与售后入口：</strong>登录会员可前往 <a href="/me/orders">个人中心 / 我的订单</a>，游客可前往 <a href="/guest/orders">游客订单查询</a> 提交核查。</li>',
  )
  itemsZhTW.push(
    '<li><strong>訂單與售後入口：</strong>登入會員可前往 <a href="/me/orders">個人中心 / 我的訂單</a>，訪客可前往 <a href="/guest/orders">訪客訂單查詢</a> 提交核查。</li>',
  )
  itemsEnUS.push(
    '<li><strong>Order &amp; After-Sales Portal:</strong> Signed-in members may visit <a href="/me/orders">My Orders</a>, and guests may visit <a href="/guest/orders">Guest Order Lookup</a>.</li>',
  )

  return {
    brand,
    siteLink,
    consoleNoteZhCN: consoleLink ? `（含开发者控制台 ${consoleLink}）` : '',
    consoleNoteZhTW: consoleLink ? `（含開發者控制台 ${consoleLink}）` : '',
    consoleNoteEnUS: consoleLink ? ` (including the developer console at ${consoleLink})` : '',
    contactListZhCN: `<ul>${itemsZhCN.join('')}</ul>`,
    contactListZhTW: `<ul>${itemsZhTW.join('')}</ul>`,
    contactListEnUS: `<ul>${itemsEnUS.join('')}</ul>`,
    emailInlineZhCN: emailLink ? `或致信客服邮箱 ${emailLink}` : '或通过页面公布的官方客服渠道联系我们',
    emailInlineZhTW: emailLink ? `或寄信至客服信箱 ${emailLink}` : '或透過頁面公布的官方客服管道聯絡我們',
    emailInlineEnUS: emailLink ? `or email us at ${emailLink}` : 'or reach us through the official support channel listed on this site',
    hoursInlineZhCN: hours ? `服务时间（${hours}）内` : '客服工作时间内',
    hoursInlineZhTW: hours ? `服務時間（${hours}）內` : '客服工作時間內',
    hoursInlineEnUS: hours ? `during service hours (${hours})` : 'during business service hours',
  }
}

function buildTermsHtml(locale: LegalLocale, s: ContactSnippets): string {
  if (locale === 'zh-TW') {
    const siteIntro = s.siteLink ? `（網站：${s.siteLink}）` : ''
    return `
      <p>歡迎使用 <strong>${s.brand}</strong>${siteIntro}提供的數位商品與線上技術服務。請在瀏覽、註冊、下單或付款前仔細閱讀本《條款與細則》。您完成註冊、下單或付款即表示同意遵守本條款以及<a href="/user-agreement">《使用者註冊協議》</a>、<a href="/privacy">《隱私政策》</a>與<a href="/refund-policy">《退款政策》</a>。</p>
      <h2>1. 服務範圍與商品類型</h2>
      <p>${s.brand} 僅提供合法合規的數位服務與標準化線上商品，主要包括以下三類：</p>
      <ul>
        <li><strong>既有帳號代充 / 續費服務：</strong>使用者完成付款後，透過訂單專屬表單提交合規的目標帳號資訊，由系統或人工按商品說明完成代充或續費履約。</li>
        <li><strong>成品數位帳號 / 數位憑證交付：</strong>依據商品頁面規格交付數位憑證、兌換碼或指定規格的成品服務帳號，並提供對應的交付說明與售後保障。</li>
        <li><strong>AI API 閘道額度與訂閱套餐：</strong>提供標準化 API 呼叫額度、用量計費方案及技術文件支援${s.consoleNoteZhTW}。</li>
      </ul>
      <p>本平台不提供任何違反適用法律法規、侵犯智慧財產權或涉及違禁用途的商品與服務。</p>
      <h2>2. 下單、定價、幣別與合規支付</h2>
      <ul>
        <li>商品詳情頁與結算頁會清楚標示計價單位、展示幣別、實際結算幣別及總金額；如支援多幣別展示，匯率僅供參考，最終扣款以支付頁面確認金額為準。</li>
        <li>訂單在支付通道確認扣款成功後正式成立。若訂單在規定支付期限內未完成付款，系統將自動取消並釋放庫存。</li>
        <li>本平台接入持牌第三方支付服務商處理銀行卡（如 Visa、Mastercard）及其他合法線上支付方式；支付認證與清算由第三方合規支付閘道完成。</li>
      </ul>
      <h2>3. 交付方式與查單路徑</h2>
      <ul>
        <li><strong>自動即時交付：</strong>標示自動發貨的數位憑證、卡密或 API 額度，通常於付款確認後數秒至數分鐘內自動交付。</li>
        <li><strong>人工代充與履約：</strong>需人工處理的代充/續費訂單，將於使用者提交完整履約表單後按商品頁標示的時效完成處理，並同步更新訂單狀態。</li>
        <li><strong>訂單查詢：</strong>登入會員可在 <a href="/me/orders">我的訂單</a> 查看交付結果與明細；訪客下單可隨時透過 <a href="/guest/orders">訪客訂單查詢</a> 憑訂單號與下單信箱檢索。</li>
      </ul>
      <h2>4. 質保、售後與退款銜接</h2>
      <p>各類商品的質保範圍、售後保障期限及異常處理方式以商品頁面說明與本平台<a href="/refund-policy">《退款政策》</a>為準。若發生未成功交付、儲值失敗、重複扣款或質保期內非使用者違規導致的故障，您可依<a href="/refund-policy">《退款政策》</a>申請補發或原路退款。</p>
      <h2>5. 使用者合法使用義務</h2>
      <ul>
        <li>您應確保下單填寫的信箱與履約資料真實、準確且已取得合法授權，並妥善保管收到的憑證與 API Key。</li>
        <li>不得利用本平台商品或服務從事詐欺、洗錢、惡意刷單、未授權存取、濫用上游服務商介面或任何違法活動。</li>
      </ul>
      <h2>6. 智慧財產權、服務可用性與責任上限</h2>
      <p>本網站介面設計、文件、程式碼及標識均受相關智慧財產權法律保護，未經授權不得複製或作商業轉載。因不可抗力、基礎電信網路波動或第三方上游臨時維護造成的短時中斷，我們將盡力協調恢復。在適用法律允許的最大範圍內，${s.brand} 就單一訂單承擔的累計賠償責任以該受影響訂單的實際支付且可退金額為上限。</p>
      <h2>7. 條款修訂與聯絡我們</h2>
      <p>我們可能依業務演進或合規要求更新本條款，修訂版本發布於本頁面即生效。若您對訂單、發票或本條款有任何疑問，歡迎透過以下方式聯絡：</p>
      ${s.contactListZhTW}
    `.trim()
  }

  if (locale === 'en-US') {
    const siteIntro = s.siteLink ? ` (${s.siteLink})` : ''
    return `
      <p>Welcome to <strong>${s.brand}</strong>${siteIntro}. Please read these Terms &amp; Conditions carefully before browsing, registering, placing an order, or making a payment. By creating an account, submitting an order, or completing payment, you agree to be bound by these Terms together with our <a href="/user-agreement">User Registration Agreement</a>, <a href="/privacy">Privacy Policy</a>, and <a href="/refund-policy">Refund Policy</a>.</p>
      <h2>1. Scope of Digital Services</h2>
      <p>${s.brand} provides lawful, standardized digital goods and online technical services across three core categories:</p>
      <ul>
        <li><strong>Account Top-Up &amp; Renewal Services:</strong> After checkout, customers submit target account details via the dedicated post-payment order form so our team or automated workflow can complete the authorized top-up or subscription renewal.</li>
        <li><strong>Ready-to-Use Digital Accounts &amp; Credentials:</strong> Delivery of digital vouchers, redemption codes, or configured service accounts strictly as specified on the product page, accompanied by clear delivery instructions and warranty coverage.</li>
        <li><strong>AI API Gateway Credits &amp; Plans:</strong> Standardized API quota packages, pay-as-you-go credits, and developer documentation${s.consoleNoteEnUS}.</li>
      </ul>
      <p>We strictly prohibit unlawful, infringing, or restricted goods and services.</p>
      <h2>2. Ordering, Pricing, Currency &amp; Payment</h2>
      <ul>
        <li>Each product and checkout page clearly displays pricing, display currency, actual settlement currency, and the total payable amount. Where display currency conversion is offered, the final amount confirmed at checkout governs.</li>
        <li>An order becomes effective once payment confirmation is received from our licensed third-party payment processor. Unpaid orders expire automatically after the checkout window closes.</li>
        <li>Card payments (including Visa and Mastercard) and other supported payment methods are processed exclusively through licensed, PCI-compliant third-party payment gateways.</li>
      </ul>
      <h2>3. Delivery &amp; Order Tracking</h2>
      <ul>
        <li><strong>Automated Instant Delivery:</strong> Digital credentials, redemption keys, and API credits marked for automatic delivery are typically fulfilled within seconds to a few minutes after payment confirmation.</li>
        <li><strong>Manual Fulfillment &amp; Top-Up:</strong> Orders requiring manual provisioning are fulfilled within the timeframe stated on the product page once the required order form is submitted.</li>
        <li><strong>Order Lookup:</strong> Registered members can view delivery records and order status at <a href="/me/orders">My Orders</a>; guest buyers can track orders anytime via <a href="/guest/orders">Guest Order Lookup</a> using the order number and checkout email.</li>
      </ul>
      <h2>4. Warranty &amp; Refunds</h2>
      <p>Warranty coverage and after-sales remedies are governed by the product listing and our <a href="/refund-policy">Refund Policy</a>. Undelivered orders, failed top-ups, duplicate charges, and non-violation defects within the stated warranty period are eligible for replacement or original-method refund under our <a href="/refund-policy">Refund Policy</a>.</p>
      <h2>5. Lawful Use &amp; Customer Obligations</h2>
      <ul>
        <li>You must provide accurate, authorized email and fulfillment details and safeguard delivered credentials and API keys.</li>
        <li>You may not use our services for fraud, money laundering, automated abuse, unauthorized access, or any activity violating applicable laws or upstream provider rules.</li>
      </ul>
      <h2>6. Intellectual Property, Availability &amp; Limitation of Liability</h2>
      <p>All site content, trademarks, documentation, and software belong to ${s.brand} or its licensors and may not be copied or redistributed without permission. While we strive for continuous uptime, temporary interruptions caused by force majeure, network carriers, or upstream maintenance may occur. To the maximum extent permitted by law, ${s.brand}'s aggregate liability for any claim relating to an order is limited to the actual refundable amount paid for the affected order.</p>
      <h2>7. Updates &amp; Contact Information</h2>
      <p>We may update these Terms to reflect operational or regulatory changes, effective upon publication on this page. For order inquiries, invoicing, or compliance questions, please contact us:</p>
      ${s.contactListEnUS}
    `.trim()
  }

  const siteIntro = s.siteLink ? `（网站：${s.siteLink}）` : ''
  return `
    <p>欢迎使用 <strong>${s.brand}</strong>${siteIntro}提供的数字商品与在线技术服务。请在浏览、注册、下单或付款前仔细阅读本《条款与细则》。您完成注册、下单或支付即视为同意遵守本条款以及<a href="/user-agreement">《用户注册协议》</a>、<a href="/privacy">《隐私政策》</a>与<a href="/refund-policy">《退款政策》</a>。</p>
    <h2>1. 服务范围与商品类型</h2>
    <p>${s.brand} 仅提供合法合规的数字服务与标准化在线商品，主要包括以下三类：</p>
    <ul>
      <li><strong>已有账号代充 / 续费服务：</strong>用户完成付款后，通过订单专属表单提交合规的目标账号信息，由系统或人工按商品说明完成代充或续费履约。</li>
      <li><strong>成品数字账号 / 数字凭证交付：</strong>依据商品页面规格交付数字凭证、兑换码或指定规格的成品服务账号，并提供对应的交付说明与售后保障。</li>
      <li><strong>AI API 网关额度与订阅套餐：</strong>提供标准化 API 调用额度、用量计费方案及技术文档支持${s.consoleNoteZhCN}。</li>
    </ul>
    <p>本平台不提供任何违反适用法律法规、侵犯知识产权或涉及违禁用途的商品与服务。</p>
    <h2>2. 下单、定价、币种与合规支付</h2>
    <ul>
      <li>商品详情页与结算页清晰标明计价单位、展示币种、实际结算币种及应付总额；若启用多币种展示，汇率换算仅供参考，最终扣款以支付确认页面金额为准。</li>
      <li>订单在持牌第三方支付通道确认扣款成功后正式成立。超过支付有效期的未支付订单将自动关闭并释放库存。</li>
      <li>本平台通过合规的第三方支付服务商处理银行卡（如 Visa、Mastercard）及其他合法在线支付方式，支付鉴权与资金清算由第三方支付网关完成。</li>
    </ul>
    <h2>3. 交付方式与查单路径</h2>
    <ul>
      <li><strong>自动即时交付：</strong>标注自动发货的数字凭证、卡密或 API 额度，通常在付款确认后数秒至数分钟内自动发放。</li>
      <li><strong>人工代充履约：</strong>需人工处理的代充/续费订单，将在用户提交完整履约表单后按商品页标注的时效完成处理，并同步更新订单状态。</li>
      <li><strong>订单查询：</strong>登录会员可前往 <a href="/me/orders">个人中心 / 我的订单</a> 查看交付结果与明细；游客下单可随时在 <a href="/guest/orders">游客订单查询</a> 凭订单号与下单邮箱检索。</li>
    </ul>
    <h2>4. 质保、售后与退款衔接</h2>
    <p>各类商品的质保期限、保障范围及异常处理标准以商品页说明与本平台<a href="/refund-policy">《退款政策》</a>为准。如遇未成功交付、充值失败、重复扣款或质保期内非用户违规导致的故障，您可按照<a href="/refund-policy">《退款政策》</a>申请补发或原路退款。</p>
    <h2>5. 用户合法使用义务</h2>
    <ul>
      <li>您应确保提交的联系邮箱与履约信息真实、准确且已获合法授权，并妥善保管交付的数字凭证与 API Key。</li>
      <li>不得利用本平台商品或服务从事欺诈、洗钱、恶意刷单、未授权访问、滥用上游接口或任何违法违规活动。</li>
    </ul>
    <h2>6. 知识产权、服务可用性与责任上限</h2>
    <p>本网站界面、文档、标识及代码均受适用知识产权法律保护，未经许可不得复制或商业转载。因不可抗力、基础网络波动或第三方上游临时维护造成的短暂中断，我们将积极协调恢复。在适用法律允许的最大范围内，${s.brand} 对单笔订单承担的累计赔偿责任以该受影响订单实际支付且可退款金额为上限。</p>
    <h2>7. 条款更新与联系方式</h2>
    <p>我们可能因业务调整或监管要求修订本条款，更新内容发布于本页后生效。如您对订单、对公发票或本条款有疑问，欢迎通过以下渠道联系我们：</p>
    ${s.contactListZhCN}
  `.trim()
}

function buildPrivacyHtml(locale: LegalLocale, s: ContactSnippets): string {
  if (locale === 'zh-TW') {
    return `
      <p><strong>${s.brand}</strong> 高度重視使用者隱私與資料安全。本《隱私政策》說明我們在您造訪網站、註冊帳號、下單購買及使用售後服務時如何收集、使用、保護與管理您的個人資訊。</p>
      <h2>1. 我們收集的資訊範圍</h2>
      <ul>
        <li><strong>帳號與身分驗證資訊：</strong>註冊信箱、經不可逆加密處理的密碼雜湊值、登入帳號名；如您選擇 Google 或 Telegram 快捷登入，我們僅接收您授權的公開基礎識別欄位（如信箱、名稱與第三方唯一識別碼）。</li>
        <li><strong>訂單與履約資訊：</strong>訂單編號、商品規格、金額、幣別、支付狀態中繼資料、發票資訊，以及您於代充/續費表單中主動填寫的履約資訊。</li>
        <li><strong>技術服務與安全風控日誌：</strong>API 帳號關聯識別、裝置瀏覽器資訊、IP 位址、請求時間戳與防機器人驗證資訊（如 Cloudflare Turnstile 人機校驗），用於防止帳號盜用、詐欺交易與介面濫用。</li>
      </ul>
      <h2>2. 銀行卡與支付安全邊界</h2>
      <p><strong>重要聲明：${s.brand} 絕不收集、傳輸、處理或儲存您的完整銀行卡號、有效期限或 CVV/CVC 安全碼。</strong>所有銀行卡及其他支付憑證均透過持牌第三方支付閘道在加密連線中直接處理與清算，本平台僅保存脫敏後的交易參考號、支付通道類型、金額與支付結果狀態，以便完成訂單履約與對帳售後。</p>
      <h2>3. 資訊使用目的</h2>
      <ul>
        <li>建立與維護您的帳號、完成身分驗證及兩步驗證（2FA）安全防護。</li>
        <li>處理訂單、自動或人工交付數位商品、發送訂單通知與售後退款審核。</li>
        <li>執行交易反詐欺風控、排除系統異常與履行適用法律法規要求的合規義務。</li>
      </ul>
      <h2>4. Cookie 與本地儲存</h2>
      <ul>
        <li><strong>必要驗證 Cookie 與安全憑證：</strong>用於維持登入工作階段及 <code>nt_trusted_device</code>（30 天受信任裝置安全 Cookie，減少常用環境重複驗證）。</li>
        <li><strong>介面偏好設定：</strong>用於記憶您的語言、深淺色主題與展示幣別偏好，不涉及跨站廣告追蹤。</li>
      </ul>
      <h2>5. 資料共享、委託處理與不出售承諾</h2>
      <p>我們僅在履行訂單與維持平台運作所必需的最小範圍內，向支付清算商、雲端基礎設施（CDN/WAF）、郵件投遞與客服系統等合規合作夥伴提供必要資料，並要求其承擔嚴格的保密與安全保護義務。</p>
      <p><strong>我們明確承諾：絕不出售、出租或向無關第三方出借任何使用者個人資料。</strong></p>
      <h2>6. 資料留存、跨境傳輸與安全防護</h2>
      <p>我們在實現服務目的及遵循財稅與防詐欺合規期限內保留必要資料（交易與財務紀錄依法留存），並透過全站 HTTPS/TLS 加密傳輸、敏感憑證雜湊儲存、最小權限存取控制與稽核日誌保護您的資料安全。涉及跨境傳輸時，我們採取加密與合規契約措施確保同等保護水準。</p>
      <h2>7. 您的隱私權利與聯絡方式</h2>
      <p>依據適用隱私法規，您有權查詢、更正、匯出、刪除您的個人資料，撤回非必要授權或申請註銷帳號。如需行使上述權利或就隱私保護提出疑問，請透過以下管道聯絡我們：</p>
      ${s.contactListZhTW}
    `.trim()
  }

  if (locale === 'en-US') {
    return `
      <p><strong>${s.brand}</strong> respects your privacy and is committed to protecting your personal data. This Privacy Policy explains how we collect, use, safeguard, and manage information when you visit our storefront, create an account, place an order, or request customer support.</p>
      <h2>1. Information We Collect</h2>
      <ul>
        <li><strong>Account &amp; Authentication Data:</strong> Email address, securely hashed password, username, and—when you choose Google or Telegram quick sign-in—only the basic public profile identifiers you authorize (such as email, display name, and provider user ID).</li>
        <li><strong>Order &amp; Fulfillment Data:</strong> Order ID, purchased product specifications, currency, payment status metadata, billing/invoice details, and target account details you voluntarily provide in post-payment fulfillment forms.</li>
        <li><strong>Security &amp; Technical Logs:</strong> API account link identifiers, device/browser headers, IP address, request timestamps, and bot-protection telemetry (including Cloudflare Turnstile) to prevent fraud, account takeover, and abuse.</li>
      </ul>
      <h2>2. Payment Card &amp; Financial Security Boundary</h2>
      <p><strong>Important Notice: ${s.brand} NEVER collects, transmits, processes, or stores full payment card numbers, expiration dates, or CVV/CVC security codes.</strong> All bank card and payment credentials are encrypted and handled directly by licensed third-party payment gateways. We store only masked transaction references, payment status, channel type, and order totals required for fulfillment, accounting, and refunds.</p>
      <h2>3. How We Use Information</h2>
      <ul>
        <li>To authenticate your account, enforce security controls such as two-factor authentication (2FA), and protect sessions.</li>
        <li>To fulfill digital orders, send transactional emails, and review warranty or refund requests.</li>
        <li>To detect fraud, prevent abuse, maintain service reliability, and satisfy legal or accounting obligations.</li>
      </ul>
      <h2>4. Cookies &amp; Local Storage</h2>
      <ul>
        <li><strong>Essential Security Cookies:</strong> Used to maintain sign-in sessions and the <code>nt_trusted_device</code> cookie (30-day trusted device verification to avoid repeated email challenges on recognized devices).</li>
        <li><strong>Preference Storage:</strong> Remembers your preferred language, light/dark theme, and display currency without third-party ad tracking.</li>
      </ul>
      <h2>5. Data Sharing &amp; Strict No-Sale Commitment</h2>
      <p>We share only the minimum necessary data with trusted processors strictly required to operate our services—such as licensed payment gateways, cloud infrastructure/WAF providers, transactional email providers, and customer support tooling—under strict confidentiality and security obligations.</p>
      <p><strong>We explicitly commit that we NEVER sell, rent, or lend user personal data to unrelated third parties.</strong></p>
      <h2>6. Retention, International Transfers &amp; Security Controls</h2>
      <p>We retain personal data only as long as necessary to provide services and comply with statutory financial, tax, and anti-fraud recordkeeping obligations. We protect data with HTTPS/TLS encryption in transit, salted password hashing, least-privilege access controls, and audit logging. Where cross-border processing occurs, appropriate contractual and technical safeguards apply.</p>
      <h2>7. Your Privacy Rights &amp; Contact</h2>
      <p>Subject to applicable law, you may request access to, correction of, export of, or deletion of your personal data, withdraw optional consent, or request account closure. To exercise your privacy rights, please contact us via:</p>
      ${s.contactListEnUS}
    `.trim()
  }

  return `
    <p><strong>${s.brand}</strong> 高度重视用户隐私与数据安全。本《隐私政策》说明我们在您访问网站、注册账号、下单购买及使用售后服务时如何收集、使用、保护和管理您的个人信息。</p>
    <h2>1. 我们收集的信息范围</h2>
    <ul>
      <li><strong>账号与身份认证信息：</strong>注册邮箱、经不可逆加密处理的密码哈希、登录账号名；若您使用 Google 或 Telegram 快捷登录，我们仅接收您授权的公开基础标识（如邮箱、昵称及第三方唯一标识）。</li>
      <li><strong>订单与履约信息：</strong>订单编号、商品规格、金额、币种、支付状态元数据、开票信息，以及您在代充/续费表单中主动提交的履约信息。</li>
      <li><strong>技术服务与安全风控日志：</strong>API 账号关联标识、浏览器与设备信息、IP 地址、请求时间戳以及防机器人校验数据（含 Cloudflare Turnstile 人机校验），用于防范账号盗用、欺诈交易和接口滥用。</li>
    </ul>
    <h2>2. 银行卡与支付安全边界</h2>
    <p><strong>重要声明：${s.brand} 绝不收集、传输、处理或存储您的完整银行卡号、到期日或 CVV/CVC 安全码。</strong>所有银行卡及其他支付凭证均由持牌第三方支付网关通过加密通道直接采集与处理；本平台仅保存脱敏交易参考号、支付渠道标识、订单金额与支付状态元数据，用于订单交付、财务对账和退款处理。</p>
    <h2>3. 信息使用目的</h2>
    <ul>
      <li>创建与维护您的账户、执行登录鉴权及两步验证（2FA）等安全防护措施。</li>
      <li>完成数字商品自动或人工履约、发送订单及验证码通知、受理质保与退款审核。</li>
      <li>开展反欺诈风控、故障排查以及履行适用法律法规下的财务合规义务。</li>
    </ul>
    <h2>4. Cookie 与本地存储</h2>
    <ul>
      <li><strong>必要认证与安全 Cookie：</strong>用于维持登录会话以及 <code>nt_trusted_device</code>（30 天受信任设备安全 Cookie，用于在常用设备免除重复二次邮箱核验）。</li>
      <li><strong>界面偏好存储：</strong>保存您选择的语言、深浅色主题和展示币种偏好，不进行跨站广告画像追踪。</li>
    </ul>
    <h2>5. 数据共享、委托处理与不出售承诺</h2>
    <p>我们仅在完成履约与保障服务运行所必需的最小范围内，向支付服务商、云基础设施（CDN/WAF）、事务邮件服务商及客服工具提供必要数据，并要求其履行严格的保密与安全责任。</p>
    <p><strong>我们明确承诺：绝不出售、出租或向无关第三方出借用户个人数据。</strong></p>
    <h2>6. 数据留存、跨境传输与安全措施</h2>
    <p>我们仅在实现服务目的及满足法定财务、税务和反欺诈留存要求期间保存相关数据，并采用全站 HTTPS/TLS 加密传输、密码加盐哈希存储、最小权限访问控制及日志审计等技术与管理措施保障数据安全。若涉及跨境数据处理，我们将采取加密与合规协议保障同等安全水平。</p>
    <h2>7. 您的隐私权利与联系渠道</h2>
    <p>依据适用隐私法律，您有权申请访问、更正、导出、删除您的个人数据，撤回非必要授权或申请注销账户。如需行使上述权利或咨询隐私事宜，请通过以下方式联系我们：</p>
    ${s.contactListZhCN}
  `.trim()
}

function buildUserAgreementHtml(locale: LegalLocale, s: ContactSnippets): string {
  if (locale === 'zh-TW') {
    return `
      <p>本《使用者註冊協議》係您與 <strong>${s.brand}</strong> 就建立、登入、使用及管理平台帳號所訂立之條款。本協議與<a href="/terms">《條款與細則》</a>、<a href="/privacy">《隱私政策》</a>及<a href="/refund-policy">《退款政策》</a>共同構成完整的服務協議體系。</p>
      <h2>1. 主體資格與授權</h2>
      <p>您確認在註冊或登入帳號時已具備所在司法管轄區規定的完全民事行為能力及法定成年年齡；如您代表企業、團隊或其他組織註冊，您確認已獲得該主體之正式授權並有權約束其遵守本協議。</p>
      <h2>2. 帳號註冊與第三方快捷登入規則</h2>
      <ul>
        <li><strong>信箱驗證註冊：</strong>您可透過有效信箱接收驗證碼並設定登入密碼完成註冊，並可在安全設定中配置符合規範的登入帳號名。</li>
        <li><strong>Google / Telegram 快捷登入：</strong>當您首次透過 Google 或 Telegram 授權登入時，系統將依第三方回傳之驗證識別自動建立或關聯平台帳號，以便查詢訂單、使用數位服務及管理資產。</li>
        <li>請確保您提供的信箱真實可接收通知，以便收取訂單憑證、驗證碼與售後進度。</li>
      </ul>
      <h2>3. 帳戶安全與憑證保管</h2>
      <ul>
        <li>您應妥善保管登入密碼、信箱權限、訂單憑證及 API Key，不得將帳號出租、出借、轉售或與無關第三方共享。</li>
        <li>我們強烈建議您於帳號安全中心開啟<strong>兩步驗證（2FA）</strong>並定期檢視受信任裝置清單；如發現未授權登入或憑證外洩，請立即修改密碼、移除異常裝置並聯絡客服協助處置。</li>
      </ul>
      <h2>4. 禁止行為清單</h2>
      <p>使用本平台帳號及服務期間，嚴禁從事以下行為：</p>
      <ul>
        <li>提交虛假身分資料、未經授權的第三方目標帳號資訊或冒用他人支付方式。</li>
        <li>使用自動化腳本惡意刷單、批量註冊垃圾帳號、掃描探測系統漏洞或干擾網站正常運作。</li>
        <li>在訂單已正常交付或未經溝通核實情況下發起詐欺性、惡意拒付（Friendly Fraud / Chargeback Abuse）。</li>
        <li>將透過本平台取得的數位帳號、憑證或 API 額度用於違法犯罪、侵權、濫發垃圾訊息或違反上游服務商規則之用途。</li>
      </ul>
      <h2>5. 風控核查、帳號限制與申訴通道</h2>
      <p>為保障平台與全體使用者資金安全，當系統偵測到異常交易、高風險裝置行為或疑似違規使用時，我們有權啟動額外身分核驗、暫緩交付、凍結或封禁相關帳號。若您認為風控處置存在誤判，可透過下方客服管道提供訂單號與說明提出申訴，我們將於 1–3 個工作日內覆核回覆。</p>
      <h2>6. 帳號註銷與合規留存</h2>
      <p>在確認無未結訂單、爭議款項及進行中售後的前提下，您可聯絡客服申請註銷帳號。帳號註銷後將停止提供登入與服務存取，但依據適用法律及支付清算規範必須保留的交易、財務與反詐欺稽核紀錄，將於法定期限內加密封存。</p>
      <h2>7. 聯絡與申訴管道</h2>
      ${s.contactListZhTW}
    `.trim()
  }

  if (locale === 'en-US') {
    return `
      <p>This User Registration Agreement governs the creation, sign-in, security, and use of your account on <strong>${s.brand}</strong>. Together with our <a href="/terms">Terms &amp; Conditions</a>, <a href="/privacy">Privacy Policy</a>, and <a href="/refund-policy">Refund Policy</a>, it forms the complete agreement between you and ${s.brand}.</p>
      <h2>1. Eligibility &amp; Authority</h2>
      <p>By registering or signing in, you represent that you have reached the legal age of majority and possess full legal capacity in your jurisdiction, or that you are duly authorized to bind a lawful business entity on whose behalf you act.</p>
      <h2>2. Registration &amp; Third-Party Quick Sign-In</h2>
      <ul>
        <li><strong>Email Verification Sign-Up:</strong> You may register with a valid email address, verification code, and password, and optionally configure a compliant sign-in username in account security settings.</li>
        <li><strong>Google &amp; Telegram Quick Sign-In:</strong> When signing in with Google or Telegram for the first time, our platform automatically provisions or links an account using your verified provider identity so you can manage orders, credentials, and API services seamlessly.</li>
        <li>You must maintain access to a valid email address to receive verification codes, delivery notices, and after-sales updates.</li>
      </ul>
      <h2>3. Account Security &amp; Credential Safeguarding</h2>
      <ul>
        <li>You are responsible for safeguarding your password, email inbox, delivered credentials, and API keys. Renting, lending, reselling, or sharing accounts with unauthorized third parties is strictly prohibited.</li>
        <li>We strongly recommend enabling <strong>two-factor authentication (2FA)</strong> and reviewing your trusted devices periodically. If you suspect unauthorized access or credential exposure, update your password immediately, revoke unrecognized sessions, and notify support.</li>
      </ul>
      <h2>4. Prohibited Conduct</h2>
      <p>You agree not to engage in any of the following prohibited activities:</p>
      <ul>
        <li>Submitting false identity details, unauthorized third-party target accounts, or payment instruments without cardholder authorization.</li>
        <li>Running automated abuse, bulk fake registrations, order-spamming, vulnerability scanning, or disrupting platform availability.</li>
        <li>Filing fraudulent or abusive payment disputes / chargebacks (friendly fraud) for legitimately delivered orders without first allowing support to investigate.</li>
        <li>Using delivered digital accounts, credentials, or API quotas for unlawful activities or in violation of upstream provider terms.</li>
      </ul>
      <h2>5. Risk Controls, Suspension &amp; Appeals</h2>
      <p>To protect users and payment integrity, we may trigger additional verification, temporarily hold fulfillment, or restrict/suspend accounts exhibiting suspicious or policy-violating activity. If you believe an action was taken in error, contact support with your account email and order reference for review within 1–3 business days.</p>
      <h2>6. Account Closure &amp; Statutory Recordkeeping</h2>
      <p>Once all active orders, refunds, and payment disputes are settled, you may request account closure via customer support. Upon closure, account login and services terminate, while transaction, accounting, and anti-fraud records required by law or payment-network rules are securely archived for the statutory retention period.</p>
      <h2>7. Contact &amp; Appeals</h2>
      ${s.contactListEnUS}
    `.trim()
  }

  return `
    <p>本《用户注册协议》是您与 <strong>${s.brand}</strong> 就创建、登录、使用与管理平台账户订立的条款。本协议与<a href="/terms">《条款与细则》</a>、<a href="/privacy">《隐私政策》</a>和<a href="/refund-policy">《退款政策》</a>共同构成完整的服务协议体系。</p>
    <h2>1. 主体资格与授权</h2>
    <p>您在注册或登录账户时确认已具备所在司法辖区规定的完全民事行为能力及法定成年年龄；如您代表企业、团队或其他合法组织注册，您确认已获得该主体的正式授权，并有权代表其遵守本协议。</p>
    <h2>2. 账号注册与快捷登录规则</h2>
    <ul>
      <li><strong>邮箱验证注册：</strong>您可通过有效邮箱接收验证码并设置登录密码完成注册，并在账户安全设置中配置符合规范的登录账号名。</li>
      <li><strong>Google / Telegram 快捷登录：</strong>当您首次通过 Google 或 Telegram 授权登录时，系统将根据第三方验证标识自动创建或绑定平台账户，方便您查询订单、领取数字凭证与管理服务。</li>
      <li>请确保绑定邮箱有效可用，以便及时接收登录验证码、交付通知与售后审核结果。</li>
    </ul>
    <h2>3. 账户安全与凭证保管</h2>
    <ul>
      <li>您应妥善保管登录密码、邮箱访问权限、订单凭证及 API Key，禁止出租、出借、转售或与他人共享账户。</li>
      <li>我们强烈建议您在账户安全页面启用<strong>两步验证（2FA）</strong>并定期核查受信任设备；如怀疑凭证泄露或遭遇未授权访问，请立即修改密码、踢出异常设备并联系客服协助处理。</li>
    </ul>
    <h2>4. 禁止行为清单</h2>
    <p>使用本平台账户与服务期间，严禁从事以下行为：</p>
    <ul>
      <li>提交虚假信息、未经授权的第三方目标账号资料，或未经持卡人授权使用他人支付工具。</li>
      <li>使用自动化脚本恶意刷单、批量注册虚假账号、探测攻击系统漏洞或干扰平台正常运行。</li>
      <li>在订单已正常交付或未经客服沟通核查的情况下，发起欺诈性或恶意拒付（Friendly Fraud）。</li>
      <li>将通过本平台获取的成品账号、数字凭证或 API 额度用于违法违规、侵权或违反上游服务商规则的用途。</li>
    </ul>
    <h2>5. 风控核查、账号处置与申诉通道</h2>
    <p>为维护平台与全体用户资金安全，当系统识别到异常交易、高风险登录或涉嫌违规行为时，我们有权采取额外核验、暂缓履约、限制功能、冻结或封禁账户等风控措施。如您认为风控处置有误，可通过下方客服渠道附订单号与说明提交申诉，我们将在 1–3 个工作日内复核并反馈。</p>
    <h2>6. 账号注销与合规留存</h2>
    <p>在无未结订单、未决售后及支付争议的前提下，您可通过客服渠道申请注销账号。注销完成后账号将停止登录与服务访问，但依法或依支付清算规范必须留存的交易、财务与反欺诈对账记录将在法定期限内加密封存。</p>
    <h2>7. 联系与申诉渠道</h2>
    ${s.contactListZhCN}
  `.trim()
}

function buildRefundHtml(locale: LegalLocale, s: ContactSnippets): string {
  if (locale === 'zh-TW') {
    return `
      <p><strong>${s.brand}</strong> 致力於提供透明、公平且高效的售後與退款保障。我們不會對數位商品採取一刀切拒退做法；凡符合下列條件的訂單，均可申請補發、更換或原路退款。</p>
      <h2>1. 支援全額或按規退款的情形</h2>
      <ul>
        <li><strong>未成功交付 / 儲值失敗（100% 全額原路退回）：</strong>因庫存不足、上游介面異常或平台履約原因未能完成交付，或代充/續費明確失敗的訂單，支援 100% 全額原路退回。</li>
        <li><strong>重複扣款 / 支付異常（100% 全額原路退回）：</strong>經核實同一筆交易出現重複扣款，或支付已成功但系統未產生有效訂單的，我們對多扣或異常款項提供 100% 全額原路退回。</li>
        <li><strong>交付即失效 / 質保期內非違規故障：</strong>成品帳號或數位憑證於首次交付即無法使用，或在商品頁明確標註的質保期內（如適用商品之 30 天質保）發生非使用者違規導致的故障時，我們優先提供免費補發或更換；無法修復或無可用庫存的，將按規則提供全額或按未消費週期比例退款。</li>
        <li><strong>AI API 套餐與額度：</strong>尚未開通或未產生任何呼叫消耗的套餐/額度經核驗支援全額退款；若因平台側持續服務中斷導致無法正常使用，將按未使用額度比例核算退款。</li>
      </ul>
      <h2>2. 原則上不予退款或需人工覆核的情形</h2>
      <ul>
        <li>卡密、兌換碼、數位憑證或成品帳號已正常交付，且已被查看、兌換或實際使用。</li>
        <li>代充或續費服務已成功到帳至使用者提交指定的目標帳號。</li>
        <li>因使用者填寫錯誤目標帳號、自行外洩憑證/API Key，或因自身違反上游服務商使用規範導致的封號或損失。</li>
        <li>超過訂單支付後 <strong>30 天</strong>（或商品詳情頁明確標註的質保期）才提出的售後退款申請。</li>
      </ul>
      <h2>3. 退款申請方式與審核時效</h2>
      <ul>
        <li><strong>申請路徑：</strong>登入會員請前往 <a href="/me/orders">我的訂單</a>，訪客買家請前往 <a href="/guest/orders">訪客訂單查詢</a>，${s.emailInlineZhTW}，並提供<strong>訂單編號、下單信箱、支付時間及問題說明（如有異常畫面截圖請一併附上）</strong>。</li>
        <li><strong>回應與審核時效：</strong>我們將於${s.hoursInlineZhTW} <strong>24 小時內回應</strong>您的售後請求，並通常在 <strong>1–3 個工作日</strong>內完成核查與退款審核通知。</li>
      </ul>
      <h2>4. 原路退回與銀行卡到帳週期</h2>
      <ul>
        <li>退款審核通過後，款項預設<strong>原路退回至原支付方式</strong>（原銀行卡或原支付通道）。若個別支付通道因技術規則不支援原路退回，我們將主動與您協商合規的替代退款方式。</li>
        <li>銀行卡（Visa / Mastercard 等）退款經持牌支付閘道發起後，實際入帳時間取決於發卡銀行清算進度，通常需 <strong>5–15 個工作日</strong>（少數跨國發卡行可能順延至下一帳單週期）。</li>
      </ul>
      <h2>5. 爭議處理與拒付（Chargeback）前溝通</h2>
      <p>如您對訂單扣款、交付狀態或退款進度有任何疑問，懇請在向發卡銀行或支付機構發起<strong>拒付（Chargeback）</strong>之前優先透過以下管道聯絡客服。我們將在 1–3 個工作日內優先核實並給出明確解決方案，相較銀行爭議流程能更快速保障您的權益。</p>
      ${s.contactListZhTW}
    `.trim()
  }

  if (locale === 'en-US') {
    return `
      <p><strong>${s.brand}</strong> is committed to fair, transparent, and timely after-sales resolution. We do not impose a blanket no-refund stance on digital goods; eligible orders qualify for replacement or original-method refund under the rules below.</p>
      <h2>1. Eligible Refund Scenarios</h2>
      <ul>
        <li><strong>Undelivered Orders / Failed Top-Ups (100% Full Refund):</strong> Orders that fail to deliver or cannot be topped up due to inventory, upstream, or platform issues qualify for a <strong>100% full refund to the original payment method</strong>.</li>
        <li><strong>Duplicate Charges / Payment Errors (100% Full Refund):</strong> Verified duplicate charges or payments completed without generating a valid order are refunded <strong>100% in full to the original payment method</strong>.</li>
        <li><strong>Dead-on-Arrival / Warranty-Period Defects:</strong> If a digital account or credential is invalid upon initial delivery, or fails within the product page's stated warranty period due to non-violation causes, we prioritize immediate replacement; if repair or replacement is unavailable, we issue a full or prorated refund for the unused period.</li>
        <li><strong>AI API Plans &amp; Credits:</strong> Unactivated or completely unused API plans/credits are eligible for a full refund upon verification. In the event of prolonged platform-side service unavailability, refunds are calculated proportionally based on unused quota.</li>
      </ul>
      <h2>2. Non-Refundable or Manual-Review Cases</h2>
      <ul>
        <li>Digital keys, redemption codes, or ready-to-use accounts that have been successfully delivered and viewed, redeemed, or consumed.</li>
        <li>Account top-up or subscription renewal services that have been successfully credited to the target account submitted by the customer.</li>
        <li>Losses or suspensions caused by an incorrect target account provided by the customer, credential/API key leakage, or violation of upstream provider terms.</li>
        <li>Requests submitted more than <strong>30 days</strong> after payment (or beyond the explicit warranty window stated on the product page).</li>
      </ul>
      <h2>3. How to Request a Refund &amp; Review Timeframe</h2>
      <ul>
        <li><strong>How to Apply:</strong> Signed-in members may submit an inquiry via <a href="/me/orders">My Orders</a>, guests may use <a href="/guest/orders">Guest Order Lookup</a>, ${s.emailInlineEnUS}, providing your <strong>order number, checkout email, payment timestamp, and issue description (with screenshots where applicable)</strong>.</li>
        <li><strong>Response &amp; Review SLA:</strong> We respond within <strong>24 hours</strong> ${s.hoursInlineEnUS} and typically complete review and notify you of the outcome within <strong>1–3 business days</strong>.</li>
      </ul>
      <h2>4. Original Payment Method &amp; Card Settlement Timeline</h2>
      <ul>
        <li>Approved refunds are returned by default to the <strong>original payment method</strong> (the same payment card or payment rail used at checkout). If a specific payment rail does not technically support return-to-source refunds, we will coordinate a compliant alternative with you.</li>
        <li>Once initiated through our licensed payment gateway, bank card refunds (Visa / Mastercard) typically settle within <strong>5–15 business days</strong> depending on your issuing bank's clearing cycle (some international issuers may reflect the credit on the next billing statement).</li>
      </ul>
      <h2>5. Dispute Resolution &amp; Contact Before Chargeback</h2>
      <p>If you have any questions about a charge, delivery, or refund status, please contact our support team <strong>before initiating a card chargeback</strong> with your issuing bank. We prioritize direct resolution within 1–3 business days, which is substantially faster than formal bank dispute arbitration.</p>
      ${s.contactListEnUS}
    `.trim()
  }

  return `
    <p><strong>${s.brand}</strong> 致力于提供透明、公平、高效的售后与退款保障。我们不采取一刀切拒退政策；凡符合以下情形的订单，均可申请免费补发、更换或原路退款。</p>
    <h2>1. 支持全额或按规退款的情形</h2>
    <ul>
      <li><strong>未成功交付 / 充值失败（100% 全额原路退回）：</strong>因库存不足、上游异常或平台原因未能完成交付，或代充/续费明确失败的订单，支持 <strong>100% 全额原路退回</strong>。</li>
      <li><strong>重复扣款 / 支付异常（100% 全额原路退回）：</strong>经核实同一订单存在重复扣款，或支付已成功但系统未生成有效订单的，对多扣或异常款项予以 <strong>100% 全额原路退回</strong>。</li>
      <li><strong>交付即失效 / 质保期内非违规故障：</strong>成品账号或数字凭证在首次交付时即无法使用，或在商品页明确标注的质保期内（如适用商品的 30 天质保）发生非用户违规原因导致的故障，我们优先安排补发或更换；无法修复或暂无库存的，按规则予以全额或按未消费周期比例退款。</li>
      <li><strong>AI API 套餐与额度：</strong>尚未开通或未产生任何调用消耗的套餐/额度经核验支持全额退回；若因平台侧持续服务中断导致无法使用，按未使用额度比例核算退款。</li>
    </ul>
    <h2>2. 原则上不予退款或需人工复核的情形</h2>
    <ul>
      <li>卡密、兑换码、数字凭证或成品账号已成功交付且已被查看、兑换或实际使用。</li>
      <li>代充或续费服务已成功到账至用户指定的目标账号。</li>
      <li>因用户错填目标账号、自行泄露凭据/API Key 或自身违反上游服务商规则导致的账号封禁或损失。</li>
      <li>超过订单支付后 <strong>30 天</strong>（或商品详情页明确标注质保期）后提出的售后退款申请。</li>
    </ul>
    <h2>3. 退款申请方式与审核时效</h2>
    <ul>
      <li><strong>申请入口：</strong>已登录会员请前往 <a href="/me/orders">个人中心 / 我的订单</a>，游客请前往 <a href="/guest/orders">游客订单查询</a>，${s.emailInlineZhCN}，附上<strong>订单号、下单邮箱、支付时间及问题描述（如有报错截图请一并提供）</strong>。</li>
      <li><strong>响应与审核时效：</strong>我们承诺在${s.hoursInlineZhCN} <strong>24 小时内响应</strong>，并在通常 <strong>1–3 个工作日</strong>内完成核查审核与结果通知。</li>
    </ul>
    <h2>4. 原路退回与银行卡到账周期</h2>
    <ul>
      <li>审核通过后，退款默认<strong>原路退回至原支付方式</strong>（原银行卡或原支付渠道）；若个别支付通道因技术限制不支持原路退回，平台将与您协商合规替代退款路径。</li>
      <li>银行卡（Visa / Mastercard 等）退款经持牌支付网关发起后，具体到账时间视发卡银行清算速度而定，通常需 <strong>5–15 个工作日</strong>（少数跨国发卡行可能需要顺延至下一账单周期）。</li>
    </ul>
    <h2>5. 争议处理与拒付（Chargeback）前优先沟通</h2>
    <p>如您对任何扣款、订单交付或退款进度存在疑问，请在向发卡银行或支付机构发起<strong>拒付（Chargeback）</strong>前优先通过下方渠道联系平台客服。我们将优先核查并在 1–3 个工作日内给出明确解决方案，比银行拒付仲裁更快速地保障您的合法权益。</p>
    ${s.contactListZhCN}
  `.trim()
}

export function buildDefaultLegalHtml(
  type: LegalType,
  locale: unknown,
  context: LegalRuntimeContext,
): string {
  const normalizedLocale = normalizeLegalLocale(locale)
  const snippets = buildContactSnippets(context)

  switch (type) {
    case 'terms':
      return buildTermsHtml(normalizedLocale, snippets)
    case 'privacy':
      return buildPrivacyHtml(normalizedLocale, snippets)
    case 'user_agreement':
      return buildUserAgreementHtml(normalizedLocale, snippets)
    case 'refund':
      return buildRefundHtml(normalizedLocale, snippets)
  }
}
