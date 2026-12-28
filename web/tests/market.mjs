import assert from 'node:assert/strict'
import { setTimeout as delay } from 'node:timers/promises'

export const marketButton = (p) => p.getByRole('button').and(p.locator('[data-slot="market-trigger"]'))
const country = (p, code) => p.locator('[role=option][data-country="' + code + '"]')
const language = (p, code) => p.locator('[role=option][data-locale="' + code + '"]')
export async function marketChoice(p, code, locale, query = code, flag, trigger = marketButton(p)) {
  await trigger.click()
  const search = p.getByLabel('Ülke, dil veya kod ara', { exact: true })
  if (query) await search.fill(query)
  const row = country(p, code)
  if (flag) await row.locator('.flag').filter({ hasText: flag }).waitFor()
  if (locale === undefined) {
    await row.click()
    if (await search.isVisible()) await search.press('Escape')
  } else {
    await row.hover()
    await p.locator('[data-active][data-country="' + code + '"]').waitFor()
    await language(p, locale).click()
    assert.equal(await trigger.getAttribute('data-locale'), locale)
  }
  await search.waitFor({ state: 'hidden' })
  assert.equal(await trigger.getAttribute('data-country'), code)
  if (flag) await trigger.locator('.flag').filter({ hasText: flag }).waitFor()
}

export async function marketPicker(browser, url) {
  for (const mobile of [false, true]) {
    const p = await browser.newPage({
      viewport: mobile ? { width: 390, height: 800 } : { width: 1370, height: 870 },
      hasTouch: mobile,
    })
    p.setDefaultTimeout(4500)
    const errors = []
    const calls = []
    p.on('pageerror', (e) => errors.push(e.message))
    try {
      await p.route('**/*', (r) =>
        r
          .request()
          .url()
          .startsWith(url + '/')
          ? r.continue()
          : r.abort(),
      )
      const requests = []
      const finished = new Set()
      await p.route('**/api/v1/apps/1999/lookup/once', (r) => {
        requests.push(r.request().postDataJSON())
        return r.fulfill({ json: { track_id: '1999', lookup_run_id: requests.length } })
      })
      await p.route('**/api/v1/lookups/*', (r) => {
        const id = Number(r.request().url().split('/').at(-1))
        const market = requests[id - 1]
        finished.add(market.country + market.locale)
        return r.fulfill({ json: { ...market, state: 'done', apps: [{ track_id: '1999' }] } })
      })
      await p.route('**/api/v1/apps/1999/detail?*', (r) => {
        const { country, locale } = Object.fromEntries(new URL(r.request().url()).searchParams)
        calls.push([country, locale])
        if (locale !== 'de-DE' && !finished.has(country + locale)) {
          return r.fulfill({ json: { metadata: null } })
        }
        return r.fulfill({
          json: {
            source: 'lookup',
            country,
            locale,
            attempt_id: calls.length,
            content_language: locale === 'en-GB' ? 'en' : null,
            metadata: { trackName: 'Same name', description: 'Same description' },
          },
        })
      })
      await p.goto(url + '/#app?id=1999&country=AT&locale=de-DE')
      await p.getByText('Yanıt dili · Apple belirtmedi', { exact: true }).waitFor()
      const trigger = marketButton(p)
      assert.equal(await trigger.count(), 1)
      const tap = async (locator) => (mobile ? locator.tap() : locator.click())
      await tap(trigger)
      const input = p.getByLabel('Ülke, dil veya kod ara', { exact: true })
      if (!mobile) {
        await input.fill('turkiye')
        await country(p, 'TR').hover()
        await language(p, 'tr').waitFor()
        assert.equal(await trigger.getAttribute('data-country'), 'AT')
        assert.deepEqual(calls, [['AT', 'de-DE']])
        await input.press('Escape')
        await trigger.click()
        await input.press('ArrowRight')
        await p.keyboard.press('ArrowLeft')
        assert.equal(await country(p, 'AT').evaluate((x) => x === document.activeElement), true)
        await p.keyboard.press('ArrowRight')
        assert.equal(await language(p, 'de-DE').evaluate((x) => x === document.activeElement), true)
        await p.keyboard.press('ArrowDown')
        await p.keyboard.press('Enter')
      } else {
        await input.fill('AT')
        await tap(country(p, 'AT'))
        await tap(language(p, 'en-GB'))
      }
      await p.getByText('Yanıt dili · en', { exact: true }).waitFor()
      assert.equal(await trigger.getAttribute('data-locale'), 'en-GB')
      assert.equal(new URL(p.url().split('#')[1], url).searchParams.get('locale'), 'en-GB')
      assert.match(await p.getByText('App Store’da aç').getAttribute('href'), /\/at\/app\/id1999\?l=en-GB$/)
      await tap(trigger)
      await input.fill('BR')
      await tap(country(p, 'BR'))
      assert.equal(await trigger.getAttribute('data-locale'), 'pt-BR')
      assert.equal(await language(p, 'pt-BR').getAttribute('aria-selected'), 'true')
      assert.equal(await language(p, 'de-DE').count(), 0)
      const box = await p.getByRole('dialog', { name: 'Ülke ve dil' }).boundingBox()
      assert.ok(
        box.x >= 0 &&
          box.y >= 0 &&
          box.x + box.width <= p.viewportSize().width &&
          box.y + box.height <= p.viewportSize().height,
      )
      if (process.env.FINDASO_PANEL_ARTIFACTS)
        await p.screenshot({
          path: process.env.FINDASO_PANEL_ARTIFACTS + '/market-' + (mobile ? 'mobile' : 'desktop') + '.png',
        })
      await delay(350)
      assert.deepEqual(requests, [{ country: 'AT', locale: 'en-GB' }])
      await tap(language(p, 'pt-BR'))
      await input.waitFor({ state: 'hidden' })
      await p.getByText('Yanıt dili · Apple belirtmedi', { exact: true }).waitFor()
      assert.deepEqual(calls, [
        ['AT', 'de-DE'],
        ['AT', 'en-GB'],
        ['AT', 'en-GB'],
        ['BR', 'pt-BR'],
        ['BR', 'pt-BR'],
      ])
      assert.deepEqual(requests, [
        { country: 'AT', locale: 'en-GB' },
        { country: 'BR', locale: 'pt-BR' },
      ])
      await tap(trigger)
      await input.fill('TR')
      await tap(country(p, 'TR'))
      await delay(350)
      await tap(language(p, 'tr'))
      await p.getByRole('heading', { name: 'Same name' }).waitFor()
      assert.deepEqual(requests.slice(2), [{ country: 'TR', locale: 'tr' }])
      if (!mobile) {
        await p.goto(url + '/#lookup?country=AT')
        await p.waitForURL(url + '/#apps')
        await p.getByRole('heading', { name: 'Uygulamalarım' }).waitFor()
        await p.goto(url + '/#system')
        await p.waitForURL(url + '/#settings?tab=system')
        await p.getByText('Derleme kimliği',{exact:true}).waitFor()

        await p.route('**/api/v1/watches?*', (r) => r.fulfill({ json: { items: [], total: 0 } }))
        await p.goto(url + '/#tracking?locale=%25')
        await p.getByRole('button', { name: 'Ülke ve dil filtresi' }).waitFor()
        await trigger.click()
        await input.fill('en-GB')
        const scoped = p.waitForRequest(
          (r) => r.url().includes('/watches?') && new URL(r.url()).searchParams.get('locale') === 'en-GB',
        )
        await input.press('Enter')
        assert.equal(new URL((await scoped).url()).searchParams.has('country'), false)
        assert.equal(await trigger.getAttribute('data-locale'), 'en-GB')
        await marketChoice(p, 'AT', '')
        assert.equal(await trigger.getAttribute('data-locale'), '')
        await marketChoice(p, '')
        assert.equal(await trigger.getAttribute('data-country'), '')
        assert.equal(await trigger.getAttribute('data-locale'), '')
      }
      assert.deepEqual(errors, [])
    } finally {
      await p.close()
    }
  }
}
