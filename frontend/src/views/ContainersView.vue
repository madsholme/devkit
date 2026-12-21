<script setup lang="ts">
import { Container as ContainerIcon } from 'lucide-vue-next'
import RuntimeSecretCount from '../v2/RuntimeSecretCount.vue'
import GroupedInventory from '../v2/GroupedInventory.vue'
import { Table, TableHeader, TableHead, TableBody, TableRow, TableCell } from '@madsholme/ui/table'
import { filters, state } from '../dashboard'
import { short } from '../format'
import ContainerControls from '../components/ContainerControls.vue'
import StatusBadge from '../components/StatusBadge.vue'
import InventoryNotice from '../components/InventoryNotice.vue'
import { webuiV2 } from '../webui'
</script>
<template>
  <InventoryNotice :text="state.containers?.warnings?.join(' ')" />
  <div class="workspace-surface containers-inventory runtime-inventory" data-inventory>
    <GroupedInventory v-model="filters.containers" section="containers" :rows="state.containers?.containers">
      <template #default="{ rows, checkouts, path }">
        <Table
          ><TableHeader
            ><TableRow
              ><TableHead>Container</TableHead><TableHead>Status</TableHead
              ><TableHead>{{ webuiV2 ? 'Source' : 'Project' }}</TableHead><TableHead>Host → container ports</TableHead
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
              ><TableCell :data-label="webuiV2 ? 'Source' : 'Project'">
                <strong v-if="!webuiV2">{{ container.project || 'Unassigned' }}</strong>
                <strong v-else-if="checkouts.get(container.id)?.branch">{{ checkouts.get(container.id)?.branch }}</strong>
                <p class="note">
                  {{
                    container.preview ||
                    (container.registered
                      ? 'Registered existing stack'
                      : container.managed
                      ? 'Managed by devkit'
                      : 'Outside devkit')
                  }}
                </p>
                <RuntimeSecretCount v-if="path && state.session.signed_in"
                  :name="container.name" :project="path" :checkout="checkouts.get(container.id)" />
              </TableCell
              ><TableCell data-label="Host → container ports"
                ><code v-for="port in container.ports" :key="port" class="block">{{ port }}</code
                ><span v-if="!container.ports.length" class="muted">No published ports</span></TableCell
              ><TableCell><ContainerControls :container="container" /></TableCell></TableRow></TableBody
        ></Table>
      </template>
      <template #empty="{ filtered }">
        <div class="empty-state">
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
      </template>
    </GroupedInventory>
  </div>
  <p class="note below-note">
    Port mappings show configured bindings and may be inactive while a container is stopped.
  </p>
</template>

<style scoped>
.webui-v2 .containers-inventory :deep(table) { table-layout: fixed; }
.webui-v2 .containers-inventory :deep(th:nth-child(1)) { width: 24%; }
.webui-v2 .containers-inventory :deep(th:nth-child(2)) { width: 14%; }
.webui-v2 .containers-inventory :deep(th:nth-child(3)) { width: 18%; }
.webui-v2 .containers-inventory :deep(th:nth-child(4)) { width: 21%; }
.webui-v2 .containers-inventory :deep(td code) { white-space: normal; }
@media (max-width: 900px) {
  .webui-v2 .containers-inventory :deep(table) { table-layout: auto; }
}
</style>
