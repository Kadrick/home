import { useQuery } from '@tanstack/react-query'
import { RouterProvider } from 'react-router'
import { api, ApiError } from './api'
import { getRouter } from './router'
import { useT } from './i18n'
import { AppToaster } from './components/ui/AppToaster'
import s from './App.module.css'

/**
 * 어느 서버에 붙었는지(GET /api/site) 보고 화면을 고릅니다.
 * 공개 서버면 보기 전용 갤러리, 관리용 서버면 보관함·올리기 화면입니다.
 */
export function App() {
  const t = useT()
  const site = useQuery({
    queryKey: ['site'],
    queryFn: ({ signal }) => api.site(signal),
    staleTime: Infinity,
  })

  if (site.isPending) return null

  // /api/site 가 없는 예전 서버(404)는 관리용으로 봅니다.
  const oldServer = site.error instanceof ApiError && site.error.status === 404
  if (site.isError && !oldServer) {
    return (
      <div className={s.offline} role="alert">
        <p>{t('app.offline')}</p>
        <button type="button" className="btn" onClick={() => void site.refetch()}>
          {t('common.retry')}
        </button>
      </div>
    )
  }

  return (
    <>
      <RouterProvider router={getRouter(site.data?.mode ?? 'admin')} />
      <AppToaster />
    </>
  )
}
