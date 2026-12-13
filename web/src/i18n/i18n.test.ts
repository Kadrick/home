import { afterEach, describe, expect, it, vi } from 'vitest'
import { en } from './en'
import { ko } from './ko'
import { detectLang, getLang, locale, setLang, translate } from './store'

afterEach(() => {
  setLang('ko')
  vi.unstubAllGlobals()
})

describe('i18n', () => {
  it('영어 문구는 한국어와 같은 키를 모두 가진다', () => {
    expect(Object.keys(en).sort()).toEqual(Object.keys(ko).sort())
    for (const [key, value] of Object.entries(en)) {
      const text =
        typeof value === 'function' ? value({ n: 2, pct: 5, name: 'x', type: 'x' }) : value
      expect(text, key).not.toBe('')
    }
  })

  it('{자리}를 채우고, 영어는 단수·복수를 구분한다', () => {
    expect(translate('library.items', { n: 3 }, 'ko')).toBe('3개')
    expect(translate('library.items', { n: 1 }, 'en')).toBe('1 item')
    expect(translate('library.items', { n: 3 }, 'en')).toBe('3 items')
    expect(translate('upload.uploading', { pct: 40 }, 'en')).toBe('Uploading 40%')
    expect(translate('date.daysAgo', { n: 1 }, 'en')).toBe('1 day ago')
  })

  it('언어를 바꾸면 기본 언어와 Intl 지역이 바뀐다', () => {
    setLang('en')
    expect(getLang()).toBe('en')
    expect(translate('nav.library')).toBe('Library')
    expect(locale()).toBe('en-US')
    setLang('ko')
    expect(translate('nav.library')).toBe('보관함')
  })

  it('저장한 언어가 없으면 브라우저 언어를 따르고, 한국어가 아니면 영어', () => {
    vi.stubGlobal('localStorage', { getItem: () => null })
    vi.stubGlobal('navigator', { languages: ['ko-KR', 'en'], language: 'ko-KR' })
    expect(detectLang()).toBe('ko')
    vi.stubGlobal('navigator', { languages: ['ja-JP', 'en-US'], language: 'ja-JP' })
    expect(detectLang()).toBe('en')
    vi.stubGlobal('localStorage', { getItem: () => 'ko' })
    expect(detectLang()).toBe('ko')
  })
})
