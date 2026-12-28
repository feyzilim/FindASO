import { useEffect, useRef, useState, type FormEvent } from 'react'
import {
  ArrowLeft,
  ArrowRight,
  Check,
  Plus,
  Search,
  ExternalLink,
  LockKeyhole,
  Languages,
  LayoutGrid,
  Globe2,
  CircleCheck,
  ChartNoAxesColumn,
  Sparkles,
  Plug,
} from 'lucide-react'
import { Button } from '@/components/ui/button'
import { Dialog, DialogContent, DialogTitle, DialogDescription } from '@/components/ui/dialog'
import { AdsFields, ApiKeyField, ModelField, saveSession, validSession } from './ConnectionFields'
import type { AISettings } from './Settings'
import { Input } from '@/components/ui/input'
import { useI18n } from './i18n'
import { McpSetup } from './McpSetup'
import { PanelLanguage } from './PanelLanguage'
import { MarketPicker } from './MarketPicker'
import { addApps } from './Apps'
import { GuideStar } from './GitHubStar'
import { GuideKeywords, GuideSearchStatus } from './GuideKeywords'
import type { Discovery } from './Discovery'
import { GuideApp, AppLabel, appName, type AppChoice } from './GuideApp'
import { guideSteps, readGuide, saveGuide, type GuideStep } from './guidePreferences'
import {
  api,
  Flag,
  go,
  hasMinKeywordLength,
  lowerKeyword,
  marketWithDefault,
  message,
  params,
  post,
  useData,
  usePanel,
  validAppId,
} from './shared'

// Extract only the numeric ID. Never fetch, log or store a pasted URL.
function storeID(input: string) {
  const value = input.trim()
  if (validAppId(value)) return value
  try {
    const url = new URL(value)
    if (url.origin !== 'https://apps.apple.com' || url.username || url.password) return ''
    const id = url.pathname.match(/^\/(?:[a-z]{2}\/)?app\/(?:[^/]+\/)?id([0-9]+)\/?$/i)?.[1] ?? ''
    return validAppId(id) ? id : ''
  } catch {
    return ''
  }
}

// Mount above the route switch. Changing the URL or refreshing data cannot dismiss an active guide.
export function GettingStarted({ route }: { route: string }) {
  const { overview, locales, adsSession } = usePanel()
  const [initial, begin] = useState<GuideStep | null>(() => {
    const saved = readGuide(locales)
    if (saved.stage === 'done') return null
    // Adding an app or saving a session midway must not turn a reload into a completed setup.
    if (saved.modal) return saved.stage
    const counts = overview?.counts
    if (
      !counts ||
      (counts.apps && !saved.market) ||
      counts.keywords ||
      counts.searches ||
      counts.ranks ||
      counts.ads ||
      overview?.lookup_targets?.length ||
      adsSession.data?.app_id
    )
      return null
    // A legacy user waiting for their first search has not seen connection setup yet.
    return saved.stage === 'search' ? 'ads' : saved.stage
  })
  useEffect(() => {
    if (route.split('?')[0] === '#overview' && params().get('guide') === '1') {
      history.replaceState(history.state, '', '#overview')
      begin((step) => step ?? 'start')
    }
  }, [route])
  return initial ? <Guide initial={initial} finish={() => begin(null)} /> : null
}

// Before a discovery has its own ID, retain just the numeric app ID in this tab.
// Never persist the name, pasted link, credentials or search text.
const draftKey = 'findaso.guide.app'
function pendingApp() {
  try {
    const id = sessionStorage.getItem(draftKey) || ''
    return validAppId(id) ? id : ''
  } catch {
    return ''
  }
}
function rememberApp(id: string) {
  try {
    if (id) sessionStorage.setItem(draftKey, id)
    else sessionStorage.removeItem(draftKey)
  } catch {
    /* still usable in memory */
  }
}

function Guide({ initial, finish }: { initial: GuideStep; finish: () => void }) {
  const { locales, openResult, refresh, notify, status, adsSession } = usePanel()
  const { t, countryName, storageFailed, errorText } = useI18n()
  const [stage, move] = useState(initial)
  const step = guideSteps.indexOf(stage)
  const [market, select] = useState(() => marketWithDefault(locales))
  const [saved] = useState(() => readGuide(locales))
  const [discovery, setDiscovery] = useState(saved.discovery || 0)
  const [run, setRun] = useState(saved.run || 0)
  const [conflict, setConflict] = useState<Discovery>()
  const [app, setApp] = useState(() => (saved.modal && !saved.discovery ? pendingApp() : ''))
  const [chosen, setChosen] = useState<AppChoice & { country: string; locale: string }>()
  const [added, markAdded] = useState(app)
  const resumed = useData<{ items: Discovery[] }>(
    !added && discovery ? '/discoveries/' + discovery : null,
    5000,
  )
  useEffect(() => {
    const d = resumed.data?.items[0]
    const id = String(d?.app_id)
    if (
      !added &&
      d?.id === discovery &&
      d.country === market.country &&
      d.locale === market.locale &&
      validAppId(id)
    ) {
      markAdded(id)
      setApp((current) => current || id)
    }
  }, [resumed.data, added, discovery, market])
  const startRequest = useRef<{ body: string; key: string } | null>(null)
  const [adsApp, setAdsApp] = useState<string>()
  const [cookie, setCookie] = useState('')
  const [key, setKey] = useState('')
  const [model, setModel] = useState('')
  const [keyword, setKeyword] = useState('')
  const [sending, setBusy] = useState(false)
  const restoring = !added && !!discovery
  const busy = sending || (restoring && resumed.loading)
  const [error, warn] = useState('')
  const [notice, report] = useState('')
  const [temporary, setTemporary] = useState(false)
  const request = useRef<{ body: string; key: string } | null>(null)
  const header = useRef<HTMLHeadingElement>(null)
  const scroll = useRef<HTMLDivElement>(null)
  const ai = useData<AISettings>(stage === 'ai' ? '/settings/openrouter' : null)
  const loadingAI = stage === 'ai' && ai.loading
  const session = adsSession.data
  const adsReady = session?.state === 'active' && session.health !== 'suspected'
  const adsId = adsApp ?? (session?.app_id != null ? String(session.app_id) : added)
  const canSetAds = !!session?.storage && !adsReady
  const canSetAI = !!ai.data?.storage && !ai.data.configured
  useEffect(() => {
    scroll.current?.scrollTo(0, 0)
    header.current?.focus({ preventScroll: true })
  }, [stage])
  const steps = [
    {
      label: t('Panel dili'),
      title: t('FindASO’ya hoş geldiniz'),
      icon: Languages,
      hint: t(
        'Uygulamanızı ekleyin ve bir pazar seçin. Siz kurulumu tamamlarken FindASO, uygulamanızın hangi kelimelerde sıralandığını araştırsın.',
      ),
    },
    {
      label: t('Uygulama'),
      title: t('Uygulamanızı ekleyin'),
      icon: LayoutGrid,
      hint: t(
        'Uygulamanız arama sonuçlarında yer aldığında sırasını Uygulamalarım bölümünde görebilirsiniz.',
      ),
    },
    {
      label: t('Pazar'),
      title: t('Ülke ve dil seçin'),
      icon: Globe2,
      hint: added
        ? t(
            'Seçtiğiniz pazarda sürekli keşif başlayacak. FindASO önce uygulama başlığını ve alt başlığını inceleyecek. Yeni keşifler yapay zekâ kullanmaz. Mevcut keşifler ayarlarını korur.',
          )
        : t('Bu pazar yeni aramalarda kullanılacak. Uygulama eklemeden otomatik keşif başlamaz.'),
    },
    {
      label: 'Apple Ads',
      title: t('Kelime popülerliğini görün'),
      icon: ChartNoAxesColumn,
      hint: t(
        'Apple Ads oturumu, aranan kelimelerin popülerlik puanını otomatik günceller. Bağlamadan da arama yapabilir ve sıralama takip edebilirsiniz.',
      ),
    },
    {
      label: 'OpenRouter',
      title: t('Yapay zekâ ile kelime keşfedin'),
      icon: Sparkles,
      hint: t(
        'OpenRouter, uygulamanızın açıklamasından yeni kelimeler öneren modele bağlanır. Anahtar olmadan yerel keşif çalışmaya devam eder.',
      ),
    },
    {
      label: t('Claude ve Codex'),
      title: t('Asistanınızı bağlayın'),
      icon: Plug,
      hint: t(
        'MCP ile “Hangi kelimelerde ilk 10’dayım?” gibi soruları doğrudan sohbette sorabilirsiniz. Kurulum isteğe bağlıdır.',
      ),
    },
    {
      label: t('Kelimeleriniz'),
      title: added ? t('İlk kelimeleriniz') : t('İlk kelimenizi arayın'),
      icon: Search,
      hint: added
        ? t(
            'Bu pazardaki en iyi üç sıralamanız burada görünür. İsterseniz bir kelimeyi kendiniz de arayabilirsiniz.',
          )
        : t('Kullanıcıların uygulamanızı bulmak için yazabileceği bir kelime veya ifade girin.'),
    },
    {
      label: t('Özet'),
      title: t('FindASO hazır'),
      icon: CircleCheck,
      hint:
        discovery && added
          ? t('Keşfinizi Kelime Keşfi sayfasından izleyebilir ve istediğiniz zaman durdurabilirsiniz.')
          : run
            ? t('Kurulumu bitirdiğinizde arama sonuçları açılacak.')
            : t('Kelime Aramaları bölümünden ilk aramanızı yapabilir ve günlük takibi açabilirsiniz.'),
    },
  ]
  const current = steps[step]
  const appID = storeID(app)
  const term = lowerKeyword(keyword.trim(), market.locale)
  function next(index: number, note = '', id = discovery, ticket = run, target = added) {
    setConflict(undefined)
    setDiscovery(id)
    setRun(ticket)
    rememberApp(id ? '' : target)
    setCookie('')
    setKey('')
    warn('')
    report(note)
    setTemporary(!saveGuide(guideSteps[index], market, id, ticket))
    move(guideSteps[index])
  }
  function complete() {
    if (!saveGuide('done', market)) notify(t('Tercihler yalnızca bu oturumda saklanabildi.'), 'error')
    rememberApp('')
    finish()
    if (run) openResult(run)
    else if (discovery && added) go('discover', { id: added, ...market })
  }
  async function startDiscovery() {
    // Read again before each attempt, including retries after a lost response.
    const list = await api<{ items: Discovery[] }>('/discoveries?limit=1&offset=0')
    const active = list.items.find((d) => d.state === 'running' || d.state === 'waiting')
    if (
      active &&
      String(active.app_id) === added &&
      active.country === market.country &&
      active.locale === market.locale
    ) {
      startRequest.current = null
      return next(
        step + 1,
        active.ai
          ? t('Bu pazardaki mevcut yapay zekâ destekli keşif devam ediyor.')
          : t('Bu uygulama ve pazar için keşif zaten etkin.'),
        active.id,
      )
    }
    if (active && (conflict?.id !== active.id || conflict.revision !== active.revision)) {
      setConflict(active)
      return
    }
    const command = {
      app_id: added,
      ...market,
      ai: false,
      stop_id: active?.id,
      stop_revision: active?.revision,
    }
    const body = JSON.stringify(command)
    if (startRequest.current?.body !== body) startRequest.current = { body, key: crypto.randomUUID() }
    const result = await api<{ id: number }>('/discoveries', {
      method: 'POST',
      body: JSON.stringify({ ...command, request_id: startRequest.current.key }),
    })
    if (!Number.isSafeInteger(result.id) || result.id <= 0)
      throw Error(t('Sunucudan geçerli bir yanıt alınamadı.'))
    startRequest.current = null
    refresh()
    next(step + 1, t('Keşif başladı.'), result.id)
  }
  async function submit(e: FormEvent<HTMLFormElement>) {
    e.preventDefault()
    if (busy || loadingAI || (stage === 'search' && term && status?.disk_paused)) return
    if (stage === 'finish') return complete()
    if (
      (stage === 'market' && !added) ||
      (stage === 'search' && !term) ||
      stage === 'start' ||
      stage === 'mcp' ||
      (stage === 'ads' && !canSetAds) ||
      (stage === 'ai' && !canSetAI)
    )
      return next(step + 1)
    if (stage === 'app' && !appID)
      return warn(t('Geçerli bir App Store bağlantısı veya sayısal uygulama ID’si girin.'))
    if (stage === 'ads' && !validSession(adsId, cookie))
      return warn(t('Uygulama kimliğini ve Cookie başlığının değerini kontrol edin.'))
    if (stage === 'ai' && (!key.trim() || !model.trim()))
      return warn(t('API anahtarınızı girin ve bir model seçin.'))
    if (stage === 'search' && (term.includes(',') || !hasMinKeywordLength(term)))
      return warn(t('Tek bir ifade yazın ve en az iki harf veya rakam kullanın.'))
    const origin = location.hash
    warn('')
    setBusy(true)
    try {
      if (stage === 'app') {
        if (added !== appID) {
          await addApps([appID])
          setAdsApp(undefined)
        }
        refresh()
        markAdded(appID)
        setApp(appID)
        const changed = appID !== added
        if (changed) setKeyword('')
        return next(step + 1, '', changed ? 0 : discovery, changed ? 0 : run, appID)
      }
      if (stage === 'market') return await startDiscovery()
      if (stage === 'ads') {
        await saveSession(adsId, cookie)
        refresh()
        return next(step + 1, t('Apple Ads oturumu kaydedildi. İlk uygun sorguda kontrol edilecek.'))
      }
      if (stage === 'ai') {
        await post('/settings/openrouter', { api_key: key.trim(), model: model.trim() })
        return next(step + 1, t('OpenRouter ayarları kaydedildi.'))
      }
      const body = JSON.stringify({ ...market, term, lookup: false, every_hours: 0 })
      if (request.current?.body !== body) request.current = { body, key: crypto.randomUUID() }
      const ticket = await api('/searches', {
        method: 'POST',
        body,
        headers: { 'Idempotency-Key': request.current.key },
      })
      if (!validAppId(String(ticket?.run_id))) throw Error(t('Sunucudan geçerli bir yanıt alınamadı.'))
      refresh()
      if (location.hash !== origin) return
      next(step + 1, '', discovery, ticket.run_id)
    } catch (err) {
      if (stage === 'market') setConflict(undefined)
      // A provider or proxy error must never echo a submitted credential.
      warn(
        stage === 'ads'
          ? t('Oturum kaydedilemedi. Uygulama kimliğini ve çerezi kontrol edip yeniden deneyin.')
          : stage === 'ai'
            ? t('Ayarlar kaydedilemedi. API anahtarını ve modeli kontrol edip yeniden deneyin.')
            : errorText(message(err)),
      )
    } finally {
      setBusy(false)
    }
  }
  const saving = (stage === 'ads' && canSetAds) || (stage === 'ai' && canSetAI)
  const action =
    loadingAI || (restoring && resumed.loading)
      ? t('Yükleniyor…')
      : stage === 'app' && (!appID || appID !== added)
        ? t('Ekle ve ilerle')
        : saving
          ? t('Kaydet ve ilerle')
          : stage === 'market' && added
            ? conflict
              ? t('Durdur ve başlat')
              : t('Keşfi başlat')
            : stage === 'search' && term
              ? t('Aramayı başlat')
              : stage === 'finish'
                ? t('Bitir')
                : t('Sonraki')
  return (
    <Dialog open>
      <DialogContent
        showCloseButton={false}
        className="guide"
        onEscapeKeyDown={(e) => e.preventDefault()}
        onInteractOutside={(e) => e.preventDefault()}
        onOpenAutoFocus={(e) => {
          e.preventDefault()
          header.current?.focus()
        }}
      >
        <aside className="guide-steps">
          <div className="guide-brand">
            <img alt="" src="/logo.svg" />
            FindASO
          </div>
          <ol aria-label={t('Başlangıç rehberi')}>
            {steps.map(({ label }, i) => (
              <li key={guideSteps[i]} aria-current={step === i ? 'step' : undefined} data-past={i < step}>
                <span>{i < step ? <Check size={15} strokeWidth={2.5} /> : i + 1}</span>
                <b>{label}</b>
              </li>
            ))}
          </ol>
          <p>{t('Bağlantıları daha sonra Ayarlar → Genel bölümünden yönetebilirsiniz.')}</p>
        </aside>
        <form onSubmit={submit} noValidate autoComplete="off" className="guide-form" aria-busy={busy}>
          <div className="guide-body" ref={scroll}>
            <div className="guide-counter">
              <current.icon size={20} />
              {t('Adım {step} / {total}', { step: step + 1, total: steps.length })}
            </div>
            <DialogTitle ref={header} tabIndex={-1} className="outline-none">
              {current.title}
            </DialogTitle>
            <DialogDescription>{current.hint}</DialogDescription>
            {restoring && (
              <p role="status" className="mt-3 text-sm text-slate-600">
                {resumed.loading
                  ? t('Yükleniyor…')
                  : t(
                      'Kayıtlı keşif okunamadı. Uygulama adımına dönebilir veya kuruluma devam edebilirsiniz.',
                    )}
              </p>
            )}
            {notice && (
              <p role="status" className="guide-ok">
                <Check size={16} />
                {notice}
              </p>
            )}
            <fieldset disabled={busy} key={stage} className="guide-fields">
              {stage === 'start' && (
                <div className="guide-market">
                  <div>
                    <div className="mb-[7px] text-[13px] font-semibold">{t('Panel dili')}</div>
                    <PanelLanguage />
                  </div>
                  <div className="space-y-3 rounded-xl bg-indigo-50/70 p-4 text-slate-700">
                    <p className="flex items-center gap-3">
                      <Search size={17} className="shrink-0 text-primary" />
                      {t('Başlık ve alt başlıktan kelime önerileri')}
                    </p>
                    <p className="flex items-center gap-3">
                      <ChartNoAxesColumn size={17} className="shrink-0 text-primary" />
                      {t('App Store sıralaması, popülerlik ve zorluk')}
                    </p>
                  </div>
                </div>
              )}
              {stage === 'market' && (
                <div className="guide-market">
                  {added && (
                    <div className="flex items-center gap-3 rounded-xl border p-3">
                      {chosen && chosen.track_id === added ? <AppLabel app={chosen} /> : <b>ID {added}</b>}
                      <Check size={17} className="ml-auto shrink-0 text-emerald-700" />
                    </div>
                  )}
                  <MarketPicker
                    market={market}
                    set={(value) => {
                      if (busy) return
                      if (value.country !== market.country || value.locale !== market.locale) {
                        setConflict(undefined)
                        startRequest.current = null
                        setDiscovery(0)
                        setRun(0)
                        setKeyword('')
                        warn('')
                        select(value)
                      }
                    }}
                  />
                  {conflict && (
                    <div
                      role="status"
                      className="rounded-xl border border-amber-200 bg-amber-50 p-3 text-amber-950"
                    >
                      <strong>
                        {t('Etkin keşif')} #{conflict.id} · {conflict.app_id || t('Tüm uygulamalar')} ·{' '}
                        {conflict.country
                          ? countryName(conflict.country) + ' · ' + conflict.locale
                          : t('Tüm ülkeler ve diller')}
                      </strong>
                      <p className="mt-1">{t('Etkin keşif duracak ve ilerlemesi kaydedilecek.')}</p>
                    </div>
                  )}
                </div>
              )}
              {stage === 'app' && (
                <GuideApp
                  market={market}
                  input={app}
                  selected={chosen}
                  invalid={!!error}
                  edit={(value, choice) => {
                    setChosen(choice ? { ...choice, ...market } : undefined)
                    setApp(value)
                    warn('')
                  }}
                />
              )}
              {(stage === 'search' || stage === 'finish') && (
                <>
                  {stage === 'finish' && !!run && <GuideSearchStatus run={run} app={added} />}
                  {!!added && (
                    <>
                      <div className="mb-2 flex items-center gap-2 text-xs font-semibold text-slate-600">
                        <Flag code={market.country} />
                        {countryName(market.country)} · {market.locale}
                      </div>
                      <GuideKeywords
                        app={added}
                        market={market}
                        name={
                          chosen?.track_id === added &&
                          chosen.country === market.country &&
                          chosen.locale === market.locale
                            ? chosen.name
                            : undefined
                        }
                        value={term}
                        select={
                          stage === 'search'
                            ? (word) => {
                                setKeyword(word)
                                warn('')
                                document.getElementById('guide-term')?.focus()
                              }
                            : undefined
                        }
                      />
                    </>
                  )}
                  {stage === 'finish' && <GuideStar />}
                </>
              )}
              {stage === 'search' && (
                <>
                  <div className="guide-label flex flex-wrap justify-between gap-2">
                    <label htmlFor="guide-term">{t('Anahtar kelime', { count: 1 })}</label>
                    {!added && (
                      <span className="inline-flex items-center gap-1.5 font-medium text-slate-600">
                        <Flag code={market.country} />
                        {countryName(market.country)} · {market.locale}
                      </span>
                    )}
                  </div>
                  <Input
                    id="guide-term"
                    autoComplete="off"
                    disabled={busy}
                    value={keyword}
                    placeholder={t('Örn. pdf scanner')}
                    aria-invalid={!!error}
                    aria-describedby="guide-help"
                    onChange={(e) => {
                      setKeyword(e.target.value)
                      warn('')
                    }}
                  />
                  <p id="guide-help" className="mt-2 text-xs text-slate-600">
                    {t('Tek seferlik arama yapılır. Sonuçları gördükten sonra günlük takibi açabilirsiniz.')}
                  </p>
                </>
              )}

              {stage === 'ads' &&
                (adsReady ? (
                  <p className="guide-ok">
                    <Check size={16} />
                    {t('Apple Ads oturumu zaten kayıtlı. Yenilemek için Ayarlar → Genel’i kullanın.')}
                  </p>
                ) : !session ? (
                  <p>{t('Bağlantı ayarları okunamadı. Daha sonra Ayarlar → Genel’den tekrar deneyin.')}</p>
                ) : !session.storage ? (
                  <p>{t('Bu kurulumda oturum saklama kapalı. Oturum kaydedilemez.')}</p>
                ) : (
                  <>
                    <ol className="guide-help">
                      <li>
                        <a href="https://app-ads.apple.com/" target="_blank" rel="noopener noreferrer">
                          Apple Ads <ExternalLink />
                        </a>{' '}
                        {t(
                          'hesabınıza Chrome’da giriş yapın. Bu hesaba bağlı uygulamanın App Store kimliğini aşağıda seçin.',
                        )}
                      </li>
                      <li>
                        {t(
                          'Chrome menüsünden Diğer araçlar → Geliştirici araçları’nı açın. Network sekmesini seçip sayfayı yenileyin.',
                        )}
                      </li>
                      <li>
                        {t(
                          'app-ads.apple.com adresine giden başarılı bir isteği seçin. Headers → Request Headers → Cookie satırındaki değeri kopyalayıp aşağıya yapıştırın.',
                        )}
                      </li>
                    </ol>
                    <AdsFields appId={adsId} setApp={setAdsApp} setCookie={setCookie} busy={busy} />
                    <p className="guide-safety">
                      <LockKeyhole />
                      {t(
                        'Çerez hesabınıza erişim sağlar. Kimseyle paylaşmayın. FindASO çerezi şifreli saklar. Süresi dolduğunda Ayarlar’dan yenileyin.',
                      )}
                    </p>
                  </>
                ))}
              {stage === 'ai' &&
                (ai.loading ? (
                  <p>{t('Yükleniyor…')}</p>
                ) : !ai.data ? (
                  <p>{t('Bağlantı ayarları okunamadı. Daha sonra Ayarlar → Genel’den tekrar deneyin.')}</p>
                ) : ai.data.configured ? (
                  <p className="guide-ok">
                    <Check size={16} />
                    {t('OpenRouter zaten ayarlı. Seçili model {model}.', { model: ai.data.model })}
                  </p>
                ) : !ai.data.storage ? (
                  <p>{t('Bu kurulumda API anahtarı saklama kapalı.')}</p>
                ) : (
                  <>
                    <ol className="guide-help">
                      <li>
                        <a
                          href="https://openrouter.ai/settings/keys"
                          target="_blank"
                          rel="noopener noreferrer"
                        >
                          OpenRouter <ExternalLink />
                        </a>{' '}
                        {t('hesabınızda Create Key’i seçin. Bir ad ve harcama sınırı belirleyin.')}
                      </li>
                      <li>
                        {t(
                          'Oluşan anahtarı hemen kopyalayıp buraya yapıştırın. Ardından listeden fiyatları karşılaştırıp bir model seçin.',
                        )}
                      </li>
                    </ol>
                    <ApiKeyField setKey={setKey} configured={false} disabled={busy} />
                    {key.trim() && (
                      <div className="mt-3">
                        <ModelField model={model} setSelection={setModel} busy={busy} />
                      </div>
                    )}
                    <p className="guide-safety">
                      <LockKeyhole />
                      {t(
                        'Anahtar şifreli saklanır. Yapay zekâ ile keşif başlattığınızda uygulama bilgileri ve mevcut kelimeler modele gönderilir. Kullanım ücretli olabilir.',
                      )}
                    </p>
                  </>
                ))}
              {stage === 'mcp' && (
                <>
                  <p className="mb-4">
                    {t(
                      'Claude Desktop, Claude Code veya Codex’i seçin. Bağlantı yerel çalışır ve asistanın FindASO’da değişiklik yapmasına izin verir.',
                    )}
                  </p>
                  <McpSetup />
                </>
              )}
            </fieldset>
            {(temporary || storageFailed) && (
              <p className="mt-3 text-amber-800">{t('Tercihler yalnızca bu oturumda saklanabildi.')}</p>
            )}
          </div>
          <footer>
            {stage === 'search' && status?.disk_paused && (
              <p role="alert">
                {t('Disk koruması etkin. Arama için Ayarlar → Sistem bölümünü kontrol edin.')}
              </p>
            )}
            {error && <p role="alert">{error}</p>}
            <div className="guide-actions">
              {step > 0 && (
                <Button type="button" variant="outline" disabled={busy} onClick={() => next(step - 1)}>
                  <ArrowLeft />
                  {t('Önceki')}
                </Button>
              )}
              <div className="flex-1" />
              {(stage === 'app' || saving || loadingAI) && (
                <Button
                  type="button"
                  variant="ghost"
                  disabled={busy}
                  onClick={() => {
                    if (stage !== 'app') return next(step + 1)
                    markAdded('')
                    setKeyword('')
                    next(step + 1, '', 0, 0, '')
                  }}
                >
                  {stage === 'app' ? t('Bu adımı atla') : t('Daha sonra')}
                </Button>
              )}
              {stage === 'market' && (conflict || error) && (
                <Button type="button" variant="ghost" disabled={busy} onClick={() => next(step + 1, '', 0)}>
                  {conflict ? t('Mevcut keşfi koru') : t('Keşif başlatmadan ilerle')}
                </Button>
              )}
              {stage === 'search' && term && (
                <Button type="button" variant="ghost" disabled={busy} onClick={() => next(step + 1)}>
                  {t('Sonraki')}
                </Button>
              )}
              <Button
                type="submit"
                disabled={
                  busy ||
                  loadingAI ||
                  (stage === 'app' && !!appName(app)) ||
                  (stage === 'search' && !!term && status?.disk_paused)
                }
              >
                {stage === 'search' && term ? (
                  <Search />
                ) : stage === 'app' && added !== appID ? (
                  <Plus />
                ) : null}
                {action}
                {stage === 'finish' ? <Check /> : (stage !== 'search' || !term) && <ArrowRight />}
              </Button>
            </div>
          </footer>
        </form>
      </DialogContent>
    </Dialog>
  )
}
