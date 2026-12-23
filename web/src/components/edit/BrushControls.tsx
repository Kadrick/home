import type { Brush } from '../../lib/edit/useBrush'
import { FIT, MAX_ZOOM, zoomAt } from '../../lib/edit/zoom'
import { RedoIcon, UndoIcon } from '../Icon'
import s from './brush.module.css'
import e from './edit.module.css'

/** 되돌리기, 다시 하기, 하기 전과 비교 */
export function BrushHistory<T extends string, S>({
  brush,
  beforeLabel,
  before,
  onBefore,
  canCompare,
  disabled,
}: {
  brush: Brush<T, S>
  beforeLabel: string
  before: boolean
  onBefore: (before: boolean) => void
  canCompare: boolean
  disabled: boolean
}) {
  return (
    <div className={s.row}>
      <button
        type="button"
        className="btn btn-small"
        disabled={disabled || brush.strokes.length === 0}
        onClick={brush.undo}
      >
        <UndoIcon size={16} />
        되돌리기
      </button>
      <button
        type="button"
        className="btn btn-small"
        disabled={disabled || !brush.canRedo}
        onClick={brush.redo}
      >
        <RedoIcon size={16} />
        다시 하기
      </button>
      <button
        type="button"
        className="btn btn-small"
        aria-pressed={before}
        disabled={!canCompare}
        onClick={() => onBefore(!before)}
      >
        {beforeLabel}
      </button>
    </div>
  )
}

/** 미리보기 확대와 조작 안내 */
export function BrushZoom<T extends string, S>({ brush }: { brush: Brush<T, S> }) {
  const { zoom, setZoom, hand, setHand } = brush
  return (
    <>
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
            setHand(false)
          }}
        >
          맞춤
        </button>
        <button
          type="button"
          className="btn btn-small"
          aria-pressed={hand}
          disabled={zoom.z === 1 && !hand}
          onClick={() => setHand((h) => !h)}
        >
          옮기기
        </button>
      </div>
      <p className={`${e.note} ${s.mouseHint}`}>
        Ctrl+휠로 확대, 스페이스를 누른 채 끌면 사진이 움직여요. [ ] 로 브러시 크기, Ctrl+Z 로
        되돌리기.
      </p>
      <p className={`${e.note} ${s.touchHint}`}>두 손가락으로 확대하고 옮길 수 있어요.</p>
    </>
  )
}
