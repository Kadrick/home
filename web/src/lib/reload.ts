import { isMockMode } from '../api'

/** 서버가 바뀐 뒤 새 화면을 받습니다. 목업은 새로고침하면 처음 상태로 돌아가서 그대로 둡니다. */
export function reloadPage() {
  if (!isMockMode) window.location.reload()
}
