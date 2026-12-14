export type NeedtokenNavIconName =
  | 'home'
  | 'gateway'
  | 'radar'
  | 'accountCheck'
  | 'help'
  | 'recharge'
  | 'rental'
  | 'redeem'
  | 'telegram'

export interface NeedtokenNavLink {
  kind: 'link'
  key: string
  path: string
  label: string
  icon?: NeedtokenNavIconName
}

export interface NeedtokenNavTopLink extends NeedtokenNavLink {
  icon: NeedtokenNavIconName
}

export interface NeedtokenNavGroup {
  kind: 'group'
  key: string
  label: string
  icon: NeedtokenNavIconName
  items: NeedtokenNavLink[]
}

export type NeedtokenNavNode = NeedtokenNavTopLink | NeedtokenNavGroup

export interface NeedtokenNavPathOptions {
  apiServicesPath?: string
  apiPlansPath?: string
}

const DEFAULT_API_SERVICES_PATH = '/api-services'
const DEFAULT_API_PLANS_PATH = '/plans'

const link = (key: string, path: string, label: string): NeedtokenNavLink => ({
  kind: 'link',
  key,
  path,
  label,
})

export function buildNeedtokenNavNodes(
  t: (key: string) => string,
  options: NeedtokenNavPathOptions = {},
): NeedtokenNavNode[] {
  const apiServicesPath = options.apiServicesPath || DEFAULT_API_SERVICES_PATH
  return [
    { kind: 'link', key: 'home', path: '/', label: t('needtoken.nav.home'), icon: 'home' },
    {
      kind: 'group',
      key: 'gateway',
      label: t('needtoken.nav.gateway'),
      icon: 'gateway',
      items: [
        link('plans', apiServicesPath, t('needtoken.nav.plans')),
        link('models', '/models', t('needtoken.nav.models')),
        link('rankings', '/rankings', t('needtoken.nav.rankings')),
        link('docs', '/docs', t('needtoken.nav.docs')),
      ],
    },
    { kind: 'link', key: 'redeem', path: '/redeem', label: t('needtoken.nav.redeem'), icon: 'redeem' },
    { kind: 'link', key: 'radar', path: '/tools/radar', label: t('needtoken.nav.radar'), icon: 'radar' },
    { kind: 'link', key: 'accountCheck', path: '/tools/codex-account', label: t('needtoken.nav.accountCheck'), icon: 'accountCheck' },
    {
      kind: 'group',
      key: 'help',
      label: t('needtoken.nav.help'),
      icon: 'help',
      items: [
        link('blog', '/blog', t('needtoken.nav.blog')),
        link('faq', '/faq', t('needtoken.nav.faq')),
      ],
    },
  ]
}

export function isNeedtokenNavItemActive(
  currentPath: string,
  item: { key: string; path?: string },
  options: NeedtokenNavPathOptions = {},
): boolean {
  if (!item.path) return false
  const apiPlansPath = options.apiPlansPath || DEFAULT_API_PLANS_PATH
  const apiServicesPath = options.apiServicesPath || DEFAULT_API_SERVICES_PATH
  if (item.key === 'plans') {
    return [apiPlansPath, apiServicesPath].some(path => currentPath === path || currentPath.startsWith(`${path}/`))
  }
  if (item.key === 'accountCheck') {
    return ['/tools/codex-account', '/tools/environment'].some(path => currentPath === path || currentPath.startsWith(`${path}/`))
  }
  return item.path === '/'
    ? currentPath === '/'
    : currentPath === item.path || currentPath.startsWith(`${item.path}/`)
}
