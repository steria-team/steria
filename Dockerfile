FROM golang:1.26-alpine AS build
WORKDIR /src
COPY go.mod main.go ./
COPY internal ./internal
# The build time is what GET /v1/version reports as the last update.
RUN CGO_ENABLED=0 go build -trimpath \
    -ldflags="-s -w -X github.com/steria-team/steria/internal/httpapi.builtAt=$(date -u +%Y-%m-%dT%H:%M:%SZ)" \
    -o /steria .
RUN mkdir /pictures

FROM scratch
# Needed to load photos over HTTPS.
COPY --from=build /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/
COPY --from=build /steria /steria
# Mount a volume here to keep the drawings of houses between releases.
COPY --from=build --chown=65532:65532 /pictures /pictures
ENV PICTURES_DIR=/pictures
USER 65532:65532
EXPOSE 5000
ENTRYPOINT ["/steria"]
