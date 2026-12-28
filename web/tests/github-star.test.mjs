import assert from 'node:assert/strict'
import { test } from 'node:test'
import { chromium } from 'playwright'
import { build } from 'vite'
import { composeProject, repositoryURL } from '../vite.config.ts'

test('MCP commands target the selected Compose project with a safe argument', () => {
  assert.equal(composeProject(), 'findaso')
  for (const value of ['openaso', 'findaso', 'team-42_local']) assert.equal(composeProject(value), value)
  for (const name of ['-p', 'a b', 'a\nb', 'a;echo', 'a$(id)', 'a/b', 'a"b']) {
    assert.throws(() => composeProject(name), /Invalid Compose project/)
  }
})

test('only a GitHub owner and repository are accepted', () => {
  for (const value of [
    undefined,
    '',
    'https://example.org/a',
    'a/b/c',
    'a/..',
    'a/.',
    'a/b.git',
    'a/b?x',
    'a/b#x',
    'a//b',
    'a/@b',
  ])
    assert.equal(repositoryURL(value), '')
  assert.equal(repositoryURL('sample-org/open.aso_1'), 'https://github.com/sample-org/open.aso_1')
})

// Test both release configurations without changing web/dist or contacting any external service.
async function assets(repo) {
  const previous = process.env.FINDASO_REPO
  try {
    process.env.FINDASO_REPO = repo
    const { output } = await build({ build: { write: false }, logLevel: 'silent' })
    return new Map(output.map((file) => ['/' + file.fileName, file.code ?? file.source]))
  } finally {
    if (previous === undefined) delete process.env.FINDASO_REPO
    else process.env.FINDASO_REPO = previous
  }
}

test('star invitation is optional, local and only shown once after viewing useful results', async (t) => {
  const browser = await chromium.launch()
  t.after(() => browser.close())
  const base = 'http://127.0.0.1:8098'
  const context = await browser.newContext()
  const page = await context.newPage()
  page.setDefaultTimeout(4000)
  const outbound = []
  const errors = []
  page.on('pageerror', (e) => errors.push(e.message))
  let files = await assets('')
  let state = 'done',
    empty = false
  await context.route('**/*', async (route) => {
    const req = route.request()
    const { origin, pathname } = new URL(req.url())
    if (origin !== base || req.method() !== 'GET') {
      outbound.push([req.method(), req.url(), req.headers().referer])
      return route.fulfill({ body: 'Test only' })
    }
    if (pathname === '/api/v1/searches/41') {
      const results = empty ? [] : [{ position: 1, track_id: '7', name: 'Demo', artist: 'Sample' }]
      return route.fulfill({
        json: {
          run_id: 41,
          state,
          results,
          result_count: results.length,
          term: 'notes',
          country: 'US',
          locale: 'en-US',
        },
      })
    }
    if (pathname === '/api/v1/dashboard')
      return route.fulfill({ json: { apps: [], counts: {}, countries: [], lookup_targets: [], recent: [] } })
    if (pathname === '/api/v1/status')
      return route.fulfill({ json: { queued: 0, processing: 0, lookup: { queued: 0, processing: 0 } } })
    if (pathname.startsWith('/api/'))
      return route.fulfill({
        json: pathname.endsWith('/locales')
          ? [{ country: 'US', default_locale: 'en-US', additional_locales: [] }]
          : {},
      })
    const body = files.get(pathname === '/' ? '/index.html' : pathname)
    if (!body) return route.fulfill({ status: 404, body: '' })
    const type = { js: 'text/javascript', css: 'text/css', woff2: 'font/woff2' }[pathname.split('.').pop()]
    return route.fulfill({
      contentType: type ?? 'text/html',
      body: typeof body === 'string' ? body : Buffer.from(body),
    })
  })
  await page.clock.install()
  const prompt = page.locator('.github-star')
  const key = 'findaso.githubStar.v1'
  async function visit() {
    if (page.url().startsWith(base)) await page.reload()
    else await page.goto(base + '/#result?id=41')
    await page.locator('h1').filter({ hasText: 'notes' }).waitFor({ state: 'attached' })
  }
  async function skipped() {
    await page.clock.fastForward(13000)
    await page.evaluate((k) => navigator.locks?.request(k, () => {}), key)
    assert.equal(await prompt.count(), 0)
    assert.equal(await page.evaluate((k) => localStorage.getItem(k), key), null)
  }
  await visit()
  await page.evaluate(() => localStorage.setItem('findaso.guide.v1', 'finish|US|en-US|2'))
  await visit()
  await page.locator('.guide').getByRole('button', { name: 'Finish', exact: true }).waitFor()
  assert.equal(await page.locator('.guide-star').count(), 0)
  await page.evaluate(() => localStorage.setItem('findaso.guide.v1', 'done'))
  await visit()
  await skipped()
  files = await assets('example/findaso-test')
  await page.evaluate(() => localStorage.setItem('findaso.guide.v1', 'finish|US|en-US|2'))
  await visit()
  const star = page.locator('.guide-star a')
  await star.waitFor()
  assert.equal(await star.getAttribute('href'), 'https://github.com/example/findaso-test')
  assert.equal(await star.getAttribute('rel'), 'noopener noreferrer')
  await page.locator('.guide').getByRole('button', { name: 'Finish', exact: true }).click()
  await page.clock.fastForward(13000)
  assert.equal(await prompt.count(), 0)
  assert.equal(await page.evaluate((k) => localStorage.getItem(k), key), '1')
  assert.deepEqual(outbound, [])
  await page.evaluate((k) => localStorage.removeItem(k), key)
  empty = true
  await visit()
  await skipped()
  empty = false
  state = 'failed'
  await visit()
  await skipped()
  state = 'queued'
  await visit()
  await skipped()
  state = 'done'
  await visit()
  await page.evaluate(() => Object.defineProperty(navigator, 'locks', { value: undefined }))
  await skipped()
  await page.evaluate(() => localStorage.removeItem('findaso.guide.v1'))
  await visit()
  await page.locator('.guide').waitFor()
  await skipped()
  await page.evaluate(() => localStorage.setItem('findaso.guide.v1', 'done'))
  await visit()
  await page.evaluate(() => {
    Object.defineProperty(document, 'hidden', { value: true, configurable: true })
    document.dispatchEvent(new Event('visibilitychange'))
  })
  await skipped()
  await page.evaluate(() => {
    delete document.hidden
    document.dispatchEvent(new Event('visibilitychange'))
  })
  await page.getByRole('button', { name: 'Demo' }).focus()
  await page.evaluate(() => (document.body.appendChild(document.createElement('div')).className = 'toast'))
  await skipped()
  await page.evaluate(() => document.querySelector('.toast').remove())
  await page.clock.fastForward(9000)
  assert.equal(await prompt.count(), 0)
  await page.clock.fastForward(4000)
  await prompt.getByText('Finding FindASO useful?').waitFor()
  assert.equal(await page.evaluate(() => document.activeElement.textContent), 'Demo')
  assert.equal(await page.evaluate(() => document.documentElement.dataset.findasoStar), '1')
  await prompt.getByRole('button', { name: 'No thanks' }).click()
  await prompt.waitFor({ state: 'hidden' })
  await visit()
  await page.clock.fastForward(13000)
  assert.equal(await prompt.count(), 0)
  await page.setViewportSize({ width: 360, height: 720 })
  for (const action of ['escape', 'close', 'open']) {
    await page.evaluate((k) => {
      localStorage.setItem('findaso.language', 'tr')
      localStorage.removeItem(k)
    }, key)
    await visit()
    await page.clock.fastForward(13000)
    await prompt.getByText('FindASO işinize yaradı mı?').waitFor()
    const box = await prompt.boundingBox()
    assert.ok(box.x >= 0 && box.x + box.width <= 360 && box.y >= 0 && box.y + box.height <= 720)
    assert.deepEqual(outbound, [])
    if (action === 'escape') await page.keyboard.press('Escape')
    else if (action === 'close') await prompt.getByRole('button', { name: 'Kapat' }).click()
    else {
      const link = prompt.getByRole('link', { name: 'GitHub’da yıldız ver' })
      const opened = page.waitForEvent('popup')
      await link.click()
      const tab = await opened
      assert.equal(await tab.evaluate(() => window.opener === null), true)
      await tab.close()
    }
    await prompt.waitFor({ state: 'hidden' })
    assert.equal(await page.evaluate((k) => localStorage.getItem(k), key), '1')
  }
  await page.evaluate((k) => localStorage.removeItem(k), key)
  const other = await context.newPage()
  other.setDefaultTimeout(4000)
  await Promise.all([visit(), other.goto(base + '/#result?id=41')])
  await other.getByRole('button', { name: 'Demo' }).waitFor()
  await page.clock.fastForward(13000)
  // Wait for both windows' pending checks and React updates before counting.
  await Promise.all([page, other].map((p) => p.evaluate((k) => navigator.locks.request(k, () => {}), key)))
  await page.clock.runFor(100)
  const secondPrompt = other.locator('.github-star')
  await Promise.any([prompt.waitFor(), secondPrompt.waitFor()])
  assert.equal((await prompt.count()) + (await secondPrompt.count()), 1)
  await other.close()
  assert.deepEqual(outbound, [['GET', 'https://github.com/example/findaso-test', undefined]])
  assert.deepEqual(errors, [])
})
