import type { CSSProperties } from 'react'
import s from './edit.module.css'

/** 이름·막대·값을 한 줄에 둔 보정 슬라이더. 두 번 누르면 0 으로 돌아갑니다. */
export function AdjustSlider({
  label,
  value,
  onChange,
  min = -100,
  format = (v) => (v > 0 ? `+${v}` : String(v)),
  valueText,
  track,
  disabled,
}: {
  label: string
  /** -100~100 정수 */
  value: number
  onChange: (value: number) => void
  min?: number
  format?: (value: number) => string
  valueText?: string
  /** 막대에 깔 색 (CSS 그라데이션) */
  track?: string
  disabled?: boolean
}) {
  return (
    <label className={s.slider}>
      <span>{label}</span>
      <input
        type="range"
        min={min}
        max={100}
        step={1}
        value={value}
        aria-label={label}
        aria-valuetext={valueText ?? `${label} ${value === 0 ? '그대로' : format(value)}`}
        style={track ? ({ '--track': track } as CSSProperties) : undefined}
        disabled={disabled}
        onChange={(e) => onChange(Number(e.target.value))}
        onDoubleClick={() => onChange(0)}
      />
      <output className={s.value} data-changed={value !== 0 || undefined}>
        {format(value)}
      </output>
    </label>
  )
}
