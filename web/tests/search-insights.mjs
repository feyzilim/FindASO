import assert from 'node:assert/strict'

export async function searchInsights(browser, url) {
  const p = await browser.newPage({ timezoneId: 'UTC', viewport: { width: 1250, height: 900 } })
  p.setDefaultTimeout(5000)
  const errors = []
  p.on('pageerror', (e) => errors.push(e.message))
  const scheduled_at = '2026-10-01T23:59:00Z',
    received_at = '2026-10-02T00:05:00Z'
  const run = {
    run_id: 83,
    term: 'estudo',
    country: 'BR',
    locale: 'pt-BR',
    state: 'done',
    result_count: 0,
    results: [],
    scheduled_at,
    received_at,
  }
  const request = (condition) =>
    p.waitForRequest((r) => {
      const u = new URL(r.url())
      return u.pathname === '/api/v1/watches' && condition(u.searchParams)
    })
  try {
    await p.route('**/api/v1/watches?view=search*', (r) =>
      r.fulfill({
        json: {
          total: 1,
          items: [
            {
              ...run,
              watch_id: 80,
              interval_seconds: 0,
              last_run_id: 83,
              last_run_state: 'done',
              sources: ['manual'],
              difficulty_score: 24,
              difficulty_missing_subtitles: 3,
              popularity_score: 5,
              popularity_status: 'measured',
            },
          ],
        },
      }),
    )
    await p.route('**/api/v1/watches/80/history?*', (r) =>
      r.fulfill({
        json: {
          runs: [
            {
              ...run,
              attempts: [
                { attempt_id: 1, status: 0, error_message: 'sensitive network details', received_at },
                { attempt_id: 2, status: null },
                { attempt_id: 3, status: 200, error_message: 'sensitive partial details', received_at },
                { attempt_id: 4, status: 200, received_at },
              ],
            },
          ],
        },
      }),
    )
    await p.route('**/api/v1/searches/83', (r) => r.fulfill({ json: run }))
    await p.goto(url + '/#searches')
    const note = p.getByRole('button', { name: /3 alt başlık doğrulanamadı/ })
    await note.press('Enter')
    const explanation = p.getByText(/3 alt başlık doğrulanamadı/)
    await explanation.waitFor()
    await p.keyboard.press('Escape')
    await explanation.waitFor({ state: 'hidden' })
    await note.click()
    await explanation.waitFor()
    await p.keyboard.press('Escape')
    const openFilters = p.getByRole('button', { name: 'Filtreler', exact: true })
    const editor = p.getByRole('dialog')
    const apply = editor.getByRole('button', { name: 'Uygula', exact: true })
    await openFilters.click()
    await editor.getByLabel('Popülerlik alt sınırı').fill('5')
    await editor.getByLabel('Zorluk üst sınırı').fill('24')
    await editor.getByLabel('Sıra üst sınırı').fill('10')
    await editor.getByLabel('Sıra alt sınırı').fill('11')
    assert.equal(await apply.isDisabled(), true)
    await editor.getByLabel('Sıra alt sınırı').fill('1')
    const combined = request(
      (q) =>
        q.get('min_popularity') === '5' &&
        q.get('max_difficulty') === '24' &&
        q.get('min_rank') === '1' &&
        q.get('max_rank') === '10' &&
        q.get('offset') === '0',
    )
    await apply.click()
    await combined
    await openFilters.click()
    await editor.getByLabel('Popülerlik değeri yok').check()
    assert.equal(await editor.getByLabel('Popülerlik alt sınırı').isDisabled(), true)
    const unknown = request(
      (q) =>
        q.get('unknown_popularity') === 'true' &&
        !q.has('min_popularity') &&
        q.get('max_difficulty') === '24' &&
        q.get('max_rank') === '10',
    )
    await apply.click()
    await unknown
    const clear = request(
      (q) =>
        !q.has('unknown_popularity') &&
        !q.has('min_popularity') &&
        !q.has('max_difficulty') &&
        !q.has('max_rank'),
    )
    await p.getByRole('button', { name: 'Filtreleri temizle', exact: true }).click()
    await clear
    await p.getByTitle('Geçmiş', { exact: true }).click()
    const dialog = p.getByRole('dialog')
    await dialog.getByText('HTTP 200 ↓').first().waitFor()
    const text = await dialog.innerText()
    assert.equal((text.match(/Bekliyor/g) || []).length, 1)
    assert.match(text, /Ağ hatası/)
    assert.match(text, /Eksik yanıt/)
    assert.doesNotMatch(text, /sensitive/)
    assert.equal(await dialog.locator('a[download][href="/api/v1/raw/3"]').count(), 1)
    assert.equal(await dialog.locator('a[download][href="/api/v1/raw/4"]').count(), 1)
    assert.equal(await dialog.locator('a[download][href="/api/v1/raw/2"]').count(), 0)
    await dialog.getByRole('button', { name: 'Aç', exact: true }).click()
    await p
      .locator('.page-title')
      .getByText(/Ölçüm.*00:05.*Planlanan zaman.*23:59/)
      .waitFor()
    await p.route('**/api/v1/dashboard', async (r) => {
      const response = await r.fetch()
      const data = await response.json()
      await r.fulfill({ json: { ...data, apps: [{ track_id: '1501', name: 'Notes' }] } })
    })
    await p.route('**/api/v1/discoveries?*',r=>r.fulfill({json:{total:1,items:[{id:71,app_id:1501,country:'BR',locale:'pt-BR',state:'running',results:1,progress:1}]}}))
    await p.route('**/api/v1/discoveries/71/results?*',r=>r.fulfill({json:{total:1,items:[{...run,id:3,run_id:83,source:'title',received_at}]}}))
    await p.goto(url+'/#discover?id=1501&country=BR&locale=pt-BR')
    const row=p.locator('tbody tr').filter({hasText:'estudo'})
    assert.match(await row.innerText(), /00:05/)
    const sort=p.waitForRequest('**/discoveries/71/results?*sort=-received_at&offset=0')
    await p.getByRole('button',{name:/Ölçüm/}).first().click()
    await sort
    await row.getByTitle('Sonuçları aç').click()
    await p.waitForURL('**/#result?id=83')
    assert.deepEqual(errors, [])
  } finally {
    await p.close()
  }
}
