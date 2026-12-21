import { describe, expect, it } from 'vitest'
import { confirmationPreview, needsConfirmation, secretCounts, transientSecret, validRetention } from '../src/secrets'
describe('secret value lifetime and cleanup settings', () => {
  it('does not restore a revealed value after the context has changed', async () => {
    let finish!: (value: string) => void
    const state = transientSecret()
    const pending = state.reveal(() => new Promise<string>((resolve) => { finish = resolve }))
    state.clear()
    finish('sensitive-value')
    await pending
    expect(state.value.value).toBe('')
    await state.reveal(async () => 'current-value')
    expect(state.value.value).toBe('current-value')
    state.clear()
    expect(state.value.value).toBe('')
  })
  it('accepts configurable retention and never without silently accepting invalid durations', () => {
    for (const value of ['7d', '30d', '48h', 'never']) expect(validRetention(value)).toBe(true)
    for (const value of ['0d', '-1d', '', 'later']) expect(validRetention(value)).toBe(false)
  })
})

describe('secret confirmation', () => {
  it('keeps only the renewed action and review metadata, never secret values', () => {
    const request = { operation: 'delete', key: 'TOKEN', confirm: 'old', password: 'private' }
    const reply = { confirmation: 'new', records: [], context: { project: 'p', root: '/demo' }, value: 'private' }
    const preview = confirmationPreview(request, reply)
    expect(preview?.request).toEqual({ operation: 'delete', key: 'TOKEN', confirm: 'new' })
    expect(JSON.stringify(preview)).not.toContain('private')
    expect(confirmationPreview({ ...request, confirm: 'new' }, reply)).toBeUndefined()
  })

  it.each([
    [undefined, 'first', true],
    ['first', 'revised', true],
    ['first', 'first', false],
    ['first', '', false],
    ['first', undefined, false],
  ] as const)('compares submitted %s with returned %s', (confirm, confirmation, review) => {
    const reply = { confirmation, context: { project: 'p', root: '/demo' }, records: [] }
    expect(needsConfirmation({ operation: 'cleanup-retire', confirm }, reply)).toBe(review)
  })
})

it('keeps only count metadata and treats conflicting worktree registrations as unavailable', () => {
  const tree = { name: 'main', kind: 'worktree', state: 'active', path: '/repo' }
  const reply = {
    context: { project: 'p', root: '/repo' }, records: null, value: 'synthetic-only',
    counts: { p: 1, a: 2, b: 3 },
    resources: [{ ...tree, id: 'a' }, { ...tree, id: 'b' }],
  }
  expect(secretCounts(reply)).toEqual({
    total: 6, shared: 1, branches: 0, worktrees: new Map([['/repo', undefined]]),
  })
  expect(secretCounts({ ...reply, counts: undefined })).toBeUndefined()
})
