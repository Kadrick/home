import type { RouteObject } from 'react-router'
import { GalleryPage } from './GalleryPage'
import { PhotoViewer } from './PhotoViewer'

/** 갤러리 화면 묶음. 공개 서버에서는 "/", 관리 화면에서는 "/gallery" 에 붙입니다. */
export function galleryRoute(path: string, preview: boolean): RouteObject {
  return {
    path,
    element: <GalleryPage preview={preview} />,
    children: [{ path: 'photo/:id', element: <PhotoViewer /> }],
  }
}
