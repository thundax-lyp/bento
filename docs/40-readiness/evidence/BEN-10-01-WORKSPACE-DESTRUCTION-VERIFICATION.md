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
