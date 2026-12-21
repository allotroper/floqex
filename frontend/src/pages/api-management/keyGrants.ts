import { keyAppIDs, sameGrants, type ApiKey, type KeyInput, type ReleasedAgent } from '@/api/apiManagement'

// Empty rows confer no permissions and are never sent to the server.
export type GrantRows = Record<string, string[]>
export interface GrantDraft {
  allApps: boolean
  scopes: string[]
  rows: GrantRows
}

export function initialGrants(apps: ReleasedAgent[], row?: ApiKey): GrantDraft {
  const available = new Set(apps.map(app => app.id))
  const rows: GrantRows = {}
  if (row) {
    for (const id of keyAppIDs(row)) {
      if (available.has(id)) rows[id] = row.app_scopes?.[id] ?? row.scopes
    }
  }
  return { allApps: row ? row.all_apps === true : true, scopes: row?.scopes ?? [], rows }
}

export function grantFields(allApps: boolean, scopes: string[], rows: GrantRows): Omit<KeyInput, 'name' | 'enabled'> {
  if (allApps) return { all_apps: true, scopes, app_ids: [] }
  // A shared selection can still use the original allowlist format. Selecting
  // every visible agent must not grant access to future releases.
  const ids = Object.keys(rows)
  const first = rows[ids[0]]
  if (ids.length && ids.every(id => sameGrants(first, rows[id]))) {
    return { all_apps: false, scopes: first, app_ids: ids }
  }
  return { all_apps: false, scopes: [], app_ids: [], app_scopes: rows }
}

// Cells, rows, columns and filtered results use the same selection behavior.
export function toggleRows(rows: GrantRows, ids: string[], scopes: string[]): GrantRows {
  const clear = ids.every(id => scopes.every(scope => rows[id]?.includes(scope)))
  const next = { ...rows }
  for (const id of ids) {
    const grants = new Set(rows[id])
    for (const scope of scopes) {
      if (clear) grants.delete(scope)
      else grants.add(scope)
    }
    if (grants.size) next[id] = [...grants]
    else delete next[id]
  }
  return next
}
