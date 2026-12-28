import { useTableFilters } from './TableFilters'
import { useTableSort } from './tableSort'
import { useI18n } from '@/i18n'
import { SearchSelect } from '@/components/ui/combobox'
import { useEffect, useState } from 'react'
import { Archive, ArrowLeft, Ban, Database, Download, Gauge, RefreshCw, RotateCcw } from 'lucide-react'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import {
  Country,
  useCountryChoice,
  DataState,
  FieldSearch,
  Modal,
  PageTitle,
  Pager,
  Score,
  StateBadge,
  lowerKeyword,
  go,
  params,
  post,
  useAction,
  useData,
  usePanel,
} from './shared'

const pageSize = 25

function RawLink({ id }: { id: number }) {
  const { t } = useI18n()

  return (
    <a
      href={`/api/v1/raw/${id}`}
      download
      className="link inline-flex items-center gap-1.5 whitespace-nowrap"
    >
      <Download size={15} /> {t('Ham yanıt #')}
      {id}
    </a>
  )
}

function Replay({ path, state, reload }: { path: string; state: string; reload: () => void }) {
  const { t, errorText } = useI18n()

  const { act, busy } = useAction()
  const { notify } = usePanel()
  async function replay() {
    const result = await post<{ state: string; error_message?: string }>(path + '/replay')
    reload()
    if (result.state === 'done') notify(t('Arşivdeki yanıt doğrulandı.'), 'success')
    else
      notify(
        result.error_message ? errorText(result.error_message) : t('Arşivdeki yanıt doğrulanamadı.'),
        'error',
      )
  }
  return (
    <Button variant="outline" size="sm" disabled={busy} onClick={() => act(replay)}>
      <RotateCcw /> {state === 'done' ? t('Arşivi doğrula') : t('Arşivden işle')}
    </Button>
  )
}

type Job = {
  kind: 'search' | 'lookup'
  run_id: number
  country: string
  locale: string
  state: string
  cancellable: boolean
  term?: string
  track_ids?: (number | string)[]
  scheduled_at: string
  river_state?: string
  river_scheduled_at?: string
  http_attempts: number
  http_status?: number
  attempt_id?: number
  retry_at?: string
  retry_of?: number
  retried_by?: number
  error_message?: string
}

type LookupRun = {
  country: string
  locale: string
  state: string
  scheduled_at: string
  received_at: string | null
  error_message?: string
  attempt_id: number | null
  apps: { track_id: string; returned: boolean | null }[]
  attempts: {
    attempt_id: number
    started_at: string
    received_at: string | null
    status: number | null
    error_message?: string
  }[]
}

function LookupDetails({ id, close, reloadList }: { id: number; close: () => void; reloadList: () => void }) {
  const { t, date, errorText } = useI18n()

  const { openApp } = usePanel()
  const sort = useTableSort<LookupRun['apps'][number]>()
  const filters = useTableFilters([{ key: 'track_id', label: t('Uygulama kimliği'), text: true }])
  const path = `/lookups/${id}`
  const { data, loading, error, reload } = useData<LookupRun>(path, 10000)
  const apps = (data?.apps || []).filter(filters.matches)
  return (
    <Modal open title={`Lookup #${id}`} onClose={close}>
      <DataState loading={loading} error={error} />
      {data && (
        <div className="space-y-4 text-sm">
          <div className="toolbar">
            <Country code={data.country} />
            {data.locale}
            <StateBadge state={data.state} />
            <span className="subtle">
              {data.received_at ? t('Alındı') : t('Planlandı')} ·{' '}
              {date(data.received_at || data.scheduled_at)}
            </span>
          </div>
          {data.error_message && <p className="break-words text-red-700">{errorText(data.error_message)}</p>}
          {filters.control}
          {filters.active && !apps.length && <p className="empty">{t('Eşleşen satır yok.')}</p>}
          <div className="table-wrap">
            <table className="data-table">
              <thead>
                <tr>
                  {sort.header('track_id', t('Uygulama kimliği'))}
                  <th>{t('Yanıt')}</th>
                </tr>
              </thead>
              <tbody>
                {sort.rows(apps).map((app) => (
                  <tr key={app.track_id}>
                    <td>
                      <button
                        className="link"
                        onClick={() => {
                          close()
                          openApp(app.track_id, data.country, data.locale)
                        }}
                      >
                        {app.track_id}
                      </button>
                    </td>
                    <td>
                      {app.returned == null
                        ? t('Doğrulanmadı')
                        : app.returned
                          ? t('Yanıtta var')
                          : t('Yanıtta yok')}
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
          {!!data.attempts.length && (
            <div>
              <h3 className="mb-2 font-semibold">{t('İstek geçmişi')}</h3>
              {data.attempts.map((a) => (
                <div className="toolbar border-t border-slate-100 py-2" key={a.attempt_id}>
                  <span>{date(a.started_at)}</span>
                  <span className="subtle">{a.status ? `HTTP ${a.status}` : t('Durum kodu yok')}</span>
                  {a.received_at && <RawLink id={a.attempt_id} />}
                  {a.error_message && <span className="text-red-700">{errorText(a.error_message)}</span>}
                </div>
              ))}
            </div>
          )}
          {data.state !== 'cancelled' &&
            data.attempts.some(
              (a) => a.attempt_id === data.attempt_id && a.status === 200 && !a.error_message,
            ) && (
              <Replay
                path={path}
                state={data.state}
                reload={() => {
                  reload()
                  reloadList()
                }}
              />
            )}
        </div>
      )}
    </Modal>
  )
}

export function JobsPage() {
  return params().get('tab') === 'ads' ? <AdsReports /> : <JobQueue />
}

function JobsHeader({ ads = false, reload }: { ads?: boolean; reload: () => void }) {
  const { t } = useI18n()
  return (
    <>
      <PageTitle
        title={t('İşler')}
        description={
          ads
            ? t(
                'Son 20 kayıtta aylık raporları ve kelimeye özel popülerlik sorgularını inceleyin. Daha eski kayıtları kimlikle açabilirsiniz.',
              )
            : t('Arama ve Lookup işlerini izleyin, hataları inceleyin ve yeniden deneyin.')
        }
      >
        <Button variant="outline" onClick={reload}>
          <RefreshCw /> {t('Yenile')}
        </Button>
      </PageTitle>
      <div className="tabs">
        <button aria-pressed={!ads} className={!ads ? 'selected' : ''} onClick={() => go('jobs')}>
          {t('Kuyruk')}
        </button>
        <button
          aria-pressed={ads}
          className={ads ? 'selected' : ''}
          onClick={() => go('jobs', { tab: 'ads' })}
        >
          Apple Ads
        </button>
      </div>
    </>
  )
}

function JobQueue() {
  const { t, fmt, date, errorText } = useI18n()

  const jobStates = {
    pending: t('Bekleyenler'),
    failed: t('Hatalı'),
    cancelled: t('İptal edilenler'),
    all: t('Tümü'),
  }
  const actionMessages = {
    cancelled: t('İş iptal edildi'),
    existing: t('Mevcut ölçüm kullanıldı'),
    requeued: t('Yeni ölçüm kuyruğa alındı'),
    reprocess: t('Arşivdeki yanıt işleme alındı'),
  }

  const { openResult, notify } = usePanel()
  const [state, setState] = useState('pending')
  const [kind, setKind] = useState('all')
  const [offset, setOffset] = useState(0)
  const [lookup, setLookup] = useState<number>()
  const [selected, setSelected] = useState<Job>()
  const { act, busy } = useAction()
  const sort = useTableSort<Job>(() => setOffset(0))
  const filters = useTableFilters([{ key: 'http_attempts', param: 'attempts', label: t('Deneme') }], () =>
    setOffset(0),
  )
  const path = `/jobs?state=${state}&kind=${kind}&paged=true&limit=${pageSize}&offset=${offset}${filters.query}${sort.query}`
  const { data: result, loading, error, reload } = useData<{ items: Job[]; total: number }>(path, 10000)
  const data = result?.items
  useEffect(() => {
    if (result && offset > 0 && offset >= result.total) {
      setOffset(Math.max(0, Math.ceil(result.total / pageSize) - 1) * pageSize)
    }
  }, [result, offset])

  async function confirm(job: Job) {
    await act(async () => {
      const action = job.cancellable ? 'cancel' : 'retry'
      const result = await post<{ action: keyof typeof actionMessages; run_id: number }>(
        `/jobs/${job.kind}/${job.run_id}/${action}`,
        {},
      )
      notify(`${actionMessages[result.action]} · #${result.run_id}`, 'success')
    })
    setSelected(undefined)
    reload()
  }

  return (
    <>
      <JobsHeader reload={reload} />
      <section className="card">
        <div className="toolbar justify-between p-4">
          <div className="flex flex-wrap gap-1" role="group" aria-label={t('İş durumu')}>
            {Object.entries(jobStates).map(([key, label]) => (
              <button
                key={key}
                aria-pressed={key === state}
                onClick={() => {
                  setState(key)
                  setOffset(0)
                }}
                className="rounded-lg px-3 py-2 text-sm font-semibold text-slate-600 hover:bg-slate-50 aria-pressed:bg-blue-50 aria-pressed:text-blue-700"
              >
                {label}
              </button>
            ))}
          </div>
          {filters.control}
          <SearchSelect
            label={t('İş türü')}
            value={kind}
            onChange={(v) => {
              setKind(v)
              setOffset(0)
            }}
            options={[
              { value: 'all', label: t('Tüm iş türleri') },
              { value: 'search', label: t('Arama') },
              { value: 'lookup', label: 'Lookup' },
            ]}
          />
        </div>
        <DataState
          loading={loading}
          error={error}
          empty={!data?.length}
          emptyText={offset ? t('Bu sayfada başka iş yok.') : t('Bu filtrelerle eşleşen iş yok.')}
        />
        {!!data?.length && (
          <div className="table-wrap">
            <table className="data-table">
              <thead>
                <tr>
                  {sort.header('run_id', t('İş'))}
                  <th>{t('Mağaza')}</th>
                  <th>{t('Durum')}</th>
                  {sort.header('scheduled_at', t('Planlanan zaman'))}
                  {sort.header('http_attempts', t('Deneme'))}
                  <th>{t('İşlem')}</th>
                </tr>
              </thead>
              <tbody>
                {data.map((job) => {
                  const show = job.kind === 'search' ? openResult : setLookup
                  const retryAt =
                    job.retry_at || (job.river_state === 'scheduled' ? job.river_scheduled_at : undefined)
                  return (
                    <tr key={job.kind + job.run_id}>
                      <td>
                        <button
                          className="link block max-w-56 truncate text-left"
                          onClick={() => show(job.run_id)}
                        >
                          {job.kind === 'search'
                            ? job.term
                            : job.track_ids?.length === 1
                              ? job.track_ids[0]
                              : t('{count} uygulama', { count: job.track_ids?.length ?? 0 })}
                        </button>
                        <div className="subtle">
                          {job.kind === 'search' ? t('Arama') : 'Lookup'} #{job.run_id}
                          {job.retry_of && (
                            <>
                              {' '}
                              {t('· Önceki iş')}{' '}
                              <button className="link" onClick={() => show(job.retry_of!)}>
                                #{job.retry_of}
                              </button>
                            </>
                          )}
                        </div>
                      </td>
                      <td>
                        <Country code={job.country} /> <span className="subtle">{job.locale}</span>
                      </td>
                      <td>
                        <StateBadge
                          state={
                            job.river_state === 'running' && job.state === 'queued' ? 'running' : job.state
                          }
                        />
                        {job.error_message && (
                          <p className="mt-1 max-w-60 text-xs whitespace-normal break-words text-red-700">
                            {errorText(job.error_message)}
                          </p>
                        )}
                      </td>
                      <td>
                        {date(job.scheduled_at)}
                        {retryAt && (
                          <div className="subtle">
                            {t('Tekrar ·')} {date(retryAt)}
                          </div>
                        )}
                      </td>
                      <td>
                        {fmt(job.http_attempts)}
                        {job.http_status ? ` · HTTP ${job.http_status}` : ''}
                        {job.attempt_id && (
                          <div className="text-xs">
                            <RawLink id={job.attempt_id} />
                          </div>
                        )}
                      </td>
                      <td>
                        {job.cancellable ? (
                          <Button size="sm" variant="outline" onClick={() => setSelected(job)}>
                            <Ban /> {t('İptal et')}
                          </Button>
                        ) : job.retried_by ? (
                          <button className="link" onClick={() => show(job.retried_by!)}>
                            {t('Yeni iş #')}
                            {job.retried_by}
                          </button>
                        ) : ['failed', 'invalid'].includes(job.state) ? (
                          <Button size="sm" variant="outline" onClick={() => setSelected(job)}>
                            <RotateCcw /> {t('Yeniden dene')}
                          </Button>
                        ) : (
                          <button className="link" onClick={() => show(job.run_id)}>
                            {t('Ayrıntılar')}
                          </button>
                        )}
                      </td>
                    </tr>
                  )
                })}
              </tbody>
            </table>
          </div>
        )}
        <Pager
          page={offset / pageSize}
          size={pageSize}
          total={result?.total}
          set={(next) => setOffset(next * pageSize)}
        />
      </section>
      {lookup && <LookupDetails id={lookup} close={() => setLookup(undefined)} reloadList={reload} />}
      {selected && (
        <Modal
          open
          onClose={() => !busy && setSelected(undefined)}
          title={selected.cancellable ? t('İş iptal edilsin mi?') : t('İş yeniden denensin mi?')}
        >
          <div className="space-y-4 text-sm">
            <div className="break-words font-semibold">
              {selected.kind === 'search' ? t('Arama') : 'Lookup'} #{selected.run_id} · {selected.country} /{' '}
              {selected.locale} · {selected.term || selected.track_ids?.join(', ')}
            </div>
            <p>
              {selected.cancellable
                ? t(
                    'İptal, bu işi paylaşan tüm istekleri ve gruptaki tüm uygulamaları etkiler. Takvim ve arşiv korunur.',
                  )
                : t(
                    'İşlem, kayıtlı yanıtı yeniden işleyebilir veya ortak kota kapsamında Apple’a yeni istek gönderebilir.',
                  )}
            </p>
            <div className="toolbar justify-end">
              <Button variant="outline" disabled={busy} onClick={() => setSelected(undefined)}>
                {t('Vazgeç')}
              </Button>
              <Button disabled={busy} onClick={() => confirm(selected)}>
                {selected.cancellable ? t('İşi iptal et') : t('Yeniden dene')}
              </Button>
            </div>
          </div>
        </Modal>
      )}
    </>
  )
}

type AdsRow = {
  term: string
  genre?: string
  score: number | null
  genre_score?: number | null
  rank_in_genre?: number | null
  tier?: number | null
}

type AdsReport = {
  ads_run_id: number
  // 'keywords' is a direct answer for chosen terms. It has terms and no month.
  kind?: 'report' | 'keywords'
  query: {
    country: string
    month?: string
    genre?: string
    term?: string
    terms?: string[]
    limit?: number
    offset?: number
  }
  state: string
  created_at: string
  received_at: string | null
  row_count: number | null
  total_count: number | null
  remaining: number | null
  rate_limit: number | null
  attempt_id: number
  error_message?: string
  rows?: AdsRow[] | null
}

function AdsDetails({ id, back, reloadList }: { id: number; back: () => void; reloadList: () => void }) {
  const { t, fmt, date, errorText } = useI18n()

  const path = `/ads/${id}`
  const { data, loading, error, reload } = useData<AdsReport>(path)
  const [search, setSearch] = useState('')
  const [page, setPage] = useState(0)
  const offset = page * pageSize
  const needle = search.trim().toLowerCase()
  const keywordLocale = data?.query.country === 'TR' ? 'tr' : 'und'
  const keyword = lowerKeyword(search.trim(), keywordLocale)
  const sort = useTableSort<AdsRow>(() => setPage(0))
  const filters = useTableFilters(
    [
      { key: 'score', label: t('Popülerlik'), max: 100, nullable: true },
      ...(data?.kind === 'keywords'
        ? []
        : [
            { key: 'genre_score', label: t('Kategori puanı'), max: 100, nullable: true },
            { key: 'rank_in_genre', label: t('Kategori sırası'), min: 1, nullable: true },
            { key: 'tier', label: t('Grup'), min: 1, nullable: true },
          ]),
    ],
    () => setPage(0),
  )
  const rows = sort.rows(
    (data?.rows || [])
      .filter(filters.matches)
      .filter((row) => row.term.includes(keyword) || (row.genre || '').toLowerCase().includes(needle)),
  )

  return (
    <>
      <PageTitle
        title={t('Apple Ads · Rapor #{id}', { id: String(id) })}
        description={t(
          'Popülerlik ülke genelinde, kategori puanı ise ilgili kategoride ölçülür. Her ikisi de 1 ile 100 arasındadır. Eksik değerler çizgiyle gösterilir.',
        )}
      >
        <Button variant="outline" onClick={back}>
          <ArrowLeft /> {t('Raporlar')}
        </Button>
      </PageTitle>
      <section className="card">
        <DataState loading={loading} error={error} />
        {data && (
          <>
            <div className="space-y-3 p-5">
              <div className="toolbar text-sm">
                <Country code={data.query.country} />
                <strong>{data.kind === 'keywords' ? t('Kelime sorgusu') : data.query.month}</strong>
                <StateBadge state={data.state} />
                <span className="subtle">{date(data.received_at || data.created_at)}</span>
                {data.received_at && <RawLink id={data.attempt_id} />}
                {['processing', 'invalid', 'done'].includes(data.state) && (
                  <Replay
                    path={path}
                    state={data.state}
                    reload={() => {
                      reload()
                      reloadList()
                    }}
                  />
                )}
                {['processing', 'fetching'].includes(data.state) && (
                  <Button variant="outline" size="sm" onClick={reload}>
                    <RefreshCw /> {t('Yenile')}
                  </Button>
                )}
              </div>
              <p className="subtle break-words">
                {data.kind === 'keywords' ? (
                  t('{count} kelime soruldu · 5, Apple’ın ölçüm tabanıdır', {
                    count: data.query.terms?.length || 0,
                  })
                ) : (
                  <>
                    {data.query.genre && `${data.query.genre} · `}
                    {data.query.term && `${data.query.term} · `}
                    {(data.query.offset || 0) > 0 &&
                      t('İlk {count} satır atlandı · ', { count: data.query.offset || 0 })}
                    {t('Sınır {count} satır', { count: data.query.limit || 0 })}
                  </>
                )}
                {data.total_count != null && t(' · Toplam {count} satır', { count: data.total_count })}
                {data.remaining != null &&
                  t(' · Yanıt anında kalan kota ') +
                    fmt(data.remaining) +
                    (data.rate_limit != null ? ' / ' + fmt(data.rate_limit) : '')}
              </p>
              {data.error_message && (
                <p className="text-sm break-words text-red-700">{errorText(data.error_message)}</p>
              )}
              {data.state === 'done' && (
                <div className="toolbar">
                  {filters.control}
                  <FieldSearch
                    keywordLocale={keywordLocale}
                    value={search}
                    set={(v) => {
                      setSearch(v)
                      setPage(0)
                    }}
                    placeholder={t('Kelime veya kategori ara')}
                  />
                  <span className="subtle">{t('{count} satır', { count: rows.length })}</span>
                </div>
              )}
            </div>
            {data.state === 'done' && !rows.length && (
              <DataState
                empty
                emptyText={needle || filters.active ? t('Eşleşen satır yok.') : t('Rapor boş döndü.')}
              />
            )}
            {!!rows.length && (
              <div className="table-wrap">
                <table className="data-table">
                  <thead>
                    <tr>
                      <th>{t('Kelime')}</th>
                      {data.kind !== 'keywords' && <th>{t('Kategori')}</th>}
                      {sort.header('score', t('Popülerlik'))}
                      {data.kind !== 'keywords' && (
                        <>
                          {sort.header('genre_score', t('Kategori puanı'))}
                          {sort.header('rank_in_genre', t('Kategori sırası'))}
                          {sort.header('tier', t('Grup'))}
                        </>
                      )}
                    </tr>
                  </thead>
                  <tbody>
                    {rows.slice(offset, offset + pageSize).map((row, i) => (
                      <tr key={offset + i}>
                        <td className="max-w-xs font-semibold whitespace-normal break-words">{row.term}</td>
                        {data.kind !== 'keywords' && <td>{row.genre}</td>}
                        <td>
                          <Score score={row.score} />
                        </td>
                        {data.kind !== 'keywords' && (
                          <>
                            <td>{row.genre_score ?? '—'}</td>
                            <td>{row.rank_in_genre != null ? fmt(row.rank_in_genre) : '—'}</td>
                            <td>{row.tier ?? '—'}</td>
                          </>
                        )}
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
            )}
            <Pager page={page} size={pageSize} total={rows.length} set={setPage} />
          </>
        )}
      </section>
    </>
  )
}

function parseReportId(value: string) {
  return /^[1-9]\d*$/.test(value) && Number.isSafeInteger(Number(value)) ? Number(value) : undefined
}

function AdsReports() {
  const { t, fmt, date } = useI18n()

  const countryChoice = useCountryChoice()
  const { data, loading, error, reload } = useData<AdsReport[]>('/ads')
  const [country, setCountry] = useState('')
  const [month, setMonth] = useState('')
  const id = parseReportId(params().get('report') || '')
  const [reportId, setReportId] = useState('')
  const sort = useTableSort<AdsReport & { month?: string; termCount?: number }>()
  const filters = useTableFilters([
    { key: 'termCount', label: t('Kapsam'), nullable: true },
    { key: 'row_count', label: t('Satır'), nullable: true },
  ])
  const reports = sort.rows(
    (data || [])
      .filter((r) => (!country || r.query.country === country) && (!month || r.query.month === month))
      .map((r) => ({
        ...r,
        month: r.query.month,
        termCount: r.kind === 'keywords' ? (r.query.terms?.length ?? 0) : undefined,
      }))
      .filter(filters.matches),
  )
  const countries = [...new Set(data?.map((r) => r.query.country))].sort()
  const months = [...new Set(data?.flatMap((r) => (r.query.month ? [r.query.month] : [])))].sort().reverse()
  const validId = parseReportId(reportId)
  if (id) return <AdsDetails key={id} id={id} back={() => go('jobs', { tab: 'ads' })} reloadList={reload} />

  return (
    <>
      <JobsHeader ads reload={reload} />
      <section className="card">
        <div className="toolbar p-5">
          <SearchSelect
            label={t('Rapor ülkesi')}
            value={country}
            onChange={setCountry}
            options={[{ value: '', label: t('Tüm ülkeler') }, ...countries.map((v) => countryChoice(v))]}
          />
          <SearchSelect
            label={t('Rapor ayı')}
            value={month}
            onChange={setMonth}
            options={[{ value: '', label: t('Tüm aylar') }, ...months.map((v) => ({ label: v, value: v }))]}
          />
          {filters.control}
          <form
            className="flex gap-2 sm:ml-auto"
            onSubmit={(e) => {
              e.preventDefault()
              if (validId) go('jobs', { tab: 'ads', report: validId })
            }}
          >
            <Input
              className="max-w-40"
              aria-label={t('Rapor kimliği')}
              placeholder={t('Rapor kimliği')}
              inputMode="numeric"
              value={reportId}
              onChange={(e) => setReportId(e.target.value)}
            />
            <Button type="submit" variant="outline" disabled={!validId}>
              {t('Aç')}
            </Button>
          </form>
        </div>
        <DataState
          loading={loading}
          error={error}
          empty={!reports.length}
          emptyText={data?.length ? t('Filtrelere uygun rapor yok.') : t('Arşivde rapor yok.')}
        />
        {!!reports.length && (
          <div className="table-wrap">
            <table className="data-table">
              <thead>
                <tr>
                  {sort.header('ads_run_id', t('Rapor'))}
                  <th>{t('Ülke')}</th>
                  {sort.header('month', t('Ay'))}
                  {sort.header('termCount', t('Kapsam'))}
                  <th>{t('Durum')}</th>
                  {sort.header('row_count', t('Satır'))}
                  {sort.header('created_at', t('Oluşturulma'))}
                </tr>
              </thead>
              <tbody>
                {reports.map((r) => (
                  <tr key={r.ads_run_id}>
                    <td>
                      <button
                        className="link"
                        onClick={() => go('jobs', { tab: 'ads', report: r.ads_run_id })}
                      >
                        {t('Rapor #')}
                        {r.ads_run_id}
                      </button>
                    </td>
                    <td>
                      <Country code={r.query.country} />
                    </td>
                    <td>{r.kind === 'keywords' ? t('Anlık') : r.query.month}</td>
                    <td className="max-w-56 truncate">
                      {r.kind === 'keywords'
                        ? t('{count} kelime', { count: r.query.terms?.length ?? 0 })
                        : [r.query.genre, r.query.term].filter(Boolean).join(' · ') || t('Tüm kategoriler')}
                    </td>
                    <td>
                      <StateBadge state={r.state} />
                    </td>
                    <td>{r.row_count != null ? fmt(r.row_count) : '—'}</td>
                    <td>{date(r.created_at)}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
      </section>
    </>
  )
}

function ArchiveDownload() {
  const { t } = useI18n()

  const [attempt, setAttempt] = useState('')
  const [busy, setBusy] = useState(false)
  const { notify } = usePanel()
  const valid = /^[1-9]\d{0,18}$/.test(attempt) && BigInt(attempt) <= 9223372036854775807n

  async function download() {
    if (!valid || busy) return
    setBusy(true)
    try {
      const response = await fetch(`/api/v1/raw/${attempt}`)
      if (!response.ok) {
        notify(
          response.status === 404
            ? t('Bu deneme için arşiv kaydı bulunamadı.')
            : t('Ham yanıt indirilemedi.'),
          'error',
        )
        return
      }
      const url = URL.createObjectURL(await response.blob())
      const link = document.createElement('a')
      link.download = `findaso-${attempt}.bin`
      link.href = url
      link.click()
      setTimeout(() => URL.revokeObjectURL(url), 10000)
    } catch {
      notify(t('Ham yanıt indirilemedi.'), 'error')
    } finally {
      setBusy(false)
    }
  }

  return (
    <section className="card space-y-3 p-5">
      <h2 className="flex items-center gap-2 font-semibold">
        <Archive size={17} /> {t('Ham yanıt arşivi')}
      </h2>
      <p className="subtle">
        {t('İş ayrıntılarındaki deneme kimliğini girerek Apple’dan gelen özgün yanıtı indirin.')}
      </p>
      <form
        className="flex gap-2"
        onSubmit={(e) => {
          e.preventDefault()
          download()
        }}
      >
        <Input
          inputMode="numeric"
          aria-label={t('Deneme kimliği')}
          placeholder={t('Deneme kimliği')}
          value={attempt}
          onChange={(e) => setAttempt(e.target.value)}
        />
        <Button type="submit" disabled={!valid || busy}>
          <Download /> {t('İndir')}
        </Button>
      </form>
    </section>
  )
}

export function SystemPage() {
  const { t, fmt, date } = useI18n()

  const storageStates: Record<string, string> = {
    ok: t('Disk raporu güncel'),
    'not configured': t('Disk izleme yapılandırılmadı'),
    'stale database disk report': t('Disk raporu güncel değil. Yeni istekler erteleniyor.'),
    'less than 1 GiB free on PostgreSQL volume': t('Boş alan 1 GiB altında. Yeni istekler erteleniyor.'),
  }

  const { status, refresh } = usePanel()
  const verificationNotice =
    status?.restore_verification === 'missing'
      ? t('Doğrulama kaydı yok')
      : status?.restore_verification === 'invalid'
        ? t('Doğrulama kaydı geçersiz')
        : t('Doğrulama bilgisine ulaşılamıyor')
  const sort = useTableSort()
  const filters = useTableFilters([
    { key: 'active', label: t('Etkin takip') },
    { key: 'queued', label: t('Kuyrukta') },
    { key: 'processing', label: t('İşleniyor') },
    { key: 'failed_24h', label: t('Hatalı · 24 sa.') },
  ])
  const queues = status
    ? sort
        .rows([
          { ...status, source: t('Arama'), active: status.active_watches },
          { ...status.lookup, source: 'Lookup', active: status.lookup.active_targets },
        ])
        .filter(filters.matches)
    : []
  return (
    <>
      <div className="toolbar justify-between mb-4">
        <p className="subtle">
          {status
            ? t('Son durum · {date}', { date: date(status.as_of) })
            : t('İş kuyrukları, Apple istekleri ve disk durumu.')}
        </p>
        <Button variant="outline" onClick={refresh}>
          <RefreshCw /> {t('Yenile')}
        </Button>
      </div>
      {status && (
        <div className="grid gap-5 lg:grid-cols-2">
          <dl className="card grid min-w-0 gap-4 p-5 text-sm sm:grid-cols-[minmax(0,1.5fr)_auto_minmax(0,1fr)] sm:gap-6 lg:col-span-2">
            <div className="min-w-0">
              <dt className="subtle">{t('Derleme kimliği')}</dt>
              <dd className="mt-1">
                {status.build_id ? (
                  <code className="select-all break-all text-xs">{status.build_id}</code>
                ) : (
                  t('Bilinmiyor')
                )}
              </dd>
            </div>
            <div>
              <dt className="subtle">{t('Şema sürümü')}</dt>
              <dd className="mt-1 font-semibold tabular-nums">{status.schema_version || t('Bilinmiyor')}</dd>
            </div>
            <div>
              <dt className="subtle">{t('Son başarılı geri yükleme doğrulaması')}</dt>
              <dd className="mt-1">
                {status.restore_verification === 'verified' && status.restore_verified_at ? (
                  <time className="font-semibold tabular-nums" dateTime={status.restore_verified_at}>
                    {date(status.restore_verified_at)}
                  </time>
                ) : (
                  <span className="text-amber-800">{verificationNotice}</span>
                )}
              </dd>
            </div>
          </dl>
          <section className="card min-w-0 lg:col-span-2">
            <div className="card-head">
              <h2>{t('İş kuyrukları')}</h2>
              {filters.control}
            </div>
            {!queues.length && <p className="empty">{t('Eşleşen satır yok.')}</p>}
            <div className="table-wrap">
              <table className="data-table">
                <thead>
                  <tr>
                    <th>{t('Kaynak')}</th>
                    {sort.header('active', t('Etkin takip'))}
                    {sort.header('queued', t('Kuyrukta'))}
                    {sort.header('processing', t('İşleniyor'))}
                    {sort.header('failed_24h', t('Hatalı · 24 sa.'))}
                    {sort.header('oldest_pending_at', t('En eski bekleyen'))}
                    {sort.header('last_success_at', t('Son başarılı'))}
                  </tr>
                </thead>
                <tbody>
                  {queues.map((queue) => (
                    <tr key={queue.source}>
                      <td className="font-semibold">{queue.source}</td>
                      <td>{fmt(queue.active)}</td>
                      <td>{fmt(queue.queued)}</td>
                      <td>{fmt(queue.processing)}</td>
                      <td className={queue.failed_24h ? 'font-semibold text-red-700' : ''}>
                        {fmt(queue.failed_24h)}
                      </td>
                      <td>{date(queue.oldest_pending_at)}</td>
                      <td>{date(queue.last_success_at)}</td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
            {status.overdue_watches > 0 && (
              <p className="p-4 text-sm text-amber-800">
                {t('{count} kelime takibi bir dakikadan uzun süredir gecikiyor.', {
                  count: status.overdue_watches,
                })}
              </p>
            )}
          </section>
          <section className="card p-5">
            <h2 className="flex items-center gap-2 font-semibold">
              <Gauge size={17} /> {t('Ortak Apple kotası')}
            </h2>
            <p className="subtle mt-2">{t('Arama, Lookup ve tekrar denemelerini kapsar.')}</p>
            <dl className="mt-4 divide-y divide-slate-100 text-sm">
              {[
                [t('Dakikadaki istek sınırı'), fmt(status.apple_requests_per_minute)],
                [
                  t('En kısa istek aralığı'),
                  t('{count} sn', { count: status.apple_request_interval_seconds }),
                ],
                [t('Kalan bekleme'), t('{count} sn', { count: status.apple_wait_seconds })],
                [t('HTTP 429 · Son 24 saat'), fmt(status.http_429_24h)],
                [t('Son HTTP 429'), date(status.apple_last_429_at)],
              ].map(([label, value]) => (
                <div className="flex justify-between gap-3 py-2.5" key={label}>
                  <dt className="text-slate-600">{label}</dt>
                  <dd className="text-right font-semibold tabular-nums">{value}</dd>
                </div>
              ))}
            </dl>
          </section>
          <div className="grid min-w-0 gap-5">
            <section className="card space-y-2 p-5">
              <h2 className="flex items-center gap-2 font-semibold">
                <Database size={17} /> {t('PostgreSQL depolama')}
              </h2>
              {status.db_free_mib != null && (
                <p className="text-xl font-semibold tabular-nums">
                  {fmt(status.db_free_mib)} {t('MiB boş')}
                </p>
              )}
              <p className={status.storage === 'ok' ? 'subtle' : 'text-sm text-amber-800'}>
                {storageStates[status.storage] || t('Disk raporu okunamıyor.')}
              </p>
            </section>
            <section className="card space-y-3 p-5">
              <h2 className="font-semibold">{t('Servis durumu')}</h2>
              <dl className="space-y-2 text-sm">
                {[
                  [t('HTTP servisi'), status.live ? t('Çalışıyor') : '—'],
                  [t('İşçiler'), status.workers?.ready ? t('Hazır') : t('Hazır değil')],
                  [t('River başlangıcı'), date(status.workers?.river_started_at)],
                  [t('Son başarılı zamanlama'), date(status.workers?.last_schedule_at)],
                  [
                    t('Disk raporunun yaşı'),
                    status.disk_report_age_seconds == null
                      ? '—'
                      : t('{count} sn', { count: status.disk_report_age_seconds }),
                  ],
                ].map(([label, value]) => (
                  <div key={label} className="flex flex-wrap justify-between gap-2">
                    <dt className="subtle">{label}</dt>
                    <dd className="font-semibold tabular-nums">{value}</dd>
                  </div>
                ))}
              </dl>
              {status.disk_paused && (
                <p className="text-sm text-amber-800">{t('Disk koruması yeni istekleri duraklattı.')}</p>
              )}
            </section>
            <ArchiveDownload />
          </div>
        </div>
      )}
      {!status && <ArchiveDownload />}
    </>
  )
}
