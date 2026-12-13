/** @vitest-environment jsdom */
import { screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, it, vi } from 'vitest'
import { api, ApiError } from '../api'
import { renderApp } from '../test/renderApp'

vi.mock('../api', async () => (await import('../test/mockApiModule')).mockApiModule())

describe('보관함', () => {
  it('가장 최근 영상을 대표로 크게 보여준다', async () => {
    renderApp(api)
    const hero = await screen.findByRole('region', { name: '제주 협재해변 드론' })
    expect(within(hero).getByText(/올린 영상, 1\.8 GB/)).toBeInTheDocument()
    expect(within(hero).getByRole('link', { name: '재생' })).toHaveAttribute(
      'href',
      '/media/mock-004',
    )
  })

  it('목록을 최근 7일과 달별로 묶는다', async () => {
    renderApp(api)
    expect(await screen.findByRole('heading', { name: '최근 7일' })).toBeInTheDocument()
    const recent = screen.getByRole('region', { name: '최근 7일' })
    expect(within(recent).getByText('서울_야경_남산.jpg')).toBeInTheDocument()
    expect(within(recent).queryByText('보일러_설명서.pdf')).not.toBeInTheDocument()
    expect(screen.getAllByRole('heading', { name: /^\d{4}년 \d+월$/ }).length).toBeGreaterThan(0)
  })

  it('종류를 고르면 그 종류만 보여주고 대표 화면은 숨긴다', async () => {
    const user = userEvent.setup()
    renderApp(api)
    await screen.findByRole('region', { name: '제주 협재해변 드론' })

    await user.click(screen.getByRole('link', { name: '사진' }))

    expect(await screen.findByRole('heading', { name: '보관함', level: 1 })).toBeVisible()
    expect(screen.getByRole('link', { name: '사진' })).toHaveAttribute('aria-current', 'page')
    expect(screen.queryByText('제주_협재해변_드론.mp4')).not.toBeInTheDocument()
    expect(screen.getByText('서울_야경_남산.jpg')).toBeInTheDocument()
  })

  it('비어 있으면 파일을 올리는 화면을 보여준다', async () => {
    vi.spyOn(api, 'list').mockResolvedValueOnce({ items: [], nextCursor: null })
    renderApp(api)
    expect(await screen.findByText('첫 파일을 올려서 보관함을 채워 보세요')).toBeInTheDocument()
    expect(screen.getByRole('button', { name: '파일 고르기' })).toBeInTheDocument()
  })

  it('서버에 연결하지 못하면 다시 시도할 수 있다', async () => {
    const user = userEvent.setup()
    const list = vi
      .spyOn(api, 'list')
      .mockRejectedValueOnce(new ApiError(0, 'network_error', '서버에 연결하지 못했어요.'))
    renderApp(api)

    expect(await screen.findByRole('alert')).toHaveTextContent('보관함을 불러오지 못했어요')
    await user.click(screen.getByRole('button', { name: '다시 시도' }))

    expect(await screen.findByRole('heading', { name: '최근 7일' })).toBeInTheDocument()
    expect(list).toHaveBeenCalledTimes(2)
  })

  it('다음 페이지가 있으면 더 보기로 이어서 불러온다', async () => {
    const user = userEvent.setup()
    const realList = api.list.bind(api)
    vi.spyOn(api, 'list').mockImplementation((params, signal) =>
      realList({ ...params, limit: 5 }, signal),
    )
    renderApp(api)
    await screen.findByText('서울_야경_남산.jpg')
    expect(screen.queryByText('강릉_안목해변_일출.jpg')).not.toBeInTheDocument()

    await user.click(screen.getByRole('button', { name: '더 보기' }))
    await screen.findByText('할머니댁_뒷산.jpg')
    await user.click(screen.getByRole('button', { name: '더 보기' }))

    expect(await screen.findByText('강릉_안목해변_일출.jpg')).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: '더 보기' })).not.toBeInTheDocument()
  })
})
