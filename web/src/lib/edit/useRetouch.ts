import { useCallback, useState } from 'react'
import type { RetouchStroke, RetouchTool } from '../../api/types'
import type { Point } from './retouch'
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

export const DEFAULT_BRUSH: Record<RetouchTool, BrushSetting> = {
  heal: { size: 32, strength: 100 },
  clone: { size: 45, strength: 100 },
  smooth: { size: 74, strength: 60 },
}

/** 리터치 탭의 상태: 고른 도구, 브러시, 획 목록과 되돌리기, 확대 */
export function useRetouch() {
  const [tool, setTool] = useState<RetouchTool>('heal')
  const [brushes, setBrushes] = useState(DEFAULT_BRUSH)
  const [history, setHistory] = useState<{ strokes: RetouchStroke[]; undone: RetouchStroke[] }>({
    strokes: [],
    undone: [],
  })
  // 복제 도장: 가져올 곳(원본 좌표)과, 첫 획에서 정해지는 거리
  const [cloneFrom, setCloneFrom] = useState<Point | null>(null)
  const [cloneOffset, setCloneOffset] = useState<Point | null>(null)
  const [picking, setPicking] = useState(false)
  const [hand, setHand] = useState(false)
  const [zoom, setZoom] = useState<Zoom>(FIT)
  const [before, setBefore] = useState(false)

  const add = useCallback((stroke: RetouchStroke) => {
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
  const setBrush = useCallback((of: RetouchTool, change: Partial<BrushSetting>) => {
    setBrushes((b) => ({ ...b, [of]: { ...b[of], ...change } }))
  }, [])
  const pickSource = useCallback((p: Point) => {
    setCloneFrom(p)
    setCloneOffset(null)
    setPicking(false)
  }, [])
  const reset = useCallback(() => {
    setHistory({ strokes: [], undone: [] })
    setCloneFrom(null)
    setCloneOffset(null)
    setPicking(false)
    setHand(false)
    setBefore(false)
    setZoom(FIT)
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
    cloneFrom,
    cloneOffset,
    setCloneOffset,
    pickSource,
    /** 다음에 누르는 자리가 복제 도장이 가져올 곳이 됩니다 */
    picking: tool === 'clone' && (picking || cloneFrom === null),
    setPicking,
    hand,
    setHand,
    zoom,
    setZoom,
    before,
    setBefore,
    reset,
  }
}

export type Retouch = ReturnType<typeof useRetouch>
