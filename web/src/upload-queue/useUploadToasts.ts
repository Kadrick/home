import { useEffect, useRef } from 'react'
import { useNavigate } from 'react-router'
import { translate } from '../i18n'
import { toaster } from '../components/ui/toaster'
import { useUploads } from './context'
import { isActive } from './queue'

/**
 * 올리기가 끝나면 어느 화면에 있든 알림을 띄웁니다.
 * 실패한 파일은 하나씩, 한 묶음이 다 끝나면 "n개를 올렸어요" 한 번.
 */
export function useUploadToasts() {
  const uploads = useUploads()
  const navigate = useNavigate()
  const seen = useRef(new Map<string, string>())
  const doneInBatch = useRef(0)

  useEffect(() => {
    let active = 0
    for (const item of uploads) {
      const before = seen.current.get(item.key)
      if (before !== item.status) {
        if (item.status === 'done' && before && item.replaced?.result !== 'identical')
          doneInBatch.current += 1
        if (item.status === 'failed') {
          toaster.create({
            type: 'error',
            title: translate('toast.uploadFailed', { name: item.name }),
            description: item.error,
          })
        }
        seen.current.set(item.key, item.status)
      }
      if (isActive(item)) active += 1
    }
    if (active === 0 && doneInBatch.current > 0) {
      const n = doneInBatch.current
      doneInBatch.current = 0
      toaster.create({
        type: 'success',
        title: translate('toast.uploaded', { n }),
        action: { label: translate('toast.viewLibrary'), onClick: () => void navigate('/') },
      })
    }
  }, [uploads, navigate])
}
