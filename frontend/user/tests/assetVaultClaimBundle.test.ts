import test from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'

const root = resolve(import.meta.dirname, '..')

test('AssetVaultClaimPanel exposes proxy copy and environment bundle download controls with full trilingual i18n', () => {
  const panelSrc = readFileSync(resolve(root, 'src/components/AssetVaultClaimPanel.vue'), 'utf8')
  assert.match(panelSrc, /data-section="asset-claim-proxy"/)
  assert.match(panelSrc, /data-action="copy-claim-proxy"/)
  assert.match(panelSrc, /data-section="asset-claim-bundle"/)
  assert.match(panelSrc, /data-action="download-claim-bundle"/)
  assert.match(panelSrc, /data-action="copy-claim-bundle"/)
  assert.match(panelSrc, /delivery_package_json/)
  assert.match(panelSrc, /proxy_uri/)

  const requiredKeys = [
    'proxyLabel',
    'copyProxy',
    'bundleClaudeCage',
    'bundleAdsPower',
    'bundleBitBrowser',
    'bundleGeneric',
    'bundleHint',
    'copyBundle',
    'downloadBundle',
  ]
  for (const locale of ['zh-CN', 'zh-TW', 'en-US']) {
    const json = JSON.parse(readFileSync(resolve(root, `src/i18n/locales/${locale}.json`), 'utf8')) as {
      assetVaultClaim?: Record<string, string>
    }
    assert.ok(json.assetVaultClaim, `${locale} missing assetVaultClaim section`)
    for (const key of requiredKeys) {
      const val = json.assetVaultClaim?.[key]
      assert.equal(typeof val, 'string', `${locale} missing assetVaultClaim.${key}`)
      assert.ok(val && val.trim().length > 0, `${locale} empty assetVaultClaim.${key}`)
    }
  }
})
