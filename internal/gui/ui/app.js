'use strict';
const PAGE = document.documentElement.dataset.page; // app, setup or uninstall
const LOGO = document.getElementById('logo').src;
const $app = document.getElementById('app');

// ───────────── talking to the program ─────────────

const waiting = new Map();
let nextCall = 0;
window.hcReply = (id, reply) => {
  const w = waiting.get(id);
  if (!w) return;
  waiting.delete(id);
  if ('error' in reply) w.reject(new Error(reply.error)); else w.resolve(reply.ok);
};
function call(method, args) {
  return new Promise((resolve, reject) => {
    const id = ++nextCall;
    waiting.set(id, {resolve, reject});
    window.goCall(id, method, args ? JSON.stringify(args) : '');
  });
}

// ───────────── helpers ─────────────

const ICONS = {
  home: 'M4 11l8-7 8 7M6 10v10h12V10',
  play: 'M7 5l11 7-11 7z',
  shield: 'M12 3l8 3v6c0 4.500-3.500 7.500-8 9-4.500-1.500-8-4.500-8-9V6z',
  check: 'M5 12l5 5 9-10',
  warn: 'M12 4l9 16H3zM12 10v4M12 17h.01',
  gear: 'M12 15.3a3.3 3.3 0 1 0 0-6.6 3.3 3.3 0 0 0 0 6.6zM10.2 3h3.6l.5 2.4 1.8 1 2.3-.8 1.8 3.1-1.8 1.6v2l1.8 1.6-1.8 3.1-2.3-.8-1.8 1-.5 2.4h-3.6l-.5-2.4-1.8-1-2.3.8-1.8-3.1 1.8-1.6v-2L3.8 8.7l1.8-3.1 2.3.8 1.8-1z',
  pulse: 'M3 12h4l3-8 4 16 3-8h4',
  list: 'M8 6h12M8 12h12M8 18h12M4 6h.01M4 12h.01M4 18h.01',
  search: 'M11 4a7 7 0 1 0 0 14 7 7 0 0 0 0-14zM16.5 16.5L21 21',
  copy: 'M9 9h11v11H9zM5 15H4V4h11v1',
  folder: 'M3 6h6l2 2h10v11H3z',
  stop: 'M7 7h10v10H7z',
  file: 'M6 3h8l4 4v14H6zM14 3v4h4',
  plus: 'M12 5v14M5 12h14',
  box: 'M12 3l8 4.500v9L12 21l-8-4.500v-9zM4 7.500l8 4.500 8-4.500M12 12v9',
  down: 'M12 4v11M7 11l5 5 5-5M5 20h14',
  user: 'M12 12a4 4 0 1 0 0-8 4 4 0 0 0 0 8zM4.500 20c1-4 4-5.500 7.500-5.500s6.500 1.500 7.500 5.500',
  trash: 'M5 7h14M10 7V4h4v3M7 7l1 13h8l1-13',
  back: 'M14 6l-6 6 6 6',
  next: 'M10 6l6 6-6 6',
  refresh: 'M19 8a8 8 0 1 0 1 6M20 4v5h-5',
  window: 'M14 4h6v6M20 4l-8 8M18 14v6H4V6h6',
};
function svg(d, box) {
  const s = document.createElementNS('http://www.w3.org/2000/svg', 'svg');
  s.setAttribute('viewBox', box || '0 0 24 24'); s.setAttribute('aria-hidden', 'true');
  const p = document.createElementNS('http://www.w3.org/2000/svg', 'path');
  p.setAttribute('d', d); s.append(p);
  return s;
}
function icon(name) { const s = svg(ICONS[name]); s.setAttribute('class', 'i'); return s; }

// h builds an element; text always goes in as text, never as HTML (names come
// from folders and logs that a game can write).
function h(tag, props, ...kids) {
  const e = document.createElement(tag);
  for (const [k, v] of Object.entries(props || {})) {
    if (k.startsWith('on')) e.addEventListener(k.slice(2), v);
    else if (k === 'class') e.className = v;
    else if (k === 'style') e.style.cssText = v;
    else if (k in e && k !== 'list') e[k] = v;
    else e.setAttribute(k, v);
  }
  for (const c of kids.flat()) if (c != null && c !== false) e.append(c);
  return e;
}
function btn(label, run, cls, ic, props) {
  return h('button', {type: 'button', class: 'btn ' + (cls || ''), onclick: run, ...props}, ic ? icon(ic) : null, label);
}
const group = (...rows) => h('div', {class: 'group'}, ...rows);
const kv = (label, value) => h('div', {class: 'kv'}, h('span', {}, label), h('b', {}, value));
const banner = (kind, ic, title, text, ...extra) =>
  h('div', {class: 'banner ' + kind}, icon(ic), h('div', {class: 'grow'}, h('b', {}, title), h('span', {}, text), ...extra));
function row(title, text, right, props) {
  return h('div', {class: 'row' + (props && props.onclick ? ' click' : ''), ...props},
    props && props.lead, h('div', {class: 'grow'}, h('b', {}, title), text ? h('small', {}, text) : null), right);
}

let toastTimer = 0;
function toast(text, bad) {
  const t = document.getElementById('toast');
  t.textContent = text; t.hidden = false; t.className = bad ? 'bad' : '';
  clearTimeout(toastTimer);
  toastTimer = setTimeout(() => { t.hidden = true; }, bad ? 7000 : 2600);
}
const fail = e => toast(e.message || String(e), true);
const copy = text => call('copy', {text}).then(() => toast('Copied')).catch(fail);
const commandBox = line => h('div', {class: 'cmd'}, h('code', {}, line), btn('Copy', () => copy(line), 'primary', 'copy'));

const COLORS = ['#0a7aff', '#28b44b', '#a855e8', '#ff375f', '#ff9f0a', '#30a7c9', '#5e5ce6', '#c4704f'];
function color(name) {
  let n = 0;
  for (const c of name) n = (n * 31 + c.codePointAt(0)) >>> 0;
  return COLORS[n % COLORS.length];
}
function tile(i, big) {
  return h('span', {class: 'tile' + (big ? ' big' : ''), style: '--c:' + color(i.name), 'data-art': i.icon || ''},
    art(i.icon) || [...i.name.trim()][0]?.toUpperCase() || '?', i.running && !big ? h('i', {class: 'dot on'}) : null);
}

// Pictures come from the program, which only fetches them from Modrinth. Until
// one is there, its place shows a letter.
const pictures = new Map(); // address to data, or null while it is on its way
const queue = [];
let fetching = 0;
function art(address) {
  if (!address) return null;
  const have = pictures.get(address);
  if (have) return h('img', {src: have, alt: '', draggable: false});
  if (have === undefined) { pictures.set(address, null); queue.push(address); fetchArt(); }
  return null;
}
function fetchArt() {
  while (fetching < 6 && queue.length) {
    const address = queue.shift();
    fetching++;
    call('icon', {text: address}).then(data => {
      pictures.set(address, data);
      for (const t of document.querySelectorAll('[data-art]')) if (t.dataset.art === address) t.replaceChildren(art(address));
    }).catch(() => {}).finally(() => { fetching--; fetchArt(); });
  }
}

// ───────────── window buttons and theme ─────────────

// The program binds goWindow only when it has removed the native title bar.
const framed = typeof window.goWindow === 'function';
const windowDo = a => Promise.resolve(window.goWindow(a))
  .then(max => { if (typeof max === 'boolean') document.documentElement.classList.toggle('maximized', max); }).catch(() => {});

function buildWindowButtons() {
  if (!framed) return;
  document.documentElement.classList.add('framed');
  const light = (cls, label, d, what) => h('button', {type: 'button', class: cls, title: label, 'aria-label': label, onclick: () => windowDo(what)}, svg(d, '0 0 8 8'));
  const edge = (cls, what) => h('div', {class: 'edge ' + cls, onmousedown: e => { if (e.button === 0) windowDo(what); }});
  document.body.append(h('div', {class: 'lights'},
    light('close', 'Close', 'M1.5 1.5l5 5M6.5 1.5l-5 5', 'close'),
    light('min', 'Minimize', 'M1 4h6', 'minimize'),
    light('zoom', 'Maximize', 'M4 1v6M1 4h6', 'zoom')),
  edge('n', 'resize-top'), edge('nw', 'resize-topleft'), edge('ne', 'resize-topright'));
  // empty parts of the top strip move the window, as a title bar would
  document.addEventListener('mousedown', e => {
    if (e.button !== 0 || e.clientY > 54 || e.target.closest('button,input,select,a,dialog,.edge')) return;
    if (e.detail === 2) windowDo('zoom'); else windowDo('drag');
  });
}

const light = window.matchMedia('(prefers-color-scheme: light)');
function applyTheme() { document.documentElement.dataset.mode = light.matches ? 'light' : 'dark'; }
light.addEventListener('change', applyTheme);
applyTheme();

// ───────────── the app ─────────────

let S = null;
let view = 'home', selected = '', tab = 'content', query = '';
let rules = null;      // {name, text} of the last dry run
let log = null;        // {name, text} of the last game log
let report = '';       // diagnostics text
let shown = '';        // what is on screen, so an unchanged state is not redrawn

const ADVANCED = ['history', 'selftest', 'diagnostics']; // opened from Settings
const running = () => S.launches.filter(l => l.running);
const instance = () => S.instances.find(i => i.name === selected);
const versions = i => [i.minecraft || '', i.loader && i.loader !== 'Vanilla' ? i.loader : ''].filter(Boolean).join(' · ') || 'Version unknown';
const busy = i => i.job && !i.job.error;
const count = n => n >= 1e6 ? (n / 1e6).toFixed(1) + 'M' : n >= 1e3 ? Math.round(n / 1e3) + 'K' : String(n);
const plural = (n, one, many) => n + ' ' + (n === 1 ? one : many || one + 's');

function redraw() { shown = ''; render(); }

function go(v, name, t) {
  view = v; selected = name || ''; rules = log = null; tab = t || 'content';
  if (v === 'instance') loadContent();
  if (v === 'packs' || v === 'add') openBrowse(v === 'packs' ? 'modpack' : t || 'mod');
  redraw();
  document.getElementById('view').scrollTop = 0;
  if (v === 'diagnostics') call('diagnostics').then(text => { report = text; redraw(); }).catch(fail);
}

function buildShell() {
  const search = h('input', {type: 'search', placeholder: 'Search instances', 'aria-label': 'Search instances',
    oninput: e => { query = e.target.value.toLowerCase(); drawSide(); }});
  const add = btn('', newDialog, 'quiet round', 'plus', {title: 'New instance', 'aria-label': 'New instance'});
  $app.replaceChildren(
    h('aside', {id: 'side'},
      h('div', {class: 'brand'}, h('img', {src: LOGO, alt: ''}), h('b', {}, 'HeroContainer'), h('span', {class: 'ver'}, S.version)),
      h('div', {class: 'search'}, icon('search'), search),
      h('nav', {id: 'nav'}),
      h('div', {class: 'sidehead'}, 'Instances', add),
      h('div', {id: 'list'}),
      h('div', {id: 'who'})),
    h('main', {}, h('div', {class: 'strip'}), h('div', {id: 'view'})));
}

function drawSide() {
  const nav = (id, label, ic) => h('button', {type: 'button', class: 'nav', 'aria-current': String(view === id || (id === 'settings' && ADVANCED.includes(view))), onclick: () => go(id)},
    icon(ic), label);
  document.getElementById('nav').replaceChildren(
    nav('home', 'Library', 'home'), nav('packs', 'Modpacks', 'box'), nav('settings', 'Settings', 'gear'), updateButton());
  const found = S.instances.filter(i => i.name.toLowerCase().includes(query));
  document.getElementById('list').replaceChildren(...(found.length ? found.map(i =>
    h('button', {type: 'button', class: 'item', 'aria-current': String((view === 'instance' || view === 'add') && selected === i.name), onclick: () => go('instance', i.name)},
      tile(i), h('div', {class: 'who'}, h('b', {}, i.name), h('small', {}, busy(i) ? i.job.stage + '…' : versions(i) + (i.modrinth ? ' · Modrinth App' : ''))))) :
    [h('div', {class: 'none'}, S.instances.length ? 'No match' : 'No instances yet')]));
  document.getElementById('who').replaceChildren(
    h('button', {type: 'button', class: 'item account', onclick: () => accountDialog()},
      face(S.account),
      h('div', {class: 'who'}, h('b', {}, S.account || 'No account'), h('small', {}, accountText()))));
}

function render() {
  if (!S) return;
  if (!document.getElementById('side')) buildShell();
  if ((view === 'instance' || view === 'add') && !instance()) view = 'home';
  const now = JSON.stringify([view, selected, tab, S, rules, log, report, browse.stamp, held.stamp]);
  if (now === shown) return;
  // never pull a field away from someone using it
  const active = document.activeElement;
  if (shown && active?.matches('#view input[type=text], #view select')) return;
  shown = now;
  drawSide();
  const v = document.getElementById('view');
  const top = v.scrollTop;
  v.replaceChildren(...alerts(), ...pages[view]().filter(Boolean));
  v.scrollTop = top;
  if (active?.isConnected && active !== document.activeElement && active.matches('#view input')) active.focus();
}

function alerts() {
  const out = [];
  if (S.unprotected.length) out.push(banner('bad', 'warn', 'A game started WITHOUT the sandbox',
    `${S.unprotected.join(', ')}: close it now, then check the Wrapper hook in Modrinth App (Settings shows how).`));
  if (S.problem) out.push(banner('warn', 'warn', 'Something needs attention', S.problem));
  if (!S.wrapperFound) out.push(banner('bad', 'warn', 'Part of HeroContainer is missing', 'Run the installer again.'));
  return out;
}

const mb = n => Math.round(n / 1e6);
function progress(j, key) {
  if (j.error) return banner('bad', 'warn', 'That did not work', j.error, h('div', {class: 'actions'},
    j.forge ? btn('Open Forge’s page', () => call('page', {kind: 'forge', minecraft: j.forge}).catch(fail), 'primary', 'window') : null,
    btn('Dismiss', () => call('cancel', {instance: key}).then(refresh).catch(fail))));
  const known = j.total > 0;
  const part = known ? Math.min(100, Math.floor(100 * j.done / j.total)) : 0;
  return h('div', {class: 'banner work'}, h('div', {class: 'grow'},
    h('div', {class: 'line'}, h('b', {}, j.title + ' · ' + j.stage), h('span', {}, !known ? '' : j.total > 2e7 ? `${mb(j.done)} of ${mb(j.total)} MB` : part + ' %')),
    h('div', {class: 'bar' + (known ? '' : ' unknown'), role: 'progressbar', 'aria-label': j.stage, 'aria-valuenow': String(part)}, h('i', {style: 'width:' + part + '%'}))),
  btn('Cancel', () => call('cancel', {instance: key}).then(refresh).catch(fail)));
}

// Without a confirmed owner there is nothing to start: show how to confirm.
const play = i => {
  if (canPlay()) return call('play', {instance: i.name}).then(refresh).catch(fail);
  return accountDialog({confirm: true});
};
const stopGame = l => call('stop', {identity: l.identity}).then(() => toast('Asked the game to stop')).catch(fail);

function playButton(i, big) {
  if (i.running) return btn(big ? 'Stop game' : 'Stop', () => stopGame(i.last), 'danger' + (big ? ' big' : ''), 'stop');
  if (i.modrinth) return btn('Play in Modrinth', () => call('openModrinth').then(() => toast('Press Play on “' + i.name + '” in Modrinth')).catch(fail), big ? 'big' : '', 'window');
  return btn('Play', () => play(i), big ? 'primary big' : 'tint', 'play', {disabled: !!busy(i)});
}

function subtitle(i) {
  const loader = i.loader && i.loader !== 'Vanilla' ? ` · ${i.loader} ${i.loaderVersion}` : '';
  return (i.minecraft ? 'Minecraft ' + i.minecraft : 'Version unknown') + loader.trimEnd() + (i.modrinth ? ' · Modrinth App' : i.pack ? ' · ' + i.pack : '');
}

function launchRow(l) {
  const state = l.running ? 'running ' + l.length : l.exit == null ? 'ended' : l.exit === 0 ? 'closed normally' : l.problem ? 'did not run' : 'exit code ' + l.exit;
  const text = l.problem || (l.verified ? 'Confirmed inside the sandbox' : 'Sandbox not confirmed');
  return row(l.instance, text, h('span', {class: 'when'}, l.started + ' · ' + state), {
    lead: h('i', {class: 'dot' + (l.running ? ' on' : '')}),
    onclick: S.instances.some(i => i.name === l.instance) ? () => go('instance', l.instance) : null,
  });
}

// ───────────── dialogs ─────────────

function dialog(title, ...kids) {
  const note = h('p', {class: 'formerror', role: 'alert', hidden: true});
  const d = h('dialog', {'aria-label': title}, h('h1', {}, title), ...kids.flat(), note);
  d.addEventListener('close', () => d.remove());
  d.problem = e => { note.textContent = e ? e.message : ''; note.hidden = !e; };
  document.body.append(d);
  d.showModal();
  return d;
}
const field = (label, control) => h('label', {class: 'field'}, h('span', {}, label), control);
function options(select, list) { select.replaceChildren(...list.map(([value, label]) => h('option', {value}, label))); }

function newDialog() {
  const name = h('input', {type: 'text', maxLength: 60, spellcheck: false, placeholder: 'Chosen for you'});
  const mc = h('select', {disabled: true}), loader = h('select', {disabled: true});
  const snapshots = h('input', {type: 'checkbox', class: 'switch'});
  const loaders = ['Fabric', 'NeoForge', 'Forge', 'Quilt', 'Vanilla'];
  let picked = 'Fabric', all = [], turn = 0;
  const chips = h('div', {class: 'tabs', role: 'group', 'aria-label': 'Mod loader'});
  const hint = h('p', {class: 'note'});
  const create = btn('Create', () => {
    create.disabled = true; d.problem(null);
    call('create', {text: name.value, minecraft: mc.value, loader: picked, loaderVersion: picked === 'Vanilla' ? '' : loader.value})
      .then(async n => { d.close(); await refresh(); go('instance', n); }).catch(e => { d.problem(e); create.disabled = false; });
  }, 'primary big', null, {disabled: true});
  const drawChips = () => chips.replaceChildren(...loaders.map(l => h('button', {type: 'button', 'aria-pressed': String(l === picked), onclick: () => { picked = l; drawChips(); loadLoaders(); }}, l)));
  const loadLoaders = () => {
    const mine = ++turn;
    d?.problem(null);
    loaderField.hidden = picked === 'Vanilla';
    hint.textContent = picked === 'Vanilla' ? 'The plain game. It cannot load mods.' :
      picked === 'Forge' ? 'Forge asks launchers not to download it for you. You get its installer from their site; this instance will show how.' : '';
    hint.hidden = !hint.textContent;
    if (!mc.value) return;
    create.disabled = loader.disabled = picked !== 'Vanilla';
    if (picked === 'Vanilla') return;
    options(loader, [['', 'Loading…']]);
    call('loaderVersions', {loader: picked, minecraft: mc.value}).then(v => {
      if (mine !== turn) return;
      options(loader, v.length ? v.map((x, n) => [x, n ? x : x + ' (recommended)']) : [['', `Not available for ${mc.value}`]]);
      create.disabled = loader.disabled = !v.length;
    }).catch(e => { if (mine === turn) { options(loader, [['', 'Not loaded']]); d.problem(e); } });
  };
  const drawVersions = () => {
    const keep = mc.value;
    options(mc, all.filter(r => r.type === 'release' || (snapshots.checked && r.type === 'snapshot')).map(r => [r.id, r.id]));
    if ([...mc.options].some(o => o.value === keep)) mc.value = keep;
    loadLoaders();
  };
  mc.addEventListener('change', loadLoaders);
  snapshots.addEventListener('change', drawVersions);
  const loaderField = field('Loader version', loader);
  let d;
  drawChips();
  d = dialog('New instance', field('Name', name),
    h('div', {class: 'field'}, h('span', {}, 'Mod loader'), chips), hint,
    field('Minecraft', mc), loaderField,
    h('label', {class: 'field'}, h('span', {}, 'Show snapshots'), h('div', {}, snapshots)),
    h('div', {class: 'actions end'}, btn('Cancel', () => d.close(), 'big'), create));
  options(mc, [['', 'Loading…']]);
  call('releases').then(r => { all = r; mc.disabled = false; drawVersions(); }).catch(e => { options(mc, [['', 'Not loaded']]); d.problem(e); });
}

// importDialog lists Modrinth App's instances to copy. only preselects one.
function importDialog(only) {
  const body = h('div', {class: 'stack'}, h('div', {class: 'actions'}, h('span', {class: 'spin'}), h('span', {class: 'sub'}, 'Looking for your instances…')));
  const chosen = new Map(); // name to {name, minecraft, loader}
  const go1 = btn('Import', () => {
    go1.disabled = true; d.problem(null);
    call('import', {import: [...chosen.values()]}).then(async () => { d.close(); go('home'); await refresh(); }).catch(e => { d.problem(e); count1(); });
  }, 'primary big', null, {disabled: true});
  const count1 = () => {
    const list = [...chosen.values()];
    go1.textContent = list.length > 1 ? `Import ${list.length}` : 'Import';
    go1.disabled = !list.length || list.some(x => !x.minecraft || !x.loader);
  };
  const d = dialog('Import from Modrinth App', body, h('div', {class: 'actions end'}, btn('Cancel', () => d.close(), 'big'), go1));
  let releases = null;
  const known = f => f.minecraft && f.loader;

  const line = f => {
    const pick = {name: f.name, minecraft: f.minecraft, loader: f.loader};
    const ask = h('div', {class: 'ask', hidden: true});
    if (!known(f)) {
      const mc = h('select', {'aria-label': 'Minecraft version of ' + f.name, onchange: e => { pick.minecraft = e.target.value; count1(); }});
      const loader = h('select', {'aria-label': 'Mod loader of ' + f.name, onchange: e => { pick.loader = e.target.value; count1(); }});
      options(mc, [['', 'Minecraft version']]);
      options(loader, [['', 'Mod loader'], ...['Fabric', 'NeoForge', 'Forge', 'Quilt', 'Vanilla'].map(l => [l, l])]);
      loader.value = f.loader;
      releases ??= call('releases').catch(e => { d.problem(e); return []; });
      releases.then(r => { options(mc, [['', 'Minecraft version'], ...r.filter(x => x.type === 'release').map(x => [x.id, x.id])]); mc.value = f.minecraft; });
      ask.append(mc, loader);
    }
    const box = h('input', {type: 'checkbox', class: 'check', 'aria-label': 'Import ' + f.name, onchange: () => {
      if (box.checked) chosen.set(f.name, pick); else chosen.delete(f.name);
      ask.hidden = !box.checked || known(f);
      count1();
    }});
    box.checked = only ? f.name === only : !f.imported && !!known(f);
    if (box.checked) { chosen.set(f.name, pick); ask.hidden = !!known(f); }
    const facts = [known(f) ? versions(f) : 'Version not known, choose it', f.mods ? plural(f.mods, 'mod') : '', f.worlds ? plural(f.worlds, 'world') : ''].filter(Boolean).join(' · ');
    return h('label', {class: 'row pick'}, box, tile({name: f.name}), h('div', {class: 'grow'}, h('b', {}, f.name), h('small', {}, facts), ask),
      f.imported ? h('span', {class: 'when'}, 'Already imported') : null);
  };

  const load = () => call('importable').then(({folder, list}) => {
    chosen.clear();
    const path = h('input', {type: 'text', value: folder, spellcheck: false, 'aria-label': 'Modrinth App’s profiles folder'});
    const look = () => { d.problem(null); call('importFolder', {text: path.value}).then(load).catch(d.problem); };
    path.addEventListener('keydown', e => { if (e.key === 'Enter') look(); });
    const where = h('div', {class: 'actions wide'}, path, btn('Look there', look));
    body.replaceChildren(...(list.length ? [
      h('p', {class: 'sub'}, 'Worlds, mods and settings are copied. Modrinth App keeps the originals.'),
      h('div', {class: 'group picks'}, ...list.map(line)),
      h('details', {}, h('summary', {}, 'Not the right folder?'), where),
    ] : [
      h('p', {class: 'sub'}, 'No instances were found here. If you moved Modrinth App’s data, enter its “profiles” folder.'), where,
    ]));
    count1();
  }).catch(e => { body.replaceChildren(); d.problem(e); });
  load();
}

function deleteDialog(i) {
  const worlds = i.worlds ? `its ${plural(i.worlds, 'world')}` : 'its settings';
  const d = dialog(`Delete “${i.name}”?`,
    h('p', {class: 'sub'}, `This deletes the instance with ${worlds}, mods and screenshots. It cannot be undone.`),
    h('div', {class: 'actions end'}, btn('Keep it', () => d.close(), 'big'),
      btn('Delete', () => call('delete', {instance: i.name}).then(() => { d.close(); go('home'); refresh(); }).catch(d.problem), 'danger big', 'trash')));
}

function updateButton() {
  const u = S.update;
  return h('button', {type: 'button', class: 'nav', onclick: updateDialog}, icon('refresh'), 'Update',
    u?.available ? h('span', {class: 'badge'}, u.latest) : null);
}
let updateOpen = null; // the dialog, while it is open
function updateDialog() {
  const body = h('div', {class: 'stack'});
  const d = dialog('Update HeroContainer', body);
  let last = '', starting = false;
  const check = () => { d.problem(null); call('checkUpdate').then(refresh).catch(e => { d.problem(e); refresh(); }); refresh(); };
  const install = () => {
    d.problem(null); starting = true; updateOpen();
    call('applyUpdate').then(() => call('close')).catch(e => { starting = false; updateOpen(); d.problem(e); });
  };
  updateOpen = () => {
    const u = S.update;
    const now = JSON.stringify([u, starting]);
    if (now === last) return;
    last = now;
    const text = !u ? 'This copy cannot check for updates.' : u.busy ? 'Looking for a new version…' :
      u.available ? `Version ${u.latest} is available.` : u.error ? u.error : u.checked ? 'You have the newest version.' : 'Not checked yet.';
    body.replaceChildren(
      group(row('HeroContainer ' + S.version, text, u?.available ? h('span', {class: 'badge'}, u.latest) : null)),
      h('p', {class: 'sub'}, 'Updating opens a console window that downloads the newest code, builds it and installs it. HeroContainer closes and opens again when it is done. It needs Git and Go.'),
      h('div', {class: 'actions end'}, btn('Close', () => d.close(), 'big'),
        btn('Check again', check, 'big', null, {disabled: !u || u.busy || starting}),
        u?.available ? btn(starting ? 'Starting…' : 'Update now', install, 'primary big', 'down', {disabled: starting}) : null));
  };
  d.addEventListener('close', () => { updateOpen = null; });
  updateOpen();
  if (S.update && !S.update.busy) check();
}

function accountKind(kind) {
  if (kind === 'microsoft') return 'Microsoft account';
  if (kind === 'owner') return 'Confirmed owner · singleplayer';
  return S.owns ? 'Offline name · singleplayer' : 'Offline name · needs a confirmed owner';
}
const accountText = () => S.account ? accountKind(S.accountKind) : 'Add an account to play';
const canPlay = () => S.accountKind === 'microsoft' || S.accountKind === 'owner' || S.accountKind === 'offline' && S.owns;
const face = name => h('span', {class: 'tile face'}, name ? [...name][0].toUpperCase() : icon('user'));
let accountOpen = null; // the dialog, while it is open
function accountDialog(open) {
  const body = h('div', {class: 'stack'});
  const d = dialog('Accounts', body, h('div', {class: 'actions end'}, btn('Close', () => d.close(), 'big')));
  // Made once, so that redrawing keeps what was typed and what is unfolded.
  const name = h('input', {type: 'text', maxLength: 16, placeholder: 'Player name', spellcheck: false, 'aria-label': 'Offline player name'});
  const add = () => {
    d.problem(null);
    call('addOffline', {text: name.value}).then(() => { name.value = ''; name.blur(); return refresh(); }).catch(d.problem);
  };
  name.addEventListener('keydown', e => { if (e.key === 'Enter') add(); });
  const offline = h('div', {class: 'stack gap'},
    h('h2', {}, 'Add an offline name'),
    h('div', {class: 'actions wide'}, name, btn('Add', add, '', 'plus')));
  const id = h('input', {type: 'text', placeholder: 'Application (client) ID', spellcheck: false, 'aria-label': 'Application ID'});
  const parts = {name, offline, id, wantsConfirm: !!open?.confirm};
  let last = '';
  accountOpen = () => {
    const now = JSON.stringify([S.accounts, S.owns, S.clientId, S.login, S.problem]);
    if (now === last || body.contains(document.activeElement) && document.activeElement === id) return;
    last = now;
    const typing = document.activeElement === name;
    body.replaceChildren(...accountBody(d, parts).filter(Boolean));
    if (typing) name.focus();
  };
  d.addEventListener('close', () => { accountOpen = null; });
  accountOpen();
}

function accountRow(d, a) {
  const run = (method) => () => { d.problem(null); call(method, {text: a.id}).then(refresh).catch(d.problem); };
  return h('div', {class: 'row'}, face(a.name),
    h('div', {class: 'grow'}, h('b', {}, a.name), h('small', {}, accountKind(a.kind))),
    a.selected ? h('span', {class: 'inuse'}, icon('check'), 'In use') : btn('Use', run('useAccount')),
    btn('', run('removeAccount'), 'quiet round', 'trash', {title: 'Remove', 'aria-label': 'Remove ' + a.name}));
}

function accountBody(d, parts) {
  const L = S.login;
  if (L.code) return [
    h('p', {class: 'sub'}, 'Type this code on Microsoft’s page and sign in there. This window notices when you are done.'),
    h('div', {class: 'code'}, L.code),
    h('div', {class: 'actions'}, btn('Copy code and open the page', () => call('copy', {text: L.code}).then(() => call('page', {kind: 'login'})).catch(d.problem), 'primary big', 'window'),
      btn('Cancel', () => call('signInCancel').then(refresh).catch(d.problem), 'big'))];
  if (L.busy) return [h('div', {class: 'actions'}, h('span', {class: 'spin'}), h('span', {class: 'sub'}, 'Asking Microsoft for a code…'))];

  const {id} = parts;
  id.value = S.clientId;
  const save = () => { d.problem(null); id.blur(); call('clientId', {text: id.value}).then(() => { toast('Saved'); refresh(); }).catch(d.problem); };
  const signIn = () => { d.problem(null); call('signIn').then(refresh).catch(d.problem); };
  const setup = h('details', {open: !!L.error || !S.clientId && parts.wantsSetup},
    h('summary', {}, S.clientId ? 'Change the application ID' : 'Set up Microsoft sign-in'),
    h('div', {class: 'stack gap'},
      h('p', {class: 'sub'}, 'Register an application at Microsoft (personal accounts only, public client flows allowed), ask Mojang to approve it, then paste its ID.'),
      h('div', {class: 'actions'}, btn('Microsoft Entra', () => call('page', {kind: 'azure'}).catch(d.problem), '', 'window'), btn('Mojang’s form', () => call('page', {kind: 'approval'}).catch(d.problem), '', 'window')),
      h('div', {class: 'actions wide'}, id, btn('Save', save))));
  setup.addEventListener('toggle', () => { parts.wantsSetup = setup.open; });

  const confirm = S.owns ? null : h('details', {open: parts.wantsConfirm}, h('summary', {}, 'Confirm that you own Minecraft with Modrinth App'),
    group(h('ol', {class: 'steps'},
      h('li', {}, h('div', {}, h('b', {}, 'Copy this line'), commandBox(S.wrapperLine))),
      h('li', {}, h('div', {}, h('b', {}, 'Paste it into Modrinth App'), h('div', {class: 'sub'}, 'Settings → Instance defaults → Wrapper hook. Skip this if it is there already.'))),
      h('li', {}, h('div', {}, h('b', {}, 'Press Play there once'), h('div', {class: 'sub'}, 'Your name then appears in this list. Your login is not stored.'),
        h('div', {class: 'actions'}, btn('Open Modrinth App', () => call('openModrinth').catch(d.problem), '', 'window'))))))); 
  confirm?.addEventListener('toggle', () => { parts.wantsConfirm = confirm.open; });

  return [
    L.error ? banner('bad', 'warn', 'Not signed in', L.error) : null,
    S.accounts.length ? group(...S.accounts.map(a => accountRow(d, a))) :
      h('p', {class: 'sub'}, 'No accounts yet. Add one to play.'),
    S.accounts.length ? null : btn('Forget saved accounts', () => call('forgetAccounts').then(refresh).catch(d.problem), 'quiet', 'trash', {hidden: !S.problem}),
    S.owns ? null : h('p', {class: 'note'}, 'To play, HeroContainer has to know that you own Minecraft: sign in with Microsoft, or confirm it once below.'),
    parts.offline,
    h('h2', {}, 'Add a Microsoft account'),
    S.clientId ? h('div', {class: 'actions'}, btn('Sign in with Microsoft', signIn, 'primary big', 'user')) :
      h('p', {class: 'sub'}, 'Needed for online servers. It takes an application ID of your own, approved by Mojang.'),
    setup,
    confirm,
    h('p', {class: 'note'}, 'Mods run in the same program as the game, so a bad mod can read the session it plays with. Only add mods you trust.')];
}

// ───────────── finding mods and modpacks ─────────────

const KINDS = {mod: 'Mods', resourcepack: 'Resource packs', shader: 'Shaders'};
const ONE = {mod: 'mod', resourcepack: 'resource pack', shader: 'shader'};
const browse = {kind: '', text: '', sort: 'relevance', offset: 0, hits: [], total: 0, loading: false, error: '', stamp: 0, turn: 0, adding: new Set()};
let typing = 0;
const searchBox = h('input', {type: 'search', 'aria-label': 'Search Modrinth', oninput: e => {
  browse.text = e.target.value; browse.offset = 0;
  clearTimeout(typing); typing = setTimeout(search, 350);
}});

function openBrowse(kind) {
  Object.assign(browse, {kind, text: '', offset: 0, hits: [], total: 0});
  searchBox.value = '';
  searchBox.placeholder = kind === 'modpack' ? 'Search modpacks on Modrinth' : `Search ${KINDS[kind].toLowerCase()} on Modrinth`;
  search();
}

function search() {
  const mine = ++browse.turn;
  browse.loading = true; browse.error = ''; browse.stamp++; render();
  call('search', {kind: browse.kind, text: browse.text, sort: browse.sort, offset: browse.offset, instance: selected}).then(p => {
    if (mine !== browse.turn) return;
    browse.hits = p.hits || []; browse.total = p.total_hits;
  }).catch(e => { if (mine === browse.turn) { browse.hits = []; browse.total = 0; browse.error = e.message; } })
    .finally(() => { if (mine === browse.turn) { browse.loading = false; browse.stamp++; render(); } });
}

function addHit(hit) {
  const kind = browse.kind, name = selected;
  if (kind === 'modpack') {
    call('add', {kind, project: hit.project_id, text: hit.title}).then(refresh).catch(fail);
    return;
  }
  browse.adding.add(hit.project_id); browse.stamp++; render();
  call('add', {kind, project: hit.project_id, instance: name}).then(r => {
    const more = r.added.length - 1;
    toast(r.note ? r.note : 'Added ' + r.added[0] + (more > 0 ? ` and ${plural(more, 'mod')} it needs` : ''), !!r.note);
  }).catch(fail).finally(() => { browse.adding.delete(hit.project_id); browse.stamp++; loadContent(); });
}

function hitRow(hit) {
  const pack = browse.kind === 'modpack';
  const have = !pack && held.items.some(i => i.project === hit.project_id);
  const adding = pack ? S.adding.some(j => j.name === 'pack:' + hit.project_id && !j.error) : browse.adding.has(hit.project_id);
  return h('div', {class: 'row hit'}, tile({name: hit.title, icon: hit.icon_url}),
    h('div', {class: 'grow'}, h('b', {}, hit.title, h('span', {class: 'by'}, ' by ' + hit.author)), h('small', {}, hit.description)),
    h('span', {class: 'when', title: 'Downloads'}, '↓ ' + count(hit.downloads)),
    btn('', () => call('page', {kind: 'project', project: hit.slug}).catch(fail), 'quiet round', 'window', {title: 'Open on Modrinth', 'aria-label': `Open ${hit.title} on Modrinth`}),
    have ? h('span', {class: 'chip PASS'}, 'ADDED') :
      btn(adding ? 'Adding…' : pack ? 'Install' : 'Add', () => addHit(hit), 'tint', null, {disabled: adding, 'aria-label': `Add ${hit.title}`}));
}

function browseList() {
  const sort = h('select', {'aria-label': 'Sort by', onchange: e => { browse.sort = e.target.value; browse.offset = 0; e.target.blur(); search(); }});
  options(sort, [['relevance', 'Best match'], ['downloads', 'Most downloads'], ['follows', 'Most followed'], ['updated', 'Recently updated'], ['newest', 'Newest']]);
  sort.value = browse.sort;
  const page = Math.floor(browse.offset / 20) + 1, last = Math.max(1, Math.ceil(browse.total / 20));
  const turnTo = n => { browse.offset = (n - 1) * 20; search(); document.getElementById('view').scrollTop = 0; };
  return [
    h('div', {class: 'find'}, h('div', {class: 'search'}, icon('search'), searchBox), sort),
    browse.error ? banner('warn', 'warn', 'Nothing to show', browse.error) : null,
    browse.hits.length ? h('div', {class: 'group' + (browse.loading ? ' stale' : '')}, ...browse.hits.map(hitRow)) :
      browse.loading ? h('div', {class: 'empty'}, h('span', {class: 'spin'})) :
        browse.error ? null : h('div', {class: 'empty'}, h('p', {class: 'sub'}, 'Nothing was found. Try other words.')),
    browse.total > 20 ? h('div', {class: 'actions pager'},
      btn('Previous', () => turnTo(page - 1), '', 'back', {disabled: page === 1}),
      h('span', {class: 'sub'}, `Page ${page} of ${count(last)}`),
      btn('Next', () => turnTo(page + 1), '', 'next', {disabled: page >= last})) : null,
  ];
}

// ───────────── what is in an instance ─────────────

const held = {name: '', items: [], updates: {}, kind: 'mod', loading: false, checking: false, stamp: 0};

function loadContent() {
  const i = S.instances.find(x => x.name === selected);
  if (held.name !== selected) Object.assign(held, {name: selected, items: [], updates: {}, kind: i && i.loader === 'Vanilla' ? 'resourcepack' : 'mod'});
  if (!i || i.modrinth) return;
  const name = selected;
  held.loading = true;
  call('content', {instance: name}).then(items => { if (held.name === name) held.items = items; })
    .catch(fail).finally(() => { if (held.name === name) { held.loading = false; held.stamp++; render(); } });
}
const change = (method, args) => call(method, {instance: held.name, ...args}).catch(fail).finally(loadContent);

function checkUpdates() {
  const name = held.name;
  held.checking = true; held.stamp++; render();
  call('updates', {instance: name}).then(u => {
    if (held.name !== name) return;
    held.updates = u;
    if (!Object.keys(u).length) toast('Everything is up to date');
  }).catch(fail).finally(() => { held.checking = false; held.stamp++; render(); });
}
function updateAll() {
  const name = held.name;
  held.checking = true; held.stamp++; render();
  call('update', {instance: name}).then(r => { if (held.name === name) held.updates = {}; toast('Updated ' + plural((r.added || []).length, 'file')); })
    .catch(fail).finally(() => { held.checking = false; held.stamp++; loadContent(); render(); });
}

function contentTab(i) {
  const list = held.items.filter(x => x.kind === held.kind);
  const locked = i.running || !!busy(i);
  const updates = Object.keys(held.updates).length;
  const noMods = i.loader === 'Vanilla' && held.kind === 'mod';
  return [
    h('div', {class: 'actions bar1'},
      btn('Add ' + KINDS[held.kind].toLowerCase(), () => go('add', i.name, held.kind), 'tint', 'plus', {disabled: noMods || locked}),
      list.length ? updates ? btn(held.checking ? 'Updating…' : `Update ${updates}`, updateAll, 'tint', 'refresh', {disabled: held.checking || locked}) :
        btn(held.checking ? 'Checking…' : 'Check for updates', checkUpdates, 'quiet', 'refresh', {disabled: held.checking}) : null,
      h('span', {class: 'sp'}),
      btn('', () => call('openContent', {instance: i.name, kind: held.kind}).catch(fail), 'quiet round', 'folder', {title: `Open the ${ONE[held.kind]} folder`, 'aria-label': `Open the ${ONE[held.kind]} folder`})),
    i.running ? h('p', {class: 'note'}, 'Close the game to change what is in it.') : null,
    noMods ? h('div', {class: 'empty'}, h('b', {}, 'This instance is plain Minecraft'), h('p', {class: 'sub'}, 'Mods need a loader. Create an instance with Fabric or NeoForge for them.')) :
      list.length ? group(...list.map(x => {
        const newer = held.updates[x.key];
        return h('div', {class: 'row' + (x.enabled ? '' : ' off')}, tile({name: x.title, icon: x.icon}),
          h('div', {class: 'grow'}, h('b', {}, x.title), h('small', {}, newer ? `${x.number} → ${newer}` : x.number || (x.project ? '' : 'Added by hand'))),
          btn('', () => change('remove', {key: x.key}), 'quiet round', 'trash', {title: 'Remove', 'aria-label': 'Remove ' + x.title, disabled: locked}),
          held.kind === 'shader' ? null : h('input', {type: 'checkbox', class: 'switch', checked: x.enabled, disabled: locked, 'aria-label': 'Use ' + x.title,
            onchange: e => change('enable', {key: x.key, value: e.target.checked})}));
      })) :
        h('div', {class: 'empty'}, held.loading ? h('span', {class: 'spin'}) : h('p', {class: 'sub'}, `No ${KINDS[held.kind].toLowerCase()} yet.`)),
  ];
}

const showEnd = () => { const v = document.getElementById('view'); v.scrollTop = v.scrollHeight; };
function showLog(i) {
  call('log', {instance: i.name}).then(text => { tab = 'settings'; log = {name: i.name, text}; rules = null; redraw(); showEnd(); }).catch(fail);
}

let loaderList = {key: '', list: []};
function settingsTab(i) {
  const l = i.last;
  const toggle = (key, title, text) => row(title, text, h('input', {type: 'checkbox', class: 'switch', checked: i.choices[key], 'aria-label': title,
    onchange: e => call('set', {instance: i.name, key, value: e.target.checked}).then(refresh).catch(fail)}));
  const memory = h('select', {'aria-label': 'Memory', onchange: e => { e.target.blur(); call('memory', {instance: i.name, number: +e.target.value}).then(refresh).catch(fail); }});
  const sizes = [2048, 3072, 4096, 6144, 8192, 10240, 12288, 16384];
  if (i.memory && !sizes.includes(i.memory)) sizes.unshift(i.memory);
  options(memory, sizes.map(n => [String(n), `${+(n / 1024).toFixed(1)} GB`]));
  memory.value = String(i.memory);
  const own = !i.modrinth, loads = own && i.loader !== 'Vanilla';
  const loader = h('select', {'aria-label': 'Loader version', disabled: i.running || !!busy(i),
    onchange: e => { e.target.blur(); call('loader', {instance: i.name, loaderVersion: e.target.value}).then(refresh).catch(fail); }});
  if (loads) {
    const key = i.loader + i.minecraft;
    if (loaderList.key !== key) {
      loaderList = {key, list: []};
      call('loaderVersions', {loader: i.loader, minecraft: i.minecraft}).then(v => { if (loaderList.key === key) { loaderList.list = v; redraw(); } }).catch(() => {});
    }
    const list = loaderList.list.includes(i.loaderVersion) ? loaderList.list : [i.loaderVersion, ...loaderList.list];
    options(loader, list.map(v => [v, v]));
    loader.value = i.loaderVersion;
  }
  return [
    own ? h('h2', {class: 'first'}, 'Game') : null,
    own ? group(row('Memory', 'How much the game may use. Big modpacks need 6 GB or more', memory),
      loads ? row(i.loader + ' version', 'Change it when a mod asks for a newer one', loader) : null) : null,
    h('h2', {class: own ? '' : 'first'}, i.own ? 'Permissions · this instance has its own' : 'Permissions · same as the defaults'),
    group(
      toggle('internet', 'Internet', 'Multiplayer, skins and online services'),
      toggle('lan', 'Local network', 'LAN games and devices at home'),
      toggle('clipboard', 'Clipboard', 'Copy and paste. Mods can read what you copy'),
      toggle('mouse', 'Mouse capture', 'Needed to look around'),
      row('Microphone and screen', 'Windows cannot block these for a game', h('span', {class: 'chip'}, 'OPEN'))),
    h('p', {class: 'note'}, 'Changes apply at the next launch.'),
    i.own ? h('div', {class: 'actions'}, btn('Use the defaults', () => call('reset', {instance: i.name}).then(refresh).catch(fail), 'quiet')) : null,
    h('h2', {}, 'More'),
    group(
      row('Sandbox rules', l?.verified ? 'Confirmed on ' + l.started : 'What the game may use', btn('Show', () => {
        toast('Checking the folders…');
        call('dryrun', {instance: i.name}).then(text => { rules = {name: i.name, text}; log = null; render(); showEnd(); }).catch(fail);
      })),
      own ? row('Last log', 'What the game printed', btn('Show', () => showLog(i))) : null,
      own ? row('Delete instance', i.worlds ? 'With its ' + plural(i.worlds, 'world') : 'With everything in it', btn('Delete…', () => deleteDialog(i), 'danger', null, {disabled: i.running || !!busy(i)})) : null),
    rules?.name === i.name ? h('h2', {}, 'Rules · nothing was started or changed') : null,
    rules?.name === i.name ? h('pre', {}, rules.text) : null,
    log?.name === i.name ? h('h2', {}, 'The end of the last log') : null,
    log?.name === i.name ? h('div', {class: 'actions'}, btn('Copy log', () => copy(log.text), '', 'copy')) : null,
    log?.name === i.name ? h('pre', {class: 'log'}, log.text || 'The log is empty.') : null,
  ];
}

function wrapperSteps() {
  return group(h('ol', {class: 'steps'},
    h('li', {}, h('div', {}, h('b', {}, 'Copy this line'), commandBox(S.wrapperLine))),
    h('li', {}, h('div', {}, h('b', {}, 'In Modrinth App: Settings → Instance defaults → Wrapper hook'),
      h('div', {class: 'sub'}, 'Paste it there once. An instance with its own custom launch hooks needs the line in its own settings. Keep Modrinth’s own sandbox off.')))));
}

const backToSettings = () => h('div', {class: 'crumb'}, btn('Settings', () => { settingsPage = 'advanced'; go('settings'); }, 'quiet', 'back'));
let settingsPage = 'general';

const pages = {
  home() {
    const now = S.instances.filter(i => i.running);
    return [
      h('div', {class: 'phead'}, h('div', {}, h('h1', {}, 'Library'),
        h('p', {class: 'sub'}, now.length ? 'Playing in the sandbox: ' + now.map(i => i.name).join(', ') : S.instances.length ? plural(S.instances.length, 'instance') : 'Minecraft and its mods, inside a sandbox.')),
      S.instances.length ? h('div', {class: 'actions tight'}, btn('Import', () => importDialog(), 'big', 'down'), btn('New instance', newDialog, 'primary big', 'plus')) : null),
      ...S.adding.map(j => progress(j, j.name)),
      S.instances.length ? h('div', {class: 'cards'}, ...S.instances.map(i => h('div', {class: 'card'},
        h('button', {type: 'button', class: 'open', onclick: () => go('instance', i.name), 'aria-label': 'Open ' + i.name},
          tile(i, true), h('b', {}, i.name), h('small', {}, busy(i) ? i.job.stage + '…' : i.job ? 'Needs attention' : versions(i))),
        playButton(i)))) :
        h('div', {class: 'empty big'}, h('img', {src: LOGO, alt: ''}), h('b', {}, 'Nothing here yet'),
          h('p', {class: 'sub'}, 'Make a new instance, bring your old ones, or install a modpack.'),
          h('div', {class: 'actions'}, btn('New instance', newDialog, 'primary big', 'plus'), btn('Import from Modrinth App', () => importDialog(), 'big', 'down'), btn('Browse modpacks', () => go('packs'), 'big', 'box'))),
    ];
  },

  packs() {
    return [h('h1', {}, 'Modpacks'), h('p', {class: 'sub'}, 'Each one becomes an instance of its own.'),
      ...S.adding.map(j => progress(j, j.name)), ...browseList()];
  },

  add() {
    const i = instance();
    return [
      h('div', {class: 'crumb'}, btn(i.name, () => go('instance', i.name), 'quiet', 'back')),
      h('h1', {}, 'Add ' + KINDS[browse.kind].toLowerCase()),
      h('p', {class: 'sub'}, `Only what fits ${versions(i)} is shown.` + (browse.kind === 'mod' ? ' Mods it needs are added too.' : '')),
      ...browseList()];
  },

  instance() {
    const i = instance();
    const l = i.last;
    const failed = !i.running && !i.job && l && ((l.problem && l.problem !== 'stopped by you') || (l.exit != null && l.exit !== 0 && !l.problem));
    if (i.modrinth) tab = 'settings';
    return [
      h('div', {class: 'dhead'}, tile(i, true), h('div', {class: 'grow'}, h('h1', {}, i.name), h('p', {class: 'sub'}, subtitle(i))),
        btn('', () => call('openInstance', {instance: i.name}).catch(fail), 'quiet round', 'folder', {title: 'Open folder', 'aria-label': 'Open folder'}), playButton(i, true)),
      i.job ? progress(i.job, i.name) : null,
      i.running ? banner('ok', 'shield', l.verified ? 'Running in the sandbox' : 'Starting', `${l.length} · Java process ${l.javaPid}`) : null,
      failed ? banner('warn', 'warn', l.problem ? 'The last launch had a problem' : 'The game ended with an error', l.problem || `Exit code ${l.exit}. The log usually names the mod that caused it.`,
        i.modrinth || l.problem ? null : h('div', {class: 'actions'}, btn('Show last log', () => showLog(i), '', 'list'))) : null,
      i.modrinth ? banner('', 'box', 'This instance belongs to Modrinth App', 'Import it to play it without Modrinth. The original stays as it is.',
        h('div', {class: 'actions'}, btn('Import…', () => importDialog(i.name), '', 'down'))) :
        h('div', {class: 'tabs wide', role: 'group', 'aria-label': 'Page'}, ...Object.entries({...KINDS, settings: 'Settings'}).map(([id, label]) => {
          const n = held.items.filter(x => x.kind === id).length;
          const on = id === 'settings' ? tab === 'settings' : tab !== 'settings' && held.kind === id;
          return h('button', {type: 'button', 'aria-pressed': String(on), onclick: () => {
            tab = id === 'settings' ? id : 'content';
            if (id !== 'settings') held.kind = id;
            held.stamp++; render();
          }}, label, n ? h('span', {class: 'num'}, String(n)) : null);
        })),
      ...(tab === 'settings' ? settingsTab(i) : contentTab(i)),
    ];
  },

  history() {
    const now = running();
    return [
      backToSettings(),
      h('h1', {}, 'Launches'),
      h('p', {class: 'sub'}, now.length ? 'Games inside the sandbox right now.' : 'No game is running in the sandbox.'),
      now.length ? h('h2', {}, 'Now') : null,
      now.length ? group(...now.map(l => row(l.instance, `${l.verified ? 'Confirmed inside the sandbox' : 'Starting'} · Java process ${l.javaPid} · ${l.length}`,
        btn('Stop', () => stopGame(l), 'danger', 'stop'), {lead: h('i', {class: 'dot on'})}))) : null,
      S.launches.length > now.length ? h('h2', {}, 'Earlier') : null,
      S.launches.length > now.length ? group(...S.launches.filter(l => !l.running).map(launchRow)) : null,
      S.leftovers ? h('h2', {}, 'Cleanup') : null,
      S.leftovers ? group(row('Permissions left behind', `${S.leftovers} game(s) ended without cleaning up`,
        btn('Clean up', () => call('cleanup').then(n => { toast(`Cleaned up ${n} game(s)`); refresh(); }).catch(fail), 'primary'))) : null,
    ];
  },

  selftest() {
    const t = S.test;
    return [
      backToSettings(),
      h('h1', {}, 'Self-test'),
      h('p', {class: 'sub'}, 'Tries to break out of the sandbox and checks that it fails.'),
      t.running ? banner('warn', 'shield', 'Testing… this takes a minute', 'When a small window opens, click inside it. Temporary drive letters appear in Explorer.') :
        t.error ? banner('bad', 'warn', 'The test could not run', t.error) :
        t.summary ? banner(t.ok ? 'ok' : 'bad', t.ok ? 'shield' : 'warn', t.ok ? 'The sandbox holds' : 'Some checks failed', t.summary + ' · ' + t.at) : null,
      h('div', {class: 'actions'}, btn(t.summary ? 'Run again' : 'Run self-test', () => call('selftest').then(refresh).catch(fail), 'primary big', 'shield', {disabled: t.running}),
        t.running ? h('span', {class: 'spin'}) : null),
      h('p', {class: 'note'}, 'It records half a second from the microphone, takes a tiny picture of the screen and presses F23 and F24, to see whether a mod could. Nothing is saved. The secrets it goes after are fake files it makes itself.'),
      t.results?.length ? h('h2', {}, 'Results') : null,
      t.results?.length ? group(...t.results.map(r => row(r.title, r.detail, h('span', {class: 'chip ' + r.status}, r.status)))) : null,
    ];
  },

  settings() {
    const toggle = (key, title, text) => row(title, text, h('input', {type: 'checkbox', class: 'switch', checked: S.defaults[key], 'aria-label': title,
      onchange: e => call('set', {instance: '', key, value: e.target.checked}).then(refresh).catch(fail)}));
    const folder = h('input', {type: 'text', value: S.profilesSet, placeholder: S.profiles, spellcheck: false, 'aria-label': 'Modrinth App’s instances folder'});
    const save = () => call('profiles', {text: folder.value}).then(() => { folder.blur(); toast('Saved'); refresh(); }).catch(fail);
    folder.addEventListener('keydown', e => { if (e.key === 'Enter') save(); });
    const link = (title, text, to, extra) => row(title, text, extra || icon('next'), {onclick: () => go(to)});
    const parts = {
      general: () => [
        h('h2', {class: 'first'}, 'Account'),
        group(row(S.account || 'No account', accountText(), btn('Manage', () => accountDialog()))),
        h('h2', {}, 'Instances'),
        group(row('Import from Modrinth App', 'Copies your instances with their worlds, mods and settings', btn('Import…', () => importDialog()))),
      ],
      permissions: () => [
        h('p', {class: 'sub lead'}, 'For every instance that has no permissions of its own.'),
        group(
          toggle('internet', 'Internet', 'Multiplayer, skins and online services'),
          toggle('lan', 'Local network', 'LAN games and devices at home'),
          toggle('clipboard', 'Clipboard', 'Copy and paste. Mods can read what you copy'),
          toggle('mouse', 'Mouse capture', 'Needed to look around'),
          row('Microphone and screen', 'Windows cannot block these for a game', h('span', {class: 'chip'}, 'OPEN'))),
      ],
      advanced: () => [
        group(
          link('Launches', S.leftovers ? 'Something was left behind and can be cleaned up' : running().length ? plural(running().length, 'game') + ' running' : 'Earlier games and how they ended', 'history'),
          link('Self-test', 'Checks that the sandbox holds on this PC', 'selftest'),
          link('Diagnostics', 'A report to copy when something fails', 'diagnostics'),
          row('Data folder', S.dataDir, btn('Open', () => call('openData').catch(fail)))),
        h('h2', {}, 'Modrinth App'),
        group(row('Show its instances here', 'Only to keep playing them from Modrinth App', h('input', {type: 'checkbox', class: 'switch', checked: S.showModrinth, 'aria-label': 'Show Modrinth App’s instances',
          onchange: e => call('showModrinth', {value: e.target.checked}).then(refresh).catch(fail)}))),
        S.showModrinth ? h('p', {class: 'note'}, 'To put games that Modrinth App starts in the sandbox too:') : null,
        S.showModrinth ? h('div', {class: 'gap'}, wrapperSteps()) : null,
        S.showModrinth ? h('p', {class: 'note'}, 'Its instances folder, only if you moved it:') : null,
        S.showModrinth ? h('div', {class: 'actions wide gap'}, folder, btn('Save', save)) : null,
      ],
    };
    return [
      h('h1', {}, 'Settings'),
      h('div', {class: 'tabs wide', role: 'group', 'aria-label': 'Settings'}, ...[['general', 'General'], ['permissions', 'Permissions'], ['advanced', 'Advanced']].map(([id, label]) =>
        h('button', {type: 'button', 'aria-pressed': String(settingsPage === id), onclick: () => { settingsPage = id; redraw(); }}, label))),
      ...parts[settingsPage](),
    ];
  },

  diagnostics() {
    return [
      backToSettings(),
      h('h1', {}, 'Diagnostics'),
      h('p', {class: 'sub'}, 'For finding problems. No tokens or account names, but folder paths do show your Windows user name.'),
      h('div', {class: 'actions', style: 'margin:16px 0'}, btn('Copy', () => copy(report), 'primary', 'copy'),
        btn('Refresh', () => go('diagnostics'))),
      h('pre', {}, report || 'Collecting…'),
    ];
  },
};

let refreshing = null;
function refresh() {
  refreshing ??= (async () => {
    try { S = await call('state'); render(); accountOpen?.(); updateOpen?.(); } catch (e) { fail(e); }
    refreshing = null;
  })();
  return refreshing;
}
// Look more often while something is being downloaded or started.
async function watch() {
  await refresh();
  const fast = S && (S.adding.length || S.login.busy || S.update?.busy || S.instances.some(i => busy(i)));
  setTimeout(watch, fast ? 500 : 2000);
}

// ───────────── setup and uninstall ─────────────

let T = null; // setup state

function renderSetup() {
  const same = T.old === T.version;
  const pick = (key, title, text) => row(title, text, h('input', {type: 'checkbox', class: 'switch', checked: T[key], disabled: !!T.busy, 'aria-label': title,
    onchange: e => { T[key] = e.target.checked; }}));
  const head = (title, ...text) => h('div', {class: 'hello'}, h('img', {src: LOGO, alt: ''}), h('h1', {}, title), h('p', {class: 'sub'}, ...text));
  const install = () => {
    T.busy = true; T.error = ''; renderSetup();
    call('install', {desktop: T.desktop, command: T.command})
      .then(() => { T.installed = true; }).catch(e => { T.error = e.message; })
      .finally(() => { T.busy = false; renderSetup(); });
  };
  const runTest = () => {
    T.testing = true; T.result = null; renderSetup();
    call('selftest').catch(e => ({ok: false, summary: e.message, failed: []}))
      .then(r => { T.testing = false; T.result = r; renderSetup(); });
  };
  const rows = T.installed ? [
    head('Ready to play', `HeroContainer ${T.version} is installed.`),
    T.testing ? banner('warn', 'shield', 'Testing the sandbox…', 'When a small window opens, click inside it.') :
      T.result ? banner(T.result.ok ? 'ok' : 'bad', T.result.ok ? 'shield' : 'warn', T.result.ok ? 'The sandbox works on this PC' : 'The self-test found a problem',
        T.result.summary, ...(T.result.failed || []).map(f => h('div', {class: 'sub'}, f))) :
        group(row('Test the sandbox', 'Tries to break out, which takes a minute. It briefly uses the microphone and takes a tiny screen picture to see what a mod could do. Nothing is saved', btn('Run test', runTest, '', 'shield'))),
    h('div', {class: 'actions foot'}, h('span', {class: 'sp'}), btn('Close', () => call('close'), 'big'),
      btn('Open HeroContainer', () => call('openApp').then(() => call('close')).catch(fail), 'primary big', 'play', {disabled: !!T.testing})),
  ] : [
    head(T.old ? same ? 'Repair HeroContainer' : 'Update HeroContainer' : 'Install HeroContainer',
      T.old && !same ? `${T.old} → ${T.version}` : `Minecraft and its mods, inside a sandbox · ${T.version}`),
    T.error ? banner('bad', 'warn', 'Not installed', T.error) : null,
    group(
      pick('desktop', 'Desktop shortcut', 'The Start menu gets one either way'),
      pick('command', 'Terminal command', 'Type herocontainer in any new terminal')),
    h('p', {class: 'note'}, 'For your Windows user only, without administrator rights. Your instances and worlds stay as they are.'),
    h('p', {class: 'note path'}, T.dir),
    h('div', {class: 'actions foot'}, T.busy ? h('span', {class: 'spin'}) : null, h('span', {class: 'sub'}, T.busy ? 'Installing…' : ''), h('span', {class: 'sp'}),
      btn('Cancel', () => call('close'), 'big', null, {disabled: !!T.busy}),
      btn(T.old ? same ? 'Repair' : 'Update' : 'Install', install, 'primary big', null, {disabled: !!T.busy})),
  ];
  $app.replaceChildren(h('main', {}, h('div', {class: 'strip'}), h('div', {id: 'view'}, ...rows.filter(Boolean))));
}

function renderUninstall() {
  const data = h('input', {type: 'checkbox', class: 'switch', checked: !!T.data, 'aria-label': 'Delete settings and game homes', onchange: e => { T.data = e.target.checked; }});
  const remove = () => {
    T.busy = true; T.error = ''; renderUninstall();
    call('uninstall', {value: T.data}).then(() => { T.busy = false; T.done = true; renderUninstall(); })
      .catch(e => { T.busy = false; T.error = e.message; renderUninstall(); });
  };
  const rows = T.done ? [
    h('div', {class: 'hello'}, h('img', {src: LOGO, alt: ''}), h('h1', {}, 'Removed'),
      h('p', {class: 'sub'}, 'If you put HeroContainer’s line into Modrinth App’s Wrapper hook, clear it there, or its games will not start.')),
    h('div', {class: 'actions'}, h('span', {class: 'sp'}), btn('Finish', () => call('close'), 'primary big')),
  ] : [
    h('div', {class: 'hello'}, h('img', {src: LOGO, alt: ''}), h('h1', {}, 'Uninstall HeroContainer'),
      h('p', {class: 'sub'}, 'Your Minecraft instances and worlds are not touched.')),
    T.error ? banner('bad', 'warn', 'Not removed', T.error) : null,
    group(row('Also delete settings and private game homes', 'Also your sign-in and the downloaded Minecraft files, which can be downloaded again', data)),
    h('div', {class: 'actions', style: 'margin-top:20px'}, T.busy ? h('span', {class: 'spin'}) : null, h('span', {class: 'sp'}),
      btn('Cancel', () => call('close'), 'big', null, {disabled: T.busy}), btn('Uninstall', remove, 'danger big', null, {disabled: T.busy})),
  ];
  $app.replaceChildren(h('main', {}, h('div', {class: 'strip'}), h('div', {id: 'view'}, ...rows.filter(Boolean))));
}

// ───────────── start ─────────────

document.addEventListener('contextmenu', e => { if (!e.target.closest('input,pre,code')) e.preventDefault(); });
// Nothing may replace this page: a link dropped on the window would otherwise
// load a website that could talk to the program.
for (const type of ['dragover', 'drop']) document.addEventListener(type, e => e.preventDefault());
document.addEventListener('keydown', e => {
  const key = e.key.toLowerCase();
  if (key === 'f5' || key === 'f7' || (e.ctrlKey && 'rpfgj+-0'.includes(key)) || (e.altKey && (key === 'arrowleft' || key === 'arrowright'))) e.preventDefault();
});
buildWindowButtons();
if (PAGE === 'app') {
  watch();
} else if (PAGE === 'setup') {
  call('setup').then(s => { T = {...s, command: true}; renderSetup(); }).catch(fail);
} else {
  T = {}; renderUninstall();
}
