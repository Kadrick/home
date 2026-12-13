import type { Media } from '../api/types'

export interface MediaLinkState {
  /** 상세 보기에서 이전/다음을 고를 목록 (종류 필터, 전체는 'all') */
  from: string
}

export function mediaHref(media: Pick<Media, 'id'>) {
  return `/media/${encodeURIComponent(media.id)}`
}
