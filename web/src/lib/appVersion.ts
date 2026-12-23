import { useSyncExternalStore } from 'react'

export interface AppVersionState {
  currentVersion: string | null
  currentBuildId: string | null
  latestVersion: string | null
  latestBuildId: string | null
  updateAvailable: boolean
  dismissed: boolean
}

function readMeta(name: string): string | null {
  if (typeof document === 'undefined') return null
  const el = document.querySelector(`meta[name="${name}"]`)
  const val = el?.getAttribute('content')?.trim()
  return val ? val : null
}

let state: AppVersionState = {
  currentVersion: readMeta('kibinotes-version'),
  currentBuildId: readMeta('kibinotes-build'),
  latestVersion: null,
  latestBuildId: null,
  updateAvailable: false,
  dismissed: false,
}

const listeners = new Set<() => void>()
const beforeReloadFlushers = new Set<() => Promise<void> | void>()

function emit() {
  for (const listener of listeners) {
    listener()
  }
}

function subscribe(listener: () => void): () => void {
  listeners.add(listener)
  return () => {
    listeners.delete(listener)
  }
}

function getSnapshot(): AppVersionState {
  return state
}

export function reportServerVersion(info: {
  version?: string | null
  buildId?: string | null
}): void {
  const version = info.version?.trim() || null
  const buildId = info.buildId?.trim() || null

  let changed = false
  let next = state

  if (version && !next.currentVersion) {
    next = { ...next, currentVersion: version }
    changed = true
  }

  if (buildId) {
    if (!next.currentBuildId) {
      next = { ...next, currentBuildId: buildId }
      changed = true
    } else if (buildId !== next.currentBuildId) {
      const isNewerBuild = buildId !== next.latestBuildId
      const nextLatestVersion = version ?? next.latestVersion
      if (!next.updateAvailable || isNewerBuild || nextLatestVersion !== next.latestVersion) {
        next = {
          ...next,
          updateAvailable: true,
          latestBuildId: buildId,
          latestVersion: nextLatestVersion,
          dismissed: isNewerBuild ? false : next.dismissed,
        }
        changed = true
      }
    }
  }

  if (changed) {
    state = next
    emit()
  }
}

export function markUpdateAvailable(latestVersion?: string | null): void {
  const version = latestVersion?.trim() || state.latestVersion
  if (state.updateAvailable && !state.dismissed && version === state.latestVersion) {
    return
  }
  state = {
    ...state,
    updateAvailable: true,
    latestVersion: version,
    dismissed: false,
  }
  emit()
}

export function dismissUpdateToast(): void {
  if (state.dismissed) return
  state = { ...state, dismissed: true }
  emit()
}

const CHECK_THROTTLE_MS = 60_000
let lastCheckAt = 0
let inFlightCheck: Promise<void> | null = null

export async function checkForAppUpdate(force = false): Promise<void> {
  if (typeof fetch === 'undefined') return
  const now = Date.now()
  if (!force && now - lastCheckAt < CHECK_THROTTLE_MS) return
  if (inFlightCheck) return inFlightCheck

  lastCheckAt = now
  inFlightCheck = (async () => {
    try {
      const res = await fetch('/api/health', {
        cache: 'no-store',
        credentials: 'same-origin',
      })
      const headerVersion = res.headers.get('X-Kibinotes-Version')
      const headerBuildId = res.headers.get('X-Kibinotes-Build')
      let bodyVersion: string | null = null
      let bodyBuildId: string | null = null
      try {
        const data = (await res.json()) as { version?: string; buildId?: string }
        if (typeof data?.version === 'string') bodyVersion = data.version
        if (typeof data?.buildId === 'string') bodyBuildId = data.buildId
      } catch {
        // ignore non-JSON body
      }
      reportServerVersion({
        version: bodyVersion ?? headerVersion,
        buildId: bodyBuildId ?? headerBuildId,
      })
    } catch {
      // ignore offline/transient network failures
    } finally {
      inFlightCheck = null
    }
  })()

  return inFlightCheck
}

export function registerBeforeReloadFlush(fn: () => Promise<void> | void): () => void {
  beforeReloadFlushers.add(fn)
  return () => {
    beforeReloadFlushers.delete(fn)
  }
}

export async function reloadForUpdate(): Promise<void> {
  if (beforeReloadFlushers.size > 0) {
    const flushes = Array.from(beforeReloadFlushers).map((fn) =>
      Promise.resolve().then(() => fn()),
    )
    await Promise.race([
      Promise.allSettled(flushes),
      new Promise<void>((resolve) => {
        window.setTimeout(resolve, 2000)
      }),
    ])
  }
  window.location.reload()
}

export function useAppVersion(): AppVersionState {
  return useSyncExternalStore(subscribe, getSnapshot, getSnapshot)
}
