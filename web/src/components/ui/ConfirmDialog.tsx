import { Dialog } from '@ark-ui/react/dialog'
import { Portal } from '@ark-ui/react/portal'
import { useRef, type ReactNode } from 'react'
import s from './ui.module.css'

/** 되돌릴 수 없는 일 전에 한 번 더 묻는 창 (Ark UI Dialog, role=alertdialog). 취소에 먼저 초점이 갑니다. */
export function ConfirmDialog({
  open,
  onOpenChange,
  title,
  description,
  confirmLabel,
  cancelLabel,
  onConfirm,
  busy = false,
  error,
  danger = true,
}: {
  open: boolean
  onOpenChange: (open: boolean) => void
  title: string
  description: ReactNode
  confirmLabel: string
  cancelLabel: string
  onConfirm: () => void
  busy?: boolean
  error?: string | null
  danger?: boolean
}) {
  const cancelRef = useRef<HTMLButtonElement>(null)
  return (
    <Dialog.Root
      open={open}
      onOpenChange={(d) => onOpenChange(d.open)}
      role="alertdialog"
      lazyMount
      unmountOnExit
      initialFocusEl={() => cancelRef.current}
    >
      <Portal>
        <Dialog.Backdrop className={s.backdrop} />
        <Dialog.Positioner className={s.positioner}>
          <Dialog.Content className={s.dialog}>
            <Dialog.Title className={s.dialogTitle}>{title}</Dialog.Title>
            <Dialog.Description className={s.dialogDesc}>{description}</Dialog.Description>
            {error && (
              <p className={s.dialogError} role="alert">
                {error}
              </p>
            )}
            <div className={s.dialogActions}>
              <Dialog.CloseTrigger ref={cancelRef} className="btn" disabled={busy}>
                {cancelLabel}
              </Dialog.CloseTrigger>
              <button
                type="button"
                className={`btn ${danger ? 'btn-danger' : 'btn-primary'}`}
                disabled={busy}
                onClick={onConfirm}
              >
                {confirmLabel}
              </button>
            </div>
          </Dialog.Content>
        </Dialog.Positioner>
      </Portal>
    </Dialog.Root>
  )
}
