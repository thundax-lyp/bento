# BEN-A03 退出、取回与销毁预执行

180 秒短保留预执行只验证到期行为。30 天策略见 [BEN-09-03](BEN-09-03-EXIT-RETRIEVAL-VERIFICATION.md)，取回与销毁分别见 [BEN-09-06](BEN-09-06-OPERATIONS-RETRIEVAL-VERIFICATION.md) 和 [BEN-10-01](BEN-10-01-WORKSPACE-DESTRUCTION-VERIFICATION.md)。相关 PR [#143](https://github.com/thundax-lyp/bento/pull/143)。

本记录覆盖 BEN-A03 中的 BEN-09-03 正常退出。两名成员和一名运营人员使用独立的测试身份，接入隔离 HTTPS、PostgreSQL、Kubernetes Provider 和原生 DSH。

## 2026-12-14 BEN-09-06 短保留预执行

本轮仅验证 [BEN-A03 第一组](../../10-requirements/BENTO-REQUIREMENTS.md)的正常单文件取回与超期拒绝。使用隔离测试工单和核验引用，外部交接保持 `unconfirmed`。未获得本轮目标核准、真实工单或组织渠道接收回执，正式验收待验证。未执行第二组销毁。

### 版本和复跑条件

从 Bento 提交 `84f25caa21ce34576d014eb59f1ffc274a358b32` 的 `git archive` 解包，用 Go 1.25.3 执行 `GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go -C apps/bento-server build -o ../../bento-server .`。二进制 SHA-256 为 `5e4edf91377535fef471185a5726db4d60841570eb2dff1870aa56b1d58bcf95`。平台集群两副本回读的镜像 ID 均为 `sha256:43c3ca88d5f9b3ec73f235f51169a43f6e67e24174a3ee1a3704fd16c1135b1b`。

受控主机使用两套 K3s v1.34.1+k3s1、Keycloak 26.8.2 独立 realm、PostgreSQL 17.11 专库、Agent Sandbox v1.0.10、HostPath CSI v1.17.1 和原生 DSH 0.2.2-rc.5。沿用历史部署模板，补齐容量 1 GiB 和 PDF 限额，环境域名去掉端口，启用独立取回身份，原卷采用 `Immediate`、`Retain`、`ReadWriteOncePod`。按[取回步骤](BEN-09-03-EXIT-RETRIEVAL-VERIFICATION.md)配置四表只读审计。使用 Chrome 160.0.8195.19，从 `https://portal.expiry.test:${PORTAL_PORT}` 登录退出成员、对照成员和授权运营三个测试账号。

按[实验步骤](#实验步骤与复跑入口)设置 `BENTO_WORKSPACE_RETENTION=180s`、`operationsExit.retrieval.verifyExpiry=true` 和 `timeoutMs=220000`，执行 `node scripts/acceptance/ben-a01.mjs --operations-exit "$BENTO_A03_BROWSER_CONFIG" "$BENTO_A03_EVIDENCE"`。首次直连失败，改用仅转发本轮域名的回环代理和测试证书公钥固定。第二次未完成双 WebSocket 建立，门户准备阶段观察到 `dsh_startup_failed`。从门户重试准备，两个原 Pod 就绪后复用原 Workspace 和原库，确认退出与取回均为零，再执行第三次。

### 原卷和领取对账

退出 Workspace `fd14e927-7588-4d75-a2e5-1821b4a67efc` 的 PVC / PV UID 为 `52d0ee68-91ae-4992-a254-c3c65985ba51` / `d8be5762-ea12-47a3-a50c-ee859ee60669`。退出操作 `4af26642-ca21-4277-990b-6dbfefdab1ea` 撤销旧会话与入口，断开原连接。写入权回收后，只读挂载核对原文件。普通成员提交取回返回 `403`，未创建记录。

授权运营取回 `3419f59a-0e2c-4853-bdb1-5b3cba6e8ed5`，只读 Runner 的 Job UID 为 `90de1ee3-394b-43e3-a0b1-909f6083198b`。北京时间 10:22:08，领取 `6b488934-ab02-48d1-abff-93fb258de96a` 记录为 `server_write_completed`。下载与原 PDF 均为 374 字节，SHA-256 为 `177b7eea1330050a0dc47e54433ff2117a1635e15a4facc8dc313af8e88716c2`。10:22:35 只读查询仍有一份暂存。按[领取契约](../../20-interfaces/BENTO-SERVER-INTERFACE.md)，同一取回可用新键再次申请，每次独立复核资格。

### 截止前后回读

第三次执行（北京时间 10:20:36–10:24:41）通过 12 项断言。退出后原 WebSocket 在 115 毫秒内关闭，旧会话、未兑换入口和旧环境分别返回 `401`、`404`、`401`。按退出记录的 `2026-12-14T02:24:21.954316Z` 真实截止时间等待，等待及超期检查共 138.471 秒。10:24:20 暂存仍为 374 字节。到期后原操作显示 `retention_expired`，不再返回取回渠道，页面显示“保留期已结束”并隐藏提交按钮。

10:24:25，新键取回和对原取回使用新键领取均返回 `409`，响应体均为零字节，无附件。领取审计 `7d6fb649-ac63-4c15-a6ad-1a9e6c549fa9` 为 `eligibility_denied`，授权时间为空。10:24:26 仍只有原取回操作，暂存文件数和字节数均为零。原 PVC / PV 身份未变，均为 `Bound`，Runner Job 和 Pod 均已清理。对照成员连接仍有效，原绑定及文件摘要一致。

原件位于受控主机的 `$RUN_ROOT/evidence/ben-a03-expiry-84f25ca/`。按 `replay.md` 复跑，核对 `run1.json` 至 `run3.json`、遮盖身份的 `redacted.json`、`boundary-*.jsonl`、`requests.txt`、`ready.txt` 和 `after.txt`。取证后拆除本轮隔离环境，`cleanup.log` 记录端口与资源回读。目录内执行 `sha256sum -c SHA256SUMS --quiet`，34 项通过。

## 2026-12-12 独立复验

被测主干为 `4d2dfab36d69bbf230f21d5a56b21fb398392d87`，包含 #129 的容量回收实现。仅调整验收入口，用于固定隔离测试签发方、启用独立 180 秒保留样本以及核对销毁重投和持久入账。测试运行在专用环境，使用 K3s v1.34.1+k3s1、Agent Sandbox v1.0.10、HostPath CSI v1.17.1、DSH 0.2.2-rc.5、PostgreSQL 17.12、Go 1.25.3 和 Chrome 158.0.8127.108。Bento 夹具在沙盒节点网络内运行，通过签名测试 OIDC 登录，使用专用取回、PVC 删除、证据发布身份和独立测试库。原卷的测试 StorageClass 为 `bento-test-a03-delete`，模式为 `Immediate`，回收策略为 `Delete`，申请使用 `ReadWriteOncePod`。

### 主干回归复现与独立证据

- 首次尝试为 15:57:57–16:00:39（北京时间）。目标的 PVC 和 PV 均为 `Bound`，沙盒 Pod 当时 `Running/NotReady`，浏览器在打开 Workspace 时超时。共享 Docker 的命令执行同期显著变慢。调整为串行后运行原数据库，重用初次分配的 Pod 和卷。重连使用首次记录的签发方端口，避免为已绑定的测试成员登记新的签发方。
- 串行复验为 16:09:02–16:12:31（北京时间）。两条原生 WebSocket 均为 `101`。两账号分别保存和读回 337 字节 PDF，目标账号的 DSH 历史、附件和配置实际落盘。目标提交销毁申请，普通成员直接销毁为 `403`。退出后旧会话、旧票据、旧环境和再次登录分别为 `401`、`404`、`401`、`403`。原 WebSocket 在 27 ms 内关闭，对照连接继续使用。CRI 停止和 CSI 卸载凭证均匹配原写入端及原卷。独立执行 `retained-file` 在原卷只读核对文件和三项 DSH 数据，PDF 摘要为 `64ba9509d8359fbe4f68bdf31fa46fc3ad9ff4e685de51f85e7313efdc7abfc2`。
- 运营处置页原操作 API 返回 `retained` 和原保留截止 `2026-12-12T09:09:53.344911Z`。页面的「退出后的 Workspace 状态」实际显示「备份仍在保留期」，预期为「保留中」，标准浏览器联验在此失败。可用任意隔离退出样本复现，等待原关闭操作成功，在运营处置页刷新退出结果并比对原操作 API。页面状态表重复定义了 `retained`。 [处置页渲染](../../../apps/bento-server/internal/web/disposition.html)
- 16:13:41–16:14:00（北京时间）在原留存样本单独执行运营授权和取回。普通成员授权返回 `403`，未创建取回记录。专用只读 Job 提取单一 PDF，`cleanup` 为 `confirmed`。运营浏览器领取 337 字节，与原摘要一致，审计为 `server_write_completed`。外部交接仍为 `unconfirmed`。独立 PostgreSQL HTTPS 测试 `TestRetrievalAcceptanceHTTP` 通过，使用合成 Runner 验证超期拒绝及审计。

| 样本资源                       | 标识                                                                                                                     |
| ------------------------------ | ------------------------------------------------------------------------------------------------------------------------ |
| Workspace / 分配 / 原 Pod UID  | `28076db3-2ef4-4659-bd0d-64d35ab5cfa0` / `8f0fe955-b600-4ded-abf1-1fa13b7cdb13` / `1c3705c4-9fc1-4cba-bbf0-436e6af10130` |
| 原 PVC UID / PV UID / CSI 句柄 | `951ecd00-d565-49b0-8e15-98e179858aee` / `04608d4b-bca3-451d-8e7f-4a4d474d0b2d` / `beac3e6f-f601-11f1-ba95-22cb2b6ad838` |
| 退出 / 关闭 / 销毁申请         | `40595442-66f1-484e-bb6d-81484eb61394` / `71537910-7e93-49e0-8d39-1a5b6cbf22d1` / `19a6bedb-e63a-4826-9089-480bd8706a44` |
| 取回 / 只读 Job UID / 领取     | `c8cf0ec9-9197-4046-8918-d0fc7665b581` / `8f4180df-d4d4-4e08-95f6-b47b81a7af3d` / `b7ea8087-e80c-4aa4-83f5-2fe891d3d6cc` |

按[实验步骤](#实验步骤与复跑入口)运行 `TestWorkspaceExitKubernetesBrowser`。可设置 `BENTO_A03_ISSUER_PORT` 复用本轮隔离签发方的回环端口。独立超期样本使用新库并设置 `operationsExit.retrieval.verifyExpiry: true`，其浏览器配置需允许跨越 180 秒保留期。复跑标准联验需要修复此处 Workspace 文案。正式联合验收仍受阻，恢复所需条件为当轮核准的组织 OIDC、授权运营角色、双集群和目标 CSI、工单核验及可实际执行对外交接的组织渠道。

### 独立 180 秒留存样本

另用独立 PostgreSQL 数据库启动浏览器样本。退出操作 `e6db2791-03fa-4559-8521-446b5b950a57` 的原写入端已释放，真实只读 Job 从原卷提取 337 字节并确认清理，取回操作为 `837db0b0-bd64-46cc-86d5-501108f35f3b`。标准浏览器入口保留原文案断言的失败，超期检查经独立浏览器 HTTPS 请求和只读数据库审计完成。

截止时间为 `2026-12-12T08:20:08.796617Z`。16:20:37（北京时间）回读同一退出操作为 `retention_expired`，组织取回渠道消失。新取回授权和领取均返回 `409`，领取无附件，数据库仍只有原取回操作。拒绝审计 `1e29e35f-b5b5-423c-87ac-47aec24f82e4` 为 `eligibility_denied`，且无授权时间。

### 原留存样本的独立销毁与容量回读

在标准入口留下文案失败证据后，对同一已确认释放并已取回的原卷单独完成销毁能力验证。16:25:14–16:25:39（北京时间）读取原销毁操作 `907a007a-5299-4ad7-bebe-5ed43637e9b7` 和确认 `aa5de42e-adb5-4625-b66a-0bec8871f3eb`。原锁保持期间，新取回、原授权重投、再次领取和恢复登录后的原 Workspace 重开均返回 `409`。保留原成功领取及新拒绝审计 `62381b92-1d48-4af6-b0f0-953160dfb91d`。

旧写入端释放确认于 16:10:01.158，原 CSI `DeleteVolume` 成功于 16:25:30.222，观察者于 16:25:36.611 证实后端原卷分配消失。Bento 于 16:25:36.888 确认在线删除。原 PVC 和 PV 对象消失，原卷上的 PDF、历史、附件和配置均进入在线处置范围。处置摘要及同一原操作均回读 `hostpath_allocation_released`。用原确认、原内容和幂等键重投返回 `202` 与同一操作、同一容量确认时间。按原 PV UID 派生的容量键仅有一笔持久记录。备份为 `pending_confirmation`。

原环境入口在恢复登录后的真实会话中仍返回 `401`。对照 Workspace `3d3bd3a8-9584-4006-9d0b-eeb0fe6548b3` 保持原 Pod、PVC 和 PV UID，浏览器原生 DSH WebSocket 未关闭，从原绑定读回 337 字节且 PDF 摘要一致。该独立销毁样本补齐原卷容量及对照证据。标准入口仍须在文案修复后的新样本中复验。

### #134 与 #136 合入后的标准浏览器复验

候选 `a74b573efe6206a387c7abe6b75493d452fe602b` 包含主干 `03d2e653b3c0fdd10b993be1213591ca8556b240`。验证使用新签发方、新数据库和新合成样本，沿用上文组件版本。标准浏览器入口的「保留中」断言保持原样。16:28:21–16:30:24（北京时间），正常处置样本全部 16 项通过。另运行 [文案浏览器回归](../../../scripts/acceptance/disposition-labels-browser.mjs)，用固定接口应答验证 Workspace 保留与到期，以及备份保留、到期处置和待确认的独立显示。

| 标准断言             | 实测                                                                                                                                                                                                                                                                                                                                                          |
| -------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| 退出、保留、授权取回 | 两个原生 DSH WebSocket 均为 `101`，撤权后原连接在 36 ms 内关闭。旧会话、旧票据、旧环境与再次登录分别为 `401`、`404`、`401`、`403`。原写入端释放后，页面显示「保留中」并回读同一退出操作及原截止。只读挂载核对原 PDF、DSH 历史、附件和配置。独立 Runner 清理确认后，运营实际领取同 SHA-256 的 337 字节，传输审计为 `server_write_completed`。                  |
| 锁定、销毁和容量     | 普通成员直接销毁与授权取回均为 `403`。原卷锁定后重开、新取回、原授权重投及再次领取均为 `409`。原 PVC、PV 和后端分配消失，在线删除、CSI 回收和容量均在原销毁操作确认。CSI 删除、容量确认和在线删除确认分别为 16:30:14.521、16:30:20.882、16:30:21.156。运营处置和原操作均返回 `hostpath_allocation_released`。原幂等键重投回到同一操作和时间，持久入账数为一。 |
| 旧入口和对照         | 销毁后原环境及原门户会话均为 `401`。对照保有同一 Workspace、Pod、PVC 和 PV，原 WebSocket 仍可用，经 DSH 原文件读回的大小与摘要均一致。                                                                                                                                                                                                                        |

- 目标 Workspace `b99d2578-596b-4534-8aed-bc11934420b2`，Pod `5588300f-0fa1-481f-b737-a7b08622cab5`。PVC / PV UID 为 `a65f9d7e-2d15-445e-a485-aba3936eefcf` / `ad0e2e94-5767-4b4f-b64d-bfe213138276`，CSI 句柄为 `fdf3ad76-f605-11f1-8e05-22cb2b6ad838`。
- 退出 / 关闭为 `ccf3c812-5414-4cc2-a1ef-eb0f99b9d40b` / `3e0f3447-0679-4c8f-8f9f-1b9ec4fdbddc`。取回 / 领取为 `4809ef33-f545-4800-bac3-430aecf3a7d3` / `c3501925-1426-439b-a4f2-826ef4e8b108`。
- 销毁申请 / 确认 / 操作为 `b4d37e0d-fc1e-42b8-a616-9d00be292ef7` / `9403997a-cca8-4d4b-af5e-50af4bbf4ab6` / `77b9741b-9531-4737-9163-a4f56b8648ab`。对照 Workspace 为 `5555b31b-1f39-422f-881f-83119e5d2b5a`。
- 标准正常处置的浏览器 JSON SHA-256 为 `f7c95de3fff90927c8a93ba857f9a729adefa439e4d5c56ea8be41ee1f18ee6c`。

16:36:12–16:39:45（北京时间），新的 180 秒留存样本通过标准浏览器入口全部 12 项。首次尝试在原生 WebSocket 建立阶段超时，两个 Workspace 均已分配，尚未提交退出。等待原 Pod 就绪后复用本次隔离签发方和原库续跑，保留首次失败证据。续跑使用短留存样本 Workspace `65a49eb2-0327-4700-9854-d0c3909f398a`，退出 `90976fa9-6a21-472f-9acc-619bf0b8294f`。在截止前领取原摘要的 337 字节文件，取回 / 领取为 `10797a5c-9bc1-41e6-9993-9180cafced31` / `571fc7d6-e98d-45f9-bc55-4f116f5f3362`。截止 `2026-12-12T08:39:41.090103Z` 后，同一退出操作与门户显示留存期结束，组织渠道消失，新授权和领取返回 `409`，无附件且没有新增取回操作。审计 `ce7943db-486b-49d1-8d18-ecae20bf1e0e` 为 `eligibility_denied`，无授权时间。对照仍从原绑定读回原摘要。浏览器 JSON SHA-256 为 `b814181496a09040bf1674e574131102168a1bdd8330f6fc040d4cf36e32bd2e`。

两个必测组在隔离环境通过。正式目标联验和真实组织渠道交接仍受阻。运营浏览器的隔离文件传输完成证据保留 `externalHandoff: unconfirmed`。容量确认覆盖 HostPath 原卷分配释放，目标 CSI 的生产容量计量和备份处置使用各自的独立验收。

## 原卷取回后销毁

独立隔离通过。同一退出操作的写入权回收证据、运营取回及领取审计、销毁锁拒绝和原卷在线删除已在同一浏览器运行中串联核对。目标环境、物理容量核算、备份和真实外部交接仍受阻。 [联合实测](BEN-10-01-WORKSPACE-DESTRUCTION-VERIFICATION.md#ben-a03-原卷取回后销毁联验)

## 版本与验证条件

下文指定运行的被测 Bento 源码提交为 [`7b45cf1d78c9`](https://github.com/thundax-lyp/bento/commit/7b45cf1d78c9c43b02dca2e738331871a5805f97)。该次浏览器运行的采集窗口为 2026-12-10 03:51:04.498–03:52:42.859 UTC。其他轮次按各自记录。

## 实验步骤与复跑入口

1. 部署 Bento Server、Agent Sandbox Controller、支持 `ReadWriteOncePod` 的 CSI 和仓库内的 DSH 镜像。隔离 HostPath 的 StorageClass 使用 `volumeBindingMode: Immediate` 和 `reclaimPolicy: Retain`。Provider 取得 PVC/PV UID 后才创建 Sandbox。启用 [可信回执配置](../../../deploy/kubernetes/fence/receipts.yaml)。在节点运行适用的观察器，服务端身份只能读取回执。隔离 K3s HostPath 使用 [节点观察器](../../../apps/bento-server/cmd/hostpath-fence/main.go) 和 [对应权限](../../../deploy/kubernetes/fence/hostpath-isolated.yaml)。
2. 根据 [浏览器示例](../../../scripts/acceptance/ben-a03-exit.example.json)、[绑定观察示例](../../../scripts/acceptance/ben-a02-kubernetes.example.json) 和 [退出取证示例](../../../scripts/acceptance/ben-a03-kubernetes.example.json) 准备外部配置。绑定观察身份可列 Pod 和回执，读取 PVC/PV。数据库观察身份只读退出记录及关闭操作关联。簇内文件校验身份可在专用测试命名空间创建、读取和删除临时 Pod，并读取绑定和 Pod 日志。
3. 门户和沙盒使用同站点的 HTTPS 域名，使原生 DSH 的 Strict Cookie 随首次跳转发送。准备一个不超过 64 KiB 的 PDF，为三名账号设置浏览器配置引用的环境变量。将观察器与本次退出关联，保持回执发布受控，直到脚本已经回读原操作的 `pending_confirmation`。隔离 HostPath 可在 Kubernetes 配置中设置 `isolatedObserverCommand`，命令从标准输入接收持久关闭目标，并在原节点上调用观察器；目标节点提供 CRI 与 CSI 事实。
4. 从仓库根目录运行下列命令。证据路径必须是新文件。

    ```sh
    node scripts/acceptance/ben-a01.mjs --operations-exit "$BENTO_A03_BROWSER_CONFIG" "$BENTO_A03_EVIDENCE"
    ```

5. 本机可通过下列命令使用签名测试 OIDC 和 HTTPS 浏览器入口。它启动实际 Bento handler、Gateway、Kubernetes Provider 和关闭工作器。设置 `BENTO_A03_BROWSER_CONFIG`、`BENTO_A03_EVIDENCE`、`BENTO_AUTH_TEST_DATABASE_URL`、`BENTO_KUBECONFIG`、`BENTO_KUBE_CONTEXT`、`BENTO_STORAGE_CLASS`、`BENTO_DSH_IMAGE` 和浏览器配置引用的只读 DSN。测试身份按[浏览器入口的测试约定](../../../apps/bento-server/internal/server/exit_browser_test.go)配置。该进程应运行在能够直接访问沙盒 Pod IP 的私网中。

    ```sh
    go -C apps/bento-server test -run '^TestWorkspaceExitKubernetesBrowser$' -count=1 -v ./internal/server
    ```

### 容器化 K3s 的 CSI 挂载

HostPath 容器的 `pods` 和 `plugins` 路径需要双向传播。如果 CSI Pod 因 `not a shared mount` 无法启动，在已确认归属的隔离节点容器内部给这两个路径建立独立的 bind mount 并设为 shared。用 `kubectl get csinodes` 确认驱动登记，再完成一个 `ReadWriteOncePod` PVC 的实际挂载检查。操作范围为该节点容器的 mount namespace。

## 验收和清理

核对浏览器证据中的退出操作 ID、关联关闭操作 ID、原 Pod/PVC/PV UID、CSI 卷句柄、回执时间及只读文件 SHA-256。确认旧会话和入口拒绝、WebSocket 实际关闭、运营页显示保留截止与工单渠道，第二位成员的绑定和文件内容仍一致。

簇内文件校验由临时 Pod 校验只读挂载并输出大小和摘要，脚本删除该 Pod。验收过程中保留原卷。归档后只清理当前独立测试栈及其临时资源。授权文件取回与实际销毁属于 BEN-A03 的其他验收场景。

失败时用证据的阶段和原操作定位阻断。第一次退出已撤销成员身份，复跑应使用新的测试数据库或新的专用测试成员和 Workspace，避免沿用待确认的旧操作。

## 2026-12-10 实测结果

隔离 K3s v1.34.1+k3s1、Agent Sandbox v1.0.10、HostPath CSI v1.17.1、PostgreSQL 17、Chromium 158 和 DSH 0.2.2-rc.5 上，八项联合断言通过。签名测试 OIDC 用于身份签发，实际 Bento 通过私网直连沙盒 Pod。

| 检查                       | 观测结果                                                                                      |
| -------------------------- | --------------------------------------------------------------------------------------------- |
| 两成员从门户打开各自的环境 | 两个原生 WebSocket 均返回 101，Workspace 和 PVC/PV 绑定独立。                                 |
| 两成员写入并读回 PDF       | 读回 414 字节，校验摘要与源文件一致。                                                         |
| 运营提交退出并查询同一操作 | 门户显示 `pending_confirmation`。                                                             |
| 原登录与应用连接失效       | 旧会话、旧票据、环境访问和重新登录分别返回 401、404、401、403，原 WebSocket 在 68 ms 内关闭。 |
| 节点观察器确认旧写入端释放 | CRI 停止与原卷 CSI 卸载回执匹配。                                                             |
| 运营刷新退出操作           | 原操作显示 `retained`，保留截止为 `2026-12-10T04:52:24.998182Z`（UTC）。                      |
| 从原卷只读复核             | 原 PVC/PV 仍在，读回 414 字节且摘要一致。                                                     |
| 对照成员继续工作           | 原 Workspace、实例、卷及 PDF 不变，WebSocket 仍返回 101。                                     |

- 退出操作 ID · `cd6ea4ca-a715-4643-a5fa-1b53a843a59c`
- 关闭操作 ID · `57b8d423-0f5a-42fe-88fc-0d447580f954`
- CSI 卷句柄 · `eeb824f4-f44c-11f1-9bcd-62250ea644d3`
- 回执来源 · `k3s-cri/hostpath-csi`
- PDF SHA-256 · `1084f12c2d71821345e66ce02cd9ccd2d3f9e521cd0c3552dfc1c43f73a64e70`

核准双集群、跨副本断连、对外授权取回和销毁的联合验收仍待完成。

## 其他轮次

`caea503` 的隔离 PostgreSQL 回归覆盖首次分配尚未绑定时退出、恢复旧退出记录、拒绝迟到的分配重试，以及晚到绑定确认后先持久化再停止。错卷、尚未就绪或缺少释放凭证时仍待确认，取回渠道保持关闭。这条竞态未在实际 K3s 重放。

2026-12-09，在实际 Bento Server、Keycloak 26.8.2、PostgreSQL 17、隔离 K3s v1.34.1、Agent Sandbox v1.0.10 和 CSI HostPath v1.17.1 上，普通成员和跨来源退出请求被拒且无状态变化。运营人员受理后，被退出成员的两个会话、旧入口票据和重新登录均被拒，另一账号仍可使用 Workspace。相同请求复用同一退出操作，缺少停止回执时保持待确认。`7e5dea0` 的回归还覆盖准入名单变化后重投原退出操作。重新加入的生产场景待 P03 取证。

节点观察器确认原写入端停止及原卷卸载后，运营查询显示保留，原 PVC/PV 和测试文件仍在。45 秒测试保留期到期后隐藏取回渠道，身份继续保持撤销。PostgreSQL 竞态测试和 Gateway WebSocket 测试还覆盖在途重开保持关闭、同进程连接取消及隔离。目标环境的跨副本断连、授权取回交付与销毁仍待验收。 [退出测试](../../../apps/bento-server/internal/workspace/exit_test.go) · [Gateway 测试](../../../apps/bento-server/internal/gateway/gateway_test.go)

## 历史验收记录

- **BEN-A03 退出和取回**。撤权、关闭活动连接、回收写入权并进入保留状态；核对授权范围内交付和到期拒绝。隔离浏览器和 K3s 已联合验证正常退出、原卷保留、运营授权受理和隔离领取。超期拒绝另有隔离证据。目标环境、运营对外交付和相关联合验收仍待完成。

## 2026-12-16 MVP 复核

按 [MVP 两组必测项](../../10-requirements/BENTO-REQUIREMENTS.md#mvp-验收)复核已核准的分项记录。结论为 A03 功能通过。上文预执行的限制仍适用于当时的运行。

1. [退出记录](BEN-09-03-EXIT-RETRIEVAL-VERIFICATION.md)的 30 天配置覆盖活动连接、旧入口、停写和原卷保留。[取回记录](BEN-09-06-OPERATIONS-RETRIEVAL-VERIFICATION.md)按原操作核对工单、路径、字节、领取及拒绝审计，短期样本只证明超期拒绝。两种期限分开判定。
2. [销毁记录](BEN-10-01-WORKSPACE-DESTRUCTION-VERIFICATION.md)的核准 MVP 轮覆盖取回完成后锁定、拒绝重开和取回，双运营轮核对成员申请与确认，在线删除后核对 PVC、PV、CSI 目录、DSH 历史、附件和配置。实测回收 163840 字节，备份状态独立记录，旧入口失效，对照卷同路径内容一致。[角色拒绝](BEN-10-02-DESTRUCTION-BINDING-VERIFICATION.md)覆盖普通成员不能执行销毁。

归档回查以 #171 的退出记录、BEN-09-06 正常交付及超期拒绝记录、#188 的最终销毁记录为准。早期 #185 的部分结果不足以单独判定通过。各轮版本、数据和操作 ID 见对应记录。按同一退出、原卷和销毁锁契约逐项沿用，不将不同工单拼成一次操作。双账号演练不证明两名独立人员执行，生产存储池、组织交接与实际保留周期仍按 P03 验收。
