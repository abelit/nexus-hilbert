// Run against the offline design file. ATLAS_SHOTS is an optional private screenshot directory.
const assert = require('node:assert/strict')
const path = require('node:path')
const fs = require('node:fs')
const { pathToFileURL } = require('node:url')
const { chromium } = require(require.resolve('playwright', { paths: [path.resolve(__dirname, '../../../web')] }))
const stem = path.join(__dirname, '..', 'aiops-model-altas-cluster-best-practice')
const raw = fs.readFileSync(stem + '.json', 'utf8')
const expected = JSON.parse(raw)

async function run() {
  const browser = await chromium.launch({ executablePath: process.env.CHROMIUM_PATH || undefined })
  try {
    const page = await browser.newPage({ offline: true, colorScheme: 'light', acceptDownloads: true })
    const errors = []
    page.on('pageerror', e => { errors.push(e.message); console.error(e) })
    page.on('request', r => { if (!r.url().startsWith('file:')) errors.push('unexpected network request') })
    page.setDefaultTimeout(5000)
    await page.goto(pathToFileURL(stem + '.html').href)
    assert.deepEqual(errors, [])
    assert.equal((await page.textContent('#atlas-data')) === raw, true)
    const shot = async name => {
      if (process.env.ATLAS_SHOTS) await page.screenshot({ path: path.join(process.env.ATLAS_SHOTS, name + '.png') })
    }
    const click = (a, k='') => page.locator(`[data-a="${a}"][data-k="${k}"]`).first().click()
    const overflows = async () => {
      const result = await page.evaluate(() => ({
        width: document.documentElement.clientWidth,
        scroll: document.documentElement.scrollWidth,
        outside: [...document.querySelectorAll('main .panel, aside, .flow, .table, main button, main select')]
          .filter(el => !el.closest('td') && el.getBoundingClientRect().right > innerWidth+1)
          .map(el => el.className)
      }))
      assert.equal(result.width, result.scroll, JSON.stringify(result))
      assert.deepEqual(result.outside, [])
    }
    await shot('overview')
    const download = async action => {
      const pending = page.waitForEvent('download')
      await page.locator(`[data-a="${action}"]`).first().click()
      return fs.readFileSync(await (await pending).path(), 'utf8')
    }
    assert.equal((await download('download')) === raw, true)
    assert.deepEqual(JSON.parse(await download('sample')).example, expected.cases[0])
    for (const c of expected.cases) {
      await click('scene', c.id)
      assert.equal(await page.textContent('h2'), c.title)
      assert.equal(await page.locator('#target option').count(), Object.keys(c.nodes).length)
      await page.selectOption('#target', Object.keys(c.nodes).at(-1))
      await page.locator('.rail .arrow').first().click()
      assert.match(await page.textContent('.inspection pre'), /observed_at/)
      await click('view', '1')
      const counts = await page.locator('#content tbody').evaluateAll(nodes => nodes.map(n => n.rows.length))
      assert.deepEqual(counts.slice(0,2), [Object.keys(c.nodes).length, c.edges.length])
      await page.locator('#content details summary').last().click()
      assert.ok((await page.textContent('#content details')).includes('需逐实例核实'))
      await click('view', '2')
      assert.equal(await page.locator('.fault').count(), c.faults.length)
      for (const [i, f] of c.history.entries()) {
        await click('frame', i)
        assert.ok((await page.textContent('#content')).includes(f.probe))
      }
      await click('view', '3')
      assert.deepEqual(JSON.parse(await page.textContent('#content pre')), c)
    }
    await click('tab', '2')
    for (const [k,m] of Object.entries({...expected.models,...expected.plan.models})) {
      await page.locator(`#list [data-k="${k}"]`).click()
      assert.equal(await page.textContent('h2'), m.name)
    }
    await click('tab', '3')
    assert.equal(await page.locator('#results tbody tr').count(), Object.keys(expected.rules).length)
    await page.fill('#query','R193')
    assert.equal(await page.locator('#results tbody tr').count(),1)
    await click('clear')
    await page.selectOption('#filter','diff')
    assert.equal(await page.locator('#results tbody tr').count(),expected.validation.changed_cardinality.length)
    await click('tab', '4')
    await click('fault','S08')
    assert.ok((await page.textContent('.fault')).includes('CLUSTERDOWN'))
    await click('view','0')
    await click('node','sh0')
    assert.ok((await page.textContent('.inspection')).includes('slot_ranges'))
    await click('tab','0')
    for (const width of [390,768,1280,1920]) {
      await page.setViewportSize({width,height:900})
      for (const theme of ['light','dark']) {
        if (await page.getAttribute('html','data-theme')!==theme) await page.click('#theme')
        for (const k of [0,1,2,3,4,5]) {
          await click('tab', k)
          await overflows()
          if (!k && [390,1280].includes(width)) await shot(`redis-${width}-${theme}`)
        }
      }
      if (width<881) {
        await click('tab',0)
        await page.selectOption('#quick','S07')
        assert.match(await page.textContent('h2'), /TiDB/)
        await page.selectOption('#quick','S08')
      }
    }
    assert.deepEqual(errors, [])
    console.log('Offline passes:',expected.validation.cases,'cases, all models, rules, history, downloads, 4 widths × 2 themes')
  } finally {
    await browser.close()
  }
}
run().catch(err => {console.error(err); process.exitCode = 1})
