window.__ModuleLoader__.load({
    id: "bento-workspace-pdf",
    factory(require) {
        const { createElement, useEffect, useRef, useState } = require("react");

        function FindPdf() {
            const [path, setPath] = useState("");
            const [result, setResult] = useState("");
            const [busy, setBusy] = useState(false);
            async function find(event) {
                event.preventDefault();
                setBusy(true);
                setResult("正在查找 PDF");
                try {
                    const query = new URLSearchParams({ path });
                    const response = await fetch("/api/bento/workspace-pdf/file?" + query);
                    const file = await response.json();
                    setResult(response.ok ? `已找到 ${file.path}（${file.bytes} 字节）` : file.error);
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
                fetch("/api/bento/workspace-pdf/limits", {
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
                setBusy(true);
                setStatus("正在导入 PDF");
                try {
                    const query = new URLSearchParams({ name: file.name });
                    const response = await fetch(
                        "/api/bento/workspace-pdf?" + query,
                        {
                            method: "POST",
                            headers: { "Content-Type": "application/pdf" },
                            body: file,
                        },
                    );
                    const result = await response.json();
                    setStatus(
                        response.ok ? `已保存到 ${result.path}` : result.error,
                    );
                } catch {
                    setStatus("导入失败，请重试。");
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
                createElement(FindPdf),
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
