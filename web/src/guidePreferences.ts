import type { Market, Store } from './shared'

export const guideSteps = ['start', 'app', 'market', 'ads', 'ai', 'mcp', 'search', 'finish'] as const
export type GuideStep = (typeof guideSteps)[number]
type Stage = GuideStep | 'done'
function validStage(stage: string): stage is Stage {
  return stage === 'done' || guideSteps.some((step) => step === stage)
}
type GuidePreferences = { stage: Stage; market?: Market; modal?: boolean; discovery?: number; run?: number }
const storageKey = 'findaso.guide.v1'
let memory: string | undefined

// The fourth field distinguishes the modal flow from the original inline guide.
// Keep the first three fields compatible with the previous web panel.
export function readGuide(stores: Store[]): GuidePreferences {
  let raw = memory
  try {
    raw ??= localStorage.getItem(storageKey) ?? undefined
  } catch {
    // This tab still works without browser storage.
  }
  const [stage, country, locale, version, discovery, run] = (raw || '').split('|')
  if (!validStage(stage)) {
    return { stage: 'start' }
  }
  const store = stores.find((s) => s.country === country)
  if (store && locale && (store.default_locale === locale || store.additional_locales.includes(locale))) {
    const id = (s: string) => (version === '2' && /^[1-9]\d*$/.test(s) && Number.isSafeInteger(+s) ? +s : 0)
    return {
      stage,
      market: { country, locale },
      modal: version === '2',
      discovery: id(discovery),
      run: id(run),
    }
  }
  return { stage: stage === 'done' ? 'done' : 'start' }
}

export function saveGuide(stage: Stage, market?: Market, discovery = 0, run = 0) {
  // Keep completed preferences readable when rolling back to an older Mac app.
  const value = market ? [stage, market.country, market.locale].join('|') : stage
  const progress = discovery || run ? '|' + discovery + '|' + run : ''
  const raw = market && stage !== 'done' ? value + '|2' + progress : value
  // The Mac window has a different origin after each launch. Its isolated
  // WebKit script observes this single attribute and only accepts this format.
  document.documentElement.dataset.findasoGuide = raw
  try {
    localStorage.setItem(storageKey, raw)
    memory = undefined
    return true
  } catch {
    memory = raw
    return false
  }
}
