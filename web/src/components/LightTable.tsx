import { useRef, useState, type DragEvent } from 'react'
import { UploadIcon } from './Icon'
import s from './LightTable.module.css'

interface LightTableProps {
  onFiles: (files: File[]) => void
}

function hasFiles(e: DragEvent) {
  return Array.from(e.dataTransfer.types).includes('Files')
}

export function LightTable({ onFiles }: LightTableProps) {
  const inputRef = useRef<HTMLInputElement>(null)
  const depth = useRef(0)
  const [over, setOver] = useState(false)

  const onDragEnter = (e: DragEvent) => {
    if (!hasFiles(e)) return
    e.preventDefault()
    depth.current += 1
    setOver(true)
  }
  const onDragOver = (e: DragEvent) => {
    if (!hasFiles(e)) return
    e.preventDefault()
    e.dataTransfer.dropEffect = 'copy'
  }
  const onDragLeave = () => {
    depth.current = Math.max(0, depth.current - 1)
    if (depth.current === 0) setOver(false)
  }
  const onDrop = (e: DragEvent) => {
    e.preventDefault()
    depth.current = 0
    setOver(false)
    const files = Array.from(e.dataTransfer.files)
    if (files.length) onFiles(files)
  }

  return (
    <div
      className={`${s.table} ${over ? s.active : ''}`}
      onDragEnter={onDragEnter}
      onDragOver={onDragOver}
      onDragLeave={onDragLeave}
      onDrop={onDrop}
    >
      <p className={s.pencil} aria-hidden="true">
        {over ? '놓으면 올라가요' : '여기에 올려두세요'}
      </p>
      <p className={s.hint}>영상, 사진, 오디오 파일을 이곳에 끌어다 놓거나 직접 고르세요.</p>
      <button type="button" className="btn btn-primary" onClick={() => inputRef.current?.click()}>
        <UploadIcon />
        파일 고르기
      </button>
      <p className={s.small}>여러 파일을 한 번에 올릴 수 있어요.</p>
      <input
        ref={inputRef}
        className="visually-hidden"
        type="file"
        multiple
        tabIndex={-1}
        aria-hidden="true"
        onChange={(e) => {
          const files = Array.from(e.target.files ?? [])
          if (files.length) onFiles(files)
          e.target.value = ''
        }}
      />
    </div>
  )
}
