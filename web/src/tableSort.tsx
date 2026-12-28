import { useState } from 'react'
import { ArrowDown, ArrowUp, ChevronsUpDown } from 'lucide-react'
import { useI18n } from '@/i18n'

// Natural order keeps version components and int64 Apple IDs as strings.
const natural = new Intl.Collator('en', { numeric: true })

export function useTableSort<T = Record<string, unknown>>(firstPage?: () => void) {
  type Field = keyof T & string
  const { t } = useI18n()
  const [sort, set] = useState<{ field: Field; desc: boolean }>()

  function header(field: Field, label: string, hint?: string) {
    const active = sort?.field === field
    const desc = active && sort.desc
    const Icon = active ? (desc ? ArrowDown : ArrowUp) : ChevronsUpDown
    return (
      <th
        key={field}
        scope="col"
        className={hint ? 'text-right' : undefined}
        aria-sort={active ? (desc ? 'descending' : 'ascending') : undefined}
      >
        <button
          type="button"
          className="sort-header"
          title={[hint, desc ? t('Artan sırala') : t('Azalan sırala')].filter(Boolean).join(' · ')}
          onClick={() => {
            firstPage?.()
            set({ field, desc: !desc })
          }}
        >
          {label}
          <Icon size={14} aria-hidden />
        </button>
      </th>
    )
  }

  function rows<R extends T>(items: R[]) {
    if (!sort) return items
    const { field, desc } = sort
    const date = field.endsWith('_at')
    function value(item: R) {
      const raw = item[field]
      if (raw == null || raw === '') return null
      if (date) {
        const time = Date.parse(String(raw))
        return Number.isFinite(time) ? time : null
      }
      return raw
    }
    // Sort before slicing pages. Keep unknown values last in both directions.
    return [...items].sort((a, b) => {
      const left = value(a),
        right = value(b)
      if (left == null || right == null) return Number(left == null) - Number(right == null)
      const cmp =
        typeof left === 'number' && typeof right === 'number'
          ? left - right
          : natural.compare(String(left), String(right))
      return desc ? -cmp : cmp
    })
  }

  const query = sort ? '&sort=' + (sort.desc ? '-' : '') + sort.field : ''
  return { header, rows, query }
}
