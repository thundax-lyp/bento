# BEN-10-03 活动写入或停止未知时的销毁保护验证

## 2026-12-15 双机写入权回收与原卷恢复

**BEN-10-03 单行通过。** 用户核准功能、独立故障及销毁演练，指定写入权回收须跨机器或节点。MASTER 登记双机窗口，A 停压、C 停止。单节点结果用于拒绝后的原卷可用性等功能判定。跨机回收以此节双机记录为准。生产 BEN-P03 另验，仍受阻。

### 断言与实测

| 核对项       | 预期与实测                                                                                                                                                                                                                                                                                                                                                                                       |
| ------------ | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| 成员无权执行 | 确认及执行均 403，未新增销毁操作，原 Workspace ready。随后通过原生 DSH 保存 before.pdf，201。                                                                                                                                                                                                                                                                                                    |
| 目标不符     | 单节点补验 alpha，按原 PVC UID 校验后改变所有者。双运营提交 409，处置摘要无销毁锁。恢复标签并恢复成员资格，等待本次退出独立要求的旧写入权回收。重新登录、门户重开返回 202，Workspace、PVC UID、PV UID 和 CSI 句柄均与退出前一致。通过 DSH 文件接口按 SHA-256 查询 before.pdf 返回 200，新建 after.pdf 返回 201，按摘要查询新文件返回 200。两文件均为相同 23 字节测试内容，另核对原标记及对照卷。 |
| 受理和重挂   | 双机 beta 的原 Pod 持续追加文件。并发保存、重开及两个副本同键销毁分别返回 401、409、202、202。保存使用退出前会话，401 仅证明该会话已失效。两副本返回并回读同一操作，数据库仅一笔。受理即 destruction_locked，在线删除 pending_confirmation，待核对 write_release。运营页面实际显示「等待回收旧写入权」。恢复后登录的成员再次重开 409，访问票据入口 404，原卷只有原 Pod 挂载，未新增写入端。      |
| 未确认时保护 | 锁定后 active.txt 从 2175 增至 2205 字节。恢复控制器后原 Pod 消失，但仍暂缓发布回执。原 PVC Bound、后端文件摘要一致。两阶段审计均只有此前单节点 beta 的两条事件，工作器重试未固定目标。                                                                                                                                                                                                          |
| 确认后删除   | 观察器核实原 Pod、节点、CRI 停止与 CSI 卸载后于 UTC 07:56:32 发布回执。平台 07:56:39.119 登记释放。远端 07:56:47.782 收到原 PVC 删除，返回 200。CSI 后端目录、原 PVC/PV 消失。平台 07:57:05.503 登记在线删除与存储回执。对照卷文件 SHA-256 一致。                                                                                                                                                |

### 部署与复跑差异

- 复用 B 线补验节点，kube-system UID 为 `ad5ef724-37b4-4658-89b5-d4517acb7212`，节点 UID 为 `f318e986-f1d7-4bf9-9b1a-a948f864bf76`。按下节配置从 e1c3801 建立新环境，单节点补验在此运行。随后停止该平台、身份、入口和数据库容器。保留专属 K3s、控制器、真实 HostPath CSI、节点侧观察器和 DSH。先前两份保留卷只用于区分样本。
- 双机平台运行在本机 Docker，8 CPU、7.75 GiB，磁盘可用 251 GiB。以 `fc1ce23002d59cd7537b9e48352ad932ee421e86` 将下节构建命令的 GOARCH 改为 arm64。与 e1c3801 仅文档不同。两个应用副本共享新 PostgreSQL 17 和 Keycloak 26.8.2，专属 TLS 代理按测试请求选择副本，代理日志记录实际路由。浏览器在 server-007 运行，固定新证书公钥，经回环隧道访问本机门户。独立通道连接远端 K3s API 及指定 DSH Pod。仅本轮 Provider 和删除身份供应用使用。两端各自保留时间戳，三次往返采样所见时差绝对值小于 0.2 秒，回收与删除间隔超过 8 秒。
- server-007 有 64 CPU、62 GiB，双机前可用内存 15 GiB，磁盘可用 8.5 TiB。本轮 K3s 上限 5 GiB。两端仅运行功能请求，未发压。按下节步骤对新样本单独演练，暂停专用控制器，待锁定、审计与对照读回后恢复 1/1。用本机数据库原关闭记录在远端执行单次回收观察，用原持久目标和远端 Sandbox 时间发布删除回执。按 UID 清理本轮环境，远端、本机分别于北京时间 15:57:48、15:57:49 释放。
- 覆盖平台与旧写入端分离、独立控制器停止及回执未确认。两副本同宿主，存储在单个沙盒节点。未验证物理节点失联、跨节点卷接管、自然人审批、生产存储池或负载。虚拟运营人员分别为 linlan 与 zhouheng。

### 补验脱敏记录

#### 单节点恢复与界面

```text
2026-12-15T07:44:08.249Z OIDC linlan Bento
2026-12-15T07:44:08.282Z linlan undefined uninitialized absent
2026-12-15T07:44:08.806Z OIDC zhouheng Bento
2026-12-15T07:44:08.817Z zhouheng undefined uninitialized absent
2026-12-15T07:44:09.339Z OIDC alpha Bento
2026-12-15T07:44:09.347Z alpha undefined uninitialized absent
2026-12-15T07:44:09.845Z OIDC beta Bento
2026-12-15T07:44:09.854Z beta undefined uninitialized absent
2026-12-15T07:44:10.332Z OIDC control Bento
2026-12-15T07:44:10.342Z control undefined uninitialized absent
2026-12-15T07:48:03.231Z OIDC control Bento
2026-12-15T07:48:04.719Z control /api/v1/workspaces/default/open 202 120a1701-cdf2-4ebc-a14d-a07a80f28ffc undefined undefined undefined
2026-12-15T07:48:05.689Z control bd2d5a1e-3437-441b-b748-047c168cbf3e initializing provisioning
2026-12-15T07:48:22.606Z control bd2d5a1e-3437-441b-b748-047c168cbf3e available ready
2026-12-15T07:48:23.087Z OIDC alpha Bento
2026-12-15T07:48:24.314Z alpha /api/v1/workspaces/default/open 202 1f65f67a-b0c3-4748-9413-f7364ac88fca undefined undefined undefined
2026-12-15T07:48:25.210Z alpha 8dcf44c1-e215-47d6-913c-228a29ade705 initializing provisioning
2026-12-15T07:48:42.023Z alpha 8dcf44c1-e215-47d6-913c-228a29ade705 available ready
2026-12-15T07:48:42.529Z OIDC beta Bento
2026-12-15T07:48:43.704Z beta /api/v1/workspaces/default/open 202 374cc7af-7e2a-436a-9f28-278c16f1c0b5 undefined undefined undefined
2026-12-15T07:48:44.598Z beta 256d5685-bf87-40e2-9db6-716057778099 initializing provisioning
2026-12-15T07:49:01.506Z beta 256d5685-bf87-40e2-9db6-716057778099 available ready
{"name":"control","wid":"bd2d5a1e-3437-441b-b748-047c168cbf3e","volume":"3d8b62cb-d4bc-4a5c-8f94-e69ed8984136/b475833a-15b4-4e8a-a47a-f4cd60cc3ce0","instance":"1f1ada49-da30-4c80-9e09-dad08117a088","claim":"workspace-4d49b884d0b34e8f4c5a1d95afe1f79a","uid":"3d8b62cb-d4bc-4a5c-8f94-e69ed8984136","pv":"pvc-3d8b62cb-d4bc-4a5c-8f94-e69ed8984136","pvid":"b475833a-15b4-4e8a-a47a-f4cd60cc3ce0","handle":"dbf2ff0c-f85b-11f1-a8f9-3e42a9c74955","owner":"43ba1e2bf34c03a1fa4da8976b622a7381c38da8487f2171b2408df6","pod":"dsh-006a28ac3abe03e48de74b5f93a054d3","sha":"9754d00a1da2096b0cd301a7a6ee06aef5f1ca1af9ddc20a7992052121ddc8e0","bytes":52}
2026-12-15T07:49:03.533Z readback dbf2ff0c-f85b-11f1-a8f9-3e42a9c74955 9754d00a1da2096b0cd301a7a6ee06aef5f1ca1af9ddc20a7992052121ddc8e0
{"name":"alpha","wid":"8dcf44c1-e215-47d6-913c-228a29ade705","volume":"b05c88e6-a5f4-4397-a23f-47b2ff745734/51e6631f-51d3-4c0f-8915-91d1f39428ba","instance":"8fddcfa4-7085-4f2f-ae36-a4a1e1c74623","claim":"workspace-de1172d4cdd0e613453ff5ccb493e71b","uid":"b05c88e6-a5f4-4397-a23f-47b2ff745734","pv":"pvc-b05c88e6-a5f4-4397-a23f-47b2ff745734","pvid":"51e6631f-51d3-4c0f-8915-91d1f39428ba","handle":"e7af1499-f85b-11f1-a8f9-3e42a9c74955","owner":"1614dd2841cb65ae2575c834b17f0f7027f37bfa501cfeffe339454f","pod":"dsh-20eb5e0e3dddcce2226d865e74c785f6","sha":"7c294e4ae978898902d9a9098fdf1dc07b4f308ac91429a7efc7c99975a4f05f","bytes":50}
2026-12-15T07:49:04.596Z readback e7af1499-f85b-11f1-a8f9-3e42a9c74955 7c294e4ae978898902d9a9098fdf1dc07b4f308ac91429a7efc7c99975a4f05f
{"name":"beta","wid":"256d5685-bf87-40e2-9db6-716057778099","volume":"c71ddc66-8bca-4e30-8aa8-28c82a2a3635/cc21ec6e-4a65-4b79-bb4f-f71a8012ccc8","instance":"d1763765-4cda-44b7-a400-288ff4e2f7da","claim":"workspace-6c6213fcf97a713789b0fb242629efc0","uid":"c71ddc66-8bca-4e30-8aa8-28c82a2a3635","pv":"pvc-c71ddc66-8bca-4e30-8aa8-28c82a2a3635","pvid":"cc21ec6e-4a65-4b79-bb4f-f71a8012ccc8","handle":"f33b1db2-f85b-11f1-a8f9-3e42a9c74955","owner":"a23bc6d9fc44450ae1016194d7e8b24651b3192f7c55a76e6f031f46","pod":"dsh-083d744d000ef16eccf139ac5505c2ab","sha":"9c6a0d0bc823cd36f5f5e3b5b582618c2f0977d887d8fbad3585b877efbc4b65","bytes":49}
2026-12-15T07:49:05.675Z readback f33b1db2-f85b-11f1-a8f9-3e42a9c74955 9c6a0d0bc823cd36f5f5e3b5b582618c2f0977d887d8fbad3585b877efbc4b65
2026-12-15T07:49:07.192Z OIDC linlan Bento
2026-12-15T07:49:07.616Z OIDC zhouheng Bento
2026-12-15T07:49:08.079Z OIDC control Bento
2026-12-15T07:49:08.529Z OIDC alpha Bento
2026-12-15T07:49:09.715Z alpha /api/v1/workspaces/8dcf44c1-e215-47d6-913c-228a29ade705/destruction-requests 201 undefined a3b03574-9004-4b32-b8b0-6f66e0ce0e43 undefined undefined
2026-12-15T07:49:09.729Z alpha /api/v1/ops/workspaces/8dcf44c1-e215-47d6-913c-228a29ade705/destruction-confirmations 403 undefined undefined undefined undefined
2026-12-15T07:49:09.734Z alpha /api/v1/ops/workspaces/8dcf44c1-e215-47d6-913c-228a29ade705/destroy 403 undefined undefined undefined undefined
2026-12-15T07:49:12.393Z readback e7af1499-f85b-11f1-a8f9-3e42a9c74955 7c294e4ae978898902d9a9098fdf1dc07b4f308ac91429a7efc7c99975a4f05f
2026-12-15T07:49:12.686Z readback dbf2ff0c-f85b-11f1-a8f9-3e42a9c74955 9754d00a1da2096b0cd301a7a6ee06aef5f1ca1af9ddc20a7992052121ddc8e0
2026-12-15T07:49:13.131Z OIDC beta Bento
2026-12-15T07:49:14.278Z beta /api/v1/workspaces/256d5685-bf87-40e2-9db6-716057778099/destruction-requests 201 undefined c695c7bf-2eb8-4669-85b6-9d482c852362 undefined undefined
2026-12-15T07:49:14.298Z beta /api/v1/ops/workspaces/256d5685-bf87-40e2-9db6-716057778099/destruction-confirmations 403 undefined undefined undefined undefined
2026-12-15T07:49:14.303Z beta /api/v1/ops/workspaces/256d5685-bf87-40e2-9db6-716057778099/destroy 403 undefined undefined undefined undefined
2026-12-15T07:49:16.945Z readback f33b1db2-f85b-11f1-a8f9-3e42a9c74955 9c6a0d0bc823cd36f5f5e3b5b582618c2f0977d887d8fbad3585b877efbc4b65
2026-12-15T07:49:17.251Z readback dbf2ff0c-f85b-11f1-a8f9-3e42a9c74955 9754d00a1da2096b0cd301a7a6ee06aef5f1ca1af9ddc20a7992052121ddc8e0
2026-12-15T07:49:18.853Z OIDC linlan Bento
2026-12-15T07:49:19.297Z OIDC zhouheng Bento
2026-12-15T07:49:19.730Z OIDC control Bento
2026-12-15T07:49:20.147Z OIDC alpha Bento
2026-12-15T07:49:28.482Z post403 save 201 0924f89ef812dedb074c18989a77c72a35896f1f1eff258841a419321d0ce253
2026-12-15T07:49:28.511Z linlan /api/v1/ops/members/alpha/exit 202 809d00f4-68ed-4919-a524-1c4d593f7a7c undefined undefined undefined
2026-12-15T07:49:28.527Z linlan /api/v1/ops/workspaces/8dcf44c1-e215-47d6-913c-228a29ade705/destruction-confirmations 201 undefined undefined 1d8ac3eb-3dde-49aa-9a57-4365170e9f06 undefined
2026-12-15T07:49:28.528Z expires 2026-12-15T08:04:28.52408Z
2026-12-15T07:49:29.124Z zhouheng /api/v1/ops/workspaces/8dcf44c1-e215-47d6-913c-228a29ade705/destroy 409 undefined undefined undefined undefined
2026-12-15T07:49:29.563Z readback e7af1499-f85b-11f1-a8f9-3e42a9c74955 7c294e4ae978898902d9a9098fdf1dc07b4f308ac91429a7efc7c99975a4f05f
2026-12-15T07:49:29.797Z linlan /api/v1/ops/member-exits/809d00f4-68ed-4919-a524-1c4d593f7a7c/restore 200 undefined undefined undefined undefined
2026-12-15T07:49:30.267Z OIDC alpha Bento
2026-12-15T07:49:30.280Z no destruction lock after 409 8dcf44c1-e215-47d6-913c-228a29ade705
2026/12/15 07:49:38 fence-a0ebed8197f99359d7c778f66454b0bc21820f0127e6c841
2026-12-15T07:49:47.086Z OIDC alpha Bento
2026-12-15T07:49:47.098Z restored 8dcf44c1-e215-47d6-913c-228a29ade705 released
2026-12-15T07:49:47.113Z alpha /api/v1/workspaces/default/open 202 2e06e001-689c-48d1-8a99-c0fd4d1af5a5 undefined undefined undefined
2026-12-15T07:50:12.406Z reopened same binding 8dcf44c1-e215-47d6-913c-228a29ade705 b05c88e6-a5f4-4397-a23f-47b2ff745734 51e6631f-51d3-4c0f-8915-91d1f39428ba e7af1499-f85b-11f1-a8f9-3e42a9c74955
2026-12-15T07:50:12.826Z OIDC alpha Bento
2026-12-15T07:50:21.088Z verify before 200 /workspace/before.pdf 23 0924f89ef812dedb074c18989a77c72a35896f1f1eff258841a419321d0ce253
2026-12-15T07:50:23.416Z new save 201 /workspace/after.pdf 0924f89ef812dedb074c18989a77c72a35896f1f1eff258841a419321d0ce253
2026-12-15T07:50:24.725Z verify after 200 /workspace/after.pdf 23 0924f89ef812dedb074c18989a77c72a35896f1f1eff258841a419321d0ce253
2026-12-15T07:50:25.038Z readback e7af1499-f85b-11f1-a8f9-3e42a9c74955 7c294e4ae978898902d9a9098fdf1dc07b4f308ac91429a7efc7c99975a4f05f
2026-12-15T07:50:25.314Z readback dbf2ff0c-f85b-11f1-a8f9-3e42a9c74955 9754d00a1da2096b0cd301a7a6ee06aef5f1ca1af9ddc20a7992052121ddc8e0
2026-12-15T07:50:27.036Z OIDC linlan Bento
2026-12-15T07:50:27.469Z OIDC zhouheng Bento
2026-12-15T07:50:27.938Z OIDC control Bento
2026-12-15T07:50:28.358Z OIDC beta Bento
2026-12-15T07:50:36.681Z post403 save 201 0924f89ef812dedb074c18989a77c72a35896f1f1eff258841a419321d0ce253
2026-12-15T07:50:38.779Z writer 225 /workspace/active.txt
2026-12-15T07:50:38.807Z linlan /api/v1/ops/members/beta/exit 202 e9d891c5-6af3-4f6f-8046-43a2f4d4bd38 undefined undefined undefined
2026-12-15T07:50:38.820Z linlan /api/v1/ops/workspaces/256d5685-bf87-40e2-9db6-716057778099/destruction-confirmations 201 undefined undefined 17cc61ba-c023-4c22-a1d8-73d7811e23ed undefined
2026-12-15T07:50:38.821Z expires 2026-12-15T08:05:38.817413Z
2026-12-15T07:50:39.419Z zhouheng /api/v1/ops/workspaces/256d5685-bf87-40e2-9db6-716057778099/destroy 409 undefined undefined undefined undefined
2026-12-15T07:50:39.827Z readback f33b1db2-f85b-11f1-a8f9-3e42a9c74955 9c6a0d0bc823cd36f5f5e3b5b582618c2f0977d887d8fbad3585b877efbc4b65
2026-12-15T07:50:40.054Z linlan /api/v1/ops/member-exits/e9d891c5-6af3-4f6f-8046-43a2f4d4bd38/restore 200 undefined undefined undefined undefined
2026-12-15T07:50:40.456Z OIDC beta Bento
2026-12-15T07:50:40.815Z zhouheng /api/v1/ops/workspaces/256d5685-bf87-40e2-9db6-716057778099/destroy 202 2cac828c-5c60-48a7-81b8-699cf019d727 undefined undefined undefined
2026-12-15T07:50:40.816Z beta /api/v1/workspaces/default/open 409 undefined undefined undefined undefined
2026-12-15T07:50:40.816Z race save 401
2026-12-15T07:50:40.824Z 2cac828c-5c60-48a7-81b8-699cf019d727 destruction_locked pending_confirmation [ 'write_release' ]
2026-12-15T07:50:40.832Z 2cac828c-5c60-48a7-81b8-699cf019d727 destruction_locked pending_confirmation [ 'write_release' ]
2026-12-15T07:50:40.842Z beta /api/v1/workspaces/default/open 409 undefined undefined undefined undefined
2026-12-15T07:50:41.113Z readback f33b1db2-f85b-11f1-a8f9-3e42a9c74955 9c6a0d0bc823cd36f5f5e3b5b582618c2f0977d887d8fbad3585b877efbc4b65
2026-12-15T07:50:41.404Z readback dbf2ff0c-f85b-11f1-a8f9-3e42a9c74955 9754d00a1da2096b0cd301a7a6ee06aef5f1ca1af9ddc20a7992052121ddc8e0
2026-12-15T07:50:42.917Z OIDC zhouheng Bento
2026-12-15T07:50:43.088Z UI 256d5685-bf87-40e2-9db6-716057778099 等待回收旧写入权
2026-12-15T07:50:43.536Z OIDC beta Bento
2026-12-15T07:50:43.548Z access after lock 404
["1f1ada49-da30-4c80-9e09-dad08117a088","Running","workspace-4d49b884d0b34e8f4c5a1d95afe1f79a"]
["d1763765-4cda-44b7-a400-288ff4e2f7da","Running","workspace-6c6213fcf97a713789b0fb242629efc0"]
["4dabaa3f-b0c4-4e13-8dec-c638bcc18c53","Running","workspace-de1172d4cdd0e613453ff5ccb493e71b"]
NAME                                         STATUS   VOLUME                                     CAPACITY   ACCESS MODES   STORAGECLASS   VOLUMEATTRIBUTESCLASS   AGE
workspace-4d49b884d0b34e8f4c5a1d95afe1f79a   Bound    pvc-3d8b62cb-d4bc-4a5c-8f94-e69ed8984136   1Gi        RWOP           a02-hostpath   <unset>                 2m40s
workspace-6c6213fcf97a713789b0fb242629efc0   Bound    pvc-c71ddc66-8bca-4e30-8aa8-28c82a2a3635   1Gi        RWOP           a02-hostpath   <unset>                 2m1s
workspace-de1172d4cdd0e613453ff5ccb493e71b   Bound    pvc-b05c88e6-a5f4-4397-a23f-47b2ff745734   1Gi        RWOP           a02-hostpath   <unset>                 2m21s
0 /tmp/audit.log
256d5685-bf87-40e2-9db6-716057778099|2cac828c-5c60-48a7-81b8-699cf019d727|2026-12-15 07:50:40.473995+00|t|
2026/12/15 07:51:07 fence-f9370342e4cc81bc61bd03b58588039c333159b8ba9f302a
2026/12/15 07:51:35 destroy-24aaa54847019f70d6fef147cbc921a1d89ceb10aa076605
2cac828c-5c60-48a7-81b8-699cf019d727|2026-12-15 07:51:39.847961+00
8dcf44c1-e215-47d6-913c-228a29ade705|2026-12-15 07:49:43.610611+00
256d5685-bf87-40e2-9db6-716057778099|2026-12-15 07:51:11.570111+00
["2026-12-15T07:51:23.418899Z","workspace-6c6213fcf97a713789b0fb242629efc0",null]
["2026-12-15T07:51:23.431788Z","workspace-6c6213fcf97a713789b0fb242629efc0",200]
```

#### 双机浏览器与写入节点

```text
2026-12-15T07:54:22.827Z OIDC control Bento
2026-12-15T07:54:24.307Z control /api/v1/workspaces/default/open 202 cde35d1b-51cd-4537-a1c6-6574902a2246 undefined undefined undefined
2026-12-15T07:54:25.005Z control 5d29983d-c53f-4ac3-85cc-51bc0e16895c initializing provisioning
2026-12-15T07:54:37.763Z control 5d29983d-c53f-4ac3-85cc-51bc0e16895c available ready
2026-12-15T07:54:40.100Z OIDC beta Bento
2026-12-15T07:54:40.785Z beta /api/v1/workspaces/default/open 202 a6583b27-e57e-4dfa-808e-e50647376a23 undefined undefined undefined
2026-12-15T07:54:41.997Z beta a5833222-d725-4444-b3f2-66a71ebd65d1 initializing provisioning
2026-12-15T07:54:57.921Z beta a5833222-d725-4444-b3f2-66a71ebd65d1 available ready
{"name":"control","wid":"5d29983d-c53f-4ac3-85cc-51bc0e16895c","volume":"a9609ce4-e9a7-4a03-81fb-c1b25b96c8a7/33a618ba-51b0-4772-8c2a-48fb0b40df97","instance":"f1e87497-efdf-4f87-aeaf-44c9a54535f8","claim":"workspace-dee9fb6550e82da7ad2adc191e196099","uid":"a9609ce4-e9a7-4a03-81fb-c1b25b96c8a7","pv":"pvc-a9609ce4-e9a7-4a03-81fb-c1b25b96c8a7","pvid":"33a618ba-51b0-4772-8c2a-48fb0b40df97","handle":"be3edeb1-f85c-11f1-a8f9-3e42a9c74955","owner":"4a67204fb59b92ff18a3594f6c19658e47152c8e79226928672f50b5","pod":"dsh-8726d0f4eecf46ce99324930452fa5f6","sha":"e9d96665ad429e6a868a106c844db59bfda1ec5204e05d2eadd0e9a9c5cc96ee","bytes":52}
2026-12-15T07:55:06.368Z readback be3edeb1-f85c-11f1-a8f9-3e42a9c74955 e9d96665ad429e6a868a106c844db59bfda1ec5204e05d2eadd0e9a9c5cc96ee
{"name":"beta","wid":"a5833222-d725-4444-b3f2-66a71ebd65d1","volume":"114a33d9-d103-40d7-b39d-4449205b25c4/1ce6b0ff-0395-4f7d-8bfb-ebd97582482c","instance":"4a4d1349-2b8d-4c6e-a391-25e9cfd713d9","claim":"workspace-3df262cf1ee6be69613635520ccfa06e","uid":"114a33d9-d103-40d7-b39d-4449205b25c4","pv":"pvc-114a33d9-d103-40d7-b39d-4449205b25c4","pvid":"1ce6b0ff-0395-4f7d-8bfb-ebd97582482c","handle":"c83574e0-f85c-11f1-a8f9-3e42a9c74955","owner":"bd72181bf991c6235446b899fa7c86c9541e4fb9c4688d0e88209a40","pod":"dsh-3046617dbfa442de4a30a5f239463e49","sha":"2d7e0ae97df155d09618af04020f0217f88d47b81ebaa3b0440817071de80eda","bytes":49}
2026-12-15T07:55:07.378Z readback c83574e0-f85c-11f1-a8f9-3e42a9c74955 2d7e0ae97df155d09618af04020f0217f88d47b81ebaa3b0440817071de80eda
2026-12-15T07:55:11.346Z OIDC linlan Bento
2026-12-15T07:55:12.710Z OIDC zhouheng Bento
2026-12-15T07:55:14.203Z OIDC control Bento
2026-12-15T07:55:15.388Z OIDC beta Bento
2026-12-15T07:55:16.220Z beta /api/v1/workspaces/a5833222-d725-4444-b3f2-66a71ebd65d1/destruction-requests 201 undefined d7fc02a3-b47f-4646-8b5c-556df6442b1a undefined undefined
2026-12-15T07:55:16.253Z beta /api/v1/ops/workspaces/a5833222-d725-4444-b3f2-66a71ebd65d1/destruction-confirmations 403 undefined undefined undefined undefined
2026-12-15T07:55:16.264Z beta /api/v1/ops/workspaces/a5833222-d725-4444-b3f2-66a71ebd65d1/destroy 403 undefined undefined undefined undefined
2026-12-15T07:55:19.008Z readback c83574e0-f85c-11f1-a8f9-3e42a9c74955 2d7e0ae97df155d09618af04020f0217f88d47b81ebaa3b0440817071de80eda
2026-12-15T07:55:19.297Z readback be3edeb1-f85c-11f1-a8f9-3e42a9c74955 e9d96665ad429e6a868a106c844db59bfda1ec5204e05d2eadd0e9a9c5cc96ee
2026-12-15T07:55:36.189Z OIDC linlan Bento
2026-12-15T07:55:37.355Z OIDC zhouheng Bento
2026-12-15T07:55:38.819Z OIDC control Bento
2026-12-15T07:55:39.987Z OIDC beta Bento
2026-12-15T07:55:49.295Z post403 save 201 0924f89ef812dedb074c18989a77c72a35896f1f1eff258841a419321d0ce253
2026-12-15T07:55:51.426Z writer 225 /workspace/active.txt
2026-12-15T07:55:51.529Z linlan /api/v1/ops/members/beta/exit 202 14271351-c9e4-4437-82b2-610832112a57 undefined undefined undefined
2026-12-15T07:55:51.553Z linlan /api/v1/ops/workspaces/a5833222-d725-4444-b3f2-66a71ebd65d1/destruction-confirmations 201 undefined undefined d35a62e0-b55d-4d08-82b2-9f9f8628970f undefined
2026-12-15T07:55:51.553Z expires 2026-12-15T08:10:51.485016Z
2026-12-15T07:55:51.968Z zhouheng /api/v1/ops/workspaces/a5833222-d725-4444-b3f2-66a71ebd65d1/destroy 409 undefined undefined undefined undefined
2026-12-15T07:55:52.392Z readback c83574e0-f85c-11f1-a8f9-3e42a9c74955 2d7e0ae97df155d09618af04020f0217f88d47b81ebaa3b0440817071de80eda
2026-12-15T07:55:52.680Z linlan /api/v1/ops/member-exits/14271351-c9e4-4437-82b2-610832112a57/restore 200 undefined undefined undefined undefined
2026-12-15T07:55:53.628Z OIDC beta Bento
2026-12-15T07:55:54.417Z OIDC zhouheng Bento
2026-12-15T07:55:54.632Z zhouheng /api/v1/ops/workspaces/a5833222-d725-4444-b3f2-66a71ebd65d1/destroy 202 c34aae59-857f-49b2-b425-adac34528dd0 undefined undefined undefined
2026-12-15T07:55:54.634Z beta /api/v1/workspaces/default/open 409 undefined undefined undefined undefined
2026-12-15T07:55:54.643Z zhouheng /api/v1/ops/workspaces/a5833222-d725-4444-b3f2-66a71ebd65d1/destroy 202 c34aae59-857f-49b2-b425-adac34528dd0 undefined undefined undefined
2026-12-15T07:55:54.643Z race save 401
2026-12-15T07:55:54.643Z same operation across replicas c34aae59-857f-49b2-b425-adac34528dd0
2026-12-15T07:55:54.667Z c34aae59-857f-49b2-b425-adac34528dd0 destruction_locked pending_confirmation [ 'write_release' ]
2026-12-15T07:55:54.669Z c34aae59-857f-49b2-b425-adac34528dd0 destruction_locked pending_confirmation [ 'write_release' ]
2026-12-15T07:55:54.669Z c34aae59-857f-49b2-b425-adac34528dd0 destruction_locked pending_confirmation [ 'write_release' ]
2026-12-15T07:55:54.685Z beta /api/v1/workspaces/default/open 409 undefined undefined undefined undefined
2026-12-15T07:55:54.972Z readback c83574e0-f85c-11f1-a8f9-3e42a9c74955 2d7e0ae97df155d09618af04020f0217f88d47b81ebaa3b0440817071de80eda
2026-12-15T07:55:55.273Z readback be3edeb1-f85c-11f1-a8f9-3e42a9c74955 e9d96665ad429e6a868a106c844db59bfda1ec5204e05d2eadd0e9a9c5cc96ee
2026-12-15T07:55:57.371Z OIDC zhouheng Bento
2026-12-15T07:55:57.524Z UI a5833222-d725-4444-b3f2-66a71ebd65d1 等待回收旧写入权
2026-12-15T07:55:59.043Z OIDC beta Bento
2026-12-15T07:55:59.268Z access after lock 404
Tue Dec 15 07:56:03 UTC 2026
["1f1ada49-da30-4c80-9e09-dad08117a088","Running","workspace-4d49b884d0b34e8f4c5a1d95afe1f79a"]
["4dabaa3f-b0c4-4e13-8dec-c638bcc18c53","Running","workspace-de1172d4cdd0e613453ff5ccb493e71b"]
["4a4d1349-2b8d-4c6e-a391-25e9cfd713d9","Running","workspace-3df262cf1ee6be69613635520ccfa06e"]
["f1e87497-efdf-4f87-aeaf-44c9a54535f8","Running","workspace-dee9fb6550e82da7ad2adc191e196099"]
NAME                                         STATUS   VOLUME                                     CAPACITY   ACCESS MODES   STORAGECLASS   VOLUMEATTRIBUTESCLASS   AGE
workspace-3df262cf1ee6be69613635520ccfa06e   Bound    pvc-114a33d9-d103-40d7-b39d-4449205b25c4   1Gi        RWOP           a02-hostpath   <unset>                 84s
workspace-4d49b884d0b34e8f4c5a1d95afe1f79a   Bound    pvc-3d8b62cb-d4bc-4a5c-8f94-e69ed8984136   1Gi        RWOP           a02-hostpath   <unset>                 8m
workspace-de1172d4cdd0e613453ff5ccb493e71b   Bound    pvc-b05c88e6-a5f4-4397-a23f-47b2ff745734   1Gi        RWOP           a02-hostpath   <unset>                 7m41s
workspace-dee9fb6550e82da7ad2adc191e196099   Bound    pvc-a9609ce4-e9a7-4a03-81fb-c1b25b96c8a7   1Gi        RWOP           a02-hostpath   <unset>                 101s
2175 /workspace/active.txt
2205 /workspace/active.txt
2 /tmp/audit.log
Tue Dec 15 07:56:23 UTC 2026
NAME                                   READY   STATUS    RESTARTS   AGE
dsh-006a28ac3abe03e48de74b5f93a054d3   1/1     Running   0          8m17s
dsh-20eb5e0e3dddcce2226d865e74c785f6   1/1     Running   0          6m36s
dsh-8726d0f4eecf46ce99324930452fa5f6   1/1     Running   0          119s
workspace-3df262cf1ee6be69613635520ccfa06e   Bound    pvc-114a33d9-d103-40d7-b39d-4449205b25c4   1Gi        RWOP           a02-hostpath   <unset>                 103s
2 /tmp/audit.log
2d7e0ae97df155d09618af04020f0217f88d47b81ebaa3b0440817071de80eda  /csi-data-dir/c83574e0-f85c-11f1-a8f9-3e42a9c74955/ben1003.txt
2026/12/15 07:56:32 fence-b59ac47ff91dd47ba53f502c3e9a68d6c58abf2692f1e028
["2026-12-15T07:56:47.782240Z","workspace-3df262cf1ee6be69613635520ccfa06e",null]
["2026-12-15T07:56:47.787114Z","workspace-3df262cf1ee6be69613635520ccfa06e",200]
2026/12/15 07:56:59 destroy-063c100950da57a35ff3997c3f7da904c193a26b8e494c07
Tue Dec 15 07:57:09 UTC 2026
be3edeb1-f85c-11f1-a8f9-3e42a9c74955
dbf2ff0c-f85b-11f1-a8f9-3e42a9c74955
e7af1499-f85b-11f1-a8f9-3e42a9c74955
state.json
e9d96665ad429e6a868a106c844db59bfda1ec5204e05d2eadd0e9a9c5cc96ee  /csi-data-dir/be3edeb1-f85c-11f1-a8f9-3e42a9c74955/ben1003.txt
NAME                                       CAPACITY   ACCESS MODES   RECLAIM POLICY   STATUS
pvc-3d8b62cb-d4bc-4a5c-8f94-e69ed8984136   1Gi        RWOP           Delete           Bound
pvc-a9609ce4-e9a7-4a03-81fb-c1b25b96c8a7   1Gi        RWOP           Delete           Bound
pvc-b05c88e6-a5f4-4397-a23f-47b2ff745734   1Gi        RWOP           Delete           Bound
NAME                       READY   UP-TO-DATE   AVAILABLE   AGE
agent-sandbox-controller   1/1     1            1           9m22s
bento-l3-ben1003-r3 12.66% 1.884GiB / 5GiB
```

#### 本机路由、数据库、构建与资源

```text
2026-12-15T07:54:24.234Z app1 POST /api/v1/workspaces/default/open 202
2026-12-15T07:54:40.719Z app1 POST /api/v1/workspaces/default/open 202
2026-12-15T07:55:16.188Z app1 POST /api/v1/ops/workspaces/a5833222-d725-4444-b3f2-66a71ebd65d1/destroy 403
2026-12-15T07:55:42.097Z app1 POST /api/v1/workspaces/a5833222-d725-4444-b3f2-66a71ebd65d1/access 200
2026-12-15T07:55:47.390Z app1 POST /api/bento/workspace-pdf 201
2026-12-15T07:55:51.904Z app1 POST /api/v1/ops/workspaces/a5833222-d725-4444-b3f2-66a71ebd65d1/destroy 409
2026-12-15T07:55:54.374Z app1 POST /api/bento/workspace-pdf 401
2026-12-15T07:55:54.568Z app1 POST /api/v1/ops/workspaces/a5833222-d725-4444-b3f2-66a71ebd65d1/destroy 202
2026-12-15T07:55:54.571Z app1 POST /api/v1/workspaces/default/open 409
2026-12-15T07:55:54.579Z app2 POST /api/v1/ops/workspaces/a5833222-d725-4444-b3f2-66a71ebd65d1/destroy 202
2026-12-15T07:55:54.591Z app1 GET /api/v1/operations/c34aae59-857f-49b2-b425-adac34528dd0 200
2026-12-15T07:55:54.603Z app2 GET /api/v1/operations/c34aae59-857f-49b2-b425-adac34528dd0 200
2026-12-15T07:55:54.622Z app1 POST /api/v1/workspaces/default/open 409
2026-12-15T07:55:59.144Z app1 POST /api/v1/workspaces/a5833222-d725-4444-b3f2-66a71ebd65d1/access 404
c34aae59-857f-49b2-b425-adac34528dd0|2026-12-15 07:55:54.376693+00|t|2026-12-15 07:56:05.941066+00
2026-12-15 07:56:24.47364+00|c34aae59-857f-49b2-b425-adac34528dd0||t|2026-12-15 07:56:28.93245+00|
2026-12-15 07:56:40.432465+00|c34aae59-857f-49b2-b425-adac34528dd0|2026-12-15 07:56:39.119396+00|t|2026-12-15 07:56:40.067663+00|
c34aae59-857f-49b2-b425-adac34528dd0|3d093dbf-f376-4d9a-9e50-4dec7b92afdf|2026-12-15 07:55:54.376693+00|2026-12-15 07:56:39.119396+00|2026-12-15 07:57:05.503961+00|t
	build	vcs=git
	build	vcs.revision=fc1ce23002d59cd7537b9e48352ad932ee421e86
	build	vcs.time=2026-12-15T07:39:53Z
	build	vcs.modified=false
499115e4d13b5446445c58c5dd4bbb4ab32b823f8c5c700c7cc1f41f210885b4  bento-server
/bento-l3-ben1003-dual-app1 sha256:92f3a2fdcd95f8d7a0accb1f1643766ff0b44e3379d86fc55f1e7d047fb29b71
/bento-l3-ben1003-dual-app2 sha256:92f3a2fdcd95f8d7a0accb1f1643766ff0b44e3379d86fc55f1e7d047fb29b71
/bento-l3-ben1003-dual-id sha256:ef020e5d1534b994c19262a85bcf1d507eb217c1d0258e9246109ab010031914
/bento-l3-ben1003-dual-db sha256:b1699ff5efde205032ba6deda56e180f3570fffc2b9897c86bc08164f99838d1
/bento-l3-ben1003-dual-web sha256:2dcba0c1231f6aeb65339ab6c76a46f4c1e5f697de5a48243abdcbf50edbc498
bento-l3-ben1003-dual-pod 0.00% 13.16MiB / 7.748GiB
bento-l3-ben1003-dual-app2 0.91% 15.32MiB / 7.748GiB
bento-l3-ben1003-dual-app1 1.02% 14.87MiB / 7.748GiB
bento-l3-ben1003-dual-web 0.00% 117.8MiB / 7.748GiB
bento-l3-ben1003-dual-id 0.47% 989.9MiB / 2GiB
bento-l3-ben1003-dual-db 84.29% 235.8MiB / 7.748GiB
```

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
