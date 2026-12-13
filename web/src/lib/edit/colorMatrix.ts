// 색 보정 계산식. 서버(backend/internal/imageedit/recipe.go 의 Adjust.Matrix)와 똑같아야
// 미리보기와 저장한 편집본의 색이 같습니다. 바꿀 때는 양쪽 테스트의 공용 값도 함께 바꾸세요.

import type { EditAdjust } from '../../api/types'

const WARMTH_GAIN = 0.2
const BRIGHTNESS_GAIN = 0.5

export interface ColorMatrix {
  /** 3x3, 행 우선 */
  m: number[][]
  offset: number[]
}

export const ZERO_ADJUST: EditAdjust = { brightness: 0, contrast: 0, saturation: 0, warmth: 0 }

export function isZeroAdjust(a: EditAdjust) {
  return a.brightness === 0 && a.contrast === 0 && a.saturation === 0 && a.warmth === 0
}

/** 색온도 → 밝기(곱) → 대비(0.5 기준) → 채도(CSS saturate 와 같은 식) 를 행렬 하나로 합칩니다. */
export function colorMatrix(a: EditAdjust): ColorMatrix {
  const gain = [1 + WARMTH_GAIN * a.warmth, 1, 1 - WARMTH_GAIN * a.warmth]
  const m = 1 + BRIGHTNESS_GAIN * a.brightness
  const k = 1 + a.contrast
  const s = 1 + a.saturation
  const sat = [
    [0.213 + 0.787 * s, 0.715 - 0.715 * s, 0.072 - 0.072 * s],
    [0.213 - 0.213 * s, 0.715 + 0.285 * s, 0.072 - 0.072 * s],
    [0.213 - 0.213 * s, 0.715 - 0.715 * s, 0.072 + 0.928 * s],
  ]
  return {
    m: sat.map((row) => row.map((v, j) => k * m * v * gain[j])),
    offset: [0.5 * (1 - k), 0.5 * (1 - k), 0.5 * (1 - k)],
  }
}

/** 0~1 RGB 한 점에 적용합니다 (결과는 0~1 로 자름). */
export function applyMatrix(cm: ColorMatrix, rgb: [number, number, number]): number[] {
  return cm.m.map((row, i) => {
    const v = cm.offset[i] + row[0] * rgb[0] + row[1] * rgb[1] + row[2] * rgb[2]
    return Math.min(1, Math.max(0, v))
  })
}

/** SVG feColorMatrix 의 values (4x5). color-interpolation-filters="sRGB" 와 함께 씁니다. */
export function svgMatrixValues(a: EditAdjust): string {
  const { m, offset } = colorMatrix(a)
  const r = (v: number) => Number(v.toFixed(5))
  return [...m.flatMap((row, i) => [...row.map(r), 0, r(offset[i])]), ...[0, 0, 0, 1, 0]].join(' ')
}

/** canvas ImageData(RGBA 0~255) 에 제자리에서 적용합니다. */
export function applyToPixels(data: Uint8ClampedArray, a: EditAdjust) {
  const { m, offset } = colorMatrix(a)
  const o = offset.map((v) => v * 255)
  for (let i = 0; i < data.length; i += 4) {
    const r = data[i]
    const g = data[i + 1]
    const b = data[i + 2]
    data[i] = o[0] + m[0][0] * r + m[0][1] * g + m[0][2] * b
    data[i + 1] = o[1] + m[1][0] * r + m[1][1] * g + m[1][2] * b
    data[i + 2] = o[2] + m[2][0] * r + m[2][1] * g + m[2][2] * b
  }
}
