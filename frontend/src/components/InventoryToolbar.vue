<script setup lang="ts">
import { webuiV2 } from '../webui'
import { Search, X } from 'lucide-vue-next'
import { Input } from '@madsholme/ui/input'
import { Button } from '@madsholme/ui/button'

defineProps<{
  resource: 'project' | 'preview' | 'container' | 'virtual machine' | 'worktree' | 'event' | 'checkout'
  placeholder: string
  shown: number
  total?: number
  filtered: boolean
}>()
defineEmits<{ reset: [] }>()
const query = defineModel<string>({ required: true })
</script>

<template>
  <div class="workspace-toolbar" :class="{ 'inventory-toolbar': webuiV2 || resource !== 'virtual machine' && resource !== 'event' }">
    <div class="search-field">
      <Search :size="16" />
      <Input
        :id="resource === 'virtual machine' ? 'vm-search' : `${resource}-search`"
        v-model="query"
        :aria-label="resource === 'checkout' ? 'Find a checkout' : resource === 'event' ? 'Filter history' : `Filter ${resource}s`"
        :autocomplete="resource === 'checkout' ? 'off' : undefined"
        :placeholder="placeholder"
        @keydown.esc="query = ''"
      />
      <kbd v-if="webuiV2 && resource === 'project' && !query" class="wide-only">/</kbd>
    </div>
    <slot />
    <span v-if="!webuiV2 && resource === 'virtual machine'" class="result-count">{{ shown }} virtual machines</span>
    <div v-else-if="webuiV2 || resource !== 'event'" class="inventory-results">
      <span class="result-count" role="status">
        <template v-if="total != null">
          <strong>{{ shown }}</strong><template v-if="filtered"> of {{ total }}</template>
          {{ resource }}{{ (filtered ? total : shown) === 1 ? '' : 's' }}
        </template>
      </span>
      <Button v-if="filtered" size="sm" variant="ghost" @click="$emit('reset')">
        <X :size="14" />Clear filters
      </Button>
    </div>
  </div>
</template>
