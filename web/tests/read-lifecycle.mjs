import assert from 'node:assert/strict'

// Use the ten-second jobs poll to exercise useData without touching the worker queue.
export async function readLifecycle(browser, url) {
  const p = await browser.newPage({ timezoneId: 'UTC' })
  p.setDefaultTimeout(5000)
  const errors = []
  const writes = []
  let jobs = 0
  let models = 0
  const slow = Promise.withResolvers()
  const late = Promise.withResolvers()
  const button = (name) => p.getByRole('button', { name, exact: true })
  const focus = () =>
    p.evaluate(() => {
      window.dispatchEvent(new Event('focus'))
      window.dispatchEvent(new Event('focus'))
    })
  const hide = (hidden) =>
    p.evaluate((hidden) => {
      Object.defineProperty(document, 'hidden', { configurable: true, value: hidden })
      document.dispatchEvent(new Event('visibilitychange'))
    }, hidden)
  const jobsURL = '**/api/v1/jobs?**'
  p.on('pageerror', (e) => errors.push(e.message))
  try {
    await p.clock.install()
    await p.route('**/*', async (r) => {
      const req = r.request()
      if (!req.url().startsWith(url + '/')) return r.abort()
      const { pathname } = new URL(req.url())
      if (req.method() !== 'GET') {
        writes.push(req.method() + ' ' + pathname)
        return r.fulfill({ json: {} })
      }
      if (pathname === '/api/v1/status') {
        const empty = { queued: 0, processing: 0 }
        return r.fulfill({
          json: { ...empty, lookup: empty, live: true, workers: { ready: writes.length > 0 } },
        })
      }
      if (pathname === '/api/v1/settings/openrouter/models') {
        models++
        return r.fulfill({ json: [] })
      }
      if (pathname === '/api/v1/settings/openrouter')
        return r.fulfill({ json: { model: 'test/model', storage: true, configured: true } })
      if (pathname !== '/api/v1/jobs') return r.continue()
      const id = ++jobs
      if (id === 2) {
        await slow.promise
        return r.fulfill({ status: 503, json: { error: 'jobs-offline' } })
      }
      if (id === 5) await late.promise
      return r.fulfill({
        json: {total: 1, items: [
          {
            kind: 'search',
            state: 'queued',
            term: 'job-' + id,
            run_id: id,
            country: 'AT',
            locale: 'de-DE',
            http_attempts: 0,
          },
        ]},
      })
    })

    await p.goto(url + '/#jobs')
    await button('job-1').waitFor()
    await focus()
    assert.equal(jobs, 1)

    // Advance the wall clock without firing timers. Only focus can wake this poll.
    await p.clock.setSystemTime((await p.evaluate(() => Date.now())) + 11_000)
    const slowRequest = p.waitForRequest(jobsURL)
    await focus()
    await slowRequest
    await p.clock.fastForward(25_000)
    await focus()
    slow.resolve()
    await p.getByRole('alert').filter({ hasText: 'jobs-offline' }).waitFor()
    assert.equal(jobs, 2)
    await button('Yenile').click()
    await button('job-3').waitFor()

    // Neither a timer nor focus may read a hidden page. Returning consumes one deadline.
    await hide(true)
    await p.clock.fastForward(11_000)
    await focus()
    assert.equal(jobs, 3)
    await hide(false)
    await focus()
    await button('job-4').waitFor()
    assert.equal(jobs, 4)

    // A pending read and a queued manual retry must both stop on navigation.
    const lateRequest = p.waitForRequest(jobsURL)
    await button('Yenile').click()
    await lateRequest
    await button('Yenile').click()
    await p.locator('nav a[href="#settings"]').click()
    await button('Ayarları kaydet').waitFor()
    late.resolve()
    await button('Ayarları kaydet').click()
    await p.getByText('OpenRouter ayarları kaydedildi.', { exact: true }).waitFor()
    await button('Sistem aktif').waitFor()
    await hide(true)
    await p.clock.fastForward(65_000)
    const status = p.waitForRequest('**/api/v1/status')
    await hide(false)
    await focus()
    await status
    assert.equal(jobs, 5)
    assert.equal(models, 1)
    assert.deepEqual(writes, ['POST /api/v1/settings/openrouter'])
    assert.deepEqual(errors, [])
  } finally {
    slow.resolve()
    late.resolve()
    await p.close()
  }
}
