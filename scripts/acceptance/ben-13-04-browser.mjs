import assert from "node:assert/strict";
import { pathToFileURL } from "node:url";

const [module, portal, issuer] = process.argv.slice(2);
const { chromium } = await import(pathToFileURL(module).href);
const browser = await chromium.launch({
    executablePath: process.env.BENTO_TEST_CHROMIUM,
});
try {
    const signIn = async (subject) => {
        const context = await browser.newContext({ ignoreHTTPSErrors: true });
        await context.addCookies([
            { name: "test_subject", value: subject, url: issuer },
        ]);
        const page = await context.newPage();
        page.setDefaultTimeout(10_000);
        await page.goto(portal + "/login");
        await page.getByRole("heading", { name: "默认 Workspace" }).waitFor();
        return page;
    };

    const operator = await signIn("operator");
    await operator.getByRole("link", { name: "Workspace 处置查询" }).click();
    await operator
        .locator("#confirmations")
        .getByRole("button", { name: "audit-work" })
        .click();
    const details = operator.locator("#details");
    await details.getByText("已销毁", { exact: true }).waitFor();
    assert.equal(await details.getByText("待确认", { exact: true }).count(), 2);
    const operations = operator.locator("#operations");
    await operations.getByText(/exit-operator.*approved departure/).waitFor();
    await operations
        .getByText(/retrieval-operator.*approved handover/)
        .waitFor();
    await operations
        .getByText(/destroy-operator.*approved destruction/)
        .waitFor();
    await operations.getByText(/confirm-operator.*retain_separately/).waitFor();
    assert.equal(
        await operations
            .getByRole("link", { name: /audit-claim/ })
            .getAttribute("href"),
        "/api/v1/ops/retrievals/audit-retrieval/claims/audit-claim",
    );
    await operator
        .locator("#ticket-query")
        .getByLabel("工单编号")
        .fill("AUDIT-TICKET");
    await operator.getByRole("button", { name: "查找原取回操作" }).click();
    await operator
        .locator("#ticket-matches")
        .getByRole("link", { name: "audit-retrieval" })
        .waitFor();
    await operator
        .locator("#ticket-matches")
        .getByRole("button", { name: "audit-work" })
        .click();
    await operator
        .locator("#status")
        .getByText("查询完成", { exact: true })
        .waitFor();
    await operations
        .getByRole("link", { name: /销毁申请 audit-request/ })
        .waitFor();
    assert.doesNotMatch(
        await operations.innerText(),
        /private-verification|private-confirmation|private\/file.pdf/,
    );

    const owner = await signIn("owner");
    assert.equal(
        await owner.getByRole("link", { name: "Workspace 处置查询" }).count(),
        0,
    );
    await owner.getByText("长期待确认记录", { exact: true }).click();
    await owner.getByText(/audit-work.*在线删除与存储回收已确认/).waitFor();
    assert.doesNotMatch(
        await owner.locator("main").innerText(),
        /other-open|confirm-operator|private-volume/,
    );

    const member = await signIn("member");
    await member.getByText("长期待确认记录", { exact: true }).click();
    await member.getByText(/other-work.*保持保护/).waitFor();
    assert.doesNotMatch(
        await member.locator("main").innerText(),
        /audit-destroy|audit-work|owner/,
    );
    assert.equal(
        (await member.goto(portal + "/ops/disposition")).status(),
        403,
    );
} finally {
    await browser.close();
}
