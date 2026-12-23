import { useEffect, useRef, useState } from 'react'
import { useSearchParams } from 'react-router'
import { AnswersResult } from '../components/AnswersResult'
import { DropScreen } from '../components/DropScreen'
import { parseShareParam, takeSharedFiles } from '../pwa/sharedFiles'
import { UploadList } from '../components/UploadList'
import { JsonFileButton } from '../components/JsonFileButton'
import { toaster } from '../components/ui/toaster'
import { parseAnswers } from '../lib/edit/answers'
import { useAnswersUploadContext } from '../lib/useImportAnswers'
import { useUploadQueue, useUploads } from '../upload-queue/context'
import { isActive } from '../upload-queue/queue'
import { translate, useT } from '../i18n'
import { PageToolbar } from '../components/PageToolbar'
import c from '../components/UpdateCard.module.css'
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

  const { importing, waiting, add: addAnswers } = useAnswersUploadContext()

  // 사진과 함께 놓은 보정값 파일은 따로 가려냅니다. 다른 JSON 파일은 그냥 올립니다.
  const addFiles = (files: File[]) => {
    const isJson = (f: File) => /\.json$/i.test(f.name)
    const rest = files.filter((f) => !isJson(f))
    if (rest.length) queue.add(rest)
    for (const f of files.filter(isJson)) {
      void f.text().then(
        (text) => {
          const found = parseAnswers(text)
          if (found) addAnswers(found)
          else queue.add([f])
        },
        () => queue.add([f]),
      )
    }
  }
  const shareNote = useSharedFiles(addFiles)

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

      <DropScreen onFiles={addFiles} />

      <section className={c.card} aria-labelledby="answers-title">
        <div className={c.head}>
          <div>
            <h2 id="answers-title" className={c.title}>
              {t('answers.title')}
            </h2>
            <p className={c.note} role="status">
              {t(waiting ? 'answers.waiting' : 'answers.lede')}
            </p>
          </div>
          <JsonFileButton
            label={t('adjust.importLabel')}
            disabled={importing.isPending || waiting}
            onText={(text) => {
              const found = parseAnswers(text)
              if (found) addAnswers(found)
              else toaster.create({ type: 'error', title: t('adjust.badFile') })
            }}
          >
            {t(importing.isPending ? 'adjust.importing' : 'answers.pick')}
          </JsonFileButton>
        </div>
        <AnswersResult importing={importing} />
      </section>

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
