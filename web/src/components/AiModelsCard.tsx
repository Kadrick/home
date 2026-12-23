import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useEffect, useRef, useState } from 'react'
import { api, ApiError, type AiModel } from '../api'
import { useLang, useT } from '../i18n'
import { AiFiles } from './AiFiles'
import { ConfirmDialog } from './ui/ConfirmDialog'
import { toaster } from './ui/toaster'
import c from './UpdateCard.module.css'
import m from './AiModelsCard.module.css'

const KEY = ['ai']

/** 서버가 쓰는 AI 모델과 지금 도는 연산 장치, GPU용 프로그램 설치 */
export function AiModelsCard() {
  const t = useT()
  const client = useQueryClient()
  const [confirming, setConfirming] = useState(false)
  // 설치를 지켜보는 중인지. 설치가 끝나면 서버가 스스로 다시 시작합니다.
  const watching = useRef(false)

  const query = useQuery({
    queryKey: KEY,
    queryFn: ({ signal }) => api.aiStatus(signal),
    refetchInterval: (q) => {
      const st = q.state.data
      return st?.setup.running || st?.models.some((x) => x.state === 'loading') ? 2000 : 10_000
    },
    staleTime: 0,
    retry: false,
  })
  const setup = useMutation({
    mutationFn: () => api.setupGpu(),
    onSuccess: () => {
      setConfirming(false)
      return client.invalidateQueries({ queryKey: KEY })
    },
  })

  const st = query.data
  const running = !!st?.setup.running
  const loaded = !!st
  const failed = !!st?.setup.error
  useEffect(() => {
    if (running) watching.current = true
    if (running || !loaded || !watching.current) return
    watching.current = false
    if (failed) return
    toaster.create({ type: 'success', title: t('ai.setupDone') })
    // 서버가 다시 시작했으니 설정과 상태를 새로 읽습니다.
    void client.invalidateQueries()
  }, [running, loaded, failed, client, t])

  // 예전 서버에는 이 API 가 없습니다.
  if (!st) return null
  const tagging = st.models.find((x) => x.id === 'autotag')
  const needsGpuBuild = st.canSetupGpu && tagging?.runtime?.reason === 'cpu_build'
  // 설치를 마친 뒤 다시 시작하는 동안에는 연결이 끊깁니다.
  const step = running ? (query.isError ? 5 : Math.min(Math.max(st.setup.step, 1), 5)) : 0

  return (
    <section className={c.card} aria-labelledby="ai-title">
      <div>
        <h2 id="ai-title" className={c.title}>
          {t('ai.title')}
        </h2>
        <p className={c.note}>
          {st.gpu
            ? t('ai.gpu', { name: st.gpu.name, gb: Math.round(st.gpu.memoryMB / 1024) })
            : t('ai.noGpu')}
        </p>
      </div>
      <ul className={m.models}>
        {st.models.map((model) => (
          <Model key={model.id} model={model} />
        ))}
      </ul>

      {running ? (
        <div className={`${c.next} ${c.progress}`} aria-live="polite">
          <p>{t(`ai.step.${step as 1 | 2 | 3 | 4 | 5}`)}</p>
          <div className={c.track} role="progressbar" aria-label={t('ai.setup')}>
            <div className={c.fillUnknown} />
          </div>
          <p className={c.note}>{t('ai.setupWait')}</p>
        </div>
      ) : (
        (needsGpuBuild || failed) && (
          <div className={c.next}>
            {failed && (
              <div role="alert">
                <p className={c.problem}>{t('ai.setupFailed')}</p>
                <p className={c.note}>{t('update.reason', { error: st.setup.error! })}</p>
              </div>
            )}
            {needsGpuBuild && (
              <div className={c.head}>
                <p className={m.offer}>{t('ai.offer')}</p>
                <button
                  type="button"
                  className="btn btn-small btn-primary"
                  onClick={() => {
                    setup.reset()
                    setConfirming(true)
                  }}
                >
                  {t('ai.setup')}
                </button>
              </div>
            )}
          </div>
        )
      )}

      {st.canClean && !running && <AiFiles />}

      <ConfirmDialog
        open={confirming}
        onOpenChange={setConfirming}
        title={t('ai.confirmTitle')}
        description={t('ai.confirmText')}
        confirmLabel={t('ai.setup')}
        cancelLabel={t('common.cancel')}
        danger={false}
        busy={setup.isPending}
        error={
          setup.error instanceof ApiError
            ? setup.error.message
            : setup.isError
              ? t('ai.setupFailed')
              : null
        }
        onConfirm={() => setup.mutate()}
      />
    </section>
  )
}

function Model({ model }: { model: AiModel }) {
  const t = useT()
  const lang = useLang()
  const { runtime, state, choice } = model
  // DirectML(dml) 도 GPU 입니다.
  const onGpu = !!runtime && runtime.device !== 'cpu'
  const details = [runtime?.model, runtime?.library]
  if (runtime?.photoMs != null) {
    const n = new Intl.NumberFormat(lang, { maximumSignificantDigits: 2 }).format(
      runtime.photoMs / 1000,
    )
    details.push(t('ai.speed', { n }))
  }
  let why: string | null = null
  if (state === 'ready' && !onGpu) {
    if (!model.setting) why = t('ai.cpuOnly')
    else if (choice === 'cpu') why = t('ai.choseCpu')
    else if (model.id === 'cutout' && runtime?.reason === 'gpu_failed')
      why = t('ai.cutout.gpu_failed')
    else if (runtime?.reason) why = t(`ai.reason.${runtime.reason}`)
  } else if (model.id === 'cutout' && (state === 'off' || state === 'idle')) {
    why = t(`ai.cutout.${state}`)
  }

  return (
    <li className={m.model}>
      <div className={c.head}>
        <h3 className={m.name}>{t(`ai.model.${model.id}`)}</h3>
        <span className={m.device} data-on={onGpu || undefined}>
          {state === 'ready' ? (onGpu ? 'GPU' : 'CPU') : t(`ai.state.${state}`)}
        </span>
      </div>
      {details.some(Boolean) && <p className={c.note}>{details.filter(Boolean).join(' · ')}</p>}
      {why && <p className={c.note}>{why}</p>}
      {runtime?.reason === 'gpu_failed' && runtime.detail && (
        <p className={c.note}>{t('update.reason', { error: runtime.detail })}</p>
      )}
      {state === 'error' && model.error && (
        <p className={c.problem}>{t('update.reason', { error: model.error })}</p>
      )}
    </li>
  )
}
