import type { MouseEvent, ReactNode } from 'react'
import { CheckIcon } from './Icon'
import s from './SelectCheck.module.css'

/** 고르는 동안 항목이 받는 것. 없으면 평소처럼 상세 화면으로 가는 링크입니다. */
export interface SelectProps {
  checked: boolean
  onToggle: (range: boolean) => void
}

/** 고르는 동안 링크 대신 쓰는, 칸 전체가 눌리는 체크 상자. */
export function SelectButton({
  select,
  label,
  className,
  title,
  children,
}: {
  select: SelectProps
  label: string
  className: string
  title: string
  children: ReactNode
}) {
  return (
    <button
      type="button"
      role="checkbox"
      aria-checked={select.checked}
      aria-label={label}
      title={title}
      className={`${s.button} ${className}`}
      onClick={(e: MouseEvent) => select.onToggle(e.shiftKey)}
    >
      {children}
    </button>
  )
}

/** 썸네일 왼쪽 위의 동그란 표시와, 고른 항목의 테두리 */
export function SelectMark({ checked }: { checked: boolean }) {
  return (
    <span className={s.mark} data-checked={checked || undefined} aria-hidden="true">
      <span className={s.dot}>{checked && <CheckIcon size={14} />}</span>
    </span>
  )
}
