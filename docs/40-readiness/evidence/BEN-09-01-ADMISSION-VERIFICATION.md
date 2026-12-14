# BEN-09-01 准入和首次使用

准入与首次使用分开计数。获批登录时尚未分配，首次打开后每人一组资源，重新登录后标识不变。相关 PR [#167](https://github.com/thundax-lyp/bento/pull/167)。

## 2026-12-14 双集群准入和首次使用

BEN-09-01 在单独核准的受控主机 C 线临时环境通过。判据是仅为获批且实际使用的成员分配唯一环境。两人都经过门户重试，未证明首次点击即可进入。A01 只计本行，A03 只计准入前置，P03 只计成员归属与退出后拒绝。未验生产发行方、取回、销毁或备份恢复。

### 部署与复核

Server 基线 `9a2275c6f4c3245de88787142692195c13ddcc3f`，同步至 `d6e5e4c` 仅变更文档。独占双 K3s v1.34.1+k3s1、Agent Sandbox v1.0.10、HostPath CSI v1.17.1、PostgreSQL 17.11、Keycloak 26.8.2 独立 realm、HTTPS 与 Chromium 160.0.8195.19。仅 operator 预置，关闭密码授权，浏览器走 OIDC 授权码回调。

临时构建复制时权限为 0700，非 root 启动失败。恢复 0755 后重新打包部署。两副本镜像 ID 前缀 `f7e6db83ad0b`，进程 SHA-256 均为 `50dddd79dca04038b935995b258646c61a7ab8f925aaf745b78db518a3f792d2`。原生 DSH 0.2.2-rc.5 使用 #159 的 `29d5036` 文件，两 Pod 镜像 ID 前缀 `939f43c333b0`，进程摘要前缀 `bc17c508ffee`，client 和 host 模块摘要前缀分别为 `78e70b894a01`、`26933292fd5b`，与仓库一致。

### 结果与复跑

1. 在空库、空沙盒命名空间和新测试组织创建 operator、alice、bob、denied。通过浏览器登录运营账号。denied 和审批前的 alice 回调均为 403，库内只有运营会话。按发行方与主体向 `POST /api/v1/ops/members` 分别提交两次。四次均为 200，同一主体返回原成员 ID，两人 ID 不同。核对准入表的操作者、原因和主体。审批后及两人登录后，默认 Workspace 表与四类集群资源均为空。
2. 先后点击两人的打开按钮。第一人进入时仅一组，第二人进入后共两组。按下表核对数据库与集群 UID 前缀，Pod 的 owner 指向 Sandbox，挂载声明和 PV 的 claimRef 对应同一 PVC。两人重新登录打开后完整绑定与资源标识均未变。四次 remote.mux 均为 101 且双向有帧。另用独立浏览器上下文分别 POST 登出，默认 Workspace 查询从 200 变成 401，重登找回原 ID。
3. 再验 denied 回调 403。退出脚本首次漏传幂等键得到 400。补齐 `Idempotency-Key` 后由运营调用两人的退出接口，均返回 202。各自重投准入 409，新登录 403，退出前已登录的页面查询默认 Workspace 均为 401。

| 成员  | Workspace | Sandbox  | Pod      | PVC      | PV       |
| ----- | --------- | -------- | -------- | -------- | -------- |
| alice | ceb5eb9d  | 162b772d | 18e50f4c | fb269984 | 7cf6f4ca |
| bob   | 0fedf331  | 8528bc1a | 7c321569 | b81e8e2e | 22d132a4 |

两 Pod 均记录过就绪探针失败。alice 首轮等帧 170 次超时，未采集页面提示。Pod 就绪时绑定仍为空，新浏览器登录后打开成功。bob 页面从确认挂载和就绪转为「DSH 启动失败」，与 [Provider 对就绪告警的分类](../../../apps/bento-server/internal/environment/preparation.go)一致。Pod 自行就绪后刷新门户再打开成功。初次分配快照与重试结果逐项比对，均沿用原 Workspace、Sandbox、Pod、PVC 和 PV，未手工改库或重建。不能把首轮超时归因为页面显示「继续查询」。

原件在受控主机的 `$RUN_ROOT/ben0901/evidence/`。在该目录运行 `sha256sum -c ../evidence.sha` 和 `node check.mjs`。清单 SHA-256 为 `d43160c0407c8123b7b8132d471b93b2920ec65848ea5b58e4add25c38c66fb2`。按顺序核对 run1.jsonl、initial.txt、events、run2.jsonl、logout.jsonl、exit.jsonl 和 final。现场重跑须另建空环境，调整归档脚本的目录、容器前缀与入口证书，依次参照 run.mjs、continue.mjs、logout.mjs、exit.mjs 分段执行。首轮超时和漏键属于实测记录，复跑按实际就绪状态重试，退出直接携带幂等键。

## 早期验证与复跑记录

### 复跑入口

将 `BENTO_AUTH_TEST_DATABASE_URL` 指向隔离 PostgreSQL 测试库，从仓库根目录运行。

```sh
go -C apps/bento-server test ./internal/server -run '^TestAdmissionHTTP$' -count=1 -v
```

### 历史验收记录

2026-12-10，BEN-09-01 在隔离 PostgreSQL 17.4 上通过实际 Server HTTPS 路由和签名测试 OIDC 验证。未准入账号登录返回 `403`。运营通过 `POST /api/v1/ops/members` 持久化身份、准入原因及操作者，重投复用原成员 ID。普通成员、无会话、跨站和未知发行方请求均被拒绝。新 Server 实例识别已准入成员，登录后门户和默认 Workspace 可用，首次打开才调用 Provider。退出后原会话失效，重投准入返回 `409`，重新登录仍返回 `403`。本轮使用环境 Provider 替身，目标发行方、真实浏览器与 Kubernetes/PVC 绑定仍待验。[HTTPS 回归测试](../../../apps/bento-server/internal/server/admission_test.go)
