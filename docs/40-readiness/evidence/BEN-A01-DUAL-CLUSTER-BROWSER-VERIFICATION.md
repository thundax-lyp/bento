# BEN-A01 隔离双集群浏览器验收

本页记录从真实门户进入原生 DSH 的隔离验收。各轮版本、环境、执行步骤与实测结果见对应章节。server-007 核准 MVP 结果见[现场验收](#2026-12-11-server-007-核准-mvp-目标)。

## 2026-12-11 server-007 核准 MVP 目标

在 C 线 `/Volumes/storage/workspace/bento-c` 启动。server-007 的 `bento-l4/a01-fa6acc7` 目录、Docker 网段 `198.19.244.0/28`、平台与沙盒 K3s 数据卷及回环入口 `127.0.0.1:18084` 专用于本轮。两套 K3s 的 Pod 和 Service 网段分开，平台经私网访问沙盒 API 与 DSH Pod。门户和 Keycloak 分别由独立 HTTPS 域名提供，环境经通配子域访问。Chromium 使用本轮 NSS 信任库，Node 请求和 Server OIDC 分别加载同一测试 CA。Nginx 保留 Host 与 HTTP Upgrade，关闭请求和响应缓冲。

| 组件             | 实际版本或配置                                                                                                                                                                                             |
| ---------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| 平台与沙盒       | K3s `v1.34.1+k3s1`，分别以独立 `kube-system` UID 核对                                                                                                                                                      |
| 登录和数据库     | Keycloak `26.8.2` 独立 realm，三个真实测试账号；PostgreSQL `17.11` 持久化 Bento Workspace 和会话                                                                                                           |
| 存储与运行时     | Agent Sandbox `v1.0.10`、HostPath CSI `v1.17.1`，每位成员独享一个 `1Gi` RWOP PVC；原生 DSH `0.2.2-rc.5`                                                                                                    |
| 浏览器及模型接口 | Playwright Core `1.66.0`、Chrome Headless Shell `160.0.8195.19`、Node.js `24.14.1`。固定 Messages 流式夹具回送测试标记，实测原生提交、渲染和 WebSocket。真实模型凭据、推理结果及模型服务稳定性待单独取证。 |

Bento Server 使用 Go `1.25.3` 从对应提交交叉编译成 Linux amd64，再封装进与部署清单一致的 K3s 运行镜像。起始提交 `fa6acc74df15bb50886e032a48587a76d0f565d9` 首次为两位受邀成员分配，未准入回调返回 403。Alice 的原生对话通过，Bob 的原生页面等候助手输出超时。按同一绑定重跑时八项均通过；流式夹具从首次匹配改为回送请求中最后一个测试标记，避免同一会话的历史提示被当作当前回复。首次超时的根因仍未定位。

合入主干 `c80e40301d4f1c04d3cf2b472a4a5f1bcf2a5ef1` 后，重建 Bento Server 镜像，清除本轮 Sandbox、PVC 和 PV，使用新 Bento 数据库复验。原脚本再次在 Bob 首轮对话超时。对应入口日志只有 Bob 的会话创建请求，未观察到提示提交。复用绑定的诊断轮将原生页面置前并点击输入区，两个账号均发出提示，八项通过。从空数据库及空沙盒开始，用包含相同交互的候选脚本完整复跑。脚本 SHA-256 为 `4b69594272ba18b3a863802373af54224acdb849f49ba06651d45fdbb610986e`，实际 Server 镜像 ID 为 `sha256:f1ee6d2cfd4667ba79915c4805885868d279303fe383f8f1b65314ac3be541d6`。本轮未定位上游 DSH 的内部原因。

### 核准 MVP 八项断言

2026-12-11 17:03:09–17:04:22（北京时间），受信 HTTPS Chromium 从空白分配开始，`scenario: BEN-A01`、`mode: isolated`、`result: passed`。

| 断言                 | 现场结果                                                                                                                              |
| -------------------- | ------------------------------------------------------------------------------------------------------------------------------------- |
| 未获准账号           | Keycloak 表单认证后 Bento 回调 403，门户概览和打开请求被拒。数据库仅出现两位受邀成员的 Workspace 与会话，沙盒侧仅有其对应资源。       |
| 两位受邀成员首次打开 | 各打开独立 Workspace，原生 DSH WebSocket 均返回 101。                                                                                 |
| 绑定归属             | 两个 Workspace、两个 RWOP PVC、两个 HostPath CSI PV、两个 DSH Pod 的标识各自独立，浏览器观察与 PostgreSQL 持久绑定及沙盒对象一致。    |
| Alice 对话           | 原生界面提交后显示本轮流式夹具标记，WebSocket 观测到 62 帧。                                                                          |
| Bob 对话             | 原生界面提交后显示独立流式标记，WebSocket 观测到 62 帧。                                                                              |
| 跨账号访问           | 入口申请、状态查询和票据重放均为 404。入口申请与查询同不存在资源的响应一致，跨账号 WebSocket 握手被拒。Bob 自己的状态查询仍返回 200。 |
| 登出和邻居连接       | Alice 登出 303，旧门户会话和应用访问 401，未兑换票据 404。原活动连接在 83 ms 关闭，Bob 应用返回 200 且原连接保持。                    |
| 重登                 | Alice 重登建立新 WebSocket 101。两账号各自的 Workspace、PVC、PV 和 Pod UID 与第一次打开一致。                                         |

平台实际 Bento Pod 使用受信 HTTPS 和 `bento-provider` 短期身份访问沙盒 API，可创建 Sandbox，读取 Secret 及在其他命名空间列出 Pod 均被拒。平台 Pod 到两个 DSH 私网地址的 TCP 记录与数据库中的 Gateway 目标相符。绑定观察使用独立只读身份，数据库读回以只读事务及 `a01_reader` 角色执行。两次重置均删除了上一轮 Sandbox 和 PVC，并等到 PV 消失后才开始下一轮。

原件位于 server-007 的 `/home/ser-zj/bento-dev/bento-l4/a01-fa6acc7/`。在该目录执行 `sha256sum -c evidence/SHA256SUMS --quiet` 已通过。清单包括失败轮、成功轮、双集群清单、数据库绑定、实际运行及入口配置和重置记录。

| 原件                            | SHA-256                                                            |
| ------------------------------- | ------------------------------------------------------------------ |
| `evidence/SHA256SUMS`           | `c95db51d3dcd2f873a5ae52b6e49f8c7862447359ab24317d3ac448a0980f9a6` |
| `evidence/c80e403-focused.json` | `691ca9bf06a8ac1529476c7d3bf973ae1f6b0ee418b3e9e5420aa34ebed087b1` |
| `evidence/binding-match.txt`    | `70c21dce6ef3bc439f5dab84afc4d8dd1a62dae7dcf99b72d9ece6cbe2d1c2e0` |
| `evidence/after-db.txt`         | `fee5d711b6cc7d37b2c425423002af261f05ab5f6d863a74e8952b1406ab0139` |

BEN-A01 在核准的 server-007 MVP 环境通过。组织生产 OIDC、生产入口与私网权限、生产 CSI 及真实模型仍需按各自范围复验。最终资源清理回读路径为同一目录的 `evidence/cleanup.log`。

### 2026-12-14 子场景复核

复核 `c80e403` 的 `evidence/c80e403-focused.json` 八项成功记录及绑定原件，清单校验通过。脚本摘要与 `34c56b4` 的 `scripts/acceptance/ben-a01.mjs` 一致。按核准 MVP 范围分别计入[跨用户访问](BEN-01-03-SAVED-PDF-ISOLATION-VERIFICATION.md)、[首次分配](BEN-02-01-FIRST-OPEN-VERIFICATION.md)和[原生 DSH 正常使用](BEN-03-01-NATIVE-DSH-VERIFICATION.md)。生产配置与真实模型未纳入本次判定。

补充[正常登录与登出](BEN-01-01-LOGIN-LOGOUT-VERIFICATION.md)的 A 线正式验收。原轮保留旧会话撤销及邻居连接断言，2026-12-14 在原成员的常驻环境中新建 PDF，核对登出前与重登后的同路径文件及 Pod 内 SHA-256，一致后计入通过。

## BEN-A01 隔离双集群与浏览器取证

2026-12-10，Bento Server 基线 `2822c14` 与浏览器验收脚本 `ddd40d7` 在两套隔离 K3s `v1.34.1+k3s1` 上复验。平台以 Traefik 3.3.6 提供 HTTPS 门户和环境通配子域，使用 Keycloak 26.8.2 与 PostgreSQL 17。沙盒使用 Agent Sandbox v1.0.10、CSI HostPath v1.17.1 和原生 DSH `0.2.2-rc.5`。DSH 默认目录初始化在 PVC 的 `/workspace/deepseek-harness/default-workspace` 下。模型服务使用固定的 Messages 流式应答。

在同一部署上先由两位种子账号首次打开并分配各自的 RWOP PVC 与 Pod，再从正常门户完整复测八项。未准入账号的 OIDC 回调返回 403，数据库只读回两个准入成员对应的 Workspace，未发现未准入会话。两个账号各通过原生界面完成一轮对话，WebSocket 均返回 101。跨账号入口、操作查询和票据重放返回 404，WebSocket 握手被拒绝。Alice 登出返回 303，旧会话与旧应用凭据返回 401，未兑换票据返回 404，Chromium 在 64 毫秒内观测到断连。Bob 的应用仍返回 200 且连接保持。重新登录后再次读取两组 Workspace、PVC UID、PV UID 和 Pod UID，与登出前及平台数据库记录一致。 [验证记录](https://github.com/thundax-lyp/bento/pull/40)

2026-12-09，在 Server 接线基线 `6569bd5` 上，使用实际 Bento Server 处理器、独立 PostgreSQL 17、签名 OIDC 测试发行方、两个原生 DSH `0.2.2-rc.5` 进程和 Chromium 复跑浏览器脚本。Kubernetes Provider 和模型调用使用本地替身。签发和兑换入口、原生 WebSocket、会话撤销与断连均走实际 Server 路径。

六项检查通过。未准入账号不能登录或触发分配，两个账号各自进入 Workspace 并建立 WebSocket。原生 DSH 渲染了一轮模型回复。跨账号入口、操作查询、票据重放和 WebSocket 均被拒。登出关闭本账号活动连接，另一账号仍可访问。重登复用原 Workspace 和环境。数据库复核只有两条 Workspace、两条已准入会话，未准入会话为零。

## server-007 隔离预跑与入口调整后复跑

2026-12-11 在 server-007 的两套独立 K3s `v1.34.1+k3s1` 上，以 `6433f8394451e25f42cf9bb4f0807fdaf1a06fd7` 部署 Bento Server，走实际 HTTPS、签名测试 OIDC、PostgreSQL、Kubernetes Provider、HostPath CSI 和原生 DSH `0.2.2-rc.5`。模型使用固定流式夹具，按测试提示回送标记，用于验证原生页面渲染和传输。当前交付基线 `3240a71455ff2944697cde58603bea65b4d2c36a` 的部署清单与运行基线一致，Server 变化限于测试，浏览器脚本差异涉及其他验收入口和步骤返回值，A01 的八项断言一致。

| 北京时间          | 运行                      | 实测                                                                    |
| ----------------- | ------------------------- | ----------------------------------------------------------------------- |
| 11:32:30–11:35:35 | `attempt05`               | 已完成未准入拒绝、双账号分配、绑定取证和 Alice 对话，Bob 对话等待超时。 |
| 11:35:37–11:36:26 | `attempt06`               | 入口调整前复跑 8 项通过，Bob 对话恢复，Alice 登出断连 120 ms。          |
| 11:42:55–11:43:41 | `after-streaming-ingress` | 关闭入口请求体缓冲后 8 项通过，Alice 登出断连 118 ms。                  |

入口最终配置保留 HTTP/1.1 和 Upgrade，并关闭请求体与响应缓冲。完整请求体缓冲会遮蔽上传在途状态，响应缓冲可能推迟流式输出，代理升级配置会影响 WebSocket。Bob 在入口调整前的复跑已通过，前一次超时的根因仍未定位。请求体缓冲变更后的分段上传行为在同一环境独立取证。 [BEN-A02 现场记录](BEN-A02-PDF-AND-LIFECYCLE-VERIFICATION.md#ben-a02-server-007-隔离预跑与复跑)

最终浏览器 JSON、两个成功日志、数据库读回与归档清单经专用 SSH 回读，使用 `sha256sum -c evidence/ben-a01-SHA256SUMS --quiet` 在归档根目录校验通过。以下仅记录实测状态和绑定关系。原件保存在 server-007 的 `/home/ser-zj/bento-dev/bento-l4/a01a02-6433f83/`。清理日志为 `evidence/cleanup.log`。

| Readiness 场景      | 调整后复跑结果                                                                                                                                                                                                                                                                                                                                                                  |
| ------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| 登录和分配          | 未准入账号回调 403，数据库读回该账号 Workspace 和会话均为 0。Alice 和 Bob 的 Workspace、PVC UID、PV UID 和实例 UID 四项各不相同。Alice 重登后四项全部复用，Bob 的四项保持一致。                                                                                                                                                                                                 |
| 原生 DSH Web 和隔离 | 两位账号原生 DSH 页面均显示独立对话标记，WebSocket 均为 101，各记录 59 帧。跨账号入口及操作查询均返回 404，响应与查询不存在资源一致。票据重放返回 404，目标 WebSocket 握手被拒。Alice 登出返回 303，旧门户会话和应用访问返回 401，未兑换票据返回 404，活动连接在 118 ms 内关闭。Bob 的合法查询、应用访问和原连接保持可用，应用返回 200。Alice 重登建立的新 WebSocket 返回 101。 |

| 原件                                            | SHA-256                                                            |
| ----------------------------------------------- | ------------------------------------------------------------------ |
| `evidence/ben-a01-attempt06.json`               | `2d8b0a5f289eab56353ea8ac7d04bc03073776c4850527092717cda18a488d30` |
| `logs/ben-a01-attempt06.log`                    | `a138c2af6f4c3eec7ffa5ac4492372303b7d987858be494c48db8fd46b923c67` |
| `evidence/ben-a01-after-streaming-ingress.json` | `d67e94216baba7b76768b33f2a0424fe4a062b96fb7c44427854414a929ae3f3` |
| `logs/ben-a01-after-streaming-ingress.log`      | `7fdb2153601a12da9b7e497d9f8dd080b39edd780a7e755c365ccaffae74f810` |
| `evidence/ben-a01-database.txt`                 | `bdf059e4533d8b6650c82e17983e6eff4af2ae9c266915ec2ec5814d921fc656` |

## 复跑

1. 按[双集群装配](BEN-06-01-DUAL-CLUSTER-VERIFICATION.md#装配平台与沙盒)部署本轮独占的两套集群，记录候选提交、镜像摘要及实际入口配置。准备两个新准入成员和一个可完成 OIDC 认证但未准入的账号。Chromium 须信任门户、OIDC 和环境通配子域的证书。使用原生 DSH，隔离环境的模型应能流式回送脚本每轮生成的标记。
2. 在沙盒 context 安装 [A01 只读观察身份](../../../deploy/kubernetes/acceptance/binding-reader.yaml)，生成短时 kubeconfig。按[观察器示例](../../../scripts/acceptance/ben-a02-kubernetes.example.json)设置 context 和 namespace，将其路径写入浏览器配置的 `bindingCommand`。A01 只调用 `binding`，需要读取 Pod、PVC 和 PV。
3. 从[浏览器配置示例](../../../scripts/acceptance/ben-a01.example.json)复制配置到仓库外，设置 HTTPS 地址、`playwrightModule`、必要时指定 `chromiumPath`，并设 `isolated: true`。按示例通过进程环境传入账号凭据。首次分配使用空白成员，便于从实际打开操作取得 Bob 的查询路径。复用已就绪成员时，将 Bob 自己的操作路径填入 `bobOperationPath`。
4. 从仓库根运行以下命令，输出路径需尚未存在。核对日志八个 PASS，以及 JSON 的 `scenario: BEN-A01`、`mode: isolated` 和 `result: passed`。复核两个绑定在重登前后的身份关系及 WebSocket 状态。

    ```sh
    node scripts/acceptance/ben-a01.mjs <config.json> <new-evidence.json>
    ```

5. 在独立测试数据库用只读身份复核 `default_workspace` 和 `bento_login_sessions`。用本轮两个准入成员 ID 核对 Workspace 和绑定，针对未准入主体在本轮隔离成员范围内查零 Workspace 和零会话。结合沙盒 Pod 和 PVC 清单确认资源只对应已准入成员。保存 JSON、运行日志、数据库与集群只读核对结果及 SHA-256 清单，清理本轮独占资源。

目标双集群仍需核准门户与通配子域 TLS、OIDC、模型、私网路径、只读权限及流式入口配置，并在实际目标部署重新执行两条场景。

## 历史验收记录

- **BEN-A01 登录和分配**。受邀账号准入、未获准账号拒绝、双账号分别绑定 Workspace/PVC/实例、登出旧会话失效且重登找回原 Workspace。 隔离双集群复跑已验证未准入零记录、双账号分配及重登原绑定。目标双集群的身份、PVC 和实例仍待验收。

- **BEN-A01 原生 DSH Web 和隔离**。从门户进入原生页面并完成一轮对话。跨账号入口、状态查询和应用长连接被拒，合法访问仍可用。 隔离 HTTPS 入口调整后已复验双账号原生 DSH 对话、跨账号拒绝与登出断连。目标入口、模型和长连接仍待验收。

## 2026-12-11 目标前置核对与本机复验

在 Bento A 的 `/Volumes/storage/workspace/bento-a`，以 `53c8c5b8ca40a28fcebd0796e093f380c82da62e` 为复验基线。核对 [K8S-P01 配置放行条件](../KUBERNETES-PRODUCTION-CHECKLIST.md#部署与访问配置评审)及本机环境登记。登记提供本线开发资源，未提供目标部署的核准记录。本轮只使用本机独占夹具、合成主体和回环地址。

| 前置           | 已有证据                                                       | 恢复现场验收需补齐                                                                                    |
| -------------- | -------------------------------------------------------------- | ----------------------------------------------------------------------------------------------------- |
| 双集群和版本   | 上述隔离 K3s 与历史归档                                        | 核准的平台及沙盒集群标识、命名空间、实际组件版本、部署清单提交及镜像摘要                              |
| OIDC 和账号    | 历史 Keycloak 隔离测试，本轮合成发行方                         | 核准 issuer、客户端、回调、准入映射、两个新受邀测试账号及一个能认证但未获准的测试账号                 |
| 门户和应用入口 | 历史 HTTPS 通配子域、WebSocket 101 与缓冲调整后复跑            | 核准域名、DNS、Chromium 信任链、入口代理流式及 Upgrade 配置和模型端点                                 |
| 私网和权限     | 历史 Kubernetes Provider 与 Gateway 访问路径，仓库只读观察身份 | 从实际 Bento Pod 到沙盒 API 与 DSH 的私网路径，服务身份及最小权限，平台数据库和沙盒绑定的只读取证权限 |
| CSI 与真实绑定 | 历史 HostPath CSI 的独立 PVC/PV/Pod UID 及重登复用             | 核准 CSI 和 StorageClass、绑定与回收策略，现场核对 Workspace、PVC/PV 和实例身份                       |

### 本机执行结果

Go 1.25.3、Node.js 22.23.2、npm 10.9.8、PostgreSQL 17.12、Playwright Core 1.66.0、Chrome for Testing 160.0.8195.19（headless shell）。PostgreSQL 用 `initdb -A trust --no-locale` 初始化在本轮私有临时目录，仅监听该目录的 Unix socket。测试库为 `bena01`，DSN 采用 `sslmode=disable timezone=UTC`。测试完毕停库并清理本轮目录。以本机的独立安装路径设置以下变量即可复跑。

```sh
BENTO_AUTH_TEST_DATABASE_URL='host=<临时目录> dbname=bena01 sslmode=disable timezone=UTC' \
BENTO_TEST_PLAYWRIGHT_MODULE='<playwright-core/index.mjs 绝对路径>' \
BENTO_TEST_CHROMIUM='<chrome-headless-shell 绝对路径>' \
  go -C apps/bento-server test -race -count=1 -v \
    -run '^(TestAdmissionHTTP|TestPortalLoginFailures|TestPortalLoginLogoutAcrossReplicasBrowser|TestPortalOpenPreparationBrowser)$' \
    ./internal/server
```

| 场景                  | 本轮实测                                                                                                                                                                               | 待补证                                                                                             |
| --------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | -------------------------------------------------------------------------------------------------- |
| BEN-01-01             | Chromium 完成跨副本登录，登录走副本 1，回调走副本 0。环境入口导航过程中等待夹具页面超时，日志同时出现本机 TLS 握手错误，原因待定位。                                                   | 本轮未执行到旧会话拒绝及重登恢复。目标组织 OIDC 和原绑定仍待复验。                                 |
| BEN-01-02（准入拒绝） | `TestPortalLoginFailures` 八项通过，含 `NotAdmitted`。                                                                                                                                 | 目标未准入账户的浏览器回调以及零会话、零 Workspace、零沙盒的前后读回。                             |
| BEN-02-01             | `TestPortalOpenPreparationBrowser` 失败。阻断夹具收到 `pending_confirmation` 及 `preparationPhase: checking_binding`，脚本的精确对象断言只列出了前者及操作标识。                       | 本轮未完成夹具流程。目标两名成员首次打开的就绪、正确挂载及独立 UID 仍待实测。                      |
| BEN-06-01             | 本轮只核对前置和既有归档索引。                                                                                                                                                         | 核准集群中复验真实浏览器路径、Bento 至沙盒 API 及 Gateway 至私网 DSH 的访问。                      |
| BEN-09-01             | `TestAdmissionHTTP` 主流程执行到退出后拒绝，`SharedRoleChanges` 和 `RetainedWorkspace` 通过。同次运行的 `WorkspaceDisposition` 断言报出处置查询响应含 `reason-private`，导致整体失败。 | 目标以真实准入操作加两名受邀账号首次分配，核对获批但未打开时没有分配，未获准主体无新增会话和资源。 |

正式 BEN-A01 继续受阻。核准前置齐全后，按本页[复跑步骤](#复跑)先记录平台与沙盒的初始状态。受邀账号分别登录并打开环境，读回平台成员与 Workspace 记录，以及沙盒 PVC/PV 和实例 UID。对未获准主体比较登录前后的会话与资源记录。随后回放登出前的会话和入口凭据，再登录并比较原 Workspace 与卷标识。保存脱敏浏览器结果、双集群只读记录与校验和。

## 2026-12-11 本机浏览器回归收口

在 Bento A 的 `/Volumes/storage/workspace/bento-a`，以 `a9d81a8f7f113c439b462d2ae439260a1313faf5` 为起点，使用本记录所附的浏览器夹具修改。沿用上节的 Go 1.25.3、Node.js 22.23.2、npm 10.9.8、独占 PostgreSQL 17.12、Playwright Core 1.66.0 与 Chrome for Testing 160.0.8195.19。只用回环 HTTPS、签名合成 OIDC 身份和受控 Provider，登录场景启动两个独立 Bento Server 进程共享本轮数据库。

基线复现了 [#104](https://github.com/thundax-lyp/bento/pull/104) 的两项失败。登录夹具仅增加浏览器证书忽略参数后，TLS 握手报错消失，环境入口仍超时。复用首次分配夹具的回环 HTTPS CONNECT 转发后，Chromium 按原环境域名完成 Gateway 路径。首次分配夹具按[接口契约](../../20-interfaces/BENTO-SERVER-INTERFACE.md#workspace-与操作-api)核对 `checking_binding`。观察到卷不符后，绑定核对持续到原卷和 DSH 均已确认。本次只修改浏览器夹具和本机验证记录。

| 场景      | 本机 Chromium 结果（各两轮通过）                                                                                                                                                                                                                                                                                  |
| --------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| BEN-01-01 | 登录和 OIDC 回调落在不同副本，刷新保留会话。登出后两个副本都拒绝旧门户和 Gateway 会话（`401`），独立会话仍可读文件。重登签发新会话并进入原 Workspace，读回同一份磁盘夹具文件。PostgreSQL 确认同一准入身份、一个 Workspace 和两份有效会话，Provider 仅收到一次分配。                                               |
| BEN-02-01 | 空白成员打开收到 `202` 和原操作 `Location`，另一成员查询返回 `404`。挂错卷及恢复原卷但 DSH 未就绪时，摘要无应用地址，直接申请访问返回 `404`。刷新继续显示绑定待核对，确认就绪后查询同一操作，经 Gateway 进入并读写测试文件。PostgreSQL 回读原分配键、卷、写入实例和成员归属，夹具确认每位成员只有一个卷和写入端。 |

复用上节的三个环境变量，专项命令如下。四类准备失败及同一操作重试随首次分配用例一起通过。

```sh
go -C apps/bento-server test -race ./internal/server -count=2 -v \
  -run '^(TestPortalLoginLogoutAcrossReplicasBrowser|TestPortalOpenPreparationBrowser)$'
```

核准目标上的组织 OIDC、Ingress、真实双集群、CSI 绑定和原生 DSH 仍待联验，正式 BEN-A01 验收继续受阻。
