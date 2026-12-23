import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useEffect, useState } from 'react'
import { api, ApiError, type ServerBuild, type UpdateStatus } from '../api'
import { useLang, useT } from '../i18n'
import { reloadPage } from '../lib/reload'
import { useUploads } from '../upload-queue/context'
import { isActive } from '../upload-queue/queue'
import { ConfirmDialog } from './ui/ConfirmDialog'
import s from './UpdateCard.module.css'

const KEY = ['update']
const POLL_MS = 1000
/** 다시 시작한 뒤 이만큼 응답이 없으면 서버 PC 를 확인하라고 알립니다 (Windows 서비스는 10초 뒤에 다시 켜짐). */
const SLOW_MS = 120_000
const MAX_CHANGES = 8

const isBusy = (st?: UpdateStatus) => !!st && st.phase !== 'idle'

/** main 브랜치의 새 버전을 확인하고 버튼으로 서버를 업데이트하는 카드. 관리용 서버에만 둡니다. */
export function UpdateCard() {
  const t = useT()
  const lang = useLang()
  const client = useQueryClient()
  const [confirming, setConfirming] = useState(false)
  // 업데이트를 지켜보는 동안, 다시 시작하기 전 서버의 startedAt
  const [watching, setWatching] = useState<string | null>(null)
  const [slow, setSlow] = useState(false)
  const uploading = useUploads().some(isActive)

  const query = useQuery({
    queryKey: KEY,
    queryFn: ({ signal }) => api.updateStatus(signal),
    refetchInterval: (q) => (watching || isBusy(q.state.data) ? POLL_MS : false),
    refetchIntervalInBackground: true,
    networkMode: 'always',
    retry: false,
  })
  const st = query.data
  const check = useMutation({
    mutationFn: () => api.checkUpdate(),
    onSuccess: (next) => client.setQueryData(KEY, next),
  })
  const apply = useMutation({
    mutationFn: () => api.applyUpdate(),
    onSuccess: (next) => {
      setConfirming(false)
      setWatching(next.startedAt)
      client.setQueryData(KEY, next)
    },
    onError: () => client.invalidateQueries({ queryKey: KEY }),
  })

  // 다른 기기에서 시작한 업데이트도 같이 지켜봅니다.
  if (st && !watching && isBusy(st)) setWatching(st.startedAt)

  const restarted = !!st && !!watching && st.startedAt !== watching
  const settled = !!st && !!watching && st.phase === 'idle' && !query.isError
  const reload = settled && restarted && st.last?.status === 'ok'
  // 'verifying' 부터 지켜본 경우에는 startedAt 이 바뀌지 않으니, 끝나면 그만 지켜봅니다.
  if (settled && !reload) setWatching(null)
  useEffect(() => {
    // 화면 파일도 서버에 들어 있으므로 새 버전 화면을 다시 받습니다.
    if (reload) reloadPage()
  }, [reload])

  const waiting = !!watching && query.isError
  useEffect(() => {
    if (!waiting) return
    const id = setTimeout(() => setSlow(true), SLOW_MS)
    return () => {
      clearTimeout(id)
      setSlow(false)
    }
  }, [waiting])

  // 업데이트 API 가 없는 예전 서버이거나 아직 불러오는 중
  if (!st) return null

  const phase = waiting ? 'restarting' : st.phase
  const busy = phase !== 'idle'
  const pct = st.total ? Math.min(100, Math.round((st.downloaded / st.total) * 100)) : 0
  const when = (iso: string) =>
    new Intl.DateTimeFormat(lang, { dateStyle: 'medium', timeStyle: 'short' }).format(new Date(iso))
  const describe = (b: ServerBuild) =>
    [b.version === 'dev' ? t('update.localBuild') : b.version, b.commit?.slice(0, 7)]
      .filter(Boolean)
      .join(' · ')
  // 그 뒤에 다른 버전을 직접 설치했으면 지난 일이라 알리지 않습니다.
  const rolledBack = st.last?.status === 'rolled_back' && st.last.from === st.current.version
  const changes = st.latest?.changes ?? []
  const applyError = apply.error instanceof ApiError ? apply.error.message : null

  return (
    <section className={s.card} aria-labelledby="update-title">
      <div className={s.head}>
        <div>
          <h2 id="update-title" className={s.title}>
            {t('update.title')}
          </h2>
          <p className={s.note}>
            {t('update.current')}: <span className={s.version}>{describe(st.current)}</span>
          </p>
        </div>
        {!busy && (
          <button
            type="button"
            className="btn btn-small"
            disabled={check.isPending}
            onClick={() => check.mutate()}
          >
            {check.isPending ? t('update.checking') : t('update.check')}
          </button>
        )}
      </div>

      {busy ? (
        <div className={s.progress} aria-live="polite">
          <p>{t(`update.${phase}`)}</p>
          <div
            className={s.track}
            role="progressbar"
            aria-label={t(`update.${phase}`)}
            aria-valuemin={0}
            aria-valuemax={100}
            aria-valuenow={phase === 'downloading' ? pct : undefined}
          >
            <div
              className={phase === 'downloading' ? s.fill : s.fillUnknown}
              style={phase === 'downloading' ? { width: `${pct}%` } : undefined}
            />
          </div>
          {slow && <p className={s.note}>{t('update.slow')}</p>}
        </div>
      ) : (
        <>
          {st.error && (
            <div role="alert">
              <p className={s.problem}>{t('update.failed')}</p>
              <p className={s.note}>{t('update.reason', { error: st.error })}</p>
            </div>
          )}
          {!st.error && rolledBack && st.last && (
            <div role="alert">
              <p className={s.problem}>{t('update.rolledBack', { version: st.last.to })}</p>
              {st.last.error && (
                <p className={s.note}>{t('update.reason', { error: st.last.error })}</p>
              )}
            </div>
          )}
          {st.checkFailed || check.isError ? (
            <p className={s.problem}>{t('update.checkFailed')}</p>
          ) : (
            !st.available && (
              <p className={s.note}>
                {!st.checkedAt
                  ? t('update.neverChecked')
                  : [
                      st.last?.status === 'ok' && st.last.to === st.current.version
                        ? t('update.done', { version: st.last.to })
                        : t('update.upToDate'),
                      t('update.checked', { when: when(st.checkedAt) }),
                    ].join(' ')}
              </p>
            )
          )}
          {st.available && st.latest && (
            <div className={s.next}>
              <div className={s.head}>
                <div>
                  <p className={s.strong}>{t('update.available')}</p>
                  <p className={s.note}>
                    <span className={s.version}>{describe(st.latest)}</span>
                    {st.latest.time && ` · ${when(st.latest.time)}`}
                  </p>
                </div>
                {st.supported && (
                  <button
                    type="button"
                    className="btn btn-small btn-primary"
                    disabled={uploading}
                    onClick={() => {
                      apply.reset()
                      setConfirming(true)
                    }}
                  >
                    {t('update.apply')}
                  </button>
                )}
              </div>
              {!st.supported && <p className={s.note}>{t('update.unsupported')}</p>}
              {st.supported && uploading && <p className={s.note}>{t('update.uploading')}</p>}
              {changes.length > 0 && (
                <>
                  <h3 className={s.subtitle}>{t('update.changes')}</h3>
                  <ul className={s.changes}>
                    {changes.slice(0, MAX_CHANGES).map((c) => (
                      <li key={c.commit}>{c.title}</li>
                    ))}
                  </ul>
                  {changes.length > MAX_CHANGES && (
                    <p className={s.note}>
                      {t('update.moreChanges', { n: changes.length - MAX_CHANGES })}
                    </p>
                  )}
                </>
              )}
            </div>
          )}
        </>
      )}

      <ConfirmDialog
        open={confirming}
        onOpenChange={setConfirming}
        title={t('update.confirmTitle', { version: st.latest?.version ?? '' })}
        description={t('update.confirmDesc')}
        confirmLabel={t('update.apply')}
        cancelLabel={t('common.cancel')}
        onConfirm={() => apply.mutate()}
        busy={apply.isPending}
        error={applyError}
        danger={false}
      />
    </section>
  )
}
