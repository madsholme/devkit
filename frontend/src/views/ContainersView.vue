<script setup lang="ts">
import { computed, ref } from 'vue'
import { Container as ContainerIcon } from 'lucide-vue-next'
import InventoryToolbar from '../components/InventoryToolbar.vue'
import { Table, TableHeader, TableHead, TableBody, TableRow, TableCell } from '@madsholme/ui/table'
import { filters, state } from '../dashboard'
import { short, up, wordsMatch } from '../format'
import ContainerControls from '../components/ContainerControls.vue'
import StatusBadge from '../components/StatusBadge.vue'
import FilterSelect from '../components/FilterSelect.vue'
import InventoryNotice from '../components/InventoryNotice.vue'
const ownership = ref('')
const rows = computed(() =>
  (state.containers?.containers || []).filter(
    (c) =>
      (!ownership.value || ownership.value === (c.registered ? 'registered' : c.managed ? 'managed' : 'outside')) &&
      wordsMatch(filters.containers, [c.name, c.project, c.preview, c.image, c.id, c.status]) &&
      (!filters.containerStatus || up(c.status) === (filters.containerStatus === 'up'))
  )
)
const filtered = computed(() => Boolean(filters.containers || ownership.value || filters.containerStatus))
function resetFilters() {
  filters.containers = ''
  ownership.value = ''
  filters.containerStatus = ''
}
</script>
<template>
  <InventoryNotice :text="state.containers?.warnings?.join(' ')" />
  <div class="workspace-surface containers-inventory" data-inventory>
    <InventoryToolbar
      v-model="filters.containers"
      resource="container"
      placeholder="Find a container or image…"
      :shown="rows.length"
      :total="state.containers?.containers.length"
      :filtered="filtered"
      @reset="resetFilters"
    >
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
    <Table
      ><TableHeader
        ><TableRow
          ><TableHead>Container</TableHead><TableHead>Status</TableHead
          ><TableHead>Project</TableHead><TableHead>Host → container ports</TableHead
          ><TableHead class="text-right">Actions</TableHead></TableRow
        ></TableHeader
      ><TableBody
        ><TableRow v-for="container in rows" :key="container.id"
          ><TableCell
            ><div class="resource-identity">
              <ContainerIcon :size="16" /><strong>{{ container.name }}</strong>
            </div>
            <p class="path table-path">{{ container.image }}</p></TableCell
          ><TableCell
            ><StatusBadge :status="container.status" />
            <p class="path" :title="container.id">{{ short(container.id) }}</p></TableCell
          ><TableCell data-label="Project"
            ><strong>{{ container.project || 'Unassigned' }}</strong>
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
    <div v-if="!rows.length" class="empty-state">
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
