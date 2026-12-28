import { Plus } from 'lucide-react'
import { useI18n } from './i18n'
import { useData, hasMinKeywordLength, lowerKeyword, type Market } from './shared'

type Ranking = Market & {
  term: string
  position: number
  popularity_score: number | null
  difficulty_score: number | null
  rank_app_id: string
  rank_app_name: string
}

type Suggestions = { name: string; title: string[]; subtitle: string[] }

// Only read local data while the two last steps are visible. Discovery owns all
// background Apple requests. One-off searches also show up in this same view.
export function GuideKeywords({
  app,
  market,
  select,
  value,
  name,
}: {
  app: string
  market: Market
  select?: (term: string) => void
  value: string
  name?: string
}) {
  const { t } = useI18n()
  const query = new URLSearchParams(market)
  const ranks = useData<{ items: Ranking[] }>(
    '/watches?view=search&sort=position&limit=3&track_id=' + app + '&' + query,
    3500,
    { keepDataOnError: true },
  )
  const rows =
    ranks.data?.items?.filter(
      (r) =>
        r.rank_app_id === app && r.country === market.country && r.locale === market.locale && r.position > 0,
    ) ?? []
  const hints = useData<Suggestions>(
    !rows.length ? '/apps/' + app + '/keyword-suggestions?' + query : null,
    5000,
    { keepDataOnError: true },
  )
  // The finder already returned a title for the same storefront. Only use
  // those words while waiting for the localized catalog observation.
  const title =
    !hints.data?.name && name
      ? [...new Set(lowerKeyword(name, market.locale).match(/[\p{L}\p{M}\p{Nd}]+/gu))]
          .filter((w) => hasMinKeywordLength(w) && Array.from(w).length <= 30)
          .slice(0, 3)
      : (hints.data?.title ?? [])
  const groups =
    hints.data || title.length
      ? [
          { label: t('Başlık'), terms: title },
          { label: t('Alt başlık'), terms: hints.data?.subtitle ?? [] },
        ].filter((g) => g.terms.length)
      : []
  return (
    <section className="mb-4 rounded-xl border bg-slate-50/70 p-3" aria-live="polite">
      <div className="truncate font-bold text-slate-900">
        {rows[0]?.rank_app_name || hints.data?.name || name || 'ID ' + app}
      </div>
      {ranks.error && (
        <p className="mt-1 text-xs text-amber-800">{t('Sıralamalar güncellenemedi. Yeniden deniyoruz.')}</p>
      )}
      {rows.length ? (
        <table className="mt-2 w-full table-fixed text-right text-xs tabular-nums">
          <thead className="text-slate-500">
            <tr>
              <th className="w-[37%] text-left">{t('Kelime')}</th>
              <th className="w-[16%]">{t('Sıra')}</th>
              <th className="w-[27%]">{t('Popülerlik')}</th>
              <th>{t('Zorluk')}</th>
            </tr>
          </thead>
          <tbody>
            {rows.map((row) => (
              <tr className="border-t" key={row.term}>
                <td className="py-1.5 text-left font-semibold break-words">{row.term}</td>
                <td className="font-bold text-primary">#{row.position}</td>
                <td>{row.popularity_score ?? '—'}</td>
                <td>{row.difficulty_score ?? '—'}</td>
              </tr>
            ))}
          </tbody>
        </table>
      ) : groups.length ? (
        <>
          <p className="my-2 text-xs text-slate-600">
            {select ? t('Henüz sıralama yok. Aramak için bir öneri seçin.') : t('İlk kelime önerileri')}
          </p>
          {groups.map(({ label, terms }) => (
            <div className="mt-1.5 flex flex-wrap items-center gap-1.5" key={label}>
              <span className="w-16 text-xs font-semibold text-slate-600">{label}</span>
              {terms.map((term) =>
                select ? (
                  <button
                    type="button"
                    key={term}
                    aria-pressed={term === value}
                    onClick={() => select(term)}
                    className="inline-flex max-w-full items-center gap-1 rounded-full border border-indigo-200 bg-white px-2.5 py-1 text-xs font-medium text-primary hover:bg-indigo-50 aria-pressed:bg-primary aria-pressed:text-white"
                  >
                    <Plus size={12} aria-hidden />
                    <span className="break-all">{term}</span>
                  </button>
                ) : (
                  <span
                    key={term}
                    className="rounded bg-indigo-50 px-2 text-xs font-medium break-all text-primary"
                  >
                    {term}
                  </span>
                ),
              )}
            </div>
          ))}
        </>
      ) : (
        <p className="mt-1 text-xs text-slate-600">
          {hints.error
            ? t('Öneriler yüklenemedi. Yeniden deniyoruz.')
            : t('Bu pazarda henüz sıralama veya kelime önerisi yok. Sonuçlar geldikçe burada görünecek.')}
        </p>
      )}
    </section>
  )
}

export function GuideSearchStatus({ run, app }: { run: number; app: string }) {
  const { t } = useI18n()
  const search = useData<{
    term: string
    state: string
    result_count: number
    results?: { track_id: string; position: number }[]
  }>('/searches/' + run, (d) => (['failed', 'done', 'cancelled'].includes(d.state) ? 0 : 2500))
  const row = search.data
  const position = row?.results?.find((r) => r.track_id === app)?.position
  return (
    <p
      role="status"
      className="mb-3 rounded-lg bg-indigo-50 px-3 py-2 font-medium break-words text-indigo-900"
    >
      {row && <strong>{row.term} · </strong>}
      {search.error
        ? t('Arama durumu okunamadı.')
        : row?.state === 'done'
          ? position
            ? t('Uygulamanızın sırası #{rank}', { rank: position })
            : t('Bulunan uygulama sayısı {count}', { count: row.result_count })
          : row?.state === 'failed' || row?.state === 'cancelled'
            ? t('Arama tamamlanamadı.')
            : t('Arama kaydedildi. Sonuç bekleniyor.')}
    </p>
  )
}
