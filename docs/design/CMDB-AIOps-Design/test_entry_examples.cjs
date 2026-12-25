// Run locally with Playwright from the web workspace. This page never needs the CMDB service.
const assert = require('node:assert/strict')
const path = require('node:path')
const { pathToFileURL } = require('node:url')
const { chromium } = require(require.resolve('playwright', { paths: [path.resolve(__dirname, '../../../web')] }))

async function run() {
  const browser = await chromium.launch({ executablePath: process.env.CHROMIUM_PATH || undefined })
  try {
    const page = await browser.newPage({ offline: true })
    const errors = []
    page.on('pageerror', e => errors.push(e.message))
    page.on('request', r => { if (!r.url().startsWith('file:')) errors.push('network') })
    page.setDefaultTimeout(4000)
    await page.goto(pathToFileURL(path.join(__dirname, 'entry-examples.html')).href)
    assert.deepEqual(errors, [])
    await page.selectOption('#scenario', 'B04')
    assert.match(await page.textContent('#detail'), /dr_protection_group/)
    await page.click('[data-other="bus"]')
    await page.click('[data-other="broker1"]')
    const payload = JSON.parse(await page.textContent('#raw1'))
    assert.equal(payload.dry_run, true)
    assert.equal(payload.items[0].model, 'mq_broker')
    assert.equal(payload.items[0].values.listen_port, 9092)
    assert.ok(!('mq_broker_code' in payload.items[0].values))
    await page.click('#catalog')
    assert.match(await page.textContent('#count'), /118 个模型/)
    await page.fill('#find', '#145')
    assert.equal(await page.locator('#items button').count(), 2)
    assert.match(await page.textContent('#detail'), /MANAGES/)
    await page.fill('#find', 'nothing-matches-here')
    assert.equal(await page.locator('#items button').count(), 0)
    await page.click('#clear')
    for (const width of [390, 768, 1280, 1920]) {
      await page.setViewportSize({ width, height: 940 })
      await page.emulateMedia({ colorScheme: [390, 1280].includes(width) ? 'light' : 'dark' })
      const total = await page.evaluate(() => {
        for (const a of Object.keys(scene.nodes)) {
          choose(a)
          if (document.documentElement.scrollWidth > innerWidth || document.querySelector('#detail').scrollWidth > document.querySelector('#detail').clientWidth + 1) throw Error(a)
          if (document.querySelectorAll('.field').length !== Object.keys(scene.nodes[a].values).length) throw Error(a)
        }
        choose('mq_cluster')
        return new Set(Object.values(scene.nodes).map(n => n.model)).size
      })
      assert.equal(total, 118)
      if (process.env.EXAMPLE_SHOTS) await page.screenshot({ path: path.join(process.env.EXAMPLE_SHOTS, 'examples-' + width + '.png') })
    }
    for (const key of await page.locator('#scenario option').evaluateAll(options => options.map(o => o.value))) {
      await page.selectOption('#scenario', key)
      assert.ok(await page.locator('#detail .field').count())
    }
    assert.deepEqual(errors, [])
    console.log('OK 118 models, all scenarios, projected payload, protection group, #145 and 4 widths')
  } finally {
    await browser.close()
  }
}
run().catch(e => { console.error(e); process.exitCode = 1 })
