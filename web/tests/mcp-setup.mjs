import assert from 'node:assert/strict'

export async function mcpSetup(browser, url) {
  for (const mac of [false, true]) {
    const page = await browser.newPage({ viewport: { width: mac ? 1180 : 360, height: 780 } })
    page.setDefaultTimeout(6000)
    const errors = []
    const writes = []
    page.on('request', (r) => {
      if (r.method() !== 'GET') writes.push(r.method())
    })
    page.on('pageerror', (e) => errors.push(e.message))
    await page.addInitScript((mac) => {
      if (mac) {
        window.findASOMac = true
      } else {
        localStorage.setItem('findaso.language', 'tr')
      }
      Object.defineProperty(navigator, 'clipboard', {
        configurable: true,
        value: {
          writeText: async (text) => {
            window.copied = text
          },
        },
      })
    }, mac)
    const dialog = page.locator('[role=dialog]:not(.guide)')
    const guide = page.locator('.guide')
    const advance = () => guide.getByRole('button', { name: /^(Sonraki|Daha sonra|Next|Later)$/ }).click()
    const click = (name) => dialog.getByRole('button', { name, exact: true }).click()
    const pickup = () => page.evaluate(() => window.copied)
    const source = mac ? 'mac' : 'docker'
    const name = mac ? 'findaso-mac' : 'findaso'
    const exe = mac ? '/Applications/FindASO.app/Contents/MacOS/findaso-core' : 'docker'
    const args = mac ? ['desktop-mcp'] : ['compose', '-p', 'findaso', 'exec', '-T', 'app', '/findaso', 'mcp']
    const fits = async () =>
      assert.ok(
        await dialog.evaluate((el) =>
          [el, ...el.querySelectorAll('button,pre')].every((e) => e.scrollWidth <= e.clientWidth + 1),
        ),
      )
    try {
      await page.goto(url + '/#overview?guide=1')
      await advance()
      await guide.getByRole('button', { name: mac ? 'Skip this step' : 'Bu adımı atla' }).click()
      await advance()
      await advance()
      await advance()
      const trigger = page.locator('.guide [data-mcp-source="' + source + '"]')
      await trigger.click()
      await dialog
        .getByRole('heading', { name: mac ? 'Connect Claude or Codex' : 'Claude veya Codex’i bağlayın' })
        .waitFor()
      assert.equal(
        await dialog.getByRole('button', { name: 'Codex', exact: true }).getAttribute('aria-pressed'),
        'true',
      )
      await click(mac ? 'Copy command' : 'Komutu kopyala')
      assert.equal(await pickup(), ['codex mcp add', name, '--', exe, ...args].join(' '))
      await fits()
      await dialog.locator('summary').first().click()
      await click(mac ? 'Copy settings' : 'Ayarları kopyala')
      const config = await pickup()
      assert.ok(config.startsWith('[mcp_servers.' + name + ']\n'))
      assert.ok(config.endsWith('args = ' + JSON.stringify(args)))
      await click('Claude Code')
      await click(mac ? 'Copy command' : 'Komutu kopyala')
      assert.equal(
        await pickup(),
        ['claude mcp add --transport stdio --scope local', name, '--', exe, ...args].join(' '),
      )
      await click('Claude Desktop')
      await click(mac ? 'Copy settings' : 'Ayarları kopyala')
      const { mcpServers } = JSON.parse(await pickup())
      assert.deepEqual(Object.keys(mcpServers), [name])
      assert.deepEqual(mcpServers[name].args, args)
      assert.equal(
        mcpServers[name].command,
        !mac && (await page.evaluate(() => navigator.platform.startsWith('Mac')))
          ? '/usr/local/bin/docker'
          : exe,
      )
      await click(mac ? 'Copy question' : 'Soruyu kopyala')
      assert.ok((await pickup()).includes(name) && (await pickup()).includes('system_status'))
      await fits()
      await page.keyboard.press('Escape')
      await dialog.waitFor({ state: 'hidden' })
      await page.locator('.guide li[aria-current=step]').filter({ hasText: '6' }).waitFor()
      await advance()
      await advance()
      await guide.getByRole('button', { name: mac ? 'Finish' : 'Bitir', exact: true }).click()
      await guide.waitFor({ state: 'hidden' })
      await page.goto(url + '/#settings')
      await page.getByRole('button', { name: mac ? 'Show setup' : 'Kurulumu göster' }).click()
      await page.evaluate(() => Object.defineProperty(navigator, 'clipboard', { value: undefined }))
      await click(mac ? 'Copy command' : 'Komutu kopyala')
      await dialog.getByRole('alert').waitFor()
      const manual = dialog.getByRole('textbox')
      assert.equal(await manual.inputValue(), ['codex mcp add', name, '--', exe, ...args].join(' '))
      assert.ok(
        await manual.evaluate(
          (f) =>
            f.readOnly &&
            f === document.activeElement &&
            f.selectionStart === 0 &&
            f.selectionEnd === f.value.length,
        ),
      )
      await dialog.locator('summary').last().click()
      await fits()
      assert.deepEqual(writes, [])
      assert.deepEqual(errors, [])
    } finally {
      await page.close()
    }
  }
}
