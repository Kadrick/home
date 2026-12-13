import { useEffect, useState } from 'react'

/** Chrome/Edge/삼성 인터넷이 주는 설치 이벤트. 표준 타입에는 아직 없습니다. */
export interface BeforeInstallPromptEvent extends Event {
  prompt(): Promise<void>
  userChoice: Promise<{ outcome: 'accepted' | 'dismissed' }>
}

/**
 * "앱으로 설치" 버튼용. 브라우저가 설치를 제안할 수 있을 때만 install 함수를 줍니다.
 * iPhone Safari 는 이 이벤트가 없어서 공유 메뉴의 "홈 화면에 추가"로 설치합니다.
 */
export function useInstallPrompt(): (() => Promise<void>) | null {
  const [event, setEvent] = useState<BeforeInstallPromptEvent | null>(null)

  useEffect(() => {
    const onPrompt = (e: Event) => {
      e.preventDefault()
      setEvent(e as BeforeInstallPromptEvent)
    }
    const onInstalled = () => setEvent(null)
    window.addEventListener('beforeinstallprompt', onPrompt)
    window.addEventListener('appinstalled', onInstalled)
    return () => {
      window.removeEventListener('beforeinstallprompt', onPrompt)
      window.removeEventListener('appinstalled', onInstalled)
    }
  }, [])

  if (!event) return null
  return async () => {
    await event.prompt()
    await event.userChoice
    setEvent(null)
  }
}
