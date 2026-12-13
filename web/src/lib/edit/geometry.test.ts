import { describe, expect, it } from 'vitest'
import type { EditCrop } from '../../api/types'
import {
  fitAspect,
  flipCropH,
  FULL_CROP,
  MIN_CROP,
  moveCrop,
  resizeCrop,
  rotateCropCCW,
  rotateCropCW,
  rotatedSize,
  toRecipe,
} from './geometry'
import { ZERO_ADJUST } from './colorMatrix'

const crop: EditCrop = { x: 0.1, y: 0.2, width: 0.3, height: 0.5 }

function expectCrop(got: EditCrop, want: EditCrop) {
  expect(got.x).toBeCloseTo(want.x, 9)
  expect(got.y).toBeCloseTo(want.y, 9)
  expect(got.width).toBeCloseTo(want.width, 9)
  expect(got.height).toBeCloseTo(want.height, 9)
}

describe('자르기 영역', () => {
  it('회전한 크기', () => {
    expect(rotatedSize(400, 300, 90)).toEqual({ width: 300, height: 400 })
    expect(rotatedSize(400, 300, 180)).toEqual({ width: 400, height: 300 })
  })

  it('사진을 돌리면 영역도 같이 돈다', () => {
    // 시계 방향 90°: 왼쪽 위 → 오른쪽 위
    expectCrop(rotateCropCW(crop), { x: 0.3, y: 0.1, width: 0.5, height: 0.3 })
    expectCrop(rotateCropCCW(rotateCropCW(crop)), crop)
    expectCrop(rotateCropCW(rotateCropCW(rotateCropCW(rotateCropCW(crop)))), crop)
    expectCrop(flipCropH(crop), { x: 0.6, y: 0.2, width: 0.3, height: 0.5 })
    expectCrop(flipCropH(flipCropH(crop)), crop)
  })

  it('옮겨도 사진 밖으로 나가지 않는다', () => {
    expectCrop(moveCrop(crop, 0.1, 0.1), { ...crop, x: 0.2, y: 0.3 })
    expectCrop(moveCrop(crop, 5, -5), { ...crop, x: 0.7, y: 0 })
  })

  it('모서리를 끌면 반대쪽 모서리는 고정된다', () => {
    expectCrop(resizeCrop(crop, 'se', 0.1, 0.1, null, 1), { ...crop, width: 0.4, height: 0.6 })
    expectCrop(resizeCrop(crop, 'nw', -0.05, -0.1, null, 1), {
      x: 0.05,
      y: 0.1,
      width: 0.35,
      height: 0.6,
    })
    // 너무 작아지거나 밖으로 나가지 않는다
    const tiny = resizeCrop(crop, 'se', -1, -1, null, 1)
    expect(tiny.width).toBe(MIN_CROP)
    expect(tiny.height).toBe(MIN_CROP)
    const big = resizeCrop(crop, 'ne', 2, -2, null, 1)
    expectCrop(big, { x: 0.1, y: 0, width: 0.9, height: 0.7 })
  })

  it('비율을 고르면 픽셀 기준으로 그 비율을 지킨다', () => {
    const imageAspect = 4 / 3 // 400 x 300
    const r = resizeCrop(FULL_CROP, 'se', -0.2, -0.1, 1, imageAspect)
    expect((r.width * 400) / (r.height * 300)).toBeCloseTo(1, 9)
    expect(r.x).toBe(0)
    expect(r.y).toBe(0)

    expectCrop(fitAspect(1, imageAspect), { x: 0.125, y: 0, width: 0.75, height: 1 })
    expectCrop(fitAspect(16 / 9, imageAspect), { x: 0, y: 0.125, width: 1, height: 0.75 })
    expectCrop(fitAspect(null, imageAspect), FULL_CROP)
  })

  it('서버로 보낼 때 전체 영역은 빼고 숫자를 줄인다', () => {
    const r = toRecipe({ rotate: 90, flipH: false, crop: FULL_CROP, adjust: ZERO_ADJUST })
    expect(r.crop).toBeNull()
    const c = toRecipe({
      rotate: 0,
      flipH: true,
      crop: { x: 1 / 3, y: 0, width: 2 / 3, height: 0.5 },
      adjust: { ...ZERO_ADJUST, contrast: 0.123456 },
    })
    expect(c.crop).toEqual({ x: 0.3333, y: 0, width: 0.6667, height: 0.5 })
    expect(c.crop!.x + c.crop!.width).toBeLessThanOrEqual(1 + 1e-6)
    expect(c.adjust.contrast).toBe(0.1235)
  })
})
