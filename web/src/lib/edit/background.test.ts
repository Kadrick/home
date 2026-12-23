import { readFileSync } from 'node:fs'
import { describe, expect, it } from 'vitest'
import {
  BackgroundSource,
  emptyMask,
  maskParts,
  paintMask,
  type BackgroundValues,
  type Mask,
} from './background'
import type { Pixels, Point } from './retouch'

// 서버 테스트(backend/internal/imageedit/background_test.go)와 같은 정답
const fixture = JSON.parse(
  readFileSync(
    new URL('../../../../backend/internal/imageedit/testdata/background.json', import.meta.url),
    'utf8',
  ),
) as {
  cases: Array<{
    name: string
    width: number
    height: number
    maskWidth: number
    maskHeight: number
    background: BackgroundValues
    at: Point[]
    out: number[][]
  }>
}

const div = (a: number, b: number) => Math.floor(a / b)

function draw(w: number, h: number, color: (x: number, y: number) => number[]): Pixels {
  const data = new Uint8ClampedArray(w * h * 4)
  for (let y = 0; y < h; y++) {
    for (let x = 0; x < w; x++) data.set([...color(x, y), 255], (y * w + x) * 4)
  }
  return { data, w, h }
}

const inPerson = (x: number, y: number, w: number, h: number) =>
  x >= div(w * 2, 5) && x < div(w * 7, 10) && y >= div(h, 5)

/** 서버 테스트의 crowdPattern 과 같은 그림: 왼쪽에 새빨간 물건, 가운데에 초록 인물 */
const crowd = (w: number, h: number) =>
  draw(w, h, (x, y) => {
    if (inPerson(x, y, w, h)) return [40, 200, 60 + ((x + y) % 11)]
    if (x >= div(w, 10) && x < div(w, 5) && y >= div(h, 3) && y < div(h * 2, 3))
      return [220, 30, 40]
    return [
      90 + div(x * 60, w) + ((x * 7 + y * 13) % 9),
      110 + div(y * 50, h),
      140 + ((x * 5 + y * 3) % 7),
    ]
  })

const crowdMask = (w: number, h: number): Mask =>
  draw(w, h, (x, y) => [
    inPerson(x, y, w, h) ? (x === div(w * 2, 5) ? 128 : 255) : 0,
    x >= div(w, 10) - 1 && x < div(w, 5) + 1 && y >= div(h, 3) - 1 && y < div(h * 2, 3) + 1
      ? 255
      : 0,
    0,
  ])

const px = (img: Pixels, x: number, y: number) => {
  const o = (y * img.w + x) * 4
  return [...img.data.subarray(o, o + 3)]
}

describe('배경 계산', () => {
  it.each(fixture.cases)('서버와 같은 색을 낸다 (반올림 1 차이까지): $name', (c) => {
    const img = crowd(c.width, c.height)
    const mask = crowdMask(c.maskWidth, c.maskHeight)
    new BackgroundSource(img).apply(mask, c.background, img.data)
    c.at.forEach(([x, y], i) => {
      px(img, x, y).forEach((v, ch) =>
        expect(Math.abs(v - c.out[i][ch]), `(${x}, ${y})`).toBeLessThanOrEqual(1),
      )
    })
  })

  it('값과 마스크를 바꿔 가며 계산해도 처음부터 계산한 것과 같다', () => {
    const img = crowd(120, 80)
    const [a, b] = [crowdMask(120, 80), emptyMask(120, 80)]
    const run = (source: BackgroundSource, mask: Mask, blur: number) => {
      const out = new Uint8ClampedArray(img.data.length)
      source.apply(mask, { blur, mute: 0.5, brightness: 0 }, out)
      return out
    }
    const reused = new BackgroundSource(img)
    for (const [mask, blur] of [
      [a, 0.5],
      [a, 0.2],
      [b, 0.2],
      [a, 0.5],
    ] as const) {
      expect(run(reused, mask, blur)).toEqual(run(new BackgroundSource(img), mask, blur))
    }
  })
})

describe('마스크 브러시', () => {
  const dot = (tool: 'subject' | 'background' | 'erase', x: number, radius = 0.1) => ({
    tool,
    points: [[x, 0.5]] as Point[],
    radius,
  })

  it('인물로·배경으로 칠하고 원래 마스크는 그대로 둔다', () => {
    const empty = emptyMask(100, 50)
    const person = paintMask(empty, dot('subject', 0.5))
    expect(maskParts(empty)).toEqual({ subject: false, erase: false })
    expect(maskParts(person)).toEqual({ subject: true, erase: false })
    expect(px(person, 50, 25)).toEqual([255, 0, 0])
    expect(px(person, 70, 25)).toEqual([0, 0, 0])
    expect(maskParts(paintMask(person, dot('background', 0.5, 0.2))).subject).toBe(false)
  })

  it('지울 자리는 인물을 건드리지 않고, 배경으로 칠하면 지울 자리에서 빠진다', () => {
    const person = paintMask(emptyMask(100, 50), dot('subject', 0.5))
    const erased = paintMask(person, dot('erase', 0.5, 0.2))
    expect(px(erased, 50, 25)).toEqual([255, 255, 0])
    expect(px(paintMask(erased, dot('background', 0.5)), 50, 25)).toEqual([0, 0, 0])
  })

  it('여러 점을 이은 획은 끊기지 않는다', () => {
    const line = paintMask(emptyMask(100, 50), {
      tool: 'subject',
      points: [
        [0.1, 0.5],
        [0.9, 0.5],
      ],
      radius: 0.05,
    })
    for (let x = 10; x < 90; x++) expect(px(line, x, 25)[0]).toBe(255)
  })
})
