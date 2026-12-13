import { createContext, useContext, useSyncExternalStore } from 'react'
import type { UploadItem, UploadQueue } from './queue'

export const UploadQueueContext = createContext<UploadQueue | null>(null)

export function useUploadQueue(): UploadQueue {
  const queue = useContext(UploadQueueContext)
  if (!queue) throw new Error('useUploadQueue must be used inside UploadProvider')
  return queue
}

export function useUploads(): UploadItem[] {
  const queue = useUploadQueue()
  return useSyncExternalStore(queue.subscribe, queue.getSnapshot)
}
