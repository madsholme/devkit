<script setup lang="ts">
import { computed, onDeactivated, ref, watch } from 'vue'
import { KeyRound } from 'lucide-vue-next'
import type { Checkout } from '../types'
import { home } from '../format'
import { localSecrets, secretCheckouts } from './secret-counts'
import WorktreeSecretsDialog from '../components/WorktreeSecretsDialog.vue'

const props = defineProps<{ project: string; name: string; checkout?: Checkout }>()
const open = ref(false)
const tree = computed(() => {
  const checkout = props.checkout
  if (!checkout?.git || !checkout.path) return
  // A VM key can be unique even when the checkout path is claimed twice.
  const matches = secretCheckouts.value?.filter(t => t.path === checkout.path)
  if (matches?.length === 1 && matches[0]?.projectPath === props.project) return checkout
})
// Close on remapping. A refresh must never move an open dialog to another scope.
watch([() => props.project, () => tree.value?.path, () => tree.value?.branch,
  () => tree.value?.worktree_key], () => { open.value = false })
onDeactivated(() => { open.value = false })
</script>

<template>
  <template v-if="tree">
    <button class="secret-count" type="button" aria-haspopup="dialog"
      :aria-label="'Local secrets for ' + name + ' · ' + localSecrets(project, tree.path)"
      title="Saved in this worktree, excluding inherited secrets" @click="open = true">
      <KeyRound :size="15" />{{ localSecrets(project, tree.path) }}
    </button>
    <WorktreeSecretsDialog v-if="open" title="Worktree secrets" :name="name + ' · ' + home(tree.path)"
      :checkout="tree" @close="open = false" />
  </template>
</template>

<style scoped>
.secret-count {
  display: flex;
  align-items: center;
  gap: 5px;
  min-height: 44px;
  color: var(--ink);
  font-weight: 600;
  cursor: pointer;
}
.secret-count svg { flex: none; }
.secret-count:hover { text-decoration: underline; }
.secret-count:focus-visible { outline: 2px solid var(--ring); outline-offset: 3px; border-radius: 2px; }
</style>
