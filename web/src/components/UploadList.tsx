import { useState } from 'react'
import { Link } from 'react-router'
import { formatBytes, typeFromMime } from '../lib/format'
import { useUploadQueue } from '../upload-queue/context'
import type { UploadItem } from '../upload-queue/queue'
import { TypeIcon } from './Icon'
import { translate, useT } from '../i18n'
import s from './UploadList.module.css'

function percent(item: UploadItem) {
  if (item.status === 'done') return 100
  if (!item.size) return 0
  return Math.min(100, Math.round((item.loaded / item.size) * 100))
}

function statusText(item: UploadItem) {
  switch (item.status) {
    case 'queued':
      return translate('upload.queued')
    case 'uploading':
      return translate('upload.uploading', { pct: percent(item) })
    case 'done':
      return translate('upload.done')
    case 'canceled':
      return translate('upload.canceled')
    case 'failed':
      return null
  }
}

function LocalPreview({ item }: { item: UploadItem }) {
  const [failed, setFailed] = useState(false)
  if (item.previewUrl && !failed && item.file.type.startsWith('image/')) {
    return <img src={item.previewUrl} alt="" onError={() => setFailed(true)} />
  }
  if (item.previewUrl && !failed && item.file.type.startsWith('video/')) {
    return (
      <video
        src={`${item.previewUrl}#t=1`}
        muted
        playsInline
        preload="metadata"
        onError={() => setFailed(true)}
      />
    )
  }
  return (
    <span className={s.previewIcon}>
      <TypeIcon type={typeFromMime(item.file.type)} size={20} />
    </span>
  )
}

export function UploadList({ items }: { items: UploadItem[] }) {
  const t = useT()
  const queue = useUploadQueue()

  return (
    <ul className={s.list}>
      {items.map((item) => {
        const pct = percent(item)
        return (
          <li key={item.key} className={s.row} data-status={item.status}>
            <div className={s.preview} aria-hidden="true">
              <LocalPreview item={item} />
            </div>
            <div>
              <div className={s.name} title={item.name}>
                {item.name}
              </div>
              <div className={s.sub}>
                {formatBytes(item.size)}
                {', '}
                {item.status === 'failed' ? (
                  <strong>{item.error ?? t('upload.failed')}</strong>
                ) : (
                  statusText(item)
                )}
              </div>
            </div>
            <div className={s.actions}>
              {(item.status === 'queued' || item.status === 'uploading') && (
                <button
                  type="button"
                  className="btn btn-quiet btn-small"
                  onClick={() => queue.cancel(item.key)}
                >
                  {t('common.cancel')}
                </button>
              )}
              {(item.status === 'failed' || item.status === 'canceled') && (
                <button
                  type="button"
                  className="btn btn-small"
                  onClick={() => queue.retry(item.key)}
                >
                  {t('upload.retry')}
                </button>
              )}
              {item.status === 'done' && item.media && (
                <Link className="btn btn-small" to={`/media/${encodeURIComponent(item.media.id)}`}>
                  {t('common.view')}
                </Link>
              )}
            </div>
            <div
              className={s.track}
              role="progressbar"
              aria-label={t('upload.progress', { name: item.name })}
              aria-valuemin={0}
              aria-valuemax={100}
              aria-valuenow={pct}
            >
              <div className={s.fill} style={{ width: `${pct}%` }} />
            </div>
          </li>
        )
      })}
    </ul>
  )
}
