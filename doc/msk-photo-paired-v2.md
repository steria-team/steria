# Второй вариант поиска фотографий Москвы: парное сравнение

Первый реальный эксперимент: строго 5 завершённых variant1 запросов,
резерв 5 ₽, оценка по тарифу 4,575 ₽, не фактический счёт. Пять Commons
кандидатов для 4/5 зданий: независимая проверка подтвердила только 1/5
датированный наружный вид с правом показа, ни одного подтверждённого актуального
вида или разрешения на AI. Данные holdout не исследовались.

- Rank2 Дегтярный 6 с1: [2015 точный фасад](https://commons.wikimedia.org/wiki/File:Дегтярный_пер,_6.jpg),
  CC BY-SA 4.0 AKfounder, шильдик «Дегтярный переулок 6», пять этажей, арка;
  [официальный акт p9](https://www.mos.ru/upload/documents/files/2155/AktGIKEECPMeriprsohraneniuDegtyarnii_160921.pdf#page=9)
  связывает название доходного дома В.С. Баскакова и 6с1, [официальная
  адресная точка p335](https://www.mos.ru/upload/documents/files/1934/Prilojenie_4.pdf#page=335)
  в 1,53 м от центра зафиксированного контура. Это датированный частично
  обрезанный уличный фасад, не подтверждение текущего вида; публикация 2022
  о реконструкции упоминает 6с2, поэтому актуальность не утверждается.
  OSM way31251336, frozen geometry SHA256
  42fb637fc541da577f5806d6c70a81362acd10b5bf8bad6ecf07c44d4e89b635.
  Commons pageID41974841, [ревизия1184863705](https://commons.wikimedia.org/wiki/Special:PermanentLink/1184863705),
  original SHA1 380731c0dff27651cae8084301206b227c29c0ac, 960px reviewed
  SHA256 3b51cd83e1529aa033dc9e3a791d18fd6207e0d59a08051d13b16de83d202553,
  normalized source URL digitally verified 217271 bytes. No AI, no overwrite
  of existing better photo/user cache, same 30-day license freshness.
- Rank4 Казанский пер.8: street-wide view from another street, no exact
  house subject, rejected after CC BY-SA licensed visual inspection.
- Rank5 Малая Молчановка7с4: one file explicitly house6, second generic
  street image depicts a multi-story ornate facade; target contour is
  tiny ~5×5m, camera ~30m, no exact structure: both rejected.
- Rank6 Глинищевский3 no retained link, not proof of absence of a photo.
- Rank10 Печатников18с2: file and caption name house16, reject.

## Paired strategy variant2, not dispatched

Same four unresolved IDs (4,5,6,10) only; rank2 verified result excluded.
Separate persistent lifetime reserve max4 physical calls/4 ₽ at 1 ₽ each;
previous five variant1 attempts and 5 ₽ reserve remain immutable. No replay
or reset of variant1. Before variant2, all five variant1 records must be
terminal complete and exactly 5000 millirubles reserved. Unknown or reserved
outcome in variant2 blocks the rest. One exact source-defined query per ID:

- Москва "Казанский переулок 8" фасад здания
- Москва "улица Малая Молчановка 7 строение 4" фасад здания
- Москва "Глинищевский переулок 3" фасад здания
- Москва "Печатников переулок 18 строение 2" фасад здания

Owner-only GET /v1/admin/msk-photo-experiment-v2; POST
/v1/admin/msk-photo-experiment-v2/{id}/2 requires separate explicit action,
existing exact pack and expense guards. Standalone defaults off, Docker
exposes the owner panel only, with deployment kill switch
MAP_MSK_PHOTO_EXPERIMENT_V2_ENABLED=false. Actual dispatch remains separately
authorized per exact tranche. No fallback, no arbitrary query or addresses,
no automated launch, no paid calls on GET. No image/thumbnail fetched,
no production photo cache mutations.

Retained safe source references are not photos. New aggregate diagnostics
count returned hits, inspected/truncated hits, retained unique candidates,
duplicates, malformed/missing/disallowed recognized URL, foreign host,
and explicit contradictory house-number/typed-structure hints in reviewed
literal street name titles. Missing suffix or generic street title does
not pass as verified identity and is not automatically discarded as
contradictory. Exact full address/structure, real exterior, rights and
independent visual proof are still required after discovery. Counters
include no raw untrusted URL, imagery or provider response, and no hidden
metered fallback. Paired comparison cannot establish 80% general accuracy;
at most four new development attempts, holdout remains untouched.
