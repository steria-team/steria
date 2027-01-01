FROM golang:1.26-alpine AS base

FROM base AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY main.go ./
COPY internal ./internal
# The build time is what GET /v1/version reports as the last update.
RUN CGO_ENABLED=0 go build -trimpath \
    -ldflags="-s -w -X github.com/steria-team/steria/internal/httpapi.builtAt=$(date -u +%Y-%m-%dT%H:%M:%SZ)" \
    -o /steria .

# Verify and unpack the snapshots independently of the Go sources.
FROM base AS maps
RUN mkdir /pictures
COPY map-data /map-data
RUN set -e; if ls /map-data/spb.geojson.gz.part* >/dev/null 2>&1; then \
      cat /map-data/spb.geojson.gz.part* > /map-data/spb.geojson.gz && \
      rm /map-data/spb.geojson.gz.part*; \
    fi; \
    if [ -f /map-data/SHA256SUMS ]; then cd /map-data && sha256sum -c SHA256SUMS; fi
RUN set -e; cd /map-data; for city in msk bangkok nyc; do \
      if ls "$city.pack.tar.gz".part* >/dev/null 2>&1; then \
        cat "$city.pack.tar.gz".part* > "$city.pack.tar.gz"; \
        sha256sum -c "$city.pack.tar.gz.sha256"; \
        tar -xzf "$city.pack.tar.gz"; \
        rm "$city.pack.tar.gz" "$city.pack.tar.gz".part*; \
      fi; \
    done

RUN set -e; cd /map-data; if ls mytishchi/msk.pack.tar.gz.part* >/dev/null 2>&1; then \
    cd mytishchi; cat msk.pack.tar.gz.part* > msk.pack.tar.gz; \
    sha256sum -c msk.pack.tar.gz.sha256; tar -xzf msk.pack.tar.gz; \
    rm msk.pack.tar.gz msk.pack.tar.gz.part*; fi

FROM scratch
# Needed to load photos over HTTPS.
COPY --from=base /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/
# Mount a volume here to keep the drawings of houses between releases.
COPY --from=maps --chown=65532:65532 /pictures /pictures
# Prepared OSM snapshots are read-only and distinct from the persistent volume.
COPY --from=maps /map-data /map-data
COPY --from=build /steria /steria
ENV GOMEMLIMIT=300MiB
ENV MAP_DATA_CACHE_DIR=/pictures/catalog
ENV MAP_RESEARCH_DIR=/pictures/catalog
ENV MAP_CITY_PURPOSE_ENABLED=true
ENV MAP_DATA_DIR=/map-data
ENV MAP_OSM_ENRICHMENT_ENABLED=true
# New city packs can be independently disabled without changing SPB/Samui.
ENV MAP_METROPOLISES_ENABLED=true
ENV MAP_NYC_ENABLED=true
# NYC paid drawings need a separate deployment opt-in; no legacy paid purpose.
ENV MAP_NYC_PAID_DRAWINGS_ENABLED=false
# Explicit owner-approved one-time pilot; durable cap, no automatic runs.
ENV MAP_MANAGED_RETRIEVAL_ENABLED=true
ENV MAP_MANAGED_RETRIEVAL_PILOT_LIMIT=10
ENV MAP_MANAGED_RETRIEVAL_SOURCE_HOSTS=en.wikipedia.org,th.wikipedia.org
# Owner-approved Moscow pilot only: fixed ten building IDs, shared 40 RUB
# durable reservations, explicit owner actions; standalone defaults off.
ENV MAP_MOSCOW_RESEARCH_ENABLED=true
ENV MAP_MOSCOW_RESEARCH_PILOT_LIMIT=10
ENV MAP_YANDEX_PHOTO_DISCOVERY_ENABLED=true
# Owner-approved first Garden Ring discovery tranche; no automatic dispatch.
# Standalone remains off; explicit false deployment override disables it.
ENV MAP_MSK_PHOTO_EXPERIMENT_ENABLED=true
ENV MAP_MSK_PHOTO_EXPERIMENT_IDS=msk-osm-way-31251336,msk-osm-way-39690142,msk-osm-way-503287431,msk-osm-relation-15540951,msk-osm-way-31793990
ENV MAP_MSK_PHOTO_EXPERIMENT_MAX_VARIANT=1
# Paired controlled strategy on the four previously unresolved targets only.
# Owner must explicitly dispatch; v1 must be entirely terminal; 4 RUB lifetime cap.
ENV MAP_MSK_PHOTO_EXPERIMENT_V2_ENABLED=true
# Explicit owner-only fixed four-target smart discovery; no automatic dispatch.
ENV MAP_MSK_SMART_EXPERIMENT_ENABLED=true
# Explicitly approved fixed night cohort; server refuses after UTC21:10 30 Dec.
ENV MAP_NIGHT_EXPERIMENT_ENABLED=true
# Canary start intentionally disabled; the owner can read historical status.
ENV MAP_NIGHT_GEOMETRY_CANARY_ENABLED=false
# Separate ordinary signed-in mode, no automatic AI action.
ENV MAP_APPROXIMATE_ILLUSTRATION_ENABLED=true
# Owner approved 31 Dec: explicit signed-in building facts, paid guard.
# Existing provider/auth and durable single-writer storage are required;
# do not enable through card GET, illustration or legacy routes. Kill switch
# stays independently configurable in the deployment environment.
ENV MAP_UNIFIED_BUILDING_RESEARCH_ENABLED=true
# Automatic card entry default is private-owner only, capped at 200 RUB/day.
# Explicit emergency override: AUTO_AI_EMERGENCY_OFF=true. Owner pause persists.
# Independently approved curated display-only metadata: private owner mode
# only; exact override CURATED_LANDMARKS_EMERGENCY_OFF=true. No boot retrieval.
ENV MAP_UNIFIED_RESEARCH_SOURCE_HOSTS=ru.wikipedia.org,en.wikipedia.org,th.wikipedia.org,www.gov.spb.ru,www.mos.ru,um.mos.ru,prawdom.ru,www.nps.gov
ENV MAP_UNIFIED_RESEARCH_PER_VISITOR=5
ENV MAP_UNIFIED_RESEARCH_PER_DAY=100
ENV MAP_UNIFIED_RESEARCH_BUDGET_MILLI_RUB=600000
# Owner approved 1 Jan 2027: 1000 RUB/UTC day for the verified owner only.
ENV MAP_UNIFIED_RESEARCH_OWNER_BUDGET_MILLI_RUB=1000000
ENV PICTURES_DIR=/pictures
USER 65532:65532
EXPOSE 5000
ENTRYPOINT ["/steria"]
