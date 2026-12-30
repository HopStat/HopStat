import { expect, test } from '@playwright/test'
import { mockApi } from './harness'

test('the public page does not download the admin bundle', async ({ page }) => {
  const scripts: string[] = []
  page.on('request', request => { if (request.resourceType() === 'script') scripts.push(request.url()) })
  await mockApi(page, { authenticated: false })
  await page.goto('/')
  await expect(page.locator('#query-field-target')).toBeVisible()
  expect(scripts.filter(url => /\/assets\/admin-/.test(url))).toEqual([])

  await page.goto('/admin/login')
  await expect(page.locator('input[type=password]')).toBeVisible()
  expect(scripts.some(url => /\/assets\/admin-/.test(url))).toBe(true)
})
