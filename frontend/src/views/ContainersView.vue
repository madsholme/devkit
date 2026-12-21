<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { ArrowUpRight, ChevronDown, Container as ContainerIcon, FolderGit2, Layers } from 'lucide-vue-next'
import InventoryToolbar from '../components/InventoryToolbar.vue'
import { Table, TableHeader, TableHead, TableBody, TableRow, TableCell } from '@madsholme/ui/table'
import { filters, state } from '../dashboard'
import { short, up, wordsMatch } from '../format'
import ContainerControls from '../components/ContainerControls.vue'
import StatusBadge from '../components/StatusBadge.vue'
import FilterSelect from '../components/FilterSelect.vue'
import InventoryNotice from '../components/InventoryNotice.vue'
import { webuiV2 } from '../webui'
import { projectInventories } from '../projects'
import { projectLocation } from '../project-inventory'
import { containerGroups } from '../v2/container-groups'

const ownership = ref('')
const project = ref('')
const collapsed = ref(new Set<string>())
function toggle(key: string) {
  if (collapsed.value.has(key)) collapsed.value.delete(key)
  else collapsed.value.add(key)
}
const inventory = computed(() => {
  const containers = state.containers?.containers ?? []
  if (webuiV2) return containerGroups(containers, projectInventories.value)
  return { groups: [{ key: '', label: '', path: '', containers }], branches: new Map<string, string>() }
})
const projectOptions = computed(() => [
  { value: '', label: 'All projects' },
  ...inventory.value.groups.map(group => ({ value: group.key, label: group.label })),
])
watch(projectOptions, options => {
  if (state.containers && !options.some(option => option.value === project.value)) project.value = ''
})
const groups = computed(() => inventory.value.groups
  .filter(group => !project.value || project.value === group.key)
  .map(group => {
    const containers = group.containers.filter(c =>
      (!ownership.value || ownership.value === (c.registered ? 'registered' : c.managed ? 'managed' : 'outside')) &&
      wordsMatch(filters.containers, [c.name, c.project, c.preview, c.image, c.id, c.status,
        group.label, inventory.value.branches.get(c.id)]) &&
      (!filters.containerStatus || up(c.status) === (filters.containerStatus === 'up'))
    )
    return { ...group, containers, running: containers.filter(c => up(c.status)).length }
  })
  .filter(group => !webuiV2 || group.containers.length)
)
const shown = computed(() => groups.value.reduce((sum, group) => sum + group.containers.length, 0))
const filtered = computed(() => Boolean(filters.containers || ownership.value || filters.containerStatus || project.value))
watch([() => filters.containers, ownership, () => filters.containerStatus, project], () => collapsed.value.clear())
function resetFilters() {
  filters.containers = ''
  ownership.value = ''
  project.value = ''
  filters.containerStatus = ''
}
</script>
<template>
  <InventoryNotice :text="state.containers?.warnings?.join(' ')" />
  <div class="workspace-surface containers-inventory" data-inventory>
    <InventoryToolbar
      v-model="filters.containers"
      resource="container"
      :placeholder="webuiV2 ? 'Search containers' : 'Find a container or image…'"
      :shown="shown"
      :total="state.containers?.containers.length"
      :filtered="filtered"
      @reset="resetFilters"
    >
      <FilterSelect v-if="webuiV2" v-model="project" label="Container project" :options="projectOptions" />
      <FilterSelect
        v-model="filters.containerStatus"
        label="Container status"
        :options="[
          { value: '', label: 'Any status' },
          { value: 'up', label: 'Running' },
          { value: 'down', label: 'Not running' },
        ]"
      />
      <FilterSelect
        v-model="ownership"
        label="Container ownership"
        :options="[
          { value: '', label: 'All containers' },
          { value: 'managed', label: 'Managed' },
          { value: 'registered', label: 'Registered' },
          { value: 'outside', label: 'Outside devkit' },
        ]"
      />
    </InventoryToolbar>
    <section v-for="group in groups" :key="group.key" :aria-label="group.label || undefined"
      :class="{ 'container-group': webuiV2 }">
      <header v-if="webuiV2">
        <h2>
          <button :aria-expanded="!collapsed.has(group.key)" @click="toggle(group.key)">
            <ChevronDown :size="16" />
            <component :is="group.path ? FolderGit2 : Layers" :size="18" />
            <strong>{{ group.label }}</strong>
            <span>{{ group.running }} of {{ group.containers.length }} running</span>
          </button>
        </h2>
        <RouterLink v-if="group.path" :to="projectLocation(group.path, 'containers')"
          :aria-label="'Open ' + group.label + ' containers'" :title="group.path">
          <span>Open project</span><ArrowUpRight :size="17" />
        </RouterLink>
      </header>
      <Table v-if="!collapsed.has(group.key)"
        ><TableHeader
          ><TableRow
            ><TableHead>Container</TableHead><TableHead>Status</TableHead
            ><TableHead>{{ webuiV2 ? 'Source' : 'Project' }}</TableHead><TableHead>Host → container ports</TableHead
            ><TableHead class="text-right">Actions</TableHead></TableRow
          ></TableHeader
        ><TableBody
          ><TableRow v-for="container in group.containers" :key="container.id"
            ><TableCell
              ><div class="resource-identity">
                <ContainerIcon :size="16" /><strong>{{ container.name }}</strong>
              </div>
              <p class="path table-path">{{ container.image }}</p></TableCell
            ><TableCell
              ><StatusBadge :status="container.status" />
              <p class="path" :title="container.id">{{ short(container.id) }}</p></TableCell
            ><TableCell :data-label="webuiV2 ? 'Source' : 'Project'">
              <strong v-if="!webuiV2">{{ container.project || 'Unassigned' }}</strong>
              <strong v-else-if="inventory.branches.has(container.id)">{{ inventory.branches.get(container.id) }}</strong>
              <p class="note">
                {{
                  container.preview ||
                  (container.registered
                    ? 'Registered existing stack'
                    : container.managed
                    ? 'Managed by devkit'
                    : 'Outside devkit')
                }}
              </p></TableCell
            ><TableCell data-label="Host → container ports"
              ><code v-for="port in container.ports" :key="port" class="block">{{ port }}</code
              ><span v-if="!container.ports.length" class="muted">No published ports</span></TableCell
            ><TableCell><ContainerControls :container="container" /></TableCell></TableRow></TableBody
      ></Table>
    </section>
    <div v-if="!shown" class="empty-state">
      <ContainerIcon :size="28" />
      <h2>
        {{
          state.containers
            ? 'No containers found'
            : state.errors.containers
            ? 'Container inventory unavailable'
            : 'Loading containers…'
        }}
      </h2>
      <p v-if="state.containers">
        {{
          filtered
            ? 'Try changing the filters.'
            : 'Launch a configured project from Projects to create a preview.'
        }}
      </p>
    </div>
  </div>
  <p class="note below-note">
    Port mappings show configured bindings and may be inactive while a container is stopped.
  </p>
</template>

<style scoped>
.container-group + .container-group { border-top: var(--panel); }
.container-group header, .container-group button, .container-group a {
  display: flex;
  align-items: center;
  gap: 10px;
}
.container-group header { background: var(--tint); padding: 0 16px; }
.container-group h2 { flex: 1; min-width: 0; }
.container-group button { width: 100%; min-height: 54px; text-align: left; padding-block: 8px; }
.container-group header strong { overflow-wrap: anywhere; font-size: 16px; }
.container-group svg { color: var(--ink); flex: none; }
.container-group button[aria-expanded=false] svg:first-child { transform: rotate(-90deg); }
.container-group button span { font-size: 13px; font-weight: 500; color: var(--muted-foreground); white-space: nowrap; }
.container-group a { color: var(--ink); font-size: 13px; font-weight: 600; min-height: 44px; gap: 4px; }
.container-group a:hover { text-decoration: underline; }
.container-group :deep(table) { table-layout: fixed; }
.container-group :deep(th:nth-child(1)) { width: 24%; }
.container-group :deep(th:nth-child(2)) { width: 14%; }
.container-group :deep(th:nth-child(3)) { width: 18%; }
.container-group :deep(th:nth-child(4)) { width: 21%; }
.container-group :deep(td code) { white-space: normal; }
.webui-v2 .containers-inventory :deep(.filter-select) { max-width: 14rem; }
@media (min-width: 901px) and (max-width: 1360px) {
  .container-group :deep(:is(th,td)) { padding-inline: 10px; }
  .container-group :deep(.actions) { gap: 3px; }
  .container-group :deep(.actions button) { padding-inline: 8px; }
}
@media (max-width: 900px) {
  .webui-v2 .containers-inventory :deep(.filter-select) { max-width: none; }
  .webui-v2 .containers-inventory :deep([aria-label="Container project"]) { grid-column: 1 / -1; }
  .container-group :deep(table) { table-layout: auto; }
}
@media (max-width: 600px) {
  .container-group header { padding: 0 8px 0 12px; }
  .container-group button { display: grid; grid-template-columns: auto 1fr; gap: 1px 8px; }
  .container-group button svg:first-child { grid-row: span 2; }
  .container-group button svg:nth-child(2), .container-group a span { display: none; }
  .container-group a { width: 44px; justify-content: center; }
}
</style>
