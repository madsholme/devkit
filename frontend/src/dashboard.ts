import { computed, reactive, watch } from 'vue'
import { APIError, confirmation, post, request, targetQuery } from './api'
import { actionLabels, errorMessage, store } from './format'
import type {
  ActionRequest,
  Container,
  ContainerDetails,
  HistoryEvent,
  LogTarget,
  Overview,
  Pairing,
  Project,
  Resources,
  Session,
  VM,
} from './types'
export const tabs = ['projects', 'previews', 'containers', 'vms', 'worktrees', 'history'] as const
export type Tab = (typeof tabs)[number] | 'secrets'
export const filters = reactive({
  projects: store.get('projects-text') || '',
  containers: '',
  vms: '',
  previews: store.get('filter-text') || '',
  mode: store.get('filter-mode') || '',
  status: store.get('filter-status') || '',
  history: store.get('history-text') || '',
  historyProject: '',
  historyInitiator: '',
  outcome: store.get('history-kind') || '',
})
watch(filters, () => {
  for (const [key, value] of Object.entries({
    'projects-text': filters.projects,
    'filter-text': filters.previews,
    'filter-mode': filters.mode,
    'filter-status': filters.status,
    'history-text': filters.history,
    'history-kind': filters.outcome,
  }))
    store.set(key, value)
})
export const state = reactive({
  tab: 'projects' as Tab,
  dialog: '',
  error: '',
  dialogError: '',
  pending: false,
  session: { signed_in: false, password_set: false } as Session,
  overview: null as Overview | null,
  projectsRefresh: '',
  projects: null as { projects: Project[]; directory: string; warnings: string[] } | null,
  containers: null as { containers: Container[]; warnings?: string[] } | null,
  vms: null as { vms: VM[]; warnings: string[] } | null,
  history: [] as HistoryEvent[],
  resources: null as Resources | null,
  errors: {} as Record<string, string>,
  busy: {} as Record<string, boolean>,
  updated: {} as Record<string, string>,
  action: null as ActionRequest | null,
  actionName: '',
  details: null as ContainerDetails | null,
  logTarget: {} as LogTarget,
  logTitle: '',
  logLines: [] as string[],
  logTruncated: false,
  follow: false,
  hideHealth: true,
  streaming: false,
  job: { id: '', title: '', output: '', status: '', truncated: false },
  pairing: null as Pairing | null,
})
export const diagnosticHint = computed(() =>
  state.session.password_set
    ? 'Sign in to view details and logs.'
    : 'Set a dashboard password to enable details and logs.'
)
export const currentSample = computed(() => state.resources?.history?.at(-1))
export const confirmationInfo = computed(() => (state.action ? confirmation(state.action) : null))
export const visibleLogs = computed(() =>
  (state.hideHealth
    ? state.logLines.filter((line) => !/"(GET|HEAD) \/health\/?\S* HTTP|healthcheck/i.test(line))
    : state.logLines
  ).join('\n')
)
let jobPoll: AbortController | undefined
let diagnostic: AbortController | undefined
let sessionGeneration = 0
function viewingPrivateOutput() {
  return state.dialog === 'quick-secrets' || state.dialog === 'details' || state.dialog === 'logs' || state.dialog === 'job'
}
function startDiagnostic() {
  diagnostic?.abort()
  diagnostic = new AbortController()
  return diagnostic
}
function privateReadError(error: unknown) {
  if (error instanceof APIError && error.status === 401) {
    sessionGeneration++
    state.session.signed_in = false
  } else if (state.dialog === 'job') state.job.status = errorMessage(error)
  else state.dialogError = errorMessage(error)
}
watch(
  () => state.session.signed_in,
  (signedIn) => {
    if (signedIn || !viewingPrivateOutput()) return
    if (state.session.password_set) {
      const job = state.dialog === 'job'
      const secrets = state.dialog === 'quick-secrets'
      openDialog(secrets ? 'signin-secrets' : 'signin')
      state.dialogError = secrets
        ? 'Your session expired. Sign in to choose a checkout again.'
        : job
        ? 'Your session expired. Check the job outcome before retrying.'
        : 'Your session expired. Sign in, then open details or logs again.'
    } else state.dialog = ''
  },
  { flush: 'sync' }
)
let dialogGeneration = 0
watch(
  () => state.dialog,
  (_next, previous) => {
    dialogGeneration++
    state.dialogError = ''
    if (previous === 'logs' || previous === 'details') {
      diagnostic?.abort()
      diagnostic = undefined
      state.details = null
      state.logTarget = {}
      state.logTitle = ''
      state.follow = false
      state.streaming = false
      state.logLines = []
      state.logTruncated = false
    }
    if (previous === 'pair') state.pairing = null
    if (previous === 'job') {
      jobPoll?.abort()
      jobPoll = undefined
      state.job.id = ''
      state.job.output = ''
    }
    if (_next === 'system') void loadResources()
  },
  { flush: 'sync' }
)

export async function loadSession() {
  const generation = ++sessionGeneration
  try {
    const session = await request<Session>('session', { signal: AbortSignal.timeout(10000) })
    if (generation !== sessionGeneration) return
    state.session = session
    state.errors.session = ''
  } catch (error) {
    if (generation !== sessionGeneration) return
    state.session = { signed_in: false, password_set: false }
    state.errors.session = `Could not load sign-in status: ${errorMessage(error)}`
  }
}
async function loadInventory(
  key: 'overview' | 'projects' | 'containers' | 'vms' | 'history',
  batch?: string
) {
  if (state.busy[key]) return
  state.busy[key] = true
  try {
    // The independent endpoints may succeed while Docker or another provider is down.
    const path = batch ? `${key}?fresh=1&batch=${batch}` : key
    const data = await request<unknown>(path, { signal: AbortSignal.timeout(20000) })
    if (key === 'history') state.history = (data as { events: HistoryEvent[] | null }).events || []
    else if (key === 'overview') state.overview = data as Overview
    else if (key === 'projects') {
      state.projects = data as NonNullable<typeof state.projects>
      if (batch) state.projectsRefresh = batch
    } else if (key === 'containers') state.containers = data as NonNullable<typeof state.containers>
    else state.vms = data as NonNullable<typeof state.vms>
    state.errors[key] = ''
    state.updated[key] = new Date().toLocaleTimeString()
  } catch (error) {
    state.errors[key] = `Could not refresh ${key}: ${errorMessage(
      error
    )}. Previous results are retained. Use Refresh to retry.`
  } finally {
    state.busy[key] = false
  }
}
export async function refresh(fresh = false) {
  // One manual click bypasses old inventory but shares new probes across endpoints.
  const batch = fresh
    ? `${Date.now().toString(36)}-${Math.floor(Math.random() * 2 ** 32).toString(36)}`
    : undefined
  await Promise.all([
    loadInventory('overview', batch),
    loadInventory('history'),
    loadInventory('containers', batch),
    loadInventory('vms', batch),
    loadInventory('projects', batch),
  ])
}
export async function loadResources() {
  if (state.busy.resources) return
  state.busy.resources = true
  try {
    state.resources = await request<Resources>(
      `resources${state.dialog === 'system' ? '?full=1' : ''}`,
      { signal: AbortSignal.timeout(15000) }
    )
    state.errors.resources = ''
  } catch (error) {
    state.errors.resources = `Could not refresh system metrics: ${errorMessage(error)}`
  } finally {
    state.busy.resources = false
  }
}
export function startPolling(showingPrivateCounts: () => boolean) {
  void loadSession()
  void refresh()
  void loadResources()
  const inventory = window.setInterval(() => {
    if (viewingPrivateOutput() || showingPrivateCounts() || (state.tab === 'secrets' && !state.pending)) void loadSession()
    if (
      !document.hidden &&
      !state.dialog &&
      !document.querySelector('[data-state="open"][role="menu"]') &&
      !document.activeElement?.closest('[data-inventory]')
    )
      void refresh()
  }, 10000)
  const resources = window.setInterval(() => {
    if (!document.hidden) void loadResources()
  }, 5000)
  return () => {
    clearInterval(inventory)
    clearInterval(resources)
    if (viewingPrivateOutput()) state.dialog = ''
    dialogGeneration++
  }
}
export function openDialog(dialog: string) {
  state.dialog = dialog
  state.dialogError = ''
}
export async function signIn(password: string) {
  if (state.pending) return
  state.pending = true
  try {
    await post('login', { password })
    await loadSession()
    state.dialog = ''
    await refresh()
  } catch (error) {
    state.dialogError = errorMessage(error)
  } finally {
    state.pending = false
  }
}
export async function signOut() {
  if (state.pending) return
  state.pending = true
  try {
    await post('logout')
    state.dialog = ''
    await loadSession()
  } catch (error) {
    state.error = errorMessage(error)
  } finally {
    state.pending = false
  }
}
export async function act(action: ActionRequest, name = '') {
  if (state.pending) return
  if (!state.session.signed_in) {
    openDialog('signin')
    return
  }
  state.action = { ...action }
  state.actionName =
    name || action.preview || action.vm || action.container || action.worktree || action.repo || ''
  if (confirmation(action)) openDialog('action')
  else await runAction(action)
}
export async function runAction(action: ActionRequest) {
  if (state.pending) return
  state.pending = true
  state.dialogError = ''
  state.error = ''
  try {
    const job = await post<{ id: string; title: string }>('action', action)
    openDialog('job')
    state.job = { ...job, output: '', status: 'running', truncated: false }
    void followJob(job.id)
  } catch (error) {
    if (error instanceof APIError && error.status === 401) {
      await loadSession()
      openDialog('signin')
      state.dialogError = 'Your session expired. Sign in, then choose the action again.'
    } else if (['action', 'create-project'].includes(state.dialog))
      state.dialogError = errorMessage(error)
    else state.error = `${actionLabels[action.action] || action.action}: ${errorMessage(error)}`
  } finally {
    state.pending = false
  }
}
// Keep whole UTF-8 characters even when the byte budget cuts through one.
function outputTail(text: string, limit: number) {
  if (text.length * 3 <= limit) return text
  const bytes = new TextEncoder().encode(text)
  let start = bytes.length - limit
  if (start <= 0) return text
  while ((bytes[start] & 0xc0) === 0x80) start++
  return new TextDecoder('utf-8', { ignoreBOM: true }).decode(bytes.subarray(start))
}
interface JobUpdate {
  output: string
  next: number
  done: boolean
  ok: boolean
  truncated: boolean
}
async function followJob(id: string) {
  const controller = new AbortController()
  jobPoll?.abort()
  jobPoll = controller
  let since = 0
  while (!controller.signal.aborted) {
    try {
      const job = await request<JobUpdate>(
        `job?id=${encodeURIComponent(id)}&since=${since}`,
        { signal: AbortSignal.any([controller.signal, AbortSignal.timeout(15000)]) }
      )
      if (controller.signal.aborted) return
      const combined = job.truncated ? job.output : state.job.output + job.output
      state.job.output = outputTail(combined, 1 << 20)
      state.job.truncated ||= job.truncated || state.job.output.length < combined.length
      since = job.next
      if (job.done) {
        state.job.status = job.ok ? 'done' : 'failed'
        await refresh()
        return
      }
    } catch (error) {
      if (!controller.signal.aborted) privateReadError(error)
      return
    }
    await new Promise((resolve) => setTimeout(resolve, 700))
  }
}
export async function showDetails(target: LogTarget, title: string) {
  if (!state.session.signed_in) return
  openDialog('details')
  const controller = startDiagnostic()
  state.details = null
  state.logTitle = title
  try {
    const data = await request<ContainerDetails>(`container?${targetQuery(target)}`, {
      signal: AbortSignal.any([controller.signal, AbortSignal.timeout(20000)]),
    })
    if (diagnostic === controller) state.details = data
  } catch (error) {
    if (diagnostic === controller) privateReadError(error)
  } finally {
    if (diagnostic === controller) diagnostic = undefined
  }
}
export function showLogs(target: LogTarget, title: string) {
  if (!state.session.signed_in) return
  openDialog('logs')
  state.logTarget = target
  state.logTitle = title
  void loadLogs()
}
export async function loadLogs() {
  if (!state.session.signed_in || state.dialog !== 'logs') return
  const controller = startDiagnostic()
  state.logLines = []
  state.logTruncated = false
  state.dialogError = ''
  state.streaming = state.follow
  try {
    const response = await fetch(
      `/api/logs?${targetQuery(state.logTarget)}${state.follow ? '&follow=1' : ''}`,
      {
        signal: state.follow
          ? controller.signal
          : AbortSignal.any([controller.signal, AbortSignal.timeout(20000)]),
        credentials: 'same-origin',
      }
    )
    if (!response.ok) throw new APIError(await response.text(), response.status)
    if (!response.body) throw new Error('Log streaming is unavailable in this browser.')
    const reader = response.body.getReader()
    const decoder = new TextDecoder()
    let tail = ''
    for (;;) {
      const { value, done } = await reader.read()
      if (diagnostic !== controller || state.dialog !== 'logs') return
      const text = tail + decoder.decode(value, { stream: !done })
      tail = outputTail(text, 4 << 20)
      state.logTruncated ||= tail.length < text.length
      // Count the unfinished line too. Limit before splitting so a chunk of
      // short lines cannot allocate a huge array or overflow the call stack.
      let end = tail.length - (tail.endsWith('\n') ? 1 : 0)
      for (let count = 1; count <= 5000 && end > 0; count++) {
        end = tail.lastIndexOf('\n', end - 1)
        if (count === 5000 && end >= 0) {
          tail = tail.slice(end + 1)
          state.logTruncated = true
        }
      }
      const lines = tail.split('\n')
      if (!done || !lines.at(-1)) lines.pop()
      state.logLines = lines
      if (done) break
    }
  } catch (error) {
    if (diagnostic === controller) privateReadError(error)
  } finally {
    if (diagnostic === controller) {
      state.streaming = false
      diagnostic = undefined
      if (state.follow) void loadSession()
    }
  }
}
export async function pairDevice() {
  openDialog('pair')
  const generation = ++dialogGeneration
  state.pairing = null
  try {
    const pairing = await post<Pairing>('pair')
    if (generation === dialogGeneration) state.pairing = pairing
  } catch (error) {
    if (generation === dialogGeneration) {
      if (error instanceof APIError && error.status === 401) {
        await loadSession()
        openDialog('signin')
      } else state.dialogError = errorMessage(error)
    }
  }
}
