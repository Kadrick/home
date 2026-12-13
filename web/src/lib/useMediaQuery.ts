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

/** Layout.module.css 의 넓은 화면 기준(56rem)과 같습니다. */
export const WIDE_QUERY = '(min-width: 56rem)'
