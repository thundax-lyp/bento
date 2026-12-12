FROM golang:1.25.3-alpine AS build
WORKDIR /src
COPY apps/bento-server/go.mod apps/bento-server/go.sum ./
RUN go mod download
COPY apps/bento-server/ ./
RUN CGO_ENABLED=0 go build -trimpath -o /out/rbd-destruction ./cmd/rbd-destruction

FROM rancher/k3s:v1.34.1-k3s1 AS kubectl
FROM quay.io/ceph/ceph:v19.2.3
COPY --from=kubectl /bin/k3s /usr/local/bin/kubectl
COPY --from=build /out/rbd-destruction /usr/local/bin/rbd-destruction
ENV K3S_DATA_DIR=/tmp/k3s HOME=/tmp
USER 10001:10001
ENTRYPOINT ["/usr/local/bin/rbd-destruction"]
