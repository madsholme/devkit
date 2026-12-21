<script setup lang="ts">
import { computed, ref, watch, nextTick } from 'vue'
import { ArrowLeft, ChevronRight, GitBranch, Search } from 'lucide-vue-next'
import { Button } from '@madsholme/ui/button'
import { Input } from '@madsholme/ui/input'
import { state } from '../dashboard'
import { home, wordsMatch } from '../format'
import { projectInventories } from '../projects'
import { projectLocation } from '../project-inventory'
import ProjectSecrets from '../components/ProjectSecrets.vue'

const picker = ref<HTMLElement>()
const query = ref('')
const choices = computed(() => projectInventories.value.flatMap(({ project, checkouts }) =>
  checkouts.map(tree => ({ project, tree }))
))
const matches = computed(() => choices.value.filter(({ project, tree }) =>
  wordsMatch(query.value, [project.name, tree.branch, tree.path])
))
const selected = ref<(typeof choices.value)[number]>()
watch(selected, async () => {
  await nextTick()
  picker.value?.querySelector<HTMLInputElement>('input')?.focus()
})
</script>

<template>
  <div v-if="state.session.signed_in" class="quick-secrets" ref="picker">
    <template v-if="!selected">
      <div class="search-field">
        <Search :size="17" />
        <Input v-model="query" aria-label="Find a checkout" autocomplete="off"
          placeholder="Search projects or branches" />
      </div>
      <p v-if="state.errors.projects" role="alert">{{ state.errors.projects }}</p>
      <p v-else-if="!matches.length">{{ !state.projects ? 'Loading projects…' : 'No matching checkouts' }}</p>
      <button v-for="choice in matches" :key="choice.tree.path" class="choice" @click="selected = choice">
        <GitBranch :size="18" />
        <span><strong>{{ choice.project.name }}</strong> · {{ choice.tree.branch || 'No branch' }}
          <small>{{ home(choice.tree.path) }}</small>
        </span>
        <ChevronRight :size="16" />
      </button>
    </template>
    <template v-else>
      <div class="selection">
        <Button variant="outline" @click="selected = undefined"><ArrowLeft />Change checkout</Button>
        <RouterLink :to="projectLocation(selected.project.path, 'worktrees', selected.tree.path, 'secrets')"
          @click="state.dialog = ''">Manage secrets</RouterLink>
      </div>
      <p><strong>{{ selected.project.name }}</strong> · {{ selected.tree.branch || 'No branch' }}
        <small>{{ home(selected.tree.path) }}</small>
      </p>
      <ProjectSecrets :key="selected.tree.path" :root="selected.tree.path"
        :checkouts="[selected.tree]" default-scope="worktree" quick-access />
    </template>
  </div>
</template>

<style scoped>
.quick-secrets { display: grid; grid-template-columns: minmax(0,1fr); overflow-wrap: anywhere; min-width: 0; }
.search-field { margin-bottom: 12px; max-width: none; }
.choice, .selection { display: flex; align-items: center; gap: 12px; padding: 14px 6px; text-align: left; }
.choice { border-top: 1px solid var(--border); }
.choice:hover { background: var(--muted); }
.choice span { flex: 1; }
small { display: block; color: var(--muted-foreground); }
.selection { justify-content: space-between; flex-wrap: wrap; padding: 0 0 12px; }
.selection a { color: var(--primary); font-weight: 600; }
.quick-secrets .secrets-panel { margin-top: 12px; padding: 0; box-shadow: none; border: 0; background: transparent; gap: 10px; overflow: visible; }
</style>
