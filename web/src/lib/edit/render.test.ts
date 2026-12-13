import { describe, expect, it } from 'vitest'
import { drawEdited, drawSize } from './render'

type M = [number, number, number, number, number, number] // a b c d e f

/** 변환 행렬만 따라가는 가짜 2D 컨텍스트 */
function fakeCanvas() {
  let m: M = [1, 0, 0, 1, 0, 0]
  const stack: M[] = []
  const mul = (n: M) => {
    const [a, b, c, d, e, f] = m
    m = [
      a * n[0] + c * n[1],
      b * n[0] + d * n[1],
      a * n[2] + c * n[3],
      b * n[2] + d * n[3],
      a * n[4] + c * n[5] + e,
      b * n[4] + d * n[5] + f,
    ]
  }
  const drawn: Array<(x: number, y: number) => [number, number]> = []
  const ctx = {
    imageSmoothingQuality: 'low',
    save: () => stack.push(m),
    restore: () => (m = stack.pop()!),
    scale: (x: number, y: number) => mul([x, 0, 0, y, 0, 0]),
    translate: (x: number, y: number) => mul([1, 0, 0, 1, x, y]),
    rotate: (t: number) => mul([Math.cos(t), Math.sin(t), -Math.sin(t), Math.cos(t), 0, 0]),
    drawImage: () => {
      const [a, b, c, d, e, f] = m
      drawn.push((x, y) => [a * x + c * y + e, b * x + d * y + f])
    },
  }
  const canvas = { width: 0, height: 0, getContext: () => ctx } as unknown as HTMLCanvasElement
  return { canvas, drawn }
}

const img = { naturalWidth: 400, naturalHeight: 300 } as HTMLImageElement
const near = (p: [number, number], q: [number, number]) => {
  expect(p[0]).toBeCloseTo(q[0], 6)
  expect(p[1]).toBeCloseTo(q[1], 6)
}

describe('drawEdited', () => {
  it('시계 방향으로 돌리면 원본의 왼쪽 위가 오른쪽 위로 간다', () => {
    const { canvas, drawn } = fakeCanvas()
    drawEdited(canvas, img, { rotate: 90, flipH: false, crop: null, maxSize: 10000 })
    expect([canvas.width, canvas.height]).toEqual([300, 400])
    near(drawn[0](0, 0), [300, 0])
    near(drawn[0](400, 300), [0, 400])
  })

  it('회전 뒤에 좌우 반전한다 (서버와 같은 순서)', () => {
    const { canvas, drawn } = fakeCanvas()
    drawEdited(canvas, img, { rotate: 90, flipH: true, crop: null, maxSize: 10000 })
    // 90° 회전으로 오른쪽 위에 간 점이 반전으로 왼쪽 위로
    near(drawn[0](0, 0), [0, 0])
    near(drawn[0](400, 0), [0, 400])
  })

  it('180°, 270°', () => {
    let f = fakeCanvas()
    drawEdited(f.canvas, img, { rotate: 180, flipH: false, crop: null, maxSize: 10000 })
    near(f.drawn[0](0, 0), [400, 300])
    f = fakeCanvas()
    drawEdited(f.canvas, img, { rotate: 270, flipH: false, crop: null, maxSize: 10000 })
    near(f.drawn[0](0, 0), [0, 400])
  })

  it('자른 영역만 캔버스에 오고, 긴 변을 maxSize 로 줄인다', () => {
    const { canvas, drawn } = fakeCanvas()
    drawEdited(canvas, img, {
      rotate: 0,
      flipH: false,
      crop: { x: 0.5, y: 0.5, width: 0.5, height: 0.5 },
      maxSize: 100,
    })
    expect([canvas.width, canvas.height]).toEqual([100, 75])
    near(drawn[0](200, 150), [0, 0])
    near(drawn[0](400, 300), [100, 75])
  })

  it('크기를 모르거나 canvas 를 못 쓰면 false', () => {
    const canvas = { getContext: () => null } as unknown as HTMLCanvasElement
    expect(drawEdited(canvas, img, { rotate: 0, flipH: false, crop: null, maxSize: 10 })).toBe(
      false,
    )
    expect(
      drawEdited(canvas, { naturalWidth: 0, naturalHeight: 0 } as HTMLImageElement, {
        rotate: 0,
        flipH: false,
        crop: null,
        maxSize: 10,
      }),
    ).toBe(false)
    expect(drawSize(10, 10, { rotate: 0, flipH: false, crop: null, maxSize: 4 })).toMatchObject({
      width: 4,
      height: 4,
    })
  })
})
