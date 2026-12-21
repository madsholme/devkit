import { computed, ref, watch, type ComputedRef } from 'vue'
import { APIError } from '../api'
import { loadSession, state } from '../dashboard'
import { secretCounts, secretRequest } from '../secrets'

export const secretCheckouts = computed(() => state.projects?.projects.flatMap(project =>
  [project.main, ...project.worktrees].map(tree => ({
    ...tree, main: tree.path === project.main.path, projectPath: project.path, projectName: project.name,
  }))
))

export const inventorySecretCounts = ref(new Map<string, ReturnType<typeof secretCounts>>())

export function localSecrets(project: string, checkout: string) {
  const count = inventorySecretCounts.value.get(project)?.worktrees.get(checkout)
  return count === 1 ? '1 secret' : (count ?? '—') + ' secrets'
}

// Share one inventory while navigating between views with secret counts.
export function watchSecretCounts(active: ComputedRef<boolean>) {
  // Refresh on entry, sign-in, checkout changes or explicit Refresh. Routine
  // inventory polling with identical checkouts should not re-query the broker.
  const inventoryKey = computed(() => active.value && state.session.signed_in
    ? JSON.stringify(secretCheckouts.value?.map(t => [t.projectPath, t.path, t.worktree_key, t.git, t.branch]))
    : undefined)
  watch([inventoryKey, () => state.projectsRefresh], async ([key], _, onCleanup) => {
    inventorySecretCounts.value.clear()
    if (!key || !secretCheckouts.value) return
    let cancelled = false
    onCleanup(() => { cancelled = true })
    const trees = secretCheckouts.value
    const claims = new Map<string, number>()
    for (const tree of trees) claims.set(tree.path, (claims.get(tree.path) ?? 0) + 1)
    const targets = trees.filter(t => t.git && t.main && claims.get(t.path) === 1)
    // One metadata request per project, with bounded concurrency even on large hosts.
    async function loadNext() {
      while (!cancelled) {
        const tree = targets.shift()
        if (!tree) return
        try {
          const reply = await secretRequest({ operation: 'context', root: tree.path })
          if (!cancelled && reply.context?.root === tree.path)
            inventorySecretCounts.value.set(tree.projectPath, secretCounts(reply))
        } catch (error) {
          if (cancelled) return
          if (error instanceof APIError && error.status === 401) {
            cancelled = true
            inventorySecretCounts.value.clear()
            await loadSession()
          }
          // Unregistered or unavailable counts stay unknown, never zero.
        }
      }
    }
    await Promise.all([loadNext(), loadNext()])
  })
}
