import { createToaster } from '@ark-ui/react/toast'

/**
 * 화면 구석에 잠깐 뜨는 알림 (Ark UI Toast). 어디서든 toaster.create({...}) 로 띄웁니다.
 * 휴대폰은 아래 탭 막대 위, 넓은 화면은 오른쪽 아래.
 */
export const toaster = createToaster({
  placement: 'bottom-end',
  overlap: true,
  gap: 12,
  max: 4,
  duration: 4000,
})
