window.__ModuleLoader__.load({
    id: "bento-workspace-pdf",
    factory(require) {
        const { createElement, useRef, useState } = require("react");

        function ImportPdf() {
            const input = useRef(null);
            const [busy, setBusy] = useState(false);
            const [status, setStatus] = useState("");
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
                        title: "导入 PDF 到 /workspace，单文件上限 256 KiB",
                        disabled: busy,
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
                createElement(
                    "span",
                    { role: "status", "data-bento-pdf-status": "" },
                    status,
                ),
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
