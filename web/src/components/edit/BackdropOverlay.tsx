import { useEffect, useRef } from 'react'
import { roundRatio } from '../../lib/edit/retouch'
import { tintMask } from '../../lib/edit/maskImage'
import { drawEdited } from '../../lib/edit/render'
import type { Backdrop } from '../../lib/edit/useBackdrop'
import { zoomStyle } from '../../lib/edit/zoom'
import { BrushOverlay, type BrushPlace } from './BrushOverlay'
import s from './brush.module.css'

const TINT_MAX = 1024

/** 배경 탭에서 사진 위에 겹치는 것: 인물·지울 자리 표시와 마스크 브러시 */
export function BackdropOverlay({ backdrop, ...place }: BrushPlace & { backdrop: Backdrop }) {
  const { mask, showMask, tool, zoom } = backdrop
  const { rotate, flipH, crop } = place.view
  const canvas = useRef<HTMLCanvasElement>(null)

  useEffect(() => {
    if (!canvas.current || !mask || !showMask) return
    drawEdited(canvas.current, tintMask(mask), { rotate, flipH, crop, maxSize: TINT_MAX })
  }, [mask, showMask, rotate, flipH, crop])

  return (
    <>
      {showMask && mask && (
        <canvas ref={canvas} className={s.tint} style={zoomStyle(zoom)} aria-hidden="true" />
      )}
      <BrushOverlay
        {...place}
        brush={backdrop}
        label="배경을 정리할 사진"
        onStroke={(points, radius) => {
          backdrop.setBefore(false)
          backdrop.add({ tool, points, radius: roundRatio(radius) })
        }}
      />
    </>
  )
}
