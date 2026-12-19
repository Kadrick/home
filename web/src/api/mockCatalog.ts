// 목업 API 의 모델·캡션·태그 저장소. 서버(internal/catalog)와 같은 규칙을 흉내 냅니다.

import {
  ApiError,
  type GalleryItem,
  type LabelsInput,
  type ListParams,
  type Media,
  type Person,
  type PersonInput,
  type PeopleSort,
  type Tag,
  type TagInput,
  type TagKind,
  type TagRef,
} from './types'

interface StoredTag {
  id: string
  kind: TagKind
  name: string
  parentId?: string
}

interface Attached {
  tagId: string
  source: 'manual' | 'auto' | 'rejected'
  confidence?: number
  analyzer?: string
}

interface Labels {
  caption: string
  people: string[]
  tags: Attached[]
}

const IG = /^[A-Za-z0-9._]{1,30}$/
const X = /^[A-Za-z0-9_]{1,15}$/

/** '@아이디', 프로필 주소를 아이디로 바꿉니다. 맞지 않으면 null */
export function normalizeHandle(value: string, hosts: string[], re: RegExp): string | null {
  let v = value.trim()
  if (!v) return ''
  const low = v.toLowerCase()
  if (
    /^https?:\/\//.test(low) ||
    hosts.some((h) => low.startsWith(`${h}/`) || low.startsWith(`www.${h}/`))
  ) {
    try {
      const url = new URL(v.includes('://') ? v : `https://${v}`)
      const host = url.hostname.toLowerCase().replace(/^(www|mobile)\./, '')
      if (!hosts.includes(host)) return null
      v = url.pathname.split('/').filter(Boolean)[0] ?? ''
    } catch {
      return null
    }
  }
  v = v.replace(/^@/, '')
  return re.test(v) ? v : null
}

const same = (a: string, b: string) => a.toLocaleLowerCase() === b.toLocaleLowerCase()

export function createMockCatalog(sortAtOf: (mediaId: string) => string | undefined) {
  let counter = 0
  const nextId = (prefix: string) => `${prefix}-${String(++counter).padStart(3, '0')}`
  const people = new Map<string, Person>()
  const tags = new Map<string, StoredTag>()
  const labels = new Map<string, Labels>()

  const labelsOf = (mediaId: string): Labels =>
    labels.get(mediaId) ?? { caption: '', people: [], tags: [] }

  const visibleTags = (mediaId: string) =>
    labelsOf(mediaId).tags.filter((t) => t.source !== 'rejected')

  const tagRef = (a: Attached): TagRef => {
    const tag = tags.get(a.tagId)!
    const parent = tag.parentId ? tags.get(tag.parentId) : undefined
    return {
      id: tag.id,
      kind: tag.kind,
      name: tag.name,
      ...(parent && { parentId: parent.id, parentName: parent.name }),
      source: a.source === 'auto' ? 'auto' : 'manual',
      ...(a.source === 'auto' && { confidence: a.confidence, analyzer: a.analyzer }),
    }
  }

  const peopleRefs = (mediaId: string) =>
    labelsOf(mediaId)
      .people.map((id) => people.get(id))
      .filter((p): p is Person => !!p)
      .map(({ id, name, instagram, x }) => ({ id, name, instagram, x }))

  const cleanPerson = (input: PersonInput, selfId?: string): PersonInput => {
    const name = input.name.trim()
    if (!name) throw new ApiError(400, 'invalid_name', '이름을 입력해 주세요')
    if ([...people.values()].some((p) => p.id !== selfId && same(p.name, name))) {
      throw new ApiError(409, 'duplicate', '같은 이름이 이미 있습니다')
    }
    const instagram = normalizeHandle(input.instagram, ['instagram.com'], IG)
    if (instagram === null) {
      throw new ApiError(400, 'invalid_instagram', '인스타그램 아이디나 주소가 올바르지 않습니다')
    }
    const x = normalizeHandle(input.x, ['x.com', 'twitter.com'], X)
    if (x === null)
      throw new ApiError(400, 'invalid_x', 'X(트위터) 아이디나 주소가 올바르지 않습니다')
    return { name, instagram, x, note: input.note.trim() }
  }

  const findTag = (kind: TagKind, name: string, parentId?: string) =>
    [...tags.values()].find(
      (t) => t.kind === kind && same(t.name, name) && (t.parentId ?? '') === (parentId ?? ''),
    )

  const api = {
    decorate(media: Media): Media {
      const l = labelsOf(media.id)
      return {
        ...media,
        caption: l.caption,
        people: peopleRefs(media.id),
        tags: visibleTags(media.id).map(tagRef),
      }
    },

    matches(mediaId: string, params: Pick<ListParams, 'person' | 'tag'>) {
      if (params.person && !labelsOf(mediaId).people.includes(params.person)) return false
      if (params.tag) {
        const hit = visibleTags(mediaId).some(
          (a) => a.tagId === params.tag || tags.get(a.tagId)?.parentId === params.tag,
        )
        if (!hit) return false
      }
      return true
    },

    /** 공개 갤러리용: 자동 분류와 출처 정보는 뺍니다 */
    decorateGallery(item: GalleryItem): GalleryItem {
      return {
        ...item,
        caption: labelsOf(item.id).caption,
        people: peopleRefs(item.id),
        tags: visibleTags(item.id)
          .map(tagRef)
          .filter((t) => t.kind !== 'category')
          .map(({ id, kind, name, parentId, parentName }) => ({
            id,
            kind,
            name,
            ...(parentId && { parentId, parentName }),
            source: 'manual' as const,
          })),
      }
    },

    people(sort: PeopleSort): Person[] {
      const rows = [...people.values()].map((p) => {
        const ids = [...labels.entries()]
          .filter(([, l]) => l.people.includes(p.id))
          .map(([id]) => id)
        const last = ids
          .map(sortAtOf)
          .filter((v): v is string => !!v)
          .sort()
          .at(-1)
        return { ...p, mediaCount: ids.length, lastAt: last }
      })
      rows.sort((a, b) => a.name.localeCompare(b.name))
      if (sort === 'count') rows.sort((a, b) => b.mediaCount - a.mediaCount)
      if (sort === 'recent') rows.sort((a, b) => (b.lastAt ?? '').localeCompare(a.lastAt ?? ''))
      return rows
    },

    createPerson(input: PersonInput): Person {
      const clean = cleanPerson(input)
      const person: Person = {
        id: nextId('person'),
        ...clean,
        mediaCount: 0,
        createdAt: new Date().toISOString(),
      }
      people.set(person.id, person)
      return api.people('name').find((p) => p.id === person.id)!
    },

    updatePerson(id: string, input: PersonInput): Person {
      const cur = people.get(id)
      if (!cur) throw new ApiError(404, 'not_found', '모델을 찾을 수 없습니다')
      people.set(id, { ...cur, ...cleanPerson(input, id) })
      return api.people('name').find((p) => p.id === id)!
    },

    deletePerson(id: string) {
      if (!people.delete(id)) throw new ApiError(404, 'not_found', '모델을 찾을 수 없습니다')
      for (const l of labels.values()) l.people = l.people.filter((p) => p !== id)
    },

    tags(kind?: TagKind): Tag[] {
      return [...tags.values()]
        .filter((t) => !kind || t.kind === kind)
        .map((t) => ({
          ...t,
          mediaCount: [...labels.keys()].filter((m) => visibleTags(m).some((a) => a.tagId === t.id))
            .length,
        }))
        .sort((a, b) => a.kind.localeCompare(b.kind) || a.name.localeCompare(b.name))
    },

    createTag(input: TagInput): Tag {
      const name = input.name.split(/\s+/).filter(Boolean).join(' ')
      if (!name) throw new ApiError(400, 'invalid_name', '태그 이름을 입력해 주세요')
      if (input.parentId) {
        if (input.kind !== 'character' || tags.get(input.parentId)?.kind !== 'work') {
          throw new ApiError(400, 'invalid_parentId', 'parentId 는 작품(work) 태그여야 합니다')
        }
      }
      const existing = findTag(input.kind, name, input.parentId)
      const tag = existing ?? {
        id: nextId('tag'),
        kind: input.kind,
        name,
        ...(input.parentId && { parentId: input.parentId }),
      }
      tags.set(tag.id, tag)
      return api.tags().find((t) => t.id === tag.id)!
    },

    setLabels(mediaId: string, input: LabelsInput) {
      const unknownTag = input.tags.find((id) => !tags.has(id))
      if (unknownTag) throw new ApiError(400, 'invalid_tags', `없는 태그입니다: ${unknownTag}`)
      const unknownPerson = input.people.find((id) => !people.has(id))
      if (unknownPerson)
        throw new ApiError(400, 'invalid_people', `없는 모델입니다: ${unknownPerson}`)
      const cur = labelsOf(mediaId)
      const want = [...new Set(input.tags)]
      const next: Attached[] = []
      for (const a of cur.tags) {
        if (want.includes(a.tagId))
          next.push(a.source === 'rejected' ? { tagId: a.tagId, source: 'manual' } : a)
        else if (a.source === 'auto' || a.source === 'rejected')
          next.push({ ...a, source: 'rejected' })
      }
      for (const id of want) {
        if (!next.some((a) => a.tagId === id)) next.push({ tagId: id, source: 'manual' })
      }
      labels.set(mediaId, {
        caption: input.caption.trim(),
        people: [...new Set(input.people)],
        tags: next,
      })
    },

    /** 자동 태깅 흉내 (시드용) */
    attachAuto(mediaId: string, slug: string, confidence: number) {
      const tag = findTag('category', slug) ?? api.createTag({ kind: 'category', name: slug })
      const l = labelsOf(mediaId)
      if (!l.tags.some((a) => a.tagId === tag.id)) {
        l.tags.push({ tagId: tag.id, source: 'auto', confidence, analyzer: 'mock-heuristic' })
      }
      labels.set(mediaId, l)
    },

    /** 목업 시작 데이터: 이름으로 미디어를 찾아 라벨을 붙입니다 */
    seed(idOf: (name: string) => string | undefined) {
      const haru = api.createPerson({
        name: '하루',
        instagram: 'haru.cos',
        x: 'haru_cos',
        note: '',
      })
      const mio = api.createPerson({
        name: '미오',
        instagram: 'mio.cosplay',
        x: '',
        note: '주로 원신',
      })
      api.createPerson({ name: 'Aki', instagram: '', x: 'aki_layer', note: '' })
      const comic = api.createTag({ kind: 'event', name: '코믹월드 2026 여름' })
      const festa = api.createTag({ kind: 'event', name: '부산 서브컬처 페스티벌' })
      const ba = api.createTag({ kind: 'work', name: '블루 아카이브' })
      const gi = api.createTag({ kind: 'work', name: '원신' })
      const hoshino = api.createTag({ kind: 'character', name: '호시노', parentId: ba.id })
      const furina = api.createTag({ kind: 'character', name: '푸리나', parentId: gi.id })
      const outdoor = api.createTag({ kind: 'general', name: '야외' })

      const label = (name: string, caption: string, who: string[], tagIds: string[]) => {
        const id = idOf(name)
        if (id) api.setLabels(id, { caption, people: who, tags: tagIds })
      }
      label(
        '서울_야경_남산.jpg',
        '코믹월드 끝나고 남산에서 야간 촬영',
        [haru.id],
        [comic.id, hoshino.id],
      )
      label(
        '여의도_벚꽃길.jpg',
        '부산 서브컬처 페스티벌 2일차, 벚꽃 아래',
        [mio.id],
        [festa.id, furina.id, outdoor.id],
      )
      label('제주_협재해변.jpg', '', [haru.id, mio.id], [ba.id, outdoor.id])
      for (const [name, slug, c] of [
        ['서울_야경_남산.jpg', 'night', 0.93],
        ['서울_야경_남산.jpg', 'cityscape', 0.71],
        ['제주_협재해변.jpg', 'landscape', 0.88],
        ['여의도_벚꽃길.jpg', 'portrait', 0.64],
      ] as const) {
        const id = idOf(name)
        if (id) api.attachAuto(id, slug, c)
      }
    },
  }
  return api
}
