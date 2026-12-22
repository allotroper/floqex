import { keyAppIDs, sameGrants, type ApiKey, type KeyInput, type ReleasedAgent } from '@/api/apiManagement'

// Empty rows confer no permissions and are never sent to the server.
export type GrantRows = Record<string, string[]>
export interface GrantDraft {
  allApps: boolean
  scopes: string[]
  rows: GrantRows
}

type GrantTarget = { id: string; mode: ReleasedAgent['mode'] | undefined }

export function applicable(app: GrantTarget, scope: string) {
  return scope !== 'runs:approve' || app.mode !== 'workflow'
}

export function initialGrants(apps: ReleasedAgent[], row?: ApiKey): GrantDraft {
  const available = new Map(apps.map(app => [app.id, app]))
  const rows: GrantRows = {}
  if (row) {
    for (const id of keyAppIDs(row)) {
      const app = available.get(id)
      if (!app) continue
      const scopes = (row.app_scopes?.[id] ?? row.scopes).filter(scope => applicable(app, scope))
      if (scopes.length) rows[id] = scopes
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

export function fullySelected(rows: GrantRows, apps: GrantTarget[], scopes: string[]) {
  return apps.length > 0 && apps.every(app => scopes.every(scope => !applicable(app, scope) || rows[app.id]?.includes(scope)))
}

// Cells, rows, columns and filtered results use the same selection behavior.
export function toggleRows(rows: GrantRows, apps: GrantTarget[], scopes: string[]): GrantRows {
  const clear = fullySelected(rows, apps, scopes)
  const next = { ...rows }
  for (const app of apps) {
    const { id } = app
    const grants = new Set(rows[id])
    for (const scope of scopes) {
      if (!applicable(app, scope)) continue
      if (clear) grants.delete(scope)
      else grants.add(scope)
    }
    if (grants.size) next[id] = [...grants]
    else delete next[id]
  }
  return next
}
