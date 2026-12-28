import { useI18n } from '@/i18n'
import { Combobox as Combo } from '@base-ui/react/combobox'
import { Check, ChevronsUpDown, Search } from 'lucide-react'
import { useState, type ReactNode } from 'react'
import { cn } from '@/lib/utils'

export type Choice = {
  value: string
  label: string
  detail?: string
  aliases?: string
  leading?: ReactNode
  trailing?: ReactNode
}

export function fold(s: string) {
  return s.normalize('NFKD').replace(/\p{M}/gu, '').toLowerCase().replaceAll('ı', 'i')
}

type Props = {
  label: string
  options: Choice[]
  value: string
  onChange: (next: string) => void
  id?: string
  placeholder?: string
  searchHint?: string
  disabled?: boolean
  compact?: boolean
  full?: boolean
  header?: ReactNode
  createOption?: (query: string) => Choice | undefined
}

// shadcn/ui Combobox pattern with a trigger and a separate search field.
// Keep the popup in the containing Radix dialog's focus scope when present.
export function SearchSelect({
  label,
  options,
  value,
  onChange,
  id,
  placeholder,
  searchHint,
  disabled,
  compact,
  full,
  header,
  createOption,
}: Props) {
  const { t } = useI18n()

  const [query, setQuery] = useState('')
  const [dialog, setDialog] = useState<HTMLElement | null>(null)
  const selected = options.find((o) => o.value === value)
  const tokens = fold(query).trim().split(/\s+/)
  const visible = options.filter((o) => {
    const key = fold([o.label, o.value, o.detail, o.aliases].join(' '))
    return tokens.every((token) => key.includes(token))
  })
  const manual = query.trim()
  if (manual) {
    const match = visible.findIndex((o) => fold(o.value) === fold(manual))
    if (match > 0) visible.unshift(...visible.splice(match, 1))
    if (match < 0) {
      const option = createOption?.(manual)
      if (option) visible.unshift(option)
    }
  }
  return (
    <Combo.Root<Choice>
      items={visible}
      value={selected ?? null}
      inputValue={query}
      filter={null}
      isItemEqualToValue={(a, b) => a.value === b.value}
      itemToStringLabel={(o) => o.label}
      itemToStringValue={(o) => o.value}
      onInputValueChange={setQuery}
      onValueChange={(v) => {
        if (v) onChange(v.value)
      }}
      onOpenChange={() => setQuery('')}
      disabled={disabled}
      autoHighlight
    >
      <Combo.Trigger
        type="button"
        ref={(el) => {
          if (el) setDialog(el.closest<HTMLElement>('[role=dialog]'))
        }}
        id={id}
        aria-label={label}
        data-value={value}
        data-slot="combobox-trigger"
        className={cn(
          'flex min-w-0 max-w-full items-center gap-2 rounded-lg border border-input bg-white px-3 text-left font-medium text-slate-800 shadow-xs hover:border-slate-400 data-[popup-open]:border-primary data-[popup-open]:ring-2 data-[popup-open]:ring-blue-100',
          compact ? 'h-8 text-xs' : 'h-[37px] text-[13px]',
          full ? 'w-full' : 'max-w-full sm:max-w-60',
          header && 'h-auto min-h-12 py-2',
        )}
      >
        {selected?.leading}
        <span className={cn('min-w-0 flex-1 truncate', !selected && !value && 'text-slate-500')}>
          {selected?.label || value || placeholder || t('Seçin')}
        </span>
        {selected?.trailing}
        <ChevronsUpDown className="size-4 shrink-0 text-slate-500" />
      </Combo.Trigger>
      <Combo.Portal container={dialog ?? undefined}>
        <Combo.Positioner
          sideOffset={5}
          align="start"
          collisionPadding={10}
          className="pointer-events-auto z-[80]"
        >
          <Combo.Popup
            className="flex max-h-[min(24rem,var(--available-height))] w-[max(16rem,var(--anchor-width))] max-w-[min(calc(100vw-24px),var(--available-width))] flex-col overflow-hidden rounded-xl border border-slate-200 bg-white text-sm text-slate-800 shadow-xl shadow-slate-900/15 outline-none"
            onKeyDown={(e) => {
              if (e.key === 'Escape') e.stopPropagation()
            }}
          >
            <div className="flex shrink-0 items-center gap-2 border-b border-slate-100 px-3">
              <Search className="size-4 shrink-0 text-slate-400" />
              <Combo.Input
                aria-label={t('{label} içinde ara', { label })}
                placeholder={searchHint || t('Ara…')}
                className="h-10 w-full min-w-0 bg-transparent text-[13px] outline-none placeholder:text-slate-400"
              />
            </div>
            {header}
            <Combo.Empty className="empty:hidden px-3 py-5 text-center text-xs text-slate-500">
              {t('Sonuç bulunamadı.')}
            </Combo.Empty>
            <Combo.List className="min-h-0 overflow-y-auto overscroll-contain p-1 outline-none empty:p-0">
              {(o: Choice) => (
                <Combo.Item
                  key={o.value}
                  value={o}
                  data-value={o.value}
                  className="flex cursor-pointer items-center gap-2 rounded-lg px-2.5 py-2 text-[13px] leading-5 outline-none select-none data-[selected]:font-semibold data-[selected]:text-primary data-[highlighted]:bg-blue-50"
                >
                  {o.leading}
                  <span className="min-w-0 flex-1">
                    <span className="block break-words">{o.label}</span>
                    {o.detail && (
                      <span className="block text-[11px] font-medium leading-4 text-slate-500 [overflow-wrap:anywhere]">
                        {o.detail}
                      </span>
                    )}
                  </span>
                  {o.trailing}
                  <span className="grid size-4 shrink-0 place-items-center">
                    <Combo.ItemIndicator>
                      <Check className="size-4 text-primary" />
                    </Combo.ItemIndicator>
                  </span>
                </Combo.Item>
              )}
            </Combo.List>
          </Combo.Popup>
        </Combo.Positioner>
      </Combo.Portal>
    </Combo.Root>
  )
}
