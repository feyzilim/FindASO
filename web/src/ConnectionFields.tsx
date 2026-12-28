import { useEffect, useId, useState } from 'react'
import { KeyRound, RefreshCw } from 'lucide-react'
import { useI18n } from './i18n'
import { Input } from '@/components/ui/input'
import { SearchSelect } from '@/components/ui/combobox'
import { api, AppPicker, useData, validAppId } from './shared'

export function validSession(appId: string, cookie: string) {
  return validAppId(appId) && cookie.includes('=') && cookie.length <= 30000
}

export function saveSession(appId: string, cookie: string) {
  if (!validSession(appId, cookie))
    throw Error('Uygulama kimliğini ve Cookie başlığının değerini kontrol edin.')
  // A copied Cookie header may wrap between complete name=value pairs.
  const header = cookie.trim().replace(/;[ \t]*\n[ \t]*(?=[^\s;:=]+=)/g, '; ')
  return api('/ads/session', {
    method: 'POST',
    body: `{"app_id":${appId},"cookie":${JSON.stringify(header)}}`,
  })
}

export function AdsFields({
  appId,
  setApp,
  setCookie,
  busy,
}: {
  appId: string
  setApp: (id: string) => void
  setCookie: React.Dispatch<React.SetStateAction<string>>
  busy: boolean
}) {
  const { t } = useI18n()
  const [maskedInput, setMaskedInput] = useState(false)
  // If a status refresh removes the field, discard the draft along with its DOM input.
  useEffect(() => () => setCookie(''), [setCookie])

  function rejectMask(field: HTMLTextAreaElement) {
    field.value = ''
    setCookie('')
    setMaskedInput(true)
  }

  function editCookie(event: React.FormEvent<HTMLTextAreaElement>) {
    const field = event.currentTarget
    if (event.nativeEvent instanceof InputEvent && event.nativeEvent.data?.includes('•'))
      return rejectMask(field)
    setMaskedInput(false)
    // A textarea has no password type. Keep only mask characters in its accessible value.
    // The header is ASCII, so the bullets before and after an edit mark unchanged text.
    const { value, selectionStart: caret } = field
    const start = value.slice(0, caret).lastIndexOf('•') + 1
    const inserted = value.slice(start, caret)
    const trailing = value.length - caret
    setCookie((old) => old.slice(0, start) + inserted + old.slice(old.length - trailing))
    field.value = value.replace(/[^\n]/g, '•')
    field.setSelectionRange(caret, caret)
  }

  return (
    <div className="grid min-w-0 grid-cols-1 gap-3">
      <div className="min-w-0">
        <span className="block mb-1">{t('Apple uygulama kimliği')}</span>
        <AppPicker label={t('Apple uygulama kimliği')} allowId value={appId} onChange={setApp} />
      </div>
      <label className="block min-w-0">
        {t('Cookie başlığının değeri')}
        <textarea
          rows={4}
          wrap="soft"
          autoComplete="off"
          autoCapitalize="off"
          autoCorrect="off"
          spellCheck={false}
          className="mt-1 block w-full resize-y rounded-lg border border-input bg-white px-3 py-2 text-[13px] leading-5 font-medium shadow-xs outline-none placeholder:text-muted-foreground focus-visible:border-ring focus-visible:ring-[3px] focus-visible:ring-ring/50 disabled:opacity-50 [-webkit-text-security:disc]"
          disabled={busy}
          onCopy={(e) => e.preventDefault()}
          onCut={(e) => e.preventDefault()}
          onDragStart={(e) => e.preventDefault()}
          onDrop={(e) => e.preventDefault()}
          onPaste={(e) => {
            if (e.clipboardData.getData('text/plain').includes('•')) {
              e.preventDefault()
              rejectMask(e.currentTarget)
            }
          }}
          onInput={editCookie}
          aria-invalid={maskedInput}
          placeholder="••••••••••••"
        />
      </label>
      {maskedInput && (
        <p role="alert" className="text-sm text-destructive">
          {t('Çerez gizlenmiş. Apple Ads’ten Cookie başlığının tam değerini kopyalayıp yapıştırın.')}
        </p>
      )}
    </div>
  )
}

export function ApiKeyField({
  setKey,
  configured,
  disabled,
}: {
  setKey: (key: string) => void
  configured: boolean
  disabled: boolean
}) {
  const { t } = useI18n()
  useEffect(() => () => setKey(''), [setKey])
  return (
    <label className="block">
      <span className="flex items-center gap-2">
        <KeyRound className="size-4" />
        {t('API anahtarı')}
      </span>
      <Input
        className="mt-2"
        autoComplete="new-password"
        spellCheck={false}
        autoCapitalize="off"
        type="password"
        required={!configured}
        disabled={disabled}
        onChange={(e) => setKey(e.target.value)}
        placeholder={configured ? t('Değiştirmek için yeni anahtar girin') : 'sk-or-…'}
      />
    </label>
  )
}

type Model = { id: string; name: string; input_usd_per_million: number; output_usd_per_million: number }
function Rates({ model }: { model: Model }) {
  const { t, prices } = useI18n()

  return (
    <span className="grid w-[8.25rem] shrink-0 grid-cols-2 gap-1 text-right text-[11px] font-medium tabular-nums text-slate-600 sm:w-44 sm:gap-2 sm:text-xs">
      {[model.input_usd_per_million, model.output_usd_per_million].map((v, i) => (
        <span key={i}>
          <span className="sr-only">{i ? t('Çıkış') : t('Giriş')} </span>
          {Number.isFinite(v) ? '$' + prices.format(v) : '—'}
        </span>
      ))}
    </span>
  )
}

export function ModelField({
  model,
  setSelection,
  busy,
}: {
  model: string
  setSelection: (value: string) => void
  busy: boolean
}) {
  const { t } = useI18n()
  const id = useId()
  const [custom, setCustom] = useState(false)
  const models = useData<Model[]>('/settings/openrouter/models')
  const options = models.data ?? []
  const manual = custom || !!models.error
  const known = options.some((m) => m.id === model)
  return (
    <div>
      <div className="toolbar justify-between mb-2">
        <label htmlFor={id}>{t('Keşif modeli')}</label>
        <button
          type="button"
          className="link inline-flex items-center gap-1"
          onClick={models.reload}
          disabled={busy || models.loading}
        >
          <RefreshCw className="size-3.5" />
          {t('Listeyi yenile')}
        </button>
      </div>
      {manual ? (
        <Input
          id={id}
          value={model}
          onChange={(e) => {
            setCustom(true)
            setSelection(e.target.value)
          }}
          placeholder={t('sağlayıcı/model')}
          required
          disabled={busy}
        />
      ) : (
        <div className="space-y-1.5">
          <div className="flex items-center justify-between pl-1 pr-9 text-[11px] font-semibold text-slate-500">
            <span>{t('USD / 1 milyon token')}</span>
            <span className="grid w-[8.25rem] grid-cols-2 gap-1 text-right sm:w-44 sm:gap-2">
              <span>{t('Giriş')}</span>
              <span>{t('Çıkış')}</span>
            </span>
          </div>
          <SearchSelect
            full
            label={t('Keşif modeli')}
            id={id}
            value={model}
            disabled={busy || models.loading}
            onChange={setSelection}
            placeholder={models.loading ? t('Modeller yükleniyor…') : t('Model seçin')}
            searchHint={t('Model veya sağlayıcı ara')}
            header={
              <div className="flex justify-between bg-slate-50 py-2 pl-4 pr-[38px] text-[11px] font-semibold text-slate-500">
                <span>{t('1 milyon token')}</span>
                <span className="grid w-[8.25rem] grid-cols-2 gap-1 text-right sm:w-44 sm:gap-2">
                  <span>{t('Giriş ($)')}</span>
                  <span>{t('Çıkış ($)')}</span>
                </span>
              </div>
            }
            options={options.map((m) => ({
              value: m.id,
              label: m.name || m.id,
              detail: m.id,
              trailing: <Rates model={m} />,
            }))}
          />
          {model && !models.loading && !known && (
            <p className="subtle">
              {t('Bu model güncel listede yok. Kaydedilen seçimi değiştirmedik. Fiyat bilgisi alınamadı.')}
            </p>
          )}
        </div>
      )}
      <div className="mt-2 flex flex-wrap items-center justify-between gap-2">
        <span className="subtle">
          {models.error ||
            (manual
              ? t('Yapılandırılmış çıktı destekleyen bir model girin.')
              : t('Her seriden tek sürüm gösterilir. Giriş fiyatına göre sıralanır.'))}
        </span>
        {!models.error && (
          <button type="button" className="link" onClick={() => setCustom(!custom)}>
            {manual ? t('Listeden seç') : t('Model kimliğini gir')}
          </button>
        )}
      </div>
    </div>
  )
}
