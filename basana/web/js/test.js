// In-browser tests for pure frontend logic. Open /test.html while signed in. No dependencies.
import { addDays, diffDays, startOfWeek, dow, esc, md, parseD, fmtISO, parseDateText } from './core.js';

const out = document.getElementById('out');
let pass = 0, fail = 0;
const lines = [];
function eq(name, got, want) {
  const ok = JSON.stringify(got) === JSON.stringify(want);
  ok ? pass++ : fail++;
  lines.push(`<div class="${ok ? 'ok' : 'no'}">${ok ? 'PASS' : 'FAIL'} ${esc(name)}${ok ? '' : ` — got ${esc(JSON.stringify(got))}, want ${esc(JSON.stringify(want))}`}</div>`);
}

eq('addDays crosses month', addDays('2026-11-30', 1), '2026-12-01');
eq('addDays negative across year', addDays('2027-01-01', -1), '2026-12-31');
eq('addDays leap day', addDays('2028-02-28', 1), '2028-02-29');
eq('diffDays', diffDays('2026-11-20', '2026-11-13'), 7);
eq('week starts Monday', startOfWeek('2026-11-15'), '2026-11-09'); // 15 Nov 2026 is a Sunday
eq('dow Monday is 0', dow('2026-11-09'), 0);
eq('dow Sunday is 6', dow('2026-11-15'), 6);
eq('fmtISO round trip', fmtISO(parseD('2026-02-03')), '2026-02-03');
eq('esc escapes html', esc('<a href="x">&\'</a>'), '&lt;a href=&quot;x&quot;&gt;&amp;&#39;&lt;/a&gt;');
const html = (md('<script>x</script> **b**') || '').toString();
eq('md never emits raw script', /<script/i.test(html), false);
eq('md bold', /<b>b<\/b>/.test(html), true);

// Free-hand dates (base = Sunday 15 Nov 2026)
const B = '2026-11-15', pd = t => parseDateText(t, B);
eq('tomorrow exact', pd('tomorrow')[0], { date: '2026-11-16', exact: true });
eq('misspelt tomorrow suggests tomorrow', pd('tomorow')[0] && pd('tomorow')[0].date, '2026-11-16');
eq('misspelt tomorrow is a guess, not exact', pd('tomorow')[0] && pd('tomorow')[0].exact, false);
eq('fri is the coming Friday', pd('fri')[0].date, '2026-11-20');
eq('next fri is next week (Monday base)', parseDateText('next fri', '2026-11-16')[0].date, '2026-11-27');
eq('misspelt weekday', pd('fryday')[0] && pd('fryday')[0].date, '2026-11-20');
eq('15 dec', pd('15 dec')[0].date, '2026-12-15');
eq('dec 15', pd('dec 15')[0].date, '2026-12-15');
eq('15/12 (day first)', pd('15/12')[0].date, '2026-12-15');
eq('3/1 rolls to next year', pd('3/1')[0].date, '2027-01-03');
eq('iso', pd('2026-12-01')[0].date, '2026-12-01');
eq('impossible date rejected', pd('31/2').length, 0);
eq('in 3 days', pd('in 3 days')[0].date, '2026-11-18');
eq('in 2 weeks', pd('in 2 weeks')[0].date, '2026-11-29');
eq('end of month', pd('eom')[0].date, '2026-11-30');
eq('nonsense gives nothing', pd('qzxv').length, 0);

out.innerHTML = `<p><b>${pass} passed, ${fail} failed</b></p>` + lines.join('');
document.title = fail ? 'FAIL' : 'PASS';
