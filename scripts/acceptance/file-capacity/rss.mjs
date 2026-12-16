// Sample separately so synchronous file hashing in the browser runner cannot
// hide peaks. ps does not guarantee the order of the requested processes.
import assert from 'node:assert/strict';
import { execFileSync } from 'node:child_process';
import { parentPort, workerData } from 'node:worker_threads';

const { pids, intervalMs } = workerData;
const ids = Object.values(pids);
assert.equal(new Set(ids).size, 3);
assert.ok(ids.every((id) => Number.isSafeInteger(id) && id > 0));

function sample() {
    const output = execFileSync('ps', ['-o', 'pid=,rss=', '-p', ids.join(',')], { encoding: 'utf8' });
    const at = Date.now();
    const byPID = new Map(
        output
            .trim()
            .split('\n')
            .map((line) => line.trim().split(/\s+/).map(Number)),
    );
    const rssKiB = {};
    for (const [role, pid] of Object.entries(pids)) {
        const rss = byPID.get(pid);
        assert.ok(Number.isSafeInteger(rss) && rss > 0, 'missing RSS for ' + role);
        rssKiB[role] = rss;
    }
    rssKiB.total = Object.values(rssKiB).reduce((a, b) => a + b);
    parentPort.postMessage({ at, rssKiB });
}

sample();
const timer = setInterval(sample, intervalMs);
parentPort.once('message', () => {
    clearInterval(timer);
    sample();
});
