import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { MotionConfig } from 'motion/react'
import { StrictMode } from 'react'
import { createRoot } from 'react-dom/client'
import { App } from './App'
import '@fontsource-variable/pretendard/dynamic-subset.css'
import '@fontsource-variable/hahmlet/index.css'
import './styles/global.css'
import './styles/controls.css'
// 저장된 테마를 적용합니다 (index.html 의 첫 그리기용 스크립트를 이어받음).
import './settings/theme'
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
        {/* 운영체제에서 '동작 줄이기'를 켜면 움직임 대신 바로 바뀝니다. */}
        <MotionConfig reducedMotion="user">
          <App />
        </MotionConfig>
      </UploadProvider>
    </QueryClientProvider>
  </StrictMode>,
)

registerServiceWorker()
