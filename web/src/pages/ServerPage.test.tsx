/** @vitest-environment jsdom */
import { screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, it, vi } from 'vitest'
import { api, ApiError } from '../api'
import { renderApp } from '../test/renderApp'

vi.mock('../api', async () => (await import('../test/mockApiModule')).mockApiModule())

const form = () => screen.findByRole('form', { name: '설정' })

describe('서버 화면', () => {
  it('켜진 시간, 디스크, 저장소, 기능 상태를 보여준다', async () => {
    renderApp(api, '/server')
    const running = await screen.findByRole('region', { name: '실행' })
    expect(running).toHaveTextContent('3일 5시간')
    expect(running).toHaveTextContent('서비스 (PC를 켜면 자동 시작)')
    const space = screen.getByRole('region', { name: '저장 공간' })
    expect(within(space).getByRole('meter', { name: '사진·영상' })).toBeInTheDocument()
    expect(space).toHaveTextContent('공간이 얼마 안 남았어요') // 데이터 디스크 8%
    expect(screen.getByRole('region', { name: '기능' })).toHaveTextContent('이 PC정상')
  })

  it('설정을 바꾸면 저장 줄이 뜨고, 확인하면 저장한 뒤 다시 시작한다', async () => {
    const user = userEvent.setup()
    const save = vi.spyOn(api, 'saveServerSettings')
    const restart = vi.spyOn(api, 'restartServer')
    renderApp(api, '/server')
    const f = await form()
    expect(within(f).queryByRole('button', { name: '저장하고 다시 시작' })).not.toBeInTheDocument()

    await user.click(within(f).getByRole('checkbox', { name: /Claude/ }))
    await user.click(within(f).getByRole('checkbox', { name: /기본 \(흑백/ }))
    expect(within(f).getByRole('checkbox', { name: /이 PC의 AI/ })).toBeDisabled()
    expect(within(f).getByRole('status')).toHaveTextContent('바꾼 설정 1개')
    await user.click(within(f).getByRole('button', { name: '저장하고 다시 시작' }))
    expect(save).not.toHaveBeenCalled()
    const dialog = await screen.findByRole('alertdialog')
    await user.click(within(dialog).getByRole('button', { name: '저장하고 다시 시작' }))

    expect(await screen.findByText('서버를 다시 시작했어요')).toBeInTheDocument()
    expect(save).toHaveBeenCalledWith({ AUTOTAG_ANALYZERS: 'claude' })
    expect(restart).toHaveBeenCalledOnce()
    expect(within(await form()).queryByText(/바꾼 설정|적용되지 않은/)).not.toBeInTheDocument()
  })

  it('틀린 값은 보내기 전에 알려주고, 서버가 찾은 문제는 그 칸에 보여준다', async () => {
    const user = userEvent.setup()
    const restart = vi.spyOn(api, 'restartServer')
    renderApp(api, '/server')
    const f = await form()
    const port = within(f).getByRole('textbox', { name: '서버 포트' })
    await user.clear(port)
    await user.type(port, '99999')
    expect(port).toHaveAccessibleDescription(/1에서 65535 사이/)
    expect(within(f).getByRole('button', { name: '저장하고 다시 시작' })).toBeDisabled()

    await user.clear(port)
    await user.type(port, '80')
    await user.click(within(f).getByRole('button', { name: '저장하고 다시 시작' }))
    const dialog = await screen.findByRole('alertdialog')
    expect(dialog).toHaveTextContent('80번')
    await user.click(within(dialog).getByRole('button', { name: '저장하고 다시 시작' }))
    await vi.waitFor(() =>
      expect(port).toHaveAccessibleDescription(/다른 프로그램이 이 포트를 쓰고 있어요/),
    )
    expect(restart).not.toHaveBeenCalled()

    await user.click(within(f).getByRole('button', { name: '되돌리기' }))
    expect(port).toHaveValue('8080')
  })

  it('새 설정으로 못 떠서 되돌렸으면 알려준다', async () => {
    const user = userEvent.setup()
    const base = await api.serverStatus()
    renderApp(api, '/server')
    await form()
    vi.spyOn(api, 'serverStatus').mockResolvedValue({
      ...base,
      startedAt: '2030-01-01T00:00:00Z',
      lastRestart: { at: '2030-01-01T00:00:00Z', rolledBack: true },
    })
    await user.click(screen.getByRole('button', { name: '다시 시작' }))
    const dialog = await screen.findByRole('alertdialog')
    await user.click(within(dialog).getByRole('button', { name: '다시 시작' }))
    expect(await screen.findByRole('alert')).toHaveTextContent('이전 설정으로 되돌렸어요')
  })

  it('개발용 실행이면 설정 대신 안내를, 예전 서버면 업데이트 안내를 보여준다', async () => {
    vi.spyOn(api, 'serverSettings').mockResolvedValue({
      editable: false,
      pending: false,
      items: [],
    })
    const first = renderApp(api, '/server')
    expect(await screen.findByText(/개발용으로 실행 중/)).toBeInTheDocument()
    first.unmount()

    vi.spyOn(api, 'serverStatus').mockRejectedValue(new ApiError(404, 'not_found', 'x'))
    renderApp(api, '/server')
    expect(await screen.findByRole('alert')).toHaveTextContent('새 버전으로 바꿔 주세요')
  })

  it('상태 아래에 업데이트 카드가 있다', async () => {
    renderApp(api, '/server')
    expect(await screen.findByRole('heading', { name: '업데이트', level: 2 })).toBeInTheDocument()
    expect(screen.getByText('새 버전이 있어요')).toBeInTheDocument()
  })
})
