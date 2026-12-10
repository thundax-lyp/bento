FROM golang:1.25.3-bookworm AS build
WORKDIR /src
COPY apps/bento-server/go.mod apps/bento-server/go.sum ./
RUN go mod download
COPY apps/bento-server/ ./
RUN CGO_ENABLED=0 go build -trimpath -o /out/bento-server .

# Keep kubectl aligned with the K3s version used for the isolated acceptance.
FROM rancher/k3s:v1.34.1-k3s1
COPY --from=build /out/bento-server /usr/local/bin/bento-server
ENV K3S_DATA_DIR=/tmp/k3s HOME=/tmp
USER 10001:10001
ENTRYPOINT ["/usr/local/bin/bento-server"]
CMD []
