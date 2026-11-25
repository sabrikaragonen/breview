// Playwright check of the pending review against the mock data (Vite dev server, ?mock=1). Run: BASE=http://localhost:5173 node scripts/e2e/$(basename $0)
import { open, BASE } from './submit-review-lib.mjs';
import assert from 'node:assert/strict';
const dark = process.argv[2] === 'dark';
const tag = dark ? 'dark' : 'light';
const url = (extra = '') => BASE + '/?mock=1&mockdelay=0&repo=acme/data-platform&pr=1423' + extra;
const KEY = 'breview:pending:acme/data-platform#1423';
const HEAD = 'a8d41e7c0b9f3a2e1d6c5b4a39287160f5e4d3c2';
const pend = (id, line, over = {}) => ({ id, path: 'pipelines/ecommerce/assets/staging/orders.sql', line, side: 'RIGHT', body: 'comment ' + id, anchor: '', headSha: HEAD, createdAt: '2026-01-01T00:00:00Z', ...over });

async function session(extra, seed, fn) {
  const { b, p, writes, errs } = await open({ dark });
  await p.goto(url(extra)); await p.waitForSelector('.react-flow__node');
  if (seed) { await p.evaluate(([k, v]) => localStorage.setItem(k, JSON.stringify(v)), [KEY, seed]); await p.reload(); await p.waitForSelector('.react-flow__node'); }
  await p.waitForTimeout(700);
  await fn(p, writes);
  assert.deepEqual(errs, []); assert.deepEqual(writes, []);
  await b.close();
}
const count = (p) => p.locator('button.btn.primary', { hasText: 'Review' }).locator('.count').innerText().catch(() => '0');
const openDialog = async (p) => { await p.keyboard.press('r'); await p.waitForSelector('.review-dialog'); };

// 1. comment review with two pending comments: threads spliced, pending cleared, toast, chip
await session('', [pend('a', 20, { anchor: '' }), pend('b', 22, { path: 'pipelines/ecommerce/assets/marts/daily_revenue.sql', line: 27 })], async (p) => {
  assert.equal(await count(p), '2');
  await openDialog(p);
  await p.getByLabel('Review summary').fill('Mostly fine, two questions inline.');
  await p.getByRole('button', { name: 'Submit review' }).click();
  await p.waitForSelector('.toast.rich.ok');
  assert.match(await p.locator('.toast.rich').innerText(), /Review submitted/);
  assert.equal(await p.locator('.toast.rich a').getAttribute('href') !== null, true);
  assert.equal(await p.locator('.review-dialog').count(), 0);
  assert.equal(await count(p), '0');
  assert.equal(await p.evaluate((k) => localStorage.getItem(k), KEY), null);
  await p.waitForSelector('.chip-review'); assert.match(await p.locator('.chip-review').innerText(), /^(You c|C)ommented$/);
  await p.locator('.react-flow__node').filter({ hasText: 'staging.orders' }).first().click();
  await p.waitForSelector('.d2h-diff-table'); await p.waitForTimeout(500);
  assert.ok(await p.locator('.threads .thread').filter({ hasText: 'comment a' }).count() >= 1, 'thread spliced in');
  await p.screenshot({ path: `${process.env.SHOTS || 'shots'}/submit-review-05-submitted-${tag}.png` });
});

// 2. quick approve: nothing pending, empty summary
await session('', null, async (p) => {
  await openDialog(p);
  assert.equal(await p.getByRole('button', { name: 'Submit review' }).isDisabled(), true); // comment needs something
  await p.getByLabel('Approve', { exact: false }).first().check();
  const topTotal = (await p.locator('.progress .small').innerText()).match(/\/\s*(\d+)/)[1];
  assert.match(await p.locator('.rd-warn').innerText(), new RegExp(`not viewed ${topTotal} of ${topTotal}`)); // same count as the top bar (rendered-only nodes included)
  assert.match(await p.locator('.rd-progress').innerText(), new RegExp(`0 of ${topTotal} `));
  await p.screenshot({ path: `${process.env.SHOTS || 'shots'}/submit-review-06-approve-${tag}.png` });
  await p.keyboard.press('Meta+Enter');
  await p.waitForSelector('.toast.rich.ok'); assert.match(await p.locator('.toast.rich').innerText(), /Approved/);
  await p.waitForSelector('.chip-review'); assert.match(await p.locator('.chip-review').innerText(), /^(You a|A)pproved$/);
});

// 3. request changes needs a summary
await session('', [pend('a', 20)], async (p) => {
  await openDialog(p);
  await p.getByLabel('Request changes', { exact: false }).first().check();
  assert.equal(await p.getByRole('button', { name: 'Request changes' }).isDisabled(), true);
  assert.match(await p.locator('.rd-problem').innerText(), /summary is required/);
  await p.getByLabel('Review summary').fill('Please fix the join.');
  await p.getByRole('button', { name: 'Request changes' }).click();
  await p.waitForSelector('.toast.rich.ok'); assert.match(await p.locator('.toast.rich').innerText(), /Changes requested/);
  await p.waitForSelector('.chip-review'); assert.match(await p.locator('.chip-review').innerText(), /^(You requested changes|Changes req\.)$/);
});

// 4. own PR: approve and request changes are disabled with the reason
await session('&mockwrite=ownpr', [pend('a', 20)], async (p) => {
  await openDialog(p);
  const approve = p.locator('input[value="APPROVE"]'), changes = p.locator('input[value="REQUEST_CHANGES"]');
  assert.equal(await approve.isDisabled(), true); assert.equal(await changes.isDisabled(), true);
  assert.equal(await p.locator('input[value="COMMENT"]').isChecked(), true);
  assert.match(await p.locator('.rd-note').innerText(), /opened this pull request/);
  await p.screenshot({ path: `${process.env.SHOTS || 'shots'}/submit-review-07-ownpr-${tag}.png` });
});

// 5. errors keep everything
for (const [mode, re] of [['fail', /500/], ['pending', /pending review/], ['notindiff', /not part of the pull request's diff/]]) {
  await session('&mockwrite=' + mode, [pend('a', 20)], async (p) => {
    await openDialog(p);
    await p.getByLabel('Review summary').fill('keep me');
    await p.getByRole('button', { name: 'Submit review' }).click();
    await p.waitForSelector('.review-dialog .composer-error');
    assert.match(await p.locator('.review-dialog .composer-error').innerText(), re);
    assert.equal(await p.getByLabel('Review summary').inputValue(), 'keep me');
    assert.equal(await p.getByRole('button', { name: 'Submit review' }).isEnabled(), true);
    assert.equal(await count(p), '1');
    assert.equal(await p.locator('.toast.rich').count(), 0);
    if (mode === 'pending') assert.equal(await p.locator('.review-dialog .composer-error a').count(), 1);
    if (mode === 'notindiff') await p.screenshot({ path: `${process.env.SHOTS || 'shots'}/submit-review-08-error-${tag}.png` });
  });
}

// 6. outdated: the head changed and a line is gone / moved
await session('', [pend('gone', 900), pend('moved', 20, { anchor: 'totally different', headSha: 'oldhead' }), pend('fine', 20, { anchor: '', headSha: 'oldhead' })], async (p) => {
  assert.equal(await count(p), '3');
  assert.ok(await p.locator('.react-flow__node .cbadge.pending.has-outdated').count() >= 1);
  await p.locator('.react-flow__node').filter({ hasText: 'staging.orders' }).first().click();
  await p.waitForSelector('.pending-list');
  assert.equal(await p.locator('.pending-list .tag-outdated').count(), 2);
  assert.equal(await p.locator('.pending-card[data-pending-id]').count(), 1); // only the valid one sits under a line
  await openDialog(p);
  assert.match(await p.locator('.rd-warn').innerText(), /2 pending comments are outdated and will not be submitted/);
  await p.screenshot({ path: `${process.env.SHOTS || 'shots'}/submit-review-09-outdated-${tag}.png` });
  // jump: closes the dialog and shows the card in the diff
  await p.locator('.rd-item', { hasText: 'comment fine' }).click();
  assert.equal(await p.locator('.review-dialog').count(), 0);
  await p.waitForTimeout(600);
  // delete the two stale ones through their cards, then nothing is left to warn about
  const cards = p.locator('.pending-list .pending-card.outdated');
  await cards.first().getByRole('button', { name: 'Re-anchor' }).click();
  assert.match(await p.locator('.pending-list .composer-error').innerText(), /not in the diff/);
  while (await p.locator('.pending-list .pending-card.outdated').count()) await p.locator('.pending-list .pending-card.outdated').first().getByRole('button', { name: 'Delete' }).click();
  assert.equal(await count(p), '1');
});

// 7. typing r in a text box does not open the dialog; local mode has no Review button is covered by unit/Go tests
await session('', null, async (p) => {
  await p.locator('.react-flow__node').filter({ hasText: 'staging.orders' }).first().click();
  await p.waitForSelector('.d2h-diff-table');
  const row = p.locator('.d2h-diff-table tr').filter({ hasText: 'FROM raw.orders' }).first();
  await row.hover(); await row.locator('.cmt-add').first().click({ force: true });
  await p.locator('.composer-input').first().fill('r');
  await p.keyboard.type('rrr');
  assert.equal(await p.locator('.review-dialog').count(), 0);
});
console.log('ok', tag);
