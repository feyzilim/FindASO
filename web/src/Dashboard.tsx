import { useTableFilters } from './TableFilters'
import { useTableSort } from './tableSort'
import { useI18n } from '@/i18n'
import { SearchSelect } from '@/components/ui/combobox'
import { useState, useMemo, type CSSProperties, type KeyboardEvent } from 'react'
import {
  ArrowRight,
  ChartNoAxesCombined,
  ChevronRight,
  Globe2,
  Layers3,
  LayoutGrid,
  Plus,
  Pause,
  Search,
  TextSearch,
} from 'lucide-react'
import { Button } from '@/components/ui/button'
import { FirstSeen } from './FirstSeen'
import {
  AppIcon,
  Country,
  post,
  useAction,
  FieldSearch,
  Flag,
  marketWithDefault,
  PageTitle,
  go,
  usePanel,
  type AppInfo,
  type Run,
  type Overview,
} from './shared'

const seriesColors = ['#6255ee', '#22b9ab', '#ffab48', '#499cf6', '#fa7689', '#93a2b6']
function Distribution({ data }: { data: Overview }) {
  const { t, fmt, countryName, percent } = useI18n()

  const { countries, counts } = data
  const [hover, highlight] = useState(-1)
  let sum = 0
  const rows =
    countries.length > 6
      ? [
          ...countries.slice(0, 5),
          { country: '', searches: countries.slice(5).reduce((s, r) => s + r.searches, 0) },
        ]
      : countries
  const active = rows[hover]
  return (
    <section className="card flex flex-col">
      <div className="card-head">
        <h2>{t('Ülke dağılımı')}</h2>
        <Globe2 className="size-[18px] text-slate-400" />
      </div>
      <div className="distribution">
        <div className="donut" role="img" aria-label={t('Tamamlanan aramaların ülkelere göre dağılımı')}>
          <svg viewBox="0 0 144 144">
            <circle cx={72} cy={72} r={60} fill="none" stroke="#f0f2f7" strokeWidth={19} />
            {rows.map(({ country, searches }, i) => {
              const portion = (searches / counts.searches) * 100,
                start = sum
              sum += portion
              const gap = rows.length == 1 ? 0 : Math.min(portion / 4, 0.74)
              return (
                <circle
                  key={country}
                  pathLength="100"
                  cx={72}
                  cy={72}
                  r={60}
                  fill="none"
                  strokeWidth={hover === i ? 22 : 19}
                  stroke={seriesColors[i]}
                  strokeDasharray={String(portion - gap) + ' ' + String(100 - portion + gap)}
                  strokeDashoffset={-start - gap / 2}
                  transform="rotate(-90 72 72)"
                  onMouseEnter={() => highlight(i)}
                  onMouseLeave={() => highlight(-1)}
                />
              )
            })}
          </svg>
          <div>
            <b>{fmt(active?.searches ?? counts.searches)}</b>
            <span>{active ? active.country || t('Diğer') : t('Arama', { count: counts.searches })}</span>
          </div>
        </div>
        <div className="legend">
          {rows.map(({ country, searches }, i) => (
            <button
              key={country}
              onClick={() => go('searches', country ? { country } : {})}
              onMouseEnter={() => highlight(i)}
              onMouseLeave={() => highlight(-1)}
              className="legend-item"
            >
              <i style={{ backgroundColor: seriesColors[i] }} />
              {country ? (
                <>
                  <Flag code={country} />
                  <span className="truncate">{countryName(country)}</span>
                </>
              ) : (
                <span className="col-span-2">{t('Diğer')}</span>
              )}
              <b>{fmt(searches)}</b>
              <span className="text-slate-500 text-right">{percent.format(searches / counts.searches)}</span>
            </button>
          ))}
          {!rows.length && <p className="subtle text-center">{t('Henüz arama yok')}</p>}
        </div>
      </div>
    </section>
  )
}

function Chart({ recent }: { recent: Run[] }) {
  const { t, countryName } = useI18n()

  const [size, setSize] = useState(20)
  const [highlighted, highlight] = useState<number>()
  const [selected, select] = useState<number>()
  const { openResult } = usePanel()
  // Keep the newest search first in the list and at the right edge of the chart.
  const rows = useMemo(() => recent.slice(0, size), [recent, size])
  const active = Math.max(
    0,
    rows.findIndex((row) => row.run_id === selected),
  )
  const hover = rows.findIndex((row) => row.run_id === highlighted)
  function navigate(event: KeyboardEvent<HTMLDivElement>) {
    const next: Record<string, number> = {
      ArrowLeft: active + 1,
      ArrowDown: active + 1,
      ArrowRight: active - 1,
      ArrowUp: active - 1,
      Home: 0,
      End: rows.length - 1,
    }
    if (event.altKey || event.ctrlKey || event.metaKey || !(event.key in next)) return
    event.preventDefault()
    event.currentTarget.querySelectorAll('button')[next[event.key]]?.focus()
  }
  const point = (i: number) => ({
    x: rows.length === 1 ? 300 : 600 - (i * 600) / (rows.length - 1),
    y: 194 - rows[i].result_count * 0.94,
  })
  const points = rows.map((_, i) => point(i))
  const path = points
    .map(({ x, y }, i) => {
      if (i === 0) return 'M' + x + ' ' + y
      const p = points[i - 1],
        mid = (p.x + x) / 2
      return 'C' + mid + ' ' + p.y + ' ' + mid + ' ' + y + ' ' + x + ' ' + y
    })
    .join(' ')
  const target = rows[hover]
  return (
    <section className="card flex flex-col min-w-0">
      <div className="card-head">
        <h2>{t('Arama sonuçları')}</h2>
        <SearchSelect
          compact
          label={t('Grafikteki aramalar')}
          value={String(size)}
          options={[10, 20, 50, 100].map((n) => ({
            value: String(n),
            label: t('Son {count} arama', { count: n }),
          }))}
          onChange={(v) => {
            setSize(+v)
            highlight(undefined)
            select(undefined)
          }}
        />
      </div>
      <div className="px-[22px] text-xs font-medium text-slate-500 flex gap-2 items-center">
        <span className="size-2.5 rounded-full bg-primary" />
        {t('Bulunan uygulama sayısı')}
      </div>
      <div className="chart-area">
        <div className="plot">
          {[200, 150, 100, 50, 0].map((t) => (
            <div key={t} className="gridline" style={{ top: (194 - 0.94 * t) / 2 + '%' }}>
              <span>{t}</span>
            </div>
          ))}
          {points.length > 0 ? (
            <>
              <svg className="chart" viewBox="0 0 600 200" preserveAspectRatio="none" aria-hidden>
                <defs>
                  <linearGradient id="fill" x1="0" y1="0" x2="0" y2="1">
                    <stop stopColor="#7766ff" stopOpacity=".23" />
                    <stop offset="1" stopColor="#7766ff" stopOpacity=".012" />
                  </linearGradient>
                </defs>
                {points.length > 1 && <path d={path + ' L0 194 L600 194 Z'} fill="url(#fill)" />}
                <path
                  d={path}
                  fill="none"
                  stroke="#6554ee"
                  strokeWidth="2.7"
                  vectorEffect="non-scaling-stroke"
                  strokeLinecap="round"
                />
              </svg>
              {points.map(({ x, y }, i) => (
                <div key={rows[i].run_id} className="chart-point" aria-hidden style={{ left: x / 6 + '%' }}>
                  {(i === 0 || hover === i) && <i style={{ top: y / 2 + '%' }} />}
                  {((i % Math.max(1, Math.ceil((points.length - 1) / 6)) === 0 &&
                    points.length - 1 - i >= Math.ceil((points.length - 1) / 10)) ||
                    i === points.length - 1) && <span>#{rows[i].run_id}</span>}
                </div>
              ))}
              {target && (
                <div
                  className="graph-tip"
                  style={{ left: Math.max(20, Math.min(80, points[hover].x / 6)) + '%' }}
                >
                  <b>{target.term}</b>
                  <br />
                  {target.country} · {target.locale} · {t('{count} sonuç', { count: target.result_count })}
                </div>
              )}
            </>
          ) : (
            <p className="subtle absolute inset-0 grid place-items-center">
              {t('Henüz tamamlanmış arama yok')}
            </p>
          )}
        </div>
        {!!rows.length && (
          <div
            className="chart-actions"
            role="toolbar"
            aria-label={t('Arama sonuçları')}
            onKeyDown={navigate}
            onMouseLeave={(e) => highlight(e.currentTarget.matches(':focus-within') ? selected : undefined)}
          >
            {rows.map((row, i) => {
              const market = countryName(row.country) + ' · ' + row.locale
              const count = t('{count} uygulama', { count: row.result_count })
              return (
                <button
                  key={row.run_id}
                  className="hit"
                  aria-label={`#${row.run_id} · ${row.term} · ${market} · ${count}`}
                  tabIndex={i === active ? 0 : -1}
                  style={{
                    left: points[i].x / 6 + '%',
                    width: Math.min(12, 100 / Math.max(1, rows.length - 1)) + '%',
                  }}
                  onFocus={() => {
                    select(row.run_id)
                    highlight(row.run_id)
                  }}
                  onBlur={() => highlight(undefined)}
                  onMouseEnter={() => highlight(row.run_id)}
                  onClick={() => openResult(row.run_id)}
                >
                  <span className="min-w-0 flex-1 text-left">
                    <b className="block truncate">{row.term}</b>
                    <small className="block truncate">
                      #{row.run_id} · {market}
                    </small>
                  </span>
                  <span>{count}</span>
                  <ChevronRight size={16} />
                </button>
              )
            })}
          </div>
        )}
      </div>
    </section>
  )
}

function useAppFilters() {
  const { t } = useI18n()
  return useTableFilters([
    { key: 'tracked_keywords', label: t('Takipte') },
    { key: 'ranked_keywords', label: t('Sıralamada') },
    { key: 'top_10_keywords', label: t('İlk 10’da') },
  ])
}

export function AppTable({ apps, compact = false }: { apps: AppInfo[]; compact?: boolean }) {
  const { t, fmt, date } = useI18n()

  const sort = useTableSort<AppInfo>()
  const keywordColumns = [
    {
      key: 'tracked_keywords',
      label: t('Takipte'),
      hint: t('Uygulamanın en az bir kez göründüğü ve düzenli takibi açık olan kelimeler'),
    },
    {
      key: 'ranked_keywords',
      label: t('Sıralamada'),
      hint: t('Son başarılı aramada uygulamanın bulunduğu kelimeler'),
    },
    {
      key: 'top_10_keywords',
      label: t('İlk 10’da'),
      hint: t('Son başarılı aramada uygulamanın ilk 10’a girdiği kelimeler'),
    },
  ] as const

  const sorted = sort.rows(apps)
  const visible = compact ? sorted.slice(0, 5) : sorted
  const { openApp, locales } = usePanel()
  return (
    <div className="table-wrap @container">
      <table className="data-table apps-table">
        <thead>
          <tr>
            <th>{t('Uygulama')}</th>
            {keywordColumns.map(({ key, label, hint }) => sort.header(key, label, hint))}
            {!compact && sort.header('version', t('Sürüm'))}
            {sort.header('updated_at', t('Son güncelleme'))}
            <th aria-label={t('Ayrıntılar')}></th>
          </tr>
        </thead>
        <tbody>
          {visible.map((a) => {
            const open = () =>
              openApp(a.track_id, a.market_country || undefined, a.market_locale || undefined)
            return (
              <tr key={a.track_id} onClick={open} className="cursor-pointer">
                <td>
                  <button
                    onClick={(e) => {
                      e.stopPropagation()
                      open()
                    }}
                    className="flex max-w-full items-center gap-3 text-left"
                  >
                    <AppIcon app={a} />
                    <span className="min-w-0">
                      <b className="block truncate max-w-[260px]">{a.name || 'ID ' + a.track_id}</b>
                      <small className="block truncate text-slate-500 mt-0.5">
                        {a.genre || 'ID ' + a.track_id}
                      </small>
                    </span>
                  </button>
                </td>
                {keywordColumns.map(({ key, label }) => (
                  <td key={key} className="text-right" data-label={label}>
                    {key === 'top_10_keywords' ? (
                      <button
                        className="rank"
                        aria-label={t('{app} · İlk 10’da {count} kelime', {
                          app: a.name || a.track_id,
                          count: a[key],
                        })}
                        onClick={(event) => {
                          event.stopPropagation()
                          go('app', {
                            id: a.track_id,
                            ...marketWithDefault(locales, a.market_country, a.market_locale),
                            top10: '1',
                          })
                        }}
                      >
                        {fmt(a[key])}
                      </button>
                    ) : (
                      fmt(a[key])
                    )}
                  </td>
                ))}
                {!compact && (
                  <td className="app-version" data-version-label={t('Sürüm')}>
                    {a.version || '—'}
                  </td>
                )}
                <td className="app-updated text-slate-500">{date(a.updated_at)}</td>
                <td>
                  <ChevronRight className="text-slate-400 size-4" />
                </td>
              </tr>
            )
          })}
        </tbody>
      </table>
    </div>
  )
}
function DailyLookups() {
  const { t, date } = useI18n()
  const { overview, openApp } = usePanel()
  const { act, busy } = useAction()
  if (!overview?.lookup_targets?.length) return null
  return (
    <section className="card mt-5">
      <div className="card-head">
        <h2>{t('Günlük uygulama takipleri')}</h2>
      </div>
      {overview.lookup_targets.map(({ track_id, country, locale, next_at }) => {
        const app = overview.apps.find((item) => item.track_id === track_id)
        return (
          <div className="toolbar p-4 border-t" key={track_id + country + locale}>
            <button className="link max-w-full truncate" onClick={() => openApp(track_id, country, locale)}>
              {app?.name || track_id}
            </button>
            <Country code={country} />
            {locale}
            <span className="subtle">{date(next_at)}</span>
            <Button
              className="ml-auto"
              variant="outline"
              size="sm"
              disabled={busy}
              onClick={() =>
                act(
                  () => post('/apps/' + track_id + '/lookup/pause', { country, locale }),
                  t('Takip duraklatıldı.'),
                )
              }
            >
              <Pause />
              {t('Duraklat')}
            </Button>
          </div>
        )
      })}
    </section>
  )
}

export function AppsPage() {
  const { t, locale } = useI18n()

  const { overview, openAdd } = usePanel()
  const [query, set] = useState('')
  const filters = useAppFilters()
  const apps =
    overview?.apps
      .filter(filters.matches)
      .filter((a) =>
        (a.name + ' ' + a.track_id + ' ' + a.artist)
          .toLocaleLowerCase(locale)
          .includes(query.trim().toLocaleLowerCase(locale)),
      ) || []
  return (
    <>
      <PageTitle
        title={t('Uygulamalarım')}
        description={t(
          'Her anahtar kelime uygulama başına bir kez sayılır. Sıralamalar her ülke ve dildeki son başarılı aramaya dayanır.',
        )}
      >
        <Button onClick={openAdd}>
          <Plus />
          {t('Uygulama ekle')}
        </Button>
      </PageTitle>
      <section className="card">
        <div className="card-head">
          <h2>{t('{count} uygulama', { count: apps.length })}</h2>
          {filters.control}
          <FieldSearch placeholder={t('Ad veya ID ile ara')} value={query} set={set} />
        </div>
        {apps.length ? <AppTable apps={apps} /> : <p className="empty">{t('Uygulama bulunamadı.')}</p>}
      </section>
      <DailyLookups />
    </>
  )
}
export function Dashboard() {
  const { t, fmt } = useI18n()

  const { overview: data, newSearch, openAdd } = usePanel()
  const filters = useAppFilters()
  if (!data) return null
  const apps = data.apps.filter(filters.matches)
  const { counts } = data
  const metrics = [
    { label: t('İzlenen uygulama'), value: counts.apps, icon: LayoutGrid, color: '#6555ee', page: 'apps' },
    {
      label: t('Anahtar kelime', { count: counts.keywords }),
      value: counts.keywords,
      icon: TextSearch,
      color: '#1685e5',
      page: 'searches',
    },
    {
      label: t('Sıralama kaydı'),
      value: counts.ranks,
      icon: ChartNoAxesCombined,
      color: '#0aa587',
      page: 'searches',
    },
    {
      label: t('Apple Ads kaydı'),
      value: counts.ads,
      icon: Layers3,
      color: '#ed8a2a',
      page: 'jobs',
      tab: 'ads',
    },
  ]
  return (
    <>
      <PageTitle title={t('Genel bakış')}>
        <Button variant="outline" onClick={openAdd}>
          <Plus />
          {t('Uygulama ekle')}
        </Button>
        <Button onClick={() => newSearch()}>
          <Search />
          {t('Yeni arama')}
        </Button>
      </PageTitle>
      <div className="metrics">
        {metrics.map(({ label, value, icon: Icon, color, page, tab }) => (
          <button
            key={label}
            className="card metric"
            style={{ '--tone': color } as CSSProperties}
            onClick={() => go(page, tab ? { tab } : undefined)}
          >
            <div className="metric-icon">
              <Icon size={22} />
            </div>
            <div>
              <span>{label}</span>
              <b>{fmt(value)}</b>
            </div>
          </button>
        ))}
      </div>
      <div className="charts">
        <Chart recent={data.recent} />
        <Distribution data={data} />
      </div>
      <section className="card">
        <div className="card-head">
          <h2>{t('İzlenen uygulamalar')}</h2>
          {(data.apps.length > 0 || filters.active) && filters.control}
          <button className="link" onClick={() => go('apps')}>
            {t('Tümünü gör')} <ArrowRight size={15} />
          </button>
        </div>
        {apps.length ? (
          <AppTable compact apps={apps} />
        ) : filters.active ? (
          <p className="empty">{t('Eşleşen satır yok.')}</p>
        ) : (
          <div className="empty">
            <p>{t('İzlenen uygulama yok.')}</p>
            <Button variant="outline" onClick={openAdd}>
              {t('Uygulama ekle')}
            </Button>
          </div>
        )}
      </section>
      <FirstSeen apps={data.apps} />
    </>
  )
}
