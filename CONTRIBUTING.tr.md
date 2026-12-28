# FindASO’ya katkıda bulunma

[English](CONTRIBUTING.md) · **Türkçe**

Önce [kurulum rehberini](README.tr.md) ve [geliştirme kurallarını](AGENTS.tr.md) okuyun. Katkılar [lisansın](LICENSE) özellikle 3. maddesine ve [davranış kurallarına](CODE_OF_CONDUCT.tr.md) tabidir. Türkçe veya İngilizce yazabilirsiniz.

## Değişikliği seçin

Önce mevcut bildirimleri arayın. Hatalar için sorunu tekrarlayan en küçük örneği paylaşın. Kapsamlı bir özellik geliştirmeden önce iş akışını ve beklediğiniz sonucu anlatın. Hassas konular için [güvenlik politikasını](SECURITY.tr.md) izleyin.

Depoyu çatallayın, bir dal oluşturun ve her değişiklik isteğini tek bir konuya ayırın. Hata düzeltmelerine aynı hatanın tekrarını yakalayan bir test ekleyin. Yönergeleri veya arayüz metinlerini değiştirirken İngilizce ve Türkçeyi birlikte güncelleyin.

## Kontrolleri çalıştırın

Docker ve Compose v2 kullanın. Go kontrollerini proje kökünden çalıştırın.

```sh
docker compose -f compose.test.yaml run --rm test
```

Tam test için Node.js 24 kurun ve yerel 8098 portunu boş bırakın. Aşağıdaki komutlar Go kontrollerini, Chromium panel testlerini, yedek doğrulamasını ve veritabanı performans ölçümünü içerir.

```sh
npm --prefix web ci --ignore-scripts
(cd web && ./node_modules/.bin/playwright install chromium)
sh deploy/test-release.sh local
docker compose -f compose.test.yaml down
```

Linux’ta tarayıcı kütüphaneleri eksikse proje kökünden `(cd web && ./node_modules/.bin/playwright install --with-deps chromium)` komutunu çalıştırın. Mac’e özgü değişiklikler için [Mac test rehberini](MACOS.tr.md) izleyin. CI, Linux üzerinde Go, tarayıcı ve yedek kontrollerini çalıştırır. Performans ölçümünü ve Mac testlerini ayrıca çalıştırın.

## Değişiklik isteğini açmadan önce

- Yerel HTTP örnekleri ve geçici PostgreSQL kullanın. Testlerde gerçek hesapları, arşivlenmiş yanıtları veya canlı verileri kullanmayın.
- Özgün yanıtları ve geçmişi koruyun. Şema değiştiğinde eski sürümle ve kuyrukta bekleyen işlerle uyumluluğu açıklayın.
- Farkı çerezler, erişim anahtarları, özel kimlikler ve yanlışlıkla eklenen yedekler açısından inceleyin. Ekran görüntülerinde kurgusal örnekler kullanın.
- Kullanıcıya etkisini, çalıştırılan kontrolleri ve kalan eksikleri yazın. İmzalama ve yayın işlemlerini proje yöneticisine bırakın.
