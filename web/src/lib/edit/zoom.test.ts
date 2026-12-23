import { describe, expect, it } from 'vitest'
import { FIT, MAX_ZOOM, panBy, toPhoto, zoomAt } from './zoom'

describe('미리보기 확대', () => {
  it('확대해도 가리킨 자리의 사진은 그대로 있다', () => {
    const a = zoomAt(FIT, 2, 0.3, 0.6)
    const b = zoomAt(a, 5, 0.3, 0.6)
    expect(toPhoto(b, 0.3, 0.6)[0]).toBeCloseTo(0.3)
    expect(toPhoto(b, 0.3, 0.6)[1]).toBeCloseTo(0.6)
  })

  it('사진 밖으로 나가지 않고, 배율은 1~최대 사이다', () => {
    expect(zoomAt(FIT, 0.2)).toEqual(FIT)
    expect(zoomAt(FIT, 100).z).toBe(MAX_ZOOM)
    expect(panBy(zoomAt(FIT, 2), 5, -5)).toEqual({ z: 2, x: 0, y: 0.5 })
    expect(panBy(FIT, 0.5, 0.5)).toEqual(FIT)
  })
})
