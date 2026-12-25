// Offline graph invariants and UI checks. Only aggregate data is printed.
const assert = require('node:assert/strict')
const fs = require('node:fs')
const path = require('node:path')
const { pathToFileURL } = require('node:url')
const { chromium } = require(require.resolve('playwright', { paths: [path.resolve(__dirname, '../../../web')] }))

async function checkEntry(browser) {
  const template = path.join(__dirname, 'instance_atlas.template.html')
  const current = path.resolve(__dirname, '../../../local/backups/nexus-hilbert/cmdb-instance-atlas.html')
  const page = await browser.newPage({ offline: true })
  const errors = []
  page.setDefaultTimeout(8000)
  page.on('pageerror', e => errors.push(e.name))
  const markup = fs.readFileSync(template, 'utf8')
  const marker = '<script type="application/json" id="snapshot">null</script>'
  assert.ok(markup.includes(marker))
  // A preview outside the local project must work without requesting the private snapshot.
  await page.setContent(markup)
  assert.match(await page.innerText('#entryMessage'), /cmdb-instance-atlas.html/)
  assert.equal(await page.locator('iframe').count(), 0)
  await page.goto('about:blank')
  await page.setContent(markup.replace(marker, marker.replace('null', '{')))
  assert.match(await page.innerText('#entryTitle'), /无法读取/)
  assert.equal(await page.locator('iframe').count(), 0)
  await page.goto(pathToFileURL(template).href, { waitUntil: 'commit' })
  if (fs.existsSync(current)) {
    await page.waitForURL(pathToFileURL(current).href)
    await page.locator('.pick').first().waitFor()
  } else {
    await page.locator('#landing').waitFor()
    assert.match(await page.innerText('#entryMessage'), /本地实例图/)
  }
  assert.deepEqual(errors, [])
  await page.close()
}

async function run() {
  assert.ok(process.argv[2], 'Specify a private generated instance atlas')
  const browser = await chromium.launch({ executablePath: process.env.CHROMIUM_PATH || undefined })
  try {
    await checkEntry(browser)
    const page = await browser.newPage({ offline: true })
    page.setDefaultTimeout(8000)
    const errors = []
    page.on('pageerror', error => errors.push(error.name))
    page.on('request', r => { if (!r.url().startsWith('file:')) errors.push('unexpected request') })
    await page.goto(pathToFileURL(path.resolve(process.argv[2])).href)
    assert.deepEqual(errors, [])
    const report = await page.evaluate(() => {
      const check = (pass, msg) => { if (!pass) throw Error(msg) }
      check(Object.keys(N).length === Object.values(D.counts).reduce((a,b) => a+b,0), 'missing CI')
      check(Object.keys(E).length === D.total, 'edge count')
      check(traces.length === D.counts.application_service, 'service count')
      for (const [k,e] of Object.entries(E)) {
        check(N[e.a] && N[e.b], 'orphan')
        if (e.r) check(R[e.r].slice(0,3).join() === [N[e.a].m,e.p,N[e.b].m].join(), 'wrong predicate')
        if (e.src === 'inference' || !e.r) check(status(k) === 'warn', 'unverified edge')
      }
      let checked = 0
      for (const t of traces) {
        for (const list of Object.values(t)) {
          if (!Array.isArray(list) || !list[0]?.[1]?.r) continue
          for (const p of list) {
            for (let j=1; j<p.length; j+=2) {
              const {rev,k,r} = p[j]
              const [a,b] = rev ? [p[j+1],p[j-1]] : [p[j-1],p[j+1]]
              if (k) check(H[k].a === a && H[k].b === b && H[k].r === r, 'path orientation')
              else {
                check(a.startsWith('@') || b.startsWith('@'), 'fabricated CI')
                if (!a.startsWith('@')) check(!edges(a,r).length, 'false outbound gap')
                if (!b.startsWith('@')) check(!edges(b,'-'+r).length, 'false inbound gap')
              }
              checked++
            }
          }
        }
        for (const v of joined(t)) {
          check(v.up.at(-3) === v.base[0] && v.base.at(-1) === v.placement[0], 'deployment join')
          check(v.placement.at(-1) === v.end[0], 'host join')
          check(v.branches.every(p => p[0] === v.base.at(-3)), 'database join')
        }
        check(t.calls.every(p => p[1].r === 'R016'), 'connection promoted to call')
        check(t.upper.every(p => p.at(-1) === t.s), 'upstream service')
        check(t.candidates.every(c => c[0] === t.s && old[c[4]] === c[3]), 'identity')
        state.active=t.s
        for (const part of [0,5,6]) {
          state.part=part
          renderService()
          check(el('detail').querySelector('[data-ci]').dataset.ci === t.s, 'wrong active CI')
        }
      }
      state.part=0
      state.active=traces[0].s
      go('service')
      return {services:traces.length, checked, withDomain:traces.filter(t=>t.domains.length).length,
        withHost:traces.filter(t=>t.hosts.length).length, withBoth:traces.filter(t=>t.hosts.length&&t.domains.length).length,
        withDB:traces.filter(t=>t.db.length).length, candidates:D.candidates.length,
        consistent:D.candidates.filter(c=>!c[5].length).length, calls:rels('R016').length,
        stored:Object.keys(E).filter(k=>status(k)==='good').length, review:Object.keys(E).filter(k=>status(k)==='warn').length}
    })
    console.log(report)
    const fit = async () => {
      const bad = await page.evaluate(() => {
        const elems = [...document.querySelectorAll('.n,.rel,.pick,.steps,.panel,dialog[open],td,th')]
        return [document.documentElement.scrollWidth-innerWidth,
          ...new Set(elems.filter(e=>e.scrollWidth>e.clientWidth+2).map(e=>e.className||e.tagName))]
      })
      assert.deepEqual(bad,[0])
    }
    await page.fill('#search','__no-such-ci__')
    assert.equal(await page.locator('.pick').count(),0)
    await page.click('#clear')
    await page.click('.pick:nth-child(2)')
    await page.click('[data-part="2"]')
    await page.locator('[data-gap]').first().click()
    await page.click('#close')
    await page.click('[data-part="0"]')
    await page.locator('.steps [data-e]').first().click()
    await page.locator('dialog [data-ci]').first().click()
    await page.click('#back')
    await page.keyboard.press('Escape')
    await page.click('[data-tab="global"]')
    await page.locator('[data-rule="R005"]').first().click()
    assert.equal(await page.inputValue('#ruleSel'),'R005')
    await page.selectOption('#kindSel','warn')
    await page.click('[data-tab="issues"]')
    await page.selectOption('#reviewF','7')
    await page.locator('[data-app]').first().click()
    assert.equal(await page.locator('#detail .sname').count(),1)
    for (const width of [320,390,768,1024,1280,1440,1920]) {
      await page.setViewportSize({ width, height: 900 })
      await page.click('[data-tab="service"]')
      await page.click('#clear')
      await page.evaluate(()=>pick(traces[0].s))
      for (const part of [0,4,5,6]) {
        await page.click('[data-part="'+part+'"]')
        await fit()
      }
      await page.click('[data-tab="global"]')
      await fit()
      await page.click('[data-tab="issues"]')
      await fit()
      await page.click('[data-tab="ledger"]')
      await fit()
      await page.click('#theme')
      console.log('Width OK',width)
    }
    assert.deepEqual(errors,[])
  } finally {
    await browser.close()
  }
}
run().catch(error=>{console.error(error.message.slice(0,250));process.exitCode=1})
