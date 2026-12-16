import { Portal } from '@ark-ui/react/portal'
import { Tooltip } from '@ark-ui/react/tooltip'
import type { ReactElement } from 'react'
import s from './ui.module.css'

/**
 * 마우스를 올리거나 키보드로 초점을 주면 뜨는 작은 말풍선 (Ark UI Tooltip).
 * disabled 면 말풍선 없이 그대로 그립니다. 이름이 이미 보이는 버튼에는 쓰지 않습니다.
 */
export function Tip({
  label,
  children,
  side = 'bottom',
  disabled = false,
  triggerId,
}: {
  label: string
  children: ReactElement
  side?: 'top' | 'bottom' | 'left' | 'right'
  disabled?: boolean
  /** 다른 Ark 트리거(팝오버 등)와 같은 요소에 겹칠 때, 두 쪽이 같은 id 를 쓰도록 넘깁니다. */
  triggerId?: string
}) {
  if (disabled) return children
  return (
    <Tooltip.Root
      openDelay={250}
      closeDelay={50}
      positioning={{ placement: side, gutter: 8 }}
      lazyMount
      unmountOnExit
      ids={triggerId ? { trigger: triggerId } : undefined}
    >
      <Tooltip.Trigger asChild>{children}</Tooltip.Trigger>
      <Portal>
        <Tooltip.Positioner>
          <Tooltip.Content className={s.tip}>{label}</Tooltip.Content>
        </Tooltip.Positioner>
      </Portal>
    </Tooltip.Root>
  )
}
