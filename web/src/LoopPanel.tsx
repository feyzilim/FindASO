import { useTableFilters } from './TableFilters'
import { MarketPicker } from './MarketPicker'
import { useState } from 'react'
import { ArrowUpRight } from 'lucide-react'
import { Button } from '@/components/ui/button'

import { useI18n } from '@/i18n'
import { DataState, defaultMarket, go, useData, type Market } from './shared'
import { useTableSort } from './tableSort'

type Target = { mode: 'all' } | (Market & { mode: 'market' })
type Progress = Market & {
  target: Target
  in_scope: boolean
  needs_seed: boolean
  enabled: boolean
  stage: string
  generation: number
  word_count: number
  wait_reason?: string
  searched: number
  reused: number
  zero: number
  failed: number
  pending_first10: number
  pending_background: number
  pending_groups: number
  next_round_words: number | null
  missing_lookups: number
  missing_subtitles: number
  oldest_pending_at?: string
  oldest_word_at?: string
  oldest_word_age_seconds: number | null
  oldest_first10_age_seconds: number | null
  completed_searches_24h: number
  new_page_jobs_24h: number
  new_page_jobs_per_search_24h: number | null
  updated_at: string
}

export function LoopPanel() {
  const { t, fmt, date } = useI18n()
  function waitTime(seconds: number | null) {
    if (seconds == null) return '—'
    const days = Math.floor(seconds / 86400)
    const hours = Math.floor(seconds / 3600) % 24
    const minutes = Math.floor(seconds / 60) % 60
    if (days)
      return t('{count} gün', { count: days }) + (hours ? ' ' + t('{count} sa', { count: hours }) : '')
    if (hours)
      return t('{count} sa', { count: hours }) + (minutes ? ' ' + t('{count} dk', { count: minutes }) : '')
    return minutes ? t('{count} dk', { count: minutes }) : t('{count} sn', { count: seconds })
  }
  const [market, setMarket] = useState<Market>(defaultMarket)
  const { data, error, loading } = useData<Progress>('/discovery-loop?' + new URLSearchParams(market), 15000)
  const stages: Record<string, string> = {
    sync: t('Geçmiş aktarımı'),
    idle: t('Bekliyor'),
    apps: t('Uygulama metinleri'),
    history: t('Arşiv kontrolü'),
    generate: t('Kelime üretimi'),
    complete: t('Tur tamamlandı'),
  }
  const reasons: Record<string, string> = {
    disabled: t('Genel keşif kapalı'),
    outside_target: t('Keşif hedefinin dışında'),
    details: t('İlk 10 uygulamanın ayrıntıları bekleniyor'),
    results: t('Arama sonuçları bekleniyor'),
    window: t('Kuyruktaki aramalar bekleniyor'),
    recheck: t('Kısa ifadeler kontrol ediliyor'),
  }
  const sort = useTableSort<{ value: number | null }>()
  const rate = data?.new_page_jobs_per_search_24h
  const filters = useTableFilters([
    { key: 'label', label: t('Tur özeti'), text: true },
    { key: 'value', label: t('Adet'), nullable: true },
  ])
  const metrics = data
    ? [
        { label: t('Aranan kelime'), value: data.searched },
        { label: t('Arşivden kullanılan sonuç'), value: data.reused },
        { label: t('Sonuçsuz arama'), value: data.zero },
        { label: t('Başarısız arama'), value: data.failed },
        { label: t('Sonraki turun yeni sözcükleri'), value: data.next_round_words },
      ]
    : []
  const filteredMetrics = metrics.filter(filters.matches)
  return (
    <div className="grid gap-5">
      <section className="card">
        <div className="card-head">
          <div>
            <h2>{t('Tarama ilerlemesi')}</h2>
            <p className="subtle mt-1">{t('Ülke ve dil seçimi yalnızca gösterilen verileri değiştirir.')}</p>
          </div>
          <div className="w-full sm:max-w-80">
            <MarketPicker market={market} set={setMarket} />
          </div>
        </div>
        <DataState error={error} loading={loading} />
        {data && (
          <>
            <dl className="grid grid-cols-2 gap-4 border-y bg-slate-50/70 px-5 py-4 md:grid-cols-[1fr_1fr_1.5fr_2fr]">
              {[
                [t('Tur'), data.generation ? fmt(data.generation) : '—'],
                [
                  t('İfade uzunluğu'),
                  data.word_count ? t('{count} sözcük', { count: data.word_count }) : '—',
                ],
                [t('Aşama'), stages[data.stage] ?? '—'],
                [t('Bekleme nedeni'), reasons[data.wait_reason ?? ''] ?? '—'],
              ].map(([label, value]) => (
                <div key={label}>
                  <dt className="subtle">{label}</dt>
                  <dd className="mt-1 font-bold">{value}</dd>
                </div>
              ))}
            </dl>
            <div className="grid lg:grid-cols-2 lg:divide-x">
              <div className="min-w-0">
                <div className="p-4">{filters.control}</div>
                <table className="data-table">
                  <thead>
                    <tr>
                      <th>{t('Tur özeti')}</th>
                      {sort.header('value', t('Adet'), t('Tur özeti'))}
                    </tr>
                  </thead>
                  <tbody>
                    {sort.rows(filteredMetrics).map((m) => (
                      <tr key={m.label}>
                        <td className="whitespace-normal!">{m.label}</td>
                        <td className="text-right font-bold">{m.value == null ? '—' : fmt(m.value)}</td>
                      </tr>
                    ))}
                  </tbody>
                </table>
                {!filteredMetrics.length && <p className="empty">{t('Eşleşen satır yok.')}</p>}
                <div className="border-t p-5">
                  <dl className="flex justify-between gap-3">
                    <dt>{t('En uzun sözcük bekleme süresi')}</dt>
                    <dd className="shrink-0 font-bold">{waitTime(data.oldest_word_age_seconds)}</dd>
                  </dl>
                  {data.oldest_word_at && (
                    <p className="subtle mt-2">
                      {t('En eski bekleyen sözcük')} · {date(data.oldest_word_at)}
                    </p>
                  )}
                </div>
              </div>
              <div className="min-w-0 p-5 border-t lg:border-t-0">
                <h3 className="font-bold">{t('Uygulama ayrıntıları')}</h3>
                <dl className="mt-3 grid gap-3">
                  {[
                    [t('Bekleyen arama grubu'), data.pending_groups],
                    [t('İlk 10’da bekleyen uygulama'), data.pending_first10],
                    [t('Arka planda bekleyen uygulama'), data.pending_background],
                    [t('Eksik Lookup'), data.missing_lookups],
                    [t('Doğrulanamayan alt başlık'), data.missing_subtitles],
                  ].map(([label, value]) => (
                    <div key={label} className="flex justify-between gap-3">
                      <dt>{label}</dt>
                      <dd className="font-bold">{fmt(Number(value))}</dd>
                    </div>
                  ))}
                  <div className="flex justify-between gap-3">
                    <dt>{t('İlk 10 ayrıntıları için en uzun bekleme')}</dt>
                    <dd className="shrink-0 font-bold">{waitTime(data.oldest_first10_age_seconds)}</dd>
                  </div>
                </dl>
                {data.oldest_pending_at && (
                  <p className="subtle mt-3">
                    {t('En eski bekleyen ayrıntı')} · {date(data.oldest_pending_at)}
                  </p>
                )}
              </div>
            </div>
            <div className="border-t px-5 py-4">
              <div className="flex flex-wrap items-baseline gap-x-3 gap-y-1">
                <h3>{t('İş yükü · Son 24 saat')}</h3>
                <p className="subtle">{t('Önceki turlardan gelen yeni işler de sayılır.')}</p>
              </div>
              <dl className="mt-3 grid gap-2 sm:grid-cols-3 sm:gap-4">
                {[
                  [t('Başarılı aramalar'), fmt(data.completed_searches_24h)],
                  [t('Yeni ürün sayfası işleri'), fmt(data.new_page_jobs_24h)],
                  [
                    t('Arama başına yeni iş'),
                    rate == null ? '—' : rate > 0 && rate < 0.001 ? '< ' + fmt(0.001) : fmt(rate),
                  ],
                ].map(([label, value]) => (
                  <div key={label} className="flex justify-between gap-2 sm:block">
                    <dt className="subtle">{label}</dt>
                    <dd className="font-bold">{value}</dd>
                  </div>
                ))}
              </dl>
            </div>
            <div className="card-head border-t">
              <span className="subtle">
                {t('Son güncelleme')} · {date(data.updated_at)}
              </span>
              <Button
                variant="outline"
                size="sm"
                onClick={() => go('searches', { ...market, source: 'automatic' })}
              >
                {t('Otomatik aramaları gör')}
                <ArrowUpRight />
              </Button>
            </div>
          </>
        )}
      </section>
    </div>
  )
}
