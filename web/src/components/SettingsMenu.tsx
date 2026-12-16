import { Popover } from '@ark-ui/react/popover'
import { Portal } from '@ark-ui/react/portal'
import { useId } from 'react'
import { LANG_NAME, LANGS, setLang, useLang, useT } from '../i18n'
import { setThemePref, THEME_PREFS, useTheme, type ThemePref } from '../settings/theme'
import { MonitorIcon, MoonIcon, SettingsIcon, SunIcon } from './Icon'
import { Segmented } from './ui/Segmented'
import { Tip } from './ui/Tip'
import s from './ui/ui.module.css'

const THEME_ICON: Record<ThemePref, typeof SunIcon> = {
  system: MonitorIcon,
  light: SunIcon,
  dark: MoonIcon,
}

/**
 * 화면 테마와 언어를 고르는 작은 창 (Ark UI Popover).
 * 사이드바·휴대폰 위 막대·공개 갤러리 머리에서 같은 버튼을 씁니다.
 */
export function SettingsMenu({
  showLabel = false,
  placement = 'bottom-end',
  tipSide = 'bottom',
  className,
}: {
  showLabel?: boolean
  placement?: 'bottom-end' | 'right-end' | 'top-start'
  tipSide?: 'bottom' | 'right'
  className?: string
}) {
  const t = useT()
  const lang = useLang()
  const { pref } = useTheme()
  // 말풍선과 팝오버가 같은 버튼을 씁니다. id 가 어긋나면 팝오버가 자리를 못 찾습니다.
  const triggerId = `settings-trigger-${useId()}`

  return (
    <Popover.Root
      positioning={{ placement, gutter: 10 }}
      lazyMount
      unmountOnExit
      ids={{ trigger: triggerId }}
    >
      <Tip label={t('settings.title')} side={tipSide} disabled={showLabel} triggerId={triggerId}>
        <Popover.Trigger
          className={`${s.iconButton} ${showLabel ? s.iconButtonWide : ''} ${className ?? ''}`}
          aria-label={showLabel ? undefined : t('settings.title')}
        >
          <SettingsIcon size={18} />
          {showLabel && <span>{t('settings.title')}</span>}
        </Popover.Trigger>
      </Tip>
      <Portal>
        <Popover.Positioner>
          <Popover.Content className={s.popover}>
            <Popover.Title className={s.popoverTitle}>{t('settings.title')}</Popover.Title>
            <div className={s.field}>
              <span className={s.fieldLabel}>{t('settings.theme')}</span>
              <Segmented
                label={t('settings.theme')}
                value={pref}
                onChange={setThemePref}
                options={THEME_PREFS.map((p) => {
                  const Icon = THEME_ICON[p]
                  return {
                    value: p,
                    label: t(`theme.${p}`),
                    content: (
                      <>
                        <Icon size={15} />
                        <span>{t(`theme.${p}`)}</span>
                      </>
                    ),
                  }
                })}
              />
            </div>
            <div className={s.field}>
              <span className={s.fieldLabel}>{t('settings.language')}</span>
              <Segmented
                label={t('settings.language')}
                value={lang}
                onChange={setLang}
                options={LANGS.map((l) => ({ value: l, label: LANG_NAME[l] }))}
              />
            </div>
          </Popover.Content>
        </Popover.Positioner>
      </Portal>
    </Popover.Root>
  )
}
