# BEN-03-01 原生 DSH Web 正常使用

两端均完成 WebSocket 升级并收到流式帧。固定模型夹具只证明原生 DSH 的交互链路，真实推理能力另验。相关 PR [#150](https://github.com/thundax-lyp/bento/pull/150)。

## 2026-12-14 正式验收判定

[核准 MVP 的 BEN-A01 实测](BEN-A01-DUAL-CLUSTER-BROWSER-VERIFICATION.md#2026-12-11-核准-mvp-目标)支持本场景通过。两端 WebSocket 均为 101，各观察到 62 帧，页面分别显示本轮提交对应的标记。核准范围采用固定流式夹具，真实模型推理及生产入口另验。

## 历史验证

场景归属 BEN-A01，变更基线为 `be23049`。核对已就绪 Workspace 的门户与原生 DSH 入口、HTTP 资源、WebSocket 和固定流式回复。

## 版本与验证条件

保存记录的 [PR #62](https://github.com/thundax-lyp/bento/pull/62) 最终候选为 `9040bcbe6242`。现存记录未把所述运行明确绑定到该候选，实际运行 SHA 待核实。

## 隔离实验步骤与复跑入口

1. 准备本地 Docker Desktop、独占 PostgreSQL 17、Playwright Core 和 Chromium。依照 [DSH 镜像定义](../../../deploy/images/dsh/Dockerfile) 构建本仓库固定版本的镜像。为测试设置 `BENTO_AUTH_TEST_DATABASE_URL`、`BENTO_TEST_PLAYWRIGHT_MODULE`（`playwright-core/index.mjs` 的绝对路径）、`BENTO_TEST_DSH_IMAGE`，以及可选的 `BENTO_TEST_CHROMIUM`。测试只在独占库中新建并清理一个 schema。
2. 从仓库根运行：

    ```sh
    go -C apps/bento-server test -run '^TestReadyWorkspaceNativeDSHBrowser$' -count=1 -v ./internal/server
    ```

3. 查阅输出中的入口状态、页面及 WebSocket 的副本、静态资源数量、应用长连接收发帧数和绑定断言。容器由测试清理。复跑结束后停止本次实验独占 PostgreSQL。
4. 核准目标按同样的用户路径操作。记录门户签发与环境兑换、资源状态、实际 WebSocket 升级与对话结果。通过入口及 Provider 观察记录，对照 HTTP 和 WebSocket 所选的环境主机以及运行实例，并核对实际 Workspace、PVC、PV 与 Pod。归档前移除凭据、Cookie、带票据的 URL 和消息内容。

门户和环境通配域使用同站 HTTPS，如 [默认 Ingress](../../../deploy/kubernetes/platform/ingress.yaml)。浏览器从门户进入环境时需要在重定向后的原生页面发送 DSH 的 `SameSite=Strict` Cookie。

## 证据边界

本地测试预置已就绪 Workspace，用两个独立 Bento Server 进程共享 PostgreSQL，使用签名 OIDC 测试发行方、Provider 替身、真实 Chromium 和本地原生 DSH 容器。模型由固定流式响应替身提供。核准环境的 Ingress、真实 Provider 和模型仍需实测。

2026-12-10，隔离回放使用 DSH `0.2.2-rc.5`。从门户点击打开已就绪 Workspace，票据兑换返回 `303` 并跳至无查询参数的原生根页面。副本 0 返回页面 `200`，浏览器成功加载脚本和样式。副本 1 返回原生 `/api/remote.mux` 的 `101`。发送后同一连接交换双向帧，原生对话界面显示固定流式回复。后端观察和前后 Workspace 摘要确认两类请求使用同一环境主机与 DSH 实例，数据库始终只有一条 Workspace 记录。

## 历史验收记录

BEN-03-01 已在隔离双副本 HTTPS 门户上从已就绪 Workspace 打开原生 DSH。Chromium 观察到入口兑换 `303`、页面及脚本和样式 `200`、原生 WebSocket `101`。页面和 WebSocket 分别经过不同副本并落到同一绑定，原生界面展示固定流式模型的一轮回复。核准目标的入口、绑定和模型待验。

## 2026-12-12 本机双 K3s 复跑

WORKER C 从 `9f684b3bc237789a915022e40901db8ddb9e5046` 启动独立的 `bento-c-test` 平台和沙盒 K3s `v1.34.1+k3s1`。平台使用 NGINX HTTPS、Keycloak 26.8.2 和 PostgreSQL 17.12。沙盒使用 Agent Sandbox 1.0.10、HostPath CSI 1.17.1 和原生 DSH 0.2.2-rc.5。Chromium 经本线入口访问门户和环境域名，验证两个专用账号的正常会话。

### 复跑

1. 按 C 线环境说明取得共享时段并启动本线。记录平台和沙盒各自的 `kube-system` UID，确认两个 UID 不同。记录实际 Bento Server、原生 DSH 基础镜像与派生夹具镜像。
2. 用 [固定 Messages 夹具](../../../scripts/acceptance/fixtures/ben-03-01/model.mjs) 启动仅在隔离网络可达的 HTTP 服务，端口为 `8787`。C 线将服务容器连接到 `bento-c-test` 的 `198.19.249.6`，不发布端口。用 [夹具镜像定义](../../../scripts/acceptance/fixtures/ben-03-01/Dockerfile) 从当前 DSH 镜像派生镜像。构建时指定 `--build-arg DSH_IMAGE=bento-local-dsh:9f684b3` 和 `--build-arg MODEL_URL=http://198.19.249.6:8787`。镜像复用原生 DSH 启动流程，模型使用占位 API key，并从测试网络的固定端点返回两个文本增量及 `message_stop`。
3. 导入候选镜像到沙盒 K3s。更新本线平台 `bento-server-config` 的 `BENTO_DSH_IMAGE` 后重启 Server 部署。复用已有测试绑定时，为两位账号已经挂起的 Sandbox 同步修改其 Pod 模板镜像。首次分配时由 Provider 创建使用配置镜像的 Sandbox。
4. 复制 [A01 示例配置](../../../scripts/acceptance/ben-a01.example.json) 到本线运行目录并填入隔离 HTTPS 域名，设置 `isolated: true`。将 `chromiumPath` 指向本线 Chromium 启动包装器，按本机入口脚本传递通配域名映射和该证书的 SPKI 指纹。将 `bindingCommand` 配成 [只读绑定观察器](../../../scripts/acceptance/ben-a02-kubernetes.mjs)。C 线的观察器通过沙盒节点内的 `kubectl` 和本轮续签的 `ben-a01-observer` kubeconfig 读取实际绑定。
5. 从仓库根运行下列命令。使用新的输出文件路径，保留每次尝试的结果。

    ```sh
    node --env-file=/path/to/accounts.env scripts/acceptance/ben-a01.mjs \
      --native-dsh /path/to/config.json /path/to/new-evidence.json
    ```

6. 核对每位账号经门户进入已就绪 Workspace。检查入口申请 `200`、票据兑换 `303`、原生文档和脚本与样式 `200`、原生 `/api/remote.mux` 升级 `101`。确认本轮发送和接收帧来自同一条升级连接，助手区域显示包含最后一个增量的完整回复并结束生成。前后对比两位账号各自的 Workspace、PVC UID、PV UID 和 Pod UID。以只读 PostgreSQL 查询核对 Gateway 授权、登录会话、Workspace 的成员归属，以及 Workspace 绑定与 Kubernetes 读回。
7. 正常释放两个测试 Workspace，核对两次释放均完成后恢复平台 ConfigMap 和挂起 Sandbox 的原 DSH 镜像配置。清理本线临时夹具，按 C 线过程正常停机后归还共享时段。

### 实测结果

北京时间 13:41:08–13:41:26，`attempt03.json` 标记为 `scenario: BEN-03-01`、`mode: isolated`、`result: passed`，六项通过。本轮复用 C 线两个测试卷，先恢复各自 Workspace，再通过门户打开已就绪环境。

| 检查       | Alice                                                       | Bob                                                         |
| ---------- | ----------------------------------------------------------- | ----------------------------------------------------------- |
| 已就绪入口 | 申请 200 → 兑换 303 → 原生根页 200，加载 7 个脚本和样式资源 | 申请 200 → 兑换 303 → 原生根页 200，加载 7 个脚本和样式资源 |
| 原生长连接 | 101，本轮发送 2 帧、接收 48 帧                              | 101，本轮发送 2 帧、接收 48 帧                              |
| 原生助手   | 完整助手回复，含本轮标记和末段文本                          | 完整助手回复，含独立的本轮标记和末段文本                    |
| 持久绑定   | Workspace、RWOP PVC、PV、Pod UID 前后一致                   | Workspace、RWOP PVC、PV、Pod UID 前后一致                   |
| 会话归属   | 6 条有效环境授权与登录会话及 Workspace 同属 Alice，错配 0   | 6 条有效环境授权与登录会话及 Workspace 同属 Bob，错配 0     |

两个账号的 Workspace、PVC、PV 和 Pod UID 各自独立。数据库 `default_workspace` 中的卷和实例与 Kubernetes 只读观察器一致。环境授权读回关联 `gateway_grant`、`bento_login_sessions` 和 `default_workspace`，计数包含诊断轮留下的有效授权。运行时浏览器脚本 SHA-256 为 `a17c3bfe1a08008e0761da5eeff3a825517eba1be44f936c3dd6018222061491`。Server 镜像 ID 为 `sha256:1080aceaae8206c6d56150a6b32b06ffbe246bcb95c3554150a9281180bc35b7`，两只沙盒 Pod 的派生 DSH 镜像 ID 为 `sha256:e62498d3bb23f3aa1e405047865f1697fd9f183522db5f2f4b89797a0003f765`。

初次尝试期间，Bento 仍预期原镜像，因此待重开环境一直核对绑定。对齐 Provider 镜像配置后，诊断发现 Playwright 的 Node APIRequestContext 未走隔离 Chromium 的域名映射和证书路径。专用验收入口改由同一浏览器上下文读取门户摘要后通过。

本机原件位于 `$RUN_ROOT/ben-03-01/`。浏览器 JSON 和数据库读回保留状态、计数及测试绑定标识。

| 原件                | SHA-256                                                            |
| ------------------- | ------------------------------------------------------------------ |
| `attempt03.json`    | `71a789b7622ff461d1fccbfe4aea2008dfe6d0b480a9360899cb80796fae9435` |
| `ownership-db.json` | `7fd59af4bb8703580c1ba2e37ac1e5a160582e29b3bf1a4bbf279ba3fcf386cc` |

两次 Workspace 释放均为 `succeeded`，已恢复平台与 Sandbox 的原镜像配置，清理夹具并正常停止 C 线四只测试容器；共享时段已交还。原件为 `release.jsonl` 和 `stack-stop.log`。

本轮通过本机双 K3s 的 BEN-03-01 路径。受控主机的固定流式夹具结果沿用 [BEN-A01 核准 MVP 记录](BEN-A01-DUAL-CLUSTER-BROWSER-VERIFICATION.md#2026-12-11-核准-mvp-目标)。组织生产 OIDC、入口和私网权限、生产 CSI 以及真实模型端点与推理结果待目标联验。
