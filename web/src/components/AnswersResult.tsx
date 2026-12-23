import { useQuery } from '@tanstack/react-query'
import { Link } from 'react-router'
import { api } from '../api'
import { useT } from '../i18n'
import { ADJUST_STATUS_KEY, type useImportAnswers } from '../lib/useImportAnswers'
import c from './UpdateCard.module.css'

/** 가져온 결과: 찾은 장수, 못 찾은 사진, 보정 모델이 없으면 다음에 할 일 */
export function AnswersResult({ importing }: { importing: ReturnType<typeof useImportAnswers> }) {
  const t = useT()
  const { data, variables, isPending } = importing
  const status = useQuery({
    queryKey: ADJUST_STATUS_KEY,
    queryFn: ({ signal }) => api.autoAdjustStatus(signal),
    enabled: !!data,
    retry: false,
  })
  if (!data || !variables) return null
  return (
    <div className={c.next} role="status">
      <p>{t('adjust.imported', { n: data.matched.length })}</p>
      {data.matched.length > 0 && status.data?.mode === 'builtin' && (
        <p className={c.note}>
          {t('adjust.importedOff')} <Link to="/server">{t('adjust.openServer')}</Link>
        </p>
      )}
      {data.missing.length > 0 && (
        <>
          <p className={c.note}>{t('adjust.missing', { names: data.missing.join(', ') })}</p>
          <div className={c.actions}>
            <button
              type="button"
              className="btn btn-small"
              disabled={isPending}
              onClick={() => importing.mutate(variables)}
            >
              {t('adjust.findAgain')}
            </button>
          </div>
        </>
      )}
    </div>
  )
}
