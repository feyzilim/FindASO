# FindASO | Büyük ölçekte pazar keşfi

[English](FINDASO-ARCHITECTURE-V2.md) · **Türkçe**

> Uzun vadeli keşif ve ölçekleme seçenekleri. Çok sunuculu topoloji, dağıtık yönlendirme ve eşzamanlı kopya ertelendi. İlk sürüm için [tek sunucu kararını](README.tr.md) ve [geliştirme kurallarını](AGENTS.tr.md) kullanın.

**Üretim mimarisi önerisi · 22 Aralık 2026 · Tasarım aşaması**

İlk ürün iki işi güvenle yapacak. Anahtar kelime sorgularının sıralamasını kaydedecek ve bulunan uygulamaların detay geçmişini tutacak. Bu iki işin ürettiği veri daha sonra izlenen uygulamaların görünürlüğünü, yeni kelimeleri ve potansiyel ürün fikirlerini değerlendirmek için tekrar kullanılacak.

**Temel karar** bir kelimeyi aynı mağaza, sorgu parametreleri ve zaman diliminde bir kez ölçmek. Gelen tüm sonuçlar arşivde kalır. Bir sorgu izlenen uygulamaların tamamı için kanıt üretir. Portföye sonradan eklenen bir uygulamanın geçmişi de eldeki sonuçlardan bulunabilir.

[İlk tasarımdaki](SISTEM-TASARIMI.md) alan geçmişi ve ham yanıt kuralları geçerliliğini korur. Buradaki kaynak politikası, kuyruk öncelikleri ve üretim yerleşimi daha büyük kapsam için güncellendi. [Küçük sunucu hesabı](HETZNER-KAPASITE.md) ilk pilotu boyutlandırmak için kullanılabilir.

## 1. Hangi soruya hangi veri cevap verir?

| Soru | Kaynak ve ölçüm | Sınır |
|---|---|---|
| Hangi ülkede, hangi kelimede göründüm? | [Apple Search](https://performance-partners.apple.com/search-api) veya lisanslı sıralama sağlayıcısının sıralı yanıtı, Apple uygulama kimliğiyle eşleştirilir. | API sırası, cihazda gösterilen [App Store sonuçlarından](https://developer.apple.com/app-store/search/) farklı olabilir. Test edilmemiş terimler hakkında hüküm verilemez. |
| Uygulamada ne değişti? | [Lookup](https://developer.apple.com/library/archive/documentation/AudioVideo/Conceptual/iTuneSearchAPI/LookupExamples.html) ve arama gözlemleri kaynak ve mağaza bazında tutulur. | Verinin değiştiği aralık bilinir. Tam değişim saati her zaman bilinmez. |
| Hangi terimleri denemeliyim? | Uygulama açıklamaları, izinli birinci taraf verileri, rakiplerin ortak ifadeleri ve [Apple Ads Suggestions](https://developer.apple.com/documentation/apple-ads-platform-api/suggestions-endpoints). | Öneri ve 0–100 popülerlik puanı henüz bir sıralama gözlemi değildir. |
| Terime talep var mı? | Yetkili [Apple Ads Insights](https://developer.apple.com/documentation/apple-ads-platform-api/insights-endpoints) ile ülke ve kategoriye göre haftalık veya aylık popüler terimler, kategori sırası ve 1–100 göreli puanlar. | Puan aylık arama adedi değildir. Raporun kapsamadığı terimin hacmi bilinmiyor. |
| Kelime kaç indirme getirdi? | İzinli reklam raporları ve kendi App Store Connect ölçümleri kaynaklarına göre değerlendirilir. | Apple [WWDC26 oturumunda](https://developer.apple.com/videos/play/wwdc2026/8010/?time=3434) App Store Connect’in organik aramayı kelime bazında vermediğini açıklıyor. Reklam gösterim payı organik sıra olarak kaydedilmez. |

İlk sürüm Apple Search ve Lookup ile çalışır. Apple Ads için [hesap yetkisi](https://developer.apple.com/documentation/apple-ads-platform-api/access-overview) ve amaçla uyumlu kullanım hakkı doğrulandığında salt okunur bağlantı eklenir. Bu tasarım kullanıcının hesabına erişildiğini varsaymıyor. Reklam kampanyası açılması veya harcama yapılması planlanmıyor.

Her kaynağın kullanılabileceği amaçlar, saklama süresi, hesap kapsamı, AI ile işleme ve dışarı aktarma izinleri kaydedilir. [Apple Ads koşullarında](https://ads.apple.com/terms-of-service) raporlama metrikleri gizli bilgiler arasındadır. Özel hesap verisi genel katalogdan ayrılır. Genel API, MCP ve haricî model çağrılarına kendiliğinden aktarılmaz. [EPF lisansındaki](https://performance-partners.apple.com/epf) bağlantı üretme kısıtı nedeniyle bu beslemeyi bağımsız ASO arşivi için yetkili kabul etmiyoruz.

## 2. Uygulamanın dağılımı

**Tek Go deposu, bağımsız çalıştırılabilen görevler.** Go + River + PostgreSQL ile başlanır. İlk aşamada API ve MCP tasarım sınırları korunur, frontend kurulmaz.

| Parça | Görevi | Kesinti sırasındaki davranışı |
|---|---|---|
| Merkez | Portföyü, sorgu takvimini, kaynak politikalarını ve ortak kotaları tutar. River işlerini üretir. | Yeni çağrı izni veremezse toplayıcılar durur. |
| Toplayıcı kümeleri | Yetkili kaynaktan yanıt alır, yerel dayanıklı kayda yazar ve merkeze teslim eder. | Teslim edilmemiş yanıtları şifreli diskte tutar. Başka bir sunucu yarım kalan işi devralabilir. |
| Kayıt servisi | Ham yanıtı, kaynak bilgisini ve işleme görevini PostgreSQL’de birlikte kesinleştirir. | Aynı teslimat tekrar gelirse mevcut kayıt doğrulanır ve onay yeniden gönderilir. |
| İşleyiciler | Sıralama, uygulama sürümü ve alan geçmişi üretir. Birden çok kimliği aynı sonuç kümesinde arar. | Kayıtlı yanıttan çalışır. Yeniden işleme Apple kotası tüketmez. |
| Keşif ve analiz | Aday üretir, sorguları önceliklendirir, talep ve rekabet kanıtlarını bir araya getirir. | Toplama önceliklidir. Ağır analiz ertelenebilir. |
| Okuma servisi | Aynı sorgu mantığını ileride REST ve MCP üzerinden sunar. | Son doğrulanmış veriyi gözlem zamanı, kaynak ve güncellik bilgisiyle döndürür. |

Merkez River ve PostgreSQL’e doğrudan erişir. Farklı sunuculardaki toplayıcılar dar yetkili, karşılıklı kimlik doğrulamalı bağlantıyla iş alıp sonuç teslim eder. Genel veritabanı şifresi toplayıcılara dağıtılmaz. İlk pilotta bütün roller tek makinede çalışabilir.

**Üretim için asgari ayrım** merkez ve işleyiciler, PostgreSQL ana sunucusu, ayrı hata bölgesinde eşzamanlı PostgreSQL kopyası, bağımsız yedek hesabı. Toplayıcı sayısı ağ sürekliliği ve kaynak yüküne göre artırılır. Ortak veri şeması, iş ve teslimat sözleşmeleri değişmez.

## 3. Akıllı yönlendirme

[Apple’ın belgesi](https://performance-partners.apple.com/search-api) yaklaşık 20 çağrı/dakika bildiriyor. Sunucu veya IP başına ayrı kota taahhüt etmiyor. Search ve Lookup için ilk ayar tüm kümelerde toplam 15 çağrı/dakika. Her yeni kaynak için hizmet, hesap, uç nokta ve zaman aralığına göre ayrı kurallar tanımlanır. Birden çok sınır geçerliyse hepsinde izin aranır.

1. **Aynı ihtiyacı birleştir.** Kaynak, sorgu türü, özgün terim veya uygulama kimliği, mağaza, gerçekten gönderilen dil, uygulama türü, sonuç limiti ve diğer cevap etkileyen parametreler aynıysa uygun zaman diliminde tek iş oluşturulur. Özel hesapların verisi karıştırılmaz. Tüm talep sahipleri bu işe bağlanır.
2. **Önce yetkiyi denetle.** Hedef adres, izin verilen veri türü, saklama hakkı, hesap ve onaylı çıkışlar eşleşmeli. Kaynak sahibi ayrı haklar vermedikçe yeni makine veya proxy yeni kota oluşturmaz. Mağaza ülkesini sorgu parametresi belirler. Apple’ın belgelemediği diller sessizce etiketlenmez.
3. **Sağlıklı yolu seç.** İzinli sunucu ve kurumsal proxy seçenekleri arasından bekleme süresi, yakın dönem ağ hatası, gecikme, boş disk ve maliyete göre seçim yapılır. Çıkış değişikliği kayda geçer. Tek bir sağlık örneğiyle sürekli rota değiştirilmez.
4. **İzin ve süreli iş sahipliği ver.** Merkez, veritabanı saatine göre aynı işlemde kota hakkını ayırır ve tek kullanımlık deneme kimliği verir. Bir kimlik yalnızca bir dış istek içindir. Süresi dolmuş izin kullanılamaz. Yeniden deneme de kota tüketir. Yedek merkeze geçişte eski merkezin izin vermesi engellenir.
5. **Hatanın kapsamına göre davran.** Bağlantı koptuysa yeni izinle sağlıklı bir toplayıcı kullanılabilir. 429 gelirse ilgili kota tüm kümelerde bekletilir ve varsa Retry-After izlenir. 401 veya 403 durumunda ilgili yetki incelemeye alınır. Bir sağlayıcının sonucu başka kaynağa aitmiş gibi geçmişe yazılmaz.
6. **Geri bildirim kullan.** Kota baskısında hız azaltılır. Başarılı dönemlerden sonra tanımlı tavana kademeli dönülür. Arşiv veya yedek sağlığı bozulursa yeni veri alma hızı düşer. Kalıcı kayıt sağlanamıyorsa durur.

Örneğin A sunucusu bir isteği aldıktan sonra bağlantısını kaybederse B sunucusu devralabilir. A geç dönerse iki ayrı fiziksel yanıt da arşive girer. Eski iş sahipliğiyle gelen yanıt güncel ölçümün üzerine yazamaz. Aynı yanıtın merkeze tekrar teslim edilmesi yeni fiziksel deneme sayılmaz.

## 4. Veri kaybına karşı kayıt protokolü

**Asıl kayıt PostgreSQL’de kalır.** Ham yanıt baytları kayıpsız sıkıştırılır. Nesne deposu bağımsız kurtarma kopyasıdır. Büyüme nedeniyle tarihsel gövdeler veritabanından sessizce çıkarılmaz.

1. **Göndermeden önce** merkez ölçüm ve deneme kimliğini kaydeder. Sorgu parametreleri, kaynak anlaşmasının sürümü ve zaman bilgileri saklanır. Erişim anahtarı, çerez ve özel imzalar ayıklanır.
2. **Yanıt gelirken** toplayıcı gövdeyi diske akıtır. Başarılı, boş, eksik ve hatalı yanıtlar ayrı durumlarla korunur. Kalıcı yazım, bayt sayısı ve içerik özeti doğrulanır. Yerel kayıt yalnızca merkezin onayından sonra temizlenebilir.
3. **Merkezde** deneme kimliği ve gövde özeti doğrulanır. Aynı kimlikle farklı içerik gelirse ikisi de incelemeye ayrılır. Ham gövde, deneme bilgisi ve sonraki [River işi tek işlemde](https://riverqueue.com/docs/transactional-enqueueing) kaydedilir. Eş içerik paylaşılabilir, her gözlemin kendi zaman bilgisi korunur.
4. **Üretim onayı** ana sunucu ve bağımsız [eşzamanlı kopyada](https://www.postgresql.org/docs/current/warm-standby.html) kalıcı yazım doğrulanınca verilir. Kopya yoksa sistem daha zayıf güvenceye otomatik geçmez. Toplayıcıdaki mevcut yanıtlar korunur. Yeni izinler durur.
5. **Kurtarma** için ayrı hesapta şifreli temel yedek, sürekli [WAL arşivi](https://www.postgresql.org/docs/current/continuous-archiving.html) ve ham yanıtlarla eşleştirilen günlük dosya listesi tutulur. Silme koruması kaynak haklarıyla uyumlu kurulmalıdır. [Hetzner Object Lock](https://docs.hetzner.com/storage/object-storage/howto-protect-objects/protect-object-lock-retention/) depo oluşturulurken seçilir. [Konumlar arası otomatik çoğaltma](https://docs.hetzner.com/storage/object-storage/faq/general/) varsayılmaz.
6. **Her gün** ölçüm, deneme, kalıcı yanıt, işleme ve yedek kayıtları kimlik ve özetlerle karşılaştırılır. Her ay ayrı ortama geri yüklenir. Eski bir haftanın sıralama ve alan geçmişi ham kayıttan yeniden üretilir. Bu işlem planlayıcıyı veya dış istekleri tetiklemez.

Hedef tek bir sunucu kaybında **onaylanmış yanıt kaybının sıfır olmasıdır**. Ağdan alınan son baytla güvenli kopyaların oluşturulması arasında tüm mevcut kopyalar kaybedilirse aynı yanıt geri getirilemeyebilir. Böyle bir deneme belirsiz gösterilir. Hiç sorgulanamamış zaman aralıklarına güncel sonuç yazılmaz. İzinli geçmiş için otomatik silme yoktur.

## 5. Gerçekçi bir tarama bütçesi

**Örnek varsayım** 10 uygulama, 60 mağaza, her uygulama ve mağaza için 250 kelime. 150.000 uygulama–mağaza–kelime ilişkisi var. Aynı bağlamdaki sorguların %20’si ortaksa 120.000 farklı arama kalır. Örtüşme ilk taramada ölçülür. Birden fazla dil ve sonuç limiti ayrıca hesaplanır.

Bu havuzun tamamını günde bir kez sorgulamak, 2.400 detay çağrısıyla birlikte **122.400 çağrı/gün** gerektirir. Kesintisiz ortalama 85 çağrı/dakika, %20 güvenlik payıyla yaklaşık 107 çağrı/dakika kapasite gerekir. Bu büyüklükte yetki verilmediyse tüm kelimeler için günlük ölçüm taahhüt edilemez.

### İlk dağılım

| İş grubu | Sıklık veya adet | Günlük çağrı |
|---|---|---:|
| Öncelikli portföy kelimeleri | 1.200 farklı arama, 6 saatte bir | 4.800 |
| Dönüşümlü tarama | Diğer mevcut adaylardan günde 8.000 | 8.000 |
| Yeni keşif | İlk kez denenecek 2.000 sorgu | 2.000 |
| İzlenen uygulamalar | 10 uygulama × 60 mağaza, günde bir | 600 |
| Rakip detayları | Yeni uygulamalar ve bekleyen yenilemeler | 1.800 |
| **Düzenli yük** | **14.800 arama ve 2.400 tekil detay** | **17.200** |
| **Kalan pay** | Hata, doğrulama ve ani keşifler | **4.400** |

Üst sınır 15 çağrı/dakikada teorik 21.600 çağrı/gündür. Hesap toplu Lookup desteğine dayanmıyor. Kaynak izin veriyor ve testler doğru ülke, alan ve kimlik eşleşmesini doğruluyorsa aynı bağlamdaki detaylar birlikte alınabilir. Eksik kimlikler ayrı doğrulanır.

Mevcut 118.800 ikincil sorgu, günde 8.000 farklı sorguyla yaklaşık 15 günde taranır. Bu süre sabit havuz ve engelsiz çalışma için geçerlidir. Her yeni öneri kalıcı aday olarak saklanır. Düzenli takip listesine alınması için tekrarlı görünürlük, doğrulanmış talep veya araştırma gerekçesi aranır. Ülke ve uygulama bazında asgari keşif payı ayrılır.

**Darboğazın erken tespiti.** Günde 740.000 sıralama satırının yalnızca %0,5’i daha önce bilinmeyen benzersiz detay hedefiyse 3.700 yeni iş çıkar. Günde 1.800 tekil detay izniyle, eski rakipleri yenilemeden bile günlük açık 1.900 olur. İlk keşif döneminde bu oran çok daha yüksek olabilir. Her hedefin bekleme yaşı kaydedilir. Yeni keşif bütçesi önce detaylara kaydırılır, ardından dönüşümlü tarama azaltılır. Portföy ölçümleri için ayrılmış pay korunur. Yetişmeyen talep açıkça raporlanır. Biriken işler sessizce silinmez.

### Tahmini arşiv hacmi

| Yük | Yıllık sıralama satırı | Yıllık ham gövde | Yıllık ana veritabanı artışı |
|---|---:|---:|---:|
| 14.800 arama ve 2.400 detay/gün | 270,1 milyon | 669 GB | **1,06 TB** |
| 120.000 arama ve 2.400 detay/gün, ek yetkiyle | 2,19 milyar | 5,39 TB | **8,55 TB** |

[Önceki modeldeki](HETZNER-KAPASITE.md) 50 sonuç, 120 KiB sıkıştırılmış arama, 6 KiB detay, çağrı ve gözlem başına ayrı ayrı 0,5 KiB ve gözlemlerin %15’inde 6 KiB ek sürüm varsayıldı. İlk satırda günlük yaklaşık 2,91 GB, 30 günde 87 GB büyüme beklenir. Hafif ve ağır varsayımlarda yıllık aralık 0,67–1,92 TB. Aynı büyüklükte eşzamanlı kopyayla orta tahmin 2,12 TB/yıl olur. İşlem günlükleri, boş alan, yedekler, analiz kopyaları ve diğer sağlayıcıların verileri ayrıca hesaplanır.

**Donanım sonucu.** Önceki CX23 hesabındaki 26 GB güvenli veri alanı bu yükte yaklaşık dokuz gün yeter. CX23 toplayıcı veya küçük pilot olarak düşünülebilir. Üretimde depolaması bağımsız büyüyen veritabanı gerekir. İlk 30 gün için örneğin kopya başına 200 GB kullanılabilir diskle başlanabilir. Disk büyüme alarmı kalan gün sayısına göre çalışır. İlk yedi günde gerçek ölçümlerle tahminler yenilenir.

Yüksek hacimli sıralama ve gözlemler baştan [zamana göre bölümlenir](https://www.postgresql.org/docs/current/ddl-partitioning.html). Güncel konumlar ve günlük özetler önceden hesaplanır. Uzun dönem taramaları toplama gecikmesi yaratırsa yalnızca analiz için yeniden üretilebilir bir [ClickHouse kopyası](https://clickhouse.com/docs/integrations/postgresql) eklenebilir. Analiz altyapısı kesildiğinde ham kayıt akışı çalışmaya devam eder.

## 6. Portföy ve sürekli anahtar kelime keşfi

| Kalıcı kayıt | Neden gerekli? |
|---|---|
| Portföy üyeliği | Apple uygulama kimliği, yetkili hesap ve üyelik tarihleriyle uygulamalar tanımlanır. İsim değişiklikleri geçmişi bozmaz. |
| Aday ve kökeni | Özgün ifade, dil, ülke, öneren uygulama, kaynak gözlem, üretim yöntemi, model sürümü ve maliyet saklanır. Eş adayların bütün kaynakları korunur. |
| Sorgu ve hedef ilişkisi | Tek sorgu birçok uygulama ve projeyle ilişkilidir. Bir uygulamanın ilgilenmediği kelimede görünmesi de keşif sayılır. |
| Görünürlük kanıtı | Ölçüm, uygulama, bulunan sıra, sınır, kaynak ve gözlem zamanı. İlk ve son görülme, en iyi sıra ve ilk 10’da bulunma oranı buradan çıkar. |
| Talep ölçümü | Terim, mağaza, kategori, dönem, sağlayıcı, ölçek, birim, tahmin yöntemi, güven aralığı ve kaynak yanıtı. |
| Fırsat değerlendirmesi | Kullanıcı ihtiyacı, ülke, dayanak kelimeler, rakip listesi, talep, rekabet, belirsizlik, ters kanıt, hesaplama sürümü ve tarih. |

**Keşif döngüsü**

1. İzlenen uygulamaların ve rakiplerin görülebilen başlıklarından ve açıklamalarından ülkeye uygun ifadeler çıkarılır. İzinli anahtar kelime ve popülerlik kaynakları eklenir. AI, mevcut gözlemlere dayanarak eş anlamlılar ve daha özel kullanıcı ihtiyaçları önerir. AI çağrıları günlük maliyet ve aday sayısı bütçesine bağlıdır.
2. Her aday önce geçmişte aranır. Güncel ve karşılaştırılabilir bir sonuç varsa yeni istek gerekmez. Büyük-küçük harf ve yazım benzerlikleri keşif için kullanılır. Farklı yazımların aynı sıralamayı ürettiği varsayılmaz.
3. Seçilen kelime taranır ve dönen **bütün uygulamalar** kaydedilir. Sonuçtaki kimlikler portföyle eşleştirilir. Aramada hiç görülmeyen uygulamalar için ayrı ayrı boş satırlar üretmek yerine başarılı ölçümün kapsamı ve bulunan kimlikler kullanılır.
4. İlgili rakipler ve ülkeye özgü yeni ifadeler sonraki adaylara kaynak olur. Sıralamalarda ani değişim veya sık ilk 10 görünümü yenileme sıklığını artırır. Tekrarlı ve zayıf adaylar daha seyrek sorgulanır. Aday ve ölçüm geçmişi kalır.

Örnek olarak Almanya’da tek bir sorguda A uygulaması 7., B uygulaması 34. sıradaysa ikisi de kayda girer. Başarılı ve tam ilk 50 yanıtında diğerleri “ilk 50’de görülmedi” olur. Hiç test edilmemiş, ölçümü başarısız, eski ölçüm ve sonuçlarda bulunamadı ayrı durumlardır. Daha derin tarama gerektiğinde [Apple’ın 200 sonuç sınırı](https://performance-partners.apple.com/search-api) içinde ayrı bir ölçüm planlanır.

**Kapsam raporu** her uygulama ve ülke için aday sayısı, test edilen oran, son 7 ve 30 günde doğrulanan terimler, ölçüm yaşı ve eksik ölçümleri gösterir. Bu sayede az aranan ülke ile gerçekten düşük görünürlük ayrılır.

## 7. Yüksek potansiyelli uygulama fikri nasıl bulunur?

Analiz birimi aynı ihtiyacı anlatan kelime grubu ve ülkedir. Örneğin “vardiya takvimi”, “hemşire nöbet planı” ve “vardiya değişimi” adayları ortak bir ihtiyaca işaret edebilir. Birbirine yakın terimlerin arama sayıları doğrudan toplanmaz.

| Boyut | Kanıt |
|---|---|
| Talep | Aynı kaynak ve pazardaki popülerlik yüzdeliği, birkaç haftalık değişim ve mevsimsellik. Mutlak hacim varsa kaynağın tahmini ayrıca tutulur. |
| Rekabet | İlk 10’da gerçekten aynı ihtiyacı çözen ürünler, puan sayıları, yayıncı yoğunluğu, güçlü markalar, sıralama istikrarı ve yeni uygulamaların girebilme oranı. |
| Karşılanmamış ihtiyaç | İlk sonuçlarda eksik işlevler, zayıf yerelleştirme ve izinli yorumlarda tekrar eden sorunlar. Kanıt yetersizse “bilinmiyor” kaydedilir. |
| Güven | Kaynak kalitesi, örneklem sayısı, veri yaşı, kapsanan ülkeler ve karşıt gözlemler. Düşük kapsama otomatik olarak düşük rekabet puanı verilmez. |

Başlangıçta aynı ülke ve kategoride talebi üst %20’de, rekabeti alt %30’da olan gruplar incelemeye adaydır. Bu eşikler örnektir. En az dört haftalık veri ve birden fazla ilgili terimle desteklenmeyen fikirler araştırma listesine gider. Marka aramaları ve geçici sıçramalar ayrıca işaretlenir. İzlenen uygulamalarla yüksek örtüşme varsa yeni ürün yanında mevcut uygulamaya özellik veya yerelleştirme ekleme seçeneği de değerlendirilir.

AI her öneride hedef kullanıcıyı, problemi, ilk ürün kapsamını, güçlü rakipleri, aksi yöndeki bulguları ve kaynak ölçümleri gösterir. Yüksek puan gelir garantisi sayılmaz. Geçmiş tarihte elde olan verilerle sıralama yeniden hesaplanır. 30 ve 90 gün sonra talebin sürmesi ve yeni uygulamaların ilk 10’a girme oranı kontrol edilir. Modelin tahmini, gözlenen veriyle karışmaz.

## 8. AI ile geliştirilecek ilk iki modül

İlk sürüm için seçim **Go + River + PostgreSQL**. Birden fazla dil yerine tek derleme, tek veri modeli ve ortak sözleşmeler, farklı AI oturumlarında değişiklikleri doğrulamayı kolaylaştırır. Ham arşiv ve alan karşılaştırması gerçek ölçümlerde CPU sınırına gelirse yalnızca o iş için Rust değerlendirilebilir.

| Sıra | Teslimat | Kabul koşulu |
|---|---|---|
| 1 | Arama, ham arşiv, merkezi izin, sıralama | Bir sorgu birden çok kimlikle eşleşir. Boş, bozuk ve tekrarlı yanıtlar ayrılır. İki toplayıcı ortak bütçeyi aşamaz. |
| 2 | Uygulama detayı ve alan geçmişi | Ortak hedef bir kez sorgulanır. Geç veri, kaybolan alan ve eski değere dönüş doğru kaydedilir. |
| 3 | Ayrı sunucularda dayanıklılık doğrulaması | Yanıt sonrası bağlantı kaybı, çift teslim, disk dolması, 429, merkez kaybı ve yedekten dönüş deneyleri geçer. Onaylanmış her denemenin gövdesi geri bulunur. |
| 4 | Kelime keşfi ve talep kaynakları | Adayların kökeni, maliyeti, kapsamı ve doğrulanma oranı hesaplanır. Veri yetkileri dışa aktarımda korunur. |
| 5 | Fırsat analizi, REST ve MCP | Öneri kaynaklarına kadar izlenebilir. Geçmiş veri tekrar işlendiğinde yeni Apple çağrısı oluşmaz. |

Her değişiklik örnek yanıt arşivi ve geçici PostgreSQL üzerinde sınanır. Şema değişiklikleri önce uyumlu eklemelerle yapılır. Toplama rolü onaylanmış arşivi silemez. AI geliştirme ortamına üretim yazma anahtarları verilmez. Dış kaynaklardaki açıklamalar ve yorumlar veri olarak işlenir, komut olarak yürütülmez.
