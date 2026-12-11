# BEN-09-03 正常退出与授权取回联合验收

## 复跑条件

从 [BEN-A03 退出联验](BEN-A03-EXIT-VERIFICATION.md#实验步骤与复跑入口) 准备独占 K3s、PostgreSQL、签名测试 OIDC、HTTPS 和原生 DSH。使用独立账号和新数据库。将保留测试卷的 StorageClass 配置为 `ReadWriteOncePod`、`Immediate` 和 `Retain`。保留验证结束后按本轮基础设施归属清理。

1. 启用[取回 Runner 权限、准入和网络策略](../../../deploy/kubernetes/retrieval/kustomization.yaml)。用 `bento-retrieval` ServiceAccount 签发独立 Runner kubeconfig。设置 `BENTO_RETRIEVAL_KUBECONFIG`、`BENTO_RETRIEVAL_KUBE_CONTEXT` 和 `BENTO_RETRIEVAL_IMAGE`。阅读器镜像须提供 `sh`、`sleep`、`awk`、支持 `-e --` 的 `realpath` 和 `cat`。Go 浏览器入口核对实际 Runner 身份。
2. 给退出观察配置引用的数据库身份授予四张表的只读查询权限，分别是 `workspace_member_exit`、`workspace_close_operation`、`workspace_retrieval_operation` 与 `workspace_retrieval_claim`。观察命令也将 PostgreSQL 会话设为只读。
3. 复制[退出配置示例](../../../scripts/acceptance/ben-a03-exit.example.json)，把下列字段加入 `operationsExit`。外部配置路径应为绝对路径。Go 入口的运营身份是 `ben-a03-operator`。

    ```json
    {
        "retrieval": {
            "actorId": "ben-a03-operator",
            "auditCommand": [
                "node",
                "scripts/acceptance/ben-a03-kubernetes.mjs",
                "/absolute/path/to/exit-kubernetes.json",
                "retrieval-audit"
            ]
        }
    }
    ```

4. 从指定 checkout 的仓库根目录运行 `go -C apps/bento-server test -run '^TestWorkspaceExitKubernetesBrowser$' -count=1 -v ./internal/server`。证据路径使用新文件。失败后读取该轮证据的 `failure.stage` 和独占数据库记录，再用新数据库和专用测试成员重跑。
5. 核对原连接撤销和可信 CRI/CSI 回执、浏览器保留期限和组织工单渠道、原卷读回摘要、普通成员 `403` 与数据库零记录、运营 `202` 及审计关联。领取前回读真实 Runner 状态和清理结果。比对领取文件和原卷的字节数及 SHA-256，核对领取审计的操作者和传输结果。

## 2026-12-11 实测

12:13:59–12:17:38（UTC+8），以提交 `08b593f4720712dad1e901a622d7f4a3cd2f99d2` 完成 11 项断言。使用 B 线独占 K3s v1.34.1+k3s1、Agent Sandbox v1.0.10、HostPath CSI v1.17.1、PostgreSQL 17.11、原生 DSH 0.2.2-rc.5 与 Chrome Headless Shell 155.0.8059.39。Bento 测试进程直连隔离沙盒 Pod。浏览器运行在 macOS，通过仅供本轮使用的转发接入真实 HTTPS 和签名测试 OIDC，数据库观察复用隔离 PostgreSQL 容器中的 `psql` 并使用独立只读角色。

前一轮遇到节点磁盘压力与 CSI 注册失效。调整独占节点的磁盘驱逐门槛并恢复 CSI 注册后，从新数据库复跑。最终轮的对照账号首次准备超时，手动在门户点击一次「重试准备」后进入原生 DSH。两个成员在提交退出前均已建立实际连接并完成 PDF 读回。

| 检查           | 实测结果                                                                                                                                                                                                                                   |
| -------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| 正常退出与连接 | 运营提交退出返回 `202`，先回读 `pending_confirmation`。活动 WebSocket 在 57 ms 内关闭。旧会话、旧票据、旧环境与重新登录分别返回 `401`、`404`、`401`、`403`。                                                                               |
| 原写入权与保留 | 可信 `k3s-cri/hostpath-csi` 回执关联原关闭操作、实例和卷。门户显示旧写入权回收已确认、保留截止为 13:16:19（UTC+8）、受控取回渠道为组织工单。独立 Pod 只读挂载原卷，原 PDF 为 329 字节，摘要一致。                                          |
| 成员与运营权限 | 活跃普通成员用同一授权内容提交返回 `403`，只读数据库查询得到零条取回记录。授权运营提交返回 `202`，按 `Location` 回读原操作。数据库仅有一条授权记录，关联原 Workspace、原退出、关闭操作、原卷、运营操作者、测试工单及单文件路径。           |
| 实际提取与领取 | 受限 Runner 从原卷只读提取，操作显示 `extracted`，清理状态为 `confirmed`，Kubernetes 回读无取回 Job 或 Pod。运营在浏览器领取 329 字节，SHA-256 与原始文件和原卷读回一致。领取审计回读为 `server_write_completed`，外部交接显示「未确认」。 |
| 对照成员       | 退出和取回之后，原 Workspace、实例和 PVC/PV UID 保持一致，WebSocket 仍为 `101`，原 PDF 读回摘要一致。                                                                                                                                      |

- Workspace · `70c74243-68b9-47ba-ac20-328b3eb5c74e`
- 原 PVC/PV UID · `cd74cbfd-1f5f-46d4-a49d-c5d2f94f2fb1` / `945b5cb4-7f7e-4b93-949c-1964f6230ae9`
- 退出 / 关闭操作 · `92b93a03-0e10-49f1-82e7-aa0a83b50d42` / `9e856f4a-204a-4ff3-b549-12db42919272`
- 运营 / 测试工单 · `ben-a03-operator` / `BEN-09-03-ea573abd-4691-4897-b18a-dce2ee331208`
- 取回操作 / Job / 领取审计 · `53c00f06-0a6f-40bf-8c86-70cb394ae7c1` / `8e85aa78-215e-408c-8c74-71dc7dd9d030` / `9abbdde0-69cf-4502-8d11-7615a4220a01`
- PDF SHA-256 · `0d509281e91d6d7cbfbcb4d16f5a205578e65765a11c59187b07b585d555b00d`

BEN-09-03 开发状态为「已实现」。核准目标拓扑与组织对外交付仍受阻。

## 历史验收记录

2026-12-10，BEN-09-03 在上述隔离栈中通过浏览器退出。真实 Gateway 上的活动流断开，测试上游收到请求取消；原 Workspace 入口和原门户会话返回 `401`，该成员重新通过测试 OIDC 登录返回 `403`。页面显示已撤权与断连请求时间、待确认的写入权回收，随后显示退出完成、原 Workspace 保留、保留截止时间和组织工单渠道。替身 Provider 提供绑定和写入权释放结论，实际 close worker 使用原绑定推进持久状态。真实旧写入端和原卷文件由后续 [BEN-A03 联验](BEN-A03-EXIT-VERIFICATION.md)覆盖。[浏览器验收场景](../../../scripts/acceptance/operations-exit.mjs)

2026-12-11，BEN-09-03 在 B 线独占 HTTPS、PostgreSQL、K3s 和原生 DSH 中，同次通过正常退出、撤销旧会话与连接、可信 CRI/CSI 写入权回收、原卷摘要复核及运营授权受理。普通成员被拒且无取回记录，运营工单与原退出和取回操作同库关联。真实只读 Runner 完成提取和清理，隔离浏览器领取摘要一致。核准目标拓扑与组织对外交付仍受阻。
