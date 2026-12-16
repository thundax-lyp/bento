# BEN-02-02 并发打开与平台回执丢失

两个请求键只产生一次分配。回执丢失后以实例数和绑定记录判断有无重复创建，不能只看门户响应。相关 PR [#151](https://github.com/thundax-lyp/bento/pull/151)。

## 2026-12-14 正式验收

**BEN-02-02 通过。** 起点 `f2a8ceb6ad9b4e3ac039156ea6020bc3bd01f71a`，分支 `codex/a-batch1-f2a8ceb`。受控主机的双集群运行 `805f4ec730875433438e9089eb7a177d0d53c206`，与起点的 apps 和 deploy 无差异。两个 Server 均 Ready，镜像摘要 `sha256:bd0934e5128175160cf3bc325134e5af89c1c89939bc58dd50695d72936edc3c`。K3s v1.34.1-k3s1、Keycloak 26.8.2、PostgreSQL 17.11、DSH 镜像 364cea8、a02-hostpath CSI、1 GiB RWOP。仅核准本子场景。

### 账号准备与复跑

在 `$RUN_ROOT/acceptance-base-20261214/` 下执行，令 `y=batch1-f2a8ceb`。先前预检没有找到账号管理入口。恢复后确认前次独立验收目录 `route-a-4065c35/independent/private/` 已保留权限 0600 的管理员配置。仅向一次性管理容器只读挂载。未初始化管理员、开放注册或更改常驻用户。

1. `bash "$y/manage.sh" create` 前 realm 有 3 人。以下临时用户名共用前缀 `b1-f2a8-`。Keycloak 创建均为 201。通过原运营账号在 Chromium 正常登录，`bash "$y/run.sh" admit` 按本 realm 的 issuer 与新 subject 调用成员准入，均返回 200。见 `create.log`、`admit-1797223240.log`。首次运行因归档相对导入路径失败，修正后才发起准入。原件保留完整成员 ID，表中列出前缀。

| 后缀    | Bento 成员      | 目的                         |
| ------- | --------------- | ---------------------------- |
| open    | member-2c1cd818 | 并发首次打开及合法导入       |
| peer    | member-ed7cd7cf | 独立分配、合法导入与连接对照 |
| exit    | member-c620330c | 活跃撤权                     |
| pending | member-e805d284 | 运营核对                     |

2. `bash "$y/run.sh" open` 经正常 HTTPS 门户登录，两个标签页同时点击打开。浏览器测试层等待两个不同键就绪，分别收到完整 202 后中断向页面交付。两次 Location 均指向 `65f41eed-9569-484d-a911-859df3063bb5`。刷新后摘要显示同一操作，期间出现 preparation_failed，随后同一 Workspace 就绪。见 `open-1797223274` 的日志和 JSON。
3. `bash "$y/route.sh"` 创建独立 Nginx 测试 Pod 和 ConfigMap，沿用 TLS，按实时 Pod IP 分别转至 4kctw 和 pwrl2。首次在容器内读取宿主文件失败，改用标准输入。依次执行 `PIN=1 bash "$y/run.sh" retry` 和 `PIN=2 bash "$y/run.sh" retry`。两个副本各续查一次返回 200，各用两个原键重投返回 202，均为同一操作且 succeeded。见 `replicas`、`test.conf` 和 `retry-1797223349`、`retry-1797223354`。首次探索日志 1797223330 未设通过标记。常驻入口未记录首请求命中哪个副本。
4. 重投前后 `bash "$y/count.sh"` 输出 `start` 与 `endcount` 相同。Workspace `87d1590e-903e-4f6e-a4ce-3c9610543ece` 仅一行、两条打开键、一个分配键 ade6c687、一个 Sandbox fba8662b、一个挂载 Pod 335200ba、一个 PVC 26511c98 和 PV c336e0c3，卷内占用均为 52 KiB。随后 `LABEL=peer bash "$y/run.sh" allocate` 用同一键得到独立 Workspace eae9650b、实例 95c2edc5 和卷 de4f3157/5b9d9d2e。见 `peer-final`、`pvs`。复跑须新建独立目录、更换账号前缀并将验收脚本内本次操作、资源 ID 替换为当次实测值。不得重放常驻环境初始化脚本。

### 原件与清理

上述目录下的 `$y/RUNBOOK.md` 记录命令顺序、失败和重跑。以 `(cd "$y" && sha256sum -c SHA256SUMS --quiet)` 校验 113 份原件，清单 SHA-256 为 `d622175b49bf864acfe8b3706f7fe8c4074b62490a885af8d12c86adf0e3e63e`。辅助脚本沿用旧框架的默认场景及失败初值，准入、分配由 HTTP 日志和数据库实物复核。正式断言使用 open、retry、revoke、ops、audit 和 roles 的最终记录。脚本的 isolated 表示测试资源独立，数据库和集群为常驻实例。

`dryrun` 对四组准入原因和 Workspace ID 匹配的临时记录先回滚验证。首次尝试涉及只读视图，事务未提交，移除视图后复跑。按 `teardown.sh` 核对 UID，删除临时用户、样本行、临时入口及四套 Sandbox 和卷。仅四个临时 PV 改为 Delete。四个用户删除均为 204，realm 回到 3 人，临时密码文件和重投键已移除。见 `cleanup.log`、`count-after`。按 `snapshot.sh` 读取的 `before`、`after` 完全一致，含常驻绑定、两个原卷与实例、文件摘要、运营角色、双副本镜像。未清除原有待确认记录。

同批 BEN-05-08 仅作合法路径补证，未计通过。`pdf-1797223421` 中两名成员各用独立登录导入、读回同名 404 字节样本，`pdfbefore`、`pdf-final` 显示各卷用量从 52 到 116 KiB，包含 DSH 自身写入。两个卷内原件与读回 SHA-256 均为 `40018b33eb542e2d1be39cbb76478765885427878a4af4f69dfa68856e887887`。从 [隔离测试](BEN-05-08-PDF-PATH-OWNERSHIP-VERIFICATION.md) 的 cc1e56c 到运行版，auth、Gateway 和存储环境均有变化。[BEN-01-03](BEN-01-03-SAVED-PDF-ISOLATION-VERIFICATION.md) 的入口隔离与 [BEN-02-05](BEN-02-05-BINDING-VERIFICATION.md) 的卷绑定验证未覆盖目标环境的 PDF 越界、归属拒绝及暂存与计量不变，不能替代这些断言。

## 早期隔离验收

验收阶段为 BEN-A04，变更基线为 `0bb3de7`（#54）。使用隔离数据库、K3s 节点、测试命名空间和丢弃回执的 HTTPS 代理。

## 版本与验证条件

下文指定运行的被测 Bento 源码提交为 [`d514984eb75e`](https://github.com/thundax-lyp/bento/commit/d514984eb75e68a0e9fa75dac4160b8f2fb7444b)。其他轮次按各自记录。

## 实验步骤与复跑入口

1. 在专属 PostgreSQL 上配置 `BENTO_WORKSPACE_TEST_DATABASE_URL`。运行 `go -C apps/bento-server test -race -count=12 -run '^TestConcurrentDefaultOpenHTTP$' ./internal/workspace`。测试创建并清理随机数据库 schema。
2. 按[测试前置校验](../../../apps/bento-server/internal/workspace/open_kubernetes_test.go)配置专用节点名，将节点名传入 `TEST_NODE`，在该独占节点上准备 K3s v1.34.1、Agent Sandbox v1.0.10 和 CSI HostPath v1.17.1。创建 StorageClass `bento-open-rwop`，使用 `hostpath.csi.k8s.io`、`Immediate` 绑定及 `Delete` 回收。先确认 CSI sidecar 就绪，且 `kubectl get csinode "$TEST_NODE" -o jsonpath='{.spec.drivers[*].name}'` 包含该 driver。确认测试 PVC 以 `ReadWriteOncePod` 绑定并实际挂载到测试容器的 `/workspace`。
3. 如果嵌套 K3s 的 CSI Pod 因 Bidirectional 挂载传播无法启动，可将同版本 HostPath 插件进程直接放在**独占节点容器**的挂载命名空间运行。插件监听 `unix:///var/lib/kubelet/plugins/csi-hostpath/csi.sock`，节点 ID 与隔离节点配置一致。在该节点的 CSI StatefulSet 中保留 attacher、provisioner、node-driver-registrar，去掉原插件及其健康探测容器。重新确认注册及挂载后再执行正式联验。
4. 通过 `BENTO_OPEN_TEST_KUBECONFIG` 提供核实过的 kubeconfig，context 为 `default`。使用预先加载的 `BENTO_OPEN_TEST_IMAGE`，镜像前缀和节点名须符合 [Kubernetes 打开测试](../../../apps/bento-server/internal/workspace/open_kubernetes_test.go) 的校验。测试镜像需包含 `sh`、`awk`、`cat`，监听 TCP 3080，启动时写入非空测试值到 `/run/bento/launch-token`。实际复跑用 K3s 基础镜像加上提供这两个启动行为的静态测试程序。
5. 执行 `go -C apps/bento-server test -v -count=1 -run '^TestConcurrentDefaultOpenKubernetesHTTP$' ./internal/workspace`。测试创建并删除随机命名空间。也可以在仓库中编译 Linux 测试二进制，在隔离节点外运行，通过该节点的 `kubectl` 执行 Provider 命令。
6. 运行 `node --test scripts/acceptance/ben-02-02-portal.test.mjs`。使用仓库门户脚本检查同页重投继续使用原键，以及刷新后按摘要中的操作 ID 查询并进入原 Workspace。

## 核对项与结果

| 核对项           | 隔离环境结果                                                                                                                                                                                                                                |
| ---------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| 同成员首次并发   | 两个 HTTPS 副本分别接收不同会话和幂等键。两者返回同一个操作 ID 和 `Location`，数据库只留一条当前 Workspace 记录。                                                                                                                           |
| 平台回执丢失     | 独占代理完整收到一个已持久化的 `202` 后断开该客户端响应。原键跨副本重投返回同一在途操作，摘要可用于续查。原操作最终返回 `succeeded`。                                                                                                       |
| 独立成员         | 控制成员使用相同键可正常分配独立资产，查询原成员操作返回 `404`。                                                                                                                                                                            |
| 数据库与后端对账 | 两条 Workspace 记录、三条打开键记录、零归档和零重开操作。真实集群合计两个 PVC、两个 PV、两个 Sandbox、两个 Pod。逐成员核对 PVC/PV、Sandbox、Pod UID 与数据库绑定，核对每个卷仅一个读写挂载 Pod。就绪后再次重投，四类 UID 和原卷写入值保持。 |

2026-12-10 基于实现提交 `d514984` 的正式 Provider 联验在 50.23 秒内通过，两次后端快照均符合上述断言。隔离环境使用 PostgreSQL 17.11、数据库会话及临时运行时镜像。门户脚本两项回归和带数据库的并发 HTTPS 回归通过。全量带数据库的 `go -C apps/bento-server test -race -count=1 ./...` 在两个测试 DSN 显式设置 `timezone=UTC` 后通过。Asia/Shanghai 会话下，既有 `TestAdmissionHTTP/WorkspaceDisposition` 对 `lastObservedAt` 的 UTC 字符串断言失败，在 #54 的基线入口重跑三次可复现。

当时 Readiness 记为「已实现 / 受阻」。核准目标部署的真实身份入口、门户客户端和生产模板仍需完整联验。后端创建回执未知由 BEN-02-03 跟踪。

## 历史验收记录

BEN-02-02 已在隔离 HTTPS 双副本、PostgreSQL 和真实 Kubernetes Provider 上验证。并发打开与跨副本重投复用原操作和绑定，控制成员持有独立资产。当时 A04 核准目标部署待完整验收。
