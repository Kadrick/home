import { describe, expect, it } from 'vitest'
import { buildListQuery, httpApi } from './http'

describe('buildListQuery', () => {
  it('빈 값은 빼고 쿼리를 만든다', () => {
    expect(buildListQuery({})).toBe('')
    expect(buildListQuery({ type: 'video', limit: 24, cursor: 'abc' })).toBe(
      '?type=video&limit=24&cursor=abc',
    )
  })
})

describe('contentUrl', () => {
  it('원본 파일 주소는 /content 로 끝난다', () => {
    expect(httpApi.contentUrl({ id: '01J/x' })).toBe('/api/media/01J%2Fx/content')
  })
})
