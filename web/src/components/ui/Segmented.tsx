import { SegmentGroup } from '@ark-ui/react/segment-group'
import type { ReactNode } from 'react'
import s from './ui.module.css'

export interface SegmentOption<T extends string> {
  value: T
  /** 읽기 도구와 말풍선에 쓰는 이름 */
  label: string
  /** 보이는 내용. 없으면 label 을 그대로 보여 줍니다. 아이콘만 두면 label 은 읽기 도구에만 갑니다. */
  content?: ReactNode
}

/**
 * 여러 개 중 하나를 고르는 버튼 묶음 (Ark UI SegmentGroup).
 * 고른 칸 뒤의 면(indicator)이 미끄러지듯 따라갑니다. 화살표 키로도 옮길 수 있습니다.
 */
export function Segmented<T extends string>({
  label,
  value,
  options,
  onChange,
  size = 'md',
  className,
}: {
  label: string
  value: T | null
  options: SegmentOption<T>[]
  onChange: (value: T) => void
  size?: 'sm' | 'md'
  className?: string
}) {
  return (
    <SegmentGroup.Root
      className={`${s.segmented} ${className ?? ''}`}
      data-size={size}
      orientation="horizontal"
      value={value}
      onValueChange={(d) => {
        if (d.value) onChange(d.value as T)
      }}
    >
      <SegmentGroup.Label className="visually-hidden">{label}</SegmentGroup.Label>
      <SegmentGroup.Indicator className={s.segIndicator} />
      {options.map((o) => (
        <SegmentGroup.Item
          key={o.value}
          value={o.value}
          className={s.segItem}
          title={o.content ? o.label : undefined}
        >
          <SegmentGroup.ItemText className={s.segText}>
            {o.content ? (
              <>
                <span aria-hidden="true" className={s.segContent}>
                  {o.content}
                </span>
                <span className="visually-hidden">{o.label}</span>
              </>
            ) : (
              o.label
            )}
          </SegmentGroup.ItemText>
          <SegmentGroup.ItemControl />
          <SegmentGroup.ItemHiddenInput />
        </SegmentGroup.Item>
      ))}
    </SegmentGroup.Root>
  )
}
