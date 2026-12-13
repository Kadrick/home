/** @vitest-environment jsdom */
import { screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { api } from '../api'
import { setThemePref } from '../settings/theme'
import { renderApp } from '../test/renderApp'
import { pretendScreen, restoreScreen } from '../test/screen'

vi.mock('../api', async () => (await import('../test/mockApiModule')).mockApiModule())

afterEach(() => {
  restoreScreen()
  setThemePref('system')
  localStorage.clear()
})

describe('테마', () => {
  it('휴대폰 폭: 누를 때마다 시스템 → 밝게 → 어둡게로 바뀌고 html 에 적용·저장된다', async () => {
    pretendScreen('narrow') // 시스템이 밝은 테마가 아니라고 답합니다.
    setThemePref('system')
    const user = userEvent.setup()
    renderApp(api, '/')
    const button = () => screen.getByRole('button', { name: /^화면 테마:/ })
    expect(button()).toHaveAccessibleName('화면 테마: 시스템 (눌러서 바꾸기)')
    // 시스템이 어두우면 어둡게
    expect(document.documentElement.dataset.theme).toBe('dark')

    await user.click(button())
    expect(document.documentElement.dataset.theme).toBe('light')
    expect(localStorage.getItem('home-theme')).toBe('light')
    expect(button()).toHaveAccessibleName('화면 테마: 밝게 (눌러서 바꾸기)')

    await user.click(button())
    expect(document.documentElement.dataset.theme).toBe('dark')
    expect(localStorage.getItem('home-theme')).toBe('dark')
  })

  it('넓은 화면: 펼친 사이드바에서 세 가지 중 하나를 고른다', async () => {
    pretendScreen('wide')
    const user = userEvent.setup()
    renderApp(api, '/')
    const group = screen.getByRole('radiogroup', { name: '화면 테마' })
    expect(screen.getByRole('radio', { name: '시스템' })).toHaveAttribute('aria-checked', 'true')
    await user.click(screen.getByRole('radio', { name: '밝게' }))
    expect(group).toBeInTheDocument()
    expect(screen.getByRole('radio', { name: '밝게' })).toHaveAttribute('aria-checked', 'true')
    expect(document.documentElement.dataset.theme).toBe('light')
  })
})

describe('언어', () => {
  it('영어로 바꾸면 메뉴와 화면 문구, html lang 이 바뀐다', async () => {
    pretendScreen('narrow')
    const user = userEvent.setup()
    renderApp(api, '/')
    await screen.findByText(/^모두 \d+개$/)

    await user.click(screen.getByRole('button', { name: '언어: 한국어 (눌러서 바꾸기)' }))
    expect(document.documentElement.lang).toBe('en')
    expect(localStorage.getItem('home-lang')).toBe('en')
    expect(screen.getByRole('link', { name: 'Library' })).toBeInTheDocument()
    expect(screen.getByRole('link', { name: 'Gallery' })).toBeInTheDocument()
    expect(screen.getByRole('heading', { name: 'Library', level: 1 })).toBeInTheDocument()
    expect(screen.getByText(/^All · \d+$/)).toBeInTheDocument()
    expect(
      screen.getByRole('button', { name: 'Language: English (click to change)' }),
    ).toBeInTheDocument()
  })

  it('넓은 화면에서는 언어를 이름으로 고른다', async () => {
    pretendScreen('wide')
    const user = userEvent.setup()
    renderApp(api, '/')
    await user.click(screen.getByRole('radio', { name: 'English' }))
    expect(screen.getByRole('radiogroup', { name: 'Language' })).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Collapse sidebar' })).toBeInTheDocument()
  })
})
