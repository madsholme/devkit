import type { ProjectInventory } from '../project-inventory'
import type { HistoryEvent, Preview } from '../types'

type Group = { key: string; label: string; path?: string }
export type HistoryRow = HistoryEvent & { group?: Group }

const host = { key: 'host', label: 'Host activity' }
const unassigned = { key: 'unassigned', label: 'Unassigned' }
const hostActions = new Set([
  'setup', 'dns', 'proxy up', 'proxy dns restore', 'pair', 'prune', 'sweep', 'unshare --expired',
  'agents-install', 'agents-repair', 'agents skills install', 'agents skills repair',
])
const previewActions = new Set([
  'live', 'review', 'start', 'stop', 'destroy', 'publish', 'rebuild', 'share', 'extend', 'expire', 'unshare',
])

// A conflicting claim stays unresolved, even if a later record matches.
function groupIndex() {
  const owners = new Map<string, Group>()
  return {
    add(key: string | undefined, owner: Group) {
      if (!key) return
      if (owners.has(key) && owners.get(key)?.key !== owner.key) owner = unassigned
      owners.set(key, owner)
    },
    get: (key: string) => owners.get(key),
  }
}

export function historyRows(events: HistoryEvent[], inventories: ProjectInventory[], previews: Preview[]): HistoryRow[] {
  const paths = groupIndex(), names = groupIndex(), targets = groupIndex()
  const containers = groupIndex(), vms = groupIndex()
  for (const inventory of inventories) {
    const { project } = inventory
    const group = { key: 'project:' + project.path, label: project.name, path: project.path }
    names.add(project.name, group)
    for (const checkout of inventory.checkouts) {
      paths.add(checkout.path, group)
      for (const preview of checkout.previews) targets.add(preview.name, group)
    }
    for (const { container } of inventory.containers) containers.add(container.id, group)
    for (const { vm } of inventory.vms) vms.add(vm.control_id, group)
  }

  // Removed checkouts retain their own history, without a link to a current project.
  function checkoutGroup(path: string) {
    if (!path) return unassigned
    return paths.get(path) ?? { key: 'checkout:' + path, label: path }
  }
  for (const preview of previews) targets.add(preview.name, checkoutGroup(preview.worktree))
  // Successful launches can identify a preview even after it has been destroyed.
  for (const event of events) {
    if (event.ok && event.worktree && (event.action === 'live' || event.action === 'review'))
      targets.add(event.preview, checkoutGroup(event.worktree))
  }

  // The legacy "preview" field holds different kinds of targets depending on the action.
  function owner({ action, worktree, preview }: HistoryEvent) {
    if (worktree) return checkoutGroup(worktree)
    if (!preview) return
    if (previewActions.has(action)) return targets.get(preview)
    if (action.startsWith('container-')) return containers.get(preview)
    if (action.startsWith('vm-')) return vms.get(preview)
    if (action.startsWith('git credentials ')) return checkoutGroup(preview)
    if (action === 'project-create' || action === 'github-create' || action === 'github-push')
      return names.get(preview)
  }

  return events.map(event => {
    const { action } = event
    if (hostActions.has(action) || action.startsWith('vault ') || action.startsWith('integration '))
      return { ...event, group: host }
    return { ...event, group: owner(event) ?? unassigned }
  })
}
