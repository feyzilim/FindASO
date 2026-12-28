# Çevrimdışı sözcük sözlükleri

[English](README.md) · **Türkçe**

[Japonca ve Çince](https://github.com/unicode-org/icu/blob/release-77-1/icu4c/source/data/brkitr/dictionaries/cjdict.txt) ile [Tayca](https://github.com/unicode-org/icu/blob/release-77-1/icu4c/source/data/brkitr/dictionaries/thaidict.txt) sözlükleri Unicode ICU `release-77-1` sürümünden alındı. Özgün dosyalar bildirimleriyle birlikte `gzip -n -9 -c` ile sıkıştırıldı. Kaynaktaki [lisans](https://github.com/unicode-org/icu/blob/release-77-1/LICENSE) bu dizinde ve Docker imajında `/licenses/icu.txt` yolunda bulunur.

Go üreticisi yalnızca ilgili dil ilk kez kullanıldığında sözlüğü belleğe açar. Çalışırken dosya indirmez. En düşük toplam maliyeti veren sözcük sınırlarını kendi kodumuz belirler. Tayca için her sözlüğe giren sözcüğün maliyeti birdir. Tanınmayan bitişik karakterler birlikte tutulur. Özellikle marka adlarında hatalı bölünme mümkündür.

| Özgün dosya | Sıkıştırma öncesi SHA-256 |
| --- | --- |
| cjdict.txt | e73fd72048981d0cc13e9dc436a7eaba07ffb6eff58c8a59dc75c1df746663a0 |
| thaidict.txt | 3166abde40c0f44ab91c28f5ce96d7d1472cb7882e1c0bda0a72f8f69dba4274 |
| LICENSE | 451167c55c0fa447cc2d5632714f5e3c567fe4f1e1badefab2c1333852198aca |

Sözlük güncellendiğinde `loop-v1` devam belirtecinin sürümünü de değiştirin. Eski bir sözlükle oluşturulan konum yeni sözcük dizisinde kullanılamaz.
