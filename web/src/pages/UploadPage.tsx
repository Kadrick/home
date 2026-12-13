import { useEffect, useRef, useState } from 'react'
import { useSearchParams } from 'react-router'
import { DropScreen } from '../components/DropScreen'
import { parseShareParam, takeSharedFiles } from '../pwa/sharedFiles'
import { UploadList } from '../components/UploadList'
import { useUploadQueue, useUploads } from '../upload-queue/context'
import p from './Page.module.css'

/**
 * 휴대폰의 공유 메뉴로 들어온 경우(/upload?shared=N) 받아 둔 파일을 대기열에 넣고,
 * 주소에서 shared 를 지워 새로고침해도 두 번 올라가지 않게 합니다. 안내 문구를 돌려줍니다.
 */
function useSharedFiles(onFiles: (files: File[]) => void): string | null {
  const [params, setParams] = useSearchParams()
  const share = parseShareParam(params.get('shared'))
  const handled = useRef(false)
  const [note, setNote] = useState<string | null>(null)

  useEffect(() => {
    if (!share || handled.current) return
    handled.current = true
    const done = (text: string) => {
      setNote(text)
      setParams(
        (prev) => {
          const next = new URLSearchParams(prev)
          next.delete('shared')
          return next
        },
        { replace: true },
      )
    }
    if (share.kind === 'failed') {
      done('공유한 파일을 받지 못했어요. 아래에서 다시 골라 주세요.')
      return
    }
    takeSharedFiles()
      .then((files) => {
        if (files.length) onFiles(files)
        done(
          files.length
            ? `공유한 파일 ${files.length}개를 올리고 있어요.`
            : '공유한 파일을 찾지 못했어요. 아래에서 다시 골라 주세요.',
        )
      })
      .catch(() => done('공유한 파일을 받지 못했어요. 아래에서 다시 골라 주세요.'))
  })

  return note
}

export function UploadPage() {
  const queue = useUploadQueue()
  const uploads = useUploads()
  const finished = uploads.filter((u) => u.status !== 'queued' && u.status !== 'uploading').length
  const active = uploads.length - finished
  const shareNote = useSharedFiles((files) => queue.add(files))

  return (
    <div className={`${p.page} ${p.narrow}`}>
      <title>올리기 - home</title>
      <div className={p.head}>
        <h1 className={p.title}>올리기</h1>
        <p className={p.lede}>올린 파일은 원본 그대로 집 서버에 보관돼요.</p>
      </div>

      {shareNote && (
        <p className={p.notice} role="status" style={{ marginBottom: '1.25rem' }}>
          {shareNote}
        </p>
      )}

      <DropScreen onFiles={(files) => queue.add(files)} />

      {uploads.length > 0 && (
        <section className={p.section} aria-labelledby="upload-list-title">
          <div className={p.sectionHead}>
            <h2 id="upload-list-title" className={p.sectionTitle}>
              올리는 파일
            </h2>
            {finished > 0 && (
              <button
                type="button"
                className="btn btn-quiet btn-small"
                onClick={() => queue.clearFinished()}
              >
                끝난 항목 지우기
              </button>
            )}
          </div>
          {active > 0 && (
            <p className={p.lede} style={{ marginTop: 0, marginBottom: '0.75rem' }}>
              다른 화면으로 가도 계속 올라가요. 이 창을 닫으면 멈춰요.
            </p>
          )}
          <UploadList items={uploads} />
        </section>
      )}
    </div>
  )
}
