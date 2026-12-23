import { Dialog } from '@ark-ui/react/dialog'
import { Portal } from '@ark-ui/react/portal'
import { useEffect, useRef, useState } from 'react'
import { useT } from '../i18n'
import { formatBytes, formatDate } from '../lib/format'
import { useUploadQueue, useUploads } from '../upload-queue/context'
import { sameCase, type SameNameChoice, type UploadItem } from '../upload-queue/queue'
import { MediaThumb } from './MediaThumb'
import { LocalPreview } from './UploadList'
import s from './ReplaceDialog.module.css'
import ui from './ui/ui.module.css'

type Asking = UploadItem & { conflict: NonNullable<UploadItem['conflict']> }

/**
 * 올리려는 파일과 이름이 같은 파일이 이미 있을 때 어떻게 할지 묻는 창. 어느 화면에 있든 뜹니다.
 * 두 파일을 나란히 보여줍니다: 카메라 번호가 돌고 돌아 이름만 같은 다른 사진일 수 있기 때문입니다.
 */
export function ReplaceDialog() {
  const queue = useUploadQueue()
  const uploads = useUploads()
  const asking = uploads.filter((u): u is Asking => u.status === 'asking' && !!u.conflict)
  const item = asking.find((u) => !u.postponed)
  // 닫히는 애니메이션 동안에도 마지막 질문을 그대로 보여줍니다.
  const [last, setLast] = useState<Asking | undefined>(item)
  if (item && item !== last) setLast(item)
  const shown = item ?? last
  const primaryRef = useRef<HTMLButtonElement>(null)

  return (
    <Dialog.Root
      open={!!item}
      onOpenChange={(d) => !d.open && queue.postpone()}
      closeOnInteractOutside={false}
      lazyMount
      unmountOnExit
      initialFocusEl={() => primaryRef.current}
    >
      <Portal>
        <Dialog.Backdrop className={ui.backdrop} />
        <Dialog.Positioner className={ui.positioner}>
          <Dialog.Content className={`${ui.dialog} ${s.dialog}`}>
            {shown && (
              <Question
                key={shown.key}
                item={shown}
                others={
                  asking.filter((u) => u.key !== shown.key && sameCase(u.conflict, shown.conflict))
                    .length
                }
                primaryRef={primaryRef}
                onChoose={(choice, all) => queue.choose(shown.key, choice, all)}
              />
            )}
          </Dialog.Content>
        </Dialog.Positioner>
      </Portal>
    </Dialog.Root>
  )
}

function Question({
  item,
  others,
  primaryRef,
  onChoose,
}: {
  item: Asking
  /** 같은 경우라서 한 번에 정할 수 있는 다른 파일 수 */
  others: number
  primaryRef: React.RefObject<HTMLButtonElement | null>
  onChoose: (choice: SameNameChoice, all: boolean) => void
}) {
  const t = useT()
  const [all, setAll] = useState(false)
  const { media, kind, count } = item.conflict
  const different = kind === 'different'

  // 다음 파일로 넘어가면 누른 버튼이 새 버튼으로 바뀌므로, 키보드로 이어서 고를 수 있게 초점을 옮깁니다.
  useEffect(() => primaryRef.current?.focus(), [primaryRef])

  return (
    <>
      <Dialog.Title className={ui.dialogTitle}>{t('same.title')}</Dialog.Title>
      <p className={s.name}>{item.name}</p>
      <div className={s.pair}>
        <figure className={s.side}>
          <div className={s.thumb}>
            <MediaThumb media={media} />
          </div>
          <figcaption>
            <strong>{t('same.existing')}</strong>
            <span>{t('same.uploadedOn', { date: formatDate(media.createdAt) })}</span>
            <span>{formatBytes(media.size)}</span>
          </figcaption>
        </figure>
        <figure className={s.side}>
          <div className={s.thumb}>
            <LocalPreview item={item} />
          </div>
          <figcaption>
            <strong>{t('same.incoming')}</strong>
            <span>{t('same.now')}</span>
            <span>{formatBytes(item.size)}</span>
          </figcaption>
        </figure>
      </div>
      <Dialog.Description className={ui.dialogDesc}>
        <strong className={s.verdict} data-kind={kind}>
          {t(`same.${kind}`)}
        </strong>{' '}
        {t(`same.${kind}.replace`)}
        {count > 1 && ` ${t('same.count', { n: count })}`}
      </Dialog.Description>
      {!different && item.size < media.size / 2 && <p className={s.smaller}>{t('same.smaller')}</p>}
      {others > 0 && (
        <label className={s.all}>
          <input type="checkbox" checked={all} onChange={(e) => setAll(e.target.checked)} />
          {t('same.all', { n: others })}
        </label>
      )}
      <div className={`${ui.dialogActions} ${s.actions}`}>
        <button type="button" className="btn" onClick={() => onChoose('skip', all)}>
          {t('same.skip')}
        </button>
        <button
          type="button"
          ref={different ? primaryRef : undefined}
          className={`btn ${different ? 'btn-primary' : ''}`}
          onClick={() => onChoose('keep', all)}
        >
          {t('same.keep')}
        </button>
        <button
          type="button"
          ref={different ? undefined : primaryRef}
          className={`btn ${different ? '' : 'btn-primary'}`}
          onClick={() => onChoose('replace', all)}
        >
          {t('same.replace')}
        </button>
      </div>
    </>
  )
}
