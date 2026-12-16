# BEN-11-02 配对恢复和旧权限隔离

适用 [BEN-11-02](../../10-requirements/BENTO-REQUIREMENTS.md#ben-11-生产运行与恢复) 和 [K8S-P08](../KUBERNETES-PRODUCTION-CHECKLIST.md#k8s-p08-备份配对还原和防止旧授权复活) 的隔离功能演练。按[开放条件](../../30-designs/BENTO-DESIGN.md#备份与恢复开放条件)执行。复现涉及销毁和数据替换，仅使用可处置的合成数据及测试账号。

## 运行边界

- 保留双 K3s 的 Kubernetes 对象和原 CSI UID。恢复 PostgreSQL 业务状态和 HostPath 原卷完整目录，包括 `/workspace/.dsh`。本机介质为权限受限的目录，可信签名密钥和封口记录在备份目录之外。平台 PostgreSQL 与沙盒存储独立于其他验收任务。
- 首次备份前安装只用于隔离演练的事务日志。撤权、成员退出、准入及角色、持久销毁状态与日志序号同事务提交。序号回滚无空洞。备份点和封口点检查捕获触发器，恢复时复核签名、源日志 ID、连续序号及与备份的对应关系。封口先切断旧平台数据库名，再生成独立签名日志及销毁回放记录。隔离假设为本机平台与存储管理员受信且独占操作。
- 每次备份、封口、恢复及开放前均要求 Bento Server 副本数为 0。复核无沙盒写入端、PVC 消费者、取回 Job、VolumeAttachment 或旧 CSI 挂载。使用现有关闭记录、Kubernetes stop/release 标记及 PVC/PV/CSI 身份匹配原卷。平台有未决操作时拒绝。恢复卷到同一 CSI 句柄，验证目录树、文件摘要、所有权、权限及修改时间。
- 恢复目标为新库 `bento_recovery`。清除登录会话、待完成 OIDC 尝试、环境入口及连接槽。恢复门禁仅允许已核对成员签发新会话，并暂停新分配。备份后的身份或授权变化保守隔离，匹配的退出及销毁记录按原操作恢复。已撤权和已销毁对象的归档不发布至在线路径。独立的 `open` 步骤再复核原卷和签名放行记录，随后将原 Bento Server 接到新库。打开后由现有 Workspace 重开流程分配下一代写入权。
- 演练采用计划切换，源 PostgreSQL 需要存活到封口完成。若封口前丢失可信日志，保持全部入口关闭。目标环境的外部连续日志、核准故障域、备份留存与到期、跨集群重建、数据规模、频率及生产 RTO 4 小时、RPO 24 小时均待验证。

## 复跑入口

按[测试资源与隔离](../../../ENVIRONMENTS-GUIDE.md#测试资源与隔离)设置恢复参数。计划切换选择 `planned`，在任务仓库和专有双 K3s 中执行。准备测试账号、证书、Playwright 和 Chrome。使用候选提交构建 Bento Server，并从同一源码构建 [HostPath 销毁回执工具](../../../apps/bento-server/cmd/hostpath-destruction/main.go)，放入本次测试 sandbox 容器的 `/tmp/hostpath-destruction`。正常释放后，从本次测试平台集群将 `bento-platform` 中的 `deployment/bento-server` 缩容至 0，等待服务 Pod 消失后再运行 `init`。

设 `$fixture` 为本轮私有运行目录，`$run` 为新建且权限为 `0700` 的演练目录，`$trusted` 为其下与 `$run/backup` 平级的私有目录。以权限 `0600` 保存至少 32 字节的随机密钥 `$trusted/key`。使用 `$playwright` 指向 Playwright 的绝对模块路径。浏览器脚本产生的会话状态是测试私有数据。

```sh
node scripts/recovery/paired-recovery.mjs init "$run" "$trusted/key"
# 恢复源 Bento Server 副本数为 1，并等待就绪。
NODE_EXTRA_CA_CERTS="$fixture/ca.crt" node --env-file="$fixture/accounts.env" \
  scripts/recovery/verify-recovery-browser.mjs prepare "$fixture" "$run/browser.json" "$playwright"
# 缩至 0 并等待源 Bento Server Pod 消失。
node scripts/recovery/paired-recovery.mjs backup "$run/backup" "$trusted/key"
# 恢复源 Bento Server 副本数为 1，并等待就绪。
NODE_EXTRA_CA_CERTS="$fixture/ca.crt" node --env-file="$fixture/accounts.env" \
  scripts/recovery/verify-recovery-browser.mjs mutate "$fixture" "$run/browser.json" "$playwright"
# 缩至 0 并等待源 Bento Server Pod 消失。
node scripts/recovery/paired-recovery.mjs seal "$run/backup" "$trusted/key"
node scripts/recovery/paired-recovery.mjs restore "$run/backup" "$trusted/key"
node scripts/recovery/paired-recovery.mjs open "$run/backup" "$trusted/key"
NODE_EXTRA_CA_CERTS="$fixture/ca.crt" node --env-file="$fixture/accounts.env" \
  scripts/recovery/verify-recovery-browser.mjs verify "$fixture" "$run/browser.json" "$playwright"
npm run check
```

`prepare` 为对照、撤权和销毁对象分别写入 PDF 与原生 DSH 主题标记，并走正常释放流程。`mutate` 使用正常退出和销毁入口，只为已核对的销毁实验卷切换 `Delete` 回收策略，并使用原 CSI 观察回执。运行 `verify` 前等待新 Bento Server Pod 就绪。正向恢复前可将对照 PDF 和 `.dsh` 移入隔离诊断目录，以确认读回确实来自备份。恢复失败时保持 Bento Server 为 0，保留失败证据。重新演练需全新的目标数据库及输出目录。

## 2026-12-12 实测

服务基线为 `c9c4e090f27107a9a1de371fcc9d000525cecccd`（包含 #129）。Bento Server 镜像索引为 `sha256:1dd0ffaa46dff9b8746457f0738649023c3db16dc0067d31970c3ac9427702b4`。同一环境的保留原生 DSH 0.2.2-rc.5 镜像 `sha256:031c006a6cdf634e9939ebe5efcf26b3b201f31e07769abcae06bfc74d06274d`。双 K3s v1.34.1+k3s1，Agent Sandbox 1.0.10，HostPath CSI 1.17.1，PostgreSQL 17.12，Keycloak 26.8.2，Chrome 158，Node 24.19.0。两个集群和数据库均为独立实例。

| 断言                         | 实际观测                                                                                                                                                                                                                                                                                                                                                                                                                   |
| ---------------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| 配对备份                     | 15:08:14.576（UTC+8）恢复点，平台归档 75,252 字节，Alice、Bob 与第三成员的原 CSI 卷 tar 分别为 64,000、27,648、14,336 字节。三者均经正常释放取得原写入权回收记录。                                                                                                                                                                                                                                                         |
| 备份后撤权和销毁             | 第三成员与 Bob 经运营退出。Bob 的销毁原操作为 `eda03cec-b6a6-41f5-8676-5f0f442fbfce`，15:08:52.356 在线删除确认。使用 #129 同版本 HostPath 观察者发布实际 CSI 删除与分配释放回执。恢复后回读同一销毁操作及回执，原 PVC/PV 和后端目录仍缺失。                                                                                                                                                                               |
| 覆盖与锁定                   | 封口时间 15:09:21.708，日志 ID `edd79f7a-fe24-4399-b954-ac34154ee90a`，签名范围为恢复点 1 之后至 16 共 15 条。移走可信记录、提供签名有效但缺一条记录的封口、改错对照 PVC 的归属标签，分别触发缺失、覆盖缺口和错绑拒绝。三次均回读 Bento Server 副本数为 0、目标库尚未创建、无开放凭据。                                                                                                                                    |
| 运行实例、未决操作及原写入权 | 有真实运行的 Alice Sandbox 时，即使平台已下线，备份仍拒绝。原实例正常释放，读回操作 `6f70c37b-af84-40be-9860-f135c2f9fca7` 及原卷写入权回收时间。随后单独注入一条待执行的关闭记录，备份因 `close:1` 拒绝。移除测试记录后正常配对。                                                                                                                                                                                         |
| 数据扰动与恢复               | 封口后禁止旧库连接，实际从对照卷移走原 PDF 和 `.dsh`。新库恢复后只有 Alice 进入允许集合。目录校验一度因 BusyBox tar 目录和符号链接时间戳差异阻断开放，补全时间戳还原后校验通过。开放凭据于 15:11:09.509 写出。                                                                                                                                                                                                             |
| 原路径读回与权限             | 浏览器对恢复前的 3 个门户会话及 3 个环境凭据均得到 `401`，Bob 和第三成员重新经 OIDC 后仍无访问权限。Alice 用新会话打开原 Workspace `7ad00f18-db67-4e27-bfe0-372fe49fb952`，原 PVC/PV UID 为 `8bf7d765-379b-4703-bba7-ec6b89b828dc/e857ec53-0443-40f5-a2a9-25cdb7919f3f`。通过原生 DSH 从备份之前的原路径读取 337 字节，SHA-256 为 `64ba9509d8359fbe4f68bdf31fa46fc3ad9ff4e685de51f85e7313efdc7abfc2`，原主题配置标记一致。 |

并行观察期间首个 DSH Pod 一度 `OOMKilled`。退出后以串行 Workspace 操作完成后续演练。另有两次入口刚恢复时的短暂 `502`，等待 Bento 和 NGINX 路由就绪后浏览器断言通过。原始私有回执位于主机演练目录。上述时间线覆盖本机合成负载。演练结束后以 `release-restored` 正常释放对照沙盒，回读关闭操作 `0904ee85-788d-4a96-ae5f-ce3905902e1a` 和原写入权回收，并缩容平台。

## 负向复跑

- `active` 打开 Alice 的真实 Sandbox 后将 Bento Server 缩至 0，直接运行 `backup`，应得到存储未静默拒绝。恢复平台后运行浏览器 `release`。等待 Pod、附件和 CSI 挂载消失。
- 平台下线且沙盒静默时，在源库为 Alice 的 Workspace 插入一条具有唯一测试 ID、默认 `accepted` 状态的 `workspace_close_operation`。确认 `backup` 返回未决操作，删除本次合成记录，再生成正式备份。
- 封口后分别暂移私有可信记录，或复制可信记录并移去一条事件后用本次隔离密钥重新签名。运行 `restore` 确认保持锁定。还原原可信记录后，用 Kubernetes 临时改错对照 PVC 的 `bento-owner`，复验拒绝，再恢复原标签。每次检查无目标库、无 `release.json`、平台副本数为 0。

## 封口前源 PostgreSQL 丢失的隔离候选

上文验证计划切换。本节验证在独立记录已捕获、源库在封口前丢失的情况下，执行真实双 K3s 配对恢复和浏览器读回。隔离功能通过，生产 K8S-P08 仍受阻。

### 适用配置与操作顺序

1. 使用上文隔离配对备份入口，保持平台及旧写入端关闭，从冻结的源库取得并签名 `manifest.json`。此处以首次登记的恢复点说明启动顺序。滚动切换见下文。封闭的源日志不得重开。
2. 在独立于源 PostgreSQL 数据目录及恢复快照的 PostgreSQL 17 上安装 `scripts/recovery/external-ledger.sql`。保持 `fsync=on`。为源端专用登录授予 `bento_external` 的 `USAGE`，以及 `bento_external.admit(uuid,bigint,uuid,jsonb)` 和 `bento_external.identity(uuid)` 的 `EXECUTE`，不授予表写入权限。源服务账号使用仅自身可读的 libpq 服务文件中的 `bento-recovery-ledger`。运营端使用 `bento-recovery-operator` 连接同一独立实例，`bento-recovery-source` 连接原始源库。固定源端与运营端的连接身份和实例，凭据放在环境私有配置。
3. 运行 `node scripts/recovery/external-record.mjs init MANIFEST KEY`。在放行源写入前，用运营账号在源端执行 `psql -v ON_ERROR_STOP=1 -v stream_id=ID -v start_position=POSITION -f scripts/recovery/external-capture.sql`。安装前须核实原有五类记录触发器仍存在且为 `ENABLE ALWAYS`。安装脚本核对源日志 ID 和当前位置。保持停写，首次运行 `capture`，核实源日志 ID、捕获触发器和流的随机捕获标识后激活独立流。源端通过登记连接读取此标识，运营端必须从同一独立流读到相同值。先确认激活成功、源只连接指定独立实例，再放行写入。未激活的流无法登记或签发恢复凭据。
4. 在源服务期间运行 `node scripts/recovery/external-record.mjs capture MANIFEST KEY`，它只确认能从源已提交视图读到、且与独立库登记完全一致的事件。登记在源事务写入日志时发生，独立数据库持久提交后源事务才可继续。登记、确认和封闭通过独立流同一行上的锁串行执行。源事务回滚或提交后尚未确认，都留下未决记录。用独立事件票据区分同一位置的不同尝试，只有已确认的提交占用可信位置。事务对账及恢复点滚动见下文。
5. 在确认源丢失且隔离旧入口、旧卷写入端后运行 `node scripts/recovery/external-record.mjs freeze MANIFEST KEY CUTOVER_OUTPUT`。它只访问独立数据库。封闭先持久提交，之后检查恢复点签名绑定、位置连续性、全部登记已确认、销毁投影和封闭后的末端。失败时无签名产物，流保持封闭。切换凭据格式可供现有恢复投影读取。恢复与开放仍需验证停写、绑定和产物完整性。

可信边界包括两个实例的独占运营权限，源捕获安装后的数据库 DDL、触发器、连接配置不可旁路，独立数据库及其信任配置不得回滚、克隆、替换或与源及配对快照共同丢失。签名证明产物来源与绑定，独立数据库上的同步登记及冻结协议提供最终覆盖证据。生产仍需核准独立故障域、凭据及传输认证、权限隔离和变更管控、介质防回滚及高可用、负载、保留及 RTO/RPO。只把异步采集任务跑完当作检查点无法证明最终覆盖。

### 双 K3s 接入

配对恢复入口支持 `arm-external`、`capture-external` 和 `seal-external`，沿用原有 `restore` 和 `open`。这三个动作使用同一份配对备份和可信密钥。源库丢失演练固定使用 `BENTO_RECOVERY_FIXTURE=source-loss`。参数取自[恢复夹具定义](../../../scripts/recovery/fixtures.mjs)的对应条目。`FIXTURE_NAME` 取 `name`，`FIXTURE_DOMAIN` 取 `domain`。使用专用 Lima Docker guest 时，另设 `BENTO_RECOVERY_DOCKER_CONTEXT=${FIXTURE_NAME}-lima` 并将夹具端口转发到客户端回环地址。沿用 [介质复跑顺序](BEN-10-05-BACKUP-RETENTION-VERIFICATION.md#复跑顺序)的受控备份与回执约定，以一个登记版本完成源库丢失试验。

1. 创建专用桥接网络 `${FIXTURE_NAME}`（`专用子网（前缀长度 28）`），网络和容器使用 `bento.run=${FIXTURE_NAME}` 标签。平台、沙盒、数据库、Keycloak、独立 PostgreSQL 17 的容器名分别以 `-platform`、`-sandbox`、`-db`、`-keycloak`、`-recovery-ledger` 结尾，固定地址末位分别为 2–6。平台 HTTP 入口绑定 `127.0.0.1:${BENTO_RECOVERY_PORT}` 转发至容器 `30443/tcp`，域名使用 `${FIXTURE_DOMAIN}` 的隔离测试子域，沙盒节点名为 `${FIXTURE_NAME}-sandbox`。禁止复用其他夹具或其数据。
2. 专用 Docker 卷以 `${FIXTURE_NAME}-` 开头。两个 K3s 的 `/var/lib/rancher/k3s` 分别使用 `platform`、`sandbox` 后缀，`/var/lib/kubelet` 使用对应的 `platform-kubelet`、`sandbox-kubelet`。Keycloak 数据卷用 `keycloak`。源数据库、目标数据库、独立数据库分别用 `source`、`target`、`ledger`，后者容器另标记 `bento.recovery=external-ledger`。按上节安装独立库及源端服务文件。运营连接使用容器内 `postgres` 的本地套接字。
3. 平台停写后执行 `backup PAIR KEY RETENTION_SECONDS`，再执行 `arm-external PAIR KEY`。此步骤在源库仍可访问时验证受控介质清册锚点，并把该值与配对清单的认证值存入独立日志。源丢失后，恢复与对账使用独立锚点重新核对整份清册。实测使用首次登记时的清册版本。发布后改变清册时，需要完成下文的恢复点切换，独立记录才接受更新后的清册。从浏览器完成备份后变更，关停平台，再执行 `capture-external PAIR KEY`。若演练选用已到期归档，源库仍可访问时先用 `reconcile` 取得原操作绑定的签名处置回执。
4. 使用新目标 PostgreSQL 提供夹具数据库服务，原地址只暴露全新实例。复核旧源实例和数据卷已移除、源库与计划切换保留库均不存在。执行 `seal-external PAIR KEY` 只访问独立记录及目标侧门禁。该动作将签名切换凭据写入已登记版本的可信证据目录。
5. 用 `restore PAIR KEY` 回放，再用 `open PAIR KEY` 复核清册与处置回执、控制面、原绑定及卷读回。使用浏览器的 `verify` 和 `disposition` 核对原操作和对照文件。缺可信凭据或回执时，保持 Bento Server 为 0。

### PostgreSQL 17 独立介质演练

从仓库根运行 `node scripts/recovery/external-record-smoke.mjs`。它在所选 Docker context 的专用无入口网络运行源、独立记录及目标三个 PostgreSQL 17 容器，清理仅作用于本次命名空间。演练在真实源库生成逻辑备份及配对文件清单，再提交撤权、销毁受理与在线删除，最后物理移除源容器和其数据卷。在无源方式下冻结并核对位置 1–3。读回目标数据库验证已有会话清空、撤权及销毁成员无法再次登录、对照成员能登录并按原绑定核对本地夹具文件摘要。未激活的流、覆盖不全的已提交撤权、回滚未决、冻结后的新登记、签名无效、事件缺口和清单错绑均拒绝。此处的数据和登录验证使用 PostgreSQL 夹具、现有恢复登录门禁与本地文件，不包含 Kubernetes、生产数据库模式、CSI 或浏览器。

### 2026-12-12 独立日志恢复（`source-loss`）Lima 双 K3s 实测

使用 `${FIXTURE_NAME}-lima`，Lima/VZ Ubuntu 24.04、Docker 29.10.2、4 vCPU、8 GiB RAM、35 GiB 磁盘。源、目标、独立记录使用不同的 PostgreSQL 17.12 数据卷。双 K3s v1.34.1+k3s1、HostPath CSI 1.17.1、Keycloak 26.8.2、Chrome 158。两个集群只运行该隔离夹具。下列时间为上海时间。

- 配对、捕获、销毁使用 `8d6e006f4ab875e57d647eb128faaf8081fc2bd7` 的恢复工具，服务包含主干 `50226e4`，镜像索引为 `sha256:de30698fb48580c4adecd77bc003622b3c3b4d2befa4bf9bbdf80b7fa637f7b5`。恢复和开放阶段基于同步主干 `03d2e65` 的集成提交 `76c49966279b4f063f59fcf19670d88c2a26507f`，服务镜像索引为 `sha256:7ceddea2dc394b54892665246fb200f3fc141546024d5a708a2997d988ea0d07`。该主干更新涉及处置页标签。
- 16:26:52.969 从日志位置 1 生成三份原卷归档。通过浏览器退出、撤权和销毁，原销毁操作为 `dd9a471a-4f94-4933-a37b-c3d9c0823ba0`。处置回执于 16:29:27.627 生成，只有销毁对象的归档被移除。删除源容器及源数据卷后，独立记录于 16:29:32.484 冻结，确认位置 2–16 连续、15 条均已确认。新目标的 PostgreSQL system identifier 与源不同。
- 分别制造有签名但错绑的清册、切换凭据缺失、错误签名、有效签名但有序号缺口、处置回执缺失和原 PVC 错绑。每次拒绝后均读回 Bento Server 为 0，目标库和开放凭据均未生成。通过签名清单恢复原 PVC 的 `bento-owner` 后才允许恢复。在目标恢复完成后再次临时移走处置回执，开放仍被拒绝。
- 恢复前从对照原卷移走 PDF 和 `.dsh`。正常 OIDC 登录并重开原 Workspace 后，在原路径读回 337 字节 PDF，SHA-256 为 `64ba9509d8359fbe4f68bdf31fa46fc3ad9ff4e685de51f85e7313efdc7abfc2`，原生 DSH 的主题设置也读回一致。旧门户会话和旧网关凭据各三组返回 401。已撤权和已销毁成员即使经 OIDC 新登录也返回 401。已销毁 Workspace 的 PVC 和 CSI 目录仍缺失，同一操作在线删除仍为 `confirmed`，备份处置重建后仍为 `expired_disposed`，时间与原回执一致。
- 共享 Docker Desktop 尝试曾遇到全局 OOM。Lima 首轮在源卷删除后暴露受控清册仍依赖源库的问题，补上独立清册锚点后从新夹具重跑。最终运行首次开放后的浏览器请求遇到 HTTP 502，待入口读回实际 401 后重跑验证，全部会话断言按 401 通过。以上失败未计为通过证据。最终运行另通过根目录 `npm run check` 与独立 PostgreSQL 冒烟。

## 恢复点滚动与事务对账

### 支持范围与部署

适用于同一受控介质和工作负载的计划内备份滚动，以及最新活动恢复点上的源 PostgreSQL 丢失恢复。使用 PostgreSQL 17、独立持久记录实例和静默 HostPath CSI 原卷。源和独立实例的 `fsync` 必须启用，禁止回滚或克隆可信源身份、回收旧源地址并保留旧库，或在恢复前重建 CSI 对象。K8S-P08 单独验收正式故障域、规模和时限。

- 新建独立实例按上文执行 [记录库安装 SQL](../../../scripts/recovery/external-ledger.sql)，并设置专用捕获角色和源端 libpq 服务。旧的单点记录库须先隔离平台和采集器，然后执行 [升级 SQL](../../../scripts/recovery/external-ledger-upgrade.sql)。在源库仍可读时，使用源日志 ID 和**当前**位置重新执行 [源端捕获 SQL](../../../scripts/recovery/external-capture.sql)。既有票据仍可用精确的源已提交行确认。旧票据缺少事务号，无法用事务状态证明回滚。
- 使用上述双 K3s 配置的独立命名空间。设置 `BENTO_RECOVERY_FIXTURE=source-loss-replay`。容器及卷前缀为 `${FIXTURE_NAME}`，桥接子网为 `专用子网（前缀长度 28）`，入口 `127.0.0.1:${BENTO_RECOVERY_PORT}`，测试域 `${FIXTURE_DOMAIN}`，沙盒节点 `${FIXTURE_NAME}-sandbox`。独立 Lima Docker context 使用 `BENTO_RECOVERY_DOCKER_CONTEXT=${FIXTURE_NAME}-lima`。夹具只使用合成账号。生产主机的凭据和数据不得装入夹具。
- 每条已登记记录都有独立票据及源事务号。独立库原子累计登记数，封口和发布均核对实际登记数，可发现尾部记录丢失。对账以精确匹配的已提交日志行确认提交，以 PostgreSQL 返回 `aborted` 确认回滚。在途、源事务状态已不可读、顶层提交但找不到对应票据（例如 savepoint 撤销）的记录保持未知。出现未知记录时，保持锁定。源库丢失后只能依据独立库中已落盘的对账结果。
- 切换沿用同一源日志 ID 和事务序号。独立库在一次提交中核对前一活动恢复点、已提交事件的连续性、未决票据和清册锚点，并发布新恢复点。旧恢复点的绑定留作审计。每个世代仍可按受控介质规则保留和处置。若在备份完成与切换提交之间丢失源库，清册与当前独立锚点不一致时保持锁定。
- 停写由共享的恢复入口核对。每次备份和发布前确认服务副本数为 0、旧平台连接和准备事务已结束、原 Sandbox 已释放且无存储消费者。发布核对配对数据库归档摘要、所有卷档案、原卷身份与目录树。恢复时仅放行经保存和回放后仍授权的成员。恢复点之后的普通文件写入属于数据缺失范围，授权和销毁记录须覆盖到独立库封口。

### 复跑顺序

沿用上文准备、初始化和停写步骤。只有在指令成功且门禁条件成立后才恢复源服务。现有介质清册必须覆盖全部版本。备份阶段失败时，排除原写入端后用相同的目录名和期限重试。工具将未完成档案移到可信目录保留，因此本次测试要求两处位于同一文件系统。进程异常退出留下锁目录时，由独占运营者核实旧进程已经退出，再移除空的锁目录。清册替换中断时，仍可访问的源库清册锚点用于确认已落盘的暂存清册。

```sh
node scripts/recovery/paired-recovery.mjs backup "$point1" "$key" "$retention"
node scripts/recovery/paired-recovery.mjs arm-external "$point1" "$key"
# 分别生成一笔回滚和一笔提交，检查对账的 rolledBack、committed 和 unknown。
node scripts/recovery/paired-recovery.mjs capture-external "$point1" "$key"
node scripts/recovery/paired-recovery.mjs backup "$point2" "$key" "$retention"
node scripts/recovery/paired-recovery.mjs promote-external "$point2" "$key" "$point1"
# 如果响应中断，保持停写，重跑同一切换命令。
node scripts/recovery/paired-recovery.mjs promote-external "$point2" "$key" "$point1"
node scripts/recovery/paired-recovery.mjs backup "$point3" "$key" "$retention"
node scripts/recovery/paired-recovery.mjs promote-external "$point3" "$key" "$point2"
# 恢复源服务，通过浏览器执行 mutate，再确认所有写入端已关闭。
node scripts/recovery/paired-recovery.mjs capture-external "$point3" "$key"
# 在本次测试夹具删除源实例及其数据卷，启动独立、全新的目标实例。
node scripts/recovery/paired-recovery.mjs seal-external "$point3" "$key"
node scripts/recovery/paired-recovery.mjs restore "$point3" "$key"
node scripts/recovery/paired-recovery.mjs open "$point3" "$key"
```

源丢失后，使用上一代的配对目录、移走签名封口、提供有效签名但有缺口的记录或临时替换原 PVC 归属，应在开放前拒绝。已生成处置回执的演练，在恢复后以原销毁操作再次执行 `reconcile`，然后设置 `BENTO_EXPECT_BACKUP_STATE=expired_disposed` 运行浏览器的 `disposition`。对照使用 [浏览器验证入口](../../../scripts/recovery/verify-recovery-browser.mjs)核对六个旧凭据、两类被拒的新登录和合法成员原路径读回。独立数据库演练使用 `node scripts/recovery/external-record-smoke.mjs`，包含切换提交响应丢失、同位置回滚后重用、过期恢复点、未知事务和源库删除。恢复和放行失败时保持平台副本数为 0 并保留证据。

### 2026-12-12 独立日志恢复（`source-loss-replay`）Lima 双 K3s 实测

在任务仓库的 `codex/ben-11-02-recovery-c` 工作树执行。起点为 `25f2c43`，Bento Server 镜像索引为 `sha256:9f0ca6bcc1adc7bc25c3ff7c4504ef3deaf24eb744b354ddffba50eea91e669b`。使用本工作树恢复脚本、Lima/VZ Ubuntu 26.04、Docker 29.10.2、双 K3s v1.34.1+k3s1、HostPath CSI 1.17.1、PostgreSQL 17.12、Keycloak 26.8.2、Node 24.19.0 和 Chrome。源、目标、独立记录使用不同的数据卷，私有演练回执保存在本机 `ben-11-02-c-loss.5umNOR` 目录。下列时间为上海时间。

- 首次采集见到尚未卸载的 CSI 附件，保持平台为 0 并拒绝备份。附件清空后以相同版本名重试，保留之前的未完成目录。18:53:14、18:53:21、18:53:37 生成位置 1、2、3 的三个配对恢复点，各有三个原卷归档。位置 2 的首次尝试回滚，同一位置的再尝试提交。第一次对账为提交 1、回滚 1、未知 0。
- 完成位置 1→2 和 2→3 两次切换，第一条切换命令重投后读回完全相同的位置和时刻。独立 PostgreSQL 冒烟模拟切换已提交但响应丢失，重投成功。另验证已提交但未经确认、结果未知、缺失尾部票据和未激活记录均拒绝封口。
- 保留期满后，以原销毁操作 `88f0e257-32ce-436b-81b8-b268d5a0bce1` 处置三个版本中的同一销毁卷归档。实际删除源容器及其数据卷，使用不同的 PostgreSQL system identifier 启动空目标。18:55:18 从独立记录封口，覆盖位置 4–18 的 15 条事件。封口前对账合计提交 17、回滚 1、未知 0。
- 验证上一代封口、缺失封口、错误签名、有效签名但中间有缺口、处置回执缺失及原 PVC 错绑都会拒绝。在每个恢复前负向样本后，平台副本数为 0、目标库和放行凭据尚不存在。恢复完成后再次移走处置回执，开放仍被拒绝。负向错绑结束后，从签名清单核对原归属标签，并修正演练脚本第一次复原标签时误填的成员 ID，随后才继续恢复。
- 恢复前从对照原卷移出 PDF 和 `.dsh`。待新入口返回 401 后复跑浏览器，三份旧门户会话、三份旧 Gateway 凭据及两名撤权或销毁成员的新会话均被拒绝。对照成员经 OIDC 从原 Workspace `1d63b1ed-137c-4d66-8b7b-5d7ed2cffe66` 的原路径读回 337 字节，SHA-256 为 `64ba9509d8359fbe4f68bdf31fa46fc3ad9ff4e685de51f85e7313efdc7abfc2`，原生 DSH 配置一致。原 PVC/PV UID 为 `377bedcd-7e2d-4599-adf2-727e008dfbf4/188fccf5-7c7d-422b-949e-bff1e3762340`。首次入口探测遇到短暂 502，未计入会话拒绝证据。
- 以原销毁操作重建目标库的备份处置投影后，浏览器读回在线删除 `confirmed` 和备份 `expired_disposed`，处置时刻与源丢失前回执一致。已销毁 PVC 和原 CSI 后端目录仍缺失。对照 Workspace 正常释放，随后将平台缩容至 0。独立库旧版本升级、PostgreSQL 冒烟和 `npm run check` 通过。

## 2026-12-16 功能验收

按 MASTER 核准的小规模等效范围，测试人员判定应用通过，提交独立复核。生产 P03、K8S-P08 仍受阻。下表的历史观测来自本文同日各节（2026-12-12），私有浏览器、签名与卷原件限原线管理员访问，本次未重新读取。以日志 ID、操作 ID、镜像和摘要定位，跨版本仅沿用对应行为。

| 断言                           | 实测与沿用范围                                                                                                                                                                                                 | 差异及组合风险                                                                                                                                                                                                          |
| ------------------------------ | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| 先配对再撤权、销毁，开放前核对 | B 服务 c9c4e09，日志 edd79f7a，位置 1→16。原操作 eda03cec 在线删除，撤权、销毁卷不发布，只有 Alice 放行。缺记录、缺一条、错绑时均为零副本，无目标库和放行凭据                                                  | 此路径需源库存活到封口。源丢失另用 B 工具 8d6e006、开放 76c4996 及 C 的独立记录演练                                                                                                                                     |
| 平台状态丢失、重试和覆盖       | C 起点 25f2c43，原件 ben-11-02-c-loss.5umNOR，三代切换两次，重投第一次切换一致，提交 17、回滚 1、未知 0。删源卷后从位置 3 恢复，补 4–18。旧封口及缺口拒绝，开放前移走处置回执仍拒绝                            | 比对 C 交付 b0770b2 与 d315295，external-record、捕获、登录门禁和浏览器脚本未变。再验回滚位置复用、响应丢失、尾部缺失与签名                                                                                             |
| 误删、损坏、原绑定与旧授权     | C 移出 PDF 和 .dsh 后经 OIDC 在原 Workspace 1d63b1ed 读回上节 337 字节摘要及配置。三个门户和三个 Gateway 旧凭据、两名受限成员新登录全部拒绝。操作 88f0e257 对应 PVC 和目录仍不存在。补验两种文件扰动及新库准入 | Gateway 增加绑定状态查询和审计，销毁回放原绑定校验移至 destruction-replay，介质新增登记和跨代重开证明。当前 Go 三包及 retention 三例通过。浏览器和真实卷结论沿用历史同绑定、原 CSI 句柄场景，不外推跨集群重建或异机处置 |

### 本次运行与复跑

基线 d3152953e93233be5cff5a0f99e363a070ce2cf1。测试主机的版本 `ef664e1` 与基线恢复脚本无差异，五容器退出，127.0.0.1:${PORTAL_PORT} 拒绝连接。未启动常驻服务。Node 24.14.1 直接执行本次源码副本，postgres:17 为 82903352d6fa。默认网络池耗尽的首试未建网。复核路由后使用独立内部网络专用子网（前缀长度 28），无发布端口。三个新 PostgreSQL 容器各限 512 MiB，独立匿名卷。

- bento-recovery-c4a77682 的流 ff656964-66ad-4b28-b8e5-8f37e144bf77 于 UTC 07:24:47.874595 取位置 0。先校验 dump SHA-256 `4ed0262a929c949f6501bc3fc9651e7dfaaabbe17a7c24ad23cf03a5295a44fc` 和单文件副本，再追加一次 post-point write、撤权及销毁。缺失范围为点后这一次文件覆盖，权限与销毁事件 1–3 全部补齐。
- 删除源容器及卷后，缺文件、错误签名和事件缺口均抛错，目标尚无绑定表。核对通过后在新库事务内清空旧会话并回放，旧会话数为 0。revoked、destroyed 插入新会话均命中 authentication is quarantined。损坏后及删除后分别从副本读回 `a846fc5e06f1cec72a8129f44df6976095b7bb67643972be06d05dae85dfd302`，control 登录关联 w-control、v-control。此处使用简化表和临时文件，未模拟 CSI 或浏览器。
- 脚本 finally 对专属容器执行 rm -fv 并删除网络和临时文件。回查运行名无容器和网络，远端临时目录已删除。未单独采集匿名卷 ID。

原件 `e2e/evidence/BEN-11-02/d315295-01/` 下保留 run.log、result.log、cleanup、tests、go-fresh.log、本轮补丁和 recovery 副本。补丁仅在运行副本上选择允许 default context 的夹具配置、限定资源并增强文件与拒绝断言。复跑前确认专属子网空闲，将该 recovery 副本传入新的私有目录，在该目录运行第一组命令。后两条在基线仓库根执行。

```sh
sha256sum recovery/external-record-smoke.mjs # c57771a5f273095dc03fa4758a20b5216b0ac8866272d5aba7cbaafd918532b5
node recovery/external-record-smoke.mjs
node --test recovery/retention.test.mjs
(cd apps/bento-server && go test -count=1 ./internal/gateway ./internal/server ./internal/workspace)
```

生产恢复条件由平台运维提供独立可信记录、故障域与备份留存策略，业务及容量负责人核准规模和写入负载，运维在该规模下实测 RTO ≤ 4 小时、RPO ≤ 24 小时并提交 P03/K8S-P08。隔离耗时不用于生产判定。

## 2026-12-16 恢复报告的潜在缺失区间

基于 `4a3f2f6cff3fcf5b443879a9302eb70414eb1dbd` 的本次增量回归通过。撤权事件数不能用于推算文件损失。回归测试使用相同日志位置和不同时间，核对潜在缺失区间、还原对象和未知明细，并覆盖时间倒置与日志流错配。签名报告生成路径已加入该字段，本轮未重跑双集群恢复。

```sh
node --test scripts/recovery/retention.test.mjs
```
