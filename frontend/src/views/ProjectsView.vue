<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { List, LayoutGrid, Filter, FolderGit2, GitBranch, ArrowUpRight } from 'lucide-vue-next'
import InventoryToolbar from '../components/InventoryToolbar.vue'
import { Badge } from '@madsholme/ui/badge'
import { Table, TableHeader, TableHead, TableBody, TableRow, TableCell } from '@madsholme/ui/table'
import { state, filters } from '../dashboard'
import { home, store, wordsMatch, up, commitSubject } from '../format'
import { projectInventories } from '../projects'
import { projectLocation } from '../project-inventory'
import InventoryNotice from '../components/InventoryNotice.vue'
import FilterSelect from '../components/FilterSelect.vue'
import { webuiV2 } from '../webui'
import ProjectRows from '../v2/ProjectRows.vue'
const grid = ref(store.get('v2.grid') === 'true')
watch(grid, value => store.set('v2.grid', String(value)))
const projectFilter = ref('')
const projects = computed(() =>
  projectInventories.value.filter((item) =>
    (projectFilter.value !== 'changes' || item.checkouts.some(tree => tree.changes)) &&
    (projectFilter.value !== 'linked' || item.project.worktrees.length > 0) &&
    wordsMatch(filters.projects, [
      item.project.name,
      item.project.path,
      ...item.checkouts.flatMap((tree) => [tree.path, tree.branch, tree.project]),
      ...item.containers.map((row) => row.container.name),
      ...item.vms.map((row) => row.vm.name),
    ])
  )
)
const filtered = computed(() => Boolean(filters.projects || projectFilter.value))
function resetFilters() {
  filters.projects = ''
  projectFilter.value = ''
}
</script>
<template>
  <InventoryNotice
    :error="Boolean(state.errors.containers || state.errors.vms)"
    :text="
      [
        ...(state.projects?.warnings || []),
        ...(state.vms?.warnings || []),
        ...(state.containers?.warnings || []),
        state.errors.vms,
        state.errors.containers,
      ]
        .filter(Boolean)
        .join(' ')
    "
  />
  <div :class="webuiV2 ? 'v2-directory' : 'workspace-surface project-directory'" data-inventory>
    <InventoryToolbar
      v-model="filters.projects"
      resource="project"
      :placeholder="webuiV2 ? 'Search projects or branches' : 'Find a project or branch…'"
      :shown="projects.length"
      :total="state.projects?.projects.length"
      :filtered="filtered"
      @reset="resetFilters"
    >
      <FilterSelect
        v-model="projectFilter"
        label="Project filter"
        :options="[
          { value: '', label: 'All projects' },
          { value: 'changes', label: 'With changes' },
          { value: 'linked', label: 'Linked worktrees' },
        ]"
      ><Filter v-if="webuiV2" :size="16" /></FilterSelect>
      <div v-if="webuiV2" class="v2-view" role="group" aria-label="Project layout">
        <button aria-label="List view" :aria-pressed="!grid" @click="grid = false"><List /></button>
        <button aria-label="Grid view" :aria-pressed="grid" @click="grid = true"><LayoutGrid /></button>
      </div>
    </InventoryToolbar>
    <p v-if="!webuiV2 || (state.projects && !state.projects.directory)" class="directory-note">
      {{
        state.projects?.directory
          ? `Projects in ${home(state.projects.directory)}`
          : 'Set projects_dir in the host configuration to discover project folders.'
      }}
    </p>
    <ProjectRows v-if="webuiV2 && projects.length" :projects="projects" :grid="grid" />
    <Table v-else-if="projects.length">
      <TableHeader
        ><TableRow
          ><TableHead>Project</TableHead><TableHead>Main checkout</TableHead
          ><TableHead>Worktrees</TableHead><TableHead>Containers</TableHead
          ><TableHead>Virtual machines</TableHead
          ><TableHead><span class="sr-only">Open project</span></TableHead></TableRow
        ></TableHeader
      >
      <TableBody
        ><TableRow v-for="item in projects" :key="item.project.path" class="project-directory-row">
          <TableCell
            ><RouterLink
              :to="projectLocation(item.project.path)"
              class="project-link resource-identity"
              ><FolderGit2 :size="20" /><strong>{{ item.project.name }}</strong></RouterLink
            >
            <p class="path table-path">{{ home(item.project.path) }}</p>
            <p v-if="item.project.main.note" class="note">
              {{ item.project.main.note }}
            </p></TableCell
          >
          <TableCell
            ><div class="resource-identity">
              <GitBranch :size="15" /><span>{{
                item.project.main.branch ||
                (item.project.main.git ? 'Detached HEAD' : 'No Git repository')
              }}</span>
            </div>
            <p class="note">{{ commitSubject(item.project.main) }}</p>
            <Badge v-if="item.project.main.changes" variant="warning"
              >{{ item.project.main.changes }} local changes</Badge
            ></TableCell
          >
          <TableCell
            ><RouterLink
              :to="projectLocation(item.project.path, 'worktrees')"
              class="inventory-count-link"
              >{{ item.checkouts.length }}
              <span>{{ item.checkouts.length === 1 ? 'checkout' : 'checkouts' }}</span></RouterLink
            >
            <p class="note">
              {{ item.project.worktrees.length ? `Main + ${item.project.worktrees.length} linked` : 'Main only' }}
            </p>
            <p v-if="item.project.worktrees.some(tree => tree.changes)" class="note text-warning">
              Linked changes
            </p></TableCell
          >
          <TableCell
            ><RouterLink
              :to="projectLocation(item.project.path, 'containers')"
              class="inventory-count-link"
              >{{ item.containers.length }} <span>containers</span></RouterLink
            >
            <p v-if="item.containers.length" class="note">
              {{ item.containers.filter((c) => up(c.container.status)).length }} running
            </p></TableCell
          >
          <TableCell
            ><RouterLink
              :to="projectLocation(item.project.path, 'vms')"
              class="inventory-count-link"
              >{{ item.vms.length }} <span>VMs</span></RouterLink
            >
            <p v-if="item.vms.length" class="note">
              {{ item.vms.filter((v) => up(v.vm.state)).length }} running
            </p></TableCell
          >
          <TableCell
            ><RouterLink
              :to="projectLocation(item.project.path)"
              :aria-label="`Open ${item.project.name}`"
              class="directory-open"
              ><ArrowUpRight :size="18" /></RouterLink
          ></TableCell> </TableRow
      ></TableBody>
    </Table>
    <div v-else class="empty-state">
      <FolderGit2 :size="28" />
      <h2>
        {{
          state.projects
            ? filtered
              ? 'No matching projects'
              : 'No projects discovered'
            : state.errors.projects
            ? 'Project discovery unavailable'
            : 'Loading projects…'
        }}
      </h2>
      <p v-if="state.projects">
        {{
          filtered
            ? 'Try another search or clear the filters.'
            : 'Configure projects_dir on the host, then refresh.'
        }}
      </p>
    </div>
  </div>
  <p v-if="!webuiV2" class="note below-note">
    Open a project to explore its worktrees and runtimes. Resources without a unique project mapping
    remain in the global inventories.
  </p>
</template>
