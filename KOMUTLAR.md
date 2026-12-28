# FindASO komut ve test rehberi

[English](COMMANDS.md) · **Türkçe**

Her kod bloğunu ayrı kopyalayın. Hepsini sırayla çalıştırmanız gerekmez. Başlangıçta servislerin durumunu kontrol edip yerel örnekleri deneyin. Arama ve takip bölümleri yeni istekler oluşturabilir. Takip komutları kalıcı ayar değiştirir.

## Örnek kimlikler

Avusturya’da `notizen` kelimesini `de-DE` dilinde izleyen kayıtta aşağıdaki kimlikler kullanılıyor. Farklı bir kurulumda veya yeni bir aramada kendi çıktınızdaki kimlikleri kullanın.

| Alan | Örnek | Kullanımı |
|---|---:|---|
| `watch_id` | 4 | Kelime tanımı ve takip geçmişi |
| `run_id` | 3 | Bir Search ölçümü |
| `track_id` | 1110145109 | Apple’ın Notizen uygulamasının kimliği |
| `lookup_run_id` | 1 | Ayrıntı grubu |
| `attempt_id` | 3 ve 6 | Sırasıyla Search ve Lookup için ham HTTP yanıtı |

## Seçenekler

- `--country` mağazayı seçer. `--locale` verilmezse mağazanın varsayılan dili kullanılır. `search` ve `track` için eski `--lang` parametresi de geçerlidir. İki dil seçeneğini birlikte kullanmayın.
- `search` tamamlanan aramanın tüm sonuçlarını döndürür. `track` varsayılan olarak iş kimliklerini verir. Kayıtlı sıralamanın tamamını `results RUN_ID` ile okuyabilirsiniz. Keşif turu için sayı veya `--unlimited` seçebilirsiniz. Ads raporu sayfası başına 1–5.000 satır istenebilir.
- `--wait` en fazla 2 dakika olabilir. `search` ve `lookup` için varsayılan 45 saniye, `track` için 0’dır. Süre bitse de iş arka planda devam edebilir. Search komutu ayrıntı kuyruğunun tamamlanmasını beklemez.
- `--every` yalnız `track` içindir. En az 24 saat, en fazla 8.760 saat ve tam saniye olmalıdır. Örneğin `48h` geçerlidir. Sağlayıcı daha uzun tazelik bildirirse sistem ona da uyar.
- Arama ve ayrıntı çağrıları ortak 20 istek/dakika bütçesini kullanır. Geçerli yanıtlar en az 24 saat yeniden kullanılır. `--lookup` kapalıyken arşiv ve sıralama kaydı devam eder.
- `requested_lookup` çağrının tercihini, `auto_lookup` paylaşılan ölçümün seçimini gösterir. `list` içindeki `auto_lookup` ise takip ayarıdır. `queued` bekleyen, `processing` işlenen, `done` başarılı, `invalid` ayrıştırılamayan, `failed` başarısız ölçümü gösterir.

## Başlangıç ve durum

### 1. Proje klasörüne geç

Mac’te Terminal’i açın. Örnek yolu kendi proje klasörünüzün yoluyla değiştirin. Aşağıdaki diğer komutları aynı terminal sekmesinde çalıştırın.

```bash
cd /path/to/findaso
```

### 2. Servisleri kontrol et

`app` ve `db` için `healthy` beklenir. Bir kere çalışan `migrate` için `Exited (0)` normaldir. Güncel sürüm zaten çalışıyorsa yeniden derlemeden paneli açabilirsiniz.

```bash
docker compose ps -a
```

### 3. Sistemi kur veya yeniden derleyerek başlat

Yalnızca gerekirse çalıştırın. Veritabanı hazırlanır, geçişler uygulanır, zamanlayıcı ve işçiler başlar. Etkin takiplerin zamanı gelmişse istek gönderilebilir.

```bash
docker compose up -d --build --wait
```

Yönetim panelini [127.0.0.1:8080](http://127.0.0.1:8080) veya [localhost:8080](http://localhost:8080) adresinde açın. Port doluysa aynı terminalde önce `export FINDASO_PORT=8081` çalıştırın, ardından başlatma komutunu tekrarlayıp [127.0.0.1:8081](http://127.0.0.1:8081) adresini kullanın.

Panel ve [HTTP API](API.tr.md) oturum açmadan çalışır. Erişimi bu bilgisayarla sınırlı tutun. Aşağıdaki komut panelin kullandığı yerel özeti okur.

```bash
curl -sS "http://127.0.0.1:${FINDASO_PORT:-8080}/api/v1/dashboard"
```

### 4. Komut listesini göster

Kurulu sürümün desteklediği komutları ve sözdizimini gösterir. `--help` ve `-h` de geçerlidir.

```bash
docker compose exec -T app /findaso help
```

### 5. Veritabanı bağlantısını kontrol et

Bağlantıyı ve ortak kota kaydını denetler. Başarı durumunda `health` sessizdir. Kabuk yalnız başarıda `OK` yazar.

```bash
docker compose exec -T app /findaso health && echo OK
```

### 6. İşleri ve hızı incele

`queued` bekleyen aramaları, `processing` arşivlenip işlenen aramaları gösterir. `lookup` bölümünde aynı sayaçlar ayrıntı grupları içindir. `apple_wait_seconds` ortak bekleme süresi, `http_429_24h` son 24 saatteki 429 sayısıdır.

```bash
docker compose exec -T app /findaso status
```

`build_id` kaynak kimliğini, `schema_version` uygulanan şemayı ve `restore_verified_at` son başarılı yerel geri yükleme doğrulamasını gösterir. Zaman yoksa `restore_verification` alanını kontrol edin.

İzlenen uygulamaların ilk eşleşmelerini ve son 24 saatte her 100 isteğe düşen yeni eşleşmeleri okuyun.

```bash
curl -sS "http://127.0.0.1:${FINDASO_PORT:-8080}/api/v1/dashboard/first-seen?limit=10&sort=-received_at"
```

### 7. Tüm mağazaları ve dilleri listele

Yerel mağaza listesini okur. Apple’a sorgu göndermez.

```bash
docker compose exec -T app /findaso locales
```

### 8. Bir mağazanın dil seçeneklerini gör

AT için varsayılan `de-DE`, ek dil `en-GB`. Başka bir ülke için AT yerine örneğin TR veya US yazın.

```bash
docker compose exec -T app /findaso locales AT
```

## Önce yerel kayıtlarla dene

### 9. Arama ve takip tanımlarını listele

Tek seferlik aramalar da listelenir. `active` zamanlamayı, `auto_lookup` takipte otomatik ayrıntı toplamayı, `last_run_id` son arama ölçümünü gösterir.

```bash
docker compose exec -T app /findaso list
```

### 10. Takibin geçmişini gör

`4` takip kimliği, `20` en son kaç ölçümün getirileceğidir. Her ölçümün HTTP denemelerini de gösterir. Adet isteğe bağlıdır ve 1–1000 arasında olabilir.

```bash
docker compose exec -T app /findaso history 4 20
```

### 11. Saklanan arama sonucunu aç

`3` arama ölçümü kimliğidir. Veritabanındaki tüm sıraları gösterir. Doğrulanan örnekte dört sıra vardır.

```bash
docker compose exec -T app /findaso results 3
```

### 12. Kayıtlı sıraları say

Tam sonuçtaki uygulama sayısını yerel olarak kontrol edin.

```bash
docker compose exec -T app /findaso results 3 | jq '.results | length'
```

### 13. Uygulamanın görüldüğü sıralamaları bul

Apple uygulama kimliğiyle son 20 görünümü listeler. Aynı mağazadaki farklı diller ayrı satırlarda yer alır. Sayı varsayılan olarak 20’dir, 1–1000 arasında seçilebilir.

```bash
docker compose exec -T app /findaso ranks 1110145109 20
```

### 14. Grup sonucunu incele

`1` Lookup ölçümüdür. `state`, `attempts` ve `apps[].returned` alanlarını gösterir. Döndürülmeyen kimlik uygulamanın mağazadan kaldırıldığını kanıtlamaz.

```bash
docker compose exec -T app /findaso lookup-results 1
```

### 15. Kayıtlı uygulama ayrıntısını oku

Son doğrulanmış Lookup kaydını açar. Lookup henüz yoksa mevcut Search verisini kaynak etiketiyle gösterebilir. `app` yeni istek başlatmaz.

```bash
docker compose exec -T app /findaso app 1110145109 --country AT --locale de-DE
```

### 16. Aynı uygulamanın İngilizce kaydını karşılaştır

Ülke yine Avusturya’dır. Yalnızca yerelleştirme değişir.

```bash
docker compose exec -T app /findaso app 1110145109 --country AT --locale en-GB
```

### 17. Tüm alan değişikliklerini incele

Aynı ülke ve dildeki Lookup gözlemlerini karşılaştırır. İlk kayıt başlangıç değeridir. `observations: 1` ile `changes: []` normaldir.

```bash
docker compose exec -T app /findaso changes 1110145109 --country AT --locale de-DE
```

### 18. Fiyat geçmişini incele

`before` ve `after` eski ve yeni değerlerdir. `previous_at` ile `observed_at` değişimin gözlendiği aralığı gösterir.

```bash
docker compose exec -T app /findaso changes 1110145109 --country AT --locale de-DE --field price
```

### 19. Sürüm geçmişini incele

`version` yerine `trackName`, `description`, `releaseNotes`, `averageUserRating` veya `userRatingCount` da kullanabilirsiniz. İç içe alanlarda JSON Pointer yazımı desteklenir.

```bash
docker compose exec -T app /findaso changes 1110145109 --country AT --locale de-DE --field version
```

### 20. Search gözlemlerindeki değişiklikleri incele

`--watch 4` yalnızca bu kelime takibinden gelen Search verilerini karşılaştırır. Seçenek yoksa Lookup serisi kullanılır.

```bash
docker compose exec -T app /findaso changes 1110145109 --country AT --locale de-DE --watch 4 --field trackName
```

### 21. Ham Search yanıtını gör

`raw` bir HTTP deneme kimliği alır. Buradaki `3` örnek Search isteğinin `attempt_id` değeridir. Çıktı büyük olabilir.

```bash
docker compose exec -T app /findaso raw 3
```

### 22. Ham Lookup yanıtını dosyaya kaydet

`6` Lookup isteğinin `attempt_id` değeridir. Komut yeni, benzersiz bir geçici dosya oluşturur ve konumunu yazar. Dosya Mac’e kaydedilir.

```bash
dosya=$(mktemp /tmp/findaso-lookup-6.XXXXXX) && docker compose exec -T app /findaso raw 6 > "$dosya" && echo "$dosya"
```

## Arşivden yeniden işleme

### 23. Search ölçümünü doğrula veya yerel işlemeyi tamamla

Arşivdeki yanıtı açar ve mevcut sıraları doğrular. Gerekirse eksik yerel işlemeyi tamamlar. Yeni Apple çağrısı veya otomatik Lookup planlamaz.

```bash
docker compose exec -T app /findaso replay 3
```

### 24. Lookup ölçümünü doğrula veya yerel işlemeyi tamamla

`1` numaralı Lookup grubunu kayıtlı gövdeden işler. Apple’a tekrar gitmez.

```bash
docker compose exec -T app /findaso lookup-replay 1
```

## Arama ve isteğe bağlı Lookup

### 25. Tek seferlik arama yap

Geçerli bir kayıt varsa onu kullanır. Gerektiğinde Apple’a Search isteği gönderir. Otomatik Lookup varsayılan olarak kapalıdır. Yeni Search isteğinde Apple’dan 200 sonuç istenir ve dönen tüm sıralar gösterilir.

```bash
docker compose exec -T app /findaso search --term "notizen" --country AT --locale de-DE
```

### 26. Aynı aramada ayrıntıları da iste

`--lookup` tüm sonuçlar için gerekli ayrıntı işlerini planlar. Geçerli veya bekleyen ayrıntı kayıtları paylaşılır. Tek seferlik seçim, kelime takibinin ayarını değiştirmez.

```bash
docker compose exec -T app /findaso search --term "notizen" --country AT --locale de-DE --lookup
```

### 27. İkinci dilde ara

Aynı ülkede İngilizce yerelleştirmeyi dener. Dil tercihi farklı sonuçları garanti etmez.

```bash
docker compose exec -T app /findaso search --term "notizen" --country AT --locale en-GB
```

### 28. Türkçe aramayı beklemeden gönder

`--wait 0` kimlikleri hemen döndürür. Sonucu okumak için çıktıda gelen `run_id` değerini `results` komutunda kullanın. Türkiye’de Türkçe için `--locale tr` belirtin.

```bash
docker compose exec -T app /findaso search --term "fatura takip" --country TR --locale tr --wait 0
```

### 29. Önceki bir aramaya sonradan Lookup ekle

`3` numaralı kayıtlı aramanın tüm sonuçlarını değerlendirir. Kelimeyi yeniden aramaz. Eksik veya süresi dolmuş ayrıntılar için istek oluşturabilir. Dönen `lookup_run_id` değerlerini `lookup-results` ile inceleyin.

```bash
docker compose exec -T app /findaso lookup-search 3
```

### 30. Bir uygulamanın ayrıntılarını getir

`lookup` geçerli kaydı kullanır veya yeni bir ayrıntı isteği başlatır. Varsayılan bekleme süresi 45 saniyedir. `app` komutu yalnızca veritabanından okur.

```bash
docker compose exec -T app /findaso lookup 1110145109 --country AT --locale de-DE
```

### 31. Uygulama detayını beklemeden iste

Sonuç yerine hemen `lookup_run_id` döndürür. Bu kimlikle `lookup-results` kullanılabilir.

```bash
docker compose exec -T app /findaso lookup 1110145109 --country AT --locale de-DE --wait 0
```

## Zamanlanmış takipler

Panelde **Kelime takibi → Yeni takip** ile düzenli ölçüm başlatabilirsiniz. Tek seferlik aramalarda ve düzenli takiplerde kaydedilen tüm sonuçları görebilirsiniz.

### 32. Günlük kelime takibini başlat

Aramayı 24 saatte bir yineler. Lookup kapalıdır. Örnek veritabanında bu kelime `watch_id=4` ile kayıtlıdır. Takip ayarını değiştirmeden önce çıktıyı kontrol edin.

```bash
docker compose exec -T app /findaso track --term "notizen" --country AT --locale de-DE --every 24h
```

### 33. Kelime takibinde Lookup’ı etkinleştir

Aynı takipte mevcut sonuçları ve gelecekteki ölçümleri ayrıntı toplamak için kullanır. `refresh` de kayıtlı ayarı kullanır.

```bash
docker compose exec -T app /findaso track --term "notizen" --country AT --locale de-DE --every 24h --lookup
```

### 34. Otomatik Lookup’ı kapat

Kelime takibi devam eder. Yeni ölçümlerde ayrıntı işi planlanmaz. Daha önce istenen işler iptal edilmez. `track` komutunu `--lookup` vermeden çalıştırmak da aynı seçimi yapar.

```bash
docker compose exec -T app /findaso track --term "notizen" --country AT --locale de-DE --every 24h --lookup=false
```

### 35. Elle yenileme iste

`4` takip kimliğidir. Geçerli ölçüm varsa onu döndürür, süre dolduysa yeni iş planlar. Önbelleği zorla geçmez.

```bash
docker compose exec -T app /findaso refresh 4
```

### 36. Kelime takibini duraklat

Yalnız zamanlanmış takiplerde çalışır. Önce `track` çalıştırın. Geçmişi korur ve ilerideki otomatik ölçümleri durdurur.

```bash
docker compose exec -T app /findaso pause 4
```

### 37. Kelime takibini sürdür

Kaydedilen aralık ve Lookup seçimiyle devam eder. Zamanı geçmişse yeni ölçüm yapılabilir. Test sonunda açık bırakmak istemiyorsanız tekrar `pause 4` çalıştırın.

```bash
docker compose exec -T app /findaso resume 4
```

#### Takibi kaldır

Etkin veya duraklatılmış takvimi tamamen kaldırmak için panelde **Kelime takibi → Takibi kaldır** seçin. [Yerel API](API.tr.md#arama-ve-kelime-takibi) ile aynı işlemi yapmak için önce `list` çıktısından kimliği doğrulayın. Örnekteki 4’ü kendi `watch_id` değerinizle değiştirin.

```bash
curl -sS -X DELETE "http://127.0.0.1:${FINDASO_PORT:-8080}/api/v1/watches/4" \
  -H 'X-FindASO: 1' -H 'Content-Type: application/json' -d '{}'
```

Gelecekteki düzenli ölçümler ve bu takvime bağlı otomatik Lookup kapanır. Arama tanımı, geçmiş ve önceden istenmiş işler korunur. Kaldırılmış bir takvimi yeniden oluşturmak için `track` kullanın. Takvim yoksa kaldırma isteği 404 döndürür.

### 38. Bağımsız uygulama takibini başlat veya sürdür

Uygulama bir kelimede görünmese de ayrıntılarını günlük kontrol eder. Bu takvim `track --lookup` seçiminden bağımsızdır.

```bash
docker compose exec -T app /findaso lookup-track 1110145109 --country AT --locale de-DE
```

### 39. Bağımsız uygulama takibini duraklat

Aynı kimlik, ülke ve dildeki bağımsız takvimi durdurur. Tekrar açmak için `lookup-track` kullanın. Lookup etkin kelime takiplerinden gelen işler devam edebilir.

```bash
docker compose exec -T app /findaso lookup-pause 1110145109 --country AT --locale de-DE
```

## Docker, yedek ve otomatik testler

### 40. Son uygulama günlüklerini oku

Son 50 satırı gösterir. Sürekli izlemek için `--tail 50` yerine `-f` kullanın. `Ctrl+C` yalnızca izlemeyi sonlandırır.

```bash
docker compose logs --tail 50 app
```

### 41. Yerel yedek al

Geçici PostgreSQL üzerinde tam geri yüklemeyi, tablo adlarını ve satır sayılarını, arşiv izinlerini ve tüm HTTP gövdelerinin bütünlüğünü denetler. Başarılıysa `backups/` dizinindeki yeni dosyanın yolunu yazdırır. Önceki yedekleri korur. Dosya bu makinede kalır. `/backups` için veritabanı boyutu artı 1 GiB, geçici geri yükleme için `/tmp` üzerinde veritabanı boyutunun %150’si artı 1,25 GiB boş alan aranır. Aynı konteynerde ikinci bir yedekleme başlatılamaz.

```bash
docker compose exec -T db sh /opt/findaso/backup.sh
```

### 42. Otomatik testleri çalıştır

Geçici PostgreSQL üzerinde biçim, derleme, vet, normal ve yarış durumu testlerini çalıştırır. Canlı Apple kotası tüketmez.

```bash
docker compose -f compose.test.yaml run --rm test
```

### 43. Gerçek süreli kota testlerini çalıştır

Sahte sağlayıcıyla hız sınırını ve 429 sonrası beklemeyi sınar. Yaklaşık bir dakika sürer.

```bash
docker compose -f compose.test.yaml run --rm -e FINDASO_TEST_REAL_WAIT=1 test go test -race -count=1 -v -run 'TestRiverTwentyPerMinute|TestRiverResumesAfterRealCooldown|TestConcurrentWorkersShare' ./internal/search
```

### 44. Yalnızca test ortamını kapat

`compose.test.yaml` ayrı test projesini seçer. Ana FindASO servisleri çalışmaya devam eder.

```bash
docker compose -f compose.test.yaml down
```

### 45. Uygulama işçilerini yeniden başlat

Veritabanını durdurmadan uygulamayı yeniden başlatır. İşçiler ve zamanlayıcı tekrar devreye girer.

```bash
docker compose restart app
```

### 46. Sistemi geçici olarak durdur

Uygulama ve veritabanı durur. Zamanlanmış işler sistem tekrar başlayana kadar çalışmaz. Kalıcı birimler korunur.

```bash
docker compose stop
```

### 47. Durdurulmuş sistemi yeniden başlat

Mevcut imajları kullanır. `run` komutunu Compose uygulama servisinde otomatik çalıştırır. Ayrıca ikinci bir `run` süreci başlatmayın.

```bash
docker compose up -d --wait
```

### 48. Yalnızca bakım sırasında şema geçişlerini uygula

Normal kurulumda `migrate` otomatik çalışır. Bu komut yetkili geçiş servisini ayrıca çalıştırır. Sadece bakım gerekiyorsa yedek aldıktan ve uygulama işçilerini durdurduktan sonra kullanın.

```bash
docker compose run --rm migrate
```

## Bekleyen işler, iptal ve manuel tekrar

Önce listeden `kind` ve `run_id` değerlerini birlikte seçin. Aşağıdaki 12 ve 27 örnek kimliklerdir. Yerlerine listeden aldığınız değerleri yazın. `river_job_id` komutlarda kullanılmaz.

### 49. Bekleyen işleri listele

Search ve Lookup işlerini birlikte gösterir. Boş kuyrukta `[]` döner. Çalışan işler de görünür. Yalnızca `cancellable=true` satırları iptal edilebilir.

```bash
docker compose exec -T app /findaso jobs
```

### 50. Yalnızca arama işlerini göster

Kelime, ülke, yerelleştirme ve otomatik Lookup tercihini inceleyin.

```bash
docker compose exec -T app /findaso jobs --kind search
```

### 51. Yalnızca Lookup işlerini göster

Grubun tüm kimlikleri `track_ids` alanındadır. Sonraki sayfayı almak için `--offset 20` kullanabilirsiniz.

```bash
docker compose exec -T app /findaso jobs --kind lookup --limit 20 --offset 0
```

### 52. Bekleyen aramayı iptal et

İlgili ölçümü iptal eder. Gelecekteki kelime takibi devam eder.

```bash
docker compose exec -T app /findaso cancel search 12
```

### 53. Bekleyen Lookup grubunu iptal et

Paylaşılan gruptaki tüm uygulamaları etkiler. Bağımsız takipleri kapatmaz.

```bash
docker compose exec -T app /findaso cancel lookup 27
```

### 54. İptal edilenleri görüntüle

İptal zamanını ve önceki deneme bilgilerini gösterir.

```bash
docker compose exec -T app /findaso jobs --state cancelled
```

### 55. Başarısız işleri görüntüle

Hata mesajı ve varsa `retried_by` alanı görünür. Bozuk yanıtlar da bu listededir. Otomatik tekrarını bekleyenler için `jobs` kullanın.

```bash
docker compose exec -T app /findaso jobs --state failed
```

### 56. Başarısız aramayı yeniden çalıştır

Ağ hatasında veya bozuk yanıtta yeni bir ölçüm açabilir. Tam gövde arşivlendikten sonra yarım kalan işlem aynı kayıttan sürer. Önceki Lookup tercihi geçerlidir.

```bash
docker compose exec -T app /findaso retry search 12
```

### 57. Başarısız Lookup işini yeniden çalıştır

Daha yeni bir sorguya devredilmemiş uygulamaları yeniden dener. Ortak kota ve 429 bekleme süresi geçerlidir.

```bash
docker compose exec -T app /findaso retry lookup 27
```

### 58. Son 20 ölçümü incele

Başarılılar dahil tüm durumlar gösterilir. Yeni deneme için `retry_of`, eski ölçümde `retried_by` alanlarına bakın. Yeni deneme de başarısız olursa yeni kimliği kullanın.

```bash
docker compose exec -T app /findaso jobs --state all --limit 20
```

## İzlenen uygulamalar

Bu beş örnekteki `track_id` değerlerini kendi uygulamalarınızın sayısal Apple kimlikleriyle değiştirin. Komutlar yerel veritabanıyla çalışır ve Apple kotası tüketmez.

### 59. Bir uygulamayı listeye ekle

Henüz arama sonuçlarında görünmeyen bir kimlik de eklenebilir. Aynı komut pasif bir kaydı tekrar etkinleştirir.

```bash
docker compose exec -T app /findaso apps add 1110145109
```

### 60. Uygulamaları topluca ekle

Kimlikleri virgülle ayırın. Tekrar eden kimlikler bir kez işlenir. Bir kimlik geçersizse liste değişmez.

```bash
docker compose exec -T app /findaso apps add 1110145109,389801252
```

### 61. İzlenen uygulamaları listele

Etkin kimlikleri, eklenme ve son durum değişikliği tarihlerini gösterir. Yerel gözlemde uygulama adı varsa `name` alanında görünür.

```bash
docker compose exec -T app /findaso apps list
```

### 62. Uygulamanın hangi kelimelerde göründüğünü incele

Etkin listedeki uygulamanın en az bir kez göründüğü her kelime, ülke ve dil için en son başarılı ölçümü verir. `position=null` ise uygulama son ölçümde dönen `result_count` sonuç arasında görülmemiştir. Önceki görünüm için `last_seen_position` ve `last_seen_at` alanlarına bakın. Etkin uygulama hiçbir aramada görülmediyse liste boştur. Liste dışındaki kimlikler için önce `apps add` gerekir. Henüz aranmamış kelimeler için otomatik sorgu başlatılmaz.

```bash
docker compose exec -T app /findaso apps rankings 1110145109
```

### 63. Uygulamayı takipten çıkar

Kayıt pasif olur. Arşiv ve kelime geçmişi korunur. Daha önce açtığınız `track` ve `lookup-track` takvimleri bağımsız çalışmaya devam eder.

```bash
docker compose exec -T app /findaso apps remove 1110145109
```

## Apple Ads popülerlik raporu

Panelde **İş kuyruğu → Apple Ads** sekmesinden kayıtlı raporları inceleyebilir veya arşivden yeniden işleyebilirsiniz. Yeni rapor için komutu Ads erişimi yapılandırılmış ana makinede çalıştırın.

### 64. Aylık sorguyu yerelde önizle

Apple'a bağlanmaz. `--month` için tamamlanmış bir ay seçin. Örnekte ABD mağazası için Kasım 2026 kullanılıyor.

```bash
docker compose exec -T app /findaso ads preview --country US --month 2026-11 --limit 5
```

### 65. Ana makinedeki Ads erişimini doğrula

İlk komut yerel profilleri gösterir. İkinci komut Apple'dan hesap yetkilerini okur. Gerekirse ikinci komuta `--ads-profile "Profil adı"` ekleyin. [Erişim kurulumu ve izinler](README.tr.md#apple-ads-aylık-popülerlik-raporu).

```bash
asc ads auth status --output json
```

```bash
asc ads auth discover --output json
```

### 66. Reklam hesabını seç

Aşağıdaki komutu Terminal'de çalıştırın ve yetkili olduğunuz v1 reklam hesabının sayısal `adAccountId` değerini girin. Birden çok Ads profili varsa önce `export ASC_ADS_PROFILE="Profil adı"` çalıştırın.

```bash
printf 'Apple Ads adAccountId > '
read -r ASC_ADS_AD_ACCOUNT_ID
export ASC_ADS_AD_ACCOUNT_ID
```

### 67. Beş satırlık ilk raporu iste

Komut ana makinede çalışır. `asc` tarafından üretilen belirteç Docker komutuna doğrudan iletilir. Belirteci kopyalamayın veya terminale yazdırmayın.

```bash
bash deploy/ads-popularity.sh --country US --month 2026-11 --limit 5
```

### 68. Bir kategori veya kelime için sorgula

Her komut tek sayfa ister. Sayfa boyutu en fazla 5.000 satırdır. `--offset` ile sonraki sayfayı seçebilirsiniz. Boş sonuç, kelimenin hiç aranmadığını göstermez.

```bash
bash deploy/ads-popularity.sh --country US --month 2026-11 --genre PRODUCTIVITY_UTILITIES --limit 20 --offset 0
```

```bash
bash deploy/ads-popularity.sh --country US --month 2026-11 --term "pdf scanner"
```

### 69. Son 20 raporun durumunu ve kota bilgisini oku

Kota bilgisi yanıt anına aittir. `null` ilgili başlığın okunamadığını gösterir. `ads_run_id` raporu, `attempt_id` HTTP arşivini tanımlar.

```bash
docker compose exec -T app /findaso ads list
```

### 70. Arşivdeki raporu aç veya doğrula

Örnekteki `1` yerine kendi `ads_run_id` değerinizi kullanın. İki komut da yerelden çalışır. Özgün yanıtı `raw ATTEMPT_ID` ile okuyabilirsiniz.

```bash
docker compose exec -T app /findaso ads results 1
```

```bash
docker compose exec -T app /findaso ads replay 1
```

### 71. Bu makinede FindASO profilini seç

Bu blok yalnızca profilin eriştiği tek bir v1 reklam hesabı varsa seçim yapar. Birden çok hesapta 66. adımdan devam edin. Özel anahtar veya belirteç yazdırılmaz.

```bash
export ASC_ADS_PROFILE=FindASO
ASC_ADS_AD_ACCOUNT_ID=$(asc ads auth discover --ads-profile "$ASC_ADS_PROFILE" --output json | jq -er 'if (.accounts | length) == 1 then .accounts[0].ad_account_id else error("Bir reklam hesabı seçin") end')
export ASC_ADS_AD_ACCOUNT_ID
```

### 72. Bir ülkenin aylık raporunu sayfa sayfa al

Hesap ve profil ayarlarından sonra tüm sayfaları almak için aşağıdaki komutu kullanın. `jq` gerekir. Son sayfayı toplam veya boş yanıt ile doğrular. Komut reklam oluşturmaz.

```bash
bash deploy/ads-sync.sh BR 2026-11
```

Tek sayfayı incelemek için aşağıdaki komutları kullanabilirsiniz.

Ay ve ülkeyi gerektiğinde değiştirin. 22 Aralık 2026'da ABD ve Türkiye için ilk sayfalar 5.000 satır içeriyordu. İkinci sayfa ABD'de 2.500, Türkiye'de 1.952 satır döndürdü. Bu gözlem başka ülkelerde veya aylarda farklı olabilir. Her sayfa ayrı kaydedilir. `jq` yalnızca terminaldeki çıktıyı kısaltır.

```bash
bash deploy/ads-popularity.sh --country US --month 2026-11 --limit 5000 | jq 'del(.rows)'
```

İlk sayfa doluysa sonraki sayfayı isteyin. Apple bu ölçümlerde toplam satır sayısını göndermedi. `total_count=null` sıfır anlamına gelmez.

```bash
bash deploy/ads-popularity.sh --country US --month 2026-11 --limit 5000 --offset 5000 | jq 'del(.rows)'
```

Aylık rapor her kategoride yaklaşık ilk 500 kelimeyi içerir. Raporda olmayan kelimenin puanı için aşağıdaki kelimeye özel sorguyu kullanın.

### Apple Ads oturumunu panelden gir

Kelimeye özel popülerliğin kendiliğinden güncellenmesi için oturumu bir kez panelden girin.

1. Tarayıcıda [Apple Ads](https://app-ads.apple.com) adresinde oturum açın. Geliştirici araçlarının Network sekmesinde bu adrese giden bir isteğin `Cookie` istek başlığının değerini kopyalayın.
2. Panelde **Ayarlar → Genel** bölümünü açın. **Apple Ads oturumu** bölümüne Apple uygulama kimliğini ve kopyaladığınız değeri girip **Oturumu kaydet** düğmesine basın.
3. Otomatik sorguya uygun kelime varsa ve Apple’ın bekleme süresi dolduysa servis ilk grubu bir dakika içinde kontrol eder. Başarılı yanıttan sonra **Son başarılı sorgu** zamanı görünür. Sorulacak kelime yoksa bölüm **henüz Apple’da denenmedi** yazar.

Arama listesine giren kelimeler için arama sonuçları beklenmez. Keşif dursa da popülerlik kontrolü sürer. Geçici bir hatada **Sonraki kontrol** 5 dakika sonrasına planlanır. Apple daha uzun bir süre bildirirse servis onu bekler. Otomatik kelime sorguları ve oturum kontrolleri Venezuela (`VE`) ve Yemen’i (`YE`) atlar. Bu ülkeler için aşağıdaki manuel komutu kullanabilirsiniz. Apple bu iki mağaza kodunu tekrarlanan sorgularda reddetti.

Oturumun süresi dolduğunda bölüm kırmızı **Süresi doldu** durumunu ve nedenini gösterir, menüdeki **Ayarlar** satırında `!` işareti ve diğer sayfaların üstünde uyarı çıkar. **Son sorgu** düğmesi ilgili raporu **İş kuyruğu → Apple Ads** sekmesinde açar. Yeni `Cookie` değerini aynı bölüme girin. **Oturumu sil** arka plan sorgularını durdurur, alınmış puanlar kalır. Durumu komut satırından görmek için:

```bash
curl -sS "http://127.0.0.1:${FINDASO_PORT:-8080}/api/v1/ads/session"
```

Aşağıdaki komut oturumu saklamadan tek seferlik sorgu yapar.

### İzlenen kelimelerin popülerliğini kelime kelime al

Bu komut Apple Ads web konsolunun anahtar kelime tablosundaki popülerlik değerini okur. Apple bu adresi belgelemez. Resmî erişim belirteciyle çalışmaz, kendi `app-ads.apple.com` oturumunuzu ister. Ayrıntı ve riskler için [Karar 005](README.tr.md) bölümüne bakın.

1. Reklam hesabınıza bağlı bir uygulamanın App Store kimliğini ayarlayın. Puanlar bu uygulamaya özel değildir, kimlik yalnızca isteğe bağlam sağlar.

```bash
export ASC_ADS_APP_ID=1234567890
```

2. Tarayıcıda [Apple Ads](https://app-ads.apple.com) adresinde oturum açın. Geliştirici araçlarının Network sekmesinde `app-ads.apple.com` adresine giden herhangi bir isteğin `Cookie` istek başlığının değerini panoya kopyalayın. Değeri dosyaya, komut satırına veya sohbete yapıştırmayın.

3. Ülkede izlediğiniz ve son 7 günde sorulmamış kelimeleri sorun. Aylık raporda bulunan kelimeler de sorulur ve daha yeni olan gözlem gösterilir. Komut en çok 5 istek yapar, her istekte en çok 100 kelime gönderir.

```bash
pbpaste | bash deploy/ads-keywords.sh BR
```

Belirli kelimeleri sormak için `--term` kullanın. Bir komutta en çok 100 kelime verilebilir.

```bash
pbpaste | bash deploy/ads-keywords.sh BR --term "bloco de notas" --term notas
```

Daha fazla kelime veya daha erken yenileme için `--watched --batches 10 --max-age 24h` gibi seçenekler ekleyin. `--max-age 0` izlenen tüm kelimeleri seçer. En az bir kelimeye yanıt geldiyse aynı istek 24 saat içinde yerel kayıttan okunur. Hiçbir kelimeye yanıt gelmediyse grup yeniden sorgulanabilir.

Her istek `ads list` içinde `kind=keywords` olarak görünür ve `ads results ADS_RUN_ID` ile okunur. `HTTP 401`, `403` veya yönlendirme oturumun sona erdiğini gösterir. `does not own app` hatası farklıdır: oturum geçerlidir ama oturumdaki Apple Ads hesabı o uygulamanın sahibi değildir. `ASC_ADS_APP_ID` değerini ve `app-ads.apple.com` sayfasının sağ üstünde seçili hesabı kontrol edin. Yeniden oturum açıp çerezi tekrar kopyalayın. `state=invalid` Apple’ın yanıt biçiminin beklenenden farklı olduğunu gösterir. Ham yanıt arşivdedir ve ayrıştırıcı düzeltildikten sonra `ads replay ADS_RUN_ID` ile yeniden işlenir. Panelde puan “Apple Ads · gün” etiketiyle, 5 değeri Apple’ın ölçüm tabanı olarak görünür.

## Yerel kelime üretimi

Yeni döngünün ilk aşamasını aşağıdaki örnekle çevrimdışı deneyebilirsiniz. İş, takip veya Apple isteği açılmaz. Örnek tam olarak 22 aday verir. `zeros` satırını kaldırırsanız 363 aday oluşur ve ilk 100'ü döner.

```bash
docker compose exec -T app /findaso loop preview <<'JSON'
{
  "country": "BR",
  "locale": "pt-BR",
  "apps": [
    {"track_id": 7, "title": "Calma mente", "subtitle": "Saúde", "description": ""}
  ],
  "zeros": ["saúde", "calma mente"],
  "scores": {"mente": 5}
}
JSON
```

Tek bir ülke ve dil için en fazla 1 MiB UTF-8 JSON verin. Her uygulamanın pozitif, benzersiz bir `track_id` değeri olmalıdır. Dil verilmezse mağazanın varsayılanı kullanılır. İsteğe bağlı `scores` yerelde bilinen puanları, `zeros` ise son geçerli aramasında sıfır uygulama dönen ve 30 günü dolmamış ifadeleri içerir. Zaman kontrolü ve veritabanından okuma bu komutun dışında kalır. Eksik puanları atlayabilir veya `null` verebilirsiniz.

İki sayfayı art arda görmek için aşağıdaki bloğu çalıştırın. Bu örnek, devam bilgisini okumak için makinedeki Python 3'ü kullanır.

```bash
veri='{"country":"BR","locale":"pt-BR","apps":[{"track_id":7,"title":"Calma mente","subtitle":"Saúde"}]}'
ilk=$(printf '%s\n' "$veri" | docker compose exec -T app /findaso loop preview --batch 3)
printf '%s\n' "$ilk"
konum=$(printf '%s\n' "$ilk" | python3 -c 'import sys,json; print(json.load(sys.stdin)["cursor"])')
printf '%s\n' "$veri" | docker compose exec -T app /findaso loop preview --batch 3 --cursor "$konum"
```

- `--batch` sayfa başına 1–500 aday seçer. Varsayılan 100'dür. `--steps` 1–5.000 inceleme seçer. Varsayılan 5.000'dir. Süre hedefi 100 ms'dir ve ziyaretler arasında kontrol edilir. Sözlük açma, indeksleme ve JSON yazma daha uzun sürebilir.
- `done` doğru olduğunda üretim biter. Boş sayfada bile `cursor` varsa **aynı girdiyi** vererek devam edin. Komut her çağrıda indeksi yeniden kurar. Değişen kaynak, puan veya sıfır listesiyle eski konum reddedilir.
- `source`, `words` ve `origins` ifadenin kaynağını, seçilen sözcükleri ve doğal eşleşmelerin uygulama, alan ve sıfırdan başlayan sözcük konumlarını verir. `support` doğal ifadelerde en güçlü alandaki, kombinasyonlarda seçilen sözcük dizisini üretebilen farklı uygulama sayısıdır. `apps` aynı uzunlukta aynı sorguya ulaşan bütün geçerli ayrımların uygulamalarını içerir.
- `inspected` incelenen doğal ifadeleri ve önekleri sayar. `pruned_zero` engelli, `too_long` uzun, `disjoint` ortak uygulaması bulunmayan dalları gösterir. Tek adımda birden çok dal atlanabilir. Sayaçlar her sayfada sıfırlanır. `zero` işaretli ifade önizlemede kalır ve uzatılmaz.

## Genel keşfi açma ve durdurma

**Kelime keşfi** ekranında her iki alanı Tümü bırakarak genel keşfi başlatın. Belirli bir pazar için ülke ve dil seçin. Veri yoksa başlangıç kelimesi girin. Etkin keşif varken **Durdur ve başlat** seçimi gerekir. Önceki ilerleme saklanır.

**Otomatik aramayı başlatın veya kaldığı yerden sürdürün.** Bu komut geçmiş ve yeni aramalardaki uygulamalar için gerçek Lookup ve ürün sayfası istekleri, üretilen yeni kelimeler için Search istekleri başlatabilir. Geçmiş aktarımı eksikse kendisi tamamlar. Ayar yeniden başlatmada korunur.

```bash
docker compose exec -T app /findaso loop enable
```

**Ayarı ve Brezilya'daki ilerlemeyi okuyun.** `enabled` genel anahtarı, `target` kayıtlı hedefi, `in_scope` sorgulanan pazarın bu hedefe dahil olup olmadığını belirtir. Durum komutundaki ülke ve dil sadece görüntülenen turu seçer.

```bash
docker compose exec -T app /findaso loop status --country BR --locale pt-BR --limit 20
```

`oldest_word_age_seconds` ve `oldest_first10_age_seconds` bekleme süreleridir. `new_page_jobs_per_search_24h` son 24 saatte başarılı arama başına açılan yeni ürün sayfası işlerini gösterir. Payda sıfırsa oran boştur.

**Genel keşfi durdurun.** Daha önce izin verilen istekler sonuçlanır. Manuel aramalar, takipler, paylaşılan işler ve Apple Ads oturumu kendi ayarlarıyla devam eder. Üretilen adaylar ve iş sırası saklanır.

```bash
docker compose exec -T app /findaso loop disable
```

## PostgreSQL'de keşif turu

Bu üç komut arşiv ve yerel hazırlık kuyruğuyla çalışır. Komutlar doğrudan istek göndermez. Yalnızca yerel deneme yaparken genel keşfi kapalı tutun.

**1. Geçmişi bağlayın.** İlk kurulumdan veya 028'e geçtikten sonra çalıştırın. Her sayfa en fazla 500 kaynak satırı tarar. `done` değeri `false` olursa aynı komut kaldığı yerden devam eder. Aktarım tamamlandıktan sonra yeni kaynaklar kayıt sırasında otomatik bağlanır.

```bash
docker compose exec -T app /findaso loop sync --pages 1000
```

**2. Brezilya için yerel turu ilerletin.** Ülke zorunludur. `--locale` verilmezse mağazanın varsayılan dili kullanılır. Her komut tek ülke ve dil ile sınırlıdır. `--pages` 1–1.000 adım, `--batch` 1–100 öğe alır. Örnekte 10 adım tamamlanınca durulur.

```bash
docker compose exec -T app /findaso loop step --country BR --locale pt-BR --pages 10 --batch 100
```

**3. Durumu ve ilk 20 kaydı okuyun.** Bu komut veri değiştirmez. Sadece özet için `--limit` seçeneğini kaldırın. `next_after` dönerse sonraki sayfada `--after` ile bu sayıyı kullanın. Tur numarası değişirse ilk sayfadan başlayın.

```bash
docker compose exec -T app /findaso loop status --country BR --locale pt-BR --limit 20
```

| Alan veya durum | Anlamı |
| --- | --- |
| `enabled: false` | Otomatik tarama kapalı. Yerel komutlar çalışır. |
| `synced` | Geçmiş aktarımının tamamlanma durumu |
| `incoming` | Sonraki tur için kaynak veya süresi dolan gerekli bir engel var |
| `idle` | Bu ülke ve dil için henüz açılmış tur yok |
| `apps` | Uygulama metinleri ve alt başlıklar işleniyor |
| `history` | Geçmiş aramalar bağlanıyor |
| `generate` | Sınırlı sayıda yeni aday hazırlanıyor |
| `complete` | Tur bitti. Yeni kaynak geldiğinde tekrar `step` kullanılabilir. |
| `pending_groups` | Geçmiş aktarımı dahil ilk 10 kontrolünü bekleyen arama sayısı |
| `pending_background` | Arka planda ayrıntısı beklenen farklı uygulama sayısı |
| `oldest_pending_at` | Bekleyen en eski uygulama kontrolünün başlangıç zamanı |
| `missing_lookups` / `missing_subtitles` | Kontrolü tamamlanmış ancak ilgili bilgisi doğrulanamamış uygulama sayıları |
| `pending_first10` | Öncelikli ayrıntı işi bekleyen farklı uygulama sayısı. Bu işler aramayı ve tur kapanışını bekletmez. |
| `wait_reason=results` | Daha uzun ifadelere geçmeden önce bu uzunluktaki aramaların sonuçları gerekiyor |
| `wait_reason=recheck` | Daha kısa bir aramanın güncel sonucu yeniden değerlendiriliyor |
| `wait_reason=window` | 500 adaylık bekleme alanı doldu |
| `ready` | Geçerli bir arşiv sonucu yok, yerel aday hazır |
| `shared` | Arama sonucu bekleniyor. `owner=loop` yalnız döngüye ait işi, `owner=shared` ortak işi gösterir. |
| `reused` | Arşivden dolu sonuç kullanılıyor |
| `zero` | Boş sonuç geçerli, `retry_at` bu engelin bitiş zamanı |
| `expired` | Eski boş arama ancak yeniden gerekirse değerlendirilir |
| `deferred` | Engel değişince bu aday ayrıldı. Uygunsa tekrar sıraya alınır. |
| `failed` | Başarısız ölçüm kaydı var. Boş sonuç kanıtı sayılmaz. |

`wait_reason` boşken aynı `step` komutuyla ilerleyebilirsiniz. `results` veya `window` görülürse sonuç gelene kadar komutu sürekli çalıştırmayın. Genel keşif açıksa hazır adaylar otomatik aranır. Kapalıysa yerel adım arşivdeki güncel sonuçları kullanır.

## Otomatik kelime keşfi

Her `discover` komutunda `--app` ile **tek bir Apple uygulama kimliği** verin. Örneklerde Apple’ın Notlar uygulaması kullanılır. Kendi uygulamanız için `1110145109` yerine `apps list` çıktısındaki `track_id` değerini yazın. Eksik, sıfır, negatif, virgülle ayrılmış veya tekrarlanan kimlikler reddedilir. Yeni keşif başlatmak için uygulama izleme listesinde etkin olmalıdır.

```bash
docker compose exec -T app /findaso apps list
```

Önizlemelerde `--limit` veya `--unlimited` kullanabilirsiniz. Sürekli keşifte her pazara tur başına 10 yeni arama ayrılır.

### 73. Uygulamaya özel önerileri önizle

Bu komut iş oluşturmaz. Yerel Lookup kaydı eksikse `missing_title=true` görünür. İlk tarama seçilen kimliğin başlığını ve açıklamasını alır. `has_description=true` açıklamanın işlenebildiğini gösterir. Yerel Ads verisi bulunmayan ülkelerde de aday üretilebilir.

```bash
docker compose exec -T app /findaso discover preview --app 1110145109 --country US --locale en-US --limit 10
```

Brezilya mağazasında yerel kayıtlardan üretilebilen tüm uygun adayları görmek için aşağıdaki komutu kullanın. Panel önizlemesi en fazla ilk 100 adayı gösterir.

```bash
docker compose exec -T app /findaso discover preview --app 1110145109 --country BR --locale pt-BR --unlimited
```

Türkiye için yalnızca açıklamadan gelen adayları görmek üzere aşağıdaki komutu kullanın. `jq` ilk 50 adayın içinden açıklama kaynaklı olanları seçer. Başlıkta da bulunan ifadeler başlık altında gösterilir.

```bash
docker compose exec -T app /findaso discover preview --app 1110145109 --country TR --locale tr --limit 50 \
  | jq '.candidates[] | select(.reason == "description" or .reason == "description_ads") | {term, reason, score}'
```

### 74. Sürekli keşifleri listele

`discover once` ve `discover enable` kaldırıldı. [Başlatma örneği](API.tr.md#kelime-keşfi) üzerinden tek uygulama veya tüm uygulamalarla başlayabilirsiniz.

```bash
curl -sS 'http://127.0.0.1:8080/api/v1/discoveries?limit=20&offset=0'
```

### 75. Uygulama geçmişi

`history` için `--limit` 1–1000 arasında bir sayfa boyutudur. Varsayılan 10’dur. `--offset` atlanacak kayıt sayısını belirtir ve varsayılanı 0’dır. Geçmişte `--unlimited` kullanılamaz. Panel ölçümleri 50’şer kayıt halinde gösterir.

```bash
docker compose exec -T app /findaso discover history --app 1110145109 --country US --locale en-US --limit 50
```

```bash
docker compose exec -T app /findaso discover history --app 1110145109 --country TR --locale tr --limit 50
```

Brezilya için en yeni 50 ölçümü ve ardından gelen 50 ölçümü ayrı ayrı okuyabilirsiniz.

```bash
docker compose exec -T app /findaso discover history --app 1110145109 --country BR --locale pt-BR --limit 50 --offset 0
```

```bash
docker compose exec -T app /findaso discover history --app 1110145109 --country BR --locale pt-BR --limit 50 --offset 50
```

`track_id` hedef uygulamayı, `position` bu uygulamanın sırasını gösterir. Başarılı ölçümde boş sıra, uygulamanın dönen sonuçlar içinde görülmediği anlamına gelir. `score` ülke popülerliğidir. Puan yoksa `null` kalır. `ads_month` ve `ads_run_id` kaynak raporu gösterir.

| `reason` | Kelimenin kaynağı |
|---|---|
| `title` | Uygulama başlığı |
| `title_ads` | Hem başlıkta hem yerel Ads raporunda geçen ifade |
| `description` | Seçilen ülke ve dildeki uygulama açıklaması |
| `description_ads` | Hem açıklamada hem yerel Ads raporunda geçen ifade |
| `related_ads` | Başlıkla anlamlı bir kelime paylaşan Ads sorgusu |

### 76. Duraklatma ve devam

**Kelime keşfi → Keşifler** listesinden durdurun, devam edin veya silin. [API](API.tr.md#kelime-keşfi) üzerinden aynı kayıt kimliği ve güncel sürümü kullanın. `discover disable` yalnız eski planları kapsar.
