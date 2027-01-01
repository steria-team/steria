# Мытищи в «Москве»: отдельный офлайн-пакет

Источник: © OpenStreetMap contributors, OpenStreetMap France
[`moscow_oblast.osm.pbf`](https://download.openstreetmap.fr/extracts/russia/central_federal_district/),
[ODbL 1.0](https://opendatacommons.org/licenses/odbl/1-0/).
Снимок 2027-01-01T00:04:00Z, sequence 7439503, MD5
`d0b052920b30d077283f7249f1bc8894`. Это **город** [R376977 v64](https://www.openstreetmap.org/relation/376977), а не городской округ R173406.
Ровно 51 way-member маски присутствует в снимке; координаты всех её колец
валидны. Проверены точки в центре Мытищ и вне города (Кремль, Королёв,
Химки). Контуры включаются только если representative point внутри маски;
контур целиком, без обрезки. Исключаем building parts, незавершённые,
снесённые, руины, невалидные/неполные геометрии. Пять исходных контуров
частично пересекают границу; они не обрезаны. У близких к границе зданий
не обнаружено пропусков way/node или несобранных отношений.

Всего 7 167 контуров, из них 3 708 с номером и улицей/местом, 202 с именем.
Адрес содержит город «Мытищи», если исходный контур действительно имеет
улицу/место и номер. При явном другом `addr:city` адрес оставляем пустым.
840 однозначных OSM `start_date` и 1 581 целочисленных `building:levels`;
1 584 здания с хотя бы одним из этих полей. Это **сведения источника,
не независимая проверка**. Для года берём лишь четырёхзначное число
1500–2027, исключаем возможный sentinel 1917, не считаем диапазон,
неопределённую дату, будущий год или иное событие годом строительства.
Этажность — положительное целое число не выше 150, только исходный тег
надземной этажности. Не считаем эти данные проверенными. В подсчёт
не входит возможный будущий отдельный импорт реестра.

Геометрия `mytishchi.geojson.gz` и provenance `.meta.json` хранятся
под ODbL; геометрические ID `msk-osm-way-*` / `msk-osm-relation-*`.
У всех 7 167 объектов проверены валидность, попадание representative
point, отсутствие совпадающих ID и точных bounding boxes с 290 204
объектами основного московского пакета. Последний не изменяется, его
`footprints_sha256` остаётся
`731e3196abae98c55c73f5f257fa4f56a9a23985598b707e3aee4914d0d94ade`.
Поэтому прежние исторические, реестровые и фото-накладки сохраняют
привязки. Отдельный pack в `mytishchi/msk.pack` допускается только
после проверки checksum каждого файла и отсутствия ID в основной карте.
Поиск требует «Мытищи» в начале адреса, не смешивает одинаковые улицы
в двух населённых пунктах. С сервера 0.39.0 поиск сведений работает как
в Москве и сам проверяет населённый пункт (см. `doc/unified-search.md`).
Поиск фото и рисование для Мытищ пока отключены: московские поставщики
должны пройти отдельную проверку локальности. Основная Москва, квоты, платные сценарии и карточки
других городов остаются прежними.

## Повторяемость

На отдельном офлайн-компьютере (Python 3, pyosmium 4.4+, Shapely 2.2,
sqlite3, Go 1.26). Скачать указанный PBF и официальный MD5; сверить
зафиксированный MD5, а не пользоваться изменившимся latest. Raw PBF,
временный SQLite и частные реестры не размещать в Git.

```sh
# Выполнять из корня repo. out/ — новая рабочая директория.
python map-data/mytishchi/scripts/check_mytishchi.py --pbf raw/moscow_oblast.osm.pbf --out out
python map-data/mytishchi/scripts/build_mytishchi.py --pbf raw/moscow_oblast.osm.pbf --mask out/mytishchi-mask.geojson --source-url https://download.openstreetmap.fr/extracts/russia/central_federal_district/moscow_oblast.osm.pbf --extract-provider 'OpenStreetMap France' --allow-incomplete-audited --output out/mytishchi.geojson.gz --index out/mytishchi.sqlite
go run ./cmd/citypack --city msk --mytishchi --input out/mytishchi.geojson.gz --out out --snapshot 2027-01-01T00:04:00Z
map-data/package_metropolis.sh msk out map-data/mytishchi
```

Зафиксированный внешний источник и дата в метаданных каждого факта.
Сжатый архив детерминированный и разбит на части перед GitHub.
