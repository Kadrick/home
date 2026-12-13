import { useState } from 'react'
import { Link } from 'react-router'
import { formatBytes, typeFromMime } from '../lib/format'
import { useUploadQueue } from '../upload-queue/context'
import type { UploadItem } from '../upload-queue/queue'
import { TypeIcon } from './Icon'
import s from './UploadList.module.css'

function percent(item: UploadItem) {
  if (item.status === 'done') return 100
  if (!item.size) return 0
  return Math.min(100, Math.round((item.loaded / item.size) * 100))
}

function statusText(item: UploadItem) {
  switch (item.status) {
    case 'queued':
      return '기다리는 중'
    case 'uploading':
      return `${percent(item)}% 올리는 중`
    case 'done':
      return '올렸어요'
    case 'canceled':
      return '취소했어요'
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
                  <strong>{item.error ?? '올리지 못했어요.'}</strong>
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
                  취소
                </button>
              )}
              {(item.status === 'failed' || item.status === 'canceled') && (
                <button
                  type="button"
                  className="btn btn-small"
                  onClick={() => queue.retry(item.key)}
                >
                  다시 올리기
                </button>
              )}
              {item.status === 'done' && item.media && (
                <Link className="btn btn-small" to={`/media/${encodeURIComponent(item.media.id)}`}>
                  보기
                </Link>
              )}
            </div>
            <div
              className={s.track}
              role="progressbar"
              aria-label={`${item.name} 진행률`}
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
