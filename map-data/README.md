# Steria: источник контуров зданий

Только открытые геометрии OpenStreetMap. Источник: региональные PBF [Geofabrik](https://download.geofabrik.de/), снимок 29.12.2026. Данные распространяются по [ODbL 1.0](https://opendatacommons.org/licenses/odbl/1-0/), атрибуция © [OpenStreetMap contributors](https://www.openstreetmap.org/copyright), обработка Geofabrik. Извлечение выполняется локально; публичные OSM APIs не используются для массового скачивания.

Граница:
- Самуи: [R16507025](https://www.openstreetmap.org/relation/16507025), place=island, Polygon только основного острова, **не** район R18990148.
- Санкт-Петербург: [R337422](https://www.openstreetmap.org/relation/337422), административный субъект РФ (MultiPolygon), **не** весь Северо-Западный ФО. Включает периферийные районы города. При необходимости отдельного центрального слоя граница R421007 place=city отличается от административной.

Две маски получены одиночными запросами Nominatim с явным polygon_geojson (точные ID записаны в файлах и в метаданных). Выгрузка покрывает район по проверенной геометрии: footprint допускается, если его representative point входит в маску. Целые исходные контуры не обрезаются. Поэтому отдельные береговые здания могут частично выступать за маску; статистика отмечает такие случаи. Никаких объектов соседнего острова, чья representative point вне маски.

Команды воспроизведения (Python, osmium 4.4.0, shapely 2.2.0; можно установить в venv):

```sh
python -m pip install 'osmium==4.4.0' 'shapely==2.2.0'
curl -fL -o thailand-261229.osm.pbf https://download.geofabrik.de/asia/thailand-261229.osm.pbf
curl -fL -o thailand-261229.osm.pbf.md5 https://download.geofabrik.de/asia/thailand-261229.osm.pbf.md5
md5sum -c thailand-261229.osm.pbf.md5
python import_buildings.py --region samui --pbf thailand-261229.osm.pbf --mask samui-mask.geojson --output samui.geojson --source-url https://download.geofabrik.de/asia/thailand-261229.osm.pbf --snapshot 2026-12-29

curl -fL -o northwestern-fed-district-261229.osm.pbf https://download.geofabrik.de/russia/northwestern-fed-district-261229.osm.pbf
curl -fL -o northwestern-fed-district-261229.osm.pbf.md5 https://download.geofabrik.de/russia/northwestern-fed-district-261229.osm.pbf.md5
md5sum -c northwestern-fed-district-261229.osm.pbf.md5
python import_buildings.py --region spb --pbf northwestern-fed-district-261229.osm.pbf --mask spb-mask.geojson --output spb.geojson --source-url https://download.geofabrik.de/russia/northwestern-fed-district-261229.osm.pbf --snapshot 2026-12-29
```

GeoJSON FeatureCollection, WGS84 lon/lat. Stable ID namespace `samui-osm-way-*`, `samui-osm-relation-*` (или `spb-`). OSM ID устойчив к редактированию координат, но возможна смена при удалении/разделении/слиянии объектов: нужен crosswalk для старых пользовательских связок. Сырые объектные идентификаторы и версия хранятся в properties.source_id/source_version; name/address только из явных source tags. Нет связи legacy_id без отдельного точного сопоставления, не заменяем существующую SPB историческую БД. Выгрузка не содержит телефонов, имён жителей и владельцев, операторов или других контактных данных. Не использовать OSM как кадастровый регистр.

Для новых снимков брать фиксированное имя PBF, сверять размер и официальный MD5, проверять версию геометрии границы. Не хранить сам региональный PBF в репозитории. Собирать отдельно сжатый city snapshot, метаданные и checksum. В production load можно распаковать GeoJSON в MAP_DATA_DIR либо реализовать потоковое чтение gzip/чанков. Не скачивать национальные shapefile zip (PBF компактнее).

В репозитории gzip Петербурга разбит на 16 последовательно пронумерованных частей по 1 МиБ (последняя короче), чтобы не хранить несжатые данные. Docker собирает архив обратно и проверяет оба итоговых архива с `SHA256SUMS`. Для локальной сборки вручную: `cat spb.geojson.gz.part* > spb.geojson.gz && sha256sum -c SHA256SUMS`. Самуи хранится одним gzip.

## Экспериментальный слой «Спрятанные сокровища» (Samui, OSM)

По умолчанию выключен. Для локального read-only API
`GET /v1/feature/{id}/osm?city=samui` установите
`MAP_OSM_ENRICHMENT_ENABLED=true`. Исходные контуры, их ID, поиск,
старые GET/POST и платные исследовательские задания не изменяются.
Отключение переменной убирает новый endpoint. Если файл не совпадает с
SHA-256 распакованного снимка зданий, слой не активируется.

```sh
python import_osm_enrichment.py --pbf thailand-261229.osm.pbf --mask samui-mask.geojson \
  --buildings samui.geojson.gz --output samui-osm-enrichment.json
sha256sum samui-osm-enrichment.json
```

Скрипт использует уже проверенный MD5 PBF из команды выше, ту же физическую
маску R16507025, исходный снимок от 2026-12-29T21:22:51Z и версии объектов OSM.
Выполняется полностью локально, 0 внешних запросов. Файл хранит ограниченный
белым списком набор публичных точек POI (только node; way/relation POI —
следующий этап, не подсчитан), исходные категории зданий и прямые имена
публичных типов контуров. В нём нет владельцев/жителей, контактов, частных
адресов, фотографий или свободных описаний. Отдельно сохраняются только ID
контуров с другими именованными POI, без имени, координат и прочих сведений
этих исключённых POI (сигнал неоднозначности).

Совпадение — строго внутри единственного контура, не на границе и не в
дырке. Никакого fallback к ближайшему зданию. Несколько точек в одном
контуре, конфликт названия/номера дома, несовместимая категория или
жилой/частный тип приводят к отказу с кодом причины без публичного
candidate name. Для общего building=yes единственный публичный POI
выдаётся как **site** («объект OSM внутри контура»), а не имя здания либо
его архитектурная история. Прямое имя и категория конкретного публичного
контура могут иметь scope **building**, но hotel/temple/school и другие
комплексные категории остаются **site**. Категория `building:hotel`,
`tourism:hotel` и т.п. — *тег OpenStreetMap*, не подтверждённое назначение
всего здания, год, стиль или архитектор. Архитектурных фактов этот слой
не создаёт. Источник и версия доступны в ответе API.

Контроль исходной геометрии (до строгих фильтров): 9 463 контуров, 365 с
именем или адресом, 1 958 именованных широких amenity/tourism/shop/office/
leisure/historic POI-node. 478 внутри единственного контура, 1 в нескольких,
1 479 вне. 447 POI находятся в **369 различных безымянных контурах**, из
которых 314 содержат ровно один такой POI, 55 — несколько. Это
геометрические кандидаты, не готовые карточки. Белый список содержит
1 540 публичных POI-node (включая 497 ресторанов, 313 гостиниц, 155 кафе,
29 мест поклонения), 1 725 явно указанных типов контура; 67 контуров имеют
другие именованные POI как сигнал неоднозначности. Фактическое количество
принятых/отклонённых связей проверяется `TestOSMActualSnapshot` на исходном
gzip и spooled geometry.

ODbL 1.0, © [OpenStreetMap contributors](https://www.openstreetmap.org/copyright)
(обработка Geofabrik). Это отдельная OSM-производная база, которая
распространяется вместе с воспроизводимым импортом и исходным SHA-256;
не смешивать с закрытыми источниками без совместимости лицензий.

Проверенный результат включения на этом снимке: 408 объектов имеют решение,
из них 287 приняты (268 единственных публичных POI и 19 явных именованных
контуров); **263 ранее безымянных контура** получили публичную
идентичность объекта *site*, не переименование здания. Отклонены:
103 неоднозначных POI, 3 пересечения/границы, 6 несовместимых типов,
4 конфликта имён, 4 жилых/частных типа, 1 конфликт номера. На остальных
контурах нет подтверждённого публичного POI. Эти точные цифры зафиксированы
в тесте текущего снимка; при обновлении PBF повторить измерение.

## Мегаполисы: Москва и Бангкок

Пакеты `msk.pack` и `bangkok.pack` содержат неизменяемый дисковый индекс
(не исходный региональный PBF). Источники/маски и воспроизводимые
офлайн-импортеры находятся в `metropolises/<city>/`; во время serving
импорт и внешние запросы не выполняются. Подготовка:
`go run ./cmd/citypack -city ... -input ... -out ... -snapshot ...
-hoith ...` / `-landmarks ... -osm ...`, далее
`map-data/package_metropolis.sh <city> <pack-parent> map-data`.
Docker проверяет SHA-256 восстановленного архива, распаковывает и
удаляет транспортные части; сервер проверяет все хеши манифеста
дискового пакета. Размер каждой transport-части максимум 1 MiB.
Не добавляйте сырой PBF/GeoJSON архив или промежуточную SQLite в Git.
OSM и HOITH — ODbL 1.0, © OpenStreetMap contributors,
© how-old-is-this.house, 2024; отдельные публичные источники фактов
Бангкока атрибутированы в карточках. Москва/Бангкок не запускают
дорогостоящий поиск или построение изображения.

### Precision audit: names and source freshness (Samui)

The source label is not necessarily an institution name. Single letters
(`A`, `B`), numeric-only labels and short unit/building designators are
retained in the original contour metadata but excluded from public
identity, name search/suggestions and paid lookup admission. If an
unambiguously contained public POI has its own distinctive name, it
can remain a separate site identity; the raw building label is not
promoted. A separately identifiable numbered address may still be
searched. Old saved records are not deleted or automatically refreshed.
The OSM category is a source tag, not a verified purpose of a building.

Re-running the same dated snapshot and tests with this narrower guard:
408 decision records; 284 accepted (267 unique public POI and 17
explicit named public footprints), 262 formerly unnamed contours.
Three labels now rejected as `anonymous_building_label` (including the
two A/B hotel building labels); all 9,463 source geometries remain
unchanged. The earlier 287 count refers to the previous benchmark
policy, not to current accepted identities.

OSM names indicate the name as recorded in a dated OSM snapshot,
not the current trading name or independent verification. A possible
renaming (e.g. historical Samui Beach Resort vs. a current operator at
the same address) is not resolved by proximity or shared postal address:
retain the original name with OSM provenance and date; only a separately
reviewed crosswalk with exact public identity, matching location/address,
source URL and check date can establish the current **site** name,
without renaming individual footprints. Do not perform new paid
research automatically when the source name may be stale.

### City-scoped architect credits

`msk-architects.json` and `bangkok-architects.json` are compact read-only indexes
of exact building-level source credits from the already validated metropolis
packs, bound to the SHA-256 of the corresponding pack manifest. Regenerate
after replacing either pack:

```sh
go run ./cmd/architectindex -city msk -packs /path/to/packs -out map-data/msk-architects.json
go run ./cmd/architectindex -city bangkok -packs /path/to/packs -out map-data/bangkok-architects.json
```

The source reports 249 Moscow building credits (213 normalized full labels)
and one Bangkok building credit. Raw full labels may contain joint credits,
reconstruction qualifications, abbreviations or source identifiers. Matching
uses case and whitespace only; identical labels do not establish a person's
identity, and distinct spellings are not automatically joined. Site or
organization-only facts are not used. The original facts and attribution are
retained in the returned House. Samui uses eligible saved building facts
only. No biography or research is requested by these read-only lookups.
An absent or stale index disables only architect lookup for that city; the
map, search and building cards remain available.

### Московская очередь фотокандидатов WLM (v1)

`msk-wlm-photo-review-v1.json` — только указатели на потенциальные
фотографии, не опубликованный фотокаталог и не разрешение на генерацию.
Источник указателей: участники русской Wikivoyage, списки Wiki Loves
Monuments; каждый ряд содержит ссылку на конкретную редакцию
`Special:PermanentLink/<revision>`. Лицензия исходных указателей
[CC BY-SA 4.0](https://creativecommons.org/licenses/by-sa/4.0/),
не лицензия отдельного файла на Commons. Снимок ruwikivoyage-20261201,
хеш исходного набора
`55e6a17c989acec42f4cb0f714232d675e7e011449e4a8649062f570d44c10e9`.
Связывание с физическим контуром относится к закреплённой ODbL
карте, хеш контуров
`731e3196abae98c55c73f5f257fa4f56a9a23985598b707e3aee4914d0d94ade`.

Из 9 524 контуров центральной Москвы вне закрытой holdout-выборки:
1 214 уникальных безопасных имён файлов, из них 72 с буквальным
номером/адресом в имени; ещё 407 указателей только на категорию
не входят в очередь. Это **не** проверенное покрытие фото.
Каждая запись имеет буквальный полный адрес, глобально уникальное
в офлайн сверке попадание точки в физический контур; при загрузке
сервер сверяет точный адрес, хеши и строгую принадлежность точки
этому контуру. Просмотр/решение только владелец, принятие заблокировано
до проверки индивидуальной лицензии и визуального соответствия.
Состояния отказа и откладывания атомарно записываются отдельно от
фотокарточек, внешних запросов нет.

SHA-256 точного артефакта:
`86eae93105b6848ca8fc9704f67e9479d2a22cd5b5d70d4bc81e4c2f431a2b95`.
