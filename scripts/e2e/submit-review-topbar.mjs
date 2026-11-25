import { open, BASE } from './submit-review-lib.mjs';
const dark = process.argv[2]==='dark';
for (const w of [1440,1200,1920]) {
  const { b, p, errs } = await open({ dark });
  await p.setViewportSize({ width: w, height: 800 });
  await p.goto(BASE + '/?mock=1&mockdelay=0&repo=acme/data-platform&pr=1423');
  await p.waitForSelector('.react-flow__node'); await p.waitForTimeout(1000);
  // worst case: pending comments + a submitted approval ("You approved") + 
  await p.evaluate(() => localStorage.setItem('breview:pending:acme/data-platform#1423', JSON.stringify([{id:'a',path:'pipelines/ecommerce/assets/staging/orders.sql',line:20,side:'RIGHT',body:'x',anchor:'',headSha:'a8d41e7c0b9f3a2e1d6c5b4a39287160f5e4d3c2',createdAt:''}])));
  await p.reload(); await p.waitForSelector('.react-flow__node'); await p.waitForTimeout(800);
  await p.keyboard.press('r'); await p.getByLabel('Approve', {exact:false}).first().check(); await p.keyboard.press('Meta+Enter');
  await p.waitForSelector('.chip-review'); await p.waitForTimeout(8500); // let the toast go
  const o = await p.evaluate(() => { const bar=document.querySelector('.topbar'); const kids=[...document.querySelectorAll('.tb-right > *, .tb-right .chips > *')].map(e=>e.getBoundingClientRect()).filter(r=>r.width>0); let overlap=false; const sorted=kids.sort((a,b)=>a.left-b.left); for(let i=1;i<sorted.length;i++) if(sorted[i].left < sorted[i-1].right-0.5 && !(sorted[i].top>=sorted[i-1].bottom)) overlap=true; return {sw:bar.scrollWidth,cw:bar.clientWidth,overlap,titleW:document.querySelector('.pr-title')?.getBoundingClientRect().width, right: Math.max(...kids.map(r=>r.right))}; });
  console.log(w, JSON.stringify(o), errs.filter(e=>!/502/.test(e)));
  await p.screenshot({ path: `${process.env.SHOTS || 'shots'}/submit-review-topbar-${w}-${dark?'dark':'light'}.png`, clip: { x:0, y:0, width: w, height: 48 } });
  if (w===1200) { await p.getByRole('button',{name:'More'}).click(); await p.screenshot({ path: `${process.env.SHOTS || 'shots'}/submit-review-topbar-1200-more-${dark?'dark':'light'}.png`, clip:{x:0,y:0,width:w,height:200} }); }
  if (w===1440) { await p.locator('.chip-sum').click(); await p.screenshot({ path: `${process.env.SHOTS || 'shots'}/submit-review-topbar-1440-summary-${dark?'dark':'light'}.png`, clip:{x:0,y:0,width:w,height:200} }); }
  await b.close();
}
