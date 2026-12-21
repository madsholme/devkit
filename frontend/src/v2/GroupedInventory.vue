<script setup lang="ts" generic="T extends InventoryRow">
import { computed, ref, watch } from 'vue'
import { ArrowUpRight, ChevronDown, FolderGit2, Layers } from 'lucide-vue-next'
import type { Checkout } from '../types'
import { state } from '../dashboard'
import { webuiV2 } from '../webui'
import { projectInventories } from '../projects'
import { projectLocation } from '../project-inventory'
import FilterSelect from '../components/FilterSelect.vue'
import InventoryToolbar from '../components/InventoryToolbar.vue'
import { inventoryGroups, matchesInventory, groupSummary, type InventoryRow, type InventorySection } from './inventory-groups'

const props = defineProps<{ section: InventorySection; rows?: T[] }>()
const query = defineModel<string>({ required: true })
const resource = computed(() => ({
  containers: 'container', vms: 'virtual machine', previews: 'preview', worktrees: 'worktree', history: 'event', secrets: 'checkout',
} as const)[props.section])
const title = computed(() => {
  if (props.section === 'vms') return 'VM'
  if (props.section === 'history') return 'History'
  if (props.section === 'secrets') return 'Secrets'
  return resource.value[0].toUpperCase() + resource.value.slice(1)
})
const projectSection = computed(() => props.section === 'previews' ? 'worktrees' :
  props.section === 'history' ? 'overview' : props.section)
const placeholder = computed(() => {
  if (props.section === 'secrets') return 'Search checkouts'
  if (props.section === 'history') return webuiV2 ? 'Search history' : 'Filter by preview, action or initiator…'
  if (webuiV2) return 'Search ' + resource.value + 's'
  if (props.section === 'previews') return 'Find a preview or branch…'
  return props.section === 'vms' ? 'Filter by VM or project…' : 'Find a container or image…'
})
const project = defineModel<string>('project', { default: '' })
const status = defineModel<string>('status', { default: '' })
const kind = defineModel<string>('kind', { default: '' })
const sharing = ref('')
const collapsed = ref(new Set<string>())
function toggle(key: string) {
  if (collapsed.value.has(key)) collapsed.value.delete(key)
  else collapsed.value.add(key)
}
const inventory = computed(() => {
  const rows = props.rows ?? []
  if (webuiV2) return inventoryGroups(rows, projectInventories.value, props.section,
    props.section === 'previews' ? state.overview?.repositories : undefined)
  return { groups: [{ key: '', label: '', path: '', rows }], checkouts: new Map<string, Checkout>() }
})
const projectOptions = computed(() => [
  { value: '', label: 'All projects' },
  ...inventory.value.groups.map(group => ({ value: group.key, label: group.label })),
])
watch(projectOptions, options => {
  if (props.rows && !options.some(option => option.value === project.value)) project.value = ''
})
const filters = computed(() => ({
  query: query.value, status: status.value, kind: kind.value, sharing: sharing.value,
}))
const groups = computed(() => inventory.value.groups
  .filter(group => !project.value || project.value === group.key)
  .map(group => {
    const rows = group.rows.filter(row => matchesInventory(
      row, group.label, 'id' in row ? inventory.value.checkouts.get(row.id)?.branch : undefined,
      filters.value
    ))
    const canOpen = props.section !== 'secrets' || group.rows.some(row => 'main' in row && row.main && row.git)
    return { ...group, rows, canOpen, summary: groupSummary(rows) }
  })
  .filter(group => !webuiV2 || group.rows.length)
)
const shown = computed(() => groups.value.reduce((sum, group) => sum + group.rows.length, 0))
const filtered = computed(() => Boolean(project.value || Object.values(filters.value).some(Boolean)))
watch([filters, project], () => collapsed.value.clear())
function resetFilters() {
  query.value = ''
  kind.value = ''
  sharing.value = ''
  project.value = ''
  status.value = ''
}
</script>

<template>
  <InventoryToolbar v-if="webuiV2 || section !== 'worktrees'"
    v-model="query"
    :resource="resource"
    :placeholder="placeholder"
    :shown="shown"
    :total="rows?.length"
    :filtered="filtered"
    @reset="resetFilters"
  >
    <FilterSelect v-if="webuiV2" v-model="project"
      :label="title + ' project'" :options="projectOptions" />
    <FilterSelect v-if="section === 'previews'" v-model="kind" label="Preview mode"
      :options="[
        { value: '', label: 'All modes' },
        { value: 'live', label: 'Live' },
        { value: 'review', label: 'Review' },
      ]"
    />
    <FilterSelect v-if="section === 'history'" v-model="status" label="Outcome"
      :options="[
        { value: '', label: 'All outcomes' },
        { value: 'failed', label: 'Failures only' },
        { value: 'done', label: 'Successful only' },
      ]"
    />
    <FilterSelect v-else-if="section === 'secrets'" v-model="status" label="Checkout type"
      :options="[
        { value: '', label: 'All checkouts' },
        { value: 'main', label: 'Main checkouts' },
        { value: 'linked', label: 'Linked worktrees' },
      ]"
    />
    <FilterSelect v-else-if="section === 'worktrees'" v-model="status" label="Worktree status"
      :options="[
        { value: '', label: 'Any status' },
        { value: 'changed', label: 'With changes' },
        { value: 'clean', label: 'Clean' },
        { value: 'unavailable', label: 'Unavailable' },
      ]"
    />
    <FilterSelect v-else-if="webuiV2 || section !== 'vms'" v-model="status" :label="title + ' status'"
      :options="[
        { value: '', label: 'Any status' },
        { value: 'up', label: 'Running' },
        { value: 'down', label: 'Not running' },
      ]"
    />
    <FilterSelect v-if="section === 'containers'" v-model="kind" label="Container ownership"
      :options="[
        { value: '', label: 'All containers' },
        { value: 'managed', label: 'Managed' },
        { value: 'registered', label: 'Registered' },
        { value: 'outside', label: 'Outside devkit' },
      ]"
    />
    <FilterSelect v-else-if="section === 'vms' && webuiV2" v-model="kind" label="VM display"
      :options="[
        { value: '', label: 'All displays' },
        { value: 'spice', label: 'SPICE' },
        { value: 'vnc', label: 'VNC' },
        { value: 'headless', label: 'Headless' },
        { value: 'unknown', label: 'Unknown' },
      ]"
    />
    <FilterSelect v-else-if="section === 'previews'" v-model="sharing" label="Preview sharing"
      :options="[
        { value: '', label: 'Any sharing' },
        { value: 'shared', label: 'Public share' },
        { value: 'private', label: 'No share' },
      ]"
    />
    <FilterSelect v-else-if="section === 'worktrees' || section === 'secrets'" v-model="kind"
      :label="section === 'secrets' ? 'Checkout previews' : 'Worktree previews'"
      :options="[
        { value: '', label: section === 'secrets' ? 'Any previews' : 'All worktrees' },
        { value: 'with', label: 'With previews' },
        { value: 'without', label: 'No previews' },
      ]"
    />
    <FilterSelect v-else-if="section === 'history' && webuiV2" v-model="kind" label="Initiated by"
      :options="[
        { value: '', label: 'All initiators' },
        { value: 'cli', label: 'CLI' },
        { value: 'dashboard', label: 'Dashboard' },
        { value: 'auto', label: 'Automatic' },
        { value: 'other', label: 'Other' },
      ]"
    />
  </InventoryToolbar>
  <slot name="notice" />
  <section v-for="group in groups" :key="group.key" :aria-label="group.label || undefined"
    :class="{ 'inventory-group': webuiV2 }">
    <header v-if="webuiV2">
      <h2>
        <button :aria-expanded="!collapsed.has(group.key)" @click="toggle(group.key)">
          <ChevronDown :size="16" />
          <component :is="group.path ? FolderGit2 : Layers" :size="18" />
          <strong>{{ group.label }}</strong>
          <span><slot name="summary" :path="group.path" :summary="group.summary">{{ group.summary }}</slot></span>
        </button>
      </h2>
      <RouterLink v-if="group.path && group.canOpen" :to="projectLocation(group.path, projectSection)"
        :aria-label="section === 'secrets' ? 'Secrets for ' + group.label : 'Open ' + group.label + ' ' + (section === 'history' ? 'overview' : resource + 's')" :title="group.path">
        <span>{{ section === 'secrets' ? 'Project secrets' : 'Open project' }}</span><ArrowUpRight :size="17" />
      </RouterLink>
    </header>
    <slot v-if="!collapsed.has(group.key)" :rows="group.rows" :checkouts="inventory.checkouts" :path="group.path" />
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
.inventory-group button span { font-size: 13px; font-weight: 500; color: var(--muted-foreground); text-align: left; }
.inventory-group a { color: var(--ink); font-size: 13px; font-weight: 600; min-height: 44px; gap: 4px; }
.inventory-group a:hover { text-decoration: underline; }
.webui-v2 .inventory-toolbar :deep(.filter-select) { max-width: 14rem; }
@media (min-width: 768px) and (max-width: 1360px) {
  .inventory-group :deep(:is(th,td)) { padding-inline: 10px; }
  .inventory-group :deep(.actions) { gap: 3px; }
  .inventory-group :deep(.actions button) { padding-inline: 8px; }
}
@media (max-width: 900px) {
  .webui-v2 .inventory-toolbar :deep(.filter-select) { max-width: none; }
  .webui-v2 .inventory-toolbar :deep(.inventory-results),
  .webui-v2 .inventory-toolbar:not(:has(#preview-search)) :deep(.filter-select:first-of-type) { grid-column: 1 / -1; }
}
@media (max-width: 600px) {
  .inventory-group header { padding: 0 8px 0 12px; }
  .inventory-group button { display: grid; grid-template-columns: auto 1fr; gap: 1px 8px; }
  .inventory-group button svg:first-child { grid-row: span 2; }
  .inventory-group button svg:nth-child(2), .inventory-group a span { display: none; }
  .inventory-group a { width: 44px; justify-content: center; }
}
</style>
