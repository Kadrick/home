// 사진 위에 칠하는 도구(리터치, 배경 마스크)가 함께 쓰는 상태: 도구, 브러시, 획과 되돌리기, 확대.

import { useCallback, useState } from 'react'
import { FIT, type Zoom } from './zoom'

const MIN_RADIUS = 0.002
const MAX_RADIUS = 0.12

/** 브러시 크기 1~100 → 긴 변에 대한 반지름 비율. 작은 잡티를 고르기 쉽게 로그 눈금입니다. */
export const sizeToRadius = (size: number) =>
  MIN_RADIUS * (MAX_RADIUS / MIN_RADIUS) ** ((size - 1) / 99)

export interface BrushSetting {
  /** 1~100 */
  size: number
  /** 1~100 */
  strength: number
}

/** first 는 처음 고를 도구, defaults 는 도구마다의 처음 브러시입니다. */
export function useBrush<T extends string, S>(first: T, defaults: Record<T, BrushSetting>) {
  const [tool, setTool] = useState<T>(first)
  const [brushes, setBrushes] = useState(defaults)
  const [history, setHistory] = useState<{ strokes: S[]; undone: S[] }>({ strokes: [], undone: [] })
  const [hand, setHand] = useState(false)
  const [zoom, setZoom] = useState<Zoom>(FIT)

  const add = useCallback((stroke: S) => {
    setHistory((h) => ({ strokes: [...h.strokes, stroke], undone: [] }))
  }, [])
  const undo = useCallback(() => {
    setHistory((h) =>
      h.strokes.length
        ? { strokes: h.strokes.slice(0, -1), undone: [...h.undone, h.strokes.at(-1)!] }
        : h,
    )
  }, [])
  const redo = useCallback(() => {
    setHistory((h) =>
      h.undone.length
        ? { strokes: [...h.strokes, h.undone.at(-1)!], undone: h.undone.slice(0, -1) }
        : h,
    )
  }, [])
  const clear = useCallback(() => setHistory({ strokes: [], undone: [] }), [])
  const setBrush = useCallback((of: T, change: Partial<BrushSetting>) => {
    setBrushes((b) => ({ ...b, [of]: { ...b[of], ...change } }))
  }, [])

  return {
    tool,
    setTool,
    brush: brushes[tool],
    setBrush,
    strokes: history.strokes,
    canRedo: history.undone.length > 0,
    add,
    undo,
    redo,
    clear,
    hand,
    setHand,
    zoom,
    setZoom,
  }
}

export type Brush<T extends string = string, S = unknown> = ReturnType<typeof useBrush<T, S>>
