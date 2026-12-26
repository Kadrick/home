import { describe, expect, it } from 'vitest'
import { createMockApi } from './mock'

describe('mock api', () => {
  it('종류 필터와 커서 페이지 넘김을 흉내 낸다', async () => {
    const api = createMockApi({ latency: 0 })
    const first = await api.list({ limit: 5 })
    expect(first.items).toHaveLength(5)
    expect(first.nextCursor).not.toBeNull()

    const second = await api.list({ limit: 5, cursor: first.nextCursor! })
    expect(second.items[0].id).not.toBe(first.items[0].id)

    const videos = await api.list({ type: 'video' })
    expect(videos.items.every((m) => m.type === 'video')).toBe(true)
  })

  it('없는 항목은 404', async () => {
    const api = createMockApi({ latency: 0 })
    await expect(api.get('nope')).rejects.toMatchObject({ status: 404 })
  })
})

describe('mock api 공개 설정', () => {
  it('사진은 공개하고 취소할 수 있다', async () => {
    const api = createMockApi({ latency: 0 })
    // mock-002 는 처음엔 비공개인 사진
    await expect(api.getPublic('mock-002')).resolves.toEqual({ public: false })
    const on = await api.setPublic('mock-002', true)
    expect(on).toMatchObject({ public: true, item: { id: 'mock-002' } })
    await expect(api.getPublic('mock-002')).resolves.toMatchObject({ public: true })
    await expect(api.setPublic('mock-002', false)).resolves.toEqual({ public: false })
  })

  it('사진이 아니면 422 not_publishable', async () => {
    const api = createMockApi({ latency: 0 })
    const { items } = await api.list({ type: 'video' })
    await expect(api.setPublic(items[0].id, true)).rejects.toMatchObject({
      status: 422,
      code: 'not_publishable',
    })
  })

  it('몇 장은 처음부터 공개돼 있다', async () => {
    const api = createMockApi({ latency: 0 })
    await expect(api.getPublic('mock-005')).resolves.toMatchObject({ public: true })
  })
})

describe('mock api 모델·태그', () => {
  it('모델·작품으로 거르면 캐릭터가 붙은 사진도 나온다', async () => {
    const api = createMockApi({ latency: 0 })
    const people = await api.people('count')
    const haru = people.find((p) => p.name === '하루')!
    expect(haru.mediaCount).toBe(2)
    const byHaru = await api.list({ person: haru.id })
    expect(byHaru.items.map((m) => m.name).sort()).toEqual([
      '서울_야경_남산.jpg',
      '제주_협재해변.jpg',
    ])

    const ba = (await api.tags('work')).find((t) => t.name === '블루 아카이브')!
    const byWork = await api.list({ tag: ba.id })
    expect(byWork.items).toHaveLength(2)
    const night = byWork.items.find((m) => m.name === '서울_야경_남산.jpg')!
    expect(night.tags?.find((t) => t.kind === 'character')).toMatchObject({
      name: '호시노',
      parentName: '블루 아카이브',
    })
    expect(night.tags?.find((t) => t.name === 'night')).toMatchObject({ source: 'auto' })
  })

  it('라벨을 바꾸면 빠진 자동 태그는 숨고, 공개 갤러리에는 자동 분류가 안 나간다', async () => {
    const api = createMockApi({ latency: 0 })
    const night = (await api.list({ limit: 50 })).items.find(
      (m) => m.name === '서울_야경_남산.jpg',
    )!
    const keep = night.tags!.filter((t) => t.name !== 'cityscape').map((t) => t.id)
    const saved = await api.setLabels(night.id, { caption: ' 새 캡션 ', people: [], tags: keep })
    expect(saved.caption).toBe('새 캡션')
    expect(saved.people).toEqual([])
    expect(saved.tags!.map((t) => t.name)).not.toContain('cityscape')

    const gallery = await api.galleryItem(night.id)
    expect(gallery.caption).toBe('새 캡션')
    expect(gallery.tags!.every((t) => t.kind !== 'category')).toBe(true)
  })

  it('모델 SNS 주소는 아이디만 남기고, 같은 이름은 409', async () => {
    const api = createMockApi({ latency: 0 })
    const p = await api.createPerson({
      name: '새 모델',
      instagram: 'https://www.instagram.com/new.model/',
      x: '@new_model',
      note: '',
    })
    expect(p).toMatchObject({ instagram: 'new.model', x: 'new_model', mediaCount: 0 })
    await expect(
      api.createPerson({ name: '새 모델', instagram: '', x: '', note: '' }),
    ).rejects.toMatchObject({ status: 409 })
    await expect(
      api.createPerson({ name: 'y', instagram: 'https://evil.example/a', x: '', note: '' }),
    ).rejects.toMatchObject({ code: 'invalid_instagram' })
  })

  it('갤러리는 공개한 순서가 아니라 최근에 찍은 순서로 나온다', async () => {
    const api = createMockApi({ latency: 0 })
    const { items } = await api.list({ type: 'image', sort: 'taken' })
    const { items: before } = await api.galleryList({})
    const cake = items.find((m) => m.name === '지우_돌잔치_케이크.jpg')!
    const snow = items.find((m) => m.name === '겨울_첫눈_아파트_놀이터.jpg')!
    await api.setPublic(cake.id, true)
    await api.setPublic(snow.id, true)
    const { items: after } = await api.galleryList({})
    expect(after).toHaveLength(before.length + 2)
    const publicIds = new Set(after.map((g) => g.id))
    expect(after.map((g) => g.id)).toEqual(
      items.filter((m) => publicIds.has(m.id)).map((m) => m.id),
    )
  })
})
