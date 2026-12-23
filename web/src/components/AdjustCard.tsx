import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { api, type ServerStatus } from '../api'
import { useLang, useT } from '../i18n'
import { categoryLabel } from '../lib/labels'
import { parseAnswers, saveJson } from '../lib/edit/answers'
import { JsonFileButton } from './JsonFileButton'
import { toaster } from './ui/toaster'
import c from './UpdateCard.module.css'
import s from './ServerSettingsForm.module.css'

/** 편집 화면(AutoAdjustStarter)과 같은 상태를 씁니다. */
const KEY = ['auto-adjust-status']
/** 이보다 적으면 배우지 않고 기본값을 씁니다 (backend/tools/autoadjust/model.py 의 MIN_SAMPLES). */
const MIN_SAMPLES = 3

/** 내 편집을 배우는 자동 보정: 설치 안내, 배운 결과, 지금 배우기 */
export function AdjustCard({ status }: { status: ServerStatus }) {
  const t = useT()
  const lang = useLang()
  const client = useQueryClient()
  const query = useQuery({
    queryKey: KEY,
    queryFn: ({ signal }) => api.autoAdjustStatus(signal),
    refetchInterval: (q) => (q.state.data?.training ? 2000 : 10_000),
    staleTime: 0,
    retry: false,
  })
  const train = useMutation({
    mutationFn: () => api.trainAutoAdjust(),
    onError: (err) => toaster.create({ type: 'error', title: err.message }),
    onSettled: () => client.invalidateQueries({ queryKey: KEY }),
  })

  const exporting = useMutation({
    mutationFn: () => api.exportAnswers(),
    onSuccess: (file) => saveJson(`home-edits-${new Date().toISOString().slice(0, 10)}.json`, file),
    onError: (err) => toaster.create({ type: 'error', title: err.message }),
  })
  const importing = useMutation({
    mutationFn: async (text: string) => {
      const file = parseAnswers(text)
      if (!file) throw new Error(t('adjust.badFile'))
      return api.importAnswers(file)
    },
    onError: (err) => toaster.create({ type: 'error', title: err.message }),
    onSettled: () => client.invalidateQueries({ queryKey: KEY }),
  })

  const st = query.data
  if (!st) return null
  const on = st.mode === 'command'
  const busy = st.training || train.isPending
  const command = status.os === 'windows' ? `& "${status.executable}"` : `sudo ${status.executable}`
  // 서버는 -1~1 로, 화면의 슬라이더는 -100~100 으로 씁니다.
  const tags = (st.tags ?? []).map((g) => (g.kind === 'category' ? categoryLabel(g.name) : g.name))
  const subjects = Object.entries(st.subjects ?? {}).map(([name, n]) =>
    t('adjust.subject', {
      name: name === 'people' ? t('adjust.people') : categoryLabel(name),
      n,
    }),
  )
  const points = (v: number) => Math.round(v * 1000) / 10

  return (
    <section className={c.card} aria-labelledby="adjust-title">
      <div className={c.head}>
        <div>
          <h2 id="adjust-title" className={c.title}>
            {t('server.autoAdjust')}
          </h2>
          <p className={c.note} role="status">
            {t(on ? 'adjust.howTo' : 'adjust.off', { n: st.available })}
          </p>
        </div>
        {on && (
          <button
            type="button"
            className="btn btn-small"
            disabled={st.available === 0 || busy}
            onClick={() => train.mutate()}
          >
            {t(busy ? 'tagging.training' : 'tagging.train')}
          </button>
        )}
      </div>
      {!on ? (
        <>
          <p className={c.note}>{t('adjust.install')}</p>
          <pre className={s.command}>
            <code>{`${command} autoadjust install`}</code>
          </pre>
        </>
      ) : (
        <>
          {st.error && (
            <div role="alert">
              <p className={c.problem}>{t('adjust.failed')}</p>
              <p className={c.note}>{t('update.reason', { error: st.error })}</p>
            </div>
          )}
          {st.samples >= MIN_SAMPLES && st.trainedAt ? (
            <p>
              {t('adjust.learned', {
                n: st.samples,
                when: new Intl.DateTimeFormat(lang, {
                  dateStyle: 'medium',
                  timeStyle: 'short',
                }).format(new Date(st.trainedAt)),
              })}
            </p>
          ) : (
            <p>{t('adjust.needMore', { n: MIN_SAMPLES })}</p>
          )}
          {subjects.length > 0 && (
            <p className={c.note}>{t('adjust.subjects', { list: subjects.join(', ') })}</p>
          )}
          {st.metrics && (
            <p className={c.note}>
              {t('adjust.metrics', {
                before: points(st.metrics.baselineMae),
                after: points(st.metrics.modelMae),
              })}
            </p>
          )}
          {st.tags && (
            <p className={c.note}>
              {tags.length > 0 ? t('adjust.tags', { tags: tags.join(', ') }) : t('adjust.noTags')}
            </p>
          )}
        </>
      )}
      <div className={c.next}>
        <p className={c.note}>{t(on ? 'adjust.fileHint' : 'adjust.fileHintOff')}</p>
        <div className={c.actions}>
          <button
            type="button"
            className="btn btn-small"
            disabled={st.available === 0 || exporting.isPending}
            onClick={() => exporting.mutate()}
          >
            {t(exporting.isPending ? 'adjust.exporting' : 'adjust.export')}
          </button>
          {on && (
            <JsonFileButton
              label={t('adjust.importLabel')}
              disabled={importing.isPending}
              onText={(text) => importing.mutate(text)}
            >
              {t(importing.isPending ? 'adjust.importing' : 'adjust.import')}
            </JsonFileButton>
          )}
        </div>
        {importing.data && (
          <div role="status">
            <p>{t('adjust.imported', { n: importing.data.matched.length })}</p>
            {importing.data.missing.length > 0 && (
              <p className={c.note}>
                {t('adjust.missing', { names: importing.data.missing.join(', ') })}
              </p>
            )}
          </div>
        )}
      </div>
    </section>
  )
}
