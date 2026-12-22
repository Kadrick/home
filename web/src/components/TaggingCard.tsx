import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { api, ApiError, type ServerStatus } from '../api'
import { useLang, useT } from '../i18n'
import { categoryLabel } from '../lib/labels'
import { ConfirmDialog } from './ui/ConfirmDialog'
import { toaster } from './ui/toaster'
import c from './UpdateCard.module.css'
import s from './ServerSettingsForm.module.css'

const KEY = ['autotag']

/** 자동 태깅 진행 상황, 전체 다시 분석, 직접 고친 태그 배우기 */
export function TaggingCard({ status }: { status: ServerStatus }) {
  const t = useT()
  const lang = useLang()
  const client = useQueryClient()
  const [confirming, setConfirming] = useState(false)

  const query = useQuery({
    queryKey: KEY,
    queryFn: ({ signal }) => api.autotagStatus(signal),
    refetchInterval: (q) =>
      q.state.data?.counts.pending || q.state.data?.learning?.training ? 2000 : 10_000,
    staleTime: 0,
    retry: false,
  })
  const refresh = () => client.invalidateQueries({ queryKey: KEY })
  const reanalyze = useMutation({
    mutationFn: () => api.reanalyzeAll(),
    onSuccess: ({ queued }) => {
      setConfirming(false)
      toaster.create({ type: 'success', title: t('tagging.queued', { n: queued }) })
      return refresh()
    },
  })
  const train = useMutation({
    mutationFn: () => api.trainAutotag(),
    onSuccess: refresh,
    onError: (err) => toaster.create({ type: 'error', title: err.message }),
  })

  const st = query.data
  // 예전 서버에는 learning 이 없습니다.
  if (!st?.learning) return null
  const { learning, counts } = st
  const { learned } = learning
  const pending = counts.pending ?? 0
  const failed = counts.failed ?? 0
  const metrics = learned?.metrics
  const command = status.os === 'windows' ? `& "${status.executable}"` : `sudo ${status.executable}`

  return (
    <section className={c.card} aria-labelledby="tagging-title">
      <div className={c.head}>
        <div>
          <h2 id="tagging-title" className={c.title}>
            {t('server.autotag')}
          </h2>
          <p className={c.note} role="status">
            {!st.enabled
              ? t('tagging.off')
              : pending > 0
                ? t('tagging.pending', { n: pending })
                : t('tagging.idle')}
          </p>
        </div>
        {st.enabled && (
          <button
            type="button"
            className="btn btn-small"
            onClick={() => {
              reanalyze.reset()
              setConfirming(true)
            }}
          >
            {t('tagging.reanalyze')}
          </button>
        )}
      </div>
      {failed > 0 && (
        <div>
          <p className={c.problem}>{t('tagging.failed', { n: failed })}</p>
          {st.lastError && <p className={c.note}>{t('update.reason', { error: st.lastError })}</p>}
        </div>
      )}

      <div className={c.next}>
        <div className={c.head}>
          <h3 className={c.title}>{t('tagging.learn')}</h3>
          {learning.supported && (
            <button
              type="button"
              className="btn btn-small"
              disabled={learning.labels === 0 || learning.training || train.isPending}
              onClick={() => train.mutate()}
            >
              {t(learning.training ? 'tagging.training' : 'tagging.train')}
            </button>
          )}
        </div>
        {!learning.supported ? (
          <>
            <p className={c.note}>{t('tagging.install')}</p>
            <pre className={s.command}>
              <code>{`${command} autotag install`}</code>
            </pre>
          </>
        ) : (
          <>
            {learning.error && (
              <div role="alert">
                <p className={c.problem}>{t('tagging.learnFailed')}</p>
                <p className={c.note}>{t('update.reason', { error: learning.error })}</p>
              </div>
            )}
            <p className={c.note}>{t('tagging.howTo', { n: learning.labels })}</p>
            {learned?.trainedAt && (
              <p>
                {t('tagging.learned', {
                  n: learned.labels,
                  when: new Intl.DateTimeFormat(lang, {
                    dateStyle: 'medium',
                    timeStyle: 'short',
                  }).format(new Date(learned.trainedAt)),
                })}{' '}
                {learned.tags.length === 0
                  ? t('tagging.noneBetter')
                  : t('tagging.better', { tags: learned.tags.map(categoryLabel).join(', ') })}
              </p>
            )}
            {learned && learned.tags.length > 0 && (
              <p className={c.note}>
                {metrics &&
                  metrics.tested > 0 &&
                  `${t('tagging.metrics', {
                    n: metrics.tested,
                    before: metrics.before,
                    after: metrics.after,
                  })} `}
                {t('tagging.applyOld')}
              </p>
            )}
          </>
        )}
      </div>

      <ConfirmDialog
        open={confirming}
        onOpenChange={setConfirming}
        title={t('tagging.confirmTitle')}
        description={
          <>
            {t('tagging.confirmText')}
            {st.analyzer.split('+').includes('claude') && (
              <strong className={s.move}>{t('tagging.confirmCost')}</strong>
            )}
          </>
        }
        confirmLabel={t('tagging.reanalyze')}
        cancelLabel={t('common.cancel')}
        danger={false}
        busy={reanalyze.isPending}
        error={
          reanalyze.error instanceof ApiError
            ? reanalyze.error.message
            : reanalyze.isError
              ? t('tagging.reanalyzeFailed')
              : null
        }
        onConfirm={() => reanalyze.mutate()}
      />
    </section>
  )
}
