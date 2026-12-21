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
    if (q.operation === 'context' && !q.scope) {
      expect(['/home/demo/Work/atlas', '/home/demo/Work/beacon']).toContain(q.root)
      return route.fulfill({ json: { context: { project: 'p', root: q.root }, counts: { p: 2 } } })
    }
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

test('VM project groups keep exact checkouts, unmatched guests, filters and controls', async ({ page, context }) => {
  await context.addCookies([{ name: 'fixture', value: 'signed', url: 'http://127.0.0.1:4178' }])
  await page.route('**/api/vms*', async route => {
    const data = await (await route.fetch()).json()
    const base = { ...data.vms[2], state: 'paused', display: 'headless' }
    data.vms.push(
      { ...base, id: 'guest4', project: 'beacon', name: 'test-box', worktree_key: 'checkout-beacon' },
      { ...base, id: 'guest5', project: 'atlas', name: 'conflict', project_note: 'Conflicting claims' },
      { ...base, id: 'guest6', project: 'external', name: 'external-lab' },
      { ...base, id: 'guest7', project: '', name: 'atlas-unmapped' },
    )
    await route.fulfill({ json: data })
  })
  await page.goto('/#/vms')
  const atlas = page.getByRole('region', { name: 'atlas', exact: true })
  const unassigned = page.getByRole('region', { name: 'Unassigned' })
  await expect(atlas).toContainText('2 of 3 running')
  await expect(atlas.getByRole('columnheader', { name: 'Status' })).toBeVisible()
  await expect(atlas.getByRole('group', { name: 'atlas-lab controls' }).getByText('Restart')).toBeVisible()
  await expect(page.getByRole('region', { name: 'beacon' })).toContainText('0 of 1 running')
  await expect(unassigned).toContainText('atlas-unmapped')
  await expect(unassigned).toContainText('Conflicting claims')
  await expect(unassigned.getByRole('link')).toHaveCount(0)
  await expect(page.getByRole('region', { name: 'external' }).getByRole('link')).toHaveCount(0)
  await atlas.getByRole('button', { name: /atlas.*running/ }).click()
  await expect(atlas.getByText('atlas-lab', { exact: true })).toBeHidden()
  await page.getByLabel('Filter virtual machines').fill('feature/search')
  await expect(atlas).toContainText('0 of 1 running')
  await expect(atlas.getByText('atlas-search-lab')).toBeVisible()
  await page.getByRole('button', { name: 'Clear filters' }).click()
  await page.setViewportSize({ width: 360, height: 800 })
  await page.getByRole('combobox', { name: 'VM project' }).click()
  await page.getByRole('option', { name: 'atlas', exact: true }).click()
  await page.getByRole('combobox', { name: 'VM status' }).click()
  await page.getByRole('option', { name: 'Running', exact: true }).click()
  await expect(atlas).toContainText('2 of 2 running')
  await expect(unassigned).toHaveCount(0)
  await expect(page.locator('.inventory-results')).toContainText('2 of 7 virtual machines')
  await page.getByRole('combobox', { name: 'VM display' }).click()
  await page.getByRole('option', { name: 'Headless' }).click()
  await expect(page.getByText('No virtual machines found')).toBeVisible()
  await page.getByRole('button', { name: 'Clear filters' }).click()
  await expect(page.locator('.inventory-results')).toContainText('7 virtual machines')
  await atlas.getByRole('link', { name: 'Open atlas virtual machines' }).click()
  await expect(page).toHaveURL(/#\/projects\/.+\/vms/)
})

test('VM inventory still works without the Projects endpoint and classic keeps its table', async ({ page }) => {
  await page.route('**/api/projects*', route => route.fulfill({ status: 503, json: { error: 'Offline' } }))
  await page.goto('/#/vms')
  const group = page.getByRole('region', { name: 'atlas', exact: true })
  await expect(group).toContainText('2 of 3 running')
  await expect(group.getByRole('link')).toHaveCount(0)
  await expect(group.getByText('atlas-lab', { exact: true })).toBeVisible()
  await page.goto('/?ui=v1#/vms')
  await expect(page.getByRole('columnheader', { name: 'Allocated resources' })).toBeVisible()
  await expect(page.locator('.group-row')).toHaveText('atlas')
  await expect(page.getByRole('combobox', { name: 'VM project' })).toHaveCount(0)
  await page.getByLabel('Filter virtual machines').fill('atlas-search')
  await expect(page.getByText('atlas-search-lab', { exact: true })).toBeVisible()
  await expect(page.getByText('atlas-lab', { exact: true })).toHaveCount(0)
})

test('preview groups preserve expansion, filters and links to the owning project', async ({ page }) => {
  await page.route('**/api/overview*', async route => {
    const data = await (await route.fetch()).json()
    data.previews[1].status = 'exited'
    data.previews[1].mode = 'review'
    data.previews.push({ ...data.previews[0], name: 'beacon-live', project: 'beacon',
      worktree: '/home/demo/Work/beacon', repository: '/home/demo/Work/beacon/.git' })
    await route.fulfill({ json: data })
  })
  await page.goto('/#/previews')
  const atlas = page.getByRole('region', { name: 'atlas', exact: true })
  await expect(atlas).toContainText('1 of 2 running')
  await expect(atlas.getByRole('button', { name: /Local secrets for/ })).toHaveCount(0)
  await expect(page.getByRole('region', { name: 'beacon', exact: true })).toContainText('1 of 1 running')
  await atlas.getByRole('button', { name: 'atlas-main', exact: true }).click()
  await expect(atlas.locator('.service-table')).toBeVisible()
  const toggle = atlas.getByRole('button', { name: /atlas.*running/ })
  await toggle.click()
  await expect(atlas.locator('.preview-row')).toHaveCount(0)
  await toggle.click()
  await expect(atlas.locator('.service-table')).toBeVisible()
  await page.getByRole('combobox', { name: 'Preview project' }).click()
  await page.getByRole('option', { name: 'atlas', exact: true }).click()
  await page.getByRole('combobox', { name: 'Preview mode' }).click()
  await page.getByRole('option', { name: 'Review', exact: true }).click()
  await expect(atlas).toContainText('0 of 1 running')
  await expect(page.locator('.inventory-results')).toContainText('1 of 3 previews')
  await page.getByRole('button', { name: 'Clear filters' }).click()
  await expect(page.locator('.preview-row')).toHaveCount(3)
  await atlas.getByRole('link', { name: 'Open atlas previews' }).click()
  await expect(page).toHaveURL(/#\/projects\/.+atlas\/worktrees$/)
})

test('worktree groups filter on Git state and preview presence and keep unmatched repos visible', async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 844 })
  await page.route('**/api/overview*', async route => {
    const data = await (await route.fetch()).json()
    data.repositories.push({ path: '/opt/extra/.git', orphans: [], worktrees: [
      { ...data.repositories[0].worktrees[0], path: '/opt/extra', status_unavailable: true, previews: [] },
    ] })
    await route.fulfill({ json: data })
  })
  await page.goto('/#/worktrees')
  const atlas = page.getByRole('region', { name: 'atlas', exact: true })
  await expect(atlas).toContainText('2 worktrees')
  await expect(atlas).toContainText('1 with changes')
  const extra = page.getByRole('region', { name: '/opt/extra' })
  await expect(extra.getByRole('link')).toHaveCount(0)
  await expect(extra).toContainText('Git status unavailable')
  await atlas.getByRole('button', { name: /atlas.*worktrees/ }).click()
  await expect(atlas.getByText('feature/search', { exact: true })).toBeHidden()
  await page.getByRole('combobox', { name: 'Worktree project' }).click()
  await page.getByRole('option', { name: 'atlas', exact: true }).click()
  await expect(extra).toHaveCount(0)
  await page.getByRole('combobox', { name: 'Worktree status' }).click()
  await page.getByRole('option', { name: 'With changes' }).click()
  await expect(atlas.getByText('feature/search', { exact: true })).toBeVisible()
  await expect(page.locator('.inventory-results')).toContainText('1 of 3 worktrees')
  await page.getByRole('combobox', { name: 'Worktree previews' }).click()
  await page.getByRole('option', { name: 'With previews' }).click()
  await expect(page.getByText('No matching worktrees')).toBeVisible()
  await page.getByRole('button', { name: 'Clear filters' }).click()
  await page.getByLabel('Filter worktrees').fill('atlas-main')
  await expect(atlas.getByRole('link', { name: 'atlas-main' })).toBeVisible()
  await expect(page.locator('.inventory-results')).toContainText('1 of 3 worktrees')
  await atlas.getByRole('link', { name: 'Open atlas worktrees' }).click()
  await expect(page).toHaveURL(/#\/projects\/.+atlas\/worktrees$/)
})

test('repository grouping never grants preview secrets for an absent checkout', async ({ page, context }) => {
  await context.addCookies([{ name: 'fixture', value: 'signed', url: 'http://127.0.0.1:4178' }])
  await page.route('**/api/overview*', async route => {
    const data = await (await route.fetch()).json()
    data.previews[0].worktree = '/gone'
    await route.fulfill({ json: data })
  })
  await page.goto('/#/previews')
  const atlas = page.getByRole('region', { name: 'atlas', exact: true })
  await expect(atlas).toContainText('2 of 2 running')
  await expect(atlas.getByRole('button', { name: /Local secrets for atlas-main/ })).toHaveCount(0)
  await atlas.getByRole('button', { name: 'Actions for atlas-main' }).click()
  await expect(page.getByRole('menuitem', { name: 'Secrets', exact: true })).toBeDisabled()
})

test('History groups exact targets by project and keeps ambiguous and host events separate', async ({ page }) => {
  await page.route('**/api/history*', async route => {
    const data = await (await route.fetch()).json()
    const base = { time: new Date().toISOString(), by: 'cli', ok: true }
    data.events.unshift(
      { ...base, action: 'stop', preview: 'atlas-main' },
      { ...base, action: 'destroy', preview: 'retired' },
      { ...base, action: 'stop', preview: 'shared-name' },
      { ...base, action: 'container-stop', preview: 'atlas-main' },
      { ...base, action: 'prune', by: 'auto' },
      { ...base, action: 'destroy', preview: 'gone' },
      { ...base, action: 'live', preview: 'gone', worktree: '/home/demo/Work/removed-checkout' },
    )
    data.events.push(
      { ...base, action: 'live', preview: 'retired', worktree: '/home/demo/Work/atlas' },
      { ...base, action: 'live', preview: 'shared-name', worktree: '/home/demo/Work/atlas' },
      { ...base, action: 'live', preview: 'shared-name', worktree: '/home/demo/Work/beacon' },
    )
    await route.fulfill({ json: data })
  })
  await page.goto('/#/history')
  const atlas = page.getByRole('region', { name: 'atlas', exact: true })
  await expect(atlas).toContainText('6 events · 1 failed')
  await expect(atlas.locator('tbody tr').first()).toContainText('Stopped')
  await expect(atlas.getByText('retired')).toHaveCount(2)
  await expect(page.getByRole('region', { name: 'beacon' })).toContainText('1 event · 0 failed')
  const other = page.getByRole('region', { name: 'Unassigned' })
  await expect(other).toContainText('2 events')
  const removed = page.getByRole('region', { name: 'Checkout · ~/Work/removed-checkout' })
  await expect(removed).toContainText('2 events')
  await expect(removed.getByRole('link')).toHaveCount(0)
  await expect(other.getByRole('link')).toHaveCount(0)
  await expect(page.getByRole('region', { name: 'Host activity' })).toContainText('prune')
  await atlas.getByRole('button', { name: /atlas.*events/ }).click()
  await expect(atlas.locator('tbody')).toBeHidden()
  await page.setViewportSize({ width: 360, height: 800 })
  await page.getByRole('combobox', { name: 'History project' }).click()
  await page.getByRole('option', { name: 'atlas', exact: true }).click()
  await expect(other).toHaveCount(0)
  await page.getByRole('combobox', { name: 'Outcome' }).click()
  await page.getByRole('option', { name: 'Failures only' }).click()
  await expect(atlas).toContainText('review failed')
  await expect(page.locator('.inventory-results')).toContainText('1 of 12 events')
  await page.getByRole('combobox', { name: 'Initiated by' }).click()
  await page.getByRole('option', { name: 'Automatic' }).click()
  await expect(page.getByText('No matching events')).toBeVisible()
  await page.getByRole('button', { name: 'Clear filters' }).click()
  await expect(page.locator('main tbody tr')).toHaveCount(12)
  await page.getByLabel('Filter history').fill('atlas destroyed')
  await expect(atlas).toContainText('retired')
  await atlas.getByRole('link', { name: 'Open atlas overview' }).click()
  await expect(page).toHaveURL(/#\/projects\/.+atlas\/overview$/)
  await page.goto('/?ui=v1#/history')
  await page.getByLabel('Filter history').fill('failed')
  await expect(page.locator('main .group-row')).toBeVisible()
  await expect(page.locator('.inventory-group')).toHaveCount(0)
})

test('opening a preview’s events clears previous History filters', async ({ page }) => {
  await page.goto('/#/history')
  await page.getByRole('combobox', { name: 'Outcome' }).click()
  await page.getByRole('option', { name: 'Failures only' }).click()
  await page.getByRole('combobox', { name: 'Initiated by' }).click()
  await page.getByRole('option', { name: 'CLI', exact: true }).click()
  await page.getByRole('link', { name: /^Previews/ }).click()
  await page.getByRole('button', { name: 'atlas-main', exact: true }).click()
  await page.getByRole('button', { name: 'All 1 events' }).click()
  await expect(page.getByLabel('Filter history')).toHaveValue('atlas-main')
  await expect(page.locator('main tbody tr')).toHaveCount(1)
  await expect(page.locator('main tbody')).toContainText('Live preview')
})

test('Secrets groups checkouts and only requests counts until a checkout is opened', async ({ page, context }) => {
  await context.addCookies([{ name: 'fixture', value: 'signed', url: 'http://127.0.0.1:4178' }])
  const calls: string[] = []
  const countRoots: string[] = []
  await page.route('**/api/secrets', async route => {
    const q = route.request().postDataJSON()
    const { operation, root, scope } = q
    if (operation === 'context' && !scope) {
      expect(q).toEqual({ operation: 'context', root })
      countRoots.push(root)
      if (root === '/home/demo/Work/beacon') return route.fulfill({ status: 503, json: { error: 'Unavailable' } })
      return route.fulfill({ json: {
        context: { project: 'p', root, worktree: 'main' },
        counts: { p: 2, b: 3, main: 0, review: 1 },
        resources: [
          { id: 'b', kind: 'branch', state: 'active', name: 'feature/search' },
          { id: 'main', kind: 'worktree', state: 'active', path: root },
          { id: 'old', kind: 'worktree', state: 'retired', path: root + '-review' },
          { id: 'review', kind: 'worktree', state: 'active', path: root + '-review' },
        ],
      } })
    }
    calls.push(operation)
    await route.fulfill({ json: {
      context: { project: 'p', worktree: 'w', root },
      records: [{ name: 'TEST_KEY', scope, resource: 'w', effective: true, updated: '2026-12-10T00:00:00Z' }],
    } })
  })
  await page.goto('/#/projects')
  await page.getByRole('link', { name: 'Secrets', exact: true }).click()
  await expect(page).toHaveURL(/#\/secrets$/)
  await expect(page.getByRole('heading', { name: 'Secrets', exact: true })).toBeVisible()
  const atlas = page.getByRole('region', { name: 'atlas', exact: true })
  const beacon = page.getByRole('region', { name: 'beacon', exact: true })
  await expect(atlas).toContainText('2 checkouts')
  await expect(beacon).toContainText('1 checkout')
  await expect(atlas.locator('header')).toContainText('6 secrets')
  await expect(atlas.locator('header')).toContainText('2 shared')
  await expect(atlas.locator('header')).toContainText('3 on branches')
  await page.setViewportSize({ width: 320, height: 800 })
  expect(await atlas.locator('header button').evaluate(el => el.scrollWidth <= el.clientWidth)).toBe(true)
  await page.setViewportSize({ width: 1440, height: 1000 })
  await expect(atlas.locator('td[data-label="Local secrets"]')).toHaveText(['0', '1'])
  await expect(beacon.locator('header')).toContainText('— secrets')
  await expect(beacon.locator('td[data-label="Local secrets"]')).toHaveText('—')
  expect(countRoots.sort()).toEqual(['/home/demo/Work/atlas', '/home/demo/Work/beacon'])
  await expect(atlas.getByRole('link', { name: 'Secrets for atlas' })).toHaveAttribute('href', /atlas\/secrets$/)
  await atlas.getByRole('button', { name: /atlas.*checkouts/ }).click()
  await expect(atlas.locator('tbody')).toBeHidden()
  await expect(atlas.locator('header')).toContainText('6 secrets')
  await page.getByRole('combobox', { name: 'Secrets project' }).click()
  await page.getByRole('option', { name: 'atlas', exact: true }).click()
  await expect(beacon).toHaveCount(0)
  await page.getByRole('combobox', { name: 'Checkout type' }).click()
  await page.getByRole('option', { name: 'Linked worktrees' }).click()
  await expect(page.locator('.inventory-results')).toContainText('1 of 3 checkouts')
  await page.getByLabel('Find a checkout').fill('atlas-search')
  await expect(atlas.locator('tbody')).toContainText('feature/search')
  await expect(atlas.locator('header')).toContainText('6 secrets')
  await expect(atlas.locator('td[data-label="Local secrets"]')).toHaveText('1')
  expect(countRoots).toHaveLength(2)
  await page.getByRole('combobox', { name: 'Checkout previews' }).click()
  await page.getByRole('option', { name: 'No previews' }).click()
  await expect(page.getByText('No matching checkouts')).toBeVisible()
  await page.getByRole('button', { name: 'Clear filters' }).click()
  expect(calls).toEqual([])
  await atlas.getByRole('button', { name: /atlas.*feature\/search/ }).click()
  const dialog = page.getByRole('dialog')
  await expect(dialog.getByText('TEST_KEY', { exact: true })).toBeVisible()
  await expect(dialog.getByRole('link', { name: 'Manage secrets' })).toHaveAttribute('href', /atlas\/worktrees\?tree=.*atlas-review&resource=secrets$/)
  expect(calls).toEqual(['context', 'list'])
  await page.keyboard.press('Escape')
  await expect(dialog).toHaveCount(0)
  await expect(atlas).toBeVisible()
  await expect(page.getByRole('link', { name: 'Classic UI' })).toHaveAttribute('href', '/?ui=v1#/projects')
  await page.getByLabel('Find a checkout').fill('feature/search')
  await atlas.getByRole('button', { name: /atlas.*feature\/search/ }).click()
  await expect(dialog.getByText('TEST_KEY', { exact: true })).toBeVisible()
  await page.goBack()
  await expect(page).toHaveURL(/#\/projects$/)
  await expect(dialog).toHaveCount(0)
  await page.goForward()
  await expect(page.getByLabel('Find a checkout')).toHaveValue('feature/search')
  await expect(dialog).toHaveCount(0)
  expect(calls).toEqual(['context', 'list', 'context', 'list'])
})

test('secret checkout access stays closed for ambiguous paths and non-Git folders', async ({ page, context }) => {
  await context.addCookies([{ name: 'fixture', value: 'signed', url: 'http://127.0.0.1:4178' }])
  await page.route('**/api/projects*', async route => {
    const data = await (await route.fetch()).json()
    data.projects[1].worktrees.push(data.projects[0].worktrees[0])
    data.projects[1].main.git = false
    await route.fulfill({ json: data })
  })
  await page.goto('/#/secrets')
  const other = page.getByRole('region', { name: 'Unassigned' })
  await expect(other).toContainText('Ambiguous checkout')
  await expect(other.getByRole('link')).toHaveCount(0)
  await expect(other.getByRole('button', { name: /View secrets/ })).toHaveCount(0)
  await expect(page.getByRole('region', { name: 'beacon' })).toContainText('Requires Git')
  await expect(page.getByRole('link', { name: 'Secrets for beacon' })).toHaveCount(0)
})

test('secret checkout closes and clears revealed values when the session expires', async ({ page, context }) => {
  await context.addCookies([{ name: 'fixture', value: 'signed', url: 'http://127.0.0.1:4178' }])
  await page.clock.install()
  await page.route('**/api/secrets', async route => {
    const { operation, root } = route.request().postDataJSON()
    await route.fulfill({ json: {
      context: { project: 'p', worktree: 'w', root },
      records: [{ name: 'TEST_KEY', scope: 'worktree', resource: 'w', effective: true, updated: '2026-12-10T00:00:00Z' }],
      ...(operation === 'get' ? { value: 'synthetic-only' } : {}),
    } })
  })
  await page.goto('/#/secrets')
  await page.getByRole('button', { name: /atlas.*feature\/search/ }).click()
  await page.getByRole('button', { name: 'Reveal', exact: true }).click()
  await expect(page.locator('output')).toHaveText('synthetic-only')
  await context.clearCookies()
  await page.clock.fastForward(11000)
  await expect(page.getByRole('dialog')).toContainText('Your session expired')
  await expect(page.locator('output')).toHaveCount(0)
  await expect(page.getByText('TEST_KEY')).toHaveCount(0)
  await expect(page.locator('.inventory-group')).toHaveCount(0)
})

test('secret counts refresh on demand and late results cannot follow a new session', async ({ page, context }) => {
  const cookie = { name: 'fixture', value: 'signed', url: 'http://127.0.0.1:4178' }
  await context.addCookies([cookie])
  await page.setViewportSize({ width: 360, height: 800 })
  await page.clock.install()
  let release!: () => void
  const delayed = new Promise<void>(resolve => { release = resolve })
  let requests = 0
  await page.route('**/api/secrets', async route => {
    const { operation, root } = route.request().postDataJSON()
    expect(operation).toBe('context')
    if (!root.endsWith('/atlas')) {
      return route.fulfill({ json: { context: { project: 'p', root: '/wrong' }, counts: { p: 123 } } })
    }
    const n = ++requests
    if (n === 3) await delayed
    await route.fulfill({ json: {
      context: { project: 'p', root, worktree: 'w' },
      resources: [{ id: 'w', kind: 'worktree', state: 'active', path: root }],
      counts: { p: 0, w: n === 1 ? 0 : n },
    } })
  })
  await page.goto('/#/secrets')
  const atlas = page.getByRole('region', { name: 'atlas', exact: true })
  await expect(atlas.locator('header')).toContainText('0 secrets')
  await expect(atlas.locator('td[data-label="Local secrets"]')).toHaveText(['0', '—'])
  await expect(page.getByRole('region', { name: 'beacon' }).locator('header')).toContainText('— secrets')
  await page.clock.fastForward(11000)
  const refresh = page.getByRole('button', { name: 'Refresh', exact: true })
  await expect(refresh).toBeEnabled()
  expect(requests).toBe(1)
  await refresh.click()
  await expect(atlas.locator('header')).toContainText('2 secrets')
  await expect(atlas.locator('td[data-label="Local secrets"]').first()).toHaveText('2')
  await refresh.click()
  await expect.poll(() => requests).toBe(3)
  await context.clearCookies()
  await page.clock.fastForward(11000)
  await expect(atlas).toHaveCount(0)
  await context.addCookies([cookie])
  await page.clock.fastForward(11000)
  await expect(atlas.locator('header')).toContainText('4 secrets')
  const pending = page.waitForResponse('**/api/secrets')
  release()
  await (await pending).finished()
  await expect(atlas.locator('header')).toContainText('4 secrets')
  await expect(atlas.locator('td[data-label="Local secrets"]').first()).toHaveText('4')
  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(360)
})

test('secret links open the project or exact worktree from either inventory', async ({ page, context }) => {
  await context.addCookies([{ name: 'fixture', value: 'signed', url: 'http://127.0.0.1:4178' }])
  await page.route('**/api/projects*', async route => {
    const data = await (await route.fetch()).json()
    data.projects[0].worktrees[0].branch = 'main'
    await route.fulfill({ json: data })
  })
  await page.route('**/api/overview*', async route => {
    const data = await (await route.fetch()).json()
    data.repositories[0].worktrees[1].branch = 'main'
    await route.fulfill({ json: data })
  })
  await page.clock.install()
  const lists: string[] = []
  await page.route('**/api/secrets', async route => {
    const { operation, root, scope } = route.request().postDataJSON()
    expect(['context', 'list']).toContain(operation)
    if (operation === 'list') lists.push(root + ':' + scope)
    await route.fulfill({ json: {
      context: { project: 'p', root, worktree: 'w' },
      counts: { p: 2, w: 0, review: 3 },
      resources: [
        { id: 'w', kind: 'worktree', state: 'active', path: root },
        { id: 'review', kind: 'worktree', state: 'active', path: root + '-review' },
      ], records: [],
    } })
  })
  await page.goto('/#/projects')
  const project = page.getByRole('link', { name: 'Secrets for atlas' })
  await expect(project).toHaveText('5')
  await page.getByRole('button', { name: 'Grid view' }).click()
  await expect(project).toHaveText('5')
  expect(lists).toEqual([])
  await project.click()
  const scope = page.getByRole('region', { name: 'Project secrets' }).getByLabel('Scope', { exact: true })
  await expect(scope).toHaveValue('project')
  await page.goto('/#/worktrees')
  const links = page.getByRole('region', { name: 'atlas', exact: true }).getByRole('link', { name: /Local secrets for/ })
  await expect(links).toHaveText(['0 secrets', '3 secrets'])
  await expect(links.first()).toHaveAttribute('href', /tree=.*atlas&resource=secrets$/)
  await page.setViewportSize({ width: 360, height: 800 })
  await links.last().click()
  await expect(page).toHaveURL(/tree=.*atlas-review&resource=secrets$/)
  await expect(scope).toHaveValue('worktree')
  await expect.poll(() => lists).toContain('/home/demo/Work/atlas-review:worktree')
  await page.goto('/#/worktrees')
  await expect(links).toHaveCount(2)
  await context.clearCookies()
  await page.clock.fastForward(11000)
  await expect(links).toHaveCount(0)
  await expect(page.getByText('atlas-review', { exact: false }).first()).toBeVisible()
})

test('preview secret counts open only the exact worktree in place on desktop and mobile', async ({ page, context }) => {
  await context.addCookies([{ name: 'fixture', value: 'signed', url: 'http://127.0.0.1:4178' }])
  await page.route('**/api/overview*', async route => {
    const data = await (await route.fetch()).json()
    Object.assign(data.previews[1], { mode: 'review', branch: 'main', source_branch: 'main' })
    await route.fulfill({ json: data })
  })
  const lists: string[] = []
  const main = '/home/demo/Work/atlas'
  await page.route('**/api/secrets', async route => {
    const { operation, root, scope } = route.request().postDataJSON()
    expect(['context', 'list']).toContain(operation)
    if (operation === 'list') lists.push(root + ':' + scope)
    await route.fulfill({ json: {
      context: { project: 'p', root, worktree: root === main ? 'w' : 'review' },
      counts: { p: 7, w: 0, review: 1 },
      resources: [
        { id: 'w', kind: 'worktree', state: 'active', path: main },
        { id: 'review', kind: 'worktree', state: 'active', path: main + '-review' },
      ], records: [],
    } })
  })
  await page.goto('/#/previews')
  const live = page.getByRole('button', { name: /Local secrets for atlas-main/ })
  const review = page.getByRole('button', { name: /Local secrets for atlas-search/ })
  await expect(live).toHaveText('0 secrets')
  await expect(review).toHaveText('1 secret')
  expect(lists).toEqual([])
  await live.click()
  const dialog = page.getByRole('dialog', { name: 'Preview secrets' })
  await expect(dialog).toContainText('atlas-main')
  await expect.poll(() => lists).toEqual([main + ':worktree'])
  await page.keyboard.press('Escape')
  await page.setViewportSize({ width: 360, height: 800 })
  await review.click()
  await expect(dialog).toContainText('atlas-search')
  await expect(page).toHaveURL(/#\/previews$/)
  await expect.poll(() => lists).toEqual([main + ':worktree', main + '-review:worktree'])
})

test('container and VM counts open only uniquely mapped worktrees, even on the same branch', async ({ page, context }) => {
  await context.addCookies([{ name: 'fixture', value: 'signed', url: 'http://127.0.0.1:4178' }])
  await page.route('**/api/projects*', async route => {
    const data = await (await route.fetch()).json()
    data.projects[0].worktrees[0].branch = 'main'
    await route.fulfill({ json: data })
  })
  const main = '/home/demo/Work/atlas'
  const lists: string[] = []
  const counts: string[] = []
  await page.route('**/api/secrets', async route => {
    const { operation, root, scope } = route.request().postDataJSON()
    expect(['context', 'list']).toContain(operation)
    if (!scope) counts.push(root)
    if (operation === 'list') lists.push(root + ':' + scope)
    await route.fulfill({ json: {
      context: { project: 'p', root, worktree: root === main ? 'w' : 'review' },
      counts: { p: 7, w: 0, review: 2 },
      resources: [
        { id: 'w', kind: 'worktree', state: 'active', path: main },
        { id: 'review', kind: 'worktree', state: 'active', path: main + '-review' },
      ], records: [],
    } })
  })
  await page.goto('/#/containers')
  const count = (name: string) => page.getByRole('button', { name: 'Local secrets for ' + name + ' ·' })
  await expect(count('atlas-db')).toHaveText('0 secrets')
  await expect(count('atlas-web')).toHaveText('0 secrets')
  await expect(count('atlas-search-web')).toHaveText('2 secrets')
  await expect(page.getByRole('button', { name: /Local secrets for/ })).toHaveCount(3)
  expect(lists).toEqual([])
  await count('atlas-search-web').click()
  const dialog = page.getByRole('dialog', { name: 'Worktree secrets' })
  await expect(dialog).toContainText('atlas-review')
  await expect.poll(() => lists).toEqual([main + '-review:worktree'])
  await page.keyboard.press('Escape')
  await expect(page).toHaveURL(/#\/containers$/)
  await page.goto('/#/vms')
  await page.setViewportSize({ width: 360, height: 800 })
  await expect(count('atlas-lab')).toHaveText('0 secrets')
  await expect(count('atlas-search-lab')).toHaveText('2 secrets')
  await expect(count('atlas-shared')).toHaveCount(0)
  await count('atlas-lab').click()
  await expect(dialog).toContainText('~/Work/atlas')
  await expect.poll(() => lists).toEqual([main + '-review:worktree', main + ':worktree'])
  expect(counts.filter(root => root === main)).toHaveLength(1)
  await page.keyboard.press('Escape')
  await expect(page).toHaveURL(/#\/vms$/)
})

test('a VM remapping closes worktree secrets without loading the replacement checkout', async ({ page, context }) => {
  await page.clock.install()
  await context.addCookies([{ name: 'fixture', value: 'signed', url: 'http://127.0.0.1:4178' }])
  let moved = false
  await page.route('**/api/vms*', async route => {
    const data = await (await route.fetch()).json()
    if (moved) data.vms[0].worktree_key = 'checkout-search'
    await route.fulfill({ json: data })
  })
  const lists: string[] = []
  await page.route('**/api/secrets', async route => {
    const { operation, root } = route.request().postDataJSON()
    if (operation === 'list') lists.push(root)
    await route.fulfill({ json: { context: { project: 'p', worktree: 'w', root }, records: [] } })
  })
  await page.goto('/#/vms')
  const count = page.getByRole('button', { name: /Local secrets for atlas-lab/ })
  await expect(count).toHaveText('— secrets')
  await count.click()
  const dialog = page.getByRole('dialog', { name: 'Worktree secrets' })
  await expect(dialog).toContainText('~/Work/atlas')
  await expect.poll(() => lists).toEqual(['/home/demo/Work/atlas'])
  moved = true
  await page.clock.fastForward(11000)
  await expect(dialog).toHaveCount(0)
  await expect(count).toBeVisible()
  expect(lists).toEqual(['/home/demo/Work/atlas'])
  await context.clearCookies()
  await page.clock.fastForward(11000)
  await expect(count).toHaveCount(0)
})
