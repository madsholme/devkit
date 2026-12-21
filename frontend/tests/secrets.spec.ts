import { test, expect } from '@playwright/test'

test('save metadata, reveal explicitly and clear when leaving the secret context', async ({ page, context }) => {
  await context.addCookies([{ name: 'fixture', value: 'signed', url: 'http://127.0.0.1:4178' }])
  await context.grantPermissions(['clipboard-read', 'clipboard-write'])
  let saved = false
  let reveals = 0
  await page.route('**/api/secrets', async route => {
    const q = route.request().postDataJSON()
    const result: Record<string, unknown> = { context: { project: 'project1', branch: 'branch1', worktree: 'tree1', root: q.root }, resources: [{ id: 'branch1', kind: 'branch', name: 'main', state: 'active' }], counts: { project1: saved ? 1 : 0 }, records: [] }
    if (q.operation === 'generate') saved = true
    if (['list', 'get'].includes(q.operation) && saved) result.records = [{ name: 'PASSWORD', resource: 'project1', scope: 'project', inherited: q.scope !== 'project', effective: true, version: 1, updated: '2026-11-08T00:00:00Z', deleted: false }]
    if (q.operation === 'get' && q.reveal) {
      expect(q.resource).toBe('project1')
      reveals++
      result.value = 'synthetic-secret-value'
    }
    await route.fulfill({ json: result })
  })
  const project = '/?ui=v1#/projects/' + encodeURIComponent('/home/demo/Work/atlas')
  await page.goto(project + '/secrets')
  const panel = page.getByRole('region', { name: 'Project secrets' })
  await panel.getByLabel('Name', { exact: true }).fill('PASSWORD')
  await panel.getByRole('button', { name: 'Generate password' }).click()
  await expect(panel.getByRole('cell', { name: 'PASSWORD', exact: true })).toBeVisible()
  await expect(page.getByText('synthetic-secret-value', { exact: true })).toHaveCount(0)
  expect(reveals).toBe(0)
  await panel.getByLabel('Scope', { exact: true }).selectOption('worktree')
  await expect(panel.getByLabel('Selected secret context')).toContainText('main')
  await panel.getByRole('button', { name: 'Copy password: PASSWORD', exact: true }).click()
  await expect.poll(() => page.evaluate(() => navigator.clipboard.readText())).toBe('synthetic-secret-value')
  await expect(panel.locator('output')).toHaveCount(0)
  await panel.getByRole('button', { name: 'Reveal', exact: true }).click()
  await expect(panel.getByRole('row').filter({ has: page.getByRole('cell', { name: /^PASSWORD/ }) }).locator('output')).toHaveText('synthetic-secret-value')
  await page.screenshot({ path: '/tmp/devkit-secret-row-desktop.png', fullPage: true, animations: 'disabled' })
  await page.getByRole('navigation', { name: 'Project sections' }).getByRole('link', { name: 'Overview' }).click()
  await page.getByRole('navigation', { name: 'Project sections' }).getByRole('link', { name: /^Secrets(?: |$)/ }).click()
  await expect(panel.locator('output')).toHaveCount(0)
  await panel.getByRole('button', { name: 'Reveal', exact: true }).click()
  await expect(panel.locator('output')).toBeVisible()
  await page.locator('.site-header').getByRole('link', { name: /^Projects \(/ }).click()
  await page.goBack()
  await expect(panel.getByRole('cell', { name: 'PASSWORD', exact: true })).toBeVisible()
  await expect(panel.locator('output')).toHaveCount(0)
  await page.setViewportSize({ width: 390, height: 844 })
  await panel.getByRole('button', { name: 'Reveal', exact: true }).click()
  await expect(panel.locator('output')).toBeVisible()
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true)
  expect(await panel.evaluate(el => el.scrollWidth <= el.clientWidth)).toBe(true)
  await page.screenshot({ path: '/tmp/devkit-secret-row-mobile.png', fullPage: true, animations: 'disabled' })
  await page.getByRole('button', { name: 'Settings', exact: true }).click()
  await page.getByRole('menuitem', { name: 'Sign out', exact: true }).click()
  await expect(panel.locator('output')).toHaveCount(0)
  await expect(panel.getByText('Sign in to view or manage secrets.')).toBeVisible()
})

test('project tabs show document and private secret totals and update after saving', async ({ page, context }) => {
  await context.addCookies([{ name: 'fixture', value: 'signed', url: 'http://127.0.0.1:4178' }])
  let saved = false
  await page.route('**/api/documents?*', route => route.fulfill({ json: { files: [{ path: 'README.md', editable: false }, { path: 'docs/setup.md', editable: true }], warnings: [] } }))
  await page.route('**/api/secrets', async route => {
    const q = route.request().postDataJSON()
    if (q.operation === 'generate') saved = true
    await route.fulfill({ json: {
      context: { project: 'p', branch: 'b', worktree: 'w', root: q.root },
      resources: [{ id: 'p', kind: 'project', name: 'atlas', state: 'active' }, { id: 'b', kind: 'branch', name: 'main', state: 'active' }, { id: 'w', kind: 'worktree', name: 'atlas', path: '/home/demo/Work/atlas', state: 'active' }],
      counts: { p: saved ? 2 : 1, b: 2, w: 3 }, records: [],
    } })
  })
  await page.goto('/?ui=v1#/projects/' + encodeURIComponent('/home/demo/Work/atlas') + '/overview')
  const nav = page.getByRole('navigation', { name: 'Project sections' })
  await expect(nav.getByRole('link', { name: 'Secrets 6', exact: true })).toBeVisible()
  await expect(nav.getByRole('link', { name: 'Documents 2', exact: true })).toBeVisible()
  await nav.getByRole('link', { name: 'Secrets 6', exact: true }).click()
  const panel = page.getByRole('region', { name: 'Project secrets' })
  await panel.getByLabel('Name', { exact: true }).fill('NEW_PASSWORD')
  await panel.getByRole('button', { name: 'Generate password' }).click()
  await expect(nav.getByRole('link', { name: 'Secrets 7', exact: true })).toBeVisible()
  await page.getByRole('button', { name: 'Settings', exact: true }).click()
  await page.getByRole('menuitem', { name: 'Sign out', exact: true }).click()
  await expect(nav.getByRole('link', { name: 'Secrets', exact: true })).toBeVisible()
})

test('paired logins keep fields together and copy each without revealing the other', async ({ page, context }) => {
  await context.addCookies([{ name: 'fixture', value: 'signed', url: 'http://127.0.0.1:4178' }])
  await context.grantPermissions(['clipboard-read', 'clipboard-write'])
  let login: Record<string, unknown> | undefined
  await page.route('**/api/secrets', async route => {
    const q = route.request().postDataJSON()
    if (q.operation === 'generate') { expect(q.type).toBe('login'); expect(q.username).toBe('demo-admin'); login = { ...q, password: 'synthetic-login-password' } }
    const record = { name: 'dev-admin', type: 'login', resource: 'w', scope: 'worktree', effective: true, inherited: false, deleted: false, version: 1, updated: '2026-11-09T00:00:00Z' }
    await route.fulfill({ json: { context: { project: 'p', branch: 'b', worktree: 'w', root: q.root }, counts: { p: 0, w: login ? 1 : 0 }, resources: [{ id: 'b', kind: 'branch', name: 'main', state: 'active' }], records: login ? [record] : [], ...(q.operation === 'get' ? { value: login?.[q.field] } : {}) } })
  })
  await page.goto('/?ui=v1#/projects/' + encodeURIComponent('/home/demo/Work/atlas') + '/secrets')
  const panel = page.getByRole('region', { name: 'Project secrets' })
  await panel.getByLabel('Scope', { exact: true }).selectOption('worktree')
  await panel.getByLabel('Entry type', { exact: true }).selectOption('login')
  await panel.getByLabel('Name', { exact: true }).fill('dev-admin')
  await panel.getByLabel('Username', { exact: true }).fill('demo-admin')
  await panel.getByRole('button', { name: 'Generate password', exact: true }).click()
  await expect(panel.getByLabel('Username', { exact: true })).toHaveValue('')
  const row = panel.getByRole('row').filter({ has: page.locator('code', { hasText: 'dev-admin' }) })
  await expect(row).toHaveCount(1)
  for (const [field, value] of [['username', 'demo-admin'], ['password', 'synthetic-login-password']]) {
    await row.getByRole('button', { name: `Copy ${field}: dev-admin`, exact: true }).click()
    await expect.poll(() => page.evaluate(() => navigator.clipboard.readText())).toBe(value)
    await expect(row.locator('output')).toHaveCount(0)
  }
  await row.getByRole('button', { name: 'Reveal username: dev-admin', exact: true }).click()
  await expect(row.locator('output')).toHaveText('demo-admin')
  await expect(row).not.toContainText('synthetic-login-password')
  await row.getByRole('button', { name: 'Reveal password: dev-admin', exact: true }).click()
  await expect(row.locator('output')).toHaveText('synthetic-login-password')
  await expect(row).not.toContainText('demo-admin')
  await page.screenshot({ path: '/tmp/devkit-login-desktop.png', fullPage: true, animations: 'disabled' })
  await page.setViewportSize({ width: 390, height: 844 })
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true)
  expect(await panel.evaluate(el => el.scrollWidth <= el.clientWidth)).toBe(true)
  await page.screenshot({ path: '/tmp/devkit-login-mobile.png', fullPage: true, animations: 'disabled' })
  await panel.getByLabel('Scope', { exact: true }).selectOption('project')
  await expect(panel.locator('output')).toHaveCount(0)
})


test('history opens as a metadata modal and ignores results after dismissal or scope changes', async ({ page, context }) => {
  await context.addCookies([{ name: 'fixture', value: 'signed', url: 'http://127.0.0.1:4178' }])
  let release: (() => void) | undefined
  let delayed = false
  await page.route('**/api/secrets', async route => {
    const q = route.request().postDataJSON()
    if (q.operation === 'history' && delayed) await new Promise<void>(resolve => { release = resolve })
    await route.fulfill({ json: {
      context: { project: 'p', branch: 'b', worktree: 'w', root: q.root },
      resources: [{ id: 'b', kind: 'branch', name: 'main', state: 'active' }],
      records: [{ name: 'PASSWORD', resource: 'w', scope: 'worktree', effective: true, deleted: false, version: 2, updated: '2026-11-09T00:00:00Z' }],
      ...(q.operation === 'history' ? { history: { current_version: 2, versions: {
        '1': { created_time: '2026-11-08T00:00:00Z', deletion_time: '', destroyed: false },
        '2': { created_time: '2026-11-09T00:00:00Z', deletion_time: '', destroyed: false },
      } } } : {}),
    } })
  })
  await page.goto('/?ui=v1#/projects/' + encodeURIComponent('/home/demo/Work/atlas') + '/secrets')
  const panel = page.getByRole('region', { name: 'Project secrets' })
  await panel.getByLabel('Scope', { exact: true }).selectOption('worktree')
  await expect(panel.getByLabel('Worktree', { exact: true })).toBeVisible()
  const history = panel.getByRole('button', { name: 'History', exact: true })
  await history.click()
  const dialog = page.getByRole('dialog', { name: 'Secret history' })
  await expect(dialog).toContainText('PASSWORD')
  await expect(dialog).toContainText('Version 2')
  await expect(dialog).toContainText('Current')
  await expect(dialog.locator('.history-version').first()).toContainText('Version 2')
  await page.screenshot({ path: '/tmp/devkit-secret-history-desktop.png', fullPage: true, animations: 'disabled' })
  await page.keyboard.press('Escape')
  await expect(dialog).toHaveCount(0)
  // A late result must neither reopen a dismissed modal nor leak into a new scope.
  delayed = true
  await history.click()
  await expect(dialog.getByRole('status')).toContainText('Loading')
  await expect.poll(() => Boolean(release)).toBe(true)
  await page.keyboard.press('Escape')
  await panel.getByLabel('Scope', { exact: true }).selectOption('branch')
  release!()
  await expect(panel.getByLabel('Branch', { exact: true })).toBeVisible()
  await expect(dialog).toHaveCount(0)
  delayed = false
  await page.setViewportSize({ width: 390, height: 844 })
  await history.click()
  await expect(dialog).toContainText('Version 2')
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true)
  expect(await dialog.evaluate(el => el.scrollWidth <= el.clientWidth)).toBe(true)
  await page.screenshot({ path: '/tmp/devkit-secret-history-mobile.png', fullPage: true, animations: 'disabled' })
  await dialog.getByRole('button', { name: 'Close', exact: true }).last().click()
  await expect(dialog).toHaveCount(0)
})

for (const operation of ['cleanup-retire', 'cleanup-config']) {
  test(`${operation} requires a new review after the registry changes`, async ({ page, context, baseURL }) => {
    const url = baseURL!
    const generation = (value: string) => context.addCookies([{ name: 'secretGeneration', value, url }])
    await context.addCookies([{ name: 'fixture', value: 'signed', url }])
    await generation('1')
    const project = operation === 'cleanup-retire'
    const submissions: Record<string, unknown>[] = []
    page.on('request', request => {
      if (!request.url().endsWith('/api/secrets')) return
      const q = request.postDataJSON()
      if (q.operation === operation && (project || q.cleanup)) submissions.push(q)
    })
    await page.goto(project ? '/?ui=v1#/projects/' + encodeURIComponent('/home/demo/Work/atlas') + '/secrets' : '/?ui=v1#/settings/secrets')
    if (project) {
      await page.getByRole('button', { name: 'Register this checkout' }).click()
    } else {
      await page.getByRole('button', { name: 'Install or repair skills' }).click()
    }
    const saved = page.getByText('Saved', { exact: true })
    await expect(saved).toBeVisible()
    if (!project) await page.getByLabel('Enable automatic cleanup').check()
    await page.getByRole('button', { name: project ? 'Preview retiring this secret scope' : 'Preview cleanup settings' }).click()
    const dialog = page.getByRole('dialog', { name: project ? 'Confirm secret change' : 'Review secrets settings' })
    const confirm = dialog.getByRole('button', { name: /^Confirm/ })
    await expect(dialog).toContainText('2030')
    await expect(saved).toHaveCount(0)
    await generation('2')
    await confirm.click()
    await expect(dialog).toContainText('2031')
    await expect(dialog.getByRole('alert')).toBeVisible()
    await expect(dialog).not.toContainText('2030')
    await expect(saved).toHaveCount(0)
    if (project) {
      await expect(dialog).toContainText('release')
      await expect(dialog.getByRole('listitem').filter({ hasText: 'DEPLOY_KEY' })).toContainText('2031')
    }
    expect(submissions).toHaveLength(2)
    expect(submissions[0]).toMatchObject(project
      ? { scope: 'project', root: '/home/demo/Work/atlas', resource: 'project1' }
      : { cleanup: { automatic: true } })
    expect(submissions[1]).toEqual({ ...submissions[0], confirm: operation + ':1' })
    await confirm.click()
    await expect(dialog).toHaveCount(0)
    await expect(saved).toBeVisible()
    expect(submissions).toHaveLength(3)
    expect(submissions[2]).toEqual({ ...submissions[0], confirm: operation + ':2' })
  })
}

test('a project review can be dismissed and does not follow a scope change', async ({ page, context, baseURL }) => {
  await context.addCookies([
    { name: 'fixture', value: 'signed', url: baseURL! },
    { name: 'secretGeneration', value: '1', url: baseURL! },
  ])
  await page.goto('/?ui=v1#/projects/' + encodeURIComponent('/home/demo/Work/atlas') + '/secrets')
  const preview = page.getByRole('button', { name: 'Preview retiring this secret scope' })
  const dialog = page.getByRole('dialog', { name: 'Confirm secret change' })
  await preview.click()
  await dialog.getByRole('button', { name: 'Cancel' }).click()
  await expect(dialog).toHaveCount(0)
  await preview.click()
  await expect(dialog).toBeVisible()
  await page.getByLabel('Scope', { exact: true }).selectOption('branch')
  await expect(dialog).toHaveCount(0)
})

for (const operation of ['delete', 'restore']) {
  test(`${operation} cannot follow a same-named key to a different branch`, async ({ page, context, baseURL }) => {
    await context.addCookies([{ name: 'fixture', value: 'signed', url: baseURL! }])
    const resources = [
      { id: 'b1', kind: 'branch', name: 'main', state: 'active' },
      { id: 'b2', kind: 'branch', name: 'release', state: 'active' },
    ]
    let current = 'b1'
    const submitted: (string | undefined)[] = []
    await page.route('**/api/secrets', async route => {
      const q = route.request().postDataJSON()
      const branch = q.branch || current
      const token = q.operation === operation ? operation + ':' + branch : undefined
      if (token) submitted.push(q.confirm)
      const row = { resource: branch, scope: 'branch', inherited: false, deleted: operation === 'restore', version: 1, updated: '2026-11-09T00:00:00Z' }
      await route.fulfill({ json: {
        context: { project: 'p', branch, root: q.root }, resources, confirmation: token,
        records: q.scope === 'branch' ? [{ ...row, name: 'TOKEN' }, { ...row, name: 'OTHER' }] : [],
      } })
    })
    await page.goto('/?ui=v1#/projects/' + encodeURIComponent('/home/demo/Work/atlas') + '/secrets')
    const panel = page.getByRole('region', { name: 'Project secrets' })
    await panel.getByLabel('Scope', { exact: true }).selectOption('branch')
    const label = operation === 'delete' ? 'Delete' : 'Restore'
    const action = panel.getByRole('row').filter({ hasText: 'TOKEN' }).getByRole('button', { name: label })
    const dialog = panel.getByRole('dialog', { name: 'Confirm secret change' })
    await expect(action).toBeEnabled()
    if (operation === 'restore') current = 'b2'
    await action.click()
    if (operation === 'delete') {
      await expect(dialog).toBeVisible()
      current = 'b2'
      await dialog.getByRole('button', { name: 'Confirm' }).click()
    }
    await expect(panel.getByRole('alert')).toContainText(/select.*again/i)
    await expect(dialog).toHaveCount(0)
    await expect(panel.getByLabel('Selected secret context')).toContainText('release')
    expect(submitted).toEqual(operation === 'delete' ? [undefined, 'delete:b1'] : [undefined])

    await panel.getByLabel('Branch', { exact: true }).selectOption('b1')
    await action.click()
    await expect(dialog.getByRole('heading')).toContainText(label + ' TOKEN')
    await expect(dialog).toContainText('main')
    await expect(dialog).not.toContainText('OTHER')
    await dialog.getByRole('button', { name: 'Confirm' }).click()
    await expect(panel.getByText('Saved', { exact: true })).toBeVisible()
    expect(submitted.at(-1)).toBe(operation + ':b1')
  })
}

test('failed owner checks leave branch selection available and retirement disabled', async ({ page, context, baseURL }) => {
  await context.addCookies([{ name: 'fixture', value: 'signed', url: baseURL! }])
  await page.route('**/api/secrets', async route => {
    const q = route.request().postDataJSON()
    const resources = ['main', 'broken', 'unlisted', 'moved'].map(name => ({ id: name, name, kind: 'branch', state: 'active' }))
    const branch = q.branch || 'main'
    if ((branch === 'broken' && q.operation === 'context') || (branch === 'unlisted' && q.operation === 'list')) {
      return route.fulfill({ status: 400, json: { error: 'Branch unavailable' } })
    }
    await route.fulfill({ json: {
      context: { project: 'p', root: q.root, branch: branch === 'moved' && q.operation === 'list' ? 'main' : branch },
      resources, records: [{ name: 'WRONG_OWNER', resource: 'other', scope: 'branch', inherited: false }],
    } })
  })
  await page.goto('/?ui=v1#/projects/' + encodeURIComponent('/home/demo/Work/atlas') + '/secrets')
  const panel = page.getByRole('region', { name: 'Project secrets' })
  await panel.getByLabel('Scope', { exact: true }).selectOption('branch')
  const branch = panel.getByLabel('Branch', { exact: true })
  const retire = panel.getByRole('button', { name: 'Preview retiring this secret scope' })
  const generate = panel.getByRole('button', { name: 'Generate password' })
  await panel.getByLabel('Name', { exact: true }).fill('NEW')
  await expect(retire).toBeEnabled()
  await expect(generate).toBeEnabled()
  for (const value of ['broken', 'unlisted', 'moved']) {
    await branch.selectOption(value)
    await expect(panel.getByRole('alert')).toBeVisible()
    await expect(retire).toBeDisabled()
    await expect(generate).toBeDisabled()
    await branch.selectOption('main')
    await expect(retire).toBeEnabled()
    await expect(generate).toBeEnabled()
  }
  await expect(panel.getByRole('button', { name: 'Delete' })).toBeDisabled()
  await expect(panel.getByRole('button', { name: 'Rotate' })).toBeDisabled()
})

test('settings offers restore only on the retirement owner', async ({ page, context, baseURL }) => {
  await context.addCookies([{ name: 'fixture', value: 'signed', url: baseURL! }, { name: 'secretGeneration', value: '3', url: baseURL! }])
  await page.goto('/?ui=v1#/settings/secrets')
  const rows = page.getByRole('listitem')
  await expect(rows.filter({ hasText: 'project · atlas' }).getByRole('button', { name: 'Preview restore' })).toBeVisible()
  const child = rows.filter({ hasText: 'worktree · feature' })
  await expect(child).toContainText('Restore through project atlas')
  await expect(child.getByRole('button', { name: 'Preview restore' })).toHaveCount(0)
  await expect(rows.filter({ hasText: 'branch · removed' }).getByRole('button')).toHaveCount(0)
})

for (const [label, operation] of [
  ['Rotate', 'rotate'], ['Generate password', 'generate'], ['Save in branch', 'set'],
  ['Reveal', 'get'], ['Copy value: TOKEN', 'get'], ['History', 'history'],
] as const) {
  test(`${label} checks the displayed owner after Git switches branches`, async ({ page, context, baseURL }) => {
    await context.addCookies([{ name: 'fixture', value: 'signed', url: baseURL! }])
    const resources = [
      { id: 'b1', kind: 'branch', name: 'main', state: 'active' },
      { id: 'b2', kind: 'branch', name: 'release', state: 'active' },
    ]
    let current = 'b1'
    const submitted: string[] = []
    await page.route('**/api/secrets', async route => {
      const q = route.request().postDataJSON()
      const branch = q.branch || current
      if (q.operation === operation) {
        submitted.push(q.resource)
        if (q.resource !== branch)
          return route.fulfill({ status: 409, json: { error: 'The secret owner changed.' } })
      }
      const row = { name: 'TOKEN', resource: branch, scope: 'branch', effective: true, inherited: false, deleted: false, version: 1, updated: '2026-11-09T00:00:00Z' }
      await route.fulfill({ json: {
        context: { project: 'p', branch, root: q.root }, resources,
        records: q.scope === 'branch' ? [row] : [],
      } })
    })
    await page.goto('/?ui=v1#/projects/' + encodeURIComponent('/home/demo/Work/atlas') + '/secrets')
    const panel = page.getByRole('region', { name: 'Project secrets' })
    await panel.getByLabel('Scope', { exact: true }).selectOption('branch')
    await expect(panel.getByRole('cell', { name: 'TOKEN', exact: true })).toBeVisible()
    current = 'b2'
    if (operation === 'generate' || operation === 'set') {
      await panel.getByLabel('Name', { exact: true }).fill('TOKEN')
      if (operation === 'set') await panel.getByLabel('Value', { exact: true }).fill('synthetic-input')
    }
    await panel.getByRole('button', { name: label, exact: true }).click()
    await expect.poll(() => submitted.length).toBe(1)
    expect(submitted).toEqual(['b1'])
    await expect(panel.getByRole('alert')).toContainText('owner changed')
    await expect(panel.getByLabel('Selected secret context')).toContainText('release')
    await expect(panel.locator('output')).toHaveCount(0)
    expect(submitted).toHaveLength(1)
  })
}
