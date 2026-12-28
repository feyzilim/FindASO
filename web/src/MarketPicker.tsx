import { useEffect, useId, useLayoutEffect, useMemo, useRef, useState, type KeyboardEvent } from 'react'
import { Popover } from 'radix-ui'
import { Check, ChevronRight, ChevronsUpDown, Globe2, Search } from 'lucide-react'
import { fold } from '@/components/ui/combobox'
import { useI18n } from '@/i18n'
import { Flag, usePanel, type Market } from './shared'

type Props = {
  market: Market
  set: (market: Market) => void
  filter?: boolean
  allowAll?: boolean
  discoveryTarget?: boolean
  commitOnClose?: boolean
}

export function MarketPicker({
  market: value,
  set,
  filter = false,
  allowAll = filter,
  discoveryTarget = false,
  commitOnClose,
}: Props) {
  // Country clicks can be followed by a language click. Only commit the final
  // choice for callers that start a network job on selection.
  const [draft, setDraft] = useState<Market>()
  const market = draft ?? value
  const { t, languages, countryName, locale } = useI18n()
  const { locales } = usePanel()
  const [open, setOpen] = useState(false)
  const [query, search] = useState('')
  const [preview, show] = useState<string | undefined>(market.country)
  const trigger = useRef<HTMLButtonElement>(null)
  const input = useRef<HTMLInputElement>(null)
  const countries = useRef<HTMLDivElement>(null)
  const choices = useRef<HTMLDivElement>(null)
  const hover = useRef<number>(undefined)
  const summaryId = useId()
  const label = discoveryTarget ? t('Keşif hedefi') : filter ? t('Ülke ve dil filtresi') : t('Ülke ve dil')
  const region = (code: string) => (code ? countryName(code) : t('Tüm ülkeler'))
  function language(code: string) {
    if (!code) return t('Tüm diller')
    // A URL filter can contain a malformed language tag. Keep it visible and removable.
    try {
      return languages.of(code) || code
    } catch {
      return code
    }
  }
  const flag = (code: string) =>
    /^[A-Z]{2}$/.test(code) ? <Flag code={code} /> : <Globe2 className="size-4 shrink-0" />
  const rows = useMemo(() => {
    if (!open) return []
    const list = locales.map((sf) => ({
      code: sf.country,
      name: countryName(sf.country),
      alias: sf.name,
      primary: sf.default_locale,
      languages: [sf.default_locale, ...sf.additional_locales],
    }))
    if (discoveryTarget) {
      // A discovery target is either global or a complete storefront pair.
      list.unshift({ code: '', name: t('Tüm ülkeler ve diller'), alias: '', primary: '', languages: [''] })
    } else if (allowAll) {
      const codes = [...new Set(list.flatMap((s) => s.languages))]
      list.unshift({
        code: '',
        name: t('Tüm ülkeler'),
        alias: '',
        primary: '',
        languages: ['', ...codes.sort((a, b) => language(a).localeCompare(language(b), locale))],
      })
    }
    return list.map((s) => ({
      ...s,
      key: fold([s.name, s.alias, s.code, ...s.languages, ...s.languages.map(language)].join(' ')),
    }))
  }, [open, locales, languages, countryName, locale, t, allowAll, discoveryTarget])
  const tokens = fold(query).trim().split(/\s+/)
  const matches = rows.filter((s) => tokens.every((token) => s.key.includes(token)))
  const needle = tokens.join(' ')
  const exact = matches.findIndex((s) => s.code && s.code.toLowerCase() === tokens[0])
  if (exact > 0) matches.unshift(...matches.splice(exact, 1))
  const active = matches.find((s) => s.code === preview) ?? matches[0]
  const options = active ? [...active.languages, ...(allowAll && active.code ? [''] : [])] : []
  // An exact country code accepts its primary language. A combined query such as
  // "TR tr" or a language-only filter such as "en-GB" can select the language directly.
  const languageQuery = exact >= 0 ? tokens.slice(1).join(' ') : needle
  const typed =
    languageQuery &&
    options.find(
      (code) => code && (code.toLowerCase() === languageQuery || fold(language(code)) === languageQuery),
    )
  const selected = active?.code === market.country && options.includes(market.locale)
  const current = (preview === undefined && typed) || (selected ? market.locale : active?.primary)
  // The code beside the label already identifies the regional variant.
  const shortLanguage = market.locale.startsWith('zh-') ? market.locale : market.locale.split('-')[0]
  const summary =
    !market.country && !market.locale
      ? t('Tüm ülkeler ve diller')
      : region(market.country) + ' · ' + language(shortLanguage)

  function cancelHover() {
    window.clearTimeout(hover.current)
  }
  useEffect(() => cancelHover, [])
  useLayoutEffect(() => {
    if (!open) return
    countries.current?.querySelector('[data-active]')?.scrollIntoView({ block: 'nearest' })
  }, [open, query])
  useLayoutEffect(() => {
    choices.current?.querySelector('[aria-selected=true]')?.scrollIntoView({ block: 'nearest' })
  }, [open, active?.code, current])

  function select(country: string, locale: string, close = true) {
    cancelHover()
    if (commitOnClose && !close) {
      setDraft({ country, locale })
      return
    }
    setDraft(undefined)
    if (value.country !== country || value.locale !== locale) set({ country, locale })
    if (close) setOpen(false)
  }
  function keyboard(e: KeyboardEvent) {
    if (e.nativeEvent.isComposing) return
    cancelHover()
    const inLanguages = choices.current?.contains(e.target as Node)
    const typing = e.target === input.current
    const pane = inLanguages ? choices : countries
    const buttons = Array.from(pane.current?.querySelectorAll('button') ?? [])
    const i = buttons.indexOf(e.target as HTMLButtonElement)
    const focus = (target?: HTMLElement | null) => {
      e.preventDefault()
      cancelHover()
      target?.focus()
    }
    switch (e.key) {
      case 'ArrowDown':
        return focus(
          typing ? countries.current?.querySelector('[data-active]') : buttons[(i + 1) % buttons.length],
        )
      case 'ArrowUp':
        return focus(i <= 0 && !typing ? input.current : buttons[typing ? buttons.length - 1 : i - 1])
      case 'ArrowRight':
        if (!inLanguages && (!typing || input.current?.selectionStart === query.length))
          focus(
            choices.current?.querySelector('[aria-selected=true]') ??
              choices.current?.querySelector('button'),
          )
        break
      case 'ArrowLeft':
        if (inLanguages) focus(countries.current?.querySelector('[data-active]'))
        break
      case 'Enter':
        if (typing) {
          e.preventDefault()
          if (!active) return
          if (allowAll && !active.code && needle && !typed) {
            // A partial language match must not reset the filter.
            choices.current
              ?.querySelector<HTMLButtonElement>('button[data-locale]:not([data-locale=""])')
              ?.focus()
          } else {
            select(active.code, typed || (!needle && selected ? market.locale : active.primary))
          }
        }
        break
    }
  }

  return (
    <div className={filter ? 'min-w-0 max-w-full' : 'min-w-0 w-full'}>
      {!filter && <div className="mb-[7px] text-[13px] font-semibold">{label}</div>}
      <Popover.Root
        open={open}
        onOpenChange={(next) => {
          cancelHover()
          if (!next && draft) select(draft.country, draft.locale)
          search('')
          show(market.country)
          setOpen(next)
        }}
      >
        <Popover.Trigger
          type="button"
          ref={trigger}
          aria-label={label}
          aria-describedby={summaryId}
          title={summary}
          data-slot="market-trigger"
          data-country={market.country}
          data-locale={market.locale}
          className={
            'flex h-[37px] w-full items-center gap-2 rounded-lg border border-input bg-white px-3 text-left text-[13px] font-medium text-slate-800 shadow-xs hover:border-slate-400 data-[state=open]:border-primary data-[state=open]:ring-2 data-[state=open]:ring-blue-100 ' +
            (filter ? 'max-w-80' : '')
          }
        >
          {flag(market.country)}
          <span id={summaryId} className="min-w-0 flex-1 truncate">
            {summary}
          </span>
          {market.locale && <span className="text-xs text-slate-500">{market.locale}</span>}
          <ChevronsUpDown className="size-4 shrink-0 text-slate-500" />
        </Popover.Trigger>
        <Popover.Portal container={trigger.current?.closest<HTMLElement>('[role=dialog]') ?? undefined}>
          <Popover.Content
            aria-label={label}
            sideOffset={5}
            align="start"
            collisionPadding={10}
            className="z-[80] flex max-h-[min(24rem,var(--radix-popover-content-available-height))] w-[min(34rem,calc(100vw-20px))] flex-col overflow-hidden rounded-xl border border-slate-200 bg-white text-[13px] text-slate-800 shadow-xl shadow-slate-900/15 outline-none"
            onKeyDown={keyboard}
            onEscapeKeyDown={(e) => e.stopPropagation()}
            onOpenAutoFocus={(e) => {
              e.preventDefault()
              input.current?.focus({ preventScroll: true })
              countries.current?.querySelector('[data-active]')?.scrollIntoView({ block: 'nearest' })
            }}
          >
            <div className="flex shrink-0 items-center gap-2 border-b border-slate-100 px-3">
              <Search className="size-4 shrink-0 text-slate-400" />
              <input
                ref={input}
                aria-label={t('Ülke, dil veya kod ara')}
                placeholder={t('Ülke, dil veya kod ara')}
                className="h-10 min-w-0 flex-1 bg-transparent outline-none"
                value={query}
                onChange={(e) => {
                  cancelHover()
                  search(e.target.value)
                  show(e.target.value.trim() ? undefined : market.country)
                  if (countries.current) countries.current.scrollTop = 0
                }}
              />
            </div>
            {!active ? (
              <p role="status" className="p-5 text-center text-slate-500">
                {t('Sonuç bulunamadı.')}
              </p>
            ) : (
              <div className="grid min-h-0 grid-cols-[minmax(0,1fr)_minmax(0,1.12fr)]">
                <div
                  role="listbox"
                  aria-label={t('Ülke')}
                  ref={countries}
                  onPointerLeave={cancelHover}
                  className="min-h-0 overflow-y-auto overscroll-contain p-1"
                >
                  {matches.map((s) => (
                    <button
                      type="button"
                      role="option"
                      key={s.code}
                      data-country={s.code}
                      data-active={active === s ? '' : undefined}
                      tabIndex={active === s ? 0 : -1}
                      aria-selected={s.code === market.country}
                      className="flex min-h-10 w-full items-center gap-1.5 rounded-lg px-1.5 py-2 text-left leading-4 outline-offset-[-2px] hover:bg-slate-50 aria-selected:font-semibold aria-selected:text-primary data-[active]:bg-blue-50 sm:px-2.5"
                      onPointerMove={(e) => {
                        if (e.pointerType !== 'mouse') return
                        cancelHover()
                        if (s !== active) hover.current = window.setTimeout(() => show(s.code), 90)
                      }}
                      onFocus={() => {
                        cancelHover()
                        show(s.code)
                      }}
                      onClick={() => {
                        show(s.code)
                        select(s.code, s.primary, !s.code || (!allowAll && s.languages.length === 1))
                      }}
                    >
                      {flag(s.code)}
                      <span className="min-w-0 flex-1 [overflow-wrap:anywhere]">{s.name}</span>
                      <span className="hidden text-xs text-slate-500 sm:block">{s.code}</span>
                      <ChevronRight className="size-3.5 shrink-0 text-slate-400" />
                    </button>
                  ))}
                </div>
                <div
                  ref={choices}
                  role="listbox"
                  aria-label={t('Dil')}
                  onPointerEnter={cancelHover}
                  className="min-h-0 overflow-y-auto overscroll-contain border-l border-slate-100 bg-slate-50/50 p-1"
                >
                  <div className="px-2 py-2 text-xs font-semibold text-slate-500 [overflow-wrap:anywhere]">
                    {active.name}
                  </div>
                  {options.map((code) => (
                    <button
                      type="button"
                      role="option"
                      key={code}
                      data-locale={code}
                      tabIndex={code === current ? 0 : -1}
                      aria-selected={current === code}
                      className="flex min-h-10 w-full items-center gap-1.5 rounded-lg px-2 py-2 text-left leading-4 outline-offset-[-2px] hover:bg-blue-50 aria-selected:bg-blue-50 aria-selected:text-primary"
                      onClick={() => select(active.code, code)}
                    >
                      <span className="min-w-0 flex-1 [overflow-wrap:anywhere]">
                        <span className="block font-medium">{language(code)}</span>
                        {code && (
                          <span className="mt-1 block text-[11px] text-slate-500">
                            {code}
                            {code === active.primary && ' · ' + t('Birincil')}
                          </span>
                        )}
                      </span>
                      {current === code && <Check className="size-4 shrink-0" />}
                    </button>
                  ))}
                </div>
              </div>
            )}
          </Popover.Content>
        </Popover.Portal>
      </Popover.Root>
    </div>
  )
}
