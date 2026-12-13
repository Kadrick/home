import { createBrowserRouter, createHashRouter, type RouteObject } from 'react-router'
import { Layout } from './components/Layout'
import { EditPage } from './pages/EditPage'
import { LibraryPage } from './pages/LibraryPage'
import { MediaPage } from './pages/MediaPage'
import { NotFoundPage } from './pages/NotFoundPage'
import { UploadPage } from './pages/UploadPage'

export const routes: RouteObject[] = [
  {
    element: <Layout />,
    children: [
      { index: true, element: <LibraryPage /> },
      { path: 'upload', element: <UploadPage /> },
      { path: 'media/:id', element: <MediaPage /> },
      { path: 'media/:id/edit', element: <EditPage /> },
      { path: '*', element: <NotFoundPage /> },
    ],
  },
]

// 정적 미리보기 빌드는 서버의 SPA fallback 이 없어서 해시 주소(#/upload)를 씁니다.
export const router =
  import.meta.env.MODE === 'preview' ? createHashRouter(routes) : createBrowserRouter(routes)
