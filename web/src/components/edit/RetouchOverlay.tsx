import { useEffect, useRef, useState, type KeyboardEvent, type PointerEvent } from 'react'
import type { RetouchStroke } from '../../api/types'
import {
  canAddStroke,
  roundRatio,
  simplifyPath,
  sourceToView,
  viewToSource,
  type Point,
  type ViewTransform,
} from '../../lib/edit/retouch'
import { sizeToRadius, type Retouch } from '../../lib/edit/useRetouch'
import { panBy, toPhoto, zoomAt } from '../../lib/edit/zoom'
import s from './retouch.module.css'

interface Props {
  retouch: Retouch
  /** 화면 사진(회전·반전·자르기)과 원본 사이의 자리 바꾸기 */
  view: ViewTransform
  /** 자른 사진의 픽셀 크기 */
  photo: { w: number; h: number }
  /** 회전하기 전 원본의 픽셀 크기 */
  source: { w: number; h: number }
  /** 잡티를 덮을 자리 찾기 */
  findOffset: (stroke: Pick<RetouchStroke, 'points' | 'radius'>) => Point
  /** 브러시 크기를 바꾸는 중이면 가운데에 크기를 보여 줍니다 */
  sizing: boolean
  disabled: boolean
}

type Gesture =
  | { kind: 'paint'; id: number }
  | { kind: 'pan'; id: number; x: number; y: number }
  | { kind: 'pinch'; gap: number; x: number; y: number }

/** 사진 위의 리터치 브러시. 한 손가락(마우스)은 칠하기, 두 손가락은 확대와 옮기기입니다. */
export function RetouchOverlay({
  retouch,
  view,
  photo,
  source,
  findOffset,
  sizing,
  disabled,
}: Props) {
  const root = useRef<HTMLDivElement>(null)
  const pointers = useRef(new Map<number, { x: number; y: number }>())
  const gesture = useRef<Gesture | null>(null)
  const path = useRef<Point[]>([]) // 원본 좌표
  const [trail, setTrail] = useState<Point[]>([])
  const [cursor, setCursor] = useState<Point | null>(null) // 원본 좌표
  const [spaceHeld, setSpaceHeld] = useState(false)

  const { tool, brush, zoom, setZoom, undo, redo, setBrush } = retouch
  const radius = sizeToRadius(brush.size)
  const radiusPx = radius * Math.max(source.w, source.h)
  const panning = retouch.hand || spaceHeld

  const place = (e: { clientX: number; clientY: number }) => {
    const r = root.current!.getBoundingClientRect()
    return {
      u: r.width ? (e.clientX - r.left) / r.width : 0,
      v: r.height ? (e.clientY - r.top) / r.height : 0,
    }
  }
  const sourceAt = (u: number, v: number) => viewToSource(toPhoto(zoom, u, v), view)

  const commit = (raw: Point[]) => {
    if (!raw.length || disabled || !canAddStroke(retouch.strokes)) return
    const points = simplifyPath(raw, radius, source.w / source.h)
    const stroke: RetouchStroke = {
      tool,
      points,
      radius: roundRatio(radius),
      strength: brush.strength / 100,
    }
    if (tool === 'heal') stroke.offset = findOffset(stroke)
    if (tool === 'clone') stroke.offset = cloneOffsetFor(raw[0]) ?? undefined
    if (tool === 'clone' && !retouch.cloneOffset) retouch.setCloneOffset(stroke.offset ?? null)
    retouch.setBefore(false)
    retouch.add(stroke)
  }
  // 첫 획을 시작한 자리와 고른 자리의 거리를 다음 획에도 그대로 씁니다.
  const cloneOffsetFor = (start: Point): Point | null => {
    if (retouch.cloneOffset) return retouch.cloneOffset
    const from = retouch.cloneFrom
    return from && [roundRatio(from[0] - start[0]), roundRatio(from[1] - start[1])]
  }

  const stopPaint = () => {
    path.current = []
    setTrail([])
  }
  const startPinch = () => {
    const [a, b] = [...pointers.current.values()]
    gesture.current = {
      kind: 'pinch',
      gap: Math.hypot(a.x - b.x, a.y - b.y),
      x: (a.x + b.x) / 2,
      y: (a.y + b.y) / 2,
    }
  }

  const onDown = (e: PointerEvent<HTMLDivElement>) => {
    if (disabled || (e.pointerType === 'mouse' && e.button === 2)) return
    e.preventDefault()
    e.currentTarget.focus({ preventScroll: true })
    e.currentTarget.setPointerCapture?.(e.pointerId)
    pointers.current.set(e.pointerId, { x: e.clientX, y: e.clientY })
    if (pointers.current.size === 2) {
      stopPaint()
      setCursor(null)
      startPinch()
      return
    }
    if (pointers.current.size > 2) return
    if (panning || e.button === 1) {
      gesture.current = { kind: 'pan', id: e.pointerId, x: e.clientX, y: e.clientY }
      return
    }
    const { u, v } = place(e)
    const at = sourceAt(u, v)
    setCursor(at)
    if (tool === 'clone' && (retouch.picking || e.altKey)) {
      retouch.pickSource(at)
      return
    }
    gesture.current = { kind: 'paint', id: e.pointerId }
    path.current = [at]
    setTrail([at])
  }

  const onMove = (e: PointerEvent<HTMLDivElement>) => {
    const known = pointers.current.get(e.pointerId)
    if (known) pointers.current.set(e.pointerId, { x: e.clientX, y: e.clientY })
    const g = gesture.current
    if (g?.kind === 'pinch') {
      const [a, b] = [...pointers.current.values()]
      if (!a || !b) return
      const rect = root.current!.getBoundingClientRect()
      const gap = Math.hypot(a.x - b.x, a.y - b.y)
      const x = (a.x + b.x) / 2
      const y = (a.y + b.y) / 2
      const mid = place({ clientX: x, clientY: y })
      setZoom((z) =>
        zoomAt(
          panBy(z, (x - g.x) / rect.width, (y - g.y) / rect.height),
          z.z * (g.gap > 0 ? gap / g.gap : 1),
          mid.u,
          mid.v,
        ),
      )
      gesture.current = { kind: 'pinch', gap, x, y }
      return
    }
    if (g?.kind === 'pan' && g.id === e.pointerId) {
      const rect = root.current!.getBoundingClientRect()
      const [du, dv] = [(e.clientX - g.x) / rect.width, (e.clientY - g.y) / rect.height]
      setZoom((z) => panBy(z, du, dv))
      gesture.current = { ...g, x: e.clientX, y: e.clientY }
      return
    }
    if (e.pointerType === 'touch' && !known) return
    if (g?.kind === 'paint' && g.id === e.pointerId) {
      const events = e.nativeEvent.getCoalescedEvents?.() ?? []
      for (const m of events.length ? events : [e]) {
        const { u, v } = place(m)
        path.current.push(sourceAt(u, v))
      }
      setTrail([...path.current])
    }
    const { u, v } = place(e)
    setCursor(sourceAt(u, v))
  }

  const onUp = (e: PointerEvent<HTMLDivElement>) => {
    pointers.current.delete(e.pointerId)
    const g = gesture.current
    if (g?.kind === 'pinch') {
      // 두 손가락을 다 뗄 때까지는 남은 손가락으로 칠하지 않습니다.
      if (pointers.current.size === 0) gesture.current = null
      return
    }
    if (g && g.id !== e.pointerId) return
    gesture.current = null
    if (g?.kind === 'paint' && e.type === 'pointerup') commit(path.current)
    stopPaint()
    if (e.pointerType === 'touch') setCursor(null)
  }

  // 휠: Ctrl(트랙패드 두 손가락 벌리기 포함)은 확대, 확대한 상태에서 그냥 굴리면 옮기기.
  // React 의 onWheel 은 passive 라서 직접 붙입니다.
  useEffect(() => {
    const el = root.current
    if (!el) return
    const onWheel = (e: WheelEvent) => {
      if (!e.ctrlKey && !e.metaKey && zoom.z === 1) return
      e.preventDefault()
      const r = el.getBoundingClientRect()
      const lines = e.deltaMode === 1 ? 16 : 1
      if (e.ctrlKey || e.metaKey) {
        const factor = Math.exp(-Math.max(-50, Math.min(50, e.deltaY * lines)) * 0.01)
        const [u, v] = [(e.clientX - r.left) / r.width, (e.clientY - r.top) / r.height]
        setZoom((z) => zoomAt(z, z.z * factor, u, v))
      } else {
        setZoom((z) => panBy(z, (-e.deltaX * lines) / r.width, (-e.deltaY * lines) / r.height))
      }
    }
    el.addEventListener('wheel', onWheel, { passive: false })
    return () => el.removeEventListener('wheel', onWheel)
  }, [zoom.z, setZoom])

  // 되돌리기·브러시 크기·스페이스로 옮기기는 어디에 초점이 있어도 됩니다 (글자 입력 칸은 빼고).
  const size = brush.size
  useEffect(() => {
    const typing = (t: EventTarget | null) =>
      t instanceof HTMLElement && t.matches('input:not([type=range]):not([type=radio]), textarea')
    const down = (e: globalThis.KeyboardEvent) => {
      if (disabled || typing(e.target)) return
      const key = e.key.toLowerCase()
      if ((e.ctrlKey || e.metaKey) && (key === 'z' || key === 'y')) {
        e.preventDefault()
        if (key === 'y' || e.shiftKey) redo()
        else undo()
      } else if (key === '[' || key === ']') {
        setBrush(tool, { size: Math.min(100, Math.max(1, size + (key === ']' ? 4 : -4))) })
      } else if (e.key === ' ' && (e.target === root.current || e.target === document.body)) {
        e.preventDefault()
        setSpaceHeld(true)
      }
    }
    const up = (e: globalThis.KeyboardEvent) => e.key === ' ' && setSpaceHeld(false)
    const blur = () => setSpaceHeld(false)
    window.addEventListener('keydown', down)
    window.addEventListener('keyup', up)
    window.addEventListener('blur', blur)
    return () => {
      window.removeEventListener('keydown', down)
      window.removeEventListener('keyup', up)
      window.removeEventListener('blur', blur)
    }
  }, [disabled, undo, redo, setBrush, tool, size])

  // 키보드: 방향키로 브러시를 옮기고 Enter 로 한 번 찍습니다.
  const onKey = (e: KeyboardEvent<HTMLDivElement>) => {
    const delta: Record<string, Point> = {
      ArrowLeft: [-0.01, 0],
      ArrowRight: [0.01, 0],
      ArrowUp: [0, -0.01],
      ArrowDown: [0, 0.01],
    }
    const d = delta[e.key]
    if (!d && e.key !== 'Enter') return
    e.preventDefault()
    const [px, py] = cursor ? sourceToView(cursor, view) : toPhoto(zoom, 0.5, 0.5)
    const clamp = (v: number) => Math.min(1, Math.max(0, v))
    if (d) {
      const step = e.shiftKey ? 5 : 1
      const next: Point = [clamp(px + (d[0] * step) / zoom.z), clamp(py + (d[1] * step) / zoom.z)]
      setCursor(viewToSource(next, view))
      return
    }
    const at = viewToSource([px, py], view)
    setCursor(at)
    if (tool === 'clone' && (retouch.picking || e.altKey)) retouch.pickSource(at)
    else commit([at])
  }

  // 아래 그림은 모두 "자른 사진의 픽셀" 좌표입니다. viewBox 가 확대된 부분만 보여 줍니다.
  const toPx = (p: Point): Point => {
    const [x, y] = sourceToView(p, view)
    return [x * photo.w, y * photo.h]
  }
  const at = cursor && toPx(cursor)
  const centre = toPhoto(zoom, 0.5, 0.5)
  const sizeMark: Point = [centre[0] * photo.w, centre[1] * photo.h]
  const offset = tool === 'clone' && cursor && !retouch.picking ? cloneOffsetFor(cursor) : null
  const painting = trail.length > 0
  // 칠하는 중에는 첫 자리에서 정해진 거리를 따라갑니다.
  const from =
    tool !== 'clone' || retouch.picking
      ? null
      : cursor && (retouch.cloneOffset || painting)
        ? (() => {
            const o = (painting && cloneOffsetFor(trail[0])) || offset!
            return toPx([cursor[0] + o[0], cursor[1] + o[1]])
          })()
        : retouch.cloneFrom && toPx(retouch.cloneFrom)
  const line = trail.map((p) => toPx(p).join(',')).join(' ')
  const box = `${zoom.x * photo.w} ${zoom.y * photo.h} ${photo.w / zoom.z} ${photo.h / zoom.z}`
  // 화면에서 늘 같은 크기로 보이는 십자 표시
  const cross = (Math.max(photo.w, photo.h) / zoom.z) * 0.012

  return (
    <div
      ref={root}
      className={s.overlay}
      data-panning={panning || undefined}
      data-picking={retouch.picking || undefined}
      role="application"
      aria-label="리터치할 사진 (방향키로 브러시 옮기기, Enter 로 칠하기)"
      tabIndex={0}
      onPointerDown={onDown}
      onPointerMove={onMove}
      onPointerUp={onUp}
      onPointerCancel={onUp}
      onPointerLeave={() => !gesture.current && setCursor(null)}
      onKeyDown={onKey}
    >
      <svg className={s.marks} viewBox={box} preserveAspectRatio="none" aria-hidden="true">
        {painting && (
          <polyline
            className={s.trail}
            points={trail.length === 1 ? `${line} ${line}` : line}
            strokeWidth={radiusPx * 2}
          />
        )}
        {from && (
          <g className={s.from}>
            <circle cx={from[0]} cy={from[1]} r={radiusPx} />
            <path
              d={`M${from[0] - cross} ${from[1]}h${cross * 2}M${from[0]} ${from[1] - cross}v${cross * 2}`}
            />
          </g>
        )}
        {at && !panning && !retouch.picking && (
          <g className={s.brush}>
            <circle cx={at[0]} cy={at[1]} r={radiusPx} />
            <circle cx={at[0]} cy={at[1]} r={radiusPx} />
          </g>
        )}
        {sizing && !at && (
          <g className={s.brush}>
            <circle cx={sizeMark[0]} cy={sizeMark[1]} r={radiusPx} />
            <circle cx={sizeMark[0]} cy={sizeMark[1]} r={radiusPx} />
          </g>
        )}
      </svg>
    </div>
  )
}
