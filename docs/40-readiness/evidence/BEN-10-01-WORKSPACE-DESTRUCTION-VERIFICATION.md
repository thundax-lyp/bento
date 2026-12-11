# BEN-10-01 Workspace 销毁联合证据

记录申请、运营确认、锁定及原卷删除分阶段验证。分阶段证据按各自环境和输入保留，实际运行源码 SHA 在现存记录中未逐轮核实。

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

## 历史验收记录

复跑历史 Provider 删除需要独占 K3s、HostPath CSI、`destroy-test` 模板及 `bento-destroy-rwop` StorageClass。设置 `BENTO_DESTRUCTION_TEST_KUBECONFIG`、`BENTO_STOP_TEST_NODE` 和 `BENTO_DESTRUCTION_TEST_NAMESPACE`，命名空间须以 `bento-destruction-test-` 开头。从仓库根运行。

```sh
go -C apps/bento-server test ./internal/environment -run '^TestKubernetesDestroyWithLocalCSI$' -count=1 -v
```

2026-12-09，基于 `89d0d25` 的 [Provider 销毁测试](../../../apps/bento-server/internal/environment/destruction_integration_test.go)在独立 K3s v1.34.1 命名空间使用 CSI HostPath v1.17.1 验证。删除前核对原卷上的 Workspace 文件和 DSH 历史、附件与配置测试文件，删除后确认原 PVC/PV 和 CSI 后端目录消失，另一账号仍能读回对照文件。未确认写入权回收、取回未清理、有 Pod 引用、绑定或路径不符、同名换卷及 Retain 策略均被拒绝。PVC 已提交删除但仍存在时，重试保持待确认。真实 DSH 数据、目标双集群、容量计量和备份仍待验。

- **BEN-A03 销毁及隔离**。成员申请、拒绝成员直接销毁、授权人员受理并锁定；确认 Workspace 和 DSH 数据实际删除、容量收回，其他成员数据仍可读。 隔离 HTTPS 已验证申请到锁定、重开及取回拒绝。隔离 K3s 的持久工作器已按原操作删除原卷，HTTPS 分别确认在线删除和 CSI 回收，另一账号文件可读。真实 DSH 数据、取回后联合销毁、实际容量及备份待验。
