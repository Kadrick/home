import type { RetouchStroke } from '../../api/types'
import { canAddStroke, roundRatio, type Point } from '../../lib/edit/retouch'
import type { Retouch } from '../../lib/edit/useRetouch'
import { BrushOverlay, type BrushPlace } from './BrushOverlay'

interface Props extends BrushPlace {
  retouch: Retouch
  /** 잡티를 덮을 자리 찾기 */
  findOffset: (stroke: Pick<RetouchStroke, 'points' | 'radius'>) => Point
}

/** 사진 위의 리터치 브러시 */
export function RetouchOverlay({ retouch, findOffset, ...place }: Props) {
  const { tool, brush, cloneFrom, cloneOffset, picking } = retouch

  // 첫 획을 시작한 자리와 고른 자리의 거리를 다음 획에도 그대로 씁니다.
  const cloneOffsetFor = (start: Point): Point | null =>
    cloneOffset ??
    (cloneFrom && [roundRatio(cloneFrom[0] - start[0]), roundRatio(cloneFrom[1] - start[1])])

  const commit = (points: Point[], radius: number) => {
    if (!canAddStroke(retouch.strokes)) return
    const stroke: RetouchStroke = {
      tool,
      points,
      radius: roundRatio(radius),
      strength: brush.strength / 100,
    }
    if (tool === 'heal') stroke.offset = findOffset(stroke)
    if (tool === 'clone') {
      stroke.offset = cloneOffsetFor(points[0]) ?? undefined
      if (!cloneOffset) retouch.setCloneOffset(stroke.offset ?? null)
    }
    retouch.setBefore(false)
    retouch.add(stroke)
  }

  // 칠하는 중에는 첫 자리에서 정해진 거리를 따라갑니다.
  const cloneMark = (cursor: Point | null, start: Point | null): Point | null => {
    if (picking) return null
    const offset = cursor && (cloneOffset || start) && cloneOffsetFor(start ?? cursor)
    return offset ? [cursor[0] + offset[0], cursor[1] + offset[1]] : cloneFrom
  }

  const clone = tool === 'clone'
  return (
    <BrushOverlay
      {...place}
      brush={retouch}
      label="리터치할 사진"
      onStroke={commit}
      picking={picking}
      onPick={clone ? retouch.pickSource : undefined}
      companion={clone ? cloneMark : undefined}
    />
  )
}
