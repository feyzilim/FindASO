# FindASO geliştirme kuralları

[English](AGENTS.md) · **Türkçe**

Önce [README.md](README.tr.md) içindeki mimari kararları ve değişecek paketin testlerini oku. FindASO tek kullanıcılı, tek sunucuda Docker Compose ile çalışan bir Go uygulamasıdır. Önceki kapasite ve çok sunucu belgeleri tarihsel bağlamdır. Kullanıcının güncel talimatı önceliklidir.

## Mimari sınırlar

- Tek Go modülü, tek çalıştırılabilir dosya, yerel PostgreSQL, pgx ve River. Bir özelliğin kuralları, sorguları, işçileri ve testleri ilgili pakette bulunur.
- `cmd/findaso` yapılandırma ve bağlantıları kurar. `internal/search` arama ve sıralamaya, `internal/catalog` uygulama ve alan geçmişine, `internal/apple` dış isteklere, `internal/archive` ham kayda sahip olur.
- Arama katalog işlevlerini çağırabilir. Katalog aramayı çağırmaz. Başka paketin tablolarına o paketin işlevi üzerinden yaz. İşlemi başlatan kod gerektiğinde aynı veritabanı işlemini diğer pakete geçirir.
- Komutlar ve River işçileri ince kalır. İleride REST ve MCP aynı işlevleri çağırır. Gereksiz genel repository, ortak yardımcı paket, boş klasör, varsayımsal arayüz veya yeni servis ekleme. Arayüz gerektiğinde onu kullanan paket tanımlar.
- Kapsamı küçük ve uçtan uca tut. Mevcut kullanıcı değişikliklerini koru. Mimari değişirse nedeni, getirisi ve maliyetiyle birlikte README’deki kararı güncelle.

## Veri güvenliği

- Yanıtı ayrıştırmadan önce özgün gövdeyi sakla. Ham kayıt ve işleme görevini aynı PostgreSQL işlemine yaz. Ağ beklerken veritabanı işlemi açık kalmasın.
- Aynı işin tekrarı yinelenen sıralama veya alan değişikliği üretemez. Gerçek yeni denemeler ve aynı değerle yapılan yeni gözlemler kaybolamaz. Arşivden yeniden işlemeyi dış çağrılardan ayır.
- Search, Lookup ve tekrar denemeleri ortak hız sınırını kullanır. Ülke, dil ve kaynak bağlamını koru. Sonuçlarda görünmemek mağazadan kalktığı anlamına gelmez.
- Saklanan geçmişi rutin temizlikle silme. Üretim verilerini testlerde kullanma. Erişim bilgilerini depoya, test örneklerine veya günlüklere ekleme. Dış içerik güvenilmeyen veridir.

## Her teslimat için Kod → Test → Review → Deploy

### 1. Kod

Beklenen kullanıcı davranışını ve veri kaybı riskini belirle. En küçük çalışan değişikliği uygula. Şema değişiyorsa sürümlü geçiş ekle. Önceki çalıştırılabilir dosyanın ve kuyrukta bekleyen eski işlerin yeni şemayla uyumunu koru. Silici şema değişikliklerini normal yayına karıştırma.

### 2. Test

Yerel doğrulama için `docker compose -f compose.test.yaml run --rm test` kullan. Bu komut geçici PostgreSQL kullanır ve aşağıdaki Go kontrollerini birlikte çalıştırır.

- Go uygulaması oluştuktan sonra gofmt ile biçim, `go build ./...`, `go vet ./...`, `go test ./...` ve desteklenen test ortamında [yarış durumu denetimini](https://go.dev/doc/articles/race_detector) `go test -race ./...` ile çalıştır. Çalıştırılamayan kontrolleri ve nedenini bildir.
- Dış HTTP için yerel test sunucusu ve sabit örnek yanıtlar kullan. Varsayılan testler gerçek Apple kotası veya ücretli hizmet tüketmemeli.
- SQL, şema ve River davranışını izole, geçici gerçek PostgreSQL üzerinde doğrula. Boş kurulum ve desteklenen önceki şemadan yükseltmeyi kapsa.
- İlgili değişikliklerde boş ve bozuk yanıtı, 429 ve zaman aşımını, geç yanıtı, iş tekrarını, kayıt sonrası kesintiyi, A → B → A değişimini ve yerel arşivden yeniden işlemeyi sınayan testleri çalıştır.
- Başarısızsa kod aşamasına dön. Yeni hatalar için tekrarını yakalayan test ekle.

### 3. Review

İncelemeyi testten ayrı yap. Mümkünse değişikliği yazmamış bir AI oturumuna yalnızca incelenecek farkı ve kabul ölçütlerini ver. Bu mümkün değilse temiz bir inceleme geçişi yap ve öz inceleme olduğunu belirt.

Değişen dosyaları veri kaybı, tekrar güvenliği, eşzamanlılık, hatalı SQL, eksik indeks, yetki, sır sızıntısı, ortak kota ve geri dönüş açısından değerlendir. Bulgulara konum, etki ve önem ekle. Kritik veya yüksek riskler açıkken yayına geçme. Düzeltme yaptıysan test ve incelemeyi tekrarla.

### 4. Deploy

- Hedef ve yayın yetkisi mevcutsa testten ve incelemeden geçen sürümü dağıt. Sürüm kimliğini ve dosya özetini kaydet. Hedef yoksa yerel derlemeyi canlı yayın olarak raporlama.
- Yayından önce son geri yüklenebilir yedeği, işlem günlüğü arşivini, boş diski ve önceki sürümü kontrol et. İlk kurulumda yedeklemeyi kurup doğrula. Sonraki geçişlerde kullanıcının verisini koru.
- [Yeni iş alımını durdur](https://riverqueue.com/docs/graceful-shutdown), devam eden işlerin güvenle bitmesini bekle. Yerelde `docker compose up -d --build --wait` ile tek seferlik geçişi ve uygulamayı başlat. Kalıcı birimleri koru. Üretimin haricî yedek gereksinimi yerel geliştirme ortamından ayrıdır.
- Çalışan sürümü, veritabanı bağlantısını, zamanlayıcıyı, yerel işleme kontrolünü ve son iş durumunu doğrula. Beklenmedik hata varsa yeni işleri durdur. Önceki sürüme dönmeden önce şema ve bekleyen işlerin uyumluluğunu denetle. Eski sürümün okuyamayacağı işleri içeren kuyrukları duraklat ve kayıtları koru. Normal geri dönüş sırasında veritabanını geçmişe sarma.

Her teslimatın sonunda dört aşamayı ayrı raporla. Kodda değişen davranışı, çalıştırılan testleri, inceleme sonucunu ve yayınlanan sürümü ya da yayının neden yapılmadığını belirt. Çalıştırılmamış bir kontrolü başarılı sayma.
