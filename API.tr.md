# FindASO yerel HTTP API’si

[English](API.md) · **Türkçe**

[Kurulumdan](README.tr.md#docker-compose-ile-başlatma) sonra [yönetim paneli](http://127.0.0.1:8080) ve API aynı Go sürecinde çalışır. Oturum açma yoktur. Compose yalnızca `127.0.0.1` adresine port açar. `localhost` da kullanılabilir. Bu portu ağa veya internete açmayın.

Anahtar kelimeler küçük harfle kaydedilir. Arama, takip, keşif ve Ads raporlarındaki `term` alanı bu yazımı kullanır. Türkçe için `IŞIK` → `ışık`, Brezilya Portekizcesi için `PSICÓLOGO` → `psicólogo` olur. Ham HTTP yanıtları ve uygulama başlıkları özgün haliyle saklanır.

## İlk istek

Örnekleri aynı terminalde çalıştırın. Farklı bir port seçtiyseniz `FINDASO_PORT` değerini Compose’u başlatırken kullandığınız değere ayarlayın.

```sh
api="http://127.0.0.1:${FINDASO_PORT:-8080}/api/v1"
curl -sS "$api/dashboard"
```

Bu istek yalnızca yerel kayıtları okur. Boş kurulumda yanıt aşağıdaki gibidir.

```json
{
  "counts": {"apps": 0, "searches": 0, "keywords": 0, "ranks": 0, "ads": 0, "countries": 0},
  "countries": [],
  "recent": [],
  "apps": [],
  "lookup_targets": []
}
```

## Arama başlat ve sonucunu oku

`POST` ve `DELETE` isteklerinde `X-FindASO: 1` ve `Content-Type: application/json` başlıklarını gönderin. Alan gerekmiyorsa gövde olarak `{}` kullanın. Tarayıcı istekleri panelle aynı protokol, adres ve porttan gelmelidir.

Bu örnek Türkiye mağazasında Türkçe tek arama yapar. Geçerli bir yanıt veya bekleyen iş yoksa Apple’a istek gönderilebilir. Search, Lookup ve yeniden denemeler dakikada 20 istek sınırını paylaşır.

```sh
curl -sS "$api/searches" \
  -H 'X-FindASO: 1' -H 'Content-Type: application/json' \
  -d '{"term":"fatura takip","country":"TR","locale":"tr","lookup":false}'
```

API sonuçları beklemeden ölçüm kimliğini verir. Örnek bir yanıt şöyledir.

```json
{"requested_lookup":false,"auto_lookup":false,"watch_id":4,"run_id":12,"source":"queued"}
```

`source` değeri `queued` ise iş bekliyor veya işleniyordur. `cache` ve `archive` saklanan ölçümü gösterir. Aşağıdaki kimlikleri kendi yanıtınızdaki `run_id` ve `watch_id` ile değiştirin.

```sh
curl -sS "$api/searches/12"
curl -sS "$api/watches/4/history?limit=5"
```

`state` değeri `queued` veya `processing` ise ilk okuma isteğini daha sonra tekrarlayın. `done` olduğunda `result_count` ölçülen, `returned_count` yanıttaki uygulama sayısıdır. `results` tüm sıraları içerir. `failed`, `invalid` ve `cancelled` durumlarını sıfır sonuç olarak yorumlamayın.

Her sonuçtaki `icon` alanı, o arama sırasında kaydedilmiş uygulama simgesinin HTTPS adresidir. Kullanılabilir adres yoksa `null` döner. Bu alan için yeni bir Lookup isteği yapılmaz.

Başarılı bir ölçümü Apple’a gitmeden arşivdeki gövdeyle doğrulayabilirsiniz.

```sh
curl -sS "$api/searches/12/replay" \
  -H 'X-FindASO: 1' -H 'Content-Type: application/json' -d '{}'
```

## Yollar ve alanlar

Yolların başına `/api/v1` eklenir. Süslü parantez içindeki kimlikler pozitif tam sayıdır. Alanları `GET` için sorgu dizesinde, `POST` için JSON nesnesinde gönderin. Mağaza seçimi gereken her yerde `country` zorunludur. `locale` belirtilmezse mağazanın varsayılan dili kullanılır.

### Genel bakış

| Yöntem ve yol | Yanıt |
|---|---|
| `GET /dashboard` | Sayaçlar, ülkelere göre başarılı arama sayıları, son 100 başarılı arama, izlenen uygulamalar ve etkin günlük Lookup planları |
| `GET /dashboard/first-seen` | İzlenen uygulamaların arşivde ilk göründüğü sonuçlar ve son 24 saatlik verim. `track_id` tabloyu tek uygulamaya sınırlar, özeti değiştirmez. |
| `GET /status` | Kuyruklar, son başarı, 429 sayısı, ortak kota beklemesi ve disk durumu |
| `GET /locales` | Mağazalar, varsayılan dil ve desteklenen ek diller |

`GET /status` içinde `live` HTTP servisinin yanıt verdiğini gösterir. `workers.river_started_at` çalışan River örneğinin başlangıcı, `workers.last_schedule_at` son başarılı zamanlama anıdır. `workers.ready` ancak River başladıysa ve son başarı bir dakikadan eski değilse doğru olur. `disk_report_age_seconds` dosyanın yaşını saniye cinsinden gösterir. Dosya tarihi bilinmiyorsa değer `null` olur. `disk_paused` doğru olduğunda yeni dış istekler ve yerel genel keşif üretimi disk koruması nedeniyle ertelenir. Zamanlayıcı ve alınmış yanıtların işlenmesi devam eder.

`build_id` Docker imajına giren uygulama kaynaklarının SHA-256 kimliğidir. Derleme kimliği verilmeyen yerel ikili dosyada `null` döner. `schema_version` uygulanmış son geçişin üç basamaklı numarasıdır. `restore_verified_at` son tamamlanmış yerel geri yükleme denemesinin UTC zamanıdır. `restore_verification` için `verified` başarılı doğrulama kaydı, `missing` henüz kaydedilmemiş, `invalid` bozuk kayıt, `unavailable` bilgiye erişilemiyor anlamına gelir. Son üç durumda zaman `null` döner. Bu kayıt harici yedek durumunu göstermez.

`counts.keywords` ülke ve diller arasında aynı kelimeyi bir kez sayar. `counts.ads` raporlardaki satır sayısıdır. Uygulama özetlerinde eski `best_*` alanları kaldırıldı. Her `apps[]` kaydında aşağıdaki üç sayaç aynı `keyword_key` değerini ülke ve diller arasında bir kez sayar. Eşleşme yoksa değer sıfırdır.

| Alan | Sayılan kelimeler |
|---|---|
| `tracked_keywords` | Aynı ülke ve dilde düzenli takibi açık olan ve uygulamanın en az bir kez göründüğü kelimeler |
| `ranked_keywords` | En az bir ülke ve dildeki son başarılı aramada uygulamanın göründüğü kelimeler |
| `top_10_keywords` | Bu aramalardan en az birinde uygulamanın 1–10 arasında yer aldığı kelimeler |

Ölçümler yanıt alınma zamanına göre sıralanır. Başarılı boş yanıt o mağazanın önceki sırasını geçersiz kılar. Bekleyen veya başarısız işler sıralamayı değiştirmez. Tek seferlik aramalar ve keşifler de sıralamaya dahildir. Bir takibi durdurmak arşivdeki sıralamayı silmez.

`apps[].keywords` önceki anlamını korur ve uygulamanın şimdiye kadar göründüğü kelime, ülke ve dil birleşimlerini sayar. `market_country` ve `market_locale` görüntülenen uygulama bilgilerinin ait olduğu mağazayı belirtir. Kayıt yoksa ikisi de `null` olur.

<a id="ilk-kez-bulundu"></a>

### İlk kez bulundu

```sh
curl -sS "$api/dashboard/first-seen?limit=10&offset=0&sort=-received_at"
```

`/watches` ile aynı sıra, popülerlik ve zorluk filtrelerini kabul eder. Filtreler ilk sıraya, güncel popülerliğe ve ilk zorluğa uygulanır. `total` eşleşme sayısıdır. Son 24 saat özeti aynı kalır.

`items` şu anda izlenen uygulamaların tüm başarılı arama geçmişindeki ilk eşleşmeleridir. Aynı kelime farklı ülke veya etkin dilde ayrı sayılır. Birleştirilen aramaların ortak kimliği kullanılır. `run_id` ilk sonuca bağlanır. `received_at` ve `position` o yanıtın zamanı ve ilk sırasıdır. `first_top10_at` ilk 10’a giriş zamanıdır, hiç girmediyse `null` döner. `popularity_score` kelimenin o ülkedeki en son kayıtlı popülerliği, `difficulty_score` o ilk arama için hesaplanan zorluktur. Eksik puanlar `null` kalır. `total` sayfalamadan önceki toplamdır. `limit` 1–100 (varsayılan 10), `offset` en az 0. `sort` için `received_at`, `position`, `first_top10_at`, `popularity_score` veya `difficulty_score` kullanın. Başına eksi koyunca azalan sırada gelir. Varsayılan `-received_at`.

`stats` değerleri `as_of` anında biten son 24 saati kapsar. `new_keywords` ilk kez başarılı arama sonucu alınan kelime, ülke ve dil üçlülerini sayar. Geçerli boş yanıt dahildir. `matches` ilk kez görünen uygulama eşleşmelerini, `top10` ilk kez ilk 10’a girenleri sayar. Aynı gün içinde önce 11. sonra 6. olan uygulama iki ayrı ölçüte de girer. `requests` ortak kotada yanıtı kaydedilen tüm Search, Lookup ve ürün sayfası denemelerini, hata ve tekrarlar dahil sayar. Ads, AI, önbellek ve yerel yeniden işleme bu sayıya girmez. `matches_per_100` ve `top10_per_100` her 100 fiziksel isteğe düşen eşleşme sayılarıdır. İstek yoksa ikisi de `null` olur. Bir arama birden fazla uygulamayı bulabildiğinden değer 100’ü aşabilir.

### Arama ve kelime takibi

| Yöntem ve yol | Alanlar ve davranış |
|---|---|
| `POST /searches` | `term` ve `country` zorunlu. İsteğe bağlı `locale`, `lookup` (varsayılan `false`) ve `every_hours` |
| `GET /search-receipts/{key}` | Toplu aramadaki tek gönderimin onayını arar. İşin bitmesini beklemez |
| `GET /searches/{run_id}` | Durum ve kayıtlı sıralamanın tamamı |
| `POST /searches/{run_id}/lookup` | Başarılı aramadaki tüm uygulamalar için ayrıntı ister |
| `POST /searches/{run_id}/subtitles` | Son 24 saat içindeki başarılı aramanın ilk onunda puanı değiştirebilecek eksik alt başlıkları ister. Boş JSON nesnesi gönderin. Yanıt `queued` ve `shared` sayılarını içerir. Eski ölçüm için 409 döner |
| `POST /searches/{run_id}/replay` | Arşivden işler veya tamamlanmış ölçümü doğrular |
| `GET /watches` | Tek seferlik aramalar dahil tüm tanımlar, takip durumu, son ölçüm kimliği ve `hidden_from_searches` |
| `GET /watches/{watch_id}/history` | Ölçümler ve HTTP denemeleri. `limit` 1–1000, varsayılan 50 |
| `POST /watches/{watch_id}/refresh` | Geçerli ölçümü kullanır veya yeni ölçüm ister |
| `POST /watches/{watch_id}/pause` | Düzenli takibi duraklatır |
| `POST /watches/{watch_id}/resume` | Düzenli takibi sürdürür |
| `DELETE /watches/{watch_id}` | Etkin veya duraklatılmış takvimi kaldırır ve otomatik Lookup’ı kapatır |
| `DELETE /watches/{watch_id}/listing` | Yalnızca bu kelime, ülke ve dil satırını arama listesinden ve hızlı aramadan kaldırır |

Paneldeki **Takip et** eylemi satırın `term`, `country` ve `locale` değerleriyle `every_hours=24`, `lookup=false` ve `start_only=true` gönderir. İsteğe bağlı `start_only` takvim oluşturulurken etkin veya duraklatılmış bir takip varsa ayarları korur ve HTTP 409 döndürür. Bu seçenek tek seferlik aramada geçersizdir. Arama sonucu, sıralamalar ve görünüm geçmişindeki `interval_seconds` güncel takvimi gösterir. Sıfır ise takip yoktur.

`every_hours` yoksa veya 0 ise tek arama yapılır. 24–8760 arasında tam sayı vermek takibi başlatır veya günceller. `POST /searches` ve `GET /searches/{run_id}` artık `limit` kabul etmez. Eski istemciler bu parametreyi kaldırmalıdır. Yeni bir aramada Apple’dan 200 sonuç istenir. `lookup` değeri `true` ise dönen tüm uygulamaların ayrıntıları istenir.

### Toplu arama

Arama ve takip için `term` en az iki Unicode harf veya ondalık rakam içermelidir. Boşluklar, noktalama ve birleştirici işaretler sayılmaz. Geçersiz bir terim `400` döndürür. Liste filtrelerinde tek karakterle arama yapılabilir.

Panel virgülle ayrılmış ifadeleri tekilleştirir ve kısa olanları atlar. Her kelime için ayrı `POST /searches` gönderir. `every_hours` sıfır veya eksik olduğunda isteğe bağlı `Idempotency-Key` başlığına yeni bir UUIDv4 verilebilir. Tekrar denemede aynı anahtar, küçük harfe dönüştürülmüş aynı terim, aynı ülke, etkin yerelleştirme ve Lookup seçimi kullanılmalı. Aynı gönderim eşzamanlı gelse bile ilk onay döner. Önceki iş iptal edilmiş olsa bile ikinci bir iş oluşturulmaz. Başka bir gönderim için yeni bir kimlik üretin. Aynı kimlikle farklı içerik 409, hatalı kimlik, yinelenen başlık veya düzenli takip için kimlik kullanımı 400 döndürür.

Yanıt kaybolursa `GET /search-receipts/{key}` ile kontrol edin. `found=true` olduğunda `term`, `country`, `locale`, `lookup` ve `run_id` alanları kaydedilen gönderimi gösterir. İşin sonucunu `GET /searches/{run_id}` verir. `found=false` anında ilk işlem hâlâ sürüyor olabilir. Yeniden denemek için aynı anahtarı kullanın. Kimlik verilmeyen isteklerde mevcut önbellek ve ortak iş kuralları geçerlidir.

### Arama geçmişi

`scheduled_at` plan saatidir. Tamamlanan aramaların ölçüm saati `received_at` alanındadır. Geçmişte `attempts[].status` boşsa denemeye henüz kayıtlı yanıt gelmemiştir. Sıfırsa HTTP durumu alınamadan ağ hatası oluşmuştur. Bir HTTP durumu ile birlikte dolu `error_message` varsa gövde eksik olabilir. Panel sabit açıklamalar kullanır. Kaydı bulunan denemenin arşivi `GET /raw/{attempt_id}` ile indirilebilir.

`DELETE /watches/{watch_id}/listing` işlemi `hidden_from_searches=true` döndürür. Tekrarlandığında aynı sonucu verir. Bulunmayan veya birleştirilmiş kimlikler için 404 döner. Tanım `GET /watches` içinde kalır. Düzenli takip, işler, sıralamalar ve arşiv korunur. Aynı kelime, ülke ve dil için tek seferlik `POST /searches` çağrısı mevcut sonucu kullansa bile satırı yeniden görünür yapar.

**Zorluk puanı** arama, takip, sıralama ve keşif geçmişi satırlarında ve `GET /searches/{run_id}` yanıtının kökünde `difficulty_score` alanıdır. Puan 0 ile 100 arasında tek bir tam sayıdır. İlk on rakibin gözlenen rekabet puanları eşit ağırlıkla ortalanır, sonuç yuvarlanır. Düşük değer daha az rekabeti gösterir. Yetersiz veri veya henüz tamamlanmayan hesaplama için null döner. Panel bu alanı gösterir ve sıralar. Aşağıdaki eski alanlar API uyumluluğu için korunur.

**Zorluk v2** için `GET /searches/{run_id}` yanıtında `scoring` yerel hesaplamanın beklediğini, `subtitle_window` veri ekleme süresini ve `subtitle_jobs` toplam, bekleyen ve doğrulanamayan ürün sayfası sayılarını verir. `difficulty` hesaplanana kadar null, ardından alt ve üst sınırları, ilk 11 için `rivals` dizisini, `titles`, `covered`, `distinct`, `signal` ve hedef uygulama hariç sonuçları (`excluding`) içeren nesnedir. `formula` ile `scored_at` hesaplama sürümü ve zamanıdır. `rivals[].subtitle` için null bilinmeyen, boş metin doğrulanmış boş alandır. `subtitle_at` gözlem anı, `subtitle_attempt` ise indirilebilir ham kayıttır. `scoring` veya `subtitle_jobs.pending` sürdükçe ayrıntı yeniden okunabilir.

Arama, geçmiş, sıralama ve keşif geçmişi listelerinde `difficulty`, `difficulty_max`, `top1_difficulty`, `top1_max` doğrudan sayısal alanlardır. Aynı çiftler ayrıntıda `difficulty` nesnesinin içindedir. Ölçüm yetersizse dört alan da null döner. `GET /apps/{id}/rankings` ilk 10’daki uygulama için ayrıca `excluding_self` döndürür. `opportunity` mevcut popülerliğe bağlıdır ve eksik puanlarda null kalır. [Hesaplama ve veri kapsamı](README.tr.md#kelime-zorluğu-v2).

Takibi kaldırmak için önce `GET /watches` ile doğru `watch_id` değerini bulun. Örnekteki 4’ü kendi kimliğinizle değiştirin.

```sh
curl -sS -X DELETE "$api/watches/4" \
  -H 'X-FindASO: 1' -H 'Content-Type: application/json' -d '{}'
```

Kelime tanımı `GET /watches` içinde `interval_seconds=0`, `active=false`, `auto_lookup=false` ve `next_at=null` ile kalır. Kuyruğa girmiş ölçümler, önceden istenmiş Lookup işlemleri ve geçmiş korunur. Takvim yoksa, kaldırılmışsa veya kimlik başka bir tanımla birleştirilmişse işlem 404 döndürür. Yeniden takip için aynı kelime, ülke ve dille `POST /searches` çağrısında `every_hours` gönderin.

### Filtreli kelime aramaları

Seçeneksiz `GET /watches` eski dizi yanıtını korur. Sorgu parametresi verdiğinizde `{"total":0,"items":[]}` biçiminde sayfalı yanıt döner.

```bash
curl -sS "$api/watches?view=search&source=automatic&country=BR&locale=pt-BR&q=notas&sort=-popularity_score&limit=20&offset=0"
```

| Parametre | Davranış |
| --- | --- |
| `view` | `search` varsayılandır. `tracking` gizlenmiş olanlar dahil takvimli kayıtları getirir. `quick` yalnız ölçümü olan aramaların kısa bilgisini verir. Arama ve hızlı arama gizlenenleri ve eski tek karakterli kayıtları dışarıda bırakır. |
| `source` | `all`, `manual` veya `automatic`. Sonuncusu tek uygulama ve genel keşfi birleştirir. |
| `country`, `locale` | Ülke ve dil ayrı ayrı veya birlikte kullanılabilir. İkisi seçilmişse dilin o ülkede desteklenmesi gerekir. |
| `track_id` | İzlenen uygulamanın pozitif Apple kimliği. Yalnız bu uygulamanın son başarılı aramada bulunduğu satırları döndürür. `unknown_rank=true` ile bulunmadığı satırları döndürür. |
| `min_rank`, `max_rank` | Sıra, 1–200 tam sayı. |
| `min_popularity`, `max_popularity` | Popülerlik, 0–100 tam sayı. 5 puan gerçek ölçümdür. |
| `min_difficulty`, `max_difficulty` | Zorluk, 0–100 tam sayı. |
| `unknown_rank`, `unknown_popularity`, `unknown_difficulty` | `true` yalnızca ilgili değeri olmayan kayıtları getirir. Aynı ölçünün alt veya üst sınırıyla birlikte kullanılamaz. Varsayılan `false`. |
| `q`, `exact` | `q` metin içinde arar. `exact` ülke ve dille birlikte tek kelime tanımını bulur. İkisi birlikte verilmez. Her biri en fazla 1024 bayttır. |
| `sort` | `watch_id`, `position`, `popularity_score`, `difficulty_score`, `interval_seconds` veya `next_at`. Azalan sıra için başına `-` ekleyin. Varsayılan `-watch_id` değeridir. Eşitlikte büyük kimlik önce gelir. Eksik değerler sondadır. |
| `limit`, `offset` | Sayfa boyutu 1–100 arasında, varsayılan 20. Başlangıç konumu varsayılan 0. Sıralama sayfa seçilmeden önce uygulanır. |

Sınırlar dahildir. Birden fazla koşul birlikte, sayfalamadan önce uygulanır. Alt sınır üst sınırı aşamaz. Örneğin `GET /watches?view=search&max_rank=10&min_popularity=30&max_difficulty=25&sort=-popularity_score`. Sayısal sınırlar eksik değerleri dışarıda bırakır.

Tam satırdaki `position`, ilgili ülke ve dilde en son başarılı yanıtta şu anda izlenen uygulamalar arasındaki en iyi sıradır. `track_id` seçildiğinde bu uygulamanın kendi sırası gösterilir ve sıra filtresi ile sıralama buna göre çalışır. `rank_app_name` ve `rank_app_id` (metin) bu uygulamayı belirtir. Eşleşme yoksa üçü de `null` olur. Bekleyen ve başarısız istekler bu sırayı değiştirmez. Tam satırdaki `difficulty_missing_subtitles`, puanın dayandığı ilk on sonuçta alt başlığı henüz doğrulanamayan uygulamaları sayar. Doğrulanmış boş alt başlık eksik sayılmaz.

Tam satırdaki `sources` listesi `manual`, `app` ve `loop` kaynaklarından birden fazlasını içerebilir. Kanıtı olmayan eski satırlar boş listeyle yalnızca `all` altında yer alır. Bir satır sayfada bir kez döner. `total` tüm eşleşmelerin sayısıdır. Hızlı aramada yalnızca dönen sayfanın boyutudur. `view=tracking` ve `exact` birlikte kullanıldığında takip formu için kısaltılmış satır döner.

### Genel keşif

```bash
curl -sS "$api/discovery-loop?country=BR&locale=pt-BR"
```

`GET /discovery-loop` yerel ilerlemeyi okur. Varsayılan ülke US, varsayılan dil seçilen mağazanın dilidir. `enabled` genel anahtarı, `target` kaydedilen hedefi, `in_scope` görüntülenen ülke ve dilin hedefe dahil olup olmadığını gösterir. `in_scope`, keşif kapalıyken de hedefe göre hesaplanır. Keşif açıkken kapsam dışındaki pazarın `wait_reason` değeri `outside_target` olur. `needs_seed` geçmiş aktarımı tamamlanınca hedeflenen tek pazarda uygulama verisi yoksa doğrudur. GET hedefi değiştirmez. `generation` mağazanın tur numarası, `word_count` mevcut ifade uzunluğu, `stage` işlem aşaması, `wait_reason` varsa bekleme nedeni, `updated_at` son güncelleme zamanıdır.

- `searched` turda fiziksel arama denemesi yapılan benzersiz kelimeleri, `reused` arşivden karşılanan adayları sayar. `zero` sonuçsuz, `failed` başarısız adayları gösterir. Bu sayılar birbiriyle örtüşebilir.
- `pending_first10`, `pending_background` ve `pending_groups` bekleyen ayrıntıları ve grupları verir. 032 ile bu işler arama ve tur kapanışından bağımsız ilerler. `missing_lookups` ve `missing_subtitles` eksik bilgileri sayar. `oldest_pending_at` en eski bekleyen ayrıntının zamanıdır.
- `next_round_words` sonraki tura hazır yeni sözcüklerin benzersiz sayısıdır. Eski kayıtlar nedeniyle hesaplanamıyorsa `null` döner. `oldest_word_at` varsa en eski bekleyen sözcüğün zamanıdır.

- `oldest_word_age_seconds` ve `oldest_first10_age_seconds` bekleyen sözcük ile öncelikli ayrıntının bilinen en uzun bekleme süresini saniyeyle gösterir. Bekleyen kayıt yoksa veya süre bilinmiyorsa `null` döner. 038 öncesi sözcükler için eldeki son yayın zamanı esas alınır.
- `completed_searches_24h` mağazadaki başarılı aramaları, `new_page_jobs_24h` genel keşfin açtığı benzersiz ürün sayfası işlerini sayar. `new_page_jobs_per_search_24h` ikinci sayının ilkine oranıdır. Arama yoksa `null` döner. Önceki turdan iş gelebileceği için bu değer son 24 saatin iş yükünü gösterir.

`POST /discovery-loop` eski genel kapsamı `enabled` ile yönetir. `target` verilirse etkin kapsamla eşleşmesi gerekir. Başka bir keşfe geçiş için `/discoveries` kullanın.

Genel keşfi durdurmak için aşağıdaki komutu kullanın.

```bash
curl -sS "$api/discovery-loop" -H 'X-FindASO: 1' -H 'Content-Type: application/json' --data '{"enabled":false}'
```

### Uygulamalar, Lookup ve geçmiş

| Yöntem ve yol | Alanlar ve davranış |
|---|---|
| `POST /apps/find` | `{"name":"Notes","country":"AT","locale":"en-GB"}` Seçili pazarda adla arama. Her öğede metin olarak `track_id`, `name`, `artist` ve varsa `icon` döner. Ortak Apple kotasını kullanır, yanıtları arşivler ve başarılı sonuçları en az 24 saat yeniden kullanır. Seçimi kaydetmek için ayrıca `/apps` çağrılır. |
| `GET /apps` | Etkin kişisel liste |
| `POST /apps` | `{"ids":[1110145109,389801252]}` uygulamaları listeye ekler veya yeniden etkinleştirir |
| `DELETE /apps/{track_id}` | Uygulamayı pasif yapar, keşif planlarını durdurur. Geçmiş ve bağımsız takipler korunur |
| `GET /apps/{track_id}/rankings` | İzlenen uygulamanın kelime, ülke ve dil başına son sırası ve varsa popülerliği |
| `GET /apps/{track_id}/ranks` | Liste üyeliğinden bağımsız görünüm geçmişi. `country`, `locale`, `q` ve `/watches` ile aynı sıra, popülerlik ve zorluk filtreleri tüm geçmişe uygulanır. En yeni eşleşmeler döner. `limit` 1–1000, varsayılan 50 |
| `GET /apps/{track_id}/detail` | Seçilen mağazada kayıtlı son Lookup ayrıntısı, yoksa Search gözlemi |
| `GET /apps/{track_id}/changes` | Seçilen mağazada Lookup geçmişi. `watch` ile bir Search takibini, `field` ile bir alanı seçebilirsiniz |
| `POST /apps/{track_id}/lookup/once` | Seçilen mağaza için tek seferlik ayrıntı isteği |
| `POST /apps/{track_id}/lookup/track` | Seçilen mağaza için günlük ayrıntı takibi başlatır veya sürdürür |
| `POST /apps/{track_id}/lookup/pause` | Seçilen mağazada günlük ayrıntı takibini duraklatır |
| `GET /lookups/{lookup_run_id}` | Ayrıntı grubunun durumu, denemeleri ve dönen uygulama kimlikleri |
| `POST /lookups/{lookup_run_id}/replay` | Grubu arşivden yeniden işler veya doğrular |

`track_id` Apple’ın uygulama kimliğidir. `position=null` uygulamanın son başarılı ölçümde dönen sonuçlar arasında görülmediğini belirtir. Uygulamanın mağazadan kaldırıldığı sonucuna varılamaz.

Örneğin Avusturya mağazasındaki Almanca Lookup kayıtlarından fiyat geçmişini okuyabilirsiniz.

```sh
curl -sS "$api/apps/1110145109/changes?country=AT&locale=de-DE&field=price"
```

### Kelime keşfi

Her kurulumda bir etkin keşif vardır. `GET /discoveries?limit=20&offset=0` listeyi, `GET /discoveries/{id}` bir kaydı `items` ve `total` ile döndürür. Liste `app_id`, `min_progress`, `max_progress`, `min_results`, `max_results` ve `sort=-results` veya `sort=progress` ile sorgulanabilir. `GET /discoveries/{id}/results` sayfalama ve kelime filtreleri ile `position`, `popularity_score`, `difficulty_score` ve `received_at` sıralamasını destekler. Eksi işareti azalan sırayı seçer.

`POST /discoveries` için `app_id` alanını atlayarak tüm uygulamaları, `country` ve `locale` alanlarını birlikte atlayarak tüm pazarları seçin. Eski `once` ve `enable` istekleri geçiş hatası döndürür. Bu istek izlenen uygulama için sürekli keşfi başlatır. İsteği göndermeden önce Notlar uygulamasının kimliğini (`1110145109`) kendi uygulamanızın kimliğiyle değiştirin.

```bash
rid=$(uuidgen | tr '[:upper:]' '[:lower:]')
curl -sS "$api/discoveries" -H 'X-FindASO: 1' -H 'Content-Type: application/json' \
  --data "{\"request_id\":\"$rid\",\"app_id\":1110145109,\"country\":\"BR\",\"locale\":\"pt-BR\"}"
```

`POST /discoveries/{id}/pause`, `POST /discoveries/{id}/resume` ve `DELETE /discoveries/{id}` için gövdede `request_id` ve güncel `revision` gönderin. Her işlemde yeni UUID kullanın. Aynı isteği tekrarlarken aynı kimliği koruyun. 409 durumunda listeyi yeniden okuyun. Kullanıcı geçişi onaylarsa başlatma veya devam isteğine etkin kaydın `stop_id` ve `stop_revision` değerlerini ekleyin. Silme arama geçmişini etkilemez.

#### Eski uygulama kayıtları

| Yöntem ve yol | Alanlar ve davranış |
|---|---|
| `GET /apps/{track_id}/keyword-suggestions?country=BR&locale=pt-BR` | Yerel uygulama adı (`name`), başlık (`title`) ve alt başlıktan (`subtitle`) en fazla üçer öneri. Eksik alanlar boş dizi döner. Dış istek yapmaz. |
| `GET /apps/{track_id}/discovery/list` | Uygulamanın tüm planları |
| `GET /apps/{track_id}/discovery/preview` | Yerel adaylar. `limit` 1–2147483647, varsayılan 10 |
| `GET /apps/{track_id}/discovery/history` | `/watches` ile aynı sıra, popülerlik ve zorluk filtrelerine ek olarak `min_discovery`, `max_discovery` (0–100) ve `unknown_discovery` kabul eder. Sıra bu uygulamaya aittir. En yeni ölçümler önce gelir. `limit` 1–1000, varsayılan 10. `offset` sıfırdan başlar. Tarama sürerken sabit sayfalama için `offset` yerine son görülen `run_id` değerini `before` olarak gönderin |
| `POST /apps/{track_id}/discovery/disable` | Eski planı devre dışı bırakır. Sürekli keşif için aşağıdaki kimlik tabanlı yolları kullanın. |

`history` içindeki `run_id` ve `original_state` ilk arama işini gösterir. `result_run_id` aynı zincirdeki son geçerli ölçümdür. Henüz geçerli ölçüm yoksa son denemenin kimliğidir. `state`, `scheduled_at`, `position` ve `result_count` bu işe aittir. `received_at` yalnızca geçerli ölçümler için doludur. Varsayılan sıra bu zamanı, ölçüm yoksa `discovered_at` değerini kullanır. `before` için ilk işin `run_id` değerini kullanın.

Numaralı sayfalar için `GET /jobs` ve `GET /apps/{track_id}/discovery/history` isteklerinde `paged=true` gönderin. Yanıt `{"total":123,"items":[...]}` biçimindedir. `total` filtrelenmiş kayıtların sayısıdır. `offset` sayfa dışındaysa `items` boş döner, toplam korunur. Parametre yoksa veya `false` ise eski dizi yanıtı korunur.

Keşif geçmişinde numaralı sayfalar için `offset=(sayfa-1)×limit` kullanın. Varsayılan tarih sırasıyla gezerken ilk sayfanın ilk satırındaki `run_id` değerini sonraki isteklere `anchor` olarak ekleyebilirsiniz. Bu satır dahildir ve daha yeni sonuçlar toplamı veya satırları kaydırmaz. Yeni sonuçları görmek için ilk sayfayı `anchor` olmadan alın. Bekleyen bir iş tamamlandığında ölçüm zamanı değişebilir ve satır sıralamada yer değiştirebilir. Panel kronolojik sırada gezinirken sonraki sayfalarda önceki sayfanın son kaydını da ister. Toplam veya bilinen sayfa sınırı değişirse ilk sayfayı yeniden açar. `anchor` özel sıralamayla, `before` numaralı sayfalarla kullanılamaz.

Geçmişte isteğe bağlı `sort` alanı `discovery_score`, `popularity_score`, `difficulty_score`, `difficulty`, `top1_difficulty`, `opportunity`, `position`, `received_at` veya `scheduled_at` olabilir. Azalan sıra için başına eksi koyun (örneğin `sort=-popularity_score`). Eksik değerler sonda kalır. Sıralama sayfalamadan önce uygulanır. Özel sıralamada `offset` kullanın. `before` yalnızca varsayılan kronolojik sırada geçerlidir. Ölçümler değiştikçe sıralanmış sayfalar kayabilir.

Önizleme ve uygulama geçmişi yerel arşivden okunabilir.

```sh
curl -sS "$api/apps/1110145109/discovery/list"
curl -sS "$api/apps/1110145109/discovery/history?country=BR&locale=pt-BR&limit=50&offset=0"
```

### OpenRouter ayarları ve AI önerileri

| Yöntem ve yol | Alanlar ve davranış |
|---|---|
| `GET /settings/openrouter` | `storage`, `configured` ve `model` döner. Kayıt durumu model erişimini doğrulamaz. Anahtar hiçbir yanıta eklenmez. |
| `GET /settings/openrouter/models` | Seri başına tek metin modeli döner. `id`, `name`, `input_usd_per_million` ve `output_usd_per_million` alanlarını içerir. Ücretler 1 milyon token başına USD cinsindendir. Giriş ve ardından çıkış fiyatına göre sıralanır. Anahtar göndermez. |
| `POST /settings/openrouter` | İlk kayıtta `model` ve `api_key` zorunludur. Yalnızca modeli değiştirmek için `api_key` alanını atlayın. Model biçimi `sağlayıcı/model` şeklindedir. |
| `DELETE /settings/openrouter` | Kayıtlı anahtarı kaldırır ve planlarda `use_ai` değerini kapatır. Mevcut adaylar ve arşiv korunur. |
| `POST /apps/{track_id}/discovery/ai` | `country` ve isteğe bağlı `locale` alır. Yerel Lookup başlığı varsa öneri üretimini planlar veya mevcut işi döndürür. Sıralama taraması başlatmaz. |
| `GET /apps/{track_id}/discovery/preview?country=BR&locale=pt-BR&ai=true` | Kayıtlı önerileri ve varsa `ai` durumunu okur. Model çağrısı yapmaz. |

Sürekli keşifte `ai=true` yalnızca tek uygulama için geçerlidir. Model ücretli olabilir. Ayarlardaki `revision` değerini `ai_revision` olarak gönderin. Model veya anahtar değişirse eski yetkiyle çağrı yapılmaz.

`ai.state` alanı `disabled`, `none`, `queued`, `fetching`, `processing`, `done` veya `failed` olabilir. İş sürerken önizlemeyi tekrar okuyun. `count` yanıt işlenirken kabul edilen yeni kelime sayısıdır. Üst sınır 100'dür. Seçilen uygulamanın tüm mağazalardaki bilinen sorguları, adayları, geçmiş AI önerileri ve hedefin yerel tahminleri hariç tutulur. Sonradan taranan kelimeler önizlemede ayrıca elenir. Başarılı AI yanıtından sonra sadece yeni AI adayları gösterilir. Tam önizleme için `ai=true&limit=100` kullanın. `error` hata kodunu taşır. Plan bir model hatasında yerel keşfe devam eder. Adaylardaki `sources` alanında `ai:sağlayıcı/model #iş_kimliği` üretim kaydını belirtir.

### Popülerlik kaynağı

Kelime, sıralama ve keşif geçmişinde `popularity_score` Apple Ads’in ülke genelinde 1–100 arasında ölçtüğü popülerliği gösterir. `popularity_source` kaynağı gösterir.

| `popularity_source` | Anlamı |
|---|---|
| `report` | Aylık Search Term Popularity raporundaki `searchPopularity1to100`. `popularity_month` rapor ayıdır |
| `keyword` | Kelimeye özel Apple Ads sorgusu. `popularity_observed_at` yanıtın alındığı an, `popularity_month` o anın UTC ayıdır. 5 değeri Apple’ın ölçüm tabanıdır |
| `null` | Kayıtlı gözlem yok |

En yeni gözlem seçilir. Aynı ayda rapor önceliklidir. `popularity_run_id` her iki durumda `GET /ads/{ads_run_id}` ile açılır. Puan bulunmadığında API `null` döndürür. `popularity_status` alanı `measured`, `unscored`, `not_listed` veya `unknown` olabilir. `not_listed` ve `popularity_coverage_month` yalnızca eksiksiz aylık rapordan türetilir. Keşif önizlemesi yalnızca aylık raporu kullanır ve ölçümü `score` ile `ads_month` alanlarında sunar. Geçmişteki `score` keşif anını korur. `discovery_score` önerilerin öncelik puanıdır. Eski `astro_*` alanları kaldırıldı.

### İşler, Apple Ads ve arşiv

| Yöntem ve yol | Alanlar ve davranış |
|---|---|
| `GET /jobs` | `min_attempts` ve `max_attempts` HTTP deneme sayısını sayfalamadan önce süzer. İki sınır da dahildir ve 0–2147483647 aralığında tam sayı kabul eder. `kind` için `all` (varsayılan), `search`, `lookup`. `state` için `pending` (varsayılan), `failed`, `cancelled`, `all`. `limit` 1–200, varsayılan 50. `offset` sıfırdan başlar. `sort` için `http_attempts`, `run_id` veya `scheduled_at` kullanın. Azalan sıra için başına eksi koyun (örneğin `sort=-http_attempts`) |
| `POST /jobs/{kind}/{run_id}/cancel` | `cancellable=true` olan işi iptal eder. Lookup grubundaki tüm uygulamalar etkilenir |
| `POST /jobs/{kind}/{run_id}/retry` | Başarısız işi tekrar dener. Apple’a yeni istek gönderebilir |
| `GET /ads` | Son 20 kayıt ve yanıt alındığındaki kota bilgileri. `kind` alanı `report` veya `keywords` olur |
| `GET /ads/{ads_run_id}` | Kayıtlı rapor ve satırları. `keywords` kaydında `query.terms` sorulan kelimeleri, `rows` ise `country`, `term`, `score`, `observed_at` alanlarını içerir |
| `POST /ads/{ads_run_id}/replay` | Raporu arşivden yeniden işler veya doğrular |
| `GET /ads/session` | Kelime sorgusu için kayıtlı Apple Ads oturumunun durumu. `state` `none`, `active` veya `expired` olur. `storage=false` ise bu kurulum oturum saklayamaz. `app_id`, `saved_at`, `checked_at` (son başarılı sorgu), `expired_at`, `next_at`, `last_run_id` ve `last_error` (`http_401`, `sign_in_page`, `no_owned_app`, `no_answer`, `invalid`, `network`, `busy`, `failed`, `unreadable` gibi sabit kodlar) döner. Çerez hiçbir zaman dönmez |
| `POST /ads/session` | `app_id` ve `cookie` (app-ads.apple.com isteğinin `Cookie` başlığının değeri, gövde sınırı nedeniyle yaklaşık 30.000 bayta kadar) alır, önceki oturumun yerine şifreli saklar ve durumu döndürür. Sorulacak izlenen kelime varsa servis ilk sorguyu bir dakika içinde yapar. Yoksa oturum denenmeden `active` kalır ve `checked_at` boş döner |
| `DELETE /ads/session` | Kayıtlı oturumu siler ve arka plan sorgularını durdurur. Alınmış puanlar kalır |
| `POST /ads/session/measurement` | `{"enabled":true}` ile bir defalık boşta kalma testini başlatır. `{"enabled":false}` ile durdurur. Süren teste yeniden başlatma komutu vermek adımları sıfırlamaz. Etkin bir kayıt gerekir. Güncel oturum durumunu döndürür |
| `GET /raw/{attempt_id}` | Özgün HTTP gövdesini dosya olarak indirir. İçerik güvenilmeyen dış veridir |

İptal ve tekrar için iş listesindeki `kind` (`search` veya `lookup`) ile `run_id` değerlerini birlikte kullanın. `river_job_id` kuyruk kaydına aittir.

`GET /ads/session` yanıtındaki `health` alanı `none`, `active`, `retry`, `suspected` veya `expired` olabilir. İki ardışık HTML 503 yanıtı `suspected` uyarısı verir. Bu sırada `state` etkin kalır. `age_seconds` kayıttan beri geçen süreyi, `failures` ardışık başarısız denemeleri, `html_503s` bunların sonundaki ardışık HTML 503 sayısını gösterir. MCP `system_status` yanıtında `ads_session_health` ve `ads_session_failures` bulunur.

`measurement_minutes` sıradaki hedef dakikadır. 0 ise ölçüm kapalıdır. `measurement_started_at` son testin başlangıcıdır. `history` aynı kayıtlı oturuma ait son altı çağrı ve son beş zamanlı kontrolü tekrarsız döndürür. Satırlarda `run_id`, `started_at`, `http_status`, `row_count`, `terms` (sayı), `probe`, `measurement_minutes` (hedef dışıysa null) ve `gap_seconds` (önceki başarılı yanıttan beri geçen saniye, önceki başarı yoksa null) bulunur. Bir hata sonrası yeniden denemeyi boşta kalma ölçümü olarak yorumlamayın.

`next_at` popülerlik işçisinin bir sonraki yerel kontrol zamanıdır. Yeni kelimeler arama listesine kaydedilince işleme alınabilir. Keşif kapalıyken de devam eder. Bekleyen olağan iş yoksa son başarılı web yanıtından 10 dakika sonra ilk uygun turda tek kelimelik popülerlik yenilemesi yapılır. En eski doğrudan puandan başlanır. Son 24 saatte tek başına yanıtlananlar atlanır. Bu çağrılar `history` içinde `probe=true` ve `measurement_minutes=null` ile görünür. Boşta kalma testi açıkken testin seçtiği aralık uygulanır.

Etkin Apple Ads oturumunda bir hata olduğunda `next_at` 5 dakika sonrasına veya Apple daha uzun bir bekleme bildirdiyse o sürenin sonuna ayarlanır. Otomatik kelime sorguları ve oturum kontrolleri `VE` ve `YE` mağazalarını atlar. Manuel sorgular her iki mağaza için de açık kalır.

Yeni Ads raporu yalnızca [Ads erişimi yapılandırılmış ana makinede](KOMUTLAR.md#apple-ads-popülerlik-raporu) `deploy/ads-popularity.sh` ile, kelimeye özel sorgu `deploy/ads-keywords.sh` ile alınır. API’ye anahtar veya erişim belirteci göndermeyin. Oturum çerezi yalnızca `POST /ads/session` ile verilir.

## Hatalar

Başarılı yanıtlar HTTP 200 ve JSON döndürür. Ham indirme `application/octet-stream` kullanır. Hata yanıtında `error` alanı bulunur. Panel bilinen doğrulama mesajlarını seçili dilde gösterir. HTTP yanıtı, paneldeki dil tercihinden bağımsız olarak Türkçe metin içerebilir. İstemcide işlemin sonucunu HTTP durum koduna göre değerlendirin.

| HTTP | Anlamı |
|---|---|
| 400 | Geçersiz kimlik, değer, bilinmeyen veya yinelenen alan |
| 403 | Yerel erişim denetimi başarısız veya `X-FindASO` eksik |
| 404 / 405 | Yol veya kayıt bulunamadı / yöntem desteklenmiyor |
| 409 | İşin durumu, takip aralığı veya mevcut plan işlemi engelliyor |
| 413 / 415 | Gövde 32 KiB sınırını aşıyor / içerik türü JSON değil |
| 500 / 504 | Sunucu hatası / zaman aşımı |
