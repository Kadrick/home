/** @vitest-environment jsdom */
import { screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { api, ApiError, type AiFile, type AiModel, type AiStatus } from '../api'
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

  describe('설치된 파일 정리', () => {
    const file = (x: Partial<AiFile>): AiFile => ({
      id: 'autotag/venv',
      tool: 'autotag',
      kind: 'env',
      path: 'C:\\HomeMedia\\autotag\\venv',
      bytes: 1024 ** 3,
      used: false,
      broken: false,
      recent: false,
      removable: true,
      ...x,
    })
    const used = file({ id: 'autotag/venv-gpu', path: 'gpu', used: true, removable: false })
    const open = async (items: AiFile[]) => {
      const user = userEvent.setup()
      const list = vi.spyOn(api, 'aiFiles').mockResolvedValue({ items })
      const card = await show({ canClean: true }).card
      expect(list).not.toHaveBeenCalled()
      await user.click(within(card).getByRole('button', { name: '설치된 파일 정리' }))
      return { user, list, area: await screen.findByRole('region', { name: '설치된 파일' }) }
    }

    it('안 쓰는 것만 골라 확인한 뒤 지운다', async () => {
      const { user, list, area } = await open([file({ python: '3.12.4' }), used])
      const [free, locked] = await within(area).findAllByRole('checkbox')
      expect(free).not.toBeChecked()
      expect(locked).toBeDisabled()
      expect(area).toHaveTextContent('Python 3.12.4')
      expect(area).toHaveTextContent('Python 환경 (GPU용)')
      expect(within(area).getByRole('button', { name: '고른 것 지우기' })).toBeDisabled()
      await user.click(free)
      const remove = vi.spyOn(api, 'removeAiFiles').mockImplementation(async () => {
        list.mockResolvedValue({ items: [used] })
        return { freed: 1024 ** 3 }
      })
      await user.click(within(area).getByRole('button', { name: '고른 것 지우기 (1.0 GB)' }))
      const dialog = await screen.findByRole('alertdialog')
      expect(dialog).toHaveTextContent('C:\\HomeMedia\\autotag\\venv')
      expect(remove).not.toHaveBeenCalled()
      await user.click(within(dialog).getByRole('button', { name: '지우기' }))
      expect(await screen.findByText('1.0 GB를 비웠어요')).toBeInTheDocument()
      expect(remove).toHaveBeenCalledWith(['autotag/venv'])
      expect(await within(area).findByText('지울 것이 없어요.')).toBeInTheDocument()
    })

    it('고장 난 것은 다시 설치할 명령을, 방금 바뀐 것은 기다리라고 알려준다', async () => {
      const { area } = await open([
        file({ id: 'autoadjust/venv', tool: 'autoadjust', used: true, broken: true }),
        file({ recent: true, removable: false }),
      ])
      const [broken, recent] = await within(area).findAllByRole('listitem')
      expect(broken).toHaveTextContent('home autoadjust install')
      expect(within(broken).getByRole('checkbox')).toBeEnabled()
      expect(recent).toHaveTextContent('10분')
      expect(within(recent).getByRole('checkbox')).toBeDisabled()
    })

    it('지우지 못하면 이유를 보여주고 목록을 다시 읽는다', async () => {
      const { user, list, area } = await open([file({})])
      await user.click(await within(area).findByRole('checkbox'))
      vi.spyOn(api, 'removeAiFiles').mockRejectedValue(
        new ApiError(409, 'ai_files_changed', '그사이 상태가 바뀌어'),
      )
      await user.click(within(area).getByRole('button', { name: /고른 것 지우기/ }))
      const dialog = await screen.findByRole('alertdialog')
      await user.click(within(dialog).getByRole('button', { name: '지우기' }))
      expect(await within(dialog).findByRole('alert')).toHaveTextContent('그사이 상태가 바뀌어')
      await vi.waitFor(() => expect(list).toHaveBeenCalledTimes(2))
    })
  })
})
