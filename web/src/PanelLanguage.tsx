import { useI18n } from '@/i18n'
import { SearchSelect } from '@/components/ui/combobox'

export function PanelLanguage() {
  const { t, language, setLanguage } = useI18n()
  return (
    <SearchSelect
      full
      label={t('Panel dili')}
      value={language}
      onChange={setLanguage}
      options={[
        { value: 'en', label: 'English', aliases: 'İngilizce English en' },
        { value: 'tr', label: 'Türkçe', aliases: 'Turkish Türkçe tr' },
      ]}
    />
  )
}
