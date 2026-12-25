/** @vitest-environment jsdom */
import { screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, it, vi } from 'vitest'
import { api, ApiError } from '../api'
import { renderApp } from '../test/renderApp'

vi.mock('../api', async () => (await import('../test/mockApiModule')).mockApiModule())

const card = () => screen.findByRole('region', { name: '서버 로그' })

describe('서버 로그 카드', () => {
  it('크기와 정리 기간을 보여주고, 확인한 뒤에만 비운다', async () => {
    const user = userEvent.setup()
    const clear = vi.spyOn(api, 'clearLogs')
    renderApp(api, '/server')
    expect(await card()).toHaveTextContent(/2026.*11.*28.*파일 24개/)
    expect(await card()).toHaveTextContent('30일이 지난 로그는 저절로 지워요')

    await user.click(within(await card()).getByRole('button', { name: '로그 비우기' }))
    const dialog = await screen.findByRole('alertdialog')
    expect(dialog).toHaveTextContent('되돌릴 수 없고')
    expect(clear).not.toHaveBeenCalled()
    await user.click(within(dialog).getByRole('button', { name: '로그 비우기' }))

    expect(await screen.findByText(/로그 .*를 비웠어요/)).toBeInTheDocument()
    await vi.waitFor(async () => expect(await card()).toHaveTextContent('파일 1개'))
  })

  it('비우지 못하면 이유를 보여준다', async () => {
    const user = userEvent.setup()
    vi.spyOn(api, 'clearLogs').mockRejectedValue(
      new ApiError(500, 'internal', '파일이 잠겨 있어요'),
    )
    renderApp(api, '/server')
    await user.click(within(await card()).getByRole('button', { name: '로그 비우기' }))
    const dialog = await screen.findByRole('alertdialog')
    await user.click(within(dialog).getByRole('button', { name: '로그 비우기' }))
    expect(await within(dialog).findByText('파일이 잠겨 있어요')).toBeInTheDocument()
  })

  it('보관 기간을 일주일로 바꿔 저장한다', async () => {
    const user = userEvent.setup()
    const save = vi.spyOn(api, 'saveServerSettings')
    renderApp(api, '/server')
    const form = await screen.findByRole('form', { name: '설정' })
    await user.click(within(form).getByRole('radio', { name: '일주일 지나면 지우기' }))
    await user.click(within(form).getByRole('button', { name: '저장하고 다시 시작' }))
    const dialog = await screen.findByRole('alertdialog')
    await user.click(within(dialog).getByRole('button', { name: '저장하고 다시 시작' }))
    await vi.waitFor(() => expect(save).toHaveBeenCalledWith({ LOG_KEEP_DAYS: '7' }))
    await vi.waitFor(async () => expect(await card()).toHaveTextContent('7일이 지난 로그'))
  })

  it('서비스가 아니거나 예전 서버면 보이지 않는다', async () => {
    const base = await api.serverStatus()
    vi.spyOn(api, 'serverStatus').mockResolvedValue({ ...base, logs: undefined })
    renderApp(api, '/server')
    await screen.findByRole('region', { name: '실행' })
    expect(screen.queryByRole('region', { name: '서버 로그' })).not.toBeInTheDocument()
  })
})
