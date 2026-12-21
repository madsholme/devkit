import type { Container, VM } from '../types'
import type { ProjectInventory } from '../project-inventory'

interface Group<T> {
  key: string
  label: string
  path?: string
  rows: T[]
}

function fallback(row: Container | VM) {
  if ('state' in row) {
    if (row.project && !row.project_note) return { key: 'vm:' + row.project, label: row.project }
  } else if (row.project) {
    // A Compose label can match a Devkit project name without belonging to it.
    const source = row.registered || row.managed ? 'Devkit' : 'Compose'
    return { key: source + ':' + row.project, label: source + ' · ' + row.project }
  }
  return { key: 'unassigned', label: 'Unassigned' }
}

// Keep the global rows and their exact controls. Only resolved associations get project links.
export function inventoryGroups<T extends Container | VM>(
  rows: T[], projects: ProjectInventory[], section: 'containers' | 'vms'
) {
  const owners = new Map<string, Group<T>>()
  const branches = new Map<string, string>()
  for (const inventory of projects) {
    const { project } = inventory
    const group: Group<T> = {
      key: 'project:' + project.path, label: project.name, path: project.path, rows: [],
    }
    for (const scoped of inventory[section]) {
      const row = 'vm' in scoped ? scoped.vm : scoped.container
      owners.set(row.id, group)
      if (scoped.checkout?.branch) branches.set(row.id, scoped.checkout.branch)
    }
  }

  const groups = new Map<string, Group<T>>()
  for (const row of rows) {
    let group = owners.get(row.id)
    if (!group) {
      const info = fallback(row)
      group = groups.get(info.key) ?? { ...info, rows: [] }
    }
    group.rows.push(row)
    groups.set(group.key, group)
  }

  const rank = (group: Group<T>) => group.path ? 0 : group.key === 'unassigned' ? 2 : 1
  const sorted = [...groups.values()].sort((a, b) => rank(a) - rank(b) || a.label.localeCompare(b.label))
  return { groups: sorted, branches }
}
