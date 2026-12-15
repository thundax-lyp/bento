# BEN-10-01 Workspace 销毁联合证据

**BEN-10-01 正常销毁功能验收通过。生产 BEN-P03 仍受阻。** 按用户确认的分项验收口径，依据[正常销毁与 A03](../../10-requirements/BENTO-REQUIREMENTS.md#ben-10-workspace-销毁)核对功能，按[生产清单](../KUBERNETES-PRODUCTION-CHECKLIST.md#k8s-p07-撤权退出取回与销毁)独立评估生产准入。以下各轮分别记录实际版本，未将不同环境拼作同一次运行。

## 2026-12-15 正常销毁功能验收结论

| 必测行为               | 取证及判定                                                                                                                                                                                                     |
| ---------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| 申请、授权、停写与锁定 | [核准 MVP](#ben-10-01-核准-mvp-在线销毁)涵盖取回完成、只读任务退出、锁定后拒绝重开和取回。[B 线双账号](#2026-12-15-b-线双运营账号与异机副本)验证成员执行 403、确认人自行执行 409、另一运营账号受理后立即锁定。 |
| 原卷与 DSH 数据        | 双机归档删除前核实文件、历史、附件、配置。在线处置后原 PVC、PV、CSI 目录消失，旧入口与重开均 401。原绑定、写入释放、在线删除、容量及备份回执可按操作追溯。                                                     |
| 容量与备份             | 物理回收自动确认 163,840 字节。链路中断时到期仍待确认，补传签名后自动记录备份处置。两端重新恢复均拒绝登录且无目标卷可导入。                                                                                    |
| 对照和脱敏审计         | 在线销毁后和两端备份到期后，对照均可从原路径读取相同字节。下列审计只输出数量、布尔值、时间和字节数。                                                                                                           |

**到期后复核。** checkout `1ad85101993882fbd3e93260dba8c7e52244e14a`，与 `5418afe` 的服务和恢复代码无差异。沿用 B 线 recycle83 两个 Ready 副本及下节业务操作，未再次触发销毁。实测服务镜像同下节，原生 DSH 镜像 `sha256:c8be2864497633a8e96f56f1da4200bfffd2698652c0c8726e095bef0bdf8f6d`。两端工作器 SHA-256 均为 `09ce5adf942263a2572a36c6d7c37586be463ffdbaa97f1a9cd7e966848f1017`。

1. 06:01:52 UTC 从运营账号经 OIDC 查询原操作和 Workspace disposition。两处均返回同一操作、confirmed、163840、expired_disposed、05:37:51.421Z。按 Workspace 关联关闭、申请、确认、销毁和备份表，核对只有一条成功关联、三者身份不同、申请至释放至确认至受理至在线删除至备份处置顺序正确、确认未过期、关闭与确认的卷及绑定完全相同。受限日志 audit-final.log 摘录如下。
2. 在专用沙盒核对原卷句柄目录不存在，PV 仅余对照卷。06:02:13 UTC 对照账号原生 DSH 返回 101，06:02:22 从原路径 `/workspace/b1001-member8.pdf` 读回 10,674 字节，与源文件逐字节相同，摘要同下节。此处读回的是持续在线的对照卷。
3. 两端按下节 drill 命令复跑。源端首次遇到定时器持锁，正常释放后重试成功。两端均为 disposed=true、loginBlocked=true、restoredBindings=1、eligibleVolumes=0。在独立禁网合成库另取一份历史绑定，暂时移出对应重开证明，恢复报 `Missing trusted reopen for replica binding`，恢复库数为零。放回证明后再次演练仍无卷可导入。未改动业务清册。

```text
1|t|t|t|2026-12-15 05:34:40.814183+00|163840|2026-12-15 05:37:51.421+00
postcheck.log SHA256 5e1c6e350e113cd28254c434ac1fbec313aee47fdb348e30b294a59777d2d474
audit-final.log SHA256 02db85edfcd3d05916e531d066d1c8e00d5f62e8eb70bc726b42e9f379fa991e
server-final.log SHA256 dd03c9685a5b9256df7ac24512f6c113435b2a3557127aabc27a9041172dc3de
```

**生产边界。** B 线 HostPath 的实测容量不外推至未经核准的目标存储池。两个账号由同一验收人员操作。短期处置、单卷恢复和在线对照读回均不能代替生产清单要求的不同人员执行、核准的 30 天备份保留及配对恢复后对照卷的浏览器读回。生产规模、故障域、可信记录连续性、RTO 和 RPO 仍按 P03 单独验收。

## 2026-12-15 B 线双运营账号与异机副本

**范围。** 用户指定 B 线服务器 Docker 与本机 Docker 联验。基线 `ae6d68e` 加本分支变更，recycle83 两个服务副本启用 `BENTO_DESTRUCTION_TWO_OPERATORS=true`，镜像 `sha256:e3e1fb0d928f76837a7c28f60ba77c0dc22fddd2956fc0c0cff0a43aced99662`，进程文件 SHA-256 `cc6d1fd91c031a91182bca5a47117907d46eb9768a0eabc95dff08695118144a`。源端工作器 SHA-256 `808ad64df4de97a9e63b557807374c2a6bbc210b56dac20fca8d6830b98a18f6`。本机 PostgreSQL 17.12 arm64、Node 24.19，容器网络 none。两侧独立清册与密钥。仅 B 线合成身份和 180 秒到期策略。

**复跑。** 使用新合成成员和空卷，按下节准备源端定时器。禁网容器的 /dual 放置 recovery 模块、空 bento 业务库结构及准入配置。首次以 postgres 和 `BENTO_BACKUP_REPLICA=true` 执行 `node standing-backup.mjs init`。只将 public.pem 的文本和合成成员 ID 以 publicKey、member 两字段写入源端 authority/replica.json。运行[同步服务](../../../scripts/recovery/standing-relay.mjs)，指定 BENTO_BACKUP_SSH_HOST、BENTO_BACKUP_SOURCE_DIR、BENTO_BACKUP_CONTAINER 和独立 BENTO_BACKUP_SSH_CONFIG。仅中断该 SSH 配置，保留业务入口。第一次中断覆盖退出，重连核对归档摘要，第二次从 sealed 持续到到期后。两端分别运行 `node standing-backup.mjs drill <关闭操作 ID>`，本机保持副本环境变量。复跑须换新身份、关闭操作和归档，不能重置已有清册。

**实测摘录（UTC）。** 工作区 `13f0711b-33b4-4794-b541-675915fd7645`，关闭操作 `bde5accf-4c81-42bc-9160-1bbbb57a5c5f`，销毁操作 `c975ec82-3ce1-4525-b5f4-733d7ed430d0`。

- 浏览器经 OIDC 登录，目标和对照 DSH 均为 101。目标 PDF 10,674 字节，历史、附件和配置均命中本轮标记摘要前缀 `8d860cee2e13`。成员直接销毁 403。05:34:41 退出结果 retained、writeReleased=true。链路恢复后 05:34:57 copied，两侧 tar SHA-256 `22a5a8b51d42733dfe741bea3994a393a0a8352fd0a7688a4de112a2d0e04587`、平台备份 `0658e125606520a9d4c469b274ba8fb35e8fd80152abe7641f03f90129b610b5` 一致。
- operator 确认后自行执行返回 409，仍为 retained。member7 执行成功。05:35:03 锁定，重开 401。05:35:25 自动回收 163,840 字节，在线删除、存储回收及容量均 confirmed，重放返回原操作。旧入口与重开均为 401。对照在线读回和独立 tar 解包的 SHA-256 均为 `70ae2620e8b87c38584188d7e884d9507e671df07e6f316b27a9e1a1d0d20ab2`。
- 05:35:29 sealed，断开同步。到期前本机实际恢复一条绑定，重放销毁记录后 loginBlocked=true、eligibleVolumes=0、disposed=false。对照文件单独解包，仅验证读回能力。

- 05:37:45.499 到期。05:37:47 业务返回 pending_confirmation。本机 05:37:49 disposed。源端 05:37:51、05:37:59、05:38:06 均报 Backup pending ENOENT。05:38:00 两端仅余 manifest.json 和 platform.dump，目标 tar 均已删除。恢复链路后 05:38:13 acknowledged，05:38:21 定时器记录 disposedArchives=1，05:38:22 业务返回 expired_disposed，backupDisposedAt=05:37:51.421Z。两端到期后独立演练均返回以下结果。临时执行账号已降回普通成员。

```json
{
    "operation": "c975ec82-3ce1-4525-b5f4-733d7ed430d0",
    "disposed": true,
    "loginBlocked": true,
    "restoredBindings": 1,
    "eligibleVolumes": 0,
    "archive": "e8a20bad-f848-11f1-afde-5691e3330502"
}
```

**历史绑定补验。** 审查后工作器更新至 SHA-256 `76dd6be28ebf75df5b2d28ac27a8b23defc0bd81115bb3c67cb37857dd8ae387`。源端从真实关闭 `21a12a5f-7dbf-4d3b-a3c1-e01fbc0a12ad`、重开、退出及销毁 `81a7823b-f3fe-49dc-a5e4-39339955bcb9` 记录提取证明。禁网副本独立核验后生成三条重放语句，缺证明和换卷均被拒绝。源端旧版本及本机本轮版本重新演练均为 loginBlocked=true、eligibleVolumes=0。旧版本早已到期，仅验证历史证明传递和重放，未重新复制已删除内容。

**多版本隔离复验。** 工作器 SHA-256 `09ce5adf942263a2572a36c6d7c37586be463ffdbaa97f1a9cd7e966848f1017`。另建禁网 PostgreSQL 实例，以对照文件构造两份历史绑定和一份最终绑定。只提交首份证明，全量对账及旧流程的下一次查询均因缺另一份证明失败。改用只读状态查询后可登记第二份证明，三个版本进入保留期。180 秒自然到期，05:52:30 返回 disposedArchives=3，三份签名回执、一条操作处置记录、残余 tar 数为零。此项使用合成绑定，未计为三次真实退出。

**边界。** B 线实测通过。断开的是备份链路，源端业务继续运行。同步服务限定小型合成归档（tar ≤ 16 MiB）。同一验收人员操作两个独立账号。P03 仍需生产存储池计量、组织内两位授权人员及真实保留周期和灾备环境的恢复证据。

## 2026-12-15 B 线常驻备份到期与恢复隔离

**原因。** 原常驻数据库的 workspace_destruction_backup 为零行。销毁工作器只确认在线删除和容量，常驻环境没有运行受控备份登记与处置对账，业务查询因缺少介质证据保持 pending_confirmation。原有两次操作对应的 Workspace 早于本轮清册登记，均不补录、不推定已处置。

**版本与环境。** 用户指定 B 线常驻验收，沿用下节专用域、四个 Ready 服务副本及相同镜像，基线 fc9cd25。备份代码 `a4bd821a79a91a70b053fdf97a15e8475ef42570`，Node 24.14.1，[工作器](../../../scripts/recovery/standing-backup.mjs) SHA-256 `45aad94572469c7221905bce5357cfacd4c28a0047214184f7d367daa2199459`。在独立合成账号环境启用[用户级定时器](../../../deploy/kubernetes/acceptance/ben-10-01/bento-b-backup.timer)及[服务](../../../deploy/kubernetes/acceptance/ben-10-01/bento-b-backup.service)，用户退出后继续运行。每轮结束 5 秒后重查，按数据库时钟保留 180 秒。该期限仅用于 B 线备份，不改变退出保留策略和业务超时。

**复跑和判据。**

1. 在本线专用数据库和空介质首次登记清册。复跑沿用现有登记、密钥与锚点。新合成成员、对照成员与运营经 OIDC 登录，通过原生 DSH 写入 PDF、历史、附件与主题配置。成员直接销毁应拒绝，申请应成功。运营退出后应确认停止和写入权回收。等待常驻任务自动归档，再由运营确认销毁。浏览器脚本只执行业务操作与查询，没有发起备份、TRIM、手动处置或写回执。
2. 工作器以关闭操作为版本，在归档前后核对原卷和停写状态。在线删除后独立核对签名清册及原操作绑定。业务查询应先显示 retained 和期限。到期后无有效回执时应保持 pending_confirmation。归档删除、介质缺失核对与签名回执完成后才允许 expired_disposed。
3. 在专用备份目录对同一版本到期前后分别运行 `node standing-backup.mjs drill <close_id>`。校验签名、转储与归档或缺失回执，在独立临时库 pg_restore 数据库结构，从签名清单恢复原绑定，加载[恢复登录保护](../../../scripts/recovery/replay-guard.sql)。从可信源库读取原销毁申请、确认与操作，使用[共享回放逻辑](../../../scripts/recovery/destruction-replay.mjs)核对成员和原卷。回放后候选卷须由 1 降为 0，登录写入应被拒绝，会话数须为零。禁止发布演练库或导入已销毁卷，完成后删除临时库。

**实际结果，时间为 UTC。**

- 首轮操作 `756e6bcc-3a2c-4f72-9fc9-05754c01d055`。按表导出缺少分配准入触发器依赖，第一次 pg_restore 失败。恢复时从可信源库补齐函数，后续改为导出 public 结构。业务查询 04:40:16 retained，04:42:38 pending_confirmation，04:42:42.640 完成处置，04:42:42.865 读回 expired_disposed。到期前后恢复均拒绝登录，可恢复卷均为零。
- 新卷复验操作 `f546bc79-a247-445f-a03d-b4f17136a5c0`，版本 `4ce30a2d-0cfa-458c-8246-d56cb11802c6`。04:42:29 停写，04:42:34 自动捕获，使用含触发器函数的完整 public 结构，无需从源库补函数。卷归档摘要 `0b4de740491540373b0c0a724b7bdf27f908c30ce64ac5e7d6d501e4641731b9`。解压历史与附件、配置的同一标记摘要前缀均为 956095aa0345。PDF 与对照读回的 10,674 字节文件哈希一致。
- 两轮成员直接销毁 403，锁定期间重开、旧入口及再次打开均为 401。原 PVC、PV、卷目录均消失。在线删除和容量分别确认，两轮各自动计入 163,840 字节，重放沿用原操作。第二轮 04:43:14 读回 retained，期限 04:45:34.061。到期前恢复验证已通过。

- 第二轮 04:45:35 读回 pending_confirmation。04:45:39.274 签名回执确认，04:45:41 读回 expired_disposed。两版原卷归档及处置中间文件均不存在，仅保留签名清单和结构转储。两轮共四次恢复均回放原销毁操作，登录被拒绝，可恢复卷为零，临时库残留为零。原环境绑定未变。

**证据与范围。** 本线 `evidence/ben1001-backup-a4bd821/` 执行 `sha256sum -c SHA256SUMS`，清单摘要 `c1a5e96b7858d248c369227f3c7b0146c9ecc7fa9be8a6bfd92b452758506221`。见 REPLAY.md、backup.log、backup2.log、timer.log、second-content.log、receipts.log、remaining.log、final-db.log 及两轮 retained、disposed 日志。常驻短期处置和单卷恢复隔离通过。依赖可信源库和本机受控目录，不含源库丢失、整站切换、生产介质、历史未登记副本或备份捕获前已删除的卷。后两类缺少证据时保持待确认。P03 仍须生产存储池计量、生产保留期限及恢复实证和双人授权。

### 常驻任务中断恢复复验

PR #181 审阅发现，捕获中断后仅凭版本键跳过重试，会让未完成清册阻塞后续任务。`014a13d2084b7924e473e7c72c5a4fa065ada2c9` 将 Workspace 归属提前写入签名清册。下轮先核验锚点，隔离未封口字节，按实际停写状态重新捕获。隔离记录未核清时该卷不能确认，其他卷可独立对账。两次非空中断后停止该卷自动重试。缺少归属的历史中断或残留进程锁由介质负责人核查，禁止直接清空。工作器 SHA-256 `4f15852271a02523af1e44e4d694ec18d1439f2d323c78f8b6b3f25ad11cba97`。本地和 B 线运行 retention.test.mjs 验证中断字节保留、原目标阻断、重新捕获及独立处置。本项故障注入仅在临时目录执行。

常驻复验沿用已部署 DSH 及小 PDF，操作 `b4f54ad3-3984-4fd9-973f-9352fb7dd762`，04:52:10 捕获。原生历史、附件、配置标记摘要前缀均为 032f0fee5a67。04:52:49 在线删除并自动确认 163,840 字节。04:52:54 定时器已登记 retained，旧隔离脚本轮询要求仍为 pending_confirmation，触发断言中止。保留失败日志，重新登录并按原操作只读续验，04:53:26 读回 retained 与正确期限，旧入口 401。复跑常驻场景须按原操作、清册期限与回执核对实际状态，允许在首次读回前已经登记保留，不要求观察到每个瞬态。第三轮未重放销毁请求，幂等性沿用前两轮。

对照 PDF 读回哈希不变。04:55:10.464 到期，04:55:10.734 读回 pending_confirmation，04:55:14.778 完成处置，04:55:16.850 读回 expired_disposed。到期前后临时恢复均拒绝登录、可恢复卷为零。无剩余卷归档或临时库。证据目录 `evidence/ben1001-backup-014a13d/`，SHA256SUMS 摘要 `693ab379916f92abefef825b551ddb51ec84c299361dae55d251b9207ad784e5`，见 retry.log、backup3.log、continued.log、timer.log、retained.log、disposed.log 与 receipt.log。

### 重开前后同卷两版备份复验

`6102602215102441357a271a331569dc5b5772ee` 修复历史归档仍要求最终实例和绑定版本完全相等的问题。工作器 SHA-256 `1795554a44a0334ba09418fa243bb218e7f7e1dcc1d4264cff83977a6e74874a`。对旧版本，必须由可信源库证明原关闭已回收写入权、原退出已恢复使用、对应重开成功、同一成员和分配始终使用原卷，并核对最终销毁操作和确认绑定。缺少证明、证明不唯一、错成员或卷等反例在本地和 B 线通过回归。

新成员写入 PDF、历史、附件和配置，退出后生成第一份归档。运营恢复原身份返回 200。正常重开在原时限内取得原生 DSH 101，实例和版本已改变，PVC/PV 不变，原 PDF 哈希不变。提交申请、直接销毁被拒绝 403、再次退出，常驻任务生成第二份归档。运营销毁操作 `81a7823b-f3fe-49dc-a5e4-39339955bcb9`，重放未创建新操作。锁定后重开、旧入口均 401，对照文件不变。原卷自动回收 180,224 字节。业务轮询按在线删除状态、原操作和有效保留期限核验，未延长超时。

第一版 05:02:52.407 到期、05:02:59.153 处置。此时只剩第二版，业务重新显示 retained。第二版 05:04:06.378 到期、05:04:13.212 处置。两份签名回执均绑定同一销毁操作，05:04:13.920 读回 expired_disposed。两版均在、仅剩一版、两版均已处置三个阶段各对两个版本执行恢复，共六次均拒绝登录，可恢复卷为零。归档与临时库残留为零。证据目录 `evidence/ben1001-backup-6102602/`，SHA256SUMS 摘要 `054b9fd2783b429902d462c35ce95bd5f891d546cdde9ff8b0d478ae00bd3782`，见 rejoin.log、lineage.log、initial.log、timer.log、retained.log、mixed.log 与 disposed.log。

## 2026-12-15 B 线常驻业务入口复验

**结论与版本。** 用户指定的 B 线常驻环境通过在线销毁与物理回执复验。基线从 999ebad 快进至 f8cf473，实测源码对应 `0fd44b03e6850c8f0b832854ae500ebd2b635add`。Go 1.25.3、linux/amd64，平台原服务与专用服务各两副本，运行文件 SHA-256 `0790d995dc362a2d44c830204f10f3264eea69e0b018a2bcde21192718dcb4ba`，镜像 `sha256:74f134fce8123a59fe598732d593404f8f8b3e412b18c63beb5f661e44fff17e`。观察与回收服务镜像 `sha256:28f64450b34e5ef2987b999e7d6275745fe9474d0a08692a9df8eec71c4ec91f`，DSH `sha256:c8be2864497633a8e96f56f1da4200bfffd2698652c0c8726e095bef0bdf8f6d`。原账号绑定、健康和 Provider 配置复核通过。

**前置。** 依照[常驻配置](../../../deploy/kubernetes/acceptance/ben-10-01/standing.env.example)在专用两副本开启物理计量。K3s v1.34.1+k3s1、OverlayFS、HostPath CSI 1.17.1、RWOP 1 GiB、fuse2fs 1.47.4 专用 4 GiB 镜像。独立 PostgreSQL 17 与 Keycloak 26.8.2。[停止与容量观察服务](../../../deploy/kubernetes/acceptance/ben-10-01/observers.yaml)及[回收服务](../../../deploy/kubernetes/hostpath/reclaim.yaml)常驻。原域无独占镜像，保持原配置。复跑使用新合成成员、运营与对照账号，门户和应用域的 443、18083 均路由至 B 线入口。浏览器经 OIDC 登录，调用正常 HTTPS 业务接口和原生 DSH。取证端只读，无夹具 TRIM、回执注入或改库。

**故障与恢复。** 首轮操作 `34410321-8fca-43ef-93c0-d482b8d9abb0` 在 120 秒内未取得容量确认。镜像从 69,632,000 降至 69,459,968 字节，释放量含额外两个旧空闲块，原逻辑要求净差恰等于原卷分配量。修复后逐块验证原卷完整释放、CSI 状态块保留及净下降下限，单独排除额外块。观察服务重启后沿用原基线与 CSI 事件自动完成，运营读回 confirmed、163,840 字节。未延长超时。

**新卷复验，时间为 UTC。**

1. 原生 DSH 写入 PDF、历史、附件、配置，删除前核对文件哈希。成员直接销毁返回 403，申请 `b16ef8a0-fffc-4375-a9b8-20bb659672be` 登记成功。运营退出后停止和写入权回收均为真，保留原卷。运营确认 workspace_and_dsh、retain_separately。04:22:41 读回 destruction_locked、pending_confirmation，重开 401。
2. 操作 `6cd1764f-40d0-4dbe-836a-a580663936f3` 对应 PV UID `6a3b61f2-5415-4827-bc93-83006eabe3e4`。04:22:55 采集基线，04:22:59 CSI 完成删除，节点自动回收，04:23:02 生成物理证据。宿主同一 inode 61672330 的分配从 69,664,768 降至 69,492,736 字节。独立 FIEMAP 验证 17,007 → 16,965 块，原卷 40 个 4 KiB 块全部消失，状态块 8744 保留，额外块 8803、8804 排除。
3. 04:23:06 业务查询 succeeded，在线删除、存储回收及 capacityRecovery 均为 confirmed，依据 hostpath_allocation_released，确认 163,840 字节。原 PVC、PV 和卷目录消失。重放返回同一操作，脱敏审计核对申请人、确认人、执行人、时间与唯一回执键。旧入口与再打开均 401。对照账号读回 10,674 字节，SHA-256 `70ae2620e8b87c38584188d7e884d9507e671df07e6f316b27a9e1a1d0d20ab2` 不变。
4. 备份独立保持 pending_confirmation。仅证明本线专用镜像的宿主分配释放。P03 仍需生产存储负责人提供核准存储池计量、备份负责人提供保留到期与恢复验证、运营提供双人授权证据。

**取证。** B 线 `evidence/ben1001-standing-0790d99/` 的 SHA256SUMS 摘要为 `336f00ce1ab7bf9c49832e54e459df0e92c80ffa1067d5a22a9a026ad530b717`。执行 `sha256sum -c SHA256SUMS`，进入 final 执行 `node ../verify.mjs`。formal.log、hashes、fence.log、audit.log、observer.log、reclaim.log、csi.log、receipts.jsonl、persisted.log、host.log、pre.map 和 post.map 可交叉核验。恢复时仅替换合成测试身份与卷，保留对照数据、常驻服务和证据。

## 2026-12-15 B 线物理回执自动确认

**范围及入口。** 基线 `999ebadadba76a5d816179e4c1e984a46a79be6d` 加本地任务分支。沿用下节的 K3s、OverlayFS、原生 DSH、HostPath CSI 与节点回收服务。[联合测试](../../../apps/bento-server/internal/workspace/destruction_kubernetes_test.go)直接编译仓库代码，使用独立 PostgreSQL、真实 PVC/PV、HTTPS 测试服务和正常销毁工作器。未加载 Go overlay、`probe.mjs` 或手工 TRIM。未向测试程序注入容量或 CSI 回执。两轮均保持原 360 秒上限。测试仅准备合成账号与数据、调用业务接口并取证。备份处置不在本轮重测范围。

**配置与判据。** 在所有参与销毁的实例启用 `BENTO_HOSTPATH_PHYSICAL_RECOVERY=true`。使用独立存储身份运行[观察服务](../../../apps/bento-server/cmd/hostpath-destruction/main.go)，设置 `BENTO_HOSTPATH_IMAGE` 指向已核对绑定关系的专用宿主镜像，使用 kubectl、debugfs 和镜像只读访问。[权限清单](../../../deploy/kubernetes/hostpath/meter-access.yaml)通过服务端试运行。实测使用等价的隔离角色，观察者不能删除 PVC，Provider 与删除者均不能创建回执。观察者在本轮作为独立宿主进程运行，[systemd 单元](../../../deploy/kubernetes/hostpath/bento-hostpath-meter.service)未在常驻环境安装。

[销毁工作器](../../../apps/bento-server/internal/environment/destruction.go)在停写和绑定核验后登记计量请求，未取得原卷物理分配基线时不得提交 PVC 删除。[独立观察者](../../../apps/bento-server/internal/environment/hostpath_image.go)按原操作、PV UID、句柄和提交窗口创建不可变的基线、CSI 和物理释放三份回执。删除后须核验同一设备及 inode、目标块空洞、CSI 状态块复用和宿主净分配差额。[回执校验](../../../apps/bento-server/internal/environment/hostpath_meter.go)匹配 CSI 事件、基线摘要和时间顺序后，业务按原 PV UID 唯一入账。`capacityRecoveryBasis` 为 `hostpath_allocation_released`，物理计量模式通过 `capacityRecoveredBytes` 返回实际字节数。

| 北京时间             | 正常回收                               | 延迟回收                               |
| -------------------- | -------------------------------------- | -------------------------------------- |
| 操作                 | `cf8d13d7-b911-4c78-b670-4cc40898142c` | `f782cd38-a826-4fbf-b00a-4e986ecc5e67` |
| PV UID               | `1d251910-06c5-4a65-a765-cd0fe4f90e96` | `dce206fd-6e75-4255-ae72-75caf529a942` |
| CSI 成功             | 11:55:26.797                           | 11:58:49.407                           |
| 宿主分配降幅         | 77,856,768 → 69,394,432 B              | 77,860,864 → 69,398,528 B              |
| 物理释放回执时间     | 11:55:30.006                           | 11:59:03.540                           |
| HTTPS 容量状态       | `pending_confirmation` → `confirmed`   | `pending_confirmation` → `confirmed`   |
| 实际释放与接口字节数 | 8,462,336                              | 8,462,336                              |

**反例与复核。** 正常轮用时 170.66 秒通过，延迟轮用时 150.83 秒通过。延迟轮在新命名空间和新卷上增加块大小、基线位图与既有计量标记校验。11:58:23 暂停专用节点回收服务。11:58:55 至 11:59:02 已确认 CSI，宿主仍占用 152,072 个扇区，HTTPS 连续返回容量待确认，未返回回收字节及时间。恢复标签后节点服务自行回收，11:59:03 宿主占用降至 135,544 个扇区。观察者生成物理回执，工作器随后自动确认。CSI 同句柄重报成功、观察服务重启后，三份不可变证据和单条入账记录均未改变。独立 FIEMAP 核对每轮净释放 2,066 块，保留映射的宿主地址未改变。正常轮 CSI 状态块从 8744 移到 8743，延迟轮保持 8743。

**复跑与界限。** 受控归档 `evidence/ben1001-receipts-999ebad/` 下的 `REPLAY.md`、`normal/`、`delayed/` 保存步骤、二进制摘要、工作器与观察日志、宿主映射、三份回执、数据库读回和独立校验脚本。适用范围为独占 Linux 稀疏镜像、4 KiB ext4 块、镜像不超过 4 GiB、CSI 单块状态文件、无并发干扰的计量窗口。遇到不支持的布局、映射不符或净额不符保持待确认。未覆盖生产存储池、副本、快照、备份恢复和双人授权。下节的待确认记录是接入物理回执前的历史结果。

## 2026-12-15 B 线正常销毁后自动回收（接入物理回执前）

**范围。** B 线独占 HostPath CSI 在正常 `DeleteVolume` 后自动释放宿主分配。服务端及 DSH 版本沿用下节。基线 `999ebadadba76a5d816179e4c1e984a46a79be6d` 加本地[节点回收服务](../../../apps/bento-server/cmd/hostpath-reclaim/main_linux_amd64.go)、[构建文件](../../../deploy/kubernetes/hostpath/reclaim.Dockerfile)和 [DaemonSet](../../../deploy/kubernetes/hostpath/reclaim.yaml)。K3s v1.34.1+k3s1 使用 OverlayFS，回收服务镜像 ID 为 `sha256:795fe4e94839d3e404bb87142462e13b852795bb547948c24bf51310a590793c`。仅在标记的 Linux amd64 专用节点运行，禁用服务账号令牌、移除全部 Linux capabilities。通过打开目录的挂载 ID、文件系统类型、源与路径核验目标。节点每秒检查 CSI 根目录修改时间，目录删除或状态替换后对专用文件系统发出 FITRIM。失败 5 秒后重试，启动及每 5 分钟补偿。服务按文件系统回收，不依据卷名调用删除，不向业务接口写入容量确认。

**停机补偿。** 预检时已退出独立启动的服务进程。停用 DaemonSet，在空节点写入再删除 8 MiB 随机数据，宿主占用从 135,400 增至 151,792 个扇区。重新启用服务后自动回到 135,400。正式复验使用新建卷，期间同一回收 Pod 持续运行。计量探针已移除 TRIM。历史日志字段 `trimmed` 和 `replay` 在本轮仅表示再次采样。

**原卷。** 操作 `201d7972-a4f5-4388-909b-476c1d793b77`，PV UID `38f4a8ef-e41c-44e4-a1f7-892926b2de4e`，CSI 句柄 `9fbee37b-f839-11f1-8ee9-32be2d16cc10`。北京时间 11:44:06.771221 CSI 返回成功，11:44:07.022091 节点记录回收完成，日志间隔约 251 毫秒。11:44:07 独立宿主采样已确认同一 inode 61611955 从 152,064 降到 135,536 个 512 B 扇区。11:44:24.837 取得业务观察回执，随后测试首次删除后采样已是回收后的值，重复采样不变。

| 项目             | 正常销毁前 | 自动回收后 |
| ---------------- | ---------: | ---------: |
| 宿主实际分配字节 | 77,856,768 | 69,394,432 |
| 4 KiB 映射块     |     19,007 |     16,941 |
| CSI 状态文件块号 |       8744 |       8743 |

**物理核算。** 宿主净释放 **8,462,336 B**。独立比对 FIEMAP 与签名清单，原卷 2,066 个块中 2,065 个变为空洞，包含随机文件的全部 2,048 个块。原卷的 8743 号块被 CSI 状态文件复用，旧状态块 8744 释放。剩余 16,941 个映射的物理地址均未改变。仅对该专用镜像在宿主 ext4 上的实际分配作结论。生产 RBD、快照及副本计量、备份恢复和双人授权仍待核准。

**联合结果。** `TestDestructionWorkerKubernetesHTTP` 在原 360 秒上限内用时 **259.90 秒通过**。已销毁卷的文件、历史、附件及配置未出现在新卷，保留卷在更换写入端后读回原文件。短期、长期备份分别于 11:46:42.844 和 11:47:12.981 取得处置回执。HTTPS 确认 `expired_disposed` 与在线删除。11:47:21 复查归档已清空，对照账号仍读回 `control-proof`，回收 Pod 未重启。宿主回收早于两份备份处置。接口中的 `capacityRecovery` 仍为 `pending_confirmation`，未用测试测量替代生产计量回执。

**复跑。** B 线 `config/ben-10-01/auto-999ebad/REPLAY.md` 记录启动与取证方式，配置不包含 fstrim 工具。受控归档 `evidence/ben1001-auto-999ebad/` 包括构建及部署日志、`restart.log`、`csi.log`、`daemon.log`、`host.log`、`pre.map`、`post.map`、`offsets.json`、`independent.log`、`joint.log` 和摘要。旧版手工回收只保留为下节对照。

## 2026-12-15 B 线宿主分配回收复验（历史主动 TRIM）

**原因与对照。** 原卷的 ext4 位于稀疏镜像内。释放内部块后，宿主仍为镜像对应偏移分配空间。独占节点上分别用 fuse2fs 1.47.0 和 1.47.4 挂载两份新建的 256 MiB ext4 镜像。写入再删除 8 MiB 随机文件，两者均恢复了内部空闲块，但宿主分配均停在 49,648 个 512 B 扇区。1.47.0 执行 TRIM 返回不支持 discard。改用 [e2fsprogs 1.47.4 的 FITRIM 实现](https://github.com/tytso/e2fsprogs/blob/v1.47.4/misc/fuse2fs.c) 后显式执行 TRIM，分配降至 33,144 个扇区。这轮还释放了初始空闲块，不能直接用差值计量原卷。

**修复及口径。** 仅在 B 线独占物理计量夹具使用 fuse2fs 1.47.4 和 libfuse3 3.14.0。将宿主专用 4 GiB 稀疏文件绑定到节点内的 `/tmp/test.ext4`，仅在节点内挂载到 `/var/lib/csi-hostpath-data`。先确认容器、文件、挂载身份，再对该挂载做基线 TRIM。原卷停写后，记录宿主文件分配扇区、FIEMAP 区间、原卷与 CSI 状态文件的 ext4 块号。原卷删除及 CSI 回执确认后，先测未回收状态，再执行 TRIM 和重放。使用[宿主分配探针](../../../scripts/acceptance/ben-10-01-b-capacity.mjs)核验释放偏移、宿主净分配量与重放结果。判据不使用镜像逻辑长度、TRIM 输出的扫描字节数或共享宿主的全局空闲量。

**首次偏差。** 首次编译混用了 FUSE 2 头文件与 FUSE 3 库，挂载失败，改用匹配的 FUSE 3 头文件重新编译。首轮联合测试未通过块数核对。短符号链接内联存储，直接解析其 inode 得到 11 个无效块号。CSI 替换 `state.json` 时还复用了原卷的目录块。复验只采集有实际分配的条目，逐项核对扇区数与块数，并将状态文件原块和新块一起核对。不得把仍在使用的块算作释放。

**复验条件。** 沿用下节的提交、原生 DSH、K3s、CSI、单节点与隔离身份配置，换用新库、新命名空间和新卷。原测试计时上限仍为 360 秒。独占夹具的 Go overlay 在原卷另写入 8 MiB 随机文件，测试二进制 SHA-256 为 `e91a3dd9a9530ab299cd5e2758d39cef96cded096c6f4b2125d87577e4ab6804`。探针 SHA-256 为 `7ecebd53dd33afcae220f58b073f47317997cd21a2b8c0f94ab0795a2817f9f5`。本轮以宿主 ext4 对镜像文件的实际块分配为边界。

北京时间 11:30:10 原写入端已停止并解绑。操作 `1d7cd815-de26-419e-838d-fa5cc991f4ad` 的 PV UID 为 `cbb81381-50ea-4c3b-8a7c-6a34fe1f2c1b`，CSI 句柄为 `b96e0207-f837-11f1-9d38-3e8053dc27a9`。11:30:27.215 收到 DeleteVolume 成功，随后同句柄再次返回成功。原卷只计量一次。

| 阶段                   | 镜像内部空闲块 | 宿主分配字节 |
| ---------------------- | -------------: | -----------: |
| 原卷停写，基线 TRIM 后 |      1,009,553 |   77,856,768 |
| 原卷删除，尚未 TRIM    |      1,011,619 |   77,856,768 |
| 执行 TRIM              |       未另采集 |   69,394,432 |
| 重复 TRIM              |       未另采集 |   69,394,432 |

宿主同一 inode 的 `st_blocks` 从 152,064 降至 135,536，每单位 512 B，净释放 **8,462,336 B（8 MiB + 72 KiB）**。独立 `filefrag -v -b4096` 比对显示，镜像映射块从 19,007 个降到 16,941 个。消失的 2,066 个偏移与原卷块集合完全一致，含随机文件的 2,048 个块。其余映射的物理地址均未改变，CSI 状态文件前后都在 8743 号块。对照卷占用 57,344 B 不变，读回 `control-proof`。本轮验证宿主可以重用这些块，未验证 SSD 内部擦除、生产存储池的副本或快照回收。TRIM 由 B 线验收夹具执行，产品不会据此自动登记生产容量。

**联合结果。** `TestDestructionWorkerKubernetesHTTP` 于 262.90 秒通过。北京时间 11:33:03.765 与 11:33:38.829 分别取得同一操作的短期、长期备份处置回执，HTTPS 确认 `expired_disposed` 与在线删除。11:33:54 独立检查归档已清空，对照账号仍读回 `control-proof`。B 线受控目录 `config/ben-10-01/physical-999ebad/` 保存计量运行时。复跑说明、对照及联合日志、独立校验、块映射和摘要在 `evidence/ben1001-physical-999ebad/` 下，入口为 `REPLAY.md`、`ab2.log`、`retry.log`、`independent.log`、`final.log`。

## 2026-12-15 B 线容量与备份隔离联验（修复前）

**容量判定。** 本轮 BEN-10-01 验证了单卷文件系统分配释放。宿主文件系统没有收回镜像已占用的空间。生产物理计量和 [P03 对应的 P04、P07、P08](../KUBERNETES-PRODUCTION-CHECKLIST.md) 仍待验。

**环境。** 沿用下节 `999ebadadba76a5d816179e4c1e984a46a79be6d` 及相同的控制器、CSI、DSH、Go 和数据库版本。新建单节点，加载本分支新增的 B 线参数文件，SHA-256 为 `4dddb263a8c261fe10314a7d44f52fbb2008176efce145893dbc06142d4fb907`。启动参数逐行比对通过，运行时使用 OverlayFS。仅在测试节点内用 fuse2fs 1.47.0 将专用 4 GiB 稀疏 ext4 镜像挂到 HostPath 数据目录，CSI 容器内另核实挂载。测试 overlay 增加采集与断言，二进制 SHA-256 为 `e6a5f4a1350c9ab318161ce38c77229d84c8b1b382baca7f1b73a851000f9171`。未改产品代码。

**计量。** 11:15:40 原写入端停止及解绑已确认。销毁操作 `0a272a4e-4c75-4e10-87ed-04ec8412c44e` 关联 PV UID `27933c8f-8676-4ef6-a5cd-22816e40e5a2`，CSI 句柄 `b3822702-f835-11f1-afe1-0665ba954ed9` 于 11:15:54.324 和 11:15:54.347 两次返回 DeleteVolume 成功。工作器回执采用第一次成功的时间，按原卷只计算一次。删除前后分别同步文件系统及镜像，在新建替代卷前完成第二次采集。

| 测量项                       |       删除前 |       删除后 |
| ---------------------------- | -----------: | -----------: |
| 目标卷目录占用               |     73,728 B |     目录消失 |
| ext4 空闲块，每块 4,096 B    |    1,011,601 |    1,011,619 |
| 对照卷目录占用               |     57,344 B |     57,344 B |
| CSI 状态文件占用             |      4,096 B |      4,096 B |
| 宿主文件系统为镜像分配的字节 | 69,529,600 B | 69,529,600 B |

空闲块增加 18 个，正好等于目标目录原分配的 72 KiB。镜像分配按 `st_blocks × 512` 计算，净释放 0 B。两层结果独立记录，不以 PVC 申请量、目录消失或卷回收回执推算物理释放；不改变产品的容量入账状态。

**备份方法。** 在写入 Workspace 记录前初始化受控清册，原卷停写后对同一测试 schema 执行 `pg_dump -Fc`，归档原卷，按同一捕获时刻登记 165 秒和 195 秒两个期限。两份相同内容的归档均含四项标记。使用 [retentionMedia](../../../scripts/recovery/retention.mjs) 对账，签名使用独立测试密钥，时钟取自 PostgreSQL。独立数据库 `pg_restore` 后读回原绑定，起初无销毁记录。使用[配对恢复脚本](../../../scripts/recovery/paired-recovery.mjs)的 `replayDestruction` 和 `replayRecord` 核验归属与绑定，错成员和错卷均拒绝。原操作重放两次后只有一条在线销毁记录。

**备份结果。** 11:14:54 启动，整轮 252.22 秒通过，仍限 360 秒。两份归档初始 SHA-256 均为 `92e85c6dd3709fd4354e53c22ce5ff97061332e3d0abc1b832f0d2277670aa12`。11:18:30.903 短版本处置后，长版本摘要不变，数据库下一次到期时间指向长版本。11:19:00.888 长版本处置后，两个归档和处置暂存均不存在，对照原卷仍读回 `control-proof`。重投没有改变短版本回执字节。暂移短版本最终回执后，恢复校验与对账均拒绝，备份结论行不再存在。恢复回执并重新对账，原操作 HTTPS 同时返回 `backupState=expired_disposed` 和 `onlineDeletion=confirmed`。旁路轮询在测试结束清理 schema 后停止。

**复核与边界。** B 线受控目录 `evidence/ben1001-capacity-999ebad/` 中，按 `REPLAY.md` 和下节配置准备独占节点，使用 `measure_test.go` 作为测试映射、`probe.mjs` 采集计量及处置结果。另用 `restore.mjs` 对已恢复的测试库验证销毁重放。见 `hook.log`、`joint.log`、`restore.log`、`replay.log`、`partial.log`、`final.log` 和 `SHA256SUMS`。本轮是同一备份的两种短期限，备份目录与信任目录分开但同一主机。恢复库与源库在同一 PostgreSQL 实例，销毁记录来自仍可读的源库。未验证生产保留期限、独立故障域、可信封口后的完整恢复开放、物理介质擦除或生产存储池实际占用变化。生产验收仍受阻。

## 2026-12-15 B 线原生 DSH 重开复验

北京时间 11:03:21 启动 [TestDestructionWorkerKubernetesHTTP](../../../apps/bento-server/internal/workspace/destruction_kubernetes_test.go)，用时 139.71 秒通过。整轮仍限 360 秒。HTTPS 使用预置会话，实际运行工作器与原生 DSH 进程，文档、历史、附件和配置由测试写入标记。未复跑取回浏览器全流程。

源码 `thundax-lyp/bento@999ebadadba76a5d816179e4c1e984a46a79be6d`，Go 1.25.3 linux/amd64，测试二进制 SHA-256 为 `912e76fce9620ce2985d5cf7644eadf46358795518fbb127ff98ff909c244af8`。临时 Go overlay 只调整 B 线节点前缀、观察程序名和镜像。单节点 K3s v1.34.1+k3s1，4 CPU、6 GiB，Agent Sandbox v1.0.10、HostPath CSI v1.17.1、PostgreSQL 17.11。沿用 B 线 DSH 0.2.2-rc.5 镜像标签 `364cea8`，运行 ID 为 `sha256:c8be2864497633a8e96f56f1da4200bfffd2698652c0c8726e095bef0bdf8f6d`。

### B 线启动与复跑

独立沙盒节点使用 [B 线 K3s 参数](../../../deploy/kubernetes/acceptance/ben-10-01/b-k3s-server.args)。仅适用于本场景，已另备独占网络、空节点数据卷、固定镜像及独立的数据库与取证身份。不要在存量节点切换快照器。以下命令从仓库根在 Bash 中执行，节点和网络名称须属于本轮 B 线。

```bash
set -euo pipefail
config=deploy/kubernetes/acceptance/ben-10-01/b-k3s-server.args
mapfile -t args < "$config"
docker run -d --name "${node:?}" --network "${network:?}" --privileged --cpus 4 --memory 6g \
  --hostname "$node" rancher/k3s:v1.34.1-k3s1 "${args[@]}"
docker inspect -f '{{range .Args}}{{println .}}{{end}}' "$node" | sed '/^$/d' | cmp - "$config"
```

节点就绪后，从节点内的 `/var/lib/rancher/k3s/agent/etc/containerd/config.toml` 核实 `snapshotter = "overlayfs"`，并确认 `ctr plugins ls` 中该插件为 `ok`。导入固定镜像，配置前述控制器、CSI、RWOP Immediate Delete 卷、观察与删除身份。使用归档的测试映射及独占配置执行 `go -C apps/bento-server test -overlay="$overlay" -run '^TestDestructionWorkerKubernetesHTTP$' -count=1 -v ./internal/workspace`。

### 超时与复验结果

前轮原生镜像首跑在第二个账号准备时超时，轻量夹具补齐启动文件后 201.92 秒通过。原生镜像再次执行在 360.07 秒超时，停在保留账号重开等待就绪。该轮使用 containerd native 快照器，最后一个 Pod 创建时整轮只剩约 50 秒。超时后才独立读回原文件，该轮仍失败。同节点对照以相同镜像文件树创建写层，native 用时 17.795 秒，占 1.7 GiB。OverlayFS 前后两次均用时 0.195 秒，占 4 KiB。计时含 Docker 调用。主机负载和缓存也会影响整轮耗时。

复验中，原销毁卷已删除，对照文件不变，替代 Workspace 未继承原数据。保留账号的原写入端于 11:05:15 确认释放，新 Pod 于 11:05:18 调度、11:05:25 启动、11:05:35 就绪。Pod UID 从 `ee49b49e-1c43-4d7c-8bc3-ca9bbe1b3154` 变为 `82223d22-3c45-4757-935b-97b89e802afc`，Workspace 及卷句柄 `4886ef62-f834-11f1-aa04-9ebf9d3599f6` 不变，读回 `retained-proof`。B 线受控目录 `evidence/ben1001-reopen-999ebad/` 保存构建差异、`native-retry.log`、`bench2.log`、`accept.log`、`confirm.log` 与校验清单。

## 2026-12-14 BEN-A03 第二组隔离预执行

北京时间 10:22:15–10:24:29，BEN-10-01 与 BEN-10-02 角色拒绝相关的 16 项浏览器断言通过。正式联合验收仍受阻。本轮没有适用于新目标的核准记录，使用合成工单与核验引用，未验证真实运营渠道、外部接收回执或第一组的超期拒绝。

在受控主机的独占网络 `198.19.242.0/28` 上，从 `84f25caa21ce34576d014eb59f1ffc274a358b32` 归档用 Go 1.25.3 构建 Server。运行 Pod 的镜像 ID 为 `sha256:96396f5015bf5221a3586e04e9994f6ed82569659623cb67551a42c529fcacf3`，容器内二进制与构建文件的 SHA-256 均为 `a243b701f32aae5568c7998d6ee5e3b4a73800fa144e09fcecfe8306b43863ff`。平台和沙盒各用独立 K3s v1.34.1+k3s1，配套 PostgreSQL 17.11、Keycloak 26.8.2 专用 realm、Agent Sandbox v1.0.10、HostPath CSI v1.17.1 和原生 DSH 0.2.2-rc.5，模型固定应答。Chrome for Testing 160.0.8195.19 经 `https://portal.ben1001.test:18082` 登录目标成员、对照成员和授权运营，门户及登录域名均通过测试 CA 校验。

- **申请与退出**。两名成员正常新建独立 Workspace，两个 WebSocket 均为 101，各写入并读回 329 字节 PDF。目标成员登记并回读申请，直接销毁返回 403。运营受理退出后，旧会话、票据、环境及再次登录依次返回 401、404、401、403，原连接在 57 ms 内关闭。运行时及 CSI 回执确认原写入权已回收。
- **原卷与领取**。目标 Workspace `757daf6f-3bc3-404d-845f-9ac1b47d4aaf` 的 PVC/PV UID 为 `b7189c57-2961-4678-9e00-51d61686b533` / `7787b77a-3b9a-4f7b-bf9d-238656bb1aad`。只读挂载原卷核对 PDF、DSH 会话历史、附件和配置。普通成员授权取回返回 403。运营经只读 Job 提取并领取，清理为 `confirmed`，文件 SHA-256 与原件一致，为 `0d509281e91d6d7cbfbcb4d16f5a205578e65765a11c59187b07b585d555b00d`。
- **锁定与删除**。运营确认后，销毁操作 `9da8ce9b-8f1f-4840-a16d-939e72ffc189` 于 10:24:10.474 锁定。新增取回、重放取回、再次领取及恢复登录后重开均返回 409。两个卷均为 1 GiB、RWOP、Immediate、Delete。原 CSI 句柄 `30bb0696-f765-11f1-901a-ee19c68d7cc6` 于 10:24:18.570 删除，原 PVC、PV 及底层目录均已消失，覆盖上述同卷数据。10:24:21.578 独立观察确认分配释放，10:24:23.994 确认在线删除。重放仍为原操作，按原 PV UID 派生的容量键仅入账一次。`hostpath_allocation_released` 仅证明卷分配释放，未测量物理字节。目标备份为 `pending_confirmation`，对照未发起销毁，未验证其备份。
- **对照**。销毁后旧环境和旧会话均返回 401。对照 PV UID `b2bccbbc-71a6-4228-9c2e-21591ee84eb3` 未变，底层目录仍在，原 WebSocket 检查为 101，原文件可读且摘要一致。

受限原件在受控主机的 `$RUN_ROOT/evidence/ben-a03-destruction-84f25ca/`。浏览器 `ben1001-20261214-102215.json` 的 SHA-256 为 `e652c491f4556721ab35205e929510ac2838b0240aeab11bac2e589a41e44ce7`。另存角色遮盖版、审计、CSI 回执、卷和版本快照、清理回读及 `SHA256SUMS`，37 个文件复核通过。10:25:26 已回读本轮容器、网络和端口释放。

按归档 `REPLAY.txt` 在全新隔离环境复跑。仅在沙盒容器内为 kubelet 的 pods 和 plugins 目录设置共享挂载。首轮登录遇到 Keycloak 的 `VERIFY_PROFILE`，尚未创建卷。补齐合成邮箱并将 psql 时区参数移入 PGOPTIONS 后重跑。按 `gate.diff` 在临时浏览器脚本中使用真实测试 realm 的 issuer 和 subject，锁定检查后创建专用删除 RoleBinding 代替本地测试放行入口。启动独立 HostPath 观察程序后执行 `node scripts/acceptance/ben-a01.mjs --operations-exit "$BENTO_A03_BROWSER_CONFIG" "$BENTO_A03_EVIDENCE"`。适配仅用于隔离预执行，未改动被测 Server。

## 2026-12-12 A 线原卷容量回收联验

14:55–14:56（UTC+8），在实现提交 `fa195a73165f6fa2e5f1f3cdb9ace053ba467845` 上通过全部 16 项浏览器断言。服务从 A 线 checkout 编译，使用正常 Bento HTTPS 门户、Gateway、运营 API 与持久工作器。使用签名测试 OIDC、A 线 K3s v1.34.1+k3s1、Agent Sandbox v1.0.10、HostPath CSI v1.17.1、原生 DSH 0.2.2-rc.5、独立 PostgreSQL 17.12 数据库和 Chromium 156.0.8078.149。新建测试 StorageClass `bento-a-capacity-delete` 使用 `Immediate`、`Delete` 和 RWOP 申请。沿用 A 线节点停机观察器，独立的受限观察账号发布存储回执。Bento 的读取者和 PVC 删除者均无权发布回执。

| BEN-A03 必测组             | A 线结果                                                                                                                                                                                                                                                                                                                                          |
| -------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| 退出、保留、取回与超期拒绝 | 撤权后旧入口和会话返回 `401`，活动 DSH WebSocket 关闭。CRI 与 CSI 原写入端解绑后，原卷进入保留并以只读方式复核，运营授权取回一个 PDF，实际领取 337 字节，与源 SHA-256 一致。短保留期的授权及领取拒绝沿用[同日 A 线 180 秒联验](BEN-09-06-OPERATIONS-RETRIEVAL-VERIFICATION.md#2026-12-12-本机双-k3s-联验)，本变更未修改留存期限或到期资格判定。   |
| 申请、授权销毁和容量释放   | 退出前成员登记申请，直接销毁返回 `403`。运营确认并受理，销毁锁使重开、新取回、原取回重投和再次领取均返回 `409`。处置前原生 DSH 写入并确认历史、附件和配置均在原卷。处置后原 PVC、PV 与后端卷目录消失，在线删除、CSI 回收和容量释放均在同一操作确认。备份仍待确认。旧环境和门户会话仍为 `401`。另一账号的原绑定、WebSocket 及 PDF 校验和保持一致。 |

- 原 Workspace `ae198e54-c0c7-4e0c-8a26-7b5facbf8f77`，销毁操作 `2e4f0784-60d9-40be-8335-4a137c7bae69`。原 PVC/PV UID 为 `b48b02ec-2220-4da0-8067-543fbe2d6901` / `8f6ec06c-2de3-429f-bdac-7fffd9690bff`，原 CSI 句柄为 `f7e43711-f5f8-11f1-92fb-ee8116d8fb72`。
- 原 CSI 实际删除成功于 `14:56:35.274`，独立观察于 `14:56:41.381` 确认原卷分配释放，持久工作器于 `14:56:41.513` 确认在线删除。运营处置和原销毁查询回读相同依据 `hostpath_allocation_released` 及确认时间。原 PV UID 派生的入账键每卷唯一。
- 归档为本机 `bento-worker-stacks/a/evidence/ben-a03-capacity-20261212/`，含浏览器 JSON、同名回归、版本和 `SHA256SUMS`。浏览器 JSON 的 SHA-256 为 `0c8efc71a4fd9b47e9c7f1a605a5d5c091b873c671b31c6ef75182ecdabf9fe3`。

按[原卷取回后销毁](#ben-a03-原卷取回后销毁联验)复跑。另设置 `BENTO_A03_DESTRUCTION_OBSERVER_KUBECONFIG`，观察身份在 `default` 对固定 CSI Pod 具备 Pod、日志和 exec 权限，并可在 `bento-destruction-evidence` 读取、创建和更新回执。浏览器测试在原工作器对账时调用独立观察者并用正常 ConfigMap 路径回读。生产式隔离运维可从原操作及 Sandbox 销毁起点构造 `DestructionObservation`，用 [HostPath 回执入口](../../../apps/bento-server/cmd/hostpath-destruction/main.go)发布。证据包含原卷实际分配释放，HostPath 共享文件系统不提供可归因到单卷的物理字节回收口径。

BEN-A03 两组均具备正常入口和可复跑证据，A 线隔离结果通过。正式目标的联合验收保持受阻，恢复条件为在核准的组织 OIDC、运营角色、工单渠道和目标 CSI 环境复跑双组断言。外部交接未确认。生产 P03 的容量计量与备份仍缺核准口径和对应回执。

## BEN-10-01 核准 MVP 在线销毁

2026-12-11 17:34:33–17:37:09（北京时间），Bento A 在受控主机独占 `bento-l2-ben1001-189f385` 上运行提交 `189f38507da12ed0f74fa007539fc45f404b2a50`，16 项浏览器断言通过。平台与沙盒使用独立 K3s v1.34.1+k3s1，浏览器经 NGINX 1.27.5 的 HTTPS 入口和 Keycloak 26.8.2 的新 realm 登录三名合成成员。数据库使用 PostgreSQL 17.11，沙盒运行 Agent Sandbox v1.0.10、HostPath CSI v1.17.1 和原生 DSH 0.2.2-rc.5。Chrome for Testing 为 160.0.8195.19。模型回复使用隔离固定应答，文件和 DSH 持久数据由原生 DSH 实际写入。目标与对照各使用独立的 `ReadWriteOncePod` 卷。

| 检查                 | 实测结果                                                                                                                                                                                                                                                                                                                          |
| -------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| 成员申请与原卷数据   | 两个 DSH WebSocket 均为 `101`。目标和对照各写入并读回 329 字节 PDF。目标经原生 DSH 创建会话、提交带附件的提示并更新主题配置。成员提交销毁申请返回 `201`，直接销毁返回 `403`。                                                                                                                                                     |
| 正常退出与原绑定     | 运营受理退出返回 `202`。旧门户会话、旧入场票据、旧环境和再次登录分别返回 `401`、`404`、`401`、`403`，原 WebSocket 在 51 ms 内关闭。原 Pod 的 CRI 停止及原 CSI 卷解绑回执均匹配退出绑定。退出后只读挂载原 PVC，验证 PDF 摘要、压缩会话的提示和附件引用、附件字节摘要及主题配置标记。                                               |
| 授权取回             | 同一运营者提交合成工单和核验引用。独立身份的只读 Job 提取单一 PDF，清理确认为 `confirmed`。浏览器经 HTTPS 领取的字节与原文件及暂存摘要一致，领取审计为 `server_write_completed`。                                                                                                                                                 |
| 持久锁               | 运营确认返回 `201`，销毁受理返回 `202`。在 `destruction_locked` 状态下，新取回、重投旧取回和再次领取均返回 `409`。恢复登录资格后，从新会话请求重开原 Workspace 仍返回 `409`。完成这些检查才启用本轮专用 PVC 删除身份的 RoleBinding。                                                                                              |
| 在线删除与对照       | Server 工作器按原身份删除目标 PVC，独立观察端核对原 PVC、PV 和 HostPath 后端目录消失，确认保存在卷上的 PDF、DSH 会话历史、附件和配置已在线处置。运营查询回读同一销毁操作，`onlineDeletion` 为 `confirmed`。旧环境与旧门户会话均返回 `401`。对照账号保持同一 Workspace、实例、PVC/PV UID 和 WebSocket，实际 DSH 读回文件及原摘要。 |
| CSI 回收和未覆盖范围 | 原卷 CSI `DeleteVolume` 在 17:36:59.193 返回成功，`storageReclamation` 为 `confirmed`。`capacityRecovery` 与 `backupState` 均为 `pending_confirmation`，外部交接为 `unconfirmed`。                                                                                                                                                |

- Workspace / Pod UID · `d12616ca-aa4e-4633-a907-4eeae0ef4eae` / `478a7349-59c0-4719-9b9d-c125da6fcf4d`
- PVC / PV UID · `0df45fc1-cf2a-480a-9566-f756047d277e` / `6efe6413-8595-4383-b4c7-fa673fb66e6f`
- CSI 卷句柄 · `16bfcaba-f546-11f1-b391-ee483dfaf698`
- 退出 / 关闭 · `67675a6e-b4cc-46d3-8180-066c8c1b0d5b` / `b9254df5-c6dd-4df0-a0ab-1eaf946c3761`
- 取回 / 领取 · `c7b57f1e-6fe5-4a60-8c85-23800cd6bed1` / `c2db531c-2b8f-4e0f-82ce-111cfd8e692b`
- 销毁申请 / 确认 / 处置 · `8113c1bf-3cea-43fe-ac05-cc4055f76d5e` / `0445da79-8536-4d91-b2d8-d50d6289ddb9` / `d7332af0-795c-40ff-bdf6-673006e5bb4c`
- PDF SHA-256 · `0d509281e91d6d7cbfbcb4d16f5a205578e65765a11c59187b07b585d555b00d`

审计链回读写入权回收 17:36:13.365、销毁锁定 17:36:45.022、在线删除确认 17:37:04.653。最后一次持久观测与运营查询的 `lastObservedAt` 一致。归档位于 `$RUN_ROOT/ben1001-189f385/evidence/final/`，含 `ben1001-20261211-173433.json`、CSI 和写入权回执、部署及验收适配脚本和 `SHA256SUMS`。浏览器沿用 [BEN-A03 入口](../../../scripts/acceptance/ben-a01.mjs)，本轮在仓库外接入 Keycloak 登录和受限删除身份。Server 使用正常部署入口及持久工作器。

本次通过 BEN-10-01 的核准 MVP 在线销毁原子场景。BEN-A03 全阶段和生产 P03 的物理容量核算、备份处置及组织外部交接仍分别待验。

## BEN-A03 成员登记销毁申请

2026-12-10，在隔离 PostgreSQL 17.7 与 HTTPS 路由测试中，通过实际 Bento 会话 Cookie 提交申请，收到 `201` 并按 `Location` 回读同一申请。数据库保存会话对应的申请人和原因。相同键与原因重投仍返回原申请，异因重投返回 `409`；另一成员的提交与查询返回 `404`，跨来源提交返回 `403`，撤权会话返回 `401`。登记后原 Workspace 的摘要与就绪绑定保持一致。验证使用预置会话和模拟就绪 Provider，目标环境中的 OIDC 登录、DSH 访问和销毁受理仍待联调。 [HTTP 验证](../../../apps/bento-server/internal/workspace/destruction_request_test.go)

## BEN-A03 运营销毁确认

2026-12-10，在隔离 PostgreSQL 17.12 和 HTTPS 路由上，通过成员申请进入可信运营确认并收到 `201`。回读确认人、申请、所有者、原绑定、处置范围、备份规则和 5 分钟有效期。普通成员、跨来源、撤权会话、错误归属、其他 Workspace 的申请、缺绑定及不符的处置规则均被拒绝。确认后原 Workspace 仍可就绪访问。验证使用预置会话和模拟就绪 Provider。确认消费、销毁受理与锁定、CSI 和实际备份处置留待端到端验收。 [HTTPS 验证](../../../apps/bento-server/internal/workspace/destruction_request_test.go)

## BEN-A03 销毁受理与锁定

2026-12-10，在隔离 PostgreSQL 17.12 与真实 HTTPS 连接上，用预置 Bento 会话提交成员申请、运营确认和退出，模拟 Provider 确认原计算已释放。运营受理返回 `202`，操作记录消费确认并持久锁定原 Workspace。运营通过 `Location` 回读同一操作，原请求在确认过期后重投仍返回原操作。过期未用确认、错 Workspace、绑定变化、改参重投和未授权请求均被拒绝。运营退出查询显示锁定并收起取回渠道，恢复成员资格后重开和 Gateway 就绪检查仍被拒绝。在线删除、容量回收及备份状态均为待确认。合入取回入口后复验，锁定后的新请求和旧请求重投均返回 `409`，两者均未调用原卷验证器。双集群联调及实际数据处置仍待完成。 [销毁 HTTPS 验证](../../../apps/bento-server/internal/workspace/destruction_request_test.go) · [取回联验](../../../apps/bento-server/internal/workspace/retrieval_test.go)

## BEN-A03 已锁定原卷的在线删除和 CSI 回收

2026-12-10，在独立 K3s v1.34.1、HostPath CSI v1.17.1、PostgreSQL 17.11 和 HTTPS 测试路由上预置已受理操作。运行时和 CSI 证据确认原写入端释放，工作器使用同一操作 ID 和原卷 CSI 身份执行删除，独立身份只获准删除目标 PVC。原 PVC、PV 和后端目录均已移除，目录包含 Workspace 文件和模拟 DSH 历史、附件及配置。HTTPS 首先确认在线删除，再依原 CSI 卷的成功 DeleteVolume 回执确认资源回收。第二账号读回原文件，实际容量和备份继续待确认。PostgreSQL 另验了绑定变化、取回在途、暂存未清、同一 Workspace 行被占用及提交结果不明时的行为。真实 DSH 写入、取回后联合销毁及目标部署的存储观察端待验。 [K3s HTTPS 验证](../../../apps/bento-server/internal/workspace/destruction_kubernetes_test.go) · [PostgreSQL 验证](../../../apps/bento-server/internal/workspace/destruction_request_test.go)

## BEN-A03 原生 DSH 在线销毁复验入口

从 [BEN-A03 退出联验的隔离配置](BEN-A03-EXIT-VERIFICATION.md#实验步骤与复跑入口) 开始。使用一个全新的独占 PostgreSQL 和 K3s，锁定 [DSH 镜像](../../../deploy/images/dsh/Dockerfile) 与 HostPath CSI v1.17.1。销毁轮使用 `ReadWriteOncePod`、`Immediate` 及 `Delete` 的 StorageClass，以便原 PVC 删除后由 CSI 回收原卷。保留退出回执观察器和原卷只读检查器。运行机器须能经隔离网络访问实际沙盒 Pod，且配备 `kubectl`、`psql`、`zstd` 和 Chromium。

在 BEN-A03 浏览器配置的 `operationsExit` 增加 `"destruction": true`，并设置 `destructionAuditCommand` 为 `["node", "scripts/acceptance/ben-a03-kubernetes.mjs", "<退出观察配置绝对路径>", "destruction-audit"]`。使用 [销毁权限配置](../../../deploy/kubernetes/destruction/access.yaml) 提供独立的 `BENTO_A03_DELETER_KUBECONFIG`，授予专用身份在沙盒命名空间执行 PVC 删除的权限。审计观察配置的 DSN 需要只读查询退出、关闭、销毁申请、确认和操作记录。运行与退出联验相同的 Go 浏览器入口，并为每次验证使用新证据路径。

浏览器从受邀账号进入实际 DSH，写入 PDF。退出账号通过原生 DSH RPC 创建会话、提交带附件的提示并写入主题设置。退出后在原 PVC 上只读验证 PDF、压缩会话记录、附件摘要和配置标记。读卷 Pod 退出后，运营账号确认并受理销毁，由持久工作器执行原卷删除。运营查询和只读审计回读关联原退出、关闭、申请、确认、销毁操作及 CSI 卷。核对目标 PVC、PV 及 HostPath 后端目录消失，旧环境和旧会话访问拒绝，对照账号仍经原 DSH 读取相同 PDF。

PDF 导入和读回用已登录浏览器上下文的请求接口。遇到导入回执 `502` 时只重投一次原文件名与原字节，并核对相同摘要。

成功的 CSI DeleteVolume 回执单独记录。物理容量核算和备份处置保持待确认。该轮的销毁入口从退出保留直接进入销毁，授权取回交付与核准目标拓扑由其独立场景验收。

### 2026-12-11 隔离联验实测

11:28:58–11:30:56（UTC+8），在 B 线独占 K3s v1.34.1+k3s1、Agent Sandbox v1.0.10、HostPath CSI v1.17.1、PostgreSQL 17 和 Chrome Headless Shell 159.0.8154.6 上，通过上述 Go 浏览器入口完成 13 项断言。Bento 运行源码基于合入 C 线 PR #82 的 `6433f8394451e25f42cf9bb4f0807fdaf1a06fd7`，使用仓库镜像固定的原生 DSH 0.2.2-rc.5。三个测试身份经隔离签名 OIDC 登录。Bento 测试进程在该 K3s 节点的网络命名空间内直连沙盒 Pod。

| 检查                     | 实测结果                                                                                                                                                                                                                |
| ------------------------ | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| 两成员进入环境并保存文件 | 两个原生 WebSocket 返回 `101`。通过各自已认证的 DSH 导入接口保存 329 字节 PDF，再经原生 DSH 读回并核对 SHA-256。                                                                                                        |
| 原卷持久数据             | 退出释放后以只读方式挂载原卷，核对 PDF、原生 `session.v4.jsonl.zstd` 中的提示及附件引用、原生附件字节摘要、`cordis.patch.yml` 中的配置标记。                                                                            |
| 退出与在线销毁           | 申请和运营确认各返回 `201`，退出与销毁受理各返回 `202`。退出后旧会话、入场票据、原环境和重新登录分别返回 `401`、`404`、`401`、`403`，原 WebSocket 在 51 ms 内关闭。销毁后原环境和旧会话仍返回 `401`。                   |
| 原卷与处置审计           | 原 PVC、PV 和 CSI 后端目录消失。原卷成功 DeleteVolume，`onlineDeletion` 与 `storageReclamation` 分别确认为 `confirmed`。运营查询关联原退出、销毁与操作者，`lastObservedAt` 等于本轮最新持久观测 11:30:51.892（UTC+8）。 |
| 对照账号                 | 原 Workspace、实例和 PVC/PV UID 一致，原有 WebSocket 保持可用，并从实际 DSH 读回摘要相同的 PDF。                                                                                                                        |

- 退出操作 · `2dae3267-f059-4e8e-84cf-5e015e05d96c`
- 关闭操作 · `1a638b76-0bfe-4465-9927-e5c0abb9300c`
- 销毁申请 · `249d61ae-9bda-4d9b-a167-027b92e05bbc`
- 运营确认 · `c5f144c7-ddcb-481a-849e-1c737767c0d6`
- 销毁操作 · `dbf4984d-0d52-4252-81cb-35bbfefb0789`
- 原 PVC/PV UID · `4f1b0808-47fb-46b6-a504-c0ef36731957` / `3bd77d7f-b0cf-4c35-926b-c40ffc48205d`
- CSI 卷句柄 · `0187ac6e-f513-11f1-8967-aa4dd2a71225`

BEN-10-01 开发状态为「已实现」。`capacityRecovery` 和 `backupState` 均为 `pending_confirmation`。核准目标拓扑和依赖的正式验收为「受阻」。

## BEN-A03 原卷取回后销毁联验

从[退出联验的隔离配置](BEN-A03-EXIT-VERIFICATION.md#实验步骤与复跑入口)和[原生 DSH 在线销毁复验入口](#ben-a03-原生-dsh-在线销毁复验入口)开始。沿用同一全新 PostgreSQL、独占 K3s 节点和采用 `Immediate`、`Delete` 的 HostPath StorageClass。应用[取回 RBAC 与准入](../../../deploy/kubernetes/retrieval/kustomization.yaml)，设置 `BENTO_RETRIEVAL_KUBECONFIG`、`BENTO_RETRIEVAL_KUBE_CONTEXT` 和 `BENTO_RETRIEVAL_IMAGE`。取回和销毁分别使用专用的 Kubernetes ServiceAccount。只读审计身份需要查询退出、关闭、取回、领取、销毁申请、确认和操作记录。

在启用 `operationsExit.destruction` 的浏览器配置中再加入以下取回配置，指定三名签名 OIDC 测试身份对应的运营成员 ID。测试入口会配置签名身份，以及控制销毁工作器启动的隔离测试路由。该路由在持久锁检查完成后才启动真实销毁工作器，避免拒绝演练跨入在线删除完成后的状态。

```json
{
    "actorId": "ben-a03-operator",
    "auditCommand": [
        "node",
        "scripts/acceptance/ben-a03-kubernetes.mjs",
        "<退出观察配置绝对路径>",
        "retrieval-audit"
    ]
}
```

将此对象放在 `operationsExit.retrieval`。从仓库根运行以下命令，证据路径须为新文件，调用进程须能直连沙盒 Pod。

```sh
go -C apps/bento-server test -run '^TestWorkspaceExitKubernetesBrowser$' -count=1 -v ./internal/server
npm run check
```

### 2026-12-11 Bento B 独立隔离实测

16:01:33–16:03:54（UTC+8），在源码 `61071f8d570b6f5a5fce5443c5cef482f71e3534` 上通过 16 项浏览器断言。环境为独占 K3s v1.34.1+k3s1、Agent Sandbox v1.0.10、HostPath CSI v1.17.1、PostgreSQL 17.11、Chrome Headless Shell 158.0.8127.18 和原生 DSH 0.2.2-rc.5。服务进程经节点网络命名空间直连真实沙盒 Pod，三个合成身份经签名测试 OIDC 登录。

| 检查                   | 实测结果                                                                                                                                                                                                                                        |
| ---------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| 退出前申请与活动会话   | 两个原生 WebSocket 均为 `101`。成员提交申请获 `201`，直接销毁返回 `403`。通过原生 DSH 保存 PDF、会话历史、带摘要的附件和主题配置。                                                                                                              |
| 撤权与原卷保留         | 撤权后旧会话、旧票据、环境访问和再次登录依次为 `401`、`404`、`401`、`403`。原 WebSocket 在 50 ms 内关闭。CRI 与 CSI 回执绑定原写入端，确认写入权回收。只读挂载原 PVC 核对 PDF、压缩会话记录、附件及配置标记。                                   |
| 运营授权与领取         | 同一运营者凭合成工单和核验引用获 `202`，只读 Job 提取单一授权文件，清理状态为 `confirmed`。HTTPS 浏览器领取的附件名、329 字节和 SHA-256 与源文件及暂存摘要一致。领取为 `server_write_completed`，外部交接为 `unconfirmed`。                     |
| 销毁锁                 | 同一运营者确认并受理原 Workspace 销毁。在 `destruction_locked` 且在线删除待确认时，新取回、重投原取回和再次领取均返回 `409`，领取拒绝保存为 `eligibility_denied` 且没有附件。显式恢复成员登录资格后，原 Workspace 重开仍返回 `409`。            |
| 原卷在线删除及对照账号 | 工作器确认原 PVC、PV 和原 CSI 后端目录消失。运营查询回读同一销毁记录及两次领取结果，在线删除和 CSI 回收分别为 `confirmed`。旧环境及旧会话仍为 `401`。对照账号的 Workspace、实例、原 PVC/PV UID 和 WebSocket 不变，原生 DSH 读回字节和摘要一致。 |

- 原 Workspace · `82cc1e52-1ddb-47b5-9dc3-6a5a7132753a`
- 原 PVC/PV UID · `92b680f4-9482-455f-b729-a5cd7743edc4` / `804efafd-50ba-4dbb-afb4-d4cffeaffa7a`
- CSI 卷句柄 · `1584a43b-f539-11f1-b1aa-ea88d38c135b`
- 退出 / 关闭 · `2dd36e3f-026c-448f-aa69-167582ffa3b0` / `1746afa6-14ac-4894-83a1-d64a298e5536`
- 取回 / Job / 成功领取 · `383653c6-8259-4b33-94e6-290682394099` / `bb5ec5a0-b757-4f23-981f-d8c51a29d763` / `82147ef4-1bfc-4c1e-9aa3-f27d646a0044`
- 销毁申请 / 确认 / 操作 · `47057b1c-c341-4da8-a879-b6f4ecc5ae5e` / `56e0cbd0-574c-4d05-9463-7ce8f1cd500f` / `9f5e8442-a07a-42a9-ab1b-b998db025250`
- PDF SHA-256 · `0d509281e91d6d7cbfbcb4d16f5a205578e65765a11c59187b07b585d555b00d`

同一审计链按 UTC+8 回读申请 `16:02:56.987`、退出 `16:02:58.495`、写入权回收 `16:03:07.407`、取回受理 `16:03:19.377`、提取结束 `16:03:35.536`、领取授权与完成 `16:03:36.260` / `16:03:36.261`、销毁确认 `16:03:36.554`、锁定 `16:03:36.575`、领取拒绝 `16:03:36.939`、CSI DeleteVolume `16:03:44.473` 和在线删除确认 `16:03:50.528`。最后一个时间与运营查询的 `lastObservedAt` 一致。

首次浏览器运行在原卷只读复核阶段失败。隔离 CSI StatefulSet 缺少 liveness sidecar，导致挂载时报 socket 连接拒绝。补回 v2.15.0 sidecar 后以新数据库和新卷复验通过。基础检查 `npm run check` 通过。额外运行的 [旧浏览器回归](../../../scripts/acceptance/operations-exit.mjs)在起始提交和候选提交上均因同一旧断言失败，其期待写入权待确认时销毁受理返回 `409`，当前[接口契约](../../20-interfaces/BENTO-SERVER-INTERFACE.md)允许 `202` 并等待写入权回收。

本轮仅将 BEN-A03 的独立隔离「原卷取回后销毁」、BEN-10-01 的在线销毁及对照隔离、BEN-09-06 的授权单文件领取及销毁锁拒绝记录为通过。冒领与超期的隔离证据见 [BEN-09-06](BEN-09-06-OPERATIONS-RETRIEVAL-VERIFICATION.md)。正式目标环境、物理容量核算、备份与真实外部交接仍受阻。

## 历史验收记录

复跑历史 Provider 删除需要独占 K3s、HostPath CSI、`destroy-test` 模板及 `bento-destroy-rwop` StorageClass。设置 `BENTO_DESTRUCTION_TEST_KUBECONFIG`、`BENTO_STOP_TEST_NODE` 和 `BENTO_DESTRUCTION_TEST_NAMESPACE`，命名空间须以 `bento-destruction-test-` 开头。从仓库根运行。

```sh
go -C apps/bento-server test ./internal/environment -run '^TestKubernetesDestroyWithLocalCSI$' -count=1 -v
```

2026-12-09，基于 `89d0d25` 的 [Provider 销毁测试](../../../apps/bento-server/internal/environment/destruction_integration_test.go)在独立 K3s v1.34.1 命名空间使用 CSI HostPath v1.17.1 验证。删除前核对原卷上的 Workspace 文件和 DSH 历史、附件与配置测试文件，删除后确认原 PVC/PV 和 CSI 后端目录消失，另一账号仍能读回对照文件。未确认写入权回收、取回未清理、有 Pod 引用、绑定或路径不符、同名换卷及 Retain 策略均被拒绝。PVC 已提交删除但仍存在时，重试保持待确认。真实 DSH 数据、目标双集群、容量计量和备份仍待验。

- **BEN-A03 销毁及隔离**。成员申请、拒绝成员直接销毁、授权人员受理并锁定；确认 Workspace 和 DSH 数据实际删除、容量收回，其他成员数据仍可读。 隔离 HTTPS 已验证申请到锁定、重开及取回拒绝。隔离 K3s 的持久工作器已按原操作删除原卷，HTTPS 分别确认在线删除和 CSI 回收，另一账号文件可读。真实 DSH 数据和取回后联合销毁见本页独立隔离实测。实际容量及备份待验。
