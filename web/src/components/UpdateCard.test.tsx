/** @vitest-environment jsdom */
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { act, render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { api, ApiError, type UpdateStatus } from '../api'
import { reloadPage } from '../lib/reload'
import { UploadQueueContext } from '../upload-queue/context'
import { UploadQueue } from '../upload-queue/queue'
import { UpdateCard } from './UpdateCard'

vi.mock('../api', async () => (await import('../test/mockApiModule')).mockApiModule())
vi.mock('../lib/reload', () => ({ reloadPage: vi.fn() }))

const base: UpdateStatus = {
  supported: true,
  startedAt: '2026-12-20T00:00:00Z',
  current: { version: 'build-9', commit: 'aaaaaaaaaaaa' },
  latest: {
    version: 'build-12',
    commit: 'bbbbbbbbbbbb',
    time: '2026-12-22T00:00:00Z',
    changes: [{ commit: 'b', title: '새 기능 (#30)', time: '2026-12-22T00:00:00Z' }],
  },
  available: true,
  checkedAt: '2026-12-22T01:00:00Z',
  checkFailed: false,
  phase: 'idle',
  downloaded: 0,
  total: 0,
}

/** 서버가 다음 조회부터 돌려줄 상태. Error 면 서버가 꺼져 있는 것 */
let server: UpdateStatus | Error

beforeEach(() => {
  vi.useFakeTimers({ shouldAdvanceTime: true })
  vi.mocked(reloadPage).mockClear()
  server = base
  vi.spyOn(api, 'updateStatus').mockImplementation(async () => {
    if (server instanceof Error) throw server
    return server
  })
})
afterEach(() => vi.useRealTimers())

function show() {
  const client = new QueryClient({ defaultOptions: { queries: { staleTime: Infinity } } })
  const queue = new UploadQueue(api, () => {})
  render(
    <QueryClientProvider client={client}>
      <UploadQueueContext.Provider value={queue}>
        <UpdateCard />
      </UploadQueueContext.Provider>
    </QueryClientProvider>,
  )
  return { queue, user: userEvent.setup({ advanceTimers: vi.advanceTimersByTime }) }
}

async function serverBecomes(next: UpdateStatus | Error) {
  server = next
  await act(() => vi.advanceTimersByTimeAsync(1100))
}

async function start(user: ReturnType<typeof userEvent.setup>) {
  vi.spyOn(api, 'applyUpdate').mockImplementation(async () => {
    server = { ...base, phase: 'downloading', total: 100 }
    return server
  })
  await user.click(await screen.findByRole('button', { name: '업데이트' }))
  const dialog = await screen.findByRole('alertdialog')
  expect(dialog).toHaveTextContent('build-12(으)로 업데이트할까요?')
  await user.click(screen.getAllByRole('button', { name: '업데이트' }).at(-1)!)
}

const down = () => new ApiError(0, 'network_error', '연결 실패')
const restarted: UpdateStatus = {
  ...base,
  startedAt: '2026-12-22T02:00:00Z',
  current: { version: 'build-12' },
  available: false,
}
const last = { from: 'build-9', to: 'build-12', at: '2026-12-22T02:00:00Z' }

describe('서버 업데이트 카드', () => {
  it('지금 버전, 새 버전, 바뀐 내용을 보여준다', async () => {
    show()
    expect(await screen.findByText('build-9 · aaaaaaa')).toBeInTheDocument()
    expect(screen.getByText('build-12 · bbbbbbb')).toBeInTheDocument()
    expect(screen.getByText('새 기능 (#30)')).toBeInTheDocument()
  })

  it('내려받고 다시 시작해서 확인이 끝나면 화면을 새로 받는다', async () => {
    const { user } = show()
    await start(user)
    await serverBecomes({ ...base, phase: 'downloading', downloaded: 40, total: 100 })
    expect(screen.getByRole('progressbar')).toHaveAttribute('aria-valuenow', '40')

    await serverBecomes(down())
    expect(screen.getByText('서버를 다시 시작하는 중')).toBeInTheDocument()
    await serverBecomes({ ...restarted, phase: 'verifying', last: { ...last, status: 'pending' } })
    expect(screen.getByText('새 버전이 잘 켜졌는지 확인하는 중')).toBeInTheDocument()
    expect(reloadPage).not.toHaveBeenCalled()

    await serverBecomes({ ...restarted, last: { ...last, status: 'ok' } })
    expect(reloadPage).toHaveBeenCalledTimes(1)
  })

  it('새 버전이 켜지지 않아 되돌렸으면 알리고 새로고침하지 않는다', async () => {
    const { user } = show()
    await start(user)
    await serverBecomes(down())
    await serverBecomes({
      ...base,
      startedAt: '2026-12-22T02:00:00Z',
      last: { ...last, status: 'rolled_back', error: 'boom' },
    })
    expect(screen.getByRole('alert')).toHaveTextContent('build-12이(가) 켜지지 않아')
    expect(screen.getByRole('alert')).toHaveTextContent('boom')
    expect(reloadPage).not.toHaveBeenCalled()
  })

  it('되돌린 뒤 다른 버전을 직접 설치했으면 지난 결과를 알리지 않는다', async () => {
    server = { ...base, current: { version: 'dev' }, last: { ...last, status: 'rolled_back' } }
    show()
    expect(await screen.findByText('직접 빌드한 버전')).toBeInTheDocument()
    expect(screen.queryByRole('alert')).not.toBeInTheDocument()
  })

  it('설치에 실패하면 이유를 보여주고 다시 할 수 있다', async () => {
    const { user } = show()
    await start(user)
    await serverBecomes({ ...base, error: 'checksum does not match' })
    expect(screen.getByRole('alert')).toHaveTextContent('checksum does not match')
    expect(screen.getByRole('button', { name: '업데이트' })).toBeEnabled()
  })

  it('오래 응답이 없으면 서버 PC 를 확인하라고 알린다', async () => {
    const { user } = show()
    await start(user)
    await serverBecomes(down())
    expect(screen.queryByText(/아직 응답하지 않아요/)).not.toBeInTheDocument()
    await act(() => vi.advanceTimersByTimeAsync(121_000))
    expect(screen.getByText(/아직 응답하지 않아요/)).toBeInTheDocument()
  })

  it('파일을 올리는 중이면 업데이트를 막는다', async () => {
    vi.spyOn(api, 'upload').mockReturnValue(new Promise(() => {}))
    const { queue } = show()
    const button = await screen.findByRole('button', { name: '업데이트' })
    act(() => void queue.add([new File(['x'], 'a.jpg', { type: 'image/jpeg' })]))
    expect(button).toBeDisabled()
    expect(screen.getByText(/올리는 중인 파일이 있어요/)).toBeInTheDocument()
  })

  it('개발용으로 실행 중이면 버튼 대신 이유를 보여준다', async () => {
    server = { ...base, supported: false, current: { version: 'dev' } }
    show()
    expect(await screen.findByText(/개발용으로 실행 중/)).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: '업데이트' })).not.toBeInTheDocument()
  })

  it('새 버전을 직접 확인한다', async () => {
    server = { ...base, available: false, checkedAt: undefined }
    vi.spyOn(api, 'checkUpdate').mockResolvedValue({ ...base, available: false })
    const { user } = show()
    expect(await screen.findByText(/아직 확인하지 않았어요/)).toBeInTheDocument()
    await user.click(screen.getByRole('button', { name: '새 버전 확인' }))
    expect(await screen.findByText(/최신 버전이에요/)).toBeInTheDocument()
  })

  it('업데이트 API 가 없는 서버면 아무것도 보이지 않는다', async () => {
    server = new ApiError(404, 'not_found', '없음')
    show()
    await vi.waitFor(() => expect(api.updateStatus).toHaveBeenCalled())
    expect(screen.queryByText('업데이트')).not.toBeInTheDocument()
  })
})
