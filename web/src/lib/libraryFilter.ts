import type { MediaType } from '../api/types'
import { isMediaType } from './format'

/** 보관함 목록 조건. 주소의 ?type=&person=&tag= 와 같습니다. */
export interface LibraryFilter {
  type?: MediaType
  /** 모델 id */
  person?: string
  /** 태그 id (작품이면 그 캐릭터 포함) */
  tag?: string
}

export function readFilter(params: URLSearchParams): LibraryFilter {
  const type = params.get('type')
  return {
    ...(isMediaType(type) && { type }),
    ...(params.get('person') && { person: params.get('person')! }),
    ...(params.get('tag') && { tag: params.get('tag')! }),
  }
}

function toSearch(f: LibraryFilter): string {
  const q = new URLSearchParams()
  if (f.type) q.set('type', f.type)
  if (f.person) q.set('person', f.person)
  if (f.tag) q.set('tag', f.tag)
  return q.toString()
}

/**
 * 목록 캐시 키이자 상세 화면이 앞뒤 항목을 찾을 목록 이름.
 * 조건이 없으면 'all', 종류만 있으면 그 종류('image'), 그 밖에는 주소 쿼리 모양입니다.
 */
export function filterKey(f: LibraryFilter): string {
  if (!f.person && !f.tag) return f.type ?? 'all'
  return toSearch(f)
}

export function filterFromKey(key: string): LibraryFilter {
  if (key === 'all') return {}
  if (isMediaType(key)) return { type: key }
  return readFilter(new URLSearchParams(key))
}

/** 보관함 주소 */
export function filterHref(f: LibraryFilter): string {
  const s = toSearch(f)
  return s ? `/?${s}` : '/'
}
