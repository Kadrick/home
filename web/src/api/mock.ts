// 서버 없이 화면을 확인하기 위한 브라우저 안 목업 API.
// npm run dev:mock 또는 미리보기 빌드에서만 쓰입니다. 새로고침하면 처음 상태로 돌아갑니다.

import { createMockUpdater } from './mockUpdate'
import { applyToPixels, isZeroAdjust } from '../lib/edit/colorMatrix'
import { gradePixels } from '../lib/edit/grade'
import { drawFrame, loadFrameFonts } from '../lib/edit/frame'
import { drawEdited, loadImage, loadedCanvas, type Loaded } from '../lib/edit/render'
import { BackgroundSource } from '../lib/edit/background'
import { decodeMask } from '../lib/edit/maskImage'
import { RetouchLayer } from '../lib/edit/retouchLayer'
import { displayTitle, sortDate, typeFromMime } from '../lib/format'
import pianoAudio from './mock-assets/piano.mp3'
import seaVideo from './mock-assets/sea.webm'
import { createMockCatalog } from './mockCatalog'
import { createMockServer } from './mockServer'
import { resizeScene, sceneImage } from './mockScenes'
import {
  ApiError,
  UploadCanceledError,
  type AnswerItem,
  type AutoAdjustStatus,
  type EditBackground,
  type EditFormat,
  type EditRecipe,
  type ImportAnswersResult,
  type ListParams,
  type Media,
  type MediaApi,
  type MediaType,
} from './types'
import type { GalleryItem } from './types'

interface Entry {
  media: Media
  url: string
  /** 사진의 가로·세로 픽셀 (공개 갤러리 목업용) */
  dims?: readonly [number, number]
}

const MB = 1024 * 1024
const DAY = 24 * 60 * 60 * 1000

/** 서버가 파생본을 만들 수 있는(=공개할 수 있는) 형식 */
const PUBLISHABLE = new Set(['image/jpeg', 'image/png', 'image/webp', 'image/gif'])
const INITIALLY_PUBLIC = [
  '서울_야경_남산.jpg',
  '제주_협재해변.jpg',
  '여의도_벚꽃길.jpg',
  '할머니댁_뒷산.jpg',
  '강릉_안목해변_일출.jpg',
]
/** 목업 사진 크기. 갤러리의 줄 맞춤을 확인하려고 세로·파노라마를 섞었습니다. 없으면 4:3 */
const PHOTO_DIMS: Record<string, readonly [number, number]> = {
  '서울_야경_남산.jpg': [1200, 1600],
  '여의도_벚꽃길.jpg': [1200, 1800],
  '할머니댁_뒷산.jpg': [1800, 1200],
  '강릉_안목해변_일출.jpg': [2400, 1000],
}

function seed(now: number): Entry[] {
  const rows: Array<[string, MediaType, string, number, number, string]> = [
    [
      '서울_야경_남산.jpg',
      'image',
      'image/jpeg',
      3.9 * MB,
      0.05,
      sceneImage('city', {
        skyTop: '#1f2a44',
        skyBottom: '#4a5a7d',
        sun: '#ffd56b',
        near: '#2a3550',
        far: '#3a4766',
      }),
    ],
    [
      '겨울_첫눈_아파트_놀이터.jpg',
      'image',
      'image/jpeg',
      4.2 * MB,
      0.2,
      sceneImage('snow', {
        skyTop: '#9fb3c8',
        skyBottom: '#dfe7ee',
        sun: '#fff',
        near: '#f5f7f9',
        far: '#dde5ec',
      }),
    ],
    [
      '지우_돌잔치_케이크.jpg',
      'image',
      'image/jpeg',
      3.1 * MB,
      0.4,
      sceneImage('cake', {
        skyTop: '#f6d9c8',
        skyBottom: '#fbeee4',
        sun: '#ffb347',
        near: '#f4a7b9',
        far: '#c98b6b',
      }),
    ],
    ['제주_협재해변_드론.mp4', 'video', 'video/mp4', 1.84 * 1024 * MB, 1.2, seaVideo],
    [
      '제주_협재해변.jpg',
      'image',
      'image/jpeg',
      5.6 * MB,
      1.3,
      sceneImage('sea', {
        skyTop: '#7fb6d9',
        skyBottom: '#d9eef7',
        sun: '#fff4c2',
        near: '#2b8db3',
        far: '#58b4cf',
      }),
    ],
    ['거실_피아노_연습_녹음.m4a', 'audio', 'audio/mp4', 8.3 * MB, 2.5, pianoAudio],
    [
      '여의도_벚꽃길.jpg',
      'image',
      'image/jpeg',
      6.0 * MB,
      9,
      sceneImage('blossom', {
        skyTop: '#cfe0ee',
        skyBottom: '#eef3f6',
        sun: '#f6c1cf',
        near: '#b8d1c0',
        far: '#7f9a86',
      }),
    ],
    ['캠핑_불멍_타임랩스.mp4', 'video', 'video/mp4', 742 * MB, 14, ''],
    [
      '할머니댁_뒷산.jpg',
      'image',
      'image/jpeg',
      4.8 * MB,
      21,
      sceneImage('hills', {
        skyTop: '#f0c27b',
        skyBottom: '#f9e3b9',
        sun: '#fff1cf',
        near: '#6c9a62',
        far: '#a3bf8a',
      }),
    ],
    ['가족여행_브이로그_1편.mkv', 'video', 'video/x-matroska', 2.6 * 1024 * MB, 40, ''],
    ['보일러_설명서.pdf', 'other', 'application/pdf', 1.2 * MB, 52, ''],
    [
      '강릉_안목해변_일출.jpg',
      'image',
      'image/jpeg',
      5.1 * MB,
      60,
      sceneImage('sea', {
        skyTop: '#f4a582',
        skyBottom: '#fde0c5',
        sun: '#fff7e0',
        near: '#3c6e91',
        far: '#6f9fbf',
      }),
    ],
  ]
  return rows.map(([name, type, mimeType, size, daysAgo, url], i) => {
    const dims = type === 'image' ? (PHOTO_DIMS[name] ?? ([1600, 1200] as const)) : undefined
    return {
      media: {
        id: `mock-${String(i + 1).padStart(3, '0')}`,
        name,
        type,
        mimeType,
        size: Math.round(size),
        createdAt: new Date(now - daysAgo * DAY).toISOString(),
        ...(PHOTO_DIMS[name] ? { width: PHOTO_DIMS[name][0], height: PHOTO_DIMS[name][1] } : {}),
        ...MOCK_PHOTO_INFO[name],
      },
      url: PHOTO_DIMS[name] ? resizeScene(url, PHOTO_DIMS[name]) : url,
      dims,
    }
  })
}

const SONY = { deviceId: 'sony-ilce-7m4', label: 'Sony ILCE-7M4', make: 'SONY', model: 'ILCE-7M4' }
const IPHONE = {
  deviceId: 'apple-iphone-15-pro',
  label: 'Apple iPhone 15 Pro',
  make: 'Apple',
  model: 'iPhone 15 Pro',
}

/** 목업 사진의 카메라·촬영 설정 (EXIF 프레임 미리보기용) */
const MOCK_PHOTO_INFO: Record<string, Pick<Media, 'camera' | 'exif' | 'takenAt'>> = {
  '서울_야경_남산.jpg': {
    takenAt: '2026-11-28T19:42:10+09:00',
    camera: SONY,
    exif: {
      lens: 'FE 24-70mm F2.8 GM II',
      iso: 3200,
      exposureTime: '1/60',
      fNumber: 2.8,
      focalLength: 35,
    },
  },
  '제주_협재해변.jpg': {
    takenAt: '2025-08-03T14:05:33+09:00',
    camera: SONY,
    exif: { lens: 'FE 20mm F1.8 G', iso: 100, exposureTime: '1/1000', fNumber: 8, focalLength: 20 },
  },
  '겨울_첫눈_아파트_놀이터.jpg': {
    takenAt: '2025-12-04T08:20:00+09:00',
    camera: IPHONE,
    exif: { iso: 50, exposureTime: '1/2700', fNumber: 1.78, focalLength: 6.86 },
  },
}

function delay(ms: number, signal?: AbortSignal): Promise<void> {
  return new Promise((resolve, reject) => {
    const t = setTimeout(resolve, ms)
    signal?.addEventListener(
      'abort',
      () => {
        clearTimeout(t)
        reject(new DOMException('aborted', 'AbortError'))
      },
      { once: true },
    )
  })
}

export function createMockApi(options: { latency?: number; now?: number } = {}): MediaApi {
  const latency = options.latency ?? 280
  // 최신순으로 보관
  let entries = seed(options.now ?? Date.now())
  let counter = entries.length

  const find = (id: string) => entries.find((e) => e.media.id === id)

  const updater = createMockUpdater()

  // 자동 보정 학습 상태. 목업은 학습기와 Claude 가 켜져 있는 것처럼 보여 줍니다.
  const learner: AutoAdjustStatus = {
    mode: 'command',
    method: 'auto-levels-v1',
    samples: 0,
    available: 0,
    seeds: 0,
    training: false,
    teacher: 'claude-opus-5-5',
  }
  let answers: AnswerItem[] = []
  const finishSeed = () => {
    const b = learner.bootstrap
    if (!b) return
    b.done += 1
    learner.seeds += 1
    learner.available += 1
    if (b.done + b.failed >= b.total) {
      b.running = false
      b.finishedAt = new Date().toISOString()
      learner.samples = learner.available
      learner.trainedAt = b.finishedAt
      learner.method = learner.samples >= 3 ? 'personal-v1' : 'auto-levels-v1'
    }
  }

  // 모델·캡션·태그. 몇 장에는 처음부터 라벨을 붙여 둡니다.
  const catalog = createMockCatalog((id) => find(id)?.media.createdAt)
  catalog.seed((name) => entries.find((e) => e.media.name === name)?.media.id)
  const mustFind = (id: string) => {
    const entry = find(id)
    if (!entry) throw new ApiError(404, 'not_found', '미디어를 찾을 수 없어요.')
    return entry
  }

  // 공개 갤러리에 올린 사진. 몇 장은 처음부터 공개해 둡니다.
  const published = new Map<string, GalleryItem>()
  const publish = (entry: Entry, at: number): GalleryItem => {
    const item: GalleryItem = {
      id: entry.media.id,
      width: entry.dims?.[0] ?? 2048,
      height: entry.dims?.[1] ?? 1536,
      publishedAt: new Date(at).toISOString(),
      thumbUrl: entry.url,
      imageUrl: entry.url,
      title: displayTitle(entry.media.name),
      takenOn: entry.media.takenAt?.slice(0, 10),
    }
    published.set(entry.media.id, item)
    return item
  }
  for (const name of INITIALLY_PUBLIC) {
    const entry = entries.find((e) => e.media.name === name)
    if (entry) publish(entry, Date.parse(entry.media.createdAt) + 60 * 60 * 1000)
  }

  return {
    async list(params: ListParams, signal) {
      await delay(latency, signal)
      const limit = params.limit ?? 24
      const filtered = entries.filter(
        (e) =>
          (!params.type || e.media.type === params.type) && catalog.matches(e.media.id, params),
      )
      if (params.sort === 'taken') {
        const at = (e: Entry) => Date.parse(sortDate(e.media, 'taken'))
        filtered.sort((a, b) => at(b) - at(a))
      }
      const start = params.cursor ? Number(params.cursor) : 0
      const page = filtered.slice(start, start + limit)
      const next = start + limit < filtered.length ? String(start + limit) : null
      return { items: page.map((e) => catalog.decorate(e.media)), nextCursor: next }
    },

    async get(id, signal) {
      await delay(latency, signal)
      return catalog.decorate(mustFind(id).media)
    },

    upload(file, { onProgress, signal } = {}) {
      return new Promise<Media>((resolve, reject) => {
        if (signal?.aborted) {
          reject(new UploadCanceledError())
          return
        }
        // 실제 네트워크 대신 파일 크기에 맞춰 진행률을 흉내 냅니다 (최대 약 4초).
        const total = Math.max(file.size, 1)
        const duration = Math.min(4000, 900 + (file.size / (40 * MB)) * 1000)
        const started = performance.now()
        const timer = setInterval(() => {
          const ratio = Math.min(1, (performance.now() - started) / duration)
          onProgress?.(Math.round(total * ratio), total)
          if (ratio < 1) return
          clearInterval(timer)
          counter += 1
          const media: Media = {
            id: `mock-${String(counter).padStart(3, '0')}`,
            name: file.name,
            mimeType: file.type || 'application/octet-stream',
            type: typeFromMime(file.type),
            size: file.size,
            createdAt: new Date().toISOString(),
          }
          entries = [{ media, url: URL.createObjectURL(file) }, ...entries]
          resolve(media)
        }, 120)
        signal?.addEventListener(
          'abort',
          () => {
            clearInterval(timer)
            reject(new UploadCanceledError())
          },
          { once: true },
        )
      })
    },

    async takenNames(names, signal) {
      await delay(latency, signal)
      return names.filter((n) => entries.some((e) => e.media.name === n))
    },

    async compareUpload(file, signal) {
      await delay(latency, signal)
      const same = entries.filter((e) => e.media.name === file.name)
      if (!same.length) return null
      const exact = same.find((e) => e.media.size === file.size)
      const media = catalog.decorate((exact ?? same[0]).media)
      // 목업은 EXIF 를 읽지 않습니다. 크기가 같으면 같은 파일, 카메라 번호 이름(DSC…)이면 다른 사진으로 칩니다.
      const kind = exact ? 'same' : /^DSC/i.test(file.name) ? 'different' : 'unknown'
      return { media, kind, count: same.length }
    },

    async replace(id, file, options = {}) {
      const old = find(id)
      const media = await this.upload(file, options)
      if (!old) return { media, result: 'replaced' }
      const drop = (gone: string) => {
        entries = entries.filter((e) => e.media.id !== gone)
        published.delete(gone)
      }
      if (old.media.size === file.size) {
        drop(media.id)
        return { media: catalog.decorate(old.media), result: 'identical' }
      }
      const unpublished = published.has(id)
      if (!options.different) {
        const l = catalog.decorate(old.media)
        catalog.setLabels(media.id, {
          caption: l.caption ?? '',
          people: (l.people ?? []).map((p) => p.id),
          tags: (l.tags ?? []).map((t) => t.id),
        })
      }
      drop(id)
      return { media: catalog.decorate(media), result: 'replaced', unpublished }
    },

    async remove(id) {
      await delay(latency)
      const entry = find(id)
      if (!entry) throw new ApiError(404, 'not_found', '미디어를 찾을 수 없어요.')
      if (entry.url.startsWith('blob:')) URL.revokeObjectURL(entry.url)
      entries = entries.filter((e) => e !== entry)
      published.delete(id)
    },

    thumbUrl(media) {
      // 목업은 썸네일을 따로 만들지 않고 원본 그림을 그대로 씁니다.
      const entry = find(media.id)
      return entry && PUBLISHABLE.has(entry.media.mimeType) ? entry.url : ''
    },

    async getPublic(id, signal) {
      await delay(latency, signal)
      if (!find(id)) throw new ApiError(404, 'not_found', '미디어를 찾을 수 없어요.')
      const item = published.get(id)
      return item ? { public: true, item } : { public: false }
    },

    async setPublic(id, value) {
      // 실제 서버는 공개할 때 파생본을 만들어서 조금 더 걸립니다.
      await delay(value ? latency * 3 : latency)
      const entry = find(id)
      if (!entry) throw new ApiError(404, 'not_found', '미디어를 찾을 수 없어요.')
      if (!value) {
        published.delete(id)
        return { public: false }
      }
      if (!PUBLISHABLE.has(entry.media.mimeType)) {
        throw new ApiError(
          422,
          'not_publishable',
          '이 파일은 아직 공개할 수 없습니다 (JPEG, PNG, WebP, GIF 사진만 공개할 수 있습니다)',
        )
      }
      return { public: true, item: published.get(id) ?? publish(entry, Date.now()) }
    },

    async site() {
      // 목업은 주소에 ?site=public 을 붙이면 공개 서버처럼 보기 전용 갤러리를 띄웁니다.
      const isPublic =
        typeof location !== 'undefined' &&
        new URLSearchParams(location.search).get('site') === 'public'
      return { mode: isPublic ? 'public' : 'admin' }
    },

    async galleryList(params, signal) {
      await delay(latency, signal)
      // 실제 서버처럼 최근에 찍은 사진부터
      const at = (item: GalleryItem) => {
        const entry = find(item.id)
        return entry ? Date.parse(sortDate(entry.media, 'taken')) : 0
      }
      const all = [...published.values()].sort((a, b) => at(b) - at(a))
      const limit = params.limit ?? 30
      const start = params.cursor ? Number(params.cursor) : 0
      const next = start + limit < all.length ? String(start + limit) : null
      return {
        items: all.slice(start, start + limit).map(catalog.decorateGallery),
        nextCursor: next,
      }
    },

    async galleryItem(id, signal) {
      await delay(latency, signal)
      const item = published.get(id)
      if (!item) throw new ApiError(404, 'not_found', '사진을 찾을 수 없어요.')
      return catalog.decorateGallery(item)
    },

    async people(sort, signal) {
      await delay(latency, signal)
      return catalog.people(sort)
    },

    async createPerson(input) {
      await delay(latency)
      return catalog.createPerson(input)
    },

    async updatePerson(id, input) {
      await delay(latency)
      return catalog.updatePerson(id, input)
    },

    async deletePerson(id) {
      await delay(latency)
      catalog.deletePerson(id)
    },

    async tags(kind, signal) {
      await delay(latency, signal)
      return catalog.tags(kind)
    },

    async createTag(input) {
      await delay(latency)
      return catalog.createTag(input)
    },

    async setLabels(id, input) {
      await delay(latency)
      const entry = mustFind(id)
      catalog.setLabels(id, input)
      return catalog.decorate(entry.media)
    },

    async updateStatus() {
      await delay(latency)
      return updater.status()
    },
    async checkUpdate() {
      await delay(latency * 2)
      return updater.check()
    },
    async applyUpdate() {
      await delay(latency)
      return updater.apply()
    },

    async health() {
      return true
    },

    async autoAdjust(id, signal) {
      await delay(latency * 2, signal)
      const entry = find(id)
      if (!entry) throw new ApiError(404, 'not_found', '미디어를 찾을 수 없어요.')
      if (entry.media.type !== 'image') {
        throw new ApiError(415, 'unsupported_image', '이 형식은 아직 편집할 수 없습니다.')
      }
      // 목업은 실제 분석 대신 id 에 따라 조금씩 다른 그럴듯한 값을 돌려줍니다.
      let h = 0
      for (const ch of id) h = (h * 31 + ch.charCodeAt(0)) >>> 0
      const jitter = (h % 100) / 1000
      return {
        adjust: {
          brightness: 0.08 + jitter,
          contrast: 0.16,
          saturation: 0.12,
          warmth: h % 2 ? 0.06 : -0.04,
        },
        method: 'auto-levels-v1',
        samples: 0,
      }
    },

    ...createMockServer(
      (signal) => delay(latency, signal),
      () => {
        const byType = new Map<Media['type'], { count: number; bytes: number }>()
        for (const { media } of entries) {
          const t = byType.get(media.type) ?? { count: 0, bytes: 0 }
          byType.set(media.type, { count: t.count + 1, bytes: t.bytes + media.size })
        }
        return [...byType].map(([type, t]) => ({ type, ...t }))
      },
    ),

    async autoAdjustStatus(signal) {
      await delay(latency, signal)
      return structuredClone(learner)
    },

    async trainAutoAdjust() {
      await delay(latency)
      learner.samples = learner.available
      learner.trainedAt = new Date().toISOString()
      return structuredClone(learner)
    },

    async bootstrapAutoAdjust(count) {
      await delay(latency)
      if (learner.bootstrap?.running) {
        throw new ApiError(409, 'bootstrapping', '이미 처음 정답을 만드는 중입니다')
      }
      const total = Math.min(count, entries.filter((e) => e.media.type === 'image').length)
      learner.bootstrap = {
        running: true,
        total,
        done: 0,
        failed: 0,
        startedAt: new Date().toISOString(),
      }
      const started = structuredClone(learner.bootstrap)
      if (latency === 0) {
        for (let i = 0; i < total; i++) finishSeed()
      } else {
        // 한 장에 몇 초 걸리는 것처럼 천천히 채웁니다.
        const tick = () => {
          finishSeed()
          if (learner.bootstrap?.running) setTimeout(tick, latency * 4)
        }
        setTimeout(tick, latency * 4)
      }
      return started
    },

    async exportAnswers() {
      await delay(latency)
      return { items: structuredClone(answers) }
    },

    async importAnswers(file) {
      await delay(latency)
      const matched: ImportAnswersResult['matched'] = []
      const missing: string[] = []
      for (const item of file.items) {
        const hit =
          (item.mediaId ? find(item.mediaId) : undefined) ??
          entries.find((e) => e.media.type === 'image' && e.media.name === item.name)
        if (!hit) {
          missing.push(item.name)
          continue
        }
        matched.push({ name: item.name, mediaId: hit.media.id, mediaName: hit.media.name })
        answers = answers.filter((a) => a.mediaId !== hit.media.id)
        answers.push({ ...item, mediaId: hit.media.id })
      }
      learner.seeds = learner.available = learner.samples = answers.length
      return { matched, missing }
    },

    async subjectMask(id, signal) {
      await delay(latency * 4, signal)
      if (!find(id)) throw new ApiError(404, 'not_found', '미디어를 찾을 수 없어요.')
      return mockSubject()
    },

    async saveEdit(id, recipe) {
      await delay(latency * 2)
      const entry = find(id)
      if (!entry) throw new ApiError(404, 'not_found', '미디어를 찾을 수 없어요.')
      const format =
        recipe.output?.format ?? (entry.media.mimeType === 'image/png' ? 'png' : 'jpeg')
      const rendered = await renderMockEdit(entry.url, recipe, format)
      const url = rendered?.url ?? entry.url
      counter += 1
      const base = entry.media.name.replace(/\.[^.]*$/, '').replace(/ 편집본$/, '')
      const ext = format === 'jpeg' ? 'jpg' : format
      const media: Media = {
        id: `mock-${String(counter).padStart(3, '0')}`,
        name: `${base} 편집본.${ext}`,
        mimeType: `image/${format}`,
        type: 'image',
        size: rendered?.size ?? Math.round(entry.media.size * 0.9),
        width: rendered?.width ?? recipe.resize?.width ?? null,
        height: rendered?.height ?? recipe.resize?.height ?? null,
        createdAt: new Date().toISOString(),
        takenAt: entry.media.takenAt,
        sourceId: entry.media.id,
      }
      entries = [{ media, url }, ...entries]
      return media
    },

    contentUrl(media) {
      // 목업 영상/오디오는 실제 파일이 없어서 빈 주소를 돌려줍니다. 화면은 "미리보기 없음"으로 처리합니다.
      return find(media.id)?.url ?? ''
    },
  }
}

/** 목업 인물 찾기: 가운데에 선 사람 모양 */
async function mockSubject(): Promise<Blob> {
  const canvas = document.createElement('canvas')
  canvas.width = canvas.height = 512
  const ctx = canvas.getContext('2d')
  if (ctx) {
    ctx.fillRect(0, 0, 512, 512)
    ctx.fillStyle = '#fff'
    ctx.beginPath()
    ctx.ellipse(256, 160, 60, 80, 0, 0, Math.PI * 2)
    ctx.ellipse(256, 460, 130, 240, 0, 0, Math.PI * 2)
    ctx.fill()
  }
  return new Promise((resolve) => canvas.toBlob((b) => resolve(b ?? new Blob()), 'image/png'))
}

async function renderMockBackground(image: Loaded, { mask, ...values }: EditBackground) {
  const canvas = loadedCanvas(image.naturalWidth, image.naturalHeight)
  const ctx = canvas.getContext('2d')
  if (!ctx) return image
  ctx.drawImage(image, 0, 0, canvas.width, canvas.height)
  const { width: w, height: h } = canvas
  const pixels = ctx.getImageData(0, 0, w, h)
  new BackgroundSource({ data: pixels.data, w, h }).apply(
    await decodeMask(mask),
    values,
    pixels.data,
  )
  ctx.putImageData(pixels, 0, 0)
  return canvas
}

/** 목업 저장: 서버 대신 브라우저에서 편집을 적용한 이미지를 만듭니다. canvas 가 없으면 null. */
async function renderMockEdit(
  src: string,
  recipe: EditRecipe,
  format: EditFormat,
): Promise<{ url: string; size: number; width: number; height: number } | null> {
  if (!src || typeof document === 'undefined') return null
  try {
    const loaded = await loadImage(src)
    const retouched = recipe.retouch?.length
      ? (RetouchLayer.create(loaded)?.sync(recipe.retouch) ?? loaded)
      : loaded
    const img = recipe.background
      ? await renderMockBackground(retouched, recipe.background)
      : retouched
    const canvas = document.createElement('canvas')
    const ok = drawEdited(canvas, img, {
      rotate: recipe.rotate,
      flipH: recipe.flipH,
      crop: recipe.crop,
      maxSize: 2400,
    })
    if (!ok) return null
    if (recipe.grade || !isZeroAdjust(recipe.adjust)) {
      const ctx = canvas.getContext('2d')!
      const data = ctx.getImageData(0, 0, canvas.width, canvas.height)
      if (recipe.grade) gradePixels(data.data, canvas.width, canvas.height, recipe.grade)
      applyToPixels(data.data, recipe.adjust)
      ctx.putImageData(data, 0, 0)
    }
    let photo = canvas
    if (recipe.resize) {
      photo = document.createElement('canvas')
      photo.width = recipe.resize.width
      photo.height = recipe.resize.height
      const pctx = photo.getContext('2d')!
      pctx.imageSmoothingQuality = 'high'
      pctx.drawImage(canvas, 0, 0, photo.width, photo.height)
    }
    let out = photo
    if (recipe.frame) {
      await loadFrameFonts(recipe.frame.font)
      out = document.createElement('canvas')
      if (!drawFrame(out, photo.width, photo.height, recipe.frame, 1, photo)) return null
    }
    const quality = (recipe.output?.quality ?? (format === 'webp' ? 90 : 92)) / 100
    const blob = await new Promise<Blob | null>((resolve) =>
      out.toBlob(resolve, `image/${format}`, quality),
    )
    return blob
      ? { url: URL.createObjectURL(blob), size: blob.size, width: out.width, height: out.height }
      : null
  } catch {
    return null
  }
}
