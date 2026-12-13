import type { MediaType } from '../api/types'

const UNITS = ['B', 'KB', 'MB', 'GB', 'TB']

export function formatBytes(bytes: number): string {
  if (!Number.isFinite(bytes) || bytes < 0) return '-'
  let value = bytes
  let unit = 0
  while (value >= 1024 && unit < UNITS.length - 1) {
    value /= 1024
    unit += 1
  }
  const digits = unit === 0 || value >= 100 ? 0 : 1
  return `${value.toFixed(digits)} ${UNITS[unit]}`
}

const dateFmt = new Intl.DateTimeFormat('ko-KR', { year: 'numeric', month: 'long', day: 'numeric' })
const dateTimeFmt = new Intl.DateTimeFormat('ko-KR', {
  year: 'numeric',
  month: 'long',
  day: 'numeric',
  hour: 'numeric',
  minute: '2-digit',
})

export function formatDate(iso: string): string {
  const d = new Date(iso)
  return Number.isNaN(d.getTime()) ? '-' : dateFmt.format(d)
}

export function formatDateTime(iso: string): string {
  const d = new Date(iso)
  return Number.isNaN(d.getTime()) ? '-' : dateTimeFmt.format(d)
}

/** 목록용 짧은 날짜: 오늘, 어제, n일 전, 그 이후는 날짜 */
export function formatRelativeDay(iso: string, now: Date = new Date()): string {
  const d = new Date(iso)
  if (Number.isNaN(d.getTime())) return '-'
  const startOf = (x: Date) => new Date(x.getFullYear(), x.getMonth(), x.getDate()).getTime()
  const days = Math.round((startOf(now) - startOf(d)) / 86_400_000)
  if (days <= 0) return '오늘'
  if (days === 1) return '어제'
  if (days < 7) return `${days}일 전`
  return dateFmt.format(d)
}

export const TYPE_LABEL: Record<MediaType, string> = {
  video: '영상',
  image: '사진',
  audio: '오디오',
  other: '기타',
}

export function isMediaType(value: string | null): value is MediaType {
  return value === 'video' || value === 'image' || value === 'audio' || value === 'other'
}

export function fileExtension(name: string): string {
  const dot = name.lastIndexOf('.')
  return dot > 0 && dot < name.length - 1 ? name.slice(dot + 1) : ''
}

/** 화면 제목용 이름: 확장자를 떼고 밑줄을 띄어쓰기로 바꿉니다. 원래 파일명은 따로 보여줍니다. */
export function displayTitle(name: string): string {
  const ext = fileExtension(name)
  const base = ext ? name.slice(0, -(ext.length + 1)) : name
  const title = base.replace(/[_]+/g, ' ').replace(/\s+/g, ' ').trim()
  return title || name
}

export interface DateGroup<T> {
  key: string
  label: string
  items: T[]
}

const monthFmt = new Intl.DateTimeFormat('ko-KR', { year: 'numeric', month: 'long' })

/** 최신순 목록을 최근 7일, 그 이전은 달별로 묶습니다. */
export function groupByPeriod<T extends { createdAt: string }>(
  items: T[],
  now: Date = new Date(),
): DateGroup<T>[] {
  const startOfToday = new Date(now.getFullYear(), now.getMonth(), now.getDate()).getTime()
  const groups: DateGroup<T>[] = []
  for (const item of items) {
    const d = new Date(item.createdAt)
    let key: string
    let label: string
    if (Number.isNaN(d.getTime())) {
      key = 'unknown'
      label = '날짜 없음'
    } else {
      const days = Math.floor(
        (startOfToday - new Date(d.getFullYear(), d.getMonth(), d.getDate()).getTime()) /
          86_400_000,
      )
      if (days < 7) {
        key = 'week'
        label = '최근 7일'
      } else {
        key = `${d.getFullYear()}-${d.getMonth()}`
        label = monthFmt.format(d)
      }
    }
    const last = groups[groups.length - 1]
    if (last && last.key === key) last.items.push(item)
    else groups.push({ key, label, items: [item] })
  }
  return groups
}

export function typeFromMime(mime: string): MediaType {
  if (mime.startsWith('video/')) return 'video'
  if (mime.startsWith('image/')) return 'image'
  if (mime.startsWith('audio/')) return 'audio'
  return 'other'
}
