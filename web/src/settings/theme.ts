import { useSyncExternalStore } from 'react'

export type ThemePref = 'system' | 'light' | 'dark'
export type Theme = 'light' | 'dark'
export const THEME_PREFS: readonly ThemePref[] = ['system', 'light', 'dark']

export const THEME_KEY = 'home-theme'
/** 브라우저 주소창·상태 표시줄 색. global.css 의 --room 과 맞춥니다. */
export const THEME_COLOR: Record<Theme, string> = { dark: '#111111', light: '#f5f5f5' }

const listeners = new Set<() => void>()

function readPref(): ThemePref {
  try {
    const saved = localStorage.getItem(THEME_KEY)
    if (saved === 'light' || saved === 'dark' || saved === 'system') return saved
  } catch {
    // 저장소를 못 쓰면 시스템 설정을 따릅니다.
  }
  return 'system'
}

function systemQuery(): MediaQueryList | null {
  return typeof window !== 'undefined' && typeof window.matchMedia === 'function'
    ? window.matchMedia('(prefers-color-scheme: light)')
    : null
}

/** 사진을 보는 앱이라 시스템 설정을 모를 때는 어둡게 시작합니다. */
export function resolveTheme(
  pref: ThemePref,
  systemLight = systemQuery()?.matches ?? false,
): Theme {
  if (pref === 'system') return systemLight ? 'light' : 'dark'
  return pref
}

let pref: ThemePref = readPref()
let snapshot = { pref, theme: resolveTheme(pref) }

function apply() {
  snapshot = { pref, theme: resolveTheme(pref) }
  if (typeof document !== 'undefined') {
    const root = document.documentElement
    root.dataset.theme = snapshot.theme
    root.style.colorScheme = snapshot.theme
    document
      .querySelector('meta[name="theme-color"]')
      ?.setAttribute('content', THEME_COLOR[snapshot.theme])
  }
  listeners.forEach((fn) => fn())
}

apply()
systemQuery()?.addEventListener?.('change', () => {
  if (pref === 'system') apply()
})

export function setThemePref(next: ThemePref) {
  pref = next
  try {
    localStorage.setItem(THEME_KEY, next)
  } catch {
    // 이번 화면에서만 바뀝니다.
  }
  apply()
}

/** 다음 설정으로 돌립니다: 시스템 → 밝게 → 어둡게 → 시스템 */
export function nextThemePref(current: ThemePref): ThemePref {
  return THEME_PREFS[(THEME_PREFS.indexOf(current) + 1) % THEME_PREFS.length]
}

function subscribe(fn: () => void) {
  listeners.add(fn)
  return () => listeners.delete(fn)
}

const get = () => snapshot

export function useTheme() {
  return useSyncExternalStore(subscribe, get, get)
}
