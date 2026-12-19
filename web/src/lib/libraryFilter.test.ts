import { describe, expect, it } from 'vitest'
import { filterFromKey, filterHref, filterKey, readFilter } from './libraryFilter'

describe('libraryFilter', () => {
  it('주소에서 조건을 읽고 모르는 종류는 버린다', () => {
    expect(readFilter(new URLSearchParams('type=image&person=p1&tag=t1'))).toEqual({
      type: 'image',
      person: 'p1',
      tag: 't1',
    })
    expect(readFilter(new URLSearchParams('type=nope'))).toEqual({})
  })

  it('키는 예전 모양(all, 종류)을 지키고 키에서 조건을 되살린다', () => {
    expect(filterKey({})).toBe('all')
    expect(filterKey({ type: 'video' })).toBe('video')
    const f = { type: 'image', person: 'p 1', tag: 't1' } as const
    expect(filterFromKey(filterKey(f))).toEqual(f)
    expect(filterFromKey('all')).toEqual({})
    expect(filterFromKey('audio')).toEqual({ type: 'audio' })
  })

  it('보관함 주소를 만든다', () => {
    expect(filterHref({})).toBe('/')
    expect(filterHref({ type: 'image' })).toBe('/?type=image')
    expect(filterHref({ person: 'p1' })).toBe('/?person=p1')
  })
})
