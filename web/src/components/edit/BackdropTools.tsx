import { useQuery } from '@tanstack/react-query'
import { api, ApiError } from '../../api'
import type { BackgroundValues, MaskTool } from '../../lib/edit/background'
import { DEFAULT_MASK_BRUSH, type Backdrop } from '../../lib/edit/useBackdrop'
import { PersonIcon } from '../Icon'
import { Segmented } from '../ui/Segmented'
import { AdjustSlider } from './AdjustSlider'
import { BrushHistory, BrushZoom } from './BrushControls'
import s from './brush.module.css'
import e from './edit.module.css'

const TOOLS: Array<{ value: MaskTool; label: string }> = [
  { value: 'subject', label: '인물로' },
  { value: 'background', label: '배경으로' },
  { value: 'erase', label: '지우기' },
]

const HINTS: Record<MaskTool, string> = {
  subject: '인물인데 흐려진 곳을 칠하면 원래대로 또렷해져요.',
  background: '인물이 아닌데 또렷하게 남은 곳을 칠하면 배경이 돼요. 잘못 지운 곳도 되돌려요.',
  erase:
    '배경에서 거슬리는 물건이나 사람을 조금 넉넉하게 칠하면 둘레 색으로 덮어요. 인물로 잡힌 곳은 지워지지 않으니, 먼저 배경으로 바꾸세요.',
}

const SLIDERS: Array<{ key: keyof BackgroundValues; label: string; min: number }> = [
  { key: 'blur', label: '흐리기', min: 0 },
  { key: 'mute', label: '색 누르기', min: 0 },
  { key: 'brightness', label: '배경 밝기', min: -100 },
]

function FindStatus({ backdrop }: { backdrop: Backdrop }) {
  const { find, found, hasSubject } = backdrop
  const off = find.error instanceof ApiError && find.error.code === 'cutout_off'
  if (find.isPending) {
    return (
      <p className={e.note} role="status">
        인물을 찾는 중이에요. 그래픽카드를 쓰면 몇 초, CPU 로는 1분 가까이 걸릴 수 있어요.
      </p>
    )
  }
  if (off) return <InstallGuide />
  if (find.isError) {
    return (
      <p className={e.note} role="alert">
        {find.error instanceof ApiError
          ? `${find.error.message}.`.replace(/\.\.$/, '.')
          : '인물을 찾지 못했어요.'}{' '}
        아래 "인물로" 브러시로 직접 칠해도 돼요.
      </p>
    )
  }
  if (found && !hasSubject) {
    return (
      <p className={e.note} role="status">
        이 사진에서 인물을 찾지 못했어요. "인물로" 브러시로 직접 칠해 주세요.
      </p>
    )
  }
  return (
    <p className={e.note}>
      {hasSubject
        ? '인물은 그대로 두고 배경만 바꿔요. 경계가 틀린 곳은 아래 브러시로 고치세요.'
        : '사진에서 인물을 찾아, 인물만 남기고 배경을 흐리고 튀는 색을 눌러요.'}
    </p>
  )
}

/** 서버에 인물 찾기가 없을 때: 켜는 방법과, 그동안 할 수 있는 것 */
function InstallGuide() {
  const { data: status } = useQuery({
    queryKey: ['server', 'status'],
    queryFn: ({ signal }) => api.serverStatus(signal),
    retry: false,
  })
  const command = !status
    ? 'home'
    : status.os === 'windows'
      ? `& "${status.executable}"`
      : `sudo ${status.executable}`
  return (
    <div role="alert">
      <p className={e.note}>
        서버 PC에 인물 찾기가 아직 없어요. 관리자 터미널에서 아래 명령을 한 번 실행하면 켜져요.
      </p>
      <pre className={s.command}>
        <code>{`${command} cutout install`}</code>
      </pre>
      <p className={e.note}>그동안은 "인물로" 브러시로 직접 칠해서 쓸 수 있어요.</p>
    </div>
  )
}

/** 배경 탭의 도구들 */
export function BackdropTools({
  backdrop,
  onSizing,
  disabled,
}: {
  backdrop: Backdrop
  /** 브러시 크기를 바꿀 때마다 부릅니다 */
  onSizing: () => void
  disabled: boolean
}) {
  const { tool, brush, setBrush, find, hasSubject, values } = backdrop
  return (
    <div className={e.tools}>
      <button
        type="button"
        className={`btn ${hasSubject ? '' : 'btn-primary'}`}
        disabled={disabled || find.isPending}
        onClick={() => find.mutate()}
      >
        <PersonIcon size={16} />
        {find.isPending ? '찾는 중' : backdrop.found ? '인물 다시 찾기' : '인물 찾기'}
      </button>
      <FindStatus backdrop={backdrop} />

      <div className={e.sliders}>
        {SLIDERS.map(({ key, label, min }) => (
          <AdjustSlider
            key={key}
            label={label}
            min={min}
            value={Math.round(values[key] * 100)}
            format={min === 0 ? String : undefined}
            disabled={disabled || !hasSubject}
            onChange={(v) => backdrop.setValue(key, v / 100)}
          />
        ))}
      </div>

      <Segmented
        label="배경 브러시"
        value={tool}
        options={TOOLS}
        onChange={backdrop.setTool}
        size="sm"
        className={s.toolPicker}
      />
      <p className={e.note}>{HINTS[tool]}</p>
      <div className={e.sliders}>
        <AdjustSlider
          label="브러시"
          min={1}
          value={brush.size}
          format={String}
          valueText={`브러시 크기 ${brush.size}`}
          disabled={disabled}
          onChange={(v) => {
            setBrush(tool, { size: v || DEFAULT_MASK_BRUSH[tool].size })
            onSizing()
          }}
        />
      </div>
      <button
        type="button"
        className="btn btn-small"
        aria-pressed={backdrop.showMask}
        disabled={!backdrop.mask}
        onClick={() => backdrop.setShowMask((v) => !v)}
      >
        인물 자리 표시
      </button>

      <BrushHistory
        brush={backdrop}
        beforeLabel="정리 전 보기"
        before={backdrop.before}
        onBefore={backdrop.setBefore}
        canCompare={backdrop.active}
        disabled={disabled}
      />
      <BrushZoom brush={backdrop} />
    </div>
  )
}
