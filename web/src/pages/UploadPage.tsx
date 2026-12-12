import { LightTable } from '../components/LightTable'
import { UploadList } from '../components/UploadList'
import { useUploadQueue, useUploads } from '../uploads/UploadContext'
import p from './Page.module.css'

export function UploadPage() {
  const queue = useUploadQueue()
  const uploads = useUploads()
  const finished = uploads.filter((u) => u.status !== 'queued' && u.status !== 'uploading').length
  const active = uploads.length - finished

  return (
    <div className={p.page}>
      <title>올리기 - 홈 미디어</title>
      <div className={p.head}>
        <div>
          <h1 className={p.title}>올리기</h1>
          <p className={p.lede}>올린 파일은 원본 그대로 집 서버에 보관돼요.</p>
        </div>
      </div>

      <LightTable onFiles={(files) => queue.add(files)} />

      {uploads.length > 0 && (
        <section className={p.section} aria-labelledby="upload-list-title">
          <div className={p.sectionHead}>
            <h2 id="upload-list-title" className={p.sectionTitle}>
              올리는 파일
            </h2>
            {finished > 0 && (
              <button
                type="button"
                className="btn btn-link btn-small"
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
