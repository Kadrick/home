import { useState } from 'react'

/** localStorage 에 기억하는 작은 화면 설정 (보기 방식 등). 저장이 막혀 있어도 동작합니다. */
export function useStoredState<T extends string>(key: string, initial: T, allowed: readonly T[]) {
  const [value, setValue] = useState<T>(() => {
    try {
      const saved = localStorage.getItem(key)
      return saved && (allowed as readonly string[]).includes(saved) ? (saved as T) : initial
    } catch {
      return initial
    }
  })
  const update = (next: T) => {
    setValue(next)
    try {
      localStorage.setItem(key, next)
    } catch {
      // 저장하지 못해도 이번 화면에서는 바뀐 값으로 보여줍니다.
    }
  }
  return [value, update] as const
}
