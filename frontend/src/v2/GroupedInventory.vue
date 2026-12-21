<script setup lang="ts" generic="T extends Container | VM">
import { computed, ref, watch } from 'vue'
import { ArrowUpRight, ChevronDown, FolderGit2, Layers } from 'lucide-vue-next'
import type { Container, VM } from '../types'
import { up, wordsMatch } from '../format'
import { webuiV2 } from '../webui'
import { projectInventories } from '../projects'
import { projectLocation } from '../project-inventory'
import FilterSelect from '../components/FilterSelect.vue'
import InventoryToolbar from '../components/InventoryToolbar.vue'
import { inventoryGroups } from './inventory-groups'

const props = defineProps<{ section: 'containers' | 'vms'; rows?: T[] }>()
const query = defineModel<string>({ required: true })
const isVM = computed(() => props.section === 'vms')
const project = ref('')
const status = ref('')
const kind = ref('')
const collapsed = ref(new Set<string>())
function toggle(key: string) {
  if (collapsed.value.has(key)) collapsed.value.delete(key)
  else collapsed.value.add(key)
}
const inventory = computed(() => {
  const rows = props.rows ?? []
  if (webuiV2) return inventoryGroups(rows, projectInventories.value, props.section)
  return { groups: [{ key: '', label: '', path: '', rows }], branches: new Map<string, string>() }
})
const projectOptions = computed(() => [
  { value: '', label: 'All projects' },
  ...inventory.value.groups.map(group => ({ value: group.key, label: group.label })),
])
watch(projectOptions, options => {
  if (props.rows && !options.some(option => option.value === project.value)) project.value = ''
})
function running(row: T) {
  return 'state' in row ? row.state === 'running' : up(row.status)
}
function matches(row: T, label: string) {
  if (status.value && running(row) !== (status.value === 'up')) return false
  const fields = [row.name, label, inventory.value.branches.get(row.id)]
  if ('state' in row) {
    return (!kind.value || row.display.split('+').includes(kind.value)) &&
      wordsMatch(query.value, [...fields, row.project || 'Other VMs', row.source, row.display, row.state])
  }
  return (!kind.value || kind.value === (row.registered ? 'registered' : row.managed ? 'managed' : 'outside')) &&
    wordsMatch(query.value, [...fields, row.project, row.preview, row.image, row.id, row.status])
}
const groups = computed(() => inventory.value.groups
  .filter(group => !project.value || project.value === group.key)
  .map(group => {
    const rows = group.rows.filter(row => matches(row, group.label))
    return { ...group, rows, running: rows.filter(running).length }
  })
  .filter(group => !webuiV2 || group.rows.length)
)
const shown = computed(() => groups.value.reduce((sum, group) => sum + group.rows.length, 0))
const filtered = computed(() => Boolean(query.value || kind.value || status.value || project.value))
watch([query, kind, status, project], () => collapsed.value.clear())
function resetFilters() {
  query.value = ''
  kind.value = ''
  project.value = ''
  status.value = ''
}
</script>

<template>
  <InventoryToolbar
    v-model="query"
    :resource="isVM ? 'virtual machine' : 'container'"
    :placeholder="isVM
      ? webuiV2 ? 'Search virtual machines' : 'Filter by VM or project…'
      : webuiV2 ? 'Search containers' : 'Find a container or image…'"
    :shown="shown"
    :total="rows?.length"
    :filtered="filtered"
    @reset="resetFilters"
  >
    <FilterSelect v-if="webuiV2" v-model="project"
      :label="isVM ? 'VM project' : 'Container project'" :options="projectOptions" />
    <FilterSelect v-if="webuiV2 || !isVM" v-model="status"
      :label="isVM ? 'VM status' : 'Container status'"
      :options="[
        { value: '', label: 'Any status' },
        { value: 'up', label: 'Running' },
        { value: 'down', label: 'Not running' },
      ]"
    />
    <FilterSelect v-if="!isVM" v-model="kind" label="Container ownership"
      :options="[
        { value: '', label: 'All containers' },
        { value: 'managed', label: 'Managed' },
        { value: 'registered', label: 'Registered' },
        { value: 'outside', label: 'Outside devkit' },
      ]"
    />
    <FilterSelect v-else-if="webuiV2" v-model="kind" label="VM display"
      :options="[
        { value: '', label: 'All displays' },
        { value: 'spice', label: 'SPICE' },
        { value: 'vnc', label: 'VNC' },
        { value: 'headless', label: 'Headless' },
        { value: 'unknown', label: 'Unknown' },
      ]"
    />
  </InventoryToolbar>
  <section v-for="group in groups" :key="group.key" :aria-label="group.label || undefined"
    :class="{ 'inventory-group': webuiV2 }">
    <header v-if="webuiV2">
      <h2>
        <button :aria-expanded="!collapsed.has(group.key)" @click="toggle(group.key)">
          <ChevronDown :size="16" />
          <component :is="group.path ? FolderGit2 : Layers" :size="18" />
          <strong>{{ group.label }}</strong>
          <span>{{ group.running }} of {{ group.rows.length }} running</span>
        </button>
      </h2>
      <RouterLink v-if="group.path" :to="projectLocation(group.path, section)"
        :aria-label="'Open ' + group.label + (isVM ? ' virtual machines' : ' containers')" :title="group.path">
        <span>Open project</span><ArrowUpRight :size="17" />
      </RouterLink>
    </header>
    <slot v-if="!collapsed.has(group.key)" :rows="group.rows" :branches="inventory.branches" />
  </section>
  <slot v-if="!shown" name="empty" :filtered="filtered" />
</template>

<style scoped>
.inventory-group + .inventory-group { border-top: var(--panel); }
.inventory-group header, .inventory-group button, .inventory-group a {
  display: flex;
  align-items: center;
  gap: 10px;
}
.inventory-group header { background: var(--tint); padding: 0 16px; }
.inventory-group h2 { flex: 1; min-width: 0; }
.inventory-group button { width: 100%; min-height: 54px; text-align: left; padding-block: 8px; }
.inventory-group header strong { overflow-wrap: anywhere; font-size: 16px; }
.inventory-group svg { color: var(--ink); flex: none; }
.inventory-group button[aria-expanded=false] svg:first-child { transform: rotate(-90deg); }
.inventory-group button span { font-size: 13px; font-weight: 500; color: var(--muted-foreground); white-space: nowrap; }
.inventory-group a { color: var(--ink); font-size: 13px; font-weight: 600; min-height: 44px; gap: 4px; }
.inventory-group a:hover { text-decoration: underline; }
.webui-v2 .inventory-toolbar :deep(.filter-select) { max-width: 14rem; }
@media (min-width: 901px) and (max-width: 1360px) {
  .inventory-group :deep(:is(th,td)) { padding-inline: 10px; }
  .inventory-group :deep(.actions) { gap: 3px; }
  .inventory-group :deep(.actions button) { padding-inline: 8px; }
}
@media (max-width: 900px) {
  .webui-v2 .inventory-toolbar :deep(.filter-select) { max-width: none; }
  .webui-v2 .inventory-toolbar :deep(.filter-select:first-of-type) { grid-column: 1 / -1; }
}
@media (max-width: 600px) {
  .inventory-group header { padding: 0 8px 0 12px; }
  .inventory-group button { display: grid; grid-template-columns: auto 1fr; gap: 1px 8px; }
  .inventory-group button svg:first-child { grid-row: span 2; }
  .inventory-group button svg:nth-child(2), .inventory-group a span { display: none; }
  .inventory-group a { width: 44px; justify-content: center; }
}
</style>
