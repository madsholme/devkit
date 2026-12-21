import { test, expect, type Page } from '@playwright/test'

async function select(page: Page, label: string, option: string) {
  await page.getByRole('combobox', { name: label }).click()
  await page.getByRole('option', { name: option, exact: true }).click()
}

test('inventory filters combine with search and clear independently by view', async ({ page }) => {
  await page.route('**/api/overview', async route => {
    const data = await (await route.fetch()).json()
    data.previews[0].share = {
      url: 'https://demo.example.test', expires: new Date(Date.now() + 3600000).toISOString(),
    }
    await route.fulfill({ json: data })
  })
  const count = page.locator('.inventory-results')
  const clear = page.getByRole('button', { name: 'Clear filters' })
  await page.goto('/?ui=v1#/projects')
  await select(page, 'Project filter', 'With changes')
  await expect(count).toContainText('1 of 2 projects')
  await expect(page.getByText('Linked changes')).toBeVisible()
  await page.getByLabel('Filter projects').fill('beacon')
  await expect(page.getByText('No matching projects')).toBeVisible()
  await clear.click()
  await expect(page.locator('.project-directory-row')).toHaveCount(2)
  await page.goto('/?ui=v1#/previews')
  await select(page, 'Preview sharing', 'Public share')
  await expect(count).toContainText('1 of 2 previews')
  await expect(page.locator('.preview-name')).toHaveText('atlas-main')
  await select(page, 'Preview mode', 'Review')
  await expect(count).toContainText('0 of 2 previews')
  await clear.click()
  await expect(page.locator('.preview-row')).toHaveCount(2)
  await page.goto('/?ui=v1#/containers')
  await select(page, 'Container ownership', 'Outside devkit')
  await select(page, 'Container status', 'Not running')
  await expect(count).toContainText('1 of 5 containers')
  await expect(page.locator('tbody tr')).toContainText('cache')
  await clear.click()
  await expect(page.locator('tbody tr')).toHaveCount(5)
})

test('compact layout persists and phone container actions fit without scrolling sideways', async ({ page, context }) => {
  await context.addCookies([{ name: 'fixture', value: 'signed', url: 'http://127.0.0.1:4178' }])
  await page.goto('/?ui=v1#/containers')
  const row = page.locator('tbody tr').first()
  await expect(row).toBeVisible()
  const height = (await row.boundingBox())!.height
  await page.getByRole('button', { name: 'Settings' }).click()
  await page.getByRole('menuitemcheckbox', { name: 'Compact layout' }).click()
  await page.reload()
  await expect(row).toBeVisible()
  expect((await row.boundingBox())!.height).toBeLessThan(height)
  for (const width of [320, 390, 768]) {
    await page.setViewportSize({ width, height: 844 })
    const table = page.locator('[data-inventory] [data-slot="table-container"]')
    expect(await table.evaluate(el => el.scrollWidth <= el.clientWidth)).toBe(true)
    const details = row.getByRole('button', { name: 'Details' })
    const box = (await details.boundingBox())!
    expect(box.x + box.width).toBeLessThanOrEqual(width)
    expect(box.height).toBeGreaterThanOrEqual(44)
    await details.click()
    await expect(page.getByRole('dialog')).toBeVisible()
    await page.keyboard.press('Escape')
    await expect(page.getByRole('dialog')).toHaveCount(0)
  }
})
