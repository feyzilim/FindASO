import { useEffect, useRef, useState } from 'react'
import { ChevronLeft, ChevronRight, ImageOff, Star } from 'lucide-react'
import { Dialog, DialogContent, DialogTitle } from '@/components/ui/dialog'
import { useI18n } from '@/i18n'

type Metadata = Record<string, unknown>
const devices = [
  ['iPhone', 'screenshotUrls'],
  ['iPad', 'ipadScreenshotUrls'],
  ['Apple TV', 'appletvScreenshotUrls'],
] as const

function text(value: unknown) {
  return typeof value === 'string' ? value.trim() : ''
}

function screenshots(value: unknown) {
  if (!Array.isArray(value)) return []
  return [...new Set(value.map(text).filter((url) => /^https:\/\/[\w.-]+\.mzstatic\.com\//i.test(url)))]
}

function Gallery({ metadata }: { metadata: Metadata }) {
  const { t } = useI18n()
  const groups = devices
    .map(([name, field]) => ({ name, urls: screenshots(metadata[field]) }))
    .filter((group) => group.urls.length)
  const [choice, select] = useState('iPhone')
  const active = groups.find((group) => group.name === choice) ?? groups[0]
  return (
    <section className="store-block">
      <div className="flex flex-wrap items-center gap-x-5 gap-y-2 mb-4">
        <h2>{t('Ekran görüntüleri')}</h2>
        {groups.length > 1 ? (
          <div className="inline-flex rounded-full bg-slate-100 p-1" role="group" aria-label={t('Cihaz')}>
            {groups.map(({ name }) => (
              <button
                key={name}
                className="px-3 py-1 rounded-full text-xs font-bold text-slate-500 aria-pressed:text-foreground aria-pressed:bg-white aria-pressed:shadow-sm"
                aria-pressed={name === active.name}
                onClick={() => select(name)}
              >
                {name}
              </button>
            ))}
          </div>
        ) : (
          active && <span className="subtle">{active.name}</span>
        )}
      </div>
      {active ? (
        <Filmstrip key={active.name} device={active.name} urls={active.urls} />
      ) : (
        <p className="subtle flex gap-2 items-center">
          <ImageOff size={17} />
          {t('Bu mağaza kaydında ekran görüntüsü yok.')}
        </p>
      )}
    </section>
  )
}

function Filmstrip({ device, urls }: { device: string; urls: string[] }) {
  const { t } = useI18n()
  const rail = useRef<HTMLDivElement>(null)
  const back = useRef<HTMLButtonElement>(null)
  const forward = useRef<HTMLButtonElement>(null)
  const opener = useRef<HTMLButtonElement | null>(null)
  const [failed, setFailed] = useState<string[]>([])
  const items = urls.filter((url) => !failed.includes(url))
  const [preview, show] = useState<string>()
  // A lazy image may fail after the viewer opens. Skip it in the original device order.
  const current =
    preview && (urls.slice(urls.indexOf(preview)).find((url) => !failed.includes(url)) ?? items[0])
  const index = current ? items.indexOf(current) : -1
  const [edges, setEdges] = useState({ start: true, end: true })
  function measure() {
    const el = rail.current
    if (!el) return
    const start = el.scrollLeft < 2
    const end = el.scrollWidth - el.clientWidth - el.scrollLeft < 2
    if (start && document.activeElement === back.current)
      el.querySelector('button')?.focus({ preventScroll: true })
    if (end && document.activeElement === forward.current)
      el.querySelector<HTMLButtonElement>('button:last-child')?.focus({ preventScroll: true })
    setEdges((old) => (old.start === start && old.end === end ? old : { start, end }))
  }
  useEffect(() => {
    if (!rail.current) return
    const observer = new ResizeObserver(measure)
    observer.observe(rail.current)
    measure()
    return () => observer.disconnect()
  }, [items.length])
  function scroll(direction: number) {
    const el = rail.current
    if (el) el.scrollBy({ left: direction * el.clientWidth * 0.85 })
  }
  function broken(url: string) {
    setFailed((old) => (old.includes(url) ? old : [...old, url]))
  }
  const label = (i: number) => t('{device} ekran görüntüsü {number}', { device, number: i + 1 })
  function move(step: number) {
    show(items[(index + step + items.length) % items.length])
  }
  if (!items.length)
    return (
      <p role="status" className="subtle">
        {t('Ekran görüntüleri yüklenemedi.')}
      </p>
    )
  return (
    <>
      <div className="store-gallery">
        <div ref={rail} onScroll={measure} className="store-rail" data-device={device}>
          {items.map((url, i) => (
            <button
              key={url}
              aria-haspopup="dialog"
              onClick={(event) => {
                opener.current = event.currentTarget
                show(url)
              }}
            >
              <img
                src={url}
                loading="lazy"
                decoding="async"
                alt={label(i)}
                referrerPolicy="no-referrer"
                onLoad={measure}
                onError={() => broken(url)}
              />
            </button>
          ))}
        </div>
        {!edges.start && (
          <button
            ref={back}
            className="gallery-arrow left-2"
            aria-label={t('Geri kaydır')}
            onClick={() => scroll(-1)}
          >
            <ChevronLeft />
          </button>
        )}
        {!edges.end && (
          <button
            ref={forward}
            className="gallery-arrow right-2"
            aria-label={t('İleri kaydır')}
            onClick={() => scroll(1)}
          >
            <ChevronRight />
          </button>
        )}
      </div>
      <Dialog
        open={index >= 0}
        onOpenChange={(open) => {
          if (!open) show(undefined)
        }}
      >
        <DialogContent
          className="store-viewer"
          aria-describedby={undefined}
          onCloseAutoFocus={(e) => {
            const target = opener.current?.isConnected
              ? opener.current
              : rail.current?.querySelector('button')
            if (target) {
              e.preventDefault()
              target.focus({ preventScroll: true })
              target.scrollIntoView({ block: 'nearest', inline: 'nearest', behavior: 'instant' })
            }
          }}
          onKeyDown={(e) => {
            if (e.key === 'ArrowLeft' || e.key === 'ArrowRight') {
              e.preventDefault()
              move(e.key === 'ArrowLeft' ? -1 : 1)
            }
          }}
        >
          <DialogTitle className="sr-only">{t('Ekran görüntüleri')}</DialogTitle>
          {index >= 0 && (
            <img
              key={current}
              src={items[index]}
              alt={label(index)}
              referrerPolicy="no-referrer"
              onError={() => broken(items[index])}
            />
          )}
          <div className="flex justify-center items-center gap-5">
            {items.length > 1 && (
              <button className="icon-btn" aria-label={t('Önceki görüntü')} onClick={() => move(-1)}>
                <ChevronLeft />
              </button>
            )}
            <span className="font-semibold text-sm" aria-live="polite">
              {device} · {index + 1} / {items.length}
            </span>
            {items.length > 1 && (
              <button className="icon-btn" aria-label={t('Sonraki görüntü')} onClick={() => move(1)}>
                <ChevronRight />
              </button>
            )}
          </div>
        </DialogContent>
      </Dialog>
    </>
  )
}

function Copy({ value }: { value: string }) {
  const { t } = useI18n()
  const [open, setOpen] = useState(false)
  const [long, setLong] = useState(false)
  const paragraph = useRef<HTMLParagraphElement>(null)
  useEffect(() => {
    const el = paragraph.current
    if (!el || open) return
    const observer = new ResizeObserver(() => setLong(el.scrollHeight > el.clientHeight + 1))
    observer.observe(el)
    return () => observer.disconnect()
  }, [open, value])
  return (
    <>
      <p
        dir="auto"
        ref={paragraph}
        className={'whitespace-pre-line leading-relaxed mt-3 ' + (open ? '' : 'line-clamp-4')}
      >
        {value}
      </p>
      {long && (
        <button className="link mt-2" aria-expanded={open} onClick={() => setOpen(!open)}>
          {open ? t('Daha az göster') : t('Devamını göster')}
        </button>
      )}
    </>
  )
}

export default function StoreListing({ metadata: m }: { metadata: Metadata }) {
  const { t, locale, languages } = useI18n()
  const codes = Array.isArray(m.languageCodesISO2A)
    ? [...new Set(m.languageCodesISO2A.map(text).filter((code) => /^[a-z]{2,3}$/i.test(code)))]
    : []
  const size = Number(text(m.fileSizeBytes) || (typeof m.fileSizeBytes === 'number' ? m.fileSizeBytes : 0))
  const rating =
    typeof m.averageUserRating === 'number' && m.averageUserRating > 0 && m.averageUserRating <= 5
      ? m.averageUserRating
      : undefined
  const total = typeof m.userRatingCount === 'number' ? m.userRatingCount : 0
  const stats = [
    [
      total > 0 ? t('{count} oy', { count: total }) : t('Puan'),
      rating && (
        <span className="inline-flex gap-1 items-center">
          {rating.toLocaleString(locale, { minimumFractionDigits: 1, maximumFractionDigits: 2 })}
          <Star size={16} className="fill-current" />
        </span>
      ),
    ],
    [t('Yaş sınırı'), text(m.contentAdvisoryRating) || text(m.trackContentRating)],
    [t('Kategori'), text(m.primaryGenreName)],
    [
      t('Diller'),
      codes.length ? codes[0].toUpperCase() + (codes.length > 1 ? ' + ' + (codes.length - 1) : '') : '',
    ],
    [
      t('Boyut'),
      Number.isFinite(size) && size > 0
        ? (size / 1000000).toLocaleString(locale, { maximumFractionDigits: 1 }) + ' MB'
        : '',
    ],
    [t('Sürüm'), text(m.version)],
  ] as const
  const description = text(m.description)
  const notes = text(m.releaseNotes)
  const released = Date.parse(text(m.currentVersionReleaseDate))
  const info = [
    [t('Satıcı'), text(m.sellerName) || text(m.artistName)],
    [t('Minimum iOS sürümü'), text(m.minimumOsVersion)],
    [t('Diller'), codes.map((code) => languages.of(code) || code).join(', ')],
    ['Bundle ID', text(m.bundleId)],
  ].filter(([, value]) => value)
  return (
    <>
      <dl className="store-metrics">
        {stats.map(([label, value]) => (
          <div key={label}>
            <dt>{label}</dt>
            <dd>{value || '—'}</dd>
          </div>
        ))}
      </dl>
      <Gallery metadata={m} />
      {description && (
        <section className="store-block">
          <h2>{t('Açıklama')}</h2>
          <Copy value={description} />
        </section>
      )}
      {notes && (
        <section className="store-block">
          <div className="flex items-baseline justify-between gap-2 flex-wrap">
            <h2>{t('Yenilikler')}</h2>
            <span className="subtle">
              {[
                text(m.version),
                Number.isFinite(released) &&
                  new Date(released).toLocaleDateString(locale, { dateStyle: 'medium' }),
              ]
                .filter(Boolean)
                .join(' · ')}
            </span>
          </div>
          <Copy value={notes} />
        </section>
      )}
      {info.length > 0 && (
        <section className="store-block">
          <h2>{t('Bilgiler')}</h2>
          <dl className="mt-3 divide-y">
            {info.map(([key, value]) => (
              <div key={key} className="grid grid-cols-[minmax(0,1fr)_minmax(0,2fr)] py-2.5 gap-2">
                <dt className="text-slate-500">{key}</dt>
                <dd className="text-right" dir="auto">
                  {value}
                </dd>
              </div>
            ))}
          </dl>
        </section>
      )}
    </>
  )
}
