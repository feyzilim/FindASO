# FindASO | App Store izleme sistemi

[English](SYSTEM-DESIGN.md) · **Türkçe**

> İlk veri modeli için başvuru belgesidir. Tek sunuculu kişisel sürümde [güncel mimari kararı](README.tr.md) ve [geliştirme kuralları](AGENTS.tr.md) geçerlidir.

**İlk sürüm için mimari karar belgesi · Yalnızca backend · Tasarım aşaması**

FindASO belirlenen anahtar kelimeleri düzenli olarak sorgular. Her sorguda hangi uygulamaların kaçıncı sırada döndüğünü kaydeder. Keşfettiği uygulamaları Apple kimliğiyle ayrıca izler. Böylece bir uygulama arama sonuçlarından düşse bile fiyatı, sürümü ve diğer alanları takip edilebilir.

**En önemli karar** Apple’dan gelen yanıtı önce olduğu gibi PostgreSQL’e kaydetmek, ardından işlemek. Bir yıl sonra yeni bir alanı incelemek istediğimizde geçmiş yanıtları Apple’a tekrar istek göndermeden işleyebiliriz.

## 1. Sistem tek bakışta

| Karar | Seçim | Gerekçe |
|---|---|---|
| Programlama dili | Go | API, zamanlayıcı ve işçiler tek çalıştırılabilir dosyada çalışır. Ağ istekleri ve veritabanı bağlantıları sınırlı tutulabilir. |
| İş kuyruğu | River, açık kaynak sürümü | Veriyi ve onu işleyecek görevi aynı PostgreSQL işleminde kaydederiz. İşler yeniden denenebilir, bekleyen eş görevler birleştirilebilir. |
| Yönetim ve okuma API’si | Go net/http, özel ağda | Takipleri yönetmek ve geçmişi sorgulamak için yeterli. İlk aşamada arayüz yok. |
| Veritabanı | PostgreSQL ve pgx | İlişkiler, ham yanıtlar, alan geçmişi, metin araması ve kuyruk tek sistemde tutulur. |
| Kurtarma | Ayrı ortamda şifreli yedek ve sürekli işlem günlüğü arşivi | Ana sunucu kaybedilse bile geri yükleme yapılabilir. |

**Yönetim akışı**  
Yetkili istemci → Takip tanımı → Kalıcı takvim → River iş kuyruğu

**Veri toplama akışı**  
Arama veya detay işi → Ortak hız sınırı → Apple → Ham yanıt arşivi → İşleme kuyruğu

**İşleme ve okuma akışı**  
Ham yanıt → Sıralamalar ve uygulama gözlemleri → Alan geçmişi ve güncel görünüm → Okuma API’si  
Yeni keşfedilen uygulama → Detay takvimi → Aynı hız sınırı üzerinden Apple Lookup

Pilot tek Go süreci ve bir PostgreSQL sunucusuyla başlar. Redis, Kafka ve ayrı arama motoru gerektirmez. PostgreSQL kesilirse hem kuyruk hem veri toplama durur. Arşive yazmak yeniden mümkün olduğunda toplama devam eder. Üretim için ikinci bir veritabanı kopyası önerilir.

## 2. Apple’dan neyi ölçebiliriz?

| İhtiyaç | İlk sürümün davranışı |
|---|---|
| Anahtar kelime ve ülke | Apple Search üzerinden özgün arama metni, iki harfli ülke kodu ve uygulama türü gönderilir. İlk kapsam iOS uygulamalarıdır. Mağaza her zaman açıkça seçilir. |
| Dil | Kullanıcının istediği dil, Apple’a gönderilen dil ve varsa doğrulanabilen yanıt dili ayrı saklanır. Uygulamanın desteklediği diller de ayrı bir uygulama alanıdır. |
| Sonuç sayısı | Başlangıçta ilk 50 sonuç izlenir. Apple 1–200 aralığını belgeliyor. Her ölçümde talep edilen sınır ve dönen sayı tutulur. |
| Sıra | Yanıttaki özgün dizinin 1’den başlayan sırası saklanır. Bu ölçümün adı **API sırası** olur. Cihazdaki App Store ekranıyla birebir eşitlik varsayılmaz. |
| Detay | Her benzersiz uygulama için Apple Lookup kullanılır. Ana kimlik sayısal trackId’dir. Ülke bağlamı taşınır. Toplu kimlik sorgusu veya belirli bir yerelleştirme garantisi kapasite hesabına dahil edilmez. |

**Türkçe örneği.** “Fatura takip” ifadesi TR mağazasında aranabilir. Apple, Search yanıt dili için yalnızca en_us ve ja_jp değerlerini belgeliyor. Türkçe yanıt zorunlu tutulursa takip desteklenmiyor olarak işaretlenir. Kullanıcı mağaza bazlı aramaya izin verirse dil parametresi gönderilmeden sorgulanır. Bu durumda Apple’ın belgelenen varsayılanı en_us olur ve sonuç Türkçe olarak etiketlenmez. Aynı kural, desteklenmeyen diğer dil tercihleri için de geçerlidir.

Bir arama sonucu, uygulama detay sayfasındaki her alanı içermeyebilir. Lookup’ın hangi alanları ve hangi yerelleştirmeleri döndürdüğü uygulama aşamasında örnek ülkelerde doğrulanır. Kapsam, izlenen kelimelerden keşfedilen uygulamalar ve API’nin döndürdüğü verilerdir. Tüm mağaza kataloğunun tarandığı veya sorgular arasındaki her değişikliğin yakalandığı varsayılmaz.

Bu ayrımlar [Apple Search API belgesine](https://performance-partners.apple.com/search-api), [uygulama kimliğiyle Lookup örneğine](https://developer.apple.com/library/archive/documentation/AudioVideo/Conceptual/iTuneSearchAPI/LookupExamples.html) ve [App Store arama ekranı açıklamasına](https://developer.apple.com/app-store/search/) dayanır.

## 3. Veri modeli

### 3.1. Kalıcı kayıtlar ve ilişkiler

| Kayıt | Bir satır neyi temsil eder? | İlişki ve kural |
|---|---|---|
| **Takip tanımı** | Anahtar kelime, ülke, istenen dil, dil politikası, uygulama türü, sonuç limiti ve sıklık | Özgün metin korunur. Sorguyu değiştiren ayar değişirse yeni bir sürüm başlar. Eski sonuçların anlamı değişmez. |
| **Ölçüm** | Bir arama veya detay hedefinin planlanan tek çalışması | Hedef ve planlanan zaman birlikte benzersizdir. Planlanan, istek gönderilen ve yanıt alınan zamanlar ayrı tutulur. |
| **HTTP denemesi** | Ölçüm için yapılan her gerçek istek | Ölçüm, gönderilen parametreler, başlangıç ve bitiş, HTTP durumu, güvenli yanıt başlıkları, hata ve varsa ham gövde bağlantısı. |
| **Ham gövde** | İşlenmeden önceki özgün yanıt baytları | Kayıpsız sıkıştırılmış olarak PostgreSQL’de kalır. Aynı içerik, özet ve bayt eşitliği doğrulanarak paylaşılabilir. Her deneme kendi kaydını korur. |
| **Arama sonucu** | Bir arama ölçümünde tek sıra | Ölçüm ve sıra birlikte benzersizdir. Uygulama kimliğine ve o yanıttaki gözleme bağlanır. Aynı sıralama tekrar gelse bile yeni ölçüm yazılır. |
| **Uygulama** | Tek bir Apple trackId | İsim, geliştirici, bundle ID veya fiyat değişse de uygulamanın geçmişi aynı kimlikte kalır. |
| **Detay hedefi** | Bir uygulamanın ülke ve fiilen kullanılan dil bağlamındaki takip takvimi | Birçok kelime aynı hedefe bağlanabilir. Her arama sonucu ve tetiklediği detay ölçümü arasındaki ilişki korunur. |
| **Uygulama gözlemi** | Bir yanıtın içindeki bir uygulamanın belirli anda görülen hali | Uygulama, kaynak, mağaza, dil bağlamı, yanıt, dizi konumu, gözlem zamanı, işleyici sürümü ve içerik sürümüne bağlanır. |
| **İçerik sürümü** | Uygulamanın gözlenen her farklı veri kümesi | Tam uygulama nesnesi sorgulanabilir JSONB olarak tutulur. Aynı içerik tekrar geldiğinde yeni gözlem mevcut sürüme bağlanır. Bu kayıt Apple’ın uygulama sürüm numarasından bağımsızdır. |
| **Alan değişikliği** | Bir alanın iki gözlem arasındaki geçişi | Alan yolu, önceki ve yeni değer veya bunların sürüm referansları, değerlerin durumları ve iki gözlemin kimliği tutulur. |
| **Güncel görünüm** | Bir uygulamanın ilgili mağaza, dil ve kaynak için en son bilinen değerleri | Her değerin kaynağı ve son görülme zamanı bulunur. Geçmişten yeniden üretilebilir. |

Örnek ilişki zinciri **“fatura takip” → TR ölçümü → 3. sıra → uygulama 123 → TR detay gözlemleri → fiyat geçmişi**. Aynı ilişki ters yönde de okunur. Böylece uygulama 123’ün hangi kelimelerde bulunduğu tek bir kimlikle sorgulanabilir.

Ham yanıt, gözlemler ve sıralamalar için otomatik silme süresi yoktur. Başarısız veya geçersiz yanıtların alınabilen gövdeleri de saklanır. JSONB tek başına özgün yanıtın yerini tutmaz. [PostgreSQL’in JSON belgesinde](https://www.postgresql.org/docs/current/datatype-json.html) açıklandığı gibi anahtar sırası, boşluklar ve yinelenen anahtarlar kaybolabilir.

### 3.2. Alan geçmişi nasıl oluşur?

Aşağıdaki örnek aynı uygulama, ülke, dil ve Lookup kaynağı için temsili verilerdir.

| Gözlem zamanı, UTC | Fiyat | Sürüm | Puan sayısı | Yazılan değişiklikler |
|---|---:|---|---:|---|
| 1 Mayıs 09.00 | 49,99 TL | 2.1 | 120 | İlk değerler kaydedilir. |
| 2 Mayıs 09.00 | 49,99 TL | 2.1 | 120 | Yalnızca yeni gözlem kaydedilir. |
| 3 Mayıs 09.00 | 29,99 TL | 2.2 | 123 | Fiyat, sürüm ve puan sayısı için üç ayrı değişiklik yazılır. |
| 4 Mayıs 09.00 | 49,99 TL | 2.2 | 123 | Eski fiyata dönüş ayrıca kaydedilir. |

“Fiyat 3 Mayıs saat 09.00’da değişti” demek için yeterli veri yoktur. Farkı o saatte gördük. Son eski değer ile ilk yeni değer arasındaki aralık değişim penceresidir. Apple’ın bildirdiği sürüm yayın zamanı ayrıca tutulur.

- **Her alan izlenir.** İsim, açıklama, fiyat, para birimi, sürüm notları, puanlar, geliştirici, kategori, ekran görüntüsü bağlantıları ve ileride eklenecek bilinmeyen alanlar aynı kurala tabidir. İç içe nesnelerde alan yolu kullanılır. Sıralı listelerde yer değişimi korunur.
- **Kaynaklar karışmaz.** Uygulamanın ana geçmişi aynı ülke ve dil bağlamındaki Lookup gözlemlerinden üretilir. Search gözlemleri kendi takip tanımı içinde karşılaştırılır. Aramada eksik gelen açıklama, detay kaydını silmez. Detay okuması varsayılan olarak son başarılı Lookup’ı döndürür. İlk Lookup bekleniyorsa mevcut arama bilgisi kaynak etiketiyle gösterilir.
- **Eksik değer ayrı bir durumdur.** Alanın hiç gelmemesi, açıkça boş değer gelmesi, boş metin ve sıfır birbirinden ayrılır. Kaybolan alan kayda geçer. Son bilinen değer korunur ve eski olduğu belirtilir.
- **Zaman sırası korunur.** Geç işlenen gözlem, alındığı zamana göre yerine yerleştirilir. Önceki ve sonraki geçişler yeniden hesaplanır. Daha eski veri güncel görünümü geriye götürmez. Ham veriler değişmez, düzeltilen türetilmiş geçmiş sürümlenir.

### 3.3. Hızlı sorgulama

Takip ve zaman, uygulama ve zaman, ayrıca uygulama–mağaza–dil–kaynak–alan yolu ve zaman için ilişkisel indeksler kullanılır. Güncel isim ve anahtar kelimede kısmi aramayı [PostgreSQL pg_trgm](https://www.postgresql.org/docs/current/pgtrgm.html) destekler. Türkçedeki I, İ, ı ve i için arama karşılaştırmaları sınanır. Arama kolaylığı için üretilen metin, Apple’a gönderilen özgün metni değiştirmez.

En sık okunan fiyat, para birimi, sürüm, puan ve puan sayısı güncel görünümde uygun veri tipleriyle yer alır. Fiyat ondalık sayı olarak para birimiyle birlikte değerlendirilir. Tüm ham belgelere topluca indeks kurmak yerine gerçek sorgu yüküne göre yeni indeks eklenir.

## 4. Kuyruk ve kesintiden dönüş

### İşlerin sorumlulukları

| İş | Ne zaman çalışır? | Sonuç |
|---|---|---|
| Planlama | Açılışta ve her dakika | PostgreSQL’de zamanı gelen hedefleri bulur. Ölçümü, River işini ve sıradaki çalışma zamanını tek veritabanı işleminde kaydeder. |
| Arama | Her takip için kendi sıklığında | Apple Search yanıtını kaydeder ve işlenmek üzere kuyruğa ekler. |
| Detay | İlk keşifte ve bağımsız yenileme takviminde | Aynı uygulama, ülke ve etkin dil için bekleyen işleri birleştirir. Tek bir Lookup birçok arama sonucunu besleyebilir. |
| İşleme | Ham kayıt kalıcı hale geldiğinde | Yanıtı doğrular, sıralamayı ve uygulama gözlemlerini yazar. Yeni detay hedeflerini oluşturur. Alan geçmişini ve güncel görünümü günceller. |
| Denetim | Düzenli aralıklarla ve yeniden başlatmada | İşlenmemiş yanıtları, askıda kalmış ölçümleri, eksik işleri ve olağandışı gecikmeleri bulur. |

**Kaybolmaması gereken üç bağlantı**

1. Planlanan ölçüm ve onu çalıştıracak iş birlikte kaydedilir. Zamanlama veritabanında durur. [River’ın standart periyodik iş mekanizması](https://riverqueue.com/docs/periodic-jobs) bellekte çalıştığı için yalnızca planlayıcıyı uyandırır.
2. İstek başlamadan önce deneme kaydı açılır. Ağ yanıtı beklenirken veritabanı işlemi açık tutulmaz. Yanıt gelince gövde, deneme sonucu ve sıradaki görev [tek işlemde kalıcı olur](https://riverqueue.com/docs/transactional-enqueueing). Aynı görev yeniden başladığında önce kayıtlı yanıtı kontrol eder. İşlenmeyi bekleyen veya kabul edilmiş bir yanıt varsa Apple’a tekrar gitmez.
3. Türetilen veriler, ilgili detay işleri ve işleme sonucu birlikte kaydedilir. [River işleri tekrar çalışabilir](https://riverqueue.com/docs/reliable-workers). Her deneme ayrı kalır, bir ölçümün ilk geçerli yanıtı esas alınır. Aynı seri için eşzamanlı güncellemeler sırayla uygulanır. Gözlem ve alan yolu birlikte bir değişikliği tanımlar. Aynı yanıtı aynı işleyiciyle yeniden işlemek ikinci bir sıralama veya değişiklik üretmez.

### Hata politikası

| Olay | Sistemin davranışı |
|---|---|
| Apple 429 döndürür | Bütün Apple işlerine ortak bekleme uygulanır. Varsa Retry-After izlenir. Devamında istek hızı kademeli artırılır. |
| Zaman aşımı, bağlantı hatası veya 5xx | Artan ve rastgele sapmalı aralıklarla sınırlı tekrar yapılır. Öneri toplam beş deneme. Sürekli hatada geçici duraklama ve kontrollü tek deneme uygulanır. |
| Geçersiz parametre | İlgili takip duraklatılır, neden bildirilir. Diğer hedefler çalışmaya devam eder. |
| Bozuk JSON, eksik gövde veya tutarsız sonuç sayısı | Ham yanıt ve hata saklanır. Ölçüm geçersiz işaretlenir. Önceki başarılı sıralama korunur. İşleyici düzeltildiğinde arşiv tekrar işlenebilir. |
| Geçerli boş arama | Sıfır sonuçlu ölçüm kaydedilir. İlk 50’de görünmeyen uygulama için “sonuçlarda yok” bilgisi verilir. Mağazadan kaldırıldığı sonucu çıkarılmaz. |
| Boş Lookup veya beklenmeyen uygulama kimliği | Boş yanıt ilgili mağazada bulunamadı olarak kaydedilir ve tekrar kontrol edilir. Kimlik uyuşmazlığı işlenmez. Son doğrulanmış değerler korunur. |
| Kesinti | Kaçırılan ölçümler işaretlenir. Geçmiş saatlere bugünün sıralaması yazılmaz. Hedef için tek güncel ölçüm planlanır. |
| Deneme sınırının aşılması | Ölçüm kalıcı hata kaydına alınır. Aynı ölçüm için otomatik olarak yeni bir deneme dizisi açılmaz. Takip bir sonraki olağan zamanında sürer. |
| Veritabanı yazılamıyor veya disk kritik düzeyde | Yeni Apple çağrıları durur. Devam eden yanıtların kaydı sınırlı bellekte tekrar denenir. Kurtarmada sonucu belirsiz denemeler görünür kalır. |

**Garanti sınırı.** Apple yanıtının alınması ile ilk kalıcı yazım arasında süreç tamamen kaybedilirse aynı yanıtı yeniden elde etme garantisi yoktur. Bu nedenle önceden açılan deneme kaydı ve ölçüm boşlukları raporlanır. Başarı yalnızca kalıcı kayıt doğrulandıktan sonra bildirilir.

## 5. Hız ve kapasite

Apple [yaklaşık 20 çağrı/dakika](https://performance-partners.apple.com/search-api) bildiriyor ve bunun değişebileceğini belirtiyor. Başlangıçta **tüm sistem için dört saniyede bir istek** öneriyorum. Aramalar, detaylar, elle yenilemeler ve tekrarlar bu ortak bütçeden harcar. PostgreSQL’de tutulan bir sonraki izin zamanı tüm işçilerce paylaşılır. Yeniden başlatma veya yeni işçi eklemek sınırı sıfırlamaz.

Her iki kuyruk doluyken başlangıçta her üç iznin biri aramaya, ikisi detaya ayrılır. Boş kalan kapasite diğerine geçer. En uzun süredir bekleyen hedefler önce çalışır. Bu sayede binlerce yeni uygulama keşfedilse de aramalar durmaz.

**Planlama varsayımı** her kelimeyi altı saatte bir, her keşfedilen uygulamayı ilk fırsatta ve sonrasında günde bir sorgulamak. Aynı uygulama on kelimede görünürse aynı ülke ve dil bağlamında bir detay takvimi yeterlidir. Sonuçlardan düşen uygulamalar izlenmeye devam eder.

| Örnek günlük yük | Hesap | Çağrı |
|---|---|---:|
| Arama | 100 kelime × 1 ülke × 1 dil × 4 ölçüm | 400 |
| Detay | 5.000 farklı uygulama ve mağaza bağlamı × 1 yenileme | 5.000 |
| Toplam | Yeni keşifler ve tekrarlar hariç | **5.400** |
| Teorik üst sınır | 15 çağrı × 1.440 dakika | **21.600** |
| Planlama hedefi | Yeni keşif ve tekrarlar için %20 pay bırakıldığında | **17.280** |

Bu örnekte her arama 50 sonuç getirirse yılda **7,3 milyon sıralama satırı** oluşur. İlk gün 5.000 farklı uygulamanın detayını almak, tüm kapasite buna ayrılsa bile yaklaşık 5 saat 33 dakika sürer. İlk ölçümde arama sonucu hemen okunabilir, detayın beklediği ayrıca görünür.

**Disk hesabı.** Sıkıştırılmış arama gövdesi ortalama 120 KiB, detay gövdesi 6 KiB varsayılırsa bu trafik yalnızca ham gövdeler için yılda yaklaşık 27 GiB üretir. Bu değer ölçüm değildir. Uygulama sürümleri, indeksler, işlem günlüğü ve yedekler ayrıca yer kaplar. İlk hafta gerçek bayt artışı ölçülür, 12 aylık kapasite yeniden hesaplanır. Büyük gözlem ve sıralama tabloları ihtiyaç oluştuğunda aylık bölümlere ayrılır. Eski bölümler korunur.

**Başlangıç kaynağı.** Küçük pilot için 2 vCPU, 4 GB RAM ve genişletilebilir SSD bir deneme noktasıdır. Gerçek yük testiyle doğrulanır. Kuyruk sınırına yaklaşılırsa yeni takibin tahmini maliyeti gösterilir. Mevcut sıklıklar sessizce düşürülmez. Sürekli artan uygulama sayısı için önce yenileme sıklığı ve Apple’ın izin verdiği daha yüksek hacimli kaynaklar değerlendirilir.

## 6. Güvenlik ve kalıcılık

- **Erişim.** Yönetim API’si özel ağda kimlik doğrulama ve TLS ile çalışır. Okuma, takip yönetimi ve ham arşiv erişimi ayrı yetkilerdir. Veritabanı internete açılmaz. [OWASP REST güvenlik rehberi](https://cheatsheetseries.owasp.org/cheatsheets/REST_Security_Cheat_Sheet.html)
- **Dış istekler.** Yalnızca önceden tanımlı Apple HTTPS adreslerine çıkılır. İstemci serbest URL veremez. Ülke, dil, sorgu uzunluğu, sonuç limiti, yanıt boyutu ve süre sınırlandırılır. Yönlendirmeler denetimsiz izlenmez. [OWASP dış istek güvenliği](https://cheatsheetseries.owasp.org/cheatsheets/Server_Side_Request_Forgery_Prevention_Cheat_Sheet.html)
- **Arşiv.** Uygulama rolü kalıcı ham gövdeleri ve doğrulanmış gözlemleri güncelleyemez veya silemez. Kuyruk temizliği iş geçmişini etkilemez. Kimlik bilgileri, çerezler ve yetkilendirme başlıkları kaydedilmez. Tam gövdeler uygulama günlüklerine kopyalanmaz. [PostgreSQL yetkileri](https://www.postgresql.org/docs/current/ddl-priv.html)
- **Yedek.** Günlük temel yedek ve sürekli WAL arşivi ayrı hesapta, şifreli ve silmeye karşı korumalı tutulur. Aylık olarak boş bir ortama geri yüklenir. Örnek ham yanıtların özetleri ve geçmiş sorguları karşılaştırılır. [PostgreSQL zaman noktasına geri dönüş](https://www.postgresql.org/docs/current/continuous-archiving.html)
- **Dayanıklılık.** Tek sunuculu pilotta tam sunucu kaybı için hedef en fazla 5 dakikalık veri kaybı ve 4 saatte geri dönüştür. Günlük arşivinin aktarım gecikmesi izlenir. Hedefler tatbikatla doğrulanır. Üretimde, onaylanmış kayıtları tek sunucu kaybından korumak için bağımsız bir [eşzamanlı PostgreSQL kopyası](https://www.postgresql.org/docs/current/warm-standby.html) önerilir. İkinci kopyaya ulaşılamadığında yeni yazımlar bekler ve veri toplama duraklar.
- **Saklama kapsamı.** Kalıcı kayıtların otomatik son kullanma tarihi bulunmaz. Görsel ve medya bağlantıları yanıtta korunur, dosyalar ayrıca indirilmez. [Apple’ın promosyon içeriği koşulları](https://developer.apple.com/library/archive/documentation/AudioVideo/Conceptual/iTuneSearchAPI/index.html) kullanım ve kaldırma hükümleri içerir. Üretime geçmeden önce planlanan süresiz saklama ve yeniden kullanım kapsamı bu koşullarla doğrulanmalıdır.

## 7. İlk sürümün kabul ölçütleri

API, istemciye takip oluşturma, duraklatma, yeniden başlatma ve yenileme imkânı verir. Yeni toplama isteği bir ölçüm kimliği döndürür. Geçmiş okuma çağrıları yalnızca veritabanından yanıtlanır. Her okumada zaman, kaynak, mağaza, dil bağlamı ve verinin güncelliği görülebilir.

| Doğrulama | Beklenen sonuç |
|---|---|
| “Dün TR’de bu kelime için ilk 50’de kim vardı?” | Seçilen ölçümün tam sırası, limiti ve kaynak yanıtı bulunur. Kaçırılmış ölçüm, boş sonuçtan ayırt edilir. |
| “Bu uygulama hangi kelimelerde yükseldi?” | İki karşılaştırılabilir ölçümde 8. sıradan 3. sıraya geçiş 5 basamak yükseliş olarak döner. İlk kez görülen uygulamaya hayalî eski sıra atanmaz. |
| “Fiyatı veya açıklaması ne zaman değişti?” | Ülke ve dil bazında eski değer, yeni değer ve değişimin gözlendiği aralık görülebilir. Eski değere dönüş kaybolmaz. |
| Aynı uygulama farklı ülkelerde ve kelimelerde bulundu | Tek uygulama kimliği, ayrı mağaza geçmişleri ve bağlam başına tek bekleyen detay işi oluşur. |
| İşçi ham kayıttan sonra kapanır veya aynı işi iki kez alır | Mevcut yanıttan devam eder. Tekrarlanan iş fazladan sıralama ve değişiklik oluşturmaz. |
| Apple yanıtına yeni alan ekledi | Ham arşivden yeniden işlenebilir. Eski ve yeni alanlar sorgulanabilir. |
| Apple hız sınırına ulaşıldı veya sunucu yeniden başladı | İşçiler ortak bekleme süresine uyar. Birikmiş işler aynı anda Apple’a gönderilmez. |
| Ana veritabanı kaybedildi | Ayrı yedekten geçmiş, takvim ve iş kuyruğu geri yüklenir. Gerçek kayıp aralığı ve geri dönüş süresi ölçülür. |

İşletimde son başarılı ölçüm yaşı, en eski bekleyen iş, kaçırılan ölçümler, 429 oranı, işlenemeyen yanıtlar, günlük disk artışı ve son başarılı yedek izlenir. Süreç ayakta görünse bile planlanan ölçümler gecikiyorsa alarm üretilir.

**Önerilen uygulama sırası** önce ham yanıtın kalıcı yazımı ve yedekten dönüş, ardından arama ve sıralama, sonrasında detay takibi ve alan geçmişi, en son yönetim ve sorgu API’si. İlk aşamanın tamamı arayüz olmadan doğrulanabilir.
