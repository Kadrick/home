import { useMutation } from '@tanstack/react-query'
import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { api } from '../../api'
import type { EditBackground } from '../../api/types'
import { BackdropPreview } from './backdropPreview'
import {
  emptyMask,
  maskParts,
  type BackgroundValues,
  type Mask,
  type MaskStroke,
  type MaskTool,
} from './background'
import { encodeMask, maskSize, readSubject } from './maskImage'
import { MaskLayer } from './maskLayer'
import type { Loaded, LoadedCanvas } from './render'
import { useBrush, type BrushSetting } from './useBrush'
import { FIT } from './zoom'

/** 인물을 처음 찾았을 때의 값. 배경이 누그러지되 합성한 것처럼 보이지는 않는 정도입니다. */
export const DEFAULT_BACKGROUND: BackgroundValues = { blur: 0.5, mute: 0.5, brightness: 0 }

export const DEFAULT_MASK_BRUSH: Record<MaskTool, BrushSetting> = {
  subject: { size: 60, strength: 100 },
  background: { size: 60, strength: 100 },
  erase: { size: 78, strength: 100 },
}

/** 배경 탭의 상태: 인물 마스크(찾은 것 + 브러시), 배경 값, 확대 */
export function useBackdrop(mediaId: string, img: Loaded | null) {
  const brush = useBrush<MaskTool, MaskStroke>('subject', DEFAULT_MASK_BRUSH)
  const { strokes, clear, setHand, setZoom } = brush
  const [found, setFound] = useState<Mask | null>(null)
  const [values, setValues] = useState(DEFAULT_BACKGROUND)
  const [before, setBefore] = useState(false)
  const [showMask, setShowMask] = useState(false)

  const find = useMutation({
    mutationFn: async () => {
      const { w, h } = maskSize(img!.naturalWidth, img!.naturalHeight)
      return readSubject(await api.subjectMask(mediaId), w, h)
    },
    onSuccess: (mask) => {
      setFound(mask)
      setBefore(false)
    },
  })

  // 획이 하나도 없고 인물도 찾지 않았으면 마스크를 만들지 않습니다.
  const used = found !== null || strokes.length > 0
  const layer = useMemo(() => {
    if (!img || !used) return null
    const { w, h } = maskSize(img.naturalWidth, img.naturalHeight)
    return new MaskLayer(found ?? emptyMask(w, h))
  }, [img, found, used])
  const mask = useMemo(() => layer?.sync(strokes) ?? null, [layer, strokes])
  const parts = useMemo(() => (mask ? maskParts(mask) : { subject: false, erase: false }), [mask])

  // 인물이 없는데 흐리면 사진 전체가 흐려지므로, 인물이 있을 때만 값을 씁니다.
  const effective = useMemo(
    () => (parts.subject ? values : { blur: 0, mute: 0, brightness: 0 }),
    [parts.subject, values],
  )
  const active =
    parts.erase || effective.blur > 0 || effective.mute > 0 || effective.brightness !== 0

  const setValue = useCallback((key: keyof BackgroundValues, value: number) => {
    setValues((v) => ({ ...v, [key]: value }))
    setBefore(false)
  }, [])
  const { reset: resetFind } = find
  const reset = useCallback(() => {
    clear()
    resetFind()
    setFound(null)
    setValues(DEFAULT_BACKGROUND)
    setBefore(false)
    setShowMask(false)
    setHand(false)
    setZoom(FIT)
  }, [clear, resetFind, setHand, setZoom])

  return {
    ...brush,
    find,
    found: found !== null,
    mask,
    hasSubject: parts.subject,
    values,
    effective,
    setValue,
    /** 저장본이 원본과 달라지는지 */
    active,
    before,
    setBefore,
    showMask,
    setShowMask,
    reset,
    /** 저장할 값. 바꾸는 것이 없으면 undefined 입니다 */
    encode: async (): Promise<EditBackground | undefined> =>
      mask && active ? { mask: await encodeMask(mask), ...effective } : undefined,
  }
}

export type Backdrop = ReturnType<typeof useBackdrop>

/** 배경을 정리한 사진. 꺼져 있거나 아직 계산 중이면 null 입니다. size 는 결과의 긴 변입니다. */
export function useBackdropImage(
  image: Loaded | null,
  { mask, active, effective }: Backdrop,
  size: number,
  enabled: boolean,
): LoadedCanvas | null {
  const [result, setResult] = useState<LoadedCanvas | null>(null)
  const preview = useRef<BackdropPreview | null>(null)
  useEffect(
    () => () => {
      preview.current?.close()
      preview.current = null
    },
    [],
  )
  useEffect(() => {
    if (!enabled) return
    if (!image || !mask || !active) {
      preview.current?.stop()
      return
    }
    preview.current ??= new BackdropPreview(setResult)
    preview.current.update(image, size, { mask, values: effective })
  }, [image, mask, active, effective, size, enabled])
  return image && mask && active ? result : null
}
