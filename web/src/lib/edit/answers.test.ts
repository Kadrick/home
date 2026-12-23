import { describe, expect, it } from 'vitest'
import { answerOf, parseAnswers, pickAnswer } from './answers'

const media = { id: 'm1', name: 'IMG_1.JPG' }
const adjust = { brightness: 0.2, contrast: 0, saturation: -0.1, warmth: 0 }

describe('보정값 파일', () => {
  it('저장한 파일을 다시 읽으면 같은 값이다', () => {
    const grade = {
      exposure: 0.1,
      tint: 0,
      mixer: { orange: { luminance: 0.15 } },
      curves: {
        rgb: [
          { x: 0, y: 0 },
          { x: 0.5, y: 0.6 },
          { x: 1, y: 1 },
        ],
      },
    }
    const file = parseAnswers(JSON.stringify(answerOf(media, adjust, grade)))
    expect(file?.items).toEqual([
      {
        mediaId: 'm1',
        name: 'IMG_1.JPG',
        origin: 'me',
        adjust,
        grade: { exposure: 0.1, mixer: grade.mixer, curves: grade.curves },
      },
    ])
  })

  it('배경 정리 값은 마스크 없이 담고, 범위를 벗어나면 받지 않는다', () => {
    const effective = { blur: 0.5, mute: 0.3, brightness: 0 }
    const file = parseAnswers(JSON.stringify(answerOf(media, adjust, {}, effective)))
    expect(file?.items[0].background).toEqual(effective)
    const none = { blur: 0, mute: 0, brightness: 0 }
    expect(answerOf(media, adjust, {}, none).items[0].background).toBeUndefined()
    expect(parseAnswers('{"items":[{"name":"a","background":{"blur":-0.1}}]}')).toBeNull()
  })

  it('가져오기에 필요한 항목은 남기고, 없는 값은 0으로 채운다', () => {
    const file = parseAnswers(
      '{"items":[{"name":"a.jpg","sha256":"ab","look":"AA==","adjust":{}}]}',
    )
    expect(file?.items[0]).toEqual({
      name: 'a.jpg',
      sha256: 'ab',
      look: 'AA==',
      adjust: { brightness: 0, contrast: 0, saturation: 0, warmth: 0 },
      grade: {},
    })
  })

  it.each([
    ['글자', 'hello'],
    ['다른 JSON', '{"photos":[]}'],
    ['빈 목록', '{"items":[]}'],
    ['범위를 넘는 값', '{"items":[{"adjust":{"brightness":2}}]}'],
    ['숫자가 아닌 값', '{"items":[{"adjust":{},"grade":{"exposure":"0.1"}}]}'],
    ['음수 선명도', '{"items":[{"adjust":{},"grade":{"sharpness":-0.1}}]}'],
    ['잘못된 색상별 값', '{"items":[{"grade":{"mixer":{"red":{"hue":5}}}}]}'],
    ['뒤집힌 곡선', '{"items":[{"grade":{"curves":{"rgb":[{"x":1,"y":1},{"x":0,"y":0}]}}}]}'],
  ])('%s은 읽지 않는다', (_, text) => {
    expect(parseAnswers(text)).toBeNull()
  })

  it('여러 장이면 이 사진의 값을, 한 장이면 그 값을 고른다', () => {
    const item = (name: string, mediaId?: string) => ({ name, mediaId, adjust })
    const pick = (...items: ReturnType<typeof item>[]) => pickAnswer({ items }, media)
    expect(pick(item('other.jpg'))?.name).toBe('other.jpg')
    expect(pick(item('img_1.jpg'), item('x.jpg', 'm1'))?.name).toBe('x.jpg')
    expect(pick(item('img_1.jpg'), item('x.jpg'))?.name).toBe('img_1.jpg')
    expect(pick(item('img_1.jpg', 'a'), item('IMG_1.JPG', 'b'))).toBeUndefined()
    expect(pick(item('x.jpg'), item('y.jpg'))).toBeUndefined()
  })
})
