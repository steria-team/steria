FROM golang:1.26-alpine AS build
WORKDIR /src
COPY go.mod main.go ./
COPY internal ./internal
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /steria .

FROM scratch
COPY --from=build /steria /steria
USER 65532:65532
EXPOSE 5000
ENTRYPOINT ["/steria"]
