window.__ModuleLoader__.load({
    id: "bento-workspace-pdf",
    factory(require) {
        const { createElement, useEffect, useRef, useState } = require("react");
        const endpoint = "/api/bento/workspace-pdf";

        async function fingerprint(file) {
            const digest = await crypto.subtle.digest("SHA-256", await file.arrayBuffer());
            return Array.from(new Uint8Array(digest), byte => byte.toString(16).padStart(2, "0")).join("");
        }

        function PdfMutation({ initialPath, disabled }) {
            const dialog = useRef(null);
            const [path, setPath] = useState("");
            const [source, setSource] = useState(null);
            const [target, setTarget] = useState("");
            const [pending, setPending] = useState(null);
            const [busy, setBusy] = useState(false);
            const [status, setStatus] = useState("");
            async function fetchState(query, options) {
                const response = await fetch(endpoint + "/mutation?" + new URLSearchParams(query), options);
                return { ok: response.ok, status: response.status, value: await response.json() };
            }
            async function observe() {
                setBusy(true);
                setSource(null);
                try {
                    const { ok, value } = await fetchState({ path });
                    if (ok && value.source?.version) {
                        setSource({ ...value.source, selectedPath: path });
                        setTarget("");
                        setStatus(`已核对 ${value.source.path}（${value.source.bytes} 字节）`);
                    } else {
                        setStatus(ok ? "未找到可操作的 PDF。" : value.error);
                    }
                } catch {
                    setStatus("无法核对源文件，请重试。");
                } finally {
                    setBusy(false);
                }
            }
            async function change(to) {
                if (!to && !window.confirm(`删除 ${source.path}？`)) return;
                const query = { path: source.path, version: source.version, ...(to ? { to } : {}) };
                setBusy(true);
                setSource(null);
                setStatus("正在提交文件操作。");
                try {
                    const { ok, status, value } = await fetchState(query, { method: "POST" });
                    if (ok && value.outcome === (to ? "renamed" : "deleted")) {
                        setStatus(to ? `已改名为 ${value.to}` : `已删除 ${value.path}`);
                        return;
                    }
                    if (!ok && value.error && (status === 400 || status === 409 || value.code === "mutation_failed")) {
                        setStatus(value.error);
                        return;
                    }
                } catch {
                    // The operation may have committed before the response was lost.
                } finally {
                    setBusy(false);
                }
                setPending({ source, to });
                setStatus("文件操作结果待确认。请回读当前文件状态。");
            }
            async function readBack() {
                const { source, to } = pending;
                setBusy(true);
                try {
                    const { ok, status, value } = await fetchState({ path: source.path, ...(to ? { to } : {}) });
                    if (!ok) {
                        if (status === 400) {
                            setPending(null);
                            setStatus(value.error);
                        } else {
                            setStatus(`文件操作结果待确认。${value.error}`);
                        }
                        return;
                    }
                    if (to && value.source === null && value.destination?.identity === source.identity) {
                        setStatus(`回读确认：原文件现位于 ${value.destination.path}。`);
                    } else if (!to && value.source === null) {
                        setStatus(`回读确认：${source.path} 当前不存在。`);
                    } else if (value.source?.version === source.version && (!to || value.destination === null)) {
                        setStatus(`回读确认：原版本仍在 ${source.path}。`);
                    } else {
                        setStatus("回读发现路径上已有其他状态，操作结果待确认。请重新查找并核对当前文件。");
                    }
                    setPending(null);
                } catch {
                    setStatus("文件操作结果待确认，暂时无法回读。");
                } finally {
                    setBusy(false);
                }
            }
            const controls = createElement("div", null,
                createElement("input", {
                    "aria-label": "要操作的 PDF 文件名或路径",
                    placeholder: "PDF 文件名或保存路径",
                    value: path,
                    disabled: busy || !!pending,
                    onChange: event => setPath(event.target.value),
                }),
                createElement("button", {
                    type: "button", disabled: busy || !path || !!pending, onClick: observe,
                }, "核对文件"),
                source?.selectedPath === path && createElement("div", null,
                    createElement("input", {
                        "aria-label": "新 PDF 文件名",
                        placeholder: "新 PDF 文件名",
                        value: target,
                        onChange: event => setTarget(event.target.value),
                        onKeyDown: event => { if (event.key === "Enter") event.stopPropagation(); },
                    }),
                    createElement("button", {
                        type: "button", disabled: busy || disabled || !target, onClick: () => change(target),
                    }, "改名 PDF"),
                    createElement("button", {
                        type: "button", disabled: busy || disabled, onClick: () => change(),
                    }, "删除 PDF"),
                ),
                pending && createElement("button", {
                    type: "button", disabled: busy, onClick: readBack,
                }, "回读文件状态"),
                createElement("span", { role: "status", "data-bento-pdf-mutation": "" }, status),
            );
            return createElement("span", null,
                createElement("button", {
                    type: "button", disabled, onClick: () => {
                        if (!path) setPath(initialPath);
                        dialog.current.showModal();
                    },
                }, "管理 PDF"),
                createElement("dialog", {
                    ref: dialog,
                    "aria-label": "管理 Workspace PDF",
                    onKeyDown: event => event.stopPropagation(),
                },
                controls,
                createElement("button", {
                    type: "button", onClick: () => dialog.current.close(),
                }, "关闭")),
            );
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
                createElement(PdfMutation, { initialPath: path, disabled: busy || !limits }),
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
                    const send = () => fetch(endpoint + "?" + query, {
                        method: "POST",
                        headers: { "Content-Type": "application/pdf" },
                        body: file,
                    });
                    let response = await send();
                    let result = await response.json();
                    if (response.status === 409 && result.code === "file_exists" && result.confirmation &&
                        window.confirm(`同名文件 ${file.name} 已存在。确认覆盖原文件？取消将保留原文件，可改名后重试。`)) {
                        query.set("confirm", result.confirmation);
                        response = await send();
                        result = await response.json();
                    }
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
