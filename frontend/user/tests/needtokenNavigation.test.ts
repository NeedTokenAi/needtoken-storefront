import assert from 'node:assert/strict'
import fs from 'node:fs'
import path from 'node:path'
import test from 'node:test'
import { fileURLToPath } from 'node:url'
import {
  buildNeedtokenNavNodes,
  isNeedtokenNavItemActive,
} from '../src/templates/needtoken/lib/navigation.ts'

const __dirname = path.dirname(fileURLToPath(import.meta.url))
const USER_ROOT = path.resolve(__dirname, '..')

function lookupLocaleValue(localeData: Record<string, any>, dottedKey: string): string {
  const resolved = dottedKey.split('.').reduce<any>((acc, part) => acc?.[part], localeData)
  return typeof resolved === 'string' ? resolved : ''
}

test('Needtoken navigation removes personal products dropdown and places Need Gateway before Redeem', () => {
  const nodes = buildNeedtokenNavNodes(key => key)

  assert.deepEqual(
    nodes.map(node => node.key),
    ['home', 'gateway', 'redeem', 'radar', 'accountCheck', 'help'],
  )

  // Must not render the removed "personal" dropdown or its children in navigation
  assert.equal(nodes.some(node => node.key === 'personal'), false)
  const nestedKeys = nodes.flatMap(node => (node.kind === 'group' ? node.items.map(item => item.key) : []))
  for (const removedKey of ['personal', 'recharge', 'rental', 'workstation']) {
    assert.equal(nestedKeys.includes(removedKey), false, `unexpected nav child: ${removedKey}`)
  }

  // Gateway must come before Redeem
  const gatewayIndex = nodes.findIndex(node => node.key === 'gateway')
  const redeemIndex = nodes.findIndex(node => node.key === 'redeem')
  assert.equal(gatewayIndex, 1)
  assert.equal(redeemIndex, 2)
  assert.ok(gatewayIndex < redeemIndex)

  const gatewayNode = nodes[gatewayIndex]
  assert.equal(gatewayNode?.kind, 'group')
  if (gatewayNode?.kind === 'group') {
    assert.equal(gatewayNode.label, 'needtoken.nav.gateway')
    assert.deepEqual(
      gatewayNode.items.map(item => ({ key: item.key, path: item.path, label: item.label })),
      [
        { key: 'plans', path: '/api-services', label: 'needtoken.nav.plans' },
        { key: 'models', path: '/models', label: 'needtoken.nav.models' },
        { key: 'rankings', path: '/rankings', label: 'needtoken.nav.rankings' },
        { key: 'docs', path: '/docs', label: 'needtoken.nav.docs' },
      ],
    )
  }

  const redeemNode = nodes[redeemIndex]
  assert.equal(redeemNode?.kind, 'link')
  if (redeemNode?.kind === 'link') {
    assert.equal(redeemNode.path, '/redeem')
    assert.equal(redeemNode.label, 'needtoken.nav.redeem')
  }

  const helpNode = nodes.find(node => node.key === 'help')
  assert.equal(helpNode?.kind, 'group')
  if (helpNode?.kind === 'group') {
    assert.deepEqual(
      helpNode.items.map(item => ({ key: item.key, path: item.path })),
      [
        { key: 'blog', path: '/blog' },
        { key: 'faq', path: '/faq' },
      ],
    )
  }
})

test('Needtoken navigation active-state matching covers Gateway, Redeem, and tool routes', () => {
  const nodes = buildNeedtokenNavNodes(key => key)
  const home = nodes[0]!
  const gateway = nodes[1]!
  const redeem = nodes[2]!
  const accountCheck = nodes[4]!

  assert.equal(isNeedtokenNavItemActive('/', home.kind === 'link' ? home : { key: 'home' }), true)
  assert.equal(isNeedtokenNavItemActive('/redeem', home.kind === 'link' ? home : { key: 'home' }), false)

  assert.equal(gateway.kind, 'group')
  if (gateway.kind === 'group') {
    assert.equal(gateway.items.some(item => isNeedtokenNavItemActive('/api-services', item)), true)
    assert.equal(gateway.items.some(item => isNeedtokenNavItemActive('/plans', item)), true)
    assert.equal(gateway.items.some(item => isNeedtokenNavItemActive('/models', item)), true)
    assert.equal(gateway.items.some(item => isNeedtokenNavItemActive('/rankings', item)), true)
    assert.equal(gateway.items.some(item => isNeedtokenNavItemActive('/docs', item)), true)
    assert.equal(gateway.items.some(item => isNeedtokenNavItemActive('/redeem', item)), false)
  }

  assert.equal(redeem.kind, 'link')
  if (redeem.kind === 'link') {
    assert.equal(isNeedtokenNavItemActive('/redeem', redeem), true)
    assert.equal(isNeedtokenNavItemActive('/redeem/result', redeem), true)
    assert.equal(isNeedtokenNavItemActive('/api-services', redeem), false)
  }

  assert.equal(accountCheck.kind, 'link')
  if (accountCheck.kind === 'link') {
    assert.equal(isNeedtokenNavItemActive('/tools/codex-account', accountCheck), true)
    assert.equal(isNeedtokenNavItemActive('/tools/environment', accountCheck), true)
  }
})

test('desktop topbar and mobile drawer share navNodes without personal products residue while preserving storefront routes', () => {
  const layoutSrc = fs.readFileSync(
    path.join(USER_ROOT, 'src/templates/needtoken/layout/NeedtokenLayout.vue'),
    'utf8',
  )
  const iconSrc = fs.readFileSync(
    path.join(USER_ROOT, 'src/templates/needtoken/components/NavAnimatedIcon.vue'),
    'utf8',
  )
  const routerSrc = fs.readFileSync(path.join(USER_ROOT, 'src/router/index.ts'), 'utf8')
  const homeSrc = fs.readFileSync(path.join(USER_ROOT, 'src/templates/needtoken/Home.vue'), 'utf8')
  const footerSrc = fs.readFileSync(
    path.join(USER_ROOT, 'src/templates/needtoken/components/NeedtokenFooter.vue'),
    'utf8',
  )

  // Both desktop and mobile nav sections render directly from the shared navNodes computed
  const desktopSectionMatch = layoutSrc.match(/<nav[^>]*class="nt-desktop-navigation[\s\S]*?<\/nav>/)
  const mobileSectionMatch = layoutSrc.match(/<nav[^>]*id="nt-mobile-navigation"[\s\S]*?<\/nav>/)
  assert.ok(desktopSectionMatch, 'desktop navigation markup not found')
  assert.ok(mobileSectionMatch, 'mobile navigation markup not found')
  assert.equal(desktopSectionMatch[0].includes('v-for="node in navNodes"'), true)
  assert.equal(mobileSectionMatch[0].includes('v-for="node in navNodes"'), true)

  // Removed menu & disabled workstation styling must not remain in layout or icon
  for (const obsolete of [
    'needtoken.nav.personal',
    'needtoken.nav.workstation',
    'needtoken.nav.comingSoon',
    'nt-nav-dropdown-link.is-disabled',
    'nt-mobile-disabled',
    'CATEGORY_SLUGS',
  ]) {
    assert.equal(layoutSrc.includes(obsolete), false, `NeedtokenLayout.vue should not contain ${obsolete}`)
  }
  assert.equal(iconSrc.includes("name === 'personal'"), false)
  assert.equal(iconSrc.includes('nt-anim-icon--personal'), false)
  assert.equal(iconSrc.includes('@keyframes nt-ai-q-pop'), true)

  // Business routes and home/footer links must remain intact
  assert.equal(routerSrc.includes("path: '/products'"), true)
  assert.equal(routerSrc.includes("path: '/categories/:slug'"), true)
  assert.equal(routerSrc.includes("path: '/redeem'"), true)
  assert.equal(homeSrc.includes("t('needtoken.nav.recharge')"), true)
  assert.equal(homeSrc.includes("t('needtoken.nav.rental')"), true)
  assert.equal(footerSrc.includes("path: '/categories/recharge'"), true)
  assert.equal(footerSrc.includes("path: '/categories/rental'"), true)
})

test('all three locales resolve rendered Needtoken navigation labels cleanly and keep home/footer keys', () => {
  for (const localeFile of ['zh-CN.json', 'zh-TW.json', 'en-US.json']) {
    const data = JSON.parse(fs.readFileSync(path.join(USER_ROOT, 'src/i18n/locales', localeFile), 'utf8'))
    const nodes = buildNeedtokenNavNodes(key => lookupLocaleValue(data, key))

    for (const node of nodes) {
      assert.ok(node.label.trim().length > 0, `${localeFile} missing label for ${node.key}`)
      assert.equal(node.label.includes('needtoken.'), false, `${localeFile} leaked raw key for ${node.key}`)
      if (node.kind === 'group') {
        for (const item of node.items) {
          assert.ok(item.label.trim().length > 0, `${localeFile} missing label for ${item.key}`)
          assert.equal(item.label.includes('needtoken.'), false, `${localeFile} leaked raw key for ${item.key}`)
        }
      }
    }

    // Gateway label comes before Redeem label across all locales
    assert.equal(nodes[1]?.key, 'gateway')
    assert.equal(nodes[2]?.key, 'redeem')

    // Removed nav-only keys are cleaned up while shared keys stay intact
    assert.equal(data?.needtoken?.nav?.personal, undefined)
    assert.equal(data?.needtoken?.nav?.workstation, undefined)
    assert.equal(data?.needtoken?.nav?.comingSoon, undefined)
    assert.ok(data?.needtoken?.nav?.recharge, `${localeFile} must keep needtoken.nav.recharge`)
    assert.ok(data?.needtoken?.nav?.rental, `${localeFile} must keep needtoken.nav.rental`)
    assert.ok(data?.needtoken?.nav?.gateway, `${localeFile} must keep needtoken.nav.gateway`)
    assert.ok(data?.needtoken?.nav?.redeem, `${localeFile} must keep needtoken.nav.redeem`)
  }
})
