import { useRef, useState } from 'react'
import type { Media } from '../api'

/**
 * 보관함에서 여러 개 고르기. items 는 화면에 보이는 순서입니다.
 * 고른 뒤 필터를 바꾸면 화면에 없는 항목은 세지 않습니다 (안 보이는 것을 지우는 일이 없게).
 */
export function useSelection(items: Media[]) {
  const [active, setActive] = useState(false)
  const [ids, setIds] = useState<ReadonlySet<string>>(new Set())
  const anchor = useRef<string | null>(null)

  const set = (list: Media[], on: boolean) =>
    setIds((prev) => {
      const next = new Set(prev)
      for (const m of list) {
        if (on) next.add(m.id)
        else next.delete(m.id)
      }
      return next
    })

  return {
    active,
    selected: items.filter((m) => ids.has(m.id)),
    has: (media: Media) => ids.has(media.id),
    set,
    /** 하나를 켜고 끕니다. range(Shift)면 마지막에 누른 것부터 여기까지 모두 같은 상태로 만듭니다. */
    toggle: (media: Media, range: boolean) => {
      const on = !ids.has(media.id)
      const to = items.findIndex((m) => m.id === media.id)
      const from = range ? items.findIndex((m) => m.id === anchor.current) : -1
      set(from < 0 ? [media] : items.slice(Math.min(from, to), Math.max(from, to) + 1), on)
      anchor.current = media.id
    },
    /** 고른 것을 list 만 남깁니다. */
    keep: (list: Media[]) => setIds(new Set(list.map((m) => m.id))),
    start: () => setActive(true),
    stop: () => {
      setActive(false)
      setIds(new Set())
      anchor.current = null
    },
  }
}

export type Selection = ReturnType<typeof useSelection>
