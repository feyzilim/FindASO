# Güvenlik politikası

[English](SECURITY.md) · **Türkçe**

## Güvenlik açığını gizli olarak bildirin

GitHub’daki asıl proje deposunda **Security → Advisories → Report a vulnerability** yolunu izleyin. Bu düğme yoksa **Soru** formuyla yöneticiden [özel bildirimi](https://docs.github.com/en/code-security/how-tos/report-and-fix-vulnerabilities/configure-vulnerability-reporting/configure-for-a-repository) etkinleştirmesini isteyin. Herkese açık istekte yalnızca iletişim kanalı talep edin. Ayrıntıları paylaşmak için özel kanalın açılmasını bekleyin.

Özel raporda etkilenen sürümü, Docker veya Mac kurulumunu, işletim sistemini, beklenen davranışı, gözlenen etkiyi ve kurgusal verilerle en kısa tekrarlama adımlarını belirtin. Panel, MCP veya arşiv gibi hangi bileşenin etkilendiğini yazın. Sorunu eski bir sürümde gördüyseniz yeniden deneyemeseniz bile sürümünü ekleyin.

Apple Ads çerezi, OpenRouter anahtarı, veritabanı yedeği, özel anahtar, tarayıcı ağ kaydı veya filtrelenmemiş günlük eklemeyin. Paylaşılmış bir erişim bilgisini sağlayıcısında geçersiz kılın ve yerel kaydı yenileyin.

## Kurulumunuzu koruyun

- Panel ve API erişimini yerel cihazla sınırlayın. Docker panelinde oturum açma ekranı yoktur. 8080 portunu veya PostgreSQL’i ağa açmayın.
- Yalnızca güvendiğiniz yerel MCP istemcilerini bağlayın. İşlemleri onaylamadan önce seçilen uygulamayı, pazarı, dış istekleri ve maliyeti kontrol edin.
- Yedekleri ve ham yanıtları gizli tutun. Bunları Git’e veya paylaşılan klasörlere eklemeyin.

Genel kurulum ve kullanım soruları için [destek rehberine](SUPPORT.tr.md) bakın.
