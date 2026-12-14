# BEN-06-01 双集群正常路径

核准 MVP 记录支持 A01，缩配双集群补足 P01 本行服务路径。共享物理机上的跨节点实测不证明生产高可用或峰值容量。相关 PR [#149](https://github.com/thundax-lyp/bento/pull/149)、[#166](https://github.com/thundax-lyp/bento/pull/166)。

**BEN-06-01 通过，限 A01 和 P01 本行核准的服务路径。** [核准 MVP 现场记录](BEN-A01-DUAL-CLUSTER-BROWSER-VERIFICATION.md#2026-12-11-核准-mvp-目标)已核对两套集群、实际 Provider 身份、两名成员的持久绑定及 Gateway 到 DSH 的私网流量。[BEN-P01](../../10-requirements/BENTO-REQUIREMENTS.md#生产上线验收)覆盖 BEN-06 全部，生产拓扑、权限和高可用目标仍须验证。

## 2026-12-14 A 线核准等效服务路径

用户经 MASTER 核准本行等效验证，仅覆盖 BEN-06-01 的缩配服务路径。沿用 A01 在 `c80e40301d4f1c04d3cf2b472a4a5f1bcf2a5ef1` 的双成员首次分配、拒绝准入、登出与重登记录。新环境重新取证两名成员的浏览器登录、独立绑定、实际 Provider 权限和原生 DSH 通信。单机共享内核、磁盘和物理网络，无法证明独立故障域、生产容量、控制面和依赖高可用或 BEN-P01 整组通过。

- A 线基线 `2439893906a852fd4951bd5f8b8d6c3a85d6b843`。执行 `git diff --name-only b02b08e HEAD` 仅见两份 Readiness 文档。构建提交为 `b02b08e5f3219a86432f8c5810e00f4c36c0a150`。候选 Server 镜像 `bento-l2-ben0701/server:b02b08e` 的二进制 SHA-256 为 `32dc84ac97b9e07fc333ac78bf743c60788fbe5704997ca320101571602ee929`。
- 在 A 线隔离目录用 `docker exec <常驻平台节点> kubectl -n bento-platform exec <Pod> -- sha256sum /usr/local/bin/bento-server` 分别回读两个常驻副本，均为 `805f4ec` 镜像，二进制 SHA-256 为 `3f6a8ec9c68022144c18ae1295736b7e6065c1814530a6db15dc42f5a0a978dd`。保留原部署、卷和回环入口。
- 常驻两份 DSH 和候选 `bento-l2-ben0701/dsh:b02b08e` 的 `/usr/local/bin/dsh` SHA-256 均为 `36f86742e0c3cc1c3b2dbaa6582ee00b0c37bc4f5a190f7531b5303bf3efb6d9`。候选为 `0.2.2-rc.5`，启动脚本、补丁及 PDF 包三个文件与 #159 一致。常驻的 `client.mjs` 为 `6bc25921…`，候选为 `78e70b89…`。
- `free -h` 和 `vmstat 2 9` 显示总内存 62 GiB，初始可用 16 GiB，八次间隔采样均有换入、无换出。隔离目录 `ben0601-2439893` 已生成测试 CA、域名证书及未启用的成员定义。核准预算为两集群各两个节点，每节点 2 CPU / 2 GiB，依赖合计不超过 2 GiB。

### #164 合入后的独占环境

平台和沙盒均使用 K3s `v1.34.1+k3s1`，各一个控制面节点兼工作节点、一个工作节点。两个 `kube-system` UID 前缀为 `3bda65d1` 和 `56a298cc`。四个节点的 Docker `NanoCpus=2000000000`、`Memory=2147483648`，共享宿主机。首次等待早于节点注册，返回 `no matching resources found`。确认两个控制面节点 Ready 后从路由和加入节点步骤继续，四节点均 Ready。

#164 增加 Gateway 入口、兑换和应用转发审计。将基线快进到 `9a2275c6f4c3245de88787142692195c13ddcc3f` 后，在 `apps/bento-server` 执行 `go test -count=1 ./internal/gateway ./internal/server` 通过。未启用旧候选。以 `git archive HEAD apps/bento-server` 生成源码包，两端 SHA-256 均为 `dc87e4bdc2f0cdd69041c86192bc87b21a1c70a3c51688dfb5c9ce18ad773927`。用 Go 1.25.3 linux/amd64 和 `CGO_ENABLED=0` 在模块根执行 `go build -o <产物目录>/bento-server .`，封装到同版 K3s 基础镜像，镜像 ID `sha256:062bad199de9d5fffbf7822663ec156d18b9991e4458b03a9bb33f792f981fd2`。

### 部署、权限和首次访问

1. 使用下文装配清单，节点 Pod 网段各取独立 /26，两个集群间配置私网路由。平台 Server 用主机名硬反亲和分布在两节点。入口为 Nginx 1.27，门户、登录域和通配应用域以 Chromium 域名映射及 Pod hostAliases 解析，测试 CA 导入独立 NSS 库。通过 `openssl verify -CAfile <CA> -verify_hostname <域名> <证书>` 验证三个域名。没有生产 DNS 切换或公共信任链证据。
2. Agent Sandbox 1.0.10 和 HostPath CSI 1.17.1 均在沙盒首节点。首次 CSI 仅 3/4 就绪，因 kubelet 挂载未共享。在该隔离节点内对 kubelet、pods 和 plugins 挂载启用共享传播后恢复 4/4。回读两套 CoreDNS、控制器、CSI、PostgreSQL 17、两端预载镜像和网络策略后，才导入 Keycloak 26.8.2 测试组织。数据库、身份服务和固定模型容器分别限 512、1200、128 MiB。
3. 首版二进制权限 0700，非 root 容器启动报 `permission denied`。同一文件改为 0755 后重新封装，实际镜像 ID 为 `sha256:da9d33bcb78f7fe2320831c3f9aa32b87dd2331391bd49b0ee7e59ef391e77ed`。旧副本占用反亲和位置，独占部署缩到零。OIDC 发现端点在初始化时返回 502，待 HTTPS 返回 200 后按 1、2 副本启动。第二副本首次等待 10 秒超时，随后 `kubectl rollout status deployment/bento-server` 通过。两个节点各一副本，无重启，实测二进制 SHA-256 均为 `152a5da75aee4fa9772344c593a00e5f50d3ec7d682ccc4662e497188cf4e41b`。
4. 对两个 Pod 分别运行下文管理脚本，均用实际挂载身份通过沙盒私有 API 的 HTTPS、身份与创建 Sandbox 权限检查。首次嵌套 kubectl 的负向探测误连 localhost，弃用该结果。显式指定外层平台 kubeconfig/context，内层使用 Provider kubeconfig/context，`auth can-i get secrets` 两次均为 `no`。沙盒入口策略仅放行两个平台节点源地址的 TCP 3000，两个 Server 对同一私有 DSH 的无认证 HTTP 请求分别返回 401。
5. 按 [原生浏览器脚本](../../../scripts/acceptance/ben-a01.mjs) 使用 `--native-dsh <配置> <新证据文件>`。配置独立 Chromium、测试组织的两个成员、150 秒单步等待和[只读绑定观察器](../../../scripts/acceptance/ben-a02-kubernetes.mjs)。以 [固定模型夹具](../../../scripts/acceptance/fixtures/ben-03-01/Dockerfile) 在 #159 候选上追加模型地址，实际两个 DSH 镜像 ID 均为 `sha256:7a6c162cf0938ebb04eaeb7c955d23a3ff62a3ea51432c604b58f41eba3a1d3b`，二进制及 PDF 客户端哈希与候选一致。
6. 首轮从零 Workspace、零 PVC 开始。以下为 UTC。08:10:01.859 启动，08:10:12.086 和 08:10:12.110 接受两个打开操作，08:10:14 创建两 Pod，08:10:55 均 Ready。08:12:39 数据库仍未写入实例，08:12:42.150 浏览器等待失败。08:12:45.796 增加页面观测后重新登录，约 5 秒后数据库已绑定原实例，32.213 秒后双成员打开检查通过，随后重开、卷与实例检查通过。诊断轮在对话完成前停止。首轮未采集完整轮询响应，无法确定初次等待失败的根因。

### 路径复验和对话边界

#165 合入后同步到 `08f59ce6a317038ec21127a5e4076ed1743d37b9`，仅 Readiness 文档变化。实际 Server 仍为 #164。用未改动的脚本从 08:13:55.999 至 08:17:33.855 复跑，打开、重开和绑定分别耗时 32.387、28.473、0.778 秒。两人各观察到访问 200、兑换 303、根文档 200、7 个原生资源和 WebSocket 101。随后 BEN-03-01 的首位成员对话检查超时，第二位未执行。页面观测分别停在工作区选择和预览 Continue，未观察到成功提交提示，不能据此认定模型推理可用或失败。该额外断言不属于 [BEN-06-01](../../10-requirements/BENTO-REQUIREMENTS.md) 的双集群服务路径。

以 `scripts/acceptance/ben-a01.mjs` 的 `--native-dsh` 分支为基础，在隔离目录生成本行专用副本 `checks/path.mjs`，SHA-256 为 `bfa994ccda132def314a44f845170db67365f8a825330bac7e1939debefccd48`。复跑时将场景名改为 BEN-06-01，保留两次打开及独立绑定检查，在 `converse` 前对每位成员的重开连接用 `until` 最多等待 30 秒，要求 `status === 101 && !closed && framesSent > 0 && frames > 0`。再次用 `observeBinding` 比对全部四个绑定字段，记录收发帧数并返回。使用同一浏览器配置和新证据文件。未执行跨账号操作。

### 单项判定

08:21:07.215 至 08:22:13.153 UTC 执行 `node --import ./dns.mjs checks/path.mjs --native-dsh <配置> <新证据文件>`，四项通过。DNS 预加载仅映射本轮独立测试域。双登录后打开 26.809 秒，重开 34.077 秒，绑定检查 2.093 秒，双向帧与绑定复核 1.320 秒。两次打开均为每人访问 200、兑换 303、文档 200、7 个资源、WebSocket 101。原始记录 `path-1797236467.json` 的 SHA-256 为 `9fe5566ad351e055c670796f1409be0d9125eb681637e693c998dd1444f075f1`。

| 成员 | 原操作   | Workspace | PVC      | PV       | 实例     | 重开后发送 / 接收帧 |
| ---- | -------- | --------- | -------- | -------- | -------- | ------------------- |
| 甲   | 2961c780 | ebbdb636  | e73c2557 | 7f74fcf9 | aa8fceb1 | 5 / 5               |
| 乙   | ef433cc4 | c9936148  | 8d5177c8 | 9d37035a | a7981750 | 5 / 5               |

表中为标识前缀。两条初始操作和受理时间保持不变，数据库仅两条 Workspace 记录。只读观察器回读每人独占一个 1 GiB RWOP 卷、一个可写实例，挂载 `/workspace`，DSH Home 为 `/workspace/.dsh`。重开及帧交换后四个绑定字段均未变。两实例同处有 CSI 的沙盒首节点，第二沙盒节点仅验证加入及就绪。核准的是双成员可完成访问，包含首轮等待失败后重新登录恢复。未证明首次点击必达、对话成功、沙盒跨节点挂卷、生产 HA 或 P01 整组通过。

## 核准前的验证记录

场景归属 BEN-A01，变更基线为 `4ee928e`。本轮执行装配、构建与仓库检查。真实双集群浏览器和 Provider 路径来自下文各自的历史验证。

## 版本与验证条件

保存记录的 [PR #64](https://github.com/thundax-lyp/bento/pull/64) 最终候选为 `3ae3a47889bf`。现存记录未把所述运行明确绑定到该候选，实际运行 SHA 待核实。

## 装配平台与沙盒

1. 在沙盒集群安装 [Agent Sandbox](../../../deploy/kubernetes/controller/kustomization.yaml) 和支持 RWOP 的 CSI。部署 [Provider RBAC 和 NetworkPolicy](../../../deploy/kubernetes/sandbox/kustomization.yaml) 与 [只读观察身份](../../../deploy/kubernetes/acceptance/binding-reader.yaml)。使用显式 kubeconfig/context，并独立确认两个集群的 `kube-system` Namespace UID 不同。
2. 以仓库根为构建上下文运行 `docker build -f deploy/images/bento-server/Dockerfile -t <server-image> .`。让平台集群能拉取或预加载该候选镜像。使用 [DSH 镜像](../../../deploy/images/dsh/Dockerfile) 让沙盒集群能启动 DSH。两端记录实际镜像 digest。隔离证据使用 K3s v1.34.1、Traefik 3.3.6、Keycloak 26.8.2、PostgreSQL 17、Agent Sandbox v1.0.10、HostPath CSI v1.17.1 和 DSH 0.2.2-rc.5。
3. 为 [平台资源](../../../deploy/kubernetes/platform/kustomization.yaml) 创建环境 overlay。替换 Server 镜像、IngressClass、门户与通配环境域、TLS Secret。门户与环境域需位于同一 HTTPS 站点，代理保留原始 Host，支持 HTTP 升级和流式响应。为 OIDC 注册门户的 `/auth/callback`，并准备可初始化表的 PostgreSQL。
4. 用环境的 Secret 管理方式创建下表资源。先建平台命名空间，再写资源并部署 overlay。运行配置的完整键见 [.env.example](../../../.env.example)。

| 平台资源                           | 填写内容                                                                                                                                   |
| ---------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------ |
| ConfigMap `bento-server-config`    | 门户 HTTPS origin、环境域、OIDC issuer/client ID、沙盒 context/namespace、模板、DSH 镜像、RWOP StorageClass 和容量。                       |
| Secret `bento-server-secrets`      | `BENTO_DATABASE_URL` 和 `BENTO_OIDC_CLIENT_SECRET`。                                                                                       |
| Secret `bento-admission`           | `members.json`，含两个测试成员，以实际 issuer、subject 和独立 memberId 配置。                                                              |
| Secret `bento-provider-kubeconfig` | `kubeconfig`，使用沙盒私有 API 的 HTTPS 名称、受信 CA、显式 context 和沙盒 `bento-provider` 短期身份。凭据须覆盖验收窗口，并由部署方续签。 |

### 管理流量与应用流量

- **管理**从 Server Pod 访问沙盒私有 API。Provider kubeconfig 的 HTTPS 名称必须匹配 API 证书，禁止跳过证书校验。在获准环境运行 `node scripts/acceptance/ben-06-01-management.mjs <platform-kubeconfig> <platform-context> <server-pod> bento-sandbox`。脚本使用容器实际配置校验证书握手、API 返回的 Provider 身份及命名空间内创建 Sandbox 权限。目标侧核对 API 审计中同一身份创建的 PVC、Sandbox 和后续绑定读取。确认该身份不能读取 Secret 或操作其他命名空间。
- **应用**由 Gateway 直连经 Provider 核对的 DSH Pod IP 和模板端口。部署方需为平台 Server Pod 配置到沙盒 Pod 网段的私网路由和返回路由，网段不得重叠。按沙盒策略执行点实际观察到的源 CIDR 替换 NetworkPolicy 示例地址，端口与 `BENTO_DSH_PORT` 一致。Pod 地址只在私网使用。应用代理走独立直连 HTTP/WebSocket，浏览器连接在平台入口终止 TLS。用流日志保留平台 Pod 或其经过 SNAT 的地址、实际沙盒 Pod IP、目标端口与时间，避免保存应用内容和请求头。

### 从 HTTPS 入口验收

1. 使用独立的 [Kubernetes 观察配置](../../../scripts/acceptance/ben-a02-kubernetes.example.json) 和 [浏览器配置](../../../scripts/acceptance/ben-a01.example.json)。isolated 只用于隔离环境。使用两个新准入账号和一个可登录 OIDC 的未准入账号。
2. 运行 `node scripts/acceptance/ben-a01.mjs <browser.json> <new-evidence.json>`。检查两位账号分别登录、首次分配、获得原生 WebSocket 101 并各完成一轮原生消息。未准入账号被拒绝，不能产生 Bento 会话和沙盒。重登读回原绑定。
3. 将证据中的 Workspace ID、PVC UID、PV UID 和 Pod UID 与平台持久绑定、沙盒 Pod 就绪记录和 API 审计对应。按 Pod UID 取 Pod IP 与声明的 DSH 端口，和浏览器消息时间窗内的私网流记录对应。对两个账号分别保留同一证据链。浏览器 JSON、集群记录和流日志保存在仓库外的受控位置。
4. 目标通过条件包括受信 HTTPS/OIDC、同一候选镜像的首次分配、两个独立绑定、管理身份及证书、两个实际 DSH Pod 的应用流和原生操作。版本与隔离基线的差异随证据记录。

## 历史取证边界

[#40](https://github.com/thundax-lyp/bento/pull/40) 记录双 K3s 上两账号首次各分配 RWOP PVC 与 Pod，HTTPS 浏览器复验 WebSocket 101、原生消息和重登原绑定。独立观察的 PVC、PV、Pod UID 与 PostgreSQL 持久绑定一致。同期的 [Provider 隔离验收](../CURRENT-READINESS.md#ben-05-workspace-文件连续性) 分别验证短期身份经受信 TLS 查询沙盒 API、平台 Pod 可访问沙盒 Pod 私网端口。两次隔离取证覆盖不同运行记录。

[#62](https://github.com/thundax-lyp/bento/pull/62) 主干包含 [#61](https://github.com/thundax-lyp/bento/pull/61) 的已就绪 Workspace 原生浏览器验证。原生 DSH 在真实容器运行，使用本地 HTTPS 和固定模型响应。它核对门户入口、原生资源、跨副本 WebSocket 和原生消息。

本次实验补齐平台运行镜像、Deployment、Service 和管理路径取证命令。既有证据的 Provider 和 Gateway 目标解析继续沿用。按本次实验装配复跑的目标 Server Pod 身份与受信 API、两个首次分配的持久绑定及对应私网流记录仍缺，核准目标的验收状态保持受阻。

本地验证覆盖 `npm run check`、平台与沙盒 Kustomize 渲染、管理脚本语法和参数校验。Go 1.25.3 交叉构建的 Linux ARM64 Server 在缓存的 K3s 运行镜像中以 UID 10001 执行到启动配置校验。同条件下 `kubectl version --client` 返回 v1.34.1+k3s1。候选镜像的完整构建和装配后的运行结果仍待验证。

## 历史验收记录

BEN-06-01 的平台运行镜像、Deployment、Service、HTTPS 入口和沙盒 RBAC 已可装配。隔离 A01 已记录实际浏览器、双账号原生 DSH 与 PVC/PV/Pod 绑定，独立 Provider 演练记录了短期身份访问管理 API 和 Pod 私网端口。核准目标须在同一候选部署联合取证，该轮验收受阻。
