import { useRef, useState } from 'react'
import { ArrowUpRight, Globe2, Pause, Play, Sparkles, Trash2 } from 'lucide-react'
import { Button } from '@/components/ui/button'
import { MarketPicker } from './MarketPicker'
import { LoopPanel } from './LoopPanel'
import { LoopSeed } from './LoopSeed'
import { DifficultyCell } from './Difficulty'
import { useKeywordFields, useTableFilters } from './TableFilters'
import { useTableSort } from './tableSort'
import { useI18n } from './i18n'
import type { AISettings } from './Settings'
import {
  api,
  AppIcon,
  AppPicker,
  Country,
  DataState,
  go,
  marketWithDefault,
  Modal,
  PageTitle,
  Pager,
  params,
  Popularity,
  useAction,
  useData,
  usePanel,
  type Market,
} from './shared'

export type Discovery = {
  id: number
  revision: number
  app_id: number | string | null
  country: string | null
  locale: string | null
  ai: boolean
  state: 'running' | 'waiting' | 'paused' | 'history'
  phase: string | null
  progress: number
  results: number
  pass: number | null
  current_country: string | null
  current_locale: string | null
}
type Page<T> = { items: T[]; total: number }
type Action = 'start' | 'pause' | 'resume' | 'delete'
type Intent = {
  action: Action
  aiRevision?: number
  row?: Discovery
  stop?: Discovery
  request: string
  app: string
  market: Market
  ai: boolean
}
const active = (d: Discovery) => d.state === 'running' || d.state === 'waiting'
const all = { country: '', locale: '' }

function phaseLabel(t: ReturnType<typeof useI18n>['t'], phase: string | null) {
  const names: Record<string, string> = {
    title: t('Başlık'),
    subtitle: t('Alt başlık'),
    description: t('Açıklama'),
    combination: t('Kombinasyon'),
    shared: t('Ortak havuz'),
    search: t('Arama'),
    metadata: t('Uygulama ayrıntıları bekleniyor'),
    ai: t('Yapay zekâ önerileri bekleniyor'),
    waiting: t('Yeni veri bekleniyor'),
    loop: t('Arşiv'),
  }
  return names[phase || ''] ?? t('Hazırlanıyor')
}

export function DiscoveryPage() {
  const { t, countryName } = useI18n()
  const { overview, locales } = usePanel()
  const { act, busy } = useAction()
  const [app, select] = useState(params().get('id') || '')
  const [market, setMarket] = useState<Market>(() =>
    params().get('country')
      ? marketWithDefault(locales, params().get('country'), params().get('locale'))
      : all,
  )
  const [ai, setAI] = useState(false)
  const [page, setPage] = useState(0)
  const [selected, show] = useState<number>()
  const [confirm, ask] = useState<Intent>()
  const retry = useRef(new Map<string, string>())
  const settings = useData<AISettings>('/settings/openrouter')
  const sort = useTableSort<Discovery>(() => setPage(0))
  const filters = useTableFilters(
    [
      { key: 'app_id', label: t('Uygulama'), app: true },
      { key: 'progress', label: t('İlerleme'), min: 0, max: 10 },
      { key: 'results', label: t('Sonuç sayısı'), min: 0 },
    ],
    () => setPage(0),
  )
  const extra = filters.query + sort.query
  const list = useData<Page<Discovery>>(
    '/discoveries?limit=20&offset=' + page * 20 + extra,
    (data) => (data.items.some((d) => active(d) && d.results < 10) ? 1000 : 10000),
    { keepDataOnError: true },
  )
  const items = list.data?.items ?? []
  const first = useData<Page<Discovery>>(page || extra ? '/discoveries?limit=1&offset=0' : null, 10000)
  const current = items.find(active) ?? (page || extra ? first.data?.items.find(active) : undefined)
  const display = items.find((d) => d.id === selected) ?? current
  const seed = useData<{ needs_seed: boolean }>(
    !app && market.country ? '/discovery-loop?' + new URLSearchParams(market) : null,
    15000,
  )
  const receipts = useRef(new Map<string, string>())
  const name = (id: string | number | null) =>
    id ? overview?.apps.find((x) => x.track_id === String(id))?.name || String(id) : t('Tüm uygulamalar')
  const label = (d: Discovery) =>
    name(d.app_id) +
    ' · ' +
    (d.country ? countryName(d.country) + ' · ' + d.locale : t('Tüm ülkeler ve diller'))
  const states = {
    running: t('Çalışıyor'),
    waiting: t('Yeni veri bekleniyor'),
    paused: t('Durduruldu'),
    history: t('Geçmiş'),
  }
  function submit(i: Intent) {
    ask(undefined)
    const { action, row, stop } = i
    const path = '/discoveries' + (row ? '/' + row.id + (action === 'delete' ? '' : '/' + action) : '')
    const data = {
      request_id: i.request,
      ...(row
        ? { revision: row.revision }
        : {
            app_id: i.app || undefined,
            ...i.market,
            ai: i.ai,
            ai_revision: i.ai ? i.aiRevision : undefined,
          }),
      stop_id: stop?.id,
      stop_revision: stop?.revision,
    }
    act(
      async () => {
        try {
          const result = await api<Discovery>(path, {
            method: action === 'delete' ? 'DELETE' : 'POST',
            body: JSON.stringify(data),
          })
          retry.current.clear()
          setPage(0)
          show(action === 'delete' ? undefined : result.id)
        } finally {
          list.reload()
          if (page || extra) first.reload()
        }
      },
      action === 'delete'
        ? t('Keşif silindi.')
        : action === 'pause'
          ? t('Keşif durduruldu.')
          : t('Keşif başladı.'),
    )
  }
  function request(action: Action, row?: Discovery) {
    const stop = action === 'start' || action === 'resume' ? current : undefined
    const key = JSON.stringify([action, row?.id, row?.revision, stop?.id, stop?.revision, app, market, ai])
    const id = retry.current.get(key) ?? crypto.randomUUID()
    retry.current.set(key, id)
    const i = {
      action,
      row,
      stop,
      request: id,
      app,
      market,
      ai: !!app && !!settings.data?.configured && ai,
      aiRevision: settings.data?.revision,
    }
    if (stop || action === 'delete') ask(i)
    else submit(i)
  }
  return (
    <>
      <PageTitle
        title={t('Kelime keşfi')}
        description={t('Uygulama ve pazar seçin. Her turda pazar başına 10 yeni kelime araştırılır.')}
      />
      <div className="grid min-w-0 gap-5">
        <section className="card">
          <fieldset
            className="grid min-w-0 items-end gap-4 p-5 lg:grid-cols-[1fr_1.2fr_auto]"
            disabled={busy}
          >
            <label className="min-w-0">
              {t('Uygulama')}
              <AppPicker
                value={app}
                allowAll
                onChange={(v) => {
                  select(v)
                  setAI(false)
                }}
              />
            </label>
            <MarketPicker discoveryTarget market={market} set={setMarket} />
            <Button disabled={!list.data || !!list.error} onClick={() => request('start')}>
              <Play />
              {t('Keşfi başlat')}
            </Button>
          </fieldset>
          {app && (
            <div className="flex flex-wrap items-center gap-3 border-t px-5 py-3">
              <label className="check">
                <input
                  type="checkbox"
                  name="ai"
                  checked={ai}
                  disabled={busy || !settings.data?.configured}
                  onChange={(e) => setAI(e.target.checked)}
                />
                {t('Öncelikli kelimeler bittiğinde OpenRouter kullan')}
              </label>
              <a
                href="#settings"
                className="inline-flex items-center gap-1 text-xs font-semibold text-primary"
              >
                <Sparkles size={14} />
                {settings.data?.configured ? t('Ücretli model') + ' · ' + settings.data.model : t('Ayarlar')}
              </a>
            </div>
          )}
          {seed.data?.needs_seed && market.country && !app && (
            <LoopSeed
              key={market.country + market.locale}
              market={market}
              reload={seed.reload}
              receipts={receipts.current}
            />
          )}
        </section>
        <section className="card min-w-0">
          <div className="card-head">
            <h2>{t('Keşifler')}</h2>
            <div className="toolbar">
              {filters.control}
              <Button size="sm" variant="outline" onClick={() => go('searches', { source: 'automatic' })}>
                {t('Otomatik aramaları gör')}
                <ArrowUpRight />
              </Button>
            </div>
          </div>
          <DataState
            error={list.error}
            loading={list.loading}
            empty={!!list.data && !items.length}
            emptyText={
              filters.active
                ? t('Sonuç bulunamadı.')
                : t('Henüz keşif yok. Yukarıdan ilk keşfinizi başlatın.')
            }
          />
          {items.length > 0 && (
            <div className="table-wrap">
              <table className="data-table">
                <thead>
                  <tr>
                    <th>{t('Uygulama')}</th>
                    <th>{t('Pazar')}</th>
                    <th>{t('Durum')}</th>
                    {sort.header('progress', t('İlerleme'))}
                    {sort.header('results', t('Sonuç sayısı'))}
                    <th className="text-right">{t('İşlemler')}</th>
                  </tr>
                </thead>
                <tbody>
                  {items.map((d) => {
                    const info = overview?.apps.find((x) => x.track_id === String(d.app_id))
                    return (
                      <tr key={d.id} className={d.id === display?.id ? 'bg-accent/50' : ''}>
                        <td>
                          <button
                            className="flex items-center gap-2 text-left font-semibold"
                            onClick={() => show(d.id)}
                          >
                            {info ? (
                              <AppIcon app={info} size={28} />
                            ) : (
                              <Globe2 className="size-5 text-muted-foreground" />
                            )}
                            <span className="max-w-48 truncate">{name(d.app_id)}</span>
                          </button>
                          <span className="subtle">
                            #{d.id}
                            {d.ai ? ' · AI' : ''}
                          </span>
                        </td>
                        <td>
                          {d.country ? (
                            <>
                              <Country code={d.country} /> · {d.locale}
                            </>
                          ) : (
                            t('Tüm ülkeler ve diller')
                          )}
                          {!d.country && d.current_country && (
                            <div className="subtle">
                              <Country code={d.current_country} /> · {d.current_locale}
                            </div>
                          )}
                        </td>
                        <td>
                          <span
                            className={
                              'state inline-flex items-center rounded-full ' +
                              (active(d) ? 'good' : 'neutral')
                            }
                          >
                            <i />
                            {states[d.state]}
                          </span>
                          {active(d) && d.state !== 'waiting' && (
                            <div className="subtle mt-1" role="status">
                              {phaseLabel(t, d.phase)}
                            </div>
                          )}
                        </td>
                        <td>
                          <span className="tabular-nums">{d.progress}/10</span>
                          <div className="mt-1 h-1 w-20 overflow-hidden rounded bg-slate-100">
                            <div className="h-full bg-primary" style={{ width: d.progress * 10 + '%' }} />
                          </div>
                        </td>
                        <td>
                          <button className="font-semibold text-primary" onClick={() => show(d.id)}>
                            {t('Sonuçlar')} ({d.results})
                          </button>
                        </td>
                        <td>
                          <div className="flex justify-end gap-2">
                            {d.state !== 'history' && (
                              <Button
                                size="sm"
                                variant="outline"
                                disabled={busy}
                                onClick={() => request(active(d) ? 'pause' : 'resume', d)}
                              >
                                {active(d) ? (
                                  <>
                                    <Pause />
                                    {t('Keşfi durdur')}
                                  </>
                                ) : (
                                  <>
                                    <Play />
                                    {t('Devam et')}
                                  </>
                                )}
                              </Button>
                            )}
                            <Button
                              size="icon-sm"
                              variant="ghost"
                              aria-label={t('Sil') + ' #' + d.id}
                              disabled={busy}
                              onClick={() => request('delete', d)}
                            >
                              <Trash2 />
                            </Button>
                          </div>
                        </td>
                      </tr>
                    )
                  })}
                </tbody>
              </table>
            </div>
          )}
          <Pager page={page} total={list.data?.total} set={setPage} />
        </section>
        {display && <Results key={display.id} row={display} label={label(display)} />}
        {!app && (
          <details className="min-w-0">
            <summary className="cursor-pointer font-semibold text-sm">{t('Tarama ilerlemesi')}</summary>
            <LoopPanel />
          </details>
        )}
      </div>
      <Modal
        open={!!confirm}
        onClose={() => ask(undefined)}
        title={confirm?.stop ? t('Keşfi değiştir') : t('Keşfi sil')}
      >
        {confirm && (
          <div className="grid gap-4">
            {confirm.stop ? (
              <>
                <p>{t('Etkin keşif duracak ve ilerlemesi kaydedilecek.')}</p>
                <p className="subtle">
                  #{confirm.stop.id} · {label(confirm.stop)}
                </p>
                <strong>
                  {confirm.row
                    ? label(confirm.row)
                    : name(confirm.app) +
                      ' · ' +
                      (confirm.market.country
                        ? countryName(confirm.market.country) + ' · ' + confirm.market.locale
                        : t('Tüm ülkeler ve diller'))}
                </strong>
              </>
            ) : (
              <>
                <strong>{confirm.row && label(confirm.row)}</strong>
                <p>{t('Keşif listeden kaldırılır. Aramalar, sıralamalar ve takipler korunur.')}</p>
              </>
            )}
            <div className="flex justify-end gap-2">
              <Button variant="outline" onClick={() => ask(undefined)}>
                {t('Vazgeç')}
              </Button>
              <Button onClick={() => submit(confirm)}>
                {confirm.stop ? t('Durdur ve başlat') : t('Keşfi sil')}
              </Button>
            </div>
          </div>
        )}
      </Modal>
    </>
  )
}

type Result = Market & {
  id: number
  term: string
  run_id: number
  position: number | null
  popularity_score: number | null
  difficulty_score: number | null
  fresh: boolean
  source: string
  state: string
  received_at: string | null
}
function Results({ row, label }: { row: Discovery; label: string }) {
  const { t, date } = useI18n()
  const { openResult } = usePanel()
  const [page, setPage] = useState(0)
  const filters = useTableFilters(useKeywordFields(!row.app_id), () => setPage(0))
  const sort = useTableSort<Result>(() => setPage(0))
  const history = useData<Page<Result>>(
    '/discoveries/' + row.id + '/results?limit=50' + filters.query + sort.query + '&offset=' + page * 50,
    active(row) && page === 0 ? (row.results < 10 ? 1000 : 10000) : 0,
    { keepDataOnError: true },
  )
  return (
    <section className="card min-w-0">
      <div className="card-head">
        <div>
          <h2>
            {t('Keşif sonuçları')} · #{row.id}
          </h2>
          <p className="subtle">{label}</p>
        </div>
        {filters.control}
      </div>
      <DataState
        loading={history.loading}
        error={history.error}
        empty={history.data?.total === 0}
        emptyText={t('Sonuçlar hazır olduğunda burada görünecek.')}
      />
      {!!history.data?.items.length && (
        <div className="table-wrap">
          <table className="data-table">
            <thead>
              <tr>
                <th>{t('Kelime')}</th>
                {sort.header('popularity_score', t('Popülerlik'))}
                {sort.header('position', t('Sıra'))}
                {sort.header('difficulty_score', t('Zorluk'))}
                <th>{t('Pazar')}</th>
                <th>{t('Kaynak')}</th>
                {sort.header('received_at', t('Ölçüm'))}
              </tr>
            </thead>
            <tbody>
              {history.data.items.map((r) => (
                <tr key={r.id}>
                  <td>
                    <button
                      className="font-semibold text-primary"
                      title={t('Sonuçları aç')}
                      onClick={() => openResult(r.run_id)}
                    >
                      {r.term}
                    </button>
                  </td>
                  <td>
                    <Popularity row={r} />
                  </td>
                  <td>{r.position ?? (r.state === 'done' ? t('Listede yok') : '—')}</td>
                  <DifficultyCell row={r} />
                  <td>
                    <Country code={r.country} /> · {r.locale}
                  </td>
                  <td>
                    {r.source === 'ai' ? t('AI önerisi') : phaseLabel(t, r.source)}
                    <div className="subtle">
                      {r.fresh ? t('Yeni') : r.received_at ? t('Arşiv') : t('Paylaşılan iş')}
                    </div>
                  </td>
                  <td>
                    {r.state === 'cancelled'
                      ? t('İptal edildi')
                      : r.state === 'failed' || r.state === 'invalid'
                        ? t('Başarısız')
                        : r.received_at
                          ? date(r.received_at)
                          : t('Sırada')}
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
      <Pager page={page} size={50} total={history.data?.total} set={setPage} />
    </section>
  )
}
