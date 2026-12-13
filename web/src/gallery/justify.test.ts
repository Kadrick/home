import { describe, expect, it } from 'vitest'
import { itemWidth, justify, targetRowHeight } from './justify'

const landscape = { width: 1600, height: 1200 } // 4:3
const portrait = { width: 1200, height: 1800 } // 2:3
const pano = { width: 3000, height: 1000 } // 3:1

describe('justify', () => {
  it('가득 찬 줄은 너비를 정확히 채우도록 높이를 맞춘다', () => {
    const rows = justify([landscape, portrait, landscape, landscape, pano], {
      width: 1000,
      targetHeight: 300,
      gap: 10,
    })
    for (const row of rows.filter((r) => r.full)) {
      const total =
        row.items.reduce((sum, item) => sum + itemWidth(item, row.height), 0) +
        10 * (row.items.length - 1)
      expect(total).toBeCloseTo(1000, 6)
      expect(row.height).toBeLessThanOrEqual(300)
    }
  })

  it('사진이 모자란 마지막 줄은 늘리지 않는다', () => {
    const rows = justify([landscape, landscape, landscape, portrait], {
      width: 1000,
      targetHeight: 300,
      gap: 10,
    })
    // 4:3 세 장이면 300px 높이에서 1200px 가 넘어 한 줄이 차고, 세로 사진 한 장이 남는다
    expect(rows).toHaveLength(2)
    expect(rows[0].full).toBe(true)
    expect(rows[1]).toEqual({ items: [portrait], height: 300, full: false })
  })

  it('아주 넓은 파노라마는 혼자 한 줄을 채운다', () => {
    const rows = justify([pano, landscape], { width: 600, targetHeight: 300, gap: 8 })
    expect(rows[0].items).toEqual([pano])
    expect(rows[0].height).toBeCloseTo(200)
  })

  it('크기를 모르는 사진은 정사각형으로 본다', () => {
    const rows = justify([{ width: 0, height: 0 }], { width: 500, targetHeight: 200, gap: 0 })
    expect(itemWidth(rows[0].items[0], 200)).toBe(200)
  })

  it('너비가 0 이면 아무 줄도 만들지 않는다', () => {
    expect(justify([landscape], { width: 0, targetHeight: 200, gap: 4 })).toEqual([])
  })
})

describe('targetRowHeight', () => {
  it('넓은 화면일수록 줄을 높게 잡는다', () => {
    expect(targetRowHeight(400)).toBeLessThan(targetRowHeight(800))
    expect(targetRowHeight(800)).toBeLessThan(targetRowHeight(1400))
  })
})
