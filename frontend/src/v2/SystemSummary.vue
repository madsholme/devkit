<script setup lang="ts">
import { computed } from 'vue'
import { Box, Cpu, HardDrive, MemoryStick, Monitor } from 'lucide-vue-next'
import { currentSample as sample, state, openDialog } from '../dashboard'
import { bytes, percent } from '../format'

const history = computed(() => state.resources?.history || [])
const runtimes = computed(() => {
  const vms = state.vms?.vms ?? []
  const runningVMs = vms.filter(vm => vm.state === 'running').length
  const containers = {
    label: 'Containers', icon: Box, color: '#2887ff',
    running: state.overview?.host.running_containers, total: state.containers?.containers.length,
  }
  if (!runningVMs) return [containers]
  return [containers, {
    label: 'Virtual machines', icon: Monitor, color: '#9063eb',
    running: runningVMs, total: vms.length,
  }]
})
function storage(value: number) {
  return value >= 2 ** 40 ? (value / 2 ** 40).toFixed(1) + ' TiB' : bytes(value)
}
const disk = computed(() => sample.value && percent(sample.value.disk_used, sample.value.disk_total))
const charts = computed(() => [
  { id: 'cpu', icon: Cpu, label: 'CPU', value: sample.value && sample.value.cpu.toFixed(1) + '%',
    points: points(history.value.map(s => s.cpu)) },
  { id: 'memory', icon: MemoryStick, label: 'Memory', value: sample.value && storage(sample.value.mem_used),
    total: sample.value && storage(sample.value.mem_total),
    points: points(history.value.map(s => percent(s.mem_used, s.mem_total))) },
])
// Scale to the observed range with a minimum span to avoid amplifying tiny fluctuations.
function points(values: number[]) {
  if (values.length < 2) return ''
  const low = Math.min(...values)
  const span = Math.max(5, Math.max(...values) - low)
  return values.map((value, i) => `${100 * i / (values.length - 1)},${28 - (value - low) * 24 / span}`).join(' ')
}
</script>

<template>
  <button class="v2-summary" :class="{ 'has-vms': runtimes.length > 1 }"
    aria-haspopup="dialog" aria-label="Open system monitor"
    :aria-description="runtimes.map(r => r.label + ' running: ' + (r.running ?? 'unknown')).join(', ')"
    @click="openDialog('system')">
    <span v-for="chart in charts" :key="chart.id" :class="chart.id">
      <span><component :is="chart.icon" />{{ chart.label }}</span>
      <strong>{{ chart.value ?? '—' }}<small v-if="chart.total"> / {{ chart.total }}</small></strong>
      <svg v-if="chart.points" viewBox="0 0 100 40" preserveAspectRatio="none" aria-hidden="true">
        <defs>
          <linearGradient :id="chart.id + '-fill'" x2="0" y2="100%">
            <stop stop-color="currentColor" stop-opacity=".24" />
            <stop offset="1" stop-color="currentColor" stop-opacity=".01" />
          </linearGradient>
        </defs>
        <polygon :fill="'url(#' + chart.id + '-fill)'" :points="'0,40 ' + chart.points + ' 100,40'" />
        <polyline :points="chart.points" fill="none" stroke="currentColor" stroke-width="1.8"
          vector-effect="non-scaling-stroke" stroke-linejoin="round" />
      </svg>
    </span>
    <span>
      <span><HardDrive />Disk</span>
      <strong v-if="sample">{{ storage(sample.disk_used) }}<small> / {{ storage(sample.disk_total) }}</small></strong>
      <strong v-else>—</strong>
      <span v-if="disk != null" class="disk-bar" :style="{ '--used': disk + '%' }" />
    </span>
    <span v-for="{ label, icon, color, running, total } in runtimes" :key="label"
      class="runtime" :title="label + ' running: ' + (running ?? '—')">
      <span><component :is="icon" />{{ label }}</span>
      <strong class="runtime-count">
        <svg v-if="running != null && total && total >= running" viewBox="0 0 40 40" aria-hidden="true">
          <circle cx="20" cy="20" r="17" stroke="var(--border)" />
          <circle cx="20" cy="20" r="17" pathLength="100" :stroke="color"
            :stroke-dasharray="percent(running, total) + ' 100'" transform="rotate(-90 20 20)" />
        </svg>
        {{ running ?? '—' }}<small v-if="total != null && (running ?? 0) <= total"> / {{ total }}</small>
      </strong>
    </span>
  </button>
</template>
