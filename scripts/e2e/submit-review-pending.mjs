// Playwright check of the pending review against the mock data (Vite dev server, ?mock=1). Run: BASE=http://localhost:5173 node scripts/e2e/$(basename $0)
import { open, BASE } from './submit-review-lib.mjs';
import assert from 'node:assert/strict';
const dark = process.argv[2] === 'dark';
const tag = dark ? 'dark' : 'light';
const { b, p, writes, errs } = await open({ dark });
const q = (extra = '') => BASE + '/?mock=1&mockdelay=0&repo=acme/data-platform&pr=1423' + extra;
await p.goto(q()); await p.waitForSelector('.react-flow__node'); await p.waitForTimeout(600);
const asset = async (name) => { await p.locator('.react-flow__node').filter({ hasText: name }).first().click(); await p.waitForSelector('.d2h-diff-table'); await p.waitForTimeout(400); };
const addAt = async (rowText, text, how) => {
  const row = p.locator('.d2h-diff-table tr').filter({ hasText: rowText }).first();
  await row.hover(); await row.locator('.cmt-add').first().click({ force: true });
  await p.locator('.composer-input').first().fill(text);
  if (how === 'button') await p.getByRole('button', { name: 'Add to review' }).click(); else await p.keyboard.press('Meta+Enter');
  await p.waitForTimeout(300);
};
await asset('staging.orders');
await addAt('FROM raw.orders', 'Why not a LEFT JOIN here?', 'button');
assert.equal(await p.locator('.pending-card[data-pending-id]').count(), 1);
assert.equal(writes.length, 0);
await asset('marts.daily_revenue');
// second: Cmd+Enter must now add to the review (default switches once a pending review exists)
const row2 = p.locator('.d2h-diff-table tr').filter({ hasText: 'SUM' }).first();
await row2.hover(); await row2.locator('.cmt-add').first().click({ force: true });
await p.locator('.composer-input').first().fill('Check the refund sign.');
assert.ok(await p.getByRole('button', { name: 'Add to review' }).evaluate((e) => e.classList.contains('primary')));
await p.screenshot({ path: `${process.env.SHOTS || 'shots'}/submit-review-02-composer-${tag}.png` });
await p.keyboard.press('Meta+Enter'); await p.waitForTimeout(300);
assert.equal(await p.locator('.pending-card[data-pending-id]').count(), 1);
assert.equal(writes.length, 0);
// badge on the node
assert.ok(await p.locator('.react-flow__node').filter({ hasText: 'marts.daily_revenue' }).locator('.cbadge.pending').count() >= 1);
// edit
await p.locator('.pending-card[data-pending-id]').getByRole('button', { name: 'Edit' }).click();
await p.getByLabel('Edit pending comment').fill('Check the refund sign (edited).');
await p.keyboard.press('Meta+Enter'); await p.waitForTimeout(200);
assert.match(await p.locator('.pending-card[data-pending-id] .pending-body').innerText(), /edited/);
assert.ok(await p.locator('.cmt-pend').count() >= 1);
await p.screenshot({ path: `${process.env.SHOTS || 'shots'}/submit-review-03-pending-card-${tag}.png` });
// the Comments section lists it
assert.ok(await p.locator('.pending-list .pending-card').count() >= 1);
assert.equal(await p.locator('button.btn.primary', { hasText: 'Review' }).locator('.count').innerText(), '2');
// reload: they persist
await p.reload(); await p.waitForSelector('.react-flow__node'); await p.waitForTimeout(800);
assert.equal(await p.locator('button.btn.primary', { hasText: 'Review' }).locator('.count').innerText(), '2');
// r opens the dialog, but not while typing
await p.keyboard.press('r'); await p.waitForSelector('.review-dialog');
await p.screenshot({ path: `${process.env.SHOTS || 'shots'}/submit-review-04-dialog-${tag}.png` });
console.log('errs', errs, 'writes', writes);
await b.close();
