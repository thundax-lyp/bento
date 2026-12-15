# Bento Server 接口

本文维护 Bento 门户、服务和 Provider 之间的 MVP 接口契约。当前 HTTP 入口由 [Bento Server](../../apps/bento-server/internal/server/server.go) 装配。组件与数据归属见 [Bento Server 设计](../30-designs/BENTO-SERVER-DESIGN.md)，实现状态、适用的验收环境和证据见 [当前 Readiness](../40-readiness/CURRENT-READINESS.md)。

## 公共约定

门户请求使用当前 Bento 登录会话，环境域名使用由该登录会话派生的环境会话。使用 Cookie 的变更请求校验来源并防护 CSRF。入口凭据只供 Bento 兑换，兑换时复核成员授权、环境就绪和原绑定，成功后跳转到不含凭据的地址。

生命周期操作的 `202` 表示受理。调用方按相应接口约定查询操作状态和最终结果；结果未知时保留原操作，后续重投使用原幂等键及同一请求语义。

## 门户与环境入口

| 请求                                           | 授权与应答                                                                                       |
| ---------------------------------------------- | ------------------------------------------------------------------------------------------------ |
| `GET /login`                                   | 生成与本次登录绑定的 state、nonce 和 PKCE，重定向至 OIDC。                                       |
| `GET /auth/callback`                           | 校验回调、令牌和准入，设置 Bento 会话后重定向至门户。失败时显示登录或准入结果。                  |
| `POST /logout`                                 | 撤销当前会话及关联的环境会话、未兑换凭据，清理门户 Cookie 后重定向至登录入口。                   |
| `POST /api/v1/workspaces/{workspaceId}/access` | 校验门户会话、归属及环境就绪，返回 `200` 与短时、一次性的环境入口地址。                          |
| `GET /_bento/entry?ticket=…`（环境域名）       | 消费与用户及当前环境绑定的凭据，重新校验授权与绑定，建立该主机的环境会话并重定向到原生 DSH Web。 |
| 环境域名上的应用请求                           | 校验环境与用户授权，按服务端绑定连接原生 DSH Web。转发应用 HTTP 响应、SSE 和 WebSocket。         |

登录尝试在 PostgreSQL 中保存 5 分钟，由同一发行方、OIDC 客户端与回调地址的 Bento 副本共享。回调先核对当前浏览器的登录 Cookie，再原子消费未过期的 state，随后才交换授权码。回调以 `400` 拒绝无效、过期或已消费的 state，以 `401` 提示授权码失效，以 `403` 提示成员准入要求，以 `503` 提示身份服务或登录状态存储暂不可用。失败应答不写入会话 Cookie 或重定向到门户。从 `/login` 可发起新尝试。

环境入口还按沙盒固定版本支持的启动认证流程建立 DSH Web 会话。Gateway 使用受信绑定中的 DSH 启动凭据发起认证，将对应的 DSH 会话 Cookie 返回到环境域名，避免把启动凭据转给浏览器或写入日志。仅在 DSH 启动认证成功后引导用户进入根路径。DSH HTTP 和长连接继续由 Gateway 按环境会话授权。实际 Cookie 和浏览器行为以固定版本的反向代理验证为准。

Gateway 按环境会话中的成员合并计量 SSE 和 WebSocket。已声明 SSE 或协议升级的请求在连接上游前检查额度。由上游响应识别出的 SSE 在转发流之前检查。额度用尽返回 `429` 与 `{"error":"member_connection_limit"}`，额度服务不可用时返回 `503` 与 `{"error":"connection_quota_unavailable"}`。普通应用 HTTP 请求按原有授权转发。

环境域名仅接受本站路径形式的应用请求。`/_bento` 和其子路径由 Gateway 保留，仅 `GET /_bento/entry` 用于兑换。未知服务主机、无效请求目标及其他保留路由返回 `404`。应用请求在代理前按环境授权校验，错环境会话返回 `401`，错环境或已消费的票据返回 `404`。已通过授权与绑定检查、因无法完成上游请求而尚未发送应用响应时，Gateway 返回带 `Cache-Control: no-store` 的 `502`，保留原 Workspace 与绑定。兑换时票据已经消费，上游恢复后使用门户 `access` 接口为同一 Workspace 重新取票。

### Gateway 请求关联与转发审计

签票、入口兑换、应用请求及未知主机拒绝均由服务端逐请求生成 `X-Bento-Request-ID`。响应和发往 DSH 的请求使用同一个值。客户端提供的同名头不参与关联。入口代理可记录响应头 `$sent_http_x_bento_request_id` 和最终 HTTP 状态。上游按收到的同名请求头关联。不同 HTTP 请求各自有独立 ID。

Server 在标准错误输出 JSON 行，以 `request_id` 关联以下事件。审计字段不包含原始主机、路径、查询参数、凭据或错误正文。

- `gateway.decision` 记录入口类型、允许或拒绝及固定原因码。签票成功不需要访问 DSH。拒绝包括绑定暂不可用等未进入转发的情况。
- `gateway.forward` 在调用传输层前记录逻辑目标 `scheme://host[:port]` 的 SHA-256。次数按 RoundTrip 调用计算，不能据此推断实际送达、底层重试或网络包数量。
- `gateway.upstream` 记录传输错误或上游响应状态。入口兑换和代理可能转换响应，浏览器最终状态以入口记录为准。

汇集同一时间段内所有副本的原始日志行，执行 `node scripts/acceptance/gateway-audit.mjs < server.log > report.json`。缺失可识别的请求、事件矛盾或解析异常时检查退出码和报告。日志窗口截断或整条请求缺失不能推断零转发。`recoverySignals` 仅关联同目标失败后再次收到 101 或 2xx 的请求，需另核对时钟、绑定、卷及文件摘要。验证隔离还需对照入口和上游的独立记录。

## Workspace 与操作 API

| 请求                                            | 入参              | 成功应答                                                          |
| ----------------------------------------------- | ----------------- | ----------------------------------------------------------------- |
| `GET /api/v1/workspaces/default`                | 当前会话          | `200` 返回默认 Workspace 摘要及环境状态。尚未分配时标记未初始化。 |
| `POST /api/v1/workspaces/default/open`          | `Idempotency-Key` | `202` 返回打开操作。                                              |
| `POST /api/v1/workspaces/{workspaceId}/stop`    | `Idempotency-Key` | `202` 返回停止操作。                                              |
| `POST /api/v1/workspaces/{workspaceId}/release` | `Idempotency-Key` | `202` 返回释放计算资源的操作，保留原 Workspace。                  |
| `GET /api/v1/operations/{operationId}`          | 操作 ID           | `200` 返回授权范围内的操作状态、结果或可公开的失败原因。          |

- Workspace 摘要包含 `workspaceId`（尚未初始化时可为空）、`workspaceState`、`environmentState` 和就绪且已授权时的 `appUrl`。首次分配待确认或准备失败时，摘要还返回 `openOperationId`，用于刷新页面后继续查询已持久化的打开操作。该地址标识环境，不携带访问凭据。用户实际打开时由门户发起 `access` 取得一次性入口。内部实例引用、存储地址和启动凭据只保存在服务端。
- Kubernetes 暂停新分配时，未初始化摘要返回 `workspaceState: uninitialized` 和 `environmentState: allocation_paused`。需要登记新 Workspace 的打开请求返回 `503` 和 JSON `{"code":"workspace_allocation_paused"}`，无 `Location`，可在恢复分配后用原键重试。已登记 Workspace 的原操作查询、重投、重开、授权访问和取回继续按原契约执行。
- Workspace 关停期间及确认后，摘要在有对应记录时返回 `closeKind`（`stop` 或 `release`）。两种操作共用 `closing` 和 `released` 环境状态。`closing` 期间摘要返回原关停的 `closeOperationId`，门户可在回执丢失或刷新后查询同一操作。`released` 表示计算已关停且旧写入权已回收，原 Workspace 数据继续保留。Kubernetes 保留原 PVC/PV。门户按 `closeKind` 分别显示停止和释放。 已绑定的 Workspace 在 DSH 不可达时仍可从门户发起停止或释放。绑定待核对时继续保护原绑定。
- 操作返回包含 `operationId`、`kind`、`status` 和适用的结果。`202` 响应带 `Location` 指向状态查询入口，表示记录已持久化。状态可为 `accepted`、`in_progress`、`pending_confirmation`、`preparation_failed`（仅首次打开）、`succeeded` 或 `failed`。打开操作返回 `succeeded` 后，门户重新读取默认 Workspace 摘要，并用返回的 `workspaceId` 发起 `access`。
- 首次分配中，服务端读回属于原分配的 PVC/PV、Sandbox 与 Pod 挂载配置，且尚在确认运行时就绪时，Workspace 摘要和打开操作返回可选的 `preparationPhase: checking_runtime`。打开操作仍为 `pending_confirmation`。只有服务端确认实际挂载与 DSH 就绪并复核持久绑定后，用户才可取得环境入口。
- 幂等键按调用者和操作目标归属。同一请求重投返回原操作。同一成员的多个首次打开请求（包括不同幂等键）复用当前 Workspace 和打开操作。浏览器未收到回执时，可使用原键重投，也可从 Workspace 摘要取得操作 ID 后查询。键复用但操作语义不同，或出现冲突操作时返回 `409`。后端创建响应未知时继续查询原操作。Kubernetes Provider 读回同一分配键对应的 PVC 和 Sandbox，只有确认对象不存在且原绑定允许创建时才提交原身份。读取失败、对象归属不明或原绑定不符时，打开操作保持 `pending_confirmation`，门户保留查询入口且暂不授予环境访问。
- 本地 Provider 摘要返回 `closeCapabilities`，其中 `stop` 和 `release` 分别声明可受理的操作。不支持的请求在验证成员归属后返回 `409` 和 JSON `{"code":"provider_operation_unsupported"}`，无 `Location`，不登记操作。正常幂等回执可继续读取。
- 已建立的本地 Provider 绑定暂时不可达时，摘要返回 `environmentState: backend_unavailable`，省略 `appUrl`。通过身份复核的访问收到 `502`。重试需通过原归属与绑定复核，随后门户发放新的入口票据。
- Provider 观测与原分配的归属或持久绑定矛盾时，摘要返回 `environmentState: binding_pending_confirmation` 和原 `openOperationId`，省略 `appUrl`。原打开操作返回 `pending_confirmation` 和 `preparationPhase: checking_binding`。系统拒绝环境访问及新的停止、释放和销毁确认，保留原归属与绑定。重新观测到可信的原绑定且应用就绪时恢复访问。普通读取失败期间也不发布入口。
- 关停待确认时，新的重开请求返回 `409`。原卷已由重开操作预留且新绑定尚未发布时，新的关停或另一项重开也返回 `409`，同键重投仍可读取原操作。门户遇到打开冲突时回读当前 Workspace 摘要，关停期间继续显示原操作。重开待确认时，摘要返回 `environmentState: provisioning`、`preparationPhase: checking_reopen` 和当前重开的 `openOperationId`。门户显示 Workspace 未就绪，刷新后可继续查询该操作。Worker 依据持久化的原绑定确认关停或发布重开结果。
- 首次打开有明确准备故障证据时，操作状态和 Workspace 摘要的环境状态均为 `preparation_failed`，附带 `failureStage`。允许公开的阶段为 `backend_rejected`、`insufficient_capacity`、`volume_mount_failed` 和 `dsh_startup_failed`。门户分别提示解除后端拒绝、补足容量、恢复原卷挂载或恢复 DSH。此状态保留原操作 ID，环境入口保持关闭。故障解除后，同一成员从原入口再次提交 `open`，平台沿用同一分配键和资源归属校验。只有观测到原卷绑定、写入实例与 DSH 就绪后才发布入口。Kubernetes 事件正文和 API 错误详情仅供后端诊断。
- 使用 `401` 表示没有有效会话，`403` 表示当前角色无权执行某类操作。按 ID 查询他人资源与查询不存在资源采用相同响应。输入无效时返回 `400`，暂时无法受理时返回可重试的 `503`。 默认 Workspace 摘要、操作查询、打开及关停请求无法读取会话存储时返回 `503`，保留原会话及原幂等键用于重试。

## DSH Web 导入边界

文件通过受授权的环境域名发往沙盒内 DSH Web。导入成功返回已保存路径，拒绝结果区分文件超限、Workspace 导入配额不足、已有在途导入和路径重名。限制在导入前可见，Gateway 保护环境归属，导入组件负责文件和配额语义。沙盒扩展使用 `GET /api/bento/workspace-pdf/limits` 返回限制和在途状态，`POST /api/bento/workspace-pdf?name=…` 接受 PDF 原始字节。上传须提供与正文一致的 `Content-Length` 或完整文件的 `sha256` 查询参数。两者同时提供时均须匹配。缺少两者或完整性比对失败时，扩展返回 400 `incomplete_upload`，不发布文件。新建或确认覆盖返回 201，带摘要重试已保存的同名同内容文件返回 200。两种响应均包含保存路径、字节数和 SHA-256。413 表示单文件超限，507 区分配额不足或存储不足，409 区分已有在途或重名。

在 DSH Web 的 Workspace 编辑区可以按文件名或完整保存路径查找 PDF。`GET /api/bento/workspace-pdf/file?path=…` 通过当前环境会话查询同一挂载卷根目录，返回规范的 `path` 和 `bytes`。400 表示路径格式超出查找范围，404 表示没有可定位的常规文件，503 表示 Workspace 不可用。查找只返回元数据，文件正文由当前 DSH 会话从返回路径读取。

要下载已保存的 PDF，通过 DSH 的「添加工作区」选择 `/workspace`，在该工作区的会话中打开右侧「工作区文件」，并在对应文件的右键菜单选择「下载」。原生 DSH 使用当前会话的文件读取权限读取原始字节，并以原文件名发起浏览器下载。

原生 DSH Web 导入时同时发送原始 PDF 的 `sha256` 查询参数。沙盒在暂存前比对收到的完整内容，校验不符返回 400。之前已保存同名且内容相同的版本时，重试返回 200 和同一个路径、大小及 SHA-256。同名而内容不同，首次返回 409 `file_exists`，保留原文件。回执未知时，重新进入 DSH Web 并通过「核对 PDF 版本」重新选择原始 PDF。文件查找接口带 `sha256` 时，仅在名字或路径与内容校验值均匹配时返回 200 和版本元数据，内容不同返回 409 `version_mismatch`。核对结果描述查找时卷上存在的文件版本。

已有可核对版本的 PDF 且本次上传提供了摘要时，重名响应附带 `confirmation`，绑定文件名、原文件版本与新内容摘要。界面显示文件名并询问是否覆盖。取消后可改名重试。仅在明确确认后，界面在原请求上增加 `confirm` 参数并重传原始字节。目标已变更或消失时返回 409 `version_mismatch`，目标已是新内容时按同版本重试处理。覆盖按替换后的逻辑用量检查额度，在同卷暂存并同步完整文件，复核目标版本后以重命名发布，成功返回 201。

Workspace 文件系统空间耗尽时导入返回 507 `workspace_storage_full`，只读时返回 503 `workspace_read_only`，其他保存异常返回 503 `workspace_save_failed`。界面展示失败原因。写入者中断且界面未收到导入回执时，通过版本核对确认内容是否已发布，再决定是否重试。

BEN-12-02 首期的竞争范围是同一 Workspace 中由 PDF 扩展受理的导入、改名和删除。三者共享沙盒内互斥门禁。DSH 及其他进程直接写卷属于另一个写入范围。文件操作沿用环境会话授权，仅针对卷根目录、符合现有文件名和大小限制的常规 PDF。改名保留原字节，目标已有目录项时返回冲突。改名不改变逻辑用量，删除后下次导入按真实常规文件重新计量。

`GET /api/bento/workspace-pdf/mutation?path=…` 回读源文件，可用 `to` 同时回读目标。结果中的 `source` 和 `destination` 使用 `null` 表示路径空缺，`kind: other` 表示路径上已有其他条目。可操作的 PDF 带 `path`、`bytes`、`sha256`、文件身份 `identity` 和版本 `version`。同一路径 POST 提交源路径和所观察的 `version`，改名须带 `to`，删除省略 `to`。200 确认完成，409 区分在途、版本变化和重名。错误代码 `mutation_failed` 表示明确失败，`mutation_unconfirmed` 和无明确回执进入待确认。浏览器随即保留目标信息供显式回读，不自动重投。回读结论限定于查询时的卷状态。

PDF 扩展的单文件上限与 Workspace 导入配额由 `BENTO_PDF_MAX_BYTES`、`BENTO_PDF_WORKSPACE_QUOTA_BYTES` 指定，单位为字节，默认 `262144`、`1048576`。Bento 向新建或按生命周期重建的 Kubernetes 沙盒传入这两个值，既有 Pod 沿用启动参数。本地 E2B Embed 与 OpenShell 从各自的桥接进程环境取得这两个值。面向浏览器的限制以 `GET /api/bento/workspace-pdf/limits` 返回值为准，导入保持一次在途。 [本地 Provider 配置](../../deploy/local-providers/RUNBOOK.md#配置-bento)

## 运营操作

以下为 MVP 路径和语义草案。运营页面调用同一权限与状态契约。操作者身份来自有效会话。成员准入使用可信 OIDC 的 issuer 和 subject。

| 请求                                                                    | 权限与入参                                                                                   | 成功应答                                                                           |
| ----------------------------------------------------------------------- | -------------------------------------------------------------------------------------------- | ---------------------------------------------------------------------------------- |
| `POST /api/v1/ops/members`                                              | 成员管理权限。传入 issuer、subject 和准入原因。                                              | `200` 返回已生效的成员记录及状态。准入时不分配环境。                               |
| `POST /api/v1/ops/member-exits/{exitId}/restore`                        | 成员管理权限。传入原身份 issuer、subject 和重新批准原因。                                    | `200` 恢复原成员的登录资格。                                                       |
| `POST /api/v1/ops/members/{memberId}/exit`                              | 成员管理权限。传入退出原因，使用 `Idempotency-Key`。                                         | `202` 返回退出操作。响应前已提交撤权与清理记录，连接及写入权回收由操作状态反映。   |
| `GET /api/v1/ops/workspaces/{workspaceId}/disposition`                  | 可信运营会话。路径指定 Workspace ID。                                                        | `200` 返回归属、持久绑定摘要、处置状态、后端结论与原操作索引。                     |
| `POST /api/v1/ops/workspaces/{workspaceId}/retrievals`                  | 运营会话。传入组织工单、领取人核验引用、单个授权文件相对路径和原因，使用 `Idempotency-Key`。 | `202` 持久化受理，`Location` 指向取回操作。                                        |
| `POST /api/v1/workspaces/{workspaceId}/destruction-requests`            | 当前成员仅可对自己的 Workspace 提交原因，使用 `Idempotency-Key`。退出成员经组织工单提交。    | `201` 返回可查询的销毁申请。登记申请时不锁定或清理资源。                           |
| `POST /api/v1/ops/workspaces/{workspaceId}/destruction-confirmations`   | 销毁权限。核对申请或工单、归属、当前存储绑定、数据范围和备份规则。                           | `201` 返回短时确认 ID。服务端保存确认人、Workspace、实际绑定及有效期。             |
| `POST /api/v1/ops/workspaces/{workspaceId}/destroy`                     | 销毁权限。传入确认 ID、处置原因及 `Idempotency-Key`。                                        | `202` 返回销毁操作。响应前在同一事务内复核并消费确认、登记操作和锁定原 Workspace。 |
| `GET /api/v1/operations/{operationId}`                                  | 授权运营人员或有权查询自身结果的成员。                                                       | `200` 返回处置状态和允许公开的结果。退出成员通过工单查询，撤销的会话不能继续使用。 |
| `GET /api/v1/workspaces/{workspaceId}/destruction-requests/{requestId}` | 申请人或具备对应权限的运营人员。                                                             | `200` 返回申请及其关联处置状态，按权限裁剪内部信息。                               |

- `GET /api/v1/ops/confirmation-cases` 供运营处置页列出待处理提醒和历史结案，`GET /api/v1/workspaces/confirmation-cases` 供当事成员在门户查询本人记录。两者均接受可选的 `workspaceId` 精确筛选，待处理在前，组内按提醒时间倒序。有效运营会话才能读取运营列表，其他有效成员会话收到 `403`。无有效会话返回 `401`，会话或状态库查询失败返回 `503`。退出成员沿用组织工单查询。
- 两个列表都返回 `operationId`、`workspaceId`、`kind`、`startedAt`、`remindedAt` 及 `status`（`protected` 或 `closed`）。结案附 `closedAt`，仅运营人员可见结案证据类型 `evidence`、残留项 `residual` 和后续动作 `nextAction`。销毁提醒在在线删除和存储回收有持久证据后结案，容量恢复和备份仍按各自流程核对。

- 门户向运营会话显示 `/ops/disposition`，页面按指定 Workspace ID 读取处置摘要。接口对无有效会话返回 `401`，对普通成员返回 `403`，仅授权后查询目标，找不到时返回 `404`，状态存储不可用时返回 `503`。
- 摘要返回 `workspaceId`、`memberId`、`workspaceState` 和 `binding`。绑定摘要包含模板、已记录的卷、实例和版本。有完整持久绑定时标为 `recorded`，字段不足或已观测到绑定不一致时为 `pending_confirmation`。记录的绑定可用于追溯原资源，当前可达性需另行核实。
- 如有对应操作，摘要内的 `exit`、`destruction` 复用原操作查询的状态及结果。 `operations` 按事件时间排列，包含已登记退出、取回受理和销毁的 `operationId`、`kind`、`actorId`，通过现有 operations 接口回读详情。
- `lastObservedAt` 取绑定不匹配的持久观测时间、当前退出关联且绑定一致的关停写入权释放确认时间、在线删除确认时间及 CSI 回执完成时间的最大值，均缺失时为 `null`。历史关停记录缺少释放确认时间时保留空值。接口只读持久状态，读请求不会触发 Provider 观察或处置。响应仅投影所需字段，用户文件、文件路径、核验材料、工单内容和原始回执均无出参。

- 成员销毁申请的 JSON 入参为 `reason`，去掉首尾空白后须非空，原始原因最长 1024 字节。POST 的 `201` 响应带查询入口 `Location`，POST 和 GET 均返回 `requestId`、`workspaceId`、`reason`、`status`、`createdAt`。登记状态为 `submitted`。申请人从服务端会话取得并持久化。
- 同一申请人对同一 Workspace 重投相同键和原因，复用原申请及 `Location`。同键更改原因返回 `409`。他人目标与不存在的目标均返回 `404`。GET 同时核对路径内的 Workspace 和申请 ID，并根据申请人或运营权限授权。

- 销毁确认使用可信运营会话。请求中的 `requestId` 和 `memberId` 必须匹配目标 Workspace 的成员申请与当前归属。`scope` 取 `workspace_and_dsh`，覆盖 Workspace 文件和 DSH 会话历史、附件及配置。`backupPolicy` 取 `retain_separately`，表示备份按独立保留规则处置。服务端保存当前绑定并返回 `confirmationId` 和 `expiresAt`，有效期 5 分钟。缺可信绑定返回 `409`，申请与目标不匹配返回 `404`。确认仅登记授权，受理销毁时再核对绑定、确认有效期和生命周期条件。
- 对已显式恢复且原 Workspace 在线删除已确认的成员，`GET /api/v1/workspaces/default` 返回 `workspaceState: "uninitialized"` 和 `environmentState: "absent"`。如分配总闸关闭，环境状态为 `allocation_paused`。门户据此提供首次打开入口。GET 无分配副作用，首次 POST 才归档原默认绑定并创建新 Workspace。待确认时默认查询仍显示原 Workspace 的 `destruction_locked`。原绑定的访问拒绝及运营原操作查询继续有效。
- 退出结果包含撤权生效时间、连接关闭、写入权回收及保留截止时间。运营查询还返回处置阶段及 Workspace 的保留或锁定状态。销毁操作分别返回 `onlineDeletion`、`storageReclamation`、`capacityRecovery` 和 `backupState`。原卷在线数据处置有证据后，`onlineDeletion` 变为 `confirmed`，操作变为 `succeeded`，销毁及退出查询的 Workspace 状态变为 `destroyed`。CSI 回收凭匹配原操作及原卷的回执单独确认。独立存储观察者确认原卷分配实际释放后，同一操作及处置查询将 `capacityRecovery` 变为 `confirmed`，返回 `capacityRecoveryBasis` 和 `capacityRecoveredAt`。隔离 HostPath 口径为 `hostpath_allocation_released`。启用专用镜像物理计量时，须有原卷分配基线、CSI 删除回执及匹配的宿主块释放回执，确认后 `capacityRecoveredBytes` 返回宿主实际净释放字节数。未启用物理计量的历史 HostPath 回执不返回字节数。Ceph RBD 口径为 `rbd_logical_allocation_released`，额外返回 `capacityRecoveredBytes`，计量原 RBD 镜像的逻辑分配。无匹配证据时容量保持待确认。备份状态由独立清册和处置回执推进，原操作仍锁定该 Workspace。
- 授权或目标校验失败时不加销毁锁。确认过期、已消费、绑定改变或目标冲突时返回 `409`。启用 Kubernetes 销毁执行时，受理还会在提交锁前直接核对实际 PVC/PV 身份。无法证实原卷时返回 `409`，运营须重新核对目标与确认。受理之后工作器仍按原身份复核。已受理请求按幂等键回读原操作，仍须校验查询权限。
- 销毁提交 `confirmationId` 和 `reason`。成员退出已受理且授权与原绑定校验通过后，可在写入权仍待回收时受理销毁并立即加锁。受理、原操作查询和处置摘要在等待匹配原绑定的写入权回收时返回 `pendingChecks: ["write_release"]`。匹配的回收确认和在途取回清理均完成后才允许删除。受理响应含运营操作查询入口 `Location`，同一运营人员按原键和原请求重投返回同一操作。持久销毁操作的 Workspace 唯一关联即销毁锁。销毁与取回受理先对同一 Workspace 行加事务锁，再读取该关联，以同一个持久状态判定是否允许新取回。
- 准入请求的 JSON 包含 `issuer`、`subject` 和 `reason`，其中 `issuer` 必须匹配 Server 配置的 OIDC 发行方。成功响应包含 `memberId`、`issuer`、`subject` 和 `memberState: "active"`。相同身份重投复用原成员 ID 和首条准入记录，已撤销身份返回 `409`。
- 显式恢复绑定路径中的退出操作与请求中的 `issuer`、`subject`。发行方须匹配当前受信配置，既有身份绑定和 `memberId` 保持稳定。记录恢复时间、操作者与原因。相同操作者、退出操作和原因重投返回原资格结果。绑定不符、已被后续退出撤销或修改恢复原因时返回 `409`。成员须重新登录，旧会话和入口票据继续失效。
- 恢复后通过原默认 Workspace 打开入口申请存储访问。保留期内须有匹配原卷和原绑定的写入权回收记录，还须确认取回任务清理已结束。受理重开后结束该次退出的取回窗口并清空暂存。已有销毁锁且在线删除未确认时返回 `409`。在线删除确认后，首次打开登记新的 Workspace、操作和分配键，原记录继续供运营查询。
- 退出请求的 JSON 包含 `reason`。运营查询返回 `memberState`、`effectiveAt`、`disconnectRequestedAt`、`writeReleased`、`workspaceState` 和适用的 `retainUntil`。连接关闭时间记录本进程发出取消的时点。仅确认旧写入权回收且仍在 Workspace 保留期内时返回组织工单渠道，保留期届满停止取回。成员登录资格由显式恢复流程管理。
- 退出清理为 `pending_confirmation` 时，处置摘要的 `exit` 和原退出操作返回 `pendingChecks`。缺少完整绑定、观察到绑定错配或缺少匹配的关停记录时，返回 `workspace_binding`，提示核对原实例、卷和绑定版本。旧写入权仍未确认回收时返回 `write_release`。确认完成后省略该字段。
- 取回受理的 JSON 包含 `ticketId`、`claimantVerificationRef`、`relativePath` 和 `reason`。每项须非空、最长 1024 字节且不得含控制字符。路径以 Workspace 根目录为基准，使用单个规范的相对文件路径。工单和核验引用由运营人员在组织渠道核验后提交。
- 受理回执返回 `operationId`、`kind: "retrieval"`、`status: "accepted"`、`workspaceId` 和 `acceptedAt`。同一操作者对同一 Workspace 重投相同键和内容，通过当前资格复核后复用原回执。原绑定或授权内容冲突、写入权未回收、保留期已过或销毁已受理时返回 `409`。运营查询在同一操作 ID 下显示当前状态，可为 `accepted`、`running`、`cleanup_pending`、`extracted`、`failed` 或 `ineligible`，并在有相应结果时显示 `cleanup`、`finishedAt` 和 `staged`。
- 取回限于保留期内、写入权已回收且未进入销毁流程的原 Workspace。开始取回和实际交付前均复核条件。销毁受理后禁止新取回及尚未交付的文件交付，实际删除前确认在途取回任务和写入端已退出。启用执行器需配置独立受限 Runner 的 `BENTO_RETRIEVAL_KUBECONFIG`、`BENTO_RETRIEVAL_KUBE_CONTEXT` 及 `BENTO_RETRIEVAL_IMAGE`。临时 Job 只读访问原卷，单文件暂存上限 16 MiB。确认 Job 及其 Pod 已清理并复核资格后，文件才可进入私有 PostgreSQL 暂存。查询只显示状态。保留期结束或销毁受理后，执行器清空暂存，保留摘要和执行证据。组织核准渠道负责运营领取之后的实际交接。
- 清理确认且仍有暂存时，取回操作会提供 `claimUrl`。授权运营通过门户 HTTPS 对 `/api/v1/ops/retrievals/{operationId}/claims` 发送 POST，沿用运营会话、CSRF 检查和 `Idempotency-Key`。JSON 只传组织渠道重新核对的 `ticketId` 和 `claimantVerificationRef`。服务端匹配原取回记录，在 Workspace 行锁下复核保留截止期、销毁状态、原卷绑定及 Provider 保留证据。成功返回 `200` 和单个附件，响应禁止缓存。
- POST 的 `Location` 指向运营审计 GET `/api/v1/ops/retrievals/{operationId}/claims/{claimId}`。同一操作者对同一取回操作重投原键时返回 `409` 和原审计地址。只有明确发起的新键才可再次申请，且每次都重新核对资格。错配、不再具备资格或销毁已受理时返回 `409`。
- 审计记录请求时间、操作者、原取回操作、授权时间和传输结果。无法确认结果时为 `unconfirmed`，资格拒绝为 `eligibility_denied`，检测到写入中断为 `write_interrupted`。 `server_write_completed` 表示 Server 完成响应写入，外部交接在运营登记前为 `unconfirmed`。
- 授权运营在组织核准渠道核验原工单和结果后，可用 `PUT /api/v1/ops/retrievals/{operationId}/claims/{claimId}/handoff` 登记，沿用运营会话和 CSRF 检查。JSON 包含与原取回完全匹配的 `ticketId`、该工单下的 `evidenceRef` 和 `outcome`。前两项均须非空、最长 1024 字节且不得含控制字符。结果为 `delivered` 或 `rejected`。拒绝须附 `reason`，取 `identity_mismatch`、`retention_expired`、`destruction_accepted` 或 `other`，其他拒绝细节保存在组织工单内。拒绝可关联领取被拒的审计，保留期结束或销毁受理后仍可登记拒绝。
- 登记交付须有该单文件的授权领取记录和服务端传输完成记录，并在 Workspace 行锁下复核保留期、销毁状态、绑定及 Provider 保留证据。交接证据由运营核验并登记，组织渠道执行交付。每条领取审计只接受一个交接结果，首次登记和原记录人以原内容重投均返回 `204`，重投不更改记录时间。工单错配、试图覆盖结果或交付资格失效返回 `409`。
- 领取审计 GET 回读 `externalHandoff` 及适用的 `handoffActorId`、`handoffRecordedAt`、`handoffReason`。审计响应不含文件内容、文件路径、工单、身份核验引用和交接证据引用。
- 后续物理删除执行器持有同一 `default_workspace` 行锁时，按 `workspace_id` 查询 `workspace_retrieval_operation`。存在 `accepted`、`running`、`cleanup_pending`，或 `cleanup_status = 'pending_confirmation'`，或 `staging_bytes IS NOT NULL` 时，继续等待。对于启动过的任务，可回读 `job_uid`、`cleanup_status` 和 `finished_at`。暂存清空是 PostgreSQL 逻辑删除，数据库备份和底层存储清理按对应存储策略处置。
- 原销毁操作及其申请结论分别返回 `onlineDeletion` 和 `backupState`。受控介质内仍有经核实的有效版本时，`backupState: retained` 可带 `backupRetainUntil`（最后一个有效版本的期限）。任一版本到达下次核对期限时，结论恢复为 `pending_confirmation`，等待介质核对。只有全部适用归档均有可信处置回执且介质确认缺失时，才返回 `expired_disposed` 和 `backupDisposedAt`。没有可信覆盖、回执、绑定或可核对归档时，保持 `pending_confirmation`。证据中的路径、内部卷标识和签名不进入用户响应。
- 双人策略启用时，目标成员不能确认自己的销毁申请（403）。同一运营成员确认后又执行，或目标成员执行，受理冲突（409），不加锁。另一位有权限的运营成员可使用有效确认继续。已登记异机副本的版本到期后，缺少有效副本处置回执时仍为 `pending_confirmation`。
- 审计记录关联操作者、目标、原因、授权范围、申请或工单、操作 ID、时间和结果。对外结果区分在线删除、容量回收与备份状态。内部卷标识、领取身份核验材料和交付凭据按用途限制访问。
- 待验证：目标环境的运营角色配置、工单和交付渠道、确认有效期、临时只读任务权限与清理、PVC 及底层存储处置证据。

接口中的运行时限与生产观察期限分别记录在[超时与时间配置盘点](../30-designs/TIMEOUT-AND-TIMING.md)。退出保留期限使用 `BENTO_WORKSPACE_RETENTION`，默认 `720h`。退出事务按撤权生效时间计算并持久化截止时点，后续副本依据原记录判断取回资格。

Gateway 从运行环境读取 `BENTO_GATEWAY_TICKET_TTL`、`BENTO_GATEWAY_SESSION_TTL`、`BENTO_GATEWAY_EXCHANGE_TIMEOUT` 和 `BENTO_GATEWAY_CONNECTION_CHECK_INTERVAL`，默认分别为 `1m`、`8h`、`10s` 和 `10s`。使用正整秒时长，空值沿用默认值。测试与生产分别注入配置，同一部署的各副本使用一致配置。Kubernetes 通过 `bento-server-config` 注入；票据和会话共享记录中的原截止点在签发时确定。

## Provider 调用边界

Kubernetes 通过 Go 进程内接口接入 Workspace 服务。本地 E2B Embed 和 OpenShell 通过同一接口及私有 Unix socket 接入。分配、关停、重开分别由 [Provider](../../apps/bento-server/internal/environment/provider.go)、[StopProvider](../../apps/bento-server/internal/environment/stop.go) 和 [ReopenProvider](../../apps/bento-server/internal/environment/reopen.go) 定义。Workspace 服务按已持久化的归属、操作和绑定构造入参。

| 调用                 | 入参                                                           | 结果与重试                                                                                                                                        |
| -------------------- | -------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------- |
| `Ensure`             | 原 `Allocation`，含 Workspace、成员、分配键和模板              | 返回错误或完成本次调用。调用成功后由 `Inspect` 确认实际绑定与就绪。按原分配键幂等调用。                                                           |
| `Inspect`            | 原 `Allocation`                                                | 返回实例、绑定版本、原卷、实际挂载卷、应用就绪和访问目标，或返回错误。绑定不符时不得开放访问。                                                    |
| `InspectStopBinding` | 原 `Allocation`                                                | 在关停对账中识别可能仍持有写入权的原实例。可在应用不可达时核对写入绑定。                                                                          |
| `Stop`               | 已持久化的 `StopTarget`，含原分配、操作 ID、实例、绑定版本和卷 | 停止和释放共用此入口。调用前先关闭访问，重试沿用原目标。按原写入端和原卷的可信证据返回 `pending_confirmation` 或 `released`，调用也可能返回错误。 |
| `Reopen`             | `ReopenTarget`，含原释放目标、新操作 ID 和预留的写入世代       | 用原目标重试，返回观测或错误。只有确认观测匹配预留，并持久化新绑定后才发布入口。                                                                  |

Gateway 使用复核后的绑定连接 DSH 私网地址。应用连接、门户凭据兑换与 DSH 启动认证按 [门户与环境入口](#门户与环境入口) 执行。Kubernetes 取证边界见 [写入权回收判定](../30-designs/BENTO-SERVER-DESIGN.md#写入权回收判定)。E2B 和 OpenShell 的接入方案及验证条件见 [整体设计](../30-designs/BENTO-DESIGN.md#交付与后端准入)。

### 原实例路由刷新

Kubernetes Inspect 返回的 Target 取自就绪 Pod 的当前 IP 和配置端口。仅原分配、实例、代次和卷完全一致且再次确认真实挂载与当前目标后，服务可刷新地址，包括恢复旧地址引发的待核对。旧地址的入口票据及环境会话无法用于新地址。调用方从门户重新申请入口。其他 Provider 的目标变化仍按绑定不一致处理。
