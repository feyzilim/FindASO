import assert from 'node:assert/strict'

export async function pagination(browser, url) {
  const p = await browser.newPage({ viewport: { width: 390, height: 844 }, hasTouch: true })
  const calls = []
  const errors = []
  p.on('pageerror', (e) => errors.push(e.message))
  p.setDefaultTimeout(5000)
  const pager = p.getByRole('navigation', { name: 'Sayfalama' })
  const button = (name) => pager.getByRole('button', { name, exact: true })
  const current = async (number) => {
    await pager
      .locator('[aria-current="page"]')
      .filter({ hasText: new RegExp('^' + number + '$') })
      .waitFor()
    assert.equal(await pager.evaluate((n) => n.scrollWidth <= n.clientWidth), true)
  }
  try {
    await p.route('**/*', (r) =>
      r
        .request()
        .url()
        .startsWith(url + '/')
        ? r.continue()
        : r.abort(),
    )
    await p.route('**/api/v1/watches?*', (r) => {
      const q = Object.fromEntries(new URL(r.request().url()).searchParams)
      const offset = Number(q.offset)
      calls.push(offset)
      const total = 201
      return r.fulfill({
        json: {
          total,
          items: Array.from({ length: Math.min(20, total - offset) }, (_, i) => ({
            term: 'row ' + (offset + i + 1),
            watch_id: offset + i + 1,
            country: 'BR',
            locale: 'pt-BR',
            last_run_id: 1,
            last_run_state: 'done',
            interval_seconds: 0,
          })),
        },
      })
    })
    await p.goto(url + '/#searches')
    await current(1)
    assert.equal(await button('Önceki').isDisabled(), true)
    await button('Sayfa 4').tap()
    await current(4)
    await p.getByText('row 61', { exact: true }).waitFor()
    assert.deepEqual(calls, [0, 60])
    const jump = pager.getByLabel('Sayfa numarası')
    await jump.fill('12')
    await button('Git').tap()
    assert.equal(await jump.evaluate((el) => el.validity.rangeOverflow), true)
    await jump.fill('7')
    await jump.press('Enter')
    await current(7)
    await button('Sayfa 11').tap()
    await current(11)
    await p.getByText('row 201', { exact: true }).waitFor()
    assert.equal(await p.locator('main tbody tr').count(), 1)
    assert.equal(await button('Sonraki').isDisabled(), true)
    await button('Önceki').tap()
    await current(10)
    await button('Sayfa 1').tap()
    await current(1)
    assert.deepEqual(calls, [0, 60, 120, 200, 180, 0])

    await p.route('**/api/v1/jobs?*', (r) => {
      const q = new URL(r.request().url()).searchParams
      assert.equal(q.get('paged'), 'true')
      const offset = Number(q.get('offset'))
      const total = 100
      return r.fulfill({
        json: {
          total,
          items: Array.from({ length: 25 }, (_, i) => ({
            kind: 'search',
            state: 'queued',
            term: 'job ' + (offset + i + 1),
            run_id: offset + i + 1,
            country: 'AT',
            locale: 'de-DE',
            http_attempts: 0,
          })),
        },
      })
    })
    await p.goto(url + '/#jobs')
    await button('Sayfa 4').tap()
    await current(4)
    await p.getByText('job 76', { exact: true }).waitFor()
    assert.equal(await button('Sonraki').isDisabled(), true)
    assert.equal(await button('Sayfa 5').count(), 0)
    await button('Sayfa 2').tap()
    await p.getByText('job 26', { exact: true }).waitFor()
    assert.deepEqual(errors, [])
  } finally {
    await p.close()
  }
}
