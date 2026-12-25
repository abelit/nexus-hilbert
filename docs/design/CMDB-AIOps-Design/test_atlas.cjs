// Run after installing the web project's Playwright dependencies. No server or database required.
const assert = require('node:assert/strict')
const path = require('node:path')
const { pathToFileURL } = require('node:url')
const { chromium } = require(require.resolve('playwright', { paths: [path.resolve(__dirname, '../../../web')] }))

async function run() {
  const browser = await chromium.launch({ executablePath: process.env.CHROMIUM_PATH || undefined })
  try {
    const page = await browser.newPage()
    const errors = []
    page.on('pageerror', error => errors.push(error.message))
    page.on('request', req => { if (!req.url().startsWith('file:')) errors.push(req.url()) })
    await page.goto(pathToFileURL(path.join(__dirname, 'cmdb-atlas.html')).href)
    assert.deepEqual(errors, [])
    const tab = name => page.click('[data-tab="'+name+'"]')
    const fit = async () => {
      const broken = await page.evaluate(() => {
        const over = Array.from(document.querySelectorAll('.tile,.n,.edge,.casebtn,dialog[open],td,th'))
          .filter(e => e.scrollWidth > e.clientWidth + 2)
          .map(e => e.textContent.trim())
        if (document.documentElement.scrollWidth > innerWidth) over.push('viewport')
        return over.slice(0, 5)
      })
      assert.deepEqual(broken, [], JSON.stringify(broken)+' '+JSON.stringify(page.viewportSize()))
    }
    await page.click('.lane [data-s="A14"]')
    assert.equal(await page.inputValue('#sceneSelect'), 'A14')
    const audit = await page.evaluate(() => JSON.parse(document.querySelector('#data').textContent).audit)
    for (const scene of audit.cases) {
      await page.selectOption('#sceneSelect', scene.id)
      assert.equal(await page.locator('.scene .paths .path').count(), scene.paths, scene.id)
      assert.equal(await page.locator('.scene .paths .hit').count(), scene.hits.length, scene.id)
      await fit()
    }
    await tab('atlas')
    const observed = Object.values(audit.pairs).filter(n => n > 0).length
    for (const [key, edges] of [221,104,62,55,0,observed,104-observed].entries()) {
      await page.click('[data-mode="'+key+'"]')
      assert.equal(await page.locator('.tile').count(), 115)
      assert.equal(await page.locator('.tile.iso').count(), 32)
      assert.equal(await page.locator('.wire').count(), edges)
    }
    await page.click('[data-mode="0"]')
    await page.click('#expandMap')
    assert.ok(await page.locator('.mapbox').evaluate(e => e.scrollHeight === e.clientHeight))
    await page.click('#expandMap')
    await page.fill('#find', 'deployment_group')
    assert.equal(await page.locator('.tile.lit').count(), 1)
    await page.locator('.tile.lit').click()
    await page.click('dialog [data-r="R011"]')
    assert.match(await page.innerText('#content'), /发布记录/)
    await page.click('#back')
    assert.match(await page.innerText('#content'), /deployment_group_code/)
    await page.keyboard.press('Escape')
    await page.keyboard.press('/')
    await page.fill('#lookup', 'A17')
    await page.click('#matches [data-s="A17"]')
    assert.equal(await page.inputValue('#sceneSelect'), 'A17')
    await tab('rules')
    assert.equal(await page.locator('tbody tr').count(), 221)
    await page.selectOption('#verb', 'CALLS')
    assert.equal(await page.locator('tbody tr').count(), 3)
    const totals = await page.evaluate(() => {
      const data = JSON.parse(document.querySelector('#data').textContent)
      for (const m of data.models) {
        show('m', m.code)
        const actual = [...document.querySelectorAll('.neighbor [data-r]')].map(e => e.dataset.r)
        const expected = data.rules.filter(r => r.src === m.code || r.dst === m.code)
        if (actual.length !== expected.length || expected.some(r => !actual.includes(r.key))) throw Error(m.code)
      }
      for (const r of data.rules) {
        show('r', r.key)
        const pair = [...document.querySelectorAll('#content .path [data-m]')].map(e => e.dataset.m)
        if (pair[0] !== r.src || pair[1] !== r.dst) throw Error(r.key)
      }
      document.querySelector('dialog').close()
      return [data.models.length,data.rules.length,data.scenes.length]
    })
    assert.deepEqual(totals, [115,221,26])
    for (const width of [320,390,768,1024,1280,1440,1920]) {
      await page.setViewportSize({ width, height: 900 })
      for (const name of ['home','scene','rules','atlas']) {
        await tab(name)
        await fit()
        if (name === 'home') {
          for (const button of await page.locator('#extras .tagbtn').all()) {
            await button.click()
            await fit()
          }
        }
        if (name === 'rules') {
          const last = await page.locator('.tablebox').evaluate(box => {
            box.scrollLeft = box.scrollWidth
            return box.querySelector('tr th:last-child').getBoundingClientRect().right <= box.getBoundingClientRect().right + 1
          })
          assert.ok(last)
        }
        if (name === 'atlas') {
          await page.selectOption('#locate', 'X')
          await page.locator('.tile[data-m="base_model_with_monitor"]').click()
          await fit()
          await page.click('#cancel')
        }
      }
      await page.click('#theme')
      console.log('Layout OK',width)
    }
    assert.deepEqual(errors, [])
    console.log('Offline atlas OK', totals)
  } finally {
    await browser.close()
  }
}

run().catch(error => { console.error(error); process.exitCode = 1 })
