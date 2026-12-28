import { marketButton, marketChoice } from './market.mjs'
import assert from 'node:assert/strict'
import { setTimeout as delay } from 'node:timers/promises'

// panel.test.mjs has already verified the isolated server and started Chromium.
export async function asyncPanel(browser, url) {
  const app = {
    track_id: '501',
    name: 'Sample',
    market_country: 'AT',
    market_locale: 'de-DE',
    tracked_keywords: 0,
    ranked_keywords: 2,
    top_10_keywords: 1,
  }
  const dash = await (await fetch(url + '/api/v1/dashboard')).json()
  function mockRankHistory(p, rows) {
    return p.route('**/api/v1/apps/501/ranks?*', (r) => {
      const q = new URL(r.request().url()).searchParams
      const filtered = rows.filter(
        (row) =>
          (!q.get('country') || row.country === q.get('country')) &&
          (!q.get('locale') || row.locale === q.get('locale')) &&
          (!q.has('max_difficulty') ||
            (row.difficulty_score != null && row.difficulty_score <= Number(q.get('max_difficulty')))) &&
          (!q.has('unknown_difficulty') || row.difficulty_score == null),
      )
      return r.fulfill({ json: filtered })
    })
  }
  async function scenario(test) {
    const p = await browser.newPage({ timezoneId: 'UTC' })
    const errors = []
    p.on('pageerror', (e) => errors.push(e.message))
    p.setDefaultTimeout(5000)
    const button = (name) => p.getByRole('button', { name, exact: true })
    try {
      await p.route('**/*', (r) =>
        r
          .request()
          .url()
          .startsWith(url + '/')
          ? r.continue()
          : r.abort(),
      )
      await p.route('**/api/v1/dashboard', (r) => r.fulfill({ json: { ...dash, apps: [app] } }))
      await p.route('**/api/v1/apps/501/detail?*', (r) => r.fulfill({ json: { metadata: null } }))
      await p.route('**/api/v1/settings/openrouter', (r) =>
        r.fulfill({ json: { model: 'test/model', storage: true, configured: true } }),
      )
      await test(p, button)
      assert.deepEqual(errors, [])
    } finally {
      await p.close()
    }
  }

  await scenario(async (p, button) => {
    // A → B → A. Finish the three POSTs in reverse order.
    const replies = []
    const captured = Promise.withResolvers()
    const jobs = []
    await p.route('**/api/v1/apps/501/lookup/once', async (r) => {
      await new Promise((resolve) => {
        replies.push(async (id) => {
          await r.fulfill({ json: { track_id: '501', lookup_run_id: id } })
          resolve()
        })
        if (replies.length === 3) captured.resolve()
      })
    })
    await p.route('**/api/v1/lookups/*', (r) => {
      jobs.push(r.request().url().split('/').pop())
      return r.fulfill({
        json: { state: 'failed', country: 'AT', locale: 'de-DE', apps: [{ track_id: '501' }] },
      })
    })
    await p.goto(url + '/#app?id=501&country=US&locale=en-US')
    await button('Günlük takip').waitFor()
    assert.equal(await button('Sorgula').count(), 0)
    await delay(350)
    assert.equal(replies.length, 0)
    for (const locale of ['de-DE', 'en-GB', 'de-DE']) {
      const sent = p.waitForRequest('**/api/v1/apps/501/lookup/once')
      await marketChoice(p, 'AT', locale)
      assert.deepEqual((await sent).postDataJSON(), { country: 'AT', locale })
    }
    // Playwright emits the request before dispatching its route handler.
    await Promise.race([captured.promise, delay(3000)])
    assert.equal(replies.length, 3)
    await replies[2](773)
    await p.getByText('Başarısız', { exact: true }).waitFor()
    await button('Değişiklikler').click()
    for (const i of [1, 0]) {
      const received = p.waitForResponse('**/api/v1/apps/501/lookup/once')
      await replies[i](771 + i)
      await (await received).finished()
      await p.evaluate(
        () => new Promise((resolve) => requestAnimationFrame(() => requestAnimationFrame(resolve))),
      )
      assert.equal(await button('Değişiklikler').getAttribute('aria-pressed'), 'true')
      assert.match(await p.locator('main').innerText(), /Lookup #773/)
      assert.deepEqual(jobs, ['773'])
    }
    // An accepted request can fail in the worker. Retry without changing the market.
    await p.route('**/api/v1/apps/501/lookup/once', (r) =>
      r.fulfill({ json: { track_id: '501', lookup_run_id: 774 } }),
    )
    await p.route('**/api/v1/lookups/774', (r) =>
      r.fulfill({ json: { state: 'done', country: 'AT', locale: 'de-DE', apps: [{ track_id: '501' }] } }),
    )
    const sent = p.waitForRequest('**/api/v1/apps/501/lookup/once')
    const done = p.waitForResponse('**/api/v1/lookups/774')
    await button('Tekrar dene').click()
    assert.deepEqual((await sent).postDataJSON(), { country: 'AT', locale: 'de-DE' })
    await done
    await p.getByText('Lookup #774').waitFor({ state: 'hidden' })
    await button('Tekrar dene').waitFor({ state: 'hidden' })
    assert.doesNotMatch(await p.locator('main').innerText(), /Lookup #773/)
  })

  await scenario(async (p, button) => {
    // Losing the dashboard and the model list must not discard a draft or persist the key.
    const offline = (r) => r.fulfill({ status: 503, json: { error: 'offline' } })
    await p.route('**/api/v1/settings/openrouter/models', offline)
    await p.goto(url + '/#settings')
    const model = p.getByRole('textbox', { name: 'Keşif modeli' })
    const key = p.getByLabel('API anahtarı', { exact: true })
    await model.fill('fixture/draft')
    await key.fill('synthetic-in-memory-only')
    await p.route('**/api/v1/dashboard', offline, { times: 1 })
    await p.evaluate(() => window.dispatchEvent(new Event('panel-reload')))
    await button('Tekrar dene').waitFor()
    assert.equal(await model.inputValue(), 'fixture/draft')
    assert.equal(await key.inputValue(), 'synthetic-in-memory-only')
    await p.route('**/api/v1/settings/openrouter/models', (r) => r.fulfill({ json: [] }))
    await button('Tekrar dene').click()
    await button('Tekrar dene').waitFor({ state: 'hidden' })
    await button('Listeden seç').waitFor()
    assert.equal(await model.inputValue(), 'fixture/draft')
    assert.equal(await key.inputValue(), 'synthetic-in-memory-only')
    assert.equal(
      await p.evaluate(() =>
        JSON.stringify([localStorage, sessionStorage]).includes('synthetic-in-memory-only'),
      ),
      false,
    )
  })

  await scenario(async (p, button) => {
    const rankings = [
      { term: 'notes', country: 'AT', locale: 'de-DE', position: 1 },
      { term: 'notes', country: 'DE', locale: 'de-DE', position: 10 },
      { term: 'journal', country: 'AT', locale: 'en-GB', position: 11 },
      { term: 'archive', country: 'DE', locale: 'en-GB', position: null, last_seen_position: 4 },
    ].map((r, i) => ({ ...r, run_id: 100 + i, result_count: 50 }))
    const posts = []
    p.on('request', (req) => {
      if (req.method() === 'POST') posts.push(req.url())
    })
    await p.route('**/api/v1/searches', async (r) => {
      assert.deepEqual(r.request().postDataJSON(), {
        term: 'journal',
        country: 'AT',
        locale: 'en-GB',
        every_hours: 24,
        lookup: false,
        start_only: true,
      })
      rankings[2].interval_seconds = 86400
      return r.fulfill({ json: { run_id: 102, source: 'cache' } })
    })
    await p.route('**/api/v1/apps/501/rankings', (r) => r.fulfill({ json: rankings }))
    await mockRankHistory(p, rankings)
    await p.goto(url + '/#apps')
    const top = p.locator('.apps-table tbody td:nth-child(4) button')
    assert.equal((await top.innerText()).trim(), '1')
    const firstDetail = p.waitForRequest('**/api/v1/apps/501/detail?*')
    await top.click()
    await p.waitForURL('**/#app?id=501&country=AT&locale=de-DE&top10=1')
    const detailMarket = new URL((await firstDetail).url()).searchParams
    assert.equal(detailMarket.get('country'), 'AT')
    assert.equal(detailMarket.get('locale'), 'de-DE')
    const removeRank = button('Sıra ≤ 10 filtresini kaldır')
    await removeRank.waitFor()
    assert.equal(await p.getByRole('checkbox', { name: 'Yalnızca ilk 10' }).count(), 0)
    assert.equal(await button('Sıralamalar').getAttribute('aria-pressed'), 'true')
    assert.equal(await marketButton(p).getAttribute('data-country'), '')
    assert.equal(await marketButton(p).getAttribute('data-locale'), '')
    const terms = p.locator('main tbody td:first-child button')
    await terms.first().waitFor()
    assert.deepEqual(await terms.allTextContents(), ['notes', 'notes'])
    assert.deepEqual(await p.locator('main tbody .rank').allTextContents(), ['#1', '#10'])
    await marketChoice(p, 'AT')
    assert.deepEqual(await terms.allTextContents(), ['notes'])
    await marketChoice(p, 'AT', 'en-GB')
    assert.equal(await terms.count(), 0)
    // The shortcut's Top 10 filter belongs to Rankings, even after a market change.
    await button('Görünüm geçmişi').click()
    await terms.first().waitFor()
    assert.deepEqual(await terms.allTextContents(), ['journal'])
    await button('Sıralamalar').click()
    await p.getByText('Kayıtlı aramalarda eşleşme yok.').waitFor()
    await removeRank.waitFor()
    await button('Filtreler').click()
    const upper = p.getByLabel('Sıra üst sınırı')
    assert.equal(await upper.inputValue(), '10')
    await upper.fill('11')
    await button('Uygula').click()
    await terms.first().waitFor()
    assert.deepEqual(await terms.allTextContents(), ['journal'])
    await button('Sıra ≤ 11 filtresini kaldır').click()
    await button('Görünüm geçmişi').click()
    await terms.first().waitFor()
    await button('Sıralamalar').click()
    await terms.first().waitFor()
    assert.equal(await removeRank.count(), 0)
    assert.deepEqual(await terms.allTextContents(), ['journal'])
    await marketChoice(p, '', 'en-GB')
    assert.deepEqual(await terms.allTextContents(), ['journal', 'archive'])
    await button('Filtreler').click()
    await p.getByLabel('Sıra değeri yok').check()
    await button('Uygula').click()
    assert.deepEqual(await terms.allTextContents(), ['archive'])
    await p.getByRole('button', { name: /Sıra .* filtresini kaldır/ }).click()
    assert.deepEqual(await terms.allTextContents(), ['journal', 'archive'])
    await button('Takip et').first().click()
    await button('Takibi düzenle').waitFor()
    assert.equal(await p.getByRole('dialog').count(), 0)
    assert.deepEqual(posts, [url + '/api/v1/searches'])
  })

  // All four tabs share one header control. Only the two local tables accept wildcards.
  await scenario(async (p, button) => {
    const rows = [
      { term: 'notizen', country: 'AT', locale: 'de-DE' },
      { term: 'notes', country: 'AT', locale: 'en-GB' },
      { term: 'diário', country: 'BR', locale: 'pt-BR' },
    ].map((r, i) => ({ ...r, position: i + 1, difficulty_score: [0, null, 13][i], run_id: 40 + i }))
    const lookups = []
    await p.route('**/api/v1/apps/501/rankings', (r) => r.fulfill({ json: rows }))
    await mockRankHistory(p, rows)
    await p.route('**/api/v1/apps/501/changes?*', (r) => r.fulfill({ json: { changes: [] } }))
    await p.route('**/api/v1/apps/501/lookup/once', (r) => {
      lookups.push(r.request().postDataJSON())
      return r.fulfill({ json: { track_id: '501', lookup_run_id: 886 + lookups.length } })
    })
    await p.route('**/api/v1/lookups/*', (r) =>
      r.fulfill({ json: { state: 'done', ...lookups.at(-1), apps: [{ track_id: '501' }] } }),
    )
    async function checkMarket(country, locale, allowAll) {
      const trigger = marketButton(p)
      await trigger.waitFor()
      assert.equal(await trigger.count(), 1)
      assert.equal(await p.locator('.store-header [data-slot="market-trigger"]').count(), 1)
      assert.equal(await trigger.getAttribute('data-country'), country)
      assert.equal(await trigger.getAttribute('data-locale'), locale)
      await trigger.click()
      const input = p.getByLabel('Ülke, dil veya kod ara', { exact: true })
      await input.waitFor()
      assert.equal(await p.locator('[role=option][data-country=""]').count(), Number(allowAll))
      assert.equal(await p.locator('[role=option][data-locale=""]').count(), Number(allowAll))
      await input.press('Escape')
      await input.waitFor({ state: 'hidden' })
    }
    const terms = p.locator('main tbody td:first-child button')
    await p.goto(url + '/#app?id=501&country=AT&locale=de-DE')
    await checkMarket('AT', 'de-DE', false)
    await button('Sıralamalar').click()
    await checkMarket('AT', 'de-DE', true)
    await terms.first().waitFor()
    assert.deepEqual(await terms.allTextContents(), ['notizen'])
    await marketChoice(p, 'AT', '')
    assert.deepEqual(await terms.allTextContents(), ['notizen', 'notes'])
    await button('Görünüm geçmişi').click()
    await checkMarket('AT', '', true)
    await terms.first().waitFor()
    assert.deepEqual(await terms.allTextContents(), ['notizen', 'notes'])
    await marketChoice(p, '')
    await terms.nth(2).waitFor()
    assert.deepEqual(await terms.allTextContents(), ['notizen', 'notes', 'diário'])
    await button('Filtreler').click()
    await p.getByLabel('Zorluk üst sınırı').fill('0')
    await button('Uygula').click()
    await terms.first().waitFor()
    assert.deepEqual(await terms.allTextContents(), ['notizen'])
    await button('Filtreler').click()
    await p.getByLabel('Zorluk değeri yok').check()
    await button('Uygula').click()
    await terms.first().waitFor()
    assert.deepEqual(await terms.allTextContents(), ['notes'])
    await p.getByRole('button', { name: /Zorluk .* filtresini kaldır/ }).click()
    await terms.nth(2).waitFor()
    assert.deepEqual(await terms.allTextContents(), ['notizen', 'notes', 'diário'])
    await button('Değişiklikler').click()
    await checkMarket('AT', 'de-DE', false)
    await button('Sıralamalar').click()
    await checkMarket('', '', true)
    await marketChoice(p, 'BR', 'pt-BR')
    await button('Görünüm geçmişi').click()
    await checkMarket('BR', 'pt-BR', true)
    await terms.first().waitFor()
    assert.deepEqual(await terms.allTextContents(), ['diário'])
    await delay(350)
    assert.deepEqual(lookups, [])
    const changes = p.waitForRequest('**/api/v1/apps/501/changes?*')
    const done = p.waitForResponse('**/api/v1/lookups/887')
    await button('Değişiklikler').click()
    const br = { country: 'BR', locale: 'pt-BR' }
    assert.deepEqual(Object.fromEntries(new URL((await changes).url()).searchParams), br)
    await done
    await button('Ayrıntılar').click()
    await checkMarket('BR', 'pt-BR', false)
    const store = p.getByRole('link', { name: 'App Store’da aç' })
    assert.equal(await store.getAttribute('href'), 'https://apps.apple.com/br/app/id501')
    const updated = p.waitForResponse('**/api/v1/lookups/888')
    await marketChoice(p, 'AT', 'en-GB')
    await updated
    await button('Sıralamalar').click()
    await terms.first().waitFor()
    assert.deepEqual(await terms.allTextContents(), ['notes'])
    assert.deepEqual(lookups, [br, { country: 'AT', locale: 'en-GB' }])
  })

  // A GET slower than the polling period must complete without being superseded.
  await Promise.all(
    ['search', 'discovery'].map((kind) =>
      scenario(async (p) => {
        const search = kind === 'search'
        const route = search ? '**/api/v1/searches/108' : '**/api/v1/discoveries?*'
        const slow = search ? 3000 : 3300
        let reads = 0,
          active = 0,
          peak = 0,
          aborted = 0
        p.on('requestfailed', (req) => {
          if (req.url().includes(search ? '/searches/108' : '/discoveries?')) aborted++
        })
        await p.route('**/api/v1/discoveries/501/results?*',r=>r.fulfill({json:{items:[],total:0}}))
        await p.route(route, async (r) => {
          const state = ++reads === 1 ? 'queued' : 'done'
          peak = Math.max(peak, ++active)
          if (search && reads === 2) {
            await r.fulfill({ status: 503, json: { error: 'test-unavailable' } })
            active--
            return
          }
          if (state === 'done') await delay(slow)
          const json = search
            ? {
                run_id: 108,
                term: 'slow search',
                country: 'AT',
                locale: 'de-DE',
                state,
                result_count: 0,
                results: [],
              }
            : {total:1,items:[{id:501,app_id:501,results:0,progress:0,state:state==='queued'?'running':'paused',phase:'metadata'}]}
          await r.fulfill({ json })
          active--
        })
        await p.goto(url + (search ? '/#result?id=108' : '/#discover?id=501&country=AT&locale=de-DE'))
        await p.getByText(search ? 'Bekliyor' : 'Uygulama ayrıntıları bekleniyor', { exact: true }).waitFor()
        await p.getByText(search ? 'Tamamlandı' : 'Durduruldu').waitFor({ timeout: 14000 })
        await delay(3300)
        assert.deepEqual({ reads, peak, aborted }, { reads: search ? 3 : 2, peak: 1, aborted: 0 })
      }),
    ),
  )
}
