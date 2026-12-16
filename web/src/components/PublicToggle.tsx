import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Switch } from '@ark-ui/react/switch'
import { useState } from 'react'
import { Link } from 'react-router'
import { api, ApiError, type Media } from '../api'
import { useT } from '../i18n'
import { toaster } from './ui/toaster'
import s from './PublicToggle.module.css'

/**
 * 사진을 공개 갤러리에 올리거나 내리는 스위치. 사진에만 보입니다.
 * 공개 서버에는 원본 대신 위치 정보를 지운 사본만 나갑니다.
 */
export function PublicToggle({ media }: { media: Media }) {
  const t = useT()
  const queryClient = useQueryClient()
  const queryKey = ['media', 'public', media.id]
  // 공개를 취소한 직후에만 캐시 안내를 보여 줍니다.
  const [justHidden, setJustHidden] = useState(false)

  const status = useQuery({
    queryKey,
    queryFn: ({ signal }) => api.getPublic(media.id, signal),
  })
  const change = useMutation({
    mutationFn: (value: boolean) => api.setPublic(media.id, value),
    onSuccess: (data, value) => {
      queryClient.setQueryData(queryKey, data)
      void queryClient.invalidateQueries({ queryKey: ['gallery'] })
      setJustHidden(!value)
      toaster.create({ type: 'success', title: t(value ? 'toast.published' : 'toast.unpublished') })
    },
  })

  // 공개 기능이 없는 서버(404)면 스위치를 숨깁니다.
  if (status.error instanceof ApiError && status.error.status === 404) return null

  const isPublic = status.data?.public ?? false
  const busy = status.isPending || change.isPending
  const notPublishable = change.error instanceof ApiError && change.error.code === 'not_publishable'

  let note: string
  if (change.isPending) note = t(change.variables ? 'public.publishing' : 'public.unpublishing')
  else if (status.isPending) note = t('public.checking')
  else if (isPublic) note = t('public.on')
  else note = t('public.off')

  return (
    <section className={s.box} aria-label={t('public.title')}>
      <Switch.Root
        className={s.row}
        checked={isPublic}
        disabled={busy || status.isError}
        onCheckedChange={(d) => change.mutate(d.checked)}
      >
        <div>
          <Switch.Label className={s.title}>{t('public.title')}</Switch.Label>
          <p className={s.note} aria-live="polite">
            {note}
          </p>
        </div>
        <Switch.Control className={s.switch}>
          <Switch.Thumb className={s.knob} />
        </Switch.Control>
        <Switch.HiddenInput role="switch" />
      </Switch.Root>

      {status.isError && (
        <p className={s.error}>
          {t('public.loadFailed')}{' '}
          <button type="button" className={s.retry} onClick={() => void status.refetch()}>
            {t('common.retry')}
          </button>
        </p>
      )}
      {notPublishable && <p className={s.error}>{t('public.notPublishable')}</p>}
      {change.isError && !notPublishable && <p className={s.error}>{t('public.changeFailed')}</p>}
      {isPublic && !change.isPending && (
        <Link to={`/gallery/photo/${encodeURIComponent(media.id)}`} className={s.link}>
          {t('public.viewInGallery')}
        </Link>
      )}
      {justHidden && !change.isPending && <p className={s.note}>{t('public.cacheNote')}</p>}
    </section>
  )
}
