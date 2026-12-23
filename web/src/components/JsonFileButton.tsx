import { useRef, type ReactNode } from 'react'

interface Props {
  /** 고른 파일의 글자 그대로 */
  onText: (text: string) => void
  label: string
  disabled?: boolean
  children: ReactNode
}

/** JSON 파일 하나를 골라 내용을 읽는 버튼. label 은 숨긴 파일 칸의 이름입니다. */
export function JsonFileButton({ onText, label, disabled, children }: Props) {
  const input = useRef<HTMLInputElement>(null)
  return (
    <>
      <button
        type="button"
        className="btn btn-small"
        disabled={disabled}
        onClick={() => input.current?.click()}
      >
        {children}
      </button>
      <input
        ref={input}
        className="visually-hidden"
        type="file"
        accept=".json,application/json"
        tabIndex={-1}
        aria-hidden="true"
        aria-label={label}
        onChange={(e) => {
          const file = e.target.files?.[0]
          e.target.value = ''
          if (file) void file.text().then(onText, () => onText(''))
        }}
      />
    </>
  )
}
