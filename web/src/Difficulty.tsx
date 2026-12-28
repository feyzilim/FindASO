import { Popover } from 'radix-ui'
import { useI18n } from '@/i18n'
import { Button } from '@/components/ui/button'
import { useAction, post } from './shared'

export type Difficulty = { difficulty_score: number | null; difficulty_missing_subtitles?: number }

export function DifficultyCell({ row }: { row: Difficulty }) {
  const { t } = useI18n()
  const missing = row.difficulty_missing_subtitles
  const note =
    row.difficulty_score != null && missing
      ? t('İlk 10 sonuçta {count} alt başlık doğrulanamadı. Zorluk puanı değişebilir.', { count: missing })
      : null
  return (
    <td
      className="tabular-nums"
      title={
        note ||
        (row.difficulty_score == null ? t('Veri yok') : t('Puan düştükçe ilk 10’daki rekabet azalır.'))
      }
    >
      <b>{row.difficulty_score ?? '—'}</b>
      {note && (
        <Popover.Root>
          <Popover.Trigger
            type="button"
            className="ml-1 size-7 rounded-full text-amber-700 hover:bg-amber-50 focus-visible:outline-2"
            aria-label={note}
          >
            ⓘ
          </Popover.Trigger>
          <Popover.Portal>
            <Popover.Content
              sideOffset={4}
              collisionPadding={12}
              className="z-[100] max-w-64 rounded-lg border bg-white p-3 text-sm text-slate-700 shadow-lg"
              aria-label={note}
            >
              {note}
            </Popover.Content>
          </Popover.Portal>
        </Popover.Root>
      )}
    </td>
  )
}

export type Rival = {
  position: number
  match: string
  competition: number | null
  variant?: string
  subtitle: string | null
  subtitle_at?: string
  age_days?: number
  release_date?: string
  version_date?: string
  category_match?: boolean
  developer_match?: boolean
  ratings: number | null
  stars: number | null
  can_fetch?: boolean
}
type Report = {
  rivals: Rival[]
  signal?: string
  covered: number
  titles: number
  distinct: number
}
type Result = Difficulty & {
  difficulty?: Report
  formula?: number
  scoring?: boolean
  subtitle_window?: boolean
  subtitle_jobs?: { pending: number; unavailable: number; total: number }
}

export function RivalInfo({ r }: { r?: Rival }) {
  const { t, date } = useI18n()
  if (!r) return null
  const matches: Record<string, string> = {
    title: t('Tam başlık'),
    title_start: t('Başlık başında'),
    title_inside: t('Başlık içinde'),
    subtitle_start: t('Alt başlık başında'),
    subtitle_inside: t('Alt başlık içinde'),
    split: t('Dağınık'),
    partial: t('Kısmi'),
    none: r.subtitle == null ? t('Alt başlık bilinmiyor') : t('Görünür eşleşme yok'),
  }
  const details = [
    r.subtitle && r.subtitle_at ? r.subtitle + ' · ' + date(r.subtitle_at) : null,
    r.age_days != null ? t('{count} günlük uygulama', { count: r.age_days }) : null,
    r.ratings != null ? t('Değerlendirme sayısı') + ' ' + r.ratings : null,
    r.stars != null ? '★ ' + r.stars.toFixed(2) : null,
    r.release_date && Number.isFinite(Date.parse(r.release_date))
      ? t('İlk yayın') + ' ' + date(r.release_date)
      : null,
    r.version_date && Number.isFinite(Date.parse(r.version_date))
      ? t('Son sürüm tarihi') + ' ' + date(r.version_date)
      : null,
  ]
    .filter(Boolean)
    .join(' · ')
  return (
    <small className="subtle block truncate pl-[46px]" title={details}>
      {[
        matches[r.match],
        r.variant && t('Varyant') + ' · ' + r.variant,
        r.subtitle,
        r.category_match && t('Kategori eşleşmesi'),
        r.developer_match && t('Geliştirici eşleşmesi'),
      ]
        .filter(Boolean)
        .join(' · ')}
    </small>
  )
}

export function DifficultyReport({ result, id, reload }: { result: Result; id: number; reload: () => void }) {
  const { t } = useI18n()
  const { act, busy } = useAction()
  const d = result.difficulty,
    j = result.subtitle_jobs
  if (!d) return result.scoring ? <p className="subtle mb-4">{t('Zorluk hesaplanıyor…')}</p> : null
  const count = d.rivals.filter((r) => r.position <= 10 && r.can_fetch).length
  return (
    <section className="card mb-4 p-5">
      <div className="flex flex-wrap items-center gap-x-5 gap-y-2">
        <h2 className="flex items-center gap-3 text-sm font-semibold">
          {t('Zorluk')}
          <span className="text-xl font-bold tabular-nums">{result.difficulty_score ?? '—'}</span>
        </h2>
        {result.difficulty_score != null && (
          <span className="subtle">{t('Puan düştükçe ilk 10’daki rekabet azalır.')}</span>
        )}
      </div>
      <div className="mt-4 flex flex-wrap items-center justify-between gap-3 border-t pt-3 text-sm">
        <div className="space-y-1">
          {result.difficulty_score == null && (
            <p>
              {t('İlk 10’da on farklı uygulama ve her biri için başlık ile değerlendirme sayısı gerekiyor.')}
            </p>
          )}
          {d.distinct > 0 && <p>{t('{count} uygulamanın başlığında tam ifade var.', { count: d.titles })}</p>}
          {d.signal === 'gap' && (
            <p>{t('Başlık ve alt başlıklarda eşleşme yok. Markaları ve arama niyetini kontrol et.')}</p>
          )}
          {d.signal === 'name' && <p>{t('Bir uygulamanın adı sorguyla aynı. Marka araması olabilir.')}</p>}
          {d.signal === 'single' && <p>{t('Tam ifadeyi yalnızca bir rakip kullanıyor.')}</p>}
          {d.covered < d.distinct && (
            <p className="subtle">{t('Eksik alt başlıklar doğrulandığında puan değişebilir.')}</p>
          )}
          {!!j?.unavailable && (
            <p className="subtle">{t('{count} alt başlık doğrulanamadı.', { count: j.unavailable })}</p>
          )}
        </div>
        {j?.pending ? (
          <span role="status">{t('{count} ürün sayfası bekleniyor.', { count: j.pending })}</span>
        ) : result.scoring ? (
          <span>{t('Zorluk hesaplanıyor…')}</span>
        ) : (
          count > 0 &&
          !j?.total &&
          (result.subtitle_window ? (
            <Button
              disabled={busy}
              size="sm"
              variant="outline"
              onClick={() => {
                if (
                  confirm(
                    t(
                      'Alt başlıklar için en fazla {count} ürün sayfası ortak Apple kotasıyla sorgulanacak.',
                      { count },
                    ),
                  )
                )
                  act(async () => {
                    await post('/searches/' + id + '/subtitles')
                    reload()
                  })
              }}
            >
              {t('Alt başlıkları tamamla')}
            </Button>
          ) : (
            <span className="subtle">
              {t('Başlıkta eşleşmeyen uygulamaların alt başlıkları yalnızca ilk 24 saatte istenebilir.')}
            </span>
          ))
        )}
      </div>
      <details className="subtle mt-3">
        <summary className="cursor-pointer">{t('Zorluk nasıl hesaplanıyor?')}</summary>
        <p className="mt-2">
          {t(
            'İlk 10 uygulamanın rekabet puanlarının ortalamasını en yakın tam sayıya yuvarlıyoruz. Başlık, doğrulanmış alt başlık, değerlendirme sayısı ve yıldız ortalaması hesaba katılır. Popülerlik ayrı ölçülür.',
          )}
        </p>
      </details>
    </section>
  )
}
