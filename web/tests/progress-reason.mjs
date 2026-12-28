import assert from 'node:assert/strict'

export async function progressReason(browser, url) {
  const dashboard = await (await fetch(url + '/api/v1/dashboard')).json()
  const app = { track_id: '1901', name: 'Calendar', market_country: 'BR', market_locale: 'pt-BR' }
  for (const language of ['tr', 'en']) {
    const p = await browser.newPage({ timezoneId: 'UTC' })
    p.setDefaultTimeout(5000)
    const errors = []
    p.on('pageerror', (e) => errors.push(e.message))
    try {
      const en = language === 'en'
      await p.addInitScript((lang) => localStorage.setItem('findaso.language', lang), language)
      await p.route('**/api/v1/dashboard', (r) => r.fulfill({ json: { ...dashboard, apps: [app] } }))
      let record={id:31,app_id:1901,state:'running',revision:1,results:100,progress:3,phase:'metadata',country:'BR',locale:'pt-BR'}
      const rows=[record]
      await p.route('**/api/v1/discoveries?*',r=>r.fulfill({json:{items:rows,total:rows.length}}))
      await p.route('**/api/v1/discoveries/*/results?*',r=>{
        const q=new URL(r.request().url()).searchParams
        const n=Number(q.get('offset'))
        return r.fulfill({json:{total:100,items:Array.from({length:50},(_,i)=>({id:i+n,term:'example '+(n+i),source:'title',state:'done',run_id:i+n+1,country:'BR',locale:'pt-BR'}))}})
      })
      await p.route('**/api/v1/discoveries',r=>{
        const body=r.request().postDataJSON()
        assert.equal(body.stop_id,31);assert.equal(body.stop_revision,1)
        record.state='paused'
        rows.unshift({...record,id:32,state:'running',phase:'ai'})
        return r.fulfill({json:rows[0]})
      })
      await p.goto(url+'/#discover?id=1901&country=BR&locale=pt-BR')
      await p.getByText(en?'Waiting for app details':'Uygulama ayrıntıları bekleniyor',{exact:true}).waitFor()
      const btn=name=>p.getByRole('button',{name,exact:true})
      await btn(en?'Next':'Sonraki').click()
      await p.getByText('example 50',{exact:true}).waitFor()
      await btn(en?'Start discovery':'Keşfi başlat').click()
      await btn(en?'Pause and start':'Durdur ve başlat').click()
      await p.getByText(en?'Waiting for AI suggestions':'Yapay zekâ önerileri bekleniyor',{exact:true}).waitFor()
      assert.deepEqual(errors, [])
    } finally {
      await p.close()
    }
  }
}
