# Проверенные фасады: узкий локальный crosswalk 30.12.2026

Два независимо визуально проверенных точных объекта, не расширение
обычных порогов поиска по координатам. Только явный поиск фото; текущий
OSM pack, ID, source URL, имя, адрес и положение должны совпасть. Свежий
Commons metadata проверяет точный file title/page ID, SHA1 оригинального
файла, разрешённую лицензию/автора, категорию, ограничения, URL 960px
миниатюры; для Бангкока дополнительно ровно одно актуальное P180. Другой
файл/категория/лицензия/правка SHA1, другой snapshot, соседний контур или
site scope — отказ. Без автоматического выбора другого файла.

| Объект | OSM source / immutable snapshot | Commons файл / автор |
|---|---|---|
| Манеж, Манежная площадь 1 | [R3062892](https://www.openstreetmap.org/relation/3062892), 2026-12-29T00:11:00Z, исходная версия 38, Q1889165, точная категория [Moscow Manege](https://commons.wikimedia.org/wiki/Category:Moscow_Manege) из [Wikidata](https://www.wikidata.org/wiki/Q1889165) P373 | [Moscow Manege - 2024.jpg](https://commons.wikimedia.org/wiki/File:Moscow_Manege_-_2024.jpg), Юрий Д.К., CC BY 4.0, SHA1 `9eae542c8d58e828a7233a77f257536c3ca3a27c`, [reviewed page revision](https://commons.wikimedia.org/w/index.php?title=File:Moscow_Manege_-_2024.jpg&oldid=1141810576) |
| Главпочтамт Бангкока, 1160 Charoen Krung Road | [W231293478](https://www.openstreetmap.org/way/231293478), 2026-12-26T00:00:00Z, исходная версия 16, [Q29927930](https://www.wikidata.org/wiki/Q29927930), [exact category](https://commons.wikimedia.org/wiki/Category:General_Post_Office,_Bangkok) | [Bangkok General Post Office 07.23.jpg](https://commons.wikimedia.org/wiki/File:Bangkok_General_Post_Office_07.23.jpg), Supanut Arunoprayote, CC BY 4.0, SHA1 `f3b64ac19e5d6ee25498d59de8bc52943c9d7c17`, [reviewed page revision](https://commons.wikimedia.org/w/index.php?title=File:Bangkok_General_Post_Office_07.23.jpg&oldid=965596193), structured P180=Q29927930 |

[CC BY 4.0](https://creativecommons.org/licenses/by/4.0/): при отображении
указать автора, лицензию, ссылку; при адаптации также отмечать изменения.
Оба файла — внешний вид, проверены независимо визуально. Не использовать
слепой Wikidata P18 (у Манежа это снимок выставки), чужой источник либо
файл без разрешения на адаптацию.

`building_subject` — точка выбранного OSM здания, не камеры; у первого
камеры нет в метаданных, у второго камера 13.727142 / 100.515823 сохранена
отдельно. Не менять геометрию, не принимать другие файлы по расстоянию до
камеры. `identity_basis=reviewed_exact_subject`, subject ID и SHA1
сохраняются с результатом. Пин источника/файла повторно проверяется при
чтении кэша; metadata проверяется на каждом явном поиске. Через 30 дней
кэш проверенного фасада теряет актуальность и нужен новый явный поиск:
GET не запускает сеть/AI. Изменение прав между проверками не гарантированно
обнаруживается мгновенно. Ни один внешний файл не загружается для рисования
в тестах.

Фактическая проверка бесплатной Commons API 30.12.2026: оба кандидата
приняты новым helper по живым метаданным, проверены реальные worker inputs
из текущих локальных pack. Это доказательство доступности metadata и
идентичности источника для этих двух объектов, не доказательство успешной
платной генерации и не метрика полноты всех зданий.
