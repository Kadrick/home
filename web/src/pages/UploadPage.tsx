import { useEffect, useRef, useState } from 'react'
import { useSearchParams } from 'react-router'
import { DropScreen } from '../components/DropScreen'
import { parseShareParam, takeSharedFiles } from '../pwa/sharedFiles'
import { UploadList } from '../components/UploadList'
import { useUploadQueue, useUploads } from '../upload-queue/context'
import { isActive } from '../upload-queue/queue'
import { translate, useT } from '../i18n'
import { PageToolbar } from '../components/PageToolbar'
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
      done(translate('upload.shareFailed'))
      return
    }
    takeSharedFiles()
      .then((files) => {
        if (files.length) onFiles(files)
        done(
          files.length
            ? translate('upload.shareCount', { n: files.length })
            : translate('upload.shareNone'),
        )
      })
      .catch(() => done(translate('upload.shareFailed')))
  })

  return note
}

export function UploadPage() {
  const t = useT()
  const queue = useUploadQueue()
  const uploads = useUploads()
  const finished = uploads.filter((u) => !isActive(u)).length
  const active = uploads.length - finished
  const shareNote = useSharedFiles((files) => queue.add(files))

  return (
    <div className={`${p.page} ${p.narrow}`}>
      <title>{`${t('upload.title')} - home`}</title>
      <PageToolbar
        start={
          <div>
            <h1 className={p.title}>{t('upload.title')}</h1>
            <p className={p.subtitle}>{t('upload.lede')}</p>
          </div>
        }
      />
      <div style={{ height: '0.75rem' }} />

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
              {t('upload.listTitle')}
            </h2>
            {finished > 0 && (
              <button
                type="button"
                className="btn btn-quiet btn-small"
                onClick={() => queue.clearFinished()}
              >
                {t('upload.clearFinished')}
              </button>
            )}
          </div>
          {active > 0 && (
            <p className={p.lede} style={{ marginTop: 0, marginBottom: '0.75rem' }}>
              {t('upload.keepGoing')}
            </p>
          )}
          <UploadList items={uploads} />
        </section>
      )}
    </div>
  )
}
