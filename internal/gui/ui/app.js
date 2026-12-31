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
  return h('span', {class: 'tile' + (big ? ' big' : ''), style: '--c:' + color(i.name)},
    [...i.name.trim()][0]?.toUpperCase() || '?', i.running && !big ? h('i', {class: 'dot on'}) : null);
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
    if (e.button !== 0 || e.clientY > 54 || e.target.closest('button,input,a,.edge')) return;
    if (e.detail === 2) windowDo('zoom'); else windowDo('drag');
  });
}

const light = window.matchMedia('(prefers-color-scheme: light)');
function applyTheme() { document.documentElement.dataset.mode = light.matches ? 'light' : 'dark'; }
light.addEventListener('change', applyTheme);
applyTheme();

// ───────────── the app ─────────────

let S = null;
let view = 'home', selected = '', query = '';
let rules = null;      // {name, text} of the last dry run
let report = '';       // diagnostics text
let shown = '';        // what is on screen, so an unchanged state is not redrawn

const running = () => S.launches.filter(l => l.running);
const instance = () => S.instances.find(i => i.name === selected);
const versions = i => [i.minecraft ? 'Minecraft ' + i.minecraft : '', i.loader ? i.loader : ''].filter(Boolean).join(' · ') || 'Version unknown';

function go(v, name) {
  view = v; selected = name || ''; rules = null; shown = '';
  render();
  document.getElementById('view').scrollTop = 0;
  if (v === 'diagnostics') call('diagnostics').then(t => { report = t; shown = ''; render(); }).catch(fail);
}

function buildShell() {
  const search = h('input', {type: 'search', placeholder: 'Search instances', 'aria-label': 'Search instances',
    oninput: e => { query = e.target.value.toLowerCase(); drawSide(); }});
  $app.replaceChildren(
    h('aside', {id: 'side'},
      h('div', {class: 'brand'}, h('img', {src: LOGO, alt: ''}), h('b', {}, 'HeroContainer'), h('span', {class: 'ver'}, S.version)),
      h('div', {class: 'search'}, icon('search'), search),
      h('nav', {id: 'nav'}),
      h('p', {class: 'sidehead'}, 'Instances'),
      h('div', {id: 'list'}),
      h('div', {class: 'sidefoot'}, btn('Open Modrinth', () => call('openModrinth').catch(fail), 'primary', 'play'))),
    h('main', {}, h('div', {class: 'strip'}), h('div', {id: 'view'})));
}

function drawSide() {
  const nav = (id, label, ic, count) => h('button', {type: 'button', class: 'nav', 'aria-current': String(view === id), onclick: () => go(id)},
    icon(ic), label, count ? h('span', {class: 'count'}, String(count)) : null);
  document.getElementById('nav').replaceChildren(
    nav('home', 'Home', 'home'), nav('running', 'Running', 'play', running().length),
    nav('selftest', 'Self-test', 'shield'), nav('settings', 'Settings', 'gear'), nav('diagnostics', 'Diagnostics', 'pulse'));
  const found = S.instances.filter(i => i.name.toLowerCase().includes(query));
  document.getElementById('list').replaceChildren(...(found.length ? found.map(i =>
    h('button', {type: 'button', class: 'item', 'aria-current': String(view === 'instance' && selected === i.name), onclick: () => go('instance', i.name)},
      tile(i), h('div', {class: 'who'}, h('b', {}, i.name), h('small', {}, versions(i))))) :
    [h('div', {class: 'none'}, S.instances.length ? 'No match' : 'No instances yet')]));
}

function render() {
  if (!S) return;
  if (!document.getElementById('side')) buildShell();
  if (view === 'instance' && !instance()) view = 'home';
  const now = JSON.stringify([view, selected, S, rules, report]);
  if (now === shown) return;
  // never pull a field away from someone typing in it
  if (shown && document.activeElement?.matches('#view input[type=text]')) return;
  shown = now;
  drawSide();
  const v = document.getElementById('view');
  const top = v.scrollTop;
  v.replaceChildren(...alerts(), ...pages[view]().filter(Boolean));
  v.scrollTop = top;
}

function alerts() {
  const out = [];
  if (S.unprotected.length) out.push(banner('bad', 'warn', 'A game started WITHOUT the sandbox',
    `${S.unprotected.join(', ')}: close it now, then check the Wrapper hook in Modrinth (Home shows how).`));
  if (S.problem) out.push(banner('warn', 'warn', 'Something needs attention', S.problem));
  if (!S.wrapperFound) out.push(banner('bad', 'warn', 'herocontainerw.exe is missing', 'Run the installer again.'));
  return out;
}

function launchRow(l) {
  const state = l.running ? 'running ' + l.length : l.exit == null ? 'ended' : l.exit === 0 ? 'closed normally' : l.problem ? 'did not run' : 'exit code ' + l.exit;
  const text = l.problem || (l.verified ? 'Confirmed inside the sandbox' : 'Sandbox not confirmed');
  return row(l.instance, text, h('span', {class: 'when'}, l.started + ' · ' + state), {
    lead: h('i', {class: 'dot' + (l.running ? ' on' : '')}),
    onclick: S.instances.some(i => i.name === l.instance) ? () => go('instance', l.instance) : null,
  });
}

function setupSteps() {
  return group(h('ol', {class: 'steps'},
    h('li', {}, h('div', {}, h('b', {}, 'Copy this line'), commandBox(S.wrapperLine))),
    h('li', {}, h('div', {}, h('b', {}, 'In Modrinth: Settings → Instance defaults → Wrapper hook'),
      h('div', {class: 'sub'}, 'Paste it there once. It then covers every instance. An instance with its own custom launch hooks needs the line in its own settings. Keep Modrinth’s own sandbox off.'),
      h('div', {class: 'actions'}, btn('Open Modrinth', () => call('openModrinth').catch(fail), '', 'window')))),
    h('li', {}, h('div', {}, h('b', {}, 'Press Play in Modrinth'),
      h('div', {class: 'sub'}, 'The launch shows up here as “Confirmed inside the sandbox”.')))));
}

const pages = {
  home() {
    const now = running();
    const seen = S.launches.some(l => l.verified);
    return [
      h('div', {class: 'hello'}, h('img', {src: LOGO, alt: ''}),
        h('h1', {}, now.length ? 'Playing in the sandbox' : seen ? 'Ready to play' : 'One step left'),
        h('p', {class: 'sub'}, now.length ? now.map(l => l.instance).join(', ') :
          seen ? 'Press Play in Modrinth. HeroContainer takes over by itself.' : 'Tell Modrinth to start games through HeroContainer.')),
      seen ? null : setupSteps(),
      S.launches.length ? h('h2', {}, 'Recent launches') : null,
      S.launches.length ? group(...S.launches.slice(0, 6).map(launchRow)) : null,
      seen ? h('h2', {}, 'Modrinth Wrapper hook') : null,
      seen ? commandBox(S.wrapperLine) : null,
      seen ? h('p', {class: 'note'}, 'Set once in Modrinth: Settings → Instance defaults → Wrapper hook.') : null,
    ];
  },

  instance() {
    const i = instance();
    const l = i.last;
    const toggle = (key, title, text) => row(title, text, h('input', {type: 'checkbox', class: 'switch', checked: i.choices[key], 'aria-label': title,
      onchange: e => call('set', {instance: i.name, key, value: e.target.checked}).then(refresh).catch(fail)}));
    const mods = i.mods + (i.disabled ? ` (and ${i.disabled} disabled)` : '');
    return [
      h('div', {class: 'dhead'}, tile(i, true), h('div', {}, h('h1', {}, i.name), h('p', {class: 'sub'}, versions(i)))),
      i.running ? banner('ok', 'shield', 'Running in the sandbox', `${l.length} · Java process ${l.javaPid}`) : null,
      !i.running && l?.problem && l.problem !== 'stopped by you' ? banner('warn', 'warn', 'The last launch had a problem', l.problem) : null,
      h('div', {class: 'actions'},
        i.running ? btn('Stop game', () => call('stop', {identity: l.identity}).then(() => toast('Asked the game to stop')).catch(fail), 'danger big', 'stop')
          : btn('Play in Modrinth', () => call('openModrinth').then(() => toast('Press Play on “' + i.name + '” in Modrinth')).catch(fail), 'primary big', 'play'),
        btn('Show rules (dry run)', () => {
          toast('Checking the folders…');
          call('dryrun', {instance: i.name}).then(text => { rules = {name: i.name, text}; render(); }).catch(fail);
        }, 'big', 'file'),
        h('span', {class: 'sp'}),
        btn('Open folder', () => call('openInstance', {instance: i.name}).catch(fail), 'quiet', 'folder')),
      rules && rules.name === i.name ? h('h2', {}, 'Rules · nothing was started or changed') : null,
      rules && rules.name === i.name ? h('pre', {}, rules.text) : null,
      h('h2', {}, 'Details'),
      group(
        kv('Minecraft', i.minecraft || 'unknown'),
        kv('Mod loader', ((i.loader || 'unknown') + ' ' + (i.loaderVersion || '')).trim()),
        kv('Java', i.java || 'unknown until the first launch'),
        kv('Mods', mods),
        kv('Sandbox', l?.verified ? 'confirmed on ' + l.started : 'not confirmed yet'),
        kv('Versions from', i.verified ? 'the last launch' : 'the game’s log (not verified)')),
      h('h2', {}, i.own ? 'Permissions · this instance has its own' : 'Permissions · same as the defaults'),
      group(
        toggle('internet', 'Internet', 'Multiplayer, skins and online services'),
        toggle('lan', 'Local network', 'LAN games and devices at home'),
        toggle('clipboard', 'Clipboard', 'Copy and paste. Mods can read what you copy'),
        toggle('mouse', 'Mouse capture', 'Needed to look around'),
        row('Microphone and screen', 'Windows cannot block these for a game', h('span', {class: 'chip'}, 'OPEN'))),
      h('p', {class: 'note'}, 'Changes apply at the next launch.'),
      i.own ? h('div', {class: 'actions'}, btn('Use the defaults', () => call('reset', {instance: i.name}).then(refresh).catch(fail), 'quiet')) : null,
    ];
  },

  running() {
    const now = running();
    return [
      h('h1', {}, 'Running'),
      h('p', {class: 'sub'}, now.length ? 'Games inside the sandbox right now.' : 'No game is running in the sandbox.'),
      now.length ? h('h2', {}, 'Now') : null,
      now.length ? group(...now.map(l => row(l.instance, `${l.verified ? 'Confirmed inside the sandbox' : 'Starting'} · Java process ${l.javaPid} · ${l.length}`,
        btn('Stop', () => call('stop', {identity: l.identity}).then(() => toast('Asked the game to stop')).catch(fail), 'danger', 'stop'),
        {lead: h('i', {class: 'dot on'})}))) : null,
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
    const folder = h('input', {type: 'text', value: S.profilesSet, placeholder: S.profiles, spellcheck: false, 'aria-label': 'Instances folder'});
    const save = () => call('profiles', {text: folder.value}).then(() => { folder.blur(); toast('Saved'); refresh(); }).catch(fail);
    folder.addEventListener('keydown', e => { if (e.key === 'Enter') save(); });
    return [
      h('h1', {}, 'Settings'),
      h('h2', {}, 'Default permissions for every instance'),
      group(
        toggle('internet', 'Internet', 'Multiplayer, skins and online services'),
        toggle('lan', 'Local network', 'LAN games and devices at home'),
        toggle('clipboard', 'Clipboard', 'Copy and paste. Mods can read what you copy'),
        toggle('mouse', 'Mouse capture', 'Needed to look around')),
      h('p', {class: 'note'}, 'Open an instance to give it its own permissions.'),
      h('h2', {}, 'Modrinth instances folder'),
      h('div', {class: 'actions'}, h('div', {class: 'grow', style: 'flex:1'}, folder), btn('Save', save)),
      h('p', {class: 'note'}, 'Leave empty unless you moved Modrinth’s folder.'),
      h('h2', {}, 'HeroContainer’s own folder'),
      group(row('Settings, launch records and private game homes', S.dataDir, btn('Open', () => call('openData').catch(fail), '', 'folder'))),
      h('p', {class: 'note'}, 'Extra folders and a custom Java can be set in settings.toml there. The README explains how.'),
    ];
  },

  diagnostics() {
    return [
      h('h1', {}, 'Diagnostics'),
      h('p', {class: 'sub'}, 'For finding problems. No tokens or account names, but folder paths do show your Windows user name.'),
      h('div', {class: 'actions', style: 'margin:16px 0'}, btn('Copy', () => copy(report), 'primary', 'copy'),
        btn('Refresh', () => go('diagnostics'))),
      h('pre', {}, report || 'Collecting…'),
    ];
  },
};

let refreshing = false;
async function refresh() {
  if (refreshing) return;
  refreshing = true;
  try { S = await call('state'); render(); } catch (e) { fail(e); }
  refreshing = false;
}

// ───────────── setup and uninstall ─────────────

let T = null; // setup state

function renderSetup() {
  const done = T.installed, busy = T.busy;
  const desktop = h('input', {type: 'checkbox', class: 'switch', checked: T.desktop, 'aria-label': 'Desktop shortcut', onchange: e => { T.desktop = e.target.checked; }});
  const test = h('input', {type: 'checkbox', class: 'switch', checked: T.test, 'aria-label': 'Run the self-test', onchange: e => { T.test = e.target.checked; }});
  const install = () => {
    T.busy = 'Installing…'; renderSetup();
    call('install', {value: T.desktop}).then(() => {
      T.busy = ''; T.installed = true; renderSetup();
      if (T.test) runTest();
    }).catch(e => { T.busy = ''; T.error = e.message; renderSetup(); });
  };
  const runTest = () => {
    T.testing = true; renderSetup();
    call('selftest').then(r => { T.testing = false; T.result = r; renderSetup(); })
      .catch(e => { T.testing = false; T.result = {ok: false, summary: e.message, failed: []}; renderSetup(); });
  };
  const rows = done ? [
    h('div', {class: 'hello'}, h('img', {src: LOGO, alt: ''}), h('h1', {}, 'Installed'),
      h('p', {class: 'sub'}, 'One thing is left that only you can do in Modrinth.')),
    T.testing ? banner('warn', 'shield', 'Testing the sandbox…', 'When a small window opens, click inside it.') :
      T.result ? banner(T.result.ok ? 'ok' : 'bad', T.result.ok ? 'shield' : 'warn', T.result.ok ? 'The sandbox works on this PC' : 'The self-test found a problem',
        T.result.summary, ...(T.result.failed || []).map(f => h('div', {class: 'sub'}, f))) : null,
    group(h('ol', {class: 'steps'},
      h('li', {}, h('div', {}, h('b', {}, 'Copy this line'), commandBox(T.wrapperLine))),
      h('li', {}, h('div', {}, h('b', {}, 'In Modrinth: Settings → Instance defaults → Wrapper hook'),
        h('div', {class: 'sub'}, 'Paste it there, replacing any older HeroContainer line. It covers every instance without its own custom launch hooks.'),
        h('div', {class: 'actions'}, btn('Copy line and open Modrinth', () => copy(T.wrapperLine).then(() => call('openModrinth')).catch(fail), '', 'window')))),
      h('li', {}, h('div', {}, h('b', {}, 'Press Play in Modrinth'), h('div', {class: 'sub'}, 'HeroContainer’s window shows the launch as confirmed inside the sandbox.'))))),
    h('div', {class: 'actions', style: 'margin-top:20px'}, h('span', {class: 'sp'}),
      btn('Close', () => call('close'), 'big'), btn('Open HeroContainer', () => call('openApp').then(() => call('close')).catch(fail), 'primary big')),
  ] : [
    h('div', {class: 'hello'}, h('img', {src: LOGO, alt: ''}), h('h1', {}, T.old ? 'Update HeroContainer' : 'Install HeroContainer'),
      h('p', {class: 'sub'}, 'Plays Minecraft and its mods inside a Windows sandbox. Version ' + T.version)),
    T.error ? banner('bad', 'warn', 'Not installed', T.error) : null,
    T.modrinth ? null : banner('warn', 'warn', 'Modrinth App was not found', 'Install it from modrinth.com/app. You can install HeroContainer first.'),
    group(
      row('Installs to', T.dir, null),
      row('Desktop shortcut', 'A Start menu entry is always added', desktop),
      row('Test the sandbox afterwards', 'Briefly uses the microphone and takes a tiny screen picture to see what a mod could do. Nothing is saved', test)),
    h('p', {class: 'note'}, 'No administrator rights. It changes nothing in Modrinth and does not read your account.'),
    h('div', {class: 'actions', style: 'margin-top:20px'}, busy ? h('span', {class: 'spin'}) : null, h('span', {class: 'sub'}, busy || ''), h('span', {class: 'sp'}),
      btn('Cancel', () => call('close'), 'big', null, {disabled: !!busy}), btn(T.old ? 'Update' : 'Install', install, 'primary big', null, {disabled: !!busy})),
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
      h('p', {class: 'sub'}, 'Now clear the Wrapper hook in Modrinth, or games will not start.')),
    h('div', {class: 'actions'}, h('span', {class: 'sp'}), btn('Finish', () => call('close'), 'primary big')),
  ] : [
    h('div', {class: 'hello'}, h('img', {src: LOGO, alt: ''}), h('h1', {}, 'Uninstall HeroContainer'),
      h('p', {class: 'sub'}, 'Your Minecraft instances and worlds are not touched.')),
    T.error ? banner('bad', 'warn', 'Not removed', T.error) : null,
    group(row('Also delete settings and private game homes', 'Launch records, settings.toml and the sandbox homes', data)),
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
  refresh();
  setInterval(refresh, 2000);
} else if (PAGE === 'setup') {
  call('setup').then(s => { T = {...s, desktop: true, test: true}; renderSetup(); }).catch(fail);
} else {
  T = {}; renderUninstall();
}
