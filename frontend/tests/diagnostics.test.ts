import { afterEach, expect, it, vi } from 'vitest'
import { loadSession, runAction, showDetails, showLogs, signOut, state } from '../src/dashboard'

afterEach(() => {
  state.dialog = ''
  vi.unstubAllGlobals()
})

it.each(['close', 'sign out'])('aborts pending details on %s and ignores a late response', async (action) => {
  state.session = { signed_in: true, password_set: true }
  let signal: AbortSignal | undefined
  let release!: (response: Response) => void
  vi.stubGlobal('fetch', (url: string, init: RequestInit) => {
    if (url.startsWith('/api/container?')) {
      signal = init.signal!
      return new Promise<Response>(resolve => { release = resolve })
    }
    return Response.json({ signed_in: false, password_set: true })
  })
  const pending = showDetails({ preview: 'demo', service: 'web' }, 'web')
  if (action === 'close') state.dialog = ''
  else await signOut()
  release(Response.json({ name: 'private' }))
  await pending
  expect(state.details).toBeNull()
  expect(signal?.aborted).toBe(true)
})

it('clears live logs and cancels follow when session verification fails', async () => {
  state.session = { signed_in: true, password_set: true }
  let signal: AbortSignal | undefined
  vi.stubGlobal('fetch', (url: string, init: RequestInit) => {
    if (url === '/api/session') return new Response('unavailable', { status: 503 })
    signal = init.signal!
    return new Response(new ReadableStream({
      start(controller) { controller.enqueue(new TextEncoder().encode('private\n')) },
    }))
  })
  state.follow = true
  showLogs({ container: 'a'.repeat(64) }, 'db')
  await vi.waitFor(() => expect(state.logLines).toEqual(['private']))
  await loadSession()
  expect(state.logLines).toEqual([])
  expect(state.streaming).toBe(false)
  expect(signal?.aborted).toBe(true)
})

it('keeps only a UTF-8 safe 1 MiB job tail across polls, including the final error', async () => {
  const polls: string[] = []
  vi.stubGlobal('fetch', (url: string) => {
    if (url === '/api/action') return Response.json({ id: 'demo', title: 'Build' })
    if (!url.startsWith('/api/job?')) return Response.json({})
    polls.push(url)
    return Response.json(polls.length === 1
      ? { output: 'é'.repeat(524288), next: 1048576, done: false, ok: false, truncated: false }
      : { output: 'error', next: 1048581, done: true, ok: false, truncated: false })
  })
  await runAction({ action: 'start', preview: 'demo' })
  await vi.waitFor(() => expect(state.job.status).toBe('failed'), { timeout: 5000 })
  expect(polls).toEqual(['/api/job?id=demo&since=0', '/api/job?id=demo&since=1048576'])
  expect(new TextEncoder().encode(state.job.output).length).toBe(1048575)
  expect(state.job.output.endsWith('éerror')).toBe(true)
  expect(state.job.output.startsWith('é')).toBe(true)
  expect(state.job.truncated).toBe(true)
  state.dialog = ''
  expect(state.job.output).toBe('')
})

it('bounds unfinished log text before EOF and retains a complete UTF-8 tail', async () => {
  state.session = { signed_in: true, password_set: true }
  state.follow = true
  let body!: ReadableStreamDefaultController<Uint8Array>
  const stream = new ReadableStream<Uint8Array>({ start(controller) { body = controller } })
  vi.stubGlobal('fetch', (url: string) => url === '/api/session'
    ? Response.json(state.session)
    : new Response(stream))
  showLogs({ preview: 'demo' }, 'demo')
  const encoder = new TextEncoder()
  body.enqueue(encoder.encode('private\n'))
  await vi.waitFor(() => expect(state.logLines).toEqual(['private']))
  body.enqueue(encoder.encode('é'.repeat(2097152) + '!'))
  await vi.waitFor(() => expect(state.logTruncated).toBe(true))
  expect(state.logLines).not.toContain('private')
  body.close()
  await vi.waitFor(() => expect(state.streaming).toBe(false))
  expect(state.logLines.length).toBe(1)
  expect(encoder.encode(state.logLines[0]).length).toBe(4194303)
  expect(state.logLines[0].startsWith('é')).toBe(true)
  expect(state.logLines[0].endsWith('é!')).toBe(true)
})

it('closing the job dialog detaches a pending poll without sending another action', async () => {
  const calls: string[] = []
  let signal: AbortSignal | undefined
  let release!: (response: Response) => void
  vi.stubGlobal('fetch', (url: string, init: RequestInit) => {
    calls.push(url)
    if (url === '/api/action') return Response.json({ id: 'build', title: 'Build' })
    signal = init.signal!
    return new Promise<Response>(resolve => { release = resolve })
  })
  await runAction({ action: 'start', preview: 'demo' })
  state.dialog = ''
  release(Response.json({ output: 'late', next: 4, done: true, ok: true, truncated: false }))
  expect(signal?.aborted).toBe(true)
  expect(calls).toEqual(['/api/action', '/api/job?id=build&since=0'])
})

it('preserves leading blank lines without claiming truncation at exactly 5,000 lines', async () => {
  state.session = { signed_in: true, password_set: true }
  vi.stubGlobal('fetch', () => new Response('\n' + 'new\n'.repeat(4999)))
  showLogs({ preview: 'demo' }, 'demo')
  await vi.waitFor(() => expect(state.logLines.length).toBeGreaterThan(0))
  expect(state.logLines.length).toBe(5000)
  expect(state.logLines[0]).toBe('')
  expect(state.logTruncated).toBe(false)
})

it('drops buffered job output when a poll reports session expiry without retrying the action', async () => {
  state.session = { signed_in: true, password_set: true }
  let actions = 0
  vi.stubGlobal('fetch', (url: string) => {
    if (url === '/api/action') {
      actions++
      return Response.json({ id: 'build', title: 'Build' })
    }
    if (url.endsWith('since=0'))
      return Response.json({ output: 'private', next: 7, done: false, ok: false, truncated: false })
    return new Response('Sign in first.', { status: 401 })
  })
  await runAction({ action: 'start', preview: 'demo' })
  await vi.waitFor(() => expect(state.job.output).toBe('private'))
  await vi.waitFor(() => expect(state.session.signed_in).toBe(false), { timeout: 3000 })
  expect(state.job.output).toBe('')
  expect(state.dialog).toBe('signin')
  expect(actions).toBe(1)
})

it('session expiry dismisses the active secrets checkout before another sign-in', async () => {
  state.session = { signed_in: true, password_set: true }
  state.dialog = 'quick-secrets'
  vi.stubGlobal('fetch', () => Response.json({ signed_in: false, password_set: true }))
  await loadSession()
  expect(state.dialog).toBe('signin-secrets')
  expect(state.dialogError).toContain('choose a checkout again')
})
