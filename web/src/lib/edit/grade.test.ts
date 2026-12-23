/// <reference types="node" />
import { readFileSync } from 'node:fs'
import { describe, expect, it } from 'vitest'
import type { EditGrade } from '../../api/types'
import { cleanGrade, curveTable, gradePixels, gradePoint, histogram } from './grade'

type RGB = [number, number, number]

// 서버 테스트(backend/internal/imageedit/grade_test.go)와 같은 정답 파일
const fixture = JSON.parse(
  readFileSync(
    new URL('../../../../backend/internal/imageedit/testdata/grade.json', import.meta.url),
    'utf8',
  ),
) as {
  inputs: RGB[]
  points: Array<{ name: string; grade: EditGrade; out: RGB[] }>
  image: {
    width: number
    height: number
    grade: EditGrade
    at: Array<[number, number]>
    out: RGB[]
  }
}

/** 서버 테스트의 gradePattern 과 같은 무늬 */
function pattern(w: number, h: number) {
  const data = new Uint8ClampedArray(w * h * 4)
  for (let y = 0; y < h; y++) {
    for (let x = 0; x < w; x++) {
      let v = 60 + Math.floor((x * 120) / w) + ((x * 7 + y * 13) % 17)
      if ((Math.floor(x / 20) + Math.floor(y / 20)) % 2 === 1) v += 50
      data.set([v, Math.floor((v * 4) / 5), Math.floor((v * 3 + y) / 5), 255], (y * w + x) * 4)
    }
  }
  return data
}

describe('전문 보정 계산', () => {
  it.each(fixture.points)('서버와 같은 색을 낸다: $name', ({ grade, out }) => {
    fixture.inputs.forEach((input, i) => {
      gradePoint(grade, input).forEach((v, c) => expect(v).toBeCloseTo(out[i][c], 4))
    })
  })

  it('디테일·비네트도 서버와 같다 (반올림 1 차이까지)', () => {
    const { width, height, grade, at, out } = fixture.image
    const data = pattern(width, height)
    gradePixels(data, width, height, grade)
    at.forEach(([x, y], i) => {
      const o = (y * width + x) * 4
      out[i].forEach((v, c) => expect(Math.abs(data[o + c] - v)).toBeLessThanOrEqual(1))
      expect(data[o + 3]).toBe(255)
    })
  })

  it('빈 값은 픽셀을 바꾸지 않는다', () => {
    const data = pattern(30, 10)
    const before = data.slice()
    gradePixels(data, 30, 10, {})
    expect(data).toEqual(before)
  })

  it('0 과 직선 곡선은 빼고 보낸다', () => {
    expect(
      cleanGrade({
        exposure: 0,
        curves: {
          rgb: [
            { x: 0, y: 0 },
            { x: 1, y: 1 },
          ],
        },
        mixer: { red: { hue: 0 } },
      }),
    ).toBeNull()
    expect(
      cleanGrade({ tint: 0.10000001, shadows: 0, mixer: { blue: { hue: 0, luminance: -0.2 } } }),
    ).toEqual({ tint: 0.1, mixer: { blue: { luminance: -0.2 } } })
  })

  it('곡선은 점을 지나고 거꾸로 꺾이지 않는다', () => {
    const t = curveTable(
      [
        { x: 0, y: 0.1 },
        { x: 0.25, y: 0.12 },
        { x: 0.5, y: 0.8 },
        { x: 1, y: 0.95 },
      ],
      100,
    )
    expect(t[25]).toBeCloseTo(0.12, 9)
    expect(t[50]).toBeCloseTo(0.8, 9)
    for (let i = 1; i <= 100; i++) expect(t[i]).toBeGreaterThanOrEqual(t[i - 1])
  })

  it('히스토그램은 날아간 곳과 뭉개진 곳의 비율을 센다', () => {
    const h = histogram(
      new Uint8ClampedArray([0, 0, 0, 255, 255, 200, 10, 255, 9, 9, 9, 255, 9, 9, 9, 255]),
    )
    expect(h.crushed).toBe(0.25)
    expect(h.blown).toBe(0.25)
    expect(h.luma[9]).toBe(2)
    expect(h.r[255]).toBe(1)
  })
})
