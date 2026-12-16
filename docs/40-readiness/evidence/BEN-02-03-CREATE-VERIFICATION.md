# BEN-02-03 后端创建结果未知

三种创建结果均在真实 Provider 上复验通过。分别核对后端资源、平台操作和接手结果。早期预执行保留作对照。相关 PR [#158](https://github.com/thundax-lyp/bento/pull/158)。

## 2026-12-14 双集群正式复验

### 核准依据与运行版本

2026-12-14 用户在 MASTER 主聊天回复「核准上述三项等效环境及故障范围」。测试方仅核准独占双 K3s 上的三种创建结果及跨副本接手。依[验收判定](../../00-governance/VERIFICATION-RULES.md#验收判定与证据沿用)采用本次独立实测。核准前的本地替身测试和历史 K3s 记录不计入正式结果。

本轮部署源码为 `765bf2a`，镜像与二进制摘要见[预执行版本与条件](#版本与条件)。源码归档、二进制、离线包分别经清单核对。独占平台和沙盒集群 UID 前缀为 `0d7bd1fd`、`a7911e42`。对照常驻配置，两个 Server 副本、K3s v1.34.1+k3s1、Keycloak 26.8.2、PostgreSQL 17.11、Agent Sandbox v1.0.10、HostPath CSI v1.17.1、原生 DSH 0.2.2-rc.5、1 GiB RWOP、Immediate 绑定与首次准备上限 140 秒一致。DSH 使用常驻镜像的独立标签，imageID 为 `sha256:b8ab22aee435e1f407966fc9b5fffad54679e8fd97829f2529e1ceb31b3ffb31`。

独占环境使用新网络、域名、证书、身份、数据库和卷。首次部署早于节点注册，在导入前停止。两节点就绪后重新部署，移除旧脚本的 8 秒重试和 20 秒销毁确认覆盖，滚动后重新固定上游。Nginx 按测试请求选择副本并回传实际上游。仅独占 Provider 经 HTTPS 故障代理访问真实沙盒 API，代理按请求阶段断开，不生成成功回执。

### 判据与执行步骤

[BEN-02-03](../../10-requirements/BENTO-REQUIREMENTS.md) 要求未知时保留原分配、核对原资源并仅在安全时重试。该行没有单独的持续时长或恢复预算。功能测试触发单项超时的等待上限为 5 分钟。15 分钟运营告警、生产单故障入口 60 秒和 Workspace 10 分钟恢复承诺均另验。

1. Chromium 160.0.8195.19 经 HTTPS 和 OIDC 登录新成员，确认默认环境未分配。由 A 受理首次打开。故障期 B 用原键重投并核对 Location，两副本交替查询操作、默认摘要和访问入口。前两种故障各查两轮，持续未知查五轮，后者每轮另等 5.1 秒。
2. 请求未到达组在 PVC POST 转发前断开。回执丢失组等 Sandbox POST 真实 201 后断开。持续未知组等 PVC POST 真实 201 后断开。三组随后均阻断 PVC 和 Sandbox 查验，用独立只读通道采集数据库和资源快照。
3. 恢复正常转发，只由 B 先查询原操作。比对创建前查询结果、实际 POST、分配键摘要、PVC/PV、Sandbox、Pod UID、Pod 挂卷和所有者。两副本回读后点击门户进入 DSH，核对 WebSocket 101 与双向帧。

### 实测结果

**BEN-02-03 正式通过。** 表中数量按本轮成员相对起点的增量，依次为 PVC、PV、Sandbox、Pod。观察跨度取故障期两次快照返回时间之差。恢复用时从转发恢复命令返回到 B 首次读到原操作成功，均使用同一浏览器脚本时钟。

| 场景             | 操作 ID 前缀 | 故障期增量 | 观察跨度  | 恢复用时 | 最终 PVC / PV / Sandbox / Pod UID 前缀      |
| ---------------- | ------------ | ---------- | --------- | -------- | ------------------------------------------- |
| 未创建初跑       | `03f720dc`   | 0/0/0/0    | 48.587 s  | 51.650 s | `a6b64a94 / 0cd5ec2e / ed6b02dc / 72338d9d` |
| Sandbox 回执丢失 | `6859d6f6`   | 1/1/1/1    | 48.207 s  | 1.252 s  | `fba00032 / 25f2c85e / 96507dc7 / 15426916` |
| 持续未知         | `15dd6126`   | 1/1/0/0    | 136.266 s | 28.528 s | `629b713c / b82dd613 / 1c6a1cc2 / 66c7b6ee` |
| 未创建复测       | `ebd2b08a`   | 0/0/0/0    | 48.489 s  | 28.769 s | `d7fd8f7f / db5030d6 / e47f2339 / d9ad1d77` |

- 初跑代理缺少流式转发，影响恢复后的运行时检查。修正代理后原操作成功。以第四名独立成员的复测判定未创建场景，使用普通成员入口。恢复后先读到原 PVC 和 Sandbox 均为 404，再分别创建一次。
- Sandbox 真实 201 的 UID 与最终实例一致，恢复未再创建。持续未知期间只保留已创建的原 PVC/PV，恢复后确认 Sandbox 不存在才创建。两次丢失的 201 均由代理在真实响应到达后记录 UID。
- 四次 A、B 受理均返回 202 和同一轮的原操作。故障中操作查询均为 `pending_confirmation`，摘要保留原操作且无应用地址，入口返回 404。数据库的 Workspace、原操作、分配键摘要未变，故障期间未发布实例绑定。共 10 次创建提交，2 次未转发，8 次真实 201。最终每名成员各一套资源，已出现的 UID 未更换。
- 初跑、持续未知和未创建复测在恢复后各出现 5 次 `preparation_failed`，继续查询原操作后成功。两副本均读到 `ready` 和 `succeeded`，四次 DSH 连接均为 101，采样时各收发 5 帧。未验证门户自动续查准备失败、进程故障切换、生产负载或生产恢复时限。

### 复核与清理

受控归档 `evidence/ben-02-03-765bf2a`，需该线运行产物读取权限。清单 SHA-256 为 `551b87e0e63cea64f498a9b1c10f5e5b045fa15c3eaa1e4fac8dc40672d6fcf2`。执行 `sha256sum -c SHA256SUMS` 和 `node verify.mjs`，核对 `provider.log`、`absent.log`、`lost.log`、`unknown.log`、`repeat.log`、`compare.txt`、`live-binary.txt` 和 `results.txt`。按 `replay.md` 在新独占资源复跑，入口为 `node create.mjs <临时成员> <absent|lost|unknown>`。

已核对集群 UID 和网络成员后清理临时容器、卷、网络、镜像标签、临时身份材料与转发。常驻 HTTPS 根路径仍返回 303，两个 Server 均就绪，原两个 Sandbox Ready、原两卷 Bound。同步主干 `eeb21d0` 仅涉及 Readiness 文档，运行版本不变。

## 早期验证与复跑记录

变更基线为 `ee5a47a`（#57）。故障注入位于 Bento Provider 与隔离 Kubernetes API 之间。门户收到正常的 `202` 并按 `Location` 查询原操作。

### 版本与验证条件

保存记录的 [PR #60](https://github.com/thundax-lyp/bento/pull/60) 最终候选为 [`b0f16cefd29d`](https://github.com/thundax-lyp/bento/commit/b0f16cefd29d1dd08ebeb307b946c492621ec738)。现存记录未把所述运行明确绑定到该候选，实际运行 SHA 待核实。

### 隔离复跑

1. 按[测试前置校验](../../../apps/bento-server/internal/workspace/open_create_fault_test.go)配置节点名，在独占节点准备 K3s v1.34.1、Agent Sandbox v1.0.10、CSI HostPath v1.17.1，并核对 CSI 已注册。创建 `bento-open-rwop` StorageClass，使用 `hostpath.csi.k8s.io`、`Immediate` 绑定和 `Delete` 回收。嵌套 K3s 的挂载传播受限时，在独占节点的挂载命名空间运行 CSI 插件，保留 attacher、provisioner、node-driver-registrar。
2. 用 [验收应用](../../../scripts/acceptance/fixtures/ben-02-03/main.go)构建适合节点架构的静态 `fixture`，与 [Dockerfile](../../../scripts/acceptance/fixtures/ben-02-03/Dockerfile)一同放在临时构建目录，构建并导入符合[创建故障测试](../../../apps/bento-server/internal/workspace/open_create_fault_test.go)中镜像前缀与节点名要求的镜像。
3. 通过受保护的本次实验配置提供 `BENTO_CREATE_TEST_KUBECONFIG`（`default` context）、`BENTO_CREATE_TEST_IMAGE` 和独立 `BENTO_WORKSPACE_TEST_DATABASE_URL`（`timezone=UTC`）。运行 `go -C apps/bento-server test -v -count=1 -run '^TestDefaultOpenKubernetesCreateUnknown$' ./internal/workspace`。测试创建临时命名空间、数据库 schema、HTTPS 故障代理和仅回环可达的 Pod 端口转发。
4. 运行 `node --test scripts/acceptance/ben-02-02-portal.test.mjs`，核对原平台回执丢失行为、刷新续查及后端长期待确认后继续查询。测试结束后核对临时命名空间、schema、测试容器、镜像与网络已清理。

### 证据

| 故障与恢复               | 断言                                                                                                                                                                                                                                        |
| ------------------------ | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| PVC 请求未到达           | 转发前断开创建请求。独立查询确认零 PVC、零 Sandbox，Bento 为原操作返回 `pending_confirmation`，拒绝签发环境入口。恢复读权限并获得明确不存在的读回后，使用原预留身份创建。                                                                   |
| Sandbox 已创建且回执丢失 | 代理收到真实 `201`，记录 Sandbox UID 后断开。读取故障期间保持原操作和未绑定的数据库记录，PVC 提交总数为两次（一次未转发、一次成功）、Sandbox 提交为一次。                                                                                   |
| 持续未知和绑定不符       | 原打开操作可从 Workspace 摘要续查，无应用地址。解除读故障后篡改原 Sandbox 的卷标签，再次查询仍待确认，无新建请求且无 Gateway 入口。                                                                                                         |
| 恢复原资源               | 恢复原标签后原操作成功。同键重投返回原操作。逐项核对 Workspace、幂等键、PVC/PV UID、Sandbox UID、Pod UID 与卷归属，原 PVC 具有成功供应事件，实际 RWOP 挂载可写可读。Gateway 签发并兑换原环境的一次性入口，成功读取运行在原 Pod 的验收应用。 |

2026-12-10 正式联验在 36.79 秒内通过。原操作为 `90e7fad0-b3df-4ac2-a174-e057148ce7b5`。PVC UID 为 `961f4715-ac0c-4d65-b661-d552e5030584`，PV UID 为 `f0825f37-a7c9-4076-a230-4c5a87289d24`，Sandbox UID 为 `3ee379c2-116a-4a9e-bc73-8a1d6e9e2a9d`，Pod UID 为 `7fb54a07-9069-4d3b-b1a8-540857b830e4`。同日，门户脚本 3 项回归、`npm run check` 和带隔离 PostgreSQL 的 `go -C apps/bento-server test -race -count=1 ./...` 均通过。

隔离栈使用 PostgreSQL、预置测试成员的真实 Bento 会话、真实 HTTPS 门户路由和 Gateway，以及 Kubernetes 内的验收应用。门户脚本另用 Node 测试续查和跳转。核准目标部署的身份入口、生产模板、浏览器和原生 DSH 联验仍待完成，Readiness 记为「已实现 / 受阻」。

### 历史验收记录

BEN-02-03 在隔离 K3s 验证了创建请求未到达、资源已创建且回执丢失，以及持续无法观测。原操作持续可查询，绑定读回后使用同一个 PVC、Sandbox 和写入端进入环境。核准目标部署待验收。

### 2026-12-14 预执行

**预执行时正式验收未完成。** [BEN-02-03](../../10-requirements/BENTO-REQUIREMENTS.md) 的三种创建结果均须在核准的真实 Provider 上取证。底座运行记录只覆盖部署与可用性。当时尚未取得本项等效范围核准。复核原需求后确认本项没有独立恢复预算。

#### 版本与条件

Bento 源码 `24492ad503bcceb0bfdd0a4cafe033d8e2e3e535`，与部署源码 `765bf2a7715c45982cd59846b14322cd886f6c87` 仅三份 Readiness 文档不同。双 K3s v1.34.1+k3s1，双副本实际 imageID 均为 `sha256:e8e2f602cb177cb12be4c86e690a370a6d05764b729363b212c8e83ab7f04280`。构建目录 Server SHA-256 为 `b692505243e6e12e921ff0f99e708880ff4548fee4ef3127c38c6e6fa609333d`。受控构建记录见底座 `upgrade-765bf2a/UPDATE.md`、`source.sha` 和 `build.log`。本机 Go 1.25.3，独立 Unix socket PostgreSQL 17.12，HTTP 测试使用替身 Provider 和临时成员。

#### 步骤与结果

1. 平台集群执行 `kubectl -n "$PLATFORM_NS" get pods` 和 `kubectl get pods -A -o custom-columns=NS:.metadata.namespace,NAME:.metadata.name,IMAGE:.status.containerStatuses[0].imageID` 核对副本状态和 imageID，沙盒集群执行 `kubectl get sandbox,pvc -A`。两个 Server 均 1/1，重启次数均为零。明文探测返回 400，按底座域名及 CA 访问 HTTPS 根路径返回 303。原有两个 Sandbox Ready、两个 RWOP PVC Bound，仅作基线。
2. `node --test scripts/acceptance/ben-02-02-portal.test.mjs` 通过 16 项。设置独立 `BENTO_WORKSPACE_TEST_DATABASE_URL`，未设置集群测试变量，执行以下命令。

```sh
go -C apps/bento-server test -v -count=1 -run '^(TestConcurrentDefaultOpenHTTP|TestKubernetesCreatePreparationClassification|TestDefaultOpenKubernetesCreateUnknown)$' ./internal/workspace ./internal/environment
```

3. HTTP 双入口并发、同键重投复用原待确认操作、摘要续查和创建错误分类通过。临时数据库已停止清理。[K3s 测试](../../../apps/bento-server/internal/workspace/open_create_fault_test.go) 明确 SKIP，要求独占节点和专用验收镜像。未改动常驻 Provider 或原卷。

#### 未覆盖范围

预执行时计划按[环境规则](../../00-governance/VERIFICATION-RULES.md)核准后，为独立成员准备独占故障路径。分别记录未转发、真实 201 后丢回执、持续无法观测期间的请求次数、原操作与分配键、跨副本接手、入口状态和 PVC/PV、Sandbox、Pod 数量及 UID。未确认不存在前不得重建。恢复后核对原资源与 DSH 读回。以上真实链路均待执行。
