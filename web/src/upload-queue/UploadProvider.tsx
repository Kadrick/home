import { useQueryClient } from '@tanstack/react-query'
import { useState, type ReactNode } from 'react'
import { api } from '../api'
import { UploadQueueContext } from './context'
import { UploadQueue } from './queue'

export function UploadProvider({ children }: { children: ReactNode }) {
  const queryClient = useQueryClient()
  const [queue] = useState(
    () =>
      new UploadQueue(api, () => {
        void queryClient.invalidateQueries({ queryKey: ['media'] })
      }),
  )
  return <UploadQueueContext.Provider value={queue}>{children}</UploadQueueContext.Provider>
}
