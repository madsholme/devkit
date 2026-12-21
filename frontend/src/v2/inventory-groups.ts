import type { HistoryRow } from './history-groups'
import { historyVerb, home, up, wordsMatch } from '../format'
import type { Checkout, Container, Preview, Repository, VM, Worktree } from '../types'
import type { ProjectInventory } from '../project-inventory'

export type WorktreeRow = Worktree & { repository: string }
export type SecretCheckout = Checkout & { main: boolean; projectPath: string; projectName: string }
export type InventoryRow = SecretCheckout | Container | VM | Preview | WorktreeRow | HistoryRow
export type InventorySection = 'containers' | 'vms' | 'previews' | 'worktrees' | 'history' | 'secrets'

interface Group<T> {
  key: string
  label: string
  path?: string
  rows: T[]
}

function fallback(row: InventoryRow) {
  if ('action' in row) {
    if (row.group?.key.startsWith('checkout:'))
      return { key: row.group.key, label: 'Checkout · ' + home(row.group.label) }
    if (row.group) return row.group
  } else if ('repository' in row && 'path' in row) {
    return { key: 'repo:' + row.repository, label: home(row.repository.replace(/\/\.git$/, '')) }
  } else if ('mode' in row) {
    if (row.project) return { key: 'preview:' + row.project, label: 'Devkit · ' + row.project }
  } else if ('state' in row) {
    if (row.project && !row.project_note) return { key: 'vm:' + row.project, label: row.project }
  } else if ('managed' in row && row.project) {
    // A Compose label can match a Devkit project name without belonging to it.
    const source = row.registered || row.managed ? 'Devkit' : 'Compose'
    return { key: source + ':' + row.project, label: source + ' · ' + row.project }
  }
  return { key: 'unassigned', label: 'Unassigned' }
}

// Keep the global rows and their exact controls. Only resolved associations get project links.
export function inventoryGroups<T extends InventoryRow>(
  rows: T[], projects: ProjectInventory[], section: InventorySection, repositories: Repository[] = []
) {
  const owners = new Map<string, Group<T> | undefined>()
  const branches = new Map<string, string>()
  for (const inventory of projects) {
    if (section === 'history') break
    const { project } = inventory
    const group: Group<T> = {
      key: 'project:' + project.path, label: project.name, path: project.path, rows: [],
    }
    if (section === 'previews' || section === 'worktrees' || section === 'secrets') {
      // A stale or multiply claimed checkout must never link to an arbitrary project.
      for (const { path } of inventory.checkouts) {
        owners.set(path, owners.has(path) ? undefined : group)
      }
      continue
    }
    for (const scoped of inventory[section]) {
      const row = 'vm' in scoped ? scoped.vm : scoped.container
      owners.set(row.id, group)
      if (scoped.checkout?.branch) branches.set(row.id, scoped.checkout.branch)
    }
  }

  // A removed preview checkout may still have a known repository. This is display
  // context only. Preview secrets and other checkout actions keep their exact targets.
  const repositoriesByPath = new Map<string, Group<T>>()
  if (section === 'previews') {
    for (const repo of repositories) {
      const claims = new Set(repo.worktrees.filter(tree => owners.has(tree.path)).map(tree => owners.get(tree.path)))
      const [owner] = claims
      if (repo.path && claims.size === 1 && owner) repositoriesByPath.set(repo.path, owner)
    }
  }

  const groups = new Map<string, Group<T>>()
  for (const row of rows) {
    const identity = 'id' in row ? row.id : 'path' in row ? row.path : row.worktree
    let group = identity ? owners.get(identity) : undefined
    if ('mode' in row && !owners.has(row.worktree)) group = repositoriesByPath.get(row.repository)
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

function running(row: InventoryRow) {
  if ('state' in row) return row.state === 'running'
  return 'status' in row && up(row.status)
}

export function groupSummary(rows: InventoryRow[]) {
  if (rows[0] && 'action' in rows[0]) {
    const failed = rows.filter(row => 'action' in row && !row.ok).length
    return rows.length + (rows.length === 1 ? ' event' : ' events') + ' · ' + failed + ' failed'
  }
  if (rows[0] && 'main' in rows[0])
    return rows.length + (rows.length === 1 ? ' checkout' : ' checkouts')
  if (rows[0] && 'path' in rows[0]) {
    const count = rows.length + (rows.length === 1 ? ' worktree' : ' worktrees')
    const changed = rows.filter(row => 'path' in row && !row.status_unavailable && row.changes > 0).length
    const unknown = rows.filter(row => 'path' in row && row.status_unavailable).length
    return count + ' · ' + changed + ' with changes' + (unknown ? ' · ' + unknown + ' unknown' : '')
  }
  return rows.filter(running).length + ' of ' + rows.length + ' running'
}

export function matchesInventory(
  row: InventoryRow, label: string, branch: string | undefined,
  { query, status, kind, sharing }: { query: string; status: string; kind: string; sharing: string }
) {
  if ('action' in row) {
    return (!status || status === (row.ok ? 'done' : 'failed')) && (!kind || kind === row.by) &&
      wordsMatch(query, [label, row.action, historyVerb(row), row.preview, row.worktree,
        row.by === 'auto' ? 'Automatic' : row.by, row.ok ? 'done' : 'failed'])
  }
  if ('main' in row) {
    return (!status || row.main === (status === 'main')) && (!kind || (kind === 'with') === Boolean(row.previews.length)) &&
      wordsMatch(query, [label, row.branch || 'Detached', row.path, ...row.previews.map(p => p.name)])
  }
  if ('path' in row) {
    const git = row.status_unavailable ? 'unavailable' : row.changes ? 'changed' : 'clean'
    return (!status || status === git) && (!kind || (kind === 'with') === Boolean(row.previews.length)) &&
      wordsMatch(query, [label, row.branch || 'Detached', row.path, row.repository,
        row.subject, row.head, row.upstream, ...row.previews])
  }
  if (status && running(row) !== (status === 'up')) return false
  const fields = [row.name, label, branch]
  if ('mode' in row) {
    return (!sharing || Boolean(row.share) === (sharing === 'shared')) && (!kind || row.mode === kind) &&
      wordsMatch(query, [...fields, row.project, row.mode, row.status, row.branch, row.commit,
        row.head, row.source_branch, row.worktree, row.url, row.share ? 'public shared ' + row.share.url : '',
        ...row.services.flatMap(service => [service.name, service.image])])
  }
  if ('state' in row) {
    return (!kind || row.display.split('+').includes(kind)) &&
      wordsMatch(query, [...fields, row.project || 'Other VMs', row.source, row.display, row.state])
  }
  return (!kind || kind === (row.registered ? 'registered' : row.managed ? 'managed' : 'outside')) &&
    wordsMatch(query, [...fields, row.project, row.preview, row.image, row.id, row.status])
}
