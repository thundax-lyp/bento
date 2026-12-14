# BEN-06-01 双集群正常路径

**A01 通过，P01 受阻。** [核准 MVP 现场记录](BEN-A01-DUAL-CLUSTER-BROWSER-VERIFICATION.md#2026-12-11-server-007-核准-mvp-目标)已核对两套集群、实际 Provider 身份、两名成员的持久绑定及 Gateway 到 DSH 的私网流量。[BEN-P01](../../10-requirements/BENTO-REQUIREMENTS.md#生产上线验收)覆盖 BEN-06 全部，生产拓扑、权限和高可用目标仍须验证。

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

## 取证边界

[#40](https://github.com/thundax-lyp/bento/pull/40) 记录双 K3s 上两账号首次各分配 RWOP PVC 与 Pod，HTTPS 浏览器复验 WebSocket 101、原生消息和重登原绑定。独立观察的 PVC、PV、Pod UID 与 PostgreSQL 持久绑定一致。同期的 [Provider 隔离验收](../CURRENT-READINESS.md#ben-05-workspace-文件连续性) 分别验证短期身份经受信 TLS 查询沙盒 API、平台 Pod 可访问沙盒 Pod 私网端口。两次隔离取证覆盖不同运行记录。

[#62](https://github.com/thundax-lyp/bento/pull/62) 主干包含 [#61](https://github.com/thundax-lyp/bento/pull/61) 的已就绪 Workspace 原生浏览器验证。原生 DSH 在真实容器运行，使用本地 HTTPS 和固定模型响应。它核对门户入口、原生资源、跨副本 WebSocket 和原生消息。

本次实验补齐平台运行镜像、Deployment、Service 和管理路径取证命令。既有证据的 Provider 和 Gateway 目标解析继续沿用。按本次实验装配复跑的目标 Server Pod 身份与受信 API、两个首次分配的持久绑定及对应私网流记录仍缺，核准目标的验收状态保持受阻。

本地验证覆盖 `npm run check`、平台与沙盒 Kustomize 渲染、管理脚本语法和参数校验。Go 1.25.3 交叉构建的 Linux ARM64 Server 在缓存的 K3s 运行镜像中以 UID 10001 执行到启动配置校验。同条件下 `kubectl version --client` 返回 v1.34.1+k3s1。候选镜像的完整构建和装配后的运行结果仍待验证。

## 历史验收记录

BEN-06-01 的平台运行镜像、Deployment、Service、HTTPS 入口和沙盒 RBAC 已可装配。隔离 A01 已记录实际浏览器、双账号原生 DSH 与 PVC/PV/Pod 绑定，独立 Provider 演练记录了短期身份访问管理 API 和 Pod 私网端口。核准目标须在同一候选部署联合取证，验收仍受阻。
