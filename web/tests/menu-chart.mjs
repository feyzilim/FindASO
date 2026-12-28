import assert from 'node:assert/strict'

export async function menuChart(browser, url) {
  const recent = Array.from({ length: 100 }, (_, i) => ({
    country: 'AT',
    locale: 'de-DE',
    term: 'row ' + (100 - i),
    run_id: 100 - i,
    result_count: i,
  }))
  const items = ['de-DE', 'en-GB'].map((locale, i) => ({
    country: 'AT',
    locale,
    term: 'notes',
    watch_id: i + 1,
    last_run_id: i + 101,
  }))
  const errors = []
  for (const touch of [false, true]) {
    const p = await browser.newPage({
      hasTouch: touch,
      viewport: { width: touch ? 390 : 1370, height: 844 },
      timezoneId: 'UTC',
    })
    p.setDefaultTimeout(5000)
    p.on('pageerror', (e) => errors.push(e.message))
    const button = (name) => p.getByRole('button', { name, exact: true })
    const home = async () => {
      await p.goto(url + '/#overview')
      await button('Yeni arama').waitFor()
    }
    try {
      await p.route('**/api/v1/dashboard', (r) =>
        r.fulfill({
          json: {
            counts: { searches: 100, apps: 0, ranks: 0, keywords: 100, ads: 0 },
            recent,
            countries: [],
            apps: [],
            lookup_targets: [],
          },
        }),
      )
      await p.route('**/api/v1/watches?view=quick*', (r) => r.fulfill({ json: { items } }))
      await p.route('**/api/v1/searches/*', (r) => {
        const run_id = Number(r.request().url().split('/').at(-1))
        const row = recent.find((x) => x.run_id === run_id) ?? items.find((x) => x.last_run_id === run_id)
        return r.fulfill({ json: { ...row, run_id, state: 'done', results: [] } })
      })
      if (touch) {
        await home()
        for (const width of [850, 390]) {
          await p.setViewportSize({ width, height: 844 })
          await button('Menüyü aç').press('Enter')
          const menu = p.getByRole('dialog', { name: 'Ana menü' })
          await menu.waitFor()
          await p.waitForFunction(() => document.activeElement.closest('.side[role=dialog]'))
          for (const key of ['Tab', 'Shift+Tab']) {
            for (let i = 0; i < 14; i++) {
              await p.keyboard.press(key)
              assert.ok(await menu.evaluate((el) => el.contains(document.activeElement)), width + ' ' + key)
            }
          }
          await p.keyboard.press('Escape')
          await menu.waitFor({ state: 'hidden' })
          await p.waitForFunction(() => document.activeElement.matches('.mobile-menu'))
        }
      } else {
        for (const [index, row] of items.entries()) {
          await home()
          await p.keyboard.press('Control+k')
          const dialog = p.getByRole('dialog', { name: 'Hızlı arama' })
          const input = dialog.getByRole('textbox')
          await input.fill('notes')
          const result = button('notes · Avusturya · ' + row.locale)
          await result.waitFor()
          await input.press('Tab')
          if (index === 1) await p.keyboard.press('Tab')
          assert.ok(await result.evaluate((el) => el === document.activeElement))
          await p.keyboard.press('Enter')
          await p.waitForURL(url + '/#result?id=' + row.last_run_id)
        }
      }
      for (const id of [49, 50, 51]) {
        await home()
        const range = p.locator('[aria-label="Grafikteki aramalar"]')
        await range.click()
        await p.locator('[role=option][data-value="100"]').click()
        const chart = p.getByRole('toolbar', { name: 'Arama sonuçları' })
        const result = chart.getByRole('button', { name: new RegExp('^#' + id + ' · row ' + id + ' ·') })
        await result.waitFor()
        assert.equal(await chart.getByRole('button').count(), 100)
        assert.equal(await chart.locator('button[tabindex="0"]').count(), 1)
        if (touch) {
          const bounds = await result.boundingBox()
          assert.ok(bounds.width >= 300 && bounds.height >= 44)
          await result.tap()
        } else {
          await range.press('Tab')
          assert.ok(await chart.evaluate((el) => el.contains(document.activeElement)))
          await p.keyboard.press('End')
          for (let n = 1; n < id; n++) await p.keyboard.press('ArrowRight')
          assert.ok(await result.evaluate((el) => el === document.activeElement))
          await p.keyboard.press('Tab')
          assert.equal(await chart.evaluate((el) => el.contains(document.activeElement)), false)
          await p.keyboard.press('Shift+Tab')
          assert.ok(await result.evaluate((el) => el === document.activeElement))
          await p.keyboard.press('Enter')
        }
        await p.waitForURL(url + '/#result?id=' + id)
      }
      assert.deepEqual(errors, [])
    } finally {
      await p.close()
    }
  }
}
