import { useRef, useState, type KeyboardEvent, type PointerEvent } from 'react'
import type { CurvePoint, EditGrade } from '../../api/types'
import {
  curveTable,
  MAX_CURVE_POINTS,
  type CurveChannel,
  type Histogram,
} from '../../lib/edit/grade'
import { Segmented } from '../ui/Segmented'
import { HistogramShapes } from './HistogramView'
import s from './edit.module.css'

const SIZE = 256
const PAD = 8
/** 이웃한 점 사이의 최소 간격 */
const GAP = 0.02
/** 이 거리 안을 누르면 새 점 대신 있는 점을 잡습니다 */
const GRAB = 0.07

const LINE: CurvePoint[] = [
  { x: 0, y: 0 },
  { x: 1, y: 1 },
]

const CHANNELS: Array<{ value: CurveChannel; label: string }> = [
  { value: 'rgb', label: '전체' },
  { value: 'r', label: '빨강' },
  { value: 'g', label: '초록' },
  { value: 'b', label: '파랑' },
]

const SHAPES: Array<[string, CurvePoint[]]> = [
  ['직선', LINE],
  [
    '대비 S자',
    [
      { x: 0, y: 0 },
      { x: 0.25, y: 0.19 },
      { x: 0.75, y: 0.82 },
      { x: 1, y: 1 },
    ],
  ],
  [
    '물 빠진 검정',
    [
      { x: 0, y: 0.09 },
      { x: 0.25, y: 0.25 },
      { x: 0.75, y: 0.78 },
      { x: 1, y: 0.97 },
    ],
  ],
]

const clamp = (v: number, lo: number, hi: number) => Math.min(hi, Math.max(lo, v))

/** 톤 곡선 편집기. 빈 곳을 누르면 점이 생기고, 끌어서 옮기고, 두 번 누르거나 Delete 로 지웁니다. */
export function ToneCurve({
  curves,
  onChange,
  histogram,
  disabled,
}: {
  curves: EditGrade['curves']
  onChange: (curves: EditGrade['curves']) => void
  histogram: Histogram | null
  disabled?: boolean
}) {
  const [channel, setChannel] = useState<CurveChannel>('rgb')
  const svg = useRef<SVGSVGElement>(null)
  const dragging = useRef<number | null>(null)
  const points = curves?.[channel]?.length ? curves[channel] : LINE

  const setPoints = (next: CurvePoint[]) => onChange({ ...curves, [channel]: next })

  /** i 번 점을 옮깁니다. 이웃 점을 넘어가지 않습니다. */
  const move = (list: CurvePoint[], i: number, x: number, y: number) => {
    const lo = i === 0 ? 0 : list[i - 1].x + GAP
    const hi = i === list.length - 1 ? 1 : list[i + 1].x - GAP
    setPoints(list.map((p, k) => (k === i ? { x: clamp(x, lo, hi), y: clamp(y, 0, 1) } : p)))
  }
  const remove = (i: number) => {
    // 양 끝 점은 곡선의 시작과 끝이라 남겨 둡니다.
    if (i > 0 && i < points.length - 1) setPoints(points.filter((_, k) => k !== i))
  }

  const locate = (e: PointerEvent) => {
    const box = svg.current!.getBoundingClientRect()
    const unit = (SIZE + PAD * 2) / (box.width || 1)
    return {
      x: ((e.clientX - box.left) * unit - PAD) / SIZE,
      y: 1 - ((e.clientY - box.top) * unit - PAD) / SIZE,
    }
  }

  const down = (e: PointerEvent<SVGSVGElement>) => {
    if (disabled || e.button !== 0) return
    const at = locate(e)
    let index = -1
    let best = GRAB
    points.forEach((p, i) => {
      const d = Math.hypot(p.x - at.x, p.y - at.y)
      if (d < best) {
        best = d
        index = i
      }
    })
    if (index < 0) {
      const after = points.findIndex((p) => p.x > at.x)
      const left = points[after - 1]
      const right = points[after]
      if (!left || !right || points.length >= MAX_CURVE_POINTS) return
      if (at.x - left.x < GAP || right.x - at.x < GAP) return
      index = after
      setPoints([
        ...points.slice(0, after),
        { x: at.x, y: clamp(at.y, 0, 1) },
        ...points.slice(after),
      ])
    }
    dragging.current = index
    e.currentTarget.setPointerCapture?.(e.pointerId)
  }
  const drag = (e: PointerEvent) => {
    if (dragging.current === null) return
    const at = locate(e)
    move(points, dragging.current, at.x, at.y)
  }
  const up = () => {
    dragging.current = null
  }

  const key = (e: KeyboardEvent, i: number) => {
    const step = e.shiftKey ? 0.05 : 0.01
    const { x, y } = points[i]
    if (e.key === 'ArrowUp') move(points, i, x, y + step)
    else if (e.key === 'ArrowDown') move(points, i, x, y - step)
    else if (e.key === 'ArrowLeft') move(points, i, x - step, y)
    else if (e.key === 'ArrowRight') move(points, i, x + step, y)
    else if (e.key === 'Delete' || e.key === 'Backspace') remove(i)
    else return
    e.preventDefault()
  }

  const px = (p: CurvePoint) => ({ cx: p.x * SIZE, cy: (1 - p.y) * SIZE })
  const line = Array.from(
    curveTable(points, 128),
    (y, i) => `${i ? 'L' : 'M'}${i * 2} ${((1 - y) * SIZE).toFixed(1)}`,
  ).join('')

  return (
    <div className={s.curve}>
      <Segmented
        label="곡선 채널"
        size="sm"
        className={s.fill}
        value={channel}
        options={CHANNELS}
        onChange={setChannel}
      />
      <svg
        ref={svg}
        className={s.curveBox}
        data-channel={channel}
        viewBox={`${-PAD} ${-PAD} ${SIZE + PAD * 2} ${SIZE + PAD * 2}`}
        role="group"
        aria-label="톤 곡선"
        onPointerDown={down}
        onPointerMove={drag}
        onPointerUp={up}
        onPointerCancel={up}
      >
        {histogram && (
          <g opacity="0.45">
            <HistogramShapes data={histogram} height={SIZE} />
          </g>
        )}
        <path
          className={s.curveGrid}
          d="M64 0V256M128 0V256M192 0V256M0 64H256M0 128H256M0 192H256"
        />
        <path className={s.curveGrid} d="M0 256L256 0" />
        <path className={s.curveLine} d={line} />
        {points.map((p, i) => (
          <circle
            key={i}
            className={s.curvePoint}
            {...px(p)}
            r={5.5}
            role="slider"
            tabIndex={disabled ? -1 : 0}
            aria-label={`곡선 점 ${i + 1}`}
            aria-valuemin={0}
            aria-valuemax={100}
            aria-valuenow={Math.round(p.y * 100)}
            aria-valuetext={`입력 ${Math.round(p.x * 100)}, 출력 ${Math.round(p.y * 100)}`}
            onKeyDown={(e) => key(e, i)}
            onDoubleClick={() => remove(i)}
          />
        ))}
      </svg>
      <div className={s.chips} role="group" aria-label="곡선 모양">
        {SHAPES.map(([label, shape]) => (
          <button
            key={label}
            type="button"
            className={s.chip}
            aria-pressed={JSON.stringify(points) === JSON.stringify(shape)}
            disabled={disabled}
            onClick={() => setPoints(shape)}
          >
            {label}
          </button>
        ))}
      </div>
      <p className={s.note}>곡선을 누르면 점이 생겨요. 끌어서 옮기고, 두 번 누르면 지워져요.</p>
    </div>
  )
}
