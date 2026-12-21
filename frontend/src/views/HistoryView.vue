<script setup lang="ts">
import { computed } from 'vue'
import { History } from 'lucide-vue-next'
import { Table, TableHeader, TableHead, TableBody, TableRow, TableCell } from '@madsholme/ui/table'
import { filters, state } from '../dashboard'
import { day, home, historyVerb } from '../format'
import { projectInventories } from '../projects'
import { webuiV2 } from '../webui'
import GroupedInventory from '../v2/GroupedInventory.vue'
import { historyRows } from '../v2/history-groups'
import StatusBadge from '../components/StatusBadge.vue'

const events = computed(() => webuiV2
  ? historyRows(state.history, projectInventories.value, state.overview?.previews ?? [])
  : state.history)
</script>
<template>
  <div class="workspace-surface history-inventory" data-inventory>
    <GroupedInventory
      section="history"
      :rows="events"
      v-model="filters.history"
      v-model:project="filters.historyProject"
      v-model:status="filters.outcome"
      v-model:kind="filters.historyInitiator"
    >
      <template #default="{ rows }">
        <Table>
          <TableHeader>
            <TableRow>
              <TableHead>Time</TableHead>
              <TableHead>Action</TableHead>
              <TableHead>Result</TableHead>
              <TableHead>Initiated by</TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            <template v-for="(event, index) in rows" :key="`${event.time}-${index}`">
              <TableRow v-if="!webuiV2 && (!index || day(rows[index - 1]!.time) !== day(event.time))" class="group-row">
                <TableCell colspan="4">{{ day(event.time) }}</TableCell>
              </TableRow>
              <TableRow>
                <TableCell>
                  <time :datetime="event.time" :title="new Date(event.time).toLocaleString()">
                    {{ new Date(event.time).toLocaleTimeString([], { hour: '2-digit', minute: '2-digit' }) }}
                  </time>
                  <span v-if="webuiV2" class="note">{{ day(event.time) }}</span>
                </TableCell>
                <TableCell>
                  <strong>{{ historyVerb(event) }}</strong>
                  <code>{{ event.preview || home(event.worktree || '') }}</code>
                </TableCell>
                <TableCell><StatusBadge :status="event.ok ? 'done' : 'failed'" /></TableCell>
                <TableCell>{{ event.by === 'cli' ? 'CLI' : event.by === 'auto' ? 'Automatic' : event.by }}</TableCell>
              </TableRow>
            </template>
          </TableBody>
        </Table>
      </template>
      <template #empty="{ filtered }">
        <div class="empty-state">
          <History :size="28" />
          <h2>{{ filtered ? 'No matching events' : 'No activity yet' }}</h2>
          <p>devkit records actions from the CLI, dashboard and automatic maintenance.</p>
        </div>
      </template>
    </GroupedInventory>
  </div>
</template>

<style scoped>
.webui-v2 .history-inventory :deep(table) { table-layout: fixed; }
.webui-v2 .history-inventory :deep(th:not(:nth-child(2))) { width: 18%; }
.webui-v2 .history-inventory :deep(td) { white-space: normal; overflow-wrap: anywhere; }
.webui-v2 .history-inventory code { display: block; overflow-wrap: anywhere; }
@media (min-width: 901px) {
  .history-inventory .note { display: block; }
}
@media (max-width: 900px) {
  .history-inventory .note { margin-left: 6px; }
}
</style>
