import { useState } from 'react'
import { ListFilter, X } from 'lucide-react'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { useI18n } from './i18n'
import { AppPicker, Modal, usePanel } from './shared'

export type FilterField = {
  key: string
  label: string
  param?: string
  min?: number
  max?: number
  nullable?: boolean
  text?: boolean
  app?: boolean
}

export function useKeywordFields(withApp = false): FilterField[] {
  const { t } = useI18n()
  return [
    ...(withApp ? [{ key: 'track_id', label: t('Uygulama'), app: true }] : []),
    { key: 'position', param: 'rank', label: t('Sıra'), min: 1, max: 200, nullable: true },
    { key: 'popularity_score', param: 'popularity', label: t('Popülerlik'), max: 100, nullable: true },
    { key: 'difficulty_score', param: 'difficulty', label: t('Zorluk'), max: 100, nullable: true },
  ]
}

type Rule = { min?: string; max?: string; unknown?: boolean; text?: string }
export type FilterRules = Record<string, Rule>
export type FilterState = [FilterRules, (next: FilterRules) => void]

function active(rule?: Rule) {
  return !!(rule?.min || rule?.max || rule?.unknown || rule?.text?.trim())
}

export function useTableFilters(
  fields: readonly FilterField[],
  resetPage?: () => void,
  hint?: string,
  state?: FilterState,
) {
  const { t, locale } = useI18n()
  const { overview } = usePanel()
  const local = useState<FilterRules>({})
  const [values, setValues] = state ?? local
  // The dialog edits a draft. A multi-field change sends just one request.
  const [draft, edit] = useState<FilterRules>()
  const applied = fields.filter((f) => active(values[f.key]))
  const params = new URLSearchParams()
  for (const { key, param = key, app } of applied) {
    const rule = values[key]
    if (app) params.set(param, rule.text!)
    else if (rule.unknown) params.set('unknown_' + param, 'true')
    else {
      if (rule.min) params.set('min_' + param, rule.min)
      if (rule.max) params.set('max_' + param, rule.max)
    }
  }
  function matches(item: object) {
    return applied.every(({ key, text, app }) => {
      const value = (item as Record<string, unknown>)[key]
      const rule = values[key]
      if (app) return String(value) === rule.text
      if (text)
        return String(value ?? '')
          .toLocaleLowerCase(locale)
          .includes(rule.text!.trim().toLocaleLowerCase(locale))
      if (value == null || value === '') return !!rule.unknown
      if (rule.unknown) return false
      return (
        (!rule.min || Number(value) >= Number(rule.min)) && (!rule.max || Number(value) <= Number(rule.max))
      )
    })
  }
  function commit(next: FilterRules) {
    setValues(
      Object.fromEntries(
        Object.entries(next).map(([key, rule]) => [
          key,
          {
            ...rule,
            min: rule.min && String(Number(rule.min)),
            max: rule.max && String(Number(rule.max)),
          },
        ]),
      ),
    )
    resetPage?.()
    edit(undefined)
  }
  function summary(field: FilterField) {
    const { min, max, unknown, text } = values[field.key]
    if (field.app) {
      const selected = overview?.apps.find((item) => item.track_id === text)
      return field.label + ' ' + (selected?.name || text)
    }
    const detail = unknown
      ? t('Değer yok')
      : text?.trim() || (min && max ? min + '–' + max : min ? '≥ ' + min : '≤ ' + max)
    return field.label + ' ' + detail
  }
  const invalid =
    draft &&
    fields.find(({ key }) => {
      const r = draft[key]
      return r?.min && r.max && Number(r.min) > Number(r.max)
    })
  const control = (
    <div className="flex min-w-0 max-w-full flex-wrap items-center gap-2">
      <Button size="sm" variant="outline" type="button" aria-haspopup="dialog" onClick={() => edit(values)}>
        <ListFilter />
        {t('Filtreler')}
      </Button>
      {applied.map((field) => {
        const label = summary(field)
        return (
          <button
            type="button"
            key={field.key}
            className="inline-flex min-w-0 max-w-full items-center gap-1 rounded-full bg-accent px-2.5 py-1 text-xs font-medium text-accent-foreground hover:bg-indigo-100"
            aria-label={t('{filter} filtresini kaldır', { filter: label })}
            title={label}
            onClick={() => {
              const next = { ...values }
              delete next[field.key]
              commit(next)
            }}
          >
            <span className="truncate">{label}</span>
            <X size={13} className="shrink-0" />
          </button>
        )
      })}
      {applied.length > 1 && (
        <button type="button" className="link text-xs" onClick={() => commit({})}>
          {t('Filtreleri temizle')}
        </button>
      )}
      {draft && (
        <Modal open title={t('Filtreler')} onClose={() => edit(undefined)}>
          <form
            onSubmit={(e) => {
              e.preventDefault()
              if (!invalid) commit(draft)
            }}
            className="space-y-4"
          >
            {hint && <p className="subtle">{hint}</p>}
            {fields.map((field) => {
              const { key, label } = field
              const rule = draft[key] ?? {}
              const update = (change: Rule) => edit({ ...draft, [key]: { ...rule, ...change } })
              return (
                <div key={key} className="space-y-2">
                  <div className="flex items-center justify-between gap-2">
                    <span className="text-sm font-semibold">{label}</span>
                    {field.nullable && (
                      <label className="check text-xs text-slate-600">
                        <input
                          type="checkbox"
                          aria-label={t('{field} değeri yok', { field: label })}
                          checked={!!rule.unknown}
                          onChange={(e) => update({ unknown: e.target.checked, min: '', max: '' })}
                        />
                        {t('Değer yok')}
                      </label>
                    )}
                  </div>
                  {field.app ? (
                    <AppPicker
                      allowAll
                      label={label}
                      value={rule.text ?? ''}
                      onChange={(text) => update({ text })}
                    />
                  ) : field.text ? (
                    <Input
                      aria-label={label}
                      value={rule.text ?? ''}
                      maxLength={120}
                      onChange={(e) => update({ text: e.target.value })}
                    />
                  ) : (
                    <div className="grid grid-cols-2 gap-3">
                      {(['min', 'max'] as const).map((side) => {
                        const low = side === 'min'
                        const bound = low ? (field.min ?? 0) : field.max
                        return (
                          <Input
                            type="number"
                            inputMode="numeric"
                            key={side}
                            step={1}
                            min={field.min ?? 0}
                            max={field.max ?? 2147483647}
                            aria-label={t(low ? '{field} alt sınırı' : '{field} üst sınırı', {
                              field: label,
                            })}
                            aria-invalid={invalid === field}
                            disabled={rule.unknown}
                            placeholder={t(low ? 'En az' : 'En çok') + (bound == null ? '' : ' · ' + bound)}
                            value={rule[side] ?? ''}
                            onChange={(e) => update({ [side]: e.target.value })}
                          />
                        )
                      })}
                    </div>
                  )}
                </div>
              )
            })}
            {invalid && (
              <p role="alert" className="text-sm text-red-600">
                {t('Alt sınır üst sınırı aşamaz.')}
              </p>
            )}
            <div className="flex items-center justify-between gap-2 border-t pt-4">
              <button type="button" className="link text-sm" onClick={() => commit({})}>
                {t('Filtreleri temizle')}
              </button>
              <Button type="submit" disabled={!!invalid}>
                {t('Uygula')}
              </Button>
            </div>
          </form>
        </Modal>
      )}
    </div>
  )
  return { control, matches, query: params.size ? '&' + params.toString() : '', active: !!applied.length }
}
