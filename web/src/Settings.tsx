import { useI18n } from '@/i18n'
import { McpSetup } from './McpSetup'
import { PanelLanguage } from './PanelLanguage'
import { AdsFields, ApiKeyField, ModelField, saveSession, validSession } from './ConnectionFields'
import { lazy, Suspense, useState } from 'react'
import { BookOpen, Languages, Megaphone, Plug, RefreshCw, Sparkles } from 'lucide-react'
import { Button } from '@/components/ui/button'
import {
  Modal,
  PageTitle,
  StateBadge,
  type AdsSessionState,
  usePanel,
  go,
  params,
  api,
  post,
  useAction,
  useData,
  DataState,
} from './shared'

export type AISettings = { revision?: number; model: string; storage: boolean; configured: boolean }
const path = '/settings/openrouter'

const SystemPage = lazy(() => import('./Operations').then((m) => ({ default: m.SystemPage })))

export function SettingsPage() {
  const { t } = useI18n()
  const system = params().get('tab') === 'system'
  return (
    <>
      <PageTitle title={t('Ayarlar')} />
      <div className="tabs">
        <button aria-pressed={!system} className={!system ? 'selected' : ''} onClick={() => go('settings')}>
          {t('Genel')}
        </button>
        <button
          aria-pressed={system}
          className={system ? 'selected' : ''}
          onClick={() => go('settings', { tab: 'system' })}
        >
          {t('Sistem')}
        </button>
      </div>
      <Suspense fallback={<DataState loading />}>{system ? <SystemPage /> : <GeneralSettings />}</Suspense>
    </>
  )
}

function GeneralSettings() {
  const { t, storageFailed } = useI18n()

  const settings = useData<AISettings>(path)
  const [key, setKey] = useState('')
  const [keyVersion, resetKey] = useState(0)
  const [selection, setSelection] = useState<string | null>(null)
  const { act, busy } = useAction()
  const saved = settings.data
  const model = selection ?? saved?.model ?? ''
  function save() {
    act(async () => {
      await post(path, { model: model.trim(), ...(key.trim() ? { api_key: key.trim() } : {}) })
      setKey('')
      resetKey((n) => n + 1)
      settings.reload()
    }, t('OpenRouter ayarları kaydedildi.'))
  }
  function clear() {
    if (!confirm(t('OpenRouter anahtarı silinsin mi? Günlük planlar yerel keşifle devam eder.'))) return
    act(async () => {
      await api(path, { method: 'DELETE' })
      setKey('')
      resetKey((n) => n + 1)
      setSelection('')
      settings.reload()
    }, t('OpenRouter bağlantısı kaldırıldı.'))
  }
  return (
    <>
      <section className="card max-w-3xl p-5 sm:p-6 mb-5">
        <div className="flex flex-col gap-4 sm:flex-row sm:items-center sm:justify-between">
          <div>
            <h2 className="flex items-center gap-2 text-base font-bold">
              <Languages className="size-5 text-primary" />
              {t('Panel dili')}
            </h2>
            <p className="subtle mt-2 max-w-md">
              {t('Bu tarayıcıda saklanır. App Store aramalarının ülke ve dil seçimleri değişmez.')}
            </p>
          </div>
          <div className="sm:w-48 shrink-0">
            <PanelLanguage />
          </div>
        </div>
        {storageFailed && (
          <p role="alert" className="text-sm mt-2 text-red-700">
            {t('Dil tercihi bu tarayıcıda saklanamadı.')}
          </p>
        )}
      </section>
      <section className="card max-w-3xl p-5 sm:p-6 mb-5 flex flex-wrap items-center justify-between gap-4">
        <div>
          <h2 className="flex items-center gap-2 text-base font-bold">
            <BookOpen className="size-5 text-primary" />
            {t('Başlangıç rehberi')}
          </h2>
          <p className="subtle mt-2 max-w-md">{t('Uygulamanızı ekleyin, bir pazar seçin ve ilk kelimelerinizi keşfedin.')}</p>
        </div>
        <Button variant="outline" onClick={() => go('overview', { guide: 1 })}>{t('Rehberi aç')}</Button>
      </section>
      <section className="card max-w-3xl p-5 sm:p-6 mb-5 flex flex-wrap items-center justify-between gap-4">
        <div>
          <h2 className="flex items-center gap-2 text-base font-bold">
            <Plug className="size-5 text-primary" />
            {t('MCP bağlantısı')}
          </h2>
          <p className="subtle mt-2 max-w-md">
            {t('Claude veya Codex ile uygulamalarınızın sıralamasını sorun, takiplerinizi yönetin.')}
          </p>
        </div>
        <McpSetup />
      </section>
      <AdsSession />
      <section className="card max-w-3xl p-5 sm:p-6">
        <div className="toolbar justify-between">
          <h2 className="flex items-center gap-2 text-base font-bold">
            <Sparkles className="size-5 text-primary" />
            OpenRouter
          </h2>
          <span className="subtle">{saved?.configured ? t('Anahtar kayıtlı') : t('Bağlantı kurulmadı')}</span>
        </div>
        <DataState loading={settings.loading} error={settings.error} />
        {saved && (
          <form
            className="mt-5 space-y-5"
            onSubmit={(e) => {
              e.preventDefault()
              save()
            }}
          >
            <ApiKeyField
              key={keyVersion}
              setKey={setKey}
              configured={saved.configured}
              disabled={busy || !saved.storage}
            />
            <p className="subtle">
              {saved.storage
                ? t('Anahtar şifreli saklanır ve kaydedildikten sonra gösterilmez.')
                : t('Bu kurulumda anahtar saklama kapalı.')}
            </p>
            <ModelField model={model} setSelection={setSelection} busy={busy} />
            <p className="subtle rounded-lg bg-slate-50 p-4 leading-relaxed">
              {t(
                'AI desteğini Kelime keşfi sayfasında her plan için ayrıca açabilirsiniz. Seçilen uygulamanın mağaza metni, ülke, dil ve tüm ülkelerdeki bilinen kelimeleri OpenRouter üzerinden modele gönderilir. Model kullanımı ücretli olabilir. Ayarları kaydetmek öneri üretmez.',
              )}
            </p>
            <div className="toolbar justify-end">
              {saved.configured && (
                <Button type="button" variant="outline" disabled={busy} onClick={clear}>
                  {t('Anahtarı sil')}
                </Button>
              )}
              <Button
                type="submit"
                disabled={!saved.storage || busy || !model.trim() || (!saved.configured && !key.trim())}
              >
                {t('Ayarları kaydet')}
              </Button>
            </div>
          </form>
        )}
      </section>
    </>
  )
}

function SessionMeasurements({ data }: { data: AdsSessionState }) {
  const { t, date, fmt } = useI18n()
  const { act, busy } = useAction()
  const target = data.measurement_minutes
  const measured = data.history?.filter(
    (row) =>
      row.measurement_minutes &&
      data.measurement_started_at &&
      Date.parse(row.started_at) >= Date.parse(data.measurement_started_at),
  )
  const latest = measured?.[0]
  const elapsed = (seconds: number | null) =>
    seconds == null ? '—' : t('{min} dk {sec} sn', { min: Math.floor(seconds / 60), sec: seconds % 60 })
  return (
    <div className="space-y-3 border-y py-3 text-sm">
      <dl className="grid grid-cols-2 gap-3 tabular-nums sm:grid-cols-3">
        <div>
          <dt className="subtle">{t('Oturum yaşı')}</dt>
          <dd className="font-semibold">{elapsed(data.age_seconds)}</dd>
        </div>
        <div>
          <dt className="subtle">{t('Ardışık hata')}</dt>
          <dd className="font-semibold">{fmt(data.failures)}</dd>
        </div>
        <div className="col-span-2 sm:col-span-1">
          <dt className="subtle">{t('Son başarılı')}</dt>
          <dd className="font-semibold">{date(data.checked_at)}</dd>
        </div>
      </dl>
      {data.health === 'suspected' && (
        <p role="alert" className="rounded-md bg-amber-50 p-3 text-amber-900">
          {t(
            'Apple Ads art arda {count} kez 503 döndürdü. Oturumun süresi dolmuş olabilir. Otomatik denemeler sürüyor.',
            { count: data.html_503s },
          )}
        </p>
      )}
      <div className="flex flex-wrap items-center justify-between gap-2">
        <strong>{t('Boşta kalma testi')}</strong>
        {data.state === 'active' && (
          <Button
            size="sm"
            variant="outline"
            disabled={busy}
            onClick={() => act(() => post('/ads/session/measurement', { enabled: !target }))}
          >
            {target ? t('Testi durdur') : t('Testi başlat')}
          </Button>
        )}
      </div>
      <p className="subtle">
        {t(
          'Test sırasında 10 dakikalık yenilemenin yerine sırasıyla 10, 15, 20, 30 ve 60 dakikalık aralar uygulanır. Yeni işler önceliklidir. İlk başarısız ölçümde test biter.',
        )}
      </p>
      {target > 0 ? (
        <p role="status" className="font-medium text-primary">
          {data.checked_at && !data.last_error
            ? t('Sıradaki ölçüm son başarılı sorgudan {minutes} dakika sonra.', { minutes: target })
            : t('Test için başarılı bir sorgu bekleniyor.')}
        </p>
      ) : (
        latest && (
          <p role="status">
            {latest.http_status !== 200 || !latest.row_count
              ? t('Son ölçüm başarısız oldu. HTTP {code}', { code: latest.http_status || '—' })
              : latest.measurement_minutes === 60
                ? t('Beş ölçüm de başarılı oldu.')
                : t('Test durduruldu.')}
          </p>
        )
      )}
      {!!data.history?.length && (
        <details open={!!target || !!latest || data.health === 'suspected'}>
          <summary className="cursor-pointer font-medium">{t('İstek geçmişi')}</summary>
          <div className="mt-2 overflow-x-auto">
            <table className="w-full whitespace-nowrap text-left text-xs tabular-nums">
              <thead>
                <tr>
                  <th>{t('Sorgu zamanı')}</th>
                  <th>{t('Hedef süre')}</th>
                  <th>{t('Son başarıdan sonra')}</th>
                  <th>HTTP</th>
                  <th>{t('Yanıt / istek')}</th>
                </tr>
              </thead>
              <tbody>
                {data.history.map((row) => (
                  <tr key={row.run_id}>
                    <td>
                      <button
                        className="font-semibold text-primary hover:underline"
                        onClick={() => go('jobs', { tab: 'ads', report: row.run_id })}
                      >
                        {date(row.started_at)}
                      </button>
                    </td>
                    <td>
                      {row.measurement_minutes
                        ? t('{minutes} dk', { minutes: row.measurement_minutes })
                        : '—'}
                    </td>
                    <td>{elapsed(row.gap_seconds)}</td>
                    <td
                      className={
                        row.http_status === 200 && row.row_count ? 'text-emerald-700' : 'text-amber-800'
                      }
                    >
                      {row.http_status || '—'}
                    </td>
                    <td>
                      {row.row_count ?? '—'} / {row.terms}
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        </details>
      )}
    </div>
  )
}

// The cookie only travels from this form to the server. No response returns it.
function AdsSession() {
  const { t, date } = useI18n()

  const sessionErrors: Record<string, string> = {
    sign_in_page: t('Apple veri yerine giriş sayfası döndürdü.'),
    unreadable: t('Kayıtlı oturum bu kurulumun anahtarıyla açılamadı.'),
    no_owned_app: t(
      'Apple oturumu kabul etti ama bu uygulamayı oturumdaki Apple Ads hesabının uygulamaları arasında bulamadı. Uygulama kimliğini ve app-ads.apple.com’da seçili hesabı kontrol edip oturumu yeniden kaydedin.',
    ),
    no_answer: t('Apple sorulan kelimelerin hiçbirine yanıt vermedi. Uygulama kimliğini kontrol edin.'),
    invalid: t('Apple’ın yanıtı beklenen biçimde değildi. Kayıt İş kuyruğu → Apple Ads listesinde saklandı.'),
    network: t('Apple Ads’e ulaşılamadı. Yeniden denenecek.'),
    busy: t('Apple Ads bekleme süresinde. Yeniden denenecek.'),
    failed: t('Yanıt işlenemedi. Yeniden denenecek.'),
  }

  const {
    adsSession: { data, error, loading, reload },
  } = usePanel()
  const { act, busy } = useAction()
  const [app, setApp] = useState<string>()
  const [cookie, setCookie] = useState('')
  const [sessionVersion, resetFields] = useState(0)
  const [editing, edit] = useState(false)
  if (!data)
    return (
      <section className="card max-w-3xl mb-5 p-5 sm:p-6">
        <h2 className="text-base font-bold">{t('Apple Ads oturumu')}</h2>
        <DataState loading={loading} error={error} />
        {error && (
          <Button variant="outline" onClick={reload}>
            <RefreshCw /> {t('Yenile')}
          </Button>
        )}
      </section>
    )
  const appId = app ?? (data.app_id != null ? String(data.app_id) : '')
  const valid = validSession(appId, cookie)
  function resetForm() {
    resetFields((n) => n + 1)
    setApp(undefined)
    setCookie('')
    edit(false)
  }
  async function save() {
    await saveSession(appId, cookie)
    resetForm()
  }
  async function remove() {
    await api('/ads/session', { method: 'DELETE' })
    resetForm()
  }
  const problem = data.last_error
    ? sessionErrors[data.last_error] ||
      (data.last_error.startsWith('http_')
        ? t('Apple HTTP {status} yanıtı verdi.', { status: data.last_error.slice(5) })
        : data.last_error)
    : ''
  const form = (
    <form
      className="min-w-0 space-y-3 text-sm"
      onSubmit={(e) => {
        e.preventDefault()
        if (valid)
          act(save, t('Oturum kaydedildi. Sorulacak kelime varsa ilk sorgu bir dakika içinde yapılır.'))
      }}
    >
      <p className="subtle">
        <code>app-ads.apple.com</code>{' '}
        {t(
          'adresinde oturum açın. Tarayıcının geliştirici araçlarında Network sekmesinden bu adrese giden bir isteği seçin ve',
        )}{' '}
        <code>Cookie</code>{' '}
        {t(
          'istek başlığının değerini yapıştırın. Değer bu makinede şifreli saklanır, yalnızca Apple Ads’e gönderilir ve panelde bir daha gösterilmez.',
        )}
      </p>
      <AdsFields key={sessionVersion} appId={appId} setApp={setApp} setCookie={setCookie} busy={busy} />
      <div className={editing ? 'flex flex-wrap justify-end gap-2 pt-2' : 'flex'}>
        {editing && (
          <Button type="button" variant="outline" disabled={busy} onClick={resetForm}>
            {t('Vazgeç')}
          </Button>
        )}
        <Button type="submit" disabled={busy || !valid}>
          {t('Oturumu kaydet')}
        </Button>
      </div>
    </form>
  )
  return (
    <section className="card max-w-3xl mb-5 space-y-3 p-5 sm:p-6" aria-label={t('Apple Ads oturumu')}>
      <div className="flex flex-wrap items-center gap-3">
        <h2 className="flex items-center gap-2 text-base font-bold">
          <Megaphone className="size-5 text-primary" />
          {t('Apple Ads oturumu')}
        </h2>
        <StateBadge
          state={
            data.state === 'none' ? 'off' : data.state === 'expired' ? 'expired' : data.health || 'active'
          }
        />
        <span className={data.state === 'expired' ? 'text-sm font-semibold text-red-700' : 'subtle'}>
          {data.state === 'none' && t('Oturum kayıtlı değil. Kelimeye özel popülerlik otomatik alınmıyor.')}
          {data.state === 'active' &&
            !data.checked_at &&
            !data.last_error &&
            t('Kaydedildi, henüz Apple’da denenmedi.')}
          {data.state === 'expired' &&
            t('Süresi doldu: {date}. Yeni Cookie değerini girin.', { date: date(data.expired_at) })}
        </span>
        {data.state !== 'none' && (
          <span className="ml-auto flex flex-wrap gap-2">
            {data.last_run_id != null && (
              <Button
                variant="outline"
                size="sm"
                onClick={() => go('jobs', { tab: 'ads', report: data.last_run_id! })}
              >
                {t('Son sorgu')}
              </Button>
            )}
            {data.state === 'active' && data.storage && (
              <Button variant="outline" size="sm" aria-haspopup="dialog" disabled={busy} onClick={() => edit(true)}>
                {t('Oturumu değiştir')}
              </Button>
            )}
            <Button
              variant="outline"
              size="sm"
              disabled={busy}
              onClick={() =>
                confirm(t('Kayıtlı Apple Ads oturumu silinsin mi?')) && act(remove, t('Oturum silindi.'))
              }
            >
              {t('Oturumu sil')}
            </Button>
          </span>
        )}
      </div>
      {data.state === 'active' && (
        <p className="subtle">
          {t('Uygulama')} {String(data.app_id)} {t('· Kaydedildi')} {date(data.saved_at)}
          {data.next_at && t(' · Sonraki kontrol {date}', { date: date(data.next_at) })}
          {t(
            '. Yeni kelimeler ve 7 günü dolan puanlar en fazla 100’lü gruplarla sorgulanır. Boşta geçen her 10 dakikanın ardından en eski puanlı tek kelime yenilenir. Keşif kapalıyken de çalışır.',
          )}
        </p>
      )}
      {data.state !== 'none' && <SessionMeasurements data={data} />}
      {problem && data.health !== 'suspected' && (
        <p className="text-sm break-words text-red-700">{problem}</p>
      )}
      {!data.storage && (
        <p className="text-sm text-red-700">
          {t('Bu kurulumda oturum saklama kapalı. Oturum kaydedilemez.')}
        </p>
      )}
      {data.storage &&
        (editing ? (
          <Modal open title={t('Oturumu değiştir')} onClose={() => !busy && resetForm()}>
            {form}
          </Modal>
        ) : (
          data.state !== 'active' && form
        ))}
    </section>
  )
}
