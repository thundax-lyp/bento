import { createInterface } from "node:readline";
import { pathToFileURL } from "node:url";

const reasons = new Set([
    "unknown_host",
    "identity",
    "origin",
    "binding_unavailable",
    "binding_missing",
    "backend_invalid",
    "store_unavailable",
    "ticket_issued",
    "request_target",
    "reserved_route",
    "session_missing",
    "session_invalid",
    "grant_inactive",
    "quota",
    "entry_request",
    "ticket_invalid",
    "binding_verified",
]);

// Date truncates Go's fractional seconds. Keep all digits for ordering.
function timestamp(value) {
    if (typeof value !== "string") return;
    const parts = value.match(
        /^(\d{4}-\d\d-\d\dT\d\d:\d\d:\d\d)(?:\.(\d{1,9}))?(Z|[+-]\d\d:\d\d)$/,
    );
    if (!parts) return;
    const date = new Date(parts[1] + parts[3]);
    if (!Number.isFinite(date.getTime())) return;
    return (
        date.toISOString().slice(0, 20) + (parts[2] ?? "").padEnd(9, "0") + "Z"
    );
}

// Consume a bounded, incident-specific log window across all replicas.
export async function summarize(lines) {
    const requests = new Map();
    let malformed = 0;
    for await (const line of lines) {
        if (!line.includes('"gateway.')) continue;
        let e;
        try {
            e = JSON.parse(line);
        } catch {
            malformed++;
            continue;
        }
        if (
            ![
                "gateway.decision",
                "gateway.forward",
                "gateway.upstream",
            ].includes(e?.msg)
        )
            continue;
        if (
            typeof e.request_id !== "string" ||
            !/^[A-Z2-7]{26}$/.test(e.request_id) ||
            !["host", "access", "entry", "application"].includes(e.route) ||
            !timestamp(e.time)
        ) {
            malformed++;
            continue;
        }
        const row = requests.get(e.request_id) ?? {
            id: e.request_id,
            route: e.route,
            calls: 0,
        };
        requests.set(e.request_id, row);
        if (e.route !== row.route) row.invalid = true;
        if (e.msg === "gateway.decision") {
            if (
                row.action ||
                !["allow", "deny"].includes(e.action) ||
                !reasons.has(e.reason)
            ) {
                row.invalid = true;
                continue;
            }
            row.action = e.action;
            row.reason = e.reason;
            row.time = timestamp(e.time);
        } else if (e.msg === "gateway.forward") {
            row.calls++;
            if (
                typeof e.target_sha256 === "string" &&
                /^[a-f0-9]{64}$/.test(e.target_sha256)
            )
                row.target = e.target_sha256;
            else row.invalid = true;
        } else {
            if (row.outcome) row.invalid = true;
            row.resultTime = timestamp(e.time);
            if (e.outcome === "error") row.outcome = "error";
            else if (
                e.outcome === "response" &&
                Number.isInteger(e.status) &&
                e.status >= 100 &&
                e.status <= 599
            ) {
                row.outcome = "response";
                row.upstreamStatus = e.status;
            } else row.invalid = true;
        }
    }
    const rows = [...requests.values()].sort((a, b) =>
        (a.time ?? "").localeCompare(b.time ?? ""),
    );
    const totals = {
        allowed: 0,
        denied: 0,
        calls: 0,
        transportErrors: 0,
        inconsistent: 0,
        malformed,
    };
    for (const r of rows) {
        const expected =
            r.action === "allow" && ["entry", "application"].includes(r.route);
        if (
            !r.action ||
            (r.action === "allow" &&
                (r.route === "host" ||
                    r.reason !==
                        (expected ? "binding_verified" : "ticket_issued"))) ||
            (r.action === "deny" &&
                ["ticket_issued", "binding_verified"].includes(r.reason)) ||
            r.calls !== Number(expected) ||
            Boolean(r.outcome) !== expected ||
            r.invalid
        ) {
            r.invalid = true;
            totals.inconsistent++;
        }
        if (r.action === "allow") totals.allowed++;
        if (r.action === "deny") totals.denied++;
        totals.calls += r.calls;
        if (r.outcome === "error") totals.transportErrors++;
    }
    // A later response is an observation, not proof of volume or binding identity.
    const lastFailure = new Map();
    const recoverySignals = [];
    for (const r of rows) {
        if (r.invalid || !r.target) continue;
        if (
            r.outcome === "error" ||
            [502, 503, 504].includes(r.upstreamStatus)
        ) {
            lastFailure.set(r.target, r);
        } else if (
            r.upstreamStatus === 101 ||
            (r.upstreamStatus >= 200 && r.upstreamStatus < 300)
        ) {
            const failure = lastFailure.get(r.target);
            if (failure && failure.resultTime < r.time) {
                recoverySignals.push({
                    target: r.target,
                    failed: failure.id,
                    responded: r.id,
                });
                lastFailure.delete(r.target);
            }
        }
    }
    return { totals, recoverySignals, requests: rows };
}

if (
    process.argv[1] &&
    import.meta.url === pathToFileURL(process.argv[1]).href
) {
    const report = await summarize(
        createInterface({ input: process.stdin, crlfDelay: Infinity }),
    );
    console.log(JSON.stringify(report, null, 2));
    if (
        !report.requests.length ||
        report.totals.inconsistent ||
        report.totals.malformed
    )
        process.exitCode = 1;
}
