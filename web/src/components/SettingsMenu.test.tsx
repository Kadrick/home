/** @vitest-environment jsdom */
import { screen, within } from '@testing-library/react'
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

async function openSettings(user: ReturnType<typeof userEvent.setup>, name = '설정') {
  await user.click(screen.getByRole('button', { name }))
  return await screen.findByRole('dialog', { name })
}

describe('설정: 화면 테마', () => {
  it('휴대폰 폭: 설정 버튼으로 창을 열어 밝게/어둡게를 고르면 html 에 적용·저장된다', async () => {
    pretendScreen('narrow') // 시스템이 밝은 테마가 아니라고 답합니다.
    setThemePref('system')
    const user = userEvent.setup()
    renderApp(api, '/')
    expect(document.documentElement.dataset.theme).toBe('dark')

    const panel = await openSettings(user)
    expect(within(panel).getByRole('radio', { name: '시스템' })).toBeChecked()

    await user.click(within(panel).getByRole('radio', { name: '밝게' }))
    expect(document.documentElement.dataset.theme).toBe('light')
    expect(localStorage.getItem('home-theme')).toBe('light')
    expect(within(panel).getByRole('radio', { name: '밝게' })).toBeChecked()

    await user.click(within(panel).getByRole('radio', { name: '어둡게' }))
    expect(document.documentElement.dataset.theme).toBe('dark')
    expect(localStorage.getItem('home-theme')).toBe('dark')

    await user.keyboard('{Escape}')
    await vi.waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument())
  })

  it('넓은 화면: 펼친 사이드바에는 이름이 보이는 설정 버튼이 있다', async () => {
    pretendScreen('wide')
    renderApp(api, '/')
    expect(screen.getByRole('button', { name: '설정' })).toHaveTextContent('설정')
  })
})

describe('설정: 언어', () => {
  it('영어로 바꾸면 메뉴와 화면 문구, html lang 이 바뀐다', async () => {
    pretendScreen('narrow')
    const user = userEvent.setup()
    renderApp(api, '/')
    await screen.findByText(/^모두 \d+개$/)

    const panel = await openSettings(user)
    await user.click(within(panel).getByRole('radio', { name: 'English' }))
    expect(document.documentElement.lang).toBe('en')
    expect(localStorage.getItem('home-lang')).toBe('en')
    expect(within(panel).getByRole('radio', { name: 'English' })).toBeChecked()
    // 창 제목도 바로 영어로
    expect(screen.getByRole('dialog', { name: 'Settings' })).toBeInTheDocument()

    expect(screen.getByRole('link', { name: 'Library' })).toBeInTheDocument()
    expect(screen.getByRole('link', { name: 'Gallery' })).toBeInTheDocument()
    expect(screen.getByRole('heading', { name: 'Library', level: 1 })).toBeInTheDocument()
    expect(screen.getByText(/^All · \d+$/)).toBeInTheDocument()
  })
})
