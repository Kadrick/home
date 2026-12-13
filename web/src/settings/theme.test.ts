import { describe, expect, it } from 'vitest'
import { nextThemePref, resolveTheme } from './theme'

describe('테마 설정', () => {
  it('시스템은 운영체제 설정을 따르고, 모르면 어둡게', () => {
    expect(resolveTheme('system', true)).toBe('light')
    expect(resolveTheme('system', false)).toBe('dark')
    expect(resolveTheme('light', false)).toBe('light')
    expect(resolveTheme('dark', true)).toBe('dark')
  })

  it('시스템 → 밝게 → 어둡게 → 시스템 순서로 돈다', () => {
    expect(nextThemePref('system')).toBe('light')
    expect(nextThemePref('light')).toBe('dark')
    expect(nextThemePref('dark')).toBe('system')
  })
})
