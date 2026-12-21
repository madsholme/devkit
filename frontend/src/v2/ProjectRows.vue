<script setup lang="ts">
import { Box, ChevronRight, FolderGit2, GitBranch, GitFork, KeyRound, Monitor } from 'lucide-vue-next'
import { computed } from 'vue'
import { projectLocation, type ProjectInventory } from '../project-inventory'
import { home, up, commitSubject } from '../format'
import { inventorySecretCounts } from './secret-counts'
import { state } from '../dashboard'

const props = defineProps<{ projects: ProjectInventory[]; grid: boolean }>()
const colors = ['#7142e8', '#2775dc', '#17965b', '#d0800a', '#d42f7a', '#465de0', '#008d94']
const rows = computed(() => props.projects.map(({ project, checkouts, containers, vms }) => ({
  project,
  secrets: inventorySecretCounts.value.get(project.path)?.total,
  changes: checkouts.reduce((n, tree) => n + (tree.changes || 0), 0),
  resources: [
    { id: 'worktrees', label: 'Worktrees', icon: GitFork, count: checkouts.length },
    { id: 'containers', label: 'Containers', icon: Box, count: state.containers && containers.length,
      running: containers.filter(row => up(row.container.status)).length },
    { id: 'vms', label: 'VMs', icon: Monitor, count: state.vms && vms.length,
      running: vms.filter(row => up(row.vm.state)).length },
  ],
})))
</script>

<template>
  <div class="v2-projects" :class="{ tiles: grid }">
    <div class="labels" aria-hidden="true">
      <span>Project</span><span>Branch</span><span>Worktrees</span><span>Containers</span><span>VMs</span>
      <span v-if="state.session.signed_in">Secrets</span>
    </div>
    <article v-for="{ project, resources, changes, secrets } in rows" :key="project.path">
      <RouterLink class="identity" :to="projectLocation(project.path)" :title="home(project.path)">
        <span :style="{ '--hue': colors[(project.name.charCodeAt(0) + 1) % colors.length] }">
          <FolderGit2 :size="19" />
        </span>
        <strong>{{ project.name }}</strong>
      </RouterLink>
      <div class="branch" :title="commitSubject(project.main)">
        <GitBranch :size="15" />
        <code>{{ project.main.branch || (project.main.git ? 'Detached HEAD' : 'No Git repository') }}</code>
        <small v-if="changes" :title="changes + ' local changes across checkouts'">
          {{ changes }}<span class="sr-only"> local changes across checkouts</span>
        </small>
      </div>
      <RouterLink v-for="resource in resources" :key="resource.id" class="resource"
        :to="projectLocation(project.path, resource.id)"
        :aria-label="`${project.name} · ${resource.label}: ${resource.count ?? 'unavailable'}`">
        <span class="resource-label">{{ resource.label }}</span>
        <component :is="resource.icon" :size="15" />
        <span v-if="resource.count && resource.running" class="status-dot is-up" />
        {{ resource.count ?? '—' }}
        <small v-if="resource.count && resource.running != null">
          {{ resource.running === resource.count ? 'running' : '· ' + resource.running + ' running' }}
        </small>

      </RouterLink>
      <div class="row-links">
        <RouterLink :to="projectLocation(project.path, 'secrets')"
          :class="{ 'secret-count': state.session.signed_in }"
          :aria-label="'Secrets for ' + project.name + (state.session.signed_in ? ' · ' + (secrets ?? 'unavailable') : '')"
          title="Project secrets across all scopes">
          <KeyRound :size="17" /><span v-if="state.session.signed_in">{{ secrets ?? '—' }}</span>
        </RouterLink>
        <RouterLink :to="projectLocation(project.path)" :aria-label="'Open ' + project.name"><ChevronRight :size="18" /></RouterLink>
      </div>
      <p v-if="grid" class="summary">{{ commitSubject(project.main) }}</p>
      <p v-if="project.main.note || project.main.status_unavailable" class="note">
        {{ project.main.note || 'Git status unavailable' }}
      </p>
    </article>
  </div>
</template>

<style scoped>
.v2-projects { container-type: inline-size; --columns: minmax(0,1.35fr) minmax(0,1.3fr) .72fr 1fr .9fr 104px; }
.v2-projects:not(.tiles), .tiles article {
  border: var(--panel);
  border-radius: 12px;
  overflow: hidden;
  background: var(--card);
  box-shadow: var(--lift);
}
.labels, article {
  display: grid;
  grid-template-columns: var(--columns);
  align-items: center;
  column-gap: 12px;
  padding: 6px 12px 6px 18px;
}
.labels { background: color-mix(in srgb,var(--muted) 80%,var(--card)); color: var(--muted-foreground); font-weight: 600; padding-block: 12px; }
article { border-top: var(--panel); min-height: 60px; overflow-wrap: anywhere; }
article:hover { background: color-mix(in srgb, var(--primary) 3%, var(--card)); }
article a, .branch, .row-links { display: flex; align-items: center; gap: 7px; min-width: 0; }
article a { min-height: 42px; border-radius: 7px; }
article a:hover { color: var(--ink); }
.identity { gap: 13px; font-size: 16px; letter-spacing: -.015em; }
.identity span {
  flex: none;
  display: grid;
  place-items: center;
  width: 36px;
  height: 33px;
  border-radius: 8px;
  background: color-mix(in srgb, var(--hue) 15%, var(--card));
  color: color-mix(in srgb, var(--hue) 76%, var(--foreground));
}
.branch svg, .resource svg { flex: none; color: var(--muted-foreground); }
.branch small { border-radius: 20px; background: var(--muted); padding: 2px 8px; white-space: nowrap; }
.branch small::before { content: ''; display: inline-block; width: 8px; height: 8px; border-radius: 50%; background: #f7a618; margin-right: 5px; }
.resource small, .summary { font-size: 13px; color: var(--muted-foreground); }
.row-links { gap: 0; justify-content: flex-end; }
.row-links a { flex: 1; justify-content: center; color: var(--muted-foreground); }
.row-links a:hover { background: var(--tint); }
.note, .summary { grid-column: 1 / -1; }
.tiles .labels { display: none; }
.compact article { padding-block: 2px; min-height: 46px; }
.tiles { display: grid; grid-template-columns: repeat(auto-fill,minmax(min(100%,340px),1fr)); gap: 14px; }
@container (max-width: 820px) {
  .labels { display: none; }
  .v2-projects:not(.tiles) article:first-of-type { border: 0; }
}

/* Stacked rows and grid tiles use the same accessible links. */
article {
  grid-template-areas: "title title links" "branch branch branch" "trees containers machines";
  grid-template-columns: repeat(2,minmax(0,1fr)) minmax(100px,1fr);
  padding: 10px 14px;
  column-gap: 4px;
}
.identity { grid-area: title; }
.branch { grid-area: branch; margin: 3px 0 5px; }
.row-links { grid-area: links; justify-self: end; }
.row-links a { flex: 0 0 44px; min-height: 44px; }
.row-links .secret-count { flex: none; min-width: 56px; gap: 5px; color: var(--ink); font-weight: 600; }
.secret-count:hover span { text-decoration: underline; }
.resource { justify-content: center; flex-wrap: wrap; font-size: 13px; gap: 0 5px; background: var(--background); padding: 5px 0; }
.resource-label { order: 2; width: 100%; text-align: center; font-size: 11px; color: var(--muted-foreground); }
.resource svg { display: block; }
.resource small { display: none; }
.summary { margin-top: 10px; }
@container (min-width: 821px) {
  .v2-projects:not(.tiles) {
    article {
      grid-template-areas: none;
      grid-template-columns: var(--columns);
      padding: 6px 12px 6px 18px;
      column-gap: 12px;
    }
    .identity, .branch, .row-links { grid-area: auto; }
    .branch { margin: 0; }
    .row-links { justify-self: stretch; }
    .resource { font-size: 14px; justify-content: start; background: transparent; gap: 7px; }
    .resource svg, .resource-label { display: none; }
    .resource small { display: inline; }
  }
}
</style>
