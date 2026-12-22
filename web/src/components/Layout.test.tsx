/** @vitest-environment jsdom */
import { act, screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { api } from '../api'
import { renderApp } from '../test/renderApp'
import { pretendScreen, restoreScreen } from '../test/screen'

vi.mock('../api', async () => (await import('../test/mockApiModule')).mockApiModule())

function installEvent(outcome: 'accepted' | 'dismissed') {
  return Object.assign(new Event('beforeinstallprompt', { cancelable: true }), {
    prompt: vi.fn(async () => {}),
    userChoice: Promise.resolve({ outcome }),
  })
}

describe('앱으로 설치', () => {
  it('브라우저가 설치를 제안할 때만 버튼을 보이고, 누르면 설치 창을 띄운다', async () => {
    const user = userEvent.setup()
    renderApp(api, '/')
    await screen.findByText(/^모두 \d+개$/)
    expect(screen.queryByRole('button', { name: '앱으로 설치' })).not.toBeInTheDocument()

    const event = installEvent('accepted')
    act(() => {
      window.dispatchEvent(event)
    })
    expect(event.defaultPrevented).toBe(true)

    await user.click(screen.getByRole('button', { name: '앱으로 설치' }))
    expect(event.prompt).toHaveBeenCalled()
    expect(screen.queryByRole('button', { name: '앱으로 설치' })).not.toBeInTheDocument()
  })

  it('설치가 끝나면 버튼을 숨긴다', async () => {
    renderApp(api, '/')
    await screen.findByText(/^모두 \d+개$/)
    act(() => {
      window.dispatchEvent(installEvent('dismissed'))
    })
    expect(screen.getByRole('button', { name: '앱으로 설치' })).toBeInTheDocument()
    act(() => {
      window.dispatchEvent(new Event('appinstalled'))
    })
    expect(screen.queryByRole('button', { name: '앱으로 설치' })).not.toBeInTheDocument()
  })
})

describe('메뉴', () => {
  it('보관함, 올리기, 모델, 갤러리, 서버 메뉴가 하나씩만 있다 (휴대폰 아래 탭 막대도 같은 메뉴)', async () => {
    renderApp(api, '/upload')
    const nav = screen.getByRole('navigation', { name: '주요 메뉴' })
    expect(nav.querySelectorAll('a')).toHaveLength(5)
    expect(screen.getByRole('link', { name: '올리기' })).toHaveAttribute('aria-current', 'page')
  })

  it('갤러리 메뉴로 방문자에게 보이는 공개 갤러리 화면에 간다', async () => {
    const user = userEvent.setup()
    const { router } = renderApp(api, '/')
    await user.click(screen.getByRole('link', { name: '갤러리' }))
    expect(router.state.location.pathname).toBe('/gallery')
    expect(await screen.findByText(/방문자에게 보이는 화면이에요/)).toBeInTheDocument()
    await user.click(screen.getByRole('link', { name: '보관함으로' }))
    expect(router.state.location.pathname).toBe('/')
  })
})

describe('사이드바 접기', () => {
  afterEach(() => {
    restoreScreen()
    localStorage.clear()
  })

  it('넓은 화면에서 접으면 아이콘만 남고, 이름은 읽기 도구용으로 남으며, 다음에도 기억한다', async () => {
    pretendScreen('wide')
    const user = userEvent.setup()
    const first = renderApp(api, '/')
    const collapse = screen.getByRole('button', { name: '사이드바 접기' })
    expect(collapse).toHaveAttribute('aria-expanded', 'true')
    expect(screen.getByRole('link', { name: '보관함' })).toHaveTextContent('보관함')

    await user.click(collapse)
    const expand = screen.getByRole('button', { name: '사이드바 펼치기' })
    expect(expand).toHaveAttribute('aria-expanded', 'false')
    const library = screen.getByRole('link', { name: '보관함' })
    expect(library).toHaveAttribute('aria-label', '보관함')
    await vi.waitFor(() => expect(library).not.toHaveTextContent('보관함'))
    expect(localStorage.getItem('home-sidebar')).toBe('closed')
    // 아이콘만 남은 설정 버튼
    expect(screen.getByRole('button', { name: '설정' })).not.toHaveTextContent('설정')

    first.unmount()
    renderApp(api, '/')
    await user.click(screen.getByRole('button', { name: '사이드바 펼치기' }))
    expect(screen.getByRole('link', { name: '보관함' })).toHaveTextContent('보관함')
    expect(localStorage.getItem('home-sidebar')).toBe('open')
  })

  it('태블릿 폭에서는 늘 아이콘 막대이고, 마우스를 올리면 이름 말풍선이 뜬다', async () => {
    pretendScreen('tablet')
    const user = userEvent.setup()
    renderApp(api, '/')
    expect(screen.queryByRole('button', { name: /사이드바/ })).not.toBeInTheDocument()
    const nav = screen.getByRole('navigation', { name: '주요 메뉴' })
    const upload = within(nav).getByRole('link', { name: '올리기' })
    expect(upload).not.toHaveTextContent('올리기')
    await user.hover(upload)
    expect(await screen.findByRole('tooltip')).toHaveTextContent('올리기')
  })

  it('휴대폰 폭에서는 접어 둔 설정이 있어도 메뉴 이름이 늘 보인다', () => {
    pretendScreen('narrow')
    localStorage.setItem('home-sidebar', 'closed')
    renderApp(api, '/')
    expect(screen.getByRole('link', { name: '보관함' })).toHaveTextContent('보관함')
  })
})
