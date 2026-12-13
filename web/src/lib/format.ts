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
/** 파일 이름을 확장자 앞부분과 확장자로 나눈다. 확장자가 없으면 ext 는 빈 문자열. */
export function splitName(name: string): { base: string; ext: string } {
  const ext = fileExtension(name)
  return { base: ext ? name.slice(0, -(ext.length + 1)) : name, ext }
}

export function displayTitle(name: string): string {
  const { base } = splitName(name)
  const title = base.replace(/[_]+/g, ' ').replace(/\s+/g, ' ').trim()
  return title || name
}

export interface DateGroup<T> {
  key: string
  label: string
  items: T[]
}

const dayFmt = new Intl.DateTimeFormat('ko-KR', { month: 'long', day: 'numeric', weekday: 'long' })
const dayWithYearFmt = new Intl.DateTimeFormat('ko-KR', {
  year: 'numeric',
  month: 'long',
  day: 'numeric',
  weekday: 'long',
})
const timeFmt = new Intl.DateTimeFormat('ko-KR', { hour: 'numeric', minute: '2-digit' })

export function formatTime(iso: string): string {
  const d = new Date(iso)
  return Number.isNaN(d.getTime()) ? '-' : timeFmt.format(d)
}

/** 최신순 목록을 올린 날짜별로 묶습니다. 오늘과 어제는 그대로 부르고, 올해가 아니면 연도를 붙입니다. */
export function groupByDay<T extends { createdAt: string }>(
  items: T[],
  now: Date = new Date(),
): DateGroup<T>[] {
  const startOfToday = new Date(now.getFullYear(), now.getMonth(), now.getDate()).getTime()
  const groups: DateGroup<T>[] = []
  for (const item of items) {
    const d = new Date(item.createdAt)
    let key = 'unknown'
    let label = '날짜 없음'
    if (!Number.isNaN(d.getTime())) {
      const day = new Date(d.getFullYear(), d.getMonth(), d.getDate()).getTime()
      const days = Math.round((startOfToday - day) / 86_400_000)
      key = `${d.getFullYear()}-${d.getMonth() + 1}-${d.getDate()}`
      if (days <= 0) label = '오늘'
      else if (days === 1) label = '어제'
      else if (d.getFullYear() === now.getFullYear()) label = dayFmt.format(d)
      else label = dayWithYearFmt.format(d)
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
