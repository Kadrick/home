import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useEffect, useState } from 'react'
import { useOutletContext } from 'react-router'
import { api, type AnswersFile } from '../api'
import { toaster } from '../components/ui/toaster'
import { useUploads } from '../upload-queue/context'
import { isActive } from '../upload-queue/queue'

export const ADJUST_STATUS_KEY = ['auto-adjust-status']

/** 보정값 파일을 서버로 보냅니다. 서버가 같은 사진을 찾아 붙입니다. */
export function useImportAnswers() {
  const client = useQueryClient()
  return useMutation({
    mutationFn: (file: AnswersFile) => api.importAnswers(file),
    onError: (err) => toaster.create({ type: 'error', title: err.message }),
    onSettled: () => client.invalidateQueries({ queryKey: ADJUST_STATUS_KEY }),
  })
}

/**
 * 올리기 화면의 보정값. 사진을 다 올린 뒤에 보냅니다. 서버가 같은 사진을 찾아야 하기 때문입니다.
 * 기다리는 동안 다른 화면으로 가도 잊지 않게 Layout 이 들고 있습니다.
 */
export function useAnswersUpload() {
  const uploading = useUploads().some(isActive)
  const importing = useImportAnswers()
  const send = importing.mutate
  const [waiting, setWaiting] = useState<AnswersFile | null>(null)
  useEffect(() => {
    if (waiting && !uploading) send(waiting, { onSettled: () => setWaiting(null) })
  }, [waiting, uploading, send])
  return { importing, waiting: waiting !== null && uploading, add: setWaiting }
}

/** Layout 안의 화면에서 useAnswersUpload 를 꺼내 씁니다. */
export const useAnswersUploadContext = () => useOutletContext<ReturnType<typeof useAnswersUpload>>()
