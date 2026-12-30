# Steria «Мегаполисы»: Москва, воспроизводимая офлайн-подготовка

## Источники

- [OpenStreetMap France](https://download.openstreetmap.fr/extracts/russia/central_federal_district/), `moscow.osm.pbf`, срез 29.12.2026 00:11 UTC, seq 7435265, MD5 `427d96a157ddf50c4f6bde947b01f977`. Окончательная геометрия с явными пропусками: не хватает узлов у 21 замкнутого building way и 110 way-members у 18 building relations. Эти объекты не восстанавливаются и исключаются. Проверка `out/msk-osm-audit.json`, финальный счётчик в метаданных.
- [Geofabrik ЦФО](https://download.geofabrik.de/russia/central-fed-district/central-fed-district-261229.osm.pbf), фиксированный PBF 29.12.2026, официальный MD5 из `.md5`; резервный источник проверен по MD5, но полная сборка ЦФО превысила память рабочей машины (exit 137). Промежуточный индекс удалён, данные ЦФО не смешаны со снимком Москвы. © OpenStreetMap contributors, обработка Geofabrik, [ODbL 1.0](https://opendatacommons.org/licenses/odbl/1-0/). Проверить MD5 перед использованием.
- [How old is this house / Кон-Тики](https://kontikimaps.ru/how-old/cities250/datasets/), редакция 18.11.2023, [публичный GeoPackage](https://disk.yandex.ru/d/6rI165UaOpvG0A). `HOITH_database_231118.gpkg`, 1 801 277 440 байт, SHA-256 `460eb74f35bb9be43ad095ca61738fd3402fad976949639e94563839e91f0fc8`. © how-old-is-this.house, 2024; ODbL 1.0. Слой `all_cities_181123`, SRS EPSG:3857. `city` содержит отдельно `old moscow` и `new moscow`: 159 412 и 97 523 строки. Это исторические исходные записи; не число всех актуальных зданий.

Не публиковать исходные региональные PBF и общероссийский GeoPackage: они хранятся только в `raw/`. В репозиторий при интеграции — готовые сжатые city artifacts, importer + manifest/лицензия и маска, не временные SQLite.

## Повторяемость

Python 3.12, pyosmium 4.4.0, Shapely 2.2.0, NumPy, sqlite3 с RTree.
Установите Python-зависимости в отдельной виртуальной среде; исходники храните в raw/.

```sh
# 1. Public source downloads, проверка checksum до импорта
curl -fL -o raw/moscow.osm.pbf https://download.openstreetmap.fr/extracts/russia/central_federal_district/moscow.osm.pbf
curl -fL -o raw/moscow.osm.pbf.md5 https://download.openstreetmap.fr/extracts/russia/central_federal_district/moscow.osm.pbf.md5
(cd raw && md5sum -c moscow.osm.pbf.md5)  # сверить фиксированный MD5 выше; latest ежедневно меняется
# GPKG скачать с указанного публичного Яндекс.Диска / public download API,
# сравнить SHA-256 460eb74...0fc8; ссылку временного download href не сохранять.
# 2. R102269 + audit
python scripts/check_osm_moscow.py --pbf raw/moscow.osm.pbf --out out
# 3. Current OSM layer (audited Moscow extract, offline)
python scripts/build_msk.py --pbf raw/moscow.osm.pbf --mask out/msk-mask.geojson --source-url https://download.openstreetmap.fr/extracts/russia/central_federal_district/moscow.osm.pbf --extract-provider "OpenStreetMap France" --allow-incomplete-audited --output out/msk.geojson.gz --index raw/msk-index.sqlite
# 4. Historical provenance, exact identity + strong mutual geometry
python scripts/match_hoith.py --gpkg raw/HOITH_database_231118.gpkg --osm-index raw/msk-index.sqlite --osm-meta out/msk.geojson.meta.json --mask out/msk-mask.geojson --output out/msk-hoith-enrichment.json.gz --work raw/hoith-crosswalk.sqlite
# 5. Full read-only QA + address regression
PYTHONPATH=scripts python -m unittest discover -s scripts -p 'test_*.py'
python scripts/validate_msk.py --dir out --index raw/msk-index.sqlite
```

Граница — федеральный субъект Москвы [R102269](https://www.openstreetmap.org/relation/102269), проверенная на том же снимке; не городской населённый пункт R2555133, не bbox старой Москвы. Маска включает центр, Зеленоград, Троицк, Коммунарку; исключает Подольск и Химки. Контуры не обрезаются и не упрощаются; representative point внутри административной маски. Исключены building parts, незавершённое/снесённое/руины и невалидная геометрия. Дедупликация только точных одинаковых нормализованных геометрий, приоритет relation над way. Не подменять кадастровый номер OSM ID.

Идентификация исторической строки — уникальное сильное геометрическое совпадение с точным нормализованным адресом (IoU ≥ .65, покрытие обеих ≥ .75) или отличительным точным названием (IoU и покрытие обеих ≥ .85). Явный конфликт адресов, многозначное совпадение в обе стороны, геометрия без подтверждающей идентичности — пропускаются. Дом/корпус/строение различаются. Нет nearest-centroid или угадывания. Все исторические сведения имеют `confidence=source_reported,verified=false`; дата снимка сохранена, не трактовать это как независимую проверку. 1917 и текстовые интервалы помечены как приблизительные/возможный sentinel по [методике авторов](https://www.kontikimaps.ru/how-old/moscow/process/?p=h-msk). `r_year_int` только индекс, не достраиваем отсутствующий исходный текст `r_years_str`. Фото из GPKG не импортированы: собственная лицензия изображения требует проверки.

## Артефакты

- `out/msk.geojson.gz` — GeoJSON FeatureCollection WGS84, stable IDs `msk-osm-way-<id>` / `msk-osm-relation-<id>`, явные source tags и источник каждого объекта.
- `out/msk-hoith-enrichment.json.gz` — версия 1, исторические поля с `source_fid`, способом связи и IoU. Привязка к SHA-256 распакованного OSM снимка. Глобальный источник и лицензия; записи не считаются AI research.
- `out/msk-mask.geojson`, `out/msk-osm-audit.json`, метаданные .meta.json и checksum — проверяемая версия сборки.

Оба gzip детерминированы: фиксированный mtime=0, порядок стабильных ID, UTF-8 compact JSON. Не меняют SPB/Samui. При обновлении OSM сохранить соответствия старых feature IDs при split/merge/delete; не менять ID просто из-за подправленных координат. Производственный сервер должен использовать дисковые индексные пакеты и не держать все города в RAM. Сырой SQLite — только локальная рабочая база, не формат обязательный для production.

## Фактический результат, 30.12.2026

- **290 204** уникальных валидных контуров R102269, из них 9 091 с явным названием, 156 363 с полным номером улицы/места; 30 610 с source tag start_date, 139 architect, 1 873 wikidata. Отсеяно 103 884 геометрии, чей representative point за административной границей (региональный extract шире Москвы); 26 точных дублей. 80 контуров частично выходят за границу, исходная геометрия сохранена.
- В bbox возможны 19 неполных закрытых building ways и 16 не собранных building relations, все затронутые ID исключены; точное число отсутствующих объектов внутри административной маски неизвестно, поскольку их полной геометрии нет.
- Никакой объект не превышает лимиты 12 000 координат / 512 КиБ на feature. Максимальный WKB 15 649 байт, верхняя граница числа координат 978; largest geometry 977 coordinates / 23 779 bytes JSON.
- **41 248** исторических записей однозначно связаны с современными контурами: 40 866 по адресу, 382 по отличительному названию. 33 348 в old Moscow, 7 900 в New Moscow. Среди связей: 29 323 исходных текстов года, 249 архитекторов, 958 стилей, 40 936 исходных адресов, 5 086 названий. 3 361 текст года не является простым четырёхзначным числом либо включает потенциальный sentinel 1917 (не трактовать эту цифру как число доказанно приблизительных лет; есть записи вида «1899 г.»).
- Не приняты 111 обратных неоднозначных claims, 14 295 явных конфликтов адреса, 86 686 сильных geometry-only кандидатов без подтверждения идентичности. Отдельные противоречивые поля (420 годов, 13 архитекторов) удалены из результата, а не подменены.
- Независимый потоковый QA: все 290 204 геометрии Polygon/MultiPolygon валидны и representative point внутри маски; уникальность OSM ID, уникальность source_fid, соответствие SHA-256 обоих распакованных файлов и GIS schema проверены. Отчёт `out/msk-qa.json`. 8/8 детерминированных unit tests (адрес, корпус/строение, геометрическая неоднозначность).
- Готовые артефакты: OSM gzip 23 627 841 B, SHA-256 `7ae52572901137f2e3f5288835d94c6f5bf92a61c4f21fdd41318e6fb3475838`; HOITH gzip 1 240 909 B, SHA-256 `4145c0d2d9f0826af7b9ef227021b09734252e313a3032027f52207feee0c7c7`. `out/SHA256SUMS` проверен. Обе выгрузки заморожены для дальнейшего интеграционного QA.
