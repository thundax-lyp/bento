# BEN-06-02 Bento 副本与入口实例故障

两轮应用新请求分别用时 5.885 秒和 5.467 秒，原文件读回分别用时 54.438 秒和 51.792 秒。WebSocket 升级时间另计。相关 PR [#168](https://github.com/thundax-lyp/bento/pull/168)。

适用 BEN-A04、BEN-P01。历史验证基线为 `4464143`。复用 [#51 的 Gateway 共享授权](https://github.com/thundax-lyp/bento/pull/51)、[#56 的共享登录尝试](https://github.com/thundax-lyp/bento/pull/56)和 [#64 的平台部署](BEN-06-01-DUAL-CLUSTER-VERIFICATION.md)。

## 2026-12-14 A 线单项验证

**BEN-06-02 在 A04 / P01 本行核准的等效环境通过。** 用户核准在受控主机的 l2 独占网络内验证两类实例故障。每轮一名成员保持原生 DSH 活跃并持续请求，另一名成员首次分配未决。两轮间恢复完整容量。以故障发生为起点，60 秒内新请求成功，600 秒内原成员重连并读回原路径文件。对照故障前后已确认的文件内容与操作记录，要求零丢失、健康副本接手原操作、无额外实例或卷。单机共享内核、磁盘和物理网络，生产峰值负载、节点故障及 P01 整组另验。

### 基线与环境

- A 线任务基线 `d6e5e4c4cd952f0c229b9b2f2b3c2a61f8635579`，#167 后快进至 `51c088af3eeb61accd97b7bacb2775f043917427`。`git diff --name-only 9a2275c HEAD` 仅涉及 Readiness。复用 [06-01](BEN-06-01-DUAL-CLUSTER-VERIFICATION.md) 的 Server `9a2275c-r1` 和 DSH `2439893`。后者运行 `dsh --version` 为 `0.2.2-rc.5`，PDF 包 `client.mjs` 的 SHA-256 为 `78e70b894a01c2ded1ec5417aa035fc3c4653e4c0ee4038c9d43e9597cff1e6b`。
- 常驻环境通过 `kubectl get pods` 和逐 Pod `exec -- sha256sum` 回读。两个 Server 均为 `805f4ec`，镜像 ID 前缀 `bd0934e51281`，二进制 `3f6a8ec9c68022144c18ae1295736b7e6065c1814530a6db15dc42f5a0a978dd`。两份 DSH 均为 `364cea8`，镜像 ID 前缀 `42c184dcfebe`，二进制 `36f86742e0c3cc1c3b2dbaa6582ee00b0c37bc4f5a190f7531b5303bf3efb6d9`。保留常驻回环入口、数据和卷。
- 隔离目录 `ben0602-d6e5e4c`。在空目录用独立成员配置及 CA 执行 `bash prepare.sh`、`bash start.sh`、`bash deps.sh`，独立 Keycloak 由 `bash idp.sh` 启动。两套 K3s `v1.34.1+k3s1` 各有一个控制面兼工作节点、一个工作节点，逐集群 `kubectl get nodes` 回读四节点 Ready。入口前使用独占网络内的 TCP 转发器，连接失败时重试另一台 Nginx，TLS 在 Nginx 终止。

### 装配与复跑

1. 以 06-01 的双集群部署为基础，在本线独占目录中运行。平台、沙盒的 kube-system UID 前缀为 103212f6、9723929f。每节点限 2 CPU、2 GiB。首次装配误将 CSI 与控制器也扩至两副本，已恢复各一副本。CSI 首次报挂载传播错误，在沙盒首节点内执行 `bash mount.sh`，将 kubelet 挂载改为共享。首次 PVC 因无可用拓扑等待，确认无 PV、原 CSI Pod 已终止后清除其失败对象并由 StatefulSet 重建。回读 PluginRegistered、RWOP PVC Bound。三个 DSH 实例都由首节点的 HostPath CSI 提供存储。
2. `bash ready.sh` 检查 DNS、镜像、控制器、数据库和证书，`bash app.sh` 部署。平台两节点各运行一份 Nginx 1.27 与一份 Server。两个 Server 镜像 ID 前缀 da9d33bc，二进制 SHA-256 均为 `152a5da75aee4fa9772344c593a00e5f50d3ec7d682ccc4662e497188cf4e41b`。DSH Pod 镜像 ID 前缀 7a6c162c，二进制与上文一致。固定模型响应，未考核模型输出。Provider 经独立沙盒 API 工作，应用路径经平台节点私网到 DSH 3000，网络策略仅允许两个平台节点地址。
3. 在全新测试域下执行 `bash run.sh`。Chromium 160.0.8195.19 信任独立 CA，经 HTTPS、Keycloak 26.8.2 登录，首次补齐临时账号邮箱。初次等待导航 180 秒超时，原 Pod Ready 后重登恢复。一次上传遇到 ERR_NETWORK_CHANGED，未计入确认写入。重新运行后浏览器调用原生 fileUploads/upload，校验返回的 attachmentId 并通过 session/prompt 提交附件。已确认文件 `ben0602-1797238025867.txt` 为 36 字节，SHA-256 为 `478f758025c05da0c5b3800a793efb131f7571f14cc9b783079e263bfa2db5d4`。
4. 先执行 `bash exercise.sh server`，待双副本及双入口重新 Ready 后执行 `bash exercise.sh ingress`。首次浏览器脚本在创建第二页时报错，改用显式 BrowserContext 后才进行故障注入。每轮保持 target 的原生 WebSocket，另页对默认 Workspace 串行 GET，每次完成后等 500 ms。另一个账号通过成员接口 POST 打开，收到 202，查询操作为 pending_confirmation 且已有 Pod 与卷后执行 `bash snapshot.sh`。分别选中连接所属 Server 或实际响应的入口，在独占平台执行 `kubectl -n bento-platform delete pod <目标> --grace-period=1 --wait=false`。以发起删除前的时间为起点，记录健康路径响应时刻，另用故障后才发出的重投确认新请求时限。用原 Idempotency-Key 重投并查询原操作至 succeeded。
5. 浏览器重新从门户进入原生 DSH，核对兑换 303、文档 200、WebSocket 101、输入框和 session/events 内原文件名与摘要。另在原 Pod 以 `sha256sum /workspace/.dsh/attachments/v1/files/47/<摘要>/<文件名>` 逐字节读回，计时到哈希匹配。浏览器核对附件记录，文件内容由原 Pod 读取。再运行快照，对比 default_workspace 与按 UID 排序的 Sandbox、Pod、PVC 和 PV。复跑须使用新成员、独立卷和新域名，勿在已有绑定上重复首次分配。

### 两轮结果

下表为 2026-12-14 UTC，延迟单位为秒。GET 列记录恢复观察，可能含在途请求。以故障后新发的同键 POST 判定入口恢复，二者均在 60 秒内返回。文件读回均在 600 秒内完成。

| 退出实例 | 起点         | GET 200 | 原键 202 | 重连 101 | 原操作完成 | 原文件读回 |
| -------- | ------------ | ------- | -------- | -------- | ---------- | ---------- |
| Server   | 08:48:24.826 | 4.491   | 5.885    | 4.498    | 21.794     | 54.438     |
| Nginx    | 08:50:17.934 | 1.861   | 5.467    | 6.956    | 18.386     | 51.792     |

- Server 轮以 gateway_connection_slot.owner_id 对照启动日志，连接由 platform 上的 4m4np（UID 前缀 4f8eb750）承载。删除后 274 ms 观察到断连，platform2 的 gp9gk（8cd8e6d4）接手连接。EndpointSlice 从 .8、.66 变为 .9、.66。入口不变，Service 按 ClientIP 亲和。control 的 `f4f79bf0-223a-4ded-b06e-21ec594a6aca` 重投与完成 ID 一致。14 次连续查询均为 200。
- 入口轮从 platform 的 gkw2x（f2e89602）切换至 platform2 的 x5z6z（583f2750）。TCP 前端在 510 ms 后记录切换，响应头 X-Entry 从 198.19.246.2 变为 198.19.246.6，原连接在 2.394 秒时关闭。两个 Server 均未退出。operator 临时账号使用普通成员路径，`6d21b919-eff9-4557-bbd9-3d8187b36fdf` 重投与完成 ID 一致。15 次连续查询均为 200。
- 两轮 target 的已确认操作 `f4a86a3e-628d-48c7-a433-ed74e9ff19e4`、绑定和文件摘要均未变，确认写入 RPO 0。以未决分配覆盖结果确认前的操作接手，未另测上传中断。Server 轮故障前后各两组资源，入口轮保留上一轮空闲成员，各三组。四类 UID 集合分别比较无差异。以下为 UID 前缀。

| 成员     | Sandbox  | Pod      | PVC      | PV       |
| -------- | -------- | -------- | -------- | -------- |
| target   | 9cdf70bf | af61b02c | d7ca4769 | b7b50826 |
| control  | 090a98e8 | a27302b8 | fc0b5100 | 3ea1e520 |
| operator | cdc61695 | 26dc6e3b | fefcf008 | 724376ee |

本线目录留存现场脚本和日志，`sha256sum server2.log ingress.log` 分别为 `e7646ba8885dbe41e0bbb76dff3aa07123cfc1e94ff499570ba89c97d2e247e3`、`f3fb7e7ae59f9b3541e3d91978564037ebc3dd45e8298526f0d8c1727d998c7c`。下文为历史隔离验证。

## 历史版本与验证条件

保存记录的 [PR #67](https://github.com/thundax-lyp/bento/pull/67) 最终候选为 [`c7888fb248be`](https://github.com/thundax-lyp/bento/commit/c7888fb248be0e09cc73741cb97c2825e0655e14)。现存记录未把所述运行明确绑定到该候选，实际运行 SHA 待核实。

## 隔离复跑

准备专属 PostgreSQL 17、Playwright Core 与完整 Chromium。使用仅绑定本机的测试数据库。测试为每类故障创建并删除独立 PostgreSQL schema，并起停自己的子进程和本机监听器。DSN 用于隔离测试，不写入日志。HTTPS 使用本地测试证书，浏览器将测试环境域映射到本地端口。测试通过实际 Bento HTTP 路由、签名 OIDC、PostgreSQL 和 Gateway，仅用受控 Provider 与磁盘文件替代 Kubernetes Sandbox 和 DSH。

```sh
BENTO_AUTH_TEST_DATABASE_URL='<专属测试数据库 DSN>' \
BENTO_TEST_PLAYWRIGHT_MODULE='<playwright-core/index.mjs 的绝对路径>' \
BENTO_TEST_CHROMIUM='<完整 Chromium 可执行文件的绝对路径>' \
  go -C apps/bento-server test -race ./internal/server \
    -run '^Test(PlatformFailoverBrowser|PortalLoginLogoutAcrossReplicasBrowser)$' -count=2 -v
kubectl kustomize deploy/kubernetes/platform
npm run check
```

1. 每轮启动两个 Bento 进程、两个入口代理进程和一个稳定的本地 HTTPS 前端。入口和 Bento 的响应标记用于核对真实代理路径。原用户从门户授权后经 Gateway 读回磁盘文件，另一用户留下一个已持久化、尚未获回执的首次分配。第三个浏览器停在已发起 OIDC 登录的授权跳转前。
2. 对实际正在处理分配的 Bento 进程发送 SIGKILL。确认其监听不可用，原入口仍在，健康 Bento 继续处理新请求。另起一轮，单独停止承载请求的入口代理。确认原 Bento 仍在，健康入口转发新请求。
3. 两轮分别核对未确认请求中断，已有门户与 Gateway 会话经正常 HTTPS 读回原文件，健康 Bento 完成故障前创建的 OIDC 登录尝试。以数据库中的原操作 ID 查询待确认状态，重投同一请求，再核对原 ID 成功和原分配的卷、实例绑定。比较故障前后受控实例数。输出 UTC 故障起点、目标 PID、原 ID、健康请求恢复、文件读回、操作完成及资源计数。

## 2026-12-10 本地结果

Go 1.25.3、Node.js 22.23.2、Playwright Core 1.61.1、Chrome for Testing 158.0.8127.18 和独立 PostgreSQL 17.11。两组故障分别重复两次，登录登出回归同步通过。下表起止为 UTC，三列耗时分别止于健康路径返回新请求、原会话读回文件和同一未决操作查询成功。

| 故障进程          | SIGKILL 时刻     | 原操作 ID                              | 新请求 | 原文件 | 操作完成时刻及耗时     |
| ----------------- | ---------------- | -------------------------------------- | -----: | -----: | ---------------------- |
| Bento 故障第 1 轮 | 05:33:09.666702Z | `d97788d2-bed1-4772-9045-8c377230a6d3` |  31 ms | 100 ms | 05:33:09.820Z / 154 ms |
| 入口故障第 1 轮   | 05:33:12.613014Z | `bf4ad857-dd8e-47c2-92cc-73a75c110567` |  32 ms | 114 ms | 05:33:12.793Z / 180 ms |
| Bento 故障第 2 轮 | 05:33:19.700508Z | `f3615666-18ad-4776-8e59-ab2acf5699dd` |  33 ms | 219 ms | 05:33:19.992Z / 292 ms |
| 入口故障第 2 轮   | 05:33:22.684276Z | `f42e2235-2c13-4a00-ab86-ef8beb187489` |  34 ms | 192 ms | 05:33:22.946Z / 262 ms |

四次均先查到原操作待确认，再完成原 ID。每轮 Provider 记录受控实例 2 → 2，PostgreSQL 已确认绑定 1 → 2。首次分配的三次 Ensure 复用同一 Workspace、分配键和模板。仓库检查与 Kustomize 渲染通过，确认门户及环境域仍指向同一 Bento Service。

开发状态为「已实现」。核准部署的全量实测与生产时延验收保持「受阻」。

## 核准部署复验

[平台 Deployment](../../../deploy/kubernetes/platform/server.yaml) 按三个 Bento 副本和三个节点配置调度约束。[Ingress](../../../deploy/kubernetes/platform/ingress.yaml) 使用目标环境提供的高可用 IngressClass。部署 overlay 应使用跨节点的至少两个实际入口代理实例，将门户和环境通配域指向同一高可用前端，保持原始 Host、TLS 和流式代理。前端应移除失效代理，入口控制器应只向就绪的 Bento Service 端点发送新请求。分别用控制器端点、Bento EndpointSlice 和逐请求记录确认故障域与路径，避免将同一进程的不同处理器计为两个实例。

在核准负载下分别停止处理中的 Bento Pod 和承载流量的入口代理 Pod，两轮间恢复完整容量。复用同一 HTTPS 用户入口和对账步骤，额外保存实际 Ingress、Bento、Sandbox、Pod 和 PVC UID、已确认文件校验值及后端实际与受控实例数。分别记录入口恢复、Workspace 访问恢复和已确认写入恢复点，再与核准指标比较。生产目标验证需用真实 DSH、受信证书及管理路径。

## 历史验收记录

历史轮的两类进程故障均已通过隔离 HTTPS 浏览器复验。健康路径处理新请求、完成原登录尝试、保留已授权会话，并用原 ID 完成未决分配。该轮未覆盖核准部署的真实入口、沙盒和生产负载时延。
