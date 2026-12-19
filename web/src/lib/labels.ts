import type { TagKind, TagRef } from '../api/types'
import { translate, type MessageKey } from '../i18n'

/** 화면에 보여줄 태그 종류 순서 */
export const TAG_KINDS: TagKind[] = ['event', 'work', 'character', 'general', 'category']

/** 자동 분류 태그(category)의 고정 slug. 자동 태깅과 맞춘 목록입니다. */
export const CATEGORY_SLUGS = [
  'portrait',
  'group',
  'cosplay',
  'landscape',
  'cityscape',
  'architecture',
  'food',
  'animal',
  'plant',
  'vehicle',
  'indoor',
  'outdoor',
  'night',
  'monochrome',
] as const

export function kindLabel(kind: TagKind): string {
  return translate(`labels.kind.${kind}` as MessageKey)
}

/** 자동 분류는 slug 를 번역하고, 모르는 slug 는 그대로 보여 줍니다. */
export function categoryLabel(slug: string): string {
  return (CATEGORY_SLUGS as readonly string[]).includes(slug)
    ? translate(`category.${slug}` as MessageKey)
    : slug
}

/** 태그 이름 (캐릭터는 작품 이름을 덧붙입니다) */
export function tagLabel(tag: Pick<TagRef, 'kind' | 'name' | 'parentName'>): string {
  if (tag.kind === 'category') return categoryLabel(tag.name)
  if (tag.kind === 'character' && tag.parentName) return `${tag.name} · ${tag.parentName}`
  return tag.name
}

export function instagramUrl(handle: string) {
  return `https://www.instagram.com/${encodeURIComponent(handle)}/`
}

export function xUrl(handle: string) {
  return `https://x.com/${encodeURIComponent(handle)}`
}
