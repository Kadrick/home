import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { StrictMode } from 'react'
import { createRoot } from 'react-dom/client'
import { RouterProvider } from 'react-router'
import { router } from './router'
import '@fontsource-variable/pretendard/dynamic-subset.css'
import '@fontsource-variable/hahmlet/index.css'
import './styles/global.css'
import './styles/controls.css'
import { UploadProvider } from './upload-queue/UploadProvider'
import { registerServiceWorker } from './pwa/register'

const queryClient = new QueryClient({
  defaultOptions: {
    queries: { staleTime: 30_000, retry: 1, refetchOnWindowFocus: false },
  },
})

createRoot(document.getElementById('root')!).render(
  <StrictMode>
    <QueryClientProvider client={queryClient}>
      <UploadProvider>
        <RouterProvider router={router} />
      </UploadProvider>
    </QueryClientProvider>
  </StrictMode>,
)

registerServiceWorker()
