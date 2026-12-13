/** @vitest-environment jsdom */
import { act, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, it, vi } from 'vitest'
import { api } from '../api'
import { renderApp } from '../test/renderApp'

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
  it('보관함과 올리기 메뉴가 하나씩만 있다 (휴대폰 아래 탭 막대도 같은 메뉴)', async () => {
    renderApp(api, '/upload')
    const nav = screen.getByRole('navigation', { name: '주요 메뉴' })
    expect(nav.querySelectorAll('a')).toHaveLength(2)
    expect(screen.getByRole('link', { name: '올리기' })).toHaveAttribute('aria-current', 'page')
  })
})
