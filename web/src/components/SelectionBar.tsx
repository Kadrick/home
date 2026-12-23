import { useQueryClient } from '@tanstack/react-query'
import { useEffect, useState, type ReactNode } from 'react'
import type { Media } from '../api'
import { useT } from '../i18n'
import { BULK_ACTIONS, runBulk, type BulkAction } from '../lib/bulk'
import type { Selection } from '../lib/useSelection'
import { CloseIcon, GlobeIcon, LockIcon, TrashIcon } from './Icon'
import { ConfirmDialog } from './ui/ConfirmDialog'
import { toaster } from './ui/toaster'
import s from './SelectionBar.module.css'

const ICONS: Record<BulkAction['key'], ReactNode> = {
  publish: <GlobeIcon size={17} />,
  unpublish: <LockIcon size={17} />,
  delete: <TrashIcon size={17} />,
}

/** 고르는 동안 화면 아래에 떠 있는 막대: 고른 개수, 모두 고르기, 한 번에 할 일. */
export function SelectionBar({
  selection,
  items,
  hasMore,
}: {
  selection: Selection
  /** 지금 화면에 불러온 항목 전부 */
  items: Media[]
  /** 아직 불러오지 않은 항목이 더 있는지 */
  hasMore: boolean
}) {
  const t = useT()
  const queryClient = useQueryClient()
  const { selected, stop } = selection
  const [action, setAction] = useState<BulkAction | null>(null)
  const [open, setOpen] = useState(false)
  const [progress, setProgress] = useState<{ done: number; total: number } | null>(null)
  const [failed, setFailed] = useState(0)

  useEffect(() => {
    if (open) return
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') stop()
    }
    window.addEventListener('keydown', onKey)
    return () => window.removeEventListener('keydown', onKey)
  })

  const all = items.length > 0 && selected.length === items.length
  const targets = action ? selected.filter(action.applies) : []
  const skipped = selected.length - targets.length
  const edits = targets.filter((m) => m.sourceId).length

  const run = async () => {
    if (!action || progress) return
    const total = targets.length
    setFailed(0)
    setProgress({ done: 0, total })
    const left = await runBulk(targets, action.run, (done) => setProgress({ done, total }))
    if (total > left.length) {
      toaster.create({ type: 'success', title: t(action.done, { n: total - left.length }) })
    }
    if (left.length > 0) {
      // 실패한 것만 고른 채로 두어서 바로 다시 해 볼 수 있게 합니다.
      selection.keep(left)
      setFailed(left.length)
    } else {
      setOpen(false)
      stop()
    }
    setProgress(null)
    await Promise.all(action.refresh.map((queryKey) => queryClient.invalidateQueries({ queryKey })))
  }

  return (
    <>
      <div className={s.bar} role="region" aria-label={t('bulk.bar')}>
        <button type="button" className={s.close} onClick={stop} aria-label={t('bulk.stop')}>
          <CloseIcon size={18} />
        </button>
        <span className={s.count} aria-live="polite">
          {t('bulk.selected', { n: selected.length })}
        </span>
        <button
          type="button"
          className="btn btn-small btn-quiet"
          onClick={() => selection.set(items, !all)}
        >
          {all ? t('bulk.clear') : t(hasMore ? 'bulk.allLoaded' : 'bulk.all', { n: items.length })}
        </button>
        <div className={s.actions}>
          {BULK_ACTIONS.map((a) => (
            <button
              key={a.key}
              type="button"
              className={`btn btn-small ${a.danger ? 'btn-danger' : ''}`}
              disabled={!selected.some(a.applies)}
              onClick={() => {
                setAction(a)
                setFailed(0)
                setOpen(true)
              }}
            >
              {ICONS[a.key]}
              {t(a.label)}
            </button>
          ))}
        </div>
      </div>
      {action && (
        <ConfirmDialog
          open={open}
          onOpenChange={(next) => !progress && setOpen(next)}
          title={t(action.title, { n: progress?.total ?? targets.length })}
          description={
            <>
              {t(action.text)}
              {action.danger && edits > 0 && ` ${t('bulk.editsNote', { n: edits })}`}
              {skipped > 0 && ` ${t('bulk.skipped', { n: skipped })}`}
            </>
          }
          confirmLabel={progress ? t(action.busy, { ...progress }) : t(action.label)}
          cancelLabel={t('common.cancel')}
          busy={!!progress}
          danger={action.danger ?? false}
          error={failed > 0 ? t('bulk.failed', { n: failed }) : null}
          onConfirm={() => void run()}
        />
      )}
    </>
  )
}
