# BEN-A02 PDF 与生命周期联合验收

本次归档复用核准 MVP 的既有实测。停止、释放、PDF 导入和原路径复用共用一组现场记录，不能按引用次数重复计为复跑。相关 PR [#149](https://github.com/thundax-lyp/bento/pull/149)。

本页记录浏览器 PDF、原卷复用和停止及释放的多轮历史实验。各轮按实际部署、版本和已知缺口保留。

## BEN-A02 核准 MVP 验收

2026-12-11 17:08–17:11（北京时间），测试人员在受控主机的独占 `bento-test-a02-c80e403` 运行中用 Chromium `160.0.8195.19` 通过 `--normal-path` 的 18 项检查。部署基线和浏览器验收源码均为 `c80e40301d4f1c04d3cf2b472a4a5f1bcf2a5ef1`。A02 使用独立 Keycloak realm、成员、数据库和 Workspace。平台与沙盒均为 Docker 隔离 K3s `v1.34.1+k3s1`。平台集群运行 Bento Server 和 NGINX 1.27.5，专用 Docker 网络内运行 Keycloak 26.8.2 和 PostgreSQL 17.11。沙盒集群运行 Agent Sandbox v1.0.10、CSI HostPath v1.17.1 和原生 DSH `0.2.2-rc.5`。模型使用固定测试替身。本次文件验证使用原生 DSH 文件 RPC。

HTTPS 门户与登录使用 `127.0.0.1:${PORTAL_PORT}`，环境通配域通过同一平台入口的内网 443 路由。Chromium 与 Node 信任本轮 CA。平台 Server 以专用 Provider 身份通过 TLS 访问沙盒 API，经私网访问 DSH。NGINX 使用 HTTP/1.1、保留 Upgrade 和 Connection 升级头，并设 `proxy_request_buffering off`、`proxy_buffering off`。浏览器建立真实应用 WebSocket，暂停请求体的实测确认请求按段转发。 [配额与流式入口证据](BEN-05-06-PDF-IMPORT-LIMITS-VERIFICATION.md#ben-a02-核准-mvp-限额)

| 绑定与文件                         | 实测值                                                                                                                                                                                                           |
| ---------------------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Workspace ID                       | `c10628be-63dd-412a-9d6e-0684a82738bc`                                                                                                                                                                           |
| 同一 RWOP PVC UID / PV UID         | `e32e90c6-3037-4aa9-a695-aa1fdcba9a8f` / `a799375c-b941-42e3-8ce7-6e0d101163c6`                                                                                                                                  |
| 初次、停止重开、释放重开的 Pod UID | `b6f2fff5-5f22-4f6e-8e2a-7f874377cfd1` → `630733ad-1475-480f-8538-37b8fc8d6bbb` → `caee06fb-4286-4151-8fec-f2ee4d564e1c`                                                                                         |
| 持久挂载                           | 三次 Pod 均挂载原卷到 `/workspace`，`DSH_HOME=/workspace/.dsh`                                                                                                                                                   |
| 保存与读回                         | 原生控件保存 `/workspace/bento-a02-957d85c7-e0d9-4c7b-b256-c48e032de2fe.pdf`，329 字节。保存回执及三个不同 DSH 会话的原路径读回均为 SHA-256 `0d509281e91d6d7cbfbcb4d16f5a205578e65765a11c59187b07b585d555b00d`。 |

停止操作 `9ab2196d-a86c-4ce6-8720-988a3c09f462` 与释放操作 `6572d7dc-3702-48ac-8421-00518e7da721` 均返回 202。每次旧未兑换票据返回 404，旧会话返回 401，活动 WebSocket 关闭。节点观察器分别核对旧 Pod 的 CRI 停止与同一 CSI 卷句柄的成功解绑。Server 读到回执后确认 `released` 且无应用地址，浏览器在只读复核回执和原卷无写入 Pod 后才重开。对照成员两次关闭及重开前后保持同一绑定、HTTP 200 和原 WebSocket。

17:11–17:15 补跑 `--stop-reopen` 和 `--release-reopen`，各 12 项通过。两条路径从门户按钮确认关停并核对界面状态。新 DSH 会话在原卷上按文件名和保存路径分别查找成功，读回摘要一致。平台数据库保存关停成功、写入权确认及重开操作。只读观察者可以读绑定与回执，修改回执、读 Secret、执行 Pod 命令均被拒。

按下文[双集群正常路径](#ben-a02-双集群-https-正常路径复测)复跑。部署与取证归档位于 `$RUN_ROOT/a02-c80e403/evidence/final/`，包含命令、NGINX 配置、数据库读回、CRI/CSI 回执与 `SHA256SUMS`。浏览器记录为 `normal-20261211-170825.json`、`normal-stop-reopen-20261211-171157.json` 与 `normal-release-reopen-20261211-171340.json`。生产 CSI 与跨节点恢复、跨副本撤权时限，以及生产容量和故障场景另行验收。

### 子场景判定与证据沿用

2026-12-14 对照[需求断言](../../10-requirements/BENTO-REQUIREMENTS.md#mvp-验收)复核上列归档。清单 SHA-256 为 `57de01ec91a37290fcb52108cffdac71c3e1c3104d3c8b07339e44256c4df5bb`，清单校验通过。正常路径 18 项、门户停止和释放各 12 项均通过。三轮包含重复断言，主表按以下四个子场景分别计一次。

| 子场景                     | 核准 MVP 判定 | 判定依据                                                                           |
| -------------------------- | ------------- | ---------------------------------------------------------------------------------- |
| BEN-04-01 停止后重开       | 通过          | 门户确认中断提示，停止后旧入口失效，CRI/CSI 回执和零写入端确认后重开原 Workspace。 |
| BEN-04-04 释放计算资源     | 通过          | 释放后原 Pod 不存在，原卷保留，新 Pod 读回原文件。                                 |
| BEN-05-01 原路径复用       | 通过          | 三个 DSH 会话使用相同 Workspace、PVC/PV 和文件路径，内容摘要一致。                 |
| BEN-05-05 浏览器导入并复用 | 通过          | 浏览器导入回执与界面路径一致，重开后按文件名和路径均可定位并读回原内容。           |

本次复核沿用 `c80e403` 的核准 MVP 实测。对比 `1fd4332`，生命周期验收脚本和 PDF 导入运行代码未变。后续 Longhorn 停止证据、其他 Provider 的关停能力检查及已销毁 Workspace 的重新分配不改变本轮 HostPath 原卷正常重开的判据。Gateway 跨副本连接复核的变化另见[增量复验](BEN-02-05-BINDING-VERIFICATION.md#审查修复后的增量复验)。本次未在新版本重跑完整 A02，不扩展到生产 CSI、跨节点恢复或 BEN-05-06 的其余边界。

## BEN-A02 原生 PDF 上传取证

2026-12-09，Chromium 在固定 DSH `0.2.2-rc.5`、全新 DSH Home 和空挂载上选择 `/workspace`，用原生附件控件上传 594 字节的 `bento-a02.pdf`。浏览器出现同名附件。源文件和 `$DSH_HOME/attachments/v1/files/db/<sha256>/bento-a02.pdf` 的 SHA-256 均为 `dbce3f05e37d19f19a4e516b1e09ece19cbb52b11ac33eab5630ee047e14871e`，`/workspace` 仍为空。原生附件路径的 Workspace 导入受阻。原有 Provider 重挂证据仍适用于各自用例。 [浏览器探测与读回脚本](../../../scripts/acceptance/ben-a02-pdf.mjs) · [固定版原生文件上传实现](https://github.com/deepseek-ai/deepseek-harness/blob/9c2670d3bce5275e0d1610272958121af87787bb/packages/client/file-upload/src/index.ts)

读回脚本已用本地替身验证同一 Workspace 与 PVC、新实例、原相对路径及 SHA-256 的判定。实际通过还需先取得 Workspace 保存回执，并分别执行停止和释放后重开，独立核对旧写入端与新 DSH 会话。

固定版兼容性实测中，`dsh-workspace-upload` 0.1.0（`941b300`）写入 `/workspace/bento-a02.pdf`，重复上传返回跳过。 `dsh-doc-attach` 0.1.2（`6129aa7`）写入 `/workspace/.dsh-drops/bento-a02.pdf`，重复上传使用带编号的新文件名。两者均需补足实际文件系统目录边界和并发重名保护。扩展沿用 DSH 的认证 Fetch 路由和界面插槽。 [工作区上传插件](https://github.com/LI-Huaa/dsh-workspace-upload/tree/941b30062ca529571d1106ae9b8808afe0a6fd8b) · [文档附件插件](https://github.com/kkc97328-ship-it/dsh-doc-attach/tree/6129aa788558946fe9f497d23780bad3be09f86d)

2026-12-09，含扩展的隔离沙盒在 Chromium 用「导入 PDF」将同一 594 字节文件保存至 `/workspace/bento-a02.pdf`。HTTP 201，界面显示完整保存路径，落盘 SHA-256 与上述源文件一致。不同内容的同名 PDF 返回 409，原件摘要不变。未认证请求返回 401。本地回归验证只写根目录、拒绝符号链接及并发同名覆盖，单文件上限 256 KiB。停止和释放后原路径读回仍待目标环境验证。 [浏览器验收脚本](../../../scripts/acceptance/ben-a02-pdf.mjs) · [沙盒上传扩展](../../../deploy/images/dsh/pdf-import/host.mjs)

## BEN-A02 从门户重开并在新 DSH 会话读回

2026-12-09，使用 Chromium、固定 DSH `0.2.2-rc.5`、实际 Bento Server HTTP 和 WebSocket 路径、PostgreSQL 17、签名测试 OIDC 和本地容器 Provider 替身。主干 `89d0d25` 分别验证 stop 和 release 受理、未兑换票据返回 404、旧会话返回 401、活动 WebSocket 关闭，关停操作进入 `succeeded`。该基线的重开 POST 返回 409。

在已包含 HTTP 重开的主干 `8338168` 上，11 项 Chromium 检查通过，同一次验收跑通 stop→open 和 release→open。上传控件显示 `/workspace/bento-a02-<uuid>.pdf`，594 字节，初次及两次新 DSH 会话的二进制读回 SHA-256 均为 `dbce3f05e37d19f19a4e516b1e09ece19cbb52b11ac33eab5630ee047e14871e`。两次均通过新入口建立 WebSocket，旧会话和票据仍被拒绝。独立观察确认同一 Workspace、同一本地挂载和三个不同容器。Kubernetes PVC/PV、CSI 写入权回收、DSH 持久数据挂载与目标双集群网络仍待完整联调。

复测用 `node scripts/acceptance/ben-a01.mjs --lifecycle <config.json> <new-evidence.json>`。目标环境需提供专用已准入账号和只读绑定观察命令，从活跃实例及实际挂载对象取得 Workspace ID、PVC UID、PV UID 和实例 ID。 [验收脚本](../../../scripts/acceptance/ben-a02-lifecycle.mjs) · [配置示例](../../../scripts/acceptance/ben-a01.example.json)

## BEN-A02 隔离 Kubernetes 与浏览器联合取证

2026-12-09，基于 `ef319c6`，在两套独立 K3s v1.34.1、Agent Sandbox v1.0.10、CSI HostPath v1.17.1、PostgreSQL 17、签名测试 OIDC 和 Chromium 上完成一次 13 项联合验收。实际 Bento Server 使用 Kubernetes Provider，原生 DSH `0.2.2-rc.5` 在沙盒 Pod 中运行。Server 经平台节点的受限 TCP 转发访问沙盒 Pod，浏览器使用本地 HTTPS；平台集群内的 Server 部署、目标入口网络和目标 CSI 未纳入。隔离沙盒节点以 overlayfs 运行 DSH 镜像，避免 native 快照的临时空间开销。

Chromium 上传 594 字节的 PDF，界面显示保存路径。stop→open 与 release→open 后，新 DSH 会话在原路径各读回 SHA-256 `dbce3f05e37d19f19a4e516b1e09ece19cbb52b11ac33eab5630ee047e14871e`。Workspace ID 保持一致，PVC UID 为 `a7771fa6-6b02-4d5d-933c-f95b99ceb5a0`，PV UID 为 `44b2a5f4-f583-4720-b619-5bf96095baae`，三次 Pod UID 各异。两次关闭均断开活动 WebSocket、拒绝未兑换票据和旧会话。节点观察器按旧 Pod UID 和 CSI 卷句柄发布两份独立回执，浏览器验收通过只读身份复核后才触发重开；错误 Pod UID 的回执查询被拒绝。

联合验收沿用浏览器命令的 `--lifecycle`。将两个观察命令配置为 `["node", "<observer.mjs>", "<kubernetes.json>", "binding"]` 和 `["node", "<observer.mjs>", "<kubernetes.json>", "fence"]`，分别填入 `lifecycle.bindingCommand`、`lifecycle.fenceCommand`。观察身份需要读取 PVC/PV、列出专用沙盒命名空间的 Pod、列出可信回执命名空间的 ConfigMap。节点侧观察器独立发布回执。后续脚本复测会在每次绑定结果中额外记录经 Pod 定义核对的 `dshStorage.mountPath` 和 `dshStorage.homePath`。 [Kubernetes 观察脚本](../../../scripts/acceptance/ben-a02-kubernetes.mjs) · [配置示例](../../../scripts/acceptance/ben-a02-kubernetes.example.json)

## BEN-A02 双集群 HTTPS 正常路径复测

2026-12-10，Server 基线 `b84d3dc` 在两套隔离 K3s `v1.34.1+k3s1` 上通过 18 项检查。平台使用 Traefik 3.3.6、Keycloak 26.8.2 与 PostgreSQL 17，沙盒使用 Agent Sandbox v1.0.10、CSI HostPath v1.17.1 与 DSH `0.2.2-rc.5`。Chromium 经实际 HTTPS 入口登录并导入 327 字节 PDF。上传回执与三次 DSH 原路径读回的 SHA-256 均为 `601c3f264e8f0aadddc14157a704bbeaaa5fd4db55467ea9cd0a07e14eb622c6`。

两次关停均关闭旧应用 WebSocket，拒绝旧票据和旧会话。重开前分别复核原 Pod 的 CRI 停止与 CSI 卸载回执。三次 Pod UID 不同，PVC/PV UID 保持 `24869a09-d78a-44fe-a193-3c4c0a73754c` 和 `1b7ed39c-5a22-4c62-8a88-ab54472b33eb`。两次关闭后和重开后，Bob 的原绑定保持，浏览器访问为 200，原 WebSocket 保持连接。PostgreSQL 读回与浏览器和沙盒取证一致。观察身份可读取绑定与回执，尝试修改回执、读取 Secret 和执行 Pod 命令均被拒绝。此处结果覆盖上述隔离配置，核准目标的 HTTPS、OIDC、网络和 CSI 仍待验。 [PR #44](https://github.com/thundax-lyp/bento/pull/44)

从 #40 的部署方式启动平台集群的 Bento Server、HTTPS Ingress、OIDC 和 PostgreSQL。门户与环境通配域共用 HTTPS 站点。Server 容器的运行身份需要能够通过指定 `kubectl` 和 Provider kubeconfig 访问沙盒 API。隔离部署使用 K3s 自带的 `kubectl` 时，为非 root 进程提供可写的初始化目录。沙盒集群使用带 PDF 导入扩展的 DSH 镜像、Agent Sandbox、RWOP CSI 和该运行时与 CSI 对应的可信观察器。Server 的 `BENTO_FENCE_EVIDENCE_NAMESPACE` 指向回执命名空间。隔离 HostPath 的[节点观察器](../../../apps/bento-server/cmd/hostpath-fence/main.go)从标准输入接收原关停操作绑定，在原节点检查 CRI 和 CSI 后发布回执。模型替身可提供固定 Messages 流式响应。PDF 导入与 DSH 文件 RPC 不调用模型。

1. 在沙盒集群以显式 kubeconfig 和 context 部署 `kubectl apply -k deploy/kubernetes/acceptance` 和 `kubectl apply -f deploy/kubernetes/acceptance/fence-reader.yaml`。使用清单定义的测试与回执命名空间。为清单定义的观察身份签发短期只读 kubeconfig，用它配置 [Kubernetes 观察命令](../../../scripts/acceptance/ben-a02-kubernetes.example.json)。浏览器观察身份只读取绑定和回执，回执写入使用节点观察器的独立身份。
2. 将 [浏览器配置](../../../scripts/acceptance/ben-a02-normal-path.example.json) 复制到仓库外，填写证书受信的 HTTPS 入口、两位专用已准入成员和不超过 64 KiB 的测试 PDF。账号密码从环境变量读取。`isolated: true` 标记隔离环境。核准目标使用 `isolated: false`。
3. 在仓库根运行 `node scripts/acceptance/ben-a01.mjs --normal-path <browser.json> <new-evidence.json>`。同一 PDF 经浏览器控件导入后，依次执行 stop→open 和 release→open。每次关闭核对旧连接、旧票据、原 Pod 的 CRI 与 CSI 回执。每次重开核对原 PVC/PV、新 Pod、持久 DSH Home 及新 DSH 会话读回的原路径和 SHA-256。邻居在每次关闭后与重开后保有同一绑定、浏览器访问和原 WebSocket。

复测会在测试 Workspace 留下 PDF 和 DSH 会话。证据文件使用新路径保存，凭据和证书私钥留在部署侧。隔离运行结束后，按部署记录清理本次创建的测试资源。

## BEN-A02 隔离预跑与复跑

2026-12-11 在受控主机的隔离双 K3s 上，接入实际 HTTPS、签名 OIDC、Bento Server、Kubernetes Provider、HostPath CSI 与固定原生 DSH `0.2.2-rc.5`。部署基线为 `6433f8394451e25f42cf9bb4f0807fdaf1a06fd7`，现场脚本 checkout 为 `046b1f3400a7c5153e39623cccc78a9bd03711dd`，两处 A02 脚本及部署文件一致。复跑入口的修改基于 `ce92e202059184e13d4e39fd8d4393ae65b88425`。部署基线至此的差异中，Server 仅增加或修改测试，部署清单、DSH 扩展与 A02 正常路径仍沿用已验证实现。

| 北京时间           | 执行与证据                                                                                                                        | 结果                                                                                                                                                                                                                                                                                                          |
| ------------------ | --------------------------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| 11:33:21           | `node scripts/acceptance/ben-a01.mjs --normal-path <browser.json> <new-evidence.json>`，`lifecycle-20261211-113321.json`          | 首条 `portal opens native DSH` 通过，随后冷启动 PDF 导入步骤超时。                                                                                                                                                                                                                                            |
| 11:36:44           | 同一正常路径的仓库外诊断版，`lifecycle-20261211-113644.json`                                                                      | 等待导入控件启用后取得 HTTP 201，18 项通过。两次重开均复核原 Pod 停止和 CSI 解除旧写入权，使用不同新 Pod，并保留 Workspace、PVC/PV 和持久 DSH Home。初次及两次重开在原路径读回同一 329 字节 PDF，SHA-256 为 `0d509281e91d6d7cbfbcb4d16f5a205578e65765a11c59187b07b585d555b00d`。邻居访问和原 WebSocket 保持。 |
| 11:40:38、11:42:27 | 用仓库外配额诊断版复用现场 DSH 会话和只读卷盘点，`quota-20261211-114038.assertions.json`、`quota-20261211-114227.assertions.json` | 256 KiB 返回 201，超 1 字节返回 413。重名不同内容返回 409，改名返回 201。超 Workspace 额度返回 507。诊断版终态直接累加混有目录的清单，计量断言失败。独立盘点复核 7 个文件及其摘要，共 1048575 字节，剩 1 字节，无暂存。                                                                                       |
| 11:46:20           | 原 HTTPS 入口复测，`quota-20261211-114620.json`                                                                                   | 关闭该隔离入口的请求体缓冲后，首笔停在请求体中间，限额接口显示 `inFlight: true`，第二笔返回 409 `import_in_progress`。放行同摘要首笔得到 200，随后在途归零且清单和摘要不变。                                                                                                                                  |

远端原始证据目录为 `$RUN_ROOT/a01a02-6433f83/a02-run/`，由现场部署所有者管理。归档副本按原 `SHA256SUMS` 逐项校验。关键文件摘要如下。

| 文件                                    | SHA-256                                                            |
| --------------------------------------- | ------------------------------------------------------------------ |
| `lifecycle-20261211-113321.json`        | `b26f71c74b0fdbaa452a998a2d9ee587351eb091056b1af9ded8c9e465403421` |
| `lifecycle-20261211-113644.json`        | `97d8d8f6906dc7cdbf72cfc30baa3ace72f08f6790def940731838b5f429c8a9` |
| `quota-20261211-114227.assertions.json` | `1d25c52df15e64913442a73744f9ab49228a7c06c520670b097e630cfc3f3565` |
| `quota-final-inventory.json`            | `e2d051deff82840049daaf10f7655b836fb54035cbfefcac0f46941cc63165cc` |
| `quota-20261211-114620.json`            | `55e8914bad740fccc495f42c890877ba78e54686cc883fcdcc8550f3617f10f5` |

复跑生命周期使用上节的 `--normal-path` 命令与配置，准备独立测试成员、真实调度和只读绑定及回执观察器。配额使用另一空白 Workspace，在观察侧提供同一卷的只读挂载，并使用本次 DSH 启动授权，从要验证的 HTTPS 入口运行 [配额脚本](../../../scripts/acceptance/ben-a02-limits.mjs)。操作及证书参数见[额度复跑](BEN-05-06-PDF-IMPORT-LIMITS-VERIFICATION.md#复跑)。运行前确认该测试入口会向上游逐段转发上传请求体，否则暂停请求体的用例无法验证服务端单在途限制。脚本区分目录清单与文件字节，使用终态盘点中的文件大小和摘要核对已保存源文件，目录变化仍单独断言。

本轮在独立的本地 HTTPS 夹具复验脚本变更。Chromium 155 使用仓库里的 PDF 扩展，将首次限额响应延后 650 ms。隐藏输入已挂载、导入按钮仍禁用时，直接选取文件未写入卷。重载后使用修订版等待控件启用，获得 HTTP 201 并核对落盘字节。配额复跑在登录时向空白卷添加两层空目录，确认目录保持、6 个文件合计 1048575 字节、剩余 1 字节、无暂存，同时复验 HTTPS 413、两种 409、507 及在途归零。此处使用真实扩展、独立卷和测试登录夹具。双集群关停及 CSI 结论来自上表的现场预跑。

核准目标的网络、权限、运行时、CSI 观察器、入口流式转发和配额配置仍待确认及实测。

## BEN-A02 停止与释放受理证据

2026-12-09，BEN-04-01、BEN-04-04 已验证受理子路径。隔离 PostgreSQL 17 上以 `BENTO_WORKSPACE_TEST_DATABASE_URL` 运行 `go -C apps/bento-server test -race -count=3 ./...`，覆盖存量记录升级、同键重投、跨成员拒绝、迟到就绪和原卷绑定保留。[受理测试](../../../apps/bento-server/internal/workspace/closing_test.go)

实际 Bento 进程连接隔离 Keycloak 和 PostgreSQL，以 Kubernetes 命令和 DSH HTTP 替身验证 `closing` 后旧会话及未兑换票据失效，同进程的活动流被关闭。操作保持 `accepted`，仍需目标环境提供实际计算回收、旧写入权回收及重开读回证据。

## BEN-A02 停止与释放确认

2026-12-09，在隔离 Bento Server、Keycloak 26.8.2、PostgreSQL 17、K3s v1.34.1、Agent Sandbox v1.0.10 和 CSI HostPath v1.17.1 上，从 HTTP 分别受理 stop 和 release。没有回执时，两笔操作均停在 `pending_confirmation`。节点观察器使用独立写入身份，按原 Pod UID 核对 CRI 状态，并按原 CSI 卷 ID 与 Pod 路径核对成功卸载后发布 ConfigMap。Server 通过 `BENTO_FENCE_EVIDENCE_NAMESPACE` 使用只读身份读取，数据库才同时显示 `succeeded` 和 `released`。重投复用原操作，原 PVC/PV 保留，环境入口未重新开放。

隔离 PostgreSQL 上的竞态测试覆盖旧记录迁移、未知结果、超时后迟到的成功、错绑和并发重试。目标环境仍需配置并验证适用的运行时和 CSI 观察器、HTTP 重开与浏览器 PDF 读回。 [操作推进测试](../../../apps/bento-server/internal/workspace/close_worker_test.go) · [观察器配置](../../../.env.example)

## BEN-A02 HTTP 重开与原卷复用

2026-12-09，在实际 Bento Server、Keycloak 26.8.2、PostgreSQL 17、隔离 K3s v1.34.1、Agent Sandbox v1.0.10 和 CSI HostPath v1.17.1 上，两个成员分别通过 HTTP 停止和释放，凭可信 ConfigMap 回执确认释放后重投默认 Workspace 打开。两条路径均复用原操作 ID、Workspace ID、PVC/PV UID 与测试文件内容，并观测到新的 Pod UID 和绑定版本。迟到的首次打开重投返回原操作，未触发重开。原票据在签发后约 34 秒和 22 秒被拒绝，仍处于一分钟有效期内。

隔离 PostgreSQL 上的竞态测试覆盖并发重投、迟到的首次打开重投、跨操作幂等键冲突、未知或超时响应、错卷和绑定变化后的迟到结果。隔离联调的测试文件经 Pod 命令写入与读回。目标网络上的原生 DSH 浏览器 PDF 导入及停止、释放后原路径读回仍待验收。 [重开测试](../../../apps/bento-server/internal/workspace/reopen_test.go) · [入口绑定测试](../../../apps/bento-server/internal/gateway/gateway_test.go)

## 历史验收记录

历史 Provider 路径从仓库根运行 `node scripts/acceptance/ben-a02-provider.mjs /path/to/isolated-config.json`。配置字段见[脚本](../../../scripts/acceptance/ben-a02-provider.mjs)。

2026-12-09，基于 `2c07f8f` 在两套隔离 K3s v1.34.1 集群运行 [Provider 验收](../../../scripts/acceptance/ben-a02-provider.mjs)。平台 Pod 以 900 秒有效的 Provider 身份通过受信 TLS 查询沙盒 API，并访问 Pod 私网端口；缺少证据时停止仍待确认。独立沙盒节点以短期观察身份发布匹配的 CRI/CSI 证据后，Provider 完成释放并重开。原 PVC/PV 身份不变，Pod UID 和绑定版本更新，测试文件原路径的 SHA-256 一致。该证据不包含 HTTP 停止与重开装配、原生 DSH PDF 浏览器联动或目标环境验收。

- **BEN-A02 导入和继续使用**。真实 PDF 导入。分别经停止和释放后重开，证明旧写入权回收、原 PVC 与 DSH 数据重挂、原路径文件一致。隔离双集群与受控主机预跑均经实际 HTTPS、OIDC、Provider 和 CSI 观察器验证 stop→open、release→open、旧写入权回收、原卷与摘要一致及邻居持续访问。核准目标的网络、权限和 CSI 观察器仍待验。
