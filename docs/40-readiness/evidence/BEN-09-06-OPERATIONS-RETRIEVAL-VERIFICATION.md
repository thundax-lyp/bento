# BEN-09-06 运营授权取回与领取

## 2026-12-15 正式验收结论

**BEN-09-06 已实现，正式验收通过。** 用户于 2026-12-15 明确核准本轮隔离环境和组合证据作为 BEN-09-06 的正式验收依据。按[验收判定规则](../../00-governance/VERIFICATION-RULES.md#验收判定与证据沿用)，以下两轮均对应提交 `999ebadadba76a5d816179e4c1e984a46a79be6d`，合计覆盖[需求](../../10-requirements/BENTO-REQUIREMENTS.md)中本项的全部适用断言。

- **A03 通过。** `ben-09-06-c-999ebad` 在独立双集群验证授权单文件取回、文件范围与内容、自然到期后拒绝取回及相应审计。
- **P03 通过。** 同一双集群另验冒领和销毁受理后拒绝，三类拒绝均记录原因。`ben-09-06-p03-c-999ebad` 使用测试身份、模拟工单和 Provider 替身补验正常交付、附件内容、运营登记和审计追溯。

核准仅适用于 BEN-09-06，不延伸至 A03、P03 整组或生产上线。两轮均使用合成数据，未连接生产工单系统。

## 2026-12-15 P03 组织工单交付与运营登记

组织工单发布附件后，授权运营核验发布结果并在原领取审计登记。申请人无需确认，事后读取仅用于验证文件可达。历史记录中的外部签收回执不再作为独立门槛。

### 版本与复跑

运行 `ben-09-06-p03-c-999ebad`。从 Bento 提交 `999ebadadba76a5d816179e4c1e984a46a79be6d` 导出源码，在独立副本运行 [TestWorkspaceExitBrowser](../../../apps/bento-server/internal/server/exit_browser_test.go)。Go 1.25.3、Node.js 22.23.2、Playwright 1.66.0、Chromium 160.0.8195.19、全新 PostgreSQL 17.12（UTC，仅私有 Unix socket）。Bento HTTPS 路由、浏览器下载、运营页面和数据库均实际运行。身份使用测试 OIDC，Provider 和取回执行器使用替身，保留期为一小时。工单服务仅监听本机回环，以测试身份区分申请人、运营和其他人，未连接外部系统。

C 线受限归档按运行 ID 保存。安装对应工具及 Chromium 后，从仓库根目录执行 `bash "$ARCHIVE/replay.sh"`，其中 `ARCHIVE` 指向该归档。脚本在临时副本对[浏览器用例](../../../scripts/acceptance/operations-exit.mjs)应用 `browser.patch` 并加载 `ticket.mjs`，不改产品代码。以独占新库运行 `go -C apps/bento-server test ./internal/server -run '^TestWorkspaceExitBrowser$' -count=1 -v`，再以 `audit.sql` 只读关联取回、领取与交接三张表。

### 操作与观测

1. 合成退出成员通过模拟渠道申请单文件 `test.txt`，工单 `ORG-123` 绑定原 Workspace 和授权路径。附件发布前查询返回 404。运营通过门户领取，确认 `server_write_completed` 和 `unconfirmed`。其他身份发布返回 403，运营将实际下载的 27 字节文件发布到原工单，返回 201。证据引用由工单号、`/attachments/` 和附件 SHA-256 组成。
2. 错工单登记返回 409，原交接仍未确认。运营在原领取页面填写工单及附件引用并选择已交付。登记返回 204，刷新回读 `delivered`。此时申请人尚未读取附件。原内容重投返回 204，记录人和时间不变。随后其他身份读取返回 403，申请人读取返回 200，内容逐字节匹配。
3. 取回 `5def8986-5096-4217-86e6-408b4fff2c35`、领取 `6ef0e3dc-9042-4c7a-9a11-1729a7cfbd3d` 对应同一工单、核验引用、原路径及运营人员。暂存和工单附件 SHA-256 均为 `dfdd31cc9dbe47d5478c69445b7ff43b824b16a22b51cf994d40fc6750c58a7c`。交付登记时间为 `2026-12-15T03:06:47.181712Z`。同一取回下另一领取在测试退出记录的截止时间被调至过去后登记超期拒绝，回读 `rejected` 和 `retention_expired`，未覆盖原交付结果。
4. 浏览器用例 23.37 秒通过。原件见 `browser1.log`、`audit.csv` 和 `versions.log`。数据库已停止并清理。归档 10 项校验通过，`SHA256SUMS` 的 SHA-256 为 `28c2039cd9f2d2034daf49b236fc3614c25d65c52d810fb7111f53bf0fbcbfea`。

## 2026-12-15 C 线独立验证

本轮覆盖 [MVP 验收](../../10-requirements/BENTO-REQUIREMENTS.md#mvp-验收)要求的正常取回和超期拒绝，并为 P03 提供三类拒绝及原因审计证据。工单交付见上节。

### 版本与条件

运行 `ben-09-06-c-999ebad`。从 Bento 干净提交 `999ebadadba76a5d816179e4c1e984a46a79be6d` 导出源码，归档 SHA-256 为 `a5815ad89c072119d3e034733be2d97fbc468a1db521bc6b93bd693e108f599d`。Go 1.25.3 以 linux/amd64、CGO 关闭构建 Server。常驻和独立部署各两个副本，Server 镜像 ID 为 `sha256:8df1fd69b293a0eb8f40013b1de2038feb8c1db3d45b543155ef88c0bf6075f7`，逐副本运行文件 SHA-256 为 `e2346a02213de9143407f349c930ce943127259c64be1d9c763b08e58ba62587`。常驻工作区未参与退出。

独立双 K3s v1.34.1+k3s1，Keycloak 26.8.2、PostgreSQL 17.11、Agent Sandbox 1.0.10、HostPath CSI 1.17.1、Chromium 160.0.8195.19。独立环境从同一提交构建 DSH 0.2.2-rc.5，镜像 ID 为 `sha256:0e0a4ed8cb2ba22b44339c9182e88c282bfe73a0928a8026e1c54a6d172deb0c`。初始无 Workspace。使用合成成员、授权运营、工单及核验引用，真实 HTTPS、OIDC、DSH、受限取回 Job 和 1 GiB 的 Immediate、Retain、ReadWriteOncePod 卷。

### 执行与复核

1. 参考[双集群准备](BEN-09-03-EXIT-RETRIEVAL-VERIFICATION.md#核准-mvp-环境的复跑入口)。本轮用 C 线历史浏览器脚本改编的 `node run.mjs`，复用[PDF 导入和读回](../../../scripts/acceptance/ben-a02-lifecycle.mjs)。首轮等待原生连接 150 秒超时。第二轮两个成员已读回文件，提交权限检查时请求上下文报错。均未提交退出。第三轮为浏览器和请求上下文显式配置相同代理及测试 CA，重新登录并上传不同的新 PDF。两条连接均为 101。
2. 先验证普通成员提交取回授权返回 403。成员甲提交销毁申请后，运营从门户确认退出。以 `advance.sh` 核对原绑定，调用 `gate.sh` 观察写入权回收。保留期从退出生效起算 720h。运营按工单、核验引用和单个相对路径取回，核对浏览器文件名和内容。再以不匹配的领取人引用领取，随后受理销毁并重试领取和新授权。对照成员乙仍能读取原文件。
3. 仅在独立部署设置 `BENTO_WORKSPACE_RETENTION=180s`，确认双副本生效。用 `node short.mjs` 在乙的独立 Workspace 上传新文件并重复退出、取回。到期前成功领取，按原退出记录等待自然到期，再用新键提交领取和授权。未修改数据库时钟或截止值。
4. 对两轮分别执行 `node reasons.mjs browser.jsonl` 和 `node reasons.mjs short-browser.jsonl`，登记合成拒绝原因并从原领取审计回读。用 `check.sh` 只读查询数据库与集群。归档内执行 `shasum -a 256 -c SHA256SUMS` 和 `node audit.mjs normal short` 可复核结果。

### 观测与结论

- 甲取回 `7a958c91-fb48-49c0-8aeb-3a351d1efd03`，Job UID `48902fd4-51fb-4f19-8788-7c023f395287`。374 字节 PDF 的 SHA-256 为 `953a38ee94f6e759a39aa5220d6f4d46d397301cc9d533f02f71272d69c71116`。销毁操作 `e8335702-a76e-4807-ab43-4727bfe64951` 返回 202 和 `destruction_locked`，随后领取和新授权均为 409。未据此判定物理删除。
- 乙取回 `45093ffa-bc0e-415a-b2bd-77be54fcfa10`，Job UID `0eaac3a7-cd04-4512-b338-b93ec61226ef`。374 字节 PDF 的 SHA-256 为 `33883c970ad86a5f14c269657afa082d0d8fa43ee562949560fd2406edfd7dfc`。北京时间 10:55:19.204608 退出生效，10:58:19.204608 到期。10:58:20.973 回读 `retention_expired`，取回渠道消失。新授权和领取均为 409，未新增取回。拒绝领取 `6961c22f-fa7a-48a9-9859-b0999fc39c41` 于 10:58:21.272270 完成。
- 两轮原 PVC/PV 身份、退出与关闭记录、工单、核验引用、授权路径和操作者均可关联。上传、退出前 DSH 读回、暂存及下载摘要逐轮一致，未独立重挂原卷复读。每轮一条取回、一次成功领取及两次拒绝。Job 清理均为 `confirmed`，最终无取回 Job 或 Pod。冒领、销毁受理后和到期后领取均为 409、无附件，审计为 `eligibility_denied`、授权时间为空。拒绝登记返回 204，分别回读 `identity_mismatch`、`destruction_accepted`、`retention_expired`。
- 成功领取为 `server_write_completed`，外部交接为 `unconfirmed`。本轮未覆盖运营登记交付，后续合成工单补验见上节。没有向外部发送文件。

独立资源已清理。原件限 C 线授权人员按运行 ID 查阅。保留 `source.sha`、`build.log`、`rollout.log`、`ready.log`、`short-deploy.log`、两轮浏览器与拒绝记录、前两次失败记录、`normal.log`、`final.log`、`cleanup.log` 和实际脚本。43 项清单 `SHA256SUMS` 的 SHA-256 为 `5af2319edabdc18a7cb2837c6d92285a8acfc6816a18fc0b9ae21378dfa51aee`，复核全部通过。

## 历史验证范围

单文件取回预执行记录到 `server_write_completed`。仍缺真实运营交接确认，不能由 [BEN-09-03](BEN-09-03-EXIT-RETRIEVAL-VERIFICATION.md) 的单项通过推定。相关 PR [#145](https://github.com/thundax-lyp/bento/pull/145)。

HTTP、真实 PVC 取回和浏览器领取各有独立取证。各轮按照实际使用的 Provider、凭证与数据范围保留。记录尚未将每轮运行绑定至精确源码提交。

## 2026-12-14 B 线正常退出与单文件取回预执行

运行 `ben-a03-retrieval-84f25ca` 使用提交 `84f25caa21ce34576d014eb59f1ffc274a358b32` 的 Server、DSH 启动配置和浏览器脚本。Go 1.25.3 构建的 Server 在平台 Pod 回读镜像 ID 为 `sha256:3b1d4c62cff6c5a11c00a08098aabd79093c4016aec58a98e3287ee942d003c4`。两名成员的原生 DSH 0.2.2-rc.5 镜像均为 `sha256:d51e5df30e76e67ad219216f601124eee62076b23701917b7fbeb73806fc7815`。

按[双集群复跑入口](BEN-09-03-EXIT-RETRIEVAL-VERIFICATION.md#核准-mvp-环境的复跑入口)准备两个独立 K3s v1.34.1+k3s1 集群、Keycloak 26.8.2 测试 realm、PostgreSQL 17.11 专库、Agent Sandbox v1.0.10 和 HostPath CSI v1.17.1。两名受邀成员和一名授权运营经 HTTPS 登录，各成员新建 1 GiB、`Immediate`、`Retain`、`ReadWriteOncePod` 的 Workspace。使用 Chrome 120.0.6099.199、Playwright 1.66.0 和 Node.js 22.23.2，执行 `node scripts/acceptance/ben-a01.mjs --operations-exit "$BENTO_A03_BROWSER_CONFIG" "$BENTO_A03_EVIDENCE"`。

准备轮前两次在打开环境时中断。给浏览器和请求上下文配置同一回环代理后，对照成员入口仍三次返回 `502`。平台节点直连对照 Pod 被拒，沙盒节点能访问该 Pod。本轮使用单副本 Server、独立 HTTPS 反向代理和沙盒节点内仅转发至原对照 Pod 的 TCP 中继。Server CPU 上限从 2 核调整到 6 核，Gateway 绑定时限 45 秒，认证查询、配额查询和兑换时限各 20 秒。未修改应用代码。

### 本轮判据与原件

- 第六次执行的 11 项断言均通过。两条原生 WebSocket 均为 `101`。运营退出 `c9e0b18d-86b9-45bc-b9f8-d4c023634fb5` 先显示 `pending_confirmation`。旧会话、未兑换票据、旧环境和重新登录分别返回 `401`、`404`、`401`、`403`，原连接在 107 毫秒内关闭。
- 北京时间 10:24:59.543520 退出生效，10:25:07.955844 确认写入权回收。CRI/CSI 回执关联关闭操作 `bd48c3a1-d581-4abf-baf6-ddcd76d3472f`。门户显示保留截止 11:24:59.543520 与组织工单渠道。原 PVC/PV UID `6cec27c4-398b-46d6-8a8e-e83d98a49eca` / `ffd2b003-c7b8-4a02-851d-cb8b7ab50020` 前后不变，均为 `Bound`。对照成员的连接、Pod、原卷与文件保持可用。
- 普通成员授权请求返回 `403`，审计无取回记录。运营通过测试工单仅授权 `bento-a03-902c1056-34b0-4a04-9b63-0ce4457096d5.pdf`。取回 `db968517-6359-4f63-8bd4-4095b1366e93` 关联原退出、关闭、原卷、工单和操作者。独立受限 Runner 的 Job UID 为 `a9e5d95a-075e-459a-a27a-9acb3416b5ab`。审计显示清理已确认，回读无取回 Job 或 Pod。
- 原卷只读复核、暂存和浏览器领取均为 345 字节，SHA-256 为 `48e5a9d641811d3f48cbf4722e14c26263830ced5d93b6e1fde42f6471e10990`。领取 `f869db09-9359-426e-84ac-649aaf602b52` 为 `server_write_completed`，页面交接状态为未确认，专库交接记录为零。另在独立数据库运行 `TestRetrievalAcceptanceHTTP` 通过，仅覆盖合成交接与拒绝逻辑。
- B 线受限归档 `evidence/ben-a03-retrieval-84f25ca/` 中 `run6.json` 的 SHA-256 为 `da0e62adbf67e40f2200bbef84753eb69d32ef1a0c540c5b3a38de072be66c25`。同目录保留前五次失败记录、`masked.json`、`exit.json`、`fence.json`、`audit.json`、原卷快照、版本、`replay.md` 和 `cleanup.log`。预执行环境已拆除，`sha256sum -c SHA256SUMS --quiet` 校验 22 项通过。

本轮仅为隔离技术预执行。目标环境负责人须核准适用版本、拓扑和保留策略并复验。组织授权运营须核验真实工单与领取人，经核准渠道交付，取得接收回执并关联原领取审计后复核交接状态。正式验收保持受阻。

## 2026-12-12 本机双 K3s 联验

应用基线 `9f684b3bc237789a915022e40901db8ddb9e5046`，部署镜像 `bento-local-server:9f684b3`，镜像 ID `sha256:ac60a3f399d1d9eb6b5bf1f61cedf6e1f0731b724cb3c70c97c2ebd71c2678cf`。两份样本使用验收脚本提交 `2c2b4932d24485bb0cbe5fd95ffbe4cb7641f372`。WORKER A 取得共享时段后运行本线专用 NGINX HTTPS、Keycloak 26.8.2、PostgreSQL 17.12、Agent Sandbox 1.0.10、HostPath CSI 1.17.1 及 DSH 0.2.2-rc.5。平台与沙盒均运行 K3s `v1.34.1+k3s1`，`kube-system` UID 分别为 `f1fade84-0281-4dcf-8b61-daf7df1bdf8d` 与 `25c865b3-3045-4eb3-9aab-af6bed26d0a9`。

### 复跑

1. 按本机环境说明取得共享时段并启动 A 线。准备两个专用退出账号，分别用于默认留存和短留存，再准备一个普通对照账号和一个运营账号。使用单独的测试工单、领取人引用和小 PDF。
2. 从 [退出配置示例](../../../scripts/acceptance/ben-a03-exit.example.json) 派生两份配置。以 [Kubernetes 观察器](../../../scripts/acceptance/ben-a03-kubernetes.mjs)提供写入权回执、独立原卷只读复核和 `retrieval-audit`，数据库观察使用只读事务。配置 `operationsExit.retrieval.actorId` 和 `operationsExit.retrieval.auditCommand`。通过本机 HTTPS 代理映射测试域名时，用 `BENTO_A03_BROWSER_PROXY` 为 Chromium 及其请求上下文指定同一回环 HTTP 代理，供回程入口与 API 请求使用。Chromium 信任本线入口证书的公钥指纹，Node.js 通过 `NODE_EXTRA_CA_CERTS` 信任本线 CA。
3. 使用默认 `720h` 留存跑正常样本。再仅将 A 线 Bento Server 的 `BENTO_WORKSPACE_RETENTION` 调为 `180s` 并等待滚动部署完成。用第二个退出账号，设置 `operationsExit.retrieval.verifyExpiry: true`，以独立的 Workspace 和新证据路径重跑。等待实际截止点，保留数据库原期限。
4. 每轮用 `node scripts/acceptance/ben-a01.mjs --operations-exit "$config" "$evidence"`。回读沙盒中带 `bento-retrieval` 标签的 Job 和 Pod，确认均已清理。完成后恢复 A 线默认配置和名单，按本机流程正常停机并交还共享时段。

### 默认留存样本

- 退出 `61a44766-254e-41f0-bf19-4f530a3a961f` 与回收 `85dcd6c1-5dd8-4440-9778-fe449d69f012` 指向同一 Workspace `0c50c1c6-9f06-45a6-bea8-a5c9a291c24f`。运行时和 CSI 确认旧写入端释放，原 PVC/PV UID 为 `6dcf7783-7f38-4d40-a106-59061e70ba93` / `7d6d1f63-28ff-474d-9f1c-46fd6cafeccc`。原门户会话与 Workspace 地址返回 `401`，旧票据返回 `404`，重新登录返回 `403`，旧 WebSocket 在退出提交后 22 ms 关闭。
- 运营授权的相对路径为 `bento-a03-ac8839d3-d656-4877-8fda-1d9fcc1ec28f.pdf`。原卷只读复核、私有暂存和运营下载均为 337 字节，SHA-256 为 `64ba9509d8359fbe4f68bdf31fa46fc3ad9ff4e685de51f85e7313efdc7abfc2`。对照成员维持原绑定和文件访问，尝试授权返回 `403`，未新增取回记录。
- 取回 `ecd282e5-e22b-4333-be28-e157c6140583` 绑定同一原退出、回收、卷、操作者、工单与授权路径。Job UID 为 `53164847-105e-4732-a80e-d4f621e4d7fc`，清理已确认且集群回读无取回 Job 或 Pod。领取 `bd1dd80e-c649-4420-98f5-c10e717f4ed2` 留有授权及完成时间，传输结果为 `server_write_completed`，外部交接为 `unconfirmed`。

### 独立 180 秒留存样本

- Workspace `250ff64a-9373-485f-b92e-68a0f1af9800` 的 PVC/PV UID 为 `f564e101-b9fe-400e-91a1-5a6e64df6bda` / `2283c5e2-d0f3-40f1-9f57-191a49f857aa`。退出 `e79d7a3a-90a0-4043-9268-4512234b4b02` 在 `2026-12-12T05:47:52.332249Z` 生效，截止为 `2026-12-12T05:50:52.332249Z`。原卷只读复核后成功取回和领取，PDF 为 337 字节，SHA-256 与默认留存样本一致。取回 `a6c6ffb2-ad7b-4e51-87e6-07f4d3566876` 的 Job UID 为 `f4dc24de-a0ab-40dd-8b0e-5eb43fb9769b`，集群回读无取回 Job 或 Pod。
- 到期后原退出返回 `retention_expired`，组织取回渠道消失。使用新键提交授权和领取均返回 `409`。领取无附件，数据库仍只有原取回操作。拒绝领取 `3fed3c0f-f858-4ccb-90fb-b4695e9e7002` 的操作者与原授权一致，结果为 `eligibility_denied`，授权时间为空，拒绝时间为 `2026-12-12T05:50:53.400217Z`。
- 首次正常样本运行在 Playwright API 请求连接处中断。显式为浏览器和请求上下文配置本机回环代理后复验通过。短留存首次启动碰到滚动部署后登录入口返回 `504`，待入口恢复到 `303` 后重跑，超期计时使用实际退出记录。

本机双 K3s 的 BEN-A03 / BEN-09-06 正常运营取回、领取和超期拒绝通过。正式目标环境、组织核准渠道及真实外部接收回执仍待取证。

## BEN-A03 / BEN-09-06 组织渠道交接记录

2026-12-11，在 Bento A 的 `$REPO_ROOT` 执行。起始提交为 `fa6acc74df15bb50886e032a48587a76d0f565d9`，实现提交为 `6a50fb84a40effddb043285f40f51e797099aa8c`，浏览器验收提交为 `35e19716f111d9cfec2262bf892a992f0fb53519`。测试使用本线专用的本机 PostgreSQL 17.12（UTC、独立 Unix socket）、Go 1.25.3、Node.js 22.23.2 和 Playwright 1.66.0 的 Chromium。Bento 应用通过真实 HTTPS 入口访问，Provider 使用替身，组织工单和证据引用均为合成值。真实 PVC 的证据见后续分轮记录。

### 复跑

准备独占 PostgreSQL，令 `test_dsn` 指向工作区验收库，`browser_dsn` 指向全新库。浏览器测试会登记固定 ID，重跑须用新库。令 `playwright_module` 指向配套 Chromium 已安装的 Playwright 模块入口。

```sh
BENTO_WORKSPACE_TEST_DATABASE_URL="$test_dsn" \
  go -C apps/bento-server test -race ./internal/workspace -run '^TestRetrievalAcceptanceHTTP$' -count=3 -v
BENTO_AUTH_TEST_DATABASE_URL="$browser_dsn" BENTO_TEST_PLAYWRIGHT_MODULE="$playwright_module" \
  go -C apps/bento-server test ./internal/server -run '^TestWorkspaceExitBrowser$' -count=1 -v
BENTO_WORKSPACE_TEST_DATABASE_URL="$test_dsn" npm run check
```

### 判据与结果

| 断言             | 实测结果                                                                                                                                                                                                                                            |
| ---------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| 原授权与交接关联 | 取回只读取原卷绑定的 `docs/report.pdf`。HTTPS 领取的 35 字节（含 NUL 和非 UTF-8 字节）与源文件一致。SHA-256 为 `c49da5dc47eeac95a4e0a5b68eeeaf2030dd1bce685d04860209c805a5b49f05`。数据库以组织工单与交接引用追溯到同一领取、取回、授权路径及摘要。 |
| 交付和重投       | 成功领取后交接仍为 `unconfirmed`。授权运营关联同一工单记录交付后收到 `204`，审计回读 `delivered`、记录人和时间。原内容重投稳定，改证据、错原工单或原卷保留证据不符返回 `409`。                                                                      |
| 拒绝             | 错领取人、超期及实际销毁接口返回 `202` 后，HTTPS 领取都返回 `409`，无文件。操作截止和销毁锁也拒绝为先前领取新增交付。在原领取审计登记组织拒绝后回读对应原因，包括身份不符、超期、销毁受理与其他原因。历史交付及其重投在销毁锁定后仍稳定。           |
| 权限及脱敏       | 普通成员不能 GET 读取或 PUT 写入，已退出会话及跨来源写入被拒。审计不返回文件内容或路径、工单、身份核验引用、组织证据引用。                                                                                                                          |
| 门户路径         | Chromium 下载原授权附件，核对文件名和内容。通过原操作里的领取审计登记合成交付，刷新回读。对另一条原领取审计登记超期拒绝，回读已拒绝。                                                                                                               |

三次 HTTPS 竞态回归、Chromium 和仓库检查均通过。浏览器首次复验沿用前次数据库时，固定测试成员 ID 已绑定旧 issuer，换为专用新库后复验通过。BEN-09-06 开发状态为已实现。正式组织核准渠道、外部接收回执和目标环境联合取证仍待完成，生产验收保持受阻。

## BEN-A03 原卷取回后销毁

独立隔离通过。Bento B 在同一浏览器运行中确认退出释放、原 PVC 单文件授权、HTTPS 领取字节与摘要、取回 Job 清理、销毁锁后的新取回、原请求重投和再次领取拒绝。运营查询保留成功及拒绝的领取结果，随后实测删除同一 PVC、PV 和 CSI 后端在线数据。冒领与超期拒绝由下列独立测试覆盖。正式目标环境、核准组织渠道和真实外部交接仍受阻。 [联合实测](BEN-10-01-WORKSPACE-DESTRUCTION-VERIFICATION.md#ben-a03-原卷取回后销毁联验)

## BEN-A03 原 PVC 取回与 HTTPS 领取联验

2026-12-11 在 Bento C 的独占环境执行。初始基线为 `229647aebca74f2f9f8c4e3eca0f351e8d887916`，实测基线快进至含 #99 的 `0d91eebff92b08e408b4fb09d040cdc132321a5c`，加上本记录随附的验收测试差异。版本为 K3s v1.34.1+k3s1、Agent Sandbox v1.0.10、HostPath CSI v1.17.1、PostgreSQL 17.11、Go 1.25.3、Node.js 22.23.2 和 kubectl v1.36.1。K3s API 和数据库仅映射本机回环地址，取回使用专用 ServiceAccount。

### 复跑

1. 建立独占容器化 K3s 节点，安装 Agent Sandbox 和 HostPath CSI，确认 CSINode 登记驱动。按[容器化 CSI 挂载](BEN-A03-EXIT-VERIFICATION.md#容器化-k3s-的-csi-挂载)配置共享挂载。CSI StatefulSet 需在 `default` 命名空间生成 `csi-hostpathplugin-0`，取证读取其 `hostpath` 容器日志。建立 `bento-stop-rwop` StorageClass，驱动为 `hostpath.csi.k8s.io`，绑定模式为 `Immediate`，支持 `ReadWriteOncePod`。本轮回收策略设为 `Delete`。
2. 建立 `bento-sandbox` 命名空间并应用[取回 RBAC 和准入](../../../deploy/kubernetes/retrieval/kustomization.yaml)。准备 context 为 `default` 的隔离管理员 kubeconfig 与独立的 `bento-retrieval` ServiceAccount kubeconfig。按[验收镜像](../../../scripts/acceptance/fixtures/ben-a02-provider/Dockerfile)构建并导入镜像，本轮使用 `NODE_IMAGE=node:22-alpine`。准备 UTC 隔离 PostgreSQL，测试会创建和删除独立 schema。
3. 从仓库根目录执行下列命令。父测试分配原 PVC、写入文件并检查 CRI 与 CSI 释放证据，再启动联合 HTTPS 子测试。记录卷和 Job UID、文件摘要、各分支 HTTP 状态和审计结果。

    ```sh
    BENTO_STOP_TEST_KUBECONFIG="$test_kubeconfig" \
      BENTO_STOP_TEST_NODE="$test_node_container" \
      BENTO_STOP_TEST_IMAGE="$test_image" \
      BENTO_RETRIEVAL_TEST_KUBECONFIG="$test_retrieval_kubeconfig" \
      BENTO_WORKSPACE_TEST_DATABASE_URL="$test_dsn" \
      go -C apps/bento-server test ./internal/environment -run '^TestKubernetesStopWithLocalCSI$' -count=1 -v

    BENTO_WORKSPACE_TEST_DATABASE_URL="$test_dsn" npm run check
    ```

4. 回读测试结果并清理独占节点、数据库、镜像标签和本地临时凭据。重试失败用例时，新一轮会分配新的 Workspace 和数据库 schema。父测试超时为 220 秒，联合子测试超时为 90 秒。

### 实测结果

| 检查                   | 回读结果                                                                                                                                                                                                                                                                                          |
| ---------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| 原写入端释放与原卷身份 | CRI 容器已停止，CSI `NodeUnpublishVolume` 成功。PVC UID 为 `53220b0b-7d96-4d1a-bd0d-c0aff517ed72`，PV UID 为 `3366c6ba-954d-4b23-b0b0-e36dc05e74ef`。提取记录回读同一原卷及关联退出和关闭操作。                                                                                                   |
| 授权单文件与运营领取   | 按测试工单 `T-42`、领取人核验引用 `V-7` 和相对路径 `reopen-proof.txt` 提取。HTTPS 返回 `200`，附件名和 49 字节与原文件一致，SHA-256 为 `f136a9c548b9a4eb792d417f1f51724ee1651693a18055e9da457c7107e03196`。审计回读 `server_write_completed`、操作者、授权时间及 `externalHandoff: unconfirmed`。 |
| 领取人不符             | 保留有效时仅替换领取人核验引用，领取返回 `409`，无附件。随后正确引用领取成功。                                                                                                                                                                                                                    |
| 保留期到期             | 退出回读 `retention_expired`，同一授权领取和新取回请求均返回 `409`。                                                                                                                                                                                                                              |
| 销毁受理后拒绝         | 恢复有效截止后，按此前成员申请提交运营确认及销毁，回读销毁操作位置和 `destruction_locked`。原取回的领取和新取回请求均返回 `409`。                                                                                                                                                                 |
| 拒绝审计与集群清理     | 三种领取拒绝均回读 `eligibility_denied`、同一取回操作及操作者，授权时间为空。Job UID `ba757ecd-9467-473b-899e-ed7b70875cdf` 清理确认。集群回读无取回 Job 或 Pod，数据库仅有原取回操作。                                                                                                           |

在并入含 #98 的最新主干 `2637f85ee563ade4ff458042f59411434a7d0867` 后，用候选提交 `d41bf590741789c698b6baf04669a8129e334200` 重新实测，联合 HTTPS 子测试及原卷重新打开回归均通过。复验原 PVC/PV UID 为 `7549940c-8f92-4ab8-87cd-3a3bbac997ca/c1fc8ad2-670e-4719-8c33-6fd49363cb02`，取回 Job UID 为 `49391819-8fb0-4e99-9d44-200d6d925c82`，附件摘要、领取与拒绝审计结果一致。隔离 PostgreSQL 下 `npm run check` 通过。

复验首次运行遇到 Docker 磁盘压力导致 CSI Pod 被驱逐，随后只在专用节点将磁盘可用空间驱逐阈值设为 2 GiB，恢复 CSI。下一次运行的源测试文件实查为 0 字节，原卷字节断言拒绝该结果。重新分配 Workspace 后通过上述复验。空文件未再次出现，写入原因尚未确认。

### 验收边界

子测试预置 DB 会话、成员身份及父测试已确认的关闭绑定，使用真实 Workspace HTTPS handler、数据库和 Kubernetes Provider。通过成员销毁申请、运营退出、授权取回、运营领取、运营销毁确认和受理接口推进。取回工作器确认 Job 清理后停止，以便在同一份有效暂存上验证拒绝。到期用例仅将该测试退出记录的截止推进至过去，然后恢复原截止，再单独验证销毁锁。领取审计统一使用 `eligibility_denied`，测试分别通过请求中的领取人引用、退出状态及销毁受理回执确认触发条件。

本轮使用合成文件与工单，确认范围止于运营 HTTPS 返回和拒绝审计。正式组织渠道、真实外部领取回执、目标环境、目标网络策略和取回后物理销毁仍待验。

## BEN-A03 授权取回 HTTP 受理与执行状态

2026-12-10，在隔离 PostgreSQL 17.4 上，经 HTTPS 路由与 Bento 会话 Cookie 受理运营工单，返回持久操作 ID 和 `202`，可按 `Location` 回读。相同请求复用原回执，同键更改路径返回 `409`。普通成员、跨来源、过期、未确认释放、错绑及已有销毁操作均被拒。数据库回读验证工单、领取人核验引用、路径、原因、操作者、时间及原退出、释放操作和卷引用，HTTP 回执只含状态字段。

在本机隔离 PostgreSQL 17 和 HTTPS 回归中，用预置会话、退出记录及 Provider 替身验证执行器从持久受理记录恢复，按原卷及路径请求提取，校验私有暂存字节和 SHA-256，回读清理状态和审计。模拟未确认清理时，重启式重投只重试清理。通过实际销毁受理 HTTP 路由锁定后，在途受理被收口，逻辑暂存被清空，取回 Job 未启动。回归还覆盖提取期间操作者撤权后拒绝发布、停用 Runner 时仍清空逻辑暂存。合入 #39 后，同库回归以销毁工作器的实际查询验证暂存存在或 Job 清理待确认时继续等待，两项收口后允许进入删除对账。

在本线隔离 K3s v1.34.1、Agent Sandbox v1.0.10、CSI HostPath v1.17.1 和 PostgreSQL 17.11 上，[停止验收](../../../apps/bento-server/internal/environment/stop_integration_test.go)调用 [HTTPS 与真实 PVC 联合测试](../../../apps/bento-server/internal/workspace/retrieval_kubernetes_test.go)。先确认旧写入端结束与 CSI 卸载，再以预置运营会话提交测试工单。实际受限 ServiceAccount 的临时 Job 从原 PVC 读出单个授权文件，暂存 SHA-256 为 `f136a9c548b9a4eb792d417f1f51724ee1651693a18055e9da457c7107e03196`。运营查询显示 `extracted` 和 `cleanup: confirmed`，数据库保留原卷、操作者和 Job UID，集群回读无取回 Job 或 Pod。该次使用测试工单及文件，真实取回后继续物理销毁的端到端演练、对外交付和目标环境仍待验。 [HTTPS 验证](../../../apps/bento-server/internal/workspace/retrieval_test.go)

## BEN-A03 运营领取与审计

2026-12-10，在隔离 PostgreSQL 17、HTTPS 和 Bento 运营会话上，使用专属合成二进制文件，验证从原取回记录的私有暂存进入运营领取、附件字节一致、授权时间及传输结果可回读。使用 Provider 替身校验原绑定。覆盖错配工单与领取人核验引用、保留期届满、普通成员、已退出成员、跨来源与真实销毁受理锁拒绝领取。在模拟部分写入中断时，同键并发重投只得到审计入口，Workspace 行锁仍由传输持有。新键可在重新复核后领取。

在 UTC 隔离数据库上执行 `npm run check`、`go -C apps/bento-server test -race ./internal/workspace -run '^TestRetrievalAcceptanceHTTP$' -count=3 -v` 和 `go -C apps/bento-server test ./... -count=1` 均通过。外部交接仍待组织工单证据确认。目标环境的入口、运营角色、核准渠道与对外交付尚待实测。 [HTTPS 验证](../../../apps/bento-server/internal/workspace/retrieval_test.go)

2026-12-10，在独立 PostgreSQL 17 上，通过 Chromium、Bento HTTPS 门户和签名测试 OIDC 完成 BEN-A03 / BEN-09-06 的运营正常路径。复用退出查询核对原卷与保留截止，填写组织工单、已核验领取人引用、单文件相对路径与原因。丢弃已受理回执后刷新页面，同键重试仅产生一条取回操作；回读等待提取、清理确认与可领取状态。浏览器下载测试附件并验证文件名、字节与审计。模拟请求未到服务端与服务端完成传输后响应丢失，两次均复用原领取键，后者仅回读原审计。刷新后外部交接仍显示未确认。普通成员无入口且调用被拒；保留期到期和实际销毁受理后页面关闭授权与领取入口。停止、保留绑定核验与文件提取使用 Provider 替身。实际原 PVC 取回见上节的独立验证，目标门户环境和组织对外交付仍待验。 [浏览器验收](../../../scripts/acceptance/operations-exit.mjs) · [隔离测试入口](../../../apps/bento-server/internal/server/exit_browser_test.go)

## 历史验收记录

历史 Provider 取回使用[Provider 回归入口](BEN-04-01-STOP-REOPEN-VERIFICATION.md#历史验收记录)，另设 `BENTO_RETRIEVAL_TEST_KUBECONFIG` 指向隔离取回身份配置。

2026-12-09，基于 `cd510d2` 的 [Provider 取回测试](../../../apps/bento-server/internal/environment/stop_integration_test.go)在隔离 K3s v1.34.1、Agent Sandbox v1.0.10 和 CSI HostPath v1.17.1 通过。确认原写入端释放后，取回 Job 只读挂载原 PVC/PV，授权文件按字节读回。未确认释放、超期、错卷和越界路径未创建 Job；符号链接未返回内容。成功及符号链接拒绝的 Job 均确认清理，准入策略拒绝可写 Job 和对非取回 Pod 的 exec。验证使用测试文件，仍缺运营授权与退出状态、对外交付及目标环境证据。
