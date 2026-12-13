import { useQuery } from '@tanstack/react-query'
import { Link, NavLink, Outlet } from 'react-router'
import { api, isMockMode } from '../api'
import { useUploads } from '../upload-queue/context'
import { useInstallPrompt } from '../pwa/useInstallPrompt'
import { DownloadIcon, LibraryIcon, UploadIcon } from './Icon'
import s from './Layout.module.css'

function ServerStatus() {
  const health = useQuery({
    queryKey: ['health'],
    queryFn: ({ signal }) => api.health(signal),
    refetchInterval: 30_000,
    staleTime: 0,
  })
  const state = health.data === undefined ? 'checking' : health.data ? 'online' : 'offline'
  const text = isMockMode
    ? '예시 데이터로 보는 중'
    : state === 'online'
      ? '집 서버에 연결됨'
      : state === 'offline'
        ? '서버에 연결할 수 없어요'
        : '서버 확인 중'
  return (
    <p className={s.status} data-state={state} role="status" title={text}>
      <span className={s.dot} aria-hidden="true" />
      <span className={s.statusText}>{text}</span>
    </p>
  )
}

export function Layout() {
  const uploads = useUploads()
  const active = uploads.filter((u) => u.status === 'queued' || u.status === 'uploading').length
  const install = useInstallPrompt()

  return (
    <>
      <a className={s.skip} href="#main">
        본문으로 건너뛰기
      </a>
      {isMockMode && (
        <p className={s.mockNote}>
          예시 데이터로 보여주는 미리보기예요. 서버 없이 동작하고, 새로고침하면 처음 상태로
          돌아가요.
        </p>
      )}
      <div className={s.shell}>
        <header className={s.side}>
          <Link to="/" className={s.brand}>
            <span className={s.mark} aria-hidden="true" />
            home
          </Link>
          <nav className={s.nav} aria-label="주요 메뉴">
            <NavLink to="/" end className={s.navLink}>
              <LibraryIcon />
              보관함
            </NavLink>
            <NavLink to="/upload" className={s.navLink}>
              <UploadIcon />
              올리기
              {active > 0 && (
                <span className={s.badge} aria-label={`${active}개 올리는 중`}>
                  {active}
                </span>
              )}
            </NavLink>
          </nav>
          <div className={s.sideEnd}>
            {install && (
              <button
                type="button"
                className={`btn btn-small btn-quiet ${s.install}`}
                onClick={() => void install()}
              >
                <DownloadIcon size={16} />
                앱으로 설치
              </button>
            )}
            <ServerStatus />
          </div>
        </header>
        <main id="main" className={s.main}>
          <Outlet />
        </main>
      </div>
    </>
  )
}
