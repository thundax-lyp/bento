# BEN-10-05 受控配对备份保留与到期处置

适用 [BEN-10-05](../../10-requirements/BENTO-REQUIREMENTS.md#ben-10-workspace-销毁)、[K8S-P08](../KUBERNETES-PRODUCTION-CHECKLIST.md#k8s-p08-备份配对还原和防止旧授权复活) 及 [配对恢复基线](BEN-11-02-PAIRED-RECOVERY-VERIFICATION.md)。

**BEN-10-05 功能验收通过。** 见本文末尾隔离恢复复验。生产专项仍见 BEN-P03。

## 隔离边界

- 仅使用专属双 K3s、PostgreSQL、Keycloak 和 HostPath CSI。受控介质为初始为空的私有目录。外部私有目录持有签名密钥、清册、可信封口、先行处置记录和处置回执。源 PostgreSQL 在排除于配对转储的 schema 中保存清册标识及当前签名。清册初始化时已有 Workspace 的历史覆盖未确认。
- 在确定同一恢复点的卷与 PostgreSQL 状态前，平台下线且旧写入权已经回收。PostgreSQL 用同一个导出快照检查取回暂存和生成平台转储。快照中仍有暂存字节时拒绝生成转储。平台转储保留绑定及操作元数据，省略介质投影数据。
- 管理员按原销毁操作运行一次介质对账。脚本在清册中核对所有登记版本，验证平台转储和目标归档，按各自期限处置符合条件的目标归档。回执关联原销毁操作、Workspace、卷、绑定版本、恢复点签名、归档摘要、保留期限和处置时间。保留其他归档及原恢复清单。回执和归档目录项的缺失均须回读，按相同证据重投沿用原回执。
- 生产介质、外部备份、介质底层物理擦除与文件系统快照、生产期限、值守调度及 RTO/RPO 仍需另验。本次处置验证范围为声明目录中的归档目录项。隔离场景依赖受信且独占的介质操作方。

## 复跑顺序

按 [复跑入口](BEN-11-02-PAIRED-RECOVERY-VERIFICATION.md#复跑入口) 准备候选镜像、同版本 HostPath 销毁观察者和浏览器工具。设置 `BENTO_RECOVERY_FIXTURE=managed`。使用已经授权的运营账号和新建的合成账号。浏览器工具可用本地私有环境中的 `BENTO_A01_OPERATOR_*` 指定现有运营账号，用 `BENTO_P08_ALICE_SUBJECT` 和 `BENTO_P08_BOB_SUBJECT` 指定待准入的合成账号，以现有 `BENTO_A01_ALICE_*` 和 `BENTO_A01_BOB_*` 提供其登录配置。

1. 在平台下线时执行 `init "$media" "$key"`。准备彼此分离的空介质与密钥所在目录，权限为 `0700`，密钥权限为 `0600`。在 `init` 之后运行浏览器 `prepare`，从正常入口创建、写入及释放 Workspace。
2. 保持平台下线与沙盒静默，分别执行 `backup "$media/short" "$key" 165` 和 `backup "$media/long" "$key" 325`。从正常浏览器入口运行 `mutate`，确认目标在线删除。用 `reconcile "$media" "$key" "$operation"` 发布介质结论，按原操作读回。对账失败时重读原操作核对待确认。
3. 平台下线后对每一版本运行 `seal`。短版本到期后运行 `reconcile` 并读回处置回执，确认长版本仍存在。临时移走可信回执或封口，检查恢复拒绝且没有开放凭据。还原可信材料后，用 `restore` 和 `open` 恢复短版本。通过浏览器 `verify` 验证旧凭据失效、对照 Workspace 的原路径与销毁操作可回读。
4. 恢复后重新运行 `reconcile`，核对长版本仍在保留期。到期后再次对账，然后用同一操作 ID 重投并比对回执字节及对照归档摘要。使用浏览器 `disposition` 及期望状态 `BENTO_EXPECT_BACKUP_STATE` 核对原操作的对外结论。

有清册与源锚分歧、未知版本、绑定错配或无回执的归档缺失时，保持待确认。执行中断造成的未完成捕获需要保留中断现场，由隔离操作方核对原介质与证据后恢复。仅凭归档缺失无法补发处置回执。恢复缺证据时保持平台下线，重新取得配对清单、原绑定、连续封口及匹配回执后重跑。

当前处置脚本先签署绑定原操作的意图，将到期归档改名为同目录的 `.disposing` 文件。确认签名移动记录落盘后再删除暂存文件，两处目录项都读回缺失后才写最终回执。同一操作在改名后或删除后中断时可依据这些记录重试。发布结论前将移动记录改为已完成记录。最终回执一旦缺失，已完成记录会阻止补发回执，原操作回到待确认。进程被强制终止可能遗留介质锁，隔离操作方确认原进程已终止且没有其他介质操作后，才可移除空锁目录并重投原操作。执行 `node --test scripts/recovery/retention.test.mjs` 可复现改名后中断、删除后中断、重投与无证据缺失。

## 2026-12-12 实测

双 K3s v1.34.1+k3s1、HostPath CSI 1.17.1、PostgreSQL 17.12、Keycloak 26.8.2。服务镜像索引为 `sha256:489efee6dec57fef1302d77e20e938ebfe60519419bacf45f35c47fcc62f8c35`。下表使用上海时间。

| 核对项             | 观测                                                                                                                                                                                                                                                                                                                                                 |
| ------------------ | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| 配对与正常处置     | 15:29:53.506 和 15:29:58.864 各生成一组配对恢复点，分别覆盖 5 个卷归档。三名合成成员在登记后创建 Workspace、写入及释放。通过门户退出、销毁及 HostPath 观察确认目标在线删除。原操作 `ce59677d-55ea-4014-89ea-74b559da7181`。                                                                                                                          |
| 保留期限及负例     | 原操作先回读在线删除已确认及备份待确认。运行对账后回读 `retained` 和 15:35:23.864。外来版本使原操作回到待确认。无回执地移走目标归档及用另一个归档替换时均拒绝。还原介质后重新核对成功。                                                                                                                                                              |
| 第一版本到期       | 短版本到期后，目标归档在声明介质中缺失，留有一份签名处置回执。重投前后回执摘要一致，长版本目标归档仍存在。另外 8 个卷归档的摘要与处置前逐一相等。                                                                                                                                                                                                    |
| 可信恢复门禁       | 两个恢复点的封口均从日志位置 3 连续至 18。缺处置回执、缺封口和有签名但存在序号缺口的封口均拒绝恢复，目标库和开放凭据未生成。复原可信证据后成功恢复短版本。开放前移走处置回执时仍拒绝开放。                                                                                                                                                           |
| 恢复后授权和原路径 | 三个旧门户会话、三个旧网关凭据均为 401。销毁及撤权成员经 OIDC 新登录后仍被拒绝。事先从对照原卷移出的 PDF 和 DSH 配置通过真实恢复回到原卷。浏览器读回原路径 337 字节，SHA-256 为 `64ba9509d8359fbe4f68bdf31fa46fc3ad9ff4e685de51f85e7313efdc7abfc2`。同一销毁操作仍为 `destroyed`，在线删除已确认。                                                   |
| 第二版本到期       | 恢复后的原操作先回到待确认，按清册重建投影后仍为 `retained`。长版本到期但尚未对账时再次回到待确认，15:35:26.233 回读 `expired_disposed` 及处置时间。两个目标归档均已缺失，两个回执保留，8 个对照归档的摘要未变。重投不改变回执或时间。换成有签名但关联其他操作的回执，或在版本目录放入未登记文件时，原操作回到待确认，恢复正确材料后回读原处置时间。 |

`npm run check` 及真实 PostgreSQL 上的 `TestDestructionRequestHTTP` 通过。后者验证运营与授权申请人回读相同状态、期限到达后退回待确认，以及处置时间独立投影。

## Linux 外部文件系统配置

本轮介质范围为独立挂载的 ext4 或 XFS 文件系统。处置回执证明声明目录的归档及暂存目录项都已删除。该口径覆盖单个 Workspace 归档，对象存储版本、底层快照、镜像副本和物理擦除须单独建立覆盖清册和处置证据。以下配置适用于本次测试双 K3s、HostPath CSI 和计划内配对恢复。

1. 按[恢复夹具定义](../../../scripts/recovery/fixtures.mjs)中的 `retention` 新建独占环境，使用全新 PostgreSQL、Keycloak、K3s 数据及合成账号。网络名和 `bento.run` 标签取自 `name`，平台、沙盒、数据库容器名分别追加 `-platform`、`-sandbox`、`-db`。使用夹具指定的网段、节点名、域名和回环端口。
2. 在运营主机挂载独立文件系统，建一个空的私有清册子目录 `inventory`，权限为 `0700`。签名密钥放在另一设备的私有运营目录，权限为 `0600`，长度至少 32 字节。挂载路径、设备和根目录身份登记进签名清册。挂载丢失或被替换时，查验失败，处置无法确认为成功。重挂导致设备编号或目录身份变化时，保留现场并单独核对介质及清册，禁止重新登记旧数据或跳过校验。
3. 从仓库根构建[运营工具镜像](../../../deploy/kubernetes/recovery/Dockerfile)。在仅承载隔离夹具的 Docker 主机上绑定 Docker socket。该工具使用 Docker 执行权限访问原 K3s 和 PostgreSQL，因此由独占的受信运营方运行。将 `FIXTURE_NAME` 设为夹具的 `name`。使用 Lima 上的独立 Docker 服务时，浏览器脚本额外设置 `BENTO_RECOVERY_DOCKER_CONTEXT=${FIXTURE_NAME}-lima`。

```sh
docker build -f deploy/kubernetes/recovery/Dockerfile -t bento-recovery-operator .
recovery() {
  docker run --rm --network none \
    --mount "type=bind,source=${BENTO_DOCKER_SOCKET:-/var/run/docker.sock},target=/var/run/docker.sock" \
    --mount "type=bind,source=$BENTO_EXT4_MOUNT,target=/media/bento" \
    --mount "type=bind,source=$BENTO_TRUSTED_DIR,target=/trusted" \
    -e BENTO_TEST_RUN_ID -e BENTO_RECOVERY_PORT -e BENTO_RECOVERY_SUBNET -e BENTO_RECOVERY_DOMAIN \
    bento-recovery-operator "$@"
}
recovery init /media/bento/inventory /trusted/key
# 启动平台，运行浏览器 prepare，再缩容平台并等待 Bento Server Pod 消失。
recovery backup /media/bento/inventory/short /trusted/key 300
recovery backup /media/bento/inventory/long /trusted/key 1800
# 启动平台，运行浏览器 mutate，记录原销毁操作 ID。
recovery reconcile /media/bento/inventory /trusted/key "$operation"
# 平台下线并静默后封口。短版本到期后先运行 reconcile。
recovery seal /media/bento/inventory/long /trusted/key
recovery restore /media/bento/inventory/long /trusted/key
recovery open /media/bento/inventory/long /trusted/key
```

浏览器入口设置 `BENTO_RECOVERY_FIXTURE=retention`，沿用上文浏览器步骤及同版本 HostPath 销毁观察者。分别在初始待确认、两个版本保留、短版本到期及两个版本处置后查询原操作。提前取走目标归档，或在原归档已处置后暂移其签名回执，再重试对账，均应维持待确认。恢复应使用仍在保留期的长版本，核对新 OIDC 会话对销毁和撤权对象仍拒绝，对照 Workspace 从原路径读回 PDF 和配置。生产保留期限、容量、自动值守和目标环境验收独立确认。

在外部挂载上重试未完成的备份登记时，旧文件转移到同一挂载的私有中断目录，避免跨设备改名。该目录在运营方对账并处置残留数据前会阻断备份处置确认。

## 2026-12-12 独立挂载实测

使用专用 Lima Ubuntu 26.04、Docker 29.10.2、双 K3s v1.34.1+k3s1、HostPath CSI 1.17.1、PostgreSQL 17.12 和 Keycloak 26.8.2。备份磁盘 `/dev/vdb1` 挂载为 ext4，运营容器读回该介质的设备号为 64785，可信密钥和回执目录的设备号为 46。配对清册登记时已有 Workspace 数量为 0。服务镜像索引为 `sha256:c2951a83aae7f3980bf54e1ac348b89a5d728ebeffe5b1a6089baa4acb49331a`。处置与恢复使用的运营镜像索引为 `sha256:cf684c8f263f48aeff15ef069680262e70e88c15e7032c1157fc5f08a851ae48`。时间均为上海时间。

- 通过浏览器登录，在三个合成 Workspace 中分别写入 337 字节 PDF 和 DSH 配置，正常释放后在 19:56:16.669、19:56:20.977 完成两组配对备份，各含三个卷归档。短版本保留 270 秒，截止 20:00:46.669，长版本保留 1,000 秒，截止 20:13:00.977。
- 经原入口受理退出及销毁，操作 `7332b789-21bf-4ffb-8748-c0de9ef25a47` 回读在线删除 `confirmed`、备份 `pending_confirmation`。登记对账后回读 `retained` 及长版本的截止时间。
- 运营容器未绑定外部介质、存在未对账的中断目录、临时移走长版本目标归档，三种情况均拒绝处置并经原入口回读 `pending_confirmation`。重新接回介质和归档并清理合成中断数据后，按原操作对账恢复 `retained`。
- 短版本自然到期后，在隔离运营容器用 `strace -f -e inject=unlink,unlinkat:error=EIO:when=1` 只中断本次对账中的归档删除。读回目标归档已改名为 `.disposing`、最终回执无文件，门户为 `pending_confirmation`。重投原操作于 20:00:53.387 完成短版本处置，长版本目标归档和对照归档的摘要均未变化。暂移短版本最终回执后原操作再次回到待确认，归还原回执并对账后回到 `retained`，回执字节保持一致。
- 20:01:02.132 为仍在保留期的长版本封口，连续覆盖日志位置 2 至 16。恢复前移走对照卷的原 PDF。恢复和开放后，3 个旧门户会话和 3 个旧网关凭据均返回 401。销毁与撤权成员经 OIDC 新登录仍无法打开 Workspace。同一销毁操作仍为 `destroyed`，在线删除为 `confirmed`。对照成员重开原卷，从原路径读回 337 字节，SHA-256 为 `64ba9509d8359fbe4f68bdf31fa46fc3ad9ff4e685de51f85e7313efdc7abfc2`，DSH 配置标记一致。恢复后按原操作对账仍为 `retained`，并正常释放对照卷。
- 长版本自然到期后，对账前回读 `pending_confirmation`。20:13:13.494 对账完成，两版本目标归档均已处置，原操作回读 `expired_disposed` 和处置时间。再次重投时长版本回执、处置时间及仍受保护的对照归档摘要均保持一致。
- 实现提交为 `b06120b`、`aae168d`、`ab388b6` 和 `83854c2`。补充期限表示范围校验后构建的运营镜像索引为 `sha256:0d319e05a779969675ddd2469ff5c4849d25b28138b948af002e78c686decd16`，用默认容器入口在恢复后重投成功。本次测试 `npm run check` 通过。另在已合入 BEN-10-04 的主干 `c10a408` 上用独立 PostgreSQL 执行 `TestDestructionRequestHTTP`，验证原申请人和运营方的备份状态读回、到期前后的状态转换，以及原销毁锁定。

## 2026-12-16 初验（历史阶段）

基线 `312e5eb` 与标记 `ef664e1` 的 Git 差异仅在 docs。本次仅扩展测试。常驻 /server SHA-256 与 BEN-10-04 记录相同，为 `27e7886f7ce75d8728362a9d85412d1ebb014dc932ddfc07435292f08c2758c9`。五容器运行，按门户域名访问 / 与 /login 均为 303，直接用回环 IP 为 404。dev realm 配置启用一个开发账号，未登录。库中一个准入主体、一个 Workspace、零条备份投影，静态 PVC 已绑定。未在常驻卷上销毁或恢复。

在隔离临时目录和独立 PostgreSQL 上验证应用断言。原始输出及巡检脚本存于测试主机的 `${EVIDENCE_ROOT}/BEN-10-05/c-312e5eb-01/`。从本 PR 仓库根执行，需本机 PostgreSQL 工具、Node 和 Go。

```sh
ssh "${TEST_SSH_TARGET:?}" 'cd "${EVIDENCE_ROOT:?}/BEN-10-05/c-312e5eb-01" && sha256sum -c SHA256SUMS && bash inspect.sh'
(
set -e
T=$(mktemp -d /tmp/ben1005.XXXXXX)
initdb -D "$T/db" -A trust -U bento >/dev/null
pg_ctl -D "$T/db" -l "$T/log" -o "-k $T -h ''" start
trap 'pg_ctl -D "$T/db" stop' EXIT
node --test scripts/recovery/retention.test.mjs
cd apps/bento-server
BENTO_WORKSPACE_TEST_DATABASE_URL="postgres://bento@/postgres?host=$T&sslmode=disable" go test -count=1 -v ./internal/workspace -run '^TestDestructionRequestHTTP$'
)
```

- HTTP 测试通过。原申请人和运营方查到在线删除 confirmed，保留期内有 backupRetainUntil，到期未对账回到 pending_confirmation，完成后有 backupDisposedAt 和 expired_disposed。这里直接写入合成投影，仅断言时间字段存在。
- Node 三项通过。临时文件模拟配对归档，数据库、签名和时钟使用测试替身。短版本改名及删除后中断均可续跑，缺最终回执时对账和恢复校验都拒绝。补齐证据和归档后仍保留长版本，推进时钟越过长版本期限后目标归档消失，重投保持处置投影和两份回执不变。另核对同卷重开证明和异机回执签名约束。
- 上述 ext4 记录支持当时的真实双版本、重新登录拒绝和对照卷读回。此后 `cf250f9`、`f0b40bb`、`5418afe` 改动授权、异机处置和历史卷证明，不能据此认定当前版本已完成恢复。现有单沙盒与上文双 K3s 专用夹具不匹配，未执行整套还原。需 MASTER 协调独占恢复窗口，平台方提供空白隔离目标、独立介质和可信记录，按上文全流程复验授权、销毁筛选、新会话拒绝及对照卷读回。
- 生产专项仍缺运营方核准的保留期限与恢复授权、备份方全介质及副本清册和到期凭证、平台方目标环境演练。短期限和合成投影无法证明生产覆盖。

## 2026-12-16 隔离恢复复验

用户授权按 #199 在等效隔离环境验证 BEN-10-05 应用断言。使用 `927b833` 构建 Linux amd64 Bento Server、HostPath 释放和销毁观察工具。同步到 `1154b02` 后核对 `git diff 927b833 1154b02 -- apps/bento-server/internal/workspace apps/bento-server/internal/environment scripts/recovery deploy/images/dsh` 为空。主干门户仅增加 stop 不受支持时的提示，不影响本次 K3s 路径和处置页。运行本 PR 的浏览器脚本。DSH 镜像标记 `ef664e1`，其构建目录与候选一致。原始记录位于 `e2e/evidence/BEN-10-05/c-927b833-02/`，包括组件摘要、集群 UID、阶段输出、归档与回执摘要。原始记录清单 SHA-256 为 `3a31d6df2b74254aa864417283d2841d5b3e3f3b4940cac20d83dd693ad435c0`。以下时间均为 UTC。

双 K3s v1.34.1+k3s1、Agent Sandbox 1.0.10、HostPath CSI 1.17.1、RWOP 1 GiB、PostgreSQL 17.11、Keycloak 26.8.2 和 Chromium。源库封口后隔离，目标为同一专用 PostgreSQL 实例中的新库 `bento_recovery`。归档和可信材料放在 ext4 的不同私有目录。实际停写、卷归档、登录、授权重放、过期删除和恢复读回均在专属夹具运行。短期限按真实时钟到期。生产 30 天滚动保留、全介质覆盖、独立故障域与目标负载指标仍按 BEN-P03 验证。

第一轮独立运营账号没有已验证卷，恢复门禁拒绝该账号查询（401）。保留该结果。两份目标归档最终处置于 07:29:06.338，重投时间及回执不变。第二轮在新库初始化前指定对照成员为运营方，原恢复白名单规则不变。仅使用第二轮同一操作串联完整断言。

### 第二轮断言

- 两次备份分别于 07:33:14.529 和 07:33:26.983 取到同一日志位置 1，各含三个卷。每个 Workspace 经原生 DSH 读回 374 字节 PDF 并写入独立配置标记。普通成员直接销毁返回 403，运营受理后原操作 `2138407e-bba0-4598-b8e4-42087e17e350` 在 07:33:56.389 确认在线删除。门户处置页和操作 API 均显示已确认、备份仍在保留期，截止 07:39:26.983。首次查询误用了第一轮运营配置，返回 401，切回第二轮运营账号后完成核对。此处验证授权运营用户界面。原申请人查询由上节独立 HTTP 测试覆盖。
- 暂移长版本目标归档后对账拒绝，门户待确认，归还后六份归档摘要一致。短版 07:35:19.529 到期，先待确认，对账后仅处置一份，长版期限不变。暂移短版最终回执后对账再次拒绝，门户待确认。归还原件后同操作重投，短版回执摘要未变。改名和删除中断续跑由本 PR 的介质测试覆盖。
- 长版封口覆盖位置 2 至 16。错误密钥和缺封口分别拒绝，目标库数量和应用副本数都为零。归还封口并移走对照卷原 PDF 后，从仍含销毁对象的长版恢复。被销毁与撤权的两个成员列为 blocked，仅对照 Workspace `f7a61e55-1845-4a13-b801-344587892746` 可开放。恢复后仍按原操作回读已确认和同一保留期限，五份尚存归档摘要均未变。
- 三个旧门户会话、三个旧 Gateway 凭据访问各自应用根路径均返回 401。已销毁与仅撤权成员重新经 OIDC 登录后查询默认 Workspace 仍为 401。原操作仍为 destroyed 和 confirmed。对照成员从原路径读回 374 字节，SHA-256 为 `177b7eea1330050a0dc47e54433ff2117a1635e15a4facc8dc313af8e88716c2`，DSH 配置标记一致。恢复库查得 PVC/PV UID 组合 `8669f105-2606-416d-baf6-98cc07c26e72/cc275ab0-0730-454c-b8e9-25e9945b999b` 与备份前一致。
- 对照正常释放。首次到期检查早于长版截止，两次页面预期未满足，对账仍仅处置一份。确认跨过截止点后，原操作显示待确认，07:39:39.228 对账完成，门户显示“到期处置已确认”及对应时间。两个目标归档均不存在，重投后处置时间、两份签名回执和四份非目标归档的 SHA-256 均未改变。

### 复跑条件与命令

使用上文 `managed` 夹具，创建全新空库和专属介质。Docker 仅连接已核准的本次测试夹具。在平台和沙盒的专属 K3s 中部署同版 Server、DSH 和两个 HostPath 观察工具，沙盒容器 hostname 和节点均为 `${FIXTURE_NAME}-sandbox`。预准入 ALICE 和 BOB，配置 ALICE 为运营方，第三个合成账号使用 realm 中的 unadmitted。私有账号文件包含 ALICE、BOB、DENIED 的 BENTO_A01 登录变量，不设置 BENTO_A01_OPERATOR_USER。旧版 PDF 插件已移出当前镜像。浏览器工具核对合成写入 Pod UID 后预置 PDF，通过原生 DSH 读回并写入 DSH 配置。此处不验收上传功能。

在仓库根设置 `fixture`（含 ca.crt、tls-spki.txt、realm.json、smoke.pdf、second.env）、`playwright`（Playwright 模块绝对路径）、`BENTO_RECOVERY_BROWSER`（Chromium 可执行文件）、`run`（新建私有目录）。下列命令按阶段运行，浏览器端能访问本次测试回环入口，运营端的 media 和 trusted 必须始终位于同一台运营主机。

```bash
set -eo pipefail
umask 077
export BENTO_RECOVERY_FIXTURE=managed NODE_EXTRA_CA_CERTS="$fixture/ca.crt"
FIXTURE_NAME=$(node --input-type=module -e 'import {recoveryFixture} from "./scripts/recovery/fixtures.mjs"; console.log(recoveryFixture().name)')
mkdir "$run/media" "$run/trusted"
openssl rand 32 > "$run/trusted/key"
p() { docker --context "${DOCKER_CONTEXT:?}" exec "${FIXTURE_NAME:?}"-platform kubectl -n bento-platform "$@"; }
offline() {
    p scale deployment/bento-server --replicas=0
    p wait --for=delete pod -l app.kubernetes.io/name=bento-server --timeout=120s
}
online() {
    p scale deployment/bento-server --replicas=1
    p rollout status deployment/bento-server --timeout=120s
}
rec() {
    node scripts/recovery/paired-recovery.mjs "$1" "$run/media${2:+/$2}" "$run/trusted/key" "${3:-}"
}
browser() {
    BENTO_EXPECT_BACKUP_STATE="$2" node --env-file="$fixture/second.env" \
        scripts/recovery/verify-recovery-browser.mjs "$1" "$fixture" "$run/state.json" "$playwright"
}
offline
rec init
online
browser prepare
offline
rec backup short 125
rec backup long 360
sha256sum "$run"/media/*/*.tar > "$run/initial.sha256"
online
browser mutate
operation=$(node -p 'require(process.argv[1]).destruction.operationId' "$run/state.json")
rec reconcile "" "$operation"
browser disposition retained
target=$(node -p 'require(process.argv[1]).body.archives.find(a=>a.row.workspace_id===require(process.argv[2]).subjects.bob.workspaceId).identity.handle' "$run/media/long/manifest.json" "$run/state.json")
mv "$run/media/long/$target.tar" "$run/trusted/held.tar"
if rec reconcile "" "$operation"; then exit 1; fi
mv "$run/trusted/held.tar" "$run/media/long/$target.tar"
browser disposition pending_confirmation
rec reconcile "" "$operation"
sha256sum -c "$run/initial.sha256"
browser disposition retained
# 短版本自然到期后
browser disposition pending_confirmation
rec reconcile "" "$operation"
browser disposition retained
control="$run/trusted/retention"
receipt=$(echo "$control"/short.*.disposed.json)
sha256sum "$receipt" > "$run/short.sha256"
mv "$receipt" "$receipt.held"
if rec reconcile "" "$operation"; then exit 1; fi
mv "$receipt.held" "$receipt"
browser disposition pending_confirmation
rec reconcile "" "$operation"
sha256sum -c "$run/short.sha256"
offline
rec seal long
openssl rand 32 > "$run/trusted/other-key"
if node scripts/recovery/paired-recovery.mjs restore "$run/media/long" "$run/trusted/other-key"; then exit 1; fi
seal="$control/seal-long.json"
mv "$seal" "$seal.held"
if rec restore long; then exit 1; fi
mv "$seal.held" "$seal"
docker --context "${DOCKER_CONTEXT:?}" exec "${FIXTURE_NAME:?}"-db psql -U bento -d postgres -Atc \
    "select count(*) from pg_database where datname='bento_recovery'" | grep -x 0
p get deployment bento-server -o jsonpath='{.spec.replicas}' | grep -x 0
# 仅在停写的专属沙盒中暂移对照文件
file=$(node -p 'require(process.argv[1]).subjects.alice.source.name' "$run/state.json")
handle=$(node -p 'require(process.argv[1]).body.archives.find(a=>a.row.workspace_id===require(process.argv[2]).subjects.alice.workspaceId).identity.handle' "$run/media/long/manifest.json" "$run/state.json")
docker --context "${DOCKER_CONTEXT:?}" exec "${FIXTURE_NAME:?}"-sandbox mv "/var/lib/csi-hostpath-data/$handle/$file" /tmp/prior2.pdf
rec restore long
rec open long
p rollout status deployment/bento-server --timeout=90s
rec reconcile "" "$operation"
browser disposition retained
browser verify
browser release-restored
# 长版本自然到期后
browser disposition pending_confirmation
rec reconcile "" "$operation"
sha256sum "$control"/*.disposed.json > "$run/final.sha256"
rec reconcile "" "$operation"
sha256sum -c "$run/final.sha256"
sha256sum -c --ignore-missing "$run/initial.sha256"
browser disposition expired_disposed
```
