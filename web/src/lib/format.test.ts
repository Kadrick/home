import { describe, expect, it } from 'vitest'
import { setLang } from '../i18n'
import {
  displayTitle,
  fileExtension,
  splitName,
  formatBytes,
  formatDateTime,
  formatRelativeDay,
  groupByDay,
  isMediaType,
  sortDate,
  takenWallTime,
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

  it('영어로 바꾸면 영어로 표시한다', () => {
    setLang('en')
    expect(formatRelativeDay(new Date(2026, 11, 12, 1).toISOString(), now)).toBe('Today')
    expect(formatRelativeDay(new Date(2026, 11, 9).toISOString(), now)).toBe('3 days ago')
    expect(formatRelativeDay(new Date(2026, 10, 1).toISOString(), now)).toBe('November 1, 2026')
    expect(groupByDay([{ createdAt: new Date(2026, 11, 11).toISOString() }], now)[0].label).toBe(
      'Yesterday',
    )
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

describe('splitName', () => {
  it('마지막 점을 기준으로 이름과 확장자를 나눈다', () => {
    expect(splitName('제주_협재해변_드론.mp4')).toEqual({ base: '제주_협재해변_드론', ext: 'mp4' })
    expect(splitName('archive.tar.gz')).toEqual({ base: 'archive.tar', ext: 'gz' })
  })

  it('확장자가 없으면 이름을 그대로 둔다', () => {
    expect(splitName('메모')).toEqual({ base: '메모', ext: '' })
    expect(splitName('.bashrc')).toEqual({ base: '.bashrc', ext: '' })
  })
})

describe('displayTitle', () => {
  it('확장자를 떼고 밑줄을 띄어쓰기로 바꾼다', () => {
    expect(displayTitle('제주_협재해변_드론.mp4')).toBe('제주 협재해변 드론')
    expect(displayTitle('__.mp4')).toBe('__.mp4')
  })
})

describe('groupByDay', () => {
  it('올린 날짜별로 묶고 오늘, 어제, 올해, 지난해를 구분한다', () => {
    const now = new Date(2026, 11, 12, 15, 0)
    const at = (y: number, m: number, d: number, h = 9) => ({
      createdAt: new Date(y, m, d, h).toISOString(),
    })
    const groups = groupByDay(
      [
        at(2026, 11, 12, 10),
        at(2026, 11, 12, 8),
        at(2026, 11, 11),
        at(2026, 10, 2),
        at(2025, 9, 1),
      ],
      now,
    )
    expect(groups.map((g) => [g.label, g.items.length])).toEqual([
      ['오늘', 2],
      ['어제', 1],
      ['11월 2일 월요일', 1],
      ['2025년 10월 1일 수요일', 1],
    ])
  })
})

describe('촬영 날짜', () => {
  const uploaded = new Date(2026, 11, 12, 9).toISOString()

  it('카메라에 찍힌 시각을 보는 곳의 시간대로 바꾸지 않는다', () => {
    expect(takenWallTime({ takenAt: '2024-05-01T23:45:10-11:00' })).toBe('2024-05-01T23:45:10')
    expect(takenWallTime({ takenAt: '2024-05-01T23:45:10' })).toBe('2024-05-01T23:45:10')
    expect(takenWallTime({ takenAt: null })).toBeUndefined()
    expect(formatDateTime(takenWallTime({ takenAt: '2024-05-01T23:45:10-11:00' })!)).toBe(
      '2024년 5월 1일 오후 11:45',
    )
  })

  it('촬영 순으로 묶을 때 촬영 시각이 없으면 올린 날짜에 둔다', () => {
    const items = [
      { createdAt: uploaded, takenAt: null },
      { createdAt: uploaded, takenAt: '2024-05-01T23:45:10-11:00' },
    ]
    const now = new Date(2026, 11, 12, 15)
    const labels = (sort: 'taken' | 'uploaded') =>
      groupByDay(items, now, (m) => sortDate(m, sort)).map((g) => g.label)
    expect(labels('taken')).toEqual(['오늘', '2024년 5월 1일 수요일'])
    expect(labels('uploaded')).toEqual(['오늘'])
  })
})
