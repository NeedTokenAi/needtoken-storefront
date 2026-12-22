<template>
  <div class="email-entry theme-auth-page">
    <div class="entry-shell">
      <section class="entry-card" aria-labelledby="entry-title">
        <div
          v-if="showModeTabs"
          class="mode-tabs"
          role="tablist"
          :aria-label="t('needtoken.emailAuth.title')"
        >
          <button
            type="button"
            role="tab"
            :aria-selected="mode === 'login'"
            :class="{ active: mode === 'login' }"
            @click="switchMode('login')"
          >{{ t('needtoken.emailAuth.tabLogin') }}</button>
          <button
            type="button"
            role="tab"
            :aria-selected="mode === 'register'"
            :class="{ active: mode === 'register' }"
            @click="switchMode('register')"
          >{{ t('needtoken.emailAuth.tabRegister') }}</button>
        </div>

        <header>
          <h1 id="entry-title">{{ t(titleKey) }}</h1>
          <p>{{ subtitleText }}</p>
        </header>

        <div v-if="stage === 'register_complete'" class="email-chip">
          <Mail :size="16" aria-hidden="true" />
          <span>{{ email }}</span>
          <button type="button" @click="backToRegisterEmail">{{ t('needtoken.emailAuth.change') }}</button>
        </div>

        <div v-if="message" role="alert" class="entry-error">
          <p>{{ message }}</p>
          <button
            v-if="emailExistsHint"
            type="button"
            class="entry-inline-action"
            @click="switchMode('login')"
          >{{ t('needtoken.emailAuth.emailExistsSwitch') }}</button>
        </div>
        <p v-if="login.info" role="status" class="entry-info">{{ login.info }}</p>

        <!-- 快捷第三方登录区（置于邮箱表单上方，使用 v-show 避免切换登录/注册 Tab 时重建官方组件） -->
        <div v-show="showSocialSection" class="social-area">
          <div
            v-if="login.showThirdPartyLogin"
            class="social-actions"
          >
            <button
              v-if="login.showTelegramWidgetCustomButton"
              type="button"
              class="social-tg-btn"
              :disabled="login.userAuthStore.loading"
              @click="startTelegramWidgetLogin"
            >
              <svg class="social-tg-icon" viewBox="0 0 24 24" fill="currentColor" aria-hidden="true">
                <path d="M12 2C6.477 2 2 6.477 2 12s4.477 10 10 10 10-4.477 10-10S17.523 2 12 2Zm4.636 6.824-1.584 7.463c-.12.53-.432.662-.875.412l-2.418-1.782-1.167 1.123c-.129.13-.237.237-.486.237l.174-2.463 4.483-4.05c.195-.174-.042-.27-.302-.096l-5.541 3.49-2.386-.747c-.519-.162-.528-.519.108-.768l9.323-3.593c.432-.162.81.096.675.774Z" />
              </svg>
              <span>{{ t('needtoken.emailAuth.telegramShort') }}</span>
            </button>
            <button
              v-else-if="login.showTelegramOidc"
              type="button"
              class="social-tg-btn"
              :disabled="login.userAuthStore.loading"
              @click="startTelegramOidc"
            >
              <svg class="social-tg-icon" viewBox="0 0 24 24" fill="currentColor" aria-hidden="true">
                <path d="M12 2C6.477 2 2 6.477 2 12s4.477 10 10 10 10-4.477 10-10S17.523 2 12 2Zm4.636 6.824-1.584 7.463c-.12.53-.432.662-.875.412l-2.418-1.782-1.167 1.123c-.129.13-.237.237-.486.237l.174-2.463 4.483-4.05c.195-.174-.042-.27-.302-.096l-5.541 3.49-2.386-.747c-.519-.162-.528-.519.108-.768l9.323-3.593c.432-.162.81.096.675.774Z" />
              </svg>
              <span>{{ t('needtoken.emailAuth.telegramShort') }}</span>
            </button>
            <div v-else-if="login.showTelegramWidget" class="telegram-widget-slot">
              <div
                class="social-iframe-wrap"
                :inert="!consentAccepted"
                :aria-hidden="!consentAccepted ? 'true' : undefined"
              >
                <div ref="telegramWidgetRef" class="telegram-widget"></div>
              </div>
              <button
                v-if="!consentAccepted && !login.userAuthStore.loading"
                type="button"
                class="social-consent-overlay"
                :aria-label="t('needtoken.emailAuth.consentOverlayTelegram')"
                @click="handleBlockedSocialAction"
              ></button>
            </div>
            <p v-else-if="login.showMiniAppLoginHint" class="field-hint social-miniapp-hint">
              {{ t(login.attemptingMiniAppLogin ? 'auth.login.telegramMiniAppLoggingIn' : 'auth.login.telegramMiniAppHint') }}
            </p>

            <div v-if="login.showGoogleLogin" class="social-google">
              <div
                class="social-iframe-wrap"
                :inert="!consentAccepted"
                :aria-hidden="!consentAccepted ? 'true' : undefined"
              >
                <GoogleIdentityButton
                  :client-id="login.googleClientID"
                  :locale="login.googleButtonLocale"
                  :ux-mode="login.googleIdentityUXMode"
                  :login-uri="login.googleRedirectLoginURI"
                  :prepare-redirect="login.prepareGoogleRedirectLogin"
                  :disabled="login.userAuthStore.loading"
                  :loading-label="t('auth.login.googleLoading')"
                  @credential="handleGoogleCredential"
                  @error="login.handleGoogleScriptError"
                />
              </div>
              <button
                v-if="!consentAccepted && !login.userAuthStore.loading"
                type="button"
                class="social-consent-overlay"
                :aria-label="t('needtoken.emailAuth.consentOverlayGoogle')"
                @click="handleBlockedSocialAction"
              ></button>
            </div>
          </div>

          <button
            v-if="login.showTelegramMiniAppEntry"
            type="button"
            class="social-miniapp-link"
            @click="openTelegramMiniAppEntry"
          >{{ t('auth.login.telegramMiniAppEntryAction') }}</button>

          <div v-if="login.showThirdPartyLogin" class="social-divider">
            <span>{{ t('needtoken.emailAuth.orWithEmail') }}</span>
          </div>
        </div>

        <!-- 1. 密码登录（默认主入口：受信任环境一次直接登录；环境变更时自动触发邮箱验证） -->
        <form v-if="stage === 'login'" @submit.prevent="submitLogin">
          <div class="field-group">
            <label for="entry-login-email">{{ t('auth.login.accountOrEmailLabel') }}</label>
            <input
              id="entry-login-email"
              v-model="email"
              type="text"
              autocomplete="username"
              autocorrect="off"
              autocapitalize="none"
              spellcheck="false"
              maxlength="254"
              required
              :placeholder="t('auth.login.accountOrEmailPlaceholder')"
              :disabled="login.userAuthStore.loading"
            />
          </div>

          <div class="field-group">
            <label for="entry-password">{{ t('auth.login.passwordLabel') }}</label>
            <div class="password-field">
              <input
                id="entry-password"
                v-model="login.password"
                :type="login.showPassword ? 'text' : 'password'"
                autocomplete="current-password"
                required
                :placeholder="t('auth.login.passwordPlaceholder')"
                :disabled="login.userAuthStore.loading"
              />
              <button
                type="button"
                :aria-pressed="login.showPassword"
                :aria-label="t(login.showPassword ? 'auth.common.hidePassword' : 'auth.common.showPassword')"
                @click="login.showPassword = !login.showPassword"
              ><EyeOff v-if="login.showPassword" :size="17" aria-hidden="true" /><Eye v-else :size="17" aria-hidden="true" /></button>
            </div>
          </div>

          <div v-if="login.loginCaptchaEnabled" class="captcha-field">
            <ImageCaptcha
              v-if="login.captchaProvider === 'image'"
              ref="loginImageRef"
              v-model="login.captchaPayload"
              :disabled="login.userAuthStore.loading"
              @config-stale="login.handleCaptchaConfigStale"
            />
            <TurnstileCaptcha
              v-else-if="login.captchaProvider === 'turnstile'"
              ref="loginTurnstileRef"
              v-model="login.turnstileToken"
              :site-key="login.turnstileSiteKey"
              :disabled="login.userAuthStore.loading"
            />
          </div>

          <div class="form-options">
            <label class="check-label"><input v-model="login.rememberMe" type="checkbox" />{{ t('auth.login.rememberMe') }}</label>
            <router-link v-if="login.emailVerificationEnabled" to="/auth/forgot">{{ t('auth.login.forgot') }}</router-link>
          </div>

          <AuthConsentCheckbox
            v-model="consentAccepted"
            :error-visible="consentError"
            :attention-tick="consentAttentionTick"
            :disabled="login.userAuthStore.loading"
          />

          <button class="entry-primary" type="submit" :disabled="login.userAuthStore.loading">
            {{ login.userAuthStore.loading ? t('auth.login.submitting') : t('auth.login.submit') }}<ArrowRight :size="17" aria-hidden="true" />
          </button>
        </form>

        <!-- 2. 登录环境变更：邮箱安全验证码核验（验证通过后记住当前设备 30 天并完成登录） -->
        <form v-else-if="stage === 'login_email_verify'" @submit.prevent="login.handleVerifyLoginEmail">
          <p class="field-hint">{{ t('auth.login.totp.countdown', { seconds: login.challengeRemainingSeconds }) }}</p>
          <div class="field-group">
            <label for="entry-env-code">{{ t('auth.login.emailVerify.codeLabel') }}</label>
            <input
              id="entry-env-code"
              v-model="login.emailVerifyCode"
              class="code-input"
              inputmode="numeric"
              pattern="[0-9]{4,10}"
              autocomplete="one-time-code"
              autocorrect="off"
              autocapitalize="none"
              spellcheck="false"
              maxlength="10"
              required
              :placeholder="t('auth.login.emailVerify.codePlaceholder')"
              :disabled="login.userAuthStore.loading"
            />
          </div>
          <p class="field-hint">{{ t('auth.login.emailVerify.deviceTrustHint') }}</p>
          <button class="entry-primary" type="submit" :disabled="login.userAuthStore.loading">
            {{ login.userAuthStore.loading ? t('auth.login.emailVerify.verifying') : t('auth.login.emailVerify.submit') }}<ArrowRight :size="17" aria-hidden="true" />
          </button>
          <button
            type="button"
            class="entry-text"
            :disabled="login.emailVerifyResending || login.emailVerifyResendCountdown > 0"
            @click="login.handleResendLoginEmail"
          >{{ login.emailVerifyResendCountdown > 0 ? t('auth.login.emailVerify.resendCountdown', { seconds: login.emailVerifyResendCountdown }) : t('auth.login.emailVerify.resend') }}</button>
          <button type="button" class="entry-text" @click="cancelSecondaryStep">{{ t('auth.login.emailVerify.cancel') }}</button>
        </form>

        <!-- 3. 两步验证 TOTP（已启用 2FA 的账号直接走 TOTP，通过后同样记住当前设备） -->
        <form v-else-if="stage === 'totp'" @submit.prevent="login.handleVerify2FA">
          <p class="field-hint">{{ t('auth.login.totp.countdown', { seconds: login.challengeRemainingSeconds }) }}</p>
          <div class="field-group">
            <label for="entry-totp">{{ t(login.totpMode === 'code' ? 'auth.login.totp.codeLabel' : 'auth.login.totp.recoveryLabel') }}</label>
            <input
              v-if="login.totpMode === 'code'"
              id="entry-totp"
              v-model="login.totpCode"
              class="code-input"
              inputmode="numeric"
              autocomplete="one-time-code"
              autocorrect="off"
              autocapitalize="none"
              spellcheck="false"
              maxlength="6"
              required
              :placeholder="t('auth.login.totp.codePlaceholder')"
            />
            <input
              v-else
              id="entry-totp"
              v-model="login.recoveryCode"
              autocomplete="off"
              autocorrect="off"
              autocapitalize="none"
              spellcheck="false"
              required
              :placeholder="t('auth.login.totp.recoveryPlaceholder')"
            />
          </div>
          <button class="entry-primary" type="submit" :disabled="login.userAuthStore.loading">
            {{ login.userAuthStore.loading ? t('auth.login.totp.verifying') : t('auth.login.totp.submit') }}
          </button>
          <button type="button" class="entry-text" @click="login.totpMode = login.totpMode === 'code' ? 'recovery' : 'code'">
            {{ t(login.totpMode === 'code' ? 'auth.login.totp.useRecovery' : 'auth.login.totp.useCode') }}
          </button>
          <button type="button" class="entry-text" @click="cancelSecondaryStep">{{ t('auth.login.totp.cancel') }}</button>
        </form>

        <!-- 4. 新用户注册 Step 1：验证邮箱（发送验证码） -->
        <form v-else-if="stage === 'register_email'" @submit.prevent="sendRegisterCode">
          <div class="field-group">
            <label for="entry-register-email">{{ t('auth.login.emailLabel') }}</label>
            <input
              id="entry-register-email"
              v-model="email"
              type="email"
              autocomplete="email"
              autocorrect="off"
              autocapitalize="none"
              spellcheck="false"
              maxlength="254"
              required
              :placeholder="t('auth.login.emailPlaceholder')"
              :disabled="busy"
            />
          </div>
          <div v-if="registration.inviteOnlyEnabled" class="field-group">
            <label for="entry-register-invite">{{ t('auth.invite.codeLabel') }}</label>
            <input
              id="entry-register-invite"
              v-model="registration.inviteCode"
              autocomplete="off"
              autocorrect="off"
              autocapitalize="none"
              spellcheck="false"
              required
              :placeholder="t('auth.invite.codePlaceholder')"
              :disabled="busy"
            />
          </div>
          <div v-if="sendCaptchaEnabled" class="captcha-field">
            <ImageCaptcha v-if="provider === 'image'" ref="sendImageRef" v-model="sendCaptcha" :disabled="busy" @config-stale="captchaStale" />
            <TurnstileCaptcha v-else-if="provider === 'turnstile'" ref="sendTurnstileRef" v-model="sendTurnstileToken" :site-key="sendSiteKey" :disabled="busy" />
          </div>
          <AuthConsentCheckbox
            v-model="consentAccepted"
            :error-visible="consentError"
            :attention-tick="consentAttentionTick"
            :disabled="busy"
          />
          <button class="entry-primary" type="submit" :disabled="busy || countdown > 0 || !registration.registrationEnabled">
            {{ busy ? t('needtoken.emailAuth.sending') : countdown > 0 ? t('auth.common.countdown', { seconds: countdown }) : t('needtoken.emailAuth.sendRegisterCode') }}<ArrowRight :size="17" aria-hidden="true" />
          </button>
        </form>

        <!-- 5. 新用户注册 Step 2：输入邮箱验证码 + 设置登录密码，一键注册并直接登录 -->
        <form v-else-if="stage === 'register_complete'" @submit.prevent="submitRegister">
          <div class="field-group">
            <label for="entry-reg-code">{{ t('auth.register.codeLabel') }}</label>
            <input
              id="entry-reg-code"
              v-model="registration.code"
              class="code-input"
              inputmode="numeric"
              pattern="[0-9]{4,10}"
              autocomplete="one-time-code"
              autocorrect="off"
              autocapitalize="none"
              spellcheck="false"
              maxlength="10"
              required
              :placeholder="t('needtoken.emailAuth.codePlaceholder')"
              :disabled="registration.userAuthStore.loading"
            />
            <p class="field-hint">{{ t('needtoken.emailAuth.codeHint') }}</p>
          </div>

          <div class="field-group">
            <label for="entry-new-password">{{ t('needtoken.emailAuth.newPassword') }}</label>
            <div class="password-field">
              <input
                id="entry-new-password"
                v-model="registration.password"
                :type="registration.showPassword ? 'text' : 'password'"
                autocomplete="new-password"
                minlength="6"
                required
                :placeholder="t('auth.register.passwordPlaceholder')"
                :disabled="registration.userAuthStore.loading"
              />
              <button
                type="button"
                :aria-pressed="registration.showPassword"
                :aria-label="t(registration.showPassword ? 'auth.common.hidePassword' : 'auth.common.showPassword')"
                @click="registration.showPassword = !registration.showPassword"
              ><EyeOff v-if="registration.showPassword" :size="17" aria-hidden="true" /><Eye v-else :size="17" aria-hidden="true" /></button>
            </div>
            <p v-if="registration.formValidation.getError('password')" class="field-error">{{ registration.formValidation.getError('password') }}</p>
            <p v-else-if="registration.password" class="field-hint">{{ t(`formValidation.passwordStrength.${registration.passwordStrength}`) }}</p>
          </div>

          <div v-if="registration.inviteOnlyEnabled" class="field-group">
            <label for="entry-invite">{{ t('auth.invite.codeLabel') }}</label>
            <input id="entry-invite" v-model="registration.inviteCode" autocomplete="off" autocorrect="off" autocapitalize="none" spellcheck="false" required :placeholder="t('auth.invite.codePlaceholder')" />
          </div>

          <label class="check-label setup-choice">
            <input v-model="setupTwoFactor" type="checkbox" />
            <span>{{ t('needtoken.emailAuth.setupTwoFactor') }}<small>{{ t('needtoken.emailAuth.setupTwoFactorHint') }}</small></span>
            <ShieldCheck :size="19" aria-hidden="true" />
          </label>
          <AuthConsentCheckbox
            v-model="consentAccepted"
            :error-visible="consentError"
            :attention-tick="consentAttentionTick"
            :disabled="registration.userAuthStore.loading"
          />

          <button class="entry-primary" type="submit" :disabled="registration.userAuthStore.loading || !registration.registrationEnabled">
            {{ registration.userAuthStore.loading ? t('auth.register.creating') : t('needtoken.emailAuth.submitRegister') }}<ArrowRight :size="17" aria-hidden="true" />
          </button>

          <div v-if="sendCaptchaEnabled && countdown === 0" class="captcha-field">
            <ImageCaptcha v-if="provider === 'image'" ref="sendImageRef" v-model="sendCaptcha" :disabled="busy" @config-stale="captchaStale" />
            <TurnstileCaptcha v-else-if="provider === 'turnstile'" ref="sendTurnstileRef" v-model="sendTurnstileToken" :site-key="sendSiteKey" :disabled="busy" />
          </div>
          <button type="button" class="entry-text" :disabled="busy || countdown > 0" @click="sendRegisterCode">
            {{ countdown > 0 ? t('auth.common.countdown', { seconds: countdown }) : t('needtoken.emailAuth.resend') }}
          </button>
        </form>

        <!-- 6. 未开启邮箱验证时的直接注册 -->
        <form v-else-if="stage === 'register_direct'" @submit.prevent="submitRegister">
          <div class="field-group">
            <label for="entry-direct-email">{{ t('auth.login.emailLabel') }}</label>
            <input
              id="entry-direct-email"
              v-model="email"
              type="email"
              autocomplete="email"
              autocorrect="off"
              autocapitalize="none"
              spellcheck="false"
              maxlength="254"
              required
              :placeholder="t('auth.login.emailPlaceholder')"
              :disabled="registration.userAuthStore.loading"
            />
          </div>
          <div class="field-group">
            <label for="entry-direct-password">{{ t('needtoken.emailAuth.newPassword') }}</label>
            <div class="password-field">
              <input
                id="entry-direct-password"
                v-model="registration.password"
                :type="registration.showPassword ? 'text' : 'password'"
                autocomplete="new-password"
                minlength="6"
                required
                :placeholder="t('auth.register.passwordPlaceholder')"
                :disabled="registration.userAuthStore.loading"
              />
              <button
                type="button"
                :aria-pressed="registration.showPassword"
                :aria-label="t(registration.showPassword ? 'auth.common.hidePassword' : 'auth.common.showPassword')"
                @click="registration.showPassword = !registration.showPassword"
              ><EyeOff v-if="registration.showPassword" :size="17" aria-hidden="true" /><Eye v-else :size="17" aria-hidden="true" /></button>
            </div>
          </div>
          <div v-if="registration.inviteOnlyEnabled" class="field-group">
            <label for="entry-direct-invite">{{ t('auth.invite.codeLabel') }}</label>
            <input id="entry-direct-invite" v-model="registration.inviteCode" autocomplete="off" autocorrect="off" autocapitalize="none" spellcheck="false" required :placeholder="t('auth.invite.codePlaceholder')" />
          </div>
          <div v-if="sendCaptchaEnabled" class="captcha-field">
            <ImageCaptcha v-if="provider === 'image'" ref="sendImageRef" v-model="sendCaptcha" :disabled="registration.userAuthStore.loading" @config-stale="captchaStale" />
            <TurnstileCaptcha v-else-if="provider === 'turnstile'" ref="sendTurnstileRef" v-model="sendTurnstileToken" :site-key="sendSiteKey" :disabled="registration.userAuthStore.loading" />
          </div>
          <label class="check-label setup-choice">
            <input v-model="setupTwoFactor" type="checkbox" />
            <span>{{ t('needtoken.emailAuth.setupTwoFactor') }}<small>{{ t('needtoken.emailAuth.setupTwoFactorHint') }}</small></span>
            <ShieldCheck :size="19" aria-hidden="true" />
          </label>
          <AuthConsentCheckbox
            v-model="consentAccepted"
            :error-visible="consentError"
            :attention-tick="consentAttentionTick"
            :disabled="registration.userAuthStore.loading"
          />
          <button class="entry-primary" type="submit" :disabled="registration.userAuthStore.loading || !registration.registrationEnabled">
            {{ registration.userAuthStore.loading ? t('auth.register.creating') : t('needtoken.emailAuth.submitRegister') }}<ArrowRight :size="17" aria-hidden="true" />
          </button>
        </form>

        <p class="entry-security"><LockKeyhole :size="12" aria-hidden="true" />{{ t('needtoken.emailAuth.deviceSecurityHint') }}</p>
      </section>
    </div>
    <InviteCodeDialog @success="login.continueAfterLogin" />
  </div>
</template>

<script setup lang="ts">
import { computed, nextTick, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { ArrowRight, Mail, Eye, EyeOff, ShieldCheck, LockKeyhole } from 'lucide-vue-next'
import ImageCaptcha from '../../../components/captcha/ImageCaptcha.vue'
import TurnstileCaptcha from '../../../components/captcha/TurnstileCaptcha.vue'
import GoogleIdentityButton from '../../../components/auth/GoogleIdentityButton.vue'
import InviteCodeDialog from '../../../components/InviteCodeDialog.vue'
import AuthConsentCheckbox from './AuthConsentCheckbox.vue'
import { useEmailEntry, type AuthEntryMode } from '../composables/useEmailEntry'

const props = withDefaults(defineProps<{ initialMode?: AuthEntryMode }>(), {
  initialMode: 'login',
})

const { t } = useI18n()
const {
  mode, stage, email, message, emailExistsHint, busy, countdown, setupTwoFactor,
  consentAccepted, consentError, consentAttentionTick,
  login, registration,
  titleKey, subtitleText, sendCaptcha, sendTurnstileToken, sendImageRef, sendTurnstileRef, provider,
  sendCaptchaEnabled, sendSiteKey, switchMode, backToRegisterEmail, submitLogin, sendRegisterCode,
  submitRegister, startTelegramWidgetLogin, startTelegramOidc, openTelegramMiniAppEntry,
  handleGoogleCredential, handleBlockedSocialAction,
  cancelSecondaryStep, captchaStale, telegramWidgetRef, loginImageRef, loginTurnstileRef,
} = useEmailEntry(props.initialMode)

const showModeTabs = computed(() =>
  registration.registrationEnabled && stage.value !== 'totp' && stage.value !== 'login_email_verify',
)
const showSocialSection = computed(() =>
  (stage.value === 'login' || stage.value === 'register_email' || stage.value === 'register_direct')
  && (login.showThirdPartyLogin || login.showTelegramMiniAppEntry),
)

watch(stage, async () => {
  await nextTick()
  document.querySelector<HTMLInputElement>('.entry-card form input:not([type="checkbox"])')?.focus()
})

void sendImageRef
void sendTurnstileRef
void telegramWidgetRef
void loginImageRef
void loginTurnstileRef
</script>

<style scoped>
.email-entry{min-height:calc(100dvh - 52px);display:grid;place-items:center;padding:10px 16px 14px;background:transparent;color:var(--ui-text-primary)}
.entry-shell{width:100%;max-width:448px}
.entry-card{padding:18px 24px;border:1px solid var(--nt-card-border);border-radius:18px;background:var(--ui-bg-elevated);box-shadow:var(--nt-popover-shadow)}
.mode-tabs{display:grid;grid-template-columns:1fr 1fr;gap:4px;padding:3px;border-radius:10px;background:var(--ui-bg-soft);border:1px solid var(--ui-border)}
.mode-tabs button{min-height:32px;border-radius:7px;font-size:13px;font-weight:650;color:var(--ui-text-secondary);transition:background-color .16s,color .16s,box-shadow .16s}
.mode-tabs button:hover{color:var(--ui-text-primary)}
.mode-tabs button.active{background:var(--ui-bg-elevated);color:var(--ui-text-primary);box-shadow:0 2px 8px rgba(0,0,0,.18)}
header{margin:10px 0 12px}
h1{font-size:19px;font-weight:730;line-height:1.25;letter-spacing:-.03em;text-wrap:balance}
header p{margin-top:3px;color:var(--ui-text-secondary);font-size:12.5px;line-height:1.4;text-wrap:pretty}
.social-area{margin-bottom:2px}
.social-actions{display:flex;flex-direction:column;gap:8px;width:100%;max-width:400px;margin-inline:auto;align-items:stretch}
.social-tg-btn{position:relative;box-sizing:border-box;width:100%;height:40px;padding:0 12px;display:flex;align-items:center;justify-content:center;border-radius:4px;border:1px solid #dadce0;background:#ffffff;color:#3c4043;font-family:"Google Sans",arial,sans-serif;font-size:14px;font-weight:500;line-height:1;letter-spacing:.25px;white-space:nowrap;transition:background-color .218s,border-color .218s}
.social-tg-btn:hover:not(:disabled){background:#f8faff;border-color:#d2e3fc}
.social-tg-btn:active:not(:disabled){background:#ecf3fe}
.social-tg-icon{position:absolute;left:12px;width:18px;height:18px;color:#229ed9;flex-shrink:0}
.telegram-widget-slot{position:relative;display:flex;justify-content:center;align-items:center;min-height:40px}
.telegram-widget{display:flex;justify-content:center;align-items:center}
.social-google{position:relative;min-width:0;width:100%;display:flex;align-items:center}
.social-iframe-wrap{width:100%;display:flex;justify-content:center;align-items:center}
.social-consent-overlay{position:absolute;inset:0;z-index:2;width:100%;height:100%;border:0;border-radius:4px;background:transparent;cursor:pointer;padding:0}
.social-consent-overlay:focus-visible{outline:2px solid var(--ui-accent);outline-offset:2px}
.social-google :deep(> .social-iframe-wrap > div),
.social-google :deep(> .social-iframe-wrap > div > div){min-height:40px;height:40px}
.social-miniapp-hint{text-align:center}
.social-miniapp-link{display:block;margin:8px auto 0;font-size:12px;font-weight:500;color:var(--ui-text-muted);text-decoration:underline;text-underline-offset:3px;padding:2px 6px}
.social-miniapp-link:hover{color:var(--ui-accent)}
.social-divider{border-top:1px solid var(--ui-border);text-align:center;margin:13px 0 8px}
.social-divider span{position:relative;top:-10px;background:var(--ui-bg-elevated);padding:0 10px;font-size:11px;color:var(--ui-text-muted)}
.entry-card form{display:flex;flex-direction:column;gap:9px}
.field-group{display:flex;flex-direction:column;gap:4px}
.field-group>label{font-size:12.5px;color:var(--ui-text-secondary);font-weight:600;line-height:1.3}
.entry-card input:not([type=checkbox]){box-sizing:border-box;width:100%;height:40px;border:1px solid var(--ui-border-strong);border-radius:9px;padding:0 12px;color:var(--ui-text-primary);background:var(--nt-surface-input);outline:none;font-size:14px}
.entry-card input:focus-visible{border-color:var(--ui-accent);box-shadow:0 0 0 3px var(--ui-focus-ring)}
.entry-card input::placeholder{color:var(--ui-text-muted);font-size:13px}
.entry-card input:autofill{box-shadow:0 0 0 100px var(--ui-bg-soft) inset;-webkit-text-fill-color:var(--ui-text-primary)}
.entry-primary{width:100%;min-height:40px;display:flex;justify-content:center;align-items:center;gap:8px;border-radius:9px;font-size:14px;font-weight:700;background:var(--nt-purchase-bg);color:var(--nt-purchase-fg);border:1px solid var(--nt-purchase-border);margin-top:2px;box-shadow:inset 0 1px 0 rgba(255,255,255,.16),0 6px 18px var(--ui-accent-soft);transition:transform .18s,box-shadow .18s,background-color .18s,border-color .18s}
.entry-primary:hover:not(:disabled){background:var(--nt-purchase-bg-hover);border-color:var(--nt-purchase-bg-hover);transform:translateY(-1px)}
.entry-primary:active:not(:disabled){transform:translateY(1px)}
button:disabled{opacity:.45;cursor:not-allowed}
button:focus-visible,a:focus-visible{outline:2px solid var(--ui-accent);outline-offset:3px}
.entry-text{color:var(--ui-accent);align-self:center;font-size:12px;padding:2px 6px;min-height:28px}
.field-hint{font-size:12px;line-height:1.45;color:var(--ui-text-muted)}
.field-error{font-size:12px;color:var(--nt-danger-ink)}
.email-chip{display:flex;align-items:center;gap:9px;border:1px solid var(--ui-border);background:var(--ui-bg-soft);padding:8px 11px;border-radius:10px;margin-bottom:10px;font-size:13px;min-width:0}
.email-chip>span{flex:1;overflow:hidden;text-overflow:ellipsis;white-space:nowrap}
.email-chip>button{font-size:12px;color:var(--ui-accent);padding:3px;flex-shrink:0}
.entry-error,.entry-info{font-size:12.5px;line-height:1.45;padding:9px 11px;border-radius:9px;margin-bottom:10px;overflow-wrap:anywhere}
.entry-error{color:var(--nt-danger-ink);background:var(--nt-danger-bg);border:1px solid var(--nt-danger-border)}
.entry-inline-action{margin-top:6px;display:inline-flex;align-items:center;font-size:12px;font-weight:650;color:var(--ui-accent);text-decoration:underline;text-underline-offset:3px}
.entry-info{color:var(--ui-accent);background:var(--ui-accent-soft)}
.password-field{position:relative}
.password-field input{padding-right:42px!important}
.password-field button{position:absolute;right:8px;top:0;height:40px;padding:0 6px;color:var(--ui-text-muted)}
.form-options{display:flex;align-items:center;justify-content:space-between;gap:10px;color:var(--ui-text-muted);font-size:12px}
.form-options a,.agreement a{color:var(--ui-accent)}
.check-label{display:flex;gap:8px;align-items:center;font-size:12px!important;font-weight:400!important;line-height:1.45}
.check-label input{accent-color:var(--ui-accent);width:15px;height:15px;flex-shrink:0}
.setup-choice{padding:9px 11px;border:1px solid var(--nt-accent-border);background:var(--nt-accent-subtle);border-radius:9px;margin-top:2px}
.setup-choice small{display:block;color:var(--ui-text-muted);font-size:11px;font-weight:400}
.setup-choice svg{margin-left:auto;flex-shrink:0;color:var(--ui-accent)}
.agreement{align-items:start}
.agreement input{margin-top:2px}
.code-input{text-align:center;letter-spacing:.4em;font-size:18px!important}
.entry-security{display:flex;align-items:center;justify-content:center;gap:5px;font-size:11px;line-height:1.4;color:var(--ui-text-muted);margin-top:10px;text-align:center}
.captcha-field{margin:2px 0;width:100%;display:flex;justify-content:center}
@media(pointer:coarse){
  .entry-card input:not([type=checkbox]){min-height:44px;font-size:16px}
  .password-field button{height:44px}
  .entry-primary,.mode-tabs button{min-height:44px}
}
@media(max-width:480px){
  .email-entry{padding:10px 12px 16px}
  .entry-card{padding:16px;border-radius:16px}
  .entry-card header{margin:8px 0 10px}
  h1{font-size:18px}
}
@media(prefers-reduced-motion:reduce){button{transition:none!important;transform:none!important}}
</style>
