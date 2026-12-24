import { test } from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import path from 'node:path'
import {
  getNeedtokenLocaleFallbackOrder,
  resolveNeedtokenFooterLegal,
  resolveNeedtokenLegalEntityLines,
} from '../src/templates/needtoken/lib/footerLegal.ts'

const USER_ROOT = path.resolve(import.meta.dirname, '..')

test('falls back to default copyright and empty entity lines when unset or blank', () => {
  for (const cfg of [
    null,
    undefined,
    {},
    { needtoken_display: null },
    {
      needtoken_display: {
        home_payment_badges_mode: 'fiat_cards_only',
        footer_copyright: { 'zh-CN': '   ', 'zh-TW': '', 'en-US': '' },
        footer_legal_entity: { 'zh-CN': '\n  \r\n', 'zh-TW': '', 'en-US': '' },
      },
    },
  ]) {
    assert.deepEqual(
      resolveNeedtokenFooterLegal(cfg, 'zh-CN', 'NeedToken.AI', 2026, false),
      { copyright: '© 2026 NeedToken.AI', entityLines: [] },
    )
  }
})

test('replaces every {year} placeholder in custom copyright', () => {
  const cfg = {
    needtoken_display: {
      footer_copyright: {
        'en-US': '© {year} NeedToken.AI ({year}) — All rights reserved.',
      },
    },
  }
  const result = resolveNeedtokenFooterLegal(cfg, 'en-US', 'NeedToken.AI', 2026, false)
  assert.equal(result.copyright, '© 2026 NeedToken.AI (2026) — All rights reserved.')
  assert.deepEqual(result.entityLines, [])
})

test('follows exact tri-locale fallback orders', () => {
  assert.deepEqual(getNeedtokenLocaleFallbackOrder('zh-CN'), ['zh-CN', 'en-US', 'zh-TW'])
  assert.deepEqual(getNeedtokenLocaleFallbackOrder('zh-TW'), ['zh-TW', 'zh-CN', 'en-US'])
  assert.deepEqual(getNeedtokenLocaleFallbackOrder('en-US'), ['en-US', 'zh-CN', 'zh-TW'])

  // Single English entity fills all three locales
  const enOnly = {
    needtoken_display: {
      footer_copyright: { 'zh-CN': '', 'zh-TW': '', 'en-US': '© {year} Global Brand' },
      footer_legal_entity: {
        'zh-CN': '',
        'zh-TW': '',
        'en-US': 'Operated by NeedToken Technology Limited',
      },
    },
  }
  for (const locale of ['zh-CN', 'zh-TW', 'en-US'] as const) {
    assert.deepEqual(resolveNeedtokenFooterLegal(enOnly, locale, 'NeedToken.AI', 2026, false), {
      copyright: '© 2026 Global Brand',
      entityLines: ['Operated by NeedToken Technology Limited'],
    })
  }

  // zh-CN prefers en-US over zh-TW; zh-TW prefers zh-CN over en-US; en-US prefers zh-CN over zh-TW
  const zhCNFallback = {
    needtoken_display: {
      footer_copyright: { 'zh-CN': '', 'zh-TW': '繁體版權', 'en-US': 'English Copyright' },
    },
  }
  assert.equal(
    resolveNeedtokenFooterLegal(zhCNFallback, 'zh-CN', 'NeedToken.AI', 2026, false).copyright,
    'English Copyright',
  )

  const zhTWFallback = {
    needtoken_display: {
      footer_copyright: { 'zh-CN': '简体版权', 'zh-TW': '', 'en-US': 'English Copyright' },
    },
  }
  assert.equal(
    resolveNeedtokenFooterLegal(zhTWFallback, 'zh-TW', 'NeedToken.AI', 2026, false).copyright,
    '简体版权',
  )

  const enUSFallback = {
    needtoken_display: {
      footer_copyright: { 'zh-CN': '简体版权', 'zh-TW': '繁體版權', 'en-US': '' },
    },
  }
  assert.equal(
    resolveNeedtokenFooterLegal(enUSFallback, 'en-US', 'NeedToken.AI', 2026, false).copyright,
    '简体版权',
  )
})

test('splits legal entity into at most 2 clean plain-text lines and drops blank lines', () => {
  const cfg = {
    needtoken_display: {
      footer_legal_entity: {
        'en-US': '  Operated by NeedToken Tech Ltd  \r\n\r\n  Suite 1001, Hong Kong  \r\n  Ignored Third Line  ',
      },
    },
  }
  assert.deepEqual(resolveNeedtokenLegalEntityLines(cfg, 'en-US', false), [
    'Operated by NeedToken Tech Ltd',
    'Suite 1001, Hong Kong',
  ])
})

test('strictly isolates reseller storefronts from main-site footer settings', () => {
  const cfg = {
    tenant: { mode: 'reseller' },
    needtoken_display: {
      footer_copyright: { 'en-US': '© {year} Main Corp' },
      footer_legal_entity: { 'en-US': 'Operated by Main Corp Ltd' },
    },
  }

  // Isolated via tenant.mode === 'reseller'
  assert.deepEqual(resolveNeedtokenFooterLegal(cfg, 'en-US', 'Partner Store', 2026, false), {
    copyright: '© 2026 Partner Store',
    entityLines: [],
  })

  // Isolated via explicit isReseller flag even when tenant.mode is absent
  assert.deepEqual(
    resolveNeedtokenFooterLegal(
      { needtoken_display: cfg.needtoken_display },
      'en-US',
      'Partner Store',
      2026,
      true,
    ),
    {
      copyright: '© 2026 Partner Store',
      entityLines: [],
    },
  )
})

test('keeps HTML-like text strictly plain without execution and footer component forbids v-html', () => {
  const xssPayload = '<script>alert("xss")</script> & <b>Bold</b>'
  const result = resolveNeedtokenFooterLegal(
    {
      needtoken_display: {
        footer_copyright: { 'en-US': xssPayload },
        footer_legal_entity: { 'en-US': `${xssPayload}\n<img src=x onerror=alert(1)>` },
      },
    },
    'en-US',
    'NeedToken.AI',
    2026,
    false,
  )
  assert.equal(result.copyright, xssPayload)
  assert.deepEqual(result.entityLines, [xssPayload, '<img src=x onerror=alert(1)>'])

  const footerSource = readFileSync(
    path.join(USER_ROOT, 'src/templates/needtoken/components/NeedtokenFooter.vue'),
    'utf8',
  )
  assert.ok(!footerSource.includes('v-html'), 'NeedtokenFooter.vue must never use v-html')
  assert.ok(footerSource.includes('nt-footer-legal-meta'))
  assert.ok(footerSource.includes('nt-footer-copyright'))
  assert.ok(footerSource.includes('nt-footer-entity'))
})
