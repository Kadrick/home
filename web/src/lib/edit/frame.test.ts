import { describe, expect, it } from 'vitest'
import type { EditFrame, Media } from '../../api/types'
import { defaultFrameText, frameHasEffect, frameText, layoutFrame } from './frame'

// 서버(frame_test.go)와 같은 가짜 너비: 글자 수 x 크기 x 0.5
const fakeMeasure = (text: string, _bold: boolean, size: number) => [...text].length * size * 0.5

describe('EXIF 프레임', () => {
  it('글꼴에 있는 글자만 남긴다 (서버와 같은 규칙)', () => {
    expect(frameText('  Sony ILCE-7M4 ')).toBe('Sony ILCE-7M4')
    expect(frameText('35mm  f/2.8   1/250s\tISO 200')).toBe('35mm  f/2.8  1/250s ISO 200')
    expect(frameText('소니 A7M4')).toBe('A7M4')
    expect(frameText('Ø · × ƒ')).toBe('Ø · ×')
  })

  it('아래 두 줄: 서버와 같은 배치', () => {
    const f: EditFrame = {
      style: 'classic',
      background: 'white',
      camera: 'Sony ILCE-7M4',
      lens: '',
      settings: '35mm  f/2.8  1/250s  ISO 200',
    }
    const l = layoutFrame(3000, 2000, f, fakeMeasure)
    expect(l).toMatchObject({ outW: 3180, outH: 2312, photoX: 90, photoY: 90 })
    expect(l.texts[0]).toMatchObject({
      text: 'Sony ILCE-7M4',
      bold: true,
      size: 48,
      x: 1590,
      align: 'center',
    })
    expect(l.texts[0].y).toBeCloseTo(2183.525, 9)
    expect(l.texts[1].size).toBeCloseTo(37.5, 9)
    expect(l.texts[1].y).toBeCloseTo(2249.375, 9)
    expect(l.texts[1].secondary).toBe(true)

    // 글자 크기 배율: 글자와 띠가 같이 커진다
    const big = layoutFrame(3000, 2000, { ...f, textScale: 1.5 }, fakeMeasure)
    expect(big.texts[0].size).toBeCloseTo(72, 9)
    expect(big.outH).toBe(2000 + 90 + 333)

    const long = layoutFrame(3000, 2000, { ...f, lens: 'L'.repeat(200) }, fakeMeasure)
    expect(fakeMeasure(long.texts[0].text, true, long.texts[0].size)).toBeCloseTo(3000 * 0.92, 6)
  })

  it('양쪽 정렬: 왼쪽 카메라·렌즈, 오른쪽 촬영 값', () => {
    const l = layoutFrame(
      2000,
      3000,
      {
        style: 'split',
        background: 'black',
        camera: 'Sony ILCE-7M4',
        lens: 'FE 35mm F1.4 GM',
        settings: '35mm f/1.4 1/500s ISO 100',
      },
      fakeMeasure,
    )
    expect(l).toMatchObject({ outW: 2180, outH: 3292 })
    expect(l.texts).toHaveLength(3)
    expect(l.texts[0]).toMatchObject({ align: 'left', x: 90 })
    expect(l.texts[2]).toMatchObject({ align: 'right', x: 2090 })
    expect(l.texts[1].secondary).toBe(true)
  })

  it('위치·정렬·테두리 옵션 (서버 TestLayoutFrameOptions 와 같은 값)', () => {
    const base: EditFrame = {
      background: 'white',
      camera: 'Sony ILCE-7M4',
      lens: '',
      settings: '35mm  f/2.8  1/250s  ISO 200',
    }
    const at = (edit: Partial<EditFrame>) =>
      layoutFrame(3000, 2000, { ...base, ...edit }, fakeMeasure)

    const legacy = at({ style: 'split' })
    expect(legacy.outH).toBe(at({ align: 'split' }).outH)
    expect(legacy.texts[1].align).toBe('right')

    const top = at({ position: 'top' })
    expect(top).toMatchObject({ outW: 3180, outH: 2312, photoX: 90, photoY: 222 })
    expect(top.texts[0].y).toBeCloseTo(2183.525 - 2090, 9)
    expect(top.texts[1].y).toBeCloseTo(2249.375 - 2090, 9)

    expect(at({ align: 'left' }).texts[0]).toMatchObject({ x: 90, align: 'left' })
    expect(at({ align: 'right' }).texts[0]).toMatchObject({ x: 3090, align: 'right' })

    // 테두리 없음: 사진 크기 그대로, 글자 띠를 사진 안쪽에 얹고 그 자리를 어둡게
    const over = at({ background: 'none' })
    expect(over).toMatchObject({ outW: 3000, outH: 2000, photoX: 0, photoY: 0 })
    expect(over.texts[0].x).toBe(1500)
    expect(over.texts[0].y).toBeCloseTo(1778 + 93.525, 9)
    expect(over.scrim?.from).toBeCloseTo(2000 - 222 * 1.6, 9)
    expect(over.scrim?.to).toBe(2000)
    const overTop = at({ background: 'none', position: 'top', align: 'left' })
    expect(overTop.texts[0].y).toBeCloseTo(93.525, 9)
    expect(overTop.texts[0].x).toBe(90)
    expect(overTop.scrim?.from).toBeCloseTo(222 * 1.6, 9)
    expect(overTop.scrim?.to).toBe(0)

    const thin = at({ padding: 0 })
    expect(thin).toMatchObject({ outW: 3000, outH: 2222, photoY: 0 })
    expect(thin.texts[0].x).toBe(1500)
    expect(thin.texts[0].y).toBeCloseTo(2000 + 93.525, 9)
    expect(at({ padding: 0, align: 'left' }).texts[0].x).toBe(90)
    const wide = at({ padding: 2, align: 'right' })
    expect(wide).toMatchObject({ outW: 3360, outH: 2000 + 180 + 222, photoX: 180 })
    expect(wide.texts[0].x).toBe(3180)

    const plain = at({ position: 'none' })
    expect(plain).toMatchObject({ outW: 3180, outH: 2180, photoY: 90, texts: [] })
    expect(plain.scrim).toBeUndefined()
  })

  it('테두리도 글자도 없으면 효과 없음', () => {
    const f: EditFrame = { background: 'none', camera: '', lens: '', settings: '' }
    expect(frameHasEffect(f)).toBe(true)
    expect(frameHasEffect({ ...f, position: 'none' })).toBe(false)
    expect(frameHasEffect({ ...f, background: 'white', position: 'none' })).toBe(true)
    expect(frameHasEffect({ ...f, background: 'white', position: 'none', padding: 0 })).toBe(false)
  })

  it('EXIF 로 기본 글자를 만든다', () => {
    const media = {
      camera: { deviceId: 'x', label: 'Sony ILCE-7M4', make: 'SONY', model: 'ILCE-7M4' },
      exif: {
        lens: 'FE 24-70mm F2.8 GM II',
        iso: 200,
        exposureTime: '1/250',
        fNumber: 2.8,
        focalLength: 35,
      },
    } as Media
    expect(defaultFrameText(media)).toEqual({
      camera: 'Sony ILCE-7M4',
      lens: 'FE 24-70mm F2.8 GM II',
      settings: '35mm  f/2.8  1/250s  ISO 200',
    })
    expect(
      defaultFrameText({ exif: { fNumber: 1.78, focalLength: 6.86, iso: 50 } } as Media),
    ).toEqual({ camera: '', lens: '', settings: '6.9mm  f/1.8  ISO 50' })
    expect(defaultFrameText({} as Media)).toEqual({ camera: '', lens: '', settings: '' })
  })
})
