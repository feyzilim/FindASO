import { useKeywordFields, useTableFilters } from './TableFilters'
import { KeywordTrack } from './KeywordTrack'
import { GitHubStar } from './GitHubStar'
import { MarketPicker } from './MarketPicker'
import { DifficultyCell, DifficultyReport, RivalInfo, type Difficulty, type Rival } from './Difficulty'
import { useTableSort } from './tableSort'
import { useI18n } from '@/i18n'
import { useState, useEffect, useMemo, useRef, type FormEvent } from 'react'
import {
  ArrowLeft,
  Archive,
  ChevronRight,
  Download,
  History,
  Trash2,
  Play,
  Radio,
  RefreshCw,
  Search,
  ListPlus,
} from 'lucide-react'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import {
  AppIcon,
  Popularity,
  DataState,
  Country,
  FieldSearch,
  PageTitle,
  Pager,
  Modal,
  StateBadge,
  marketWithDefault,
  useDebounced,
  hasMinKeywordLength,
  lowerKeyword,
  params,
  go,
  api,
  ApiError,
  message,
  post,
  useAction,
  useData,
  usePanel,
  validAppId,
  type SearchPreset,
  type Market,
} from './shared'

type Watch = Market &
  Difficulty & {
    position: number | null
    rank_app_name: string | null
    rank_app_id: string | null
    popularity_score: number | null
    popularity_status: string
    popularity_month: string | null
    popularity_coverage_month: string | null
    watch_id: number
    sources: ('manual' | 'app' | 'loop')[]
    hidden_from_searches: boolean
    active: boolean
    term: string
    interval_seconds: number
    auto_lookup: boolean
    alias_of: number | null
    next_at: string
    last_run_id: number
    last_run_state: string
    created_at: string
  }

type WatchPage = { items: Watch[]; total: number }

// Compare like apple.KeywordKey after applying the storefront's lowercase rules.
// Fold one code point at a time (ß/SS, σ/ς), keeping dotless ı distinct.
function keywordKey(term: string) {
  return term
    .trim()
    .replace(/\p{White_Space}+/gu, ' ')
    .replace(/[^ı]/gu, (c) => c.toLowerCase().toUpperCase())
    .normalize('NFC')
}

function searchTerms(input: string, track: boolean) {
  let skipped = 0
  const terms = new Map<string, string>()
  for (const part of track ? [input] : input.split(',')) {
    const term = part.trim()
    if (!term) continue
    if (!hasMinKeywordLength(term)) {
      skipped++
      continue
    }
    const key = keywordKey(term)
    if (key && !terms.has(key)) terms.set(key, term)
  }
  return { terms: [...terms.values()], skipped }
}

type Batch = Market & {
  terms: string[]
  lookup: boolean
  total: number
  uncertain?: { term: string; key: string }
}

const batchKey = 'findaso.searchBatch'
const requestKey = /^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$/

function readBatch(): Batch | undefined {
  try {
    const b = JSON.parse(sessionStorage.getItem(batchKey) || 'null')
    if (
      b &&
      typeof b.country === 'string' &&
      typeof b.locale === 'string' &&
      typeof b.lookup === 'boolean' &&
      Array.isArray(b.terms) &&
      b.terms.length &&
      b.terms.every((s: unknown) => typeof s === 'string' && s && !s.includes(',')) &&
      Number.isSafeInteger(b.total) &&
      b.total >= b.terms.length &&
      (!b.uncertain ||
        (b.terms.includes(b.uncertain.term) &&
          typeof b.uncertain.key === 'string' &&
          requestKey.test(b.uncertain.key)))
    )
      return b
  } catch {
    // Storage may be disabled. Navigation within the panel still uses React state.
  }
}

function rememberBatch(batch?: Batch) {
  try {
    if (batch) sessionStorage.setItem(batchKey, JSON.stringify(batch))
    else sessionStorage.removeItem(batchKey)
  } catch {
    // Avoid restoring an older list containing terms already acknowledged.
    try {
      sessionStorage.removeItem(batchKey)
    } catch {
      /* Storage unavailable. */
    }
  }
}

// The owner survives both dialog dismissal and hash navigation. A reload never
// resumes POSTs automatically, even when a request was in flight.
export function useSearchBatch() {
  const [pending, setPending] = useState(readBatch)
  const [sending, setSending] = useState(false)
  function finish(batch?: Batch) {
    rememberBatch(batch)
    setPending(batch)
    setSending(false)
  }
  return { pending, sending, setSending, finish }
}

type Receipt =
  { found: false } | (Market & { found: true; term: string; lookup: boolean; run_id: number | string })

async function checkReceipt(batch: Batch, request: NonNullable<Batch['uncertain']>) {
  const r = await api<Receipt>('/search-receipts/' + request.key)
  if (r?.found === false) return false
  if (
    r?.found === true &&
    r.term === request.term &&
    r.country === batch.country &&
    r.locale === batch.locale &&
    r.lookup === batch.lookup &&
    validAppId(String(r.run_id))
  )
    return true
  throw Error('Sunucudan geçerli bir yanıt alınamadı.')
}

export function SearchForm({
  preset,
  batch,
  onClose,
}: {
  preset: SearchPreset
  batch: ReturnType<typeof useSearchBatch>
  onClose: () => void
}) {
  const { t, errorText } = useI18n()
  const [progress, setProgress] = useState<number | null>(null)
  const [separate] = useState(Boolean(preset.track || (preset.term && batch.pending)))
  const pending = separate ? undefined : batch.pending
  const stop = useRef(false)
  const closed = useRef(false)
  useEffect(
    () => () => {
      closed.current = true
      stop.current = true
    },
    [],
  )
  const [failure, setFailure] = useState('')

  const { openResult, notify, locales } = usePanel()
  const [market, set] = useState<Market>(() =>
    marketWithDefault(locales, pending?.country || preset.country, pending?.locale || preset.locale),
  )
  // Keep the original draft while editing. This preserves IME composition,
  // cursor position and the ability to reinterpret I/İ after changing language.
  const [draft, setDraft] = useState(pending?.terms.join(', ') || preset.term || '')
  const [editing, setEditing] = useState(false)
  const term = useMemo(() => lowerKeyword(draft, market.locale), [draft, market.locale])
  const track = Boolean(preset.track)
  const { terms, skipped } = useMemo(() => searchTerms(term, track), [track, term])
  const bulk = terms.length > 1 || !!pending
  const { act, busy } = useAction()
  const exact = useDebounced(term.trim())
  const {
    data: watches,
    error,
    loading,
    reload,
  } = useData<WatchPage>(
    track && exact && terms.length && exact === term.trim()
      ? '/watches?' + new URLSearchParams({ ...market, view: 'tracking', exact, limit: '1' })
      : null,
  )
  const existing = track && exact === term.trim() ? watches?.items[0] : undefined
  // Remount the settings only when switching between saved schedules or defaults.
  const settings = existing
    ? [existing.watch_id, existing.interval_seconds, existing.auto_lookup].join('/')
    : 'new'
  const blocked = track && (exact !== term.trim() || (!!exact && !watches))
  const update = existing?.active ? t('Takibi güncelle') : t('Güncelle ve devam et')
  function stopTracking() {
    if (!existing || busy || blocked) return
    if (
      !confirm(
        t('“{term}” ({country} · {locale}) takipten kaldırılsın mı? Arama geçmişi korunur.', {
          term: existing.term,
          country: existing.country,
          locale: existing.locale,
        }),
      )
    )
      return
    act(async () => {
      await api('/watches/' + existing.watch_id, { method: 'DELETE' })
      preset.onStopped?.()
      if (!closed.current) onClose()
    }, t('Kelime takipten kaldırıldı.'))
  }
  function closeOrStop() {
    if (!busy) return onClose()
    // Finish the in-flight request so its result is known before offering a retry.
    stop.current = true
    setProgress(null)
  }

  function submit(e: FormEvent<HTMLFormElement>) {
    e.preventDefault()
    if (busy || blocked || !terms.length) return
    setFailure('')
    const form = new FormData(e.currentTarget)
    const body = {
      ...market,
      term: terms[0],
      lookup: form.has('lookup'),
      every_hours: track ? Number(form.get('interval')) : 0,
    }
    const origin = location.hash
    const departed = () => closed.current || location.hash !== origin
    act(async () => {
      if (bulk) {
        if (separate || batch.sending) {
          setFailure(t('Önce yarım kalan toplu aramayı tamamlayın veya iptal edin.'))
          return
        }
        const remaining = new Set(terms)
        const state: Batch = { ...market, lookup: body.lookup, terms, total: terms.length }
        if (pending) {
          const changed =
            pending.country !== market.country ||
            pending.locale !== market.locale ||
            pending.lookup !== body.lookup
          const removed = pending.terms.filter((term) => !remaining.has(term)).length
          const changes = [
            changed &&
              t('Yeni arama ayarları · {country} · {locale} · Lookup {lookup}', {
                ...market,
                lookup: body.lookup ? t('Açık') : t('Kapalı'),
              }),
            removed && t('Taslakta kalan {count} kelime listeden çıkarılacak.', { count: removed }),
          ].filter(Boolean)
          if (
            changes.length &&
            !confirm(
              [...changes, t('Önceki istekler işlenmiş olabilir. Bu değişikliklerle devam edilsin mi?')].join(
                '\n',
              ),
            )
          )
            return
          if (!changed && pending.uncertain && remaining.has(pending.uncertain.term))
            state.uncertain = pending.uncertain
          if (!changed && !removed) state.total += pending.total - pending.terms.length
        }
        // Submit sequentially through the same cache, queue and quota as a single search.
        stop.current = false
        setProgress(1)
        batch.setSending(true)
        // Snapshot on page exit instead of serializing the full list on every POST.
        const checkpoint = () => {
          stop.current = true
          rememberBatch({ ...state, terms: [...remaining] })
        }
        window.addEventListener('pagehide', checkpoint)
        let reason = ''
        try {
          let queue = terms
          if (state.uncertain) {
            const { term } = state.uncertain
            if (await checkReceipt(state, state.uncertain)) {
              remaining.delete(term)
              delete state.uncertain
            } else if (
              departed() ||
              stop.current ||
              !confirm(t('“{term}” için bu gönderim doğrulanamadı. Tekrar gönderilsin mi?', { term }))
            ) {
              stop.current = true
            } else {
              // Resolve the outstanding key before another request can become uncertain.
              queue = [term, ...terms.filter((keyword) => keyword !== term)]
            }
          }
          for (const [index, keyword] of queue.entries()) {
            if (stop.current || departed()) break
            if (!remaining.has(keyword)) continue
            setProgress(index + 1)
            state.uncertain ??= { term: keyword, key: crypto.randomUUID() }
            try {
              const ticket = await api('/searches', {
                method: 'POST',
                headers: { 'Idempotency-Key': state.uncertain.key },
                body: JSON.stringify({ ...body, term: keyword }),
              })
              if (!validAppId(String(ticket?.run_id))) throw Error('Sunucudan geçerli bir yanıt alınamadı.')
              remaining.delete(keyword)
              delete state.uncertain
            } catch (err) {
              if (!(err instanceof ApiError && (err.status === 400 || err.status === 404))) throw err
              delete state.uncertain
              // Skip a rejected term, but stop on any other error.
              if (err.status !== 400) throw err
              reason = errorText(message(err))
            }
          }
        } catch (err) {
          reason = errorText(message(err))
        } finally {
          window.removeEventListener('pagehide', checkpoint)
        }
        state.terms = [...remaining]
        batch.finish(remaining.size ? state : undefined)
        window.dispatchEvent(new Event('panel-reload'))
        if (departed()) return
        if (remaining.size) {
          setDraft(state.terms.join(', '))
          setFailure(
            t('{done} / {total} arama kaydedildi. Kalan kelimeler giriş alanında.', {
              done: state.total - remaining.size,
              total: state.total,
            }) +
              ' ' +
              reason,
          )
          return
        }
        onClose()
        go('searches')
        notify(t('{count} arama kaydedildi.', { count: terms.length }))
        return
      }
      const ticket = await post('/searches', body)
      if (departed()) return
      onClose()
      openResult(ticket.run_id)
      notify(
        existing
          ? t('Takip ayarları güncellendi.')
          : track
            ? t('Kelime takibi etkinleştirildi.')
            : ticket.source === 'cache'
              ? t('Kayıtlı sonuç açıldı.')
              : t('Arama kaydedildi.'),
      )
    })
  }
  return (
    <Modal
      open
      onClose={closeOrStop}
      title={existing ? t('Kelime takibini düzenle') : track ? t('Kelime takibi başlat') : t('Yeni arama')}
    >
      <form onSubmit={submit} className="form" inert={busy} aria-busy={busy}>
        <label>
          {t('Anahtar kelime')}
          <Input
            name="term"
            aria-invalid={skipped > 0 && !terms.length}
            aria-describedby={skipped ? 'keyword-minimum' : undefined}
            required
            maxLength={track ? 256 : undefined}
            pattern=".*\S.*"
            autoFocus
            lang={market.locale}
            autoCapitalize="none"
            autoCorrect="off"
            className="lowercase placeholder:normal-case"
            value={editing ? draft : term}
            onFocus={() => setEditing(true)}
            onBlur={() => setEditing(false)}
            onChange={(e) => {
              setFailure('')
              setDraft(e.target.value)
            }}
            placeholder={t('Örn. pdf scanner')}
          />
        </label>
        {skipped > 0 ? (
          <p id="keyword-minimum" role="status" className="text-sm text-amber-800 -mt-2">
            {terms.length
              ? t('En az 2 harf veya rakam içermeyen {count} ifade atlanacak.', { count: skipped })
              : t('Anahtar kelime en az 2 harf veya rakam içermeli.')}
          </p>
        ) : (
          !track && <p className="subtle -mt-2">{t('Birden fazla kelimeyi virgülle ayırın.')}</p>
        )}
        {pending?.uncertain && !busy && (
          <p className="subtle">
            {t('Aynı ayarlarla devam ederseniz “{term}” için önceki gönderim kontrol edilecek.', {
              term: pending.uncertain.term,
            })}
          </p>
        )}
        {failure && (
          <p role="alert" className="text-sm text-red-700">
            {failure}
          </p>
        )}
        <MarketPicker market={market} set={set} />
        {loading && (
          <p role="status" className="subtle">
            {t('Takip ayarları yükleniyor…')}
          </p>
        )}
        {error && (
          <p role="alert" className="text-sm text-red-700">
            {t('Takip ayarları okunamadı.')}{' '}
            <button type="button" className="link" onClick={reload}>
              {t('Yeniden dene')}
            </button>
          </p>
        )}
        {existing && (
          <p role="status" className="rounded-lg bg-blue-50 p-3 text-sm text-blue-900">
            {existing.active
              ? t('Bu kelime zaten takip ediliyor. Kaydederseniz mevcut takip ayarları güncellenir.')
              : t('Bu takip duraklatılmış. Kaydederseniz gösterilen ayarlarla yeniden başlar.')}
          </p>
        )}
        {track && (
          <label>
            {t('Takip aralığı (saat)')}
            <Input
              key={settings}
              name="interval"
              required
              type="number"
              min="24"
              max="8760"
              disabled={blocked}
              defaultValue={existing ? existing.interval_seconds / 3600 : 24}
            />
          </label>
        )}
        <label className="check">
          <input
            key={settings}
            type="checkbox"
            name="lookup"
            disabled={blocked}
            defaultChecked={existing?.auto_lookup ?? pending?.lookup ?? false}
          />
          {t('Tüm uygulamaların ayrıntılarını da al')}
        </label>
        {!(busy && bulk) && (
          <div className="actions">
            {pending && (
              <Button
                type="button"
                variant="ghost"
                className="mr-auto text-red-700"
                onClick={() => {
                  if (
                    !confirm(
                      t('Kalan {count} kelime taslaktan silinsin mi? Kaydedilen aramalar korunur.', {
                        count: pending.terms.length,
                      }),
                    )
                  )
                    return
                  batch.finish()
                  onClose()
                }}
              >
                {t('Kalan kelimeleri sil')}
              </Button>
            )}
            {existing ? (
              <Button
                type="button"
                variant="outline"
                className="mr-auto text-red-700"
                disabled={busy || blocked}
                onClick={stopTracking}
              >
                {t('İzlemeyi durdur')}
              </Button>
            ) : (
              <Button type="button" variant="outline" onClick={onClose}>
                {t('Vazgeç')}
              </Button>
            )}
            <Button type="submit" disabled={busy || blocked || !terms.length}>
              {track ? <Radio /> : <Search />}
              {existing
                ? update
                : track
                  ? t('Takibi başlat')
                  : bulk
                    ? t('{count} kelimeyi ara', { count: terms.length })
                    : t('Ara')}
            </Button>
          </div>
        )}
      </form>
      {busy && bulk && (
        <div className="actions">
          <span role="status" className="subtle">
            {progress === null
              ? t('Durduruluyor…')
              : t('{done} / {total} işleniyor…', { done: progress, total: terms.length })}
          </span>
          <Button
            type="button"
            variant="outline"
            disabled={progress === null || progress === terms.length}
            onClick={closeOrStop}
          >
            {t('Durdur')}
          </Button>
        </div>
      )}
    </Modal>
  )
}

function WatchHistory({ watch, onClose }: { watch: Watch; onClose: () => void }) {
  const { t, date } = useI18n()

  const { openResult } = usePanel()
  const { data, error, loading } = useData('/watches/' + watch.watch_id + '/history?limit=200')
  return (
    <Modal open title={watch.term + t(' · Arama geçmişi')} onClose={onClose} wide>
      <p className="subtle">
        {watch.country} · {watch.locale}
      </p>
      <DataState loading={loading} error={error} empty={data?.runs?.length === 0} />
      {data?.runs?.map((r: any) => (
        <div key={r.run_id} className="toolbar border-b pb-3">
          <strong>#{r.run_id}</strong>
          {r.state === 'done' && r.received_at && (
            <span>
              {t('Ölçüm')} · {date(r.received_at)}
            </span>
          )}
          <span className="subtle">
            {t('Planlanan zaman')} · {date(r.scheduled_at)}
          </span>
          <StateBadge state={r.state} />
          {r.difficulty_score != null && (
            <span>
              {t('Zorluk')} {r.difficulty_score}
            </span>
          )}
          <span>{t('{count} sonuç', { count: r.result_count ?? '—' })}</span>
          <button
            className="link ml-auto"
            onClick={() => {
              onClose()
              openResult(r.run_id)
            }}
          >
            {t('Aç')} <ChevronRight size={16} />
          </button>
          {r.attempts.map((a: any) => (
            <span key={a.attempt_id} className="subtle">
              {a.status == null ? (
                t('Bekliyor')
              ) : (
                <>
                  {a.status === 0 ? t('Ağ hatası') : a.error_message ? t('Eksik yanıt') + ' · ' : ''}
                  <a className="link" href={'/api/v1/raw/' + a.attempt_id} download>
                    {a.status ? 'HTTP ' + a.status : t('Ham yanıt')} ↓
                  </a>
                </>
              )}
            </span>
          ))}
        </div>
      ))}
    </Modal>
  )
}

function RankCell({ watch }: { watch: Watch }) {
  return (
    <td className="text-right">
      {watch.position == null ? (
        '—'
      ) : (
        <>
          <span className="rank">#{watch.position}</span>
          <small
            className="block max-w-32 truncate"
            title={watch.rank_app_name || watch.rank_app_id || undefined}
          >
            {watch.rank_app_name || watch.rank_app_id}
          </small>
        </>
      )}
    </td>
  )
}

export function Searches({ tracking = false }: { tracking?: boolean }) {
  const { t, date } = useI18n()
  const { newSearch, openResult } = usePanel()
  const [market, filter] = useState(() => ({
    country: params().get('country') || '',
    locale: params().get('locale') || '',
  }))
  const [source, selectSource] = useState(() => {
    const initial = params().get('source')
    return !tracking && (initial === 'manual' || initial === 'automatic') ? initial : 'all'
  })
  const [query, set] = useState('')
  const text = useDebounced(query.trim())
  const [history, show] = useState<Watch>()
  const [page, change] = useState(0)
  const { act, busy } = useAction()
  const sort = useTableSort<Watch>(() => change(0))
  const rankHint = t(
    'Uygulama seçerseniz son başarılı aramadaki sırasını görürsünüz. Tüm uygulamalarda en iyi sıra gösterilir.',
  )
  const rankHeader = sort.header('position', t('Sıra'), rankHint)
  const metrics = useTableFilters(useKeywordFields(true), () => change(0), rankHint)
  const filters = new URLSearchParams({
    view: tracking ? 'tracking' : 'search',
    source,
    limit: '20',
    offset: String(page * 20),
  })
  if (market.country) filters.set('country', market.country)
  if (market.locale) filters.set('locale', market.locale)
  if (text) filters.set('q', text)
  const { data, error, loading, reload } = useData<WatchPage>(
    '/watches?' + filters + metrics.query + sort.query,
    15000,
  )
  const rows = data?.items ?? []
  const total = data?.total ?? 0
  useEffect(() => {
    if (data && page > 0 && page * 20 >= data.total) change(Math.max(0, Math.ceil(data.total / 20) - 1))
  }, [data, page])
  const control = (w: Watch, action: 'refresh' | 'resume') =>
    act(
      async () => {
        const ticket = await post('/watches/' + w.watch_id + '/' + action)
        reload()
        if (ticket.run_id) openResult(ticket.run_id)
      },
      action === 'resume' ? t('Takip yeniden etkinleştirildi.') : t('Arama güncellendi.'),
    )
  const removeLabel = tracking ? t('Takibi kaldır') : t('Aramayı sil')
  function remove(w: Watch) {
    const message = tracking
      ? '“{term}” ({country} · {locale}) takipten kaldırılsın mı? Arama geçmişi korunur.'
      : '“{term}” ({country} · {locale}) arama listesinden silinsin mi? Geçmiş ve takip ayarları korunur.'
    if (!confirm(t(message, { term: w.term, country: w.country, locale: w.locale }))) return
    act(
      async () => {
        await api('/watches/' + w.watch_id + (tracking ? '' : '/listing'), { method: 'DELETE' })
        reload()
      },
      tracking ? t('Kelime takipten kaldırıldı.') : t('Arama listeden silindi.'),
    )
  }
  return (
    <>
      <PageTitle
        title={tracking ? t('Kelime takibi') : t('Kelime aramaları')}
        description={
          tracking
            ? t('Düzenli ölçümlerinizi yönetin.')
            : t('Kayıtlı kelimeleri ve her aramanın sıralama geçmişini inceleyin.')
        }
      >
        <Button onClick={() => newSearch({ track: tracking, onStopped: reload })}>
          {tracking ? <Radio /> : <Search />}
          {tracking ? t('Yeni takip') : t('Yeni arama')}
        </Button>
      </PageTitle>
      <section className="card">
        <div className="card-head">
          <div className="toolbar">
            <FieldSearch
              keywordLocale="und"
              value={query}
              set={(v) => {
                set(v)
                change(0)
              }}
              placeholder={t('Kelime ara')}
            />
            <MarketPicker
              filter
              market={market}
              set={(v) => {
                filter(v)
                change(0)
              }}
            />
            {metrics.control}
          </div>
          <span className="subtle">{data ? t('{count} kayıt', { count: total }) : '—'}</span>
        </div>
        {!tracking && (
          <div className="tabs mx-5 mb-0!" role="group" aria-label={t('Kaynak')}>
            {[
              ['all', t('Tümü')],
              ['manual', t('Manuel')],
              ['automatic', t('Otomatik')],
            ].map(([value, label]) => (
              <button
                key={value}
                aria-pressed={source === value}
                className={source === value ? 'selected' : ''}
                onClick={() => {
                  selectSource(value)
                  change(0)
                }}
              >
                {label}
              </button>
            ))}
          </div>
        )}
        <DataState
          loading={loading}
          error={error}
          empty={!rows.length}
          emptyText={tracking ? t('Bu filtrede düzenli takip yok.') : t('Arama bulunamadı.')}
        />
        {!!rows.length && (
          <div className="table-wrap">
            <table className="data-table">
              <thead>
                <tr>
                  <th>{t('Anahtar kelime')}</th>
                  {sort.header('popularity_score', t('Popülerlik'))}
                  {rankHeader}
                  {sort.header('difficulty_score', t('Zorluk'))}
                  <th>{t('Ülke')}</th>
                  <th>{t('Dil')}</th>
                  <th>{t('Son ölçüm')}</th>
                  {sort.header('interval_seconds', t('Takip'))}
                  {tracking && sort.header('next_at', t('Sonraki ölçüm'))}
                  <th>{t('İşlemler')}</th>
                </tr>
              </thead>
              <tbody>
                {rows.map((w) => (
                  <tr key={w.watch_id}>
                    <td>
                      <button
                        className="font-bold hover:text-primary"
                        disabled={!w.last_run_id}
                        onClick={() => openResult(w.last_run_id)}
                      >
                        {w.term}
                      </button>
                      {!tracking && !!w.sources?.length && (
                        <small className="mt-1 block text-slate-500">
                          {w.sources
                            .map((s) =>
                              s === 'manual'
                                ? t('Manuel')
                                : s === 'app'
                                  ? t('Tek uygulama')
                                  : t('Genel keşif'),
                            )
                            .join(' · ')}
                        </small>
                      )}
                    </td>
                    <td>
                      <Popularity row={w} />
                    </td>
                    <RankCell watch={w} />
                    <DifficultyCell row={w} />
                    <td>
                      <Country code={w.country} />
                    </td>
                    <td>{w.locale}</td>
                    <td>
                      <StateBadge state={w.last_run_state} />
                    </td>
                    <td>
                      {w.interval_seconds
                        ? w.active
                          ? t('{count} saatte bir', { count: w.interval_seconds / 3600 })
                          : t('Duraklatıldı')
                        : t('Tek sefer')}
                    </td>
                    {tracking && <td>{date(w.next_at)}</td>}
                    <td>
                      <div className="flex gap-1">
                        <button className="icon-btn" title={t('Geçmiş')} onClick={() => show(w)}>
                          <History />
                        </button>
                        <button
                          className="icon-btn"
                          disabled={busy || !hasMinKeywordLength(w.term)}
                          title={t('Yenile')}
                          onClick={() => control(w, 'refresh')}
                        >
                          <RefreshCw />
                        </button>
                        {w.interval_seconds > 0 && !w.active && hasMinKeywordLength(w.term) && (
                          <button
                            className="icon-btn"
                            disabled={busy}
                            title={t('Devam et')}
                            onClick={() => control(w, 'resume')}
                          >
                            <Play />
                          </button>
                        )}
                        <KeywordTrack row={w} reload={reload} compact disabled={busy} />
                        <button
                          className="icon-btn"
                          disabled={busy}
                          title={removeLabel}
                          aria-label={removeLabel}
                          onClick={() => remove(w)}
                        >
                          <Trash2 />
                        </button>
                        <button
                          className="icon-btn"
                          title={t('Sonuçlar')}
                          disabled={!w.last_run_id}
                          onClick={() => openResult(w.last_run_id)}
                        >
                          <ChevronRight />
                        </button>
                      </div>
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
        <Pager page={page} total={data?.total} set={change} />
      </section>
      {history && <WatchHistory watch={history} onClose={() => show(undefined)} />}
    </>
  )
}
type SearchResult = {
  rival?: Rival
  competition?: number | null
  track_id: string
  position: number
  name: string
  artist: string
  icon: string | null
}

export function ResultPage() {
  const { t, date, errorText } = useI18n()

  const id = Number(params().get('id'))
  const { openApp } = usePanel()
  const {
    data: r,
    loading,
    error,
    reload,
  } = useData('/searches/' + id, (run) =>
    ['queued', 'processing'].includes(run?.state) || run?.scoring || run?.subtitle_jobs?.pending ? 2500 : 0,
  )
  const { act, busy } = useAction()
  const [q, set] = useState('')
  const [page, change] = useState(0)
  const sort = useTableSort<SearchResult>(() => change(0))
  const metrics = useTableFilters(
    [
      { key: 'position', label: t('Sıra'), min: 1, max: 200 },
      ...(r?.difficulty ? [{ key: 'competition', label: t('Rekabet'), max: 100, nullable: true }] : []),
    ],
    () => change(0),
  )
  const pending = ['queued', 'processing'].includes(r?.state)
  const rows: SearchResult[] = sort.rows(
    (r?.results || [])
      .map((row: SearchResult) => {
        const rival = row.position <= 10 ? r?.difficulty?.rivals[row.position - 1] : undefined
        return {
          ...row,
          rival,
          competition: rival?.competition == null ? null : Math.round(rival.competition),
        }
      })
      .filter(metrics.matches)
      .filter((a: SearchResult) =>
        (a.name + ' ' + a.track_id + ' ' + a.artist).toLowerCase().includes(q.toLowerCase()),
      ),
  )
  return (
    <>
      <button className="link mb-4" onClick={() => go('searches')}>
        <ArrowLeft size={15} />
        {t('Aramalar')}
      </button>
      <PageTitle
        title={r?.term || t('Arama #') + id}
        description={
          r &&
          [
            r.country,
            r.locale,
            r.state === 'done' && r.received_at && t('Ölçüm') + ' ' + date(r.received_at),
            t('Planlanan zaman') + ' ' + date(r.scheduled_at),
          ]
            .filter(Boolean)
            .join(' · ')
        }
      >
        {r && (
          <>
            <StateBadge state={r.state} />
            <KeywordTrack row={r} reload={reload} />
          </>
        )}
      </PageTitle>
      <DataState loading={loading} error={error} />
      {!error && r?.state === 'done' && r.results?.length > 0 && <GitHubStar />}
      {r?.state === 'done' && <DifficultyReport id={id} result={r} reload={reload} />}
      {r && (
        <section className="card">
          <div className="card-head">
            <h2>{t('{count} sonuç', { count: r.result_count ?? '—' })}</h2>
            <div className="toolbar">
              {r.attempt_id && (
                <a className="link" href={'/api/v1/raw/' + r.attempt_id} download>
                  <Download size={14} />
                  {t('Ham yanıt')}
                </a>
              )}
              {r.attempt_id && ['done', 'processing', 'invalid'].includes(r.state) && (
                <Button
                  disabled={busy}
                  variant="outline"
                  size="sm"
                  onClick={() =>
                    act(async () => {
                      const result = await post('/searches/' + id + '/replay')
                      reload()
                      if (result.state !== 'done')
                        throw new Error(
                          result.state === 'invalid'
                            ? t('Arşivdeki yanıt geçersiz. Sonuçlar işlenemedi.')
                            : t('Arşivdeki yanıt işlenemedi.'),
                        )
                    }, t('Arşiv kontrol edildi.'))
                  }
                >
                  <Archive />
                  {t('Yeniden işle')}
                </Button>
              )}
              {rows.length > 0 && (
                <Button
                  size="sm"
                  variant="outline"
                  disabled={busy}
                  onClick={() => {
                    if (confirm(t('Arşivdeki tüm sonuçlar için uygulama ayrıntıları sorgulansın mı?')))
                      act(() => post('/searches/' + id + '/lookup'), t('Ayrıntı istekleri oluşturuldu.'))
                  }}
                >
                  <ListPlus />
                  {t('Tümünü sorgula')}
                </Button>
              )}
            </div>
          </div>
          {r.state === 'done' && (
            <div className="toolbar px-5 pb-4">
              <FieldSearch
                placeholder={t('Sonuçlarda ara')}
                value={q}
                set={(v) => {
                  set(v)
                  change(0)
                }}
              />
              {metrics.control}
              <span className="subtle">{t('{count} uygulama', { count: rows.length })}</span>
            </div>
          )}
          <DataState
            loading={pending}
            empty={!rows.length}
            error={errorText(r.error_message || '')}
            emptyText={t('Bu aramada gösterilecek sonuç yok.')}
          />
          {!!rows.length && (
            <div className="table-wrap">
              <table className="data-table">
                <thead>
                  <tr>
                    {sort.header('position', t('Sıra'))}
                    <th>{t('Uygulama')}</th>
                    {r.difficulty && sort.header('competition', t('Rekabet'))}
                    <th>{t('Geliştirici')}</th>
                    {sort.header('track_id', 'Apple ID')}
                    <th />
                  </tr>
                </thead>
                <tbody>
                  {rows.slice(page * 20, page * 20 + 20).map((a) => (
                    <tr
                      className="cursor-pointer"
                      onClick={() => openApp(a.track_id, r.country, r.locale)}
                      key={a.position}
                    >
                      <td>
                        <span className="rank">#{a.position}</span>
                      </td>
                      <td>
                        <button className="flex max-w-full items-center gap-3 text-left font-bold">
                          <AppIcon app={{ icon: a.icon ?? undefined }} size={34} />
                          <span className="truncate">{a.name || 'ID ' + a.track_id}</span>
                        </button>
                        <RivalInfo r={a.rival} />
                      </td>
                      {r.difficulty && <td className="tabular-nums">{a.competition ?? '—'}</td>}
                      <td>{a.artist}</td>
                      <td>{a.track_id}</td>
                      <td>
                        <ChevronRight size={15} />
                      </td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          )}
          <Pager page={page} total={rows.length} set={change} />
        </section>
      )}
    </>
  )
}
