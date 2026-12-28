import { useEffect, useState } from 'react'
import { Check, Copy, Monitor, Server } from 'lucide-react'
import { Button } from '@/components/ui/button'
import { Dialog, DialogContent, DialogDescription, DialogTitle, DialogTrigger } from '@/components/ui/dialog'
import { useI18n } from './i18n'

const clients = ['Codex', 'Claude Code', 'Claude Desktop'] as const
type Client = (typeof clients)[number]

// Only the installed app sets this UI hint. Never build commands from page URLs or user data.
const mac = 'findASOMac' in window && window.findASOMac === true
const name = mac ? 'findaso-mac' : 'findaso'
const command = mac ? '/Applications/FindASO.app/Contents/MacOS/findaso-core' : 'docker'
declare const __FINDASO_PROJECT__: string
const args = mac ? ['desktop-mcp'] : ['compose', '-p', __FINDASO_PROJECT__, 'exec', '-T', 'app', '/findaso', 'mcp']
const executable = !mac && navigator.platform.startsWith('Mac') ? '/usr/local/bin/docker' : command
const toml = `[mcp_servers.${name}]
command = ${JSON.stringify(executable)}
args = ${JSON.stringify(args)}`

function instructions(client: Client) {
  if (client === 'Claude Desktop') {
    return `{
  "mcpServers": {
    "${name}": {
      "command": ${JSON.stringify(executable)},
      "args": ${JSON.stringify(args)}
    }
  }
}`
  }
  const add = client === 'Codex' ? 'codex mcp add' : 'claude mcp add --transport stdio --scope local'
  return [add, name, '--', command, ...args].join(' ')
}

function Snippet({ label, text, question = false }: { label: string; text: string; question?: boolean }) {
  const { t } = useI18n()
  const [state, setState] = useState<'idle' | 'copied' | 'manual'>('idle')
  useEffect(() => {
    if (state !== 'copied') return
    const timer = window.setTimeout(() => setState('idle'), 2200)
    return () => window.clearTimeout(timer)
  }, [state])
  if (state === 'manual') {
    return (
      <div className="mt-2">
        <textarea
          autoFocus
          readOnly
          dir="ltr"
          className="block w-full rounded-lg border bg-slate-50 p-3 font-mono text-xs leading-5"
          rows={Math.max(3, text.split('\n').length)}
          aria-label={label}
          onFocus={(e) => e.currentTarget.select()}
          value={text}
        />
        <p role="alert" className="mt-1 text-xs text-amber-800">
          {t('Seçili metni ⌘C veya Ctrl+C ile kopyalayın.')}
        </p>
      </div>
    )
  }
  async function copy() {
    try {
      await navigator.clipboard.writeText(text)
      setState('copied')
    } catch {
      setState('manual')
    }
  }
  return (
    <div className="mt-2 overflow-hidden rounded-lg border border-slate-200 bg-slate-50">
      <pre
        dir="ltr"
        className={`select-text whitespace-pre-wrap [overflow-wrap:anywhere] p-3 pb-1 text-slate-800 ${question ? 'font-sans text-sm' : 'text-xs leading-5'}`}
      >
        {text}
      </pre>
      <div className="flex flex-wrap items-center justify-end gap-1 px-2 pb-1.5">
        <Button
          type="button"
          variant="ghost"
          size="sm"
          className="text-xs text-primary"
          onClick={copy}
          aria-live="polite"
        >
          {state === 'copied' ? (
            <>
              <Check />
              {t('Kopyalandı')}
            </>
          ) : (
            <>
              <Copy />
              {label}
            </>
          )}
        </Button>
      </div>
    </div>
  )
}

function SetupSteps({ client }: { client: Client }) {
  const { t } = useI18n()
  const desktop = client === 'Claude Desktop'
  return (
    <div className="space-y-4 text-[13px] leading-5 text-slate-600">
      <div>
        <h3 className="mb-1 font-bold text-sm text-slate-900">1. {t('Bağlantıyı ekleyin')}</h3>
        <p className="mb-1">{t('“{name}” zaten ekliyse doğrudan 2. adıma geçin.', { name })}</p>
        <p>
          {desktop
            ? t('Claude Desktop’ta Settings → Developer → Edit Config yolunu açın.')
            : client === 'Codex'
              ? t('Terminal’i açın ve bu komutu çalıştırın.')
              : t(
                  'Terminal’de projenizin klasörüne gidip komutu çalıştırın. Bağlantı yalnızca o projede çalışır.',
                )}
        </p>
        {desktop && (
          <p className="mt-1">
            {t(
              'Boş dosyaya metnin tamamını yapıştırın. Doluysa ayarlarınızı koruyun. mcpServers varsa içine yalnızca “{name}” kaydını ekleyin. Yoksa mcpServers bölümünü ana düzeye ekleyin. Kaydedin.',
              { name },
            )}
          </p>
        )}
        <Snippet label={desktop ? t('Ayarları kopyala') : t('Komutu kopyala')} text={instructions(client)} />
        {client === 'Codex' && (
          <details className="mt-2">
            <summary className="cursor-pointer font-semibold text-primary">{t('Codex komutu yoksa')}</summary>
            <p className="mt-2">
              {t(
                'Aşağıdaki bölümü ~/.codex/config.toml dosyasına ekleyip kaydedin. Diğer ayarlarınızı koruyun.',
              )}
            </p>
            <Snippet label={t('Ayarları kopyala')} text={toml} />
          </details>
        )}
      </div>
      <div>
        <h3 className="mb-1 font-bold text-sm text-slate-900">2. {t('Bağlantıyı deneyin')}</h3>
        <p>
          {desktop
            ? t('Claude Desktop’tan tamamen çıkıp tekrar açın. Yeni sohbette şunu sorun.')
            : client === 'Claude Code'
              ? t('Aynı proje klasöründe yeni bir Claude Code oturumu açın ve şunu sorun.')
              : t('Codex’te yeni bir sohbet açın ve şunu sorun.')}
        </p>
        <Snippet
          label={t('Soruyu kopyala')}
          question
          text={t('{name} bağlantısında system_status aracını çalıştır. FindASO kullanıma hazır mı?', { name })}
        />
        <p className="mt-2">{t('Durum bilgisi gelirse bağlantı çalışıyor. Bu deneme veri değiştirmez.')}</p>
      </div>
      <details className="space-y-1 border-t pt-3">
        <summary className="cursor-pointer font-semibold text-primary">{t('Bağlanamıyor musunuz?')}</summary>
        <p>
          {mac
            ? t(
                'FindASO.app, Uygulamalar klasöründe olmalı. Başka bir klasöre kurduysanız örnekteki /Applications/FindASO.app yolunu değiştirin.',
              )
            : t(
                'Docker’ın çalıştığını ve -p sonrasındaki adın kullandığınız Compose projesiyle eşleştiğini kontrol edin.',
              )}
        </p>
        {!mac && (
          <p>
            {t(
              'Docker bulunamazsa Terminal’de command -v docker çalıştırın ve çıkan tam yolu yapılandırmada kullanın.',
            )}
          </p>
        )}
      </details>
    </div>
  )
}

function SetupContent() {
  const { t } = useI18n()
  const [client, select] = useState<Client>('Codex')
  return (
    <>
      <div className="pr-6">
        <DialogTitle className="text-xl">{t('Claude veya Codex’i bağlayın')}</DialogTitle>
        <DialogDescription className="mt-1.5 subtle">
          {t(
            'MCP ile “Hangi kelimelerde ilk 10’dayım?” gibi soruları doğrudan sohbette sorabilirsiniz. Kurulum isteğe bağlıdır.',
          )}
        </DialogDescription>
      </div>
      <div className="flex items-start gap-2 rounded-lg bg-indigo-50 px-3 py-2.5 text-[13px] leading-5 text-indigo-950">
        {mac ? <Monitor className="mt-0.5 size-4 shrink-0" /> : <Server className="mt-0.5 size-4 shrink-0" />}
        <p>
          <strong>
            {mac ? t('Mac uygulaması') : t('Web (Docker)')} · {name}
          </strong>
          <br />
          {mac
            ? t('Mac verilerinize bağlanmak için FindASO’yu açık tutun. Pencereyi kapatabilirsiniz.')
            : t('Web verilerinize bağlanmak için asistanı Docker’ın çalıştığı bilgisayarda açın.')}
        </p>
      </div>
      <div role="group" aria-label={t('Asistan seçin')} className="flex gap-1 rounded-lg bg-slate-100 p-1">
        {clients.map((item) => (
          <button
            key={item}
            type="button"
            aria-pressed={client === item}
            onClick={() => select(item)}
            className="min-w-0 flex-1 rounded-md px-1 py-2 text-xs font-bold text-slate-600 hover:text-primary aria-pressed:bg-white aria-pressed:text-primary aria-pressed:shadow-sm sm:text-sm"
          >
            {item}
          </button>
        ))}
      </div>
      <SetupSteps client={client} key={client} />
      <p className="text-xs leading-5 text-slate-500">
        {t('Güvendiğiniz bir asistan kullanın. Değişiklikleri onaylamadan önce inceleyin.')}
      </p>
    </>
  )
}

export function McpSetup() {
  const { t } = useI18n()
  return (
    <Dialog>
      <DialogTrigger asChild data-mcp-source={mac ? 'mac' : 'docker'}>
        <Button type="button" variant="outline">{t('Kurulumu göster')}</Button>
      </DialogTrigger>
      <DialogContent className="modal p-4 sm:max-w-[640px] sm:p-6 [overflow-wrap:anywhere]">
        <SetupContent />
      </DialogContent>
    </Dialog>
  )
}
