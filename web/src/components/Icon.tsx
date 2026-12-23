import type { ReactNode } from 'react'
import type { MediaType } from '../api/types'

interface IconProps {
  size?: number
  className?: string
}

function base(size: number, className: string | undefined, children: ReactNode) {
  return (
    <svg
      className={className}
      width={size}
      height={size}
      viewBox="0 0 24 24"
      fill="none"
      stroke="currentColor"
      strokeWidth={1.8}
      strokeLinecap="round"
      strokeLinejoin="round"
      aria-hidden="true"
      focusable="false"
    >
      {children}
    </svg>
  )
}

export const FilmIcon = ({ size = 18, className }: IconProps) =>
  base(
    size,
    className,
    <>
      <rect x="3" y="4" width="18" height="16" rx="2" />
      <path d="M7 4v16M17 4v16M3 9h4M3 15h4M17 9h4M17 15h4" />
    </>,
  )

export const PhotoIcon = ({ size = 18, className }: IconProps) =>
  base(
    size,
    className,
    <>
      <rect x="3" y="4" width="18" height="16" rx="2" />
      <circle cx="9" cy="10" r="2" />
      <path d="m21 16-5-5-9 9" />
    </>,
  )

export const AudioIcon = ({ size = 18, className }: IconProps) =>
  base(
    size,
    className,
    <>
      <path d="M9 18V6l11-2v12" />
      <circle cx="6.5" cy="18" r="2.5" />
      <circle cx="17.5" cy="16" r="2.5" />
    </>,
  )

export const FileIcon = ({ size = 18, className }: IconProps) =>
  base(
    size,
    className,
    <>
      <path d="M14 3H7a2 2 0 0 0-2 2v14a2 2 0 0 0 2 2h10a2 2 0 0 0 2-2V8z" />
      <path d="M14 3v5h5" />
    </>,
  )

export const UploadIcon = ({ size = 18, className }: IconProps) =>
  base(
    size,
    className,
    <>
      <path d="M12 16V4M7 9l5-5 5 5" />
      <path d="M4 16v3a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2v-3" />
    </>,
  )

export const PlayIcon = ({ size = 18, className }: IconProps) => (
  <svg
    className={className}
    width={size}
    height={size}
    viewBox="0 0 24 24"
    aria-hidden="true"
    focusable="false"
  >
    <path
      d="M8 5.5v13a1 1 0 0 0 1.5.86l10.5-6.5a1 1 0 0 0 0-1.72L9.5 4.64A1 1 0 0 0 8 5.5z"
      fill="currentColor"
    />
  </svg>
)

export const PlusIcon = ({ size = 18, className }: IconProps) =>
  base(size, className, <path d="M12 5v14M5 12h14" />)

export const GridIcon = ({ size = 18, className }: IconProps) =>
  base(
    size,
    className,
    <>
      <rect x="4" y="4" width="7" height="7" rx="1.5" />
      <rect x="13" y="4" width="7" height="7" rx="1.5" />
      <rect x="4" y="13" width="7" height="7" rx="1.5" />
      <rect x="13" y="13" width="7" height="7" rx="1.5" />
    </>,
  )

export const ListIcon = ({ size = 18, className }: IconProps) =>
  base(size, className, <path d="M9 6h11M9 12h11M9 18h11M4.5 6h.01M4.5 12h.01M4.5 18h.01" />)

export const LibraryIcon = ({ size = 18, className }: IconProps) =>
  base(
    size,
    className,
    <>
      <rect x="3" y="5" width="18" height="14" rx="2" />
      <path d="M3 10h18M8 5v5M16 5v5" />
    </>,
  )

export const ChevronRightIcon = ({ size = 18, className }: IconProps) =>
  base(size, className, <path d="m9 18 6-6-6-6" />)

export const ChevronLeftIcon = ({ size = 18, className }: IconProps) =>
  base(size, className, <path d="m15 18-6-6 6-6" />)

export const DownloadIcon = ({ size = 18, className }: IconProps) =>
  base(
    size,
    className,
    <>
      <path d="M12 4v12M7 11l5 5 5-5" />
      <path d="M4 20h16" />
    </>,
  )

export const WandIcon = ({ size = 18, className }: IconProps) =>
  base(
    size,
    className,
    <>
      <path d="m4 20 11-11M13 7l2 2" />
      <path d="M17 3v3M15.5 4.5h3M20 9v2M19 10h2M10 3v2M9 4h2" />
    </>,
  )

/** 리터치: 반창고 */
export const RetouchIcon = ({ size = 18, className }: IconProps) =>
  base(
    size,
    className,
    <>
      <rect x="1.5" y="8" width="21" height="8" rx="4" transform="rotate(-45 12 12)" />
      <path d="M12 10v.01M14 12v.01M12 14v.01M10 12v.01" />
    </>,
  )

/** 배경에서 떼어 낸 인물 */
export const PersonIcon = ({ size = 18, className }: IconProps) =>
  base(
    size,
    className,
    <>
      <circle cx="12" cy="9" r="3.2" />
      <path d="M6 20.5c0-3.6 2.6-5.6 6-5.6s6 2 6 5.6" />
      <path d="M3 7V5a2 2 0 0 1 2-2h2M17 3h2a2 2 0 0 1 2 2v2" strokeDasharray="2.5 2" />
    </>,
  )

export const UndoIcon = ({ size = 18, className }: IconProps) =>
  base(size, className, <path d="M9 14 4 9l5-5M4 9h10a6 6 0 0 1 0 12h-3" />)

export const RedoIcon = ({ size = 18, className }: IconProps) =>
  base(size, className, <path d="m15 14 5-5-5-5M20 9H10a6 6 0 0 0 0 12h3" />)

export const SlidersIcon = ({ size = 18, className }: IconProps) =>
  base(
    size,
    className,
    <>
      <path d="M4 7h10M18 7h2M4 17h4M12 17h8" />
      <circle cx="16" cy="7" r="2" />
      <circle cx="10" cy="17" r="2" />
    </>,
  )

export const RotateLeftIcon = ({ size = 18, className }: IconProps) =>
  base(
    size,
    className,
    <>
      <path d="M4 4v5h5" />
      <path d="M4.6 13a8 8 0 1 0 1.9-6.9L4 9" />
    </>,
  )

export const RotateRightIcon = ({ size = 18, className }: IconProps) =>
  base(
    size,
    className,
    <>
      <path d="M20 4v5h-5" />
      <path d="M19.4 13a8 8 0 1 1-1.9-6.9L20 9" />
    </>,
  )

export const FlipIcon = ({ size = 18, className }: IconProps) =>
  base(
    size,
    className,
    <>
      <path d="M12 3v18" strokeDasharray="2 2.5" />
      <path d="M9 7 4 17h5zM15 7l5 10h-5z" />
    </>,
  )

export const CropIcon = ({ size = 18, className }: IconProps) =>
  base(size, className, <path d="M6 2v14a2 2 0 0 0 2 2h14M2 6h14a2 2 0 0 1 2 2v14" />)

/** 크기 바꾸기 (대각선 양쪽 화살표) */
export const ResizeIcon = ({ size = 18, className }: IconProps) =>
  base(size, className, <path d="M14 4h6v6M10 20H4v-6M20 4l-7 7M4 20l7-7" />)

/** 자로 잰 크기 */
export const RulerIcon = ({ size = 18, className }: IconProps) =>
  base(
    size,
    className,
    <>
      <rect x="2.5" y="7.5" width="19" height="9" rx="1.5" />
      <path d="M6.5 7.5v3M10.5 7.5v4.5M14.5 7.5v3M18.5 7.5v4.5" />
    </>,
  )

export const FrameIcon = ({ size = 18, className }: IconProps) =>
  base(
    size,
    className,
    <>
      <rect x="3" y="3" width="18" height="18" rx="1.5" />
      <rect x="6" y="6" width="12" height="9" />
      <path d="M8 18h8" />
    </>,
  )

export const CameraIcon = ({ size = 18, className }: IconProps) =>
  base(
    size,
    className,
    <>
      <path d="M4 8.5A1.5 1.5 0 0 1 5.5 7h2.2l1.4-2h5.8l1.4 2h2.2A1.5 1.5 0 0 1 20 8.5v9a1.5 1.5 0 0 1-1.5 1.5h-13A1.5 1.5 0 0 1 4 17.5z" />
      <circle cx="12" cy="13" r="3.5" />
    </>,
  )

export function TypeIcon({ type, ...props }: IconProps & { type: MediaType }) {
  switch (type) {
    case 'video':
      return <FilmIcon {...props} />
    case 'image':
      return <PhotoIcon {...props} />
    case 'audio':
      return <AudioIcon {...props} />
    default:
      return <FileIcon {...props} />
  }
}

export const GalleryIcon = ({ size = 18, className }: IconProps) =>
  base(
    size,
    className,
    <>
      <rect x="3" y="3" width="8" height="10" rx="1.5" />
      <rect x="13" y="3" width="8" height="6" rx="1.5" />
      <rect x="3" y="15" width="8" height="6" rx="1.5" />
      <rect x="13" y="11" width="8" height="10" rx="1.5" />
    </>,
  )

export const PeopleIcon = ({ size = 18, className }: IconProps) =>
  base(
    size,
    className,
    <>
      <circle cx="9" cy="8" r="3.5" />
      <path d="M2.5 20c.6-3.6 3.2-5.5 6.5-5.5s5.9 1.9 6.5 5.5" />
      <path d="M15.5 4.8a3.5 3.5 0 0 1 0 6.4M18 14.8c2 .7 3.2 2.4 3.5 5.2" />
    </>,
  )

export const SunIcon = ({ size = 18, className }: IconProps) =>
  base(
    size,
    className,
    <>
      <circle cx="12" cy="12" r="4" />
      <path d="M12 2v2M12 20v2M4.9 4.9l1.4 1.4M17.7 17.7l1.4 1.4M2 12h2M20 12h2M4.9 19.1l1.4-1.4M17.7 6.3l1.4-1.4" />
    </>,
  )

export const MoonIcon = ({ size = 18, className }: IconProps) =>
  base(size, className, <path d="M20 14.5A8 8 0 0 1 9.5 4a8 8 0 1 0 10.5 10.5z" />)

export const MonitorIcon = ({ size = 18, className }: IconProps) =>
  base(
    size,
    className,
    <>
      <rect x="3" y="4" width="18" height="12" rx="2" />
      <path d="M8 20h8M12 16v4" />
    </>,
  )

export const GlobeIcon = ({ size = 18, className }: IconProps) =>
  base(
    size,
    className,
    <>
      <circle cx="12" cy="12" r="9" />
      <path d="M3 12h18M12 3a14 14 0 0 1 0 18M12 3a14 14 0 0 0 0 18" />
    </>,
  )

export const ServerIcon = ({ size = 18, className }: IconProps) =>
  base(
    size,
    className,
    <>
      <rect x="3" y="4" width="18" height="7" rx="2" />
      <rect x="3" y="13" width="18" height="7" rx="2" />
      <path d="M7 7.5h.01M7 16.5h.01M11 7.5h6M11 16.5h6" />
    </>,
  )

export const SidebarIcon = ({ size = 18, className }: IconProps) =>
  base(
    size,
    className,
    <>
      <rect x="3" y="4" width="18" height="16" rx="2" />
      <path d="M9 4v16" />
    </>,
  )

export const SettingsIcon = ({ size = 18, className }: IconProps) =>
  base(
    size,
    className,
    <>
      <path d="M4 6h10M18 6h2M4 12h4M12 12h8M4 18h12M20 18h0" />
      <circle cx="16" cy="6" r="2" />
      <circle cx="10" cy="12" r="2" />
      <circle cx="18" cy="18" r="2" />
    </>,
  )

export const TrashIcon = ({ size = 18, className }: IconProps) =>
  base(
    size,
    className,
    <>
      <path d="M4 7h16M10 11v6M14 11v6" />
      <path d="M6 7l1 12a2 2 0 0 0 2 2h6a2 2 0 0 0 2-2l1-12M9 7V4h6v3" />
    </>,
  )

export const CloseIcon = ({ size = 18, className }: IconProps) =>
  base(size, className, <path d="M6 6l12 12M18 6 6 18" />)

export const CheckIcon = ({ size = 18, className }: IconProps) =>
  base(size, className, <path d="m5 12 5 5 9-10" />)

export const AlertIcon = ({ size = 18, className }: IconProps) =>
  base(
    size,
    className,
    <>
      <circle cx="12" cy="12" r="9" />
      <path d="M12 7.5v5.5M12 16.5h.01" />
    </>,
  )

export const ImageSmallIcon = ({ size = 18, className }: IconProps) =>
  base(size, className, <rect x="7" y="7" width="10" height="10" rx="1.5" />)

export const ImageLargeIcon = ({ size = 18, className }: IconProps) =>
  base(size, className, <rect x="3" y="3" width="18" height="18" rx="2" />)

export const LockIcon = ({ size = 18, className }: IconProps) =>
  base(
    size,
    className,
    <>
      <rect x="5" y="11" width="14" height="9" rx="2" />
      <path d="M8 11V8a4 4 0 0 1 8 0v3" />
    </>,
  )
