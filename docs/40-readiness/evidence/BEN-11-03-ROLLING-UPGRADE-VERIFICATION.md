# BEN-11-03 滚动升级与中断恢复

## 范围与版本

BEN-P02 开发阶段，在 C checkout 的 `ce92e202059184e13d4e39fd8d4393ae65b88425` 基线上编写验收入口。运行的是同一仓库中 [PR #82](https://github.com/thundax-lyp/bento/pull/82) 合入前后的两个版本。旧版为 `2a56731f2fb8115b3dcb260bdef25cc46aeb4516`，新版为 `6433f8394451e25f42cf9bb4f0807fdaf1a06fd7`。新版启动时为关停操作增加可空的 `write_release_confirmed_at` 列，并在处置查询中读取它。重新部署旧版时保留该列。验收脚本在升级前确认该列不存在，在混合版本和回退后确认其类型为 `timestamp with time zone`，并核对两版读取原 Workspace 及运营处置结果一致。

演练使用独立单节点 K3s v1.34.1+k3s1、Agent Sandbox v1.0.10、PostgreSQL 17.11、静态 HostPath PV 和真实 Kubernetes Provider。两个 Bento Server Pod 经同一个 Kubernetes Service 提供门户，验收另外用 Pod 转发记录指定副本的响应。通过已有的 [流式应用夹具](../../../scripts/acceptance/fixtures/ben-02-03/main.go) 驱动真实 Bento Gateway 的访问签发、票据兑换和重连。登录部分只使用 OIDC discovery 夹具和预置短期测试会话。传输探针使用集群内 HTTP 和回环 Pod 转发。核准目标的多节点、入口 TLS、真实 DSH WebSocket、目标存储与容量、连续性指标仍待验。

## 复跑与清理

在 C checkout 根目录运行。前置条件为可用的 Docker、kubectl、Node.js、Go，及本轮独有的网络、空数据库和 K3s 节点。先确认以下资源名空闲。

```sh
docker network create bento-c-ben1103
docker run -d --name bento-c-ben1103-k3s --hostname bento-c-ben1103 \
  --network bento-c-ben1103 --privileged -p 127.0.0.1::6443 \
  rancher/k3s:v1.34.1-k3s1 server --disable=traefik --disable=servicelb --tls-san=127.0.0.1
docker run -d --name bento-c-ben1103-pg --network bento-c-ben1103 \
  -e POSTGRES_HOST_AUTH_METHOD=trust postgres:17
scratch=$(mktemp -d)
chmod 700 "$scratch"
# 等到 docker exec bento-c-ben1103-k3s kubectl get nodes 显示 Ready。
port=$(docker port bento-c-ben1103-k3s 6443/tcp | cut -d : -f 2)
docker exec bento-c-ben1103-k3s cat /etc/rancher/k3s/k3s.yaml |
  sed "s/127.0.0.1:6443/127.0.0.1:$port/" > "$scratch/kubeconfig"
chmod 600 "$scratch/kubeconfig"
kubectl --kubeconfig "$scratch/kubeconfig" apply -k deploy/kubernetes/controller
```

本轮节点使用 ARM64。如节点为 AMD64，将下列 Go 和 Docker 目标架构改为 AMD64。每个镜像构建自对应 Git 对象，无需切换 checkout。部署脚本提供两副本配置、调度与探针覆盖、静态卷和演练专用凭据。

```sh
for ref in 2a56731 6433f83; do
  mkdir -p "$scratch/$ref"
  git archive "$ref" apps/bento-server | tar -xf - -C "$scratch/$ref"
  GOOS=linux GOARCH=arm64 CGO_ENABLED=0 go -C "$scratch/$ref/apps/bento-server" \
    build -trimpath -o "$scratch/$ref/bento-server" .
  chmod 0755 "$scratch/$ref/bento-server"
  cat > "$scratch/$ref/Dockerfile" <<IMAGE
FROM rancher/k3s:v1.34.1-k3s1
LABEL org.opencontainers.image.revision="$(git rev-parse "$ref")"
COPY bento-server /usr/local/bin/bento-server
ENV K3S_DATA_DIR=/tmp/k3s HOME=/tmp
USER 10001:10001
ENTRYPOINT ["/usr/local/bin/bento-server"]
IMAGE
  docker build -t "bento-c-ben1103:$ref" "$scratch/$ref"
done
mkdir "$scratch/fixture"
GOOS=linux GOARCH=arm64 CGO_ENABLED=0 go build -o "$scratch/fixture/fixture" \
  scripts/acceptance/fixtures/ben-02-03/main.go
chmod 0755 "$scratch/fixture/fixture"
docker build -f scripts/acceptance/fixtures/ben-02-03/Dockerfile \
  -t bento-c-ben1103:stream "$scratch/fixture"
docker pull node:22-alpine
for image in bento-c-ben1103:2a56731 bento-c-ben1103:6433f83 bento-c-ben1103:stream node:22-alpine; do
  docker save --platform linux/arm64 "$image" | docker exec -i bento-c-ben1103-k3s ctr images import -
done
kubectl --kubeconfig "$scratch/kubeconfig" -n agent-sandbox-system rollout status \
  deployment/agent-sandbox-controller --timeout=120s
BENTO_ROLLOUT_TEST_KUBECONFIG="$scratch/kubeconfig" node scripts/acceptance/ben-11-03-rollout.mjs
```

采集退出码、版本镜像 ID、迁移前后字段类型、Deployment 事件、原卷 UID 和文件 SHA-256。实测 Docker VM 约有 4.7 GiB 可用，默认阈值曾触发 `DiskPressure`。本轮重建独占节点时追加 `--kubelet-arg=eviction-hard=nodefs.available<2%,imagefs.available<2%,memory.available<100Mi`、`--kubelet-arg=image-gc-high-threshold=98` 和 `--kubelet-arg=image-gc-low-threshold=96`，在 Shell 中用引号保护包含 `<` 的参数。一次复验使用一套空环境。记录取证后移除本轮两个专用容器及其卷、本轮网络、三个带 `bento-c-ben1103` 标签的镜像和临时 kubeconfig。工作负载命名空间内的 PV 后端目录随本轮 K3s 容器一同移除。

## 实测结果

首轮完整演练在 11:55–11:58（UTC+8）完成。部署 ReplicaSet `567b997cfb` 先以旧版启动两副本。升级期间 `f8f48b5b` 从零扩到一，再扩到二，旧 ReplicaSet 从二缩到一再到零。旧连接中断后，新版签发票据并恢复流。中断轮只放行一个候选副本，第二个候选容器已启动但未加入就绪 Service 端点。Deployment 实际报告 `ProgressDeadlineExceeded`，此时健康旧副本仍读写共享状态，集群内访问 Service 得到 HTTP 303。回退到之前记录的旧版 revision 后，两旧副本就绪，新版连接中断并由恢复后的旧版重新签发和接入。

操作 `db400c77-a384-45f7-97ac-a36fd6e279e2` 在混合版本和回退期间保持 `pending_confirmation`，相同幂等键始终返回原操作。解除配额并更新原 Sandbox 的取证注解后，控制器为同一 Sandbox 创建 Pod，原操作成功。恢复后每个 Workspace 各有一个 Sandbox、一个 PVC 和一个 Pod，等待中的 Sandbox UID 与恢复前一致，原活动 Workspace 的 Pod 与 PVC UID 不变。活动 Workspace 为 `24eda7b0-56dd-46db-b524-104d480731fa`，PV UID 为 `ea3f0d6e-835a-46b3-a064-880795922b44`，文件 SHA-256 为 `13cc10f5d92a956cc2dc48e4015ca68ccd04a99ad1b9c4b0234af5edccec380f`。

复跑在同一独占节点重置业务命名空间、静态 PV、后端目录和数据库后重新部署。用每个 Pod 的 `server` 容器实际 imageID 回查镜像修订标签，旧版为 `sha256:2b80ef0d0621c42187e45179b5b793cebe3016a07f2525aee2bf74015cd88d9f`，新版为 `sha256:9b7752ab5233a159d148c20231affc35e4f9e7725e48f8e6e351e5e093eb4c75`。第二次中断时，EndpointSlice 中旧副本 `567b997cfb-6w8zx` 和新版副本 `f8f48b5b-w4ddn` 均就绪，被阻断的新版副本 `f8f48b5b-p4n2x` 未就绪。

最终脚本于 11:59–12:01（UTC+8）复跑退出码为 `0`。同键待确认操作 `59241f16-1a3f-4893-ba79-05577b1a3f62` 在回退后完成。活动 Workspace 为 `031577d9-316f-4b10-9dc9-64d69dbe5299`，PV UID 为 `0c168eec-c0a2-4733-afad-233ee139aa16`，文件 SHA-256 为 `95f404a23c849049bfad787afaf337970c5cdd674f8103d382da33c827f66d88`。开发阶段完成，核准目标部署和指标等待验收。

## 历史验收记录

2026-12-11，BEN-11-03 在 C 线独立双副本 K3s 与 PostgreSQL 上完成相邻版本滚动升级和中断回退。真实 Provider 共享原绑定与 PVC，旧新副本在迁移后读取同一 Workspace 并同键重放同一未决操作。健康旧副本承接请求，回退恢复流连接，原文件 SHA-256 一致。流式后端与身份部分使用测试夹具，核准部署、入口排空与生产连续性指标仍待验。
