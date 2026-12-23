import { useRef, useState } from 'react'
import type { EditAdjust, EditGrade } from '../../api/types'
import { cleanGrade, EXPOSURE_STOPS, type GradeSlider, type Histogram } from '../../lib/edit/grade'
import { Segmented, type SegmentOption } from '../ui/Segmented'
import { AdjustSlider } from './AdjustSlider'
import { ColorMixer } from './ColorMixer'
import { HistogramView } from './HistogramView'
import { ToneCurve } from './ToneCurve'
import s from './edit.module.css'

type Section = 'basic' | 'curve' | 'mixer' | 'detail'

const SECTIONS: SegmentOption<Section>[] = [
  { value: 'basic', label: '기본' },
  { value: 'curve', label: '곡선' },
  { value: 'mixer', label: '색상별' },
  { value: 'detail', label: '디테일' },
]

type Item =
  | {
      from: 'adjust'
      key: keyof EditAdjust
      label: string
      words: [string, string]
      track?: string
    }
  | { from: 'grade'; key: GradeSlider; label: string; min?: number; track?: string }

const LIGHT: Item[] = [
  { from: 'grade', key: 'exposure', label: '노출' },
  { from: 'adjust', key: 'brightness', label: '밝기', words: ['어둡게', '밝게'] },
  { from: 'adjust', key: 'contrast', label: '대비', words: ['부드럽게', '선명하게'] },
  { from: 'grade', key: 'highlights', label: '하이라이트' },
  { from: 'grade', key: 'shadows', label: '그림자' },
  { from: 'grade', key: 'whites', label: '흰색' },
  { from: 'grade', key: 'blacks', label: '검은색' },
]
const COLOR: Item[] = [
  {
    from: 'adjust',
    key: 'warmth',
    label: '색온도',
    words: ['차갑게', '따뜻하게'],
    track: 'linear-gradient(to right, #4a86d8, #8a8a8a, #e0a03c)',
  },
  {
    from: 'grade',
    key: 'tint',
    label: '틴트',
    track: 'linear-gradient(to right, #4aa85a, #8a8a8a, #c65ab8)',
  },
  { from: 'grade', key: 'vibrance', label: '생동감' },
  { from: 'adjust', key: 'saturation', label: '채도', words: ['흐리게', '진하게'] },
]
const DETAIL: Item[] = [
  { from: 'grade', key: 'texture', label: '텍스처' },
  { from: 'grade', key: 'clarity', label: '명료도' },
  { from: 'grade', key: 'sharpness', label: '선명도', min: 0 },
  { from: 'grade', key: 'vignette', label: '비네트' },
]

/** 한 번에 넣는 시작 값. 넣은 뒤 슬라이더로 더 다듬습니다. */
const LOOKS: Array<{ label: string; grade: EditGrade }> = [
  {
    label: '피부 밝게',
    grade: {
      exposure: 0.12,
      highlights: -0.2,
      shadows: 0.2,
      whites: 0.15,
      texture: -0.1,
      clarity: -0.1,
      mixer: {
        red: { saturation: -0.1, luminance: 0.05 },
        orange: { saturation: -0.1, luminance: 0.15 },
        yellow: { saturation: -0.1 },
      },
    },
  },
  {
    label: '역광 살리기',
    grade: { exposure: 0.1, highlights: -0.6, shadows: 0.6, blacks: -0.1, vibrance: 0.15 },
  },
  {
    label: '필름 느낌',
    grade: {
      highlights: -0.25,
      vibrance: -0.15,
      vignette: -0.15,
      curves: {
        rgb: [
          { x: 0, y: 0.06 },
          { x: 0.25, y: 0.24 },
          { x: 0.75, y: 0.79 },
          { x: 1, y: 0.97 },
        ],
      },
      mixer: { green: { hue: -0.3, saturation: -0.25 }, blue: { hue: -0.3, saturation: -0.15 } },
    },
  },
]

const same = (a: EditGrade, b: EditGrade) =>
  JSON.stringify(cleanGrade(a)) === JSON.stringify(cleanGrade(b))

const ev = (v: number) => {
  const stops = (v / 100) * EXPOSURE_STOPS
  return `${stops > 0 ? '+' : ''}${stops.toFixed(2)}`
}

/** 색 탭의 보정 도구: 히스토그램, 룩, 기본·곡선·색상별·디테일 */
export function ColorTools({
  adjust,
  onAdjust,
  grade,
  onGrade,
  histogram,
  disabled,
}: {
  adjust: EditAdjust
  onAdjust: (key: keyof EditAdjust, value: number) => void
  grade: EditGrade
  onGrade: (grade: EditGrade) => void
  histogram: Histogram | null
  disabled?: boolean
}) {
  const [section, setSection] = useState<Section>('basic')
  // 룩을 누르기 전의 값. 룩을 끄면 직접 맞춘 값으로 돌아갑니다.
  const beforeLook = useRef<EditGrade>({})

  const toggleLook = (look: EditGrade) => {
    if (same(grade, look)) {
      onGrade(beforeLook.current)
      return
    }
    if (!LOOKS.some((l) => same(grade, l.grade))) beforeLook.current = grade
    onGrade(look)
  }

  const slider = (item: Item) => {
    if (item.from === 'adjust') {
      const v = Math.round(adjust[item.key] * 100)
      const words = v === 0 ? '그대로' : `${Math.abs(v)} ${item.words[v > 0 ? 1 : 0]}`
      return (
        <AdjustSlider
          key={item.key}
          label={item.label}
          value={v}
          valueText={`${item.label} ${words}`}
          track={item.track}
          disabled={disabled}
          onChange={(next) => onAdjust(item.key, next / 100)}
        />
      )
    }
    return (
      <AdjustSlider
        key={item.key}
        label={item.label}
        value={Math.round((grade[item.key] ?? 0) * 100)}
        min={item.min}
        format={item.key === 'exposure' ? ev : undefined}
        track={item.track}
        disabled={disabled}
        onChange={(next) => onGrade({ ...grade, [item.key]: next / 100 })}
      />
    )
  }

  return (
    <div className={s.tools}>
      <HistogramView data={histogram} />
      <div className={s.chips} role="group" aria-label="빠른 보정">
        {LOOKS.map((look) => (
          <button
            key={look.label}
            type="button"
            className={s.chip}
            aria-pressed={same(grade, look.grade)}
            disabled={disabled}
            onClick={() => toggleLook(look.grade)}
          >
            {look.label}
          </button>
        ))}
      </div>
      <Segmented
        label="보정 종류"
        size="sm"
        className={s.fill}
        value={section}
        options={SECTIONS}
        onChange={setSection}
      />
      {section === 'basic' && (
        <>
          <div className={s.sliders} role="group" aria-label="빛">
            {LIGHT.map(slider)}
          </div>
          <div className={s.sliders} role="group" aria-label="색">
            {COLOR.map(slider)}
          </div>
        </>
      )}
      {section === 'curve' && (
        <ToneCurve
          curves={grade.curves}
          onChange={(curves) => onGrade({ ...grade, curves })}
          histogram={histogram}
          disabled={disabled}
        />
      )}
      {section === 'mixer' && (
        <ColorMixer
          mixer={grade.mixer}
          onChange={(mixer) => onGrade({ ...grade, mixer })}
          disabled={disabled}
        />
      )}
      {section === 'detail' && (
        <>
          <div className={s.sliders} role="group" aria-label="디테일">
            {DETAIL.map(slider)}
          </div>
          <p className={s.note}>
            텍스처를 내리면 눈과 머리카락은 두고 피부결만 부드러워져요. 비네트를 내리면 가장자리가
            어두워져요.
          </p>
        </>
      )}
    </div>
  )
}
