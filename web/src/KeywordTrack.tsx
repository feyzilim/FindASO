import { Pencil, Radio } from 'lucide-react'
import { Button } from '@/components/ui/button'
import { useI18n } from '@/i18n'
import { ApiError, hasMinKeywordLength, post, useAction, usePanel, type Market } from './shared'

type Props = {
  row: Market & { term: string; interval_seconds?: number }
  reload: () => void
  compact?: boolean
  disabled?: boolean
}

// The row carries the exact storefront of this search, even in an unfiltered table.
export function KeywordTrack({ row, reload, compact, disabled }: Props) {
  const { t } = useI18n()
  const { newSearch } = usePanel()
  const { act, busy } = useAction()
  const edit = (row.interval_seconds ?? 0) > 0
  const label = edit ? t('Takibi düzenle') : t('Takip et')
  const icon = edit ? <Pencil /> : <Radio />
  const { term, country, locale } = row
  if (!hasMinKeywordLength(term)) return null

  function click() {
    if (edit) {
      newSearch({ term, country, locale, track: true, onStopped: reload })
      return
    }
    act(
      async () => {
        try {
          await post('/searches', { term, country, locale, every_hours: 24, lookup: false, start_only: true })
        } catch (e) {
          // A schedule may have been added in another tab after this row was read.
          if (e instanceof ApiError && e.status === 409) reload()
          throw e
        }
        reload()
      },
      t('“{term}” için 24 saatlik takip başladı.', { term }),
    )
  }

  const props = { type: 'button' as const, disabled: busy || disabled, onClick: click, 'aria-busy': busy }
  return compact ? (
    <button {...props} className="icon-btn" title={label} aria-label={label}>
      {icon}
    </button>
  ) : (
    <Button {...props} variant="outline" size="sm">
      {icon}
      {label}
    </Button>
  )
}
