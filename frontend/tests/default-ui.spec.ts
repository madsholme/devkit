import { test, expect } from '@playwright/test'

test('the default dashboard opens WebUI v2 and More opens classic at the same route', async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 844 })
  await page.goto('/')
  await expect(page).toHaveTitle(/WebUI v2/)
  await expect(page.getByRole('heading', { name: 'Projects', exact: true })).toBeVisible()
  await page.goto('/#containers')
  await expect(page.getByRole('heading', { name: 'Containers', exact: true })).toBeVisible()
  await page.getByRole('button', { name: 'More', exact: true }).click()
  const popup = page.waitForEvent('popup')
  await page.getByRole('menuitem', { name: 'Classic UI' }).click()
  const classic = await popup
  await expect(classic).toHaveURL(/\?ui=v1#\/containers$/)
  await expect(classic.locator('.site-header')).toBeVisible()
  await classic.reload()
  await expect(classic.locator('.site-header')).toBeVisible()
  await expect(page.getByRole('combobox', { name: 'Container project' })).toBeVisible()
})
