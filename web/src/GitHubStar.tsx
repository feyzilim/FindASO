import { useEffect, useState } from 'react'
import { ArrowUpRight, Star, X } from 'lucide-react'
import { Button } from '@/components/ui/button'
import { useI18n } from './i18n'

declare const __FINDASO_STAR_URL__: string
const seenKey = 'findaso.githubStar.v1'
const overlays = '[role="dialog"], [role="listbox"], [role="menu"], .toast'

export function GuideStar() {
  const { t } = useI18n()
  const [show] = useState(() => {
    try {
      return !localStorage.getItem(seenKey)
    } catch {
      return false
    }
  })
  useEffect(() => {
    if (!show || !__FINDASO_STAR_URL__) return
    try {
      localStorage.setItem(seenKey, '1')
      document.documentElement.dataset.findasoStar = '1'
    } catch {
      /* The completion action is independent of storage. */
    }
  }, [show])
  if (!show || !__FINDASO_STAR_URL__) return null
  return (
    <aside className="guide-star flex items-start gap-3 border-t pt-4">
      <span className="grid size-9 shrink-0 place-items-center rounded-xl bg-amber-50 ring-1 ring-amber-200/70">
        <Star aria-hidden className="size-5 fill-amber-300 text-amber-600" />
      </span>
      <div>
        <h3 className="text-sm font-bold">{t('FindASO işinize yaradı mı?')}</h3>
        <p className="mt-1 leading-relaxed text-slate-600">
          {t(
            'GitHub’da vereceğiniz bir yıldız, diğer geliştiricilerin FindASO’yu keşfetmesine yardımcı olur. Teşekkürler!',
          )}
        </p>
        {__FINDASO_STAR_URL__ && (
          <Button asChild size="sm" variant="outline" className="mt-2">
            <a href={__FINDASO_STAR_URL__} target="_blank" rel="noopener noreferrer">
              {t('GitHub’da yıldız ver')}
              <ArrowUpRight aria-hidden />
            </a>
          </Button>
        )}
      </div>
    </aside>
  )
}

export function GitHubStar() {
  const { t } = useI18n()
  const [open, setOpen] = useState(false)

  useEffect(() => {
    if (!__FINDASO_STAR_URL__) return
    let mounted = true
    // Only ask once, even if the user leaves the result without responding.
    function invite() {
      if (!mounted || document.hidden) return
      // Give an open guide or dialog priority. Wait another full interval.
      if (document.querySelector(overlays)) return schedule()
      try {
        if (localStorage.getItem(seenKey)) return
        localStorage.setItem(seenKey, '1')
      } catch {
        // Without persistence the invitation could repeat on every visit.
        return
      }
      document.documentElement.dataset.findasoStar = '1'
      setOpen(true)
      document.removeEventListener('visibilitychange', schedule)
    }
    async function check() {
      try {
        // Skip the invitation when windows cannot coordinate a single display.
        await navigator.locks?.request(seenKey, invite)
      } catch {
        // A browser may deny storage coordination in a restricted profile.
      }
    }
    let timer: number | undefined
    function schedule() {
      clearTimeout(timer)
      if (!document.hidden) timer = window.setTimeout(check, 12_000)
    }
    schedule()
    document.addEventListener('visibilitychange', schedule)
    return () => {
      mounted = false
      clearTimeout(timer)
      document.removeEventListener('visibilitychange', schedule)
    }
  }, [])

  useEffect(() => {
    if (!open) return
    function escape(event: KeyboardEvent) {
      if (event.key === 'Escape' && !event.defaultPrevented && !document.querySelector(overlays))
        setOpen(false)
    }
    window.addEventListener('keydown', escape)
    return () => window.removeEventListener('keydown', escape)
  }, [open])

  if (!open) return null
  return (
    <aside
      aria-labelledby="github-star-title"
      aria-live="polite"
      className="github-star fixed right-3 bottom-3 z-40 w-[min(23rem,calc(100vw-1.5rem))] max-h-[85dvh] overflow-auto rounded-2xl border bg-white p-4 sm:p-5 shadow-xl shadow-slate-900/10 sm:right-6 sm:bottom-6"
    >
      <div className="flex items-center gap-3">
        <span className="grid size-9 shrink-0 place-items-center rounded-xl bg-amber-50 ring-1 ring-amber-200/70">
          <Star aria-hidden className="size-5 fill-amber-300 text-amber-600" />
        </span>
        <h2 id="github-star-title" className="flex-1">
          {t('FindASO işinize yaradı mı?')}
        </h2>
        <Button variant="ghost" size="icon-sm" aria-label={t('Kapat')} onClick={() => setOpen(false)}>
          <X aria-hidden />
        </Button>
      </div>
      <p className="my-4 text-sm leading-relaxed text-slate-600">
        {t(
          'GitHub’da vereceğiniz bir yıldız, diğer geliştiricilerin FindASO’yu keşfetmesine yardımcı olur. Teşekkürler!',
        )}
      </p>
      <div className="flex flex-wrap items-center justify-end gap-2 max-[400px]:flex-col-reverse max-[400px]:items-stretch">
        <Button variant="ghost" size="sm" onClick={() => setOpen(false)}>
          {t('Hayır, teşekkürler')}
        </Button>
        <Button asChild size="sm">
          <a
            href={__FINDASO_STAR_URL__}
            target="_blank"
            rel="noopener noreferrer"
            onClick={() => setOpen(false)}
          >
            {t('GitHub’da yıldız ver')}
            <ArrowUpRight aria-hidden />
          </a>
        </Button>
      </div>
    </aside>
  )
}
