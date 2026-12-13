import { describe, expect, it } from 'vitest'
import {
  displayTitle,
  fileExtension,
  formatBytes,
  formatRelativeDay,
  groupByPeriod,
  isMediaType,
} from './format'

describe('formatBytes', () => {
  it('단위를 바꿔 짧게 보여준다', () => {
    expect(formatBytes(0)).toBe('0 B')
    expect(formatBytes(1536)).toBe('1.5 KB')
    expect(formatBytes(742 * 1024 * 1024)).toBe('742 MB')
    expect(formatBytes(1.84 * 1024 ** 3)).toBe('1.8 GB')
  })

  it('잘못된 값은 대시로 보여준다', () => {
    expect(formatBytes(-1)).toBe('-')
    expect(formatBytes(Number.NaN)).toBe('-')
  })
})

describe('formatRelativeDay', () => {
  const now = new Date(2026, 11, 12, 15, 0)
  it('가까운 날짜는 상대적으로 표시한다', () => {
    expect(formatRelativeDay(new Date(2026, 11, 12, 1).toISOString(), now)).toBe('오늘')
    expect(formatRelativeDay(new Date(2026, 11, 11, 23).toISOString(), now)).toBe('어제')
    expect(formatRelativeDay(new Date(2026, 11, 9).toISOString(), now)).toBe('3일 전')
  })
})

describe('fileExtension', () => {
  it('확장자만 돌려준다', () => {
    expect(fileExtension('여행.MP4')).toBe('MP4')
    expect(fileExtension('.bashrc')).toBe('')
    expect(fileExtension('이름없음')).toBe('')
  })
})

describe('isMediaType', () => {
  it('알려진 종류만 통과한다', () => {
    expect(isMediaType('video')).toBe(true)
    expect(isMediaType('movie')).toBe(false)
    expect(isMediaType(null)).toBe(false)
  })
})

describe('displayTitle', () => {
  it('확장자를 떼고 밑줄을 띄어쓰기로 바꾼다', () => {
    expect(displayTitle('제주_협재해변_드론.mp4')).toBe('제주 협재해변 드론')
    expect(displayTitle('__.mp4')).toBe('__.mp4')
  })
})

describe('groupByPeriod', () => {
  it('최근 7일과 달별로 묶는다', () => {
    const now = new Date(2026, 11, 12, 15, 0)
    const at = (y: number, m: number, d: number) => ({
      createdAt: new Date(y, m, d, 9).toISOString(),
    })
    const groups = groupByPeriod(
      [
        at(2026, 11, 12),
        at(2026, 11, 11),
        at(2026, 11, 8),
        at(2026, 10, 20),
        at(2026, 10, 2),
        at(2026, 9, 1),
      ],
      now,
    )
    expect(groups.map((g) => [g.label, g.items.length])).toEqual([
      ['최근 7일', 3],
      ['2026년 11월', 2],
      ['2026년 10월', 1],
    ])
  })
})
