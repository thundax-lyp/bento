# 在本机运行 Bento 外部 Provider

此配置适用于单机开发验证。每种 Provider 使用独立的 Bento PostgreSQL 数据库和私有状态目录。现有 Kubernetes 实例可以继续使用自己的数据库和配置。Portal 与 Workspace 入口沿用 HTTPS 和独立主机名，OIDC 使用正常 Bento 登录链路。

## 配置 Bento

在原有平台、OIDC、成员和数据库配置基础上选择工作目录下的私有 socket：

```sh
export BENTO_LOCAL_PROVIDER_SOCKET=/absolute/private/path/bridge.sock
export BENTO_ENV_DOMAIN=env.test
export BENTO_DSH_PORT=3000
```

启动相应的桥接进程，再启动 `go -C apps/bento-server run .`。本地 Provider 使用正常 Workspace 和 Gateway 路由。Kubernetes 的取回和销毁配置只用于 Kubernetes Provider。桥接进程及 Bento Server 在同一可信开发机上运行，回环端口和 Docker socket 由本机管理员管理。

新镜像只配置原生 DSH 工作目录。升级前删除 YAML 中的 `workspace.pdf_max_bytes`、`workspace.pdf_workspace_quota_bytes`，否则严格解析会拒绝启动。清除已停用的 `BENTO_PDF_MAX_BYTES`、`BENTO_PDF_WORKSPACE_QUOTA_BYTES`，重建模板并核对实际运行版本。旧沙盒不会随桥接进程升级。旧 PDF 配额不会转为通用文件配额，依赖该保护的部署须先验证替代策略。

## E2B Embed

复用同机 Docker 中的 Embed。API 和应用代理分别监听回环端口 3000 和 3002。将 `DOCKER_CONTEXT` 设为核准的 Docker 上下文，`EMBED_ROOT` 设为仓库外的私有绝对路径，预先创建其 `data` 子目录。归档容器与桥接进程共用同一个宿主机数据目录。

```sh
export BENTO_LOCAL_WORKSPACE_DATA="${EMBED_ROOT:?}/data"
docker --context "${DOCKER_CONTEXT:?}" compose -f deploy/local-providers/compose.yaml up -d
export BENTO_E2B_WORKSPACE_DIR="$BENTO_LOCAL_WORKSPACE_DATA"
export BENTO_SANDBOX_TEMPLATE=base
```

用已构建的本地 ARM64 DSH 镜像准备 DSH 运行时：

```sh
docker --context "${DOCKER_CONTEXT:?}" run --rm --pull=never --network none --entrypoint tar "$BENTO_DSH_IMAGE" \
  -czf - -C / usr/local/bin/node usr/local/bin/dsh usr/local/lib/node_modules/@deepseek-ai/dsh opt/bento \
  > "${EMBED_ROOT:?}/runtime.tar.gz.part" &&
mv "$EMBED_ROOT/runtime.tar.gz.part" "$EMBED_ROOT/runtime.tar.gz"
export BENTO_E2B_RUNTIME_ARCHIVE="$EMBED_ROOT/runtime.tar.gz"
```

`BENTO_E2B_SDK_MODULE` 指向本机已安装的 E2B SDK 2.67.1 模块绝对路径。`E2B_API_KEY` 由本地 Embed 安装生成，通过私有环境注入。启动：

```sh
node scripts/providers/e2b-embed.mjs
```

释放先停止专用 DSH 用户下的进程，把 Workspace 与 `.dsh` 写入带校验值的归档并确认落盘，再销毁原沙盒。重开通过持久操作和分配键找回原归档，在新沙盒恢复后发布入口。开发配置上限为 128 MiB 压缩归档、单个桥接进程和一小时计算实例寿命。没有受控归档的意外计算丢失、主机或磁盘故障需要独立恢复方案。

## OpenShell

使用监听回环地址的 Gateway 0.1.6。按实际部署设置 `DOCKER_CONTEXT` 和 `GATEWAY_PORT`。从本地 DSH 镜像构建 OpenShell 镜像：

```sh
docker --context "${DOCKER_CONTEXT:?}" build --pull=false --build-arg DSH_IMAGE="$BENTO_DSH_IMAGE" \
  -f deploy/images/dsh-openshell/Dockerfile -t bento-test-dsh-openshell:ben08 scripts/deploy
export BENTO_SANDBOX_TEMPLATE=openshell-local-dsh
export BENTO_OPENSHELL_ENDPOINT="http://127.0.0.1:${GATEWAY_PORT:?}"
export BENTO_TEST_OPENSHELL_GATEWAY_PORT="$GATEWAY_PORT"
export BENTO_OPENSHELL_IMAGE=bento-test-dsh-openshell:ben08
export BENTO_OPENSHELL_POLICY="$PWD/deploy/images/dsh-openshell/policy.yaml"
node scripts/providers/openshell.mjs
```

`BENTO_OPENSHELL_CLI` 指向本地 0.1.6 客户端，`BENTO_OPENSHELL_STATE_DIR` 指向该 Gateway 专用的私有状态目录。释放调用 Gateway 停止计算并保留 Workspace，重开复核原沙盒归属、Workspace 标识和新的运行代次。应用流量通过回环 gRPC 转发，Provider 在原绑定复核后可重建转发。

## 浏览器验收

`BENTO_AUTH_TEST_DATABASE_URL` 指向本地一次性 PostgreSQL。浏览器使用真实 Bento 门户、签名测试 OIDC 发行者和真实 DSH，运行环境变量与上述 Provider 相同。测试还需配置 `BENTO_TEST_PLAYWRIGHT_MODULE` 和本机 Chromium 可执行文件 `BENTO_TEST_CHROMIUM`。将 `BENTO_LOCAL_WORKSPACE_DATA` 指向已经部署的私有目录，再分别执行：

```sh
node scripts/acceptance/run-ben-08-local.mjs embed
node scripts/acceptance/run-ben-08-local.mjs openshell
```

两条命令均通过 DSH 0.2.2-rc.5 原生会话上传文本附件，核对回执和摘要。释放前与重开后分别创建新会话，以 `workspaceFiles/readBytes` 读取同一挂载卷内的 `/workspace/.dsh/attachments/v1/files` 样本，并单独核对原会话标题。此检查覆盖卷内附件持久化，不证明用户另存到卷根的文件已恢复。升级 DSH 时须核对附件布局。

故障注入只切断该次测试桥接进程的转发。运行器结束后核对并清理本次探测的计算资源，清理成功后删除本轮临时目录。清理失败时保留绑定记录供核查。日志和归档证据应单独存放。结果用于 BEN-08 开发验证，BEN-P04 的正式准入独立判定。

### 专用 Embed 与撤权复验

独立 VM 可把 API 和应用代理分别转发到本机回环的两个空闲端口。设置 `BENTO_LOCAL_EMBED_API_PORT`、`BENTO_LOCAL_EMBED_PROXY_PORT`，由测试环境私下注入 `BENTO_TEST_EMBED_KEY`，未注入时设置 `BENTO_TEST_EMBED_VM` 和 `BENTO_TEST_EMBED_WORKDIR`，从指定 Lima 实例的 Compose 项目读取开发凭据。可用 `BENTO_TEST_EMBED_TEMPLATE` 指定独立模板，默认 base。运行时包须匹配沙盒架构，生成完成并验证摘要后再运行。专用数据库、归档目录与浏览器配置同上。

两端均可设置 `BENTO_TEST_PROVIDER_REVOKE=1`，在释放重开且读回原数据后，浏览器经两个独立 Bento Gateway handler 建立活动连接。运维成员调用退出接口，按回执生效时间核对两路断连不超过 30 秒、旧入口 401 和 WebSocket 重连失败。该轮会退出专用成员，只使用一次性测试库。

### OpenShell 独立切换

每轮新建空私有目录作为 `BENTO_TEST_PROVIDER_CUTOVERS`，设置 `BENTO_TEST_PROVIDER_CUTOVER` 为 gateway 或 database，分别运行。等待目录中出现同名的 `.ready` 文件，表示浏览器已确认原生附件和会话。只在对应专用环境执行一次切换，核对实际接管者与旧端停止证据，完成后将本轮 `.ready` 的完整 JSON 原样复制到同目录临时文件，再原子改名为同名 `.done` 文件。运行器核对 runId、target 和 workspaceId，成功后移除两份信号文件。空文件和旧回执均会失败。测试在 120 秒内等待信号，再经门户重开入口，比对原绑定、标题和文件。保留独立的故障时间、接管状态和运行器输出，不能单凭信号计为切换成功。

### 传输与解析器配置

设置 `BENTO_TEST_TRANSFER=1` 后，在重开并核对原附件之后，分别上传 1、10、100 MiB 原生附件，按 DSH 默认窗口分段读回，校验偏移、文件结束标记和整文件 SHA-256。仅用于一次性测试环境，保留附件直至清理；这不覆盖大文件归档恢复，也不改变服务端上限。

连接限额专项同时设置 `BENTO_TEST_PROVIDER_REVOKE=1` 和 `BENTO_TEST_PROVIDER_QUOTA=1`。同一成员分别登录两个代理，在原生连接基础上继续建立 WebSocket 直到受限，使用声明事件流的请求核对 429 与 `member_connection_limit`。退出前核对数据库中该成员有 6 个名额且属于两个代理，再验证两条活动连接断开与拒绝重连。该专项目标不包含 20 个并发环境的吞吐。

## BEN-08-01 原生附件复验

另设 `BENTO_TEST_TRANSFER_REOPEN=1` 时改在释放前上传并校验三档，重开后不再上传，直接从原路径读回并比对原摘要。该选项优先于 `BENTO_TEST_TRANSFER`。只用于专用空 Workspace。

可同时将 `BENTO_TEST_WORKSPACE_FIXTURE` 指向本轮新建的私有空目录。出现 workspace.ready 后，在 60 秒内核对 JSON 中的 workspaceId、测试成员、Provider 绑定和实例。以沙盒 Workspace 用户在卷根新建 `/workspace/ben-<UUID>.txt`，内容为该 UUID 的 ASCII 字节（无换行），不得覆盖已有文件。成功后按上述原子复制方式将本轮 workspace.ready 原样回传为 workspace.done。浏览器在释放前和重开后用新会话分别核对路径、大小和 SHA-256。取证后按本轮绑定清理测试实例。

新建 Embed 沙盒的 DSH 启动脚本向 NODE_OPTIONS 追加 `--report-exclude-network`（已验证 Node 24.19.0）。首次文件锁识别 libc 时，Node 诊断报告跳过网络信息，避免同步反向解析阻塞事件循环。应用 DNS 重试、绑定复核和网关超时保持原配置。已有进程不变。回退须恢复旧脚本并使用新实例。历史短 DNS 选项已移除。Embed 压缩归档上限为 128 MiB，便于同时容纳三档样本和 DSH 数据。桥接在内存中处理归档，按并发数预留内存。销毁前检查沙盒归档长度、摘要和落盘副本，恢复时在解包前检查上传摘要。超限时保留实例且操作待确认，DSH 此时已停止，需保留原盘并单独处理。该限制不能作为生产容量承诺。

OpenShell 派生镜像仅为固定摘要的 DSH 0.2.2-rc.5 附件库调整目录同步边界。前提是镜像已创建 `/workspace`，释放时 Gateway 保留该沙盒登记，重开仍使用原 Workspace。新建 `.dsh` 仍须同步 `/workspace`，其他主目录沿用上游行为。升级依赖时若摘要不符，构建会失败，须复核上游实现。旧登记继续使用原镜像，验证时请用独立新登记，勿删除原有数据。

在无卷挂载的临时容器中验证并发首次写入、目录打开失败传播及其他主目录的行为：

```sh
docker run --rm -i --network none --entrypoint node "$BENTO_OPENSHELL_IMAGE" \
  --input-type=module < scripts/checks/attachment-boundary.test.mjs
```

完整用例与未覆盖范围见[原生附件复验](../../docs/40-readiness/evidence/BEN-08-01-NATIVE-ATTACHMENT.md)。
