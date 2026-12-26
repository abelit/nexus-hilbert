// Offline browser regression for the integrated reference. Optional ATLAS_SHOTS is a private output directory.
const assert = require('node:assert/strict')
const path = require('node:path')
const fs = require('node:fs')
const { pathToFileURL } = require('node:url')
const { chromium } = require(require.resolve('playwright', { paths: [path.resolve(__dirname, '../../../web')] }))
const stem = path.join(__dirname, '..', 'aiops-model-altas-best-practice')
const raw = fs.readFileSync(stem + '.json', 'utf8')
const expected = JSON.parse(raw)

async function run() {
  const browser = await chromium.launch({ executablePath: process.env.CHROMIUM_PATH || undefined })
  try {
    const page = await browser.newPage({ offline: true, colorScheme: 'light', acceptDownloads: true })
    const errors = []
    page.on('pageerror', e => { errors.push(e.message); console.error(e) })
    page.on('request', r => { if (!r.url().startsWith('file:')) errors.push('unexpected network request') })
    page.setDefaultTimeout(4500)
    await page.goto(pathToFileURL(stem + '.html').href)
    assert.deepEqual(errors, [])
    assert.equal((await page.textContent('#atlas-data')) === raw, true)
    const shot = async name => {
      if (process.env.ATLAS_SHOTS) await page.screenshot({ path: path.join(process.env.ATLAS_SHOTS, name + '.png') })
    }
    const click = (a, k) => page.locator(`[data-action="${a}"][data-key="${k}"]`).first().click()
    const open = k => click('tab', k)
    const layout = async (width, tab) => {
      await page.evaluate(() => new Promise(resolve => requestAnimationFrame(() => requestAnimationFrame(resolve))))
      const problems = await page.evaluate(() => {
        const issues = []
        if (document.documentElement.scrollWidth > innerWidth) issues.push('page overflow')
        for (const el of document.querySelectorAll('.panel, .vertex, aside, #detail, #index, .statrow')) {
          if (el.scrollWidth > el.clientWidth + 2) issues.push(el.className || el.id)
        }
        const nodes = Array.from(document.querySelectorAll('.vertex'), v => v.getBoundingClientRect())
        const plot = document.getElementById('plot')?.getBoundingClientRect()
        for (const label of document.querySelectorAll('.arc span')) {
          const r = label.getBoundingClientRect()
          if (r.height > 18 || r.left < plot.left || r.right > plot.right) issues.push('wrapped label')
        }
        nodes.forEach((n, i) => {
          if (n.x < plot.x - 1 || n.right > plot.right + 1 || n.bottom > plot.bottom + 1) issues.push('outside plot')
          if (nodes.slice(i+1).some(m => m.x < n.right && m.right > n.x && m.y < n.bottom && m.bottom > n.y)) issues.push('overlap')
        })
        return issues
      })
      assert.deepEqual(problems, [], width + ' ' + tab + ' ' + problems.join(', '))
    }
    for (const width of [1280, 390, 768, 1920]) {
      await page.setViewportSize({ width, height: 950 })
      for (const theme of ['light', 'dark']) {
        if (await page.locator('html').getAttribute('data-theme') !== theme) await page.click('#theme')
        for (const tab of ['scene', 'model', 'rule', 'site', 'ai']) {
          await open(tab)
          await layout(width, tab)
          if (tab === 'scene' || (width === 1280 && theme === 'light')) await shot(`${tab}-${width}-${theme}`)
        }
      }
    }
    await open('scene')
    await click('mode', 4)
    await page.selectOption('#edgeChannel', '主图')
    await page.fill('#edgeSearch', 'R020')
    assert.ok(await page.locator('#edgeList .edge').count())
    await page.selectOption('#edgeChannel', '投影')
    assert.equal(await page.locator('#edgeList .edge').count(), 0)
    await page.fill('#edgeSearch', 'R151')
    assert.ok(await page.locator('#edgeList .proj').count())
    await page.locator('#edgeList .proj').first().click()
    assert.match(await page.textContent('#body'), /synthetic/)
    await page.keyboard.press('Escape')
    await click('pick', 'B04')
    await page.selectOption('#nodePick', 'dr')
    await click('payload', 'dr')
    assert.match(await page.textContent('#body'), /"dry_run": true/)
    await page.keyboard.press('Escape')
    await click('json', 'B04')
    const [sample] = await Promise.all([page.waitForEvent('download'), click('saveCase', 'B04')])
    assert.equal(JSON.parse(fs.readFileSync(await sample.path(), 'utf8')).cases[0].id, 'B04')
    await page.keyboard.press('Escape')
    await open('rule')
    await page.fill('#search', '#145')
    await click('pick', '#145')
    assert.match(await page.textContent('#detail'), /MANAGES/)
    await page.fill('#search', '')
    await click('pick', 'R167')
    assert.match(await page.textContent('#detail'), /mq_cluster/)
    await page.locator('[data-action="jumpEdge"]').first().click()
    assert.match(await page.textContent('#body'), /DEPENDS_ON/)
    await page.keyboard.press('Escape')
    await page.locator('[data-action="jumpNode"]').first().click()
    await page.waitForSelector('#inspect')
    await open('site')
    await page.selectOption('#sitePick', 'E02')
    assert.match(await page.textContent('#audit'), /R005/)
    await open('model')
    await click('layerList', '')
    assert.equal(await page.locator('#body [data-action="model"]').count(), 118)
    await page.keyboard.press('Escape')
    await page.fill('#search', 'dr_protection_group')
    await click('pick', 'dr_protection_group')
    await page.fill('#attrFind', 'rto_seconds')
    assert.equal(await page.locator('#fields tbody tr:visible').count(), 1)
    await page.selectOption('#kind', 'none')
    await page.fill('#search', '')
    assert.equal(await page.locator('#index button').count(), Object.keys(expected.models).filter(k =>
      !Object.values(expected.rules).some(r => r.src === k || r.dst === k)).length)
    const result = await page.evaluate(() => {
      const counts = {}
      const data = JSON.parse(document.getElementById('atlas-data').textContent)
      for (const t of ['scene','model','rule']) {
        document.querySelector(`#tabs [data-key="${t}"]`).click()
        const items = Array.from(document.querySelectorAll('#index button'), b => b.dataset.key)
        counts[t] = items.length
        for (const k of items) {
          document.querySelector(`#index [data-key="${k}"]`).click()
          if (t === 'scene') {
            const c = data.cases.find(c => c.id === k)
            if (document.querySelectorAll('.vertex').length !== c.spine.length ||
              document.querySelectorAll('.arc').length !== c.hops.length) throw Error(k)
            const picker = document.querySelector('#pathPick')
            for (const [index, walk] of c.branches.entries()) {
              picker.value = String(index)
              picker.dispatchEvent(new Event('change'))
              const seen = Array.from(document.querySelectorAll('.vertex'), v => v.dataset.key)
              if (seen.join('|') !== walk.spine.join('|')) throw Error(walk.title)
              const arrows = [...document.querySelectorAll('.arc')]
              if (arrows.length !== walk.hops.length) throw Error(walk.title)
              for (const [i, a] of arrows.entries()) {
                const edge = c.edges[walk.hops[i].edge]
                if (a.textContent !== edge.rule || a.classList.contains('dash') !==
                    (data.rules[edge.rule].channel === '投影')) throw Error(edge.rule)
              }
            }
            document.querySelector('[data-action="mode"][data-key="4"]').click()
            if (document.querySelectorAll('#edgeList .pairs').length !== c.edges.length) throw Error(k)
          } else if (!document.querySelector('#detail').innerText.includes(k)) throw Error(k)
        }
      }
      return counts
    })
    assert.deepEqual(result, { scene: 35, model: 118, rule: 247 })
    const [download] = await Promise.all([page.waitForEvent('download'), page.click('#export')])
    assert.equal(fs.readFileSync(await download.path(), 'utf8') === raw, true)
    assert.deepEqual(errors, [])
    console.log('Offline browser checks passed', result)
  } finally {
    await browser.close()
  }
}
run().catch(e => { console.error(e); process.exitCode = 1 })
