# Steria — instructions for coding agents

These are product and release requirements provided by the project owner on 30 December 2026. Apply them to future changes, preserve existing behavior unless a request explicitly changes it, and update this file when the owner changes a decision.

## Product feedback and acceptance criteria

- Steria is one application for multiple cities. Saint Petersburg and Koh Samui must provide the same building-card experience. Peter's existing historical database remains intact; Samui builds its own cache/catalog progressively.
- City selection is shared between search and map. Map belongs in the bottom navigation bar; the user can tap available building contours to open a card. Settings can disable the new city/map mode and restore the original Saint Petersburg logic. Preserve classic design as an alternative.
- Show already researched, verified Samui buildings on its search/home page using the ordinary building cards. Only use real example objects when the cache is confirmed empty. Distinguish offline/error from empty; refresh after research.
- For Samui, look for building identity using name, address and location, then current/original purpose, construction year, architect/style when verifiable, and a photo suitable for generation. Prefer attributable authoritative sources (e.g. official hotel site, legitimate catalog links). Never fabricate facts, dates, addresses, photos, or identities. Google/Booking may help discover sources only where authorized; do not automate restricted sites or copy unlicensed photos. Use licensed or user-authorized images for generation, record source/license/credit and exact-subject evidence. If no verified photo or year is found, state that honestly.
- Do not silently spend AI credits: explicit authorized requests, quotas, single-flight, cached results, retry safeguards; existing classic output stays available independently of beta. Keep old and experimental prompt algorithms separately selectable as Photo / AI / AI Beta. Keep provenance per finding and avoid reconstructing missing material from guesses.
- Save generation failures persistently, securely and with useful typed diagnostic categories and timestamps; exclude secrets/raw provider responses, protect access and monitor recurring failures. Preserve existing image/results caches; only retry eligible transient failures, never automatically retry moderation refusals.
- A single-project architect must still have a biography when trustworthy information exists (the Lakhta Center/RMJM case is a regression example). Negative cache must not break future correction.

## UI and design

- For new UI, preserve the existing Apple-inspired Liquid Glass design system in both light and dark themes; classic remains available. Use the established GlassSurface/controls and avoid arbitrary blur on scrolling content, many map markers or dense text. Keep contrast and readability.
- A version-available notice is a rounded floating card at the top, above navigation, dialogs and sheets; it does not push content down. Use safe-area insets and compact responsive max width, accessible update/retry action.
- Onboarding uses live, reused production UI components, not static screenshots or hand-made imitations. Local demo interactions must never call AI or navigate away by accident.
- Sheets should feel like iOS sheets: drag handle, downward swipe dismissal when appropriate, moving feedback, horizontal swipes for paginated tours, and scroll versus gesture arbitration for compact layouts. Provide explicit close/skip/next buttons, keyboard/focus behavior and accessible semantics. Do not make users depend only on a gesture.
- Building-card transitions from the search/feed: photo rises/morphs from its corresponding card; glass name/year strip expands into the detail card; title smoothly moves to its permanent heading; reverse transition should remain coherent. Stable identity is city plus building/feature ID, not list index.
- Use purposeful, bounded animations rather than decoration. The user can disable new animations in settings, and OS Reduce Motion always takes priority. No stuck animation or overlay, no hidden or duplicated text, no artificial progress percentages.
- AI information search should display a charming cat-and-newspapers progress illustration akin to the existing construction cat, with the actual current backend step and accessible status. A no-match is a legitimate partial result, not a fictitious success.
- After an application update, show a once-per-version illustrated `Что нового` sheet. Every new app release gets a unique, relevant original illustration; reuse that same artwork in the `Что нового?` history entry. Keep historical release notes and their existing art. No generic repeated cover art.

The UI paths in the following reference refer to the sister repository `steria-ui`.

### Reference long-running loader: what the user actually sees

- The ideal is the current drawing loader: lib/ui/widgets/house_illustration.dart hosts ConstructionSite (lib/ui/widgets/construction_site.dart) inside the image rectangle, with safe top/bottom insets and the normal image switch. It does not insert a separate long explanation or hide existing classic output.
- The scene fills the available image rectangle: simple vector landscape, sky blue→cream (9CCBEA→FDEBD3), green base (CFE0B4), shared grey-lilac cat (A9A6B4) with orange vest (F08A3C), yellow helmet (F6C244), dark rounded ink (4A4658), tail/eyes/tool animated. Building grows by actual stage. Research uses the same cat, newspapers/loupe and a matching full-width scene in its compact 224 px panel rather than a tiny independent icon.
- One compact lower caption, using SteriaProgressCaption (lib/ui/widgets/steria_progress_caption.dart) for both: reserve 74 px, inset 16 px, title dark 3B3A4A 16 px bold 700, then 2 px gap, hint 13 px, then 8 px gap, orange E8743B/white70 rounded segments 26×5 px with 3 px margins/radius. FittedBox.scaleDown keeps the concise caption inside at narrow widths. The illustration provides the same contrast on light/dark, glass/classic; no app theme color changes the vector scene.
- Exact drawing titles (one real phase, never all labels): «Готовлю стройплощадку» → «Ищу фотографии здания» → «Изучаю детали и выбираю ракурс» → «Проверяю, видна ли уникальность» → «Рисую здание». One small hint «Займёт пару минут, карточку можно закрыть» is the existing approximate description, not a countdown/ETA; do not add guessed timings or percentage.
- Research title: pending «Отправляю запрос…», next «Определяю здание», «Ищу сведения» (classic) or «Ищу веб-источники» / «Читаю источники» / «Извлекаю сведения» (managed), then «Сверяю источники», «Ищу лицензированное фото», «Сохраняю сведения» only when those actual server stages occur. Pending hint «Жду подтверждения»; accepted/running «Карточку можно закрыть»; paused «Последний известный этап», unknown start «Запуск не подтверждён» + read-only «Проверить состояние». No duplicate title, fake countdown, artificial delay, or administrator diagnostics in the compact scene.
- Drawing scene ticker easing ~5 s approaches but never completes the current visual building stage before backend advances it; this is decorative, not measured progress. Caption segments reflect server stage, not elapsed time; managed highlights current only because optional stages may skip. Unknown stage uses an indeterminate track, static under Reduce Motion. The common cat and scene animate only while active and system/app motion is enabled; scene stays readable in a static frame with live semantics for current title.
- The backend owns accepted work. Closing card/app cancels only local timer/ticker; reopen reads status before any new work. Drawing variant uses GET then authorized start only if absent, polls every 3 s (up to 400 checks; not a completion promise), then «Рисунок ещё готовится» / «Проверить состояние» read-only. Research starts explicitly once, shows pending immediately, polls accepted server state every 3 s up to 100 checks, keeps one loader instance across stages, and after uncertain response/error or polling timeout only checks status until a new authorized attempt is safe. No retry on unknown paid outcome, no charge on GET. Keep error/auth/quota presentation adjacent and clear; trace details remain in separate owner view. Fast cached/read-only actions do not need the large scene or artificial wait.

## How to write about a new version (owner, 31 December 2026)

«Чтобы всегда о новых версиях писалось кратко, и по кнопке можно было посмотреть все изменения; об изменениях писать с точки зрения пользовательского пути». This applies to every release, server-only ones included.

- The user-facing text lives in `lib/data/releases.dart` of steria-ui: 1–4 short `highlights` first, the full list in `notes` behind the button «Все изменения». The complete rules and an example are in AGENTS.md of steria-ui.
- Write from the user's path: where the person is in the app, what they do and what they now get. Requests, endpoints, HTTP codes, caches and tests belong in the PR, not in the announcement. If a server change is invisible to users, say so in one plain sentence.
- Limits that affect the user (beta, cost, daily limit, accuracy, city coverage) stay in the short text.
- The message to the owner after a release follows the same rules, with version numbers and a link to the full list.

## Release and QA workflow

1. Inspect existing code and tests first; use small, well-scoped PRs. Avoid races between simultaneous releases; keep unrelated changes and pre-existing user work intact.
2. Add regression tests for reported user paths and state transitions; exercise light/dark/classic, small viewports, input focus, tap and swipe/drag, scrolling, keyboard, real controls, safe areas and z-order. For new animations test app toggle and system Reduce Motion.
3. For new data flows test real-shaped/verified read-only fixtures and mocks for AI requests, single-flight/retry/partial/no-match/restart, source validation and backward compatibility. Do not make paid production AI calls merely to test without separate authorization.
4. Run project tests, analysis/lint and build; merge PR only when the relevant GitHub CI is green for the exact head. Bump app and/or server version for actual releases, describe user-visible changes, verify deployed version and the reported path in a browser or read-only production API. Do not claim deployed when only merged, or claim live AI success from mocks.
5. When work is parallel, tell the owner approximately every ten minutes what is done, what remains, and a grounded estimate. Report failed checks, unresolved limitations and confirmed next steps clearly.

These are requirements, not claims that every feature is already implemented. When a requested behavior conflicts with existing implementation, use these acceptance criteria and verify the result.

## steria backend implementation notes

- Go server: keep original Saint Petersburg data/legacy API behavior. Samui uses stable OSM feature IDs and city-scoped identities; verify exact matching before storing research. Preserve ODbL map credits and reproducible imports.
- Independently reviewed immutable overlays require an exact versioned source snapshot, footprint digest/geometry and source way/anchor identity, field-level evidence and attribution, and fail closed on mismatch. Public site evidence is display-only: never promote it to building facts, search aliases, photo or AI generation/research eligibility. A physical building overlay requires separate exact source proof; preserve raw inputs, previous claims and conflicts, and leave unknown dates/architects unknown. Keep frozen benchmarks unchanged and report manual source observations separately from algorithm accuracy; neither synthetic tests nor added coverage establish the 95% acceptance target.
- New ordinary paid classic/beta/approximate drawing and legacy purpose/architect biography POST require an explicit user action with `X-Steria-Intent: explicit-search` for a new job, after existing authentication; opening a card and polling must be read-only, without this marker or provider charges. Cached/in-flight reads and free-source photo lookup remain available. While the configured night experiment is active, reject all new ordinary untracked paid admissions and pause safe unstarted ordinary queue recovery; never replay a night or unknown paid outcome. At the fixed cutoff, new ordinary explicit requests may again be admitted. Previously accepted safe unstarted queue entries stay persisted and queued for normal future restart/recovery; do not schedule a paid wake at the experiment cutoff. Test authorization, stale clients, both sides of the deadline, cache reads, free operations, queue recovery and zero provider calls in the blocked path.
- Keep cache and journal on the persistent volume, with migration/compatibility tests, atomic writes and deduplicated in-flight work. Explicitly distinguish old text-only data, untried photo, successful photo, no match and failed lookup; don't retry paid work on page open.
- Contract must expose progress steps, typed safe failure reasons, provenance and photo capability; document changes in OpenAPI and project docs. Run Go tests/vet, race tests and Docker build; update server version for real behavior changes.

## Последние комментарии владельца (сохранены по смыслу без личной переписки)

- «Если тесты пройдут мр вливай, поменяй версию и опиши что нового в приложении».
- Старый алгоритм генерации сохранить, новый пока в бете: генерировать оба и переключаться между вариантами.
- «Не забывай для новых элементов сохранять стиль жидкого стекла от apple»; новые анимации должны отключаться.
- Новое обновление «Новые горизонты»: Петербург и Самуи, карта зданий, в настройках возврат к старой логике.
- На Самуи должны быть такие же карточки, как в Петербурге: назначение, год постройки, источник и фото для генерации. Базу собирать постепенно; на поиске показывать уже исследованные здания, примеры только пока нет данных.
- Во время исследования: котик с газетами и актуальный шаг, как при генерации рисунка.
- Шторки должны поддерживать свайпы и закрытие вниз; для следующих элементов это проверять заранее. В онбординге — настоящие интерактивные компоненты приложения, не подделки иллюстраций.
- Обновление: плавающее закруглённое уведомление поверх слоёв вверху экрана; после обновления — шторка с основными новинками и новой красивой картинкой для каждой версии. Обложки также в истории «Что нового?».
- Анимация карточки из поиска: фото поднимается, плашка года/названия преобразуется в карточку данных, название плавно переезжает наверх и остаётся.
- Карту перенести в нижний бар; сохранять общую логику городов и возможность возврата к прежнему режиму.


- Новый поиск Самуи двухуровневый: проверенные факты сохранять как verified, правдоподобные сведения из действительно процитированного источника явно отмечать «Найдено ИИ, не подтверждено». Не подменять подтверждённое предположением, не ослаблять проверку лицензии фотографий.
- Каждое изменение покрывать регрессионными тестами. После релиза проверять заявленные пользовательские сценарии в настоящем браузере; не считать прохождение моков доказательством успешной платной генерации. Не выполнять платные production-тесты без отдельного разрешения.

- Поиск информации целиком выполняется backend worker: уход со страницы или отмена HTTP-запроса не отменяет найденную/зарезервированную работу; повторный вход/GET восстанавливает реальный статус. Проверять регресс клиента/рестарта, single-flight и отсутствие автоматического платного replay.
- Подробный след исследования — отдельная закрытая read-only история только для владельца. Допускается ограниченная очищенная проекция первоначального ответа модели только для этой диагностики, без мыслей/промптов/заголовков/секретов/личной информации; обычный журнал генерации по-прежнему не хранит сырые ответы. Показывать фактические шаги, решение по каждому кандидату и его причину, итог сохранения; неизвестное не выдумывать.

- Авторизованный владелец не ограничен суточной квотой поиска и не расходует общий лимит посетителей. Проверять роль только на сервере; сохранить два работника, single-flight, долговременную резервацию и явные запросы. Показывать реальный остаток и UTC-сброс у посетителя, временную занятость отдельно.

- Все генерации изображений и исследования зданий выполняются на backend. Клиент только явно запускает работу и читает фактический статус/результат; закрытие приложения не отменяет работу. Не переносить провайдерские вызовы или платную бизнес-логику в UI.
- Для всех долгих пользовательских действий обязательны загрузчики. Загрузчик генерации изображений — визуальный эталон: тот же узнаваемый котик, общая эстетика и стиль Liquid Glass, подходящие атрибуты работы (газеты для поиска). Показывать реальный этап backend, без выдуманных процентов. Доступное текстовое описание, системный Reduce Motion и настройка анимаций, контраст в светлой/тёмной темах; состояния ошибок/таймаутов не оставляют бесконечный загрузчик. Проверять эти сценарии в реальном браузере после релиза.
- При восстановлении истории исследования после остановки сервера считать результат сохранённым только по точному ID попытки и атомарной отметке завершения в карточке; не приписывать старой попытке результат новой.

- Для именованных отелей нормализовать лишь явно служебный суффикс и подтверждённую свидетельством краткую категорию назначения, не менять каноническое имя карты. Метаданные модели о совпадении острова/адреса не являются независимой проверкой; отмечать такие сведения AI-found и не ослаблять требования фото и года.

- Перед любым релизом сверять полный diff относительно последней опубликованной версии, включая изменения только backend, с номерами версий, changelog и пользовательской шторкой/историей «Что нового?». Не публиковать, пока каждое заметное пользователю поведение, исправление и существенное ограничение не описаны точно; различать проверку живого сценария и тесты на моках, не заявлять неподтверждённые улучшения. При совместном релизе backend и UI согласовывать описание обоих компонентов.

- «Спрятанные сокровища» — независимый отключённый по умолчанию эксперимент: отдельное явное разрешение платного API и выбор владельцем алгоритма/точности, не запускать на выборе настройки или открытии карточки. Ограничить поиск/извлечение, не повторять оплаченные/неизвестные запросы автоматически; хранить безопасный след источников и реальных этапов. Точность не снимает жёсткие ограничения идентичности, даты, прав фото и приватности. Google/Booking только discovery-ссылки; не скрейпить и не брать изображения без подтверждённых прав.

- Принятый локальный OSM POI внутри контура — scope site, отдельные сведения об объекте, не факты всего здания. Managed-поиск такого объекта хранить отдельно; не использовать название, год, архитектора или фото помещения как данные здания. Не запускать оплачиваемый поиск по неоднозначной/условной метке без отличительного публичного адреса. Обычный каталог, поиск и фото остаются независимыми.

- Для отдельно согласованного платного пилота «Спрятанные сокровища»: не более 10 разных контуров, первая попытка и оценка перед продолжением, по явному запросу владельца; без автоматических повторов даже при неизвестном исходе, пакетного запуска или генерации изображений. Серверный долговременный счётчик независим от классической квоты, лимит не сбрасывается по суткам/рестарту. Чтение только одобренных статей en/th Wikipedia с robots и атрибуцией; другие сайты не подключать без отдельного разрешения.

- «Мегаполисы»: Москва/Бангкок только из проверенных локальных пакетов, с ясным покрытием и указанием источникового статуса (source_reported, не AI-found или verified). Не переносить POI/организацию на всё здание, отделять первоначальное от текущего назначения. Старые СПб/Самуи и флаг отката сохранять. Для больших пакетов не загружать сотни тысяч объектов в серверную кучу; ограничивать запросы и проверять память на большой синтетике и после релиза. Платный поиск/генерацию новых городов не включать без отдельного разрешения.

- Критерий выхода «Спрятанных сокровищ» из beta (решение владельца 30.12.2026, 19:09): замороженная стратифицированная выборка 60–100 объектов, независимая фактическая разметка по источникам с указанием области каждого факта (место/комплекс или конкретное здание). На тех же ID измерить отдельно точность принятых публичных имён **не менее 95%** и точность принятых назначений **не менее 95%**; подтверждённую полноту сравнить с измеренным исходным алгоритмом (цель имеющегося плана +20 п.п. на источнико-поддержанной подвыборке). Неподтверждённые, неоднозначные, непрогнанные и неизвестные результаты не засчитывать как успешные; явно показывать знаменатели, подтверждённые/ошибочные/неразрешённые случаи, долю отказов и пробелов в разметке. Ноль выдуманных дат постройки и ошибочных приписываний конкретному зданию; не переносить факты места или комплекса на корпус. Даже 100% на нескольких проверенных случаях, зелёные CI/моки/синтетика, увеличение числа OSM-кандидатов или отсутствие ошибочных дат при пустых ответах не доказывают выполнение критерия. Не выводить поиск из beta и не объявлять достижение качества до независимой реальной оценки и подтверждения обоих порогов, прироста полноты и отсутствия критических ошибок. В статусах владельцу показывать фактические измеренные метрики, базу сравнения, период/версию, число непроверенных случаев, ограничения и следующий шаг; платная проверка только по отдельному разрешению. Исходная выборка и история измерений сохраняются неизменными; результаты последующих исправлений добавляются отдельным прогоном с версией. См. [протокол](doc/samui-benchmark.md) и [первичный аудит](doc/samui-benchmark-audit-2026-12-30.md).

- Отдельно проверенные публичные сведения о месте, даже официальный бизнес по тому же адресу, остаются display-only site evidence с точным OSM anchor/snapshot, отношением, датой, издателем, лицензией и источником. Не заменять исходный OSM заголовок, не передавать такие сведения в исследование/генерацию как доказательство здания, не создавать поисковый alias. Следующие независимые проверки добавлять отдельным отчётом и строками к замороженной выборке; не заменять её. См. [второй аудит](doc/samui-benchmark-audit-round2-2026-12-30.md).

- Решение владельца 31.12.2026: «разожми ии бета генерацию, она стала слишком строгой». Для ИИ Бета достаточно фото именно этого объекта (можно частичного) и одного подтверждённого проверяющим запросом признака формы; полный вид и полная геометрия предпочтительны, но не обязательны. Не возвращать прежние обязательные условия. Без изменений: тождество объекта, права на фото, отвергнутые признаки не используются, признаки разных фото не смешиваются, нет повторов после модерации, платное только по кнопке.

## Adding a city: implementation and release checklist

- Define the exact geographic coverage (not a bounding box advertised as a city), a dated map snapshot, and licensed/open geometry and historical evidence sources. Record source URLs, licenses/attribution, checksums and repeatable build steps. Validate unique feature IDs, polygon integrity and bounds; exclude incomplete geometry. Link historical facts only with exact distinctive identities/address and geometry, audit ambiguous and rejected matches, and preserve source-reported versus independently checked versus AI-found and unknown values. Never turn premises/site/organization facts into building facts.
- Keep large catalogs disk-indexed with bounded spatial/search queries, explicit pagination, concurrency/memory limits and independently enabled/rollback-capable city packs. Verify startup and concurrent viewport memory on real-size fixtures. City IDs, feature IDs, house/illustration IDs and all cache keys must remain stable and city-scoped; preserve the old cities and old API clients.
- Use the shared backend-first flows for search, feed, nearby buildings, citations, explicit licensed photo discovery, and both classic/beta asynchronous illustration generation when supported. Keep job stages, quota/owner checks, durable single-flight reservations, failure journal, reconnect/restart behavior and capability flags consistent; the UI cannot initiate expensive work implicitly. An unknown or mismatched building, missing licensed photo, or unsupported capability must be shown honestly. Never take protected Google/Booking/other source photos or weaken exact-building identity/licensing to fill a card.
- Check UI parity in both designs of the sister steria-ui repo: city choice, cards, search/nearby, navigation, citations, photos/illustrations and shared reference loader; disable unsupported capabilities explicitly instead of silently routing to Petersburg. Test actual data and wrong-city/ambiguous/no-data controls, identity/photo/source calibration, auth/quota/dedup, restart/error paths and memory. Run test/vet/race and post-release real API/browser QA, no paid checks unless explicitly authorized. Sync server and UI version/release notes and «Что нового?» against the whole diff before publishing.

- «Москва» — платный пилот по решению владельца 30.12.2026 только по
  [замороженным 10 ID](doc/msk-yandex-pilot-10.json) SHA256
  65e3614003f7b2d3d5f3c9dd7a9059e353c7a894f70b56cf5f5cedf958e2f374
  из независимой выборки 96. Только отдельный явный запрос владельца:
  текст до 2 Yandex Search API запросов и 1 Alice AI LLM Flash extraction
  (≤8000 байт промпта, ≤1500 выходных токенов); фото максимум 1 Yandex
  image discovery на тот же контур и бесплатная проверка точных Commons
  file metadata. Консервативный долговременный общий максимум 40 ₽
  резервов (3 ₽ факты + 1 ₽ фото на ID); резерв не сбрасывается после
  ошибки, кэширования, суток или рестарта, не расходует пилот Самуи.
  Ноль платных рисунков в пилоте, никаких автоматических платных запросов.
  Обычный /photo и открытие карточки только бесплатный Commons;
  discovery=yandex — явный отдельный запрос с проверкой роли, списка,
  cooldown и общего бюджета. При любом активном московском пилоте
  прежний платный /purpose для Москвы недоступен; старые данные
  сохраняются. Standalone выключен; флаги контейнера включаются только
  по согласованию публикации и имеют явный отключающий env. До публикации
  CI и тесты; реальный счёт сверять отдельно, не искать обходы бюджета.
- Фото Москва: точный корпус/строение/номер, источник QID/категория и
  предметная координата только из проверенной привязки; не подменять
  геометрию координатой камеры, не выбирать один корпус из многозданийного
  кадра. Указатели HOITH — только discovery, не права и не доказательство
  фасада. Новые CC BY-SA фото только для показа неизменённого Commons
  снимка с автором, ссылкой, лицензией; usage=display_only и запрет
  классической/бета генерации (клиент, API, сервис, worker/restore).
  Не загружать найденные Яндекс image/thumbnail URL: только Commons
  File page для повторной проверки. Не мигрировать старый СПб набор без
  отдельного решения, не удалять готовые рисунки. Цель 95% оценивать
  по независимой фиксированной выборке 96, отдельно verified precision,
  verified recall, отказы, неоднозначности и ошибки; новый pointer или
  синтетический тест не считается верным фото.

## Unified Yandex expense accounting (owner decision, 31 December 2026)

- Every physical paid Yandex HTTP dispatch must have a durable pre-send event and safe terminal outcome in the common server-side AI expense journal. This covers existing classic/beta/paired/approximate/night drawing, vision/review, photo discovery, purpose, biography, legacy/managed/city and future unified research; no unmetered fallback and no automatic replay of unknown requests. Keep the existing single-flight, explicit intent and job/pilot/owner limits; reservations are not charges and their historical estimates must not be added to the new summary.
- The owner-only settings API shows recorded tariff-based estimated charges, known unresolved exposure, unpriced/partial requests and historical coverage separately. A provider usage count is not an invoice: do not present known estimates, rejected calls or unknown outcomes as exact debit; never reconstruct pre-journal spend. Use the published tariff version, currency and rounding, preserve old records, no raw provider data, secrets, prompts, URLs or personal identities. Persistence or lock failure disables paid dispatch rather than silently dropping accounting.
- Release the accounting server before enabling unified paid search; verify with mock transports for all provider endpoints, retries/unknown/restart/storage failures, owner authorization, exact CI, and read-only settings on the deployed UI. Do not execute paid production tests.

## Unified building research (owner approved 31 December 2026)

- One explicit «Найти сведения» action under «Дополнить карточку» for all cities and designs. Read existing local licensed facts before any paid operation, and request only the fields missing on the server: construction year, architect, architectural style, current and original purpose. Never erase known fields, infer construction from opening, or turn a site/tenant into a building. Return partial/empty/failure/unknown distinctly; shared durable result survives closing and restart. Keep existing loader artwork and animations.
- New paid retrieval reads only exact configured public hosts after separate source-policy review; official registries, museums, architecture sites and news may qualify, but a Yandex URL/snippet alone never qualifies. Open the actual page; obey robots, AI/content signals, paywalls, access restrictions, SSRF/redirect bounds and exact-building address/identity. Store small attributed facts, not source prose, as AI-found; source datasets remain source-reported, conflicting literal claims remain separately visible. Do not change the photo rights.
- Only the unified search is subject to its new durable 3 RUB maximum reservation per job, 5 user/100 ordinary aggregate reservations per UTC day and configurable 600 RUB total reserve/day including owner. Owner bypasses ordinary count limits only. Every paid HTTP dispatch is durably registered first; unknown result stays reserved, no automatic retransmission, no silent provider fallback; only bounded plain Search API and Flash extraction. Do not interpret reservation/estimated usage as invoiced cost or a cap for the old drawings/biographies. Paid availability fails closed without explicit configuration; agents do not launch real paid calls without separate approval. Old SPb raw data and API remain compatible; no legacy fallback when unified UI is present.
- Owner goal of 80% coverage is independent from prior Samui >=95% quality gate: freeze representative city samples with missing fields; count a building as hit only on independently corroborated useful *new* physical-building field with exact identity. Report numerator/denominator, unknown/ambiguous/ineligible/failed, per-field accuracy, wrong-building dates, and cost separately. Do not call candidate count, synthetic test or source-tag match achieved coverage.
