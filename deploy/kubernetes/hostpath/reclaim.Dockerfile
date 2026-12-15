# Build context is apps/bento-server.
FROM golang:1.25.3 AS build
WORKDIR /src
COPY go.mod ./
COPY cmd/hostpath-reclaim ./cmd/hostpath-reclaim
RUN CGO_ENABLED=0 go build -trimpath -o /reclaim ./cmd/hostpath-reclaim
FROM scratch
COPY --from=build /reclaim /reclaim
ENTRYPOINT ["/reclaim"]
