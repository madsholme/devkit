import { test, expect } from '@playwright/test'

test('classic and WebUI v2 can show the same checkout in separate tabs', async ({ page }) => {
  const hash = '#/projects/' + encodeURIComponent('/home/demo/Work/atlas') + '/worktrees?tree=' +
    encodeURIComponent('/home/demo/Work/atlas-review') + '&resource=containers'
  await page.goto('/?ui=v1' + hash)
  const link = page.getByRole('link', { name: 'WebUI v2' })
  await expect(link).toBeVisible()
  const popup = page.waitForEvent('popup')
  await link.click()
  const v2 = await popup
  await expect(v2).toHaveTitle(/WebUI v2/)
  await expect(v2.getByText('atlas-search-web', { exact: true })).toBeVisible()
  await expect(v2.getByRole('link', { name: 'Classic UI' })).toHaveAttribute('href', '/?ui=v1' + hash)
  await expect(page.locator('.site-header')).toBeVisible()
  await v2.reload()
  await expect(v2.getByText('atlas-search-web', { exact: true })).toBeVisible()
})

test('v2 projects support keyboard search, grid, drill-down, monitor and signed-out creation', async ({ page }) => {
  await page.goto('/?ui=v2#/projects')
  await expect(page.getByRole('link', { name: 'atlas', exact: true })).toBeVisible()
  await page.keyboard.press('/')
  const search = page.getByLabel('Filter projects')
  await expect(search).toBeFocused()
  await search.fill('feature/search')
  await expect(page.getByText('beacon', { exact: true })).toHaveCount(0)
  await page.getByRole('button', { name: 'Grid view' }).click()
  await page.reload()
  await expect(page.getByRole('button', { name: 'Grid view' })).toHaveAttribute('aria-pressed', 'true')
  await page.getByRole('button', { name: 'Clear filters' }).click()
  await expect(page.getByText('beacon', { exact: true })).toBeVisible()
  await page.getByRole('button', { name: 'Open system monitor' }).click()
  await expect(page.getByRole('dialog')).toBeVisible()
  await page.keyboard.press('Escape')
  await page.getByRole('button', { name: 'New project' }).click()
  await expect(page.getByRole('dialog')).toContainText('Sign in')
  await page.keyboard.press('Escape')
  await page.getByRole('link', { name: 'atlas', exact: true }).click()
  await expect(page.getByRole('heading', { name: 'Project information' })).toBeVisible()
  await expect(page).toHaveURL(/\?ui=v2#\/projects\/.+\/overview/)
})

test('phone navigation reaches all inventories and settings', async ({ page }) => {
  await page.setViewportSize({ width: 360, height: 760 })
  await page.goto('/?ui=v2#/projects')
  const nav = page.getByRole('navigation', { name: 'Workspace' })
  await expect(nav.getByRole('button', { name: 'More' })).toBeVisible()
  for (const name of ['Projects', 'Previews', 'Containers', 'Virtual machines', 'Worktrees', 'History']) {
    if (['Worktrees', 'History'].includes(name)) {
      await nav.getByRole('button', { name: 'More' }).click()
      await page.getByRole('menuitem', { name: new RegExp(name) }).click()
    } else await nav.getByRole('link', { name: new RegExp(name) }).click()
    await expect(page.getByRole('heading', { name, exact: true })).toBeVisible()
    await expect(page.locator('main tbody, main .v2-projects article').first()).toBeVisible()
    expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(360)
    for (const region of await page.locator('main [data-slot=table-container], .v2-sidebar').all()) {
      expect(await region.evaluate(el => el.scrollWidth <= el.clientWidth)).toBe(true)
    }
  }
  await page.getByRole('button', { name: 'Settings' }).click()
  await expect(page.getByRole('menuitem', { name: 'Secrets' })).toBeVisible()
})

test('PlayWarden picker previews themes without changing classic', async ({ page }) => {
  await page.goto('/?ui=v1#/projects')
  await expect(page.locator('html')).toHaveAttribute('data-theme', 'rn')
  await page.goto('/?ui=v2#/projects')
  await page.getByRole('button', { name: 'Settings' }).click()
  const picker = page.locator('[data-slot=theme-quick-picker]')
  await picker.getByRole('menuitemradio', { name: 'RN Light' }).click()
  await expect(page.locator('html')).toHaveAttribute('data-theme', 'rn-light')
  await expect(picker).toBeVisible()
  await page.reload()
  await expect(page.locator('html')).toHaveAttribute('data-theme', 'rn-light')
  await page.goto('/?ui=v1#/projects')
  await expect(page.locator('html')).toHaveAttribute('data-theme', 'rn')
})

test('phone secrets picker only fetches values on explicit request and clears on exit', async ({ page }) => {
  await page.setViewportSize({ width: 375, height: 812 })
  const reads: string[] = []
  await page.route('**/api/secrets', async route => {
    const q = route.request().postDataJSON()
    reads.push(q.operation)
    expect(q.root).toBe('/home/demo/Work/atlas-review')
    expect(q.scope).toBe('worktree')
    await route.fulfill({ json: {
      context: { project: 'p', worktree: 'w', root: q.root },
      records: ['API_KEY', 'DB_URL'].map(name => ({
        name, scope: 'project', resource: 'p', effective: true, inherited: true,
        updated: '2026-12-10T00:00:00Z',
      })),
      ...(q.operation === 'get' ? { value: 'synthetic-only' } : {}),
    } })
  })
  await page.goto('/?ui=v2#/projects')
  await page.getByRole('button', { name: 'Secrets', exact: true }).click()
  await expect(page.getByRole('dialog')).toContainText('Sign in')
  expect(reads).toEqual([])
  await page.getByLabel('Dashboard password').fill('demo-password')
  await page.getByRole('dialog').getByRole('button', { name: 'Sign in', exact: true }).click()
  await page.getByLabel('Find a checkout').fill('feature/search')
  await page.getByRole('button', { name: /atlas.*feature\/search/ }).click()
  await page.getByLabel('Filter secret names').fill('api')
  await expect(page.getByText('API_KEY', { exact: true })).toBeVisible()
  await expect(page.getByText('DB_URL', { exact: true })).toHaveCount(0)
  expect(reads).toEqual(['context', 'list'])
  await page.getByRole('button', { name: 'Reveal', exact: true }).click()
  await expect(page.locator('output')).toHaveText('synthetic-only')
  expect(await page.getByRole('dialog').evaluate(el => el.scrollWidth <= el.clientWidth)).toBe(true)
  await page.getByLabel('Filter secret names').fill('db')
  await expect(page.locator('output')).toHaveCount(0)
  await page.getByRole('button', { name: 'Reveal', exact: true }).click()
  await expect(page.locator('output')).toHaveText('synthetic-only')
  await page.getByRole('button', { name: 'Change checkout' }).click()
  await expect(page.locator('output')).toHaveCount(0)
  await page.keyboard.press('Escape')
  await expect(page.getByRole('link', { name: 'Secrets for atlas' })).toHaveAttribute('href', /\/secrets$/)
})

test('project keys lead directly to scoped secrets and a collapsible editor', async ({ page, context }) => {
  await context.addCookies([{ name: 'fixture', value: 'signed', url: 'http://127.0.0.1:4178' }])
  await page.goto('/?ui=v2#/projects')
  await page.getByRole('link', { name: 'Secrets for atlas' }).click()
  const panel = page.getByRole('region', { name: 'Project secrets' })
  await expect(panel.getByLabel('Scope', { exact: true })).toHaveValue('project')
  await expect(panel.getByLabel('Filter secret names')).toBeVisible()
  await panel.getByRole('button', { name: 'Add or update' }).click()
  await panel.getByLabel('Value', { exact: true }).fill('test-draft')
  await panel.getByRole('button', { name: 'Close editor' }).click()
  await panel.getByRole('button', { name: 'Add or update' }).click()
  await expect(panel.getByLabel('Value', { exact: true })).toHaveValue('')
})

test('Projects only shows the host VM summary while guests are running', async ({ page }) => {
  let states = ['running', 'paused', 'running', 'stopped']
  await page.route('**/api/vms*', route => route.fulfill({ json: {
    warnings: [], vms: states.map((state, index) => ({ id: String(index), state, name: 'guest-' + index })),
  } }))
  await page.goto('/?ui=v2#/projects')
  const summary = page.getByRole('button', { name: 'Open system monitor' })
  const vm = summary.locator(':scope > span').filter({ hasText: 'Virtual machines' })
  await expect(vm).toContainText('2 / 4')
  await page.getByLabel('Filter projects').fill('beacon')
  await expect(vm).toContainText('2 / 4')
  for (const width of [970, 390, 320]) {
    await page.setViewportSize({ width, height: 800 })
    await expect(vm).toBeVisible()
    expect(await summary.evaluate(el => el.scrollWidth <= el.clientWidth)).toBe(true)
  }
  states = ['paused', 'stopped']
  await page.getByRole('button', { name: 'Refresh', exact: true }).click()
  await expect(vm).toHaveCount(0)
  await expect(summary.locator(':scope > span')).toHaveCount(4)
  states = ['running']
  await page.getByRole('button', { name: 'Refresh', exact: true }).click()
  await expect(vm).toContainText('1 / 1')
})

test('v2 groups containers by project without joining unrelated Compose stacks', async ({ page }) => {
  await page.route('**/api/containers*', async route => {
    const payload = await (await route.fetch()).json()
    payload.containers.push({ ...payload.containers[3], project: 'atlas', id: 'f'.repeat(64), name: 'other-cache' })
    await route.fulfill({ json: payload })
  })
  await page.goto('/?ui=v2#/containers')
  const atlas = page.getByRole('region', { name: 'atlas', exact: true })
  await expect(atlas.getByRole('link', { name: 'Open atlas containers' })).toBeVisible()
  await expect(atlas).toContainText('3 of 3 running')
  await expect(atlas).toContainText('feature/search')
  await expect(atlas).not.toContainText('other-cache')
  await expect(page.getByRole('region', { name: 'Compose · atlas' })).toContainText('other-cache')
  await expect(page.getByRole('region', { name: 'Unassigned' })).toContainText('standalone-worker')
  await atlas.getByRole('button', { name: /atlas/ }).click()
  await expect(atlas.getByText('atlas-web', { exact: true })).toBeHidden()
  await page.getByLabel('Filter containers').fill('feature/search')
  await expect(atlas).toContainText('1 of 1 running')
  await expect(atlas.getByText('atlas-search-web')).toBeVisible()
  await expect(page.getByText('standalone-worker')).toHaveCount(0)
  await page.getByRole('button', { name: 'Clear filters' }).click()
  await page.setViewportSize({ width: 360, height: 760 })
  await page.getByRole('combobox', { name: 'Container project' }).click()
  await page.getByRole('option', { name: 'atlas', exact: true }).click()
  await expect(page.getByText('other-cache')).toHaveCount(0)
  await expect(atlas.getByText('atlas-db')).toBeVisible()
  await expect(page.getByRole('status').filter({ hasText: '3 of 6 containers' })).toBeVisible()
  await atlas.getByRole('link', { name: 'Open atlas containers' }).click()
  await expect(page).toHaveURL(/#\/projects\/.+\/containers/)
})
