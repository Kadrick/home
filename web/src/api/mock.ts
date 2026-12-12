// 서버 없이 화면을 확인하기 위한 브라우저 안 목업 API.
// npm run dev:mock 또는 미리보기 빌드에서만 쓰입니다. 새로고침하면 처음 상태로 돌아갑니다.

import { sceneImage } from './mockScenes'
import {
  ApiError,
  UploadCanceledError,
  type ListParams,
  type Media,
  type MediaApi,
  type MediaType,
} from './types'

interface Entry {
  media: Media
  url: string
}

const MB = 1024 * 1024
const DAY = 24 * 60 * 60 * 1000

function seed(now: number): Entry[] {
  const rows: Array<[string, MediaType, string, number, number, string]> = [
    [
      '겨울_첫눈_아파트_놀이터.jpg',
      'image',
      'image/jpeg',
      4.2 * MB,
      0.1,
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
    ['제주_협재해변_드론.mp4', 'video', 'video/mp4', 1.84 * 1024 * MB, 1.2, ''],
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
    ['거실_피아노_연습_녹음.m4a', 'audio', 'audio/mp4', 8.3 * MB, 2.5, ''],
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
    [
      '서울_야경_남산.jpg',
      'image',
      'image/jpeg',
      3.9 * MB,
      33,
      sceneImage('city', {
        skyTop: '#1f2a44',
        skyBottom: '#4a5a7d',
        sun: '#ffd56b',
        near: '#2a3550',
        far: '#3a4766',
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
  return rows.map(([name, type, mimeType, size, daysAgo, url], i) => ({
    media: {
      id: `mock-${String(i + 1).padStart(3, '0')}`,
      name,
      type,
      mimeType,
      size: Math.round(size),
      createdAt: new Date(now - daysAgo * DAY).toISOString(),
    },
    url,
  }))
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

export function typeFromMime(mime: string): MediaType {
  if (mime.startsWith('video/')) return 'video'
  if (mime.startsWith('image/')) return 'image'
  if (mime.startsWith('audio/')) return 'audio'
  return 'other'
}

export function createMockApi(options: { latency?: number; now?: number } = {}): MediaApi {
  const latency = options.latency ?? 280
  // 최신순으로 보관
  let entries = seed(options.now ?? Date.now())
  let counter = entries.length

  const find = (id: string) => entries.find((e) => e.media.id === id)

  return {
    async list(params: ListParams, signal) {
      await delay(latency, signal)
      const limit = params.limit ?? 24
      const filtered = entries.filter((e) => !params.type || e.media.type === params.type)
      const start = params.cursor ? Number(params.cursor) : 0
      const page = filtered.slice(start, start + limit)
      const next = start + limit < filtered.length ? String(start + limit) : null
      return { items: page.map((e) => e.media), nextCursor: next }
    },

    async get(id, signal) {
      await delay(latency, signal)
      const entry = find(id)
      if (!entry) throw new ApiError(404, 'not_found', '미디어를 찾을 수 없어요.')
      return entry.media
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

    async remove(id) {
      await delay(latency)
      const entry = find(id)
      if (!entry) throw new ApiError(404, 'not_found', '미디어를 찾을 수 없어요.')
      if (entry.url.startsWith('blob:')) URL.revokeObjectURL(entry.url)
      entries = entries.filter((e) => e !== entry)
    },

    contentUrl(media) {
      // 목업 영상/오디오는 실제 파일이 없어서 빈 주소를 돌려줍니다. 화면은 "미리보기 없음"으로 처리합니다.
      return find(media.id)?.url ?? ''
    },
  }
}
