import assert from 'node:assert/strict'

export async function loopTarget(p, url, en, snapshot = async () => {}) {
  const button = (name) => p.getByRole('button', { name, exact: true })
  const target = button(en ? 'Discovery target' : 'Keşif hedefi')
  const progress = button(en ? 'Country and language' : 'Ülke ve dil')
  const apply = button(en ? 'Apply' : 'Uygula')
  const seed = p.getByLabel(en ? 'Seed keyword' : 'Başlangıç kelimesi', { exact: true })
  const submit = button(en ? 'Search keywords' : 'Kelime ara')
  const jp = { mode: 'market', country: 'JP', locale: 'ja' }
  const br = { mode: 'market', country: 'BR', locale: 'en-GB' }
  let selected = { mode: 'all' },
    enabled = false,
    empty = true
  const posts = [],
    requests = []
  await p.route('**/api/v1/discovery-loop*', async (r) => {
    const req = r.request()
    if (req.method() === 'POST') {
      const body = req.postDataJSON()
      posts.push(body)
      if (body.target) selected = body.target
      enabled = body.enabled
      return r.fulfill({ json: { enabled, target: selected } })
    }
    const params = new URL(req.url()).searchParams
    const country = params.get('country'),
      locale = params.get('locale')
    const match = selected.mode === 'all' || (country === selected.country && locale === selected.locale)
    return r.fulfill({
      json: {
        country,
        locale,
        enabled,
        target: selected,
        in_scope: match,
        stage: 'idle',
        wait_reason: match ? '' : 'outside_target',
        needs_seed: match && country === 'JP' && empty,
        generation: 0,
        word_count: 0,
        searched: 0,
        reused: 0,
        zero: 0,
        failed: 0,
        next_round_words: 0,
        pending_first10: 0,
        pending_background: 0,
        pending_groups: 0,
        missing_lookups: 0,
        missing_subtitles: 0,
        completed_searches_24h: 0,
        new_page_jobs_24h: 0,
        new_page_jobs_per_search_24h: null,
        updated_at: '2026-12-25T10:00:00Z',
      },
    })
  })
  await p.route('**/api/v1/searches', (r) => {
    const req = r.request()
    requests.push({ body: req.postDataJSON(), key: req.headers()['idempotency-key'] })
    if (requests.length === 2) return r.fulfill({ status: 503, json: { error: 'offline' } })
    return r.fulfill({ json: { run_id: 800 + requests.length } })
  })
  await p.route('**/api/v1/search-receipts/*', (r) =>
    r.fulfill({
      json: { found: true, run_id: 802, country: 'JP', locale: 'ja', term: '画像編集', lookup: false },
    }),
  )
  await p.route('**/api/v1/searches/80*', (r) => {
    const id = Number(r.request().url().split('/').pop())
    if (id === 803) empty = false
    return r.fulfill({
      json: {
        run_id: id,
        country: 'JP',
        locale: 'ja',
        state: id === 802 ? 'failed' : 'done',
        result_count: id === 801 ? 0 : id === 803 ? 1 : null,
      },
    })
  })
  async function pick(control, code, locale) {
    await control.click()
    const box = p.getByLabel(en ? 'Search by country, language or code' : 'Ülke, dil veya kod ara', {
      exact: true,
    })
    if (code) await box.fill(code)
    await p.locator('[role="option"][data-country="' + code + '"]').click()
    if (locale) await p.locator('[role="option"][data-locale="' + locale + '"]').click()
    else if (await box.isVisible()) await box.press('Escape')
    await box.waitFor({ state: 'hidden' })
    assert.equal(await control.getAttribute('data-country'), code)
  }
  await p.goto(url + '/#discover')
  await pick(target, 'BR', 'en-GB')
  assert.equal(posts.length,0)
  await pick(target,'JP')
  assert.equal(await target.getAttribute('data-locale'),'ja')
  await seed.waitFor()
  await seed.fill('a')
  assert.equal(await submit.isDisabled(), true)
  await seed.fill('写真編集')
  await snapshot('-seed')
  await submit.click()
  await p
    .getByText(
      en ? 'No apps found. Try another keyword.' : 'Uygulama bulunamadı. Başka bir kelime deneyin.',
      { exact: true },
    )
    .waitFor()
  assert.deepEqual(requests[0].body, {
    term: '写真編集',
    country: 'JP',
    locale: 'ja',
    every_hours: 0,
    lookup: false,
  })
  assert.match(requests[0].key, /^[0-9a-f-]{36}$/)
  await seed.fill('画像編集')
  await submit.click()
  await button(en ? 'Retry' : 'Yeniden dene').waitFor()
  // A filter change and a draft must not lose an unconfirmed submission.
  await pick(target, 'BR')
  await seed.waitFor({ state: 'hidden' })
  await pick(target, 'JP')
  await seed.fill('画像編集')
  const receipt = p.waitForRequest('**/search-receipts/*')
  await submit.click()
  assert.ok((await receipt).url().endsWith('/' + requests[1].key))
  await p
    .getByText(en ? 'The search could not finish. Try again.' : 'Arama tamamlanamadı. Yeniden deneyin.', {
      exact: true,
    })
    .waitFor()
  assert.equal(requests.length, 2)
  await button(en ? 'Retry' : 'Yeniden dene').click()
  await seed.waitFor({ state: 'hidden' })
  assert.notEqual(requests[1].key, requests[2].key)
  await pick(target, '')
  await snapshot('-all')
  assert.equal(posts.length,0)
  assert.equal(await target.getAttribute('data-country'),'')
  assert.ok(await p.evaluate(() => document.documentElement.scrollWidth <= innerWidth))
}

export async function targetCases(browser, url) {
  for (const en of [false, true]) {
    const p = await browser.newPage({
      viewport: en ? { width: 390, height: 844 } : { width: 1370, height: 900 },
      hasTouch: en,
    })
    p.setDefaultTimeout(5000)
    const errors = []
    p.on('pageerror', (e) => errors.push(e.message))
    try {
      await p.addInitScript((lang) => localStorage.setItem('findaso.language', lang), en ? 'en' : 'tr')
      await loopTarget(p, url, en)
      assert.deepEqual(errors, [])
    } finally {
      await p.close()
    }
  }
}
