import { Toast, Toaster } from '@ark-ui/react/toast'
import { AlertIcon, CheckIcon, CloseIcon } from '../Icon'
import { useT } from '../../i18n'
import { toaster } from './toaster'
import s from './ui.module.css'

export function AppToaster() {
  const t = useT()
  return (
    <Toaster toaster={toaster} className={s.toaster}>
      {(toast) => (
        <Toast.Root className={s.toast} data-type={toast.type}>
          <span className={s.toastIcon} aria-hidden="true">
            {toast.type === 'error' ? <AlertIcon size={18} /> : <CheckIcon size={18} />}
          </span>
          <div className={s.toastBody}>
            <Toast.Title className={s.toastTitle}>{toast.title}</Toast.Title>
            {toast.description && (
              <Toast.Description className={s.toastDesc}>{toast.description}</Toast.Description>
            )}
          </div>
          {toast.action && (
            <Toast.ActionTrigger className={s.toastAction}>
              {toast.action.label}
            </Toast.ActionTrigger>
          )}
          <Toast.CloseTrigger className={s.toastClose} aria-label={t('common.close')}>
            <CloseIcon size={16} />
          </Toast.CloseTrigger>
        </Toast.Root>
      )}
    </Toaster>
  )
}
