import { test, expect, devices } from '@playwright/test'
import { bootAs, mockApi } from './harness'

const PAGES = ['/', '/communities', '/admin/login', '/no-such-page']
const ADMIN_PAGES = ['/admin', '/admin/nodes', '/admin/settings', '/admin/bgp-neighbors']

/** Errors a page emits that say something is actually broken. Failed fetches from routes
 *  the harness does not model are noise, not defects. */
function isRealError(text: string): boolean {
  return !/Failed to load resource|net::ERR_|favicon/i.test(text)
}

test('public pages render without console errors', async ({ page }) => {
  const errors: string[] = []
  let current = ''
  page.on('console', msg => {
    if (msg.type() === 'error' && isRealError(msg.text())) errors.push(`${current}: ${msg.text()}`)
  })
  page.on('pageerror', err => errors.push(`${current}: ${err.message}`))

  await mockApi(page, { authenticated: false })
  await bootAs(page, '#1e293b', 'light')

  for (const path of PAGES) {
    current = path
    await page.goto(path)
    await page.waitForLoadState('networkidle')
    await expect(page.locator('body')).not.toBeEmpty()
  }
  expect(errors, errors.join('\n')).toEqual([])
})

test('admin pages render without console errors', async ({ page }) => {
  const errors: string[] = []
  let current = ''
  page.on('console', msg => {
    if (msg.type() === 'error' && isRealError(msg.text())) errors.push(`${current}: ${msg.text()}`)
  })
  page.on('pageerror', err => errors.push(`${current}: ${err.message}`))

  await mockApi(page, { authenticated: true })
  await bootAs(page, '#1e293b', 'dark')

  for (const path of ADMIN_PAGES) {
    current = path
    await page.goto(path)
    await page.waitForLoadState('networkidle')
    await expect(page.locator('body')).not.toBeEmpty()
  }
  expect(errors, errors.join('\n')).toEqual([])
})

test('the MaxMind settings are reachable from the settings page', async ({ page }) => {
  await mockApi(page, { authenticated: true })
  await bootAs(page, '#1e293b', 'light')
  await page.goto('/admin/settings')
  await page.waitForLoadState('networkidle')

  // The credentials used to be config-file only; this is the panel that replaced that.
  await expect(page.getByText('MaxMind GeoIP')).toBeVisible()
  await expect(page.getByPlaceholder('123456')).toBeVisible()
  await expect(page.getByPlaceholder('72h')).toBeVisible()
  // The stored key is never sent to the browser.
  const body = await page.content()
  expect(body).not.toContain('license_key"')
})

test('the brand colour reaches the document', async ({ page }) => {
  await mockApi(page, { authenticated: false, brand: '#e0edd4' })
  await bootAs(page, '#e0edd4', 'light')
  await page.goto('/')

  const brand = await page.evaluate(() =>
    getComputedStyle(document.documentElement).getPropertyValue('--brand').trim(),
  )
  expect(brand.toLowerCase()).toBe('#e0edd4')
})

test('the theme preference reaches the document', async ({ page }) => {
  await mockApi(page, { authenticated: false })
  await bootAs(page, '#1e293b', 'dark')
  await page.goto('/')
  await expect(page.locator('html')).toHaveClass(/dark/)
})

for (const path of ['/', '/admin/login']) {
  test(`no horizontal overflow at 375px: ${path}`, async ({ page }) => {
    await page.setViewportSize({ width: 375, height: 812 })
    await mockApi(page, { authenticated: false })
    await bootAs(page, '#1e293b', 'light')
    await page.goto(path)
    await page.waitForLoadState('networkidle')

    const overflow = await page.evaluate(() => {
      const doc = document.documentElement
      return doc.scrollWidth - doc.clientWidth
    })
    expect(overflow).toBeLessThanOrEqual(1)
  })
}

test.describe('phone query flow', () => {
  // The device profile without its browser: the suite runs on Chromium only.
  const { defaultBrowserType: _browser, ...iPhone } = devices['iPhone 13']
  void _browser
  test.use({ ...iPhone, locale: 'en-US' })

  test('a result leaves room on screen and a new target is one tap away', async ({ page }) => {
    await mockApi(page, { authenticated: false })
    await page.route('**/api/v1/query', route =>
      route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ data: { query_id: 'q1' } }) }),
    )
    await bootAs(page, '#1e293b', 'light')
    await page.addInitScript(() => {
      const req = indexedDB.open('hopstat', 1)
      req.onupgradeneeded = () => req.result.createObjectStore('query-history', { keyPath: 'key' })
      req.onsuccess = () => {
        const store = req.result.transaction('query-history', 'readwrite').objectStore('query-history')
        for (const [i, target] of ['8.8.8.8', '1.1.1.1'].entries()) {
          store.put({ key: `traceroute|1|${target}`, target, command: 'traceroute', nodeId: 1, nodeName: 'Istanbul', usedAt: Date.now() - i })
        }
      }
    })

    await page.goto('/traceroute/8.8.8.8')
    await expect(page.locator('.query-page-shell--results')).toBeVisible()

    const sticky = await page.locator('.query-sticky-shell').evaluate(el => el.getBoundingClientRect().height)
    expect(sticky).toBeLessThan(180)

    const input = page.locator('#query-field-target')
    await expect(input).toHaveValue('8.8.8.8')
    await input.tap()
    // The query on screen is not offered again over its own result.
    await expect(page.locator('#query-target-suggestions')).toHaveCount(0)

    await page.getByRole('button', { name: 'Clear target' }).tap()
    await expect(input).toHaveValue('')
    await expect(input).toBeFocused()
    const listed = page.locator('#query-target-suggestions [role="option"]')
    await expect(listed).toHaveCount(1)
    await expect(listed).toContainText('1.1.1.1')
  })
})
