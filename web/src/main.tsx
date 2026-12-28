import { GettingStarted } from './GettingStarted'
import { LanguageProvider, useI18n } from '@/i18n'
import { lazy, Suspense, useState, useEffect, useMemo, type ReactNode } from 'react'
import { createRoot } from 'react-dom/client'
import { Dialog } from 'radix-ui'
import {
  CheckCircle2,
  ChevronRight,
  CircleAlert,
  Command,
  Compass,
  Settings,
  LayoutDashboard,
  LayoutGrid,
  ListChecks,
  PanelLeft,
  Radio,
  RefreshCw,
  Search,
  X,
} from 'lucide-react'
import '@fontsource-variable/manrope'
import './index.css'
import { Input } from '@/components/ui/input'
import { Button } from '@/components/ui/button'
import {
  DataState,
  Modal,
  AppIcon,
  Panel,
  Flag,
  marketWithDefault,
  go,
  params,
  usePanel,
  useData,
  useDebounced,
  type Overview,
  type Store,
  type Run,
  type AdsSessionState,
  type SearchPreset,
} from './shared'
import { Dashboard, AppsPage } from './Dashboard'
import { AppPage, AddApp } from './Apps'
import { ResultPage, Searches, SearchForm, useSearchBatch } from './Search'
const DiscoveryPage = lazy(() => import('./Discovery').then((m) => ({ default: m.DiscoveryPage })))
const SettingsPage = lazy(() => import('./Settings').then((m) => ({ default: m.SettingsPage })))
const JobsPage = lazy(() => import('./Operations').then((m) => ({ default: m.JobsPage })))

function QuickFind({ close }: { close: () => void }) {
  const { t, countryName } = useI18n()

  const { overview, newSearch, openResult, openApp } = usePanel()
  const [q, set] = useState('')
  const query = useDebounced(q.trim())
  const watches = useData<{
    items: (Pick<Run, 'term' | 'country' | 'locale' | 'watch_id'> & { last_run_id: number })[]
  }>('/watches?' + new URLSearchParams({ view: 'quick', q: query, limit: '5' }))
  const match = (s: string) => s.toLowerCase().includes(q.trim().toLowerCase())
  const apps = overview?.apps.filter((a) => match(a.name + ' ' + a.track_id)).slice(0, 4) || []
  const rows = query === q.trim() ? (watches.data?.items ?? []) : []
  return (
    <Modal open title={t('Hızlı arama')} onClose={close}>
      <Input
        placeholder={t('Uygulama veya kelime ara…')}
        aria-label={t('Hızlı arama')}
        autoCapitalize="none"
        lang="und"
        className="lowercase placeholder:normal-case"
        autoFocus
        value={q}
        onChange={(e) => set(e.target.value)}
      />
      <div>
        {apps.map((a) => (
          <button
            className="quick"
            key={a.track_id}
            onClick={() => {
              close()
              openApp(a.track_id, a.market_country || undefined, a.market_locale || undefined)
            }}
          >
            <AppIcon app={a} size={30} />
            {a.name || a.track_id}
            <ChevronRight />
          </button>
        ))}
      </div>
      <div>
        {rows.map((w) => (
          <button
            className="quick"
            key={w.watch_id}
            onClick={() => {
              close()
              openResult(w.last_run_id)
            }}
          >
            <Flag code={w.country} />
            <span className="min-w-0 [overflow-wrap:anywhere]">
              <b>{w.term}</b>
              <span className="text-slate-500">
                {' '}
                · {countryName(w.country)} · {w.locale}
              </span>
            </span>
            <ChevronRight />
          </button>
        ))}
      </div>
      <Button
        variant="outline"
        onClick={() => {
          close()
          newSearch({ term: q })
        }}
      >
        <Search />
        {t('App Store’da ara')}
      </Button>
    </Modal>
  )
}
// Keep old bookmarks useful after consolidating the sidebar.
function panelHash() {
  const route = location.hash.split('?')[0]
  const redirect = new Map([
    ['#lookup', '#apps'],
    ['#system', '#settings?tab=system'],
    ['#ads', '#jobs?tab=ads'],
  ]).get(route)
  if (redirect) history.replaceState(history.state, '', redirect)
  return location.hash
}

function App() {
  const { t, countryName, locale, fmt } = useI18n()

  const menu = [
    { id: 'overview', label: t('Genel bakış'), icon: LayoutDashboard, group: t('Panel') },
    { id: 'apps', label: t('Uygulamalarım'), icon: LayoutGrid },
    { id: 'searches', label: t('Kelime aramaları'), icon: Search, group: t('Araştırma') },
    { id: 'tracking', label: t('Kelime takibi'), icon: Radio },
    { id: 'discover', label: t('Kelime keşfi'), icon: Compass },
    { id: 'jobs', label: t('İş kuyruğu'), icon: ListChecks, group: t('Yönetim') },
    { id: 'settings', label: t('Ayarlar'), icon: Settings },
  ]

  const [hash, setHash] = useState(panelHash)
  const page = hash.slice(1).split('?')[0] || 'overview'
  const [small, shrink] = useState(false),
    [mobile, toggle] = useState(false)
  const [adding, add] = useState(false),
    [quick, find] = useState(false)
  const [preset, show] = useState<SearchPreset>()
  const batch = useSearchBatch()
  const [toast, say] = useState<{ message: string; kind?: string }>()
  const [refreshing, spin] = useState(false)
  const info = useData<Overview>('/dashboard', 60000, { keepDataOnError: true })
  const states = useData('/status', 15000)
  const generalSettings = page === 'settings' && params().get('tab') !== 'system'
  const adsSession = useData<AdsSessionState>('/ads/session', generalSettings ? 30000 : 60000)
  const adsExpired = adsSession.data?.state === 'expired'
  const adsSuspected = adsSession.data?.health === 'suspected'
  const stores = useData<Store[]>('/locales', 0, { keepDataOnError: true })
  const locales = useMemo(
    () =>
      [...(stores.data || [])].sort((a, b) =>
        countryName(a.country).localeCompare(countryName(b.country), locale),
      ),
    [stores.data, countryName, locale],
  )
  const panel = {
    overview: info.data,
    status: states.data,
    adsSession,
    locales,
    refresh: () => {
      info.reload()
      states.reload()
      adsSession.reload()
      if (stores.error) stores.reload()
    },
    openApp: (id: string, country?: string, locale?: string) =>
      go('app', { id, ...marketWithDefault(locales, country, locale) }),
    openResult: (id: number) => go('result', { id }),
    newSearch: (p: SearchPreset = {}) => {
      if (batch.sending && !p.track) say({ message: t('Durduruluyor…') })
      else show(p)
    },
    openAdd: () => add(true),
    notify: (message: string, kind?: 'error' | 'success') => say({ message, kind }),
  }
  useEffect(() => {
    const route = () => {
      setHash(panelHash())
      window.scrollTo(0, 0)
      toggle(false)
      show(undefined)
      add(false)
      find(false)
      info.reload()
    }
    const key = (event: KeyboardEvent) => {
      if ((event.metaKey || event.ctrlKey) && event.key.toLowerCase() === 'k') {
        event.preventDefault()
        if (!document.querySelector('[role=dialog]')) find(true)
      }
    }
    const narrow = matchMedia('(max-width: 850px)')
    const closeDrawer = () => toggle(false)
    narrow.addEventListener('change', closeDrawer)
    window.addEventListener('hashchange', route)
    window.addEventListener('keydown', key)
    return () => {
      narrow.removeEventListener('change', closeDrawer)
      window.removeEventListener('hashchange', route)
      window.removeEventListener('keydown', key)
    }
  }, [])
  useEffect(() => {
    if (toast) {
      const t = setTimeout(() => say(undefined), 4200)
      return () => clearTimeout(t)
    }
  }, [toast])
  const active = page === 'app' ? 'apps' : page === 'result' ? 'searches' : page
  const title = menu.find((m) => m.id === active)?.label || t('Genel bakış')
  useEffect(() => {
    document.title = title + ' · FindASO'
  }, [title])
  const st = states.data
  const pending = st ? st.queued + st.processing + st.lookup.queued + st.lookup.processing : 0
  const healthy = st?.live && st.workers?.ready && !st.disk_paused && !states.error
  const reload = () => {
    spin(true)
    window.dispatchEvent(new Event('panel-reload'))
    setTimeout(() => spin(false), 750)
  }
  let view: ReactNode
  switch (page) {
    case 'apps':
      view = <AppsPage />
      break
    case 'app':
      view = <AppPage />
      break
    case 'discover':
      view = <DiscoveryPage />
      break
    case 'jobs':
      view = <JobsPage />
      break
    case 'settings':
      view = <SettingsPage />
      break
    case 'tracking':
    case 'searches':
      view = <Searches tracking={page === 'tracking'} />
      break
    case 'result':
      view = <ResultPage />
      break
    default:
      view = <Dashboard />
  }
  const sidebar = (
    <aside className="side">
      {mobile && <Dialog.Title className="sr-only">{t('Ana menü')}</Dialog.Title>}
      <div className="brand-row">
        <a className="brand" href="#overview" aria-label="FindASO" onClick={() => toggle(false)}>
          <img src="/logo.svg" alt="" />
          <span>FindASO</span>
        </a>
        <button
          className="icon-btn"
          aria-label={mobile ? t('Menüyü kapat') : small ? t('Menüyü genişlet') : t('Menüyü daralt')}
          aria-controls="main-nav"
          aria-expanded={mobile ? undefined : !small}
          onClick={() => (mobile ? toggle(false) : shrink(!small))}
        >
          <PanelLeft />
        </button>
      </div>
      <nav id="main-nav">
        {menu.map(({ id, label, group, icon: Icon }) => (
          <div key={id}>
            {group && <p className="group-label">{group}</p>}
            <a
              href={'#' + id}
              title={label}
              aria-current={active === id ? 'page' : undefined}
              onClick={() => toggle(false)}
            >
              <Icon />
              <span>{label}</span>
              {id === 'apps' && info.data && <small>{fmt(info.data.counts.apps)}</small>}
              {id === 'jobs' && pending > 0 && <small>{fmt(pending)}</small>}
              {id === 'settings' && (adsExpired || adsSuspected) && (
                <small
                  title={
                    adsExpired
                      ? t('Apple Ads oturumunun süresi doldu')
                      : t('Apple Ads oturumunu kontrol edin')
                  }
                >
                  !
                </small>
              )}
            </a>
          </div>
        ))}
      </nav>
    </aside>
  )
  return (
    <Panel.Provider value={panel}>
      <div className={'layout' + (small ? ' fold' : '')}>
        {!mobile && sidebar}
        <div className="workspace">
          <header className="topbar">
            <Dialog.Root open={mobile} onOpenChange={toggle}>
              <Dialog.Trigger asChild>
                <button className="icon-btn mobile-menu" aria-label={t('Menüyü aç')}>
                  <PanelLeft />
                </button>
              </Dialog.Trigger>
              <Dialog.Portal>
                <Dialog.Overlay className="scrim" />
                <Dialog.Content asChild aria-describedby={undefined}>
                  {sidebar}
                </Dialog.Content>
              </Dialog.Portal>
            </Dialog.Root>
            <button className="find" data-short-label={t('Ara')} onClick={() => find(true)}>
              <Search size={17} />
              <span>{t('Uygulama veya kelime ara')}</span>
              <kbd>
                <Command size={11} /> K
              </kbd>
            </button>
            <div className="ml-auto flex items-center gap-3">
              <button
                onClick={() => go('settings', { tab: 'system' })}
                className={'health ' + (healthy ? 'ok' : '')}
              >
                <i />
                {healthy
                  ? t('Sistem aktif')
                  : states.error
                    ? t('Bağlantı yok')
                    : st
                      ? t('Sistem uyarısı')
                      : t('Bağlanıyor')}
              </button>
              <i className="divider" />
              <button
                className="icon-btn"
                aria-label={t('Verileri yenile')}
                title={t('Verileri yenile')}
                onClick={reload}
              >
                <RefreshCw className={refreshing ? 'animate-spin' : ''} />
              </button>
            </div>
          </header>
          <main key={page === 'settings' || page === 'jobs' ? page : hash}>
            {!preset && batch.sending && <p role="status">{t('Durduruluyor…')}</p>}
            {!preset && !batch.sending && batch.pending && (
              <div className="card toolbar mb-4 p-4" role="status">
                <span>
                  {t('Toplu aramada {done} / {total} kelime kaydedildi.', {
                    done: batch.pending.total - batch.pending.terms.length,
                    total: batch.pending.total,
                  })}{' '}
                  {batch.pending.country} · {batch.pending.locale}
                </span>
                <Button variant="outline" onClick={() => show({})}>
                  {t('Toplu aramaya devam et')}
                </Button>
              </div>
            )}
            {adsSuspected && !adsExpired && !generalSettings && (
              <div role="alert" className="card mb-4 text-sm font-semibold text-amber-800">
                <a href="#settings" className="flex items-center gap-2 p-4">
                  <CircleAlert className="size-4 shrink-0" />
                  {t('Apple Ads art arda {count} kez 503 döndürdü. Oturumu kontrol edin.', {
                    count: adsSession.data!.html_503s,
                  })}
                </a>
              </div>
            )}
            {adsExpired && !generalSettings && (
              <div role="alert" className="card mb-4 text-sm font-semibold text-red-700">
                <a href="#settings" className="block p-4">
                  {t(
                    'Apple Ads oturumunun süresi doldu. Kelime popülerliği güncellenmiyor. Yeni oturum girmek için tıklayın.',
                  )}
                </a>
              </div>
            )}
            {(info.error || stores.error) && (
              <div className="card toolbar mb-4 p-4" role="alert">
                <span className="text-red-700">{info.error || stores.error}</span>
                {info.data && stores.data && <span>{t('Son alınan veriler gösteriliyor.')}</span>}
                <Button onClick={reload}>{t('Tekrar dene')}</Button>
              </div>
            )}
            {page === 'settings' || (info.data && stores.data) ? (
              <Suspense fallback={<DataState loading />}>{view}</Suspense>
            ) : (
              !info.error && !stores.error && <DataState loading />
            )}
          </main>
        </div>
      </div>
      {preset && <SearchForm preset={preset} batch={batch} onClose={() => show(undefined)} />}
      {adding && <AddApp close={() => add(false)} />}
      {quick && <QuickFind close={() => find(false)} />}
      {info.data && stores.data && !adsSession.loading && <GettingStarted route={hash} />}
      {toast && (
        <div role="status" className={'toast ' + (toast.kind || 'success')}>
          {toast.kind === 'error' ? <CircleAlert /> : <CheckCircle2 />}
          <span>{toast.message}</span>
          <button aria-label={t('Kapat')} onClick={() => say(undefined)}>
            <X size={16} />
          </button>
        </div>
      )}
    </Panel.Provider>
  )
}
// Carry over only known preferences and in-progress drafts before the first render.
function upgradeKeys(storage: Storage, keys: string[]) {
  for (const key of keys) {
    const previous = 'openaso.' + key
    const current = 'findaso.' + key
    const value = storage.getItem(previous)
    if (value === null) continue
    if (storage.getItem(current) === null) storage.setItem(current, value)
    storage.removeItem(previous)
  }
}
try {
  upgradeKeys(localStorage, ['language', 'guide.v1', 'githubStar.v1'])
  upgradeKeys(sessionStorage, ['guide.app', 'searchBatch'])
} catch {
  // The panel also supports browsers with storage disabled.
}

createRoot(document.getElementById('root')!).render(
  <LanguageProvider>
    <App />
  </LanguageProvider>,
)
