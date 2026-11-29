<template>
  <div class="space-y-5">
    <!-- 顶部分类 Tab 导航栏（单行可横向滚动，无垂直堆叠） -->
    <div class="rounded-2xl border bg-card px-3 pt-2 shadow-xs sm:px-5">
      <div
        role="tablist"
        :aria-label="t('needtoken.memberConsole.nav.security')"
        class="flex items-center gap-1 overflow-x-auto whitespace-nowrap"
        @keydown="onTablistKeydown"
      >
        <button
          v-for="(tab, idx) in tabs"
          :id="`nt-sec-tab-${tab.key}`"
          :key="tab.key"
          :ref="(el) => setTabRef(el, idx)"
          type="button"
          role="tab"
          :aria-selected="activeTab === tab.key"
          :aria-controls="`nt-sec-panel-${tab.key}`"
          :tabindex="activeTab === tab.key ? 0 : -1"
          class="relative inline-flex shrink-0 items-center gap-2 px-3.5 py-3 text-xs font-semibold transition-colors sm:text-[13.5px]"
          :class="activeTab === tab.key
            ? 'text-primary'
            : 'text-muted-foreground hover:text-foreground'"
          @click="selectTab(tab.key)"
        >
          <component :is="tab.icon" class="h-4 w-4 shrink-0" />
          <span>{{ tab.label }}</span>
          <span
            v-if="tab.badge !== undefined"
            class="rounded-full px-1.5 py-0.5 font-mono text-[10.5px] font-bold leading-none"
            :class="activeTab === tab.key
              ? 'bg-primary/15 text-primary'
              : 'bg-muted text-muted-foreground'"
          >
            {{ tab.badge }}
          </span>
          <span
            class="pointer-events-none absolute inset-x-2 bottom-0 h-0.5 rounded-t-full transition-colors"
            :class="activeTab === tab.key ? 'bg-primary' : 'bg-transparent'"
          />
        </button>
      </div>
    </div>

    <!-- Tab 1：资料设置 + 登录账号名 -->
    <div
      v-if="activeTab === 'profile'"
      id="nt-sec-panel-profile"
      role="tabpanel"
      aria-labelledby="nt-sec-tab-profile"
      class="space-y-5"
    >
      <!-- 独立登录账号名设置卡片 -->
      <div class="rounded-2xl border bg-card p-6 shadow-sm sm:p-7">
        <div class="mb-5 flex flex-col gap-2 sm:flex-row sm:items-center sm:justify-between">
          <div class="flex items-start gap-3">
            <span class="grid h-10 w-10 shrink-0 place-items-center rounded-xl bg-primary/10 text-primary">
              <AtSign class="h-5 w-5" />
            </span>
            <div>
              <h3 class="text-base font-bold text-foreground sm:text-lg">
                {{ t('needtoken.securityTabs.username.title') }}
              </h3>
              <p class="mt-0.5 text-xs text-muted-foreground sm:text-sm">
                {{ t('needtoken.securityTabs.username.subtitle') }}
              </p>
            </div>
          </div>
          <Badge :variant="currentUsername ? 'success' : 'secondary'" size="sm">
            {{ currentUsername ? `@${currentUsername}` : t('needtoken.securityTabs.username.notSetBadge') }}
          </Badge>
        </div>

        <Alert
          v-if="usernameAlert"
          class="mb-5"
          :variant="pageAlertVariant(usernameAlert.level)"
          :class="pageAlertToneClass(usernameAlert.level)"
        >
          <AlertDescription>{{ usernameAlert.message }}</AlertDescription>
        </Alert>

        <form class="space-y-4" @submit.prevent="handleSaveUsername">
          <div class="grid grid-cols-1 gap-4 md:grid-cols-2">
            <div :class="requiresOldPassword || totpEnabled ? '' : 'md:col-span-2'">
              <Label class="mb-2 block">{{ t('needtoken.securityTabs.username.inputLabel') }}</Label>
              <Input
                v-model="usernameForm.username"
                type="text"
                autocomplete="username"
                autocorrect="off"
                autocapitalize="none"
                spellcheck="false"
                maxlength="32"
                :placeholder="t('needtoken.securityTabs.username.placeholder')"
                class="h-11 font-mono"
              />
              <p class="mt-1.5 text-xs text-muted-foreground">
                {{ t('needtoken.securityTabs.username.ruleHint') }}
              </p>
            </div>

            <div v-if="requiresOldPassword">
              <Label class="mb-2 block">{{ t('personalCenter.security.currentPasswordLabel') }}</Label>
              <Input
                v-model="usernameForm.currentPassword"
                type="password"
                autocomplete="current-password"
                :placeholder="t('personalCenter.security.passwordPlaceholder')"
                class="h-11"
              />
            </div>

            <div v-if="totpEnabled">
              <Label class="mb-2 block">{{ t('needtoken.securityTabs.username.totpLabel') }}</Label>
              <Input
                v-model="usernameForm.totpCode"
                inputmode="numeric"
                autocomplete="one-time-code"
                maxlength="6"
                :placeholder="t('personalCenter.security.twofa.codePlaceholder')"
                class="h-11 font-mono tracking-[0.25em]"
              />
            </div>
          </div>

          <div class="flex flex-col gap-3 border-t pt-4 sm:flex-row sm:items-center sm:justify-between">
            <p class="text-xs text-muted-foreground">
              {{ t('needtoken.securityTabs.username.loginTip') }}
            </p>
            <Button type="submit" :disabled="userProfileStore.updatingUsername" class="h-10 font-bold">
              {{ userProfileStore.updatingUsername ? t('personalCenter.profile.saving') : t('needtoken.securityTabs.username.saveBtn') }}
            </Button>
          </div>
        </form>
      </div>

      <!-- 复用原有资料设置（邮箱只读展示、昵称、界面语言） -->
      <ProfilePanel />
    </div>

    <!-- Tab 2：密码与两步验证 -->
    <div
      v-else-if="activeTab === 'auth'"
      id="nt-sec-panel-auth"
      role="tabpanel"
      aria-labelledby="nt-sec-tab-auth"
      class="space-y-5"
    >
      <section
        v-if="twoFactorOnboarding"
        class="rounded-2xl border border-primary/30 bg-primary/5 p-6"
        aria-labelledby="two-factor-onboarding-title"
      >
        <div class="flex flex-col items-start gap-4 sm:flex-row sm:justify-between">
          <div class="min-w-0 space-y-2">
            <h2 id="two-factor-onboarding-title" class="flex items-center gap-2 text-base font-bold text-foreground">
              <ShieldCheck class="h-5 w-5 shrink-0 text-primary" aria-hidden="true" />
              {{ t('personalCenter.security.twofaOnboarding.title') }}
            </h2>
            <p class="max-w-2xl text-sm leading-relaxed text-muted-foreground">
              {{
                canManagePassword
                  ? t('personalCenter.security.twofaOnboarding.description', { action: t('personalCenter.security.twofa.startSetup') })
                  : t('personalCenter.security.twofaOnboarding.bindEmailFirst')
              }}
            </p>
            <p class="text-xs leading-relaxed text-muted-foreground">
              {{ t('personalCenter.security.twofaOnboarding.optional') }}
            </p>
          </div>
          <Button as-child variant="outline" class="h-10 shrink-0 font-semibold">
            <RouterLink :to="twoFactorContinueTarget" data-two-factor-continue>
              {{ t('personalCenter.security.twofaOnboarding.continue') }}
            </RouterLink>
          </Button>
        </div>
      </section>

      <Alert
        v-if="passwordAlert"
        :variant="pageAlertVariant(passwordAlert.level)"
        :class="pageAlertToneClass(passwordAlert.level)"
      >
        <AlertDescription>{{ passwordAlert.message }}</AlertDescription>
      </Alert>

      <div v-if="!canManagePassword" class="rounded-2xl border bg-card p-6 text-sm text-muted-foreground shadow-sm">
        <p>{{ t('personalCenter.security.twofaOnboarding.bindEmailFirst') }}</p>
        <Button type="button" variant="outline" size="sm" class="mt-3" @click="selectTab('bindings')">
          {{ t('needtoken.securityTabs.tabs.bindings') }}
        </Button>
      </div>

      <template v-else>
        <TwoFactorSection v-if="twoFactorOnboarding" />
        <PasswordChangeForm
          :requires-old-password="requiresOldPassword"
          v-model:old-password="passwordForm.oldPassword"
          v-model:new-password="passwordForm.newPassword"
          v-model:confirm-password="passwordForm.confirmPassword"
          :changing-password="userProfileStore.changingPassword"
          @submit="handleChangePassword"
        />
        <TwoFactorSection v-if="!twoFactorOnboarding" />
      </template>
    </div>

    <!-- Tab 3：快捷登录关联与邮箱换绑 -->
    <div
      v-else-if="activeTab === 'bindings'"
      id="nt-sec-panel-bindings"
      role="tabpanel"
      aria-labelledby="nt-sec-tab-bindings"
      class="space-y-5"
    >
      <div class="rounded-2xl border bg-card p-6 shadow-sm sm:p-7">
        <PanelHeading
          :title="t('personalCenter.security.title')"
          :description="requiresOldEmailCode ? t('personalCenter.security.subtitle') : t('personalCenter.security.subtitleBindOnly')"
          :icon="Link2"
        >
          <template #actions>
            <Badge variant="accent" size="sm">{{ t('needtoken.securityTabs.tabs.bindings') }}</Badge>
          </template>
        </PanelHeading>

        <Alert
          v-if="bindingAlert"
          class="mb-5"
          :variant="pageAlertVariant(bindingAlert.level)"
          :class="pageAlertToneClass(bindingAlert.level)"
        >
          <AlertDescription>{{ bindingAlert.message }}</AlertDescription>
        </Alert>

        <section class="mb-6 overflow-hidden rounded-2xl border bg-card" aria-labelledby="external-identities-heading">
          <div class="border-b bg-muted/25 px-4 py-3">
            <h3 id="external-identities-heading" class="text-sm font-semibold text-foreground">
              {{ t('personalCenter.security.externalIdentitiesTitle') }}
            </h3>
            <p class="mt-0.5 text-xs text-muted-foreground">
              {{ t('personalCenter.security.externalIdentitiesSubtitle') }}
            </p>
          </div>
          <div class="divide-y divide-border">
            <TelegramBindingSection
              ref="telegramSectionRef"
              :telegram-enabled="telegramEnabled"
              :telegram-bound="telegramBound"
              :loading-telegram-binding="userProfileStore.loadingTelegramBinding"
              :avatar-url="userProfileStore.telegramBinding?.avatar_url || ''"
              :telegram-display-name="telegramDisplayName"
              :provider-user-id="userProfileStore.telegramBinding?.provider_user_id || '-'"
              :formatted-auth-at="formatDateTime(userProfileStore.telegramBinding?.auth_at) || '-'"
              :unbinding-telegram="userProfileStore.unbindingTelegram"
              :can-unbind-telegram="canUnbindTelegram"
              :show-telegram-mini-app-entry="showTelegramMiniAppEntry"
              :show-mini-app-bind-action="showMiniAppBindAction"
              :show-telegram-widget="showTelegramWidget"
              :show-telegram-oidc-bind="showTelegramOidcBind"
              :binding-telegram="userProfileStore.bindingTelegram"
              :mini-app-init-data="miniAppInitData"
              @unbind="handleUnbindTelegram"
              @mini-app-bind="handleTelegramMiniAppBind"
              @open-mini-app-entry="openTelegramMiniAppEntry"
              @oidc-bind="startTelegramOidcBind"
            />

            <GoogleBindingSection
              :google-enabled="googleAuthorizationEnabled"
              :google-bound="googleBound"
              :loading-google-binding="userProfileStore.loadingGoogleBinding"
              :client-id="googleClientID"
              :locale="googleButtonLocale"
              :avatar-url="userProfileStore.googleBinding?.avatar_url || ''"
              :google-display-name="googleDisplayName"
              :email="userProfileStore.googleBinding?.email || userProfileStore.googleBinding?.username || ''"
              :provider-user-id="userProfileStore.googleBinding?.provider_user_id || '-'"
              :formatted-auth-at="formatDateTime(userProfileStore.googleBinding?.auth_at) || '-'"
              :binding-google="userProfileStore.bindingGoogle"
              :unbinding-google="userProfileStore.unbindingGoogle"
              :can-unbind-google="canUnbindGoogle"
              :is-telegram-mini-app="isTelegramMiniApp"
              :google-ux-mode="googleIdentityUXMode"
              :google-login-uri="googleRedirectLoginURI"
              :prepare-redirect="prepareGoogleRedirectBind"
              @credential="handleGoogleBind"
              @script-error="handleGoogleScriptError"
              @unbind="handleUnbindGoogle"
            />
          </div>
        </section>

        <EmailChangeForm
          :current-email-display="currentEmailDisplay"
          :requires-old-email-code="requiresOldEmailCode"
          v-model:new-email="emailForm.newEmail"
          v-model:old-code="emailForm.oldCode"
          v-model:new-code="emailForm.newCode"
          :sending-code="userProfileStore.sendingCode"
          :old-code-cooldown="oldCodeCooldown"
          :new-code-cooldown="newCodeCooldown"
          :changing-email="userProfileStore.changingEmail"
          @submit="handleChangeEmail"
          @send-old-code="handleSendOldCode"
          @send-new-code="handleSendNewCode"
        />
      </div>
    </div>

    <!-- Tab 4：我的设备（在线状态、访问事件、登录时长、踢出与拉黑管理） -->
    <div
      v-else-if="activeTab === 'devices'"
      id="nt-sec-panel-devices"
      role="tabpanel"
      aria-labelledby="nt-sec-tab-devices"
      class="space-y-5"
    >
      <!-- 四格设备指标概览卡 -->
      <div class="grid grid-cols-2 gap-3.5 lg:grid-cols-4">
        <div class="rounded-2xl border bg-card p-4 shadow-xs">
          <span class="text-xs font-medium text-muted-foreground">{{ t('needtoken.securityTabs.devices.onlineCountLabel') }}</span>
          <p class="mt-1.5 font-mono text-2xl font-black text-emerald-600 dark:text-emerald-400">
            {{ devicesLoading && !devicesOverview ? '—' : (devicesOverview?.online_count ?? 0) }}
          </p>
        </div>
        <div class="rounded-2xl border bg-card p-4 shadow-xs">
          <span class="text-xs font-medium text-muted-foreground">{{ t('needtoken.securityTabs.devices.totalCountLabel') }}</span>
          <p class="mt-1.5 font-mono text-2xl font-black text-foreground">
            {{ devicesLoading && !devicesOverview ? '—' : (devicesOverview?.total_count ?? 0) }}
          </p>
        </div>
        <div class="rounded-2xl border bg-card p-4 shadow-xs">
          <span class="text-xs font-medium text-muted-foreground">{{ t('needtoken.securityTabs.devices.blockedCountLabel') }}</span>
          <p class="mt-1.5 font-mono text-2xl font-black text-destructive">
            {{ devicesLoading && !devicesOverview ? '—' : (devicesOverview?.blocked_count ?? 0) }}
          </p>
        </div>
        <div class="rounded-2xl border bg-card p-4 shadow-xs">
          <span class="text-xs font-medium text-muted-foreground">{{ t('needtoken.securityTabs.devices.currentIpLabel') }}</span>
          <p class="mt-1.5 truncate font-mono text-base font-bold text-foreground sm:text-lg">
            {{ devicesOverview?.current_ip || '-' }}
          </p>
        </div>
      </div>

      <Alert
        v-if="devicesAlert"
        :variant="pageAlertVariant(devicesAlert.level)"
        :class="pageAlertToneClass(devicesAlert.level)"
      >
        <AlertDescription>{{ devicesAlert.message }}</AlertDescription>
      </Alert>

      <!-- 设备列表主卡片 -->
      <div class="rounded-2xl border bg-card shadow-sm">
        <div class="flex flex-col gap-3 border-b px-5 py-4 sm:flex-row sm:items-center sm:justify-between">
          <div>
            <h3 class="text-base font-bold text-foreground">{{ t('needtoken.securityTabs.devices.listTitle') }}</h3>
            <p class="mt-0.5 text-xs text-muted-foreground">{{ t('needtoken.securityTabs.devices.listSubtitle') }}</p>
          </div>
          <div class="flex flex-wrap items-center gap-2">
            <Button type="button" variant="outline" size="sm" :disabled="devicesLoading" @click="loadDevices">
              <RefreshCw class="mr-1.5 h-3.5 w-3.5" :class="devicesLoading ? 'animate-spin' : ''" />
              {{ t('needtoken.common.refresh') }}
            </Button>
            <Button
              type="button"
              variant="destructive"
              size="sm"
              :disabled="deviceBusyId === '__others__' || otherOnlineCount === 0"
              @click="handleKickOthers"
            >
              <LogOut class="mr-1.5 h-3.5 w-3.5" />
              {{ t('needtoken.securityTabs.devices.kickOthersBtn') }}
            </Button>
          </div>
        </div>

        <div v-if="devicesLoading && !devicesOverview" class="space-y-3 p-5">
          <div v-for="idx in 2" :key="idx" class="h-20 animate-pulse rounded-xl bg-muted" />
        </div>

        <div v-else-if="!devicesOverview?.devices?.length" class="px-6 py-10 text-center text-sm text-muted-foreground">
          {{ t('needtoken.securityTabs.devices.emptyDevices') }}
        </div>

        <div v-else class="divide-y">
          <div
            v-for="dev in devicesOverview.devices"
            :key="dev.device_id"
            class="flex flex-col gap-3.5 px-5 py-4 transition-colors hover:bg-muted/20 lg:flex-row lg:items-center lg:justify-between"
          >
            <div class="min-w-0 flex-1 space-y-1.5">
              <div class="flex flex-wrap items-center gap-2">
                <MonitorSmartphone class="h-4 w-4 shrink-0 text-primary" />
                <span class="font-bold text-foreground">{{ dev.device_name || t('needtoken.deviceGuard.unknownDevice') }}</span>

                <!-- 当前设备标记 -->
                <span
                  v-if="dev.is_current"
                  class="rounded-full border border-primary/35 bg-primary/10 px-2 py-0.5 text-[11px] font-semibold text-primary"
                >
                  {{ t('needtoken.securityTabs.devices.currentBadge') }}
                </span>

                <!-- 在线状态徽章 -->
                <span
                  v-if="dev.is_blocked"
                  class="inline-flex items-center gap-1 rounded-full border border-destructive/35 bg-destructive/10 px-2 py-0.5 text-[11px] font-semibold text-destructive"
                >
                  <Ban class="h-3 w-3" />
                  {{ t('needtoken.securityTabs.devices.statusBlocked') }}
                </span>
                <span
                  v-else-if="dev.online"
                  class="inline-flex items-center gap-1.5 rounded-full border border-emerald-500/35 bg-emerald-500/10 px-2 py-0.5 text-[11px] font-semibold text-emerald-700 dark:text-emerald-300"
                >
                  <span class="h-1.5 w-1.5 rounded-full bg-emerald-500" />
                  {{ t('needtoken.securityTabs.devices.statusOnline') }}
                </span>
                <span
                  v-else
                  class="inline-flex items-center gap-1.5 rounded-full bg-muted px-2 py-0.5 text-[11px] font-medium text-muted-foreground"
                >
                  <span class="h-1.5 w-1.5 rounded-full bg-muted-foreground/50" />
                  {{ t('needtoken.securityTabs.devices.statusOffline') }}
                </span>

                <!-- 最近访问事件标签 -->
                <span class="rounded-md border bg-muted/40 px-2 py-0.5 text-[11px] text-foreground/80">
                  {{ formatDeviceEvent(dev.last_event) }}
                </span>
              </div>

              <!-- IP、地点与登录时长 -->
              <div class="flex flex-wrap items-center gap-x-4 gap-y-1 text-xs text-muted-foreground">
                <span class="font-mono">
                  IP: <strong class="text-foreground">{{ dev.last_ip || '-' }}</strong>
                  <template v-if="dev.last_location"> ({{ dev.last_location }})</template>
                </span>
                <span>
                  {{ t('needtoken.securityTabs.devices.currentDurationLabel') }}:
                  <strong class="font-mono text-foreground">{{ formatDuration(dev.current_online_seconds) }}</strong>
                </span>
                <span>
                  {{ t('needtoken.securityTabs.devices.totalDurationLabel') }}:
                  <strong class="font-mono text-foreground">{{ formatDuration(dev.total_online_seconds) }}</strong>
                </span>
                <span v-if="dev.online && dev.session_expires_at">
                  {{ t('needtoken.securityTabs.devices.expiresAtLabel') }}:
                  <strong class="text-foreground">{{ formatDateTime(dev.session_expires_at) }}</strong>
                </span>
                <span>
                  {{ t('needtoken.securityTabs.devices.lastActiveLabel') }}:
                  {{ formatDateTime(dev.last_seen_at) }}
                </span>
              </div>
            </div>

            <!-- 操作按钮 -->
            <div v-if="!dev.is_current" class="flex shrink-0 flex-wrap items-center gap-2">
              <Button
                v-if="dev.online && !dev.is_blocked"
                type="button"
                variant="outline"
                size="sm"
                :disabled="deviceBusyId === dev.device_id"
                @click="handleKickDevice(dev)"
              >
                <LogOut class="mr-1 h-3.5 w-3.5" />
                {{ t('needtoken.securityTabs.devices.kickBtn') }}
              </Button>
              <Button
                v-if="!dev.is_blocked"
                type="button"
                variant="ghost"
                size="sm"
                class="text-destructive hover:bg-destructive/10 hover:text-destructive"
                :disabled="deviceBusyId === dev.device_id"
                @click="handleBlockDevice(dev)"
              >
                <Ban class="mr-1 h-3.5 w-3.5" />
                {{ t('needtoken.securityTabs.devices.blockBtn') }}
              </Button>
              <Button
                v-else
                type="button"
                variant="outline"
                size="sm"
                :disabled="deviceBusyId === dev.device_id"
                @click="handleUnblockDevice(dev)"
              >
                <ShieldCheck class="mr-1 h-3.5 w-3.5 text-emerald-600" />
                {{ t('needtoken.securityTabs.devices.unblockBtn') }}
              </Button>
            </div>
          </div>
        </div>
      </div>

      <!-- 会话级访问事件与在线时长流水 -->
      <div class="rounded-2xl border bg-card p-6 shadow-sm">
        <div class="mb-4 flex items-center justify-between gap-2">
          <div>
            <h3 class="text-base font-bold text-foreground">{{ t('needtoken.securityTabs.devices.eventsTitle') }}</h3>
            <p class="mt-0.5 text-xs text-muted-foreground">{{ t('needtoken.securityTabs.devices.eventsSubtitle') }}</p>
          </div>
        </div>

        <div v-if="!devicesOverview?.recent_events?.length" class="rounded-xl border border-dashed px-4 py-6 text-center text-xs text-muted-foreground">
          {{ t('needtoken.securityTabs.devices.emptyEvents') }}
        </div>
        <div v-else class="overflow-x-auto rounded-xl border">
          <Table>
            <TableHeader>
              <TableRow class="bg-muted/50">
                <TableHead class="px-4">{{ t('needtoken.securityTabs.devices.colDevice') }}</TableHead>
                <TableHead class="px-4">{{ t('needtoken.securityTabs.devices.colEvent') }}</TableHead>
                <TableHead class="px-4">{{ t('needtoken.securityTabs.devices.colIp') }}</TableHead>
                <TableHead class="px-4">{{ t('needtoken.securityTabs.devices.colDuration') }}</TableHead>
                <TableHead class="px-4">{{ t('needtoken.securityTabs.devices.colTime') }}</TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              <TableRow v-for="ev in devicesOverview.recent_events" :key="ev.session_id">
                <TableCell class="px-4 text-xs font-semibold text-foreground">
                  {{ ev.device_name || '-' }}
                </TableCell>
                <TableCell class="px-4 text-xs">
                  <Badge :variant="ev.status === 'active' ? 'success' : 'secondary'" size="sm">
                    {{ formatDeviceEvent(ev.last_event || ev.login_source) }}
                  </Badge>
                </TableCell>
                <TableCell class="px-4 font-mono text-xs text-muted-foreground">
                  {{ ev.client_ip || '-' }}
                  <template v-if="ev.location"> · {{ ev.location }}</template>
                </TableCell>
                <TableCell class="px-4 font-mono text-xs text-foreground">
                  {{ formatDuration(ev.online_seconds) }}
                </TableCell>
                <TableCell class="px-4 text-xs text-muted-foreground">
                  {{ formatDateTime(ev.last_seen_at || ev.created_at) }}
                </TableCell>
              </TableRow>
            </TableBody>
          </Table>
        </div>
      </div>

      <!-- 底层认证登录记录 -->
      <LoginHistorySection
        :loading="userProfileStore.loadingLoginLogs"
        :logs="userProfileStore.recentLoginLogs"
      />
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, onUnmounted, reactive, ref, watch, type ComponentPublicInstance } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute, useRouter } from 'vue-router'
import {
  AtSign,
  Ban,
  KeyRound,
  Link2,
  LogOut,
  MonitorSmartphone,
  RefreshCw,
  ShieldCheck,
  UserCircle,
} from 'lucide-vue-next'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table'
import PanelHeading from '@/components/shared/PanelHeading.vue'
import ProfilePanel from '@/views/personal/ProfilePanel.vue'
import TelegramBindingSection from '@/components/security/TelegramBindingSection.vue'
import GoogleBindingSection from '@/components/security/GoogleBindingSection.vue'
import EmailChangeForm from '@/components/security/EmailChangeForm.vue'
import LoginHistorySection from '@/components/security/LoginHistorySection.vue'
import PasswordChangeForm from '@/components/security/PasswordChangeForm.vue'
import TwoFactorSection from '@/components/security/TwoFactorSection.vue'
import { userTotpAPI } from '@/api/auth'
import { userProfileAPI } from '@/api/user'
import type { TelegramAuthPayload, UserDeviceItem, UserDevicesOverview } from '@/api'
import { useAppStore } from '@/stores/app'
import { useTelegramMiniAppStore } from '@/stores/telegramMiniApp'
import { useUserAuthStore } from '@/stores/userAuth'
import { useUserProfileStore } from '@/stores/userProfile'
import { pageAlertToneClass, pageAlertVariant, type PageAlert } from '@/utils/alerts'
import { authReturnPath } from '@/utils/authReturnPath'
import { canUnbindExternalIdentity } from '@/utils/externalIdentity'
import { detectGoogleIdentityUXMode } from '@/utils/googleIdentity'
import {
  createGoogleRedirectIntent,
  createGoogleRedirectPreparedIntent,
  getGoogleRedirectSessionStorage,
  storeGoogleRedirectIntent,
  tryBuildGoogleRedirectCredentialCallbackURL,
} from '@/utils/googleRedirect'
import { buildTelegramMiniAppEntryLink, isTelegramUrlEnvironment, openTelegramCompatibleLink } from '@/utils/telegramMiniApp'

export type SecuritySubTab = 'profile' | 'auth' | 'bindings' | 'devices'
const VALID_TABS = new Set<SecuritySubTab>(['profile', 'auth', 'bindings', 'devices'])

const { t, locale } = useI18n()
const route = useRoute()
const router = useRouter()
const appStore = useAppStore()
const telegramMiniAppStore = useTelegramMiniAppStore()
const userProfileStore = useUserProfileStore()
const userAuthStore = useUserAuthStore()

const resolveInitialTab = (): SecuritySubTab => {
  if (route.query.setup_2fa === '1') return 'auth'
  if (route.query.tgBound === '1' || route.query.googleBound === '1') return 'bindings'
  const raw = typeof route.query.tab === 'string' ? (route.query.tab as SecuritySubTab) : 'profile'
  return VALID_TABS.has(raw) ? raw : 'profile'
}

const activeTab = ref<SecuritySubTab>(resolveInitialTab())
const tabRefs = ref<Array<HTMLButtonElement | null>>([])
const setTabRef = (el: Element | ComponentPublicInstance | null, idx: number) => {
  tabRefs.value[idx] = el instanceof HTMLButtonElement ? el : null
}

const devicesOverview = ref<UserDevicesOverview | null>(null)
const devicesLoading = ref(false)
const deviceBusyId = ref('')
const devicesAlert = ref<PageAlert | null>(null)

const totpEnabled = ref(false)
const usernameAlert = ref<PageAlert | null>(null)
const usernameForm = reactive({
  username: '',
  currentPassword: '',
  totpCode: '',
})

const passwordAlert = ref<PageAlert | null>(null)
const passwordForm = reactive({
  oldPassword: '',
  newPassword: '',
  confirmPassword: '',
})

const bindingAlert = ref<PageAlert | null>(null)
const emailForm = reactive({
  newEmail: '',
  oldCode: '',
  newCode: '',
})
const oldCodeCooldown = ref(0)
const newCodeCooldown = ref(0)
let cooldownTimer: number | null = null
const telegramSectionRef = ref<InstanceType<typeof TelegramBindingSection> | null>(null)
const telegramCallbackName = '__dujiaoSecurityTelegramBind'

const tabs = computed(() => [
  { key: 'profile' as SecuritySubTab, label: t('needtoken.securityTabs.tabs.profile'), icon: UserCircle },
  { key: 'auth' as SecuritySubTab, label: t('needtoken.securityTabs.tabs.auth'), icon: KeyRound },
  { key: 'bindings' as SecuritySubTab, label: t('needtoken.securityTabs.tabs.bindings'), icon: Link2 },
  {
    key: 'devices' as SecuritySubTab,
    label: t('needtoken.securityTabs.tabs.devices'),
    icon: MonitorSmartphone,
    badge: devicesOverview.value ? devicesOverview.value.online_count : undefined,
  },
])

const selectTab = (next: SecuritySubTab) => {
  activeTab.value = next
  const nextQuery = { ...route.query }
  if (next === 'profile') {
    delete nextQuery.tab
  } else {
    nextQuery.tab = next
  }
  void router.replace({ path: route.path, query: nextQuery })
}

const onTablistKeydown = (event: KeyboardEvent) => {
  if (event.key !== 'ArrowRight' && event.key !== 'ArrowLeft') return
  event.preventDefault()
  const list = tabs.value
  const currentIdx = list.findIndex(item => item.key === activeTab.value)
  if (currentIdx < 0) return
  const nextIdx = event.key === 'ArrowRight'
    ? (currentIdx + 1) % list.length
    : (currentIdx - 1 + list.length) % list.length
  const target = list[nextIdx]
  if (target) {
    selectTab(target.key)
    tabRefs.value[nextIdx]?.focus()
  }
}

watch(
  () => route.query.tab,
  (raw) => {
    if (typeof raw === 'string' && VALID_TABS.has(raw as SecuritySubTab) && raw !== activeTab.value) {
      activeTab.value = raw as SecuritySubTab
    }
  },
)

const currentUsername = computed(() => String(userProfileStore.profile?.username || '').trim())
const twoFactorOnboarding = computed(() => route.query.setup_2fa === '1')
const twoFactorContinueTarget = computed(() => authReturnPath(route.query.return_to))
const emailChangeMode = computed(() => userProfileStore.profile?.email_change_mode || 'change_with_old_and_new')
const requiresOldEmailCode = computed(() => emailChangeMode.value !== 'bind_only')
const canManagePassword = computed(() => requiresOldEmailCode.value)
const passwordChangeMode = computed(() => userProfileStore.profile?.password_change_mode || 'change_with_old')
const requiresOldPassword = computed(() => passwordChangeMode.value !== 'set_without_old')

watch(
  () => userProfileStore.profile?.username,
  (val) => {
    if (val) usernameForm.username = val
  },
  { immediate: true },
)

const loadTotpStatus = async () => {
  try {
    const res = await userTotpAPI.status()
    totpEnabled.value = Boolean(res?.data?.data?.enabled)
  } catch {
    totpEnabled.value = false
  }
}

const handleSaveUsername = async () => {
  usernameAlert.value = null
  const normalized = usernameForm.username.trim().toLowerCase()
  if (!/^[a-z][a-z0-9_-]{2,31}$/.test(normalized)) {
    usernameAlert.value = {
      level: 'warning',
      message: t('needtoken.securityTabs.username.invalidRule'),
    }
    return
  }
  if (requiresOldPassword.value && !usernameForm.currentPassword.trim()) {
    usernameAlert.value = {
      level: 'warning',
      message: t('needtoken.securityTabs.username.passwordRequired'),
    }
    return
  }
  if (totpEnabled.value && !usernameForm.totpCode.trim()) {
    usernameAlert.value = {
      level: 'warning',
      message: t('needtoken.securityTabs.username.totpRequired'),
    }
    return
  }

  const ok = await userProfileStore.updateUsername({
    username: normalized,
    current_password: usernameForm.currentPassword.trim() || undefined,
    totp_code: usernameForm.totpCode.trim() || undefined,
  })
  if (!ok) {
    usernameAlert.value = {
      level: 'error',
      message: userProfileStore.profileError || t('personalCenter.common.saveFailed'),
    }
    return
  }
  usernameForm.currentPassword = ''
  usernameForm.totpCode = ''
  usernameAlert.value = {
    level: 'success',
    message: t('needtoken.securityTabs.username.saveSuccess'),
  }
}

// 密码修改
const handleChangePassword = async () => {
  passwordAlert.value = null
  const oldPassword = passwordForm.oldPassword.trim()
  const newPassword = passwordForm.newPassword.trim()
  const confirmPassword = passwordForm.confirmPassword.trim()
  const needOld = requiresOldPassword.value

  if (!newPassword || !confirmPassword || (needOld && !oldPassword)) {
    passwordAlert.value = {
      level: 'warning',
      message: needOld
        ? t('personalCenter.security.changePasswordRequired')
        : t('personalCenter.security.setPasswordRequired'),
    }
    return
  }
  if (newPassword !== confirmPassword) {
    passwordAlert.value = {
      level: 'warning',
      message: t('personalCenter.security.passwordMismatch'),
    }
    return
  }
  const ok = await userProfileStore.changePassword({
    ...(needOld ? { old_password: oldPassword } : {}),
    new_password: newPassword,
  })
  if (!ok) {
    passwordAlert.value = {
      level: 'error',
      message: userProfileStore.securityError || t('personalCenter.security.changePasswordFailed'),
    }
    return
  }
  passwordForm.oldPassword = ''
  passwordForm.newPassword = ''
  passwordForm.confirmPassword = ''
  passwordAlert.value = {
    level: 'success',
    message: needOld
      ? t('personalCenter.security.changePasswordSuccess')
      : t('personalCenter.security.setPasswordSuccess'),
  }
  await userAuthStore.logout('/auth/login?reason=password_changed')
}

// 快捷登录与邮箱换绑
const telegramConfig = computed(() => appStore.config?.telegram_auth || null)
const telegramBotUsername = computed(() => String(telegramConfig.value?.bot_username || '').trim())
const telegramMiniAppURL = computed(() => String(telegramConfig.value?.mini_app_url || '').trim())
const telegramLoginMode = computed(() => String(telegramConfig.value?.mode || '').trim())
const telegramEnabled = computed(() => !!telegramConfig.value?.enabled && telegramBotUsername.value !== '')
const telegramBound = computed(() => !!userProfileStore.telegramBinding?.bound)
const googleConfig = computed(() => appStore.config?.google_auth || null)
const googleClientID = computed(() => String(googleConfig.value?.client_id || '').trim())
const googleEnabled = computed(() => !!googleConfig.value?.enabled && googleClientID.value !== '')
const googleButtonLocale = computed(() => String(appStore.locale || '').trim())
const googleBound = computed(() => !!userProfileStore.googleBinding?.bound)
const googleIdentityUXMode = detectGoogleIdentityUXMode()
const googleRedirectLoginURI = googleIdentityUXMode === 'redirect'
  ? tryBuildGoogleRedirectCredentialCallbackURL()
  : ''
const googleRedirectAvailable = googleIdentityUXMode === 'popup' || googleRedirectLoginURI !== ''
const googleAuthorizationEnabled = computed(() => googleEnabled.value && googleRedirectAvailable)
const isTelegramUrlEnv = isTelegramUrlEnvironment()
const isTelegramMiniApp = computed(() => (telegramMiniAppStore.isMiniApp && telegramMiniAppStore.isReady) || isTelegramUrlEnv)
const miniAppInitData = computed(() => String(telegramMiniAppStore.initData || '').trim())
const showMiniAppBindAction = computed(() => telegramEnabled.value && !telegramBound.value && isTelegramMiniApp.value)
const showTelegramWidget = computed(() => telegramLoginMode.value !== 'oidc' && telegramEnabled.value && !telegramBound.value && !isTelegramMiniApp.value)
const showTelegramOidcBind = computed(() => telegramLoginMode.value === 'oidc' && telegramEnabled.value && !telegramBound.value && !isTelegramMiniApp.value)
const telegramMiniAppEntryLink = computed(() => buildTelegramMiniAppEntryLink(telegramBotUsername.value, telegramMiniAppURL.value))
const showTelegramMiniAppEntry = computed(() => !isTelegramMiniApp.value && telegramMiniAppEntryLink.value !== '')
const canUnbindTelegram = computed(() => canUnbindExternalIdentity(userProfileStore.telegramBinding))
const canUnbindGoogle = computed(() => canUnbindExternalIdentity(userProfileStore.googleBinding))
const currentEmailDisplay = computed(() => {
  if (!requiresOldEmailCode.value) return t('personalCenter.security.bindOnlyEmailDisplay')
  return userProfileStore.profile?.email || ''
})
const telegramDisplayName = computed(() => {
  if (userProfileStore.telegramBinding?.username) return `@${userProfileStore.telegramBinding.username}`
  return t('personalCenter.security.telegramDisplayFallback')
})
const googleDisplayName = computed(() => {
  const dn = String(userProfileStore.googleBinding?.display_name || '').trim()
  if (dn) return dn
  const em = String(userProfileStore.googleBinding?.email || '').trim()
  if (em) return em
  const un = String(userProfileStore.googleBinding?.username || '').trim()
  if (un) return un
  return t('personalCenter.security.googleDisplayFallback')
})

const openTelegramMiniAppEntry = () => {
  if (telegramMiniAppEntryLink.value === '') return
  openTelegramCompatibleLink(telegramMiniAppEntryLink.value)
}

const startCooldown = (kind: 'old' | 'new') => {
  if (kind === 'old') oldCodeCooldown.value = 60
  else newCodeCooldown.value = 60
  if (cooldownTimer !== null) return
  cooldownTimer = window.setInterval(() => {
    if (oldCodeCooldown.value > 0) oldCodeCooldown.value -= 1
    if (newCodeCooldown.value > 0) newCodeCooldown.value -= 1
    if (oldCodeCooldown.value === 0 && newCodeCooldown.value === 0 && cooldownTimer !== null) {
      window.clearInterval(cooldownTimer)
      cooldownTimer = null
    }
  }, 1000)
}

const handleSendOldCode = async () => {
  bindingAlert.value = null
  if (!requiresOldEmailCode.value) {
    bindingAlert.value = { level: 'warning', message: t('personalCenter.security.bindOnlyOldCodeDisabled') }
    return
  }
  const ok = await userProfileStore.sendChangeEmailCode({ kind: 'old' })
  if (!ok) {
    bindingAlert.value = { level: 'error', message: userProfileStore.securityError || t('personalCenter.security.sendCodeFailed') }
    return
  }
  startCooldown('old')
  bindingAlert.value = { level: 'success', message: t('personalCenter.security.sendOldCodeSuccess') }
}

const handleSendNewCode = async () => {
  bindingAlert.value = null
  const newEmail = emailForm.newEmail.trim()
  if (!newEmail) {
    bindingAlert.value = { level: 'warning', message: t('personalCenter.security.newEmailRequired') }
    return
  }
  const ok = await userProfileStore.sendChangeEmailCode({ kind: 'new', new_email: newEmail })
  if (!ok) {
    bindingAlert.value = { level: 'error', message: userProfileStore.securityError || t('personalCenter.security.sendCodeFailed') }
    return
  }
  startCooldown('new')
  bindingAlert.value = { level: 'success', message: t('personalCenter.security.sendNewCodeSuccess') }
}

const handleChangeEmail = async () => {
  bindingAlert.value = null
  const needOld = requiresOldEmailCode.value
  const oldCode = emailForm.oldCode.trim()
  const payload = {
    new_email: emailForm.newEmail.trim(),
    new_code: emailForm.newCode.trim(),
    ...(needOld ? { old_code: oldCode } : {}),
  }
  if (!payload.new_email || !payload.new_code || (needOld && !oldCode)) {
    bindingAlert.value = {
      level: 'warning',
      message: needOld ? t('personalCenter.security.changeEmailRequired') : t('personalCenter.security.bindEmailRequired'),
    }
    return
  }
  const ok = await userProfileStore.changeEmail(payload)
  if (!ok) {
    bindingAlert.value = { level: 'error', message: userProfileStore.securityError || t('personalCenter.security.changeEmailFailed') }
    return
  }
  emailForm.newEmail = ''
  emailForm.oldCode = ''
  emailForm.newCode = ''
  oldCodeCooldown.value = 0
  newCodeCooldown.value = 0
  bindingAlert.value = {
    level: 'success',
    message: needOld ? t('personalCenter.security.changeEmailSuccess') : t('personalCenter.security.bindEmailSuccess'),
  }
}

const clearTelegramWidget = () => {
  const widgetEl = telegramSectionRef.value?.telegramWidgetRef
  if (widgetEl) widgetEl.innerHTML = ''
}

const renderTelegramWidget = () => {
  if (activeTab.value !== 'bindings' || telegramLoginMode.value === 'oidc') {
    clearTelegramWidget()
    return
  }
  const widgetEl = telegramSectionRef.value?.telegramWidgetRef
  if (!showTelegramWidget.value || !widgetEl) {
    clearTelegramWidget()
    return
  }
  clearTelegramWidget()
  const script = document.createElement('script')
  script.async = true
  script.src = 'https://telegram.org/js/telegram-widget.js?22'
  script.setAttribute('data-telegram-login', telegramBotUsername.value)
  script.setAttribute('data-size', 'large')
  script.setAttribute('data-userpic', 'false')
  script.setAttribute('data-request-access', 'write')
  script.setAttribute('data-onauth', `${telegramCallbackName}(user)`)
  script.onerror = () => {
    bindingAlert.value = { level: 'error', message: t('personalCenter.security.telegramWidgetLoadFailed') }
  }
  widgetEl.appendChild(script)
}

const refreshExternalIdentityBindings = async () => {
  const [tgOk, gOk] = await Promise.all([
    userProfileStore.loadTelegramBinding(),
    userProfileStore.loadGoogleBinding(),
  ])
  return tgOk && gOk
}

const finishExternalIdentityMutation = async (successMsg: string) => {
  const refreshed = await refreshExternalIdentityBindings()
  bindingAlert.value = refreshed
    ? { level: 'success', message: successMsg }
    : { level: 'warning', message: t('personalCenter.security.externalIdentityRefreshFailed') }
}

const handleTelegramBind = async (raw: any) => {
  bindingAlert.value = null
  const id = Number(raw?.id)
  const authDate = Number(raw?.auth_date)
  const hash = String(raw?.hash || '').trim()
  if (!Number.isFinite(id) || id <= 0 || !Number.isFinite(authDate) || authDate <= 0 || !hash) {
    bindingAlert.value = { level: 'warning', message: t('personalCenter.security.telegramInvalidPayload') }
    return
  }
  const payload: TelegramAuthPayload = {
    id,
    first_name: String(raw?.first_name || '').trim(),
    last_name: String(raw?.last_name || '').trim(),
    username: String(raw?.username || '').trim(),
    photo_url: String(raw?.photo_url || '').trim(),
    auth_date: authDate,
    hash,
  }
  const ok = await userProfileStore.bindTelegram(payload)
  if (!ok) {
    bindingAlert.value = { level: 'error', message: userProfileStore.securityError || t('personalCenter.security.telegramBindFailed') }
    return
  }
  await finishExternalIdentityMutation(t('personalCenter.security.telegramBindSuccess'))
  renderTelegramWidget()
}

const handleTelegramMiniAppBind = async () => {
  bindingAlert.value = null
  if (!miniAppInitData.value) {
    bindingAlert.value = { level: 'warning', message: t('personalCenter.security.telegramMiniAppInitDataMissing') }
    return
  }
  const ok = await userProfileStore.bindTelegramMiniApp(miniAppInitData.value)
  if (!ok) {
    bindingAlert.value = { level: 'error', message: userProfileStore.securityError || t('personalCenter.security.telegramBindFailed') }
    return
  }
  await finishExternalIdentityMutation(t('personalCenter.security.telegramBindSuccess'))
}

const startTelegramOidcBind = async () => {
  bindingAlert.value = null
  try {
    sessionStorage.setItem('tg_oidc_intent', 'bind')
    const res = await userProfileAPI.telegramOidcBindStart()
    const url = String(res?.data?.data?.auth_url || '')
    if (!url) {
      bindingAlert.value = { level: 'error', message: t('personalCenter.security.telegramOidcBindFailed') }
      return
    }
    window.location.href = url
  } catch (err: any) {
    bindingAlert.value = { level: 'error', message: err?.message || t('personalCenter.security.telegramOidcBindFailed') }
  }
}

const handleUnbindTelegram = async () => {
  bindingAlert.value = null
  if (!canUnbindTelegram.value) {
    bindingAlert.value = { level: 'warning', message: t('personalCenter.security.telegramUnbindDisabledTip') }
    return
  }
  const ok = await userProfileStore.unbindTelegram()
  if (!ok) {
    bindingAlert.value = { level: 'error', message: userProfileStore.securityError || t('personalCenter.security.telegramUnbindFailed') }
    return
  }
  await finishExternalIdentityMutation(t('personalCenter.security.telegramUnbindSuccess'))
  renderTelegramWidget()
}

const handleGoogleBind = async (credential: string) => {
  if (userProfileStore.bindingGoogle) return
  bindingAlert.value = null
  const clean = String(credential || '').trim()
  if (!clean) {
    bindingAlert.value = { level: 'warning', message: t('personalCenter.security.googleInvalidCredential') }
    return
  }
  const ok = await userProfileStore.bindGoogle(clean)
  if (!ok) {
    bindingAlert.value = { level: 'error', message: userProfileStore.securityError || t('personalCenter.security.googleBindFailed') }
    return
  }
  await finishExternalIdentityMutation(t('personalCenter.security.googleBindSuccess'))
}

const handleGoogleScriptError = () => {
  bindingAlert.value = { level: 'error', message: t('personalCenter.security.googleWidgetLoadFailed') }
}

const prepareGoogleRedirectBind = async () => {
  const response = await userProfileAPI.googleRedirectBindIntent()
  const preparedIntent = createGoogleRedirectPreparedIntent(response.data.data)
  if (!preparedIntent) throw new Error('Google redirect state is invalid')
  const intent = createGoogleRedirectIntent('bind', '/me/security?tab=bindings', preparedIntent.issuedAt)
  storeGoogleRedirectIntent(getGoogleRedirectSessionStorage(), intent)
  return preparedIntent
}

const handleUnbindGoogle = async () => {
  bindingAlert.value = null
  if (!canUnbindGoogle.value) {
    bindingAlert.value = { level: 'warning', message: t('personalCenter.security.googleUnbindDisabledTip') }
    return
  }
  const ok = await userProfileStore.unbindGoogle()
  if (!ok) {
    bindingAlert.value = { level: 'error', message: userProfileStore.securityError || t('personalCenter.security.googleUnbindFailed') }
    return
  }
  await finishExternalIdentityMutation(t('personalCenter.security.googleUnbindSuccess'))
}

// 我的设备与访问事件
const otherOnlineCount = computed(() =>
  (devicesOverview.value?.devices || []).filter(d => d.online && !d.is_current).length,
)

const loadDevices = async () => {
  devicesLoading.value = true
  try {
    const res = await userProfileAPI.getDevices()
    devicesOverview.value = (res?.data?.data || null) as UserDevicesOverview | null
  } catch (err: any) {
    devicesAlert.value = {
      level: 'error',
      message: err?.message || t('needtoken.memberConsole.loadFailed'),
    }
  } finally {
    devicesLoading.value = false
  }
}

const handleKickOthers = async () => {
  deviceBusyId.value = '__others__'
  devicesAlert.value = null
  try {
    const res = await userProfileAPI.kickOtherDevices()
    const count = Number(res?.data?.data?.revoked_count ?? 0)
    devicesAlert.value = {
      level: 'success',
      message: t('needtoken.securityTabs.devices.kickOthersSuccess', { count }),
    }
    await loadDevices()
  } catch (err: any) {
    devicesAlert.value = { level: 'error', message: err?.message || t('needtoken.memberConsole.actionFailed') }
  } finally {
    deviceBusyId.value = ''
  }
}

const handleKickDevice = async (dev: UserDeviceItem) => {
  deviceBusyId.value = dev.device_id
  devicesAlert.value = null
  try {
    await userProfileAPI.kickDevice(dev.device_id)
    devicesAlert.value = {
      level: 'success',
      message: t('needtoken.securityTabs.devices.kickSuccess', { name: dev.device_name }),
    }
    await loadDevices()
  } catch (err: any) {
    devicesAlert.value = { level: 'error', message: err?.message || t('needtoken.memberConsole.actionFailed') }
  } finally {
    deviceBusyId.value = ''
  }
}

const handleBlockDevice = async (dev: UserDeviceItem) => {
  deviceBusyId.value = dev.device_id
  devicesAlert.value = null
  try {
    await userProfileAPI.blockDevice(dev.device_id, 'blocked_by_user')
    devicesAlert.value = {
      level: 'success',
      message: t('needtoken.securityTabs.devices.blockSuccess', { name: dev.device_name }),
    }
    await loadDevices()
  } catch (err: any) {
    devicesAlert.value = { level: 'error', message: err?.message || t('needtoken.memberConsole.actionFailed') }
  } finally {
    deviceBusyId.value = ''
  }
}

const handleUnblockDevice = async (dev: UserDeviceItem) => {
  deviceBusyId.value = dev.device_id
  devicesAlert.value = null
  try {
    await userProfileAPI.unblockDevice(dev.device_id)
    devicesAlert.value = {
      level: 'success',
      message: t('needtoken.securityTabs.devices.unblockSuccess', { name: dev.device_name }),
    }
    await loadDevices()
  } catch (err: any) {
    devicesAlert.value = { level: 'error', message: err?.message || t('needtoken.memberConsole.actionFailed') }
  } finally {
    deviceBusyId.value = ''
  }
}

const formatDuration = (seconds?: number | null) => {
  const s = Math.max(0, Math.floor(Number(seconds || 0)))
  if (s < 60) return t('needtoken.securityTabs.devices.durationSeconds', { s })
  const totalMinutes = Math.floor(s / 60)
  if (totalMinutes < 60) return t('needtoken.securityTabs.devices.durationMinutes', { m: totalMinutes })
  const hours = Math.floor(totalMinutes / 60)
  const mins = totalMinutes % 60
  if (hours < 24) {
    return mins > 0
      ? t('needtoken.securityTabs.devices.durationHoursMinutes', { h: hours, m: mins })
      : t('needtoken.securityTabs.devices.durationHours', { h: hours })
  }
  const days = Math.floor(hours / 24)
  const remHours = hours % 24
  return t('needtoken.securityTabs.devices.durationDaysHours', { d: days, h: remHours })
}

const formatDeviceEvent = (raw?: string) => {
  const key = String(raw || '').trim()
  if (!key) return '-'
  const i18nKey = `needtoken.securityTabs.devices.eventMap.${key}`
  const translated = t(i18nKey)
  return translated === i18nKey ? key : translated
}

const formatDateTime = (raw?: string | null) => {
  if (!raw) return '-'
  const date = new Date(raw)
  if (Number.isNaN(date.getTime())) return raw
  try {
    return new Intl.DateTimeFormat(String(locale.value || 'zh-CN'), {
      year: 'numeric',
      month: '2-digit',
      day: '2-digit',
      hour: '2-digit',
      minute: '2-digit',
    }).format(date)
  } catch {
    return date.toLocaleString()
  }
}

const onDevicesUpdatedEvent = () => {
  void loadDevices()
}

watch(activeTab, (tab) => {
  if (tab === 'bindings') {
    setTimeout(() => renderTelegramWidget(), 0)
  } else {
    clearTelegramWidget()
  }
  if (tab === 'devices') {
    void loadDevices()
    void userProfileStore.loadRecentLoginLogs(15)
  }
  if (tab === 'profile') {
    void loadTotpStatus()
  }
})

watch([showTelegramWidget, telegramBotUsername], () => {
  renderTelegramWidget()
})

onMounted(async () => {
  window.addEventListener('nt:devices-updated', onDevicesUpdatedEvent)
  const win = window as Window & Record<string, any>
  win[telegramCallbackName] = handleTelegramBind

  await Promise.all([
    appStore.loadConfig(),
    loadTotpStatus(),
    loadDevices(),
    userProfileStore.loadRecentLoginLogs(15),
    userProfileStore.loadTelegramBinding(),
    userProfileStore.loadGoogleBinding(),
  ])
  renderTelegramWidget()

  if (route.query.tgBound === '1') {
    await finishExternalIdentityMutation(t('personalCenter.security.telegramBoundOk'))
    const nextQuery = { ...route.query }
    delete nextQuery.tgBound
    void router.replace({ path: route.path, query: nextQuery })
  } else if (route.query.googleBound === '1') {
    await finishExternalIdentityMutation(t('personalCenter.security.googleBindSuccess'))
    const nextQuery = { ...route.query }
    delete nextQuery.googleBound
    void router.replace({ path: route.path, query: nextQuery })
  }
})

onUnmounted(() => {
  window.removeEventListener('nt:devices-updated', onDevicesUpdatedEvent)
  const win = window as Window & Record<string, any>
  delete win[telegramCallbackName]
  clearTelegramWidget()
  if (cooldownTimer !== null) {
    window.clearInterval(cooldownTimer)
    cooldownTimer = null
  }
})
</script>
