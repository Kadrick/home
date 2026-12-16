import { useSyncExternalStore } from 'react'

/** CSS 미디어 쿼리가 맞는지. matchMedia 가 없는 곳(테스트 등)에서는 false 입니다. */
export function useMediaQuery(query: string): boolean {
  const mql = () =>
    typeof window !== 'undefined' && typeof window.matchMedia === 'function'
      ? window.matchMedia(query)
      : null
  return useSyncExternalStore(
    (onChange) => {
      const m = mql()
      m?.addEventListener('change', onChange)
      return () => m?.removeEventListener('change', onChange)
    },
    () => mql()?.matches ?? false,
    () => false,
  )
}

/** 왼쪽 막대가 생기는 폭 (태블릿 이상). Layout.module.css 와 같은 값. */
export const SIDEBAR_QUERY = '(min-width: 48rem)'
/** 사이드바를 펼칠 수 있는 폭 (데스크톱). */
export const DESKTOP_QUERY = '(min-width: 80rem)'
