# Offline segmentation dictionaries

**English** · [Türkçe](README.tr.md)

The [Japanese and Chinese dictionary](https://github.com/unicode-org/icu/blob/release-77-1/icu4c/source/data/brkitr/dictionaries/cjdict.txt) and the [Thai dictionary](https://github.com/unicode-org/icu/blob/release-77-1/icu4c/source/data/brkitr/dictionaries/thaidict.txt) come from Unicode ICU `release-77-1`. We compressed the original files, including their notices, using `gzip -n -9 -c`. The [upstream license](https://github.com/unicode-org/icu/blob/release-77-1/LICENSE) is in this directory and at `/licenses/icu.txt` in the Docker image.

The Go generator decompresses a dictionary in memory on first use of the relevant language. It needs no runtime downloads. Our segmenter picks word boundaries with the lowest total cost. Every matching Thai entry costs one unit. Adjacent unknown characters stay together. Brand names in particular can split incorrectly.

| Source file | SHA-256 before compression |
| --- | --- |
| cjdict.txt | e73fd72048981d0cc13e9dc436a7eaba07ffb6eff58c8a59dc75c1df746663a0 |
| thaidict.txt | 3166abde40c0f44ab91c28f5ce96d7d1472cb7882e1c0bda0a72f8f69dba4274 |
| LICENSE | 451167c55c0fa447cc2d5632714f5e3c567fe4f1e1badefab2c1333852198aca |

Bump the `loop-v1` continuation token version whenever the dictionary changes. A saved position belongs to the word sequence produced by that dictionary.
