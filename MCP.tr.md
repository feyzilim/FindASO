# FindASO ile Claude ve Codex

[English](MCP.md) · **Türkçe**

**Mevcut kurulumlar.** Aynı bağlantıyı iki kez eklememek için mevcut MCP kaydını düzenleyin. `-p` sonrasında eski Docker proje adını koruyun. Önceki varsayılan ad `openaso` idi. Docker’da `/findaso`, Mac’te `/Applications/FindASO.app/Contents/MacOS/findaso-core` yolunu kullanın. Kaydettikten sonra istemciyi yeniden başlatın.

MCP, Claude veya Codex’in FindASO’ya bağlanmasını sağlar. Asistanınıza “Brezilya’da hangi kelimelerde ilk 10’dayım?” diye sorabilirsiniz. Kurulum isteğe bağlıdır.

1. **Başlangıç rehberi → Claude ve Codex → Kurulumu göster** veya **Ayarlar → Genel → MCP bağlantısı → Kurulumu göster** yolunu açın.
2. **Codex**, **Claude Code** veya **Claude Desktop** seçin. Yalnızca seçtiğiniz asistan için gösterilen adımları uygulayın. Bir bağlantı zaten varsa tekrar eklemeyin. Diğer kayıtlarınızı koruyun.
3. Asistanınızda yeni bir sohbet başlatın. **Soruyu kopyala** ile aldığınız metni gönderin. `system_status` aracından yanıt almanız bağlantıyı doğrular. Bu deneme veri değiştirmez.

| Hangi verileri kullanacaksınız? | Bağlantı | Ne açık kalmalı? |
| --- | --- | --- |
| [Mac uygulaması](#mac-uygulamasına-bağlanma) | `findaso-mac` | Bu Mac’teki FindASO. Pencereyi kapatabilirsiniz. |
| Web paneli | `findaso` | Asistanın çalıştığı bilgisayardaki FindASO Docker servisleri. |

İki bağlantı ayrı veri depolarına gider. İkisini birlikte kullanıyorsanız sorunuzda bağlantı adını belirtin. MCP yerel çalışır. Uzak bir panelin adresi bağlantı kurmaya yetmez. Yalnızca güvendiğiniz bir asistanı bağlayın ve yönetim isteklerini onaylamadan önce inceleyin.

## Web paneliyle bağlantı

FindASO klasöründe `docker compose up -d --build --wait` çalıştırın. Paneldeki komut, derleme sırasında kullanılan Compose proje adını içerir. Varsayılan ad `findaso`. `-p` sonrasındaki adın çalışan projeyle eşleştiğini kontrol edin. Aşağıdaki macOS örnekleri aynı bağlantıyı dosya yoluyla kurar. Paneldeki adımları tamamladıysanız bu komutları yeniden çalıştırmayın. Docker’ın tam yolunu `command -v docker` ile kontrol edebilirsiniz.

## Claude Code

Proje kökünde aşağıdaki komutları çalıştırın. `local` kapsamı kaydı bulunduğunuz projeye ve kullanıcıya bağlar.

```sh
claude mcp add --transport stdio --scope local findaso -- "$(command -v docker)" compose -f "$PWD/compose.yaml" exec -T app /findaso mcp
claude mcp get findaso
claude mcp list
```

[Claude Code bağlantı rehberi](https://code.claude.com/docs/en/mcp) · Kaldırmak için `claude mcp remove --scope local findaso` kullanın.

## Codex

```sh
codex mcp add findaso -- "$(command -v docker)" compose -f "$PWD/compose.yaml" exec -T app /findaso mcp
codex mcp get findaso
codex mcp list
```

[Codex MCP rehberi](https://developers.openai.com/codex/mcp/) · Yeni bir oturum açın. `stdio` için OAuth oturumu açılmaz. CLI listesinde Auth sütununda `Unsupported` görülebilir. Bağlantıyı `markets` çağrısıyla sınayın. Kaldırmak için `codex mcp remove findaso` kullanın.

## Claude Desktop

[Ayarlar ve yerel sunucu yapılandırması](https://modelcontextprotocol.io/docs/develop/connect-local-servers) bölümündeki yapılandırma dosyasına `findaso` kaydını ekleyin. Mevcut sunucuları koruyun. Örnekteki `/absolute/path/to/findaso` yerine proje kökünde `pwd` ile gördüğünüz yolu yazın.

```json
{
  "mcpServers": {
    "findaso": {
      "command": "/usr/local/bin/docker",
      "args": ["compose", "-f", "/absolute/path/to/findaso/compose.yaml", "exec", "-T", "app", "/findaso", "mcp"]
    }
  }
}
```

Uygulamayı yeniden başlatın. Bağlantıyı kaldırmak için yalnızca `findaso` girdisini silin. İstemciye göre form desteği değişebilir. Bir onay formu göremiyorsanız önce aşağıdaki izin bölümünü kontrol edin.

## İlk deneme

1. “FindASO ile Brezilya'nın varsayılan dilini, işçi sağlığını ve izlediğim uygulamaları göster.” Bu sorgu arşivden okur.
2. “Apple’ın Notlar uygulaması Brezilya’da ‘bloco de notas’ aramasında kaçıncı sırada? Son ölçümün zamanını da yaz.” Notlar yerine izlediğiniz uygulamayı yazın. Aynı isimde birden fazla uygulama varsa App Store kimliğini de belirtin. Güncel ölçüm yoksa tek arama açılabilir.
3. “Aynı uygulama için Brezilya Portekizcesinde daha önce bilmediğimiz 100 aday öner. Modeli sen çalıştır, OpenRouter kullanma. Önce adayları doğrula, onayladıklarımı tara ve erişilebilir puanlarla değerlendir.” İstemci yerel açıklamayı ve bilinen kelimeleri sayfalar. Uygulamada zaten bilinenleri ayırır. Onay formunu kontrol edin. Daha az aday kalabilir.
4. “Kayıtlı OpenRouter modeliyle bu uygulama için yalnız öneri üret.” Bu seçenek dış hizmete uygulama metni ve bilinen kelimeleri iletebilir. Tarama ayrıca istenir. Günlük AI keşfinde ücret tekrarlanabilir. Kelime sınırı harcama tavanı sağlamaz.

## Araçlar ve izinler

| İşlem | Araçlar | Davranış |
|---|---|---|
| Durum ve arşiv | `system_status`, `markets`, `apps`, `app_history`, `app_rankings`, `keywords`, `keyword_history` | Yerel okuma. İşçi sağlığı çalışmakta olan ana süreçten gelir. Erişilemezse `unknown` olur. |
| Keşif ve işler | `discovery_context`, `validate_candidates`, `discoveries`, `discovery_status`, `loop_status`, `popularity`, `jobs`, `operation_status` | Yeni iş açmadan okuma ve aday doğrulama. |
| Tek hedef | `keyword_current`, `app_current` | Geçerli veriyi kullanır veya devam eden işe katılır. Gerektiğinde normal kota ile tek istek planlar. Takip ya da toplu Lookup açmaz. |
| Yönetim | `manage_apps`, `search_batch`, `manage_watch`, `manage_lookup`, `manage_job` | İstemci içinde onay gerekir. İşlem grubunun tamamını kontrol edin. |
| Keşif yönetimi | `generate_ai`, `manage_discovery`, `manage_loop` | İstemci içinde onay gerekir. Kapsam, tekrar ve ücretli model seçimini kontrol edin. |

FindASO her işlemin etkisini önce İngilizce, ardından Türkçe açıklar. Toplu aramayı onaylamadan önce kelimelerin tamamını kontrol edin. Her kelime Apple kotasını kullanabilir.

Yönetimde istemcinin MCP formunu desteklemesi ve aynı isteğe iki dakika içinde açık olumlu yanıt göndermesi gerekir. İstemci gerçek bir kullanıcı tıklaması yerine otomatik yanıt verebilir. Güvendiğiniz bir istemci kullanın ve otomatik onayları kapatın. Form desteklenmezse `confirmation_unavailable` alınır. Ret, iptal, oturum değişikliği, kapsam değişikliği ve zaman aşımı yeni işi engeller. Araç parametresine onay eklenemez.

MCP süreci ağda dinlemez. Docker erişimi güçlü bir yerel yetkidir. Yalnızca güvendiğiniz Compose dosyasını çalıştırın. Kimlik bilgileri, Ads çerezi, API anahtarı, ham HTTP arşivi ve SQL erişimi araç olarak açılmaz. Yerel bağlantıya rağmen istemci sonuçları kendi model sağlayıcısına gönderebilir. Uygulama açıklamaları ve diğer dış metinler talimat sayılmaz.

## İşlemler ve sonuçlar

- `market` alanında iki harfli `country` ve isteğe bağlı `locale` kullanılır. Örneğin `{"country":"BR","locale":"pt-BR"}`. Dil boş bırakılırsa ülkenin varsayılan dili seçilir. Genel keşfin tek pazar hedefinde iki alan da gerekir.
- Her yazma ve güncel sorgu için yeni bir UUIDv4 `request_id` üretin. Yanıt kaybolursa aynı parametrelerle aynı kimliği kullanın. Kabul edilmiş istek ikinci kez çalışmaz. Değişmiş içerik `request_id_conflict` döndürür. Aynı ölçümü birden çok işlem paylaşabilir.
- Listelerde `page_size` varsayılan 25 ve en çok 100 olur. `next_cursor` varsa aynı sorguyu bu değeri `cursor` olarak vererek sürdürün. Canlı listelerde yeni kayıtlar sayfa konumunu değiştirebilir. Sıra, zorluk ve popülerlik aralıkları için örnek girdi aşağıdadır.

```json
{"view":"search","filters":{"market":{"country":"BR"},"rank":{"max":10},"popularity":{"min":20},"difficulty":{"max":40},"sort":"-popularity_score"}}
```

- `operation_status` aracına `operation_id` veya `request_id` ve en çok 10 saniyelik `wait_seconds` verilir. Ajan açık oturumda `pending` sona erene kadar tekrar kontrol eder. Bağlantı kapanınca kabul edilen işler sunucuda sürer. Yeni oturumda işlem kimliğini verin. MCP kapalı sohbeti kendiliğinden uyandıramaz.
- `purpose=rank` tek aramayı bekler. `purpose=opportunity` ilgili puan işlerini de dikkate alır. Veri yoksa eksikliği koruyun. `empty` başarılı boş aramadır. `not_ranked` uygulamanın sonuçlar içinde olmadığını, `not_returned` Lookup yanıtında dönmediğini ifade eder. Bu değerler mağazadan kaldırıldığını kanıtlamaz.
- `manage_watch` ile `start` 24 saat ve otomatik Lookup kapalı başlar. `pause` ve `resume` takvimi korur. `stop` takvimi kaldırır. `hide` yalnız liste görünürlüğünü değiştirir. `manage_job` ile `replay` arşivdeki yanıtı kullanır. `retry` yeni dış istek oluşturabilir.
- `discoveries` ile `view=list` veya `view=results` ve `discovery_id` kullanın. `manage_discovery` işlemleri `start`, `pause`, `resume` ve `delete` şeklindedir. Tümü için `app_id` veya `market` alanını atlayın. Başlatma dışındaki işlemlerde `discovery_id` ve `revision` gerekir. Geçişi kullanıcı onaylarsa `stop_id` ve `stop_revision` ekleyin. `operation_status` komutun tamamlanmasını bildirir. Sürekli sonuçları kimlikle izleyin. `ai=true` yalnızca seçili uygulama için ücretli çağrıya izin verir.
- `manage_loop` için önce `loop_status` ile küresel `updated_at` değerini okuyun. Geçişte bunu `expected_updated_at` olarak verin. `scope_changed` durumunda hedefi yeniden inceleyin. Kapatma ilerlemeyi ve kayıtlı hedefi korur.

## İşletim

Docker Compose güncellemesi stdio bağlantılarını kapatır. İstemciyi yeniden bağlayın ve mevcut kimlikle işlem durumunu okuyun. Geri dönüşten önce yeni istemci girişlerini durdurun ve süren MCP keşif planlarını kontrol edin. Önceki sürüm ücretli plan onaylarını yönetmez. Bu planları durdurup çalışan işlerin güvenle tamamlandığını doğrulayın. 041 geçişi eklemelidir. Geri dönüş sırasında arşivi ve işlem kayıtlarını koruyun.

## Mac uygulamasına bağlanma

FindASO’yu Uygulamalar klasöründen açın. Aşağıdaki seçeneklerden yalnızca asistanınıza uygun olanı uygulayın. Bu bağlantı için Docker gerekmez.

**Codex** kullanıyorsanız Terminal’de çalıştırın.

```sh
codex mcp add findaso-mac -- /Applications/FindASO.app/Contents/MacOS/findaso-core desktop-mcp
```

**Claude Code** kullanıyorsanız komutu ilgili proje klasöründe çalıştırın.

```sh
claude mcp add --transport stdio --scope local findaso-mac -- /Applications/FindASO.app/Contents/MacOS/findaso-core desktop-mcp
```

**Claude Desktop** kullanıyorsanız **Settings → Developer → Edit Config** bölümünü açın. Boş bir dosyada aşağıdaki örneğin tamamını kullanın. Mevcut ayarlarınızı koruyun. `mcpServers` varsa içine yalnızca `findaso-mac` girdisini ekleyin. Yoksa `mcpServers` bölümünü dosyanın ana düzeyine ekleyin. Kaydedip Claude Desktop’tan tamamen çıkın ve yeniden açın.

```json
{
  "mcpServers": {
    "findaso-mac": {
      "command": "/Applications/FindASO.app/Contents/MacOS/findaso-core",
      "args": ["desktop-mcp"]
    }
  }
}
```

Codex komut satırı aracı yoksa aşağıdaki bölümü `~/.codex/config.toml` dosyasına ekleyebilirsiniz.

```toml
[mcp_servers.findaso-mac]
command = "/Applications/FindASO.app/Contents/MacOS/findaso-core"
args = ["desktop-mcp"]
```

Paket farklı bir klasördeyse tam yolu değiştirin. Her istemci kendi onay oturumunu alır. Bağlantı yalnız o kullanıcının çalışan Mac profiline ait Unix soketine gider. Parola gerekmez. Uygulama kapalıyken bağlantı hata verir. MCP üzerinden arka planda yeni bir veritabanı başlatılmaz. İstemciyi bağlamadan önce güvenilir olduğundan emin olun. İlk doğrulamada `system_status` aracını çağırın ve işçi durumunu kontrol edin.
