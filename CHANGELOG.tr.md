# Değişiklik günlüğü

[English](CHANGELOG.md) · **Türkçe**

## v1.0.2

- Mac’te WebKit’in kelime eklemeyi ve diğer kayıt işlemlerini engellemesine yol açan hata düzeltildi. Yerel sunucu başka kaynaklardan gelen istekleri reddetmeye devam ediyor.
- Mac paketleme testi artık Apple’a istek göndermeden paketlenen panelden bir kelime ekliyor ve aramanın kuyruğa alındığını geçici veritabanında doğruluyor.

## v1.0.1

- Aday üretimi tüm kategorilerde ortak uygulama metinlerine ve farklı geliştiricilerin başlıklarından alınan kanıta dayanır.
- Örneklerde kurgu veriler kullanılır. Salt okunur zorluk karşılaştırması desteklenen tüm ülke ve dil çiftlerini kabul eder.

## v1.0.0

Apple Silicon ve Docker Compose için ilk kararlı sürüm.

### İsim değişikliği

- OpenASO’nun yeni adı FindASO. Mevcut kurulumunuzu başlatmadan önce [geçiş adımlarını](README.tr.md#openasodan-geçiş) inceleyin. Lisans koşulları aynı kaldı.

### Özellikler

- App Store anahtar kelimelerini ülkeye ve dile göre arayın ve izleyin. Sıralama, popülerlik ve zorluk değerlerini karşılaştırın.
- Tek bir uygulama veya tüm uygulamalar için sürekli keşif başlatın. Panelde keşfi duraklatın, sürdürün ve sonuçları inceleyin.
- Docker Compose veya bağımsız Apple Silicon uygulamasında Türkçe ya da İngilizce kurulum rehberini kullanın. Yerel MCP ile Claude veya Codex bağlayın.

### Güvenlik ve bakım

- Go bağımlılıkları güncellendi. `golang.org/x/net` sürümü `v0.64.0` oldu.
- Katkı ve güvenlik rehberleri, GitHub bildirim formları, değişiklik isteği şablonu, CI kontrolleri ve Dependabot yapılandırması eklendi.
