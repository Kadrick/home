import { useRef, useState, type DragEvent, type ReactNode } from 'react'
import { CameraIcon, PhotoIcon, PlusIcon, UploadIcon } from './Icon'
import { useT } from '../i18n'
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

export function DropScreen({ onFiles, lead }: DropScreenProps) {
  const t = useT()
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
      <p className={`${s.lead} ${s.pointerOnly}`}>
        {over ? t('library.dropHint') : (lead ?? t('drop.lead'))}
      </p>
      <p className={`${s.lead} ${s.touchOnly}`}>{t('drop.touchLead')}</p>
      <p className={s.hint}>{t('drop.hint')}</p>
      <div className={s.buttons}>
        <Picker onFiles={onFiles} className={`btn btn-primary ${s.pointerOnly}`}>
          <PlusIcon />
          {t('drop.pickFiles')}
        </Picker>
        <Picker
          onFiles={onFiles}
          accept="image/*,video/*"
          className={`btn btn-primary ${s.touchOnly}`}
        >
          <PhotoIcon />
          {t('drop.pickMedia')}
        </Picker>
        <Picker
          onFiles={onFiles}
          accept="image/*,video/*"
          capture="environment"
          className={`btn ${s.touchOnly}`}
        >
          <CameraIcon />
          {t('drop.camera')}
        </Picker>
      </div>
      <p className={`${s.more} ${s.touchOnly}`}>
        {t('drop.otherFiles')}{' '}
        <Picker onFiles={onFiles} className={s.link}>
          {t('drop.fromFiles')}
        </Picker>
      </p>
    </div>
  )
}
