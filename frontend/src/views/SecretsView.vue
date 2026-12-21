<script setup lang="ts">
import { computed, onActivated, onDeactivated, ref, watch } from 'vue'
import { ArrowLeft, GitBranch, KeyRound } from 'lucide-vue-next'
import { Button } from '@madsholme/ui/button'
import { Badge } from '@madsholme/ui/badge'
import { Table, TableHeader, TableHead, TableBody, TableRow, TableCell } from '@madsholme/ui/table'
import { Dialog, DialogContent, DialogHeader, DialogTitle, DialogDescription } from '@madsholme/ui/dialog'
import { loadSession, openDialog, state } from '../dashboard'
import { APIError } from '../api'
import { secretCounts, secretRequest } from '../secrets'
import { home } from '../format'
import { projectLocation } from '../project-inventory'
import ProjectSecrets from '../components/ProjectSecrets.vue'
import GroupedInventory from '../v2/GroupedInventory.vue'
import type { SecretCheckout } from '../v2/inventory-groups'

const query = ref('')
const choices = computed(() => state.projects?.projects.flatMap(project =>
  [project.main, ...project.worktrees].map(tree => ({
    ...tree, main: tree.path === project.main.path, projectPath: project.path, projectName: project.name,
  }))
))
const active = ref(false)
onActivated(() => { active.value = true })
onDeactivated(() => { active.value = false; close() })
const counts = ref(new Map<string, ReturnType<typeof secretCounts>>())
// Refresh on entry, sign-in, checkout changes or explicit Refresh. Routine
// inventory polling with identical checkouts should not re-query the broker.
const inventoryKey = computed(() => active.value && state.session.signed_in
  ? JSON.stringify(choices.value?.map(t => [t.projectPath, t.path, t.worktree_key, t.git, t.branch]))
  : undefined)
watch([inventoryKey, () => state.projectsRefresh], async ([key], _, onCleanup) => {
  counts.value.clear()
  if (!key || !choices.value) return
  let cancelled = false
  onCleanup(() => { cancelled = true })
  const trees = choices.value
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
          counts.value.set(tree.projectPath, secretCounts(reply))
      } catch (error) {
        if (cancelled) return
        if (error instanceof APIError && error.status === 401) {
          cancelled = true
          counts.value.clear()
          await loadSession()
        }
        // Unregistered or unavailable counts stay unknown, never zero.
      }
    }
  }
  await Promise.all([loadNext(), loadNext()])
})
function countLabel(path: string) {
  const count = counts.value.get(path)
  if (!count) return '— secrets'
  return count.total + (count.total === 1 ? ' secret' : ' secrets')
}
function localCount(tree: SecretCheckout, path?: string) {
  return path && tree.git ? counts.value.get(path)?.worktrees.get(tree.path) : undefined
}

const selected = ref<SecretCheckout>()
// Never transfer an open panel to a different project or branch on refresh.
const current = computed(() => {
  const choice = selected.value
  if (!choice || !state.session.signed_in || state.dialog !== 'quick-secrets') return
  const matches = choices.value?.filter(tree => tree.path === choice.path)
  if (matches?.length !== 1) return
  const [tree] = matches
  if (tree?.git && tree.projectPath === choice.projectPath && tree.branch === choice.branch &&
      tree.worktree_key === choice.worktree_key) return tree
})
function show(tree: SecretCheckout) {
  if (!tree.git || !state.session.signed_in) return
  selected.value = tree
  openDialog('quick-secrets')
}
function close() {
  selected.value = undefined
  if (state.dialog === 'quick-secrets') state.dialog = ''
}
watch(current, value => { if (!value) close() })
watch(() => state.session.signed_in, signedIn => {
  if (!signedIn) { query.value = ''; close() }
})
</script>

<template>
  <div v-if="!state.session.signed_in" class="workspace-surface empty-state">
    <KeyRound :size="28" />
    <h2>Sign in to access secrets</h2>
    <Button v-if="state.session.password_set" @click="openDialog('signin-secrets')">Sign in</Button>
    <p v-else>Set a dashboard password to enable secret access.</p>
  </div>
  <div v-else class="workspace-surface runtime-inventory checkout-inventory" data-inventory>
    <GroupedInventory v-model="query" section="secrets" :rows="choices">
      <template #summary="{ path, summary }">
        <template v-if="path">
          <b class="secret-total" :title="counts.get(path) ? 'Active entries across all scopes' : 'Secret count unavailable'">{{ countLabel(path) }}</b>
          <template v-if="counts.get(path)"> · <span class="scope-count">{{ counts.get(path)?.shared }} shared</span></template>
          <template v-if="counts.get(path)?.branches"> · <span class="scope-count">{{ counts.get(path)?.branches }} on branches</span></template>
          ·
        </template>
        <span class="scope-count">{{ summary }}</span>
      </template>
      <template #default="{ rows, path }">
        <Table>
          <TableHeader>
            <TableRow>
              <TableHead>Checkout</TableHead>
              <TableHead>Type</TableHead>
              <TableHead>Local secrets</TableHead>
              <TableHead>Previews</TableHead>
              <TableHead class="text-right">Actions</TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            <TableRow v-for="tree in rows" :key="tree.projectPath + '/' + tree.path">
              <TableCell>
                <div class="resource-identity">
                  <GitBranch :size="16" /><strong>{{ tree.git ? tree.branch || 'Detached' : 'Folder' }}</strong>
                </div>
                <p class="path table-path">{{ home(tree.path) }}</p>
              </TableCell>
              <TableCell>
                <Badge variant="secondary">{{ tree.main ? 'Main' : 'Worktree' }}</Badge>
              </TableCell>
              <TableCell data-label="Local secrets">
                <span class="local-count" :class="{ populated: localCount(tree, path) }"
                  :title="localCount(tree, path) == null ? 'Secret count unavailable' : 'Saved in this worktree, excluding inherited secrets'">
                  {{ localCount(tree, path) ?? '—' }}
                </span>
              </TableCell>
              <TableCell data-label="Previews">
                <p v-for="preview in tree.previews" :key="preview.name">{{ preview.name }}</p>
                <span v-if="!tree.previews.length" class="muted">No previews</span>
              </TableCell>
              <TableCell>
                <div class="actions">
                  <Button v-if="path && tree.git" variant="outline" size="sm"
                    :aria-label="'View secrets for ' + tree.path + ' · ' + (tree.branch || 'Detached')"
                    @click="show(tree)"><KeyRound :size="16" />View secrets</Button>
                  <span v-else class="muted">{{ path ? 'Requires Git' : 'Ambiguous checkout' }}</span>
                </div>
              </TableCell>
            </TableRow>
          </TableBody>
        </Table>
      </template>
      <template #empty="{ filtered }">
        <div class="empty-state">
          <KeyRound :size="28" />
          <h2>{{ filtered ? 'No matching checkouts' : state.projects ? 'No checkouts yet'
            : state.errors.projects ? 'Checkouts unavailable' : 'Loading checkouts…' }}</h2>
        </div>
      </template>
    </GroupedInventory>
  </div>
  <Dialog :open="Boolean(current)" @update:open="!$event && close()">
    <DialogContent class="dashboard-dialog quick-secrets-dialog">
      <DialogHeader>
        <DialogTitle>{{ current?.projectName }} · {{ current?.branch || 'Detached' }}</DialogTitle>
        <DialogDescription>{{ home(current?.path || '') }}</DialogDescription>
      </DialogHeader>
      <div v-if="current" class="quick-secrets">
        <div class="selection">
          <Button variant="outline" @click="close"><ArrowLeft />Change checkout</Button>
          <RouterLink :to="projectLocation(current.projectPath, 'worktrees', current.path, 'secrets')"
            @click="close">Manage secrets</RouterLink>
        </div>
        <ProjectSecrets :key="current.path" :root="current.path" :checkouts="[current]"
          default-scope="worktree" quick-access />
      </div>
    </DialogContent>
  </Dialog>
</template>

<style scoped>
.checkout-inventory :deep(.inventory-group header button > span) { text-wrap: balance; min-width: 0; }
.secret-total, .scope-count { white-space: nowrap; }
.secret-total { color: var(--ink); font-weight: 650; }
.local-count {
  display: inline-block;
  padding: 2px 9px;
  min-width: 30px;
  border-radius: 6px;
  text-align: center;
  font-variant-numeric: tabular-nums;
  color: var(--muted-foreground);
  background: var(--muted);
}
.local-count.populated { color: var(--ink); background: var(--tint); font-weight: 650; }
.checkout-inventory .resource-identity { flex-wrap: nowrap; align-items: flex-start; }
.checkout-inventory .resource-identity svg { margin-top: 3px; flex: none; }
.checkout-inventory .actions { justify-content: flex-end; }
@media (min-width: 901px) {
  .checkout-inventory :deep(table) { table-layout: fixed; }
  .checkout-inventory :deep(th:nth-child(1)) { width: 33%; }
  .checkout-inventory :deep(th:nth-child(2)) { width: 13%; }
  .checkout-inventory :deep(th:nth-child(3)) { width: 124px; }
  .checkout-inventory :deep(th:last-child) { width: 164px; }
}
@media (max-width: 900px) {
  .checkout-inventory td[data-label] { display: flex; flex-wrap: wrap; align-items: center; gap: 4px 8px; }
  .checkout-inventory .actions button { width: 100%; }
}
.quick-secrets { display: grid; grid-template-columns: minmax(0,1fr); overflow-wrap: anywhere; min-width: 0; }
.selection { display: flex; align-items: center; gap: 12px; justify-content: space-between; flex-wrap: wrap; padding-bottom: 12px; }
.selection a { color: var(--primary); font-weight: 600; }
.quick-secrets .secrets-panel { margin-top: 12px; padding: 0; box-shadow: none; border: 0; background: transparent; gap: 10px; overflow: visible; }
</style>
