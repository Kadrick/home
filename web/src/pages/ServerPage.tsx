import { useQuery, useQueryClient } from '@tanstack/react-query'
import { useState, type ReactNode } from 'react'
import { api, ApiError, type ServerStatus } from '../api'
import { AdjustCard } from '../components/AdjustCard'
import { AiModelsCard } from '../components/AiModelsCard'
import { AlertIcon } from '../components/Icon'
import { LogCard } from '../components/LogCard'
import { PageToolbar } from '../components/PageToolbar'
import { ServerSettingsForm } from '../components/ServerSettingsForm'
import { TaggingCard } from '../components/TaggingCard'
import { UpdateCard } from '../components/UpdateCard'
import { ConfirmDialog } from '../components/ui/ConfirmDialog'
import { toaster } from '../components/ui/toaster'
import { translate, useT } from '../i18n'
import { formatBytes } from '../lib/format'
import { movedUrl, waitForRestart } from '../lib/serverRestart'
import { formatUptime } from '../lib/serverSettings'
import p from './Page.module.css'
import s from './ServerPage.module.css'

/** 서버 상태를 보고, 설정을 바꾸고, 다시 시작하는 화면 (관리용 서버에만 있습니다). */
export function ServerPage() {
  const t = useT()
  const queryClient = useQueryClient()
  const [restarting, setRestarting] = useState(false)
  const [confirming, setConfirming] = useState(false)
  const [problem, setProblem] = useState<string | null>(null)

  const query = useQuery({
    queryKey: ['server'],
    queryFn: ({ signal }) => api.serverStatus(signal),
    // 다시 시작하는 동안에는 아래 restart 가 직접 확인합니다.
    refetchInterval: restarting ? false : 10_000,
    staleTime: 0,
  })
  const status = query.data

  /** 다시 시작하고 뜰 때까지 기다립니다. port 는 이번에 바뀌는 관리용 포트입니다. */
  const restart = async (port?: number) => {
    if (!status || restarting) return
    setRestarting(true)
    setProblem(null)
    try {
      await api.restartServer()
      const outcome = await waitForRestart({
        status: (signal) => api.serverStatus(signal),
        before: status.startedAt,
        nextUrl: port ? movedUrl(window.location, status.port, port) : null,
      })
      if (outcome.kind === 'moved') {
        window.location.href = `${outcome.url}/server`
        return
      }
      if (outcome.kind === 'timeout') {
        setProblem(translate('server.timeout'))
        return
      }
      queryClient.setQueryData(['server'], outcome.status)
      if (outcome.status.lastRestart?.rolledBack) setProblem(translate('server.rolledBack'))
      else toaster.create({ type: 'success', title: translate('server.restarted') })
      // 업로드 한도나 자동 보정처럼 설정에 따라 달라지는 화면들이 새 값을 보게 합니다.
      await queryClient.invalidateQueries()
    } catch (err) {
      setProblem(err instanceof ApiError ? err.message : translate('server.restartFailed'))
    } finally {
      setRestarting(false)
    }
  }

  let content: ReactNode
  if (status) {
    content = (
      <>
        <StatusCards status={status} />
        <UpdateCard />
        <AiModelsCard />
        <TaggingCard status={status} />
        <AdjustCard status={status} />
        <LogCard status={status} />
        <ServerSettingsForm status={status} restarting={restarting} onRestart={restart} />
      </>
    )
  } else if (query.isPending) {
    content = <p className={p.lede}>{t('common.loading')}</p>
  } else {
    const old = query.error instanceof ApiError && query.error.status === 404
    content = (
      <div className={p.notice} role="alert">
        <p>{t(old ? 'server.oldServer' : 'server.loadFailed')}</p>
        {!old && (
          <button type="button" className="btn" onClick={() => void query.refetch()}>
            {t('common.retry')}
          </button>
        )}
      </div>
    )
  }

  return (
    <div className={p.page}>
      <title>{`${t('server.title')} - home`}</title>
      <PageToolbar
        start={
          <div>
            <h1 className={p.title}>{t('server.title')}</h1>
            <p className={p.subtitle}>{t('server.lede')}</p>
          </div>
        }
        end={
          status?.canRestart && (
            <button
              type="button"
              className="btn"
              disabled={restarting}
              onClick={() => setConfirming(true)}
            >
              {t('server.restart')}
            </button>
          )
        }
      />
      {restarting && (
        <p className={s.banner} role="status">
          <span className={s.spinner} aria-hidden="true" />
          {t('server.restarting')}
        </p>
      )}
      {problem && (
        <p className={s.banner} data-tone="danger" role="alert">
          <AlertIcon />
          {problem}
        </p>
      )}
      {content}
      <ConfirmDialog
        open={confirming}
        onOpenChange={setConfirming}
        title={t('server.confirmTitle')}
        description={t('server.confirmText')}
        confirmLabel={t('server.restart')}
        cancelLabel={t('common.cancel')}
        danger={false}
        onConfirm={() => {
          setConfirming(false)
          void restart()
        }}
      />
    </div>
  )
}

const OS_NAME: Record<string, string> = { windows: 'Windows', linux: 'Linux', darwin: 'macOS' }

function StatusCards({ status }: { status: ServerStatus }) {
  const t = useT()
  const count = status.media.reduce((n, m) => n + m.count, 0)
  const bytes = status.media.reduce((n, m) => n + m.bytes, 0)
  const { storage, autotag } = status
  return (
    <div className={s.cards}>
      <Card title={t('server.running')}>
        <Row label={t('server.uptime')}>{formatUptime(status.uptimeSeconds)}</Row>
        <Row label={t('server.version')}>{status.version}</Row>
        <Row label={t('server.mode')}>{t(`server.mode.${status.mode}`)}</Row>
        <Row label={t('server.computer')}>
          {status.hostname} ({OS_NAME[status.os] ?? status.os})
        </Row>
        <Row label={t('server.memory')}>{formatBytes(status.memoryBytes)}</Row>
        {status.logPath && (
          <Row label={t('server.log')}>
            <code className={s.path}>{status.logPath}</code>
          </Row>
        )}
      </Card>

      <Card title={t('server.space')}>
        {status.disks.map((disk) => {
          const name = disk.uses.map((u) => t(`server.disk.${u}`)).join(' + ')
          const used = disk.error ? 0 : Math.round((1 - disk.free / disk.total) * 100)
          const low = !disk.error && disk.free / disk.total < 0.1
          return (
            <div key={disk.path} className={s.disk}>
              <dt className={s.diskHead}>
                <span>{name}</span>
                <code className={s.path}>{disk.path}</code>
              </dt>
              <dd className={s.diskBody}>
                {disk.error ? (
                  <span className={s.bad}>{t('server.diskError')}</span>
                ) : (
                  <>
                    <div
                      className={s.meter}
                      data-low={low || undefined}
                      role="meter"
                      aria-label={name}
                      aria-valuemin={0}
                      aria-valuemax={100}
                      aria-valuenow={used}
                    >
                      <span style={{ width: `${used}%` }} />
                    </div>
                    <span>
                      {t('server.diskFree', {
                        total: formatBytes(disk.total),
                        free: formatBytes(disk.free),
                      })}
                    </span>
                    {low && <span className={s.bad}>{t('server.diskLow')}</span>}
                  </>
                )}
              </dd>
            </div>
          )
        })}
        <Row label={t('server.media')}>
          {t('server.mediaTotal', { n: count, size: formatBytes(bytes) })}
        </Row>
        <Row label={t('server.database')}>{formatBytes(status.databaseBytes)}</Row>
      </Card>

      <Card title={t('server.jobs')}>
        <Row label={t('server.storage')}>
          {t(`server.storage.${storage.kind}`)}
          <span className={s.state} data-state={storage.state}>
            {t(`server.state.${storage.state}`)}
          </span>
        </Row>
        {storage.state === 'error' && (
          <div>
            <dd className={s.bad}>{t('server.storageHelp')}</dd>
          </div>
        )}
        <Row label={t('server.gallery')}>
          {status.galleryPort
            ? t('server.galleryOn', { port: status.galleryPort })
            : t('server.off')}
        </Row>
        <Row label={t('server.autotag')}>
          {t(autotag.enabled ? 'server.on' : 'server.off')}
          {autotag.pending > 0 && (
            <span className={s.muted}>{t('server.autotagPending', { n: autotag.pending })}</span>
          )}
          {autotag.failed > 0 && (
            <span className={s.bad}>{t('server.autotagFailed', { n: autotag.failed })}</span>
          )}
        </Row>
        <Row label={t('server.autoAdjust')}>{t(`server.adjust.${status.autoAdjust}`)}</Row>
      </Card>
    </div>
  )
}

function Card({ title, children }: { title: string; children: ReactNode }) {
  return (
    <section className={s.card} aria-label={title}>
      <h2 className={s.cardTitle}>{title}</h2>
      <dl className={s.rows}>{children}</dl>
    </section>
  )
}

function Row({ label, children }: { label: string; children: ReactNode }) {
  return (
    <div className={s.row}>
      <dt>{label}</dt>
      <dd>{children}</dd>
    </div>
  )
}
