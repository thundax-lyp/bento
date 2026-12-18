# K8S-P06 文件与配额

## 2026-12-18 BF6 功能判定

卷满、边界、部分竞争与中断取得证据，生产容量和代理等价性待验。

[生产验收清单](../KUBERNETES-PRODUCTION-CHECKLIST.md) · [当前判定](../CURRENT-READINESS.md) · [共同版本、环境与原件清单](K8S-P01-DEPLOYMENT-VERIFICATION.md#bf6-版本与原件)

## 运行条件与步骤

首轮 files.log 中 1、10、32 MiB 各一个样本，上传与读回分别为 826/896、1698/1504、6641/3387 ms，摘要一致。32 MiB 加一字节上传有回执，原生读回 workspace-file/too-large。run2/files.mjs、race2.mjs 复核边界和同名同内容 10 MiB 并发上传。两轮各一条 200、一条 429，第二轮读回匹配。见 files.log、race.log、race2.log。

## 观测与限制

run3/space 最初预留不足，后按实际可用空间预留 32 MiB，再写至 ENOSPC。仅清理专属占位文件。通过 bound.mjs 和 change.mjs 检查边界和竞争。

5 GiB 实卷用尽时 HTTP 200 但无成功回执，业务码 session/attachment-invalid。对照成员读写正常，暂存目录前后 4 KiB，回收后可用空间恢复到 4,883,532 KiB。64 MiB 上传成功，多 1 字节 413，32 MiB 读回成功，多 1 字节原生拒绝。并发替换读到完整新文件，删除时 not-found，限速中断只观察到一次浏览器请求、无同名残留。full.log、control.log、after.log、bound.log、change.log、前轮 files.log 和 race2.log

原生直连和代理逐项等价性、全链路无重放及正式容量仍待验。负载分档见 [P02](K8S-P02-LOAD-VERIFICATION.md)。
