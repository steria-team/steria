# Steria 0.21.2 — локальный поиск и карта, 30.12.2026

**Решение: текущий серверный поиск не менять, кеш не добавлять.** На реальных
замороженных данных локальная выдача адреса/названия в типичных измерениях
занимает доли миллисекунды. Более дорогая операция — плотный viewport,
но test-only проекция не продемонстрировала стабильного улучшения времени.
Пользовательская оптимизация 0.20.1 для Петербурга сохранена; иных
производственных изменений не было. Ни одного обращения к сайтам,
провайдерам, production или платным API.

**Восстановленный отчёт.** После окончания измерений облачная среда
отключилась и весь локальный диск оказался пуст. Значения ниже
восстановлены из фактически полученных успешных инструментальных
результатов. Сырые профили, исходные логи и тестовый бинарник были
сохранены до сброса, однако больше не доступны. Ниже только наблюдавшиеся ключевые результаты, не исходный байт-в-байт архив. Повторных прогонов после сброса не было.

## База

- Интегрированный локальный кандидат 0.21.2: `b827771b43455531b9e53ec6958f5f5a6744746c`,
  tree `20add8818bc904fc0086028f0eae96690b7f2ab7`. Исходный тестируемый checkout был чист. Измерения осуществлялись Go overlay.
- Реальный Moscow disk pack: 290204 контура, 41248 источниковых карточек,
  207298 alias, alias-data 10465250 B, snapshot 2026-12-29T00:11:00Z.
  SHA256 manifest 8420de380fe5139ac6859147f6e6ca58f3de101aee288636e59fc5aff8752cb7.
- Bangkok: 20803 контура, 6 карточек зданий, 523 site; 6027 alias,
  alias-data 279184 B. SHA256 manifest 6b686ab0edec2d605c408069674f6feae54a4493a37ebdcb4ed6b8ee6b5d680e.
- Samui: tracked gzip, 247 разрешимых building labels; отдельная
  дополнительная Samui POI/site enrichment не активировалась.
- `TestMetroActualBangkokPack`, `TestMetroActualMoscowPack`,
  `TestNearbyAcrossLatitudeBands` (оптимизация пользователя 0.20.1): PASS.
  Полный производственный СПб data pack в этом измерении не использовался.
- Вызывались read-only Map.Suggest, Lookup, Detail, OSMSearch (Bangkok),
  Features и Nearby; без research worker/journal. Moscow/Bangkok — prefix
  по binary alias index, 6 уникальных результатов; Samui — in-memory
  prefix+substring. Быстрый miss середины слова — существующая семантика,
  не показатель покрытия. Crystal Bay Beach Resort — site-only запись,
  поэтому не подменяли building search. Положительный тест Samui
  Wat Laem Suwannaram в повторном проходе.

## Время

По 60 тёплых локальных последовательных вызовов каждого случая.
AMD EPYC 9V74; общий хост, заметная scheduling/GC-вариативность; ОС
page cache намеренно не сбрасывался. JSON marshal выполнялся
отдельно для измерения размера, **не** в измерении времени. Не HTTP,
не production/SLO, не реальная задержка на устройстве.

| Операция | p50/p95: первый проход | p50/p95: повтор |
|---|---:|---:|
| Moscow suggest точный адрес | 148/507 µs | 99/590 µs |
| Moscow suggest точное имя | 141/436 µs | 40/134 µs |
| Moscow suggest префикс | 187/673 µs | 185/982 µs |
| Moscow широкий префикс, 6 hits | 206/701 µs | 125/337 µs |
| Moscow miss/midword | 10/106–286 µs | 10/22–32 µs |
| Moscow lookup exact | 280/836 µs | 294/680 µs |
| Moscow lookup case/whitespace | 279/768 µs | 255/722 µs |
| 8 keystrokes Moscow | 1.75/2.88 ms | 2.01/5.99 ms |
| Bangkok suggest Grand Postal | 43/57 µs | 44/128 µs |
| Bangkok lookup name | 92/342 µs | 105/280 µs |
| Samui suggest positive Wat Laem | — | 12/14 µs |
| Samui lookup positive Wat Laem | — | 28/47 µs |
| Samui prefix Wat | 13/34 µs | 12/32 µs |
| Moscow nearby, 5 | 0.89/1.47 ms | 1.00/3.77 ms |
| Bangkok nearby, 5 | 1.94/3.95 ms | 2.10/4.59 ms |
| Samui nearby, 5 | 0.10/0.48 ms | 0.09/0.27 ms |
| Moscow small viewport / 24 | 0.85/1.43 ms | 0.90/2.94 ms |
| Moscow dense viewport / 500 truncated | 20.38/24.04 ms | 32.44/88.84 ms |
| Bangkok dense viewport / 500 truncated | 14.70/24.49 ms | 16.01/25.35 ms |
| Samui dense viewport / 500 truncated | 0.49/1.41 ms | 0.53/2.26 ms |

Go benchmark `-benchmem -cpu=1 -benchtime=200ms -count=2`:
Moscow exact suggest 61–63 µs/op, 9976 B/op, 121 allocs/op;
prefix 224–271 µs, 33561–33562 B, 299 allocs;
Moscow exact lookup 433–437 µs, 73950 B, 743 allocs;
Samui positive suggest 22–24 µs, 248 B, 5 allocs;
lookup 70–72 µs, 18870 B.
Moscow dense viewport 27.6–28.6 ms/op, ~3.73 MB/op, 24080 allocs;
Bangkok 19.9–20.9 ms/op, ~2.44 MB/op, 16437 allocs.
Dense raw JSON payload: Moscow 446406 B; Bangkok 201578 B.
Bandwidth, serialization, rendering and frontend debounce may outweigh
the server-side search cost.

## Профиль и A/B (test-only)

Dense Moscow CPU profile: DEFLATE Huffman symbol decode 9.86% flat,
Huffman init 5.56%, syscall6 9.17%, JSON validation 3.61% flat/9.86% cumulative.
Alloc profile: diskCity.feature 74.19% cumulative; io.ReadAll 35.01% flat;
RawMessage.UnmarshalJSON 7.72%. Includes startup checksum/load, GC,
benchmark overhead; alloc_space is cumulative sampled allocated space,
not memory RSS. gzipReaders pool already reused.

Test-only shadow projection: clone same candidate scan/slots, bounds,
caps, sorted ordinals, truncated flag and byte guard; omit heavy Reported,
SiteReported, SiteIdentity, Aliases currently decoded then discarded;
reuse already validated diskEntry rather than repeating ReadAt. Twelve
real city views (dense, small, residential, New Moscow, west Bangkok,
empty, oversized, zoom-low) passed byte-identical JSON and DeepEqual.
No persisted cache, no actual production source edits.

A/B 3 runs each `-cpu=1 -benchtime=500ms`, median:

| Dense case | ns/op existing → projection | B/op | allocs/op |
|---|---:|---:|---:|
| Moscow center 500 | 34.0 → 25.6 ms | 3735148 → 3336136 (−10.7%) | 24080 → 16910 (−29.8%) |
| Moscow residential 460 | 15.5 → 29.4 ms | 2084560 → 1882885 (−9.7%) | 14506 → 11553 (−20.4%) |
| Bangkok center 500 | 16.9 → 20.5 ms | 2423207 → 2328687 (−3.9%) | 16437 → 15491 (−5.8%) |
| Bangkok west 500 | 12.6 → 12.4 ms | 1648257 → 1546334 (−6.2%) | 13014 → 12373 (−4.9%) |

Allocation reduction verified, latency not stable. Extra duplicate
projection schema can drift with future public property fields; no
immediate production patch. If production traces show real GC/viewport
pressure, measure candidate on dedicated workload first.


Исходный локальный test-only overlay, профили и сырые результаты не входят в
этот отчёт. Для воспроизведения измерять указанный exact tree на исходных
замороженных пакетах, с одинаковой нагрузкой и отдельной проверкой выдачи.
Это не production SLO, изменение кода или доказательство ускорения приложения.
