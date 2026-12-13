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
