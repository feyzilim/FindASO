import assert from 'node:assert/strict'

export async function loopFeedback(browser, url) {
  for (const language of ['tr', 'en']) {
    const en = language === 'en'
    for (const width of [1370, 390]) {
      const p = await browser.newPage({ viewport: { width, height: width === 390 ? 844 : 900 }, timezoneId: 'UTC' })
      p.setDefaultTimeout(5000)
      const errors = []
      p.on('pageerror', (e) => errors.push(e.message))
      try {
        await p.addInitScript((lang) => localStorage.setItem('findaso.language', lang), language)
        const data = {
          country: 'US', locale: 'en-US', target: {mode:'all'}, enabled: false, stage: 'generate', generation: 7, word_count: 1,
          searched: 83, reused: 2, zero: 0, failed: 0, next_round_words: 4, pending_first10: 2,
          pending_background: 3, pending_groups: 1, missing_lookups: 0, missing_subtitles: 0,
          oldest_word_age_seconds: 90000, oldest_first10_age_seconds: 3720,
          completed_searches_24h: 4, new_page_jobs_24h: 5, new_page_jobs_per_search_24h: 1.25,
          updated_at: '2026-12-25T10:00:00Z',
        }
        let fail = false
        const posts = []
        await p.route('**/api/v1/discovery-loop*', (r) => {
          if (r.request().method() === 'GET') return r.fulfill({ json: data })
          posts.push(r.request().postDataJSON())
          if (fail) return r.fulfill({ status: 404, json: { error: 'Kayıt veya işlem bulunamadı.' } })
          data.enabled = r.request().postDataJSON().enabled
          data.word_count = 2
          return r.fulfill({ json: { enabled: data.enabled, target: data.target } })
        })
        const button = (name) => p.getByRole('button', { name, exact: true })
        const start=button(en?'Start discovery':'Keşfi başlat')
        const metric = (name) => p.getByText(name, { exact: true }).locator('..').locator('dd')
        const length = metric(en ? 'Phrase length' : 'İfade uzunluğu')
        const wordWait = metric(en ? 'Longest word wait' : 'En uzun sözcük bekleme süresi')
        const detailWait = metric(en ? 'Longest wait for top 10 details' : 'İlk 10 ayrıntıları için en uzun bekleme')
        const searches = metric(en ? 'Successful searches' : 'Başarılı aramalar')
        const jobs = metric(en ? 'New product page jobs' : 'Yeni ürün sayfası işleri')
        const ratio = metric(en ? 'New jobs per search' : 'Arama başına yeni iş')

        await p.goto(url + '/#discover')
        await p.locator('main summary').first().click()
        assert.equal(await length.innerText(), en ? '1 word' : '1 sözcük')
        assert.equal(await wordWait.innerText(), en ? '1 day 1 h' : '1 gün 1 sa')
        assert.equal(await detailWait.innerText(), en ? '1 h 2 min' : '1 sa 2 dk')
        assert.equal(await searches.innerText(), '4')
        assert.equal(await jobs.innerText(), '5')
        assert.equal(await ratio.innerText(), en ? '1.25' : '1,25')

        assert.ok(await p.evaluate(() => document.documentElement.scrollWidth <= innerWidth))
        const count = button(en ? 'Count' : 'Adet')
        await count.click({ timeout: 1500 })
        assert.equal(await count.locator('..').getAttribute('aria-sort'), 'descending')
        await button(en ? 'View automated searches' : 'Otomatik aramaları gör').first().click({ timeout: 1500 })
        await button(en ? 'Automatic' : 'Otomatik').waitFor()
        assert.equal(new URLSearchParams(new URL(p.url()).hash.split('?')[1]).get('source'), 'automatic')
        assert.deepEqual(posts, [])

        Object.assign(data, {
          word_count: 0, oldest_word_age_seconds: null, oldest_first10_age_seconds: 0,
          completed_searches_24h: 0, new_page_jobs_per_search_24h: null,
        })
        await p.goto(url + '/#discover')
        await p.locator('main summary').first().click()
        assert.equal(await length.innerText(), '—')
        assert.equal(await wordWait.innerText(), '—')
        assert.equal(await detailWait.innerText(), en ? '0 s' : '0 sn')
        assert.equal(await searches.innerText(), '0')
        assert.equal(await jobs.innerText(), '5')
        assert.equal(await ratio.innerText(), '—')
        Object.assign(data, { completed_searches_24h: 20000, new_page_jobs_per_search_24h: 0.00025 })
        await button(en ? 'Refresh data' : 'Verileri yenile').click()
        await ratio.filter({ hasText: en ? '< 0.001' : '< 0,001' }).waitFor()
        fail = true
        await p.route('**/api/v1/discoveries', r=>r.fulfill({status:404,json:{error:'Kayıt veya işlem bulunamadı.'}}))
        await start.click()
        await p.locator('.toast.error').filter({
          hasText: en ? 'Record or operation not found.' : 'Kayıt veya işlem bulunamadı.',
        }).waitFor()
        assert.equal(await start.isEnabled(),true)
        assert.deepEqual(errors, [])
      } finally {
        await p.close()
      }
    }
  }
}
