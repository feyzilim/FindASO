import { useEffect, useRef, useState } from 'react'
import { Search } from 'lucide-react'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { useI18n } from '@/i18n'
import {
  api,
  ApiError,
  hasMinKeywordLength,
  lowerKeyword,
  message,
  useData,
  validAppId,
  type Market,
} from './shared'

type Result = Market & { run_id: string | number; state: string; result_count: number | null }

// The parent keys this form by the applied country and locale. A late
// response belongs to the original search and cannot switch the target.
export function LoopSeed({
  market,
  reload,
  receipts,
}: {
  market: Market
  reload: () => void
  receipts: Map<string, string>
}) {
  const { t, errorText } = useI18n()
  const [value, setValue] = useState('')
  const [id, setID] = useState('')
  const [sending, setSending] = useState(false)
  const [failure, setFailure] = useState('')
  const request = useRef<AbortController | null>(null)
  useEffect(() => () => request.current?.abort(), [])
  const term = lowerKeyword(value.trim(), market.locale)
  const valid = hasMinKeywordLength(term)
  const {
    data,
    error,
    loading,
    reload: retry,
  } = useData<Result>(id ? '/searches/' + id : null, (run) =>
    ['queued', 'processing'].includes(run.state) ? 2500 : 0,
  )
  const waiting = sending || loading || data?.state === 'queued' || data?.state === 'processing'
  const finished = data?.state === 'done' && data.result_count != null
  const found = finished && Number(data?.result_count) > 0
  useEffect(() => {
    if (found) reload()
  }, [found, reload])

  async function submit() {
    if (!valid || waiting || found || request.current) return
    const ac = new AbortController()
    const receiptID = JSON.stringify([market.country, market.locale, term])
    request.current = ac
    setSending(true)
    setFailure('')
    setID('')
    try {
      const previous = receipts.get(receiptID)
      const key = previous ?? crypto.randomUUID()
      receipts.set(receiptID, key)
      // Resolve an ambiguous submission before retrying the same key.
      let runID: string | undefined
      if (previous) {
        const receipt = await api('/search-receipts/' + key, { signal: ac.signal })
        if (
          receipt.found === true &&
          receipt.term === term &&
          receipt.country === market.country &&
          receipt.locale === market.locale &&
          receipt.lookup === false
        )
          runID = String(receipt.run_id)
        else if (receipt.found !== false) throw Error('Sunucudan geçerli bir yanıt alınamadı.')
      }
      if (!runID) {
        const ticket = await api('/searches', {
          method: 'POST',
          signal: ac.signal,
          headers: { 'Idempotency-Key': key },
          body: JSON.stringify({ term, ...market, lookup: false, every_hours: 0 }),
        })
        runID = String(ticket?.run_id)
      }
      if (!validAppId(runID)) throw Error('Sunucudan geçerli bir yanıt alınamadı.')
      if (!ac.signal.aborted) {
        receipts.delete(receiptID)
        setID(runID)
      }
    } catch (e) {
      if (
        !ac.signal.aborted &&
        e instanceof ApiError &&
        e.status >= 400 &&
        e.status < 500 &&
        e.status !== 404
      )
        receipts.delete(receiptID)
      if (!ac.signal.aborted) setFailure(message(e))
    } finally {
      request.current = null
      if (!ac.signal.aborted) setSending(false)
    }
  }

  return (
    <form
      className="border-t px-5 py-4"
      onSubmit={(e) => {
        e.preventDefault()
        void submit()
      }}
    >
      <label htmlFor="loop-seed" className="text-sm font-semibold">
        {t('Başlangıç kelimesi')}
      </label>
      <p className="subtle mt-1">
        {t(
          'Bu pazarda henüz uygulama yok. Bir kelime arayın veya yeni veri gelmesini bekleyin. Takip açılmaz.',
        )}
      </p>
      <div className="mt-3 flex flex-wrap gap-2">
        <Input
          id="loop-seed"
          className="min-w-0 flex-1 basis-48 sm:max-w-80"
          value={value}
          disabled={waiting || found || !!error}
          onChange={(e) => {
            setValue(e.target.value)
            setID('')
            setFailure('')
          }}
        />
        {error ? (
          <Button type="button" variant="outline" onClick={retry}>
            {t('Yeniden dene')}
          </Button>
        ) : (
          <Button type="submit" disabled={!valid || waiting || found}>
            <Search />
            {failure || (data && !waiting && !finished) ? t('Yeniden dene') : t('Kelime ara')}
          </Button>
        )}
      </div>
      <div role="status" className="subtle mt-2">
        {failure
          ? errorText(failure)
          : error
            ? error
            : waiting
              ? t('Arama sonucu bekleniyor…')
              : found
                ? t('Uygulama bilgileri hazırlanıyor.')
                : finished
                  ? t('Uygulama bulunamadı. Başka bir kelime deneyin.')
                  : data
                    ? t('Arama tamamlanamadı. Yeniden deneyin.')
                    : term && !valid
                      ? t('En az iki harf veya rakam girin.')
                      : null}
      </div>
    </form>
  )
}
