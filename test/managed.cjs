const { webkit } = require(process.env.WEBKIT_RUNTIME || 'playwright-core'),
  assert = require('node:assert/strict'),
  path = require('node:path'),
  crypto = require('node:crypto'),
  fs = require('node:fs'),
  { spawn, spawnSync } = require('node:child_process'),
  http = require('node:http'),
  os = require('node:os')
const output = process.env.PREVIEW_DIR
const password = crypto.randomBytes(18).toString('hex')
const data = fs.mkdtempSync(path.join(os.tmpdir(), 'inknote-test-'))
const binary = path.resolve(process.env.INKNOTE_BIN || 'build/inknote-users')
const wizard = {
  ...process.env,
  wizard_inknote_user: 'owner_01',
  wizard_inknote_password: crypto.randomBytes(18).toString('hex'),
  TRIM_PKGVAR: data,
  TRIM_APPDEST: path.dirname(binary),
  TRIM_TEMP_LOGFILE: path.join(data, 'install.log'),
}
for (const installPassword of [wizard.wizard_inknote_password, password]) {
  for (const step of ['install_init', 'install_callback']) {
    const result = spawnSync('bash', ['packaging/inknote-users/cmd/' + step], {
      env: { ...wizard, wizard_inknote_password: installPassword },
    })
    assert.equal(result.status, 0, step + ' ' + result.stderr.toString())
  }
}
for (const entry of fs.readdirSync(path.join(data, 'data'))) {
  assert(!fs.readFileSync(path.join(data, 'data', entry)).includes(password))
}
assert(!fs.existsSync(path.join(data, '.admin-password')))
const s = spawn(binary, [], {
  env: {
    ...process.env,
    INKNOTE_DATA: path.join(data, 'data'),
    INKNOTE_ADDR: '127.0.0.1:0',
  },
  stdio: ['ignore', 'ignore', 'pipe'],
})
let browser, proxy

// Simulate a relay that preserves the browser Origin but rewrites Host.
// Some relays also omit Fetch Metadata and forwarding headers.
async function relay(upstream) {
  const target = new URL(upstream)
  proxy = http.createServer((req, res) => {
    const headers = { ...req.headers, host: target.host }
    delete headers['sec-fetch-site']
    delete headers['x-forwarded-host']
    const dest = http.request(
      {
        hostname: target.hostname,
        port: target.port,
        path: req.url,
        method: req.method,
        headers,
      },
      (response) => {
        res.writeHead(response.statusCode, response.headers)
        response.pipe(res)
      },
    )
    dest.on('error', () => {
      res.writeHead(502)
      res.end()
    })
    req.pipe(dest)
  })
  await new Promise((resolve) => proxy.listen(0, '127.0.0.1', resolve))
  return 'http://127.0.0.1:' + proxy.address().port
}
async function run() {
  let base = await new Promise((resolve, reject) => {
    s.stderr.on('data', (x) => {
      const m = x.toString().match(/127\.0\.0\.1:\d+/)
      if (m) resolve('http://' + m[0])
    })
    s.once('exit', () => reject(Error('failed to start test server')))
  })
  const port = new URL(base).port
  await assert.rejects(
    fetch('http://[::1]:' + port + '/healthz', {
      signal: AbortSignal.timeout(1500),
    }),
  )
  assert.equal(await (await fetch(base + '/healthz')).text(), 'ok')
  if (process.env.INKNOTE_TEST_RELAY) base = await relay(base)
  browser = await webkit.launch({ headless: true })
  const context = await browser.newContext({
    viewport: { width: 1280, height: 800 },
  })
  const a = await context.newPage(),
    b = await browser.newPage({ viewport: { width: 390, height: 844 } }),
    g = await browser.newPage()
  const errors = []
  for (const p of [a, b, g]) {
    p.setDefaultTimeout(7000)
    p.on('pageerror', (e) => errors.push(e.message))
  }
  const button = (p, name) => p.getByRole('button', { name, exact: true })
  const click = async (p, n) => button(p, n).click()
  const shot = async (p, f) => {
    if (output) {
      fs.mkdirSync(output, { recursive: true })
      await p.screenshot({ path: path.join(output, f + '.png') })
    }
  }
  const login = async (p, u) => {
    await p.locator('input[autocomplete="username"]').fill(u)
    await p.locator('input[type=password]').fill(password)
    await click(p, '登录')
  }
  const editor = (p) =>
    p.locator('textarea[aria-label="便签正文"]:not([readonly])')
  if (proxy) {
    await a.route(
      '**/api',
      (route) =>
        route.fulfill({
          status: 403,
          contentType: 'application/json',
          body: JSON.stringify({ error: '页面需要重新加载' }),
        }),
      { times: 1 },
    )
    await a.goto(base + '/')
    await a.getByText('暂时无法打开墨签').waitFor()
    assert.equal(await a.getByText('返回首页').count(), 0)
    await click(a, '重新加载')
  } else await a.goto(base + '/')
  await a.locator('h1').waitFor()
  console.log(
    'Homepage:',
    await a.locator('h1').innerText(),
    await a.locator('.error').allTextContents(),
  )
  await a.getByText('登录墨签').waitFor()
  await a.goto(base + '/admin')
  await login(a, 'owner_01')
  await b.goto(base + '/register')
  await b.locator('input[autocomplete="username"]').fill('lin')
  await b.locator('input[type=password]').first().fill(password)
  await b.locator('input[type=password]').last().fill(password)
  await shot(b, '00-register')
  await click(b, '提交注册')
  await b.getByText('注册已提交，请等待管理员通过后登录。').waitFor()
  await button(a, '新建便签').waitFor()
  await click(a, '用户管理')
  await a.getByText('待审核').waitFor()
  await shot(a, '05-approval')
  await click(a, '通过')
  await a.getByText('正常', { exact: true }).waitFor()
  await click(a, '便签管理')
  await click(a, '新建便签')
  await editor(a).waitFor()
  const short = a.url()
  assert.match(short, /\/[a-z]{4}$/)
  await editor(a).fill('周末徒步计划，周六上午九点集合。')
  await a.getByText('已同步', { exact: true }).waitFor()
  await click(a, '分享')
  const dialog = a.locator('dialog')
  await dialog.locator('select').first().selectOption('selected')
  await dialog.getByText('lin').click()
  await dialog.locator('select').nth(1).selectOption({ label: '允许编辑' })
  await shot(a, '01-sharing')
  await click(a, '保存并获取链接')
  await dialog.locator('input[readonly]').waitFor()
  await click(a, '关闭')
  await b.goto(short)
  await login(b, 'lin')
  await editor(b).waitFor()
  await editor(b).fill('周六上午九点集合，记得带水。')
  await a.waitForFunction(() =>
    document.querySelector('textarea')?.value.includes('带水'),
  )
  assert.equal(await button(b, '分享').isVisible(), false)
  await shot(b, '02-mobile')
  await click(a, '分享')
  await dialog.locator('select').first().selectOption('public')
  await dialog.locator('select').nth(1).selectOption({ label: '1 小时' })
  await click(a, '保存并获取链接')
  const long = await dialog.locator('input[readonly]').inputValue()
  assert.match(long, /\/s\/[0-9a-f]{48}$/)
  await click(a, '关闭')
  await g.goto(short)
  await g.getByText('登录墨签').waitFor()
  await g.goto(base + '/s/' + '0'.repeat(48))
  await g.getByText('无法打开便签').waitFor()
  await g.getByText('返回首页').click()
  await g.getByText('登录墨签').waitFor()
  await g.goto(long)
  await g.getByText('仅查看').waitFor()
  assert.equal(await g.locator('textarea').count(), 0)
  assert.match(await g.locator('pre').innerText(), /记得带水/)
  await b.getByText('无法打开便签').waitFor()
  const back = await context.newPage()
  back.setDefaultTimeout(7000)
  await back.goto(base + '/admin')
  await back.getByText('分享截止').waitFor()
  await shot(back, '03-admin')
  await click(back, '设置')
  await click(back, '取消分享')
  await g.reload()
  await g.getByText('无法打开便签').waitFor()
  await click(back, '默认设置')
  await button(back, '开启 IPv6').waitFor()
  await shot(back, '04-network')
  await click(back, '修改默认值')
  await back.locator('dialog select').first().selectOption('users')
  await click(back, '保存设置')
  await back.getByRole('status').filter({ hasText: '默认设置已更新' }).waitFor()
  await click(back, '用户管理')
  const mode = back.getByLabel('注册方式')
  await mode.selectOption('closed')
  await back.getByRole('status').filter({ hasText: '注册方式已更新' }).waitFor()
  await g.goto(base + '/register')
  await g.getByText('登录墨签').waitFor()
  assert.equal(await button(g, '注册新账号').count(), 0)
  back.once('dialog', (d) => d.accept())
  await mode.selectOption('open')
  await back.waitForFunction(
    () => document.querySelector('[aria-label="注册方式"]').value === 'open',
  )
  await g.reload()
  await g.locator('input[autocomplete="username"]').fill('sam')
  await g.locator('input[type=password]').first().fill(password)
  await g.locator('input[type=password]').last().fill(password)
  await click(g, '提交注册')
  await g.getByText('注册成功，请登录。').waitFor()
  await login(g, 'sam')
  await editor(g).waitFor()
  await editor(g).fill('{"plan": ["徒步", "露营"]}')
  await g.locator('#code[data-mode=json] .cm-content').waitFor()
  await click(g, '格式化')
  await g.getByText('已同步', { exact: true }).waitFor()
  await shot(g, '06-editor')
  await click(back, '修改密码')
  const inputs = back.locator('dialog input[type=password]')
  const next = crypto.randomBytes(18).toString('hex')
  await inputs.nth(0).fill(password)
  await inputs.nth(1).fill(next)
  await inputs.nth(2).fill(next)
  await click(back, '保存新密码')
  await back.getByText('登录墨签').waitFor()
  await a.reload()
  await a.getByText('登录墨签').waitFor()
  assert.deepEqual(errors, [])
  console.log(
    'PASS install, registration, approval, login, password change, invitation, collaborative editing, public read only, revocation, admin settings',
  )
}
run()
  .catch((e) => {
    console.error(e)
    process.exitCode = 1
  })
  .finally(async () => {
    if (browser) await browser.close()
    proxy?.close()
    s.kill()
    fs.rmSync(data, { recursive: true, force: true })
  })
