<script setup lang="ts">
import { computed, ref } from 'vue'
import { GitBranch, ExternalLink, KeyRound } from 'lucide-vue-next'
import { Button } from '@madsholme/ui/button'
import { Badge } from '@madsholme/ui/badge'
import { Table, TableHeader, TableHead, TableBody, TableRow, TableCell } from '@madsholme/ui/table'
import { state } from '../dashboard'
import { home, safeURL, up } from '../format'
import { projectLocation } from '../project-inventory'
import { webuiV2 } from '../webui'
import { inventorySecretCounts } from '../v2/secret-counts'
import GroupedInventory from '../v2/GroupedInventory.vue'
import GitSummary from '../components/GitSummary.vue'
import ActionButton from '../components/ActionButton.vue'

const query = ref('')
const trees = computed(() => state.overview?.repositories.flatMap(repo =>
  repo.worktrees.map(tree => ({ ...tree, repository: repo.path }))
))
function localSecrets(project: string, checkout: string) {
  const count = inventorySecretCounts.value.get(project)?.worktrees.get(checkout)
  return count === 1 ? '1 secret' : (count ?? '—') + ' secrets'
}
const preview = (name: string) => state.overview?.previews.find(p => p.name === name)
</script>

<template>
  <div class="workspace-surface worktree-inventory" :class="{ 'runtime-inventory': webuiV2 }" data-inventory>
    <GroupedInventory v-model="query" section="worktrees" :rows="trees">
      <template #default="{ rows, path }">
        <Table>
          <TableHeader>
            <TableRow>
              <TableHead>Checkout</TableHead>
              <TableHead v-if="webuiV2">Status</TableHead>
              <TableHead>Latest commit</TableHead>
              <TableHead>Previews</TableHead>
              <TableHead :class="{ 'text-right': webuiV2 }">Actions</TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            <template v-for="(tree, index) in rows" :key="tree.path">
              <TableRow v-if="!webuiV2 && rows[index - 1]?.repository !== tree.repository" class="group-row">
                <TableCell colspan="4">{{ home(tree.repository.replace(/\/\.git$/, '')) }}</TableCell>
              </TableRow>
              <TableRow>
                <TableCell>
                  <div class="resource-identity">
                    <GitBranch :size="16" />
                    <RouterLink v-if="path" :to="projectLocation(path, 'worktrees', tree.path)" class="text-link">
                      <strong>{{ tree.branch || 'Detached' }}</strong>
                    </RouterLink>
                    <strong v-else>{{ tree.branch || 'Detached' }}</strong>
                  </div>
                  <p class="path table-path">{{ home(tree.path) }}</p>
                </TableCell>
                <TableCell v-if="webuiV2">
                  <Badge v-if="tree.status_unavailable" variant="secondary">Unavailable</Badge>
                  <Badge v-else-if="tree.changes" variant="warning">
                    {{ tree.changes }} {{ tree.changes === 1 ? 'change' : 'changes' }}
                  </Badge>
                  <Badge v-else variant="success">Clean</Badge>
                  <RouterLink v-if="path && state.session.signed_in" class="secret-count"
                    :to="projectLocation(path, 'worktrees', tree.path, 'secrets')"
                    :aria-label="'Local secrets for ' + tree.path + ' · ' + localSecrets(path, tree.path)"
                    title="Saved in this worktree, excluding inherited secrets">
                    <KeyRound :size="15" />{{ localSecrets(path, tree.path) }}
                  </RouterLink>
                </TableCell>
                <TableCell data-label="Latest commit">
                  <GitSummary :tree="tree" :separate-status="webuiV2" />
                </TableCell>
                <TableCell data-label="Previews">
                  <template v-for="name in tree.previews" :key="name">
                    <Button v-if="preview(name) && up(preview(name)!.status) && safeURL(preview(name)!.url)"
                      as-child size="sm" variant="link">
                      <a :href="safeURL(preview(name)!.url)" target="_blank" rel="noopener">
                        {{ name }}<ExternalLink :size="14" />
                      </a>
                    </Button>
                    <p v-else>{{ name }} <span class="muted">{{ preview(name)?.status }}</span></p>
                  </template>
                  <span v-if="!tree.previews.length" class="muted">No preview</span>
                </TableCell>
                <TableCell>
                  <div class="actions">
                    <ActionButton v-if="!tree.previews.some(name => preview(name)?.mode === 'live')"
                      :request="{ action: 'live', worktree: tree.path }" />
                    <ActionButton :request="{ action: 'review', worktree: tree.path }" />
                  </div>
                </TableCell>
              </TableRow>
            </template>
          </TableBody>
        </Table>
      </template>
      <template #empty="{ filtered }">
        <div class="empty-state">
          <GitBranch :size="28" />
          <h2>{{ filtered ? 'No matching worktrees' : state.overview ? 'No repositories yet'
            : state.errors.overview ? 'Worktrees unavailable' : 'Loading worktrees…' }}</h2>
          <p>{{ filtered ? 'Try changing the filters.' : 'Repositories appear once they have a preview or a harness worktree.' }}</p>
        </div>
      </template>
    </GroupedInventory>
  </div>
</template>

<style scoped>
.webui-v2 .worktree-inventory td a { max-width: 100%; white-space: normal; height: auto; }
.webui-v2 .worktree-inventory td[data-label="Previews"] a { padding-inline: 0; min-height: 36px; }
.secret-count {
  display: flex;
  align-items: center;
  gap: 5px;
  min-height: 40px;
  width: fit-content;
  font-weight: 600;
  color: var(--ink);
}
.secret-count svg { flex: none; }
.secret-count:hover { text-decoration: underline; }
@media (max-width: 900px) {
  .secret-count { margin-left: auto; min-height: 44px; }
}
@media (min-width: 901px) {
  .webui-v2 .worktree-inventory :deep(.actions button) { max-width: 100%; height: auto; min-height: 36px; white-space: normal; }
  .webui-v2 .worktree-inventory :deep(table) { table-layout: fixed; }
  .webui-v2 .worktree-inventory :deep(th:nth-child(1)) { width: 25%; }
  .webui-v2 .worktree-inventory :deep(th:nth-child(2)) { width: 14%; }
  .webui-v2 .worktree-inventory :deep(th:nth-child(3)) { width: 26%; }
  .webui-v2 .worktree-inventory :deep(th:nth-child(4)) { width: 18%; }
}
</style>
