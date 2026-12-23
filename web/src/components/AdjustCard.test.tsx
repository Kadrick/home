/** @vitest-environment jsdom */
import { screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { api, type AutoAdjustStatus } from '../api'
import { renderApp } from '../test/renderApp'

vi.mock('../api', async () => (await import('../test/mockApiModule')).mockApiModule())
afterEach(() => vi.restoreAllMocks())

const base: AutoAdjustStatus = {
  mode: 'command',
  method: 'personal-v1',
  samples: 0,
  available: 0,
  seeds: 0,
  training: false,
}
const show = (st: Partial<AutoAdjustStatus>) => {
  const spy = vi.spyOn(api, 'autoAdjustStatus').mockResolvedValue({ ...base, ...st })
  renderApp(api, '/server')
  return { spy, card: screen.findByRole('region', { name: '자동 보정' }) }
}

describe('자동 보정 카드', () => {
  it('학습기가 꺼져 있으면 설치 명령을 보여준다', async () => {
    const card = await show({ mode: 'builtin', available: 4 }).card
    expect(card).toHaveTextContent('home.exe" autoadjust install')
    expect(card).toHaveTextContent('편집 4장')
    // 내보내기와 가져오기는 학습기 없이도 되고, 배우기는 안 된다.
    expect(
      within(card)
        .getAllByRole('button')
        .map((b) => b.textContent),
    ).toEqual(['보정값 내보내기', '보정값 가져오기'])
  })

  it('지금 배우기를 누르면 배우고, 배운 결과를 보여준다', async () => {
    const user = userEvent.setup()
    const { spy, card } = show({ available: 12 })
    const c = await card
    expect(c).toHaveTextContent('3장부터')
    const learned: AutoAdjustStatus = {
      ...base,
      samples: 12,
      available: 12,
      trainedAt: '2026-12-23T03:00:00Z',
      metrics: { folds: 5, baselineMae: 0.124, modelMae: 0.051 },
    }
    const train = vi.spyOn(api, 'trainAutoAdjust').mockImplementation(async () => {
      spy.mockResolvedValue(learned)
      return learned
    })
    await user.click(within(c).getByRole('button', { name: '지금 배우기' }))
    expect(train).toHaveBeenCalledOnce()
    await waitFor(() => expect(c).toHaveTextContent('편집 12장으로 배웠어요'))
    expect(c).toHaveTextContent('평균 12.4에서 5.1로')
  })

  it('태그를 함께 쓰는지 보여준다', async () => {
    const tags: AutoAdjustStatus['tags'] = [
      { kind: 'category', name: 'cosplay' },
      { kind: 'person', name: '하루' },
    ]
    expect(await show({ available: 12, tags }).card).toHaveTextContent('맞춰요: 코스프레, 하루.')
  })

  it('어떤 종류의 사진을 배웠는지 보여준다', async () => {
    const card = await show({ available: 15, subjects: { people: 13, landscape: 2 } }).card
    expect(card).toHaveTextContent('따로 배워요: 인물 13장, 풍경 2장.')
  })

  it('태그가 도움이 안 되면 색만 본다고 알려준다', async () => {
    expect(await show({ available: 12, tags: [] }).card).toHaveTextContent('지금은 색만 보고')
  })

  it('배울 편집이 없으면 배우기를 막고, 실패한 이유를 보여준다', async () => {
    const c = await show({ error: "autoadjust process exited: No module named 'numpy'" }).card
    expect(within(c).getByRole('button', { name: '지금 배우기' })).toBeDisabled()
    expect(within(c).getByRole('alert')).toHaveTextContent("No module named 'numpy'")
  })

  it('보정값 파일을 가져오면 찾은 장수와 못 찾은 이름을 보여준다', async () => {
    const user = userEvent.setup()
    const card = await show({}).card
    const send = vi.spyOn(api, 'importAnswers').mockResolvedValue({
      matched: [{ name: 'a.jpg', mediaId: '1', mediaName: 'a.jpg' }],
      missing: ['b.jpg'],
    })
    const pick = (text: string) =>
      user.upload(
        within(card).getByLabelText('가져올 보정값 파일'),
        new File([text], 'v.json', { type: 'application/json' }),
      )

    await pick('{"nope":1}')
    expect(await screen.findByText(/보정값 파일이 아니거나/)).toBeInTheDocument()
    expect(send).not.toHaveBeenCalled()

    await pick(
      '{"items":[{"name":"a.jpg","adjust":{"brightness":0.2}},{"name":"b.jpg","adjust":{}}]}',
    )
    expect(await within(card).findByText('1장의 보정값을 가져왔어요.')).toBeInTheDocument()
    expect(card).toHaveTextContent('먼저 올려 주세요: b.jpg')
    expect(send.mock.calls[0][0].items.map((a) => a.name)).toEqual(['a.jpg', 'b.jpg'])
  })

  it('학습기가 없어도 보정값을 가져오고, 설치하면 배운다고 알려준다', async () => {
    const user = userEvent.setup()
    const card = await show({ mode: 'builtin' }).card
    vi.spyOn(api, 'importAnswers').mockResolvedValue({
      matched: [{ name: 'a.jpg', mediaId: '1', mediaName: 'a.jpg' }],
      missing: [],
    })
    await user.upload(
      within(card).getByLabelText('가져올 보정값 파일'),
      new File(['{"items":[{"name":"a.jpg"}]}'], 'v.json', { type: 'application/json' }),
    )
    expect(await within(card).findByText(/보정 모델을 설치하면 이 값부터/)).toBeInTheDocument()
  })

  it('저장한 편집의 보정값을 파일로 내보낸다', async () => {
    const user = userEvent.setup()
    const click = vi.spyOn(HTMLAnchorElement.prototype, 'click').mockImplementation(() => {})
    const get = vi.spyOn(api, 'exportAnswers')
    const card = await show({ available: 2 }).card
    await user.click(within(card).getByRole('button', { name: '보정값 내보내기' }))
    await waitFor(() => expect(click).toHaveBeenCalledOnce())
    expect(get).toHaveBeenCalledOnce()
    expect((click.mock.contexts[0] as HTMLAnchorElement).download).toMatch(/^home-edits-.*\.json$/)
  })
})
