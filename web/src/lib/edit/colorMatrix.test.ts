import { describe, expect, it } from 'vitest'
import {
  applyMatrix,
  applyToPixels,
  colorMatrix,
  svgMatrixValues,
  ZERO_ADJUST,
} from './colorMatrix'

describe('colorMatrix', () => {
  it('0 이면 아무것도 바꾸지 않는다', () => {
    const out = applyMatrix(colorMatrix(ZERO_ADJUST), [0.1, 0.5, 0.9])
    out.forEach((v, i) => expect(v).toBeCloseTo([0.1, 0.5, 0.9][i], 9))
  })

  // 서버(backend/internal/imageedit/imageedit_test.go TestMatrixSharedVector)와 같은 값.
  it('서버와 같은 결과를 낸다', () => {
    const cm = colorMatrix({ brightness: 0.2, contrast: 0.3, saturation: -0.4, warmth: 0.5 })
    const out = applyMatrix(cm, [0.2, 0.5, 0.8])
    expect(out[0]).toBeCloseTo(0.299706, 6)
    expect(out[1]).toBeCloseTo(0.539946, 6)
    expect(out[2]).toBeCloseTo(0.728706, 6)
  })

  it('0~1 밖으로 나가면 자른다', () => {
    const out = applyMatrix(
      colorMatrix({ ...ZERO_ADJUST, brightness: 1, contrast: 1 }),
      [0.9, 0.05, 0.5],
    )
    expect(out[0]).toBe(1)
    expect(out[1]).toBe(0)
  })

  it('SVG feColorMatrix 값은 4x5 이고 알파는 그대로 둔다', () => {
    const values = svgMatrixValues(ZERO_ADJUST).split(' ').map(Number)
    expect(values).toEqual([1, 0, 0, 0, 0, 0, 1, 0, 0, 0, 0, 0, 1, 0, 0, 0, 0, 0, 1, 0])
    const warm = svgMatrixValues({ ...ZERO_ADJUST, warmth: 1 })
      .split(' ')
      .map(Number)
    expect(warm[0]).toBeCloseTo(1.2)
    expect(warm[12]).toBeCloseTo(0.8)
  })

  it('픽셀 배열에 제자리에서 적용한다 (알파는 그대로)', () => {
    const data = new Uint8ClampedArray([100, 100, 100, 77, 250, 10, 0, 255])
    applyToPixels(data, { ...ZERO_ADJUST, brightness: 0.2 })
    expect(Array.from(data)).toEqual([110, 110, 110, 77, 255, 11, 0, 255])
  })
})
