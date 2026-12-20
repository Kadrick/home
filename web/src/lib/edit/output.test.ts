import { describe, expect, it } from 'vitest'
import {
  cropPixels,
  defaultFormat,
  formatMegapixels,
  formatPixels,
  MAX_SIDE,
  mediaPixels,
  mimeLabel,
  parseSide,
  resizeFor,
  toOutput,
} from './output'

describe('저장 형식·크기 계산', () => {
  it('기본 형식과 같으면 output 을 보내지 않는다', () => {
    expect(defaultFormat('image/png')).toBe('png')
    expect(defaultFormat('image/webp')).toBe('jpeg')
    expect(toOutput('image/jpeg', 'jpeg', 92)).toBeNull()
    expect(toOutput('image/png', 'png', 0)).toBeNull()
    expect(toOutput('image/jpeg', 'jpeg', 80)).toEqual({ format: 'jpeg', quality: 80 })
    expect(toOutput('image/jpeg', 'png', 92)).toEqual({ format: 'png' })
    expect(toOutput('image/png', 'webp', 90)).toEqual({ format: 'webp', quality: 90 })
  })

  it('자른 영역의 픽셀 크기는 서버처럼 반올림한다', () => {
    expect(cropPixels(400, 300, { x: 0, y: 0, width: 1, height: 1 })).toEqual({
      width: 400,
      height: 300,
    })
    expect(cropPixels(400, 300, { x: 0.125, y: 0, width: 0.75, height: 1 })).toEqual({
      width: 300,
      height: 300,
    })
    expect(cropPixels(10, 10, { x: 0.5, y: 0.5, width: 0.001, height: 0.001 })).toEqual({
      width: 1,
      height: 1,
    })
  })

  it('크기 바꾸기: 원본 그대로, 긴 변 맞추기(줄이기만), 정확한 크기', () => {
    const c = { width: 6000, height: 4000 }
    expect(resizeFor(c, { kind: 'original' })).toBeNull()
    expect(resizeFor(c, { kind: 'long', edge: 2048 })).toEqual({ width: 2048, height: 1365 })
    expect(resizeFor(c, { kind: 'long', edge: 8000 })).toBeNull()
    expect(resizeFor(c, { kind: 'exact', width: 1080, height: 1350 })).toEqual({
      width: 1080,
      height: 1350,
    })
    expect(resizeFor(c, { kind: 'exact', width: 6000, height: 4000 })).toBeNull()
  })

  it('입력 칸 값은 1 ~ 최대 픽셀 정수로', () => {
    expect(parseSide('')).toBeNull()
    expect(parseSide('0')).toBeNull()
    expect(parseSide('abc')).toBeNull()
    expect(parseSide(' 1080 ')).toBe(1080)
    expect(parseSide('99999')).toBe(MAX_SIDE)
  })

  it('표시: 픽셀, 화소 수, 형식 이름, EXIF 방향', () => {
    expect(formatPixels({ width: 6000, height: 4000 })).toBe('6,000 × 4,000')
    expect(formatMegapixels({ width: 6000, height: 4000 })).toBe('24.0MP')
    expect(formatMegapixels({ width: 400, height: 300 })).toBe('')
    expect(mimeLabel('image/jpeg')).toBe('JPEG')
    expect(mimeLabel('image/webp')).toBe('WebP')
    expect(mimeLabel('image/png')).toBe('PNG')
    expect(mediaPixels({ width: 6000, height: 4000, orientation: 6 })).toEqual({
      width: 4000,
      height: 6000,
    })
    expect(mediaPixels({ width: 6000, height: 4000, orientation: 1 })).toEqual({
      width: 6000,
      height: 4000,
    })
    expect(mediaPixels({ width: null, height: 4000 })).toBeNull()
  })
})
