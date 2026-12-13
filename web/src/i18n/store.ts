import { useSyncExternalStore } from 'react'
import { en } from './en'
import { ko, type MessageKey, type Messages, type Params } from './ko'

export type Lang = 'ko' | 'en'
export const LANGS: readonly Lang[] = ['ko', 'en']
/** 언어 이름은 늘 그 언어로 씁니다. */
export const LANG_NAME: Record<Lang, string> = { ko: '한국어', en: 'English' }

const STORAGE_KEY = 'home-lang'
const catalogs: Record<Lang, Messages> = { ko, en }
const listeners = new Set<() => void>()

/** 저장한 언어가 있으면 그것, 없으면 브라우저 언어(한국어가 아니면 영어). */
export function detectLang(): Lang {
  try {
    const saved = localStorage.getItem(STORAGE_KEY)
    if (saved === 'ko' || saved === 'en') return saved
  } catch {
    // 저장소를 못 쓰면 브라우저 언어로
  }
  const prefs =
    typeof navigator === 'undefined' ? [] : (navigator.languages ?? [navigator.language])
  return prefs.some((l) => l?.toLowerCase().startsWith('ko')) ? 'ko' : 'en'
}

let current: Lang = detectLang()
applyDocumentLang()

function applyDocumentLang() {
  if (typeof document !== 'undefined') document.documentElement.lang = current
}

export function getLang(): Lang {
  return current
}

export function setLang(next: Lang) {
  if (next === current) return
  current = next
  try {
    localStorage.setItem(STORAGE_KEY, next)
  } catch {
    // 이번 화면에서만 바뀝니다.
  }
  applyDocumentLang()
  listeners.forEach((fn) => fn())
}

function subscribe(fn: () => void) {
  listeners.add(fn)
  return () => listeners.delete(fn)
}

/** 지금 언어로 문구 하나를 꺼냅니다. {name} 자리는 params 로 채웁니다. */
export function translate(key: MessageKey, params: Params = {}, lang: Lang = current): string {
  const msg = catalogs[lang][key] ?? ko[key]
  const text = typeof msg === 'function' ? msg(params) : msg
  return text.replace(/\{(\w+)\}/g, (all, name: string) =>
    name in params ? String(params[name]) : all,
  )
}

/** Intl 에 넘길 지역 이름 */
export function locale(lang: Lang = current) {
  return lang === 'ko' ? 'ko-KR' : 'en-US'
}

export function useLang(): Lang {
  return useSyncExternalStore(subscribe, getLang, getLang)
}

/** 화면 문구용 훅. 언어를 바꾸면 이 훅을 쓰는 컴포넌트가 다시 그려집니다. */
export function useT() {
  const lang = useLang()
  return (key: MessageKey, params?: Params) => translate(key, params, lang)
}

export type { MessageKey, Params }
