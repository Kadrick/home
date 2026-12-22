/** @vitest-environment jsdom */
import { screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { api, ApiError, type AutotagStatus } from '../api'
import { renderApp } from '../test/renderApp'

vi.mock('../api', async () => (await import('../test/mockApiModule')).mockApiModule())
afterEach(() => vi.restoreAllMocks())

const card = () => screen.findByRole('region', { name: '자동 태깅' })
const base: AutotagStatus = {
  enabled: true,
  analyzer: 'builtin+command',
  counts: { pending: 0, done: 3, failed: 0 },
  learning: { supported: true, training: false, labels: 0 },
}
const show = (st: AutotagStatus) => {
  vi.spyOn(api, 'autotagStatus').mockResolvedValue(st)
  renderApp(api, '/server')
  return card()
}

describe('자동 태깅 카드', () => {
  it('배운 결과를 보여주고, 지금 배우기를 누르면 학습을 시작한다', async () => {
    const user = userEvent.setup()
    const train = vi.spyOn(api, 'trainAutotag')
    renderApp(api, '/server')
    const c = await card()
    expect(c).toHaveTextContent('나아진 태그: 코스프레, 실내, 인물')
    expect(c).toHaveTextContent('9개에서 31개로')
    await user.click(within(c).getByRole('button', { name: '지금 배우기' }))
    expect(train).toHaveBeenCalledOnce()
    await waitFor(() => expect(c).toHaveTextContent('11개에서 39개로'))
  })

  it('확인한 뒤에만 전체를 다시 분석하고, Claude 가 켜져 있으면 요금을 알린다', async () => {
    const user = userEvent.setup()
    const all = vi
      .spyOn(api, 'reanalyzeAll')
      .mockRejectedValueOnce(new ApiError(409, 'autotag_disabled', '자동 태깅이 꺼져 있습니다'))
      .mockResolvedValueOnce({ queued: 3 })
    const c = await show({ ...base, analyzer: 'builtin+claude' })
    await user.click(within(c).getByRole('button', { name: '전체 다시 분석' }))
    const dialog = await screen.findByRole('alertdialog')
    expect(dialog).toHaveTextContent('사진마다 요금이 들어요')
    expect(all).not.toHaveBeenCalled()
    await user.click(within(dialog).getByRole('button', { name: '전체 다시 분석' }))
    expect(await within(dialog).findByRole('alert')).toHaveTextContent('꺼져 있습니다')
    await user.click(within(dialog).getByRole('button', { name: '전체 다시 분석' }))
    expect(await screen.findByText('사진 3장을 다시 분석해요')).toBeInTheDocument()
  })

  it('이 PC의 AI가 없으면 설치 명령을 보여준다', async () => {
    const c = await show({ ...base, learning: { supported: false, training: false, labels: 0 } })
    expect(c).toHaveTextContent('home.exe" autotag install')
    expect(within(c).queryByRole('button', { name: '지금 배우기' })).not.toBeInTheDocument()
  })

  it('실패한 이유를 보여주고, 정답이 없으면 배우기를 막는다', async () => {
    const c = await show({
      ...base,
      counts: { failed: 2 },
      lastError: "No module named 'torch'",
      learning: { ...base.learning!, error: 'analyzer process exited' },
    })
    expect(c).toHaveTextContent("2장은 분석하지 못했어요.이유: No module named 'torch'")
    expect(within(c).getByRole('alert')).toHaveTextContent('analyzer process exited')
    expect(within(c).getByRole('button', { name: '지금 배우기' })).toBeDisabled()
  })
})
