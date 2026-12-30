# Moscow photo discovery: canonical Commons CDN title hints

The authorized Moscow Yandex image discovery pilot still makes at most one
paid image-search request and at most three Commons metadata requests per
attempt. After a completed free miss, the existing special route performs
one batched Commons metadata query; neither the spending gate nor retry policy
changes.

A search result can now provide a candidate title from its canonical Wikimedia
Commons **Image** URL when its Page is not a direct Commons File page. This
addresses results whose Page is a Wikipedia article or Commons category.
Accepted forms are HTTPS exact host upload.wikimedia.org and path
/wikipedia/commons/a/ab/Filename.jpg or
/wikipedia/commons/thumb/a/ab/Filename.jpg/960px-Filename.jpg, with the real
MD5-derived filename shard components, supported raster extensions jpg/jpeg/png,
and a matching simple thumbnail suffix. Filenames are decoded once, with
underscores converted in the final File title. The original File page remains
preferred, first 20 result order preserved, max four unique titles, one per
hit. Local-language Wikipedia uploads (including non-free media), other hosts,
ports, userinfo, query/fragment, encoded slashes, unsafe filenames, invalid
hash shards, malformed thumbnail variants, or arbitrary Thumbnail fields
do not produce a hint.

**No Yandex-supplied image or thumbnail URL is fetched, proxied, stored or
returned.** Only a File title is passed to the existing independent Commons
API metadata query. The API must return the pinned title and pass its original
license, author, exact-building/address, facade/single-subject, camera distance,
restrictions and safe URL checks. CC BY-SA remains original display-only,
never generation input. Provider error/limit, unknown rights, wrong corpus and
ambiguous exterior stay rejected. Existing query budgets and gates are not
loosened.

Do not infer newly verified photo coverage from this parser or mocked tests.
A public external reference could be offered in a future separate sourced
link UI only if independently checked and explicitly labeled as an external
reference, not a verified photo. No arbitrary external URL ingestion, proxy,
AI use, or new coverage metric is implemented here.
