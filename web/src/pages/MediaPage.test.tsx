/** @vitest-environment jsdom */
import { screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, it, vi } from 'vitest'
import { api } from '../api'
import { renderApp } from '../test/renderApp'

vi.mock('../api', async () => (await import('../test/mockApiModule')).mockApiModule())

describe('상세 보기', () => {
  it('사진과 파일 정보를 보여준다', async () => {
    const { container } = renderApp(api, '/media/mock-005')
    expect(await screen.findByRole('heading', { name: '제주 협재해변', level: 1 })).toBeVisible()
    expect(screen.getByRole('img', { name: '제주_협재해변.jpg' })).toBeInTheDocument()
    const facts = container.querySelector('dl')!
    expect(within(facts).getByText('사진')).toBeInTheDocument()
    expect(within(facts).getByText('5.6 MB')).toBeInTheDocument()
    expect(within(facts).getByText('image/jpeg')).toBeInTheDocument()
    expect(screen.getByRole('link', { name: '원본 받기' })).toHaveAttribute(
      'download',
      '제주_협재해변.jpg',
    )
  })

  it('영상은 재생 컨트롤이 있는 플레이어로 보여준다', async () => {
    const { container } = renderApp(api, '/media/mock-004')
    await screen.findByRole('heading', { name: '제주 협재해변 드론', level: 1 })
    const video = container.querySelector('video')
    expect(video).not.toBeNull()
    expect(video).toHaveAttribute('controls')
    expect(video?.getAttribute('src')).toBe(api.contentUrl({ id: 'mock-004' }))
  })

  it('브라우저가 재생하지 못하면 원본을 받으라고 안내한다', async () => {
    const { container } = renderApp(api, '/media/mock-004')
    await screen.findByRole('heading', { name: '제주 협재해변 드론', level: 1 })
    container.querySelector('video')!.dispatchEvent(new Event('error'))
    expect(await screen.findByText(/브라우저가 이 파일을 재생하지 못했어요/)).toBeInTheDocument()
  })

  it('없는 미디어는 찾을 수 없다고 알려준다', async () => {
    renderApp(api, '/media/nope')
    expect(await screen.findByRole('alert')).toHaveTextContent('이 미디어를 찾을 수 없어요')
    expect(screen.queryByRole('button', { name: '다시 시도' })).not.toBeInTheDocument()
  })

  it('삭제는 한 번 더 확인하고, 지우면 보관함으로 돌아간다', async () => {
    const user = userEvent.setup()
    const remove = vi.spyOn(api, 'remove')
    const { router } = renderApp(api, '/media/mock-002')
    await screen.findByRole('heading', { name: '겨울 첫눈 아파트 놀이터', level: 1 })

    await user.click(screen.getByRole('button', { name: '삭제' }))
    const confirm = screen.getByRole('group', { name: '삭제 확인' })
    expect(confirm).toHaveTextContent('되돌릴 수 없어요')
    expect(remove).not.toHaveBeenCalled()

    await user.click(within(confirm).getByRole('button', { name: '취소' }))
    expect(screen.queryByRole('group', { name: '삭제 확인' })).not.toBeInTheDocument()

    await user.click(screen.getByRole('button', { name: '삭제' }))
    await user.click(
      within(screen.getByRole('group', { name: '삭제 확인' })).getByRole('button', {
        name: '삭제',
      }),
    )

    await vi.waitFor(() => expect(router.state.location.pathname).toBe('/'))
    expect(remove).toHaveBeenCalledWith('mock-002')
    await expect(api.get('mock-002')).rejects.toMatchObject({ status: 404 })
  })
})
