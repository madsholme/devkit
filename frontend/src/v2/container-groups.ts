import type { Container } from '../types'
import type { ProjectInventory } from '../project-inventory'

export interface ContainerGroup {
  key: string
  label: string
  path?: string
  containers: Container[]
}

// Only the global inventory supplies rows and controls. Project data adds context by full ID.
export function containerGroups(containers: Container[], projects: ProjectInventory[]) {
  const owners = new Map<string, ContainerGroup>()
  const branches = new Map<string, string>()
  for (const { project, containers: scoped } of projects) {
    const group: ContainerGroup = {
      key: 'project:' + project.path, label: project.name, path: project.path, containers: [],
    }
    for (const { container, checkout } of scoped) {
      owners.set(container.id, group)
      if (checkout?.branch) branches.set(container.id, checkout.branch)
    }
  }

  const groups = new Map<string, ContainerGroup>()
  for (const container of containers) {
    let group = owners.get(container.id)
    if (!group) {
      // A Compose label can match a Devkit project name without belonging to it.
      const source = container.registered || container.managed ? 'Devkit' : 'Compose'
      const key = container.project ? source + ':' + container.project : 'unassigned'
      const label = container.project ? source + ' · ' + container.project : 'Unassigned'
      group = groups.get(key) ?? { key, label, containers: [] }
    }
    group.containers.push(container)
    groups.set(group.key, group)
  }

  const rank = (group: ContainerGroup) => group.path ? 0 : group.key === 'unassigned' ? 2 : 1
  const sorted = [...groups.values()].sort((a, b) => rank(a) - rank(b) || a.label.localeCompare(b.label))
  return { groups: sorted, branches }
}
