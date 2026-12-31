(() => {
  const $ = (s, r = document) => r.querySelector(s), $$ = (s, r = document) => [...r.querySelectorAll(s)];
  $$('[data-toggle]').forEach(b => b.onclick = () => document.getElementById(b.dataset.toggle).classList.toggle('open'));
  $$('[data-submit]').forEach(s => s.onchange = () => s.form.submit());
  $$('[data-print]').forEach(b => b.onclick = () => print());
  const sent = new WeakMap();
  document.addEventListener('submit', e => {
    const b = e.submitter, f = e.target; if (b && b.dataset.confirm && !confirm(b.dataset.confirm)) return e.preventDefault();
    if (e.defaultPrevented || f.getAttribute('method') !== 'post') return;
    const what = [b?.getAttribute('formaction') || f.getAttribute('action'), ...[...new FormData(f)].map(([k, v]) => k + '=' + (v.name ?? v)), b?.name, b?.value].join('\n');
    if (sent.get(f) === what) return e.preventDefault(); // a double click sends the same form only once
    setTimeout(() => { if (!e.defaultPrevented) { sent.set(f, what); setTimeout(() => sent.delete(f), 10000); } });
  });
  const links = $$('aside nav a').filter(a => location.pathname === a.pathname || (!['/app', '/admin'].includes(a.pathname) && location.pathname.startsWith(a.pathname + '/')));
  if (links.length) links.at(-1).classList.add('on');
  if (document.body.classList.contains('app')) {
    const es = new EventSource('/app/live'); window.live = es;
    addEventListener('pagehide', () => es.close()); addEventListener('pageshow', e => { if (e.persisted) location.reload(); });
    es.addEventListener('notification', e => {
      const d = JSON.parse(e.data), u = $('#unread'); u.hidden = false; u.textContent = +(u.textContent || 0) + 1;
      const t = document.createElement('a'); t.className = 'toast'; t.textContent = d.title; t.href = d.href || '/app/notifications'; document.body.append(t); setTimeout(() => t.remove(), 6000);
    });
  }
})();
(() => {
  const $ = (s, r = document) => r.querySelector(s), $$ = (s, r = document) => [...r.querySelectorAll(s)];
  const ask = $('#ask'); // two to four models
  if (ask) {
    const boxes = $$('[name=models]', ask), out = $('#picked');
    const count = () => { const n = boxes.filter(b => b.checked).length; boxes.forEach(b => b.disabled = n >= 4 && !b.checked); out.textContent = n < 2 ? 'Choose ' + (2 - n) + ' more' : n + ' models chosen'; };
    boxes.forEach(b => b.onchange = count); count();
  }
  const scope = $('[data-scope]'); // a budget for people or programs
  if (scope) { const show = () => $$('[data-for]').forEach(l => l.hidden = l.dataset.for !== scope.value); scope.onchange = show; show(); }
  const cur = $('[data-book]'); // an exchange rate only for another currency
  if (cur) { const rate = $('[name=rate]'), show = () => { const other = cur.value.trim().toUpperCase() !== cur.dataset.book; rate.parentElement.hidden = !other; rate.required = other; }; cur.oninput = show; show(); }
  const desk = $('#desk');
  if (!desk || desk.dataset.open !== 'true') return;
  const es = new EventSource('/app/asks/' + desk.dataset.ask + '/live'), seat = id => $('[data-answer="' + id + '"]');
  addEventListener('pagehide', () => es.close());
  es.addEventListener('open', e => { if (e.data !== undefined) $$('[data-text]').forEach(t => t.textContent = ''); });
  es.addEventListener('text', e => { const d = JSON.parse(e.data), s = seat(d.id); if (!s) return; const t = $('[data-text]', s); t.append(t.textContent ? d.t : d.t.trimStart()); $('[data-wait]', s).textContent = 'Writing'; });
  es.addEventListener('done', e => {
    const d = JSON.parse(e.data), s = seat(d.id); if (!s) return; $('[data-wait]', s).hidden = true;
    for (const k of ['first', 'total', 'price']) if (d[k]) $('[data-f=' + k + ']', s).textContent = d[k];
    if (d.note) { const n = $('[data-note]', s); n.textContent = d.note; n.hidden = false; }
  });
  es.addEventListener('end', () => { es.close(); setTimeout(() => location.reload(), 350); });
})();
