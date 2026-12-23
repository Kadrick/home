/** @vitest-environment jsdom */
import { screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { api, ApiError, type AiModel, type AiStatus } from '../api'
import { renderApp } from '../test/renderApp'

vi.mock('../api', async () => (await import('../test/mockApiModule')).mockApiModule())
afterEach(() => vi.restoreAllMocks())

const tagging = (x: Partial<AiModel>): AiModel => ({
  id: 'autotag',
  state: 'ready',
  setting: 'AUTOTAG_DEVICE',
  choice: 'auto',
  ...x,
})
const base: AiStatus = {
  gpu: { name: 'RTX 4070 Ti SUPER', memoryMB: 16376, driver: '591.44' },
  canSetupGpu: true,
  setup: { running: false, step: 0 },
  models: [tagging({ runtime: { device: 'cpu', reason: 'cpu_build' } })],
}
const show = (st: Partial<AiStatus>) => {
  const spy = vi.spyOn(api, 'aiStatus').mockResolvedValue({ ...base, ...st })
  renderApp(api, '/server')
  return { spy, card: screen.findByRole('region', { name: 'AI 모델' }) }
}
const button = { name: 'GPU용으로 설치' }

describe('AI 모델 카드', () => {
  it('GPU로 도는 모델의 이름과 속도를 보여준다', async () => {
    const runtime = {
      device: 'cuda',
      model: 'CLIP ViT-B/32',
      library: 'PyTorch 2.14.1+cu130',
      photoMs: 41.2,
    } as const
    const card = await show({
      models: [
        tagging({ runtime }),
        { id: 'autoadjust', state: 'ready', runtime: { device: 'cpu', library: 'NumPy' } },
      ],
    }).card
    expect(card).toHaveTextContent('RTX 4070 Ti SUPER (16GB)')
    const [tag, adjust] = within(card).getAllByRole('listitem')
    expect(tag).toHaveTextContent(
      '자동 태깅GPUCLIP ViT-B/32 · PyTorch 2.14.1+cu130 · 사진 한 장에 0.041초',
    )
    expect(adjust).toHaveTextContent('자동 보정CPU')
    expect(adjust).toHaveTextContent('CPU로만 돌아요')
    expect(within(card).queryByRole('button')).not.toBeInTheDocument()
  })

  it('CPU용이면 설치를 권하고, 확인하면 설치를 시작해 진행을 보여준다', async () => {
    const user = userEvent.setup()
    const { spy, card } = show({})
    const c = await card
    expect(c).toHaveTextContent('CPU용 프로그램이 설치돼 있어서')
    const start = vi.spyOn(api, 'setupGpu').mockImplementation(async () => {
      spy.mockResolvedValue({ ...base, setup: { running: true, step: 2 } })
    })
    await user.click(within(c).getByRole('button', button))
    expect(start).not.toHaveBeenCalled()
    const dialog = await screen.findByRole('alertdialog')
    await user.click(within(dialog).getByRole('button', button))
    expect(await within(c).findByText('GPU용 프로그램을 내려받는 중')).toBeInTheDocument()
    expect(start).toHaveBeenCalledOnce()

    // 서버가 다시 시작하면 새 상태에는 설치 기록이 없다
    spy.mockResolvedValue({ ...base, models: [tagging({ runtime: { device: 'cuda' } })] })
    expect(
      await screen.findByText('설치를 마치고 서버를 다시 시작했어요', {}, { timeout: 4000 }),
    ).toBeInTheDocument()
    expect(within(c).queryByRole('progressbar')).not.toBeInTheDocument()
  })

  it('설치에 실패하면 이유를 보여주고 다시 할 수 있다', async () => {
    const card = await show({ setup: { running: false, step: 0, error: 'ERROR: no space' } }).card
    expect(within(card).getByRole('alert')).toHaveTextContent('전처럼 돌아요')
    expect(within(card).getByRole('alert')).toHaveTextContent('ERROR: no space')
    expect(within(card).getByRole('button', button)).toBeEnabled()
  })

  it('CPU를 직접 골랐거나 GPU 오류로 CPU를 쓰면 이유를 알려준다', async () => {
    const card = await show({
      models: [
        tagging({ choice: 'cpu', runtime: { device: 'cpu' } }),
        {
          ...tagging({}),
          id: 'autoadjust',
          runtime: { device: 'cpu', reason: 'gpu_failed', detail: 'CUDA out of memory' },
        },
      ],
    }).card
    const [chosen, broken] = within(card).getAllByRole('listitem')
    expect(chosen).toHaveTextContent('설정에서 CPU를 골랐어요')
    expect(broken).toHaveTextContent('CUDA out of memory')
    expect(within(card).queryByRole('button')).not.toBeInTheDocument()
  })

  it('인물 찾기는 아직 안 썼으면 대기 중이고, DirectML로 돌면 GPU로 보여준다', async () => {
    const cutout = (x: Partial<AiModel>) => ({
      ...tagging({ setting: 'CUTOUT_DEVICE' }),
      id: 'cutout' as const,
      ...x,
    })
    const card = await show({
      models: [
        cutout({ state: 'off' }),
        cutout({ state: 'idle' }),
        cutout({ runtime: { device: 'dml', model: 'birefnet' } }),
        cutout({ runtime: { device: 'cpu', reason: 'gpu_failed' } }),
      ],
    }).card
    const [off, idle, gpu, failed] = within(card).getAllByRole('listitem')
    expect(off).toHaveTextContent('home cutout install')
    expect(idle).toHaveTextContent('인물 찾기대기 중')
    expect(gpu).toHaveTextContent('인물 찾기GPUbirefnet')
    expect(failed).toHaveTextContent('5분 넘게 쉬었다가')
  })

  it('예전 서버에는 카드가 없고, 장치는 설정에서 고른다', async () => {
    vi.spyOn(api, 'aiStatus').mockRejectedValue(new ApiError(404, 'not_found', 'x'))
    const user = userEvent.setup()
    renderApp(api, '/server')
    const form = await screen.findByRole('form', { name: '설정' })
    expect(screen.queryByRole('region', { name: 'AI 모델' })).not.toBeInTheDocument()
    const save = vi.spyOn(api, 'saveServerSettings')
    await user.click(
      within(within(form).getByRole('group', { name: '인물 찾기' })).getByRole('radio', {
        name: 'GPU',
      }),
    )
    await user.click(within(form).getByRole('button', { name: '저장하고 다시 시작' }))
    const dialog = await screen.findByRole('alertdialog')
    await user.click(within(dialog).getByRole('button', { name: '저장하고 다시 시작' }))
    await vi.waitFor(() => expect(save).toHaveBeenCalledWith({ CUTOUT_DEVICE: 'gpu' }))
  })
})
