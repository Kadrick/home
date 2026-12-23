import type { Media, MediaSort, MediaType } from '../api/types'
import { getLang, locale, translate, type Lang } from '../i18n'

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

/** 언어마다 한 번만 만드는 날짜 형식기 */
const formatters = new Map<string, Intl.DateTimeFormat>()
function fmt(name: string, options: Intl.DateTimeFormatOptions, lang: Lang = getLang()) {
  const key = `${lang}:${name}`
  let f = formatters.get(key)
  if (!f) {
    f = new Intl.DateTimeFormat(locale(lang), options)
    formatters.set(key, f)
  }
  return f
}

const DATE: Intl.DateTimeFormatOptions = { year: 'numeric', month: 'long', day: 'numeric' }
const DATE_TIME: Intl.DateTimeFormatOptions = { ...DATE, hour: 'numeric', minute: '2-digit' }
const DAY: Intl.DateTimeFormatOptions = { month: 'long', day: 'numeric', weekday: 'long' }
const DAY_YEAR: Intl.DateTimeFormatOptions = { ...DAY, year: 'numeric' }
const TIME: Intl.DateTimeFormatOptions = { hour: 'numeric', minute: '2-digit' }
const dateFmt = { format: (d: Date) => fmt('date', DATE).format(d) }
const dateTimeFmt = { format: (d: Date) => fmt('dateTime', DATE_TIME).format(d) }
const dayFmt = { format: (d: Date) => fmt('day', DAY).format(d) }
const dayWithYearFmt = { format: (d: Date) => fmt('dayYear', DAY_YEAR).format(d) }
const timeFmt = { format: (d: Date) => fmt('time', TIME).format(d) }

export function formatDate(iso: string): string {
  const d = new Date(iso)
  return Number.isNaN(d.getTime()) ? '-' : dateFmt.format(d)
}

export function formatDateTime(iso: string): string {
  const d = new Date(iso)
  return Number.isNaN(d.getTime()) ? '-' : dateTimeFmt.format(d)
}

/**
 * 촬영 시각에서 시간대를 뗀 값. 사진은 찍은 곳의 시계로 기억하므로
 * 보는 사람의 시간대로 바꾸지 않고 카메라에 찍힌 시각 그대로 보여줍니다.
 */
export function takenWallTime(media: Pick<Media, 'takenAt'>): string | undefined {
  return media.takenAt?.slice(0, 19)
}

/** 고른 정렬에서 이 항목이 놓이는 날짜. 촬영 시각이 없으면 올린 시각입니다 (서버 정렬과 같음). */
export function sortDate(media: Pick<Media, 'createdAt' | 'takenAt'>, sort: MediaSort): string {
  return (sort === 'taken' && takenWallTime(media)) || media.createdAt
}

/** 목록용 짧은 날짜: 오늘, 어제, n일 전, 그 이후는 날짜 */
export function formatRelativeDay(iso: string, now: Date = new Date()): string {
  const d = new Date(iso)
  if (Number.isNaN(d.getTime())) return '-'
  const startOf = (x: Date) => new Date(x.getFullYear(), x.getMonth(), x.getDate()).getTime()
  const days = Math.round((startOf(now) - startOf(d)) / 86_400_000)
  if (days <= 0) return translate('date.today')
  if (days === 1) return translate('date.yesterday')
  if (days < 7) return translate('date.daysAgo', { n: days })
  return dateFmt.format(d)
}

/** 미디어 종류 이름 (지금 언어) */
export function typeLabel(type: MediaType): string {
  return translate(`type.${type}`)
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

export function formatTime(iso: string): string {
  const d = new Date(iso)
  return Number.isNaN(d.getTime()) ? '-' : timeFmt.format(d)
}

/** 최신순 목록을 날짜별로 묶습니다 (dateOf 가 없으면 올린 날짜). 오늘과 어제는 그대로 부르고, 올해가 아니면 연도를 붙입니다. */
export function groupByDay<T extends { createdAt: string }>(
  items: T[],
  now: Date = new Date(),
  dateOf: (item: T) => string = (item) => item.createdAt,
): DateGroup<T>[] {
  const startOfToday = new Date(now.getFullYear(), now.getMonth(), now.getDate()).getTime()
  const groups: DateGroup<T>[] = []
  for (const item of items) {
    const d = new Date(dateOf(item))
    let key = 'unknown'
    let label = translate('date.unknown')
    if (!Number.isNaN(d.getTime())) {
      const day = new Date(d.getFullYear(), d.getMonth(), d.getDate()).getTime()
      const days = Math.round((startOfToday - day) / 86_400_000)
      key = `${d.getFullYear()}-${d.getMonth() + 1}-${d.getDate()}`
      if (days <= 0) label = translate('date.today')
      else if (days === 1) label = translate('date.yesterday')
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
