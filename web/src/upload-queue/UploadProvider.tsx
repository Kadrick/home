import { useQueryClient } from '@tanstack/react-query'
import { useState, type ReactNode } from 'react'
import { api } from '../api'
import { UploadQueueContext } from './context'
import { UploadQueue } from './queue'

export function UploadProvider({ children }: { children: ReactNode }) {
  const queryClient = useQueryClient()
  const [queue] = useState(
    () =>
      new UploadQueue(api, (_media, replaced) => {
        void queryClient.invalidateQueries({ queryKey: ['media'] })
        // 대치하면 옛 사진이 갤러리와 모델·태그의 사진 수에서도 빠집니다.
        if (replaced?.result !== 'replaced') return
        for (const key of ['gallery', 'people', 'tags']) {
          void queryClient.invalidateQueries({ queryKey: [key] })
        }
      }),
  )
  return <UploadQueueContext.Provider value={queue}>{children}</UploadQueueContext.Provider>
}
