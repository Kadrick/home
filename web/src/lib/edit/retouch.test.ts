import { readFileSync } from 'node:fs'
import { describe, expect, it } from 'vitest'
import type { RetouchStroke } from '../../api/types'
import {
  applyStroke,
  canAddStroke,
  findHealOffset,
  MAX_STROKE_POINTS,
  simplifyPath,
  sourceToView,
  strokeRect,
  viewToSource,
  type Pixels,
  type Point,
} from './retouch'

// 서버 테스트(backend/internal/imageedit/retouch_test.go)와 같은 정답
const fixture = JSON.parse(
  readFileSync(
    new URL('../../../../backend/internal/imageedit/testdata/retouch.json', import.meta.url),
    'utf8',
  ),
) as {
  width: number
  height: number
  at: Point[]
  cases: Array<{ name: string; strokes: RetouchStroke[]; out: number[][] }>
}

/** 서버 테스트의 skinPattern 과 같은 그림. (60, 50) 에 반지름 5 잡티가 있습니다. */
function skin(w: number, h: number): Pixels {
  const data = new Uint8ClampedArray(w * h * 4)
  for (let y = 0; y < h; y++) {
    for (let x = 0; x < w; x++) {
      let v = 170 + Math.floor((x * 30) / w) + ((x * 7 + y * 13) % 9)
      if ((Math.floor(x / 12) + Math.floor(y / 12)) % 2 === 1) v += 8
      if ((x - 60) ** 2 + (y - 50) ** 2 <= 25) v -= 70
      if (x >= 150) v = 40 + ((x * 5 + y * 3) % 7)
      data.set([v, Math.floor((v * 4) / 5), Math.floor((v * 7) / 10), 255], (y * w + x) * 4)
    }
  }
  return { data, w, h }
}

const red = (img: Pixels, x: number, y: number) => img.data[(y * img.w + x) * 4]

describe('리터치 계산', () => {
  it.each(fixture.cases)('서버와 같은 색을 낸다 (반올림 1 차이까지): $name', ({ strokes, out }) => {
    const img = skin(fixture.width, fixture.height)
    for (const s of strokes) applyStroke(img, s)
    fixture.at.forEach(([x, y], i) => {
      const o = (y * img.w + x) * 4
      for (let c = 0; c < 3; c++) {
        expect(Math.abs(img.data[o + c] - out[i][c]), `(${x}, ${y})`).toBeLessThanOrEqual(1)
      }
    })
  })

  it('잡티를 덮을 깨끗한 자리를 스스로 찾는다', () => {
    const img = skin(200, 120)
    const spot = { points: [[60.5 / 200, 50.5 / 120]] as Point[], radius: 9 / 200 }
    const offset = findHealOffset(img, spot)
    const [ox, oy] = [offset[0] * 200, offset[1] * 120]
    // 잡티 자신과 오른쪽 머리카락(x 150~)을 피한다
    expect(Math.hypot(ox, oy)).toBeGreaterThan(14)
    expect(60 + ox).toBeLessThan(141)
    applyStroke(img, { tool: 'heal', strength: 1, offset, ...spot })
    for (let y = 44; y <= 56; y++) {
      for (let x = 54; x <= 66; x++) expect(red(img, x, y)).toBeGreaterThan(160)
    }
  })

  it('머리카락 바로 옆에서는 머리카락을 끌어오지 않는다', () => {
    const img = skin(200, 120)
    const spot = { points: [[0.69, 0.5]] as Point[], radius: 0.04 }
    applyStroke(img, { tool: 'heal', strength: 1, offset: findHealOffset(img, spot), ...spot })
    expect(red(img, 138, 60)).toBeGreaterThan(160)
  })

  it('사진 구석이나 작은 사진에서도 옮겨 올 자리를 준다', () => {
    for (const [w, h] of [
      [1, 1],
      [20, 200],
      [200, 120],
    ]) {
      const [x, y] = findHealOffset(skin(w, h), { points: [[0, 0]], radius: 0.15 })
      expect(Math.abs(x)).toBeLessThanOrEqual(1)
      expect(Math.abs(y)).toBeLessThanOrEqual(1)
    }
  })

  it('획이 닿는 사각형은 사진 안쪽만이다', () => {
    const s: RetouchStroke = { tool: 'smooth', points: [[0, 0]], radius: 0.1, strength: 1 }
    expect(strokeRect(s, 200, 100)).toEqual({ x: 0, y: 0, w: 20, h: 20 })
  })
})

describe('획 저장', () => {
  it('곧은 획은 양 끝만, 꺾인 획은 꺾인 점까지 남긴다', () => {
    const line = Array.from({ length: 50 }, (_, i): Point => [i / 100, 0.5])
    expect(simplifyPath(line, 0.02, 1.5)).toEqual([
      [0, 0.5],
      [0.49, 0.5],
    ])
    const bent: Point[] = [...line, ...line.map(([x]): Point => [0.49, 0.5 + x])]
    expect(simplifyPath(bent, 0.02, 1.5)).toHaveLength(3)
    expect(simplifyPath([[0.5, 0.5]], 0.02, 1)).toEqual([[0.5, 0.5]])
  })

  it('아무리 복잡해도 서버 한도를 넘지 않고, 사진 밖은 잘라 낸다', () => {
    const wild = Array.from({ length: 3000 }, (_, i): Point => [i % 2 ? 1.2 : -0.2, i / 3000])
    const out = simplifyPath(wild, 0.001, 1)
    expect(out.length).toBeLessThanOrEqual(MAX_STROKE_POINTS)
    expect(out.every(([x, y]) => x >= 0 && x <= 1 && y >= 0 && y <= 1)).toBe(true)
  })

  it('획이 한도에 가까우면 더 그리지 못한다', () => {
    const s: RetouchStroke = { tool: 'smooth', points: [[0, 0]], radius: 0.1, strength: 1 }
    expect(canAddStroke([s])).toBe(true)
    expect(canAddStroke(Array(1000).fill(s))).toBe(false)
  })
})

describe('화면 좌표 ↔ 원본 좌표', () => {
  const crop = { x: 0.1, y: 0.2, width: 0.5, height: 0.6 }

  it.each([0, 90, 180, 270])('%i° 회전·반전·자르기를 오가도 같은 점이다', (rotate) => {
    for (const flipH of [false, true]) {
      const t = { rotate, flipH, crop }
      const back = sourceToView(viewToSource([0.3, 0.7], t), t)
      expect(back[0]).toBeCloseTo(0.3)
      expect(back[1]).toBeCloseTo(0.7)
    }
  })

  it('시계 방향으로 돌리면 화면 왼쪽 위는 원본의 왼쪽 아래다', () => {
    const full = { x: 0, y: 0, width: 1, height: 1 }
    expect(viewToSource([0, 0], { rotate: 90, flipH: false, crop: full })).toEqual([0, 1])
    expect(viewToSource([0, 0], { rotate: 90, flipH: true, crop: full })).toEqual([0, 0])
  })
})
