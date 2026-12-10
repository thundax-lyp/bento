window.__ModuleLoader__.load({
    id: "bento-workspace-pdf",
    factory(require) {
        const { createElement, useEffect, useRef, useState } = require("react");
        const endpoint = "/api/bento/workspace-pdf";

        async function fingerprint(file) {
            const digest = await crypto.subtle.digest("SHA-256", await file.arrayBuffer());
            return Array.from(new Uint8Array(digest), byte => byte.toString(16).padStart(2, "0")).join("");
        }

        function FindPdf({ limits }) {
            const versionInput = useRef(null);
            const [path, setPath] = useState("");
            const [result, setResult] = useState("");
            const [busy, setBusy] = useState(false);
            async function find(event, file) {
                event.preventDefault();
                setBusy(true);
                setResult(file ? "正在核对 PDF 版本" : "正在查找 PDF");
                try {
                    const query = new URLSearchParams({ path: file?.name ?? path });
                    if (file) query.set("sha256", await fingerprint(file));
                    const response = await fetch(endpoint + "/file?" + query);
                    const result = await response.json();
                    if (!response.ok) {
                        setResult(response.status === 404 && file ? "未找到所选 PDF 的保存版本。" : result.error);
                    } else {
                        const version = result.sha256 ? ` · SHA-256 ${result.sha256}` : "";
                        setResult(`${file ? "版本已核对" : "已找到"} ${result.path}（${result.bytes} 字节）${version}`);
                    }
                } catch {
                    setResult("查找失败，请重试。");
                } finally {
                    setBusy(false);
                }
            }
            return createElement(
                "span",
                null,
                createElement("input", {
                    "aria-label": "PDF 文件名或保存路径",
                    placeholder: "PDF 文件名或保存路径",
                    value: path,
                    disabled: busy,
                    onKeyDown: event => {
                        if (event.key === "Enter") {
                            event.stopPropagation();
                            if (path && !busy) find(event);
                        }
                    },
                    onChange: event => {
                        setPath(event.target.value);
                        setResult("");
                    },
                }),
                createElement("button", { type: "button", onClick: find, disabled: busy || !path }, "查找 PDF"),
                createElement("button", {
                    type: "button",
                    disabled: busy || !limits,
                    onClick: () => versionInput.current.click(),
                }, "核对 PDF 版本"),
                createElement("input", {
                    ref: versionInput,
                    type: "file",
                    hidden: true,
                    accept: ".pdf",
                    "aria-label": "选择要核对版本的原始 PDF",
                    onChange: event => {
                        const file = event.target.files[0];
                        event.target.value = "";
                        if (!file) return;
                        if (file.size > limits.maxBytes) {
                            setResult("该 PDF 超出单文件导入上限。");
                            return;
                        }
                        find(event, file);
                    },
                }),
                createElement("span", { role: "status", "data-bento-pdf-find": "" }, result),
            );
        }

        function ImportPdf() {
            const input = useRef(null);
            const [busy, setBusy] = useState(false);
            const [status, setStatus] = useState("");
            const [limits, setLimits] = useState(null);
            useEffect(() => {
                const abort = new AbortController();
                fetch(endpoint + "/limits", {
                    signal: abort.signal,
                })
                    .then((response) => {
                        if (!response.ok) throw new Error();
                        return response.json();
                    })
                    .then(setLimits)
                    .catch(() => {
                        if (!abort.signal.aborted)
                            setStatus("无法读取导入限制，请刷新后重试。");
                    });
                return () => abort.abort();
            }, []);
            async function upload(event) {
                const file = event.target.files[0];
                event.target.value = "";
                if (!file) return;
                if (file.size > limits.maxBytes) {
                    setStatus("该 PDF 超出单文件导入上限。");
                    return;
                }
                setBusy(true);
                setStatus("正在导入 PDF");
                try {
                    const query = new URLSearchParams({ name: file.name, sha256: await fingerprint(file) });
                    const response = await fetch(
                        endpoint + "?" + query,
                        {
                            method: "POST",
                            headers: { "Content-Type": "application/pdf" },
                            body: file,
                        },
                    );
                    const result = await response.json();
                    setStatus(
                        response.ok
                            ? `${response.status === 200 ? "相同版本已保存到" : "已保存到"} ${result.path}`
                            : result.error,
                    );
                } catch {
                    setStatus("未收到导入回执。可选择原始 PDF 核对版本，或重试。");
                } finally {
                    setBusy(false);
                }
            }
            return createElement(
                "span",
                null,
                createElement(
                    "button",
                    {
                        type: "button",
                        disabled: busy || !limits,
                        onClick: () => input.current.click(),
                    },
                    "导入 PDF",
                ),
                createElement("input", {
                    ref: input,
                    type: "file",
                    hidden: true,
                    accept: ".pdf",
                    onChange: upload,
                    "aria-label": "选择要导入 Workspace 的 PDF",
                }),
                limits &&
                    createElement(
                        "span",
                        null,
                        ` 单文件 ${limits.maxBytes / 1024} KiB · Workspace ${limits.workspaceQuotaBytes / 1024 ** 2} MiB · 同时 ${limits.maxInFlight} 个`,
                    ),
                createElement(
                    "span",
                    { role: "status", "data-bento-pdf-status": "" },
                    status,
                ),
                createElement(FindPdf, { limits }),
            );
        }

        return {
            inject: ["slots"],
            apply(ctx) {
                ctx.slots.inject("conversation.input.left", () =>
                    ctx.slots.register(
                        {
                            name: "conversation.input.left",
                            id: "bento-workspace-pdf-import",
                            order: 10,
                        },
                        ImportPdf,
                    ),
                );
            },
        };
    },
});
