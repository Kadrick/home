import { useState } from 'react'
import type { EditGrade, MixerColor, MixerShift } from '../../api/types'
import { MIXER_COLORS } from '../../lib/edit/grade'
import { AdjustSlider } from './AdjustSlider'
import s from './edit.module.css'

const NAMES: Record<MixerColor, string> = {
  red: '빨강',
  orange: '주황',
  yellow: '노랑',
  green: '초록',
  aqua: '청록',
  blue: '파랑',
  purple: '보라',
  magenta: '자홍',
}

const hsl = (h: number, sat = 75, l = 55) => `hsl(${(h + 360) % 360} ${sat}% ${l}%)`

/** 색상별 조정: 색 하나를 고르고 색상·채도·밝기를 바꿉니다. */
export function ColorMixer({
  mixer,
  onChange,
  disabled,
}: {
  mixer: EditGrade['mixer']
  onChange: (mixer: EditGrade['mixer']) => void
  disabled?: boolean
}) {
  // 인물 사진에서 가장 자주 만지는 피부색(주황)으로 시작합니다.
  const [color, setColor] = useState<MixerColor>('orange')
  const shift = mixer?.[color] ?? {}
  const { hue } = MIXER_COLORS.find((c) => c.name === color)!
  const set = (key: keyof MixerShift, value: number) =>
    onChange({ ...mixer, [color]: { ...shift, [key]: value / 100 } })
  const slider = (key: keyof MixerShift, label: string, track: string) => (
    <AdjustSlider
      label={label}
      value={Math.round((shift[key] ?? 0) * 100)}
      onChange={(v) => set(key, v)}
      track={`linear-gradient(to right, ${track})`}
      disabled={disabled}
    />
  )
  const changed = (name: MixerColor) => Object.values(mixer?.[name] ?? {}).some((v) => v !== 0)

  return (
    <div className={s.mixer}>
      <div className={s.swatches} role="radiogroup" aria-label="조정할 색">
        {MIXER_COLORS.map((c) => (
          <button
            key={c.name}
            type="button"
            role="radio"
            aria-checked={c.name === color}
            aria-label={`${NAMES[c.name]}${changed(c.name) ? ' (바꿈)' : ''}`}
            title={NAMES[c.name]}
            className={s.swatch}
            data-changed={changed(c.name) || undefined}
            style={{ background: hsl(c.hue) }}
            disabled={disabled}
            onClick={() => setColor(c.name)}
          />
        ))}
      </div>
      <p className={s.mixerName}>{NAMES[color]}</p>
      {slider('hue', '색상', `${hsl(hue - 30)}, ${hsl(hue)}, ${hsl(hue + 30)}`)}
      {slider('saturation', '채도', `${hsl(hue, 0)}, ${hsl(hue, 90)}`)}
      {slider('luminance', '밝기', `${hsl(hue, 60, 18)}, ${hsl(hue, 75, 55)}, ${hsl(hue, 80, 88)}`)}
      <p className={s.note}>
        {color === 'orange' || color === 'red'
          ? '피부색은 대부분 주황에, 붉은 기와 입술은 빨강에 들어 있어요.'
          : '사진에서 이 색인 부분만 바뀌고 다른 색은 그대로예요.'}
      </p>
    </div>
  )
}
