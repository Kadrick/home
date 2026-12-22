import { createBrowserRouter, createHashRouter, type RouteObject } from 'react-router'
import { Layout } from './components/Layout'
import { EditPage } from './pages/EditPage'
import { LibraryPage } from './pages/LibraryPage'
import { MediaPage } from './pages/MediaPage'
import { NotFoundPage } from './pages/NotFoundPage'
import { PeoplePage } from './pages/PeoplePage'
import { ServerPage } from './pages/ServerPage'
import { UploadPage } from './pages/UploadPage'
import type { SiteInfo } from './api'
import { GalleryNotFound } from './gallery/GalleryNotFound'
import { galleryRoute } from './gallery/routes'

export const routes: RouteObject[] = [
  {
    element: <Layout />,
    children: [
      { index: true, element: <LibraryPage /> },
      { path: 'upload', element: <UploadPage /> },
      { path: 'media/:id', element: <MediaPage /> },
      { path: 'media/:id/edit', element: <EditPage /> },
      { path: 'people', element: <PeoplePage /> },
      { path: 'server', element: <ServerPage /> },
      { path: '*', element: <NotFoundPage /> },
    ],
  },
  // 방문자에게 보이는 공개 갤러리를 관리 화면에서 미리 봅니다.
  galleryRoute('gallery', true),
]

/** 공개 서버(GET /api/site 가 public)에서 쓰는 보기 전용 화면. 올리기·관리 화면은 없습니다. */
export const publicRoutes: RouteObject[] = [
  galleryRoute('/', false),
  { path: '*', element: <GalleryNotFound /> },
]

// 정적 미리보기 빌드는 서버의 SPA fallback 이 없어서 해시 주소(#/upload)를 씁니다.
const createRouter = import.meta.env.MODE === 'preview' ? createHashRouter : createBrowserRouter

type SiteMode = SiteInfo['mode']

const routers = new Map<SiteMode, ReturnType<typeof createRouter>>()

/** 서버 종류에 맞는 라우터. 한 번 만든 것은 다시 씁니다. */
export function getRouter(mode: SiteMode) {
  let router = routers.get(mode)
  if (!router) {
    router = createRouter(mode === 'public' ? publicRoutes : routes)
    routers.set(mode, router)
  }
  return router
}
