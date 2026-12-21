<script setup lang="ts">
import { computed, onMounted, onBeforeUnmount, ref, watch, nextTick } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import {
  FolderGit2,
  FolderPlus,
  Plus,
  Container,
  Monitor,
  GitBranch,
  History,
  KeyRound,
  Eye,
  RefreshCw,
  LogIn,
  Cpu,
  MemoryStick,
  HardDrive,
  Activity,
} from 'lucide-vue-next'
import { TopNavigation, MobileNavigation, SkipLink, type NavGroup } from '@madsholme/ui/shell'
import { Button } from '@madsholme/ui/button'
import { Badge } from '@madsholme/ui/badge'
import { Progress } from '@madsholme/ui/progress'
import { TooltipProvider } from '@madsholme/ui/tooltip'
import {
  state,
  tabs,
  currentSample,
  startPolling,
  refresh,
  openDialog,
  type Tab,
} from './dashboard'
import { bytes, percent, store, home } from './format'
import SettingsMenu from './components/SettingsMenu.vue'
import HostStatus from './components/HostStatus.vue'
import NavigationV2 from './v2/NavigationV2.vue'
import { watchSecretCounts } from './v2/secret-counts'
import SystemSummary from './v2/SystemSummary.vue'
import { webuiV2 } from './webui'
import InventoryNotice from './components/InventoryNotice.vue'
import DashboardDialogs from './components/DashboardDialogs.vue'
const route = useRoute()
const router = useRouter()
const showingCounts = computed(() => webuiV2 && ['/projects', '/previews', '/containers', '/vms', '/worktrees', '/secrets'].includes(route.path))
watchSecretCounts(showingCounts)
const mobileOpen = ref(false)
const compactKey = webuiV2 ? 'v2.compact' : 'compact'
const compact = ref(store.get(compactKey) === 'true')
watch(compact, value => store.set(compactKey, String(value)))

const pages = {
  projects: {
    title: 'Projects',
    description: 'Your checkouts, worktrees and runtimes, together.',
    icon: FolderGit2,
  },
  previews: {
    title: 'Previews',
    description: 'Live workspaces and isolated review environments.',
    icon: Eye,
  },
  containers: {
    title: 'Containers',
    description: 'Every Docker container on this host.',
    icon: Container,
  },
  vms: {
    title: 'Virtual machines',
    description: 'QEMU and libvirt guests, resources and private connections.',
    icon: Monitor,
  },
  worktrees: {
    title: 'Worktrees',
    description: 'Git checkouts, source changes and running previews.',
    icon: GitBranch,
  },
  secrets: { title: 'Secrets', description: 'Choose a checkout to access its effective secrets.', icon: KeyRound },
  history: {
    title: 'History',
    description: 'Activity from the CLI, dashboard and automatic maintenance.',
    icon: History,
  },
}
const page = computed(() => pages[state.tab])
const inventoryCounts = computed(() => ({
  projects: state.projects?.projects.length,
  previews: state.overview?.previews.length,
  containers: state.containers?.containers.length,
  vms: state.vms?.vms.length,
  worktrees: state.overview?.repositories.reduce((total, repo) => total + repo.worktrees.length, 0),
}))
const navigation = computed<NavGroup[]>(() =>
  tabs.map((id) => ({
    id,
    label:
      pages[id].title +
      (id !== 'history' ? ` (${inventoryCounts.value[id] ?? '—'})` : '') +
      (id === 'history' && failureCount.value
        ? ` · ${failureCount.value} ${failureCount.value === 1 ? 'failure' : 'failures'}`
        : ''),
    to: `/${id}`,
    icon: pages[id].icon,
  }))
)
watch(
  () => route.path,
  (path) => {
    const tab = path.split('/')[1] as Tab
    if (tab === 'secrets' ? webuiV2 : tabs.includes(tab)) {
      state.tab = tab
      store.set(webuiV2 ? 'v2.tab' : 'tab', tab)
      mobileOpen.value = false
      void refresh()
    }
  },
  { immediate: true }
)
watch(
  () => state.overview?.host.name,
  (name) => (document.title = `${name || 'devkit'} · ${webuiV2 ? 'devkit WebUI v2' : 'devkit'}`),
  { immediate: true }
)
const sample = currentSample
const metrics = computed(() => [
  {
    label: 'CPU',
    icon: Cpu,
    value: sample.value ? `${sample.value.cpu.toFixed(0)}%` : '—',
    pct: sample.value?.cpu || 0,
  },
  {
    label: 'Memory',
    icon: MemoryStick,
    value: sample.value
      ? `${bytes(sample.value.mem_used)} / ${bytes(sample.value.mem_total)}`
      : '—',
    pct: sample.value ? percent(sample.value.mem_used, sample.value.mem_total) : 0,
  },
  {
    label: 'Disk',
    icon: HardDrive,
    value: sample.value
      ? `${percent(sample.value.disk_used, sample.value.disk_total).toFixed(0)}%`
      : '—',
    pct: sample.value ? percent(sample.value.disk_used, sample.value.disk_total) : 0,
  },
])
const failureCount = computed(
  () => state.history.filter((e) => !e.ok && Date.now() - Date.parse(e.time) < 86400000).length
)
const reclaimable = computed(() =>
  (state.overview?.host.disk || []).reduce((total, row) => {
    const match = /([\d.]+)\s*([kMGT]?)B/.exec(row.reclaimable)
    return (
      total +
      (match ? Number(match[1]) * ({ '': 1, k: 1e3, M: 1e6, G: 1e9, T: 1e12 }[match[2]!] || 0) : 0)
    )
  }, 0)
)
const busy = computed(() => Object.values(state.busy).some(Boolean))
const notices = computed(() => [
  ...new Set(
    [
      state.error,
      state.errors.session,
      state.errors.overview,
      state.errors.resources,
      state.errors[state.tab === 'secrets' ? 'projects' : state.tab],
    ].filter(Boolean)
  ),
])
async function shortcut(event: KeyboardEvent) {
  if (
    event.key === '/' &&
    !state.dialog &&
    !(event.target as HTMLElement).closest('input,textarea,select,[contenteditable],[role=dialog]')
  ) {
    event.preventDefault()
    if (webuiV2) {
      const field = document.querySelector<HTMLInputElement>('#main-content .search-field input, #main-content [aria-label="Filter secret names"]')
      if (field) return field.focus()
    }
    await router.push('/previews')
    await nextTick()
    document.querySelector<HTMLInputElement>('#preview-search')?.focus()
  }
}
function focusMain() {
  document.getElementById('main-content')?.focus()
}
let stop = () => {}
onMounted(() => {
  stop = startPolling(() => showingCounts.value && state.session.signed_in)
  document.addEventListener('keydown', shortcut)
})
onBeforeUnmount(() => {
  stop()
  document.removeEventListener('keydown', shortcut)
})
</script>
<template>
  <TooltipProvider
    ><div class="sd-app-shell" :class="{ compact }">
      <SkipLink @click.prevent="focusMain" />
      <NavigationV2 v-if="webuiV2" v-model:compact="compact" :pages="pages"
        :counts="inventoryCounts" :failures="failureCount" :busy="busy" />
      <header v-else class="site-header">
        <div class="shell-container header-inner">
          <RouterLink to="/projects" class="brand" aria-label="devkit projects"
            ><img src="/logo.svg" alt="" /><span>devkit</span></RouterLink
          >
          <div class="desktop-nav">
            <TopNavigation :navigation="navigation" :current-id="state.tab" />
          </div>
          <div class="mobile-nav">
            <MobileNavigation
              v-model:open="mobileOpen"
              :navigation="navigation"
              :current-id="state.tab"
            />
          </div>
          <div class="header-spacer" />
          <Button
            v-if="!state.session.signed_in && state.session.password_set"
            variant="ghost"
            aria-label="Sign in"
            size="sm"
            data-site-header-interactive
            @click="openDialog('signin')"
            ><LogIn :size="15" /><span class="signin-label">Sign in</span></Button
          ><SettingsMenu v-model="compact" />
        </div>
      </header>
      <main id="main-content" tabindex="-1" class="shell-container operator-workspace">
        <HostStatus v-if="!webuiV2" />
        <button
          v-if="!webuiV2" class="system-summary"
          aria-haspopup="dialog"
          aria-label="Open system monitor"
          @click="openDialog('system')"
        >
          <span v-for="metric in metrics" :key="metric.label" class="summary-metric"
            ><component :is="metric.icon" :size="17" /><span class="summary-label">{{
              metric.label
            }}</span
            ><strong>{{ metric.value }}</strong
            ><Progress
              :model-value="Math.min(100, metric.pct)"
              :aria-label="`${metric.label} usage`"
              :color="
                metric.pct >= 90 ? 'destructive' : metric.pct >= 75 ? 'warning' : 'primary'
              " /></span
          ><span class="summary-metric containers-summary"
            ><Container :size="17" /><span class="summary-label">Running containers</span
            ><strong>{{ state.overview?.host.running_containers ?? '—' }}</strong></span
          ><span class="monitor-icon"><Activity :size="16" />Monitor</span>
        </button>
        <p v-if="reclaimable >= 5e9" class="note">
          {{ (reclaimable / 1e9).toFixed(1) }} GB of Docker data reclaimable
        </p>
        <header v-if="!webuiV2 && route.name !== 'project' && route.name !== 'secrets-settings'" class="workspace-heading">
          <div>
            <h1>
              <component :is="page.icon" :size="25" />{{ page.title
              }}<Badge v-if="state.tab === 'history' && failureCount" variant="destructive"
                >{{ failureCount }} recent {{ failureCount === 1 ? 'failure' : 'failures' }}</Badge
              >
            </h1>
            <p>{{ page.description }}</p>
          </div>
          <div class="heading-actions">
            <Button
              v-if="state.tab === 'projects'"
              :disabled="state.pending || !state.projects?.directory"
              @click="openDialog(state.session.signed_in ? 'create-project' : 'signin')"
              ><FolderPlus :size="16" />Create Project</Button
            >
            <span v-if="state.updated[state.tab] || state.updated.overview" class="updated"
              >Updated {{ state.updated[state.tab] || state.updated.overview }}</span
            ><Button variant="outline" :disabled="busy" @click="refresh(true)"
              ><RefreshCw :size="15" :class="{ 'animate-spin': busy }" />Refresh</Button
            >
          </div>
        </header>
        <template v-if="webuiV2 && !route.name">
          <header class="v2-heading">
            <div>
              <h1>{{ page.title }}</h1>
              <p v-if="state.tab === 'projects' && state.projects?.directory" class="path">{{ home(state.projects.directory) }}</p>
              <p v-else-if="state.tab === 'history' && failureCount">{{ failureCount }} recent {{ failureCount === 1 ? 'failure' : 'failures' }}</p>
            </div>
            <Button v-if="state.tab === 'projects'" :disabled="state.pending || !state.projects?.directory"
              @click="openDialog(state.session.signed_in ? 'create-project' : 'signin')">
              <Plus :size="17" />New project
            </Button>
          </header>
          <SystemSummary v-if="state.tab === 'projects'" />
        </template>
        <InventoryNotice
          v-if="state.tab === 'previews' || state.tab === 'worktrees'"
          :text="state.overview?.warnings?.join(' ')"
        />
        <InventoryNotice v-for="notice in notices" :key="notice" :text="notice" error /><RouterView
          v-slot="{ Component }"
          ><KeepAlive><component :is="Component" /></KeepAlive
        ></RouterView>
        <footer class="page-footer">
          <span
            >devkit
            <a
              v-if="state.overview?.host.version"
              :href="`https://github.com/steenfeldt/devkit/commit/${encodeURIComponent(
                state.overview.host.commit
              )}`"
              target="_blank"
              rel="noopener"
              >{{ state.overview.host.version }}</a
            ></span
          ><a v-if="!webuiV2" :href="`/?ui=v2#${route.fullPath}`" target="_blank" rel="noopener">WebUI v2</a>
          <span
            >{{ state.session.signed_in ? 'Signed in' : 'Read-only'
            }}<span class="footer-separator">·</span
            ><a href="https://github.com/steenfeldt/devkit" target="_blank" rel="noopener"
              >GitHub</a
            ></span
          >
        </footer>
      </main>
      <DashboardDialogs /></div
  ></TooltipProvider>
</template>
