# FindASO Mac

[English](MACOS.md) · **Türkçe**

## OpenASO’dan geçiş

Eski uygulamadan ⌘Q ile çıkın. FindASO’yu Uygulamalar’a kurup açın. Application Support klasörünü ve Anahtar Zinciri kaydını yerinde bırakın. FindASO aynı türdeki mevcut OpenASO profilini kullanır. Yerel ve resmi sürümlerin profilleri ayrıdır. Anahtar Zinciri ve oturum açma ayarları için paket kimliği korunur. macOS yeniden Anahtar Zinciri onayı isteyebilir.

Aynı profil türü için iki klasör de varsa uygulama her iki kopyayı korumak için başlatmayı durdurur. Çakışmayı çözmeden önce iki klasörü de yedekleyin. Mac MCP istemcilerinde [yeni çalıştırılabilir dosya yolunu](MCP.tr.md) kullanın.

## Kurulum

Hedef Apple Silicon ve macOS 14 Sonoma veya üzeridir. Uygulama PostgreSQL 16, ICU, Go sunucusu ve React panelini içerir. Çalıştırmak için Docker, Homebrew, Go, Node veya ayrı bir PostgreSQL kurulumuna gerek yoktur. Apple ve diğer sağlayıcılardan yeni veri çekmek için internet gerekir.

1. DMG’yi açın ve FindASO’yu Uygulamalar’a sürükleyin. Güncelleme yapıyorsanız önce açık kopyadan ⌘Q ile çıkın. Disk görüntüsünü çıkarın.
2. Uygulamalar’daki FindASO’yu açın. İlk açılışta boş bir veri deposu kurulur, yedek alınır ve farklı bir kümede geri yükleme denenir. Kendi Docker kurulumunuzdan veri veya oturum aktarılmaz. [Başlangıç rehberi](README.tr.md#yönetim-panelinde-ilk-adımlar) dil ve pazar seçimi, uygulama ekleme, Apple Ads, OpenRouter, Claude ve Codex bağlantıları ile ilk aramayı anlatır. İsteğe bağlı adımları atlayabilirsiniz. Rehber yalnızca son adımda kapanır. Ayarlar → Genel’den yeniden açabilirsiniz.
3. Uygulamalar’a kurulan kopya ilk doğrulanmış açılışta oturum açma öğesi olarak kayıt ister. macOS onay bekliyorsa menü çubuğundaki grafik simgesini kullanın. Aynı menüden kapatabilirsiniz. Sonraki güncellemeler tercihi değiştirmez. Derleme veya deneme klasöründen çalıştırmak otomatik kayıt başlatmaz.
4. Kırmızı düğme veya ⌘W pencereyi gizler. İşçiler ve zamanlayıcı çalışmaya devam eder. **Paneli Aç** ile geri dönün. Bilgisayar uyuduğunda ölçümler gecikebilir. Zamanlayıcı bilgisayarı uyanık tutmaz.
5. ⌘Q yeni iş alımını durdurur. İşçiler, MCP bağlantıları ve PostgreSQL kapandıktan sonra çıkılır. Uygulama kapanana kadar dosyalarını değiştirmeyin.

Yerel derleme yalnız bu Mac’te test içindir. GitHub’a dağıtılacak pakette Developer ID imzası ve Apple onayı gerekir. Yerel DMG’yi dağıtmayın. Gatekeeper korumasını kapatmayın.

Kayıtlı dil tercihiniz yoksa uygulama İngilizce açılır. İlk adımda veya daha sonra **Settings → General → Panel language** bölümünde Türkçeyi seçebilirsiniz. Bu seçim yalnızca arayüz dilini değiştirir.

## Claude veya Codex ile kullanma

FindASO’yu Uygulamalar klasöründen açın. **Ayarlar → Genel → MCP bağlantısı → Kurulumu göster** yolunu izleyin. Rehberde **Mac uygulaması · `findaso-mac`** yazdığını kontrol edin. Asistanınızı seçip adımları izleyin. Pencereyi kapatabilirsiniz. FindASO’dan tamamen çıkarsanız bağlantı da kapanır. [Bağlantı komutları ve izinler](MCP.tr.md#mac-uygulamasına-bağlanma).

## Profiller ve gizlilik

| Hedef | Veri konumu |
| --- | --- |
| Yerel geliştirme | `~/Library/Application Support/FindASO Local/` |
| Resmî dağıtım | `~/Library/Application Support/FindASO/` |
| Docker | Mevcut Docker birimleri |
| Otomatik test | Silinebilir geçici profil ve rastgele test kimlik bilgileri |

Yerel ve resmî sürüm farklı profiller kullanır. Birinin verisi diğerine otomatik taşınmaz. Her profil bağımsız istek kotası tutar. Aynı ağda birden fazla profili çalıştırırken toplam dış istek sayısını gözetin.

PostgreSQL yalnızca kullanıcıya özel Unix soketinde dinler ve SCRAM kullanır. Yönetici ve sınırlı uygulama hesabına ayrı rastgele parolalar üretilir. Uygulama parolası şifreli Apple Ads ve OpenRouter ayarlarının okunması için de gerekir. Anahtar Zinciri kaydını silmeyin. Yerel imza değiştiğinde macOS kayıt için yeniden erişim onayı isteyebilir.

Panel yalnız 127.0.0.1 üzerinde işletim sisteminin atadığı portta çalışır. Başlangıç anahtarı üst sürece özel borudan iletilir. WebKit bu anahtarı yalnız doğrulanmış yerel hedef için kullanır. Uygulama adresini normal tarayıcıya kopyalamak oturum açmaz. [Mac MCP bağlantısı](MCP.tr.md#mac-uygulamasına-bağlanma) ayrı ve isteğe bağlıdır. Docker istemci ayarlarına dokunulmaz.

## Güncelleme ve kurtarma

GitHub adresi yapılandırılan uygulamalarda menüden **GitHub Sürümleri** bağlantısını açın. Aynı dağıtım türünün yeni sürümünü indirin. Önce ⌘Q ile çıkın. Uygulamalar’daki paketi güncelleyin. Veriler paket dışında kalır. Otomatik indirme yapılmaz.

- `data` PostgreSQL kümesidir. `Backups` klasöründe doğrulanmış `.dump` dosyaları bulunur. `restore-verified-at` son başarılı denemenin UTC zamanıdır.
- İlk kurulumda ve şema geçişinden önce uygulama aynı anlık görüntüden döküm ve satır sayılarını alır. Ayrı geçici kümede satır sayıları, rol yetkileri, gzip gövdeleri ve SHA-256 değerleri kontrol edilir. Denetim başarısızsa yeni geçiş çalıştırılmaz. Otomatik doğrulama için en az veritabanının üç katı artı 2 GiB boş alan aranır. Normal açılışta tam arşiv tekrar kopyalanmaz.
- Disk raporu 15 saniyede bir ve uyanışta yenilenir. 1 GiB altı alan veya bir dakikadan eski rapor yeni veri alımını duraklatır. Eski gözlemler otomatik silinmez.
- Yerel yedekler aynı disktedir. Düzenli olarak ⌘Q ile kapattıktan sonra profilin tamamını başka bir güvenli diske yedekleyin. Anahtar Zinciri için ayrıca güvenli kurtarma planı bulundurun. Döküm yalnız veritabanı içeriğidir. Yeni parolalarla eski şifreli veriler açılamaz.
- Beklenmedik kapanışta birkaç saniye bekleyip uygulamayı yeniden açın. PostgreSQL kapanmayı tamamlamadan açılış başarısız olabilir. `postmaster.pid` dosyasını elle silmeyin. Açılış sürümü, alanı veya anahtarı doğrulayamazsa profili sıfırlamayın. Gerekirse kapalı profilin kopyasını alın ve son uyumlu uygulamayı geri getirin.
- İleri şema, bilinmeyen kuyruk işleri, değişmiş geçiş dosyaları, ICU uyuşmazlığı ve farklı PostgreSQL ana sürümü açılışı durdurur. PostgreSQL ana sürüm değişimi ayrıca planlanmalıdır. Geri dönüşte canlı veriyi eski bir dökümle ezmeyin.

## Geliştirici akışı

Apple Silicon, Xcode araçları ve lisansı, Python 3.9+, Node.js ve npm gerekir. Yerelde Xcode 27.1, Node 26.7.0 ve npm 11.19.0 kullanıldı. İlk derleme için internet erişimi ve birkaç GiB boş alan gerekir. Proje kökünde çalıştırın.

```sh
./deploy/macos local
```

Komut Go 1.26.12, PostgreSQL 16.16 ve ICU 77.1 kaynaklarını özetleriyle denetler. Araçlar projedeki `.macos-cache` altında kalır. PostgreSQL ve ICU yeniden derleme kararı derleme betiği ile SDK ve araç sürümlerine bağlıdır. Derleme başarısızsa `.macos-cache/database.log` dosyasını kontrol edin. Projeyle ilgisiz sistem paketleri değiştirilmez.

Panel derlemesi temiz dizinde `npm ci` ile yapılır. Sürümün ortak kaynak özeti `dist/macos/source.sha256` içinde ve uygulamanın Info.plist kaydındadır. Çalışma zamanı testleri eski profilleri veya gerçek dış hizmetleri kullanmaz. Doğrulama ve taşıma testleri başarılı olunca `dist/macos/FindASO.app`, `FindASO-local-macOS-arm64.dmg` ve `.sha256` oluşturulur. Önceki yerel paket önbellekte saklanır. Ayrıntılar için `macos/smoke.py` dosyasına bakın.

Ekran ve ürün değişikliklerini `web/src` veya ilgili Go paketinde uygulayın. Aynı komutu yeniden çalıştırın. Yeni sistem bağımlılığı, PostgreSQL ana sürümü, iş türü, yerel yetki veya yeni dış bağlantı biçimi eklenirse paket ve geçiş sınırlarını ayrıca gözden geçirin.

### Ek kontroller

```sh
sh deploy/test-release.sh mac-test
bash macos/workload.sh
python3 macos/measure.py dist/macos/FindASO.app
```

İlk komut Docker test projesinde geçici veritabanı, Go derleme ve yarış kontrolleri, tarayıcı, yedek ve performans sınamalarını çalıştırır. Test için Playwright Chromium ve `web` bağımlılıkları gerekir. İkinci komut yeni bir Mac test profilinde sahte arama ve 500 işlik kuyruk denemesi yapar. Son komut yaklaşık 15 dakika boyunca iki boş profilde çalışan paneli ölçer. Ekrana içerik getirmeden saydam pencereye bağlı ve gizli WebKit görünümlerini karşılaştırır. RSS toplamı paylaşılan belleği birden çok sayabilir. WebKit’in ayrı sistem süreçleri toplamın dışında kalabilir. Bu ölçüm fiziksel RAM yükünün kesin değeri değildir.

## Resmî sürüm

```sh
./deploy/macos release v1.2.3
```

Bu komut ağ üzerinde işlem yapar. Kaynak ağacının temiz olması ve etiketin doğru GitHub deposunda aynı commit’i göstermesi gerekir. Erişimleri paket dışında yönetin.

| Değişken | Değer |
| --- | --- |
| `FINDASO_REPO` | GitHub sahibi ve depo adı, `sahip/depo` |
| `FINDASO_SIGN_ID` | Anahtar Zinciri’ndeki Developer ID Application kimliğinin tam adı |
| `FINDASO_NOTARY_PROFILE` | `notarytool` için kayıtlı Anahtar Zinciri profil adı |
| `FINDASO_REVIEWED_COMMIT` | Bağımsız incelemeden geçmiş tam commit kimliği |
| `FINDASO_SONOMA_TESTED_COMMIT` | Temiz Sonoma makinede doğrulanmış aynı commit |
| `FINDASO_RIGHTS_REVIEWED_COMMIT` | Lisans ve dağıtım hakları incelenmiş aynı commit |

Git, GitHub CLI, Gitleaks ve Docker gerekir. Etiket arşivi, geçmiş ve paket kontrol edilir. İmzalama iç bileşenlerden uygulamaya ve DMG’ye doğru ilerler. Noter başvurusu ve devam dosyaları `dist/macos/<sürüm>` içinde tutulur. Kesintiden sonra aynı komut aynı dosyayla devam eder. Kabul, bilet ve Gatekeeper doğrulamasından sonra GitHub’da yalnız taslak oluşturur. Mevcut dosya üzerine yazılmaz. Taslak elle incelenip ayrıca yayımlanmalıdır. [Apple imzalama](https://developer.apple.com/documentation/xcode/creating-distribution-signed-code-for-the-mac), [noter süreci](https://developer.apple.com/documentation/security/customizing-the-notarization-workflow) ve [GitHub taslakları](https://cli.github.com/manual/gh_release_create) için resmî belgelere bakın.

## Lisans ve veri kaynakları

[Kendi kullanım lisansı](LICENSE) kişisel ve ekip içi projelere izin verir. Başkalarına ücretsiz veya ücretli hizmet sunmayı ve uygulamayı yeniden dağıtmayı kısıtlar. Bu kısıtlar [OSI tanımı](https://opensource.org/osd) ile uyumlu değildir. [GitHub çatallama izinleri](https://docs.github.com/en/site-policy/github-terms/github-terms-of-service#d-user-generated-content) ve üçüncü taraf lisansları saklıdır.

Paketin `Contents/Resources/ThirdParty.txt` dosyasında PostgreSQL, ICU, Go, MCP SDK, River, fontlar, ikonlar ve diğer bağımlılıkların bildirimleri bulunur. River kaynakları için sürüme bağlı bağlantılar [MPL 2.0](https://www.mozilla.org/en-US/MPL/2.0/) kapsamında verilir.

Yayımdan önce özel lisans metnini ve Apple yerelleştirme listesinden türetilen `internal/apple/locales/snapshot.go` dosyasının yeniden dağıtım kapsamını hukuken değerlendirin. [Apple’ın kullanım koşulları](https://www.apple.com/legal/internet-services/terms/site.html) içeriğin dağıtımına kısıtlamalar getirir. Bu inceleme aynı zamanda Apple Ads oturumuna bağlı işlevlerin kullanım koşullarını kapsamalıdır.
