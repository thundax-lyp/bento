# BEN-05-06 PDF 导入限额与重名确认覆盖

默认限额和重名覆盖复验通过。以修复后 `92aad53` 的文件清单核对确认前后内容和配额，早期非默认档位单列。相关 PR [#159](https://github.com/thundax-lyp/bento/pull/159)。

## 2026-12-14 双集群默认限额与确认覆盖

运行编号 `BEN-05-06-B-20261214`。用户通过 MASTER 核准本线独占双 K3s 等效环境，范围仅为已公布限额与重名覆盖。核准后用两个新成员分别执行基线和修复版。独立网络、回环 HTTPS 入口、临时域名与证书、独立身份库和业务库、独立 CSI 数据目录与常驻隔离。双副本同节点，真实 Kubernetes Provider，原生 DSH 0.2.2-rc.5，K3s v1.34.1-k3s1、Keycloak 26.8.2、PostgreSQL 17、HostPath CSI 1.17.1，1 GiB RWOP。仅认定该入口与卷上默认限额的行为，不外推生产额度、生产存储或跨节点可用性。

- 起点 `24492ad503bcceb0bfdd0a4cafe033d8e2e3e535` 相对 Server 构建 `765bf2a7715c45982cd59846b14322cd886f6c87` 只改文档。两副本镜像 ID `sha256:3931978d2ba13631655b8fe420c975e6deb3eafc1f8aea1e4e26ee27dac71a3d`，进程二进制 SHA-256 均为 `ddc9585115339f30a86dd3449ce21cf161ab51fafb3698b167b8d232d4eff1d4`。入口复用常驻 Nginx 模板，仅替换地址、端口与域名，运行配置中请求和响应缓冲均关闭。
- 基线 DSH 镜像 ID `sha256:c8be2864497633a8e96f56f1da4200bfffd2698652c0c8726e095bef0bdf8f6d`。浏览器经门户登录后原生上传，262144 字节成功，超 1 字节客户端拒绝、接口 413。同名不同内容 409，旧文件保留，改名成功。四份 262144 字节文件写满后再传 4096 字节返回 507。界面只提示改名，未提供覆盖确认。
- 修复提交 `92aad536f2391f3b82730f560d8d6880772f08fc`。在基线镜像上仅替换 `deploy/images/dsh/pdf-import/` 下的 host.mjs 与 client.mjs，重建镜像 ID `sha256:0b1b21be344f2f7a6d9a15180de105816dabbb318a742546695b5a59f3e592e1`。Pod 内文件 SHA-256 分别为 `26933292fd5b4a116512e00c6be983df34fa5dd057b90d97c0f5a5df39ab6f70`、`78e70b894a01c2ded1ec5417aa035fc3c4653e4c0ee4038c9d43e9597cff1e6b`，与提交一致。Pod UID `a3c6a959-029d-4745-a639-8a68fe5b17d0`，PVC UID `f8f802ac-62b5-404c-8686-898cab306e80`，PV UID `fe322e74-1cc5-48c7-a01d-613652ef6783`。

### 正式复跑与结果

**BEN-05-06 通过**，限上述核准范围。Chromium 160.0.8195.19 经 HTTPS 门户、OIDC、打开 Workspace、进入 DSH，WebSocket 101。Workspace `095c7bc4-cc7f-4485-b274-0baa2343ae55`。按[限额脚本](../../../scripts/acceptance/ben-a02-limits.mjs)中 `pdf(size, label)` 生成 262144 字节的 A、B、C 三份 PDF。每步只读盘点实际写入 Pod 的挂载，核对文件名、长度、inode、SHA-256 及暂存目录。排除独立计量的 .dsh，deepseek-harness 内无常规文件。14 次盘点均无导入暂存残留。

| 步骤与复跑方法                                                                                                                       | 实测结果                                                                                                                                                                                    |
| ------------------------------------------------------------------------------------------------------------------------------------ | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| 查看「导入 PDF」旁的限制，上传 A 为 original.pdf                                                                                     | 「单文件 256 KiB · Workspace 1 MiB · 同时 1 个」。201，提示已保存到 /workspace/original.pdf，用量 262144。                                                                                  |
| 控件选择 262145 字节，再通过同一环境域的导入接口发送该文件                                                                           | 界面提示「该 PDF 超出单文件导入上限。」且没有 POST。接口返回 413 `file_too_large`，提示上限 262144 字节。                                                                                   |
| 同名选择 B，取消覆盖，再将 B 改名为 retry.pdf 上传                                                                                   | 409，弹窗列出文件名和覆盖后果。取消后提示「同名文件已存在。原文件已保留，请改名后重试。」A 仍为 inode 276758666。改名 201，用量 524288。                                                    |
| 在同一浏览器的另一页经原入口发起已确认的 A→B 覆盖请求，限制该页上传为 8192 字节/秒。首笔未传完时查询 limits，从原页上传 parallel.pdf | `inFlight=true`，第二笔 409，界面提示「已有 PDF 正在导入，请等候完成。」两笔分落两个 Server，首笔已进入 DSH，证明该入口实际流式转发。                                                       |
| 用 AbortController 中断首笔，等待在途释放，重新选择 B 并明确确认，再选 B                                                             | 浏览器 AbortError，入口 400，`inFlight=false`。原 inode 和 A 摘要未变，用量 524288。重试先 409，确认后 201，原路径变为 B、inode 276758583。再传 200，提示相同版本已保存，inode 和用量不变。 |
| 再用 A 导入 third.pdf 和 fourth.pdf，追加 4096 字节 full.pdf                                                                         | 两次 201，用量 786432→1048576。追加返回 507，提示「Workspace 导入额度不足，上限为 1048576 字节。」四个文件保持不变。                                                                        |
| 在满额下同名选择 C 并确认。Chromium CDP Fetch 在带 confirm 的响应阶段丢弃成功回执，再选 C                                            | 入口 409→201。界面提示「未收到导入回执。可选择原始 PDF 核对版本，或重试。」卷上已为 C，inode 276758591。重试 200，inode 不变，仍为四个文件、1048576 字节，`inFlight=false`。                |

A、B、C 的 SHA-256 依次为 `1e6f2afbb6b5ba77418a6c23d41428ea32ed78263bab7bdacd5c782a46862527`、`4ef351246e5dbe45d7123ca6560f2a36542a5fda62f571b3554e9d28d5e005ab`、`1040f67d1ae56c438d273be52e66a310f2c0e64de235fa85895a0a46647673e9`。补充回归运行 `node --test deploy/images/dsh/pdf-import/host.test.mjs`，16 项通过，含确认过期、目标消失、替换后超额 1 字节和同版本重试。

受控运行产物 `BEN-05-06-B-20261214.tgz` 仅本线授权人员可读，SHA-256 `7b6b73e39c17d2968a8ed55b952f9f0ff62c11826547c0a62178d681e21ff052`。其中 base.log、fixed.log 为浏览器与卷盘点记录，ready.audit、routes 为运行身份与入口记录。在解包后的 proof 目录执行 `node verify.mjs` 可复核 14 份文件清单、摘要和用量。

验后按资源身份释放临时双集群、身份库、业务库、卷、网络、测试镜像和凭据。常驻两副本与两个 DSH 仍就绪，原两块 PVC 身份未变。

## 早期验证与复跑记录

2026-12-11，Bento A 在独立 Docker Desktop 容器和回环 HTTPS 入口用 Chromium 158.0.8127.18 登录原生 DSH Web。DSH 版本为 `0.2.2-rc.5`，镜像运行环境为 Linux arm64、Node.js 24.19.0。浏览器与认证接口使用同一个 DSH 会话和同一 Workspace。测试使用空白绑定目录，DSH Home 独立于 Workspace。

### 被测构建

| 项目                | 值                                                                        |
| ------------------- | ------------------------------------------------------------------------- |
| Bento 源码提交      | `f8dd73a8c68ef11c30c34f02fd6c97904146726c`                                |
| OCI 镜像索引        | `sha256:f7bf1c21c3cc424190344a20ae52179069f1149138f772416ae614e49b95d7ed` |
| Linux arm64 清单    | `sha256:4d53840eb498e77742cd8e3088c2a7b09825a810070a83cabedc8212656fcf12` |
| Linux arm64 配置    | `sha256:bf90ec07186a74e7a003d678e7f1ed5a1f2bf8823b12e1c1df7051e46b115a24` |
| 运行镜像 host.mjs   | `97db94901ad5d2b057f6588eb5604df7ade5247d97cd0de5107d43854708f247`        |
| 运行镜像 client.mjs | `08dbb1b893badee4b58d380aed60ddd36001df0f7f534fae09ef080f913f0af3`        |

镜像用仓库 [DSH Dockerfile](../../../deploy/images/dsh/Dockerfile) 构建，启动后从容器内核对 `dsh --version`、`host.mjs` 和 `client.mjs` 的 SHA-256。两个扩展文件与起始提交一致。

### 浏览器与认证接口结果

| 场景                   | 操作与观察                                                                                                                                                                                                                                                           |
| ---------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| 上传前                 | 原生界面显示「单文件 256 KiB · Workspace 1 MiB · 同时 1 个」。                                                                                                                                                                                                       |
| 恰好 256 KiB           | 从导入控件选择 262144 字节的有效 PDF，HTTP 201，显示「已保存到 /workspace/boundary.pdf」。回执的路径、大小和摘要均与磁盘文件一致。                                                                                                                                   |
| 超 1 字节              | 选择 262145 字节 PDF，界面提示「该 PDF 超出单文件导入上限」，没有发出上传 POST。经同一会话直接提交同一文件，HTTP 413 `file_too_large`。                                                                                                                              |
| 第二个在途请求         | 首次上传的请求体暂停后读取到 `inFlight: true`。另一个认证请求返回 HTTP 409 `import_in_progress`。放行首次请求后该文件返回 HTTP 201，检查结束读取到 `inFlight: false`。                                                                                               |
| 重名后改名重试         | 从同一原生控件选择内容不同的同名 PDF，HTTP 409 `file_exists`，页面提示「同名文件已存在。原文件已保留，请改名后重试。」。此时文件清单、大小和摘要不变。保持待上传内容一致，以 `renamed.pdf` 重新选择，HTTP 201，页面显示新路径，磁盘上的两个文件均与各自源 PDF 一致。 |
| Workspace 导入额度不足 | 将用量填至 1048575 字节后从原生控件提交 594 字节 PDF，HTTP 507 `workspace_quota_exceeded`，界面提示「Workspace 导入额度不足，上限为 1 MiB。」。拒绝前后均为 6 个文件、1048575 字节、剩余 1 字节，目录和全部文件摘要不变，无导入暂存。                                |

| 文件                      | 字节   | SHA-256                                                            |
| ------------------------- | ------ | ------------------------------------------------------------------ |
| `/workspace/boundary.pdf` | 262144 | `0c152bea38198abbe100052fdf462d30b7c1458dc3dc005aa1e3c44afef34d98` |
| `/workspace/renamed.pdf`  | 594    | `456cc98ccf90d21c3337b5c793985260f9bfea65d9b8f4d1c8318ec709abc0c3` |

### 复跑

1. 使用本线空白 Workspace 和独立 DSH Home。由 Dockerfile 构建 DSH 镜像，设置容器自身的具体 IP 为 `BENTO_DSH_HOST`，将原生端口经独立 HTTPS 入口暴露给浏览器。记录镜像索引、清单、运行配置以及实际容器内扩展文件的 SHA-256。
2. 从容器内的 `/run/bento/launch-token` 读取本轮启动令牌，经 `BENTO_A02_DSH_URL` 注入原生 HTTPS 启动地址。自建测试证书经 `NODE_EXTRA_CA_CERTS` 和 `BENTO_A02_CHROMIUM_SPKI` 分别提供给 Node 和 Chromium，避免在证据中记录令牌。
3. 执行 `node scripts/acceptance/ben-a02-limits.mjs <workspace-mount> <new-evidence.json> <playwright-module>`。浏览器在实际 DSH 页面向文件控件注入选中的 PDF，检查界面文本和网络响应。第二次选择使用相同字节和新的文件名，模拟本地改名后重新选择。脚本从独立挂载读回数据并比较请求前后的文件清单。可用 `BENTO_A02_CHROMIUM_PATH` 指定浏览器。省略 Playwright 模块时运行认证接口模式。两次运行各使用干净 Workspace。 [取证脚本](../../../scripts/acceptance/ben-a02-limits.mjs)
4. 验证 HTTPS 单在途时，使用与目标调用一致的入口，并确认测试路由逐段转发请求体。脚本会停住首笔请求体并通过同一入口查询 `inFlight`，再提交第二笔。使用卷挂载复核拒绝前后目录、文件大小和摘要，并确认在途归零。 [受控主机 现场证据](BEN-A02-PDF-AND-LIFECYCLE-VERIFICATION.md#ben-a02-隔离预跑与复跑)
5. 执行 `node --test deploy/images/dsh/pdf-import/host.test.mjs` 和 `npm run check`。前者覆盖发布、重名保护、大小限额、在途状态与失败清理。 [扩展回归](../../../deploy/images/dsh/pdf-import/host.test.mjs)

2026-12-09 的首次验证覆盖相同大小、容量、在途和重名限制。该次缺少可核对的扩展构建提交和镜像摘要。上面的新验证保留完整的构建和浏览器证据。目标 CSI、核准部署及生产配额配置仍待联合验收。

### 主干非默认档位复验

2026-12-11，Bento C 在 `53c8c5b8ca40a28fcebd0796e093f380c82da62e` 上用独立 Docker 网络、空白绑定目录、独立 DSH Home 和回环 HTTPS 入口复验。测试值为单文件 **524288 字节**、Workspace **2097152 字节**、同时 **1 个**。运行原生 DSH `0.2.2-rc.5`、Linux arm64 Node.js `24.19.0`、Chromium `160.0.8195.19`、Playwright Core `1.61.1`。镜像 OCI 索引为 `sha256:64a8a852d303113eb71fc9b1212286ba11ed01846a8eb66e67afc56818c5b277`，arm64 清单为 `sha256:56463de45ddb31c287d7e56d6007cfbe5c3b54a529d170383b04ea5f14c4ae6d`。

#### 配置与执行路径

配置接入已由 [PR #97](https://github.com/thundax-lyp/bento/pull/97) 合入主干（配置提交 `f1dcf46957bda78ead178889dd74207362e77226`）。YAML 的 `pdf_max_bytes`、`pdf_workspace_quota_bytes` 映射到对应的 Server 环境变量。Server 校验取值后交给 Kubernetes Provider，在创建 Pod 模板时注入两个变量。已运行的 Pod 使用原启动配置。门户签发环境入口，Gateway 兑换后转发已授权的 DSH 请求。原生插件通过 `GET /api/bento/workspace-pdf/limits` 获取并展示限额，由沙盒扩展的 POST 处理器执行大小、Workspace 逻辑字节配额和单在途限制。 [配置示例](../../../config/bento.test.example.yaml) · [Server 装配](../../../apps/bento-server/internal/server/server.go) · [Pod 注入](../../../apps/bento-server/internal/environment/kubernetes.go) · [接口](../../20-interfaces/BENTO-SERVER-INTERFACE.md#dsh-web-导入边界) · [扩展](../../../deploy/images/dsh/pdf-import/host.mjs)

#### 浏览器与卷回读结果

| 场景           | 实测结果                                                                                                                                                                                                                                               |
| -------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| 显示与精确边界 | 界面显示「单文件 512 KiB · Workspace 2 MiB · 同时 1 个」。选择 524288 字节的有效 PDF 得到 201，界面确认保存至 `/workspace/boundary.pdf`。回执与卷上 SHA-256 均为 `f5c3333effc2a20c910c36d49adaf14f5631b7006a7084943439732931db8b26`。                  |
| 超一字节       | 选择 524289 字节的 PDF 后提示「该 PDF 超出单文件导入上限」，未发送上传请求。同一会话直接提交得到 413 `file_too_large`。                                                                                                                                |
| 配额前后       | 以已保存 PDF 填至 2097151 字节后，从原生控件选择 594 字节 PDF，得到 507 `workspace_quota_exceeded`，页面给出 2097152 字节上限。卷上前后均为 6 个文件、2097151 字节、剩余 1 字节。清单、大小与各文件 SHA-256 相同，无导入暂存，最终 `inFlight: false`。 |
| 在途和重名     | 暂停首笔请求时读取到 `inFlight: true`，第二笔得到 409 `import_in_progress`，放行后恢复空闲。不同内容同名得到 409 `file_exists`，原件保留，改名后成功保存。                                                                                             |

#### 非默认档位复跑

按上节的独立镜像、绑定目录、启动令牌和证书方式准备环境。代理保留原请求 Host，支持 WebSocket Upgrade 并逐段转发请求体。测试 Pod 或独立容器的启动环境设为 `BENTO_PDF_MAX_BYTES=524288`、`BENTO_PDF_WORKSPACE_QUOTA_BYTES=2097152`。使用全新的卷和证据路径。浏览器进入 DSH 后，脚本会在需要时先选择 `Default workspace`。

```sh
BENTO_A02_EXPECT_PDF_MAX_BYTES=524288 BENTO_A02_EXPECT_PDF_WORKSPACE_QUOTA_BYTES=2097152 \
  node scripts/acceptance/ben-a02-limits.mjs <workspace-mount> <new-evidence.json> <playwright-module>
node --test deploy/images/dsh/pdf-import/host.test.mjs
npm run check
```

本次浏览器从原生 DSH HTTPS 入口启动，容器直接注入配置。Kubernetes 参数传递依据主干实现及配置回归。同一 Bento 基线另用 [BEN-01-03 入口](../../../scripts/acceptance/ben-01-03.mjs) 复跑 [BEN-12-03](BEN-12-03-PDF-CONCURRENCY-VERIFICATION.md)，由 Docker 测试 Provider 注入 8 MiB／32 MiB，PostgreSQL 17.11。首次等待 DSH 导入控件超时，复跑经门户 OIDC、Gateway 和 Chromium 通过，用时 61.46 秒（Go race）。实测 8388609 字节返回 413，配额拒绝前后 Alice 用量 33554053 字节，Bob 的两个 8388608 字节导入成功，中断后无暂存且可重投。扩展回归 14 项与 `npm run check` 均通过。同一档位的 Kubernetes 联验见下节。目标 Ingress、CSI 及核准档位仍待验收。

### 隔离 Kubernetes 非默认档位联验

2026-12-11，C 线基于 `9256e9416fce5bbd3901b4715dad2a75e94680af` 在受控主机上通过此隔离子场景。实际 Server 以 `BENTO_CONFIG_FILE` 加载 YAML，使用生产 Kubernetes Provider 创建 Sandbox 和新的 DSH Pod。门户经签名 OIDC fixture 完成登录，浏览器点击「打开 Workspace」并兑换 Gateway 入口，再使用原生 DSH 导入控件。HTTPS 由 C 线回环 TLS 代理提供，Chromium 经 SSH 隧道访问。浏览器对隔离入口的测试证书启用例外。

| 组件          | 被测版本或镜像                                                                                                                                          |
| ------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Kubernetes    | `rancher/k3s:v1.34.1-k3s1`，linux/amd64，镜像 ID `sha256:7a78342ef2af99cb40e3339b22dbd04a43d1be4dac5939204313c1f1711e3d2e`                              |
| Sandbox       | `registry.k8s.io/agent-sandbox/agent-sandbox-controller:v1.0.10`                                                                                        |
| Workspace CSI | `registry.k8s.io/sig-storage/hostpathplugin:v1.17.1`，registrar v2.13.0、attacher v4.8.0、provisioner v5.2.0，1 GiB RWOP PVC                            |
| 数据库        | `postgres:17`，实际 PostgreSQL 17.11，镜像 ID `sha256:82903352d6faf8f8a318bc4353d1cb1db67d4a5ff968d2799b2718e2cb00afa2`                                 |
| DSH           | `bento-l4-a02-dsh:9256e94`，DSH 0.2.2-rc.5，Node.js 24.19.0，linux/amd64 清单 `sha256:5d22260108bba9ac0edeea129e104bf90494f7a593dfdd76a00dff7a933edca4` |
| 浏览器        | Chromium Headless Shell 160.0.8195.19，Playwright Core 1.61.1                                                                                           |

C 线使用独立 Docker 网络、K3s 实例、PostgreSQL 和专用合成成员 `a02-member`。Provider 使用 `bento-provider` 身份申请资源。绑定观察器使用 `ben-a01-observer` 读取 Pod、PVC 和 PV，`pods/exec` 权限探测被拒。单独的 `a02-inventory` 身份在测试命名空间执行 Pod 环境和挂载文件盘点，Secret 列举权限探测被拒。三者的 kubeconfig 独立，浏览器只持门户和环境会话。盘点忽略 DSH Home，符合导入配额的计量边界，并检查有无暂存。

| 检查               | 实测结果                                                                                                                                                                                                               |
| ------------------ | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| YAML 到新 Pod      | YAML 的 `pdf_max_bytes: 524288` 和 `pdf_workspace_quota_bytes: 2097152` 最终分别出现在新 Pod 规格和容器进程环境。浏览器、Pod、PVC 和 PV 对应同一个 Workspace。终态复查绑定一致。                                       |
| 限额和精确边界     | 原生控件显示「单文件 512 KiB · Workspace 2 MiB · 同时 1 个」。524288 字节 PDF 得到 201，保存到 `/workspace/boundary.pdf`，回执与卷上 SHA-256 均为 `f5c3333effc2a20c910c36d49adaf14f5631b7006a7084943439732931db8b26`。 |
| 多一字节           | 原生控件拒绝 524289 字节文件，未发送上传 POST。同一浏览器会话直接请求得到 413 `file_too_large`。两次拒绝前后的文件清单、大小和摘要一致。                                                                               |
| 重名               | 原生控件得到 409 `file_exists` 并保留原文件，改名后得到 201。                                                                                                                                                          |
| Workspace 空间不足 | 上传 594 字节时只剩 1 字节，原生控件得到 507 `workspace_quota_exceeded` 并显示 2097152 字节上限。拒绝前后均为 5 个文件、2097151 字节，清单、大小和全部 SHA-256 一致，无暂存，最终 `inFlight: false`。                  |

复跑使用新数据库并分配了新 Workspace。终态比对的 Workspace ID 为 `d891d1b9-f9b5-4d86-a30c-dc51a7ca06d5`，Pod UID 为 `24866ceb-c235-467b-93fe-57e023194904`，PVC UID 为 `69325114-7dfd-41eb-8f4a-c7e1f8acf145`，PV UID 为 `b7022cb4-26ff-4fe5-aacf-cd111325b68d`。扩展回归 14 项通过。

#### 隔离联验复跑

1. 创建专用 K3s 和 PostgreSQL，预载上述镜像。运行 Agent Sandbox 控制器及单节点 CSI HostPath，保留 registrar、attacher 和 provisioner。嵌套 K3s 中为 `/var/lib/kubelet/pods` 和 `/var/lib/kubelet/plugins` 分别提供 shared mount，并建立 `volumeBindingMode: Immediate` 的 HostPath StorageClass。使用[沙盒访问清单](../../../deploy/kubernetes/sandbox/access.yaml)和[绑定只读清单](../../../deploy/kubernetes/acceptance/binding-reader.yaml)。另在沙盒命名空间给盘点身份授权 `get pods` 和 `get/create pods/exec`。
2. 从仓库的 [DSH Dockerfile](../../../deploy/images/dsh/Dockerfile) 构建同一源码版本的镜像。以[测试 YAML](../../../config/bento.test.example.yaml)为起点，设置监听 `127.0.0.1:18080`、门户 `https://portal.a02.test:18443`、环境域 `apps.a02.test`、签名测试 OIDC `http://127.0.0.1:18900`、OIDC Client ID `bento` 和合成成员 `a02-member`。设置 Provider kubeconfig、CSI StorageClass、DSH 镜像、`access_mode: ReadWriteOncePod`、`pdf_max_bytes: 524288` 和 `pdf_workspace_quota_bytes: 2097152`。每次复跑使用新的专用数据库，让门户真实分配新 Workspace。
3. 用 `go -C apps/bento-server test -c -o <binary> ./internal/server` 为能直达 Pod IP 的 Linux 环境构建[入口夹具](../../../apps/bento-server/internal/server/workspace_file_limits_kubernetes_browser_test.go)。在该隔离网络中设置 `BENTO_A02_SERVE_FIXTURE=1`、`BENTO_CONFIG_FILE`、专用 PostgreSQL DSN 与测试 OIDC secret，运行 `<binary> -test.run '^TestServeA02PDFLimits$' -test.v -test.timeout=45m`。夹具启动生产 Server 入口，并监听 TLS 18443 和签名 OIDC 18900。仅把两端口转发至浏览器主机回环地址的同端口。
4. 在浏览器主机创建 JSON 配置，填写 `portal` 为 `https://portal.a02.test:18443`，并设置 `kubeconfig`、`inventoryKubeconfig`、`context`、`namespace`。两个 kubeconfig 经联验专用 API 转发访问实际沙盒集群。需要时以 `BENTO_A02_CHROMIUM_PATH` 指定 Chromium 可执行文件。用不存在的证据文件路径运行下列命令。结束后清理该次运行的容器、网络、卷、转发和凭据。

```sh
node scripts/acceptance/ben-a02-limits.mjs --kubernetes <observer-config.json> <new-evidence.json> <playwright-module>
node --test deploy/images/dsh/pdf-import/host.test.mjs
npm run check
```

此联验覆盖非默认档位下的大小、重名和空间边界。暂停请求体的单在途检查见前面的独立证据。核准生产 Ingress、CSI 和档位仍待验收。

### BEN-A02 核准 MVP 限额

2026-12-11 17:10（北京时间），Bento A 在受控主机的 `bento-l2-a02-c80e403` 双 K3s 上通过限额复跑。Server 为 `c80e40301d4f1c04d3cf2b472a4a5f1bcf2a5ef1`。Chromium `160.0.8195.19` 从 HTTPS 门户经 Keycloak `26.8.2` 登录专用配额账号，经实际 Gateway 进入原生 DSH `0.2.2-rc.5`。环境变量在 Server、Pod 定义和 DSH 容器中一致，单文件 262144 字节，Workspace 1048576 字节，同时 1 笔。Workspace 的 RWOP PVC 为 1 GiB。 [部署与生命周期](BEN-A02-PDF-AND-LIFECYCLE-VERIFICATION.md#ben-a02-核准-mvp-验收)

| 检查             | 核对结果                                                                                                                                                                                                                                                                                                   |
| ---------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| 大小边界         | 原生界面显示「单文件 256 KiB · Workspace 1 MiB · 同时 1 个」。262144 字节返回 201，路径 `/workspace/boundary.pdf`，落盘 SHA-256 为 `0c152bea38198abbe100052fdf462d30b7c1458dc3dc005aa1e3c44afef34d98`。262145 字节在界面被拒且没有 POST，同一环境会话直接提交返回 413 `file_too_large`，卷清单和摘要保持。 |
| 单在途与流式转发 | 经同一 HTTPS 环境入口先送出 64 字节并暂停，`/limits` 返回 `inFlight: true`。第二笔返回 409 `import_in_progress`。继续首笔并完成请求体后返回 201，终态 `inFlight: false`。                                                                                                                                  |
| 未确认重名       | 不同内容的 `boundary.pdf` 返回 409 `file_exists`，原件清单、大小和 SHA-256 保持。相同待上传内容用 `renamed.pdf` 重试返回 201，594 字节，落盘 SHA-256 为 `456cc98ccf90d21c3337b5c793985260f9bfea65d9b8f4d1c8318ec709abc0c3`。                                                                               |
| 空间不足         | 留 1 字节时从原生控件尝试导入 594 字节，返回 507 `workspace_quota_exceeded`。拒绝前后均为 6 个文件、1048575 字节，目录、文件大小和全部 SHA-256 一致，无暂存。                                                                                                                                              |

只读盘点 Pod 按实际 PV 的 CSI 卷句柄挂载同一 HostPath 目录。配额 Workspace 为 `3af23614-dc7b-42db-a562-9f5b548c0f15`，PVC UID `6a721e2f-f19c-4945-8eb0-a71fa4d5f78b`，PV UID `84cf95fd-0f95-493c-b0cd-01143213713c`，Pod UID `5e154253-9f7b-4149-b7cf-66fbcbbbe71d`。首轮浏览器完成边界上传，直接 POST 缺少环境 Origin 被 Gateway 拒绝。按已核对的名称与摘要清除该次写入的测试文件后，复跑先确认空白卷，在认证会话的直接 POST 中带上实际同源 Origin，再执行全套边界检查。

本轮用 [限额脚本](../../../scripts/acceptance/ben-a02-limits.mjs) 的仓库外适配版，将 Kubernetes 登录接入本线 Keycloak 与实际 HTTPS 入口，从浏览器取得同一环境会话，并通过卷只读挂载取证。复跑入口为归档中的 `run-quota.sh`，结果为 `quota-20261211-171015.json`。生产入口、容量档位、覆盖确认、中断与安全重试继续按生产验收执行。

### 本机双 K3s 上传中断与安全重试

2026-12-12，B 线在 Bento `9f684b3bc237789a915022e40901db8ddb9e5046` 的本机独立双 K3s 上通过传输中断与重试联验。Chromium 158.0.8127.108 通过回环 HTTPS 门户和 Keycloak 26.8.2 登录，经 NGINX 和实际 Bento Gateway 进入原生 DSH 0.2.2-rc.5（Node.js 24.19.0）。实际运行的 Server 镜像 ID 为 `sha256:ac60a3f399d1d9eb6b5bf1f61cedf6e1f0731b724cb3c70c97c2ebd71c2678cf`，DSH 镜像 ID 为 `sha256:190ed1fcfcded52895877dc01024d9cc9c30a247946e0b74bac0354b5b2a29ec`。

单文件上限为 262144 字节，Workspace 导入额度为 1048576 字节，同时允许 1 笔。测试使用保留旧 PDF 的独立 HostPath CSI 1.17.1、1 GiB RWOP 卷。Workspace ID 为 `7ad00f18-db67-4e27-bfe0-372fe49fb952`，Pod UID 为 `e833e237-0dbe-4496-8eb4-98d20b999d6f`，PVC UID 为 `8bf7d765-379b-4703-bba7-ec6b89b828dc`，PV UID 为 `e857ec53-0443-40f5-a2a9-25cdb7919f3f`。盘点通过实际写入 Pod 的挂载执行只读操作，逐项比对目录、文件大小、inode 和 SHA-256，按扩展的逻辑配额口径排除 DSH Home 并单独检查导入暂存。

| 步骤       | 观测                                                                                                                                                                                                                                                                                                                                                 |
| ---------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| 准备       | 保留旧 PDF，加入临时填充文件，使 Workspace 用量为 1048239 字节，恰余 337 字节。                                                                                                                                                                                                                                                                      |
| 中断       | 使用同一浏览器会话和环境 Origin，经同一 HTTPS 入口发起携带完整 SHA-256 和 Content-Length 的 POST。只发送 64 字节，确认 `inFlight: true` 后断开该请求的客户端连接，客户端得到 `ECONNRESET`。暂停时及断开后，卷清单和用量均与准备时一致，暂存为 0。                                                                                                    |
| 核对与重试 | `inFlight` 恢复为 `false`。原生「核对 PDF 版本」对所选版本返回 404 并提示未找到。用「导入 PDF」重选同名同内容的文件，返回 201 并显示路径。卷上只新增一个 337 字节文件，用量恰达 1048576 字节。                                                                                                                                                       |
| 再次核对   | 同名同内容再次导入返回 200，保存路径、inode、用量和摘要保持一致。同名异内容的版本核对返回 409 `version_mismatch`，原内容核对返回 200。旧 PDF 与新 PDF 的 SHA-256 均为 `64ba9509d8359fbe4f68bdf31fa46fc3ad9ff4e685de51f85e7313efdc7abfc2`（测试使用相同字节、不同文件名）。旧 PDF 的 inode 和大小贯穿测试保持一致。终态 `inFlight: false`，暂存为 0。 |

本机证据保存在 B 线运行目录的 `evidence/ben-05-06-retry.json`，复跑脚本为同目录上一级的 `ben-05-06-retry.mjs`，复用仓库 [原生上传夹具](../../../scripts/acceptance/ben-a02-lifecycle.mjs)。首轮客户端因环境 URL 的默认 443 端口无法直达测试入口而失败。复跑保留环境 Host、Origin 和 SNI，将连接指向 B 线回环端口 18187。扩展单测 14 项通过，包含写入者终止和成功回执丢失的回归。后两项故障与覆盖确认仍需在核准目标入口、CSI 及配额档位上联合验证。生产环境也需复跑传输中断。本轮为主干实现的本机复验，仅补充证据。

### 历史验收记录

- **BEN-A02 小规模导入边界**。核准配置下验证文件大小边界及超出 1 字节、空间不足、第二个在途导入和重名保护。 隔离 HTTPS 验证大小、重名改名和额度拒绝，受控主机 经原 HTTPS 入口复核暂停首笔时第二笔被拒，终态以文件盘点为准。核准目标的入口流式转发、CSI 与配额配置仍待验。
