import { useQuery } from '@tanstack/react-query'
import { AnimatePresence, motion } from 'motion/react'
import type { ComponentType } from 'react'
import { Link, NavLink, Outlet, useLocation } from 'react-router'
import { api, isMockMode } from '../api'
import { useT, type MessageKey } from '../i18n'
import { useMediaQuery, DESKTOP_QUERY, SIDEBAR_QUERY } from '../lib/useMediaQuery'
import { useAnswersUpload } from '../lib/useImportAnswers'
import { useStoredState } from '../lib/useStoredState'
import { useUploads } from '../upload-queue/context'
import { isActive } from '../upload-queue/queue'
import { useUploadToasts } from '../upload-queue/useUploadToasts'
import { useInstallPrompt } from '../pwa/useInstallPrompt'
import {
  DownloadIcon,
  GalleryIcon,
  LibraryIcon,
  PeopleIcon,
  ServerIcon,
  SidebarIcon,
  UploadIcon,
} from './Icon'
import { ReplaceDialog } from './ReplaceDialog'
import { SettingsMenu } from './SettingsMenu'
import { Tip } from './ui/Tip'
import ui from './ui/ui.module.css'
import s from './Layout.module.css'

/** 사이드바 너비(px). 접으면 아이콘만 남습니다. */
const SIDE_OPEN = 248
const SIDE_CLOSED = 76
const SIDE_STATES = ['open', 'closed'] as const
const spring = { type: 'spring', stiffness: 420, damping: 40, mass: 0.9 } as const
const fade = { duration: 0.12 }

function ServerStatus({ compact }: { compact: boolean }) {
  const t = useT()
  const health = useQuery({
    queryKey: ['health'],
    queryFn: ({ signal }) => api.health(signal),
    refetchInterval: 30_000,
    staleTime: 0,
  })
  const state = health.data === undefined ? 'checking' : health.data ? 'online' : 'offline'
  const text = t(isMockMode ? 'status.mock' : (`status.${state}` as const))
  return (
    <Tip label={text} side="right" disabled={!compact}>
      <p
        className={s.status}
        data-state={state}
        data-compact={compact || undefined}
        role="status"
        tabIndex={compact ? 0 : undefined}
      >
        <span className={s.dot} aria-hidden="true" />
        <span className={s.statusText}>{text}</span>
      </p>
    </Tip>
  )
}

interface NavItem {
  to: string
  label: MessageKey
  icon: ComponentType<{ size?: number }>
  end?: boolean
}

const NAV: NavItem[] = [
  { to: '/', label: 'nav.library', icon: LibraryIcon, end: true },
  { to: '/upload', label: 'nav.upload', icon: UploadIcon },
  { to: '/people', label: 'nav.people', icon: PeopleIcon },
  { to: '/gallery', label: 'nav.gallery', icon: GalleryIcon },
  { to: '/server', label: 'nav.server', icon: ServerIcon },
]

/**
 * 앱 껍데기.
 *   휴대폰(48rem 미만): 위 막대(이름·서버 상태·설정) + 엄지가 닿는 아래 탭 막대
 *   태블릿(48~80rem): 왼쪽 아이콘 막대. 이름은 말풍선으로
 *   데스크톱(80rem~): 왼쪽 사이드바. 접으면 아이콘 막대가 되고, 그 상태를 기억합니다.
 */
export function Layout() {
  const t = useT()
  const location = useLocation()
  const uploads = useUploads()
  useUploadToasts()
  const answers = useAnswersUpload()
  const active = uploads.filter(isActive).length
  const install = useInstallPrompt()
  const hasSidebar = useMediaQuery(SIDEBAR_QUERY)
  const desktop = useMediaQuery(DESKTOP_QUERY)
  const [side, setSide] = useStoredState('home-sidebar', 'open', SIDE_STATES)
  const rail = hasSidebar && (!desktop || side === 'closed')
  const expanded = hasSidebar && !rail

  return (
    <>
      <a className={s.skip} href="#main">
        {t('nav.skip')}
      </a>
      <div className={s.shell} data-rail={rail || undefined}>
        <motion.header
          className={s.side}
          initial={false}
          animate={hasSidebar ? { width: rail ? SIDE_CLOSED : SIDE_OPEN } : undefined}
          style={hasSidebar ? undefined : { width: 'auto' }}
          transition={spring}
        >
          <div className={s.top}>
            <Link to="/" className={s.brand} aria-label={rail ? 'home' : undefined}>
              <span className={s.mark} aria-hidden="true" />
              <AnimatePresence initial={false}>
                {!rail && (
                  <motion.span
                    key="name"
                    className={s.brandName}
                    initial={{ opacity: 0, x: -6 }}
                    animate={{ opacity: 1, x: 0 }}
                    exit={{ opacity: 0, x: -6, transition: fade }}
                  >
                    home
                  </motion.span>
                )}
              </AnimatePresence>
            </Link>
            {desktop && (
              <Tip label={t(rail ? 'nav.expand' : 'nav.collapse')} side="right">
                <button
                  type="button"
                  className={s.collapse}
                  aria-label={t(rail ? 'nav.expand' : 'nav.collapse')}
                  aria-expanded={!rail}
                  onClick={() => setSide(rail ? 'open' : 'closed')}
                >
                  <SidebarIcon />
                </button>
              </Tip>
            )}
          </div>

          <nav className={s.nav} aria-label={t('nav.menu')}>
            {NAV.map(({ to, label, icon: Icon, end }) => {
              const name = t(label)
              const badge = to === '/upload' && active > 0
              return (
                <Tip key={to} label={name} side="right" disabled={!rail}>
                  <NavLink
                    to={to}
                    end={end}
                    className={s.navLink}
                    aria-label={rail ? name : undefined}
                  >
                    {({ isActive }) => (
                      <>
                        {isActive && (
                          <motion.span
                            layoutId="nav-active"
                            className={s.activePill}
                            transition={spring}
                          />
                        )}
                        <span className={s.navIcon}>
                          <Icon />
                          {badge && rail && <span className={s.badgeDot} aria-hidden="true" />}
                        </span>
                        <AnimatePresence initial={false}>
                          {!rail && (
                            <motion.span
                              key="label"
                              className={s.navLabel}
                              initial={{ opacity: 0, x: -6 }}
                              animate={{ opacity: 1, x: 0 }}
                              exit={{ opacity: 0, x: -6, transition: fade }}
                            >
                              {name}
                            </motion.span>
                          )}
                        </AnimatePresence>
                        {badge && !rail && (
                          <span className={s.badge} aria-label={t('nav.uploading', { n: active })}>
                            {active}
                          </span>
                        )}
                      </>
                    )}
                  </NavLink>
                </Tip>
              )
            })}
          </nav>

          <div className={s.sideEnd}>
            {install && (
              <Tip label={t('nav.install')} side="right" disabled={!rail}>
                <button
                  type="button"
                  className={`${ui.iconButton} ${expanded ? ui.iconButtonWide : ''}`}
                  aria-label={rail ? t('nav.install') : undefined}
                  onClick={() => void install()}
                >
                  <DownloadIcon size={18} />
                  {!rail && <span className={s.installLabel}>{t('nav.install')}</span>}
                </button>
              </Tip>
            )}
            <SettingsMenu
              showLabel={expanded}
              placement={hasSidebar ? 'right-end' : 'bottom-end'}
              tipSide={hasSidebar ? 'right' : 'bottom'}
            />
            <ServerStatus compact={!expanded} />
          </div>
        </motion.header>
        <main id="main" className={s.main}>
          {isMockMode && <p className={s.mockNote}>{t('nav.mockNote')}</p>}
          {/* 화면이 바뀔 때 살짝 떠오르며 나타납니다. 같은 화면 안의 필터 변경(?type=)에는 움직이지 않습니다. */}
          <div key={location.pathname} className={s.pageIn}>
            <Outlet context={answers} />
          </div>
        </main>
      </div>
      <ReplaceDialog />
    </>
  )
}
