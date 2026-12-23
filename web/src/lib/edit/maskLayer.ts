import { paintMask, type Mask, type MaskStroke } from './background'

/** 되돌리기용으로 들고 있을 마스크 수 (한 장에 3~4MB). 더 되돌리면 처음부터 다시 칠합니다. */
const KEEP = 12

/** 인물 찾기 결과 위에 브러시 획을 입힌 마스크. 앞부분이 같으면 달라진 획만 다시 칠합니다. */
export class MaskLayer {
  private base: Mask
  private applied: Array<{ stroke: MaskStroke; mask: Mask | null }> = []

  constructor(base: Mask) {
    this.base = base
  }

  sync(strokes: MaskStroke[]): Mask {
    let same = 0
    while (same < strokes.length && this.applied[same]?.stroke === strokes[same]) same++
    this.applied.length = Math.min(this.applied.length, same)
    let from = same
    while (from > 0 && !this.applied[from - 1].mask) from--
    let mask = from > 0 ? this.applied[from - 1].mask! : this.base
    for (let i = from; i < strokes.length; i++) {
      mask = paintMask(mask, strokes[i])
      this.applied[i] = { stroke: strokes[i], mask }
    }
    for (let i = 0; i < this.applied.length - KEEP; i++) this.applied[i].mask = null
    return mask
  }
}
