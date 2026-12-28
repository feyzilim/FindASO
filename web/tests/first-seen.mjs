import assert from 'node:assert/strict'

export async function firstSeen(browser, url) {
  const p = await browser.newPage({
    timezoneId: 'UTC',
    hasTouch: true,
    viewport: { width: 1370, height: 900 },
  })
  p.setDefaultTimeout(5000)
  const errors = []
  p.on('pageerror', (e) => errors.push(e.message))
  const icon = 'https://is1-ssl.mzstatic.com/test/first-seen'
  const app = { track_id: '501', name: 'Stampify', icon, top_10_keywords: 1 }
  const stats = {
    as_of: '2026-12-25T10:00:00Z',
    requests: 41,
    new_keywords: 24,
    matches: 1,
    top10: 2,
    matches_per_100: 2.44,
    top10_per_100: 4.88,
  }
  const items = Array.from({ length: 11 }, (_, i) => ({
    track_id: 501,
    name: i === 0 ? 'Briefmarken Wert' : null,
    watch_id: i + 1,
    run_id: 600 + i,
    term: i < 2 ? 'briefmarken' : 'term ' + i,
    country: 'DE',
    locale: i === 1 ? 'en-GB' : 'de-DE',
    received_at: i === 0 ? '2026-12-25T00:05:00Z' : '2026-12-20T12:30:00Z',
    first_top10_at: i < 2 ? '2026-12-25T00:05:00Z' : null,
    position: i === 0 ? 8 : 10 + i,
    difficulty_score: i ? null : 0,
    popularity_score: i ? null : 5,
  }))
  const queries = []
  let state = 'error'
  try {
    await p.route('**/*', (r) =>
      r
        .request()
        .url()
        .startsWith(url + '/')
        ? r.continue()
        : r.abort(),
    )
    await p.route(icon, (r) =>
      r.fulfill({ contentType: 'image/svg+xml', body: '<svg xmlns="http://www.w3.org/2000/svg"/>' }),
    )
    await p.route('**/api/v1/dashboard', (r) =>
      r.fulfill({
        json: {
          counts: { searches: 0, apps: 1, ranks: 0, keywords: 0, ads: 0 },
          recent: [],
          countries: [],
          apps: [app],
          lookup_targets: [],
        },
      }),
    )
    await p.route('**/api/v1/dashboard/first-seen?*', (r) => {
      const q = Object.fromEntries(new URL(r.request().url()).searchParams)
      queries.push(q)
      if (state === 'error') return r.fulfill({ status: 503, json: { error: 'offline' } })
      if (state === 'empty')
        return r.fulfill({
          json: {
            total: 0,
            items: [],
            stats: {
              ...stats,
              requests: 0,
              new_keywords: 0,
              matches: 0,
              top10: 0,
              matches_per_100: null,
              top10_per_100: null,
            },
          },
        })
      const ordered = q.sort === '-position' ? [...items].reverse() : items
      return r.fulfill({
        json: { total: items.length, stats, items: ordered.slice(+q.offset, +q.offset + +q.limit) },
      })
    })
    await p.route('**/api/v1/searches/601', (r) =>
      r.fulfill({
        json: {
          ...items[1],
          state: 'done',
          result_count: 0,
          results: [],
          scheduled_at: items[1].received_at,
        },
      }),
    )
    await p.goto(url + '/#apps')
    await p
      .getByRole('button', { name: /Stampify/ })
      .first()
      .waitFor()
    assert.equal(queries.length, 0)
    await p.goto(url + '/#overview')
    const section = p.getByRole('region', { name: 'İlk kez bulundu' })
    await section.getByRole('alert').waitFor()
    await p.getByRole('button', { name: 'Yeni arama', exact: true }).waitFor()
    state = 'empty'
    await section.getByRole('button', { name: 'Tekrar dene' }).click()
    await section.getByText('İzlenen uygulamalar henüz kayıtlı aramalarda görünmedi.').waitFor()
    assert.equal(await section.getByText('100 istekte —').count(), 2)
    state = 'ready'
    await p.reload()
    await section.getByText('Tüm geçmiş · 11 eşleşme').waitFor()
    assert.deepEqual(queries.at(-1), { limit: '10', offset: '0', sort: '-received_at' })
    assert.deepEqual(await section.locator('dd b').allTextContents(), ['41', '24', '1', '2'])
    assert.deepEqual(await section.locator('dd span').allTextContents(), [
      '100 istekte 2,44',
      '100 istekte 4,88',
    ])
    const rows = section.locator('tbody tr')
    assert.equal(await rows.count(), 10)
    assert.equal(await rows.first().locator('img').getAttribute('src'), icon)
    assert.match(await rows.first().innerText(), /Briefmarken Wert/)
    assert.deepEqual(
      await rows
        .first()
        .locator('td')
        .allInnerTexts()
        .then((cells) => cells.slice(2, 5)),
      ['#8', '5', '0'],
    )
    const second = await rows.nth(1).locator('td').allInnerTexts()
    assert.deepEqual(second.slice(2, 5), ['#11', '—', '—'])
    assert.match(second[5], /12:30/)
    assert.match(second[6], /00:05/)
    const action = (name) => section.getByRole('button', { name, exact: true })
    const extra = Array.from({ length: 30 }, (_, i) => ({
      ...items[0], run_id: 1000+i, watch_id: 900+i, term: 'direct ' + i,
    }))
    items.push(...extra)
    await action('Sonraki').click()
    await section.getByText('Tüm geçmiş · 41 eşleşme').waitFor()
    await action('Sayfa 4').click()
    await section.getByText('direct 19', {exact:true}).waitFor()
    assert.equal(queries.at(-1).offset, '29')
    await action('Sayfa 1').click()
    await rows.first().getByText('#8').waitFor()
    await action('Sayfa 2').click()
    await section.getByText('term 10', { exact: true }).waitFor()
    await action('Sayfa 3').click()
    await section.getByText('direct 9', { exact: true }).waitFor()
    // Returning to a visited page must check its boundary, even at the same total.
    items.unshift({ ...items[0], run_id: 8001, watch_id: 9001, term: 'inserted before page' })
    items.pop()
    await action('Önceki').click()
    await section.getByText('Liste değişti. İlk sayfa yeniden açıldı.').waitFor()
    await rows.first().getByText('inserted before page').waitFor()
    items.shift()
    items.splice(11)
    await action('Popülerlik').click()
    await rows.first().getByText('#8').waitFor()
    assert.equal(queries.at(-1).sort, '-popularity_score')
    state = 'error'
    await action('Sonraki').click()
    await section.getByRole('alert').waitFor()
    assert.equal(await action('İlk sıra').isVisible(), true)
    assert.equal(await section.locator('dd b').count(), 4)
    state = 'ready'
    await action('Önceki').click()
    await rows.first().getByText('#8').waitFor()
    // A new match inserted ahead of us must not silently repeat the old last row.
    items.unshift({ ...items[0], run_id: 881, watch_id: 885, term: 'new entry' })
    await action('Sonraki').click()
    await section.getByText('Liste değişti. İlk sayfa yeniden açıldı.').waitFor()
    await rows.first().getByText('new entry').waitFor()
    // Removal before the boundary must not skip a row either.
    items.shift()
    await action('Sonraki').click()
    await section.getByText('Tüm geçmiş · 11 eşleşme').waitFor()
    await rows.first().getByText('#8').waitFor()
    assert.equal(queries.at(-1).offset, '0')
    await action('Sonraki').click()
    await section.getByText('term 10', { exact: true }).waitFor()
    assert.equal(await rows.count(), 1)
    assert.equal(queries.at(-1).offset, '9')
    assert.equal(queries.at(-1).limit, '11')
    await action('İlk sıra').click()
    await rows.first().getByText('#8').waitFor()
    assert.deepEqual(queries.at(-1), { limit: '10', offset: '0', sort: 'position' })
    await action('İlk sıra').click()
    await rows.first().getByText('#20').waitFor()
    assert.equal(queries.at(-1).sort, '-position')
    await p.setViewportSize({ width: 390, height: 844 })
    await action('İlk görünüm').tap()
    const result = section.getByRole('link', { name: /Stampify · briefmarken · DE · en-GB/ })
    await result.waitFor()
    assert.equal(queries.at(-1).sort, '-received_at')
    assert.ok(
      await rows
        .nth(1)
        .locator('td')
        .evaluateAll((cells) =>
          cells.every((cell) => {
            const rect = cell.getBoundingClientRect()
            return rect.left >= 0 && rect.right <= innerWidth && rect.width > 0
          }),
        ),
    )
    await result.tap()
    await p.waitForURL(url + '/#result?id=601')
    await p.addInitScript(() => localStorage.setItem('findaso.language', 'en'))
    await p.reload()
    await p.goto(url + '/#overview')
    await p.getByRole('region', { name: 'First appearances' }).getByRole('button', { name: 'Popularity', exact: true }).waitFor()
    assert.deepEqual(errors, [])
  } finally {
    await p.close()
  }
}
