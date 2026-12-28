import { useKeywordFields, useTableFilters } from './TableFilters'
import { useEffect, useState } from 'react'
import { ArrowDown, ArrowUp, ArrowUpRight, ChevronsUpDown } from 'lucide-react'
import { useI18n } from '@/i18n'
import {
  AppIcon,
  Country,
  DataState,
  Pager,
  useData,
  usePageShift,
  usePanel,
  type AppInfo,
  type Market,
} from './shared'

type Match = Market & {
  track_id: string
  name: string | null
  term: string
  watch_id: number
  run_id: number
  position: number
  popularity_score: number | null
  difficulty_score: number | null
  received_at: string
  first_top10_at: string | null
}

type Stats = {
  as_of: string
  requests: number
  new_keywords: number
  matches: number
  matches_per_100: number | null
  top10: number
  top10_per_100: number | null
}

type Page = { stats: Stats; total: number; items: Match[] }
const pageSize = 10
const keyOf = (row?: Match) => row && [row.track_id, row.watch_id, row.run_id].join('/')

function Summary({ stats }: { stats: Stats }) {
  const { t, fmt, date } = useI18n()
  const counts = [
    { label: t('Fiziksel istek'), count: stats.requests },
    { label: t('Yeni sorgu'), count: stats.new_keywords },
    { label: t('Yeni eşleşme'), count: stats.matches, rate: stats.matches_per_100 },
    { label: t('İlk 10’a yeni giriş'), count: stats.top10, rate: stats.top10_per_100 },
  ]
  return (
    <>
      <div className="flex flex-wrap items-baseline justify-between gap-2 px-4 pb-3 @2xl:px-[22px]">
        <p className="subtle">{t('Son 24 saat · {date}', { date: date(stats.as_of) })}</p>
        <details className="open:w-full text-xs leading-relaxed text-slate-600">
          <summary className="font-semibold text-primary">{t('Nasıl sayılıyor?')}</summary>
          <p className="mt-2">
            {t(
              'Bir kelimenin her ülke ve dildeki ilk başarılı araması, sonuç dönmese bile yeni bir sorgu sayılır.',
            )}
          </p>
          <p>
            {t(
              'İzlenen her uygulamanın o sorguda ilk görünümü ve ilk 10’a ilk girişi ayrı sayılır. İkisi farklı günlerde olabilir.',
            )}
          </p>
          <p>
            {t(
              'Her 100 istek için hesaplanan değerler, hatalar ve tekrarlar dahil Search, Lookup ve ürün sayfası isteklerini kapsar. İstek yoksa oran gösterilmez.',
            )}
          </p>
        </details>
      </div>
      <dl className="grid grid-cols-2 gap-px border-y bg-border @2xl:grid-cols-4">
        {counts.map(({ label, count, rate }) => (
          <div key={label} className="bg-slate-50 px-4 py-3 @2xl:px-[22px]">
            <dt className="text-xs font-semibold text-slate-600">{label}</dt>
            <dd className="mt-1 flex flex-wrap items-baseline gap-x-3">
              <b className="text-xl tracking-tight">{fmt(count)}</b>
              {rate !== undefined && (
                <span className="text-xs font-semibold text-accent-foreground">
                  {t('100 istekte {rate}', { rate: rate == null ? '—' : fmt(rate) })}
                </span>
              )}
            </dd>
          </div>
        ))}
      </dl>
    </>
  )
}

export function FirstSeen({ apps }: { apps: AppInfo[] }) {
  const { t, date } = useI18n()
  const { openApp } = usePanel()
  // Validate the overlap with the preceding page before displaying any rows.
  // A live insert, removal or backdated first match can shift the offset.
  const [page, setPage] = useState(0)
  const [moved, setMoved] = useState(false)
  const filters = useTableFilters(
    useKeywordFields(true).map((field) => ({
      ...field,
      label:
        field.key === 'position'
          ? t('İlk sıra')
          : field.key === 'difficulty_score'
            ? t('İlk zorluk')
            : field.label,
    })),
    () => {
      setPage(0)
      setMoved(false)
    },
    t('İlk sıra ve ilk zorluk ile güncel popülerlik filtrelenir. Son 24 saat özeti değişmez.'),
  )
  const [sort, setSort] = useState('-received_at')
  const overlap = page ? 1 : 0
  const query = new URLSearchParams({
    limit: String(pageSize + overlap),
    offset: String(page * pageSize - overlap),
    sort,
  })
  const { data, error, loading, reload } = useData<Page>(
    '/dashboard/first-seen?' + query + filters.query,
    60000,
  )
  // Keep the summary and sort controls in place while replacing a page.
  const [previous, setPrevious] = useState<Page>()
  const movedEdge = usePageShift(page, keyOf(data?.items[0]), keyOf(data?.items.at(-1)))
  const shifted = Boolean(data && page && (data.items.length <= 1 || movedEdge))
  useEffect(() => {
    if (shifted) {
      setMoved(true)
      setPage(0)
    } else if (data) setPrevious(data)
  }, [data, shifted])
  const summary = data ?? previous
  const rows = shifted ? [] : data?.items.slice(overlap)
  function navigate(next: number) {
    setMoved(false)
    setPage(next)
  }
  const labels = {
    position: t('İlk sıra'),
    popularity_score: t('Popülerlik'),
    difficulty_score: t('İlk zorluk'),
    received_at: t('İlk görünüm'),
    first_top10_at: t('İlk 10’a giriş'),
  }
  const fields = Object.keys(labels) as (keyof typeof labels)[]
  function heading(field: keyof typeof labels) {
    const desc = sort === '-' + field
    const active = desc || sort === field
    const Icon = active ? (desc ? ArrowDown : ArrowUp) : ChevronsUpDown
    const ascending = desc || (!active && field === 'position')
    return (
      <th key={field} scope="col" aria-sort={active ? (desc ? 'descending' : 'ascending') : undefined}>
        <button
          className="sort-header min-h-10"
          title={ascending ? t('Artan sırala') : t('Azalan sırala')}
          onClick={() => {
            setMoved(false)
            setPage(0)
            setSort(ascending ? field : '-' + field)
          }}
        >
          {labels[field]}
          <Icon size={14} aria-hidden />
        </button>
      </th>
    )
  }
  return (
    <section aria-labelledby="first-seen" className="card @container mt-[var(--gap)]">
      <div className="card-head">
        <h2 id="first-seen">{t('İlk kez bulundu')}</h2>
        {filters.control}
        {error && (
          <button className="link" onClick={reload}>
            {t('Tekrar dene')}
          </button>
        )}
      </div>
      {summary && <Summary stats={summary.stats} />}
      {moved && (
        <p role="status" className="subtle px-4 py-2">
          {t('Liste değişti. İlk sayfa yeniden açıldı.')}
        </p>
      )}
      <DataState
        loading={loading && !summary}
        error={error}
        empty={data?.total === 0}
        emptyText={
          filters.active
            ? t('Eşleşen satır yok.')
            : apps.length
              ? t('İzlenen uygulamalar henüz kayıtlı aramalarda görünmedi.')
              : t('İzlenen uygulama yok.')
        }
      />
      {summary && summary.total > 0 && (
        <>
          <table className="w-full table-fixed text-left text-[13px] @max-[920px]:block" aria-busy={loading}>
            <caption className="px-4 py-3 text-left font-bold @max-[920px]:block @2xl:px-[22px]">
              {t('Tüm geçmiş · {count} eşleşme', { count: summary.total })}
            </caption>
            <thead className="bg-slate-50 text-xs text-slate-600 @max-[920px]:block">
              <tr className="border-y [&_th]:relative [&_th]:px-2 [&_th]:font-semibold @max-[920px]:flex @max-[920px]:flex-wrap @max-[920px]:px-2">
                <th scope="col" className="w-[21%] pl-[22px]! @max-[920px]:sr-only">
                  {t('Uygulama')}
                </th>
                <th scope="col" className="w-[18%] @max-[920px]:sr-only">
                  {t('Kelime')}
                </th>
                {fields.map(heading)}
              </tr>
            </thead>
            <tbody className="divide-y @max-[920px]:block">
              {rows?.map((row) => {
                const app = apps.find((a) => a.track_id === row.track_id)
                const name = row.name || app?.name || 'ID ' + row.track_id
                return (
                  <tr
                    key={row.track_id + '-' + row.watch_id}
                    className="hover:bg-slate-50/60 @min-[920px]:[&_td]:px-2 @min-[920px]:[&_td]:py-3 @max-[920px]:grid @max-[920px]:grid-cols-6 @max-[920px]:gap-3 @max-[920px]:p-4"
                  >
                    <td className="col-span-6 min-w-0 @min-[920px]:pl-[22px]!">
                      <button
                        className="flex w-full items-center gap-2.5 text-left font-bold hover:text-primary"
                        onClick={() => openApp(row.track_id, row.country, row.locale)}
                      >
                        <AppIcon app={{ icon: app?.icon }} size={34} />
                        <span className="truncate" dir="auto" title={name}>
                          {name}
                        </span>
                      </button>
                    </td>
                    <td className="col-span-6 min-w-0">
                      <a
                        className="group block text-primary"
                        href={'#result?id=' + row.run_id}
                        aria-label={[t('Sonuçları aç'), name, row.term, row.country, row.locale].join(' · ')}
                      >
                        <span className="flex items-center gap-1 font-bold group-hover:underline">
                          <bdi className="[overflow-wrap:anywhere]">{row.term}</bdi>
                          <ArrowUpRight className="shrink-0" size={15} />
                        </span>
                        <span className="mt-0.5 flex items-center gap-1 text-xs text-slate-600">
                          <Country code={row.country} /> · {row.locale}
                        </span>
                      </a>
                    </td>
                    {fields.map((field) => (
                      <td
                        key={field}
                        className={
                          field.endsWith('_at') ? 'col-span-3 text-xs text-slate-600' : 'col-span-2 font-bold'
                        }
                      >
                        <span
                          aria-hidden
                          className="mb-1 block text-xs font-medium text-slate-500 @min-[920px]:hidden"
                        >
                          {labels[field]}
                        </span>
                        {field === 'position' ? (
                          <span className="rank">#{row.position}</span>
                        ) : field === 'received_at' || field === 'first_top10_at' ? (
                          date(row[field])
                        ) : (
                          (row[field] ?? '—')
                        )}
                      </td>
                    ))}
                  </tr>
                )
              })}
            </tbody>
          </table>
          {loading && <DataState loading />}
          <Pager
            page={page}
            total={summary.total}
            size={pageSize}
            set={navigate}
            disableNext={!rows?.length}
          />
        </>
      )}
    </section>
  )
}
