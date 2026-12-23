import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { api, ApiError, type AiFile } from '../api'
import { useT } from '../i18n'
import { formatBytes } from '../lib/format'
import { ConfirmDialog } from './ui/ConfirmDialog'
import { toaster } from './ui/toaster'
import c from './UpdateCard.module.css'
import m from './AiModelsCard.module.css'

const KEY = ['ai-files']

/** 설치해 둔 AI 모델과 Python 환경을 보고, 안 쓰거나 고장 난 것을 골라 지웁니다. */
export function AiFiles() {
  const t = useT()
  const client = useQueryClient()
  const [open, setOpen] = useState(false)
  const [picked, setPicked] = useState<string[]>([])
  const [confirming, setConfirming] = useState(false)

  // 크기를 재고 Python 을 실행해 보는 일이라 열었을 때만 합니다.
  const query = useQuery({
    queryKey: KEY,
    queryFn: ({ signal }) => api.aiFiles(signal),
    enabled: open,
    staleTime: 0,
    refetchOnWindowFocus: false,
    retry: false,
  })
  const items = query.data?.items ?? []
  const chosen = items.filter((x) => x.removable && picked.includes(x.id))
  const size = formatBytes(chosen.reduce((sum, x) => sum + x.bytes, 0))

  const remove = useMutation({
    mutationFn: (ids: string[]) => api.removeAiFiles(ids),
    onSuccess: ({ freed }) => {
      setConfirming(false)
      setPicked([])
      toaster.create({ type: 'success', title: t('aiFiles.done', { size: formatBytes(freed) }) })
    },
    // 실패해도 일부는 지워졌거나 상태가 바뀌었을 수 있습니다.
    onSettled: () => {
      void client.invalidateQueries({ queryKey: KEY })
      void client.invalidateQueries({ queryKey: ['ai'] })
    },
  })

  if (!open) {
    return (
      <div className={`${c.next} ${c.head}`}>
        <p className={`${m.offer} ${c.note}`}>{t('aiFiles.intro')}</p>
        <button type="button" className="btn btn-small" onClick={() => setOpen(true)}>
          {t('aiFiles.open')}
        </button>
      </div>
    )
  }
  return (
    <section className={c.next} aria-labelledby="ai-files-title">
      <div className={c.head}>
        <div className={m.offer}>
          <h3 id="ai-files-title" className={m.name}>
            {t('aiFiles.title')}
          </h3>
          <p className={c.note}>{t('aiFiles.note')}</p>
        </div>
        <button
          type="button"
          className="btn btn-small"
          disabled={query.isFetching}
          onClick={() => void query.refetch()}
        >
          {t('aiFiles.refresh')}
        </button>
      </div>

      {query.isPending ? (
        <p className={c.note} role="status">
          {t('aiFiles.loading')}
        </p>
      ) : query.isError ? (
        <p className={c.problem} role="alert">
          {t('aiFiles.loadFailed')}
        </p>
      ) : items.length === 0 ? (
        <p className={c.note}>{t('aiFiles.empty')}</p>
      ) : (
        <>
          <ul className={m.files}>
            {items.map((item) => (
              <File
                key={item.id}
                item={item}
                checked={picked.includes(item.id)}
                onChange={(on) =>
                  setPicked((p) => (on ? [...p, item.id] : p.filter((id) => id !== item.id)))
                }
              />
            ))}
          </ul>
          {items.some((x) => x.removable) ? (
            <div className={c.actions}>
              <button
                type="button"
                className="btn btn-small btn-danger"
                disabled={chosen.length === 0}
                onClick={() => {
                  remove.reset()
                  setConfirming(true)
                }}
              >
                {chosen.length ? t('aiFiles.removeSize', { size }) : t('aiFiles.remove')}
              </button>
            </div>
          ) : (
            <p>{t('aiFiles.clean')}</p>
          )}
        </>
      )}

      <ConfirmDialog
        open={confirming}
        onOpenChange={setConfirming}
        title={t('aiFiles.confirmTitle', { size })}
        description={
          <>
            {t('aiFiles.confirmText')}
            <span className={m.paths}>
              {chosen.map((x) => (
                <span key={x.id}>{x.path}</span>
              ))}
            </span>
          </>
        }
        confirmLabel={remove.isPending ? t('aiFiles.removing') : t('aiFiles.confirm')}
        cancelLabel={t('common.cancel')}
        busy={remove.isPending}
        error={
          remove.error instanceof ApiError
            ? remove.error.message
            : remove.isError
              ? t('aiFiles.failed')
              : null
        }
        onConfirm={() => remove.mutate(chosen.map((x) => x.id))}
      />
    </section>
  )
}

function File({
  item,
  checked,
  onChange,
}: {
  item: AiFile
  checked: boolean
  onChange: (on: boolean) => void
}) {
  const t = useT()
  const state = item.recent
    ? 'recent'
    : item.broken && item.used
      ? 'broken'
      : item.used
        ? 'used'
        : 'unused'
  const python = item.python && `Python ${item.python}`
  return (
    <li className={m.file}>
      <label className={m.fileRow} data-locked={!item.removable || undefined}>
        <input
          type="checkbox"
          checked={checked && item.removable}
          disabled={!item.removable}
          onChange={(e) => onChange(e.target.checked)}
        />
        <span className={m.fileText}>
          <span className={m.fileName}>
            {t(`ai.model.${item.tool}`)} ·{' '}
            {t(`aiFiles.kind.${item.id === 'autotag/venv-gpu' ? 'gpuEnv' : item.kind}`)}
          </span>
          <span className={m.fileInfo}>
            {[formatBytes(item.bytes), python, item.pythonHome].filter(Boolean).join(' · ')}
          </span>
          <span className={m.fileInfo}>{item.path}</span>
          {state === 'recent' && <span className={m.fileInfo}>{t('aiFiles.recentNote')}</span>}
          {state === 'broken' && (
            <span className={m.fileInfo}>
              {t(item.kind === 'env' ? 'aiFiles.brokenEnv' : 'aiFiles.brokenModel', {
                command: `home ${item.tool} install`,
              })}
            </span>
          )}
        </span>
        <span className={m.device} data-on={state === 'used' || undefined} data-state={state}>
          {t(`aiFiles.state.${state}`)}
        </span>
      </label>
    </li>
  )
}
