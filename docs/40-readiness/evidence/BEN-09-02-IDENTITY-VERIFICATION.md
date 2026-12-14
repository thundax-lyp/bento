# BEN-09-02 同邮箱不同身份验证

双集群验证通过，覆盖同一发行方下邮箱相同、主体不同的两个身份。首次出现的 502 保留原始现象，未确定原因。相关 PR [#169](https://github.com/thundax-lyp/bento/pull/169)。

## 2026-12-14 独占双集群 P03 单项

BEN-09-02 通过。[需求](../../10-requirements/BENTO-REQUIREMENTS.md)写明新的 issuer 或 subject，验收要求模拟两个相同邮箱的身份。[接口](../../20-interfaces/BENTO-SERVER-INTERFACE.md)和[设计](../../30-designs/BENTO-SERVER-DESIGN.md)只允许当前受信发行方。本次固定 issuer，改变 subject。未切换发行方，异发行方结论限于上方历史隔离测试。本行不涵盖生产组织迁移、备份恢复或完整 P03。

基线 `51c088af3eeb61accd97b7bacb2775f043917427`，与 Server 构建版本 `9a2275c` 的 apps 无差异。受控主机的 l4 临时双 K3s v1.34.1、Agent Sandbox v1.0.10、HostPath CSI v1.17.1、PostgreSQL 17.11、Keycloak 26.8.2、HTTPS 18084、Chromium 160.0.8195.19。双 Server 镜像与进程 SHA-256 前缀分别为 `f7e6db83ad0b`、`50dddd79dca0`。两个原生 DSH 0.2.2-rc.5 Pod 均用 #159 的 `29d5036` 镜像，镜像、进程、client、host 摘要前缀依次为 `939f43c3`、`bc17c508ffee`、`78e70b894a01`、`26933292fd5b`。后两项与仓库文件一致。

### 复跑与实测

1. 新建空库、空沙盒集群和独立 realm。允许重复邮箱，关闭邮箱登录和以邮箱作用户名。生成 alice、bob 两个 UUID 主体，共用已验证合成邮箱 `same02@l4base.test`。准备时发现旧模板会预置两人，已重建临时测试数据。正式开始前仅 operator 预置，登录会话、Workspace、沙盒与卷均为空。
2. 每次登录使用独立 Chromium 上下文，经门户 `/login` 和 Keycloak 登录页完成授权码回调。operator 从门户对 `POST /api/v1/ops/members` 提交发行方、alice 主体和原因，返回 200。alice 登录 303，打开默认 Workspace，用[原生文件读写方法](../../../scripts/acceptance/ben-a03-destruction.mjs)通过本人应用页面导入 PDF，201，读回字节摘要一致。
3. bob 登录回调 403。比较前后准入、登录会话成员列表、默认绑定和集群记录，均未改变。含准备重试在内有四条登录会话，仅 operator 与 alice。alice 原页面查询默认 Workspace 仍为 200，ID 不变。operator 单独审批 bob 返回 200，两个准入记录的操作者均为 operator。bob 新登录 303，默认查询 200 且无 Workspace ID，只有原来一组资源。点击打开后出现独立第二组。
4. 在拒绝前后、审批登录后及最终复跑后只读比对 `default_workspace` 与 Sandbox、Pod owner、挂载 PVC、PV claimRef。原完整绑定及四个资源记录不变。按会话和 Workspace 关联有效 `gateway_grant`、`bento_login_sessions` 和默认绑定，最终四条授权的三方成员均一致。原 alice 会话到期时间 16:48:34.912064 UTC 对应的授权持续归属 alice。未提取或交换登录凭据。
5. bob 导入 201，首次 readBytes 为 502，原因未定位。两人分别重新登录，打开各自原 Workspace，原生会话创建和读取均为 200，两份原文件长度和 SHA-256 均与写入一致。两人首次准备都曾提示 DSH 启动失败，Pod 自行就绪后通过门户重试成功。浏览器本地代理覆盖门户端口和应用默认 HTTPS 端口，均转至本线独占入口。未验证首次打开或读取的可靠性。

下表使用 ID 和摘要前缀。

| 用户  | 成员（省略 member-） | Workspace | Sandbox  | Pod      | PVC      | PV       | PDF 字节 | SHA-256      |
| ----- | -------------------- | --------- | -------- | -------- | -------- | -------- | -------- | ------------ |
| alice | e0f0da07             | d36b43b1  | 157b9698 | 82dc80bd | 05493ff1 | 1b7964b8 | 64679    | 564e41480a7a |
| bob   | 6fcaf0a3             | 447c4b44  | 3733d131 | dd3ca932 | e06926ae | 500b2026 | 45775    | 8a1b46b80425 |

### 现场校验

在 C 线本次留存的 `ben0902/evidence` 目录执行 `sha256sum -c SHA256SUMS`，四项均通过。清单 SHA-256 为 `64828bdb2818002dbadba9ca983b998ae1c3d3619d718d1cb24d1571a362f675`。`cluster-uids.txt` 记录两个集群的独立标识，`admission.log` 的 old、denied、approved 和 `confirm.log` 的 final 对应上述四个快照，`post` 是复跑中的只读记录。首次 502 对应入口日志 08:51:12 UTC 的 `POST /api/workspaceFiles/readBytes`。复跑只重新登录、进入并读回原文件，未重新上传、换卷或修复服务，无法判定恢复原因。

## 早期验证与复跑记录

场景定义见 [Bento 需求](../../10-requirements/BENTO-REQUIREMENTS.md#ben-09-成员准入与退出)。变更基线为 `50b0fad`（#46）。隔离 PostgreSQL 17 上验证实际 HTTPS、OIDC 回调、运营准入、Workspace 打开和 Gateway 授权。两个测试发行方签发使用相同已验证邮箱的 ID Token。

### 版本与验证条件

保存记录的 [PR #47](https://github.com/thundax-lyp/bento/pull/47) 最终候选为 [`b5870992e7e3`](https://github.com/thundax-lyp/bento/commit/b5870992e7e31c6ecde570c3530993c322c8b136)。现存记录未把所述运行明确绑定到该候选，实际运行 SHA 待核实。

### 实验步骤

使用专用测试库和可以创建 schema 的数据库账号。测试为每次执行创建隔离 schema，并在测试结束时清理。以下命令从仓库根目录执行。

```sh
cd apps/bento-server
BENTO_AUTH_TEST_DATABASE_URL='<isolated PostgreSQL DSN>' \
  go test -count=2 -v . -run '^TestSameEmailIdentityIsolation$'
```

| 验证步骤                                                     | 核对结果                                                                                                                                                    |
| ------------------------------------------------------------ | ----------------------------------------------------------------------------------------------------------------------------------------------------------- |
| 运营分别准入同发行方的两个主体，登录后各自打开默认 Workspace | 各自取得不同的成员 ID、会话、Workspace、实例和卷标识。以会话 Cookie 的摘要查数据库，以成员 ID 核对持久准入与 Workspace 绑定。                               |
| 使用相同邮箱的新主体尝试登录、查询、打开和申请访问           | 登录返回 403，后三项返回 401。原浏览器仍能获得原 Workspace 的访问票据。会话、Workspace 和 Provider 分配数没有增加。                                         |
| 已准入成员请求对方的访问票据或尝试运营准入                   | 对方 Workspace 返回 404，运营准入返回 403。所有者仍能取得指向自身 Workspace 的票据。                                                                        |
| 用原配置接收另一发行方声明，或尝试运营准入另一发行方         | 登录返回 401，运营准入返回 400。                                                                                                                            |
| 切换发行方并使用相同主体登录                                 | 旧成员 ID 的冲突目录无法启动。新发行方同主体先被拒绝，单独准入后创建独立会话和 Workspace。旧会话、旧绑定和访问权仍归原成员。                                |
| 从预置目录移除成员并启动新 Server                            | 仅有预置目录准入的身份无法新登录。运营持久准入的成员可正常登录。对移出目录的同一身份显式准入后，成员沿用原 ID 和 Workspace，可签发原 Workspace 的访问票据。 |

测试中的 Provider 隔离了沙盒实例和存储，返回每个 Workspace 独立的实例与卷标识。真实 Provider、目标环境和生产 P03 的备份恢复范围应按 [Kubernetes 生产上线验收](../KUBERNETES-PRODUCTION-CHECKLIST.md) 取证。

现有安装应按 [Server 设计](../../30-designs/BENTO-SERVER-DESIGN.md#成员身份绑定) 的顺序升级并切换发行方。

### 历史验收记录

BEN-09-02 已在本机隔离 PostgreSQL 17 上复验。Bento Server 的真实 HTTPS 路由使用两个测试 OIDC 发行方完成运营准入、签名令牌登录、默认 Workspace 打开和访问票据签发。对照会话、成员映射和 Workspace 绑定记录，核实同发行方不同主体独立分配，未准入身份不产生会话或分配，切换发行方后相同主体仍需独立准入。预置成员 ID 冲突导致启动失败。测试使用可记录分配请求的 Provider 替身。目标环境 P03 的真实卷和恢复演练仍待取证。
