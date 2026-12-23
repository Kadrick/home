import { useCallback, useState } from 'react'
import type { RetouchStroke, RetouchTool } from '../../api/types'
import type { Point } from './retouch'
import { useBrush, type BrushSetting } from './useBrush'
import { FIT } from './zoom'

export const DEFAULT_BRUSH: Record<RetouchTool, BrushSetting> = {
  heal: { size: 32, strength: 100 },
  clone: { size: 45, strength: 100 },
  smooth: { size: 74, strength: 60 },
}

/** 리터치 탭의 상태: 브러시에 복제 도장이 가져올 곳과 "전 보기"를 더한 것 */
export function useRetouch() {
  const brush = useBrush<RetouchTool, RetouchStroke>('heal', DEFAULT_BRUSH)
  const { tool, clear, setHand, setZoom } = brush
  // 복제 도장: 가져올 곳(원본 좌표)과, 첫 획에서 정해지는 거리
  const [cloneFrom, setCloneFrom] = useState<Point | null>(null)
  const [cloneOffset, setCloneOffset] = useState<Point | null>(null)
  const [picking, setPicking] = useState(false)
  const [before, setBefore] = useState(false)

  const pickSource = useCallback((p: Point) => {
    setCloneFrom(p)
    setCloneOffset(null)
    setPicking(false)
  }, [])
  const reset = useCallback(() => {
    clear()
    setCloneFrom(null)
    setCloneOffset(null)
    setPicking(false)
    setHand(false)
    setBefore(false)
    setZoom(FIT)
  }, [clear, setHand, setZoom])

  return {
    ...brush,
    cloneFrom,
    cloneOffset,
    setCloneOffset,
    pickSource,
    /** 다음에 누르는 자리가 복제 도장이 가져올 곳이 됩니다 */
    picking: tool === 'clone' && (picking || cloneFrom === null),
    setPicking,
    before,
    setBefore,
    reset,
  }
}

export type Retouch = ReturnType<typeof useRetouch>
