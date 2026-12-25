import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { api, ApiError, type ServerStatus } from '../api'
import { useLang, useT } from '../i18n'
import { formatBytes } from '../lib/format'
import { ConfirmDialog } from './ui/ConfirmDialog'
import { toaster } from './ui/toaster'
import c from './UpdateCard.module.css'

/** 서버 로그가 차지하는 크기와 자동 정리 기간을 보여주고, 직접 비웁니다. */
export function LogCard({ status }: { status: ServerStatus }) {
  const t = useT()
  const lang = useLang()
  const client = useQueryClient()
  const [confirming, setConfirming] = useState(false)
  const clear = useMutation({
    mutationFn: () => api.clearLogs(),
    onSuccess: ({ freed }) => {
      setConfirming(false)
      toaster.create({ type: 'success', title: t('logs.done', { size: formatBytes(freed) }) })
    },
    // 실패해도 일부는 지워졌을 수 있습니다.
    onSettled: () => client.invalidateQueries({ queryKey: ['server'], exact: true }),
  })

  const { logs } = status
  if (!logs) return null
  const size = formatBytes(logs.bytes)
  const since =
    logs.oldest &&
    new Intl.DateTimeFormat(lang, { dateStyle: 'medium' }).format(
      new Date(`${logs.oldest}T00:00:00`),
    )
  return (
    <section className={c.card} aria-labelledby="logs-title">
      <div className={c.head}>
        <div>
          <h2 id="logs-title" className={c.title}>
            {t('logs.title')}
          </h2>
          <p>
            {since
              ? t('logs.size', { size, n: logs.files, date: since })
              : t('logs.sizeOnly', { size })}
          </p>
          <p className={c.note}>
            {logs.keepDays > 0 ? t('logs.keep', { n: logs.keepDays }) : t('logs.keepAll')}
          </p>
        </div>
        <button
          type="button"
          className="btn btn-small"
          onClick={() => {
            clear.reset()
            setConfirming(true)
          }}
        >
          {t('logs.clear')}
        </button>
      </div>

      <ConfirmDialog
        open={confirming}
        onOpenChange={setConfirming}
        title={t('logs.confirmTitle', { size })}
        description={t('logs.confirmText')}
        confirmLabel={t(clear.isPending ? 'logs.clearing' : 'logs.clear')}
        cancelLabel={t('common.cancel')}
        busy={clear.isPending}
        error={
          clear.error instanceof ApiError
            ? clear.error.message
            : clear.isError
              ? t('logs.failed')
              : null
        }
        onConfirm={() => clear.mutate()}
      />
    </section>
  )
}
