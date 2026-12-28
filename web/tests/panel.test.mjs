import { marketButton, marketChoice, marketPicker } from './market.mjs'
import { mcpSetup } from './mcp-setup.mjs'
import { guide, guideExisting, guideFinder } from './guide.mjs'
import { test } from 'node:test'
import { readLifecycle } from './read-lifecycle.mjs'
import { loopFeedback } from './loop-feedback.mjs'
import { targetCases } from './loop-target.mjs'
import { pagination } from './pagination.mjs'
import { firstSeen } from './first-seen.mjs'
import { progressReason } from './progress-reason.mjs'
import { asyncPanel } from './async-panel.mjs'
import { menuChart } from './menu-chart.mjs'
import { searchInsights } from './search-insights.mjs'
import assert from 'node:assert/strict'
import { chromium } from 'playwright'

const url = 'http://127.0.0.1:8098'
test('React interacts only with the isolated test server', async (t) => {
  const check = await fetch(url + '/api/v1/status')
  assert.equal(check.headers.get('X-FindASO-Test'), 'pgtest')
  t.after(() => fetch(url + '/__test_done', { method: 'POST', headers: { 'X-FindASO': '1' } }))
  const raw = await chromium.launch()
  t.after(() => raw.close())
  const upgrade = await raw.newPage()
  await upgrade.addInitScript(() => {
    localStorage.setItem('openaso.language', 'tr')
    localStorage.setItem('openaso.guide.v1', 'done')
    localStorage.setItem('openaso.githubStar.v1', '1')
    localStorage.setItem('findaso.language', 'en')
    sessionStorage.setItem('openaso.guide.app', '42')
  })
  await upgrade.goto(url + '/#settings')
  await upgrade.getByRole('heading', {name: 'Settings', exact: true}).waitFor()
  assert.equal(await upgrade.title(), 'Settings · FindASO')
  assert.deepEqual(await upgrade.evaluate(() => [
    localStorage.getItem('findaso.language'), localStorage.getItem('findaso.guide.v1'),
    localStorage.getItem('findaso.githubStar.v1'), sessionStorage.getItem('findaso.guide.app'),
    sessionStorage.getItem('openaso.guide.app')
  ]), ['en', 'done', '1', '42', null])
  await upgrade.close()
  await mcpSetup(raw, url)
  await guide(raw, url)
  await guideFinder(raw, url)
  // Other panel cases exercise a returning user, independently of the first-run dialog.
  const browser = {
    async newPage(options) {
      const p = await raw.newPage(options)
      await p.addInitScript(() => {
        localStorage.setItem('findaso.guide.v1', 'done')
        if (!localStorage.getItem('findaso.language')) localStorage.setItem('findaso.language', 'tr')
      })
      return p
    },
  }
  await pagination(browser, url)
  await marketPicker(browser, url)
  await asyncPanel(browser, url)
  await menuChart(browser, url)
  await searchInsights(browser, url)
  await readLifecycle(browser, url)
  await loopFeedback(browser, url)
  await targetCases(browser, url)
  await firstSeen(browser, url)
  await progressReason(browser, url)
  const p = await browser.newPage({ viewport: { width: 1370, height: 900 }, timezoneId: 'UTC' })
  p.setDefaultTimeout(5000)
  const errors = []
  p.on('pageerror', (e) => errors.push(e.message))
  p.on('console', (e) => {
    if (e.type() === 'error' && !e.text().includes('404')) errors.push(e.text())
  })
  const button = (name) => p.getByRole('button', { name, exact: true })
  const nav = async (key) => p.locator('nav a[href="#' + key + '"]').click()
  const trigger = (name) => p.locator('[data-slot="combobox-trigger"][aria-label="'+name+'"]')
  const storefront = marketButton(p)
  const pick = async (name,query,value,flag) => {
   await trigger(name).click()
   const search=p.getByLabel(name+' içinde ara',{exact:true})
   await search.fill(query)
   const choice=p.getByRole('option').and(p.locator('[data-value="'+value+'"]'))
   if (flag) await choice.locator('.flag').filter({ hasText: flag }).waitFor()
   if(value==='en-GB'){
    await choice.waitFor()
    await search.press('ArrowDown')
    await search.press('Enter')
   } else await choice.click()
   await search.waitFor({state:'hidden'})
   assert.equal(await trigger(name).getAttribute('data-value'),value)
   if (flag) await trigger(name).locator('.flag').filter({ hasText: flag }).waitFor()
  }
  const read = async (path) => (await fetch(url + '/api/v1' + path)).json()
  const checkLoop=async(start,stop)=>{
    await button(start).click()
    await button(stop).click()
    await button(stop).waitFor({state:'hidden'})
    assert.equal((await read('/discovery-loop?country=BR&locale=pt-BR')).enabled,false)
  }
  await p.goto(url)
  const trackedApps = p.locator('section').filter({ has: p.getByRole('heading', { name: 'İzlenen uygulamalar', exact: true }) })
  await trackedApps.getByText('İzlenen uygulama yok.', { exact: true }).waitFor()
  await trackedApps.getByRole('button', { name: 'Uygulama ekle', exact: true }).click()
  await p.locator('input[name=ids]').fill('9007199254740993')
  await button('Listeye ekle').click()
  await button('Kelime keşfet').waitFor()
  assert.match(p.url(), /id=9007199254740993&/)
  await p.getByText(/arşivde kayıt yok/).waitFor()
  await button('Kelime keşfet').click()
  await button('Keşfi başlat').waitFor()
  await trigger('Uygulama').click()
  await p.getByRole('option').locator('.app-icon').first().waitFor()
  await p.keyboard.press('Escape')
  await marketChoice(p, 'AT', undefined, 'avusturya','🇦🇹')
  assert.equal(await storefront.getAttribute('data-locale'),'de-DE')
  await marketChoice(p, await storefront.getAttribute('data-country'), 'en-GB')
  const amount = p.locator('input[name=limit]')
  assert.equal(await amount.count(),0)
  await button('Keşfi başlat').click()
  await button('Keşfi durdur').waitFor()
  const discoveryPath='/discoveries?limit=20&offset=0'
  const active=(await read(discoveryPath)).items[0]
  assert.equal(active.locale,'en-GB')
  assert.equal(active.country,'AT')
  await button('Keşfi başlat').click()
  await button('Vazgeç').click()
  assert.equal((await read(discoveryPath)).items.length,1)
  await button('Keşfi durdur').click()
  await button('Devam et').click()
  await button('Keşfi durdur').waitFor()
  await button('Sil #'+active.id).click()
  await button('Keşfi sil').click()
  await button('Keşfi durdur').waitFor({state:'hidden'})
  assert.equal((await read(discoveryPath)).items.length,0)
  await nav('overview')
  await button('Yeni arama').click()
  assert.equal(await p.getByLabel('Düzenli takip et').count(), 0)
  assert.equal(await amount.count(), 0)
  const keyword = p.locator('input[name=term]')
  await keyword.fill('ISIK İLAÇ CAFE\u0301')
  assert.equal(await keyword.evaluate((el) => getComputedStyle(el).textTransform), 'lowercase')
  await storefront.click()
  const countrySearch=p.getByLabel('Ülke, dil veya kod ara',{exact:true})
  await countrySearch.fill('bilinmeyen-test')
  await p.getByText('Sonuç bulunamadı.',{exact:true}).waitFor()
  await countrySearch.press('Escape')
  await countrySearch.waitFor({state:'hidden'})
  await p.getByRole('dialog').waitFor()
  await marketChoice(p, 'TR', undefined, 'turkiye','🇹🇷')
  await marketChoice(p, await storefront.getAttribute('data-country'), 'tr')
  await keyword.blur()
  assert.equal(await keyword.inputValue(), 'ısık ilaç café')
  await marketChoice(p, await storefront.getAttribute('data-country'), 'en-GB')
  assert.equal(await keyword.inputValue(), 'isik i\u0307laç café')
  await button('Vazgeç').click()
  await nav('tracking')
  await button('Yeni takip').click()
  await keyword.fill('1')
  assert.ok(await button('Takibi başlat').isDisabled())
  await p.getByText('Anahtar kelime en az 2 harf veya rakam içermeli.').waitFor()
  await keyword.fill('SYNTHETIC Notes')
  assert.equal(await p.getByLabel('Düzenli takip et').count(), 0)
  assert.equal(await amount.count(), 0)
  await p.locator('input[name=interval]').fill('48')
  await p.locator('input[name=lookup]').check()
  const sent = p.waitForRequest((req) => req.method() === 'POST' && req.url().endsWith('/api/v1/searches'))
  await button('Takibi başlat').click()
  const searchBody = (await sent).postDataJSON()
  assert.equal(searchBody.term, 'synthetic notes')
  assert.equal('limit' in searchBody, false)
  await p.getByRole('heading', { name: 'synthetic notes' }).waitFor()
  assert.equal(p.url().includes('limit='), false)
  assert.equal((await read('/watches'))[0].interval_seconds, 172800)
  assert.equal((await read('/watches'))[0].term, 'synthetic notes')
  await button('Takibi düzenle').click()
  await button('Takibi güncelle').waitFor()
  await keyword.fill('SYNTHETIC NOTES')
  await button('Takibi güncelle').waitFor()
  assert.equal(await p.locator('input[name=interval]').inputValue(), '48')
  assert.equal(await amount.count(), 0)
  assert.equal('requested_limit' in (await read('/watches'))[0], false)
  assert.equal(await p.locator('input[name=lookup]').isChecked(), true)
  assert.equal(await button('Vazgeç').count(), 0)
  p.once('dialog', d=>d.dismiss())
  await button('İzlemeyi durdur').click()
  assert.equal((await read('/watches'))[0].active, true)
  await p.keyboard.press('Escape')
  await keyword.waitFor({state:'hidden'})
  await nav('searches')
  let confirmation
  p.once('dialog', d => {
    confirmation = d.message()
    return d.dismiss()
  })
  await button('Aramayı sil').click()
  assert.match(confirmation, /synthetic notes.*US.*en-US/)
  assert.equal((await read('/watches'))[0].hidden_from_searches, false)
  p.once('dialog', d => d.accept())
  await button('Aramayı sil').click()
  await p.getByText('Arama bulunamadı.', {exact: true}).waitFor()
  const quick = p.getByRole('dialog', {name: 'Hızlı arama'})
  const quickRow = quick.getByRole('button', {name: /^synthetic notes · .+ · en-US$/})
  const quickLoaded = p.waitForResponse('**/api/v1/watches?view=quick*')
  await p.keyboard.press('Control+k')
  await (await quickLoaded).finished()
  const quickSearch=p.waitForResponse('**/api/v1/watches?view=quick&q=synthetic&limit=5')
  await quick.getByRole('textbox').fill('synthetic')
  assert.equal((await (await quickSearch).json()).items.length,0)
  assert.equal(await quickRow.count(), 0)
  await p.keyboard.press('Escape')
  await p.reload()
  await p.getByText('Arama bulunamadı.', {exact: true}).waitFor()
  const hidden = (await read('/watches'))[0]
  assert.equal(hidden.hidden_from_searches, true)
  assert.equal(hidden.active, true)
  assert.equal(hidden.auto_lookup, true)
  await nav('tracking')
  await button('Takibi kaldır').waitFor()
  assert.deepEqual((await p.locator('main th').allTextContents()).slice(0,6),
    ['Anahtar kelime', 'Popülerlik', 'Sıra', 'Zorluk', 'Ülke', 'Dil'])
  await nav('searches')
  await button('Yeni arama').click()
  await keyword.fill('synthetic notes')
  await button('Ara').click()
  await p.getByRole('heading', {name: 'synthetic notes'}).waitFor()
  const restored = (await read('/watches'))[0]
  assert.equal(restored.hidden_from_searches, false)
  assert.equal(restored.last_run_id, hidden.last_run_id)
  await p.keyboard.press('Control+k')
  await quickRow.waitFor()
  await p.keyboard.press('Escape')
  await quick.waitFor({state: 'hidden'})
  await nav('tracking')
  await p.getByPlaceholder('Kelime ara', { exact: true }).fill('SYNTHETIC')
  await p.getByText('synthetic notes', { exact: true }).waitFor()
  assert.equal(await storefront.locator('.flag').count(), 0)
  await marketChoice(p, 'US', undefined, 'us','🇺🇸')
  p.once('dialog', (d) => d.dismiss())
  await button('Takibi kaldır').click()
  assert.equal((await read('/watches'))[0].active, true)
  p.once('dialog', (d) => d.accept())
  await button('Takibi kaldır').click()
  await p.getByText('Bu filtrede düzenli takip yok.').waitFor()
  const archived = (await read('/watches'))[0]
  assert.equal(archived.active, false)
  assert.equal(archived.interval_seconds, 0)
  assert.equal(archived.auto_lookup, false)
  // Both entry points start a daily watch in place without re-enabling Lookup.
  for (const screen of ['searches','result']) {
    await nav('searches')
    await p.getByText('synthetic notes', { exact: true }).waitFor()
    if (screen==='result') {
      await button('Sonuçlar').click()
      await p.waitForURL('**/#result?id=*')
    }
    const here = p.url()
    const saved = p.waitForRequest(req=>req.method()==='POST'&&req.url().endsWith('/api/v1/searches'))
    await button('Takip et').click()
    assert.deepEqual((await saved).postDataJSON(),{
      term:'synthetic notes',country:'US',locale:'en-US',every_hours:24,lookup:false,start_only:true,
    })
    await button('Takibi düzenle').waitFor()
    assert.equal(p.url(),here)
    assert.equal(await p.getByRole('dialog').count(),0)
    const [daily]=await read('/watches')
    assert.equal(daily.interval_seconds,86400)
    assert.equal(daily.active,true)
    assert.equal(daily.auto_lookup,false)
    assert.equal(daily.last_run_id,archived.last_run_id)
    if (screen==='result') await nav('tracking')
    await button('Takibi düzenle').click()
    await button('İzlemeyi durdur').waitFor()
    assert.equal(await button('Vazgeç').count(),0)
    p.once('dialog',d=>d.accept())
    await button('İzlemeyi durdur').click()
    await keyword.waitFor({state:'hidden'})
    if (screen==='result') await p.getByText('Bu filtrede düzenli takip yok.').waitFor()
    else await button('Takip et').waitFor()
    const [stopped]=await read('/watches')
    assert.equal(stopped.active,false)
    assert.equal(stopped.interval_seconds,0)
    assert.equal(stopped.last_run_id,daily.last_run_id)
  }
  await nav('searches')
  await p.getByText('synthetic notes', { exact: true }).waitFor()
  p.once('dialog', d => d.accept())
  await button('Aramayı sil').click()
  await p.getByText('Arama bulunamadı.', {exact: true}).waitFor()
  await nav('jobs')
  await button('İptal et').click()
  await button('İşi iptal et').click()
  await p.getByText('Bu filtrelerle eşleşen iş yok.').waitFor()
  assert.equal((await read('/jobs?state=cancelled')).length, 1)
  await nav('apps')
  const appTable = p.locator('.apps-table')
  await appTable.waitFor()
  assert.deepEqual((await appTable.locator('th').allTextContents()).slice(1, 4), ['Takipte', 'Sıralamada', 'İlk 10’da'])
  assert.deepEqual((await appTable.locator('tbody td').allTextContents()).slice(1, 4), ['0', '0', '0'])
  await p.setViewportSize({width: 390, height: 844})
  await button('İlk 10’da').click()
  assert.equal(await appTable.locator('th[aria-sort]').textContent(), 'İlk 10’da')
  await p.setViewportSize({width: 1370, height: 900})
  await p.locator('main tbody button').first().click()
  p.once('dialog', (d) => d.accept())
  await button('Listeden çıkar').click()
  await p.getByText('Uygulama bulunamadı.').waitFor()
  assert.equal((await read('/apps')).length, 0)
  // Workers are paused. Emulate transitions without waiting on a real storefront.
  let ready = false
  await p.route('**/api/v1/apps/501/detail?*', (r) =>
    r.fulfill({
      json: ready
        ? {
            metadata: { trackName: 'Güncel kayıt', version: { unknown: true }, description: {} },
            source: 'lookup',
            attempt_id: 1,
          }
        : { metadata: null },
    }),
  )
  await p.route('**/api/v1/lookups/*', (r) => {
    const state = ready ? 'done' : 'queued'
    ready = true
    return r.fulfill({ json: { state } })
  })
  const dash=await read('/dashboard')
  const appSummary = {
    track_id: '1501', name: 'Partial', tracked_keywords: 2, ranked_keywords: 15, top_10_keywords: 4,
    market_country: 'AT', market_locale: 'de-DE', updated_at: '2026-01-01T00:00:00Z',
  }
  await p.route('**/api/v1/dashboard',r=>r.fulfill({json:{...dash,apps:[appSummary,{...appSummary,track_id:'501',name:'Exact'}]}}))
  for (const page of ['overview', 'apps']) {
    await nav(page)
    await appTable.getByText('Partial', { exact: true }).waitFor()
    const cells = appTable.locator('tbody tr').first().locator('td[data-label]')
    assert.deepEqual(await cells.allTextContents(), ['2', '15', '4'])
    await p.setViewportSize({ width: 390, height: 844 })
    await p.waitForFunction(() => innerWidth === 390 && matchMedia('(max-width: 710px)').matches)
    await p.evaluate(async () => {
      await document.fonts.ready
      await new Promise(resolve => requestAnimationFrame(() => requestAnimationFrame(resolve)))
      await Promise.allSettled(document.getAnimations()
        .filter(a => a.effect?.getTiming().iterations !== Infinity).map(a => a.finished))
    })
    const bounds = await cells.evaluateAll((items) => items.map((el) => el.getBoundingClientRect().toJSON()))
    assert.equal(bounds.length, 3)
    assert.ok(bounds.every((r) => r.left >= 0 && r.right <= 390 && r.width > 0 && r.top === bounds[0].top),
      JSON.stringify({ page, bounds }))
    await p.setViewportSize({ width: 1370, height: 900 })
  }
  // Serve every preview from memory, including an intentionally broken image.
  const imageBase = 'https://is1-ssl.mzstatic.com/test/'
  const samples = Array.from({length: 8}, (_,i) => imageBase + i)
  const pictureRequests = []
  await p.route('https://**/*', r => {
    const src = r.request().url()
    pictureRequests.push(src)
    const size = src.endsWith('/pad') ? 'width="1200" height="800"' : 'width="640" height="1386"'
    return r.fulfill({ contentType: 'image/svg+xml', body: src.endsWith('/broken')
      ? 'invalid' : `<svg xmlns="http://www.w3.org/2000/svg" ${size}><rect width="100%" height="100%"/></svg>` })
  })
  await p.route('**/api/v1/apps/1501/lookup/once', r => r.fulfill({ json:{track_id:'1501',lookup_run_id:7501} }))
  await p.route('**/api/v1/lookups/7501', r=>r.fulfill({json:{state:'done'}}))
  await p.route('**/api/v1/apps/1501/detail?*', r => {
    const market = new URL(r.request().url()).searchParams
    const local = market.get('locale') === 'de-DE'
    return r.fulfill({ json: {
      attempt_id: local ? 100 : 101, source: local ? 'lookup' : 'search',
      metadata: {
        trackName: 'Partial', version: '1.5', averageUserRating: 4.73, userRatingCount: 1190,
        description: 'Sample text. '.repeat(100), releaseNotes: 'Sample notes',
        languageCodesISO2A: ['DE', 'EN', {}, '!', null], fileSizeBytes: '12500000',
        screenshotUrls: local ? [null, 'https://fake.mzstatic.com.example.org/test', {}, ...samples, samples[0]] : [],
        ipadScreenshotUrls: local ? [imageBase + 'pad'] : 'invalid',
        appletvScreenshotUrls: local ? [imageBase + 'broken'] : [],
      },
    }})
  })
  await appTable.getByText('Partial', { exact: true }).click()
  await p.waitForURL(url + '/#app?id=1501&country=AT&locale=de-DE')
  await p.getByRole('heading', {name: 'Ekran görüntüleri'}).waitFor()
  const pictures = p.locator('.store-rail img')
  assert.deepEqual(await pictures.evaluateAll(imgs => imgs.map(el => el.src)), samples)
  assert.equal(await p.getByRole('link', {name: 'App Store’da aç'}).getAttribute('href'), 'https://apps.apple.com/at/app/id1501')
  await p.getByText('4,73', {exact:true}).waitFor()
  await p.getByText('12,5 MB').waitFor()
  await p.getByText('Sample notes', {exact: true}).waitFor()
  await button('Devamını göster').click()
  await button('Daha az göster').click()
  await button('İleri kaydır').press('Enter')
  await button('Geri kaydır').waitFor()
  await button('İleri kaydır').waitFor({ state: 'hidden' })
  assert.equal(await pictures.last().evaluate(el => el.parentElement === document.activeElement), true)
  await button('Geri kaydır').press('Enter')
  await button('Geri kaydır').waitFor({state: 'hidden'})
  await button('iPhone ekran görüntüsü 2').click()
  const viewer = p.getByRole('dialog', { name: 'Ekran görüntüleri' })
  await viewer.waitFor()
  assert.equal(await viewer.getByRole('img').getAttribute('src'), samples[1])
  await p.keyboard.press('ArrowRight')
  assert.equal(await viewer.getByRole('img').getAttribute('src'), samples[2])
  await button('Önceki görüntü').click()
  assert.equal(await viewer.getByRole('img').getAttribute('src'), samples[1])
  // Simulate a late CDN failure while the user is navigating.
  await viewer.getByRole('img').dispatchEvent('error')
  await viewer.getByRole('img').and(p.locator('[src="' + samples[2] + '"]')).waitFor()
  await p.keyboard.press('Escape')
  await viewer.waitFor({state:'hidden'})
  // Radix restores focus asynchronously after closing the preview.
  await p.waitForFunction(() => document.activeElement === document.querySelector('.store-rail button'))
  await button('İleri kaydır').press('Enter')
  await button('İleri kaydır').waitFor({state: 'hidden'})
  await pictures.last().click()
  await viewer.getByRole('img').dispatchEvent('error')
  await viewer.getByRole('img').and(p.locator('[src="' + samples[0] + '"]')).waitFor()
  await p.keyboard.press('Escape')
  await viewer.waitFor({state: 'hidden'})
  await p.waitForFunction(() => {
    const rail = document.querySelector('.store-rail')
    return rail.scrollLeft < 2 && document.activeElement === rail.querySelector('button')
  })
  await p.setViewportSize({ width: 390, height: 844 })
  await button('iPad').click()
  await button('iPad ekran görüntüsü 1').click()
  await viewer.waitFor()
  const image = viewer.getByRole('img')
  await image.evaluate(el => el.decode())
  const bounds = await image.boundingBox()
  assert.ok(bounds.width > 300 && bounds.x >= 0 && bounds.x + bounds.width <= 390)
  assert.ok(Math.abs(bounds.width / bounds.height - 1.5) < 0.01)
  await viewer.getByRole('button', {name: 'Kapat'}).click()
  assert.equal(await p.evaluate(() => document.documentElement.scrollWidth), 390)
  await button('Apple TV').click()
  await p.getByText('Ekran görüntüleri yüklenemedi.').waitFor()
  assert.ok(pictureRequests.every(src => src.startsWith(imageBase)))
  await p.setViewportSize({ width: 1370, height: 900 })
  await marketChoice(p, await storefront.getAttribute('data-country'), 'en-GB')
  await p.getByText('Bu mağaza kaydında ekran görüntüsü yok.').waitFor()
  assert.equal(await pictures.count(), 0)
  const market = {term: 'daily journal', country: 'AT', locale: 'de-DE'}
  await p.route('**/api/v1/watches?view=search*', r => r.fulfill({json: {total:1,items:[
    {...market, watch_id: 80, interval_seconds: 0, last_run_id: 508, last_run_state: 'done'},
  ]}}), {times: 1})
  await p.route('**/api/v1/searches/508', r => r.fulfill({json: {
    ...market, state: 'done', result_count: 3, formula:2,subtitle_window:true,difficulty_score:7,
    difficulty:{covered:1,distinct:3,titles:1,rivals:[
      {position:1,match:'title_inside',metadata:85,metadata_max:85,strength:61,competition:72,competition_max:72},
      {position:2,match:'none',can_fetch:true,metadata:0,metadata_max:75,strength:90,competition:27,competition_max:78}
    ]}, results: [
      {position: 1, track_id: 1501, name: 'Journal', artist: 'Studio', icon: imageBase + 'journal'},
      {position: 2, track_id: 502, name: 'No image', artist: 'Studio', icon: null},
      {position: 3, track_id: 503, name: 'Missing file', artist: 'Studio', icon: imageBase + 'broken'},
    ],
  }}))
  await nav('searches')
  await button('daily journal').click()
  await p.getByRole('heading',{name:/Zorluk\s*7/}).waitFor()
  assert.equal(await p.getByText('27–78',{exact:true}).count(),0)
  assert.deepEqual(await p.locator('main tbody td:nth-child(3)').allTextContents(),['72','27','—'])
  let subtitles = 0
  await p.route('**/api/v1/searches/508/subtitles', r => {
    assert.equal(r.request().method(),'POST')
    subtitles++
    return r.fulfill({json:{queued:1,shared:0}})
  })
  await button('Alt başlıkları tamamla').waitFor()
  assert.equal(subtitles,0)
  p.once('dialog',d=>d.accept())
  const plan = p.waitForResponse('**/api/v1/searches/508/subtitles')
  await button('Alt başlıkları tamamla').click()
  await plan
  assert.equal(subtitles,1)
  await button('Rekabet').click()
  await button('Rekabet').click()
  assert.deepEqual(await p.locator('main .rank').allTextContents(), ['#2','#1','#3'])
  await button('Sıra').click()
  assert.deepEqual(await p.locator('main .rank').allTextContents(), ['#3', '#2', '#1'])
  await button('Apple ID').click()
  assert.deepEqual(await p.locator('main .rank').allTextContents(), ['#1', '#3', '#2'])
  await button('Sıra').click()
  await button('Sıra').press('Enter')
  const resultIcon = button('Journal').locator('img.app-icon')
  await resultIcon.evaluate(el => el.decode())
  assert.equal(await resultIcon.getAttribute('src'), imageBase + 'journal')
  await button('No image').locator('span.app-icon').waitFor()
  await button('Missing file').locator('span.app-icon').waitFor()
  assert.deepEqual(await p.locator('main .rank').allTextContents(), ['#1', '#2', '#3'])
  await p.setViewportSize({ width: 390, height: 844 })
  const iconBox = await resultIcon.boundingBox()
  const nameBox = await button('Journal').getByText('Journal', {exact: true}).boundingBox()
  assert.ok(iconBox.width > 0 && iconBox.x + iconBox.width <= nameBox.x && nameBox.x < 390)
  await resultIcon.click()
  await p.waitForURL(url + '/#app?id=1501&country=AT&locale=de-DE')
  await p.setViewportSize({ width: 1370, height: 900 })
  assert.equal(await p.locator('nav a[href="#lookup"],nav a[href="#system"]').count(),0)
  for (const screen of ['searches','tracking','overview']) {
    await nav(screen)
    const firstSeen = screen === 'overview'
    const selector = firstSeen ? p.locator('section[aria-labelledby="first-seen"]') : p.locator('main')
    await selector.getByRole('button',{name:'Filtreler',exact:true}).click()
    await pick('Uygulama','Exact','501')
    await p.getByLabel(firstSeen?'İlk sıra üst sınırı':'Sıra üst sınırı').fill('8')
    const endpoint=firstSeen?'/dashboard/first-seen':'/watches'
    const filtered=p.waitForRequest(req=>{
      const u=new URL(req.url())
      return u.pathname.endsWith(endpoint) && u.searchParams.get('track_id')==='501' &&
        u.searchParams.get('offset')==='0' && u.searchParams.get('max_rank')==='8'
    })
    await button('Uygula').click()
    await filtered
    const removed=p.waitForRequest(req=>{
      const u=new URL(req.url())
      return u.pathname.endsWith(endpoint) && !u.searchParams.has('track_id') && u.searchParams.get('max_rank')==='8'
    })
    await button('Uygulama Exact filtresini kaldır').click()
    await removed
  }
  await nav('apps')
  await appTable.getByText('Exact',{exact:true}).click()
  await p.waitForURL(url+'/#app?id=501&country=AT&locale=de-DE')
  const localizedLookup = p.waitForRequest('**/api/v1/apps/501/lookup/once')
  await marketChoice(p, 'AT','en-GB')
  assert.deepEqual((await localizedLookup).postDataJSON(),{country:'AT', locale:'en-GB'})
  await p.getByText('Bekliyor', { exact: true }).waitFor()
  await p.getByRole('heading', { name: 'Güncel kayıt' }).waitFor({ timeout: 9000 })
  await p.unroute('**/api/v1/dashboard')
  await p.route('**/api/v1/lookups/*', (r) => r.fulfill({ json: { state: 'failed' } }))
  await marketChoice(p,'BR','pt-BR')
  await p.getByText('Başarısız', { exact: true }).waitFor()
  await p.route(/\/api\/v1\/searches\/507(\/replay)?$/, (r) =>
    r.fulfill({ json: { state: 'invalid', term: 'fixture', attempt_id: 3 } }),
  )
  await nav('overview')
  await button('Yeni arama').click()
  await keyword.fill('Fixture')
  await p.route('**/api/v1/searches', r => r.fulfill({json:{source:'queued',run_id:507}}),{times:1})
  const manual = p.waitForRequest(req => req.method()==='POST' && req.url().endsWith('/api/v1/searches'))
  await button('Ara').click()
  assert.equal((await manual).headers()['idempotency-key'], undefined)
  assert.equal('limit' in (await manual).postDataJSON(),false)
  await p.waitForURL(url+'/#result?id=507')
  await button('Yeniden işle').click()
  await p.getByText('Arşivdeki yanıt geçersiz. Sonuçlar işlenemedi.').waitFor()
  // The queue stays first. The report tab never renders credentials or shell commands.
  assert.equal(await p.locator('nav a[href="#ads"]').count(), 0)
  await nav('jobs')
  assert.equal(await button('Kuyruk').getAttribute('aria-pressed'), 'true')
  await button('Apple Ads').click()
  await p.waitForURL(url+'/#jobs?tab=ads')
  await p.getByText('Arşivde rapor yok.', { exact: true }).waitFor()
  assert.equal(await button('Apple Ads').getAttribute('aria-pressed'), 'true')
  assert.equal(await button('Rapor komutu').count(), 0)
  assert.equal(await p.getByLabel('Cookie başlığının değeri').count(), 0)
  // The Apple Ads session is entered in general settings and never shown again.
  await nav('settings')
  await p.getByText('Oturum kayıtlı değil.', { exact: false }).waitFor()
  assert.equal(await button('Oturumu kaydet').isDisabled(), true)
  await pick('Apple uygulama kimliği','42','42')
  await p.getByLabel('Cookie başlığının değeri').fill('Cookie: geo=US; myacinfo=browser-synthetic-session-0123456789')
  await button('Oturumu kaydet').click()
  await p.getByText('Kaydedildi, henüz Apple’da denenmedi.').waitFor()
  assert.equal((await p.content()).includes('browser-synthetic'), false)
  const replaceSession = button('Oturumu değiştir')
  const sessionDialog = p.getByRole('dialog', { name: 'Oturumu değiştir', exact: true })
  const draftCookie = sessionDialog.getByLabel('Cookie başlığının değeri')
  await replaceSession.click()
  await draftCookie.waitFor()
  assert.equal(await draftCookie.getAttribute('rows'), '4')
  assert.equal(await draftCookie.evaluate((el) => getComputedStyle(el).webkitTextSecurity), 'disc')
  const appBox = await trigger('Apple uygulama kimliği').boundingBox()
  const cookieBox = await draftCookie.boundingBox()
  const titleBox = await sessionDialog.getByRole('heading').boundingBox()
  assert.ok(titleBox.height < 50)
  assert.ok(cookieBox.y >= appBox.y + appBox.height)
  assert.ok(Math.abs(cookieBox.width - appBox.width) < 1)
  assert.equal(await button('Oturumu kaydet').isDisabled(), true)
  await pick('Apple uygulama kimliği','43','43')
  await draftCookie.fill('myacinfo=oldValue')
  await draftCookie.fill('myacinfo=••••••••')
  await sessionDialog.getByRole('alert').waitFor()
  assert.equal(await draftCookie.inputValue(), '')
  assert.equal(await button('Oturumu kaydet').isDisabled(), true)
  const longDraft = 'demo=' + 'x'.repeat(2000)
  await draftCookie.fill(longDraft)
  assert.equal(await sessionDialog.getByRole('alert').count(), 0)
  assert.equal(await draftCookie.inputValue(), '•'.repeat(longDraft.length))
  assert.ok(await draftCookie.evaluate((el) => el.scrollHeight > el.clientHeight && el.scrollWidth <= el.clientWidth))
  assert.equal((await p.content()).includes(longDraft), false)
  await button('Vazgeç').click()
  await sessionDialog.waitFor({ state: 'hidden' })
  assert.equal(await p.getByLabel('Cookie başlığının değeri').count(), 0)
  await replaceSession.click()
  assert.equal(await trigger('Apple uygulama kimliği').getAttribute('data-value'), '42')
  assert.equal(await draftCookie.inputValue(), '')
  await draftCookie.fill('demo=escape')
  await p.keyboard.press('Escape')
  await sessionDialog.waitFor({ state: 'hidden' })
  assert.equal(String((await read('/ads/session')).app_id), '42')
  await replaceSession.click()
  assert.equal(await draftCookie.inputValue(), '')
  await pick('Apple uygulama kimliği','43','43')
  const replacement = 'Cookie: geo=US; myacinfo=browser-synthetic-replacement-0123456789'
  const wrapped = replacement.replace('; ', ';\n')
  await draftCookie.fill(wrapped + 'x')
  await draftCookie.press('Backspace')
  let submittedSession
  const failSave = (route) => {
    if (route.request().method() !== 'POST') return route.continue()
    submittedSession = route.request().postDataJSON()
    return route.fulfill({status: 503, json: {error: 'synthetic session error'}})
  }
  await p.route('**/api/v1/ads/session', failSave)
  await button('Oturumu kaydet').click()
  await p.locator('.toast.error').waitFor()
  await p.unroute('**/api/v1/ads/session', failSave)
  assert.deepEqual(submittedSession, {app_id: 43, cookie: replacement})
  // Chromium reports the simulated failed request in the console as well.
  assert.match(errors.pop(), /^Failed to load resource: .*status of 503\b/)
  assert.equal(await draftCookie.inputValue(), wrapped.replace(/[^\n]/g, '•'))
  assert.equal(String((await read('/ads/session')).app_id), '42')
  await button('Oturumu kaydet').click()
  await sessionDialog.waitFor({ state: 'hidden' })
  assert.equal(String((await read('/ads/session')).app_id), '43')
  assert.equal(await p.getByLabel('Cookie başlığının değeri').count(), 0)
  await button('Testi başlat').click()
  await p.getByText('Test için başarılı bir sorgu bekleniyor.').waitFor()
  assert.equal((await read('/ads/session')).measurement_minutes,10)
  await button('Testi durdur').click()
  await button('Testi başlat').waitFor()
  const saved = await read('/ads/session')
  assert.equal(saved.measurement_minutes,0)
  const warning = (r) => r.fulfill({json:{...saved, health:'suspected',html_503s:2,failures:2,last_error:'http_503',
    history:[{run_id:3,started_at:'2026-12-01T10:00:00Z',gap_seconds:613,http_status:503,terms:1,measurement_minutes:10}]}})
  await p.route('**/api/v1/ads/session',warning)
  await p.getByTitle('Verileri yenile', { exact: true }).click()
  await p.getByText('Oturumu kontrol edin',{exact:true}).waitFor()
  await p.getByText('10 dk 13 sn',{exact:true}).waitFor()
  await nav('overview')
  await p.getByRole('alert').filter({hasText:'Apple Ads art arda 2 kez 503'}).click()
  await button('Oturumu değiştir').waitFor()
  await p.unroute('**/api/v1/ads/session',warning)
  assert.equal(saved.state, 'active')
  assert.equal(JSON.stringify(saved).includes('synthetic'), false)
  await p.route(/\/api\/v1\/ads\/session$/, (r) =>
    r.request().method() === 'GET'
      ? r.fulfill({
          json: { ...saved, state: 'expired', last_run_id: 7, expired_at: '2026-12-01T10:00:00Z', next_at: null, last_error: 'http_401' },
        })
      : r.continue(),
  )
  await p.getByTitle('Verileri yenile', { exact: true }).click()
  await nav('overview')
  await p.getByRole('alert').filter({ hasText: 'Apple Ads oturumunun süresi doldu' }).click()
  await p.getByText('Apple HTTP 401 yanıtı verdi.').waitFor()
  await p.getByLabel('Cookie başlığının değeri').waitFor()
  await p.waitForURL(url+'/#settings')
  const adsReport = { ads_run_id: 7, kind: 'keywords', query: { country: 'BR', terms: ['diário'] },
    state: 'done', row_count: 1, created_at: '2026-12-01T00:00:00Z' }
  await p.route('**/api/v1/ads', (r) => r.fulfill({json: [adsReport]}))
  await p.route('**/api/v1/ads/7', (r) => r.fulfill({json: {...adsReport, rows: [{term:'diário',score:42}]}}))
  await button('Son sorgu').click()
  await p.waitForURL(url+'/#jobs?tab=ads&report=7')
  await p.getByRole('heading', {name: 'Apple Ads · Rapor #7'}).waitFor()
  await p.getByText('diário', {exact:true}).waitFor()
  await button('Raporlar').click()
  await pick('Rapor ülkesi','brezilya','BR','🇧🇷')
  await button('Rapor #7').click()
  await button('Raporlar').click()
  assert.equal(await trigger('Rapor ülkesi').getAttribute('data-value'), 'BR')
  await button('Kuyruk').click()
  await p.waitForURL(url+'/#jobs')
  await p.getByRole('group', {name:'İş durumu'}).waitFor()
  await nav('overview')
  await p.getByRole('button', {name:/Apple Ads kaydı/}).click()
  await p.waitForURL(url+'/#jobs?tab=ads')
  await button('Rapor #7').waitFor()
  await nav('overview')
  await p.getByRole('button', {name:/Apple Ads kaydı/}).waitFor()
  await p.goto(url+'/#ads')
  await p.waitForURL(url+'/#jobs?tab=ads')
  await button('Rapor #7').waitFor()
  await p.getByRole('alert').filter({hasText: 'Apple Ads oturumunun süresi doldu'}).click()
  await p.getByLabel('Cookie başlığının değeri').waitFor()
  await p.unroute('**/api/v1/ads')
  await p.unroute('**/api/v1/ads/7')
  await p.unroute(/\/api\/v1\/ads\/session$/)
  p.once('dialog', (d) => d.accept())
  await button('Oturumu sil').click()
  await p.getByText('Oturum kayıtlı değil.', { exact: false }).waitFor()
  assert.equal((await read('/ads/session')).state, 'none')
  await nav('overview')
  await p.route('**/api/v1/settings/openrouter/models', (r) => r.fulfill({json:[{id:'test/model',name:'Test model',input_usd_per_million:0.25,output_usd_per_million:2}]}))
  await nav('settings')
  await pick('Keşif modeli','test model','test/model')
  assert.match(await trigger('Keşif modeli').textContent(), /0,25.*2,00/)
  assert.equal(await trigger('Panel dili').getAttribute('data-value'), 'tr')
  await trigger('Panel dili').click()
  await p.getByLabel('Panel dili içinde ara', { exact: true }).fill('ingilizce')
  await p.getByRole('option', { name: 'English' }).click()
  await p.getByRole('heading', { name: 'Settings', exact: true }).waitFor()
  assert.equal(await p.locator('html').getAttribute('lang'), 'en')
  assert.equal(await trigger('Discovery model').getAttribute('data-value'), 'test/model')
  assert.match(await trigger('Discovery model').textContent(), /0\.25.*2\.00/)
  assert.equal((await read('/settings/openrouter')).configured, false)
  await p.reload()
  await trigger('Panel language').waitFor()
  assert.equal(await trigger('Panel language').getAttribute('data-value'), 'en')
  assert.equal(await p.title(), 'Settings · FindASO')
  await p.goto(url + '/#app?id=1501&country=AT&locale=de-DE')
  await p.getByRole('heading', { name: 'Screenshots' }).waitFor()
  await button('iPhone screenshot 1').waitFor()
  await p.getByText('4.73', { exact: true }).waitFor()
  await p.getByRole('heading', { name: 'What’s New' }).waitFor()
  const sampleJob = {
    kind: 'search', state: 'queued', term: 'ışık', country: 'TR', locale: 'tr',
    scheduled_at: '2026-12-15T12:00:00Z', http_attempts: 1,
  }
  await p.route('**/api/v1/jobs?**', (r) => r.fulfill({ json: { total: 5, items: [
    { ...sampleJob, run_id: 1, error_message: 'İşlem zaman aşımına uğradı.' },
    { ...sampleJob, run_id: 2, error_message: 'Apple HTTP 503' },
    { ...sampleJob, run_id: 3, error_message: 'Geçersiz sıralama.' },
    { ...sampleJob, run_id: 4, error_message: 'Geçersiz sıralama seçimi.' },
    { ...sampleJob, run_id: 5, error_message: 'Sıralama yalnızca keşif geçmişinde kullanılabilir.' },
  ] } }), { times: 1 })
  for (const [page, title] of Object.entries({
    apps: 'My apps', searches: 'Keyword searches', tracking: 'Keyword tracking',
    discover: 'Keyword discovery',
    jobs: 'Jobs', settings: 'Settings', overview: 'Overview',
  })) {
    await nav(page)
    await p.getByRole('heading', { name: title, level: 1, exact: true }).waitFor()
    if (page === 'settings') {
      await p.getByRole('heading', {name:'Apple Ads session'}).waitFor()
      await button('System').click()
      await p.waitForURL(url+'/#settings?tab=system')
      await p.reload()
      await p.getByText('Build ID', {exact:true}).waitFor()
      assert.equal(await button('System').getAttribute('aria-pressed'),'true')
      await button('General').click()
      await p.getByRole('heading',{name:'Panel language'}).waitFor()
    }
    if (page === 'searches') {
      await button('Filters').click()
      await p.getByLabel('Popularity minimum', { exact: true }).waitFor()
      await p.keyboard.press('Escape')
      await p.getByRole('dialog').waitFor({ state: 'hidden' })
    }
    if(page==='discover') {
      await checkLoop('Start discovery','Pause discovery')
      await button('View automated searches').click()
      await button('Automatic').waitFor()
      assert.equal(await button('Automatic').getAttribute('aria-pressed'),'true')
    }
    if (page === 'jobs') {
      await p.getByText('The operation timed out.', { exact: true }).waitFor()
      await p.getByText('Apple HTTP 503', { exact: true }).waitFor()
      await p.getByText('Invalid sort order.', { exact: true }).waitFor()
      await p.getByText('Invalid sorting option.', { exact: true }).waitFor()
      await p.getByText('Sorting is available only in discovery history.', { exact: true }).waitFor()
      await p.locator('td').filter({ hasText: /Dec 15, 2026/ }).first().waitFor()
      const sortedJobs = p.waitForRequest('**/jobs?*sort=-http_attempts')
      await button('Attempts').click()
      assert.equal(new URL((await sortedJobs).url()).searchParams.get('offset'), '0')
      assert.equal(await button('Queue').getAttribute('aria-pressed'), 'true')
      await button('Apple Ads').click()
      await p.getByText('No reports in the archive.', {exact:true}).waitFor()
      assert.equal(await button('Report command').count(), 0)
    }
  }
  await button('New search').click()
  await p.getByRole('button',{name:'Country and language',exact:true}).click()
  await p.getByLabel('Search by country, language or code', {exact: true}).fill('TR')
  await p.locator('[role=option][data-country="TR"]').click()
  assert.equal(await storefront.getAttribute('data-locale'), 'en-GB')
  await p.locator('[role=option][data-locale="tr"]').click()
  assert.equal(await storefront.getAttribute('data-locale'), 'tr')
  assert.match(await storefront.textContent(), /Turkish/)
  // The language popover restores focus asynchronously. Verify that handoff before replacing text.
  await storefront.and(p.locator(':focus')).waitFor()
  await keyword.fill('e\u0301!')
  await p.getByText('Enter at least 2 letters or digits.').waitFor()
  assert.ok(await p.getByRole('dialog').getByRole('button', {name:'Search', exact:true}).isDisabled())
  await keyword.fill('IŞIK İLAÇ')
  let englishSearch
  await p.route('**/api/v1/searches', (r) => {
    englishSearch = r.request().postDataJSON()
    return r.fulfill({ status: 404, json: { error: 'Kayıt veya işlem bulunamadı.' } })
  }, { times: 1 })
  await p.getByRole('dialog').getByRole('button', {name: 'Search', exact: true}).click()
  await p.getByText('Record or operation not found.', {exact: true}).waitFor()
  assert.equal(englishSearch.country, 'TR')
  assert.equal(englishSearch.locale, 'tr')
  assert.equal(englishSearch.term, 'ışık ilaç')
  await button('Cancel').click()
  await nav('settings')
  await trigger('Panel language').click()
  await p.getByRole('option', {name: 'Türkçe'}).click()
  await p.getByRole('heading', {name: 'Ayarlar', exact: true}).waitFor()
  assert.equal(await p.locator('html').getAttribute('lang'), 'tr')
  await p.reload()
  await trigger('Panel dili').waitFor()
  await pick('Keşif modeli','test model','test/model')
  await p.getByLabel('API anahtarı').fill('sk-or-browser-synthetic-0123456789')
  await button('Ayarları kaydet').click()
  await p.getByText('Anahtar kayıtlı', {exact:true}).waitFor()
  assert.equal(JSON.stringify(await read('/settings/openrouter')).includes('synthetic'),false)
  assert.equal(await p.getByLabel('API anahtarı').inputValue(),'')
  await nav('discover')
  await checkLoop('Keşfi başlat','Keşfi durdur')
  await p.locator('summary').filter({hasText:'Tarama ilerlemesi'}).click()
  const progressMarket=button('Ülke ve dil')
  await marketChoice(p, 'BR', undefined, 'BR','🇧🇷',progressMarket)
  await p.getByText('Genel keşif kapalı',{exact:true}).waitFor()
  assert.equal(await progressMarket.getAttribute('data-locale'),'pt-BR')
  assert.equal(await button('Keşif hedefi').getAttribute('data-country'),'')
  if(process.env.FINDASO_PANEL_ARTIFACTS){
    await p.screenshot({path:process.env.FINDASO_PANEL_ARTIFACTS+'/discovery.png',fullPage:true})
    await p.setViewportSize({width:390,height:844})
    await p.screenshot({path:process.env.FINDASO_PANEL_ARTIFACTS+'/mobile.png',fullPage:true})
    assert.ok(await p.evaluate(()=>document.documentElement.scrollWidth<=innerWidth))
    await p.setViewportSize({width:1370,height:900})
  }
  // The original tracked app was removed earlier. Restore it via the UI.
  await nav('overview')
  await trackedApps.getByRole('button', { name: 'Uygulama ekle', exact: true }).click()
  await p.locator('input[name=ids]').fill('9007199254740993')
  await button('Listeye ekle').click()
  await button('Kelime keşfet').click()
  await pick('Uygulama','9007199254740993','9007199254740993')
  await p.locator('input[name=ai]').check()
  await p.getByRole('link',{name:/test\/model/}).waitFor()
  await nav('settings')
  p.once('dialog',d=>d.accept())
  await button('Anahtarı sil').click()
  await p.getByText('Bağlantı kurulmadı',{exact:true}).waitFor()
  await nav('overview')
  // Use the isolated API for the actual bulk save, including lookup and Turkish casing.
  await nav('searches')
  await button('Yeni arama').click()
  await keyword.fill(' , , ')
  assert.ok(await button('Ara').isDisabled())
  await marketChoice(p, 'TR', undefined, 'turkiye')
  await marketChoice(p, await storefront.getAttribute('data-country'), 'tr')
  for (const text of ['1', 'a', 'ß', 'a!', '🎯', 'a, 1, e\u0301']) {
    await keyword.fill(text)
    assert.ok(await button('Ara').isDisabled())
  }
  for (const text of ['AI', 'iş', '3D', '睡眠', '12']) {
    await keyword.fill(text)
    assert.ok(await button('Ara').isEnabled())
  }
  await keyword.fill(' IŞIK, , ışık, 1, İLAÇ  ARA, ilaç ara, a, Cafe\u0301, CAFÉ, ')
  await p.getByText('En az 2 harf veya rakam içermeyen 2 ifade atlanacak.').waitFor()
  await p.locator('input[name=lookup]').check()
  const batch = []
  const record = req => {
    if (req.method() === 'POST' && req.url().endsWith('/api/v1/searches')) batch.push(req.postDataJSON())
  }
  p.on('request', record)
  await button('3 kelimeyi ara').click()
  await p.getByText('3 arama kaydedildi.', {exact:true}).waitFor()
  await button('ışık').waitFor()
  p.off('request', record)
  assert.deepEqual(batch, ['ışık', 'ilaç  ara', 'café'].map(term => ({
    term, country:'TR', locale:'tr', lookup:true, every_hours:0,
  })))
  assert.equal((await read('/watches')).filter(w => w.country === 'TR' && w.locale === 'tr').length, 3)
  await button('Manuel').click()
  await marketChoice(p, 'TR', undefined, 'TR','🇹🇷')
  await marketChoice(p, await storefront.getAttribute('data-country'), 'tr')
  const scoped=p.waitForRequest(req=>{
    const u=new URL(req.url()),q=u.searchParams
    return u.pathname.endsWith('/watches') && q.get('source')==='manual' && q.get('country')==='TR'
      && q.get('locale')==='tr' && !!q.get('q') && q.get('sort')==='-popularity_score'
  })
  await p.getByPlaceholder('Kelime ara',{exact:true}).fill('IŞIK')
  await button('Popülerlik').click()
  assert.equal(new URL((await scoped).url()).searchParams.get('offset'),'0')
  await button('ışık').waitFor()
  await button('Otomatik').click()
  await p.getByText('Arama bulunamadı.',{exact:true}).waitFor()
  await button('Tümü').click()
  await button('ışık').waitFor()
  await nav('overview')
  await nav('searches')
  // After an interrupted submit the input only contains unsaved terms.
  const submitted = []
  await p.route('**/api/v1/searches', r => {
    submitted.push(r.request().postDataJSON().term)
    if (submitted.length === 2) return r.fulfill({status:404, json:{error:'Kayıt veya işlem bulunamadı.'}})
    return r.fulfill({json:{source:'cache',run_id:1}})
  })
  await button('Yeni arama').click()
  await keyword.fill('aa, bb, cc')
  await button('3 kelimeyi ara').click()
  await p.getByRole('alert').filter({hasText:'1 / 3'}).waitFor()
  assert.equal(await keyword.inputValue(), 'bb, cc')
  await button('2 kelimeyi ara').click()
  await p.getByText('2 arama kaydedildi.', {exact:true}).waitFor()
  assert.deepEqual(submitted, ['aa','bb','bb','cc'])
  await p.unroute('**/api/v1/searches')
  // Stop only unsent requests. The one already submitted can still succeed.
  const inFlight = []
  let release
  const response = new Promise(resolve => { release = resolve })
  await p.route('**/api/v1/searches', async r => {
    inFlight.push(r.request().postDataJSON().term)
    await response
    await r.fulfill({json:{source:'queued',run_id:2}})
  })
  await button('Yeni arama').click()
  await keyword.fill('one, two, three')
  await button('3 kelimeyi ara').click()
  await p.getByRole('dialog').getByRole('status').filter({hasText:'1 / 3'}).waitFor()
  await button('Durdur').click()
  release()
  await p.getByRole('alert').filter({hasText:'1 / 3'}).waitFor()
  assert.deepEqual(inFlight, ['one'])
  assert.equal(await keyword.inputValue(), 'two, three')
  await button('Vazgeç').click()
  await button('Toplu aramaya devam et').click()
  assert.equal(await keyword.inputValue(), 'two, three')
  // Dismissal, editing out a term or changing the search context cannot silently discard a batch.
  const confirmBatch = async (action, pattern, accept = false) => {
    const dialog = p.waitForEvent('dialog')
    p.once('dialog', d => accept ? d.accept() : d.dismiss())
    await button(action).click()
    assert.match((await dialog).message(), pattern)
  }
  await keyword.fill('three')
  await confirmBatch('1 kelimeyi ara', /çıkar/)
  await keyword.fill('two, three')
  await p.locator('input[name=lookup]').check()
  await confirmBatch('2 kelimeyi ara', /Lookup/)
  await p.locator('input[name=lookup]').uncheck()
  await marketChoice(p, 'AT', undefined, 'avusturya')
  await confirmBatch('2 kelimeyi ara', /AT/)
  await button('Vazgeç').click()
  await button('Yeni arama').click()
  assert.equal(await keyword.inputValue(), 'two, three')
  assert.equal(await storefront.getAttribute('data-country'), 'US')
  assert.equal(await p.locator('input[name=lookup]').isChecked(), false)
  await confirmBatch('Kalan kelimeleri sil', /sil/)
  assert.equal(await keyword.inputValue(), 'two, three')
  await confirmBatch('Kalan kelimeleri sil', /sil/, true)
  await keyword.waitFor({state:'hidden'})
  assert.deepEqual(inFlight, ['one'])
  await p.unroute('**/api/v1/searches')
  // Back closes the dialog. Wait for the outstanding acknowledgement before resuming.
  const resumed = []
  let acknowledge
  const firstReply = new Promise(resolve => { acknowledge = resolve })
  await p.route('**/api/v1/searches', async r => {
    resumed.push(r.request().postDataJSON())
    if (resumed.length === 1) await firstReply
    await r.fulfill({json:{source:'queued', run_id:11}})
  })
  await button('Yeni arama').click()
  assert.equal(await keyword.inputValue(), '')
  await marketChoice(p, 'TR', undefined, 'turkiye')
  await marketChoice(p, await storefront.getAttribute('data-country'), 'tr')
  await p.locator('input[name=lookup]').check()
  await keyword.fill('AA, aa, IŞIK, İLAÇ')
  const firstPost = p.waitForRequest('**/api/v1/searches')
  await button('3 kelimeyi ara').click()
  await firstPost
  await p.goBack()
  await keyword.waitFor({state:'hidden'})
  acknowledge()
  await button('Toplu aramaya devam et').waitFor()
  assert.equal(p.url(), url + '/#overview')
  assert.equal(resumed.length, 1)
  await p.goForward()
  await p.reload()
  await button('Yeni arama').click()
  assert.equal(await keyword.inputValue(), 'ışık, ilaç')
  assert.equal(await storefront.getAttribute('data-country'), 'TR')
  assert.equal(await storefront.getAttribute('data-locale'), 'tr')
  assert.equal(await p.locator('input[name=lookup]').isChecked(), true)
  await button('2 kelimeyi ara').click()
  await keyword.waitFor({state:'hidden'})
  assert.deepEqual(resumed, ['aa', 'ışık', 'ilaç'].map(term => ({
    term, country:'TR', locale:'tr', lookup:true, every_hours:0,
  })))
  await p.unroute('**/api/v1/searches')
  // Lose a reply after the isolated API commits. Check the receipt before any retry.
  const receipts = []
  const keys = []
  await p.route('**/api/v1/searches', async r => {
    const term = r.request().postDataJSON().term
    receipts.push(term)
    keys.push(r.request().headers()['idempotency-key'])
    if (term === 'lost receipt') {
      const result = await r.fetch()
      assert.equal(result.ok(), true)
      return r.fulfill({status:200, body:'{'})
    }
    return r.fulfill({json:{source:'cache', run_id:12}})
  })
  await button('Yeni arama').click()
  assert.equal(await keyword.inputValue(), '')
  await keyword.fill('accepted, lost receipt, pending')
  await p.locator('input[name=lookup]').check()
  await button('3 kelimeyi ara').click()
  await p.getByRole('alert').filter({hasText:'1 / 3'}).waitFor()
  assert.equal(await keyword.inputValue(), 'lost receipt, pending')
  const receiptURL = url + '/api/v1/search-receipts/' + keys[1]
  // A mismatched receipt and a broken response must both leave the original batch intact.
  for (const json of [
    {found:true, term:'lost receipt', country:'US', locale:'en-US', lookup:false, run_id:91},
    {},
  ]) {
    await p.route(receiptURL, r => r.fulfill({json}), {times:1})
    const checked = p.waitForResponse(receiptURL)
    await button('2 kelimeyi ara').click()
    await checked
    await p.getByRole('alert').filter({hasText:'1 / 3'}).waitFor()
    assert.equal(await keyword.inputValue(), 'lost receipt, pending')
    assert.deepEqual(receipts, ['accepted', 'lost receipt'])
  }
  await button('Vazgeç').click()
  await p.reload()
  await button('Toplu aramaya devam et').click()
  const checkReceipt = p.waitForResponse(receiptURL)
  await button('2 kelimeyi ara').click()
  const verified = await (await checkReceipt).json()
  assert.equal(verified.found, true)
  assert.equal(verified.term, 'lost receipt')
  assert.equal(verified.lookup, true)
  await keyword.waitFor({state:'hidden'})
  assert.deepEqual(receipts, ['accepted', 'lost receipt', 'pending'])
  assert.equal(new Set(keys).size, 3)
  for (const key of keys) assert.match(key, /^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$/)
  await p.unroute('**/api/v1/searches')
  // Same term, different submission. The first POST does not reach the API.
  const retries = []
  await p.route('**/api/v1/searches', async r => {
    retries.push({body:r.request().postDataJSON(), key:r.request().headers()['idempotency-key']})
    if (retries.length === 2) return r.fulfill({json:{}})
    await r.continue()
  })
  await button('Yeni arama').click()
  await keyword.fill('confirmed, lost receipt')
  await p.locator('input[name=lookup]').check()
  await button('2 kelimeyi ara').click()
  await p.getByRole('alert').filter({hasText:'1 / 2'}).waitFor()
  const retryKey = retries[1].key
  assert.notEqual(retryKey, keys[1])
  const missing = p.waitForResponse(url + '/api/v1/search-receipts/' + retryKey)
  await confirmBatch('1 kelimeyi ara', /lost receipt/)
  assert.equal((await (await missing).json()).found, false)
  assert.equal(await keyword.inputValue(), 'lost receipt')
  assert.equal(retries.length, 2)
  await button('Vazgeç').click()
  await p.reload()
  await button('Toplu aramaya devam et').click()
  await confirmBatch('1 kelimeyi ara', /lost receipt/, true)
  await keyword.waitFor({state:'hidden'})
  assert.equal(retries.length, 3)
  assert.deepEqual(retries[1], retries[2])
  assert.equal((await read('/search-receipts/' + retryKey)).found, true)
  await p.unroute('**/api/v1/searches')
  // Move the highest value from page two, keep zero and missing scores distinct.
  const watches = Array.from({ length: 23 }, (_, i) => ({
    ...market, term:'fixture ' + i, watch_id:i+1, interval_seconds:0, last_run_id:508,
    last_run_state:'done', position:i===22?null:i+1, rank_app_name:'Journal', difficulty_score:i===22?null:i,difficulty:0,difficulty_max:41, popularity_score:i === 0 ? 100 : i === 1 ? 0 : i === 22 ? null : i,
  }))
  const watchRoute='**/api/v1/watches?view=search*'
  await p.route(watchRoute, r=>{
    const qp=new URL(r.request().url()).searchParams
    const offset=Number(qp.get('offset')),sort=qp.get('sort')||'-watch_id'
    const field=sort.replace(/^-/,'')
    assert.equal(qp.get('limit'),'20')
    const data=watches.filter(w=>w.term.includes(qp.get('q')||'')).sort((a,b)=>{
      if(a[field]==null||b[field]==null)return Number(a[field]==null)-Number(b[field]==null)
      return (sort.startsWith('-')?-1:1)*(a[field]-b[field])||b.watch_id-a.watch_id
    })
    return r.fulfill({json:{total:data.length,items:data.slice(offset,offset+20)}})
  })
  const expectTerms=async list=>{
    await p.waitForFunction(expected=>expected.every((v,i)=>document.querySelectorAll('main tbody td:first-child button')[i]?.textContent===v),list)
  }
  await p.reload()
  await button('fixture 22').waitFor()
  assert.deepEqual((await p.locator('main th').allTextContents()).slice(0,6),
    ['Anahtar kelime', 'Popülerlik', 'Sıra', 'Zorluk', 'Ülke', 'Dil'])
  const ranks = p.locator('main tbody td:nth-child(3)')
  assert.equal(await ranks.first().textContent(), '—')
  assert.equal(await ranks.nth(1).locator('.rank').textContent(), '#22')
  assert.equal(await ranks.nth(1).locator('small').textContent(), 'Journal')
  assert.equal(await button('Birincilik').count()+await button('Fırsat').count(),0)
  const terms = p.locator('main tbody td:first-child button')
  await button('Sonraki').click()
  await button('Popülerlik').click()
  await expectTerms(['fixture 0','fixture 21','fixture 20'])
  assert.equal(await p.locator('th[aria-sort]').getAttribute('aria-sort'), 'descending')
  assert.deepEqual((await terms.allTextContents()).slice(0,3), ['fixture 0','fixture 21','fixture 20'])
  await button('Sonraki').click()
  await expectTerms(['fixture 2','fixture 1','fixture 22'])
  assert.deepEqual(await terms.allTextContents(), ['fixture 2','fixture 1','fixture 22'])
  await button('Popülerlik').click()
  await expectTerms(['fixture 1'])
  assert.equal(await terms.first().textContent(), 'fixture 1')
  await button('Sonraki').click()
  await expectTerms(['fixture 21','fixture 0','fixture 22'])
  assert.deepEqual(await terms.allTextContents(), ['fixture 21','fixture 0','fixture 22'])
  await p.getByPlaceholder('Kelime ara', { exact:true }).fill('fixture 2')
  await expectTerms(['fixture 2','fixture 20'])
  assert.deepEqual(await terms.allTextContents(), ['fixture 2','fixture 20','fixture 21','fixture 22'])
  await button('Zorluk').click()
  await expectTerms(['fixture 21','fixture 20'])
  assert.deepEqual(await terms.allTextContents(),['fixture 21','fixture 20','fixture 2','fixture 22'])
  const scores=p.locator('main tbody td:nth-child(4)')
  assert.deepEqual(await scores.allTextContents(),['21','20','2','—'])
  await button('Zorluk').click()
  await expectTerms(['fixture 2','fixture 20'])
  assert.deepEqual(await scores.allTextContents(),['2','20','21','—'])
  await p.getByPlaceholder('Kelime ara', {exact:true}).fill('')
  await expectTerms(['fixture 0'])
  assert.equal(await scores.first().textContent(),'0')
  await button('Sıra').click()
  await expectTerms(['fixture 21', 'fixture 20'])
  assert.equal(await ranks.first().locator('.rank').textContent(), '#22')
  await button('Sıra').click()
  await expectTerms(['fixture 0', 'fixture 1'])
  assert.equal(await ranks.first().locator('.rank').textContent(), '#1')
  await p.unroute(watchRoute)
  await nav('overview')
  const checkMenu = async (name) => {
    assert.equal(await p.locator('.side').getByText('Apple API', { exact: true }).count(), 0)
    const brand = await p.getByRole('link', { name: 'FindASO' }).boundingBox()
    const control = await button(name).boundingBox()
    const side = await p.locator('.side').boundingBox()
    assert.ok(brand.x + brand.width <= control.x && control.x + control.width <= side.x + side.width)
    assert.ok(Math.abs(brand.y + brand.height / 2 - control.y - control.height / 2) < 1)
    assert.equal(await button('Menüyü aç').isVisible(), false)
    return side.width
  }
  for (const width of [1370, 851]) {
    await p.setViewportSize({ width, height: 900 })
    const expanded = await checkMenu('Menüyü daralt')
    await button('Menüyü daralt').click()
    assert.ok((await checkMenu('Menüyü genişlet')) < expanded)
    await button('Menüyü genişlet').click()
    assert.equal(await checkMenu('Menüyü daralt'), expanded)
  }
  await p.setViewportSize({ width: 850, height: 844 })
  await button('Menüyü aç').click()
  await checkMenu('Menüyü kapat')
  await p.setViewportSize({ width: 851, height: 844 })
  await button('Menüyü daralt').waitFor()
  await p.setViewportSize({ width: 390, height: 844 })
  await button('Menüyü aç').click()
  await checkMenu('Menüyü kapat')
  await button('Menüyü kapat').click()
  await button('Menüyü aç').click()
  await nav('settings')
  await button('Sistem').click()
  await p.getByRole('heading', { name: 'Ayarlar', exact: true }).waitFor()
  await p.getByText('Son başarılı zamanlama', {exact:true}).waitFor()
  await p.getByText('River başlangıcı', {exact:true}).waitFor()
  await p.getByText('Disk raporunun yaşı', {exact:true}).waitFor()
  await p.getByText('Derleme kimliği', { exact: true }).waitFor()
  await p.getByText('Şema sürümü', { exact: true }).waitFor()
  await p.getByText('Son başarılı geri yükleme doğrulaması', { exact: true }).waitFor()
  const versionInfo = { build_id: 'ab'.repeat(32), schema_version: '036', restore_verification: 'missing', restore_verified_at: null }
  const statusURL = '**/api/v1/status'
  const systemStatus = await read('/status')
  await p.route(statusURL, r => r.fulfill({ json: { ...systemStatus, ...versionInfo } }))
  await button('Yenile').click()
  await p.getByText('Doğrulama kaydı yok', { exact: true }).waitFor()
  await p.getByText(versionInfo.build_id, { exact: true }).waitFor()
  await p.getByText(versionInfo.schema_version, { exact: true }).waitFor()
  versionInfo.restore_verification = 'invalid'
  await button('Yenile').click()
  await p.getByText('Doğrulama kaydı geçersiz', { exact: true }).waitFor()
  versionInfo.restore_verification = 'verified'
  versionInfo.restore_verified_at = '2020-02-29T11:22:33Z'
  await button('Yenile').click()
  await p.locator(`time[datetime="${versionInfo.restore_verified_at}"]`).waitFor()
  await p.unroute(statusURL)
  await p.getByText('Dakikadaki istek sınırı', { exact: true }).waitFor()
  await button('Menüyü aç').waitFor()
  assert.equal(await p.evaluate(() => document.documentElement.scrollWidth), 390)
  assert.deepEqual(errors, [])
  await guideExisting(raw, url)
})
