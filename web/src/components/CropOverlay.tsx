import { useRef, type KeyboardEvent, type PointerEvent } from 'react'
import type { EditCrop } from '../api/types'
import { moveCrop, resizeCrop, type Corner } from '../lib/edit/geometry'
import s from './CropOverlay.module.css'

interface Props {
  crop: EditCrop
  onChange: (crop: EditCrop) => void
  /** 픽셀 기준 가로/세로. null 이면 자유 비율 */
  aspect: number | null
  /** 회전한 이미지의 가로/세로 */
  imageAspect: number
}

const CORNERS: Array<[Corner, string]> = [
  ['nw', '왼쪽 위'],
  ['ne', '오른쪽 위'],
  ['sw', '왼쪽 아래'],
  ['se', '오른쪽 아래'],
]

/** 사진 위에 올라가는 자르기 틀. 틀을 끌면 옮겨지고, 모서리를 끌면 크기가 바뀝니다. */
export function CropOverlay({ crop, onChange, aspect, imageAspect }: Props) {
  const root = useRef<HTMLDivElement>(null)
  const drag = useRef<{
    mode: Corner | 'move'
    startX: number
    startY: number
    start: EditCrop
  } | null>(null)

  const begin = (mode: Corner | 'move') => (e: PointerEvent<HTMLElement>) => {
    e.preventDefault()
    e.stopPropagation()
    e.currentTarget.setPointerCapture?.(e.pointerId)
    drag.current = { mode, startX: e.clientX, startY: e.clientY, start: crop }
  }

  const onMove = (e: PointerEvent<HTMLElement>) => {
    const d = drag.current
    const rect = root.current?.getBoundingClientRect()
    if (!d || !rect || !rect.width || !rect.height) return
    const dx = (e.clientX - d.startX) / rect.width
    const dy = (e.clientY - d.startY) / rect.height
    onChange(
      d.mode === 'move'
        ? moveCrop(d.start, dx, dy)
        : resizeCrop(d.start, d.mode, dx, dy, aspect, imageAspect),
    )
  }

  const end = () => {
    drag.current = null
  }

  // 키보드: 방향키로 옮기고, Shift+방향키로 오른쪽 아래 모서리를 움직여 크기를 바꿉니다.
  const onKey = (e: KeyboardEvent<HTMLDivElement>) => {
    const step = 0.01
    const delta: Record<string, [number, number]> = {
      ArrowLeft: [-step, 0],
      ArrowRight: [step, 0],
      ArrowUp: [0, -step],
      ArrowDown: [0, step],
    }
    const v = delta[e.key]
    if (!v) return
    e.preventDefault()
    onChange(
      e.shiftKey
        ? resizeCrop(crop, 'se', v[0], v[1], aspect, imageAspect)
        : moveCrop(crop, v[0], v[1]),
    )
  }

  const pct = (v: number) => `${v * 100}%`
  return (
    <div ref={root} className={s.root}>
      <div
        className={s.box}
        style={{
          left: pct(crop.x),
          top: pct(crop.y),
          width: pct(crop.width),
          height: pct(crop.height),
        }}
        role="group"
        aria-label="자르기 영역 (방향키로 옮기기, Shift+방향키로 크기 조절)"
        tabIndex={0}
        onKeyDown={onKey}
        onPointerDown={begin('move')}
        onPointerMove={onMove}
        onPointerUp={end}
        onPointerCancel={end}
      >
        <span className={s.thirds} aria-hidden="true" />
        {CORNERS.map(([corner, label]) => (
          <span
            key={corner}
            className={`${s.handle} ${s[corner]}`}
            aria-hidden="true"
            title={`${label} 모서리`}
            onPointerDown={begin(corner)}
            onPointerMove={onMove}
            onPointerUp={end}
            onPointerCancel={end}
          />
        ))}
      </div>
    </div>
  )
}
