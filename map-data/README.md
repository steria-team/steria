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
