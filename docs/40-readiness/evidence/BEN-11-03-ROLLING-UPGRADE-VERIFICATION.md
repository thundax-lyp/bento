# BEN-11-03 滚动升级与中断恢复

## 2026-12-15 双副本功能验收

用户经 MASTER 核准在独立双副本 K3s、真实 OIDC 和原生 DSH 长连接下，用相邻且程序有差异的两个主干构建完成功能验收，仅在独立资源执行升级和中断恢复，生产版本与负载另验。原答为“核准上述功能验收和独立演练”。运行编号 `ben1103-d22f849`。受控原件由维护，按运行编号查阅 `normal.log`、`interrupted.log` 和 `delta.log`。

主干第一父链 `f8cf4738baa154318de537658ef145199ed89ba9` → `fc9cd25a9b48777fdf0e7e6e8e1de539b81399a4`。后者的 Server 树与起点 `d22f849` 一致。#179 新增 HostPath 物理回收配置校验。对同一份缺少销毁配置但开启物理回收的配置执行两版 loadConfig，旧版接受，新版拒绝。演练关闭该可选功能。两版均已含下文历史迁移列，均验证为 timestamp with time zone。

| 构建    | 实际 Server imageID（SHA-256）                                     | 进程 SHA-256                                                       |
| ------- | ------------------------------------------------------------------ | ------------------------------------------------------------------ |
| f8cf473 | `c6b1c8b318ac8acfadeb23db79644c39419d2e3e91fdc94dc17bbe940db7d823` | `e44e3967a7984ccca9d5ebe99c37d110ec918eaca63d2e8155f4e7224c3ae817` |
| fc9cd25 | `912264c34c2418d97c84c00cbe96cef32fc74203ae1232ca088323659d61a992` | `830852a5615c1545cd4df26e11668ef6427decd959251db54853a042d9a45e65` |

独占单节点 K3s v1.34.1+k3s1、Agent Sandbox v1.0.10、PostgreSQL 17.11、Keycloak 26.8.2，真实 Kubernetes Provider，两个静态 64 Mi RWO HostPath 卷。原生 DSH 来自 deploy/images/dsh，镜像 ID `9281d4b32b29f2aa5b2d3ddd73080cbe2c11e0b8f6f46d95dc69a7febb75eda9`。各轮独立空库、平台与沙盒命名空间、存储类及卷目录。OIDC 由副本内回环 TCP 转发至独立 Keycloak，部分 Server 首次启动早于转发器而重启，就绪后才放行。Chromium 经测试 TLS 转发定向连接指定副本，另经集群 Service 检查门户响应。

### 复跑及判据

1. 按下文历史入口准备独占 K3s 和控制器，改用 Linux AMD64，按上述 SHA 构建并核对 revision、imageID 和 `sha256sum /proc/1/exe`。用当前 DSH Dockerfile 构建同一沙盒镜像，两轮固定不变。按[历史脚本](../../../scripts/acceptance/ben-11-03-rollout.mjs)的双副本、maxSurge 1、maxUnavailable 0、就绪门和 60 秒进度期限配置两个独立环境。受控脚本分别为 `normal.mjs` 和 `run.mjs`，需在独占环境适配资源名称。历史脚本不可直接替代本轮。
2. 各轮分别执行 `node normal.mjs normal`、`node run.mjs interrupted`，设置 BENTO_ROLLOUT_TEST_KUBECONFIG 指向专用配置。以 Keycloak 授权码流程分别登录两名测试成员，验证回调 303。第一人经默认 Workspace 打开接口分配，在原生 DSH 容器内写入随机文件并从原挂载读回。第二人受 Pod 配额 1 限制，核对 pending_confirmation 和操作 Location。通过访问接口签发入口，Chromium 访问后以 CDP 核对 /api/remote.mux 的 101 及双向帧。
3. 在连接存续时更新 Server 镜像。直接访问旧、新 Pod 对比 Workspace、运营处置、原操作及同键重放，核对 Service 门户 303。正常轮放行两份候选，中断轮只放行第一份并在其上建立连接。保留第二份就绪门直至 ProgressDeadlineExceeded，核对健康端点和操作后执行 `kubectl rollout undo deployment/bento-server --to-revision=<升级前修订>`。此处只回退可兼容的应用版本，不回滚数据库。
4. 分别核对退出副本连接关闭和客户端重新进入成功。解除配额，更新原 Sandbox 的取证注解触发对账，在恢复后的副本轮询同一操作至 succeeded。比对两份 Sandbox UID、活动 Pod 和 PVC UID、PV UID 与文件摘要，检查两个成员各一条绑定且总计两个 Sandbox、两个 Pod 和两个 PVC。仅清理本次独占容器、临时卷、网络、测试身份及运行凭据。

### 滚动升级

旧版 pgdw4 受理 `b60c54f0-7de3-486f-8061-227f4c560f71`。与新版 zkq2x 混合期查询及重放一致。旧连接关闭前发 6 帧、收 14 帧。旧 ReplicaSet 从 2 降为 0，新版 gst7s 与 zkq2x 接管。新连接 101，收发各 5 帧。新版查询原操作成功，待分配 Sandbox UID `70d2c4bc-9232-4090-8a39-2dd3ea202e9f` 不变。活动 Workspace `c9978e63-a4d1-492b-b075-7670b375cdf6`，原 PV UID `3b3f3e28-b2c9-4c1c-8881-c95eecdfa5b4`，文件 SHA-256 `0c469f591f4c3f74c4686addec3117d765ef36c02371d82a6fcc7bcc662d32fe` 一致。脚本退出码 0。

### 独立中断与恢复

初次部署复用了已分配的 Service 地址，改为单独创建 Service 后才开始本轮。一次重复启动在登录阶段停止，数据库核对每成员只有一条记录。旧版 884r8 受理 `dc2cdd5a-5872-4358-aed3-5ddb67cd7b80`，与新版 66h79 比对一致。旧连接关闭前发 6 帧、收 14 帧。EndpointSlice 显示退出中的 884r8 与受阻候选 c5g8b 均未就绪，旧版 9vnss 和新版 66h79 均就绪。新连接收发各 5 帧，Deployment 报 ProgressDeadlineExceeded。

回退后 9vnss 和 rcxxb 均恢复旧版镜像及进程摘要。66h79 的连接在回退时关闭，恢复后重连 101，收发各 5 帧。由 9vnss 查询原操作成功，待分配 Sandbox UID `89237e5e-18a7-4109-95a1-3819e9c70db6` 不变。活动 Workspace `f0ecc423-44a0-481c-8b39-57e72b9c11df`，PV UID `c7c15377-dee5-4e45-a346-370ac289f126`，文件 SHA-256 `bd2b684a6f88e73dceb4dcb9968d7bc3a26350d21f46c322201c95ad76858f6e` 一致。脚本退出码 0。

两轮均由原受理副本以外的副本接续查询，未另建操作或重复分配，原活动资源与文件均通过第 4 步断言。接手按外部可观察的操作 ID、结果与资源判定，不推断后台工作线程归属。BEN-11-03 在核准范围通过。生产发布版本、多节点入口排空、负载与连续性指标、后端维护和运营告警审计仍按 [K8S-P09](../KUBERNETES-PRODUCTION-CHECKLIST.md#k8s-p09-滚动升级运营告警与维护) 等生产清单另验。

## 历史演练的范围与版本

BEN-P02 开发阶段，在任务仓库的 `ce92e202059184e13d4e39fd8d4393ae65b88425` 基线上编写验收入口。运行的是同一仓库中 [PR #82](https://github.com/thundax-lyp/bento/pull/82) 合入前后的两个版本。旧版为 `2a56731f2fb8115b3dcb260bdef25cc46aeb4516`，新版为 `6433f8394451e25f42cf9bb4f0807fdaf1a06fd7`。新版启动时为关停操作增加可空的 `write_release_confirmed_at` 列，并在处置查询中读取它。重新部署旧版时保留该列。验收脚本在升级前确认该列不存在，在混合版本和回退后确认其类型为 `timestamp with time zone`，并核对两版读取原 Workspace 及运营处置结果一致。

演练使用独立单节点 K3s v1.34.1+k3s1、Agent Sandbox v1.0.10、PostgreSQL 17.11、静态 HostPath PV 和真实 Kubernetes Provider。两个 Bento Server Pod 经同一个 Kubernetes Service 提供门户，验收另外用 Pod 转发记录指定副本的响应。通过已有的 [流式应用夹具](../../../scripts/acceptance/fixtures/ben-02-03/main.go) 驱动真实 Bento Gateway 的访问签发、票据兑换和重连。登录部分只使用 OIDC discovery 夹具和预置短期测试会话。传输探针使用集群内 HTTP 和回环 Pod 转发。核准目标的多节点、入口 TLS、真实 DSH WebSocket、目标存储与容量、连续性指标仍待验。

## 复跑与清理

在仓库根目录运行。前置条件为可用的 Docker、kubectl、Node.js、Go，及本轮独有的网络、空数据库和 K3s 节点。将 `FIXTURE_NAME` 设为[滚动升级脚本](../../../scripts/acceptance/ben-11-03-rollout.mjs)生成的 `prefix`，先确认以下资源名空闲。

```sh
docker network create ${FIXTURE_NAME:?}
docker run -d --name ${FIXTURE_NAME:?}-k3s --hostname ${FIXTURE_NAME:?} \
  --network ${FIXTURE_NAME:?} --privileged -p 127.0.0.1::6443 \
  rancher/k3s:v1.34.1-k3s1 server --disable=traefik --disable=servicelb --tls-san=127.0.0.1
docker run -d --name ${FIXTURE_NAME:?}-pg --network ${FIXTURE_NAME:?} \
  -e POSTGRES_HOST_AUTH_METHOD=trust postgres:17
scratch=$(mktemp -d)
chmod 700 "$scratch"
# 等到 docker exec ${FIXTURE_NAME:?}-k3s kubectl get nodes 显示 Ready。
port=$(docker port ${FIXTURE_NAME:?}-k3s 6443/tcp | cut -d : -f 2)
docker exec ${FIXTURE_NAME:?}-k3s cat /etc/rancher/k3s/k3s.yaml |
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
  docker build -t "${FIXTURE_NAME:?}:$ref" "$scratch/$ref"
done
mkdir "$scratch/fixture"
GOOS=linux GOARCH=arm64 CGO_ENABLED=0 go build -o "$scratch/fixture/fixture" \
  scripts/acceptance/fixtures/ben-02-03/main.go
chmod 0755 "$scratch/fixture/fixture"
docker build -f scripts/acceptance/fixtures/ben-02-03/Dockerfile \
  -t ${FIXTURE_NAME:?}:stream "$scratch/fixture"
docker pull node:22-alpine
for image in ${FIXTURE_NAME:?}:2a56731 ${FIXTURE_NAME:?}:6433f83 ${FIXTURE_NAME:?}:stream node:22-alpine; do
  docker save --platform linux/arm64 "$image" | docker exec -i ${FIXTURE_NAME:?}-k3s ctr images import -
done
kubectl --kubeconfig "$scratch/kubeconfig" -n agent-sandbox-system rollout status \
  deployment/agent-sandbox-controller --timeout=120s
BENTO_ROLLOUT_TEST_KUBECONFIG="$scratch/kubeconfig" node scripts/acceptance/ben-11-03-rollout.mjs
```

采集退出码、版本镜像 ID、迁移前后字段类型、Deployment 事件、原卷 UID 和文件 SHA-256。实测 Docker VM 约有 4.7 GiB 可用，默认阈值曾触发 `DiskPressure`。本轮重建独占节点时追加 `--kubelet-arg=eviction-hard=nodefs.available<2%,imagefs.available<2%,memory.available<100Mi`、`--kubelet-arg=image-gc-high-threshold=98` 和 `--kubelet-arg=image-gc-low-threshold=96`，在 Shell 中用引号保护包含 `<` 的参数。一次复验使用一套空环境。记录取证后移除本轮两个专用容器及其卷、本轮网络、三个带 `${FIXTURE_NAME:?}` 标签的镜像和临时 kubeconfig。工作负载命名空间内的 PV 后端目录随本轮 K3s 容器一同移除。

## 实测结果

首轮完整演练在 11:55–11:58（UTC+8）完成。部署 ReplicaSet `567b997cfb` 先以旧版启动两副本。升级期间 `f8f48b5b` 从零扩到一，再扩到二，旧 ReplicaSet 从二缩到一再到零。旧连接中断后，新版签发票据并恢复流。中断轮只放行一个候选副本，第二个候选容器已启动但未加入就绪 Service 端点。Deployment 实际报告 `ProgressDeadlineExceeded`，此时健康旧副本仍读写共享状态，集群内访问 Service 得到 HTTP 303。回退到之前记录的旧版 revision 后，两旧副本就绪，新版连接中断并由恢复后的旧版重新签发和接入。

操作 `db400c77-a384-45f7-97ac-a36fd6e279e2` 在混合版本和回退期间保持 `pending_confirmation`，相同幂等键始终返回原操作。解除配额并更新原 Sandbox 的取证注解后，控制器为同一 Sandbox 创建 Pod，原操作成功。恢复后每个 Workspace 各有一个 Sandbox、一个 PVC 和一个 Pod，等待中的 Sandbox UID 与恢复前一致，原活动 Workspace 的 Pod 与 PVC UID 不变。活动 Workspace 为 `24eda7b0-56dd-46db-b524-104d480731fa`，PV UID 为 `ea3f0d6e-835a-46b3-a064-880795922b44`，文件 SHA-256 为 `13cc10f5d92a956cc2dc48e4015ca68ccd04a99ad1b9c4b0234af5edccec380f`。

复跑在同一独占节点重置业务命名空间、静态 PV、后端目录和数据库后重新部署。用每个 Pod 的 `server` 容器实际 imageID 回查镜像修订标签，旧版为 `sha256:2b80ef0d0621c42187e45179b5b793cebe3016a07f2525aee2bf74015cd88d9f`，新版为 `sha256:9b7752ab5233a159d148c20231affc35e4f9e7725e48f8e6e351e5e093eb4c75`。第二次中断时，EndpointSlice 中旧副本 `567b997cfb-6w8zx` 和新版副本 `f8f48b5b-w4ddn` 均就绪，被阻断的新版副本 `f8f48b5b-p4n2x` 未就绪。

最终脚本于 11:59–12:01（UTC+8）复跑退出码为 `0`。同键待确认操作 `59241f16-1a3f-4893-ba79-05577b1a3f62` 在回退后完成。活动 Workspace 为 `031577d9-316f-4b10-9dc9-64d69dbe5299`，PV UID 为 `0c168eec-c0a2-4733-afad-233ee139aa16`，文件 SHA-256 为 `95f404a23c849049bfad787afaf337970c5cdd674f8103d382da33c827f66d88`。开发阶段完成，核准目标部署和指标等待验收。

## 历史验收记录

2026-12-11，BEN-11-03 在独立双副本 K3s 与 PostgreSQL 上完成相邻版本滚动升级和中断回退。真实 Provider 共享原绑定与 PVC，旧新副本在迁移后读取同一 Workspace 并同键重放同一未决操作。健康旧副本承接请求，回退恢复流连接，原文件 SHA-256 一致。流式后端与身份部分使用测试夹具，核准部署、入口排空与生产连续性指标仍待验。
