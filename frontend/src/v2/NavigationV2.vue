<script setup lang="ts">
import { computed, type Component } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { Activity, Box, Ellipsis, ExternalLink, Folder, KeyRound, Play, RefreshCw } from 'lucide-vue-next'
import {
  DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuTrigger,
} from '@madsholme/ui/dropdown-menu'
import { state, tabs, openDialog, refresh, type Tab } from '../dashboard'
import SettingsMenu from '../components/SettingsMenu.vue'
import HostStatus from '../components/HostStatus.vue'

const props = defineProps<{
  pages: Record<Tab, { title: string; icon: Component }>
  counts: Record<Exclude<Tab, 'history' | 'secrets'>, number | undefined>
  failures: number
  busy: boolean
}>()
const compact = defineModel<boolean>('compact', { required: true })
const route = useRoute()
const classicURL = computed(() => '/?ui=v1#' + (route.path === '/secrets' ? '/projects' : route.fullPath))
const icons: Partial<Record<Tab, Component>> = { projects: Folder, previews: Play, containers: Box }
const items = tabs.map(id => ({
  id, title: props.pages[id].title,
  icon: icons[id] ?? props.pages[id].icon,
}))
const more = items.filter(item => item.id === 'worktrees' || item.id === 'history')
const router = useRouter()
function promptSignIn() {
  if (!state.session.signed_in && state.session.password_set) openDialog('signin-secrets')
}
function secrets() {
  void router.push('/secrets')
  promptSignIn()
}
</script>

<template>
  <aside class="v2-sidebar">
    <RouterLink class="brand" to="/projects" aria-label="devkit projects">
      <img src="/logo.svg" alt="" />devkit <small>v2</small>
    </RouterLink>
    <p>Workspace</p>
    <nav aria-label="Workspace">
      <RouterLink v-for="item in items" :key="item.id" :to="'/' + item.id"
        :aria-current="route.name !== 'secrets-settings' && state.tab === item.id ? 'page' : undefined"
        :aria-label="item.title" :class="{ 'wide-only': more.includes(item) }">
        <component :is="item.icon" />
        <span :class="{ 'wide-only': item.id === 'vms' }">{{ item.title }}</span>
        <span v-if="item.id === 'vms'" class="narrow-only">VMs</span>
        <small v-if="item.id !== 'history'" class="wide-only">{{ counts[item.id] ?? '—' }}</small>
        <small v-else-if="failures" class="wide-only text-destructive">{{ failures }}</small>
      </RouterLink>
      <RouterLink class="wide-only" to="/secrets" @click="promptSignIn"><KeyRound />Secrets</RouterLink>
      <DropdownMenu :modal="false">
        <DropdownMenuTrigger class="narrow-only" :class="{ selected: more.some(item => item.id === state.tab) }">
          <Ellipsis />More
        </DropdownMenuTrigger>
        <DropdownMenuContent align="end" class="v2-more">
          <DropdownMenuItem v-for="item in more" :key="item.id" as-child>
            <RouterLink :to="'/' + item.id"><component :is="item.icon" />{{ item.title }}</RouterLink>
          </DropdownMenuItem>
          <DropdownMenuItem @select="openDialog('system')"><Activity />System monitor</DropdownMenuItem>
          <DropdownMenuItem as-child>
            <a :href="classicURL" target="_blank" rel="noopener"><ExternalLink />Classic UI</a>
          </DropdownMenuItem>
        </DropdownMenuContent>
      </DropdownMenu>
    </nav>
    <div class="v2-tools">
      <button @click="openDialog('system')"><Activity />System monitor</button>
      <a :href="classicURL" target="_blank" rel="noopener"><ExternalLink />Classic UI</a>
      <SettingsMenu v-model="compact" />
    </div>
  </aside>
  <header class="v2-top">
    <RouterLink to="/projects" class="narrow-only brand" aria-label="devkit projects">
      <img src="/logo.svg" alt="" />devkit <small>v2</small>
    </RouterLink>
    <HostStatus />
    <div class="v2-actions">
      <button class="narrow-only" aria-label="Secrets" :aria-current="route.path === '/secrets' ? 'page' : undefined" :disabled="!state.session.password_set && !state.session.signed_in" @click="secrets"><KeyRound /></button>
      <button aria-label="Refresh" :title="'Refresh · Updated ' + (state.updated[state.tab] || state.updated.overview || '—')"
        :disabled="busy" @click="refresh(true)"><RefreshCw :class="{ 'animate-spin': busy }" /></button>
      <button v-if="!state.session.signed_in && state.session.password_set" class="v2-login"
        @click="openDialog('signin')">Sign in</button>
      <div class="narrow-only"><SettingsMenu v-model="compact" /></div>
    </div>
  </header>
</template>
