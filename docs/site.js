// The working window in the hero: a small model of a manager, three threads and the panel.
const demo = document.getElementById('demo');
const el = (tag, cls, text) => { const n = document.createElement(tag); if (cls) n.className = cls; if (text) n.textContent = text; return n; };

if (demo) {
  const log = demo.querySelector('[data-log]'), panel = demo.querySelector('[data-panel]');
  const prompt = demo.querySelector('[data-prompt]'), live = demo.querySelector('[data-live]');
  const T = {
    manager: { state: 'idle', text: 'orders has a question.', meta: '1m · 31k', log: [
      ['you', 'Which branch do we deploy from?'],
      ['say', 'release. It is in the project notes.'],
      ['you', 'Explain the slow nightly run, add retry to prices, move orders to the new schema.'],
      ['say wide', 'Three threads are open. prices and orders change code, so each has its own worktree.'],
      ['say', 'orders has a question.']] },
    nightly: { state: 'busy', text: "Compare last week's job logs", meta: '4m · 58k', log: [
      ['say', "I'll start with the logs from the last seven runs."],
      ['tool', 'grep -h "step finished" logs/nightly-v2/*.log'],
      ['say', 'Every step takes the usual time except the export. It waits before it starts. Checking what it waits for.']] },
    prices: { state: 'busy', text: 'Run the integration tests', meta: '4m · 74k', log: [
      ['say', 'The fetcher now retries three times and backs off between tries. It gives up at once on a 404.'],
      ['tool', 'npm run test:integration'],
      ['say', 'The tests are running.']] },
    orders: { state: 'needs', text: 'Merge the migration first?', meta: '1m · 90k', log: [
      ['say', 'The migration and the backfill are both ready. The backfill needs the new column, so the order matters.'],
      ['say', 'Merge the migration first?']] },
  };
  const NAMES = Object.keys(T), WORD = { idle: 'idle', busy: 'working', needs: 'needs you' };
  let at = 'manager', asked = false, found = false;

  const line = ([kind, text], fresh) => el('p', `ln ln--${kind}${fresh ? ' is-new' : ''}`, text);

  function drawLog(fresh = 0) {
    const t = T[at], from = t.log.length - fresh;
    log.replaceChildren(...t.log.map((l, i) => line(l, i >= from)));
    if (at === 'orders' && t.state === 'needs') {
      const box = el('div', 'choices');
      for (const a of ['Merge it first', 'Wait for me']) {
        const b = el('button', 'choice', a);
        b.type = 'button';
        b.onclick = () => answer(a);
        box.append(b);
      }
      log.append(box);
    }
    trim();
  }
  // a small window shows the latest lines that fit whole, never half a line under the tabs
  function trim() {
    const lines = [...log.children];
    lines.forEach(n => { n.hidden = false; });
    const top = () => log.getBoundingClientRect().top + 6;
    for (const n of lines.slice(0, -1)) {
      if (n.getBoundingClientRect().top >= top()) break;
      n.hidden = true;
    }
  }
  new ResizeObserver(trim).observe(log);
  function drawPanel() {
    const n = NAMES.filter(k => T[k].state === 'needs' && k !== at).length;
    panel.querySelector('[data-panel-head]').replaceChildren(`shop${n ? ` · ${n} needs you` : ''}`, el('span', 'wide', ' · ctrl+x tab, then ↑/↓ and Enter to switch'));
    for (const row of panel.querySelectorAll('.row')) {
      const k = row.dataset.go, t = T[k], [dot, , state, text, meta] = row.children;
      row.className = `row${k === at ? ' is-self' : ''}${t.state === 'busy' ? ' is-busy' : t.state === 'needs' ? ' is-needs' : ''}`;
      dot.textContent = k === at ? '●' : '○';
      state.textContent = WORD[t.state]; text.textContent = t.text; meta.textContent = t.meta;
    }
    for (const tab of demo.querySelectorAll('.term__tab')) {
      const k = tab.dataset.go;
      tab.classList.toggle('is-on', k === at); tab.setAttribute('aria-pressed', String(k === at));
      tab.firstElementChild.dataset.state = T[k].state;
    }
  }
  function drawPrompt() {
    const caret = el('span', 'term__caret', '>'); caret.setAttribute('aria-hidden', 'true');
    let rest;
    if (at === 'manager' && found && !asked) {
      rest = el('button', 'term__ask', 'What did we find about the nightly job?');
      rest.type = 'button'; rest.append(el('kbd', '', 'Enter'));
      rest.onclick = ask;
    } else {
      rest = el('span', 'term__hint', T.orders.state === 'needs' && at !== 'orders' ? 'orders needs you. Choose its row' : at === 'manager' ? 'Click a tab or a row to switch' : 'Click manager to go back');
    }
    prompt.replaceChildren(caret, rest);
  }
  const draw = fresh => { drawLog(fresh); drawPanel(); drawPrompt(); };
  function go(k) { at = k; draw(0); live.textContent = `${k}, ${WORD[T[k].state]}`; }
  function say(k, entries, change) {
    T[k].log.push(...entries); Object.assign(T[k], change);
    if (at === k) draw(entries.length); else { drawPanel(); drawPrompt(); }
  }
  const later = (ms, fn) => setTimeout(fn, ms);

  function answer(a) {
    const yes = a.startsWith('Merge');
    if (!yes) {
      say('orders', [['you', a], ['say', 'I left the branch as it is. Tell me when to go on.']], { state: 'idle', text: 'I left the branch as it is. Tell me when to go on.', meta: '<1m · 91k' });
      say('manager', [['say', 'orders is waiting. Its branch is unchanged.']], { text: 'orders is waiting. Its branch is unchanged.', meta: '<1m · 32k' });
    } else {
      say('orders', [['you', a], ['tool', 'npm run backfill -- --table orders']], { state: 'busy', text: 'Run the backfill', meta: '<1m · 91k' });
      later(5000, () => {
        say('orders', [['say', 'The backfill is finished and the row counts match.']], { state: 'idle', text: 'The backfill is finished and the row counts match.', meta: '<1m · 94k' });
        say('manager', [['say', 'orders says its backfill is finished and the row counts match.']], { text: 'orders says its backfill is finished and the row counts match.', meta: '<1m · 33k' });
      });
    }
    log.closest('.term').querySelector('.row[data-go="manager"]').focus({ preventScroll: true });
    live.textContent = `Answered: ${a}`;
  }
  function ask() {
    asked = true;
    say('manager', [['you', 'What did we find about the nightly job?'], ['say', 'It waits 28 minutes for a lock that the backup holds. That came from the thread nightly.']], { text: 'It waits 28 minutes for a lock that the backup holds.', meta: '<1m · 34k' });
    demo.querySelector('.row[data-go="manager"]').focus({ preventScroll: true });
    live.textContent = 'It waits 28 minutes for a lock that the backup holds.';
  }

  demo.addEventListener('click', e => { const b = e.target.closest('[data-go]'); if (b) go(b.dataset.go); });
  panel.addEventListener('keydown', e => {
    const step = { ArrowDown: 1, ArrowUp: -1 }[e.key];
    if (!step) return;
    const rows = [...panel.querySelectorAll('.row')], i = rows.indexOf(document.activeElement);
    if (i < 0) return;
    e.preventDefault();
    rows[(i + step + rows.length) % rows.length].focus();
  });

  // one thread finishes on its own while you look, then everything rests
  later(7000, () => {
    found = true;
    say('nightly', [['say', 'Found it: the export waits 28 minutes for a lock that the backup holds.']], { state: 'idle', text: 'Found it: the export waits 28 minutes for a lock that the backup holds.', meta: '<1m · 61k' });
    say('manager', [['say', 'nightly is finished: the job waits 28 minutes for a lock the backup holds. I saved that to the notes.']], { text: 'nightly is finished: the job waits 28 minutes for a lock the backup holds.', meta: '<1m · 32k' });
  });
  draw(0);
}

const copyLive = document.querySelector('[data-copy-live]');
for (const b of document.querySelectorAll('[data-copy]')) {
  const word = b.querySelector('span'), label = word.textContent;
  b.addEventListener('click', async () => {
    const src = document.getElementById(b.dataset.copy);
    let ok = true;
    try { await navigator.clipboard.writeText(src.textContent.trim()); }
    catch { ok = false; getSelection().selectAllChildren(src); }
    word.textContent = ok ? 'Copied' : 'Press ⌘C to copy';
    copyLive.textContent = word.textContent;
    setTimeout(() => { word.textContent = label; }, 2000);
  });
}

// on a phone the header's button waits until the hero's own button has scrolled away
const heroBtn = document.querySelector('.hero .btn--primary');
if (heroBtn) new IntersectionObserver(([e]) => document.body.classList.toggle('hero-btn-seen', e.isIntersecting)).observe(heroBtn);

// the menu marks the section on screen
const links = new Map([...document.querySelectorAll('.nav__links .nav__link[href^="#"]')].map(a => [a.getAttribute('href').slice(1), a]));
const spy = new IntersectionObserver(es => {
  for (const e of es) {
    if (e.isIntersecting) links.get(e.target.id)?.setAttribute('aria-current', 'true');
    else links.get(e.target.id)?.removeAttribute('aria-current');
  }
}, { rootMargin: '-40% 0px -59% 0px' });
for (const id of links.keys()) spy.observe(document.getElementById(id));
