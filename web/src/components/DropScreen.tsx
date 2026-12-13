import { useRef, useState, type DragEvent } from 'react'
import { PlusIcon, UploadIcon } from './Icon'
import s from './DropScreen.module.css'

interface DropScreenProps {
  onFiles: (files: File[]) => void
  lead?: string
}

function hasFiles(e: DragEvent) {
  return Array.from(e.dataTransfer.types).includes('Files')
}

export function DropScreen({ onFiles, lead = '파일을 여기로 끌어다 놓으세요' }: DropScreenProps) {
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
      className={`${s.screen} ${over ? s.over : ''}`}
      onDragEnter={onDragEnter}
      onDragOver={onDragOver}
      onDragLeave={onDragLeave}
      onDrop={onDrop}
    >
      <UploadIcon className={s.icon} size={40} />
      <p className={s.lead}>{over ? '놓으면 바로 올라가요' : lead}</p>
      <p className={s.hint}>영상, 사진, 오디오를 여러 개 한 번에 올릴 수 있어요.</p>
      <button
        type="button"
        className={`btn btn-primary ${s.button}`}
        onClick={() => inputRef.current?.click()}
      >
        <PlusIcon />
        파일 고르기
      </button>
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
