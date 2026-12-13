import { Link } from 'react-router'
import p from './Page.module.css'

export function NotFoundPage() {
  return (
    <div className={p.page}>
      <title>찾을 수 없음 - 홈 미디어</title>
      <h1 className={p.title}>없는 화면이에요</h1>
      <p className={p.lede}>주소가 바뀌었거나 잘못 입력됐을 수 있어요.</p>
      <p style={{ marginTop: '1.5rem' }}>
        <Link to="/" className="btn">
          보관함으로 가기
        </Link>
      </p>
    </div>
  )
}
