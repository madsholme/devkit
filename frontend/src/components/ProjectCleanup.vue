<script setup lang="ts">
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import { Brush, LoaderCircle } from 'lucide-vue-next'
import { Button } from '@madsholme/ui/button'
import { Input } from '@madsholme/ui/input'
import {
  Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle,
} from '@madsholme/ui/dialog'
import FilterSelect from './FilterSelect.vue'
import { APIError, post } from '../api'
import { runAction, state } from '../dashboard'

const props = defineProps<{ root: string; branch?: string; branches: string[] }>()
interface CleanupReview {
  confirmation?: string
  targets: { kind: string; name: string; action: string; outcome: string; reason?: string; source?: string }[]
}
const open = ref(false)
const scope = ref('project')
const name = ref('')
const previews = ref('stop')
const vms = ref('keep')
const external = ref('keep')
const secrets = ref('retire')
const plan = ref<CleanupReview>()
const loading = ref(false)
const error = ref('')
const choices = computed(() => ({
  all: scope.value === 'project',
  branch: scope.value === 'branch' ? name.value.trim() : '',
  previews: previews.value, vms: vms.value, external: external.value, secrets: secrets.value,
}))
let generation = 0
function resetReview() {
  generation++
  loading.value = false
  plan.value = undefined
  error.value = ''
}
watch([choices, open], resetReview, { flush: 'sync' })
onBeforeUnmount(resetReview)

function show() {
  scope.value = props.branch ? 'branch' : 'project'
  name.value = props.branch || ''
  previews.value = 'stop'
  vms.value = external.value = 'keep'
  secrets.value = 'retire'
  open.value = true
}
async function review() {
  resetReview()
  const current = generation
  loading.value = true
  try {
    const result = await post<CleanupReview>('cleanup-plan', { worktree: props.root, cleanup: choices.value })
    if (generation === current) plan.value = result
  } catch (e) {
    if (generation !== current) return
    if (e instanceof APIError && e.status === 401) state.session.signed_in = false
    else error.value = e instanceof Error ? e.message : 'Cleanup review unavailable.'
  } finally {
    if (generation === current) loading.value = false
  }
}
async function apply() {
  const confirm = plan.value?.confirmation
  if (!confirm || state.pending) return
  const current = generation
  await runAction({ action: 'project-cleanup', worktree: props.root, cleanup: choices.value, confirm })
  if (state.dialog === 'job') open.value = false
  else if (current === generation) {
    resetReview()
    error.value = state.error || 'Review the current targets before trying again.'
  }
}
</script>

<template>
  <Button variant="outline" @click="show"><Brush :size="15" />Clean up</Button>
  <Dialog v-model:open="open">
    <DialogContent class="dashboard-dialog cleanup-dialog">
      <DialogHeader>
        <DialogTitle>Clean up resources</DialogTitle>
        <DialogDescription>Review resources for {{ root }}. Git branches and worktrees stay in place.</DialogDescription>
      </DialogHeader>
      <div class="dialog-form cleanup-fields">
        <label>Scope
          <FilterSelect v-model="scope" label="Cleanup scope" :options="[
            {value:'project', label:'Entire project'}, {value:'branch', label:'One branch'},
          ]" />
        </label>
        <label v-if="scope === 'branch'">Branch
          <Input v-model="name" list="cleanup-branches" placeholder="Exact branch name" />
          <datalist id="cleanup-branches"><option v-for="branch in branches" :key="branch" :value="branch" /></datalist>
        </label>
        <label>Preview containers
          <FilterSelect v-model="previews" label="Preview containers" :options="[
            {value:'stop', label:'Stop and keep data'}, {value:'remove', label:'Remove with volumes'},
          ]" />
        </label>
        <label>Registered external containers
          <FilterSelect v-model="external" label="Registered external containers" :options="[
            {value:'keep', label:'Leave unchanged'}, {value:'stop', label:'Stop gracefully'},
          ]" />
        </label>
        <label>QEMU virtual machines
          <FilterSelect v-model="vms" label="QEMU virtual machines" :options="[
            {value:'keep', label:'Keep VMs'}, {value:'unregister', label:'Stop and unregister'},
          ]" />
        </label>
        <label>Managed secrets
          <FilterSelect v-model="secrets" label="Managed secrets" :options="[
            {value:'retire', label:'Retire under retention policy'}, {value:'keep', label:'Keep secrets'},
          ]" />
        </label>
      </div>
      <div class="cleanup-notes">
        <p v-if="previews === 'remove'" class="cleanup-warning">Removal deletes preview containers, networks and disposable volumes, including databases.</p>
        <p v-if="vms === 'unregister'">Devkit edits the owning recipes and keeps disk files. Preserve those files before removing a checkout.</p>
        <p v-if="secrets === 'retire'">{{ choices.all ? 'Project retirement includes every branch and worktree.' : 'Only this branch’s own secrets will retire.' }} Checked-out branches leave retirement pending.</p>
      </div>
      <p v-if="error" role="alert" class="cleanup-warning">{{ error }}</p>
      <section v-if="plan" aria-label="Cleanup review" aria-live="polite">
        <p v-if="!plan.targets.length">No matching resources found.</p>
        <div v-for="(item,index) in plan.targets" :key="index" class="cleanup-row">
          <div>
            <strong>{{ item.name }}</strong>
            <span class="cleanup-kind">{{ item.kind === 'vm' ? 'QEMU' : item.kind }}</span>
            <p v-if="item.source" class="path">{{ item.source }}</p>
            <p>{{ item.reason }}</p>
          </div>
          <strong :class="{ 'cleanup-warning':item.outcome === 'pending' || (item.action === 'remove' && item.outcome === 'planned') }">
            {{ item.outcome === 'planned' ? item.action : item.outcome }}
          </strong>
        </div>
      </section>
      <DialogFooter>
        <Button variant="outline" :disabled="state.pending" @click="open = false">Cancel</Button>
        <Button v-if="plan?.confirmation" variant="destructive" :disabled="state.pending" @click="apply">Apply cleanup</Button>
        <Button v-else :disabled="loading || (!choices.all && !choices.branch)" @click="review">
          <LoaderCircle v-if="loading" :size="15" class="animate-spin" />Review cleanup
        </Button>
      </DialogFooter>
    </DialogContent>
  </Dialog>
</template>

<style scoped>
.cleanup-warning { color: var(--sd-warning-foreground); font-weight: 600; }
.cleanup-notes { display: grid; gap: .4rem; }
.cleanup-row > div { min-width: 0; }
.cleanup-row > strong { flex-shrink: 0; }

:global(.dashboard-dialog.cleanup-dialog) { max-width: 39rem; overflow-wrap: anywhere; grid-template-columns: minmax(0, 1fr); }
.cleanup-kind { margin-left: .5rem; color: var(--muted-foreground); font-size: .75rem; }
.cleanup-fields { grid-template-columns: repeat(auto-fit, minmax(min(15rem, 100%), 1fr)); }
.cleanup-fields label { display: grid; gap: .35rem; min-width: 0; }
.cleanup-notes, .cleanup-row p { font-size: .8125rem; color: var(--muted-foreground); }
.cleanup-row { display: flex; justify-content: space-between; gap: .75rem; border-top: 1px solid var(--border); padding: .65rem 0; font-size: .875rem; }
.cleanup-row > strong { text-transform: capitalize; }
</style>
