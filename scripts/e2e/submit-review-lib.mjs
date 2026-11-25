import { chromium } from 'playwright';
export const BASE = process.env.BASE || 'http://localhost:5173';
export async function open(opts = {}) {
  const b = await chromium.launch({ executablePath: process.env.CHROME || undefined });
  const ctx = await b.newContext({ viewport: { width: 1600, height: 950 }, colorScheme: opts.dark ? 'dark' : 'light' });
  const p = await ctx.newPage();
  const writes = [];
  await p.route('**/api/**', (r) => { if (r.request().method() !== 'GET') { writes.push(r.request().method() + ' ' + r.request().url()); return r.abort(); } return r.continue(); });
  const errs = []; p.on('pageerror', (e) => errs.push(String(e))); p.on('console', (m) => { if (m.type() === 'error' && !/502 \(Bad Gateway\)/.test(m.text())) errs.push(m.text()); }); // 502s: the dev server has no backend for the update and CI checks
  return { b, ctx, p, writes, errs };
}
