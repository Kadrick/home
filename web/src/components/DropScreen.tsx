import { useRef, useState, type DragEvent, type ReactNode } from 'react'
import { CameraIcon, PhotoIcon, PlusIcon, UploadIcon } from './Icon'
import s from './DropScreen.module.css'

interface DropScreenProps {
  onFiles: (files: File[]) => void
  lead?: string
}

interface PickerProps {
  onFiles: (files: File[]) => void
  className: string
  accept?: string
  capture?: 'environment'
  children: ReactNode
}

/** 숨긴 file input 을 여는 버튼. */
function Picker({ onFiles, className, accept, capture, children }: PickerProps) {
  const inputRef = useRef<HTMLInputElement>(null)
  return (
    <>
      <button type="button" className={className} onClick={() => inputRef.current?.click()}>
        {children}
      </button>
      <input
        ref={inputRef}
        className="visually-hidden"
        type="file"
        multiple={!capture}
        accept={accept}
        capture={capture}
        tabIndex={-1}
        aria-hidden="true"
        onChange={(e) => {
          const files = Array.from(e.target.files ?? [])
          if (files.length) onFiles(files)
          e.target.value = ''
        }}
      />
    </>
  )
}

function hasFiles(e: DragEvent) {
  return Array.from(e.dataTransfer.types).includes('Files')
}

export function DropScreen({ onFiles, lead = '파일을 여기로 끌어다 놓으세요' }: DropScreenProps) {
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
      {/* 마우스가 있는 화면은 끌어다 놓기, 휴대폰은 사진 고르기를 앞세웁니다. (CSS 로 전환) */}
      <p className={`${s.lead} ${s.pointerOnly}`}>{over ? '놓으면 바로 올라가요' : lead}</p>
      <p className={`${s.lead} ${s.touchOnly}`}>사진이나 영상을 골라 올리세요</p>
      <p className={s.hint}>영상, 사진, 오디오를 여러 개 한 번에 올릴 수 있어요.</p>
      <div className={s.buttons}>
        <Picker onFiles={onFiles} className={`btn btn-primary ${s.pointerOnly}`}>
          <PlusIcon />
          파일 고르기
        </Picker>
        <Picker
          onFiles={onFiles}
          accept="image/*,video/*"
          className={`btn btn-primary ${s.touchOnly}`}
        >
          <PhotoIcon />
          사진·영상 고르기
        </Picker>
        <Picker
          onFiles={onFiles}
          accept="image/*,video/*"
          capture="environment"
          className={`btn ${s.touchOnly}`}
        >
          <CameraIcon />
          카메라로 찍기
        </Picker>
      </div>
      <p className={`${s.more} ${s.touchOnly}`}>
        다른 파일은{' '}
        <Picker onFiles={onFiles} className={s.link}>
          파일 앱에서 고르기
        </Picker>
      </p>
    </div>
  )
}
