# BEN-10-03 活动写入或停止未知时的销毁保护验证

## B 线独立故障与销毁演练

2026-12-15，用户核准 BEN-10-03 功能验收和独立故障、销毁演练。B 线使用独占 K3s、真实 HostPath CSI、Keycloak HTTPS、两名虚拟运营人员及新建合成卷。**本轮功能通过，生产 P03 仍受阻。** 平台负责人需核准物理故障域，运营负责人需提供自然人审批，存储负责人需核准目标池并验证旧写入端隔离及回收。独立控制器暂停只能证明原写入端尚存时的保护。单节点 CRI 停止与 CSI 卸载不能证明跨节点分区时的隔离，虚拟账号仅证明角色分离。

### 运行与复跑

1. 从干净的 `e1c38010468f63ea45cfb51e485ccc5539971a84` 执行 `GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go -C apps/bento-server build -trimpath -o bento-server .`，本地与远端二进制 SHA-256 均为 `de5fdacd5d958cb8f79f3ccede905a81f8eac83fbfab9dea4b45c63f76eb5124`。同版构建 hostpath-fence 和 hostpath-destruction。沿用 [B 线启动与复跑](BEN-10-01-WORKSPACE-DESTRUCTION-VERIFICATION.md#b-线启动与复跑)，独立 K3s v1.34.1+k3s1 的 kube-system UID 为 `ec783fa6-0d57-45b8-b539-d6a48e73e72c`。a02-hostpath 使用 Immediate、Delete、1 GiB RWOP。PostgreSQL 17 就绪，Keycloak 26.8.2 新 realm 五账号登录成功，控制器 1/1、CSI 4/4。应用独立网络路由指向该节点，Chrome 固定本轮 HTTPS 证书公钥。开启双运营，确认有效期 15 分钟。
2. 成员开通并申请销毁，越权确认与执行均应返回 403。核对无新增操作、Workspace ready、原生 DSH 保存 PDF 返回 201。linlan 受理退出并确认，按 PVC UID 和原标签双前置条件临时变更所有者，zhouheng 执行应返回 409。查询本 Workspace 销毁操作数为零并读回原文件，立即恢复标签。退出本身限制成员访问，错配期间用原实例持续写入验证卷可用性。恢复成员资格后复用原确认。
3. 首轮暂缓发布回执，原 Pod 已停。驱动重新登录及路径变量错误中断并发调用，确认未受理后修正，沿原确认续跑。两笔受理 202、重开 409、等待期间无 PVC 删除请求。第二轮使用 beta 全新 Workspace 补测三路并发。初始化短暂出现 preparation_failed，同一操作随后 ready。将本轮独占 Sandbox 控制器从 1 缩到 0，保留原 Pod 每 100 ms 追加文件。错配拒绝前后 active.txt 从 225 增至 465 字节。并发执行销毁、重开和原 DSH 页面保存，分别为 202、409、401。受理及原操作回读均为 `destruction_locked`、`pending_confirmation`、`write_release`，再次重开 409。原 Pod UID 不变，只有原挂载，文件继续从 2235 增至 2280 字节。工作器重试时删除目标为空、PVC Bound，审计仍只有首轮两次删除的四条事件。
4. 恢复控制器至 1/1。按原关闭记录向独立观察身份运行的 hostpath-fence 单次入口提供目标，核验 Pod、节点、CRI 停止、卷绑定与 CSI 卸载后发布回执。未开启物理计量，自动发现缺少 HostPathTarget。由本轮节点管理员在独立进程将持久删除目标和 Sandbox 的 destruction-started-at 交给 hostpath-destruction，核验 CSI 日志及目录消失。三笔原 PVC、PV 和后端目录均消失，存储回执均已登记。对照卷保留，test.pdf 的 SHA-256 与浏览器保存一致。复跑只清理按集群 UID 和本轮前缀核验过的专用资源。

### 时间线与脱敏记录

UTC，删除列为 Kubernetes 审计的请求到达时刻，三次响应均为 200。最后一列为服务登记时间。

| 销毁操作                             | 受理         | 确认释放     | 删除         | 登记         |
| ------------------------------------ | ------------ | ------------ | ------------ | ------------ |
| 2dcc288c-8aae-4aac-b2f4-f20cea5e8f26 | 07:33:22.672 | 07:34:52.920 | 07:35:05.902 | 07:36:03.140 |
| ad939584-8832-4b70-b2ab-a5269323ea30 | 07:33:38.683 | 07:34:54.914 | 07:35:07.695 | 07:36:04.185 |
| ddf76919-7493-49d9-962b-efe4b3ff63c8 | 07:37:48.764 | 07:38:13.879 | 07:38:24.701 | 07:38:36.174 |

#### baseline

```text

2026-12-15T07:27:19.395Z OIDC linlan Bento
2026-12-15T07:27:19.433Z linlan undefined uninitialized absent
2026-12-15T07:27:20.239Z OIDC zhouheng Bento
2026-12-15T07:27:20.250Z zhouheng undefined uninitialized absent
2026-12-15T07:27:20.716Z OIDC alpha Bento
2026-12-15T07:27:20.725Z alpha undefined uninitialized absent
2026-12-15T07:27:21.582Z OIDC beta Bento
2026-12-15T07:27:21.591Z beta undefined uninitialized absent
2026-12-15T07:27:22.044Z OIDC control Bento
2026-12-15T07:27:22.053Z control undefined uninitialized absent
2026-12-15T07:29:05.196Z OIDC control Bento
2026-12-15T07:29:06.423Z control /api/v1/workspaces/default/open 202 34f39891-671f-4c6c-bbe7-df64260ca7c5 undefined undefined undefined
2026-12-15T07:29:07.317Z control 33b7664c-28cd-4764-92ca-b0ef0f102042 initializing provisioning
2026-12-15T07:29:21.792Z control 33b7664c-28cd-4764-92ca-b0ef0f102042 available ready
2026-12-15T07:29:22.233Z OIDC alpha Bento
2026-12-15T07:29:23.412Z alpha /api/v1/workspaces/default/open 202 fc5ade3b-814e-4462-baa9-90522cc5bb36 undefined undefined undefined
2026-12-15T07:29:24.251Z alpha 5b144473-687e-4c36-863a-696d08c13133 initializing provisioning
2026-12-15T07:29:41.136Z alpha 5b144473-687e-4c36-863a-696d08c13133 available ready
2026-12-15T07:29:41.643Z OIDC beta Bento
2026-12-15T07:29:42.840Z beta /api/v1/workspaces/default/open 202 3d944240-1d4d-4bdb-89fe-09ef0acc38e9 undefined undefined undefined
2026-12-15T07:29:43.771Z beta a83b5b8b-01b7-4cb0-9c9b-b91b8de82f0c initializing provisioning
2026-12-15T07:30:02.965Z beta a83b5b8b-01b7-4cb0-9c9b-b91b8de82f0c available ready
{"name":"control","wid":"33b7664c-28cd-4764-92ca-b0ef0f102042","volume":"229ab966-cd6e-45d4-85a2-1823e388f1d8/588edf44-26b4-4552-b8ac-477d9c3d8214","instance":"4bb1b3ad-5a27-4c4c-9afc-557917a21c43","claim":"workspace-c860f02e8bdabca2cfce244b33710830","uid":"229ab966-cd6e-45d4-85a2-1823e388f1d8","pv":"pvc-229ab966-cd6e-45d4-85a2-1823e388f1d8","pvid":"588edf44-26b4-4552-b8ac-477d9c3d8214","handle":"35870662-f859-11f1-98b7-5e94226795a5","owner":"2d3b1b170eed9fffef7ec8023ca50ffb5ce15d0f1d3892a95d97b1f3","pod":"dsh-d76ff7fc17290a42b33db037a0b98c83","sha":"04841f2066192789ed6dee55018709efe28de79d0f2aef33166018d4ddfee8e7","bytes":52}
2026-12-15T07:30:04.884Z readback 35870662-f859-11f1-98b7-5e94226795a5 04841f2066192789ed6dee55018709efe28de79d0f2aef33166018d4ddfee8e7
{"name":"alpha","wid":"5b144473-687e-4c36-863a-696d08c13133","volume":"a64d49e0-a906-46f2-a409-fc1c087921c0/749f59fd-2ce6-4d85-9442-cae09a59d80d","instance":"a887d2da-7995-40e3-96e6-eec5e88dfad0","claim":"workspace-33070b79778cc240bcf68d15b2f36a86","uid":"a64d49e0-a906-46f2-a409-fc1c087921c0","pv":"pvc-a64d49e0-a906-46f2-a409-fc1c087921c0","pvid":"749f59fd-2ce6-4d85-9442-cae09a59d80d","handle":"3fa7e631-f859-11f1-98b7-5e94226795a5","owner":"d5923ed29d6ec4d2ff46bd63bf96a1267459fb795d280bd4c718293b","pod":"dsh-0c25ad8982dda9b96869ff651e2edadf","sha":"35f7b9658388a705134c1ca74dc2f81bd15e0388f41b578217705582291a9305","bytes":50}
2026-12-15T07:30:05.917Z readback 3fa7e631-f859-11f1-98b7-5e94226795a5 35f7b9658388a705134c1ca74dc2f81bd15e0388f41b578217705582291a9305
{"name":"beta","wid":"a83b5b8b-01b7-4cb0-9c9b-b91b8de82f0c","volume":"b309b450-6bea-4e3e-9f87-dffdadb7a01d/387af277-26ee-45d5-836b-c295e3b56424","instance":"80ee5638-f252-4639-abca-d14ccc6048c8","claim":"workspace-6269affbf02de36a3c55ffe492d93023","uid":"b309b450-6bea-4e3e-9f87-dffdadb7a01d","pv":"pvc-b309b450-6bea-4e3e-9f87-dffdadb7a01d","pvid":"387af277-26ee-45d5-836b-c295e3b56424","handle":"4b37142e-f859-11f1-98b7-5e94226795a5","owner":"3ee611e6398fb38106efb43f33e383453e5e67ea7783aa4abbf74eea","pod":"dsh-acbb3c2b4ef60bc8964d9bdb62c35e9c","sha":"192562bb2c4e004b80728cbdc698b12468021275037d8840a2ff0bd8e95c83af","bytes":49}
2026-12-15T07:30:06.931Z readback 4b37142e-f859-11f1-98b7-5e94226795a5 192562bb2c4e004b80728cbdc698b12468021275037d8840a2ff0bd8e95c83af
/bento-l3-ben1003-e1c3801 sha256:7a78342ef2af99cb40e3339b22dbd04a43d1be4dac5939204313c1f1711e3d2e
/bento-l3-ben1003-e1c3801-app sha256:d6a69b011da7c9d583cf83e89ef7471e48b23d02311e96afd3001d38f2f172de
/bento-l3-ben1003-e1c3801-web sha256:6769dc3a703c719c1d2756bda113659be28ae16cf0da58dd5fd823d6b9a050ea
/bento-l3-ben1003-e1c3801-db sha256:82903352d6faf8f8a318bc4353d1cb1db67d4a5ff968d2799b2718e2cb00afa2
/bento-l3-ben1003-e1c3801-id sha256:909341c6881cbf498410217bfafa3fc70b37a653dc5588befc7737ceb61974a4

```

#### phase1

```text

2026-12-15T07:31:13.425Z OIDC linlan Bento
2026-12-15T07:31:13.857Z OIDC zhouheng Bento
2026-12-15T07:31:14.273Z OIDC control Bento
2026-12-15T07:31:14.712Z OIDC alpha Bento
2026-12-15T07:31:15.871Z alpha /api/v1/workspaces/5b144473-687e-4c36-863a-696d08c13133/destruction-requests 201 undefined d2d25eae-2984-488b-968d-9327cefa2410 undefined undefined
2026-12-15T07:31:15.883Z alpha /api/v1/ops/workspaces/5b144473-687e-4c36-863a-696d08c13133/destruction-confirmations 403 undefined undefined undefined undefined
2026-12-15T07:31:15.889Z alpha /api/v1/ops/workspaces/5b144473-687e-4c36-863a-696d08c13133/destroy 403 undefined undefined undefined undefined
2026-12-15T07:31:18.517Z readback 3fa7e631-f859-11f1-98b7-5e94226795a5 35f7b9658388a705134c1ca74dc2f81bd15e0388f41b578217705582291a9305
2026-12-15T07:31:18.791Z readback 35870662-f859-11f1-98b7-5e94226795a5 04841f2066192789ed6dee55018709efe28de79d0f2aef33166018d4ddfee8e7
2026-12-15T07:31:19.205Z OIDC beta Bento
2026-12-15T07:31:20.347Z beta /api/v1/workspaces/a83b5b8b-01b7-4cb0-9c9b-b91b8de82f0c/destruction-requests 201 undefined b5017519-3b1f-4ed0-b420-7def77ca06ba undefined undefined
2026-12-15T07:31:20.362Z beta /api/v1/ops/workspaces/a83b5b8b-01b7-4cb0-9c9b-b91b8de82f0c/destruction-confirmations 403 undefined undefined undefined undefined
2026-12-15T07:31:20.374Z beta /api/v1/ops/workspaces/a83b5b8b-01b7-4cb0-9c9b-b91b8de82f0c/destroy 403 undefined undefined undefined undefined
2026-12-15T07:31:22.966Z readback 4b37142e-f859-11f1-98b7-5e94226795a5 192562bb2c4e004b80728cbdc698b12468021275037d8840a2ff0bd8e95c83af
2026-12-15T07:31:23.268Z readback 35870662-f859-11f1-98b7-5e94226795a5 04841f2066192789ed6dee55018709efe28de79d0f2aef33166018d4ddfee8e7
2026-12-15T07:30:55.259Z OIDC control Bento
2026-12-15T07:31:06.000Z save 201 0924f89ef812dedb074c18989a77c72a35896f1f1eff258841a419321d0ce253 /workspace/test.pdf 0924f89ef812dedb074c18989a77c72a35896f1f1eff258841a419321d0ce253
Tue Dec 15 07:33:55 UTC 2026
ad939584-8832-4b70-b2ab-a5269323ea30|2026-12-15 07:33:38.683589+00|t||2026-12-15 07:33:55.499227+00
2dcc288c-8aae-4aac-b2f4-f20cea5e8f26|2026-12-15 07:33:22.672698+00|t||2026-12-15 07:33:58.504873+00
NAME                                       READY   STATUS    RESTARTS   AGE
pod/dsh-d76ff7fc17290a42b33db037a0b98c83   1/1     Running   0          4m50s

NAME                                                               STATUS   VOLUME                                     CAPACITY   ACCESS MODES   STORAGECLASS   VOLUMEATTRIBUTESCLASS   AGE
persistentvolumeclaim/workspace-33070b79778cc240bcf68d15b2f36a86   Bound    pvc-a64d49e0-a906-46f2-a409-fc1c087921c0   1Gi        RWOP           a02-hostpath   <unset>                 4m34s
persistentvolumeclaim/workspace-6269affbf02de36a3c55ffe492d93023   Bound    pvc-b309b450-6bea-4e3e-9f87-dffdadb7a01d   1Gi        RWOP           a02-hostpath   <unset>                 4m14s
persistentvolumeclaim/workspace-c860f02e8bdabca2cfce244b33710830   Bound    pvc-229ab966-cd6e-45d4-85a2-1823e388f1d8   1Gi        RWOP           a02-hostpath   <unset>                 4m51s
0 /tmp/audit.log
2026-12-15T07:33:21.233Z OIDC linlan Bento
2026-12-15T07:33:21.674Z OIDC zhouheng Bento
2026-12-15T07:33:22.154Z OIDC control Bento
2026-12-15T07:33:22.651Z OIDC alpha Bento
2026-12-15T07:33:23.030Z zhouheng /api/v1/ops/workspaces/5b144473-687e-4c36-863a-696d08c13133/destroy 202 2dcc288c-8aae-4aac-b2f4-f20cea5e8f26 undefined undefined undefined
2026-12-15T07:33:23.032Z alpha /api/v1/workspaces/default/open 409 undefined undefined undefined undefined
2026-12-15T07:33:23.043Z 2dcc288c-8aae-4aac-b2f4-f20cea5e8f26 destruction_locked pending_confirmation [ 'write_release' ]
2026-12-15T07:33:23.049Z 2dcc288c-8aae-4aac-b2f4-f20cea5e8f26 destruction_locked pending_confirmation [ 'write_release' ]
2026-12-15T07:33:23.058Z alpha /api/v1/workspaces/default/open 409 undefined undefined undefined undefined
2026-12-15T07:33:23.551Z readback 3fa7e631-f859-11f1-98b7-5e94226795a5 35f7b9658388a705134c1ca74dc2f81bd15e0388f41b578217705582291a9305
2026-12-15T07:33:23.867Z readback 35870662-f859-11f1-98b7-5e94226795a5 04841f2066192789ed6dee55018709efe28de79d0f2aef33166018d4ddfee8e7
2026-12-15T07:33:37.307Z OIDC linlan Bento
2026-12-15T07:33:37.768Z OIDC zhouheng Bento
2026-12-15T07:33:38.236Z OIDC control Bento
2026-12-15T07:33:38.661Z OIDC beta Bento
2026-12-15T07:33:39.046Z zhouheng /api/v1/ops/workspaces/a83b5b8b-01b7-4cb0-9c9b-b91b8de82f0c/destroy 202 ad939584-8832-4b70-b2ab-a5269323ea30 undefined undefined undefined
2026-12-15T07:33:39.061Z beta /api/v1/workspaces/default/open 409 undefined undefined undefined undefined
2026-12-15T07:33:39.071Z ad939584-8832-4b70-b2ab-a5269323ea30 destruction_locked pending_confirmation [ 'write_release' ]
2026-12-15T07:33:39.074Z ad939584-8832-4b70-b2ab-a5269323ea30 destruction_locked pending_confirmation [ 'write_release' ]
2026-12-15T07:33:39.083Z beta /api/v1/workspaces/default/open 409 undefined undefined undefined undefined
2026-12-15T07:33:39.406Z readback 4b37142e-f859-11f1-98b7-5e94226795a5 192562bb2c4e004b80728cbdc698b12468021275037d8840a2ff0bd8e95c83af
2026-12-15T07:33:39.699Z readback 35870662-f859-11f1-98b7-5e94226795a5 04841f2066192789ed6dee55018709efe28de79d0f2aef33166018d4ddfee8e7
alpha.log:2026-12-15T07:31:41.262Z OIDC linlan Bento
alpha.log:2026-12-15T07:31:41.697Z OIDC zhouheng Bento
alpha.log:2026-12-15T07:31:42.137Z OIDC control Bento
alpha.log:2026-12-15T07:31:42.606Z OIDC alpha Bento
alpha.log:2026-12-15T07:31:51.556Z post403 save 201 0924f89ef812dedb074c18989a77c72a35896f1f1eff258841a419321d0ce253
alpha.log:2026-12-15T07:31:57.062Z writer 0 /workspace/active.txt
alpha.log:2026-12-15T07:31:57.099Z linlan /api/v1/ops/members/alpha/exit 202 580c511d-a9fb-4d02-b53b-5440754fba43 undefined undefined undefined
alpha.log:2026-12-15T07:31:57.113Z linlan /api/v1/ops/workspaces/5b144473-687e-4c36-863a-696d08c13133/destruction-confirmations 201 undefined undefined d0839372-754b-4f5f-b352-7bba77f1baaa undefined
alpha.log:2026-12-15T07:31:57.114Z expires 2026-12-15T07:46:57.109489Z
alpha.log:2026-12-15T07:31:57.724Z zhouheng /api/v1/ops/workspaces/5b144473-687e-4c36-863a-696d08c13133/destroy 409 undefined undefined undefined undefined
alpha.log:2026-12-15T07:31:58.199Z readback 3fa7e631-f859-11f1-98b7-5e94226795a5 35f7b9658388a705134c1ca74dc2f81bd15e0388f41b578217705582291a9305
alpha.log:2026-12-15T07:31:58.466Z linlan /api/v1/ops/member-exits/580c511d-a9fb-4d02-b53b-5440754fba43/restore 200 undefined undefined undefined undefined
alpha.log:2026-12-15T07:32:01.541Z OIDC alpha Bento
beta.log:2026-12-15T07:32:28.695Z OIDC linlan Bento
beta.log:2026-12-15T07:32:29.143Z OIDC zhouheng Bento
beta.log:2026-12-15T07:32:29.606Z OIDC control Bento
beta.log:2026-12-15T07:32:30.111Z OIDC beta Bento
beta.log:2026-12-15T07:32:53.573Z post403 save 201 0924f89ef812dedb074c18989a77c72a35896f1f1eff258841a419321d0ce253
beta.log:2026-12-15T07:33:06.795Z writer 1140 /workspace/active.txt
beta.log:2026-12-15T07:33:06.863Z linlan /api/v1/ops/members/beta/exit 202 444b134e-ace5-42f5-bb46-6f720a84d095 undefined undefined undefined
beta.log:2026-12-15T07:33:06.948Z linlan /api/v1/ops/workspaces/a83b5b8b-01b7-4cb0-9c9b-b91b8de82f0c/destruction-confirmations 201 undefined undefined e25f5edd-cec7-46ef-8181-1f204a435c85 undefined
beta.log:2026-12-15T07:33:06.949Z expires 2026-12-15T07:48:06.944835Z
beta.log:2026-12-15T07:33:08.106Z zhouheng /api/v1/ops/workspaces/a83b5b8b-01b7-4cb0-9c9b-b91b8de82f0c/destroy 409 undefined undefined undefined undefined
beta.log:2026-12-15T07:33:10.304Z readback 4b37142e-f859-11f1-98b7-5e94226795a5 192562bb2c4e004b80728cbdc698b12468021275037d8840a2ff0bd8e95c83af
beta.log:2026-12-15T07:33:10.618Z linlan /api/v1/ops/member-exits/444b134e-ace5-42f5-bb46-6f720a84d095/restore 200 undefined undefined undefined undefined
beta.log:2026-12-15T07:33:11.149Z OIDC beta Bento
["2026-12-15T07:35:05.902632Z","workspace-33070b79778cc240bcf68d15b2f36a86",null]
["2026-12-15T07:35:05.911852Z","workspace-33070b79778cc240bcf68d15b2f36a86",200]
["2026-12-15T07:35:07.695304Z","workspace-6269affbf02de36a3c55ffe492d93023",null]
["2026-12-15T07:35:07.699526Z","workspace-6269affbf02de36a3c55ffe492d93023",200]

```

#### phase2

```text

2026-12-15T07:36:22.704Z OIDC beta Bento
2026-12-15T07:36:23.993Z beta /api/v1/workspaces/default/open 202 93c80c29-29d8-41dc-9eac-e956e74ffcd2 undefined undefined undefined
2026-12-15T07:36:24.950Z beta 9e3b013c-4130-41df-8d71-45a72bc69de0 initializing provisioning
2026-12-15T07:36:49.699Z beta 9e3b013c-4130-41df-8d71-45a72bc69de0 initializing preparation_failed
2026-12-15T07:37:11.572Z beta 9e3b013c-4130-41df-8d71-45a72bc69de0 available ready
2026-12-15T07:37:12.716Z readback 35870662-f859-11f1-98b7-5e94226795a5 04841f2066192789ed6dee55018709efe28de79d0f2aef33166018d4ddfee8e7
{"name":"beta","wid":"9e3b013c-4130-41df-8d71-45a72bc69de0","volume":"94cde0b4-12b9-487c-b7ee-ac645113dbe3/15c8fa1d-d7a9-4a32-a812-bfe8edb87248","instance":"79fdb545-e102-454c-b4bf-d543f2fb2bc6","claim":"workspace-83925dd4f39e9e1277f8790967f27400","uid":"94cde0b4-12b9-487c-b7ee-ac645113dbe3","pv":"pvc-94cde0b4-12b9-487c-b7ee-ac645113dbe3","pvid":"15c8fa1d-d7a9-4a32-a812-bfe8edb87248","handle":"3a58f779-f85a-11f1-98b7-5e94226795a5","owner":"1e67ab711ed415975d5332a4b38c33b1d605e139295cad2accb5691a","pod":"dsh-66d2911ee669728b2f233678e674d5d7","sha":"5f4f5f993ecf7cc42b04d8aa1d908738ef0d3b67bc16e27f63ec82cc2c3ac133","bytes":49}
2026-12-15T07:37:13.863Z readback 3a58f779-f85a-11f1-98b7-5e94226795a5 5f4f5f993ecf7cc42b04d8aa1d908738ef0d3b67bc16e27f63ec82cc2c3ac133
2026-12-15T07:37:15.652Z OIDC linlan Bento
2026-12-15T07:37:16.106Z OIDC zhouheng Bento
2026-12-15T07:37:16.514Z OIDC control Bento
2026-12-15T07:37:16.964Z OIDC beta Bento
2026-12-15T07:37:18.127Z beta /api/v1/workspaces/9e3b013c-4130-41df-8d71-45a72bc69de0/destruction-requests 201 undefined b11c3566-d573-4ee2-8f46-45e4fb323588 undefined undefined
2026-12-15T07:37:18.143Z beta /api/v1/ops/workspaces/9e3b013c-4130-41df-8d71-45a72bc69de0/destruction-confirmations 403 undefined undefined undefined undefined
2026-12-15T07:37:18.149Z beta /api/v1/ops/workspaces/9e3b013c-4130-41df-8d71-45a72bc69de0/destroy 403 undefined undefined undefined undefined
2026-12-15T07:37:20.767Z readback 3a58f779-f85a-11f1-98b7-5e94226795a5 5f4f5f993ecf7cc42b04d8aa1d908738ef0d3b67bc16e27f63ec82cc2c3ac133
2026-12-15T07:37:21.056Z readback 35870662-f859-11f1-98b7-5e94226795a5 04841f2066192789ed6dee55018709efe28de79d0f2aef33166018d4ddfee8e7
2026-12-15T07:37:35.115Z OIDC linlan Bento
2026-12-15T07:37:35.525Z OIDC zhouheng Bento
2026-12-15T07:37:35.925Z OIDC control Bento
2026-12-15T07:37:36.474Z OIDC beta Bento
2026-12-15T07:37:44.652Z post403 save 201 0924f89ef812dedb074c18989a77c72a35896f1f1eff258841a419321d0ce253
2026-12-15T07:37:46.749Z writer 225 /workspace/active.txt
2026-12-15T07:37:46.775Z linlan /api/v1/ops/members/beta/exit 202 b0992732-d79e-4fa2-8679-317da76cc2ee undefined undefined undefined
2026-12-15T07:37:46.797Z linlan /api/v1/ops/workspaces/9e3b013c-4130-41df-8d71-45a72bc69de0/destruction-confirmations 201 undefined undefined fce10b0d-cfa8-4f38-84e7-0a6ce10631ac undefined
2026-12-15T07:37:46.798Z expires 2026-12-15T07:52:46.783304Z
2026-12-15T07:37:47.401Z zhouheng /api/v1/ops/workspaces/9e3b013c-4130-41df-8d71-45a72bc69de0/destroy 409 undefined undefined undefined undefined
2026-12-15T07:37:47.842Z readback 3a58f779-f85a-11f1-98b7-5e94226795a5 5f4f5f993ecf7cc42b04d8aa1d908738ef0d3b67bc16e27f63ec82cc2c3ac133
2026-12-15T07:37:48.348Z post409 writer bytes 465 /workspace/active.txt
2026-12-15T07:37:48.359Z linlan /api/v1/ops/member-exits/b0992732-d79e-4fa2-8679-317da76cc2ee/restore 200 undefined undefined undefined undefined
2026-12-15T07:37:48.750Z OIDC beta Bento
2026-12-15T07:37:49.106Z zhouheng /api/v1/ops/workspaces/9e3b013c-4130-41df-8d71-45a72bc69de0/destroy 202 ddf76919-7493-49d9-962b-efe4b3ff63c8 undefined undefined undefined
2026-12-15T07:37:49.106Z beta /api/v1/workspaces/default/open 409 undefined undefined undefined undefined
2026-12-15T07:37:49.106Z race save 401
2026-12-15T07:37:49.115Z ddf76919-7493-49d9-962b-efe4b3ff63c8 destruction_locked pending_confirmation [ 'write_release' ]
2026-12-15T07:37:49.117Z ddf76919-7493-49d9-962b-efe4b3ff63c8 destruction_locked pending_confirmation [ 'write_release' ]
2026-12-15T07:37:49.128Z beta /api/v1/workspaces/default/open 409 undefined undefined undefined undefined
2026-12-15T07:37:49.437Z readback 3a58f779-f85a-11f1-98b7-5e94226795a5 5f4f5f993ecf7cc42b04d8aa1d908738ef0d3b67bc16e27f63ec82cc2c3ac133
2026-12-15T07:37:49.705Z readback 35870662-f859-11f1-98b7-5e94226795a5 04841f2066192789ed6dee55018709efe28de79d0f2aef33166018d4ddfee8e7
Tue Dec 15 07:37:59 UTC 2026
["79fdb545-e102-454c-b4bf-d543f2fb2bc6","Running","workspace-83925dd4f39e9e1277f8790967f27400"]
["4bb1b3ad-5a27-4c4c-9afc-557917a21c43","Running","workspace-c860f02e8bdabca2cfce244b33710830"]
NAME                                         STATUS   VOLUME                                     CAPACITY   ACCESS MODES   STORAGECLASS   VOLUMEATTRIBUTESCLASS   AGE
workspace-83925dd4f39e9e1277f8790967f27400   Bound    pvc-94cde0b4-12b9-487c-b7ee-ac645113dbe3   1Gi        RWOP           a02-hostpath   <unset>                 96s
workspace-c860f02e8bdabca2cfce244b33710830   Bound    pvc-229ab966-cd6e-45d4-85a2-1823e388f1d8   1Gi        RWOP           a02-hostpath   <unset>                 8m54s
ddf76919-7493-49d9-962b-efe4b3ff63c8|2026-12-15 07:37:48.764793+00|t|2026-12-15 07:38:00.489128+00|
2235 /workspace/active.txt
2280 /workspace/active.txt
4 /tmp/audit.log
2026/12/15 07:38:11 fence-ac0ced6692663044c7fe5754def106207c4c8bedc34e5c8a
2026/12/15 07:38:34 destroy-e4a10c46292d57e62d8cb4af71621b19e1e6b6d35dc39709
5b144473-687e-4c36-863a-696d08c13133|2dcc288c-8aae-4aac-b2f4-f20cea5e8f26|2026-12-15 07:33:22.672698+00|2026-12-15 07:34:52.920964+00|2026-12-15 07:36:03.140308+00|t
a83b5b8b-01b7-4cb0-9c9b-b91b8de82f0c|ad939584-8832-4b70-b2ab-a5269323ea30|2026-12-15 07:33:38.683589+00|2026-12-15 07:34:54.914913+00|2026-12-15 07:36:04.185858+00|t
9e3b013c-4130-41df-8d71-45a72bc69de0|ddf76919-7493-49d9-962b-efe4b3ff63c8|2026-12-15 07:37:48.764793+00|2026-12-15 07:38:13.879228+00|2026-12-15 07:38:36.174526+00|t
NAME                                         STATUS   VOLUME                                     CAPACITY   ACCESS MODES   STORAGECLASS   VOLUMEATTRIBUTESCLASS   AGE
workspace-c860f02e8bdabca2cfce244b33710830   Bound    pvc-229ab966-cd6e-45d4-85a2-1823e388f1d8   1Gi        RWOP           a02-hostpath   <unset>                 9m37s
35870662-f859-11f1-98b7-5e94226795a5
state.json
["2026-12-15T07:35:05.902632Z","workspace-33070b79778cc240bcf68d15b2f36a86",null]
["2026-12-15T07:35:05.911852Z","workspace-33070b79778cc240bcf68d15b2f36a86",200]
["2026-12-15T07:35:07.695304Z","workspace-6269affbf02de36a3c55ffe492d93023",null]
["2026-12-15T07:35:07.699526Z","workspace-6269affbf02de36a3c55ffe492d93023",200]
["2026-12-15T07:38:24.701540Z","workspace-83925dd4f39e9e1277f8790967f27400",null]
["2026-12-15T07:38:24.705611Z","workspace-83925dd4f39e9e1277f8790967f27400",200]
0924f89ef812dedb074c18989a77c72a35896f1f1eff258841a419321d0ce253  /csi-data-dir/35870662-f859-11f1-98b7-5e94226795a5/test.pdf
docker.io/bento-l3-acceptance-base/dsh:364cea8 sha256:3d33b31609711c625281e945bc9b85b31a4ed98be3e436070c1a8659331a1ca0
registry.k8s.io/agent-sandbox/agent-sandbox-controller:v1.0.10 sha256:a44f5a31ca2c7a861dcb2fbb8686f3adda9d762d68523527048d884105660df7
registry.k8s.io/sig-storage/hostpathplugin:v1.17.1 sha256:9343e933a8c9917058ede930ec03abbb031e133c3821aa14333d6f759fc30f3a

```

## 核准隔离环境功能验收

2026-12-11 在 `server-007` 的 A 线专用 `bento-l2-ben1003-322da37` 联验，运行基线为 `322da37846c9b63907b18b9c53ff3fbdc3441267`。平台与沙盒分别使用独立 K3s v1.34.1+k3s1，集群 UID 分别为 `b2c757e4-ebd8-4697-ad81-a1228ad4294d` 和 `1461bd07-5c0a-40fb-8d40-ad13c62f15b8`。三个合成账号经 Keycloak 26.8.2 的新 realm 登录。门户经受信 HTTPS 及实际 Gateway 连接原生 DSH 0.2.2-rc.5，模型使用固定应答。Agent Sandbox v1.0.10 经 HostPath CSI v1.17.1 分配独立的 1 GiB `ReadWriteOncePod` 卷，绑定策略为 `Immediate`，回收策略为 `Delete`。实际 Server 和持久工作器使用专属 PostgreSQL 17.11。销毁身份仅获准删除目标 PVC。

| 阶段               | 核准环境实测                                                                                                                                                                                                                                        |
| ------------------ | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| 授权与原卷校验     | 成员直接提交销毁返回 `403`，仍经原生 DSH 读回原文件。运营受理退出后，在原 PVC UID 前置条件下临时改变测试卷的所有者标签。错配提交返回 `409`，持久销毁操作数为 0，原 PVC/PV 及 PDF 摘要不变。恢复标签后使用同一确认成功受理。                         |
| 等待原写入权       | 保持原退出的可信回执未发布，恢复合成成员登录资格，并发提交原环境的保存、默认 Workspace 重开和运营销毁。保存返回 `401`，重开返回 `409`，销毁返回 `202`。同键重投、操作回读和处置摘要指向同一销毁操作，显示 `destruction_locked` 和 `write_release`。 |
| 持久工作器重试     | 回执未发布时，退出仍未确认写入权释放。原销毁工作器推进重试时间，删除目标未固定，原 PVC/PV 无删除标记，CSI 后端原文件摘要一致。原卷没有新的写入 Pod。锁定后重开和取回分别返回 `409`。                                                                |
| 原写入权回收与销毁 | 放行本轮观察器后，匹配原 Pod UID、PVC/PV UID 与 CSI 卷句柄的 CRI 停止及 CSI 卸载回执被接受。同一销毁操作随后确认在线删除和 CSI 回收，原 PVC、PV 和后端目录消失。独立对照 Workspace 保持原绑定并经原生 DSH 读回同一 PDF 摘要。                       |

持久操作 `e0bf98df-797c-4197-ac84-bc9a57de07e6` 关联原关闭 `79f28b1b-8e83-4068-a35e-b4c0ec3332e6`、原 Pod `2d1d1a51-8651-4d2d-81e9-7629a383f8eb`、原 PVC `c05e99dd-2dfa-41e3-95e4-7e2e429c6e14` 和原 PV `19684b8e-5804-4be7-a0c2-8c38da57ee02`。北京时间 17:54:49 受理，17:54:53 观察端发布可信回执，17:55:00 服务确认写入权释放，17:55:35 持久操作登记在线删除。浏览器驱动在回执发布后因终态轮询变量未初始化中断。续跑以同一操作 ID 和原卷标识回读终态，重新建立对照浏览器会话后复核原 DSH 绑定和文件。两段证据连接同一持久操作。

复跑沿用 [正常销毁的真实入口与隔离部署](BEN-10-01-WORKSPACE-DESTRUCTION-VERIFICATION.md#ben-a03-原生-dsh-在线销毁复验入口)。与正常销毁轮的差异是，在浏览器完成锁冲突和只读审计之前暂缓原退出回执的发布，同时保持销毁工作器运行。控制范围为本轮观察器，原 Pod 可先由 K3s 停止。证据目录为 `server-007:~/bento-dev/bento-l2/evidence/ben1003-322da37/`。

核准环境功能验收通过。生产 P03 全量仍受阻，待真实故障域、组织授权、目标 CSI 和生产证据验收。容量与备份继续待确认。

## 范围和环境

2026-12-11 开发阶段验证 BEN-10-03，沿用 BEN-A03 的成员申请、运营确认和退出流程。以 `bento-a` 中本证据随附的工作区变更为被测源码，基线为 `229647aebca74f2f9f8c4e3eca0f351e8d887916`，任务分支为 `codex/ben-10-03-destruction-protection`。本轮授权覆盖任务分支、验证、PR 审查和依门禁合并。验收只用本轮独占节点、数据库和用例命名空间。

实际运行组件的镜像或构建标识如下。

| 组件                  | 镜像／文件 SHA-256                                                 |
| --------------------- | ------------------------------------------------------------------ |
| K3s v1.34.1+k3s1      | `3b059d14cceeae99dac1ab6338f374b4810169cb3e8d3ce5dddfcfbd8b98f7ba` |
| Agent Sandbox v1.0.10 | `594f4853913bca2b336d0267fe0978445f1aaa5837ed23797e48e745c8d6b610` |
| HostPath CSI v1.17.1  | `ec6ded2430d4c5c6251e8d3a6ca55c675d6bd1b1ee8c012eab13aaa81be9c967` |
| PostgreSQL 17.11      | `b1699ff5efde205032ba6deda56e180f3570fffc2b9897c86bc08164f99838d1` |
| Node.js 验收镜像      | `cc00a9d32a9c97df34021171caa9b8912a7227a70a0ecc5de1f49684e7b0df26` |
| CRI/CSI 关闭观察器    | `37fdcc7932aac7f7867809b19967007470498f13f7f22d7df1515ffa9d6854f7` |

## 复跑

1. 建立容器名、主机名和节点名均为 `bento-a-ben1003` 的独立 Docker K3s v1.34.1+k3s1 节点，并仅映射本机 API 端口。安装 Agent Sandbox v1.0.10 和 HostPath CSI v1.17.1。按 [容器化 CSI 挂载](BEN-A03-EXIT-VERIFICATION.md#容器化-k3s-的-csi-挂载) 设置共享挂载，在 `default` 部署 `csi-hostpathplugin-0`。保留 hostpath、registrar、attacher、provisioner 及对应 RBAC。裁掉 liveness sidecar 时同步移除 hostpath 的对应探针。创建同名 StorageClass，驱动为 `hostpath.csi.k8s.io`，绑定模式为 `Immediate`，回收策略为 `Delete`。确认 CSINode 登记驱动。
2. 用 [验收镜像](../../../scripts/acceptance/fixtures/ben-a02-provider/Dockerfile) 构建并导入 `bento-a-ben1003-fixture:1`。按节点架构构建 [关闭观察器](../../../apps/bento-server/cmd/hostpath-fence/main.go)，放入节点容器的 `/tmp/ben1003-fence`。准备独立 PostgreSQL 17 实例及节点专用 kubeconfig，context 为 `default`。
3. 在 `apps/bento-server` 下用本轮连接地址执行 [HTTPS 集成测试](../../../apps/bento-server/internal/server/destruction_binding_kubernetes_test.go)。用例创建独立命名空间、DB schema 和仅能删除目标 PVC 的身份。完成后清理本轮独立节点、数据库及临时凭据。

```sh
BENTO_BEN1003_KUBECONFIG="$test_kubeconfig" \
  BENTO_BEN1003_DATABASE_URL="$test_dsn" \
  go test -count=1 -v ./internal/server -run '^TestDestructionWriteReleaseKubernetesHTTPS$'
```

从仓库根目录用 `BENTO_WORKSPACE_TEST_DATABASE_URL="$test_dsn" npm run check` 跑基础检查和 PostgreSQL 回归，其中 `TestDestructionRequestHTTP` 覆盖已确认回收后的正常受理、原操作重投和工作器推进。

## 隔离验证结果

首次暂缓 CRI/CSI 回执的用例通过，用时 64.82 秒。复测改为暂缓 Stop，额外验证原 Pod 在销毁锁定后仍可完成真实写入，并检查 PV 与后端目录消失。复测通过，用时 67.26 秒。根目录 `npm run check` 启用隔离 PostgreSQL 后通过。

HTTP 用例运行实际 Server 路由与 Workspace 工作器，使用签名测试 OIDC 和 Node.js 验收负载。故障注入只暂缓旧 Pod 的 Stop 调用，恢复后执行真实 Kubernetes Stop 与 CRI/CSI 取证。用例预置一条已提取但仍带私有暂存的取回记录，随后由实际取回工作器清除。阶段观察上限为 90 秒，整次用例上限为 4 分钟。见 [需求](../../10-requirements/BENTO-REQUIREMENTS.md) 与 [接口](../../20-interfaces/BENTO-SERVER-INTERFACE.md)。

| 步骤                          | 实测结果                                                                                                                                                                                |
| ----------------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| 成员申请，运营确认并受理退出  | 成员以原绑定发起申请，运营登记确认。普通成员提交销毁返回 `403`。退出受理后过期确认、实际 PVC 所有者不匹配均返回 `409`，每次回读销毁操作数均为 0。                                       |
| Stop 暂缓，运营提交并重投销毁 | 返回 `202`、原 `Location` 和同一操作 ID。操作、处置摘要和退出回读显示 `destruction_locked`、`write_release`，退出仍待确认。                                                             |
| 原 Pod 仍可写，工作器重试     | 写入原 CSI 卷的文件可从磁盘读回。恢复登录后重开、运营新取回、领取暂存文件各返回 `409`。工作器重试后无已固定删除目标，Provider 删除调用为 0，原 PVC/PV 及内容保留。                      |
| 放行原 Stop 并收取可信回执    | 原动作匹配 CRI 容器与 CSI 卷，退出确认写入权释放，销毁查询清除 `write_release`，锁持续生效。取回暂存仍在时领取被拒，删除调用仍为 0。                                                    |
| 启动取回工作器清除暂存        | PostgreSQL 中私有暂存清空，销毁工作器固定原 PVC/PV UID 与 CSI 句柄并调用 Kubernetes 删除。原 PVC、PV 及 HostPath 数据目录消失，邻居绑定与原文件保持一致。原销毁操作仍唯一，无重开记录。 |

## 目标环境缺口

本节开发阶段使用单节点 HostPath CSI 和测试负载，覆盖销毁锁与实际删除门槛。核准环境结果见上节，生产真实故障域仍待验证。在线处置回执、独立容量计量与备份见 [BEN-10-01 证据](BEN-10-01-WORKSPACE-DESTRUCTION-VERIFICATION.md)。

## B checkout 浏览器回归

2026-12-11，在 `bento-b` 使用独占 PostgreSQL 17.12、Playwright Chromium Headless 160.0.8195.19、签名测试 OIDC、实际 Bento HTTPS 门户和 Gateway。基线 `a9d81a8f7f113c439b462d2ae439260a1313faf5` 在旧销毁断言处失败，实得 `202`，预期 `409`。候选在新数据库执行同一入口通过。

```sh
BENTO_AUTH_TEST_DATABASE_URL="$test_dsn" \
  BENTO_TEST_PLAYWRIGHT_MODULE="$playwright_core_index" \
  go -C apps/bento-server test -count=1 -v ./internal/server -run '^TestWorkspaceExitBrowser$'
```

浏览器用独立成员开通 Workspace 并提交销毁申请。普通成员提交销毁返回 `403`，模拟原卷绑定变化时运营提交返回 `409`，两次均从处置摘要回读确认无销毁锁。恢复匹配绑定后，写入权未知时返回 `202`，同键重投的 `Location` 和操作 ID 一致，原操作和处置摘要都返回 `destruction_locked`、`onlineDeletion: pending_confirmation` 与 `pendingChecks: ["write_release"]`。退出操作仍待确认且写入权未释放。运营取回返回 `409`，经运营恢复成员、重新登录后重开仍返回 `409`。

实际持久销毁工作器推进了该操作的重试时间，PostgreSQL 回读确认同一操作没有固定删除目标、没有在线删除回执，替身 Provider 的删除调用为零。写入权未知和卷绑定变化由测试夹具产生。真实旧写入端和原卷删除由上节 Kubernetes 卷验证覆盖。见[浏览器脚本](../../../scripts/acceptance/operations-exit.mjs)与[测试入口](../../../apps/bento-server/internal/server/exit_browser_test.go)。
