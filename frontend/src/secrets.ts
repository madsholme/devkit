import { ref } from 'vue'
import { APIError, post } from './api'
export interface SecretRecord { type?: 'value' | 'login'; username_env?: string; password_env?: string; name: string; resource: string; scope: string; inherited: boolean; effective: boolean; version: number; updated: string; deleted: boolean; deadline?: string }
export interface SecretResource { id: string; kind: string; name: string; state: string; path?: string; deadline?: string; retired_by?: string }
export interface CleanupConfig { automatic: boolean; branch: string; worktree: string; project: string; resume_after?: string }
export interface BackupConfig { recipient: string; directory: string; daily: boolean; retain: number }
export interface SecretHistory {
  current_version: number
  versions: Record<string, { created_time: string; deletion_time: string; destroyed: boolean }>
}
export interface SecretReply {
  counts?: Record<string, number>
  context: { project: string; branch?: string; worktree?: string; root: string }
  records: SecretRecord[] | null; resources?: SecretResource[]; value?: string
  confirmation?: string; message?: string; cleanup?: CleanupConfig; history?: SecretHistory
  management?: { agents?: Record<string, string>; status?: { state: string; version?: string }; config?: { provider: string; image: string; backup: BackupConfig }; url?: string; maintenance?: string; integrations?: { service: string; key: string; source: string }[] }
}
// Context counts are active, owned entries. Never count inherited copies or
// keep credential records in the inventory.
export function secretCounts({ context, counts, resources }: SecretReply) {
  if (!counts || !context?.project || counts[context.project] == null) return
  const worktrees = new Map<string, number | undefined>()
  let branches = 0
  for (const resource of resources ?? []) {
    if (resource.state !== 'active') continue
    if (resource.kind === 'branch') branches += counts[resource.id] ?? 0
    if (resource.kind === 'worktree' && resource.path) {
      worktrees.set(resource.path, worktrees.has(resource.path) ? undefined : counts[resource.id])
    }
  }
  return {
    total: Object.values(counts).reduce((sum, count) => sum + count, 0),
    shared: counts[context.project],
    branches,
    worktrees,
  }
}

export type SecretRequest = { operation: string; [key: string]: unknown }
export function needsConfirmation(request: SecretRequest, reply: SecretReply): boolean {
  return Boolean(reply.confirmation && reply.confirmation !== request.confirm)
}
export function confirmationPreview(request: SecretRequest, reply: SecretReply) {
  if (!needsConfirmation(request, reply)) return
  // Only keep the fields used by confirmable operations. Never retain credential payloads.
  const { operation, resource, key, cleanup, image } = request
  return {
    request: { operation, resource, key, cleanup, image, confirm: reply.confirmation },
    renewed: Boolean(request.confirm),
    message: reply.message, records: reply.records, resources: reply.resources, cleanup: reply.cleanup,
  }
}
export async function secretRequest(request: SecretRequest) {
  try { return await post<SecretReply>('secrets', request) }
  catch (error) {
    if (error instanceof APIError) {
      let body
      try { body = JSON.parse(error.message) } catch { throw error }
      if (typeof body?.error === 'string') throw new APIError(body.error, error.status)
    }
    throw error
  }
}
export function transientSecret() {
  const value = ref('')
  let generation = 0
  let timer: ReturnType<typeof setTimeout> | undefined
  function clear() { generation++; value.value = ''; if (timer) clearTimeout(timer); timer = undefined }
  async function reveal(load: () => Promise<string>) {
    clear(); const current = generation; const next = await load()
    if (current !== generation) return
    value.value = next; timer = setTimeout(clear, 30_000)
  }
  return { value, clear, reveal }
}
export function validRetention(input: string) {
  if (input === 'never') return true
  if (/^[1-9]\d*d$/.test(input)) return Number(input.slice(0, -1)) <= 36500
  const parts = [...input.matchAll(/(\d+(?:\.\d+)?)(h|m|s)/g)]
  if (!parts.length || parts.map(p => p[0]).join('') !== input) return false
  const seconds = parts.reduce((sum, p) => sum + Number(p[1]) * ({ h: 3600, m: 60, s: 1 }[p[2]!] || 0), 0)
  return seconds >= 3600 && seconds <= 36500 * 86400
}
