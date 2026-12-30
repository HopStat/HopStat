import { expect, test, type Page } from '@playwright/test'

const DATA: Record<string, unknown> = {
  '/settings': { site_name: 'Example LG', site_description: 'Looking glass', header_color: '#1e293b', logo_path: '/uploads/logo.svg' },
  '/nodes': [
    // A long name, a missing command and a family badge: each used to resize a field.
    { id: 1, name: 'Istanbul Datacenter North', type: 'standalone', active: true, is_default: true, enabled_cmds: ['ping', 'traceroute'], address_family: 'ipv4' },
    { id: 2, name: 'Sofia', type: 'lg_node', active: true, enabled_cmds: ['ping', 'traceroute'] },
  ],
  '/myip': { ip: '192.0.2.10', asn: 64496, asn_org: 'Example Networks', city: 'Istanbul', country: 'Turkey', country_code: 'TR' },
  '/quick-queries': [{ id: 1, command: 'ping', target: '192.0.2.1', node_id: null }],
}

/** Serves the API, but holds the answers of the public page until release() is called. */
async function holdApi(page: Page) {
  let release = () => {}
  const held = new Promise<void>(resolve => { release = resolve })
  // The server writes these into the page, so they are known before the first paint.
  await page.addInitScript(settings => Object.assign(window, { __HOPSTAT_BOOTSTRAP__: settings }), DATA['/settings'])
  await page.route('**/api/v1/**', async route => {
    const path = new URL(route.request().url()).pathname.replace('/api/v1', '')
    if (path === '/auth/session') return route.fulfill({ status: 401, json: { error: 'unauthorized' } })
    if (!(path in DATA)) return route.fulfill({ json: { data: [] } })
    await held
    await route.fulfill({ json: { data: DATA[path] } })
  })
  await page.route('**/uploads/logo.svg', route => route.fulfill({ contentType: 'image/svg+xml', body: '<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 1 1"><rect width="1" height="1"/></svg>' }))
  return release
}

const BOXES = {
  'form band': '.query-form-band',
  'command field': '.query-line__field:has(.query-line__commands)',
  'target field': '#query-field-target',
  'submit button': '.query-line button[type="submit"]',
  'header band': '.query-header-band',
}

const boxes = (page: Page) => page.evaluate(selectors => Object.fromEntries(
  Object.entries(selectors).map(([name, selector]) => {
    const r = document.querySelector(selector)!.getBoundingClientRect()
    return [name, [r.x, r.y, r.width, r.height].map(Math.round).join(' ')]
  }),
), BOXES)

for (const [name, width] of [['desktop', 1280], ['tablet', 768], ['phone', 390]] as const) {
  test(`the query form keeps its size while the page loads (${name})`, async ({ page }) => {
    await page.setViewportSize({ width, height: 900 })
    const release = await holdApi(page)
    await page.goto('/')
    await expect(page.locator('#query-field-target')).toBeVisible()
    await page.evaluate(() => document.fonts.ready)
    const loading = await boxes(page)
    await page.screenshot({ path: test.info().outputPath('loading.png') })

    release()
    await expect(page.getByRole('combobox', { name: 'Node' })).toContainText('Istanbul')
    await expect(page.locator('.query-home-card').first()).toBeVisible()
    await expect(page.locator('.visitor-ip-badge:visible')).toBeVisible()
    await page.screenshot({ path: test.info().outputPath('loaded.png') })
    expect(await boxes(page)).toEqual(loading)
  })
}
