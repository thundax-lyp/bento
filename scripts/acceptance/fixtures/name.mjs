import assert from "node:assert/strict";

// Keep in sync with internal/testfixture.Name in the Go test harness.
export function fixtureName(scenario, id = process.env.BENTO_TEST_RUN_ID) {
    assert.match(scenario, /^[a-z0-9]+(?:-[a-z0-9]+)*$/);
    if (id === undefined) return "bento-test-" + scenario;
    assert.match(id, /^[a-z0-9]{1,16}$/, "Invalid BENTO_TEST_RUN_ID");
    return "bento-test-" + id + "-" + scenario;
}
