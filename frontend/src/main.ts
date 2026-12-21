import { createApp } from 'vue'
import { createRouter, createWebHashHistory } from 'vue-router'
import App from './App.vue'
import ProjectsView from './views/ProjectsView.vue'
import ProjectDetailView from './views/ProjectDetailView.vue'
import PreviewsView from './views/PreviewsView.vue'
import ContainersView from './views/ContainersView.vue'
import VMsView from './views/VMsView.vue'
import WorktreesView from './views/WorktreesView.vue'
import SecretsSettingsView from './views/SecretsSettingsView.vue'
import SecretsView from './views/SecretsView.vue'
import HistoryView from './views/HistoryView.vue'
import { store } from './format'
import { tabs } from './dashboard'
import './theme'
import './main.css'
import { webuiV2 } from './webui'
import './v2/layout.css'

if (webuiV2) document.documentElement.classList.add('webui-v2')
// Old shared links (#vms, #projects) remain accepted alongside Vue Router links.
function normalizeHash() {
  if (/^#(projects|previews|containers|vms|worktrees|history)$/.test(location.hash))
    history.replaceState(null, '', `#/${location.hash.slice(1)}`)
}
normalizeHash()
window.addEventListener('hashchange', normalizeHash)
const saved = store.get(webuiV2 ? 'v2.tab' : 'tab')
const initial = tabs.some(tab => tab === saved) || (webuiV2 && saved === 'secrets') ? saved : 'projects'
const router = createRouter({
  history: createWebHashHistory(),
  scrollBehavior: webuiV2 ? (_to, _from, saved) => saved || { top: 0 } : undefined,
  routes: [
    { path: '/', redirect: `/${initial}` },
    { path: '/projects', component: ProjectsView },
    { path: '/projects/:project/:section?', name: 'project', component: ProjectDetailView },
    { path: '/previews', component: PreviewsView },
    { path: '/containers', component: ContainersView },
    { path: '/vms', component: VMsView },
    { path: '/worktrees', component: WorktreesView },
    { path: '/settings/secrets', name: 'secrets-settings', component: SecretsSettingsView },
    ...(webuiV2 ? [{ path: '/secrets', component: SecretsView }] : []),
    { path: '/history', component: HistoryView },
    { path: '/:pathMatch(.*)*', redirect: '/projects' },
  ],
})
createApp(App).use(router).mount('#app')
