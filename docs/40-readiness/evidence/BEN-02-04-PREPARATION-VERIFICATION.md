# BEN-02-04 准备失败

后端拒绝、容量不足、挂载失败和原生 DSH 启动失败均完成提示与恢复复验。首次配置无效的样本不计入这四项。相关 PR [#160](https://github.com/thundax-lyp/bento/pull/160)。

## 2026-12-14 C 线双集群正式复验

BEN-02-04（A04）通过。用户本轮单独核准四类故障与恢复。仅操作受控主机的 C 线独立临时集群、成员与卷。常驻入口和绑定未切换，结束时常驻两个 Pod 零重启，两块 PVC 仍绑定原 PV。结论限于首次分配，不外推到其他后端或整个 A04。

### 版本和边界

源码 `29d50360d269224b7d2e6af6174ff0f1235e21f6`。与 `765bf2a` 比较，运行变更仅为 #159 PDF 扩展。两份 Server 的 imageID 均为 `sha256:e8e2f602cb177cb12be4c86e690a370a6d05764b729363b212c8e83ab7f04280`，各自进程 SHA-256 均为 `b692505243e6e12e921ff0f99e708880ff4548fee4ef3127c38c6e6fa609333d`。沿用原生 DSH 0.2.2-rc.5 基层，按当前源码重新复制启动文件与扩展。运行 imageID 为 `sha256:f5c3b14f724ef7d1ff1e579a69663b6f3e7bf62244ab497f9c29815da217b462`。容器内 host.mjs、client.mjs 的 SHA-256 分别为 `26933292fd5b4a116512e00c6be983df34fa5dd057b90d97c0f5a5df39ab6f70`、`78e70b894a01c2ded1ec5417aa035fc3c4653e4c0ee4038c9d43e9597cff1e6b`，与源码一致。

双 K3s v1.34.1+k3s1、Agent Sandbox v1.0.10、HostPath CSI v1.17.1、RWOP、PostgreSQL 17、Keycloak 26.8.2。独立网络内 HTTPS 18084，门户与 OIDC 发现链校验通过。Chromium 160.0.8195.19 固定临时叶证书公钥，经门户登录和点击。Provider 角色可列举命名空间 Event。

### 复跑与结果

只在新建的空白同构环境执行。给四名临时成员分配独立账户。先在沙盒命名空间将 ResourceQuota 的 `count/sandboxes.agents.x-k8s.io` 设为 0，逐人从门户打开。确认每块卷已绑定且无 Pod 引用，在对应 CSI 测试目录写入以 PV 名加换行组成的 a04.txt，记录摘要。其余成员用这一步预置原卷，解除配额后分别注入下表故障。表中为原操作、PVC 和最终 Pod 的 UID 前八位。

| 故障及解除方式                                                                                                           | 公开阶段与重试条件                                  | 操作 / PVC / Pod               |
| ------------------------------------------------------------------------------------------------------------------------ | --------------------------------------------------- | ------------------------------ |
| Sandbox 配额拒绝创建，保留配额重试仍拒绝，删除配额后重试                                                                 | backend_rejected，联系管理员解除拒绝                | 329463bd / 2f346008 / 1bb89fe5 |
| 64 CPU 节点用空闲 Pod 申请 60 CPU，LimitRange 默认申请 6 CPU，确认 FailedScheduling 的 Insufficient cpu 后撤除两者       | insufficient_capacity，等待管理员补足计算或存储容量 | 12a3dca3 / fc7af309 / ab95a9a5 |
| 未挂载临时卷目录改名保留，原位放空文件，确认该 Pod 的 FailedMount 后移走空文件并恢复原目录                               | volume_mount_failed，联系管理员恢复原卷挂载         | 04bca62a / 4794bd38 / 3b889f31 |
| 临时卷中把 .dsh/profiles/web/cordis.yml 预置为空目录，确认原生容器退出及 CrashLoopBackOff，仅移除空目录，原 Pod 重启恢复 | dsh_startup_failed，联系管理员恢复 DSH 服务         | 8136fb27 / af46513f / ad0c039b |

每项均核对操作与摘要同为 `preparation_failed`，阶段一致，无 appUrl，申请 access 返回 404。刷新后显示「重试准备」。解除故障后点击重试，若控制器仍在恢复，待就绪后重新从门户进入。四个原操作逐一回查 HTTP 200、`succeeded`，原 Workspace 均 ready，原生 DSH 的 remote.mux 均返回 101 且双向有帧。按 Pod 的 PVC 引用、Sandbox owner UID 与 PV 绑定逐一核对，每个样本仅一套资源。五块卷从 /workspace 读回的样本摘要均与预置值一致。

额外的第五份样本为首次 DSH 注入尝试。无效 YAML 被原生启动流程重写，短暂挂载告警和探针失败未计为 DSH 故障通过。改用新成员和空目录复测。部分首次观察在页面跳转后等待门户元素超时，或在控制器恢复前仍显示失败。保留这些日志，以重新登录的 ready 记录、双向帧及原操作终态核对恢复。

### 原始证据

C 线受控目录 `ben0204-29d5036/evidence`，清单 SHA-256 为 `97e25de03be87d1dcfd71797d789aa3b3b2f7360933bbf5b4220b15c51f2ad3f`。执行 `sha256sum -c SHA256SUMS`。核对 preflight.txt、images.txt、live.txt、各阶段浏览器日志、operations.log、events.txt、crash.txt、links.txt、ready.txt、seed.txt、seed5.txt 和 final.txt。浏览器观察脚本为 run.mjs，终态回查为 verify.sh 与 verify.mjs。复跑时更新临时环境地址，使用空的信号目录，在确认故障并修复后创建对应成员的 .go 文件。不得重用常驻成员或卷。

## 早期验证与复跑记录

验收阶段为 BEN-A04，变更基线为 `eaf4749`（#60）。隔离实验使用真实 Chromium、Bento HTTPS 门户与 Gateway、签名测试 OIDC、PostgreSQL 17、可控 Provider 及私有文件后端。Kubernetes 命令替身用于核对拒绝与事件分类。

### 版本与验证条件

保存记录的 [PR #63](https://github.com/thundax-lyp/bento/pull/63) 最终候选为 [`c4a19488c6d1`](https://github.com/thundax-lyp/bento/commit/c4a19488c6d198aacba4066fa37a40cee87efb78)。现存记录未把所述运行明确绑定到该候选，实际运行 SHA 待核实。

### 实验步骤与复跑入口

使用本次实验专用 PostgreSQL 和本地 Chromium。测试创建并清理自己的 schema、浏览器上下文、回环监听器和文件目录。

```sh
BENTO_AUTH_TEST_DATABASE_URL='<本次实验测试数据库 DSN>' \
BENTO_TEST_PLAYWRIGHT_MODULE='<playwright-core/index.mjs 的绝对路径>' \
BENTO_TEST_CHROMIUM='<Chromium 可执行文件的绝对路径>' \
  go -C apps/bento-server test -race ./internal/server -run '^TestPortalOpenPreparationBrowser$' -count=1 -v

go -C apps/bento-server test ./internal/environment \
  -run '^TestKubernetes(CreatePreparationClassification|PreparationEvents)$' -count=1 -v

BENTO_WORKSPACE_TEST_DATABASE_URL='<本次实验测试数据库 DSN>' \
  go -C apps/bento-server test ./internal/workspace -run '^TestConcurrentDefaultOpenHTTP$' -count=1 -v
```

### 验收记录

| 注入               | 门户显示与恢复条件                       |
| ------------------ | ---------------------------------------- |
| 创建明确拒绝       | 后端拒绝请求。解除拒绝后重试。           |
| 调度或存储容量不足 | 环境容量不足。补足计算或存储容量后重试。 |
| 原卷挂载失败       | 工作区卷挂载失败。恢复原卷挂载后重试。   |
| DSH 启动失败       | DSH 启动失败。恢复 DSH 服务后重试。      |

2026-12-10，浏览器、适配器与并发打开检查均通过，包含 Go 竞态检测。四类故障分别从登录后的门户首次点击进入。检查同一操作 ID、公开分类、刷新后的提示、受拒绝的 Gateway 访问和独立 Workspace 的原文件。修复后从门户重试，核对原操作成功、数据库与测试后端仅有一个对应卷和写入端，并通过 Gateway 读回每个成员的原文件。写入探针只落入该成员原分配对应的文件目录，控制 Workspace 未收到写入。适配器命令替身覆盖明确拒绝、未知结果、原 PVC 容量事件、Pod 调度容量、挂载、DSH 就绪探针失败、旧 UID 事件以及读取事件失败。

核准目标待复核平台 Provider 身份的命名空间 Event 读取权限，并逐项注入 API 拒绝、实际调度或 CSI 容量不足、原卷挂载失败及原生 DSH 启动失败。使用核准环境的门户、Ingress、PVC/PV 和 Pod UID 复核同一操作、独占写入权与原文件。控制 Workspace 同时维持访问。完全通过 A04 前，验收保持「部分验收」。

本次实验未建立目标集群连接。

### 历史验收记录

BEN-02-04 在本地隔离 Chromium、HTTPS、签名 OIDC、PostgreSQL 与测试 Provider 验证四类准备失败。刷新保留操作，失败期间入口关闭，恢复后复用原分配并读回旧文件，控制 Workspace 持续可读。核准目标上的 Kubernetes、CSI 和原生 DSH 故障注入待完成。
