import { describe, expect, it } from 'vitest'
import { emptyMask, paintMask, type MaskStroke } from './background'
import { MaskLayer } from './maskLayer'

const stroke = (i: number): MaskStroke => ({
  tool: (['subject', 'background', 'erase'] as const)[i % 3],
  points: [[(i % 7) / 7, (i % 5) / 5]],
  radius: 0.2,
})
const fresh = (strokes: MaskStroke[]) => strokes.reduce(paintMask, emptyMask(40, 30))

describe('MaskLayer', () => {
  it('더 칠하거나 많이 되돌려도 처음부터 칠한 것과 같다', () => {
    const all = Array.from({ length: 30 }, (_, i) => stroke(i))
    const layer = new MaskLayer(emptyMask(40, 30))
    for (const n of [1, 2, 30, 29, 3, 0, 5]) {
      expect(layer.sync(all.slice(0, n)).data).toEqual(fresh(all.slice(0, n)).data)
    }
    const other = [...all.slice(0, 3), stroke(100)]
    expect(layer.sync(other).data).toEqual(fresh(other).data)
  })

  it('획이 그대로면 같은 마스크를 돌려준다', () => {
    const layer = new MaskLayer(emptyMask(40, 30))
    const strokes = [stroke(0)]
    expect(layer.sync(strokes)).toBe(layer.sync(strokes))
  })
})
