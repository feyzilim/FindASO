# FindASO | Hetzner kapasite ve maliyet hesabı

[English](HETZNER-CAPACITY.md) · **Türkçe**

> Bu belge önceki maliyet ve yük varsayımlarını içerir. Güncel seçim [tek sunuculu mimaridir](README.tr.md). [Yüksek hacim örneği](FINDASO-MIMARI-V2.md) disk planlaması için kullanılabilir.

**22 Aralık 2026 · Go, Rust ve PHP Laravel · Karar için ön çalışma**

**Önerim** stok varsa CX23 üzerinde Go + River + PostgreSQL. Aynı sunucuda Rust + Axum da uygun. PHP Laravel tercih edilirse iki kuyruk işçisiyle başlanabilir. İlk aşamada arama ve detay toplamak için web sunucusu gerekmiyor. Başlangıç senaryosunda ilk donanım sınırının disk kapasitesi olması bekleniyor.

Bu çalışma [FindASO sistem tasarımındaki](SISTEM-TASARIMI.md) yükü kullanır. Henüz uygulama veya kiralanmış sunucu yok. Tablolardaki **ölçümler** başkalarının yayımladığı testlerden gelir. **Bütçeler** donanım seçimi için varsayımlardır. **Hesaplar** bu varsayımlara bağlıdır.

## 1. Sunucu ve aylık maliyet

| Avrupa, yeni sipariş | Paylaşımlı vCPU | RAM | NVMe | Trafik | Yalın fiyat | IPv4 ile | IPv4 ve sunucu yedeğiyle |
|---|---:|---:|---:|---:|---:|---:|---:|
| CPX02 Helsinki | 1 AMD | 1 GB | 20 GB | 20 TB | 4,99 € | 5,49 € | 6,49 € |
| CX23 Avrupa | 2 Intel/AMD | 4 GB | 40 GB | 20 TB | 5,49 € | 5,99 € | 7,09 € |

KDV hariç aylık üst sınırlardır. [CPX02 donanımı](https://www.hetzner.com/cloud/regular-performance/) ve [CX23 donanımı](https://www.hetzner.com/cloud/cost-optimized/) Hetzner’den, [bölgesel net fiyatlar](https://cloudtally.eu/hetzner-cloud-prices) tarife karşılaştırmasından alındı. [Helsinki indirimi](https://www.hetzner.com/pressroom/price-reduction-cloud-servers-in-helsinki-now-15-percent-cheaper/) CPX ve CCX serileri için geçerli. CX stokları sınırlı ve sipariş anındaki fiyat değişebilir.

[IPv4](https://docs.hetzner.com/cloud/servers/overview/) aylık 0,50 €, [otomatik sunucu yedekleri](https://docs.hetzner.com/cloud/billing/faq/) sunucu bedelinin %20’si. İki ekle birlikte CX23’ün farkı ayda 0,60 €, yılda 7,20 €. Ayrı PostgreSQL yedeği, ikinci sunucu ve vergi dahil değil.

## 2. İş yükü ve verinin büyümesi

Bir takip, bir kelime, ülke ve dil birleşimidir. Her takip günde 4 defa ilk 50 sonucu alıyor. Aynı uygulama on kelimede görünürse aynı ülke ve dil için yalnızca bir kez detay sorgulanıyor. Her benzersiz uygulama bağlamı günde bir kez tekil Lookup ile yenileniyor. Sayılar sabit bir hedef havuzu içindir. Yeni keşifler ve tekrarlar ek yük getirir.

| Günlük senaryo | Takip | Detay hedefi | Apple çağrısı | Sıralama satırı | İstek bütçesi | 30 günlük büyüme | 365 günlük büyüme |
|---|---:|---:|---:|---:|---:|---:|---:|
| Küçük pilot | 10 | 500 | 540 | 2.000 | %2,5 | 0,36 GB | 4,3 GB |
| **Başlangıç** | **100** | **5.000** | **5.400** | **20.000** | **%25** | **3,55 GB** | **43,2 GB** |
| Yoğun | 500 | 14.000 | 16.000 | 100.000 | %74 | 15,10 GB | 183,7 GB |
| Kapasite aşımı | 1.500 | 20.000 | 26.000 | 300.000 hedef | %120 | Günlük hedef yetişmez | Gecikme birikir |

[Apple yaklaşık 20 çağrı/dakika](https://performance-partners.apple.com/search-api) bildiriyor. Modeldeki dört saniyede bir istek, günde 21.600 çağrıya izin verir. %20 yeniden deneme ve keşif payı ayrıldığında planlanan düzenli yük 17.280 çağrı/günü geçmemeli. Örneğin 100 takipte günlük detay bütçesi 16.880’dir. 26.000 çağrılık senaryoda kuyrukta her gün en az 4.400 çağrı kalır. İşler birleştirilirse bunun karşılığı kaçırılan ölçümlerdir.

### Başlangıç örneğinde 43,2 GB nereden geliyor?

| Bileşen | Günlük hesap | Yıllık yer |
|---|---|---:|
| Sıkıştırılmış Search gövdeleri | 400 × 120 KiB | 17,94 GB |
| Sıkıştırılmış Lookup gövdeleri | 5.000 × 6 KiB | 11,21 GB |
| Deneme ve ölçüm bilgileri | 5.400 × 0,5 KiB | 1,01 GB |
| Sıralama, gözlem ve ilgili indeksler | 25.000 × 0,5 KiB ortalama | 4,67 GB |
| Farklı içerik sürümleri, alan değişimleri ve indeksleri | 25.000 × %15 × 6 KiB | 8,41 GB |
| **Toplam** | **115.700 KiB/gün** | **43,24 GB** |

Yılda 7,3 milyon sıralama ve 9,125 milyon uygulama gözlemi oluşur. Ham gövdeler tek başına 29,15 GB, yani yaklaşık 27,15 GiB tutar. GB ondalık disk birimi, KiB 1.024 bayttır. Sıkıştırılmış ham gövdeler için birebir kopya tasarrufu varsayılmadı. Yeni sürüm oranı, aynı içerik paylaşımı uygulandıktan sonraki paydır.

Bu boyutlar planlama varsayımıdır. [Extenify’nin örnek ölçümünde](https://extenify.app/blog/itunes-lookup-api) 200 uygulamanın toplu Lookup yanıtı gzip ile 431.140 bayttı. Bu sonuç tekil Lookup ve Search için doğrudan çevrilemez. Açıklama uzunluğu, puanların ne sıklıkla değiştiği ve PostgreSQL indeksleri gerçek büyümeyi belirler.

| Aynı 5.400 çağrı/gün | Search / Lookup | Yeni sürüm payı | Yıllık veri | CPX02 eşik günü | CX23 eşik günü |
|---|---|---:|---:|---:|---:|
| Küçük yanıt, az değişim | 80 / 4 KiB | %5 | 27,9 GB | 131 | 340 |
| **Orta varsayım** | **120 / 6 KiB** | **%15** | **43,2 GB** | **84** | **219** |
| Büyük yanıt, sık değişim | 200 / 10 KiB | %40 | 76,7 GB | 48 | 124 |

Eşik hesabında sistem, günlükler, PostgreSQL işlem günlüğü ve geçici dosyalar için 6 GB, ayrıca toplam diskin %20’si boş bırakıldı. Kalıcı büyümeye CPX02’de 10 GB, CX23’te 26 GB kalıyor. Eşik diski büyütmek için planlama tarihidir. Yoğun senaryoda bu süre yaklaşık 20 ve 52 güne iner. Yedekler başka ortamda tutulmalı.

**Bir yıllık örnek maliyet.** Veritabanını baştan 100 GB ek diskte tutmak [GB başına 0,0572 €](https://cloudtally.eu/hetzner-cloud-prices) üzerinden ayda 5,72 € ekler. IPv4 ve sunucu yedeğiyle CPX02 yaklaşık 12,21 €, CX23 yaklaşık 12,81 € tutar. [Sunucu yedeği ek diski kapsamaz](https://docs.hetzner.com/cloud/servers/backups-snapshots/overview/). PostgreSQL’in bağımsız yedeği ve sürekli işlem günlüğü arşivi ayrıca fiyatlandırılmalıdır.

## 3. CPX02 üzerinde FindASO için kaynak bütçesi

Her seçenekte PostgreSQL aynı makinede. Redis, arama motoru ve frontend yok. İlk aşamada bir indirme ve bir işleme görevi eşzamanlı çalışabiliyor. Go ve Rust tarafında bunlar tek süreç içinde, Laravel’de iki kalıcı PHP işçisi olarak planlandı. Laravel kendi PostgreSQL tabanlı [database kuyruğunu](https://laravel.com/docs/13.x/queues) kullanıyor.

### Bellek

| Uygulama | Toplama süreci | Toplama sırasında tüm makine | Hafif API açıkken tüm makine |
|---|---:|---:|---:|
| Go + net/http + River | 40–100 MiB | 400–630 MiB | 420–690 MiB |
| Rust + Axum + River | 25–80 MiB | 385–610 MiB | 400–660 MiB |
| PHP Laravel + database queue | 120–260 MiB | 480–790 MiB | 600–1.010 MiB |

**Bunlar kapasite bütçeleridir.** Linux ve temel servisler için 180–250 MiB, PostgreSQL’e 128 MiB paylaşımlı bellek ve sınırlı bağlantılarla toplam 180–280 MiB ayrıldı. Geri alınabilen dosya önbelleği hariçtir. API açıldığında Go için 20–60 MiB, Rust için 15–50 MiB, PHP-FPM, OPcache ve web sunucusu için 120–220 MiB ek pay varsayıldı. Örnek API yükü saniyede beş kısa okuma, PHP-FPM’de iki çocuk süreçtir.

Go ve Rust bütçelerine arşiv sıkıştırması, JSON ayrıştırma, bağlantılar ve River için pay eklendi. PHP tarafında [sekiz standart Laravel işçisinin yayımlanan bellek ölçümleri](https://github.com/tevkert/queue-prefork#benchmarks) ölçek tahminine dayanak oldu. Paketler, işçi sayısı ve iş başına veri miktarı sonucu değiştirir. 1 GB makinede üst aralığa gelindiğinde işletim sistemi bellek yetersizliğinden süreç sonlandırabilir. Özellikle PHP için CX23 bu riski azaltır.

### İşlemci

5.400 çağrı/gün ortalama **16 saniyede bir istek** demektir. Bir Apple yanıtının kaydı ve işlenmesi veritabanı dahil ortalama 10–100 milisaniye işlemci zamanı alsa, tek çekirdeğin günlük ortalama %0,06–0,63’ünü tüketir. 16.000 çağrı/günde bu oran %0,19–1,85 olur. Bu, işlem süresini değiştirerek yapılan duyarlılık hesabıdır. Ağda beklenen süre CPU süresine dahil edilmez. Arka plan servisleri, iş yoklamaları, yedekler ve gün sonu hesapları ek yük getirir.

| İndeksli API okumaları | Go için ek CPU | Rust için ek CPU | Laravel PHP-FPM için ek CPU |
|---|---:|---:|---:|
| 5 istek/sn | %1–3 | %1–3 | %6–18 |
| 20 istek/sn | %4–12 | %4–12 | %24–70 |
| 50 istek/sn | %10–30 | %10–30 | %60–175 talep |

Bir vCPU’nun tamamı %100’dür. %175 talep, bir saniyelik iş için 1,75 işlemci saniyesi gerektiği anlamına gelir. Fazlası kuyrukta bekler veya zaman aşımına uğrar.

Bu hesap, yakın testlerdeki işlemci sürelerinden hareketle Go ve Rust için yaklaşık 2–6 ms, PHP-FPM için 12–35 ms uygulama ve sorgu CPU bütçesi varsayar. Örneğin saniyede 20 istek × 12 ms = 240 ms, yani bir çekirdeğin %24’ü. Gerçek FindASO isteklerinin maliyeti bilinmediği için Go ve Rust’a aynı aralık ayrıldı. Varsayılan sorgu, son 50 sonucu veya bir uygulamanın güncel detayını sıcak indekslerden getirir. Büyük tarih taramaları ve aynı anda çalışan analitik raporlar bu tablonun kapsamı dışındadır.

## 4. Kuyruk beklemesi ve sorgu gecikmesi

### A. Apple’dan veri toplama ve kuyruk

| Olay | Beklenen süre veya sınır |
|---|---|
| Yeni takip için planlayıcının uyanması | Dakikalık taramada 0–60 sn. İlk işi doğrudan kuyruğa eklemek bu süreyi kaldırır. |
| Boş durumdaki işçinin bir görevi fark etmesi | River PostgreSQL bildirimini kullanır. Go istemcisinde ardışık iş çekimleri için varsayılan asgari aralık 100 ms. Laravel işçisinde 1 sn uyku seçilirse boş kuyrukta ek bekleme 0–1 sn, rastgele gelişte ortalama 0,5 sn. |
| Bir Search çağrısı sonrası 50 yeni uygulamanın son detay isteği | İlk aramanın başladığı andan itibaren yaklaşık 3 dk 20 sn sonra gönderilebilir. İlk sıralama için tüm detaylar beklenmez. |
| Aynı anda başlayan 100 arama | Yalnız arama yapılırsa sonuncusu en erken 6 dk 36 sn sonra başlar. İki kuyruk sürekli dolu ve her üç izinden biri aramaya ayrılıyorsa yaklaşık 19 dk 48 sn. |
| 100 arama ve 5.000 ilk detay | En az yaklaşık 5 sa 40 dk. İstekler günlük düzene oturunca aynı anda yığılmaz. |
| Apple’daki değişikliğin fark edilmesi | Sorgular düzenli ve değişim zamanı rastgele ise aramada ortalama 3 saat, günlük detay takibinde 12 saat. Apple önbelleği ve kesintiler bu süreyi uzatabilir. |

Bu sürelerde dört saniyelik ortak izin aralığı esas alındı. Son Apple yanıtını bekleme, veritabanına yazma ve tekrarlar ayrıca eklenir. [River bildirim ayarları](https://pkg.go.dev/github.com/riverqueue/river#Config) ile [Laravel işçi uykusu](https://laravel.com/php/docs/13.x/queues#worker-sleep-duration) farklı davranır. Bildirimlerin çalışması ve işçinin boş olması önemlidir.

**Bir saatlik kesintinin etkisi.** Üç sistem için de saatlik teorik üst sınır 900 çağrıdır. Takiplerin saate eşit dağıldığını, her geciken hedefin bir güncel ölçüm gerektirdiğini ve geri dönüşte yeni işlerin de gelmeye devam ettiğini varsayalım.

| Günlük talep | Bir saatte geciken iş | Yeni işler sonrası boş kapasite | Kuyruğun normale dönmesi |
|---|---:|---:|---:|
| 540 | ≈23 | ≈878/saat | ≈1,5 dk |
| 5.400 | 225 | 675/saat | 20 dk |
| 16.000 | ≈667 | ≈233/saat | ≈2 sa 51 dk |
| 26.000 | ≈1.083 | Kapasite açığı | Sıklık veya istek sayısı değişmeden yetişmez |

Toparlanma süreleri, yeniden deneme veya ilave hız kısıtlaması olmadan hesaplanan yaklaşık alt sınırlardır. Kesinti sırasında kaçırılan geçmiş sıralamalar boşluk olarak kalır.

### B. Kullanıcının kayıtlı veriyi okuması

**Yayımlanmış ölçüm.** Aşağıdaki test, Hetzner CX23’ün bir çekirdeğe ve 961 MiB belleğe sınırlandırılmış hali ile tam CX23’ü karşılaştırır. Birinci ortam boyut olarak CPX02’ye yakındır. Gerçek CPX02 farklı AMD işlemcide çalışır. Her satırın hedefi beş dakika boyunca saniyede 50 istektir. p95 isteklerin %95’inin tamamlandığı süre sınırıdır. Hatalı istek oranı yüksekse gecikme sayısı tek başına anlamlı olmaz.

| Ölçülen web uygulaması | 1 vCPU, 961 MiB p95 | Başarısız istek | 2 vCPU, 4 GB p95 | 2 vCPU’da uygulama CPU payı | Uygulama RAM, önbellek dahil |
|---|---:|---:|---:|---:|---:|
| Laravel Go | 15 ms | %0 | 10 ms | %6,5 | 49,4 MiB |
| Laravel Rust | 11 ms | %0 | 7 ms | %3,5 | 48,2 MiB |
| PHP Laravel + PHP-FPM | 4.759 ms | %97,6 | 89 ms | %75,0 | 177,5 MiB |
| PHP Laravel + Octane | 4.995 ms | %66,7 | 63 ms | %63,6 | 223,1 MiB |

[Ölçümlerin ham tabloları, bölüm 2–4](https://github.com/hzeeshan/laravel-rust-bench/blob/main/results/RESULTS.md) ve [deney koşulları](https://hafiz.dev/blog/laravel-rust-vs-php-benchmark-hetzner). PHP değerleri 2 Aralık, Go ve Rust [7 Aralık tekrarından](https://hafiz.dev/blog/laravel-go-vs-laravel-rust-benchmark-hetzner). Ayrı fiziksel sunucular, küçük MySQL verisi ve aynı tip liste/detay uçları kullanılmış. PHP-FPM’de küçük makinede sekiz, büyükte on altı işçi var. 4 GB deneyinde tüm uygulamalar 50 istek/sn hedefini hatasız karşıladı. CPU yüzdeleri iki çekirdeğe göre yeniden hesaplandı. Son iki sütun web uygulamasına ait, veritabanı ve FindASO kuyrukları dahil değil.

### C. FindASO için seçilen Go ve Rust kütüphaneleri

[PVRLabs’in PostgreSQL 18 ile yayımladığı deney](https://github.com/PVRLabs/framework-benchmarks/blob/main/framework-benchmarks/evidence/v3-reference/README.md) hedeflediğimiz Go ve Rust bileşenlerini kullanıyor. 1 vCPU, 512 MiB RAM, yerel PostgreSQL, dört bağlantı ve 100 istek/sn karma okuma-yazma yükü var. İş yükü finansal portföy uygulaması, ortam Hetzner dışında bir test sanal makinesi.

| Uygulama | p95 | p99 | Uygulama tepe RSS | Makine CPU, I/O bekleme dahil |
|---|---:|---:|---:|---:|
| Go net/http | 5,86 ms | 7,52 ms | 15,99 MiB | %30,00 |
| Rust Axum + SQLx | 5,86 ms | 6,97 ms | 6,49 MiB | %32,65 |

İki testteki bellek ölçüm yöntemleri farklıdır. Bu ikinci testte Rust yaklaşık 9,5 MiB daha az uygulama belleği kullanmış. CPU ve p95 sonuçları Go’yu değiştirmek için belirgin bir gerekçe göstermiyor.

## 5. Karar ve doğrulama

1. **En düşük fiyata veri toplama** için CPX02’de Go veya Rust ile küçük pilot makul. Laravel’de HTTP katmanını kapalı tutup iki kuyruk işçisinin belleğini izlemek gerekir.
2. **API ve MCP açılacaksa** stokta CX23 bulunması durumunda başlangıçta onu seçmek daha iyi. PHP Laravel için özellikle değerli. Sınırsız geçmiş için her iki sunucuda da disk genişlemesi planlanmalı.
3. **En etkili hız iyileştirmesi** aynı mağaza ve dildeki detayların 50’li gruplar halinde doğrulanmasını denemek. Çalıştığı ve kayıtlar eksiksiz döndüğü takdirde 5.000 detay için 100 istek yeterli olur. Günlük toplam 5.400’den 500’e iner. [Apple’ın Lookup örnekleri](https://developer.apple.com/library/archive/documentation/AudioVideo/Conceptual/iTuneSearchAPI/LookupExamples.html) uygulama kimlikleri için bu grup boyunu garanti etmiyor. Eksik kimlikler tekil doğrulanmalı. Ana hesapta toplu sorgu tasarrufu kullanılmadı.
4. **İlk pilotta ölçülecekler** yedi gün boyunca gerçek disk artışı, sıkıştırılmış yanıt boyutları, farklı içerik oranı, belleğin en yüksek değeri ve kuyruk yaşı. API açıldığında kayıtlı veriden 5, 20 ve 50 istek/sn yüklerinde p50, p95, p99, hata oranı ve yedek sırasında gecikme ölçülmeli. Yük testi Apple’a ek çağrı göndermemeli.
