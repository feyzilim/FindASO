# FindASO

[English](README.md) · **Türkçe**

[Komutlar](KOMUTLAR.md) · [HTTP API](API.tr.md) · [macOS](MACOS.tr.md) · [MCP](MCP.tr.md) · [Geliştirme rehberi](AGENTS.tr.md)

[Destek](SUPPORT.tr.md) · [Katkıda bulunma](CONTRIBUTING.tr.md) · [Davranış kuralları](CODE_OF_CONDUCT.tr.md) · [Güvenlik](SECURITY.tr.md) · [Değişiklik günlüğü](CHANGELOG.tr.md)

Kişisel App Store izleme ve araştırma aracı. Kelime araması, sıralama takibi, isteğe bağlı Lookup, uygulama ayrıntıları, alan değişim geçmişi ve özgün yanıt arşivi aynı PostgreSQL üzerinde çalışır.

### OpenASO’dan geçiş

Yeni kurulumlar **FindASO** adını kullanır. Mevcut Docker kurulumunda üç veri birimini de korumak için Compose proje adını değiştirmeyin. Önceki varsayılanı kullandıysanız bu sürümü başlatmadan önce proje klasöründeki yerel `.env` dosyasına `FINDASO_PROJECT=openaso` satırını ekleyin. Özel bir proje adı kullandıysanız onu koruyun. `docker compose ps` çıktısında mevcut veritabanınızı kontrol edin. Veri birimlerini ve yedekleri saklayın.

Mevcut zamanlanmış görevlerde `/opt/openaso/backup.sh` komutu `openaso-*.dump` adıyla yedek almaya devam eder. `/opt/findaso/backup.sh` komutuna geçtiğinizde sunucu dışına kopyalama görevlerine `findaso-*.dump` kalıbını ekleyin ve eski yedekleri saklayın.

Mac uygulaması için [profil geçişini](MACOS.tr.md#openasodan-geçiş), Claude ve Codex için [MCP bağlantı komutlarını](MCP.tr.md) inceleyin. Komut satırında artık `/findaso`, ayarlarda `FINDASO_` ön eki kullanılır. Kayıtlı verileri ve bağlantıları korumak için veritabanı rolü, şema geçmişi ve şifreleme tanımlayıcıları aynı kaldı.

## Mac uygulaması

[Apple Silicon için FindASO’yu indirin](https://github.com/feyzilim/FindASO/releases/latest). DMG dosyasını açıp FindASO’yu Uygulamalar klasörüne sürükleyin. İlk açılışta rehber, uygulamanızı ekleyip anahtar kelimeleri keşfetmenize yardımcı olur.

Apple Silicon ve macOS 14+ için [kurulum, yerel paket ve güncelleme](MACOS.tr.md) adımlarını izleyin. `./deploy/macos local` komutu Go sunucusunu, React panelini ve PostgreSQL 16’yı tek bir uygulamaya paketler. Mac ayrı, boş bir profille açılır. Docker kayıtları ve istemci ayarları korunur.

[FindASO lisansı](LICENSE) kendi projeleriniz için yerel ve bulut kullanımına izin verir. Üçüncü kişilere hizmet sunma ve uygulamayı yeniden dağıtma kısıtları nedeniyle kaynak kodu erişilebilir bir projedir.

## Docker Compose ile başlatma

Docker Desktop veya güncel Docker Engine ve Compose yeterlidir. İlk kurulum için projeyi indirin.

```sh
git clone https://github.com/feyzilim/FindASO.git
cd FindASO
```

Proje klasöründe çalıştırın.

```sh
docker compose up -d --build --wait
```

Tarayıcıda **[FindASO yönetim panelini açın](http://127.0.0.1:8080)**. [localhost:8080](http://localhost:8080) adresini de kullanabilirsiniz. Aynı kayıtları [komut satırından](KOMUTLAR.md) ve [yerel HTTP API’sinden](API.tr.md) yönetebilirsiniz.

**Kelime aramaları** sayfasında **Yeni arama** alanına `notlar, not defteri, hızlı not` yazın. Panel boş girişleri ve tekrarları ayıklar. Her kelime aynı ülke, dil ve Lookup seçimiyle ayrı kaydedilir. Tek kelimede sonuç açılır. Toplu aramada kayıtlar listelenir. **Durdur** veya tarayıcıda Geri ile toplu gönderimi durdurabilirsiniz. Panel devam eden isteğin sonucunu bekler. Kalanları aynı sekmede **Toplu aramaya devam et** ile açın. **Vazgeç** pencereyi kapatır. **Kalan kelimeleri sil** onayınızla taslağı kaldırır. Taslak, ülke, dil ve Lookup tercihiyle sekme depolamasında tutulur. Sekme kapatıldığında veya tarayıcı depolamayı engellediğinde taslak kaybolabilir. Yanıtı belirsiz kalan kelime [sunucuda kendi istek kimliğiyle denetlenir](API.tr.md#toplu-arama). Düzenli takip ayarları her kelime için ayrı yönetilir.

Tablolarda oklu sayısal başlıklara tıklayarak önce azalan, ardından artan sıraya geçebilirsiniz. Sıralama filtrelenmiş listenin tamamına uygulanır. Eksik değerler iki yönde de sonda kalır.

İlk açılışta PostgreSQL hazırlanır, rastgele yerel parolalar ayrı Docker birimlerine yazılır ve şema geçişi tamamlanınca işçiler başlar. `migrate` eksik uygulama hesabını oluşturur ve sonraki açılışlarda parolayı korur. Bu işlemin 0 koduyla kapanması normaldir. Herhangi bir takip kendiliğinden eklenmez.

### Yönetim panelinde ilk adımlar

Boş bir profilde ilk açılışta sekiz adımlı rehber açılır. Son adıma kadar panel arka planda kalır. Dışarı tıklamak ve Escape rehberi kapatmaz. Hesabınız hazır değilse **Daha sonra** ile o bağlantıyı atlayın. Mevcut kullanıcılar rehberi **Ayarlar → Genel → Başlangıç rehberi → Rehberi aç** yolundan başlatabilir.

1. **Panel dili** adımında Türkçe veya İngilizce seçin.
2. **Uygulama** adımında uygulamanızın adını yazın. Gösterilen mağazada simge ve geliştirici adıyla doğrulayıp **Ekle ve ilerle** düğmesine basın. Mağazada bulamazsanız App Store bağlantısını veya sayısal ID’yi kullanın. Ad araması kısa bir beklemeden sonra Apple’a gönderilir ve yanıt yerel arşivde saklanır.
3. **Pazar** adımında ülke ve dili seçip **Keşfi başlat** düğmesine basın. Bu uygulama ve pazar için sürekli keşif arka planda başlar. Yeni keşif yapay zekâ kullanmaz. Aynı kapsamda etkin keşif varsa devam eder. Farklı bir keşfi durdurmak için onayınız gerekir. Uygulamayı atladıysanız pazar yalnızca varsayılan arama tercihi olur.
4. **Apple Ads** aranan kelimelerin popülerlik puanını getirir. Kendi [Apple Ads](https://app-ads.apple.com/) hesabınıza Chrome’da giriş yapın. [Geliştirici araçlarında Network](https://developer.chrome.com/docs/devtools/network/reference/) sekmesini açıp sayfayı yenileyin. `app-ads.apple.com` adresine giden başarılı bir istekte **Headers → Request Headers → Cookie** değerini kopyalayın. İlgili hesaba bağlı uygulamanın App Store kimliğini seçin. Çerezi yalnızca kendi güvenilir FindASO kurulumunuza yapıştırın. **Kaydet ve ilerle** ile saklanan oturum, ilk uygun sorguda sınanır. Çerezi kimseyle paylaşmayın. Süresi dolduğunda **Ayarlar → Genel** üzerinden yenileyin.
5. **OpenRouter** ile yapay zekâ destekli öneriler alabilirsiniz. [Anahtarlar sayfasında](https://openrouter.ai/settings/keys) **Create Key** ile bir anahtar oluşturun, harcama sınırı belirleyip anahtarı kopyalayın. Rehbere yapıştırın, bir model seçip kaydedin. Kaydetme modeli çalıştırmaz. Yapay zekâ destekli keşfi etkinleştirdiğinizde uygulama bilgileri ve mevcut kelimeler modele gider. Kullanım ücretli olabilir.
6. **Claude ve Codex → Kurulumu göster** seçeneğinden asistanınızı seçin. Komutu veya ayarları kopyalayın ve yeni bir sohbette deneme sorusunu sorun. [Mac ve Docker için bağlantı rehberi](MCP.tr.md) erişimi ve izinleri açıklar.
7. **Kelimeleriniz** adımında seçtiğiniz pazardaki en iyi üç sıralamayı, varsa popülerlik ve zorluğu görün. Sıralama yoksa başlık ve alt başlık önerilerinden birini seçip **Aramayı başlat** düğmesine basabilirsiniz. Bu arama günlük takip başlatmaz. Ek arama yapmadan ilerlemek için **Sonraki** düğmesini kullanın.
8. **Özet** adımında sonuçları inceleyip **Bitir** düğmesine basın. GitHub yıldızı isteğe bağlıdır. Tek seferlik arama yaptıysanız sonuçlar, aksi halde başlattığınız keşif açılır.

Yenileme için adım, pazar ve varsa keşif ve arama numaraları saklanır. Keşif öncesinde uygulama ID’si yalnızca bu sekmede tutulur. Kurulum bitince sadece tamamlanma durumu ve pazar kalır. Çerez ve API anahtarı açıkça kaydettiğinizde sunucuda şifreli saklanır. Geri dönmek uygulama ekleme, keşif başlatma ve bağlantı değişikliklerini geri almaz.

**Ülke ve dil** alanında ülke, dil veya kod arayın. Ülkenin üzerine gelmek dilleri önizler. Ülkeye tıkladığınızda [Apple’ın o mağazaya atadığı birincil dil](https://developer.apple.com/help/app-store-connect/reference/app-information/app-store-localizations/) seçilir. Başka bir dili sağdaki listeden seçebilirsiniz. Örneğin Türkiye için ilk seçim `en-GB` olur, Türkçe için `tr` seçin. Klavyede aşağı ve yukarı oklarla gezinin, sağ ve sol oklarla liste değiştirin. Filtrelerde bir ülkenin tüm dillerini veya bir dili tüm ülkelerde görebilirsiniz.

**Uygulamalarım** üzerinden bir uygulamayı açın. Günlük uygulama takiplerini bu listenin altında da görebilir ve duraklatabilirsiniz. Uygulama ayrıntılarında ülke ve dil, arşiv kaydını ve Lookup isteğini belirler. Uygulama ekranı ilk açılışta arşivi okur. Ülke veya dil seçimini tamamladığınızda kayıtlı bilgiler gösterilir ve seçtiğiniz uygulama için otomatik olarak tek seferlik Lookup istenir. Geçerli ölçüm ya da bekleyen iş varsa tekrar kullanılır. Yeni yanıt geldiğinde ayrıntılar kendiliğinden güncellenir. **Günlük takip** bağımsızdır. Apple aynı metni farklı dillerde döndürebilir. Ayrıntılarda istenen dil ve varsa Apple’ın `Content-Language` başlığı ayrı görünür. Başlık yoksa metnin dili varsayılmaz. Uygulama adının karşısındaki **Ülke ve dil** seçimi dört sekmede de geçerlidir. **Sıralamalar** ve **Görünüm geçmişi** ayrıca **Tüm ülkeler** ve **Tüm diller** filtrelerini paylaşır. Bu filtreler açıkken **Ayrıntılar** ve **Değişiklikler** son seçilen ülke ve dili kullanır. Tabloları süzmek Apple’a istek göndermez. Tabloda farklı bir ülke ve dil seçerseniz otomatik Lookup, Ayrıntılar veya Değişiklikler açıldığında yapılır. Apple Ads ülke bazında çalışır.

**İş kuyruğu** ilk açıldığında **Kuyruk** sekmesini gösterir. **Apple Ads** sekmesinde aylık raporlar ve kelime sorguları yer alır. Eski `#ads` bağlantıları bu sekmeye yönlenir. **Ayarlar → Genel → Apple Ads oturumu** bölümünde oturumu yönetebilir, **Son sorgu** ile ilgili raporu açabilirsiniz.

**İsteğe bağlı GitHub daveti.** Kurulum özetinde [FindASO’nun GitHub sayfasına](https://github.com/feyzilim/FindASO) bir bağlantı yer alır. Daveti görmediyseniz arama sonuçlarına 12 saniye baktıktan sonra bir kez açılabilir. **Hayır, teşekkürler**, kapatma düğmesi veya Escape ile kapatabilirsiniz. FindASO bu tercihi cihazda saklar ve GitHub hesabınızı kontrol etmez. Daveti kapatmak için derlemeden önce Compose `.env` dosyasına `FINDASO_REPO=` yazın. Başka bir depo için `FINDASO_REPO=sahip/depo` kullanın. Yerel Mac derlemelerinde aynı değişkeni terminalde ayarlayın. Resmî yayınlarda depo adresinin açıkça belirtilmesi gerekir.

**Ayarlar → Genel → Panel dili** bölümünden Türkçe veya English seçebilirsiniz. İlk açılışta panel İngilizcedir. Kayıtlı Türkçe tercihiniz korunur. Seçiminiz hemen uygulanır ve kullandığınız tarayıcıda saklanır. Panel dilini değiştirmek App Store aramalarının ülke ve dil ayarlarını etkilemez.

1. **Genel bakış** ekranında **Uygulama ekle** ile Apple uygulama kimliğinizi listeye ekleyin. Bu adım yalnızca yerel listeyi günceller.
2. **Yeni arama** ile kelime, ülke ve dil seçin. Geçerli bir ölçüm yoksa işçiler Apple’a istek gönderir. Uygulama eklemeden de arama yapabilirsiniz.
3. Grafikte bir aramayı seçerek sonuçlarını açın. **Uygulamalarım** tablosunda uygulama başına kaç kelimenin takipte olduğunu, uygulamanın kaç kelimede sıralandığını ve kaçında ilk 10’a girdiğini görebilirsiniz.
4. Bir kelimenin yanındaki **Takip et** düğmesi o satırın ülke ve dilinde 24 saatte bir takip başlatır. Sonuçlardaki uygulamalar için ek Lookup istenmez. Özel aralık veya otomatik Lookup için **Kelime takibi → Yeni takip** ya da **Takibi düzenle** seçeneğini kullanın. Kelime aramaları veya Kelime takibi ekranında **Takibi düzenle → İzlemeyi durdur** seçeneğini onaylayın. Bu işlem ilgili ülke ve dildeki takvimi kaldırır. Arama sonuçları ve geçmiş korunur.
5. **Kelime keşfi** ekranında uygulama ve pazarı seçip **Keşfi başlat** düğmesine basın. Her ikisini Tümü bırakırsanız genel keşif başlar.
6. **Keşifler** listesinde sonuçları açabilir, durdurabilir, devam edebilir veya silebilirsiniz. Başka bir keşfi başlatmadan önce geçişi onaylayın.
7. **Kelime aramaları** ekranında **Tümü**, **Manuel** veya **Otomatik** filtresini ülke, dil ve metinle birlikte kullanabilirsiniz. Hem sizin hem keşfin istediği bir kelime her iki filtreye girer ve **Tümü** içinde bir kere görünür. Kaynağı doğrulanamayan eski aramalar yalnızca **Tümü** içinde kalır.

**Filtreler → Uygulama** ile Kelime aramaları ve Kelime takibi listelerinde seçilen uygulamanın son başarılı sonuçlarda göründüğü kelimeleri bulabilirsiniz. Sıra ve sınırlar bu uygulamaya aittir. **Sıra → Değer yok** ile uygulamanın görünmediği aramaları seçebilirsiniz. Genel bakıştaki **İlk kez bulundu** tablosunda aynı filtre geçmişteki ilk eşleşmeleri gösterir. Son 24 saat özeti tüm uygulamaları kapsar.

**Takipte** sütunu, uygulamanın en az bir kez göründüğü ve düzenli takibi açık olan kelimeleri sayar. **Sıralamada** ve **İlk 10’da** sütunları tek seferlik aramalar ve keşifler dahil her ülke ve dilin son başarılı sonucunu kullanır. Uygulama son aramada çıkmadıysa o mağaza için sıralamaya sayılmaz. Her sütunda aynı kelime farklı ülkelerde veya dillerde koşulu sağlasa bile yalnız bir kez sayılır. Satırı seçerek uygulama ayrıntılarını açabilir ve **Sıralamalar** sekmesinde ülke ve dil bazında sonuçları inceleyebilirsiniz.

Panel ve API oturum açmadan çalışır. Compose bunları yalnızca bu bilgisayardaki `127.0.0.1` adresinde yayımlar. PostgreSQL için port yayımlanmaz. Paneli ve API’yi yerel ağa veya internete açmayın. Tarayıcı uygulama simgelerini ve ekran görüntülerini Apple’ın görsel sunucularından yükleyebilir.

8080 kullanımda ise ana makinede `FINDASO_PORT` değerini değiştirin. Bu örnekte panel [127.0.0.1:8081](http://127.0.0.1:8081) adresinde açılır.

```sh
export FINDASO_PORT=8081
docker compose up -d --build --wait
```

**Genel bakış → İlk kez bulundu** bölümünde izlenen uygulamaların her kelime, ülke ve dilde arşivde ilk kez göründüğü sırayı inceleyin. Kelimeyi seçerek o aramayı açın. **Popülerlik** (İngilizce panelde **Popularity**) sütunu, kelimenin o ülkedeki en son kayıtlı Apple Ads popülerliğini gösterir. İlk 10’a giriş ayrıca tarihlenir. Son 24 saatlik yeni sorgu ve eşleşme sayılarıyla her 100 isteğe düşen eşleşmeyi aynı yerde görebilirsiniz. Gösterilen ilk tarih, uygulamanın geçmişteki tüm aramaları arasında bilinen en erken yanıttır. Uygulama bugün izlenmeye başlasa da eski görünüm bugüne yazılmaz. Ayrıntılar için [ölçüm tanımlarına](API.tr.md#ilk-kez-bulundu) bakın.

**Sayfalar arasında geçiş** için tablonun altındaki numaraya basın. Geçerli sayfa vurgulanır. Önceki ve Sonraki düğmeleri tek sayfa ilerletir veya geri götürür. Yedi sayfayı aşan listelerde doğrudan sayfa numarası yazıp **Git** düğmesine basabilirsiniz. Keşif geçmişinde varsayılan tarih sırasıyla gezinirken en yeni sonuçları görmek için ilk sayfaya dönün. Keşif geçmişinde veya İlk kez bulundu tablosunda daha önce gördüğünüz sayfa sınırı değişirse panel sizi bilgilendirip ilk sayfayı yeniden açar.

**Tablolarda filtreleme** için tablonun üstündeki **Filtreler** düğmesini açın. Örneğin Kelime aramaları ekranında Sıra için en çok 10, Popülerlik için en az 30 ve Zorluk için en çok 25 girip **Uygula**’ya basın. Üç koşulu da karşılayan kelimeler gelir. Ölçümü eksik kayıtları bulmak için ilgili alanda **Değer yok** seçin. Ölçülmüş sıfır ayrı değerlendirilir. Etkin filtreleri üstteki etiketlerden tek tek veya birlikte kaldırabilirsiniz. Filtreler yalnızca görünümü değiştirir.

Kelime aramaları ve takibinde **Sıra**, ilgili ülke ve dildeki son başarılı aramada seçilen uygulamanın sırasıdır. **Tüm uygulamalar** seçiliyse izlenen uygulamaların en iyi sırası gösterilir. Yanında uygulamanın adı bulunur. Hiçbiri görünmediyse sıra boş kalır. Uygulama detayında ve keşif geçmişinde sıra seçili uygulamaya aittir. Görünüm geçmişi tüm kayıtları süzüp en yeni 1.000 eşleşmeyi gösterir. İlk kez bulundu tablosu ilk sırayı ve ilk zorluğu güncel popülerlikle birlikte süzer. Son 24 saat özeti bu filtrelerden etkilenmez.

Zorluk sütunundaki bilgi simgesi ilk onda kaç alt başlığın henüz doğrulanamadığını belirtir. Uygulamalarım ekranında **İlk 10’da** sayısına bastığınızda Sıralamalar sekmesi tüm ülkeler için **Sıra ≤ 10** filtresiyle açılır. Bu sınırı **Filtreler** üzerinden değiştirebilir veya etiketteki çarpıyla kaldırabilirsiniz. Aynı kelime iki pazarda ilk 10’daysa özet bir kelime, ayrıntı iki eşleşme gösterir.

### Mağazayı ve yerelleştirmeyi seç

```sh
docker compose exec -T app /findaso locales AT
docker compose exec -T app /findaso search --term "notizen" --country AT --locale de-DE
docker compose exec -T app /findaso search --term "notizen" --country AT --locale en-GB
docker compose exec -T app /findaso search --term "fatura takip" --country TR --locale tr
docker compose exec -T app /findaso track --term "pdf scanner" --country US --locale en-US --every 24h
docker compose exec -T app /findaso list
docker compose exec -T app /findaso status
```

`locales` tek başına tüm mağazaları listeler. [Apple’ın mağaza tablosu](https://developer.apple.com/help/app-store-connect/reference/app-information/app-store-localizations/) ile [App Store Connect yerelleştirme kodları](https://developer.apple.com/documentation/appstoreconnectapi/managing-metadata-in-your-app-by-using-locale-shortcodes) eşleştirildi. 22 Aralık 2026 tarihli kopyada 175 mağaza, 50 yerelleştirme ve 311 geçerli çift bulunuyor. Liste uygulamanın içinde ve PostgreSQL’deki `apple_storefront_locales` tablosunda bulunur. Her sorguda Apple’dan indirilmez. Güncelleme için [üreticiyi](internal/apple/locales/generate.py) çalıştırıp değişiklikleri incelemek ve yeni bir veritabanı geçişi eklemek gerekir.

| Mağaza | Varsayılan | Ek yerelleştirmeler |
|---|---|---|
| Avusturya · AT | de-DE | en-GB |
| Almanya · DE | de-DE | en-GB |
| Türkiye · TR | en-GB | tr |
| Kanada · CA | en-CA | fr-CA |
| İsviçre · CH | de-DE | en-GB, fr-FR, it |
| Birleşik Krallık · GB | en-GB | Yok |

- `--country` zorunludur. İki harfli kod veya Apple’ın üç harfli kodu geçerlidir. `AUT` → `AT`, `UK` → `GB`. Avusturya’da Almanca seçildiğinde istek `country=AT` olarak kalır. Aynı dildeki Alman mağazasının sırası ayrı ölçülür.
- `--locale` verilmezse tablodaki varsayılan seçilir. Listelenmemiş mağaza veya desteklenmeyen eşleşme işlem başlatmadan reddedilir. Örneğin Avusturya için `de-DE` kullanılır. `--lang` eski komutlar için alternatif yazımdır. `en_us` → `en-US`, `ja_jp` → `ja`. Bu değerler de ülkeye göre doğrulanır.
- `requested_locale` ölçüm yapılırken kullanıcının seçtiği değerdir. Boş dize otomatik seçimi, null ise eski kayıtta bu bilginin bulunmadığını gösterir. `locale` mağaza bağlamını, `language` Search isteğindeki `lang` değerini, `content_language` varsa Apple’ın HTTP dil başlığını gösterir.
- [Search API](https://performance-partners.apple.com/search-api) yalnızca `en_us` ve `ja_jp` değerlerini belgeliyor. Diğer karşılıklar dil tercihi olarak gönderilir ve `lang_support=best_effort` ile işaretlenir. Örneğin `en-GB` için `en_gb`, `tr` için `tr_tr` gönderilir. Apple bu tercihi yok sayabilir. Farklı dil seçimlerinin farklı sıralamalar verdiği veya sonuçların bir cihazda görülen sırayla eşleştiği varsayılmaz.

### Takip ve önbellek

Birden fazla ölçüm yeni sorguyu engelliyorsa en uzun bekleme süresi korunur. Gösterilen sıralama, yanıt zamanına ve eşitlikte deneme kimliğine göre en güncel başarılı ölçümdür. Takip kimlikleri birleşmişse uygulama değişimleri iki kimlikten de aynı zaman dizisinde okunur. Ham yanıt ve gözlemlerdeki özgün kimlikler korunur.

- `search` varsa mevcut ölçümü döndürür. Gerektiğinde yeni bir ölçüm için en fazla 45 saniye bekler. `--wait 0` kimlikleri hemen döndürür. Bekleme sona erdiğinde iş arka planda sürer.
- `track` için varsayılan ve asgari aralık **24 saat**. Örneğin `--every 6h` veritabanına takip veya iş eklenmeden reddedilir. Bu bir FindASO politikasıdır. Canlı Search yanıtlarında `Cache-Control: max-age=86400` gözlendi. Apple sıralama değişiklikleri için sabit bir yenileme süresi taahhüt etmiyor.
- `fresh_until` Apple yanıtındaki [HTTP tazelik süresidir](https://www.rfc-editor.org/rfc/rfc9111.html#section-4.2). Hesapta Cache-Control, Expires, Age, Date ve ağ süresi dikkate alınır. Hatalı bir başlığın takibi süresiz engellemesini önlemek için üst sınır 30 gündür. `reuse_until` ise bu tarihle başarılı ölçümden 24 saat sonrasının daha geç olanıdır. Başarısız ve bozuk yanıtlar başarılı arama olarak kullanılmaz. Geçerli sıfır sonuç korunur.
- Yeni arama, takip ve keşif sorgularında kelimenin tamamında en az iki harf veya rakam gerekir. Boşluklar, noktalama ve birleştirici işaretler sayılmaz. Örneğin `a` ve `1` tek başına aranmaz. `ai`, `3d`, `iş`, `睡眠` ve `a planı` geçerlidir. Toplu aramada panel atlanacak ifade sayısını gösterir. Keşifte kısa sözcükler daha uzun ifadelerde kullanılabilir.
- Kuralı karşılamayan eski kayıtlar Kelime Aramaları, hızlı arama ve otomatik popülerlik listelerinden çıkar. PostgreSQL tarafında harfler ve ondalık rakamlar Compose imajındaki `und-x-icu` ile değerlendirilir. Arşiv ve sıralamalar korunur. Eski takipler zamanı geldiğinde duraklar ve takip listesinden kaldırılabilir. Kuyrukta kalan kısa sorgular Apple’a gönderilmez.
- Anahtar kelimeler küçük harfle kaydedilir, gösterilir ve Apple’a bu şekilde gönderilir. Seçilen dil Türkçeyse `IŞIK İLAÇ` → `ışık ilaç` olur. Diğer dillerde Unicode’un varsayılan küçük harf dönüşümü kullanılır. Ülke düzeyindeki Ads raporlarında Türkiye için Türkçe kuralları uygulanır. Uygulama adları, açıklamalar ve arşivlenmiş özgün HTTP gövdeleri korunur.
- `search`, `refresh`, `track` ve otomatik takvim aynı anahtarı kullanır. Anahtar, büyük/küçük harf ve gereksiz boşluk farkları giderilmiş Unicode kelime, mağaza ülkesi ve seçilen yerelleştirmeden oluşur. Bekleyen iş paylaşılır. Saklanan sonuç okununca yeni bir Search ölçümü, sıra kaydı veya Apple arama çağrısı oluşmaz. Lookup etkinse eksik veya süresi dolmuş ayrıntılar ayrıca istenebilir. `source=cache` HTTP açısından taze kaydı, `archive` geçmiş ölçümü, `worker` kuyruktan tamamlanan ölçümü belirtir. Eski gözlemin zamanına `received_at` alanından bakın.
- İlk arama, takip, yenileme ve yeniden deneme dahil Apple’a giden her yeni arama `limit=200` kullanır. Gelen gövdenin tamamı arşivlenir ve dönen uygulamaların hepsi özgün sıralarıyla yazılır. Apple daha az sonuç döndürebilir. Örneğin 183 sonuç geldiyse aranan uygulamanın yalnızca bu 183 sonuç arasında görülmediğini söyleyebiliriz.
- **Kelime aramaları → Aramayı sil** seçili kelime, ülke ve dil satırını onaydan sonra arama listesinden ve hızlı aramadan kaldırır. Takip ayarları, bekleyen işler, sıralamalar ve arşiv korunur. Aynı kelimeyi aynı ülke ve dilde **Yeni arama** ile tekrar aradığınızda satır geri gelir. Geçerli bir sonuç varsa tekrar kullanılır.
- **Kelime takibi → Takibi kaldır** etkin veya duraklatılmış takvimi kaldırır ve gelecek aramalar için otomatik Lookup’ı kapatır. Bekleyen işler, önceden istenmiş Lookup işlemleri ve arşiv korunur. Bu işlem arama listesindeki görünürlüğü değiştirmez.
- Arama, takip ve `results RUN_ID` komutlarında sonuç sayısı seçilmez. API ve komut satırı, kaydedilmiş sıralamayı tam olarak döndürür. Panelde tüm kayıtlar arasında arayabilir ve sayfa değiştirebilirsiniz. `result_limit` Apple’a gönderilen sınırı, `result_count` ölçümdeki uygulama sayısını, `returned_count` yanıttaki kayıt sayısını gösterir.
- Eski ölçümlerin özgün istek kapsamı ve sıraları korunur. Şema 022 yalnızca önceki sürüme dönüş için eski `scheduled_limit` sütununa varsayılan değer tanımlar. Güncel uygulama bu alanı kullanmaz.
- Önceki sürümden geçişte ölçümler, ham içerik ve kimlikler korunur. Dil belirtilmemiş kayıtlara mağazanın varsayılan bağlamı atanır. Eski yanıtlara dil veya tazelik başlığı eklenmez. 24 saatten sık takvimlerin aralığı uzatılır. Çakışan takipler `alias_of` ile ilişkilendirilir. Güncel listede bulunmayan eşleşmeler duraklatılır.

### Sıralama ölçümünün kapsamı

[Apple Search API](https://performance-partners.apple.com/search-api) istek başına 1–200 sonuç kabul eder. [Sonar’ın iOS araştırması](https://trysonar.app/blog/how-long-app-store-keyword-changes-take) aynı API ile ilk 200 sırayı günlük izliyor. App Store cihaz aramasının kapsamı farklı olabilir.

| Hizmet | Yayımladığı ölçüm sıklığı |
|---|---|
| [Astro](https://tryastro.app/docs/data-overview-keywords/) | Uygulama açıkken her 24 saatte bir. |
| [AppTweak](https://help.apptweak.com/en/articles/4056262-how-to-analyze-your-keyword-list) | Rank sütunu 24 saatte bir. Canlı arama farklı sonuç gösterebilir. App Store görünümünde 250 uygulamaya kadar kapsam bildiriyor. [Hacim puanı 5 olan iOS kelimelerinde haftalık takip uygular](https://help.apptweak.com/en/articles/9755509-data-delivery-schedule). |
| [App Radar Finder](https://help.appradar.com/en/articles/10394002-keyword-research-finder) | Son 90 günde sıralamaya girilen kelimeler günlük güncellenir. |
| [Appfigures](https://help.appfigures.com/en/article/keyword-performance-9f0ocx/) | Plana göre saatlik veya günlük. |

Bu aralıklar araçların ne zaman ölçüm yaptığını gösterir. Apple’ın arama sıralamasını hangi anlarda değiştirdiğini bu verilerden çıkaramayız. Gün içinde sıra değişebilir. FindASO aynı ülke, kelime ve yerelleştirme için 24 saatlik alt sınırı korur.

### Sonuçları incele

Örnek kimlikleri önceki komutların çıktılarıyla değiştirin. `watch_id` takip, `run_id` ölçüm, `attempt_id` fiziksel istek, `track_id` Apple uygulama kimliğidir.

```sh
docker compose exec -T app /findaso history 1 20
docker compose exec -T app /findaso results 1
docker compose exec -T app /findaso ranks 123456789 20
docker compose exec -T app /findaso raw 1 > /tmp/findaso-response.json
docker compose exec -T app /findaso replay 1
docker compose exec -T app /findaso refresh 1
docker compose exec -T app /findaso pause 1
docker compose exec -T app /findaso resume 1
```

Takvim açılışta ve 15 saniyede bir taranır. Duraklatma sonraki otomatik ölçümleri etkiler. Kaçırılan saatler için geçmiş sıralama uydurulmaz. `refresh` geçerli bir kayıt varsa onun kimliğini verir. Süre dolduysa yeni ölçüm başlatır. `replay` kayıtlı gövdeyi kullanır, tamamlanmış ölçümün sırasını doğrular ve geçmişi değiştirmez. `raw` hatalı HTTP gövdelerini de döndürebilir. `queued` bekleyen, `processing` arşivlenmiş, `done` doğrulanmış, `invalid` ayrıştırılamamış, `failed` başarısız ölçümdür.

Her isteğin zaman aşımı 20 saniye. Geçici hatalarda en fazla beş fiziksel deneme yapılır. 429 durumunda tüm takipler en az bir dakika bekler. Hatalı bir başlığın sistemi süresiz durdurmaması için Retry-After değeri en fazla 24 saat uygulanır. Yanıt boyutu güvenlik sınırı 16 MiB. Daha büyük veya yarım kalmış gövdelerin alınan kısmı hata bilgisiyle saklanır ve normal sonuç kabul edilmez.

### Kendi uygulamalarını izle

`apps` tek bir kişisel liste tutar. Aşağıdaki örneklerde kendi Apple uygulama kimliklerinizi (`track_id`) kullanın.

```sh
docker compose exec -T app /findaso apps add 1110145109
docker compose exec -T app /findaso apps add 1110145109,389801252
docker compose exec -T app /findaso apps list
docker compose exec -T app /findaso apps rankings 1110145109
docker compose exec -T app /findaso apps remove 1110145109
```

- Kimlikler pozitif tam sayı olmalı. Bir tanesi hatalıysa toplu eklemenin tamamı reddedilir. Aynı kimliği tekrar eklemek ikinci kayıt oluşturmaz. Liste henüz arşivde görülmeyen kimlikleri de kabul eder. Apple'dan uygulama veya sahiplik doğrulaması istenmez.
- `apps list` etkin kimlikleri ve varsa son yerel gözlemdeki uygulama adını gösterir. İsim ülke ve dile göre değişebilir. `tracked_apps` yalnızca kimliği, etkinlik durumunu, ilk ekleme ve son durum değişikliği zamanını saklar.
- `apps rankings` uygulamanın en az bir kez görüldüğü her kelime, ülke ve yerelleştirmeyi ayrı satırda gösterir. Geçmiş aramalar ve yeni tamamlanan ölçümler otomatik olarak kapsanır. Hiç eşleşme yoksa boş liste döner.
- Aynı ülke ve kelime için kayıtlı en güncel popülerlik ölçümünün ayı `popularity_month`, kaynağı `popularity_source`, ülke genelindeki popülerlik `popularity_score`, kategori `popularity_genre`, kelimenin kategori içindeki sırası `popularity_rank_in_genre`, kaynak `popularity_run_id` alanlarında görünür. Bir aydaki son yanıtın ilk eşleşen satırı kullanılır. Puan yoksa değer `null` kalır. Ads verisi ülke genelindedir. Her dildeki uygulama sırası kendi Search ölçümünden gelir.
- `position` son başarılı ölçümdeki ilk sıradır. Aynı ölçümde kimlik birden çok kez dönerse arşivde tüm sıralar kalır. `position=null` uygulamanın o ölçümde dönen `result_count` sonuç arasında görülmediğini belirtir. `received_at` ölçümün zamanıdır. `last_seen_position` ve `last_seen_at` son görüldüğü sırayı ve zamanı korur. Başarısız ölçümler geçerli bir sırayı değiştirmez.
- `apps remove` uygulamayı pasif yapar. Tekrar `apps add` ile ilk ekleme tarihini koruyarak etkinleştirebilirsiniz. Kaldırılan uygulamanın keşif planları durur. Liste üyeliğinden bağımsız olarak son 20 görünümü incelemek için `ranks TRACK_ID 20` kullanın.

Bu komutlar yalnızca yerel veritabanını kullanır. Apple isteği veya kuyruk işi oluşturmaz. Kelime aramalarını `track`, günlük uygulama ayrıntılarını `lookup-track` ile ayrıca planlayabilirsiniz. Listeden çıkarmak bu takvimleri durdurmaz.

### Otomatik kelime keşfi

**Karar 044 · Sürekli keşif.** Her kurulumda aynı anda bir keşif çalışır. Uygulama ve ülke-dil alanlarını ayrı ayrı Tümü yapabilirsiniz. İkisi de Tümü ise genel keşif başlar. **Durdur ve başlat** mevcut ilerlemeyi kaydeder. Silme yalnızca keşif satırını ve gönderilmemiş özel işleri etkiler. Sıralamalar, takipler, ham yanıtlar ve kelimeler korunur.

Seçilen uygulamada önce başlık ve alt başlık tekilleri, sonra aynı alanlardaki doğal ikililer, başlık üçlüleri ve açıklama tekilleri araştırılır. İzin varsa AI önerileri, ardından kalan kombinasyonlar gelir. Genel keşif arşivdeki tüm uygulamaları ve kelimeleri kullanır. En çok 30 karakterlik ifadelerde tekrar mümkündür. Aynı pazarda olumlu sonuç süresiz kullanılır. Sıfır sonuç içeren bitişik diziler 30 gün elenir.

Her ülke ve dilde 10 yeni arama yapılır. Arşiv ve paylaşılan aramalar sayılmaz. İlk grup US, GB, CN, JP, BR, RU, DE, IN, VN, FR sırasındadır. Diğer ülkeler koda göre sıralanır. Her onluda önce varsayılan, sonra ek diller gelir. Aynı yerelleştirmedeki adaylar paylaşılır. Sıralama ve eleme ülkeye özgüdür. Yeni aday bulunmadığında keşif veri bekler.

PostgreSQL her keşfin konumunu ve arama bağlantılarını saklar. Ek yazma maliyeti karşılığında yeniden başlatmada ilerleme kaybolmaz. Arama ve ayrıntı işleri River kuyruğunu ve ortak kotayı kullanır. [API](API.tr.md#kelime-keşfi) ve [MCP](MCP.tr.md) aynı yönetim kurallarını uygular.

### Yeni keşif döngüsünün yerel önizlemesi

`loop preview` sabit bir ülke ve dilde verdiğiniz uygulama metinlerini işler. [Komut örneği](KOMUTLAR.md#yerel-kelime-üretimi) ilk aşamayı gösterir. Komut PostgreSQL bağlantısı kurulmadan çalışır. Ağ çağrısı, iş veya takip oluşturmaz. Mevcut `discover` komutları ve panel ayrı çalışmayı sürdürür.

- Üretici başlık, alt başlık ve açıklamayı ayrı işler. Yerel küçük harf dönüşümünü ve NFC normalleştirmesini uygular. Sayıları, kısa sözcükleri ve tekrarları korur. [Yerel sözlükler](internal/search/worddata/README.tr.md) Japonca, Çince ve Tayca sözcükleri ayırır. Bu dillerde yerel yazı bitişik, iki Latin sözcüğü boşluklu yazılır. Boşluklar dahil sınır 30 Unicode kod noktasıdır.
- Önce tüm tekiller, sonra ikililer ve daha uzun diziler üretilir. Aynı uzunlukta bitişik doğal ifadeler başlık, alt başlık, açıklama sırasıyla gelir. Noktalama, satır ve alan sınırları doğal ifadeyi keser. Birden çok uygulama aynı doğal ifadeyi içeriyorsa en güçlü alandaki farklı uygulama sayısı yüksek olan önce gelir. Eşitliği normalleştirilmiş anahtar çözer.
- Diğer sıralamalarda bütün sözcüklerin en az bir uygulamada birlikte bulunması gerekir. Aynı sözcük bir kez geçse de tekrar kullanılabilir. Uygulama desteği yüksek diziler önce gelir. Eşitlikte tam puanı 5 üzerindeki ifade öne alınır. Puanı 5 olan veya puanı eksik olup son sözcük çıkarılınca puanı 5 olan ifade sona bırakılır. Kalan eşitliği sözcük anahtarlarının sırası çözer.
- `zeros` listesi yalnızca ilgili ülke ve dilin halen geçerli boş aramalarını içerir. Üretici boş sonuç veren ifadenin kendisini `zero: true` ile gösterir. Yalnız aynı sözcükleri aynı sırada yan yana içeren daha uzun diziler elenir. Örneğin `calma mente` boşsa `mente calma` üretilebilir. Puan ve arama hatası eleme kanıtı oluşturmaz. Şimdilik 30 günlük geçerliliği girdi hazırlayan taraf belirler.
- Bellekte sabit sözlük, uygulama bağları, tek uzunluğun doğal ifadeleri ve sınırlı bir çıktı sayfası tutulur. Aynı derinlikte farklı sözcük ayrımlarıyla yazılan aynı metin tek sorguda birleştirilir. Daha kısa geçerli ayrım varsa önce o kullanılır. Devam bilgisi yalnız aynı girdi ve üreteç sürümüyle geçerlidir.

### PostgreSQL'de keşif turu

028 geçişi [yerel keşif komutlarını](KOMUTLAR.md#postgresqlde-keşif-turu) ekler. Başlangıçta genel tarama kapalıdır. `loop sync`, `loop step` ve `loop status` yalnız yerel PostgreSQL'i kullanır. Kullanıcının başlattığı normal arama, izleme, Lookup, Ads ve mevcut tek uygulama keşfi kendi akışında çalışır. 029 ile otomatik Search ayrıca açılabilir.

**Başlangıç ve kaynaklar** — Aynı işlemde çalışan PostgreSQL tetikleyicileri yeni uygulama gözlemi, doğrulanmış alt başlık ve sonlanan fiziksel arama için kaynak kimliklerini ekler. Önceki uygulama imajı da bu tablolara yazdığında kaynaklar yakalanır. Geçmiş aktarımı en fazla 500 kaynak satırını ve son konumu birlikte kaydeder. Yarım kalan sayfa tekrar işlenebilir. Arşivden yeniden işlenen aynı ölçüm bir kez bağlanır. Gizlenmiş arama kaynak olarak kalır, görünürlüğü değişmez. Aranmamış öneri, sadece planlanmış iş ve mevcut bir mağaza ile eşleşmeyen geçmiş girdi tura eklenmez. Eski kayıtlar korunur.

**Tur sınırı** — Her ülke ve dilin bir giriş numarası vardır. Yeni gözlemler bu numarayı işlem bitene kadar paylaşımlı kilitle okur. Tur açılırken aynı satır kısa süreliğine kilitlenir ve giriş numarası bir artırılır. Açılan tura ait gözlemler ve tamamlanmış Ads kaynakları böylece sabit kalır. Sonraki uygulama metinleri ve puanlar açık turun sırasına girmez. Her uygulamanın en son kullanılabilir gözlemi yanıt zamanı ve deneme kimliğiyle seçilir. Alt başlık, ülke, dil, başlık ve sürüm eşleşirse kullanılır. Alanlar ve sözcük konumları saklanır. Aynı metin sonraki turda tekrar kopyalanmaz. Kaynak bağlantıları ve değişmeyen uygulamaların desteği korunur.

**İlerleme** — Komut başına tur açılışı ile her sayfa ayrı işlemlerdir. Bir sayfayı tek işlem ilerletir. Adayın anahtarı tur içinde benzersizdir. Sırası, kaynakları, işi kimin üstlendiği, varsa arama kimliği ve devam konumu birlikte kesinleşir. En fazla 500 hazır veya paylaşılan aday birikir. Mevcut uzunlukta sonuç bekleyen aday varken daha uzun ifadeler üretilmez. Aynı kullanıcı komutunu tekrar vermek kayıtlı konumdan devam eder.

**Sonuç seçimi** — İlgili ülke, dil ve sözcükte son geçerli yanıt, özgün yanıt zamanı ve eşitlikte deneme kimliğiyle seçilir. Dolu sonuç süresiz kullanılır. Boş sonuç 720 saat boyunca genişlemeyi engeller. Daha yeni bir hata bunu değiştirmez. Yeni bir dolu ölçüm veya sürenin dolması, sonraki yerel adımda engeli kaldırabilir. Süresi dolmuş bir geçmiş kaydı tek başına yeni bir dış isteğe neden olmaz. Gerektiğinde değişen engellerle aynı sabit girdiler yeniden değerlendirilir. Eski öneriler ve ham kayıtlar silinmez.

**Kaynak maliyeti** — Kombinasyonlar önceden yazılmaz. Kalıcı aday sayısı, hazırlanan ve önceden aranmış ifadelerle artar. Çalışma belleği o mağazanın metinleri, puanları ve o uzunluktaki doğal ifadelerle büyür. Tek bir `loop step` çağrısında sayfalar aynı üreticiyi kullanabilir. Süreç yeniden başladığında arşivdeki sözcükler yüklenir.

### Genel keşif zamanlayıcısı

**İfade uzunluğu** o anda taranan ifadedeki sözcük sayısını gösterir. Genel keşif anahtarının yanındaki durum alanı işlemin sonucunu bildirir. Bekleme süreleri hem sonraki tura kalan en eski sözcüğü hem de ilk 10 için bekleyen en eski ayrıntıyı kapsar. Aynı uygulama kaynağında kesintisiz bulunan sözcüklerin bekleme zamanı korunur. 038 öncesi kayıtlar için bilinen son yayın zamanı kullanılır. Son 24 saatte açılan ürün sayfası işi sayısını aynı mağazadaki başarılı arama sayısına bölerek iş yükünü izleyebilirsiniz. Eski turlardan da iş gelebildiğini hesaba katın. Bu ölçümler tur kapanışını, sözcük önceliğini veya Apple kotasını değiştirmez.

044 sürümü [keşif yönetimini](API.tr.md#kelime-keşfi) tek zamanlayıcıda birleştirir. Eski etkin genel kapsam devam eder. Günlük planlar durdurulur, tek seferlik çalışmalar geçmişte kalır. Eski ücretli çağrı izinleri taşınmaz. `loop enable` ve `loop disable` mevcut genel hedefi yönetir. Başka bir etkin keşfi değiştirmek için paneli kullanın.

- Takip zamanlayıcısından ayrı çalışan yerel hazırlık döngüsü bir seferde tek ülke ve dil için en fazla beş sayfa işler. Bekleyen pencere boşaldığında kayıtlı sonuçlarla devam eder. Kaynağı kalmayan mağaza yeni veri ya da gerekli bir engelin süresini bekler. İlerleme bekleyen aday sayıları pencere yeniden değerlendirildiğinde güncellenir.
- 032 ile genel keşif, üç tür de hazırken her 10 fiziksel iznin 6'sını kelime aramasına, 1'ini Lookup'a ve 3'ünü ürün sayfasına ayırır. Hazır işi olmayan türün sırası bekleyen diğer türe geçer. Kullanılmayan izin birikmez. Manuel işler ve takipler önce gelir. Kalan kapasitenin tamamı uygunsa dakikada yaklaşık 12 arama, 2 Lookup ve 6 ürün sayfası hedeflenir. İstek süreleri ve yeniden denemeler tamamlanan kelime sayısını etkiler.
- Her iş türü önce o türde en uzun süredir izin almayan hazır ülkeye, sonrasında o ülkedeki en uzun süredir bekleyen hazır dile gider. Birden fazla türde işi olan ülkeler daha çok toplam istek alabilir. Her ülke için tür başına bir hazır iş, tüm türlerde toplam dört hazır ve ertelemeler dahil sekiz iş sınırı uygulanır. Ertelenmiş işler hazır olunca sayı geçici olarak artabilir. Sıra, yeniden denemeler dahil fiziksel izinle ilerler. İş eklemek ve arşiv kullanmak sırayı değiştirmez.
- Manuel aramalar ve takipler önce işlenir. Search, Lookup ve ürün sayfası aynı Apple iznini kullanır. Ortak 429 beklemesi sürer. Otomatik Search dolu arşiv sonuçlarını süresiz kullanır. Kuyruğa girişte ve fiziksel izin öncesinde, eski bir yanıtın sonradan işlenmesi ya da daha kısa bir ifadenin boş dönmesi yeniden kontrol edilir.
- Döngünün oluşturduğu işin sahibi kalıcı istek kimliğine bağlanır. Aynı işi bir kullanıcı, takip, tek uygulama keşfi veya manuel tekrar da istediğinde ortak iş durmaz. İzin verilmiş çağrılar tamamlanır. Kayıt ve ayrıştırma sürer. Bekleyen, yalnız döngüye ait River işleri `pending` durumunda korunur. Takvim denetimi eşzamanlı çalışan işlerden sonra eksik durum değişikliklerini tamamlar.
- Geri dönüşten önce etkin keşfi panelden veya kimliği ve güncel sürümüyle `POST /discoveries/{id}/pause` üzerinden durdurun. `loop disable` yalnızca genel kapsamı yönetir. `loop_settings.enabled` değerinin false olduğunu ve özel işlerin askıya alındığını doğrulayın. Çalışan işlerin bitmesini bekleyin, geçmişi koruyun ve 043 sürümünde keşfi kapalı tutun. Eski Mac paketi yeni şemayı reddedebilir. Şemaya uyumlu bir düzeltme paketi tercih edin.

### Arama sonuçlarından yeni uygulama metinlerine

030 geçişi her geçerli ve dolu aramayı bir grup olarak kaydeder. Geçmişteki sonuçlar da dahildir. Döngü kapalıyken yeni gözlemler kaydedilir. Açılınca her adımda en fazla 16 yanıtın sıralamaları işlenir ve 100 uygulamanın durumu denetlenir. Böylece yanıtın arşivlendiği işlemde yüzlerce yeni River işi oluşturulmaz. PostgreSQL'de her grup için bir durum satırı ve her ülke, dil ve uygulama üçlüsü için bir güncel kontrol satırı tutulur.

- İlk 10 uygulamanın ayrıntıları önceliklidir. 032 ile grup sayıları arka plandaki iş yükünü gösterir. Arama ve tur kapanışı bu işleri beklemez. Ayrıntılar daha geç tamamlanabilir. Birden çok aramadaki aynı uygulama ortak kontrolü kullanır. Doğrulanmış boş sonuç bir grup açmaz.
- Ülke, dil ve uygulamaya ait Search verisinde başlık, sürüm, açıklama ve doğrulanabilir ürün bağlantısı varsa ilk keşif bu veriyi kullanır. Eksik veri, takip edilen uygulama veya değişen başlık ya da sürüm için uyumlu Lookup aranır, gerekirse istenir. Kullanıcının Lookup talepleri ve ayrı takip takvimleri sürer. Search kendi kaynağıyla kaydedilir. Daha az Lookup yapılması, sadece Lookup ile görülebilecek değişikliklerin fark edilmesini geciktirebilir.
- Lookup aynı ülke ve dilde en çok 20 uygulama alır. Hazır öncelikli uygulamalardan sonra yer kalırsa diğerleri eklenir. Bir kullanıcı grubun bir bölümünü isterse kalan otomatik işler ayrı tutulur. Mevcut Lookup takvimi ve önbellek süresi korunur.
- Başlık ve sürüm için özgün yanıt zamanı, eşitlikte deneme kimliği esas alınır. Aynı başlık ve sürümün kesintisiz görüldüğü dönemden uyumlu Lookup, açıklama, ürün bağlantısı ve doğrulanmış alt başlık yeniden kullanılabilir. A → B → A değişiminde ilk A döneminin alanları taşınmaz. Başlık kelimeyle birebir eşleşse bile alt başlık kontrol edilir. Denemeler bittiğinde doğrulanamayan alan eksik işaretlenir. Kalan metin kullanılır. Eksik Lookup bir uygulamanın kaldırıldığını göstermez.
- Kullanılabilir metnin özgün gözlem kimlikleri açık veri grubuna hemen bağlanır. Alt başlık doğrulanınca açık gruba eklenir. Tur başlamışsa içerik sabit kalır ve yeni bilgi sonraki tura girer. Önceki sürümlerde başlayan turların kaynakları korunur.
- 032 geçişi gönderilmemiş ayrıntı işlerini tekrar değerlendirir. Gönderilmiş işler ve arşiv korunur. 031'e geri dönmek için genel keşfi durdurun ve bekleyen işlerin durduğunu doğrulayın. Eski sürüm bu şemayı okuyabilir. Eski sürüm altında keşfi tekrar açmadan önce eski bekleme kuralının geri geleceğini ve hazırlanmış kaynakların korunacağını dikkate alın.
- Arama listesine kaydedilen kelimeler otomatik popülerlik sorgusuna girer. Search, Lookup, alt başlık ve zorluk işlerini beklemez. Henüz arama listesine girmemiş öneriler gönderilmez. Aynı ülkedeki diller puanı paylaşır. Oturum ve ülke kapsamı kendi kurallarına uyar. Puan eksikliği keşfi durdurmaz. Bu akış OpenRouter kullanmaz.

**Arşiv ve ilerleme** · Manuel aramada, tek uygulama ve genel keşifte popülerlik aynı kuralla alınır. Keşfi kapatmak veya arama işini iptal etmek listeye giren kelimelerin popülerlik kontrolünü durdurmaz. Keşif geçmişinde manuel olarak tekrarladığınız işin son geçerli ölçümü ve ilk işe bağlantı birlikte görünür. Başlık veya sürüm değiştiğinde eski dönemden metin taşınmaz. Aynı başlığa geri dönüldüğünde de yeni dönem geçerlidir.

### OpenRouter ile AI destekli keşif

Model ve anahtar aynı kaldığında kaydetmek bekleyen AI işlerini etkilemez. Henüz izin almamış eski işler, model değişmişse veya anahtar kaldırılmışsa o ayarlarla dış çağrı başlatmaz.

**Karar 008 · İsteğe bağlı AI önerileri** (020). Yeni ve mevcut planlarda AI başlangıçta kapalıdır. Bir modeli bir kez seçip yalnızca istediğiniz uygulama ve mağazalarda kullanabilirsiniz.

1. Kendi FindASO uygulamanızda veya panelinizde **Ayarlar → Genel** bölümünü açıp OpenRouter anahtarınızı girin. [Yapılandırılmış çıktı](https://openrouter.ai/docs/guides/features/structured-outputs) destekleyen bir model seçip **Ayarları kaydet** düğmesine basın. Arama kutusuna model veya sağlayıcı adını yazabilirsiniz. Giriş ve çıkış ücretleri [OpenRouter kataloğuna](https://openrouter.ai/docs/faq) göre 1 milyon token başına USD cinsinden gösterilir. Liste giriş fiyatına göre sıralanır. Fiyatlar isteğin toplam maliyetini göstermez. Modeli sonra anahtarı yeniden girmeden değiştirebilirsiniz. Kaydetme sırasında model çağrısı yapılmaz.
2. **Kelime keşfi** ekranında izlenen bir uygulamayı seçin. Ücretli modeli kontrol edip **Öncelikli kelimeler bittiğinde OpenRouter kullan** seçeneğini açın. Tüm uygulamalar seçildiğinde toplu AI çağrısı yapılmaz.
3. Onaylanan model, yerelleştirme ve kaynak metin aynıysa öneriler yeniden kullanılır. Modelden uygulamaya ait başlık, alt başlık, açıklama ve bilinen kelimelerle 100 yeni ifade istenir. Daha az öneri gelebilir. Boş veya belirsiz yanıt için otomatik olarak ikinci ücretli çağrı yapılmaz. Ayarlar değiştiğinde yeni bir keşifte tekrar izin verin.

**Seçiciler.** Paneldeki [shadcn Combobox](https://ui.shadcn.com/docs/components/base/combobox) bileşeni Base UI ile çalışır. Uygulamaları adı, geliştiricisi veya kimliğiyle arayabilirsiniz. Lookup ve Apple Ads için listede olmayan sayısal kimliği yazıp Enter ile seçebilirsiniz. Model listesinde yapılandırılmış metin çıktısı ve bilinen fiyatlar aranır. Seri adı model kimliğinden türetilir. Her seride önce kararlı sürüm, sonra en yeni katalog tarihi tercih edilir. Ayrı maliyet ve kapasite sınıfları korunur. Kayıtlı model otomatik değiştirilmez.

**İşleme ve geri dönüş.** Tek işçili `discovery_ai` kuyruğu sayesinde model beklerken Apple işçileri serbest kalır. İstek gövdesi, ham yanıt ve işlenmiş kelimeler `discovery_ai_runs` tablosunda tutulur. Anahtarı geri yansıtan yanıtlar ile 1 MiB üzerindeki gövdeler kaydedilmez. Yanıtın işlenmesi dış çağrıdan ayrıdır. Aynı iş yeniden çalışırsa ikinci bir model isteği başlatmaz. Üretim başarısız olduğunda plan yerel önerilerle devam eder. 019 sürümüne dönmeden önce AI planlarını durdurun ve `discovery_ai` kuyruğunun boşalmasını bekleyin. Şemayı ve kayıtları koruyun.

### Bekleyen işleri yönet ve hataları yeniden dene

`jobs` arama ve Lookup ölçümlerini birlikte gösterir. Her satırda `kind` ve `run_id` birlikte kullanılır. Arama 12 ve Lookup 12 farklı işlerdir. River işi veri alma aşamasından ayrıştırmaya geçerken değişebildiği için komutlarda `river_job_id` kullanmayın. Bir takip takviminde henüz kuyruğa alınmamış gelecek ölçümler için `list` komutuna bakın.

```sh
docker compose exec -T app /findaso jobs
docker compose exec -T app /findaso jobs --kind search
docker compose exec -T app /findaso jobs --kind lookup --limit 20 --offset 0
docker compose exec -T app /findaso jobs --state failed
docker compose exec -T app /findaso jobs --state cancelled
docker compose exec -T app /findaso jobs --state all --limit 20
```

Varsayılan `pending` listesi bekleyen ve çalışan işleri en eskiden başlayarak gösterir. Diğer listelerde son ölçüm önce gelir. `--limit` 1–200 arasındadır ve varsayılanı 50’dir. `--offset` ilk kaç satırın atlanacağını belirler. `failed` hem kalıcı hataları hem `invalid` yanıtları kapsar. Otomatik tekrar planlanmış bir iş bekleyenler arasındadır. `retry_at` ve `river_scheduled_at` alanlarını kontrol edin. Boş liste `[]` olarak görünür.

**İptal.** Örneklerdeki kimlikleri listeden seçtiğiniz ölçümle değiştirin. Yalnızca `cancellable=true` olan işler iptal edilebilir. Komut, işlem anında hâlâ beklemede olduğunu yeniden doğrular. Çalışmaya başlamış işi kesmez. Lookup iptali listedeki `track_ids` grubunun tamamını etkiler. Aynı işi paylaşan diğer aramalar da etkilenir. İptal önceki ham yanıtları silmez ve günlük takibi kapatmaz. Gelecekteki ölçümleri de durdurmak istiyorsanız ayrıca `pause` veya `lookup-pause` kullanın.

```sh
docker compose exec -T app /findaso cancel search 12
docker compose exec -T app /findaso cancel lookup 27
```

**Yeniden deneme.** `retry` yalnızca `failed` veya `invalid` ölçümler içindir. İşin sonucunu beklemeden kimliği ve işlemi döndürür.

```sh
docker compose exec -T app /findaso retry search 12
docker compose exec -T app /findaso retry lookup 27
```

| `action` | Anlamı |
|---|---|
| `cancelled` | İş iptal edildi. Sonradan gelen eski teslimat tekrar başlatamaz. |
| `requeued` | Ağ hatası veya bozuk gövde nedeniyle yeni bir ölçüm açıldı. Özgün ölçümde `retried_by`, yenisinde `retry_of` bağlantısı bulunur. |
| `reprocess` | Başarılı yanıt arşivlenmiş, yerel işleme tamamlanamamış. Aynı ölçüm tekrar ayrıştırılır. |
| `existing` | İlgili tekrar denemesi, devam eden iş veya kullanılabilir sonuç zaten var. Yeni çağrı planlanmadı. |

Aynı başarısız ölçüme iki kez `retry` vermek ikinci bir ağ işi açmaz. Yeni deneme de başarısız olursa onun `run_id` değerini kullanın. Çıktıdaki kimlikle aramalar için `results`, Lookup için `lookup-results` çalıştırın. Lookup grubundaki bir kimliğin daha yeni bir işi varsa eski iş o hedefi devralmaz. Bir Lookup hatasının bir saatlik yerel beklemesi elle tekrar denenebilir. Ortak Apple kotası ve 429 beklemesi geçerlidir.

`retry` canlı işlem akışını sürdürür. Aramada önceden seçilen otomatik Lookup açık ise yerel ayrıştırma sonrasında da ayrıntı işleri planlanabilir. Yalnızca arşiv üzerinden çalışmak için `replay` veya `lookup-replay` kullanın. İptal edilen ölçümü tekrar işlemek yerine yeni bir istek başlatın. Önceki sürüme dönülürse eski komutlar bu yönetim seçeneklerini tanımaz. 009 geçişi ve tarihsel kayıtlar korunmalıdır.

### Uygulama ayrıntıları ve alan geçmişi

Bir uygulamanın ilk Lookup isteğinde henüz bağlı iş yoksa sistem işi oluşturur. Hedefin başlangıç zamanı saat farkı nedeniyle ileride görünse bile ilk istek geçerli bir iş kimliği alır. Sonraki istekler mevcut iş, önbellek ve yeniden deneme sürelerine uyar.

**Uygulamalarım → Ayrıntılar** ekranında seçili ülke ve dil için arşivlenen mağaza kaydının puanını, ekran görüntülerini, açıklamasını ve sürüm notlarını inceleyebilirsiniz. Görsel bulunan cihazlar arasında geçiş yapın. Bir görüntüyü büyütmek için seçin, yön tuşlarıyla gezinin ve Esc ile kapatın. Arşivde Apple’ın döndürdüğü bağlantılar saklanır. Görsel dosyalarının açılması Apple’ın bu bağlantıları sunmaya devam etmesine bağlıdır. Bu ekranı açmak yeni bir Search veya Lookup işi başlatmaz.

**Arama sonuçlarından otomatik Lookup varsayılan olarak kapalıdır.** Her başarılı Search ölçümünde özgün yanıt, tüm sıralamalar ve Search gözlemleri yine saklanır. Uygulama ayrıntılarını da istemek için `--lookup` ekleyin.

```sh
docker compose exec -T app /findaso search --term "notizen" --country AT
docker compose exec -T app /findaso search --term "notizen" --country AT --lookup
docker compose exec -T app /findaso track --term "notizen" --country AT --every 24h --lookup
docker compose exec -T app /findaso track --term "notizen" --country AT --every 24h --lookup=false
```

- `search --lookup` yalnız bu arama için geçerlidir. Mevcut kelime takibinin ayarını değiştirmez. Önbellekte sonuç varsa ayrıntılar bu sonuçlardan planlanır. Aynı arama Apple’a tekrar gönderilmez.
- `track --lookup` seçimi sonraki ölçümlerde ve `refresh` komutunda da kullanılır. Aynı kelime, ülke ve yerelleştirmede `track` komutunu `--lookup=false` ile veya `--lookup` vermeden çalıştırmak gelecek ölçümlerde otomatik Lookup’ı kapatır. Güncellemeden önce oluşturulmuş kelime takipleri de kapalı başlar. Önceden istenmiş işler iptal edilmez.
- `list` çıktısında `auto_lookup` takip ayarıdır. Arama çıktısında `requested_lookup` bu çağrının tercihini, `auto_lookup` paylaşılan ölçüm için Lookup isteyen bir çağrı olup olmadığını belirtir. Bekleyen aramaya sonradan katılan bir çağrı Lookup isteyebilir. `lookup_planned_at` ayrıntıların ilk planlandığı zamandır.
- Etkinleştirildiğinde arka plandaki Lookup tüm sonuçları kapsar. Aynı uygulama, mağaza ve yerelleştirme için bekleyen iş paylaşılır. İlk kez görülen 200 farklı uygulama, tek mağaza ve dil için 20 kimlik içeren 10 gruba ayrılır.

```sh
docker compose exec -T app /findaso lookup 389801252 --country AT --locale de-DE
docker compose exec -T app /findaso app 389801252 --country AT --locale de-DE
docker compose exec -T app /findaso changes 389801252 --country AT --locale de-DE --field price
docker compose exec -T app /findaso changes 389801252 --country AT --locale de-DE --watch 3
docker compose exec -T app /findaso lookup-track 389801252 --country AT --locale de-DE
docker compose exec -T app /findaso lookup-pause 389801252 --country AT --locale de-DE
```

- `lookup` önce yerel kaydı kontrol eder. Yeni bir iş gerekirse en çok 45 saniye bekler. `--wait 0` iş kimliğini hemen verir. Başarılı bir yanıt en az 24 saat kullanılır. Apple daha uzun tazelik süresi bildirirse o tarih esas alınır. Geçerli boş sonuç da gözlemdir. Beş denemesi tükenen, kalıcı hatalı veya ayrıştırılamayan bir iş yeni talep gelse de bir saat bekler. Otomatik yeniden ölçüm yalnız etkin takiplerde veya sonraki keşifte yapılır.
- Tek arama veya `lookup` kalıcı günlük takip başlatmaz. Lookup etkin bir aramada tekrar görülen uygulamanın süresi dolmuş ayrıntıları yenilenir. Aramalardan bağımsız günlük izleme için `lookup-track` kullanın. `lookup-pause` bu takvimi durdurur. Aynı kapsamda tekrar `lookup-track` vererek devam edebilirsiniz. Kuyruktaki iş tamamlanır.
- `app` son doğrulanmış Lookup kaydını yerelden okur. Henüz yoksa Search gözlemini kaynağı ve takip kimliği ile gösterir. Yanıtta kimlik bulunmazsa `latest_lookup.returned=false` döner. Önceki Lookup bilgisi sunuluyorsa `stale=true` olur. Uygulamanın kaldırıldığı varsayılmaz. Eksik kimlik sonraki uygun sorguda tek başına istenir.
- `changes` aynı ülke ve yerelleştirmedeki Lookup gözlemlerini karşılaştırır. `--watch` belirli bir Search takibinin serisini seçer. İlk yanıt başlangıç değeridir. Her değişimin eski ve yeni değeri, iki gözlem zamanı ve ham istek kimlikleri verilir. `--field` olmadan tüm alanlar, `--field price` ile tek alan, `--field /offers/price` ile iç içe alan seçilir. Diziler sıralarıyla karşılaştırılır. Gelmeyen alan `present=false`, açıkça gönderilen null ise `present=true` ve `value=null` olur. Uygulamanın tümü eksikse `not_returned` dizisine yazılır.
- `status` çıktısının `lookup` bölümünde günlük takip sayısı, bekleyen ve işlenen grup sayıları, son başarı zamanı ve son 24 saatin başarısız işleri bulunur. Ana bölümdeki Apple kotası iki modülün toplamıdır.

Kayıtlı bir aramadaki uygulamaların ayrıntılarını sonradan istemek için `lookup-search` kullanın. Bu komut aramayı tekrarlamaz. Aşağıdaki örnekte ilk satırdaki 3 bir Search ölçümü, sonraki satırlardaki 1 örnek Lookup ölçümü, son satırdaki 6 ise fiziksel istek kimliğidir.

```sh
docker compose exec -T app /findaso lookup-search 3
docker compose exec -T app /findaso lookup-results 1
docker compose exec -T app /findaso lookup-replay 1
docker compose exec -T app /findaso raw 6
```

`lookup-results` grubun denemelerini ve her kimliğin dönüp dönmediğini gösterir. `lookup-replay` ve `replay` yalnızca arşivi okur ve doğrular veya eksik yerel kayıtları üretir. Tekrar işleme yeni Apple isteği planlamaz. Daha önce kuyruğa alınmış canlı işler ayrıca tamamlanır.

**Karar 003 · Katalog ve gözlem geçmişi**

[Apple’ın Lookup belgesi](https://performance-partners.apple.com/search-api) kimlik ile sorguyu açıklıyor. Aynı istekte 20 uygulama seçimi yerel bir paketleme kararıdır. AT mağazasında iki kimlikle yaptığımız kontrolde `de_de` ve `en_gb` farklı açıklamalar döndürdü. Her ikisi de EUR kullandı ve 86.400 saniyelik önbellek süresi bildirdi. Her yerelleştirme için farklı metin garantisi yoktur.

Her fiziksel deneme tam olarak bir Search veya Lookup ölçümüne bağlıdır. Her geçerli uygulama nesnesi `app_versions` içinde özgün JSON olarak saklanır. Aynı uygulamaya ait birebir aynı içerik tek sürümü paylaşır. `app_observations` her gözlemi kaynak, mağaza, dil, zaman ve istek kimliğiyle ayrı tutar. Bu iki tabloya çalışma hesabıyla yalnızca ekleme ve okuma yapılabilir. Değişimler sorgu anında seçili serinin kayıtlarından hesaplanır. Bu sayede geç işlenen yanıt doğru zaman aralığına eklenir, A → B → A iki değişim olarak görünür ve aynı alanlar her gözlemde ayrı satırlar halinde çoğaltılmaz. Uzun geçmişlerde karşılaştırma süresi serinin uzunluğuyla artar.

008 öncesi sürüm tüm aramalarda otomatik Lookup başlatır. O sürüme dönülürse yeni arama almadan önce bu davranışı dikkate alın. Eski sürüme dönmeden önce hem `fetch` hem `parse` kuyruklarında kalan `lookup_fetch` ve `lookup_parse` işlerini denetleyin. Yeni iş üretilmesini durdurun ve kuyrukları yeni sürümle boşaltın. Şemayı ve ham arşivi geriye almayın.

### Ortak hız sınırı ve bekleme

FindASO dakikada en fazla **20 istek** için yer ayırır. PostgreSQL’de iki izin arasında en az 3 saniye bulunur. Birikmiş işleri aynı anda göndermez. Yeniden denemeler de bu kotaya dahildir. İşçi kısa aralığı açık işlem tutmadan bekler ve göndermeden önce izni tekrar kontrol eder. Yavaş yanıtlar ve sağlayıcının istediği ek beklemeler gerçekleşen hızı düşürebilir.

Search, Lookup ve tüm tekrar denemeleri PostgreSQL’deki ortak istek takvimini kullanır. Beklerken yeni aramalar `--wait 0` ile kuyruğa alınabilir. Arşiv ve önbellek okumaları devam eder. İşçiler yeniden başlasa da bekleme zamanı korunur. [HTTP 429](https://www.rfc-editor.org/rfc/rfc6585#section-4) alındığında uygulama yanıtı arşivler, varsa [Retry-After](https://www.rfc-editor.org/rfc/rfc9110#section-10.2.3) değerini işler ve kalan deneme hakkı olan işi erteler. Başlık hem saniye hem HTTP tarihi biçiminde kabul edilir. Apple'ın kota aşımında hangi yanıtı vereceği garanti edilmez.

- `status` içindeki `apple_requests_per_minute` yapılandırılan üst sınırı, `apple_request_interval_seconds` iki izin arasındaki süreyi, `apple_wait_seconds` ise bir sonraki olası isteğe kalan süreyi gösterir. Normal istek aralığı da bu süreye dahildir. `apple_last_429_at` son 429 zamanını, `http_429_24h` son 24 saatteki sayıyı gösterir.
- `history WATCH_ID` içindeki her denemede HTTP durumu ve varsa özgün `retry_after` başlığı yer alır. `retry_at` bekleyen işin yeniden denenebileceği ilk zamandır. Ortak bekleme bu zamanı uzatabilir. Eski yanıtların eksik başlıkları boş bırakılır.

Yerel HTTP test sunucusu ilk 20 isteği kabul edip 21. istekte örnek bir 429 üretir. River testleri sahte bir sağlayıcıyla 20 arama ve bir tekrar denemesinin zamanlarını ve 429 sonrasındaki bir dakikalık beklemeyi gerçek zamanlı ölçer. Testler Apple’a trafik göndermez.

```sh
docker compose -f compose.test.yaml run --rm -e FINDASO_TEST_REAL_WAIT=1 test go test -race -count=1 -v -run 'TestLocalQuotaResponse|TestShortRetryAfter|TestRiverResumesAfterRealCooldown|TestConcurrentWorkersShare|TestRiverTwentyPerMinute' ./internal/apple ./internal/search
```

### Apple Ads aylık popülerlik raporu

`ads` komutları Apple Ads Platform API v1 üzerinden bir ülkenin tamamlanmış bir UTC ayına ait [Search Term Popularity](https://developer.apple.com/documentation/apple-ads-platform-api/query-app-search-term-popularity-data?changes=la_9_1) raporunu okuyabilir. İsteğe bağlı kategori ve kelime filtresi vardır. Raporun kapsamı ülke ve kategoridir. Bir dil veya uygulama sıralaması hakkında sonuç çıkarmaz. Apple [aylık veriyi bir sonraki ayın 5'inde güncellediğini ve 15 ay tuttuğunu](https://developer.apple.com/documentation/apple-ads-platform-api/searchtermpopularitytimerange) belirtiyor.

1. [Apple Ads erişimini](https://ads.apple.com/app-store/help/campaigns/0022-use-the-apple-ads-platform-api) salt okuma rolüyle yapılandırın. Yönetici API kullanıcısına rol atar. API kullanıcısı kendi oturumunda Account Settings → API bölümünden açık anahtar ekler. Tek yönetici varsa yönetici rolünü koruyun. App Store Connect anahtarıyla Ads hesabına giriş yapılamaz. [Apple Ads OAuth kurulumunda](https://developer.apple.com/documentation/apple-ads-platform-api/implementing-oauth-for-the-apple-ads-platform-api?changes=_3__2%2C_3__2) yalnızca açık anahtar Apple'a yüklenir.
2. Ana makinede `asc ads auth status` ile profili, `asc ads auth discover` ile hesapları kontrol edin. Birden çok profil varsa `--ads-profile` ile seçin. Yetki listesindeki v1 reklam hesabı kimliğini `ASC_ADS_AD_ACCOUNT_ID` olarak belirleyin. Organizasyon kimliği farklıdır.
3. [Komut rehberindeki örneklerle](KOMUTLAR.md#apple-ads-popülerlik-raporu) önce önizlemeyi, ardından tek sayfalık raporu çalıştırın. `bash deploy/ads-popularity.sh` erişim belirtecini `asc` üzerinden alıp doğrudan komutun standart girdisine iletir. Özel anahtar ana makinede kalır. Belirteci komut satırına, depoya veya Compose ayarlarına yazmayın.

`ads popularity` tek sayfa ister. İlk sayfa varsayılan 5 satırdır. [İstek modelindeki](https://developer.apple.com/jp/documentation/apple-ads-platform-api/searchtermpopularityqueryrequest) ve kurulu `asc` aracındaki 5.000 satır sınırı uygulanır. [Genel bakışta](https://developer.apple.com/documentation/apple-ads-platform-api/insights-endpoints?changes=l_3_1) 10.000 yazıyor. Bu sınırlar sayfa başına satırı ifade eder. Aylık sorgu, Apple'ın örneğindeki gibi üst düzey `fields` göndermeden yapılır. Gelmeyen metrikler `null` kalır.

| Alan | Anlamı |
|---|---|
| `score` | Ülkedeki göreceli popülerlik, 1–100 |
| `genre_score` | Kategori içindeki göreceli popülerlik, 1–100 |
| `rank_in_genre` | Arama ifadesinin kategorideki popülerlik sırası |
| `tier` | 1–5 popülerlik grubu |
| `rate_limit`, `remaining`, `reset_seconds` | [Apple Ads kota başlıklarının](https://developer.apple.com/documentation/apple-ads-platform-api/rate-limits?changes=latest___6_2%2Clatest___6_2) yanıt alındığı andaki değerleri |
| `reused`, `received_at` | Yerelden okuma durumu ve yanıtın gerçek alım zamanı |

**Karar 004 · Ads raporu açık komutla, kelime sorgusu kayıtlı oturumla çalışır**

**İş kuyruğu → Apple Ads** ve API kayıtlı raporları listeler, açar ve arşivden yeniden işler. Yeni rapor almak için `bash deploy/ads-sync.sh BR 2026-11` gibi bir komutu Ads erişimi yapılandırılmış ana makinede çalıştırın. Tarayıcıya veya HTTP API’sine erişim belirteci göndermeyin. Kelimeye özel sorgu da aynı kurala uyar: `pbpaste | bash deploy/ads-keywords.sh BR` komutu oturum çerezini yalnızca standart girdiden alır. Komut çerezi bayrakla, ortam değişkeniyle veya iş yüküyle almaz ve hiçbir yere kaydetmez.

23 Aralık 2026’da kullanıcının isteğiyle bir istisna eklendi: kelime sorgusunun oturum çerezi panelden girilip saklanabilir ve servis onu arka planda kullanır. Neden: çerezi her seferinde komutla vermek kelime puanlarının sürekli güncel kalmasını engelliyordu ve oturumun bittiği ancak komut hata verince anlaşılıyordu. Getiri: izlenen kelimeler kendiliğinden sorulur, oturumun durumu **Ayarlar → Genel** bölümünde görünür. Süresi dolan oturum için diğer ekranlardaki uyarı bu bölüme götürür. Maliyet: FindASO ilk kez bir erişim bilgisi saklar. Bu bilgi Apple Ads hesabının web oturumudur ve ele geçiren kişi hesapta işlem yapabilir.

Sınırlar şunlardır. Çerez `ads_session` tablosunda AES-256-GCM ile şifreli tek satırdır. Anahtar veritabanı parolasından türetilir. Parola 32 bayttan kısaysa saklama kapalı kalır, çünkü tahmin edilebilir bir paroladan türeyen anahtar döküm üzerinde denenebilir. Compose kurulumu 64 karakterlik rastgele parola üretir. Parola veritabanının dışındaki kimlik birimindedir, bu yüzden yalnızca veritabanı dökümünü ele geçiren çerezi açamaz. Birimi de ele geçiren açabilir. Parola değişirse kayıt açılamaz ve oturum yeniden girilir. `POST /ads/session` çerezi kabul eder, hiçbir yanıt, günlük, iş yükü veya arşiv kaydı onu içermez. Panel yalnızca yerel adresten erişilir, kimlik doğrulaması yoktur ve bu makinede çalışan her program oturumu değiştirebilir veya silebilir, okuyamaz. Çerez yalnızca kelime sorgusu adresine gönderilir. Resmî API’nin erişim belirteci için kural değişmedi: saklanmaz, panele veya HTTP API’sine verilmez.

Servis 20 saniyede bir kayıtlı oturumun zamanına bakar. Başarıdan veya boş kontrolden bir dakika sonra ilk uygun turda yerel listeyi yeniden tarar. Her turda en çok bir ülke için 100 kelime sorar. En uzun süredir sorgulanmayan ülkeden başlar. Ülke içinde önce doğrudan yanıtı olmayan kelimeler, ardından 7 günü dolanlar gelir. Apple kısmi yanıtta bir kelimeyi atlarsa aynı kelime 7 gün sonra yeniden uygun hale gelir. Yeni ve süresi dolan kelimeler önceliklidir. Bekleyen iş yoksa son başarılı web yanıtından 10 dakika sonra ilk zamanlayıcı turunda tek kelimeyle popülerlik yenilenir. Kayıtlı oturumda yapılan başarılı bir toplu sorgu da bu süreyi yeniden başlatır. Apple’ın yanıtındaki `Set-Cookie` değerleri saklanan çereze işlenir.

**Boşta popülerlik yenileme**

Önceki altı saatlik aralıkta kayıtlı web oturumunun uzun süre kullanılmaması 503 hatalarıyla birlikte gözlendi. On dakikalık yenileme mevcut işçiyi kullanır ve ayrıca bir servis gerektirmez. Kesintisiz boşta çalışmada günde en fazla 144 olağan yenileme yapılabilir. Yeniden denemeler bu hesaba dahil değildir. Oturumun geçerliliğini Apple belirler.

Her yenilemede tüm desteklenen ülkeler arasında son doğrudan popülerlik ölçümü en eski olan uygun ülke ve kelime çifti seçilir. Zaman eşitse önce en eski arama kaydı gelir. Aynı ülkenin farklı dilleri tek puanı paylaşır. Daha yeni bir kısmi yanıtta atlanan kelimeler normal bekleme süresini korur. Son 24 saatte tek başına yanıtlanan ülke ve kelime çiftleri atlanır. Uygun kelime kalmadığında istek gönderilmez. Önbellek yeni bir ölçüm sayılmaz. Başarılı bir yanıt, puan değişmese de yeni gözlem olarak arşivlenir.

**Oturum sağlığı ve boşta kalma testi (043)**

**Ayarlar → Genel → Apple Ads oturumu** bölümünde oturumun yaşı, son başarılı yanıt, ardışık hata sayısı ve son istekler görünür. İlk hatadan sonra yeni deneme planlanır. Aynı kayıtlı oturumda art arda iki HTML 503 yanıtı gelirse panel oturumu kontrol etmenizi önerir. Yeniden denemeler sürer. Puan döndüren bir yanıt uyarıyı kaldırır. Çerezlerinizi günlük veya destek mesajlarına eklemeyin.

**Testi başlat** olağan on dakikalık yenilemenin yerini alan tek seferlik bir ölçüm yapar. İş yokken son başarılı yanıttan 10, 15, 20, 30 ve 60 dakika sonra birer mevcut kelime sorgulanır. Her başarılı deneme yeni aralığın başlangıcıdır. Yeni işler önce çalışır ve süreyi yeniden başlatır. Önbellek yanıtı ölçüm sayılmaz. Hedef iki dakika veya daha fazla aşılırsa yeni başlangıç alınır. İlk başarısız ölçümde test biter ve normal deneme kuralları geçerlidir. **Testi durdur** yeni ölçümleri durdurur. Devam eden bir isteğin yanıtı arşivlenir. Test açıkken oturum değiştirilirse yeni kaydın ilk başarısından sonra 10 dakikadan başlanır.

Tabloda hedefin yanında gerçekleşen süre görünür. Bu ölçüm yalnızca FindASO'nun gözlemlediği aralığı gösterir. Aynı oturumu kullanan dış istemciler, geçici hizmet hataları ve Apple'ın döndürdüğü çerez güncellemeleri sonucu etkileyebilir. Tek bir 503 oturumun bittiğini kanıtlamaz.

043 geçişi var olan iş ve süreleri korur. Yeni otomatik Ads kayıtları oturumun kayıt zamanı ile ilişkilendirilir. El ile yapılan çağrılar, aylık raporlar ve eski kayıtlara oturum ataması yapılmaz. Ek alanlar ve iki kısmi indeks önceki sürümle uyumludur. Önceki sürüme dönmeden önce testi durdurun. Yeni River işi yoktur.

**042 geçişi** · Önceki tek zaman alanı yeni kelimeleri 6 saat bekletebiliyordu. `ads_session.probe_at` yalnızca oturum kontrolünü erteler. `next_at` iş taraması, geçici kilit ve hata bekleme süresini yönetir. Geçiş, etkin iş kilitlerini ve hata beklemelerini korur. Önceki sürümün boşta bekleme süresinin bitmesine en fazla 10 dakika kalmışsa bu süre etkin iş kilidinden ayırt edilemez. İlk kontrol bir defaya mahsus bu sürenin sonunda yapılır. Her yerel tarama tek sorguda tüm ülkeleri değerlendirir. Kısmi yanıtlar için ek bir indeks kullanılır. Otomatik taramada yalnızca son 7 gündeki kısmi yanıtların kelime listelerine bakılır. 041 sürümüne dönüşte sütun ve indeks yerinde kalabilir. Yeni River işi yoktur.

Oturum etkin kaldığı sürece hata sonrası yeni deneme 5 dakika sonrasına planlanır. Buna 400, 429, 5xx, ağ hataları, bozuk yanıtlar ve hiçbir kelimeyi yanıtlamayan sonuçlar da dahildir. Apple daha uzun bir bekleme bildirirse o süre korunur. Sıra diğer ülkelerle devam edebilir. 027 geçişi önceki sürümden kalan 6 saatlik hata beklemesini aynı kurala uyarlar. Geçiş şemayı ve arşivi değiştirmez.

401, 403, yönlendirme veya giriş sayfası oturumu `expired` yapar. Yeni oturum girilene kadar istek yapılmaz. Apple, `NO_USER_OWNED_APPS_FOUND_CODE` kodlu 403 ile uygulamayı reddettiğinde oturum `active` kalır, `last_error` alanına `no_owned_app` yazılır ve 5 dakika sonra yeniden denenir. Oturumun ömrünü Apple belirler. Panelden oturumu silmek arka plan isteklerini durdurur.

Apple, Venezuela ve Yemen için mağaza kodunu tekrar tekrar reddetti. Otomatik popülerlik sorguları ve oturum kontrolleri yalnızca bu iki ülkeyi (`VE`, `YE`) atlar. Manuel kelime sorguları, aylık raporlar, App Store aramaları ve sıralama takibi açık kalır. Reklam hedefleri, App Store yerelleştirmeleri ve kelime sorgularının kapsamı farklı olabilir.

Apple Ads için ayrı kota kullanılır. Aynı reklam hesabının aynı rapor sayfası 24 saat yerelden okunur. Betik rapor önbelleğini kontrol etmeden önce `asc` ile erişim belirteci ister. Tümüyle çevrimdışı okuma için `ads results` kullanın. Başarısız yanıtlar başarı olarak yeniden kullanılmaz. Bir Ads çağrısı sürerken ikinci ağ isteği engellenir. Kota sıfırsa sıfırlanma süresi, 429 veya sunucu bekleme talebi varsa ilgili bekleme uygulanır. Kullanılabilir süre yoksa 429 için bir dakika beklenir. Süreler 24 saatle sınırlıdır. Rapor almak kendi başına Search işi oluşturmaz. Ayrı keşif takvimi yerel raporları okuyabilir. Reklam değişikliği kapalıdır. Arka planda yalnızca kayıtlı oturumla kelime sorgusu yapılır, rapor istenmez.

`ads-sync.sh` açık komutla seçilmiş ülke ve ayın filtresiz raporunu 5.000 satırlık isteklerle alır. Her adımda gerçekten dönen satır sayısı kadar ilerler. Toplam yoksa ilk boş sayfaya kadar çalışır. 100 sayfa, hata veya kota engelinde durur. Yeniden başlatıldığında güncel önbelleği kullanır. Panel ayın ilk dört UTC gününde iki ay önceki raporu önerir.

Panel ve API'de `popularity_status` ölçülen puanı (`measured`), puansız satırı (`unscored`), eksiksiz bir ülke raporunda bulunmayan ve kelime sorgusu da olmayan ifadeyi (`not_listed`) ve veri eksikliğini (`unknown`) ayırır. Aylık raporda yer almayan ifadeye yerel bir taban puanı verilmez. Böyle bir kelime için puan yalnızca Karar 005’teki kelime sorgusuyla gelir. Geçmişte `score` ilk kararı, `popularity_score` en son bulunan Apple puanını korur. Önizleme kendi `score` alanını kullanır.

**Karar 005 · Popülerlik yalnızca Apple Ads’ten gelir: aylık rapor ve kelimeye özel sorgu**

Ülke puanının iki kaynağı vardır ve ikisi de Apple’ın kendi 1–100 ölçeğidir.

1. **Aylık rapor.** Resmî Apple Ads Platform API’sindeki Search Term Popularity raporunun `searchPopularity1to100` alanı. Her kategoride yaklaşık ilk 500 kelimeyi içerir. 22 Aralık 2026 ölçümünde Brezilya raporundaki en düşük puan 37 idi. Daha az aranan kelimeler raporda hiç yer almaz.
2. **Kelimeye özel sorgu.** `ads keywords` komutu, Apple Ads web konsolunun anahtar kelime tablosunda kullandığı `app-ads.apple.com/cm/api/v2/keywords/popularities` adresine seçilen kelimeleri sorar. Astro ve benzeri araçların uzun kuyruk kelimelerde gösterdiği puan bu türdendir. Yanıt, raporda olmayan kelimeler için de ülkeye özel puan verir. 5 değeri Apple’ın ölçüm tabanıdır ve “ölçülemeyecek kadar az” anlamına gelir.

Neden: izlenen 236 kelimenin 156’sı eksiksiz ülke raporunda yoktu ve puansız kalıyordu. Resmî API’de rastgele bir kelimenin ülke puanını veren başka bir uç yoktur. `suggestions/keywords` ülke filtresini `terms` ile birlikte yok sayar, `suggestions/phrases` ülke almaz.

Maliyet: ikinci kaynak Apple’ın belgelemediği bir adrestir. Apple onu haber vermeden değiştirebilir veya kapatabilir, kullanım koşulları açısından sorumluluk hesabın sahibindedir. Resmî erişim belirteciyle çalışmaz. Kullanıcının kendi `app-ads.apple.com` oturumunun `Cookie` başlığını ve o Ads hesabına bağlı bir uygulamanın App Store kimliğini ister. Oturum kısa sürede sona erer. Bu yüzden yalnızca açık komutla veya Karar 004’teki kayıtlı oturumla çalışır ve aylık raporun yerine geçmez.

Okuma kuralı: aynı ülke ve kelime için en yeni gözlem gösterilir. Rapor kendi ayına, kelime sorgusu alındığı UTC ayına sayılır. Aynı ayda puanlı değer puansız olana, rapor da kelime sorgusuna önceliklidir. `popularity_source` kaynağı (`report` veya `keyword`), `popularity_observed_at` kelime sorgusunun alındığı anı gösterir. `not_listed` ve kapsam ayı yalnızca eksiksiz aylık rapordan türetilir. Keşif puanlaması ve önizleme yalnızca aylık raporu kullanır. Bir kelimenin raporda veya yanıtta yer almaması arama sayısının sıfır olduğu anlamına gelmez. Öneri puanları, kategori puanları ve haricî aktarımlar ülke puanının yerine geçmez. 017 geçişiyle saklanan eski CSV kayıtları arşivde korunur ve okunmaz. `astro_*` yanıt alanları yoktur.

`internal/ads` iki isteği ve depolamayı yönetir. `internal/apple` her çağrıda tek POST yapar, yönlendirmeyi izlemez ve yeniden denemez. `ads_runs` sorguyu, kota bilgisini ve durumu saklar. Kelime sorgusunun `query` alanında `terms` listesi bulunur, raporda bulunmaz. Kimlik bilgileri taşıyan başlıklar kaydedilmez. Yanıtta belirteç veya 24 karakter ve daha uzun bir çerez değeri geri yansırsa gövde saklanmaz ve istek hata olarak işaretlenir. Diğer yanıtlarda 16 MiB güvenlik sınırına kadar ham gövde ortak arşive yazılır. Başarılı yanıt ve ayrıştırma işi (`ads_parse` veya `ads_keywords_parse`) aynı işlemde kaydedilir. Komut kesilirse River ayrıştırmayı tamamlar. Rapor satırları `ads_popularity`, kelime yanıtları `ads_keyword_popularity` içinde kaynak çalıştırma kimliğiyle korunur. Aynı değerle gelen yeni gözlem ayrı satırdır ve sonraki gözlemler geçmişin üzerine yazmaz.

Kelime sorgusu bir istekte tek ülke ve en çok 100 kelime gönderir. `--watched` o ülkede izlenen ve son 7 günde sorulmamış kelimeleri en çok 5 istekte sorar, istekler arasında 2 saniye bekler, bitmeyen veya hiçbir kelimeye yanıt vermeyen ilk istekte durur. En az bir kelimeye yanıt geldiyse gruptaki diğer kelimeler de sorulmuş sayılır ve aynı istek 24 saat yerelden okunur. Apple hiçbir kelimeyi yanıtlamazsa boş sonuç arşivlenir ve aynı grup yeniden sorgulanabilir. 401, 403 ve oturum açma yönlendirmesi “oturum reddedildi” olarak bildirilir. Bekleme süreleri rapor API’sinden ayrı tutulur. iTunes Search bütçesi kullanılmaz.

Şema 018 yalnızca `ads_keyword_popularity` tablosunu ekler ve mevcut tabloları değiştirmez. Önceki sürüm bu tabloyu okumaz, `ads_keywords_parse` kuyruğunu da çalıştırmaz. Bekleyen kelime işleri yeni sürüme dönene kadar kuyrukta kalır. Önceki sürümde kelime sorgusu kayıtlarını `ads replay` ile yeniden işlemeyin, onları rapor sanar ve geçersiz işaretler. Yeni sürümde aynı komut kaydı arşivden düzeltir. Eski sürüme dönmeden önce `ads_parse` kuyruğunu boşaltın. Şemayı geri sarmayın.

### Yerel işletim ve test

```sh
docker compose ps -a
docker compose logs --tail 50 app
docker compose exec -T db sh /opt/findaso/backup.sh
docker compose stop
docker compose start
```

Veri ve bağlantı parolaları Docker birimlerindedir. `down -v` veri ve parolaları siler. Yedek komutu, yerel `backups/` altına PostgreSQL özel biçiminde bir kopya çıkarır. Yerel kopya şifreli veya uzak değildir. Düzenli dış yedek ve WAL arşivi bu geliştirme kurulumunda etkin değildir.

Yedek betiği, dökümle aynı anlık görüntüdeki tüm `public` tablolarının adlarını ve satır sayılarını alır. Geçici PostgreSQL kümesi yalnızca özel bir yerel soket üzerinde çalışır. Tam geri yükleme, tablo sayımları, uygulama rolünün arşiv izinleri ve her HTTP yanıtının gzip ile SHA-256 doğrulaması tamamlanınca küme kapatılır ve dosya yayımlanır. Hata durumunda önceki yedekler korunur. Aynı konteynerde tek yedekleme çalışabilir. Başlangıçta `/backups` üzerinde veritabanı boyutu artı 1 GiB boş alan aranır. `/tmp` üzerinde dökümden önce ve sonra veritabanı boyutunun %150’si artı 256 MiB ve 1 GiB boş alan aranır. Bunlar WAL, indeks ve geçici alan için tahmini paylardır. Büyük arşivlerde süre ve geçici disk kullanımı artar. Yedek mekanizmasının bağımsız testi `sh deploy/test-backup.sh` ile çalışır.

**Ayarlar → Sistem** · HTTP servisi, River işçileri, son başarılı zamanlama ve disk raporunun yaşı ayrı gösterilir. Compose sağlık kontrolü River ve ilk başarılı zamanlamayı bekler. Zamanlayıcının son başarı zamanı bir dakikayı aşarsa işçiler hazır sayılmaz. Disk koruması sırasında yerel arşivleme çalışan bir servisi gereksiz yere sağlıksız göstermemek için disk uyarısı ayrı tutulur.

Sistem sekmesi ve `status` komutu kaynakların derleme kimliğini, kurulu şema sürümünü ve son başarılı geri yükleme doğrulamasını gösterir. Yedek betiği yalnızca doğrulanmış dökümü yayımladıktan sonra son başarılı zamanı günceller. Bilgi eksikse veya bozuksa önceki yedeklerin durumunu buradan çıkarmayın. Yerel doğrulama, ayrı bir makinede harici yedek veya sürekli WAL arşivlemesi sağlamaz.

**037–039 geçişleri** · 037 uygulama gözleminin doğru uygulama sürümüne bağlı olmasını denetler. Uygulamayı içermeyen geçerli Lookup yanıtları korunur. 038 bekleme yaşlarını izler ve yeni ürün sayfası işlerinin zaman aralığına göre sayılmasını destekler. 039 keşif planına son ilerleme nedenini ve AI bildirimini ekler. Geçmişten çıkarılamayan nedenler boş kalır.

**034–036 geçişleri** · 034, ülke ve dil başına kaynak, arama ve tekil aday değişikliklerini sayar. Genel keşfin bekleyen kelime sayısı ile en eski zamanı aynı anlık görüntüden alınır. Değişmeyen sonuç süreç belleğinde tutulur. Kaynak eksikse iki değer de bilinmiyor kabul edilir. Zorunlu yeniden tarama dışında, yeni belgesi olmayan tur eski belgeleri belleğe yüklemez. 035 geçmişte hiç denenmeden kapanmış alt başlık görevlerini ve yayımlanmamış metinsiz girdileri yeniden incelemeye alır. 036 tek uygulama keşfinde Lookup sonucunu ayrıca saklar. Geçmiş planlarda bilinmeyen durum boş kalır. 033 bağlantı zamanını ayrıca kaydetmediği için 036, eski başarısız Lookup’a bağlı planları yalnızca hata ve bekleme başlangıcı plan zamanından beş saniyeden daha eskiyse yeniden erteler. Belirsiz beş saniyelik aralıkta eski bir hata için kendiliğinden tekrar başlatılmaz. Yeni River işi eklenmez. 033 imajına dönüşte iş alımını durdurun, sürüm uyumunu kontrol edin ve eklenen sütun, sayaç ve tetikleyicileri yerinde bırakın. Eski sürüm yeni durum alanını güncellemez.

**033 geçişi** · Toplu aramadaki her gönderim için `search_receipts` tablosunda küçük bir onay kaydı tutulur. Onay ve arama işi aynı işlemde kesinleşir. Yeni bir River iş türü yoktur. Eski istemciler aynı şekilde çalışır. 032 sürümüne geri dönülürse tablo yerinde bırakılmalı. Eski sürüm gönderim kimliklerini işlemez. Geri dönüşte açık paneli yenileyin ve yanıtsız kalan gönderimleri tekrar etmeden önce mevcut kayıtları kontrol edin.

**Güvenli kapanış** · SIGTERM yeni River işi alımını durdurur. Kilit bekleyen ve henüz izin almayan çağrılar ertelenir. İzinli yanıtların arşivlenmesi sürer. River için 65 saniye, kayıt denemeleri ve kapanış dahil Compose için 100 saniye ayrılmıştır. Silinen veya değiştirilen bir Ads oturumu yeni izin alamaz. Önceden izin almış çağrı arşivlenir ve daha yeni oturumun ayarlarını değiştiremez.

Aşağıdaki kontroller ayrı, geçici PostgreSQL üzerinde çalışır. Canlı Apple çağrısı yapılmaz. Şema, gerçek River iş akışı, test HTTP sunucusu, tekrar teslimi, gövde bütünlüğü, hatalar ve yarış durumları kapsanır.

```sh
docker compose -f compose.test.yaml run --rm test
docker compose -f compose.test.yaml down
```

Panelin tarayıcı testi için Node.js 24 ve Docker gerekir. Test geçici PostgreSQL ile çalışır, 8098 numaralı portu sadece yerelde açar ve gerçek Apple isteği göndermez.

```sh
npm --prefix web ci
(cd web && npx playwright install chromium)
sh deploy/test-panel.sh
docker compose -f compose.test.yaml down
```

Her sürümün incelemesinden önce Go, panel, yedek ve veritabanı performans denetimlerini tek komutla çalıştırın. `039` yerine sürüm etiketini yazın. Bu komut yerel yayın yapmaz.

```sh
sh deploy/test-release.sh 039
```

Son adım sabit bir veri kümesinde gerçek sorgu planlarını, blok okumalarını, tur satırı kilidinin tutulduğu süreyi, veritabanı büyümesini ve WAL üretimini ölçer. `reports/benchmarks` dizininde JSON planı ile bir önceki başarılı rapordan farkları gösteren Markdown tablosu oluşur. İlk ölçüm karşılaştırma tabanıdır. Yalnızca ölçüm için `sh deploy/benchmark.sh 039` kullanabilirsiniz. Küme WAL sayacının ve sürelerin karşılaştırılabilmesi için aynı anda başka test çalıştırmayın. Kilit süresi, satır kilidinin alındığı anın istemciye bildirilmesinden işlemin tamamlanmasına kadardır.

**Karar 001 · Kabul edildi · 22 Aralık 2026**  
**Tek sunucuda, özelliklere göre paketlenmiş bir Go modüler monoliti.** Tek Go modülü, tek çalıştırılabilir dosya, tek yerel PostgreSQL veritabanı. Bu belge mimariyi, [AGENTS.md](AGENTS.tr.md) geliştirme ve yayın sürecini tanımlar.

## Neden bu mimari?

Mac’te aynı modüler Go uygulamasını AppKit ve WebKit ile çalıştırıyoruz. `deploy/macos` arayüzü ve API’yi aynı kaynaktan derler. Böylece ekran veya iş kuralı değişikliklerini ikinci kez yazmak gerekmez. PostgreSQL’i paketlemek dağıtım boyutunu artırır ve her güvenlik güncellemesinde yeni paket gerektirir. Karşılığında River, ICU, arşiv, şema geçişleri ve SQL davranışını iki hedefte aynı tutarız. Mac penceresi, Anahtar Zinciri, girişte başlatma, süreç yönetimi ve yedek doğrulaması yerel uyarlamalardır. Docker sürümü aynı komutları ve HTTP sınırlarını kullanmaya devam eder.

En sık yapacağımız değişiklik yeni bir veri alanı, yeni bir sorgu veya yeni bir analiz eklemek olacak. Bir özellik değişince iş kuralını, SQL sorgusunu ve testini aynı pakette bulabilmek önemli. Tek kullanıcının işlettiği sistemde yeni bir özelliği ayrı ağ servisi olarak dağıtmanın bugün karşılığı yok.

| Değerlendirilen seçenek | FindASO açısından sonuç |
|---|---|
| **Özelliklere ayrılmış modüler monolit** | Bir sürüm dağıtılır. Arama ve katalog ayrı sorumluluklara sahiptir. Ham yanıt ile sonraki görev birlikte kaydedilebilir. Seçilen yapı. |
| Teknik katmanlara ayrılmış monolit | Dağıtım basit kalır. Ancak tek bir sıralama kuralı değişikliği ortak model, servis ve veri erişim paketlerine dağılabilir. |
| Her modülde tam Clean Architecture veya Hexagonal Architecture | Çok sayıda değiştirilebilir altyapı olduğunda yararlı. Bugün tek veritabanı ve tek ana sağlayıcı için her işlemde eşleşen arayüzler ve veri kopyaları ek yük getirir. |
| Mikroservisler ve ayrı mesaj sunucusu | Bağımsız sürüm ve kaynak ayırma sağlar. Tek sunucuda süreçler arası hatalar, dağıtık tutarlılık ve sürüm eşleştirme maliyetleri doğurur. |

### Dayanaklar

- [Miniflux’un çalışma modeli](https://miniflux.app/features.html) periyodik dış veri toplama, arka plan işleri, arama ve API’yi bir arada yürütüyor. [Kurulum belgesinde](https://miniflux.app/docs/installation.html) tek program ve PostgreSQL kullanıyor. FindASO için en yakın operasyonel örnek bu.
- [Grafana’nın Go paket rehberi](https://github.com/grafana/grafana/blob/main/contribute/backend/package-hierarchy.md) paketleri özelliğe göre düzenliyor ve her alanın tek sorumlusu olmasını öneriyor. Buradan paket sınırlarını alıyoruz.
- [Go’nun sunucu uygulamaları rehberi](https://go.dev/doc/modules/layout#server-project) giriş noktalarını cmd, iç mantığı internal altında topluyor. [Go kod inceleme rehberi](https://go.dev/wiki/CodeReviewComments#interfaces) somut ihtiyaç ortaya çıktığında küçük arayüzleri tüketici tarafında tanımlamayı öneriyor.
- [Martin Fowler’ın Monolith First değerlendirmesi](https://martinfowler.com/bliki/MonolithFirst.html) iş sınırları anlaşılana kadar dağıtım karmaşıklığını düşük tutma kararını destekliyor.

Bu örnekler mimari tercihe dayanak sağlar. FindASO’nun gerçek kapasitesi ilk çalışan sürümde ölçülecek.

### Anahtar kelimelerin küçük harfe geçirilmesi

Şema 015 takipleri, bekleyen keşif adaylarını, Ads filtrelerini ve rapor kelimelerini aynı işlemde dönüştürür. Aynı ülke ve dilde birleşen kayıtların kimlikleri korunur. Ana kayıtta etkin takvim önceliklidir. Ana kaydın geçmişi eski kimliklerle yapılan ölçümleri de içerir. Dönüşümden sonra 1.024 baytı aşan eski bir takip varsa geçiş kesilir ve önceki değerler korunur.

Geri dönüş için 015’in kelime dönüşümünü ve Ads arşiv doğrulamasını içeren bir derleme kullanın. 014 ikilisi karma yazımlı ham Ads yanıtlarını yeni satırlarla karşılaştırırken hata verebilir. 014 ile yazma, Ads alımı veya yeniden işleme başlatmayın. Eski bir ikiliyle kayıt yazıldıysa 015 tek seferlik olduğundan bu satırlar için yeni bir düzeltme geçişi gerekir. Ham yanıtları veya sıralamaları silmeyin.

## Tek makinede çalışma düzeni

| Bileşen | Seçim |
|---|---|
| Sunucu | Uygulama ve PostgreSQL aynı makinede Docker Compose ile çalışır. Üretim hedefi tek Linux VPS’tir. |
| Sürekli çalışan program | Go ile derlenen `findaso`. HTTP sunucusu, zamanlayıcı ve River işçileri aynı süreçte. |
| Yönetim | [Yerel panel](http://127.0.0.1:8080), [HTTP API](API.tr.md) ve [komut satırı](KOMUTLAR.md). |
| Kuyruk | River açık kaynak sürümü. İşlerin durumu aynı PostgreSQL’de. |
| Veri erişimi | [pgx](https://pkg.go.dev/github.com/jackc/pgx/v5), parametreli SQL ve açık veritabanı işlemleri. |
| İşletim | Docker Compose ile başlatma, sağlık kontrolleri ve otomatik yeniden başlatma. Go slog ile yapılandırılmış günlükler. |
| Yedek | Şifreli PostgreSQL yedeği ve işlem günlükleri için makine dışında tek yedek hedefi. İkinci çalışan sunucu gerektirmez. |

**Zamanlayıcı → River → Apple → ham yanıt ve işleme görevi → sıralama ve alan geçmişi**

Program ayrı, yetkileri sınırlı bir Linux kullanıcısıyla çalışır. PostgreSQL’e özel Compose ağı üzerinden erişilir. Uygulama rolü yeni arşiv verisi ekleyebilir, onaylanmış ham gövdeleri değiştiremez veya silemez. Şema geçişleri için ayrı yetki kullanılır.

**Karar 002.** Yerel işletimde tek komutla kurulum için [Docker Compose](https://docs.docker.com/compose/how-tos/production/) seçildi. Bilgisayara Go, PostgreSQL veya Node.js kurmak gerekmez. Redis, ayrı mesaj sunucusu, dağıtık toplayıcı, proxy havuzu, ikinci veritabanı ve analiz kümesi ilk sürümde yok.

**Karar 007 · Paneli ve API’yi Go sunar**

Takipleri ve geçmişi tarayıcıdan yönetmek için mevcut `app` servisine HTTP desteği eklendi. API ve komut satırı aynı paket işlevlerini çağırır. Böylece yeni bir servis işletmeden aynı kota, önbellek ve iş kuralları korunur. Bunun maliyeti, imaj derlemesine eklenen Node.js bağımlılıkları ve panel değiştiğinde imajı yeniden derleme gereğidir.

Vite, React ve TypeScript ile yazılan paneli shadcn/ui bileşenleri ve Tailwind CSS ile derler. Node.js yalnızca derleme aşamasında kullanılır. Go, imajdaki `/panel` dizininden statik dosyaları `/` adresinde, API’yi aynı adreste `/api/v1` altında sunar. Compose, konteynerde `FINDASO_HTTP_ADDR=:8080` ayarını yapar. Bu ayar olmadan `findaso run` HTTP sunucusunu başlatmaz.

## Kodun yerleşimi

Her paket kendi iş kurallarına ve yazma işlemlerine sahip olur.

| Konum | Sorumluluk | Değişiklik örneği |
|---|---|---|
| `cmd/findaso` | Ayarları okur, bağlantıları, HTTP sunucusunu ve işçileri kurar, yerel komutları yönlendirir, kapanışı yönetir. | Takip durumunu gösteren komut |
| `internal/httpapi` | Yerel erişimi ve istek alanlarını doğrular, ilgili paket işlevlerini çağırır, panel dosyalarını ve API yanıtlarını sunar. | Bir ölçümü kimliğiyle açma |
| `web` | Panelin ekranları ve aynı sunucudaki API’ye yapılan istekler. | Arama sonuçları grafiği |
| `internal/apple` | Search ve Lookup adresleri, parametreleri, ortak istek bütçesi, zaman aşımı ve Apple yanıt biçimi. HTTP taşıması ile ayrıştırma ayrı işlevlerdir. | Yeni Apple alanı veya 429 davranışı |
| `internal/archive` | Ölçüm ve deneme kimlikleri, ham yanıt, zamanlar, bütünlük bilgisi ve kayıtlı gövdeyi geri okuma. | Geçersiz gelen JSON’u birebir geri okuma |
| `internal/search` | Takipler, arama takvimi, sıralamalar, sonuç kapsamı ve izlenen uygulamaların kelimelerle eşleştirilmesi. | Uygulamanın son sırasını bulma |
| `internal/jobs` | Search ve Lookup ölçümlerini tek listede sunar ve iptal sırasında River işini doğrular. | Çalışan işin kesilmesini engelleme |
| `internal/catalog` | İzlenen uygulamalar listesi, uygulama kimliği, Lookup takvimi, ülke ve kaynak bazında gözlem, güncel değerler ve alan değişimleri. | Fiyatın eski değerine dönüşünü kaydetme |
| `migrations` | Uygulamanın sıralı, sürümlenmiş SQL şema değişiklikleri. River’ın şeması kendi [resmî geçişleriyle](https://riverqueue.com/docs/migrations) yönetilir. | Sıralama geçmişi için yeni indeks |

**Bağımlılık yönü.** Giriş noktası özellikleri çağırır. Arama paketi, sonuçtaki uygulamayı katalog paketinin sunduğu işlemle kaydeder. Katalog aramaya bağımlı olmaz. İki özellik Apple ve arşiv paketlerini kullanabilir. Bu ortak paketler özellik paketlerini içe aktarmaz. Birden fazla paketin yazdığı işlemi başlatan özellik, aynı PostgreSQL işlemini ilgili paketlere geçirir.

İş kuralları River işçisinin veya komut satırının içine yazılmaz. MCP üzerinden fiyat geçmişi istendiğinde yerel komutla aynı katalog işlevi çağrılır. Ağ veya UI katmanına SQL taşınmaz. İlk sürümde varsayımsal sağlayıcılar için genel bir altyapı kurulmaz.

## Kalıcı veri için en küçük güvenilir akış

Tek veritabanında iki kayıt türü yeterli. **Ham kayıt**, Apple’ın döndürdüğü gövdenin kayıpsız sıkıştırılmış özgün baytlarını ve istek bilgisini tutar. **Sorgulanabilir kayıtlar**, takipleri, sıralamaları, uygulama gözlemlerini ve alan değişimlerini tutar. River’ın iş kayıtları geçicidir. Ayrı ham dosya deposu, olay sistemi veya veri ambarı kurulmaz.

1. **Planla.** Sonraki çalışma zamanı PostgreSQL’de kalır. Go zamanlayıcısı açılışta ve 15 saniyede bir zamanı gelen hedefleri bulur. Bir hedef için devam eden ölçüm varsa bu ölçüm paylaşılır. Yeni ölçüm, sıradaki zaman ve River işi birlikte kaydedilir.
2. **Al.** Her gerçek istek için önce deneme kaydı açılır. Ağ beklenirken veritabanı işlemi açık tutulmaz. Başarılı, boş, bozuk ve hata içeren yanıtlar ayrıştırmadan önce saklanır. Zaman aşımında gövde yoksa deneme ve hata korunur.
3. **Kaydet.** İsteği başlatan özellik paketi aynı PostgreSQL işlemi içinde arşive yanıtı yazar ve [River ile sonraki görevi ekler](https://riverqueue.com/docs/transactional-enqueueing). Tekrar çalışan iş önce mevcut kaydı kontrol eder. Aynı ham yanıtı yeniden işlemek Apple’a yeni çağrı göndermez.
4. **İşle.** Başarılı Search yanıtının sırası korunur. Uygulama gözlemleri katalog üzerinden yazılır. Aynı mağaza ve dil bağlamındaki bekleyen detay işleri birleşir. Sonuçlar ve gerekli devam işleri birlikte kesinleşir. [River işi tekrar çalıştırabilir](https://riverqueue.com/docs/reliable-workers). Benzersiz anahtarlar aynı sıralamanın veya değişikliğin ikinci kez oluşmasını önler.
5. **Oku.** Zaman, kaynak ve ölçüm kapsamı sonuçla birlikte sunulur. Özgün yanıt ham kayıtta kalır. Güncel alanlar ve değişimler indeksli tablolarda aranabilir. Yeni bir ayrıştırıcı sürümü geçmişi tekrar işlerken canlı işleri tetiklemez.

### Ürünün değişmezleri

- Keşif, tek uygulama için aday seçer. Aynı kelime ve mağaza bağlamının geçerli arama yanıtı tekrar kullanılabilir. Eşleşmeyen uygulama için gerçekten dönen sonuç sayısı kullanılır. Örneğin 200 sonuç istendiğinde 32 geçerli sonuç döndüyse “32 sonuçta görülmedi” kaydedilir. Boş yanıt, başarısız ölçüm ve hiç sorgulanmamış kelime ayrı durumlardır.
- Search ve Lookup ayrı kaynak serileridir. Ülke ve etkin dil karışmaz. Eksik alan, açık null, boş metin ve sıfır farklıdır. Değer aynıysa gözlem korunur. A → B → A iki değişimdir. Geç işlenen yanıt güncel değeri geriye götürmez.
- [Apple Search API](https://performance-partners.apple.com/search-api) yaklaşık 20 çağrı/dakika bildiriyor. FindASO yeniden denemeler dahil ortak 20 çağrı/dakika sınırını uygular. 429 durumunda ortak bekleme uygulanır. Ülke, istenen dil ve gönderilen dil ayrı saklanır. API sırası cihazdaki organik sıra olarak sunulmaz.
- Ham yanıt ve geçmiş için otomatik silme yok. Kaynağın kullanım ve saklama koşulları gözetilir. Gizli bilgiler arşive veya günlüklere yazılmaz. Disk kritik seviyeye geldiğinde yeni istekler durur.

## Tek sunucunun sınırı

Tek sunucu kaybedilirse son başarılı dış yedek ve arşivlenmiş işlem günlüğünden sonraki kayıtlar kaybolabilir. Apple yanıtı ile ilk kalıcı yazım arasındaki kesinti de belirsiz deneme bırakabilir. Bu tasarım sıfır kayıp garantisi vermez.

Üretim için [pgBackRest](https://pgbackrest.org/user-guide.html) ile haftalık tam yedek, günlük fark yedeği ve [sürekli WAL arşivi](https://www.postgresql.org/docs/current/continuous-archiving.html) önerilir. Yedek hedefi ayrı depolama alanıdır. Uygulama yalnızca yerel PostgreSQL’den okur. Aylık geri yükleme denemesinde ham kayıt bütünlüğü ve örnek sıralamalar doğrulanır.

Durum komutu son başarılı aramayı, en yaşlı bekleyen işi, 429 sayısını, işlenmemiş yanıtları ve PostgreSQL birimindeki boş alanı gösterir. Compose kurulumunda disk raporu bir dakikadan eskiyse veya boş alan 1 GiB altındaysa yeni Apple istekleri ertelenir. Rapor dosyası eksik veya bozuksa da aynı koruma uygulanır. Genel keşif yeni geçmiş aktarımını, yerel aday üretimini ve kuyruk hazırlığını bekletir. `loop step` ve `loop sync` hata bildirir. Durumu okuma, keşfi kapatma ve alınan yanıtların arşivlenmesi sürer. Disk raporu düzelince açık keşif otomatik olarak son kayıtlı konumdan devam eder. İlk hafta gerçek günlük büyüme ölçülmelidir. Önceki yüksek hacim örneği günde yaklaşık 2,9 GB öngörüyor. Küçük bir diskte tarama sıklığı ve kapasite buna göre planlanmalı.

## Teslim süreci

Belgelerin birincil dili İngilizcedir. Her rehberin başındaki bağlantıdan dil değiştirebilirsiniz. Rehberi düzenlerken Türkçe ve İngilizce metinleri, örnekleri ve bağlantıları birlikte güncelleyin.

Her teslimat **Kod → Test → Review → Deploy** sırasını izler.

Önceki [veri modeli](SISTEM-TASARIMI.md), [kapasite tahminleri](HETZNER-KAPASITE.md) ve [uzun vadeli keşif planı](FINDASO-MIMARI-V2.md) başvuru içindir. Çok sunuculu öneriler ilk sürümün gereksinimi değildir.

## Kelime zorluğu v2

**Kelime aramaları**, takip, uygulama sıralamaları ve **Keşif → Geçmiş** ekranlarında tek bir **Zorluk** puanı gösterilir. Sütun başlığına tıklayarak puanları sıralayın. Popülerliği ve uygulamanıza uygunluğu benzer kelimeler arasında düşük puan, ilk onda daha az rekabete işaret eder. İlk onda on farklı uygulama, okunabilir başlıklar ve değerlendirme sayıları yoksa panelde “—” görünür. Sıfır değerlendirme geçerli bir gözlemdir.

Puanlar FindASO tahminidir. [Apple aramayı etkileyen sinyalleri](https://developer.apple.com/app-store/search/) açıklıyor. Aşağıdaki ağırlıklar yerel varsayımlardır. Arama API’sinin ülke ve dilde döndürdüğü sonuçları karşılaştırırız. Mağaza cihaz ekranı farklı olabilir.

* M için tam başlık 100, başlık başlangıcı 95, devamı 85, alt başlık başlangıcı 75, devamı 65, dağınık tam kapsama 50, diğer eşleşmeler 35 × farklı sözcüklerin eşleşme oranıdır. En güçlü değer seçilir. Görünür tam ad marka ihtimalini işaretler. Gizli kelime listeleri, rakiplerin indirmeleri, etkileşim ve çökmeler hakkında varsayım yapılmaz. Yaş ve sürüm tarihi bilgi amaçlıdır.
* n değerlendirme sayısı, s yıldız ortalamasıdır. A = min(100, 20 log₁₀(1+n)), w = 0,10 n/(n+50), G = A + w × (25(s−1) − A). Geçersiz veya eksik yıldızda w sıfırdır. Rakip puanı C = 0,55 M + 0,30 G + 0,15 M G/100.
* Zorluk, ilk 10 uygulamanın gözlenen C değerlerinin aritmetik ortalamasıdır. Yalnızca sonuç yuvarlanır. Her rakip eşit ağırlık taşır. Doğrulanmamış alt başlığa eşleşme puanı eklenmez. Daha sonra doğrulanan metin puanı artırabilir. Popülerlik hesaba katılmaz. Bu puan bir başarı olasılığı değildir.
* 025 geçişi, saklanan rakip puanlarından her sürüm için `difficulty_score` üretir. PostgreSQL bu alanı kayıt sırasında hesaplar. Panel yenilenirken JSON tekrar ayrıştırılmaz. Ek maliyet geçişte puan tablosunun bir kez yeniden yazılması ve sürüm başına bir `smallint` saklanmasıdır. Önceki sınırlar ve kanıtlar arşivde kalır. Yeni bir dış istek gerekmez.
* Eşleşme için ayrı bir kopyada NFKC, yerel küçük harf ve sözcük sınırları kullanılır. CJK yazısında iki veya daha uzun kesintisiz ifadeler de aranır. Aksanlar, i/ı, Arapça hareke ve uzatma, Japonca kana ve 5–40 karakterde tek düzenleme yalnızca aday üretir. Aynı ülke ve dilde son 90 gün içinde, en fazla bir saat arayla yapılan son üç ayrı UTC gününün her birinde ilk onda 8 ve ilk üçte 2 ortak uygulama gerekir. Kanıtlanan aday eşleşmesine %80 ağırlık verilir. Özgün arama ve Ads anahtarları korunur.

### Alt başlık ve arşiv

**Alt başlıkları tamamla** son 24 saatin aramasında, yalnızca puanı etkileyebilen ilk on uygulama için herkese açık ürün sayfasını ister. Apple’ın HTML düzeni değişebilir. İstek Apple’ın kayıtlı ürün bağlantısıyla sınırlıdır. Alan adı, mağaza, kimlik, sayfa dili, ana başlık ve komşu alt başlık denetlenir. Yönlendirme, dil farkı, hatalı sayfa veya eksik öğe bilinmeyen sonuç verir. Uygulama, ülke, dil, başlık ve sürüm aynıysa işler ve 24 saatlik önbellek paylaşılır. Her yeni gözlem zamanı ve ham gövdesiyle saklanır. Ürün sayfasının zamanı sıralama zamanından farklı olabilir.

024 geçişi eski ölçümleri yerel hesaplama listesine alır. Arama sonuçları ve bu işaret birlikte kaydedilir. Tek yerel döngü bu listeyi tüketir, işaret silme ve yeni puan sürümünü yazma aynı işlemdedir. Bu sayede hesaplama hatası arama arşivini engellemez. Başarısız kayıt beş dakika sonra tekrar denenir. Ek maliyet ilk on bir kaydın okunması ve formül girdilerinin saklanmasıdır. Arşiv taraması dış istek yapmaz. Ürün sayfalarında River'ın mevcut fetch ve parse kuyrukları, ortak 20 istek/dakika bütçesi ve 429 beklemesi kullanılır. Bir sayfa sonradan istenirse ilgili aramanın ilk puanı korunur. Geri dönüş öncesi product_subtitle işleri bitirilmeli veya ilgili kuyruklar duraklatılmalıdır.

### Geçmişle doğrulama

[Salt okunur karşılaştırma](internal/search/testdata/difficulty-validation.sql) Brezilya’da 50 kelimeye kadar başlangıç ölçümü seçer. Her UTC gününde ilk geçerli ölçümü alır. 28 günlük pencerede en az iki takip ve en az 27 günlük kapsama ister. Başlangıçta 11–50. sıralardaki uygulamalar için art arda iki ölçümde ilk ona giriş, ilk ondakiler için ölçülen günlerde yerini koruma ve 2–10. sıradakiler için liderliğe geçiş ayrı raporlanır. Aynı grupta değerlendirme gücü, alt başlıksız model ve eski v2 sınırları karşılaştırılır. İlk ona giriş ve yerini koruma için `observed_mean` paneldeki tek puanı ölçer. Daha sonra gelen sayfa verisi geçmişe taşınmaz. Tam ad eşleşmesi olası marka için yalnızca bir işarettir. evaluated sıfırsa başarı oranı henüz bilinmiyor. Sorgu takip başlatmaz.

```sh
docker compose exec -T db psql -X -v ON_ERROR_STOP=1 -U openaso -d openaso < internal/search/testdata/difficulty-validation.sql
```

## Claude ve Codex bağlantısı

**Karar 009 · Yerel MCP** (041). [Kurulum, izinler ve örnekler](MCP.tr.md) sayfasında Claude Desktop, Claude Code ve Codex için bağlantı adımları bulunur. Çalışan kurulumun dizininde `docker compose exec -T app /findaso mcp` komutu standart giriş ve çıkış üzerinden çalışır. Ayrı sunucu, ağ portu veya ek zamanlayıcı gerektirmez.

Her istemci için küçük bir Go süreci ve en fazla üç PostgreSQL bağlantısı kullanılır. `internal/mcp` araç girdilerini doğrular ve yönetim istekleri için istemciden onay alır. Servis komutları mevcut pgx işlemini paylaşabilir. `internal/jobs` içinde istek makbuzu ve iş bağlantıları kuyrukla birlikte kaydedilir. İstemci bağlantısı kesilse bile aynı istek kimliğiyle sonuç okunabilir. Karşılığında kalıcı makbuzlar için ek disk alanı, istemci başına bellek ve resmî Go MCP SDK bağımlılığı gerekir.
