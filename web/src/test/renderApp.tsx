import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render } from '@testing-library/react'
import { createMemoryRouter, RouterProvider, type RouteObject } from 'react-router'
import type { MediaApi } from '../api/types'
import { routes } from '../router'
import { AppToaster } from '../components/ui/AppToaster'
import { UploadQueueContext } from '../upload-queue/context'
import { UploadQueue } from '../upload-queue/queue'

/** 실제 라우트 전체를 메모리 라우터로 띄웁니다. api 는 테스트 파일에서 vi.mock 으로 바꿔 넣습니다. */
export function renderApp(api: MediaApi, path = '/', routeList: RouteObject[] = routes) {
  const queryClient = new QueryClient({
    defaultOptions: { queries: { retry: false, staleTime: Infinity } },
  })
  const queue = new UploadQueue(api, () => {
    void queryClient.invalidateQueries({ queryKey: ['media'] })
  })
  const router = createMemoryRouter(routeList, { initialEntries: [path] })
  const utils = render(
    <QueryClientProvider client={queryClient}>
      <UploadQueueContext.Provider value={queue}>
        <RouterProvider router={router} />
        <AppToaster />
      </UploadQueueContext.Provider>
    </QueryClientProvider>,
  )
  return { ...utils, router, queue, queryClient }
}
