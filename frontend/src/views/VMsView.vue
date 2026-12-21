<script setup lang="ts">
import { computed } from 'vue'
import { Monitor, Terminal } from 'lucide-vue-next'
import { Table, TableHeader, TableHead, TableBody, TableRow, TableCell } from '@madsholme/ui/table'
import { filters, state } from '../dashboard'
import { bytes } from '../format'
import { webuiV2 } from '../webui'
import RuntimeSecretCount from '../v2/RuntimeSecretCount.vue'
import GroupedInventory from '../v2/GroupedInventory.vue'
import StatusBadge from '../components/StatusBadge.vue'
import VMControls from '../components/VMControls.vue'
import VMConnections from '../components/VMConnections.vue'
import InventoryNotice from '../components/InventoryNotice.vue'

const machines = computed(() => state.vms?.vms.slice().sort((a, b) => {
  if (webuiV2 || a.project === b.project) return a.name.localeCompare(b.name)
  return !a.project ? 1 : !b.project ? -1 : a.project.localeCompare(b.project)
}))
function displayName(display: string) {
  return display === 'headless' ? 'Headless' : display === 'unknown' ? 'Display unknown' : display.toUpperCase()
}
</script>

<template>
  <InventoryNotice :text="state.vms?.warnings.join(' ')" />
  <div class="workspace-surface vm-inventory" :class="{ 'runtime-inventory': webuiV2 }" data-inventory>
    <GroupedInventory v-model="filters.vms" section="vms" :rows="machines">
      <template #default="{ rows, checkouts, path }">
        <Table>
          <TableHeader>
            <TableRow>
              <TableHead>Virtual machine</TableHead>
              <TableHead v-if="webuiV2">Status</TableHead>
              <TableHead>{{ webuiV2 ? 'Resources' : 'Allocated resources' }}</TableHead>
              <TableHead>Graphics / GPU</TableHead>
              <TableHead>Host usage</TableHead>
              <TableHead :class="{ 'text-right': webuiV2 }">{{ webuiV2 ? 'Actions' : 'Controls' }}</TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            <template v-for="(vm, index) in rows" :key="vm.id">
              <TableRow v-if="!webuiV2 && (index === 0 || rows[index - 1]?.project !== vm.project)" class="group-row">
                <TableCell colspan="5">{{ vm.project || 'Other VMs' }}</TableCell>
              </TableRow>
              <TableRow>
                <TableCell>
                  <div class="resource-identity">
                    <component :is="vm.display === 'headless' ? Terminal : Monitor" :size="webuiV2 ? 16 : 18" />
                    <strong>{{ vm.name }}</strong>
                  </div>
                  <p v-if="checkouts.get(vm.id)?.branch" class="path">{{ checkouts.get(vm.id)?.branch }}</p>
                  <p v-else-if="webuiV2 && vm.worktree_note" class="note">{{ vm.worktree_note }}</p>
                  <div v-if="!webuiV2" class="metadata">
                    <StatusBadge :status="vm.state" /><span>{{ displayName(vm.display) }}</span>
                  </div>
                  <p class="note">
                    {{ vm.source === 'qemu' ? 'Standalone QEMU' : vm.source }}{{ vm.pid ? ' · PID ' + vm.pid : '' }}
                  </p>
                  <RuntimeSecretCount v-if="path && state.session.signed_in && !vm.worktree_note"
                    :name="vm.name" :project="path" :checkout="checkouts.get(vm.id)" />
                </TableCell>
                <TableCell v-if="webuiV2">
                  <StatusBadge :status="vm.state" />
                  <p class="path">{{ displayName(vm.display) }}</p>
                </TableCell>
                <TableCell data-label="Resources">
                  {{ vm.vcpus || 'Unknown' }} vCPUs · {{ vm.memory_bytes ? bytes(vm.memory_bytes) : 'Unavailable' }} RAM
                  <p class="note">Disk: {{ vm.disk_bytes ? bytes(vm.disk_bytes) : 'Unavailable' }}</p>
                </TableCell>
                <TableCell data-label="Graphics / GPU">{{ vm.graphics.join(', ') || 'Not reported' }}</TableCell>
                <TableCell data-label="Host usage">
                  {{ vm.cpu_percent == null
                    ? vm.cpu_status === 'unavailable' ? 'CPU unavailable' : 'Awaiting CPU sample'
                    : vm.cpu_percent.toFixed(1) + '% CPU' }}
                  <p class="note">{{ vm.rss_bytes ? bytes(vm.rss_bytes) : 'Unavailable' }} resident</p>
                </TableCell>
                <TableCell><VMControls :vm="vm" /></TableCell>
              </TableRow>
              <TableRow v-if="vm.connections.some(c => c.command || c.direct?.length) ||
                vm.control_note || vm.project_note || vm.connection_note"
                class="detail-row">
                <TableCell :colspan="webuiV2 ? 6 : 5">
                  <VMConnections :vm="vm" />
                  <p v-for="note in [vm.control_note, vm.project_note, vm.connection_note].filter(Boolean)"
                    :key="note" class="note">{{ note }}</p>
                </TableCell>
              </TableRow>
            </template>
          </TableBody>
        </Table>
      </template>
      <template #empty="{ filtered }">
        <div class="empty-state">
          <Monitor :size="28" />
          <h2>{{ state.vms ? 'No virtual machines found'
            : state.errors.vms ? 'VM inventory unavailable' : 'Loading virtual machines…' }}</h2>
          <p v-if="state.vms">{{ filtered ? 'Try changing the filters.'
            : 'Configure VM lifecycle controls in your project recipe, or start a VM with your existing workflow, then refresh.' }}</p>
        </div>
      </template>
    </GroupedInventory>
  </div>
</template>

<style scoped>
.webui-v2 .vm-inventory :deep(.detail-row td) { padding-block: .375rem; }
@media (min-width: 901px) {
  .webui-v2 .vm-inventory :deep(table) { table-layout: fixed; }
  .webui-v2 .vm-inventory :deep(th:nth-child(1)) { width: 23%; }
  .webui-v2 .vm-inventory :deep(th:nth-child(2)) { width: 13%; }
  .webui-v2 .vm-inventory :deep(th:nth-child(3)) { width: 19%; }
  .webui-v2 .vm-inventory :deep(th:nth-child(4)) { width: 15%; }
  .webui-v2 .vm-inventory :deep(th:nth-child(5)) { width: 14%; }
}
</style>
