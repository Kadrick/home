import type { RetouchTool } from '../../api/types'
import { canAddStroke } from '../../lib/edit/retouch'
import { DEFAULT_BRUSH, type Retouch } from '../../lib/edit/useRetouch'
import { FIT, MAX_ZOOM, zoomAt } from '../../lib/edit/zoom'
import { RedoIcon, UndoIcon } from '../Icon'
import { Segmented } from '../ui/Segmented'
import { AdjustSlider } from './AdjustSlider'
import e from './edit.module.css'
import s from './retouch.module.css'

const TOOLS: Array<{ value: RetouchTool; label: string }> = [
  { value: 'heal', label: '잡티 지우기' },
  { value: 'clone', label: '복제 도장' },
  { value: 'smooth', label: '피부 부드럽게' },
]

function hint({ tool, picking }: Retouch) {
  if (tool === 'heal') {
    return '점이나 기미를 누르면 주변의 깨끗한 피부로 덮어요. 브러시는 잡티보다 조금 크게 잡으세요. 긴 자국은 따라 그으면 돼요.'
  }
  if (tool === 'smooth') {
    return '얼룩진 피부를 문지르면 색과 밝기가 고르게 돼요. 모공 같은 결과 눈, 입, 머리카락 경계는 남겨요.'
  }
  return picking
    ? '먼저 사진에서 가져올 곳을 누르세요.'
    : '이제 덮을 곳을 칠하세요. 가져올 곳과의 거리는 그대로 따라가요. Alt 를 누르고 클릭해도 가져올 곳을 바꿀 수 있어요.'
}

/** 리터치 탭의 도구들 */
export function RetouchTools({
  retouch,
  onSizing,
  disabled,
}: {
  retouch: Retouch
  /** 브러시 크기를 바꿀 때마다 부릅니다 */
  onSizing: () => void
  disabled: boolean
}) {
  const { tool, brush, setBrush, strokes, zoom, setZoom } = retouch
  const full = !canAddStroke(strokes)
  return (
    <div className={e.tools}>
      <Segmented
        label="리터치 도구"
        value={tool}
        options={TOOLS}
        onChange={retouch.setTool}
        size="sm"
        className={s.toolPicker}
      />
      <p className={e.note}>{hint(retouch)}</p>
      {tool === 'clone' && (
        <button
          type="button"
          className="btn btn-small"
          aria-pressed={retouch.picking}
          disabled={disabled || retouch.cloneFrom === null}
          onClick={() => retouch.setPicking(!retouch.picking)}
        >
          가져올 곳 다시 고르기
        </button>
      )}

      <div className={e.sliders}>
        <AdjustSlider
          label="브러시"
          min={1}
          value={brush.size}
          format={String}
          valueText={`브러시 크기 ${brush.size}`}
          disabled={disabled}
          onChange={(v) => {
            setBrush(tool, { size: v || DEFAULT_BRUSH[tool].size })
            onSizing()
          }}
        />
        <AdjustSlider
          label="세기"
          min={1}
          value={brush.strength}
          format={String}
          valueText={`세기 ${brush.strength}`}
          disabled={disabled}
          onChange={(v) => setBrush(tool, { strength: v || DEFAULT_BRUSH[tool].strength })}
        />
      </div>

      <div className={s.row}>
        <button
          type="button"
          className="btn btn-small"
          disabled={disabled || strokes.length === 0}
          onClick={retouch.undo}
        >
          <UndoIcon size={16} />
          되돌리기
        </button>
        <button
          type="button"
          className="btn btn-small"
          disabled={disabled || !retouch.canRedo}
          onClick={retouch.redo}
        >
          <RedoIcon size={16} />
          다시 하기
        </button>
        <button
          type="button"
          className="btn btn-small"
          aria-pressed={retouch.before}
          disabled={strokes.length === 0}
          onClick={() => retouch.setBefore((b) => !b)}
        >
          리터치 전 보기
        </button>
      </div>
      {full && (
        <p className={e.note} role="status">
          한 번에 할 수 있는 만큼 다 칠했어요. 사본으로 저장한 뒤 그 사진에서 이어서 하세요.
        </p>
      )}

      <div className={s.zoom} role="group" aria-label="미리보기 확대">
        <button
          type="button"
          className="btn btn-small"
          aria-label="축소"
          disabled={zoom.z <= 1}
          onClick={() => setZoom((z) => zoomAt(z, z.z / 1.5))}
        >
          −
        </button>
        <output className={s.zoomValue}>{Math.round(zoom.z * 100)}%</output>
        <button
          type="button"
          className="btn btn-small"
          aria-label="확대"
          disabled={zoom.z >= MAX_ZOOM}
          onClick={() => setZoom((z) => zoomAt(z, z.z * 1.5))}
        >
          +
        </button>
        <button
          type="button"
          className="btn btn-small"
          disabled={zoom.z === 1}
          onClick={() => {
            setZoom(FIT)
            retouch.setHand(false)
          }}
        >
          맞춤
        </button>
        <button
          type="button"
          className="btn btn-small"
          aria-pressed={retouch.hand}
          disabled={zoom.z === 1 && !retouch.hand}
          onClick={() => retouch.setHand((h) => !h)}
        >
          옮기기
        </button>
      </div>
      <p className={`${e.note} ${s.mouseHint}`}>
        Ctrl+휠로 확대, 스페이스를 누른 채 끌면 사진이 움직여요. [ ] 로 브러시 크기, Ctrl+Z 로
        되돌리기.
      </p>
      <p className={`${e.note} ${s.touchHint}`}>두 손가락으로 확대하고 옮길 수 있어요.</p>
    </div>
  )
}
