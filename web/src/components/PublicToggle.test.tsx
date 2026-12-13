/** @vitest-environment jsdom */
import { screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, it, vi } from 'vitest'
import { api, ApiError } from '../api'
import { renderApp } from '../test/renderApp'

vi.mock('../api', async () => (await import('../test/mockApiModule')).mockApiModule())

describe('갤러리에 공개 스위치', () => {
  it('사진을 공개하고 다시 취소한다', async () => {
    const user = userEvent.setup()
    renderApp(api, '/media/mock-002')
    const toggle = await screen.findByRole('switch', { name: '갤러리에 공개' })
    expect(await screen.findByText('나만 볼 수 있어요.')).toBeInTheDocument()
    expect(toggle).toHaveAttribute('aria-checked', 'false')

    await user.click(toggle)
    expect(await screen.findByText(/누구나 볼 수 있어요/)).toBeInTheDocument()
    expect(toggle).toHaveAttribute('aria-checked', 'true')

    await user.click(toggle)
    expect(await screen.findByText('나만 볼 수 있어요.')).toBeInTheDocument()
    expect(toggle).toHaveAttribute('aria-checked', 'false')
    expect(screen.getByText(/하루 정도 남아 있을 수 있어요/)).toBeInTheDocument()
  })

  it('사진이 아니면 스위치가 없다', async () => {
    renderApp(api, '/media/mock-004')
    await screen.findByRole('heading', { name: '제주 협재해변 드론', level: 1 })
    expect(screen.queryByRole('switch')).not.toBeInTheDocument()
  })

  it('공개할 수 없는 형식이면 이유를 알려준다', async () => {
    const user = userEvent.setup()
    vi.spyOn(api, 'setPublic').mockRejectedValue(
      new ApiError(422, 'not_publishable', '공개할 수 없음'),
    )
    renderApp(api, '/media/mock-003')
    const toggle = await screen.findByRole('switch', { name: '갤러리에 공개' })
    await screen.findByText('나만 볼 수 있어요.')

    await user.click(toggle)
    expect(await screen.findByText(/이 형식은 아직 공개할 수 없어요/)).toBeInTheDocument()
    expect(toggle).toHaveAttribute('aria-checked', 'false')
  })

  it('공개 기능이 없는 서버면 스위치를 숨긴다', async () => {
    vi.spyOn(api, 'getPublic').mockRejectedValue(new ApiError(404, 'not_found', '없음'))
    renderApp(api, '/media/mock-002')
    await screen.findByRole('heading', { name: '겨울 첫눈 아파트 놀이터', level: 1 })
    await vi.waitFor(() => expect(api.getPublic).toHaveBeenCalled())
    await new Promise((r) => setTimeout(r, 0))
    expect(screen.queryByRole('switch')).not.toBeInTheDocument()
  })
})
