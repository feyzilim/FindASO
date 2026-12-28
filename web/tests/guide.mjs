import assert from 'node:assert/strict'
import { marketChoice } from './market.mjs'

export async function guide(browser, url) {
  const p = await browser.newPage({ viewport: { width: 1260, height: 840 } })
  p.setDefaultTimeout(5000)
  const errors = []
  const mutations = []
  const counts = { keywords: 0, searches: 0, ranks: 0, apps: 0, ads: 0, countries: 0 }
  p.on('pageerror', (e) => errors.push(e.message))
  p.on('request', (req) => {
    if (req.method() !== 'GET' && !req.url().endsWith('/discoveries'))
      mutations.push([req.url().split('/api/v1')[1], req.postData(), req.headers()['idempotency-key']])
  })
  await p.route('**/api/v1/dashboard', (r) =>
    r.fulfill({ json: { counts, apps: [], countries: [], recent: [], lookup_targets: [] } }),
  )
  let connected = false
  let configured = false
  let failOnce = true
  const fixture = 'example=synthetic-guide-only'
  const apiKey = 'synthetic-only'
  await p.route('**/api/v1/ads/session', (r) => {
    if (r.request().method() === 'POST') {
      if (failOnce) {
        failOnce = false
        return r.fulfill({ status: 503, json: { error: fixture } })
      }
      connected = true
    }
    return r.fulfill({
      json: {
        storage: true,
        state: connected ? 'active' : 'none',
        health: connected ? 'active' : 'none',
        history: [],
      },
    })
  })
  await p.route('**/api/v1/settings/openrouter', (r) => {
    if (r.request().method() === 'POST') configured = true
    return r.fulfill({ json: { storage: true, configured, model: configured ? 'test/model' : '' } })
  })
  await p.route('**/api/v1/settings/openrouter/models', (r) =>
    r.fulfill({
      json: [{ id: 'test/model', name: 'Test Model', input_usd_per_million: 1, output_usd_per_million: 2 }],
    }),
  )
  await p.route('**/api/v1/apps', (r) => {
    counts.apps = 1
    return r.fulfill({ json: {} })
  })
  const appID = '9007199254740993'
  const plan = { id: 71, revision: 1, app_id: appID, country: 'AT', locale: 'en-GB', state: 'running' }
  const starts = []
  let rankings = []
  await p.route('**/api/v1/discoveries?*', (r) => r.fulfill({ json: { items: starts.length ? [plan] : [] } }))
  await p.route('**/api/v1/discoveries/71', (r) => r.fulfill({ json: { items: [plan] } }))
  await p.route('**/api/v1/discoveries', (r) => {
    starts.push(r.request().postDataJSON())
    return r.fulfill({ json: plan })
  })
  await p.route('**/api/v1/apps/*/keyword-suggestions?*', (r) => {
    assert.equal(new URL(r.request().url()).search, '?country=AT&locale=en-GB')
    return r.fulfill({ json: { name: 'Notebook', title: ['notebook'], subtitle: ['notes', 'smart'] } })
  })
  await p.route('**/api/v1/watches?*track_id=*', (r) => {
    const query = new URL(r.request().url()).searchParams
    assert.equal(query.get('track_id'), appID)
    assert.equal(query.get('country'), 'AT')
    assert.equal(query.get('locale'), 'en-GB')
    return r.fulfill({ json: { items: rankings, total: rankings.length } })
  })
  let attempt = 0
  await p.route('**/api/v1/searches', (r) =>
    ++attempt === 1
      ? r.fulfill({ status: 503, json: { error: 'offline' } })
      : r.fulfill({ json: { run_id: 901 } }),
  )
  await p.route('**/api/v1/searches/901*', (r) =>
    r.fulfill({
      json: { state: 'queued', term: 'notes', country: 'AT', locale: 'en-GB', run_id: 901, watch_id: 1 },
    }),
  )
  const region = p.locator('.guide')
  const click = (name) => region.getByRole('button', { name, exact: true }).click()
  const step = (n) =>
    region
      .locator('li[aria-current="step"]')
      .filter({ hasText: String(n) })
      .waitFor()
  const fits = async () =>
    assert.ok(
      await region.evaluate((s) =>
        [s, ...s.querySelectorAll('button,.guide-form')].every((x) => x.scrollWidth <= x.clientWidth + 1),
      ),
    )
  try {
    await p.goto(url + '/#apps')
    await step(1)
    await region.getByText('Welcome to FindASO').waitFor()
    assert.equal(await p.locator('html').getAttribute('lang'), 'en')
    const language = region.locator('[data-slot=combobox-trigger]')
    assert.equal(await language.getAttribute('data-value'), 'en')
    await language.click()
    await p.locator('[role=option][data-value=tr]').click()
    await region.getByText('FindASO’ya hoş geldiniz').waitFor()
    await p.reload()
    await step(1)
    assert.equal(await p.locator('html').getAttribute('lang'), 'tr')
    assert.match(
      await p.locator('[data-slot=dialog-overlay]').evaluate((el) => getComputedStyle(el).backdropFilter),
      /blur/,
    )
    await p.keyboard.press('Escape')
    await p.mouse.click(5, 5)
    await p.keyboard.press('Control+k')
    await p.goto(url + '/#overview')
    await step(1)
    assert.equal(await p.getByRole('dialog').count(), 1)
    await fits()
    assert.equal(await region.locator('[data-slot=market-trigger]').count(), 0)
    await click('Sonraki')
    await step(2)
    await p.reload()
    await step(2)
    await click('Önceki')
    await step(1)
    await p.reload()
    await step(1)
    await click('Sonraki')
    await p.locator('#guide-app').fill('https://apps.apple.com.invalid/at/app/notebook/id41')
    await click('Ekle ve ilerle')
    await region.getByRole('alert').waitFor()
    assert.equal(mutations.length, 0)
    await p.locator('#guide-app').fill('https://apps.apple.com/at/app/demo/id9007199254740993?l=en')
    await click('Ekle ve ilerle')
    await step(3)
    await p.reload()
    await step(3)
    await region.getByText('ID ' + appID).waitFor()
    assert.equal(starts.length, 0)
    await marketChoice(p, 'AT', 'en-GB')
    await click('Keşfi başlat')
    await step(4)
    assert.equal(starts.length, 1)
    assert.deepEqual(starts[0], {
      app_id: appID,
      country: 'AT',
      locale: 'en-GB',
      ai: false,
      request_id: starts[0].request_id,
    })
    assert.match(starts[0].request_id, /^[0-9a-f-]{36}$/)
    plan.ai = true
    await click('Önceki')
    await click('Keşfi başlat')
    await step(4)
    assert.equal(starts.length, 1)
    await region.getByText(/mevcut yapay zekâ destekli keşif/).waitFor()
    assert.deepEqual(mutations[0].slice(0, 2), ['/apps', '{"ids":[9007199254740993]}'])
    await region.getByText('9007199254740993').first().waitFor()
    const cookie = region.getByLabel('Cookie başlığının değeri')
    assert.equal(await cookie.getAttribute('rows'), '4')
    await cookie.fill(fixture)
    await click('Kaydet ve ilerle')
    await region.getByRole('alert').waitFor()
    const privateValues = async () => {
      const text =
        (await p.content()) +
        (await p.evaluate(() => JSON.stringify([localStorage, sessionStorage, location.href])))
      assert.ok(!text.includes(fixture) && !text.includes(apiKey))
    }
    await privateValues()
    await click('Kaydet ve ilerle')
    await step(5)
    assert.deepEqual(mutations[2].slice(0, 2), [
      '/ads/session',
      '{"app_id":9007199254740993,"cookie":"' + fixture + '"}',
    ])
    const secret = region.locator('input[type=password]')
    await secret.fill(apiKey)
    await region.locator('[data-slot=combobox-trigger]').click()
    await p.locator('[role=option][data-value="test/model"]').click()
    await privateValues()
    await click('Kaydet ve ilerle')
    await step(6)
    await privateValues()
    assert.equal(mutations[3][0], '/settings/openrouter')
    assert.deepEqual(JSON.parse(mutations[3][1]), { api_key: apiKey, model: 'test/model' })
    mutations.splice(1, 3)
    await p.reload()
    await step(6)
    await click('Önceki')
    await region.getByText(/zaten ayarlı/).waitFor()
    await click('Önceki')
    await region.getByText(/zaten kayıtlı/).waitFor()
    await click('Sonraki')
    await click('Sonraki')
    await click('Sonraki')
    await step(7)
    assert.equal(await p.evaluate(() => JSON.stringify(localStorage).includes('9007199254740993')), false)
    await click('notes')
    assert.equal(await p.locator('#guide-term').inputValue(), 'notes')
    assert.equal(mutations.length, 1)
    rankings = [
      {
        term: 'paper',
        position: 3,
        rank_app_id: appID,
        country: 'AT',
        locale: 'en-GB',
        popularity_score: 5,
        difficulty_score: 0,
      },
    ]
    await p.evaluate(() => window.dispatchEvent(new Event('panel-reload')))
    await region.getByRole('cell', { name: '#3' }).waitFor()
    assert.equal(await region.getByRole('button', { name: 'notes' }).count(), 0)
    assert.match(await region.locator('tbody').innerText(), /paper\s+#3\s+5\s+0/)
    await p.locator('#guide-term').fill('x')
    await click('Aramayı başlat')
    await region.getByRole('alert').waitFor()
    assert.equal(mutations.length, 1)
    await p.locator('#guide-term').fill(' NoTeS ')
    await click('Aramayı başlat')
    await region.getByText('offline').waitFor()
    await click('Aramayı başlat')
    await step(8)
    const repo = process.env.FINDASO_REPO ?? process.env.OPENASO_REPO ?? 'feyzilim/FindASO'
    if (repo) {
      const link = region.locator('.guide-star a')
      await link.waitFor()
      assert.equal(await link.getAttribute('href'), 'https://github.com/' + repo)
    } else {
      assert.equal(await region.locator('.guide-star').count(), 0)
    }
    await region.getByText(/Sonuç bekleniyor/).waitFor()
    let restore
    const hold = new Promise((resolve) => {
      restore = resolve
    })
    await p.route(
      '**/api/v1/discoveries/71',
      async (r) => {
        await hold
        return r.fulfill({ json: { items: [plan] } })
      },
      { times: 1 },
    )
    await p.reload()
    await step(8)
    assert.equal(await region.locator('[type=submit]').isDisabled(), true)
    restore()
    await region.getByRole('cell', { name: '#3' }).waitFor()
    await click('Bitir')
    await p.waitForURL('**/#result?id=901')
    assert.equal(await p.evaluate(() => localStorage.getItem('findaso.guide.v1')), 'done|AT|en-GB')
    assert.equal(mutations.length, 3)
    assert.equal(mutations[1][0], '/searches')
    assert.deepEqual(JSON.parse(mutations[1][1]), {
      country: 'AT',
      locale: 'en-GB',
      term: 'notes',
      lookup: false,
      every_hours: 0,
    })
    assert.ok(mutations[1][2])
    assert.deepEqual(mutations[1], mutations[2])
    counts.apps = 0
    await p.goto(url + '/#overview')
    await p.locator('.metrics').waitFor()
    assert.equal(await region.count(), 0)
    await p.getByRole('button', { name: 'Yeni arama', exact: true }).click()
    assert.equal(
      await p.getByRole('dialog').locator('[data-slot=market-trigger]').getAttribute('data-locale'),
      'en-GB',
    )
    await p.keyboard.press('Escape')
    connected = false
    configured = false
    await p.goto(url + '/#settings')
    await p.reload()
    await p.getByRole('button', { name: 'Rehberi aç' }).click()
    await step(1)
    await p.waitForURL('**/#overview')
    await p.setViewportSize({ width: 360, height: 810 })
    await region.locator('[data-slot=combobox-trigger]').click()
    await p.locator('[role=option][data-value=en]').click()
    await region.getByText('Welcome to FindASO').waitFor()
    await fits()
    await click('Next')
    await step(2)
    await fits()
    await click('Skip this step')
    await step(3)
    await click('Next')
    await step(4)
    await fits()
    await region.getByLabel('Cookie header value').fill(fixture)
    await click('Later')
    await step(5)
    await secret.fill(apiKey)
    await fits()
    await click('Later')
    await step(6)
    await fits()
    await click('Next')
    await step(7)
    await fits()
    await privateValues()
    await click('Next')
    await step(8)
    await fits()
    await click('Finish')
    await region.waitFor({ state: 'hidden' })
    assert.equal(mutations.length, 3)
    // Exercise the remaining legacy profile cases with an explicit Turkish preference.
    await p.addInitScript(() => localStorage.setItem('findaso.language', 'tr'))
    await p.evaluate(() => localStorage.clear())
    counts.keywords = 12
    await p.reload()
    await p.locator('.metrics').waitFor()
    assert.equal(await region.count(), 0)
    // An incomplete pre-modal guide should never lock someone with a search history out.
    await p.evaluate(() => localStorage.setItem('findaso.guide.v1', 'app|US|en-US'))
    const loaded = p.waitForResponse('**/api/v1/ads/session')
    await p.reload()
    await (await loaded).finished()
    await p.locator('.metrics').waitFor()
    await p.getByRole('button', { name: 'Yeni arama', exact: true }).click()
    await p.keyboard.press('Escape')
    assert.equal(await region.count(), 0)
    await p.evaluate(() => localStorage.clear())
    counts.keywords = 0
    await p.reload()
    await step(1)
    await click('Sonraki')
    await click('Bu adımı atla')
    await click('Sonraki')
    await click('Daha sonra')
    await click('Daha sonra')
    await click('Sonraki')
    // An in-flight request must not redirect to a result after navigation.
    await p.locator('#guide-term').fill('notebook')
    await p.route('**/api/v1/searches', async (r) => {
      await p.evaluate(() => history.replaceState(history.state, '', '#overview?from=test'))
      await r.fulfill({ json: { run_id: 902 } })
    })
    await click('Aramayı başlat')
    await p.waitForURL('**/#overview?from=test')
    await click('Sonraki')
    await click('Bitir')
    await region.waitFor({ state: 'hidden' })
    // The optional AI connection may be skipped even when its settings GET is still pending.
    let release
    const blocked = new Promise((resolve) => {
      release = resolve
    })
    await p.route(
      '**/api/v1/settings/openrouter',
      async (r) => {
        await blocked
        await r.fulfill({ json: { storage: true, configured: false } })
      },
      { times: 1 },
    )
    await p.evaluate(() => localStorage.setItem('findaso.guide.v1', 'ai|US|en-US|2'))
    await p.reload()
    await step(5)
    await region.getByRole('button', { name: 'Yükleniyor…' }).waitFor()
    await click('Daha sonra')
    release()
    await step(6)
    await click('Sonraki')
    await click('Sonraki')
    await click('Bitir')
    await region.waitFor({ state: 'hidden' })
    // A first-run profile with no secure storage must still have a way to finish.
    await p.route('**/api/v1/ads/session', (r) => r.fulfill({ json: { storage: false, state: 'none' } }))
    await p.route('**/api/v1/settings/openrouter', (r) =>
      r.fulfill({ json: { storage: false, configured: false } }),
    )
    await p.evaluate(() => localStorage.clear())
    await p.reload()
    await step(1)
    await click('Sonraki')
    await click('Bu adımı atla')
    await click('Sonraki')
    await region.getByText(/oturum saklama kapalı/).waitFor()
    assert.equal(await cookie.count(), 0)
    await click('Sonraki')
    await region.getByText(/API anahtarı saklama kapalı/).waitFor()
    assert.equal(await secret.count(), 0)
    await click('Sonraki')
    await click('Sonraki')
    await click('Sonraki')
    await click('Bitir')
    await region.waitFor({ state: 'hidden' })
    await p.reload()
    await p.locator('.metrics').waitFor()
    assert.equal(await region.count(), 0)
    assert.deepEqual(errors, [])
  } finally {
    await p.close()
  }
}

// Run last because this case creates a real schedule on disposable pgtest.
// Browser fixture workers are paused. No Apple request is sent.
export async function guideExisting(browser, url) {
  const p = await browser.newPage()
  p.setDefaultTimeout(6000)
  await p.addInitScript(() => localStorage.setItem('findaso.language', 'tr'))
  const term = 'guide schedule test'
  const action = (name) => p.locator('.guide').getByRole('button', { name, exact: true }).click()
  try {
    const response = await p.request.post(url + '/api/v1/searches', {
      headers: { 'X-FindASO': '1' },
      data: { term, country: 'US', locale: 'en-US', every_hours: 48, lookup: true },
    })
    assert.equal(response.status(), 200)
    const ticket = await response.json()
    await p.goto(url + '/#overview?guide=1')
    await action('Sonraki')
    await action('Bu adımı atla')
    await action('Sonraki')
    for (let i = 0; i < 3; i++)
      await p
        .locator('.guide')
        .getByRole('button', { name: /^(Sonraki|Daha sonra)$/ })
        .click()
    await p.locator('#guide-term').fill(term)
    await action('Aramayı başlat')
    await action('Bitir')
    await p.waitForURL('**/#result?id=' + ticket.run_id)
    const list = await (await p.request.get(url + '/api/v1/watches')).json()
    const saved = list.find((x) => x.watch_id === ticket.watch_id)
    assert.equal(saved.active, true)
    assert.equal(saved.interval_seconds, 172800)
    assert.equal(saved.auto_lookup, true)
  } finally {
    await p.close()
  }
}

// Exercise the real handler with the local Apple fixture first. Never submit a
// keyword search or add an app before explicit confirmation.
export async function guideFinder(browser, url) {
  const p = await browser.newPage({ viewport: { width: 360, height: 810 } })
  p.setDefaultTimeout(6000)
  const names = []
  const saved = []
  const errors = []
  p.on('pageerror', (err) => errors.push(err.message))
  p.on('request', (req) => {
    if (req.url().endsWith('/apps/find')) names.push(req.postDataJSON())
    if (req.url().endsWith('/searches') && req.method() === 'POST') errors.push('keyword created')
  })
  let finishSave
  const saving = new Promise((resolve) => {
    finishSave = resolve
  })
  await p.route('**/api/v1/apps', async (r) => {
    if (r.request().method() !== 'POST') return r.continue()
    await saving
    saved.push(r.request().postData())
    return r.fulfill({ json: {} })
  })
  await p.route('**/api/v1/ads/session', (r) =>
    r.fulfill({ json: { storage: true, state: 'none', health: 'none', history: [] } }),
  )
  await p.route('https://*.mzstatic.com/**', (r) =>
    r.fulfill({
      contentType: 'image/svg+xml',
      body: '<svg xmlns="http://www.w3.org/2000/svg" width="20" height="20"/>',
    }),
  )
  await p.addInitScript(() => localStorage.setItem('findaso.guide.v1', 'app|AT|en-GB|2'))
  const dialog = p.locator('.guide')
  const field = dialog.locator('#guide-app')
  const button = (name) => dialog.getByRole('button', { name, exact: true })
  const matches = dialog.getByRole('option')
  try {
    await p.goto(url + '/#overview')
    await field.fill('1')
    await field.fill('9007199254740993')
    await p.waitForTimeout(560)
    await field.fill('https://apps.apple.com.invalid/at/app/demo/id999')
    await p.waitForTimeout(560)
    assert.deepEqual(names, [])
    await field.fill('not')
    await field.fill('notes')
    await matches.first().waitFor()
    assert.ok(
      await field.evaluate((el) => {
        const style = getComputedStyle(el)
        return parseFloat(style.paddingLeft) >= 36 && parseFloat(style.paddingRight) >= 36
      }),
      'reserve space for the search and clear icons',
    )
    assert.deepEqual(names, [{ name: 'notes', country: 'AT', locale: 'en-GB' }])
    assert.equal(await matches.count(), 2)
    assert.match(await matches.first().innerText(), /<b>Notes<\/b>/)
    assert.equal(await matches.first().locator('img').count(), 1)
    await matches.first().click()
    assert.equal(await field.inputValue(), '<b>Notes</b>')
    assert.equal(await matches.count(), 0)
    assert.deepEqual(saved, [])
    await button('Clear field').click()
    let release
    const blocked = new Promise((r) => {
      release = r
    })
    let fail = true
    await p.route('**/api/v1/apps/find', async (r) => {
      const { name } = r.request().postDataJSON()
      if (name === 'old') {
        await blocked
        return r.fulfill({ json: [{ track_id: '99', name: 'Old App' }] })
      }
      if (name === 'empty') return r.fulfill({ json: [] })
      if (fail) {
        fail = false
        return r.fulfill({ status: 429, json: { error: 'quota' } })
      }
      return r.fulfill({
        json: [
          { track_id: '82', name: 'Other App', artist: 'Other' },
          { track_id: '9007199254740993', name: 'New App', artist: 'Example Developer' },
        ],
      })
    })
    const old = p.waitForRequest('**/api/v1/apps/find')
    await field.fill('old')
    await old
    await field.fill('empty')
    await dialog.getByText(/No results in this market/).waitFor()
    release()
    await field.fill('new')
    await button('Try again').click()
    await matches.nth(1).waitFor()
    assert.equal(await dialog.getByText('Old App').count(), 0)
    assert.equal(await button('Add and continue').isEnabled(), false)
    assert.ok(await dialog.evaluate((el) => el.scrollWidth <= el.clientWidth + 1))
    await field.press('ArrowDown')
    await field.press('ArrowDown')
    await field.press('Enter')
    assert.equal(await field.inputValue(), 'New App')
    assert.deepEqual(saved, [])
    await button('Add and continue').click()
    assert.equal(await field.isDisabled(), true)
    assert.equal(await button('Clear field').isDisabled(), true)
    finishSave()
    await dialog.getByRole('heading', { name: 'Choose a country and language' }).waitFor()
    await dialog.getByText('New App').waitFor()
    let active = { id: 11, revision: 2, app_id: null, country: null, locale: null, state: 'waiting' }
    const commands = []
    await p.route('**/api/v1/discoveries?*', (r) => r.fulfill({ json: { items: [active] } }))
    await p.route('**/api/v1/discoveries', (r) => {
      commands.push(r.request().postDataJSON())
      return r.fulfill({ json: { id: 12 } })
    })
    await button('Start discovery').click()
    await button('Keep current discovery').click()
    assert.equal(commands.length, 0)
    await button('Previous').click()
    await button('Start discovery').click()
    active = { ...active, revision: 3 }
    await button('Pause and start').click()
    await p.waitForFunction(
      () => document.querySelector('.guide form')?.getAttribute('aria-busy') === 'false',
    )
    assert.equal(commands.length, 0)
    await button('Pause and start').click()
    await dialog.getByRole('heading', { name: 'See keyword popularity' }).waitFor()
    assert.equal(commands.length, 1)
    assert.equal(commands[0].stop_revision, 3)
    assert.equal(commands[0].stop_id, 11)
    await dialog.getByText('9007199254740993').first().waitFor()
    assert.deepEqual(saved, ['{"ids":[9007199254740993]}'])
    assert.deepEqual(errors, [])
  } finally {
    await p.close()
  }
}
