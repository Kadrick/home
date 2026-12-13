/** @vitest-environment jsdom */
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, it, vi } from 'vitest'
import { api, ApiError } from './api'
import { App } from './App'
import { UploadProvider } from './upload-queue/UploadProvider'

vi.mock('./api', async () => (await import('./test/mockApiModule')).mockApiModule())

function renderRoot() {
  const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  return render(
    <QueryClientProvider client={queryClient}>
      <UploadProvider>
        <App />
      </UploadProvider>
    </QueryClientProvider>,
  )
}

describe('서버 종류에 따라 화면 고르기', () => {
  it('공개 서버면 보기 전용 갤러리를 띄운다', async () => {
    vi.spyOn(api, 'site').mockResolvedValue({ mode: 'public' })
    renderRoot()
    expect(await screen.findByText('사진 5장')).toBeInTheDocument()
    expect(screen.queryByRole('link', { name: /올리기/ })).not.toBeInTheDocument()
  })

  it('관리용 서버면 보관함을 띄운다', async () => {
    vi.spyOn(api, 'site').mockResolvedValue({ mode: 'admin' })
    renderRoot()
    expect(await screen.findByRole('heading', { name: '보관함', level: 1 })).toBeInTheDocument()
  })

  it('/api/site 가 없는 예전 서버(404)는 관리용으로 본다', async () => {
    vi.spyOn(api, 'site').mockRejectedValue(new ApiError(404, 'not_found', '없음'))
    renderRoot()
    expect(await screen.findByRole('heading', { name: '보관함', level: 1 })).toBeInTheDocument()
  })

  it('서버에 닿지 못하면 다시 시도할 수 있다', async () => {
    const user = userEvent.setup()
    vi.spyOn(api, 'site')
      .mockRejectedValueOnce(new ApiError(0, 'network_error', '연결 실패'))
      .mockResolvedValue({ mode: 'admin' })
    renderRoot()
    await user.click(await screen.findByRole('button', { name: '다시 시도' }))
    expect(await screen.findByRole('heading', { name: '보관함', level: 1 })).toBeInTheDocument()
  })
})
