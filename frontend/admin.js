/*
 * admin.js — a janela "Administrar servidor".
 *
 * Uma janela só, com os assuntos numa coluna: configurações, grupos, canais,
 * ícones, pessoas, banimentos, chaves e senhas, reclamações e registro.
 *
 * A janela fica presa à aba em que foi aberta: todo pedido vai por
 * D.callOn(aba, …), e não para o servidor que estiver à vista. Trocar de aba
 * com ela aberta não muda o servidor que está sendo editado.
 *
 * O que o servidor diz que não podemos fazer aparece esmaecido, com o nome da
 * permissão que falta. O que ele não diz fica liberado: quem decide é ele, e
 * uma recusa aparece na janela com o motivo.
 *
 * Uso:  FuritoAdmin.init({ callOn, state, viewTab, normalize, openDialog, askText, askConfirm, … })
 *       FuritoAdmin.onState(estado)      a cada estado da aba à vista
 *       FuritoAdmin.onTabs(abas)         a cada resumo das abas
 *       FuritoAdmin.open(seção, opções)  abre a janela (ou muda de seção, se já está aberta)
 *       FuritoAdmin.lack(permissão…)     '' ou por que não podemos, na aba à vista
 *       FuritoAdmin.pickIcon({ tab, current })  → Promise: número do ícone, 0 = nenhum, null = cancelado
 */
(function () {
  'use strict';

  let D = null;           // o que app.js empresta (ver init)
  let W = null;           // a janela aberta: { dlg, tab, name, state, main, section, dirty, onState, sel, pane, powers, pending }
  const own = new Map();  // aba → { rev, perms }: as nossas permissões que o servidor informou
  const catalogs = new Map(); // aba → permissões que o servidor conhece

  const esc = (s) => D.esc(s);
  const q = (root, sel) => root.querySelector(sel);
  const qa = (root, sel) => Array.from(root.querySelectorAll(sel));
  const LOADING = '<div class="list-empty">Carregando…</div>';
  const empty = (text) => `<div class="list-empty">${esc(text)}</div>`;
  const fold = (s) => String(s || '').normalize('NFD').replace(/[\u0300-\u036f]/g, '').toLowerCase();
  const plural = (n, one, many) => n + ' ' + (n === 1 ? one : many);

  // 5400 → "1 h 30 min"
  function fmtSpan(sec) {
    let left = Math.max(0, Math.round(Number(sec) || 0));
    if (!left) return '0 s';
    const out = [];
    for (const [size, one, many] of [[86400, 'dia', 'dias'], [3600, 'h', 'h'], [60, 'min', 'min'], [1, 's', 's']]) {
      const n = Math.floor(left / size);
      if (!n) { if (out.length) break; continue; }
      out.push(n + ' ' + (n === 1 ? one : many));
      left -= n * size;
      if (out.length === 2) break;
    }
    return out.join(' ');
  }

  // ------------------------------------------------------------------ o que podemos fazer
  // Nomes das permissões que os menus citam antes de a lista do servidor ser
  // carregada (a janela a carrega ao abrir).
  const PERM_LABEL = {
    b_virtualserver_channel_permission_list: 'Ver as permissões de canais',
    b_virtualserver_client_permission_list: 'Ver as permissões de pessoas',
    b_client_modify_dbproperties: 'Mudar os dados guardados de uma pessoa',
    i_client_complain_power: 'Poder de reclamar de pessoas',
    i_group_member_add_power: 'Poder de pôr pessoas em grupos',
    i_group_member_remove_power: 'Poder de tirar pessoas de grupos',
    b_channel_modify_sortorder: 'Mudar a ordem dos canais',
    b_channel_modify_parent: 'Mover canais para outro canal pai',
  };
  function permText(tab, name) {
    const p = (catalogs.get(tab) || []).find((x) => x.name === name);
    return (p && (p.text || p.desc)) || PERM_LABEL[name] || name;
  }
  // value: o que o servidor disse que temos; undefined = não disse nada
  function value(tab, name) {
    const o = own.get(tab);
    return o && name in o.perms ? o.perms[name] : undefined;
  }
  // lackOf: '' se podemos (ou não dá para saber); senão, o que falta. Com
  // várias permissões, basta ter uma delas.
  function lackOf(tab, names) {
    if (!names.length || names.some((n) => value(tab, n) !== 0)) return '';
    return 'falta “' + permText(tab, names[0]) + '”';
  }
  // lackPower: o mesmo para um poder comparado com o exigido (−1 = sem limite)
  function lackPower(tab, name, needed) {
    const have = value(tab, name);
    if (have === undefined || have === -1 || have >= (Number(needed) || 0)) return '';
    return 'falta “' + permText(tab, name) + '”: você tem ' + have + ', são exigidos ' + needed;
  }
  // whyMember: por que não podemos pôr (ou tirar) alguém deste grupo
  const whyMember = (tab, g, adding) => (adding
    ? lackPower(tab, 'i_group_member_add_power', g.neededAdd)
    : lackPower(tab, 'i_group_member_remove_power', g.neededRemove));

  function loadOwn(state) {
    const tab = state.tab, rev = Number(state.server.permsRev) || 0;
    const have = own.get(tab);
    if (!tab || (have && have.rev === rev)) return;
    own.set(tab, { rev, perms: have ? have.perms : {} });
    D.callOn(tab, 'GetOwnPermissions').then((perms) => {
      const cur = own.get(tab);
      if (!cur || cur.rev !== rev) return; // já mudou de novo: outro pedido está a caminho
      cur.perms = perms || {};
      cur.noSearch = '';
      if (W && W.tab === tab) { renderNav(); gates(); }
    }, () => { own.delete(tab); });
  }

  // findPeople procura no banco de dados do servidor. Ele não nos diz se podemos
  // (b_virtualserver_client_dbsearch): depois de uma recusa não pedimos de novo a
  // cada letra digitada. Devolve { people, total } ou { error }.
  async function findPeople(w, text) {
    const o = own.get(w.tab);
    if (o && o.noSearch) return { error: o.noSearch };
    const r = await request(w, 'FindPeople', [text]);
    if (r.error === undefined) return { people: r.value.people || [], total: r.value.total || 0 };
    if (o) o.noSearch = r.error;
    return r;
  }

  // gates esmaece o que não podemos fazer. Um controle diz o que exige em
  // data-need="permissão|outra" (basta uma), ou traz o motivo pronto em
  // data-why; data-off="1" o desliga por outra razão (nada selecionado).
  function gates() {
    if (!W) return;
    const missing = new Set();
    qa(W.main, '[data-need], [data-why]').forEach((el) => {
      const why = el.dataset.why || (el.dataset.need ? lackOf(W.tab, el.dataset.need.split('|')) : '');
      el.disabled = !!why || el.dataset.off === '1';
      if (el.dataset.tip === undefined) el.dataset.tip = el.title || '';
      el.title = why ? why[0].toUpperCase() + why.slice(1) : el.dataset.tip;
      const row = el.closest('.adm-row');
      if (row) row.classList.toggle('lack', !!why);
      if (why && !el.closest('[hidden]')) missing.add(why);
    });
    const list = Array.from(missing);
    W.lackEl.textContent = !list.length ? '' : 'Esmaecido porque falta ' + list.slice(0, 3).map((x) => x.replace(/^falta /, '')).join('; ') + (list.length > 3 ? ' e mais ' + (list.length - 3) : '') + '.';
  }
  const need = (...names) => `data-need="${names.join('|')}"`;
  const why = (text) => (text ? `data-why="${esc(text)}"` : 'data-need=""');

  // ------------------------------------------------------------------ pedidos ao servidor
  function spin(w, n) {
    w.pending += n;
    const el = q(w.dlg.el, '.dlg-status .spinner');
    if (el) el.hidden = w.pending === 0;
  }
  async function request(w, name, args) {
    spin(w, 1);
    try { return { value: await D.callOn(w.tab, name, ...args) }; } catch (e) { return { error: D.errText(e) }; } finally { spin(w, -1); }
  }
  // fill pede algo para mostrar em box. Devolve null se não deu (o motivo fica
  // em box) ou se box já não está na tela: a pessoa foi para outro lugar.
  async function fill(box, name, ...args) {
    const load = box._load = (box._load || 0) + 1;
    box.innerHTML = LOADING;
    const r = await request(W, name, args);
    if (!box.isConnected || box._load !== load) return null;
    if (r.error !== undefined) { box.innerHTML = empty(r.error); return null; }
    return r.value == null ? [] : r.value;
  }
  // act muda algo no servidor. Devolve { value }, ou null com o motivo na tela.
  async function act(name, ...args) {
    const w = W;
    if (!w) return null;
    w.dlg.setError('');
    const r = await request(w, name, args);
    if (r.error !== undefined) {
      if (W === w) w.dlg.setError(r.error); else D.localLine('error', r.error);
      return null;
    }
    // a aba da janela não está à vista: o estado dela não chega sozinho
    if (W === w && D.viewTab() !== w.tab) {
      const st = await request(w, 'GetState', []);
      if (W === w && st.value) setState(D.normalize(st.value));
    }
    return r;
  }
  async function catalog() {
    const w = W;
    if (catalogs.has(w.tab)) return catalogs.get(w.tab);
    const r = await request(w, 'GetPermissionCatalog', []);
    if (r.error !== undefined) throw new Error(r.error);
    catalogs.set(w.tab, r.value || []);
    return catalogs.get(w.tab);
  }

  // ------------------------------------------------------------------ a janela
  const SECTIONS = [
    { id: 'server', label: 'Servidor', icon: 'server', show: showSettings },
    { id: 'sgroups', label: 'Grupos do servidor', icon: 'shield', show: (m, o) => showGroups(m, 'servergroup', o) },
    { id: 'cgroups', label: 'Grupos de canal', icon: 'shield', show: (m, o) => showGroups(m, 'channelgroup', o) },
    { id: 'channels', label: 'Canais', icon: 'channel', show: showChannels },
    { id: 'icons', label: 'Ícones', icon: 'image', show: showIcons },
    { id: 'people', label: 'Pessoas', icon: 'user', show: showPeople },
    { id: 'bans', label: 'Banimentos', icon: 'redx', need: ['b_client_ban_list'], show: showBans },
    { id: 'keys', label: 'Chaves e senhas', icon: 'lock', need: ['b_virtualserver_token_list', 'b_virtualserver_token_add', 'b_virtualserver_modify_temporary_passwords', 'b_virtualserver_modify_temporary_passwords_own'], show: showKeys },
    { id: 'complaints', label: 'Reclamações', icon: 'chat', need: ['b_client_complain_list'], show: showComplaints },
    { id: 'log', label: 'Registro', icon: 'file', need: ['b_virtualserver_log_view'], show: showLog },
  ];

  function renderNav() {
    W.nav.innerHTML = SECTIONS.map((s) => {
      const lack = s.need ? lackOf(W.tab, s.need) : '';
      return `<button type="button" class="adm-nav-item${s.id === W.section ? ' active' : ''}${lack ? ' lack' : ''}" data-sec="${s.id}"${lack ? ` title="${esc(lack)}"` : ''}>${D.icon(s.icon)}<span>${esc(s.label)}</span></button>`;
    }).join('');
  }

  function open(section, opts) {
    const st = D.state();
    if (st.status !== 'connected') return null;
    if (W && W.tab !== st.tab) W.dlg.close(); // a que está aberta é de outro servidor
    if (!W) {
      const w = { dlg: null, tab: st.tab, name: st.server.name || st.host, state: st, section: '', dirty: null, onState: null, sel: {}, pane: {}, powers: new Map(), pending: 0 };
      W = w;
      w.dlg = D.openDialog({
        title: title(w),
        cls: 'admin',
        body: '<div class="adm"><nav class="adm-nav"></nav><div class="adm-right"><div class="adm-main"></div><div class="adm-lack"></div></div></div>',
        buttons: [{ label: 'Fechar', action: leave }],
        onDismiss: leave,
        onOpen: (d) => { w.nav = d.q('.adm-nav'); w.main = d.q('.adm-main'); w.lackEl = d.q('.adm-lack'); },
        onClose: () => { if (W === w) W = null; },
      });
      w.nav.addEventListener('click', (e) => { const b = e.target.closest('[data-sec]'); if (b) go(b.dataset.sec); });
      // antes de tudo, a lista de permissões: é dela que saem os nomes em
      // português do que falta (sem ela, ficam os nomes técnicos)
      w.main.innerHTML = LOADING;
      catalog().catch(() => {}).then(() => { if (W === w && !w.section) go(section || 'server', opts); });
      return w.dlg;
    }
    go(section || 'server', opts);
    return W.dlg;
  }
  async function mayLeave() {
    if (!W.dirty || !W.dirty()) return true;
    return D.askConfirm({ title: 'Mudanças não salvas', text: 'As configurações que você mudou ainda não foram salvas.', okLabel: 'Descartar', cancelLabel: 'Voltar', danger: true });
  }
  async function leave() {
    const w = W;
    if (w && await mayLeave() && W === w) w.dlg.close();
  }
  async function go(id, opts) {
    const w = W;
    if (!(await mayLeave()) || W !== w) return;
    const sec = SECTIONS.find((s) => s.id === id) || SECTIONS[0];
    w.section = sec.id;
    w.dirty = w.onState = null;
    w.dlg.setError('');
    renderNav();
    w.main = replaceBox(w.main);
    // sem permissão para ver a seção não adianta pedir: cada recusa conta
    // contra nós na proteção do servidor contra excesso de comandos
    const lack = sec.need ? lackOf(w.tab, sec.need) : '';
    if (lack) { w.main.innerHTML = empty('Você não pode ver esta seção: ' + lack + '.'); gates(); return; }
    sec.show(w.main, opts || {});
    gates();
  }

  // replaceBox troca o elemento por um igual e vazio: os tratadores e os
  // pedidos do que estava nele deixam de valer.
  function replaceBox(box) {
    const fresh = box.cloneNode(false);
    box.replaceWith(fresh);
    return fresh;
  }

  const title = (w) => 'Administrar servidor — ' + w.name;
  function setState(state) {
    W.state = state;
    if (state.server.name && state.server.name !== W.name) { W.name = state.server.name; q(W.dlg.el, '.dlg-title').textContent = title(W); }
    if (W.onState) W.onState();
    gates();
  }
  function onState(state) {
    onTabs(state.tabs);
    if (state.status !== 'connected') return;
    loadOwn(state);
    if (W && state.tab === W.tab) setState(state);
  }
  // onTabs recebe o resumo de todas as abas, inclusive as que não estão à vista.
  function onTabs(list) {
    const live = new Set((list || []).filter((t) => t.status === 'connected').map((t) => t.id));
    for (const m of [own, catalogs]) for (const id of Array.from(m.keys())) if (!live.has(id)) m.delete(id);
    if (W && !live.has(W.tab)) lost();
  }
  // A conexão caiu ou a aba foi fechada: o que está na tela já não vale.
  function lost() {
    const name = W.name;
    W.dlg.close();
    D.localLine('warn', 'A janela de administração de "' + name + '" foi fechada: a conexão com o servidor terminou.');
  }

  const self = () => W.state.clients.find((c) => c.id === W.state.self.clientId) || { serverGroupIds: [], databaseId: 0, channelGroupId: 0 };
  // Os tipos 0 e 2 são os modelos da instância e os grupos do ServerQuery: não
  // são atribuíveis a pessoas.
  const groupsOf = (kind) => W.state.groups[kind === 'servergroup' ? 'server' : 'channel'].filter((g) => g.type === 1);
  const channelName = (id) => { const ch = W.state.channels.find((c) => c.id === id); return ch ? D.channelLabel(ch) : id ? 'canal ' + id : ''; };
  const channelOptions = (first) => (first ? `<option value="0">${esc(first)}</option>` : '') +
    W.state.channels.map((c) => `<option value="${c.id}">${'\u00a0\u00a0'.repeat(c.depth || 0)}${esc(D.channelLabel(c))}</option>`).join('');
  const groupOptions = (kind) => groupsOf(kind).map((g) => `<option value="${g.id}">${esc(g.name)}</option>`).join('');
  const ic = (id, title) => D.iconHtml({ id, title: title || '', tab: W ? W.tab : 0 });

  // Abas dentro de uma seção: panes = [{ id, label, show(box) }]
  function innerTabs(box, key, panes, opts) {
    const w = W;
    box.innerHTML = `<div class="set-tabs adm-tabs">${panes.map((p) => `<button type="button" class="set-tab" data-pane="${p.id}">${esc(p.label)}</button>`).join('')}</div><div class="adm-pane"></div>`;
    const show = (id) => {
      const p = panes.find((x) => x.id === id) || panes[0];
      w.pane[key] = p.id;
      qa(box, '.set-tab').forEach((b) => b.classList.toggle('active', b.dataset.pane === p.id));
      const old = q(box, '.adm-pane');
      const pane = old.cloneNode(false); // uma aba nova não herda tratadores nem respostas da anterior
      old.replaceWith(pane);
      p.show(pane);
      gates();
    };
    q(box, '.adm-tabs').addEventListener('click', (e) => { const b = e.target.closest('[data-pane]'); if (b) show(b.dataset.pane); });
    show((opts && opts.pane) || w.pane[key]);
  }

  // ------------------------------------------------------------------ configurações do servidor
  const SETTING_TABS = [
    { id: 'geral', label: 'Geral', rows: [
      { key: 'name', label: 'Nome' },
      { icon: true, label: 'Ícone' },
      { key: 'name_phonetic', label: 'Nome falado', hint: 'Como a voz do cliente original diz o nome do servidor.' },
      { key: 'password', label: 'Senha' },
      { key: 'maxclients', label: 'Vagas' },
      { key: 'reserved_slots', label: 'Vagas reservadas', hint: 'Só entram nelas os grupos com “Usar as vagas reservadas”.' },
      { key: 'welcomemessage', label: 'Boas-vindas', area: true, hint: 'Aparece no registro de quem entra. Aceita BBCode.' },
      { key: 'hostmessage', label: 'Aviso ao entrar', area: true },
      { key: 'hostmessage_mode', label: 'Mostrar o aviso', options: [[0, 'Não mostrar'], [1, 'Numa linha do registro'], [2, 'Numa janela'], [3, 'Numa janela, e a pessoa não fica no servidor']],
        warn: { 3: 'Ninguém consegue ficar no servidor neste modo, a não ser quem pode mudar o aviso.' } },
    ] },
    { id: 'aparencia', label: 'Aparência', rows: [
      { key: 'hostbanner_gfx_url', label: 'Imagem do banner', ph: 'https://…' },
      { key: 'hostbanner_url', label: 'Link do banner', ph: 'https://…' },
      { key: 'hostbanner_mode', label: 'Ajuste', options: [[0, 'Tamanho original'], [1, 'Esticar'], [2, 'Preencher sem deformar']] },
      { key: 'hostbanner_gfx_interval', label: 'Recarregar a cada', span: true, hint: '0 = não recarrega.' },
      { key: 'hostbutton_gfx_url', label: 'Imagem do botão', ph: 'https://…' },
      { key: 'hostbutton_tooltip', label: 'Dica do botão' },
      { key: 'hostbutton_url', label: 'Link do botão', ph: 'https://…' },
    ] },
    { id: 'seguranca', label: 'Segurança', rows: [
      { key: 'needed_identity_security_level', label: 'Nível de segurança da identidade', hint: 'Quem tem menos do que isto não entra. O normal é 8; cada nível a mais dobra o tempo que a pessoa leva para alcançá-lo.' },
      { key: 'codec_encryption_mode', label: 'Criptografia da voz', options: [[0, 'Cada canal decide'], [1, 'Desligada em todos os canais'], [2, 'Ligada em todos os canais']] },
      { head: 'Excesso de comandos (anti-flood)' },
      { key: 'antiflood_points_tick_reduce', label: 'Pontos perdoados por vez' },
      { key: 'antiflood_points_needed_command_block', label: 'Pontos para recusar comandos' },
      { key: 'antiflood_points_needed_ip_block', label: 'Pontos para bloquear o IP' },
      { key: 'antiflood_points_needed_plugin_block', label: 'Pontos para bloquear plugins' },
      { head: 'Reclamações' },
      { key: 'complain_autoban_count', label: 'Banir sozinho depois de', unit: 'reclamações' },
      { key: 'complain_autoban_time', label: 'Duração desse banimento', span: true },
      { key: 'complain_remove_time', label: 'Reclamações valem por', span: true },
    ] },
    { id: 'padroes', label: 'Padrões', rows: [
      { key: 'default_server_group', label: 'Grupo de quem entra', groups: 'servergroup' },
      { key: 'default_channel_group', label: 'Grupo de canal de quem entra', groups: 'channelgroup' },
      { key: 'default_channel_admin_group', label: 'Grupo de quem cria um canal', groups: 'channelgroup' },
      { key: 'channel_temp_delete_delay_default', label: 'Apagar canal temporário vazio após', span: true },
      { key: 'priority_speaker_dimm_modificator', label: 'Com voz prioritária, baixar os outros em', unit: 'dB' },
      { key: 'min_clients_in_channel_before_forced_silence', label: 'Silenciar o canal a partir de', unit: 'pessoas', hint: 'Acima disso, só fala quem tem poder de fala.' },
    ] },
    { id: 'transferencias', label: 'Transferências e registro', rows: [
      { head: 'Arquivos (vazio = sem limite)' },
      { key: 'download_quota', label: 'Cota de download', unit: 'MB' },
      { key: 'upload_quota', label: 'Cota de envio', unit: 'MB' },
      { key: 'max_download_total_bandwidth', label: 'Velocidade máxima de download', unit: 'bytes/s' },
      { key: 'max_upload_total_bandwidth', label: 'Velocidade máxima de envio', unit: 'bytes/s' },
      { head: 'O que o servidor anota no registro' },
      { key: 'log_client', label: 'Pessoas' },
      { key: 'log_query', label: 'ServerQuery' },
      { key: 'log_channel', label: 'Canais' },
      { key: 'log_permissions', label: 'Permissões' },
      { key: 'log_server', label: 'Servidor' },
      { key: 'log_filetransfer', label: 'Transferências de arquivos' },
    ] },
  ];

  function settingControl(def, s) {
    const at = `data-key="${esc(s.key)}" ${need(s.perm)}`;
    const v = s.known ? s.value : '';
    const ph = def.ph || (s.known ? (s.kind === 'quota' ? 'sem limite' : '') : '(o servidor não informou)');
    const options = def.options || (def.groups && groupsOf(def.groups).map((g) => [g.id, g.name]));
    if (options) {
      const known = options.some(([id]) => String(id) === v);
      return `<select ${at}>${known ? '' : `<option value="${esc(v)}">${v ? esc('nº ' + v) : '(não informado)'}</option>`}` +
        options.map(([id, label]) => `<option value="${id}"${String(id) === v ? ' selected' : ''}>${esc(label)}</option>`).join('') + '</select>';
    }
    switch (s.kind) {
      case 'bool': return `<input type="checkbox" ${at}${v === '1' ? ' checked' : ''}>`;
      case 'password':
        return `<label class="check"><input type="checkbox" class="chpw" ${need(s.perm)}> alterar</label>` +
          `<input type="password" data-key="password" data-off="1" ${need(s.perm)} maxlength="60" autocomplete="new-password" placeholder="${v === '1' ? '(o servidor tem senha)' : '(sem senha)'}">`;
      case 'int': case 'float': case 'quota':
        return `<input type="number" ${at} value="${esc(v)}" placeholder="${esc(ph)}" min="${s.min}"${s.max ? ` max="${s.max}"` : ''} step="${s.kind === 'float' ? '0.5' : '1'}">` +
          `<span class="unit">${esc(def.unit || (def.span ? 'segundos' : ''))}</span>${def.span ? '<span class="unit span"></span>' : ''}`;
      default:
        return def.area ? `<textarea ${at} rows="3" spellcheck="false" placeholder="${esc(ph)}">${esc(v)}</textarea>`
          : `<input type="text" ${at} value="${esc(v)}" placeholder="${esc(ph)}" spellcheck="false">`;
    }
  }

  async function showSettings(main, opts) {
    const w = W;
    const list = await fill(main, 'GetServerSettings');
    if (!list) return;
    const byKey = new Map(list.map((s) => [s.key, s]));
    const row = (def) => {
      if (def.head) return `<div class="adm-subhead">${esc(def.head)}</div>`;
      if (def.icon) return `<div class="adm-row"><span class="lbl">${esc(def.label)}</span><div class="ctl"><span class="srv-icon"></span><button type="button" class="btn small set-icon" ${need('b_virtualserver_modify_icon_id')}>Escolher…</button></div></div>`;
      const s = byKey.get(def.key);
      if (!s) return '';
      return `<div class="adm-row"><span class="lbl">${esc(def.label)}</span><div class="ctl">${settingControl(def, s)}` +
        (def.hint ? `<div class="adm-hint">${esc(def.hint)}</div>` : '') + (def.warn ? '<div class="adm-hint warn"></div>' : '') + '</div></div>';
    };
    main.innerHTML = `<div class="set-tabs adm-tabs">${SETTING_TABS.map((t) => `<button type="button" class="set-tab" data-pane="${t.id}">${esc(t.label)}</button>`).join('')}</div>` +
      SETTING_TABS.map((t) => `<div class="adm-pane adm-form" data-pane-box="${t.id}" hidden>${t.rows.map(row).join('')}</div>`).join('') +
      '<div class="adm-save"><span class="n"></span><button type="button" class="btn undo">Desfazer</button><button type="button" class="btn primary save">Salvar</button></div>';

    const show = (id) => {
      w.pane.server = id;
      qa(main, '.set-tab').forEach((b) => b.classList.toggle('active', b.dataset.pane === id));
      qa(main, '[data-pane-box]').forEach((b) => { b.hidden = b.dataset.paneBox !== id; });
      gates();
    };
    const text = (s) => String(s).replace(/\r\n/g, '\n');
    const read = (el) => (el.type === 'checkbox' ? (el.checked ? '1' : '0') : text(el.value));
    const controls = qa(main, '[data-key]');
    const initial = new Map(controls.map((el) => [el.dataset.key, read(el)]));
    const chpw = q(main, '.chpw'), pw = q(main, '[data-key="password"]');
    const changes = () => {
      const out = {};
      controls.forEach((el) => {
        const k = el.dataset.key;
        if (k === 'password' ? chpw && chpw.checked : read(el) !== initial.get(k)) out[k] = read(el);
      });
      return out;
    };
    const defs = new Map(SETTING_TABS.flatMap((t) => t.rows).filter((d) => d.key).map((d) => [d.key, d]));
    const refresh = () => {
      const n = Object.keys(changes()).length;
      q(main, '.adm-save .n').textContent = n ? plural(n, 'mudança não salva', 'mudanças não salvas') : '';
      q(main, '.save').disabled = q(main, '.undo').disabled = !n;
      controls.forEach((el) => {
        const def = defs.get(el.dataset.key) || {}, box = el.closest('.ctl');
        if (def.span) q(box, '.span').textContent = Number(el.value) >= 60 ? '= ' + fmtSpan(el.value) : '';
        if (def.warn) q(box, '.warn').textContent = def.warn[el.value] || '';
      });
    };
    w.dirty = () => Object.keys(changes()).length > 0;
    const drawIcon = () => { q(main, '.srv-icon').innerHTML = w.state.server.iconId ? ic(w.state.server.iconId, 'Ícone do servidor') : '<span class="none">nenhum</span>'; };
    w.onState = drawIcon;
    drawIcon();
    refresh();
    show(opts.pane || w.pane.server || 'geral');
    main.addEventListener('input', refresh);
    main.addEventListener('change', refresh);
    if (chpw) {
      chpw.addEventListener('change', () => {
        pw.dataset.off = chpw.checked ? '' : '1';
        gates();
        if (chpw.checked) { pw.placeholder = 'nova senha (vazio = sem senha)'; pw.focus(); } else pw.value = '';
      });
    }
    main.addEventListener('click', async (e) => {
      const tab = e.target.closest('.set-tab');
      if (tab) { show(tab.dataset.pane); return; }
      if (e.target.closest('.set-icon')) {
        const id = await pickIcon({ tab: w.tab, current: w.state.server.iconId });
        if (id !== null && W === w) act('SetIcon', 'server', 0, id);
        return;
      }
      if (e.target.closest('.undo')) { w.dirty = null; go('server'); return; }
      if (!e.target.closest('.save')) return;
      const ch = changes();
      if (ch.hostmessage_mode === '3' && !(await D.askConfirm({ title: 'Ninguém vai ficar no servidor', text: 'Com o aviso neste modo, quem entrar vê a mensagem e sai em seguida. Só fica quem pode mudar o aviso.', okLabel: 'Salvar assim', danger: true }))) return;
      if (ch.password === '' && byKey.get('password').value === '1' && !(await D.askConfirm({ title: 'Tirar a senha', text: 'O servidor vai aceitar qualquer pessoa, sem senha.', okLabel: 'Tirar a senha', danger: true }))) return;
      if (W !== w || !(await act('SetServerSettings', ch)) || !main.isConnected) return;
      w.dirty = null;
      go('server');
    });
  }

  // ------------------------------------------------------------------ grupos
  // whyGroup: por que não podemos modificar este grupo
  const whyGroup = (g) => lackPower(W.tab, 'i_group_modify_power', g.neededModify);

  function showGroups(main, kind, opts) {
    const w = W, server = kind === 'servergroup';
    let sel = opts.group || w.sel[kind] || 0;
    main.innerHTML = '<div class="adm-split"><div class="adm-side"><div class="list-box adm-list"></div>' +
      `<div class="adm-bar"><button type="button" class="btn small new" ${need('b_virtualserver_' + kind + '_create')}>Novo…</button>` +
      '<button type="button" class="btn small up" title="Subir na lista">↑</button><button type="button" class="btn small down" title="Descer na lista">↓</button></div></div>' +
      '<div class="adm-detail"><div class="adm-head"></div><div class="adm-body"></div></div></div>';
    const listEl = q(main, '.adm-list'), head = q(main, '.adm-head'), body = q(main, '.adm-body');
    const cur = () => groupsOf(kind).find((g) => g.id === sel);

    const badges = (g) => {
      const s = w.state.server, out = [];
      if (g.id === (server ? s.defaultServerGroup : s.defaultChannelGroup)) out.push('padrão');
      if (!server && g.id === s.defaultChannelAdminGroup) out.push('cria canal');
      return out.map((t) => `<span class="id-badge">${t}</span>`).join('');
    };
    const renderList = () => {
      if (listEl.dataset.drag) return;
      const html = groupsOf(kind).map((g) => `<div class="list-item${g.id === sel ? ' selected' : ''}" data-id="${g.id}">${ic(g.iconId, g.name) || '<span class="gicon"></span>'}<span class="t">${esc(g.name)}</span>${badges(g)}</div>`).join('') || empty('nenhum grupo');
      if (listEl._html !== html) { listEl._html = html; listEl.innerHTML = html; }
    };
    const renderHead = () => {
      const g = cur();
      if (!g) { head._html = head.innerHTML = ''; return; }
      const no = whyGroup(g);
      const html = `<div class="adm-title">${ic(g.iconId, g.name)}<b>${esc(g.name)}</b>${badges(g)}</div>` +
        '<div class="adm-bar">' +
        `<button type="button" class="btn small ren" ${why(no)}>Renomear…</button><button type="button" class="btn small ico" ${why(no)}>Ícone…</button>` +
        `<button type="button" class="btn small copy" ${need('b_virtualserver_' + kind + '_create')}>Copiar…</button>` +
        `<button type="button" class="btn small del" ${need('b_virtualserver_' + kind + '_delete')}>Apagar…</button>` +
        `<label class="mode">Nome na árvore: <select class="nm" ${why(no)}>${[[0, 'não'], [1, 'antes do apelido'], [2, 'depois do apelido']].map(([v, t]) => `<option value="${v}"${v === g.nameMode ? ' selected' : ''}>${t}</option>`).join('')}</select></label></div>`;
      if (head._html !== html) { head._html = html; head.innerHTML = html; }
      q(main, '.up').dataset.why = q(main, '.down').dataset.why = no;
    };
    const renderBody = (pane) => {
      const g = cur();
      if (!g) { body.innerHTML = empty('Selecione um grupo.'); return; }
      innerTabs(body, kind, [
        { id: 'perms', label: 'Permissões', show: (box) => permEditor(box, { kind, id: g.id, id2: 0, why: () => { const now = cur(); return now ? whyGroup(now) : ''; }, mine: server ? self().serverGroupIds.includes(g.id) : self().channelGroupId === g.id }) },
        { id: 'members', label: 'Quem está nele', show: (box) => membersPane(box, kind, cur) },
      ], { pane });
    };
    const select = (id, pane) => {
      sel = w.sel[kind] = id;
      renderList(); renderHead(); renderBody(pane); gates();
    };
    w.onState = () => {
      renderList();
      if (sel && !cur()) select((groupsOf(kind)[0] || {}).id || 0); // o grupo aberto foi apagado
      else renderHead();
    };
    const first = groupsOf(kind).find((g) => g.id === sel) || groupsOf(kind)[0];
    select(first ? first.id : 0, opts.pane);

    listEl.addEventListener('click', (e) => { const it = e.target.closest('.list-item'); if (it && Number(it.dataset.id) !== sel) select(Number(it.dataset.id)); });
    const sort = (ids) => { if (ids.join() !== groupsOf(kind).map((g) => g.id).join()) act('SortGroups', kind, ids); };
    sortable(listEl, (ids) => sort(ids.map(Number)));
    const step = (by) => {
      const ids = groupsOf(kind).map((g) => g.id), i = ids.indexOf(sel), j = i + by;
      if (i < 0 || j < 0 || j >= ids.length) return;
      [ids[i], ids[j]] = [ids[j], ids[i]];
      sort(ids);
    };
    q(main, '.up').addEventListener('click', () => step(-1));
    q(main, '.down').addEventListener('click', () => step(1));
    q(main, '.new').addEventListener('click', () => newGroup(kind, 0, select));
    head.addEventListener('change', (e) => {
      if (e.target.matches('.nm')) act('SetPermissions', kind, sel, 0, [{ name: 'i_group_show_name_in_tree', value: Number(e.target.value), negated: false, skip: false }]);
    });
    head.addEventListener('click', async (e) => {
      const g = cur(), b = e.target.closest('button');
      if (!g || !b) return;
      if (b.matches('.ren')) {
        const name = await D.askText({ title: 'Renomear grupo', value: g.name, okLabel: 'Renomear', max: 30, emptyError: 'Informe o nome do grupo.' });
        if (name !== null && name.trim() !== g.name && W === w) act('RenameGroup', kind, g.id, name.trim());
      } else if (b.matches('.ico')) {
        const id = await pickIcon({ tab: w.tab, current: g.iconId });
        if (id !== null && W === w) act('SetIcon', kind, g.id, id);
      } else if (b.matches('.copy')) newGroup(kind, g.id, select);
      else if (b.matches('.del')) deleteGroup(kind, g);
    });
  }

  function newGroup(kind, source, done) {
    const w = W;
    const def = kind === 'servergroup' ? w.state.server.defaultServerGroup : w.state.server.defaultChannelGroup;
    const from = groupsOf(kind).find((g) => g.id === source);
    D.openDialog({
      title: from ? 'Copiar grupo' : kind === 'servergroup' ? 'Novo grupo do servidor' : 'Novo grupo de canal',
      cls: 'small',
      body: '<div class="dlg-form one"><label>Nome:</label><input type="text" class="f-name" maxlength="30" spellcheck="false" data-focus>' +
        `<label>Começar com as permissões de:</label><select class="f-src">${groupOptions(kind)}<option value="0">(vazio)</option></select>` +
        '<div class="muted-text small f-note"></div></div>',
      buttons: [
        { label: 'Cancelar', action: (d) => d.close() },
        { label: 'Criar', primary: true, action: async (d) => {
          const name = d.q('.f-name').value.trim();
          if (!name) { d.setError('Informe o nome do grupo.'); d.q('.f-name').focus(); return; }
          d.setError(''); d.setBusy(true);
          const r = await request(w, 'CreateGroup', [kind, name, Number(d.q('.f-src').value) || 0]);
          d.setBusy(false);
          if (r.error !== undefined) { d.setError(r.error); return; }
          d.close();
          for (let i = 0; i < 15 && W === w; i++) { // a lista de grupos chega logo depois da resposta
            await sync(w);
            if (W === w && groupsOf(kind).some((g) => g.id === r.value)) { if (w.main.isConnected && done) done(r.value); break; }
            await new Promise((ok) => setTimeout(ok, 200));
          }
        } },
      ],
      onOpen: (d) => {
        const src = d.q('.f-src');
        src.value = String(source || def || 0);
        if (!src.value) src.value = '0';
        if (from) d.q('.f-name').value = (from.name + ' (cópia)').slice(0, 30);
        const note = () => { d.q('.f-note').textContent = src.value === '0' && kind === 'servergroup' ? 'Um grupo vazio não dá permissão nenhuma, e quem entra num grupo sai do grupo padrão.' : ''; };
        src.addEventListener('change', note);
        note();
      },
    });
  }
  // sync lê o estado de agora, sem esperar o próximo aviso
  async function sync(w) {
    const st = await request(w, 'GetState', []);
    if (W === w && st.value) setState(D.normalize(st.value));
  }

  async function deleteGroup(kind, g) {
    const w = W;
    const r = await request(w, 'GetGroupMembers', [kind, g.id]);
    if (W !== w) return;
    const n = r.value ? new Set(r.value.map((p) => p.databaseId)).size : -1;
    const people = n < 0 ? 'Não foi possível saber quem está nele (' + r.error + ').' : n === 0 ? 'Ninguém está nele.' : (n === 1 ? '1 pessoa está nele e perde' : n + ' pessoas estão nele e perdem') + ' o que ele permite.';
    const mine = kind === 'servergroup' && self().serverGroupIds.includes(g.id);
    if (await D.askConfirm({ title: 'Apagar grupo', text: 'Apagar o grupo "' + g.name + '"? ' + people + (mine ? ' Você é uma delas.' : '') + ' Não dá para desfazer.', okLabel: 'Apagar', danger: true }) && W === w) act('DeleteGroup', kind, g.id);
  }

  // sortable: arrastar os itens de uma lista para mudar a ordem
  function sortable(list, onDrop) {
    list.addEventListener('mousedown', (e) => {
      const it = e.target.closest('.list-item');
      if (!it || e.button !== 0) return;
      let active = false, before = null;
      const items = () => qa(list, '.list-item');
      const move = (ev) => {
        if (!active && Math.abs(ev.clientY - e.clientY) < 6) return;
        active = true;
        list.dataset.drag = '1';
        it.classList.add('dragged');
        before = items().find((x) => { const r = x.getBoundingClientRect(); return ev.clientY < r.top + r.height / 2; }) || null;
        items().forEach((x) => x.classList.toggle('ins', x === before));
        list.classList.toggle('ins-end', !before);
      };
      const up = (ev) => {
        document.removeEventListener('mousemove', move);
        document.removeEventListener('mouseup', up);
        window.removeEventListener('blur', up);
        delete list.dataset.drag;
        items().forEach((x) => x.classList.remove('ins', 'dragged'));
        list.classList.remove('ins-end');
        if (!active || ev.type === 'blur' || !it.isConnected || before === it) return;
        const ids = items().filter((x) => x !== it).map((x) => x.dataset.id);
        ids.splice(before ? ids.indexOf(before.dataset.id) : ids.length, 0, it.dataset.id);
        onDrop(ids);
      };
      document.addEventListener('mousemove', move);
      document.addEventListener('mouseup', up);
      window.addEventListener('blur', up);
    });
  }

  // confirmLeaveGroup: tirar de si mesmo um grupo pode não ter volta
  const confirmLeaveGroup = (name) => D.askConfirm({ title: 'Sair do grupo', text: 'Você vai sair do grupo "' + name + '" e perder o que ele permite. Se for ele que deixa você administrar o servidor, só outra pessoa (ou uma chave de privilégio) põe você de volta.', okLabel: 'Sair do grupo', danger: true });

  function membersPane(box, kind, cur) {
    const w = W, server = kind === 'servergroup';
    const g = cur();
    const isDefault = g.id === (server ? w.state.server.defaultServerGroup : w.state.server.defaultChannelGroup);
    if (isDefault) {
      box.innerHTML = empty(server ? 'Este é o grupo padrão: está nele quem não tem nenhum outro grupo do servidor.' : 'Este é o grupo de canal padrão: está nele quem não recebeu outro grupo num canal.');
      return;
    }
    const lack = lackOf(w.tab, ['b_virtualserver_' + kind + '_client_list']);
    box.innerHTML = `<div class="adm-bar"><button type="button" class="btn small add" ${why(whyMember(w.tab, g, true))}>Adicionar pessoa…</button><span class="muted-text n"></span></div><div class="list-box adm-list tall"></div>`;
    const list = q(box, '.adm-list');
    let people = [];
    const load = async () => {
      if (lack) { list.innerHTML = empty('Você não pode ver quem está neste grupo: ' + lack + '.'); return; }
      const got = await fill(list, 'GetGroupMembers', kind, g.id);
      if (!got) return;
      people = got;
      q(box, '.n').textContent = people.length ? plural(people.length, 'pessoa', 'pessoas') : '';
      const no = whyMember(w.tab, cur() || g, false);
      list.innerHTML = people.map((p, i) => `<div class="list-item" data-i="${i}"><span class="on${p.clientId ? ' yes' : ''}" title="${p.clientId ? 'conectado' : 'não está conectado'}"></span><span class="t">${esc(personName(p))}</span>` +
        (server ? '' : `<span class="muted-text">em ${esc(channelName(p.channelId))}</span>`) +
        `<button type="button" class="rm" title="Tirar do grupo" ${why(no)}>×</button></div>`).join('') || empty('Ninguém está neste grupo.');
      gates();
    };
    box.addEventListener('click', async (e) => {
      if (e.target.closest('.add')) {
        const r = await pickPerson({ title: 'Pôr alguém em "' + g.name + '"', okLabel: 'Adicionar', channel: !server });
        if (r && W === w && await act('AddGroupMember', kind, g.id, r.databaseId, r.channelId)) load();
        return;
      }
      const rm = e.target.closest('.rm');
      if (!rm) return;
      const p = people[Number(rm.closest('[data-i]').dataset.i)];
      if (server && p.databaseId === self().databaseId && !(await confirmLeaveGroup(g.name))) return;
      if (W === w && await act('RemoveGroupMember', kind, g.id, p.databaseId, p.channelId || 0)) load();
    });
    load();
  }

  // ------------------------------------------------------------------ editor de permissões
  // Perder uma destas pode deixar a pessoa sem como voltar atrás.
  const CRITICAL = ['i_permission_modify_power', 'b_permission_modify_power_ignore', 'i_group_modify_power', 'i_client_permission_modify_power',
    'i_channel_permission_modify_power', 'b_virtualserver_servergroup_permission_list', 'b_virtualserver_servergroup_list', 'i_group_member_add_power', 'b_virtualserver_select'];
  const LIST_PERM = {
    servergroup: 'b_virtualserver_servergroup_permission_list', channelgroup: 'b_virtualserver_channelgroup_permission_list', channel: 'b_virtualserver_channel_permission_list',
    client: 'b_virtualserver_client_permission_list', channelclient: 'b_virtualserver_channelclient_permission_list',
  };
  // whyPerms: por que não podemos mudar permissões em geral
  const whyPerms = () => (value(W.tab, 'b_permission_modify_power_ignore') ? '' : lackOf(W.tab, ['i_permission_modify_power']));

  // t: { kind, id, id2, why() → '' ou o que falta, mine: vale para nós }
  async function permEditor(box, t) {
    const w = W;
    const negated = t.kind === 'servergroup', skip = t.kind === 'servergroup' || t.kind === 'client';
    const lack = lackOf(w.tab, [LIST_PERM[t.kind]]);
    if (lack) { box.innerHTML = empty('Você não pode ver estas permissões: ' + lack + '.'); return; }
    const perms = await fill(box, 'GetPermissions', t.kind, t.id, t.id2);
    if (!perms) return;
    let cat;
    try { cat = await catalog(); } catch (e) { box.innerHTML = empty(D.errText(e)); return; }
    if (!box.isConnected) return;
    const set = new Map(perms.map((p) => [p.name, p]));
    const known = new Set(cat.map((p) => p.name));
    // uma permissão que o servidor não descreveu também aparece, para poder ser tirada
    const all = cat.concat(perms.filter((p) => !known.has(p.name)).map((p) => ({ name: p.name, text: '', desc: '', category: 'Outras', bool: p.name.startsWith('b_') })));
    const cats = Array.from(new Set(all.map((p) => p.category)));
    const info = new Map(all.map((p) => [p.name, p]));
    const cols = 3 + (negated ? 1 : 0) + (skip ? 1 : 0);

    const control = (p) => {
      const cur = set.get(p.name);
      if (p.name === 'i_icon_id') return `<button type="button" class="btn small ico">${cur ? ic(cur.value >>> 0) || 'nº ' + cur.value : 'Escolher…'}</button>`;
      if (p.bool) return `<select class="pv"><option value="">—</option><option value="1"${cur && cur.value ? ' selected' : ''}>Sim</option><option value="0"${cur && !cur.value ? ' selected' : ''}>Não</option></select>`;
      return `<input type="number" class="pv" value="${cur ? Number(cur.value) : ''}" placeholder="—" title="Vazio = não definida; −1 = sem limite">`;
    };
    const cells = (p) => {
      const cur = set.get(p.name);
      const box2 = (cls, on, label) => `<td class="c"><input type="checkbox" class="${cls}" aria-label="${label}"${cur ? '' : ' data-off="1"'}${on ? ' checked' : ''}></td>`;
      return `<td class="pname"><div>${esc(p.text || p.desc || p.name)}</div><div class="tech">${esc(p.name)}</div></td><td class="pval">${control(p)}</td>` +
        (negated ? box2('pn', cur && cur.negated, 'Negado') : '') + (skip ? box2('ps', cur && cur.skip, 'Pular') : '') +
        `<td class="c">${cur ? '<button type="button" class="rm" title="Deixar de definir aqui">×</button>' : ''}</td>`;
    };
    box.innerHTML = `<div class="adm-bar"><input type="text" class="f-find" placeholder="Procurar permissão" spellcheck="false"><select class="f-cat"><option value="">Todas as categorias</option>${cats.map((c) => `<option>${esc(c)}</option>`).join('')}</select>` +
      '<label class="check"><input type="checkbox" class="f-set"> só as definidas</label></div>' +
      `<div class="grid-box perm-box"><table class="grid"><thead><tr><th>Permissão</th><th>Valor</th>${negated ? '<th class="c" title="Vale o menor valor entre os grupos da pessoa, e não o maior">Negado</th>' : ''}${skip ? '<th class="c" title="O grupo de canal e o canal não mudam este valor">Pular</th>' : ''}<th></th></tr></thead><tbody>` +
      cats.map((c) => `<tr class="cat" data-cat="${esc(c)}"><td colspan="${cols}">${esc(c)}</td></tr>` + all.filter((p) => p.category === c).map((p) => `<tr data-p="${esc(p.name)}">${cells(p)}</tr>`).join('')).join('') +
      '</tbody></table></div>';
    const trs = qa(box, 'tr[data-p]');
    const text = new Map(trs.map((tr) => { const p = info.get(tr.dataset.p); return [tr, fold([p.text, p.desc, p.name].join(' '))]; }));
    const filter = () => {
      const words = fold(q(box, '.f-find').value).split(/\s+/).filter(Boolean), c = q(box, '.f-cat').value, only = q(box, '.f-set').checked;
      const shown = new Set();
      trs.forEach((tr) => {
        const p = info.get(tr.dataset.p);
        const ok = (!c || p.category === c) && (!only || set.has(p.name)) && words.every((x) => text.get(tr).includes(x));
        tr.hidden = !ok;
        if (ok) shown.add(p.category);
      });
      qa(box, 'tr.cat').forEach((tr) => { tr.hidden = !shown.has(tr.dataset.cat); });
    };
    const lock = () => { // o que não podemos mudar fica à vista, esmaecido
      const no = whyPerms() || (t.why ? t.why() : '');
      qa(box, 'tbody input, tbody select, tbody button').forEach((el) => { el.dataset.why = no; });
    };
    const redraw = (name) => {
      const tr = trs.find((x) => x.dataset.p === name);
      tr.classList.toggle('set', set.has(name));
      tr.innerHTML = cells(info.get(name));
      lock(); gates();
    };
    trs.forEach((tr) => tr.classList.toggle('set', set.has(tr.dataset.p)));
    lock(); gates();

    // risk: a mudança pode tirar de nós o que permite desfazê-la
    const risk = (name, next) => {
      const cur = set.get(name);
      if (t.kind.endsWith('group') && name === 'i_group_needed_modify_power') {
        const have = value(w.tab, 'i_group_modify_power');
        return have !== undefined && have !== -1 && next && next.value > have ? 'Você não vai mais conseguir mudar este grupo: o seu poder é ' + have + '.' : '';
      }
      if (!t.mine || !CRITICAL.includes(name)) return '';
      const power = (p) => (!p ? 0 : p.value === -1 ? Infinity : p.value);
      return power(next) < power(cur) || (next && next.negated && !(cur && cur.negated)) ? 'Isto vale para você: pode tirar de você o que permite desfazer a mudança.' : '';
    };
    const apply = async (name, next) => {
      const danger = risk(name, next);
      if (danger && !(await D.askConfirm({ title: 'Mudar a sua própria permissão', text: '“' + permText(w.tab, name) + '”. ' + danger, okLabel: 'Mudar assim mesmo', danger: true }))) { if (box.isConnected) redraw(name); return; }
      if (W !== w) return;
      const ok = next ? await act('SetPermissions', t.kind, t.id, t.id2, [next]) : await act('RemovePermissions', t.kind, t.id, t.id2, [name]);
      if (ok) {
        if (next) set.set(name, next); else set.delete(name);
        w.powers.delete(t.kind + ':' + t.id);
      }
      if (box.isConnected) redraw(name); // recusada: volta ao que era
    };
    box.addEventListener('input', (e) => { if (e.target.matches('.f-find')) filter(); });
    box.addEventListener('change', (e) => {
      if (e.target.matches('.f-cat, .f-set')) { filter(); return; }
      const tr = e.target.closest('tr[data-p]');
      if (!tr) return;
      const name = tr.dataset.p, cur = set.get(name), field = q(tr, '.pv');
      const raw = field ? field.value.trim() : String(cur ? cur.value : '');
      if (raw === '') { if (cur) apply(name, null); else redraw(name); return; }
      const v = Math.trunc(Number(raw));
      if (!Number.isFinite(v) || Math.abs(v) > 2147483647) { w.dlg.setError('Use um número de −2147483647 a 2147483647.'); redraw(name); return; }
      const on = (sel) => { const el = q(tr, sel); return !!(el && el.checked); };
      apply(name, { name, value: v, negated: on('.pn'), skip: on('.ps') });
    });
    box.addEventListener('click', async (e) => {
      const tr = e.target.closest('tr[data-p]');
      if (!tr) return;
      if (e.target.closest('.rm')) { apply(tr.dataset.p, null); return; }
      if (e.target.closest('.ico')) {
        const cur = set.get('i_icon_id');
        const id = await pickIcon({ tab: w.tab, current: cur ? cur.value >>> 0 : 0 });
        if (id !== null && W === w && (id || cur)) apply('i_icon_id', id ? { name: 'i_icon_id', value: id, negated: false, skip: false } : null);
      }
    });
  }

  // ------------------------------------------------------------------ ícones
  const BUILTIN = [100, 200, 300, 500, 600];
  const tile = (tab, id, text, on) => `<button type="button" class="icon-tile${on ? ' selected' : ''}" data-icon-id="${id}" title="${esc(text)}">${D.iconHtml({ id, title: text, tab })}</button>`;

  function pickIcon(o) {
    return new Promise((resolve) => {
      let done = false;
      const finish = (v) => { if (!done) { done = true; resolve(v); } };
      const w = { tab: o.tab };
      const ask = async (name, ...args) => { try { return { value: await D.callOn(w.tab, name, ...args) }; } catch (e) { return { error: D.errText(e) }; } };
      const load = async (d) => {
        const r = await ask('ListIcons');
        if (d.closed) return;
        const box = d.q('.icon-grid.srv');
        box.innerHTML = r.error !== undefined ? empty(r.error)
          : (r.value || []).map((x) => tile(w.tab, x.id, x.uses.length ? 'Em uso: ' + x.uses.join(', ') : 'Ícone ' + x.id, x.id === o.current)).join('') || empty('O servidor ainda não tem ícones. Envie imagens para usar.');
      };
      const dlg = D.openDialog({
        title: 'Escolher ícone',
        cls: 'mid',
        body: `<div class="adm-subhead">Do TeamSpeak</div><div class="icon-grid std"></div><div class="adm-subhead">Deste servidor</div><div class="icon-grid srv list-box">${LOADING}</div>`,
        buttons: [
          { label: 'Enviar imagens…', key: 'up', action: async (d) => {
            d.setError(''); d.setBusy(true);
            const r = await ask('UploadIcons');
            d.setBusy(false);
            if (d.closed) return;
            d.setError(r.error !== undefined ? r.error : r.value.errors.join('; '));
            if (r.value && r.value.ids.length) load(d);
          } },
          { label: 'Sem ícone', push: true, action: (d) => { finish(0); d.close(); } },
          { label: 'Cancelar', action: (d) => d.close() },
        ],
        onOpen: (d) => {
          d.q('.std').innerHTML = BUILTIN.map((id) => tile(w.tab, id, '', id === o.current)).join('');
          const up = q(d.el, '[data-key="up"]'), no = lackOf(w.tab, ['b_icon_manage']);
          if (no) { up.disabled = true; up.title = no; }
          load(d);
        },
        onClose: () => finish(null),
      });
      dlg.el.addEventListener('click', (e) => {
        const b = e.target.closest('[data-icon-id]');
        if (b) { finish(Number(b.dataset.iconId)); dlg.close(); }
      });
    });
  }

  function showIcons(main) {
    const w = W;
    const picked = new Set();
    let icons = [];
    main.innerHTML = `<div class="adm-bar"><button type="button" class="btn small up" ${need('b_icon_manage')}>Enviar imagens…</button><button type="button" class="btn small del" data-off="1" ${need('b_icon_manage')}>Apagar…</button><span class="muted-text n"></span></div>` +
      '<div class="icon-grid list-box fillh"></div><div class="icon-info muted-text">As imagens são reduzidas para 16×16 ao enviar. Clique num ícone para ver onde ele é usado.</div>';
    const grid = q(main, '.icon-grid'), info = q(main, '.icon-info'), del = q(main, '.del');
    const draw = () => {
      qa(grid, '.icon-tile').forEach((b) => b.classList.toggle('selected', picked.has(Number(b.dataset.iconId))));
      del.dataset.off = picked.size ? '' : '1';
      del.textContent = picked.size > 1 ? 'Apagar ' + picked.size + '…' : 'Apagar…';
      const one = picked.size === 1 && icons.find((x) => picked.has(x.id));
      if (one) info.textContent = 'Ícone ' + one.id + ' · ' + D.fmtBytes(one.size) + (one.modified ? ' · enviado em ' + D.fmtDate(one.modified) : '') + ' · ' + (one.uses.length ? 'em uso por: ' + one.uses.join(', ') : 'não está em uso por nada que esteja à vista');
      gates();
    };
    const load = async () => {
      const got = await fill(grid, 'ListIcons');
      if (!got) return;
      icons = got;
      picked.clear();
      grid.innerHTML = icons.map((x) => tile(w.tab, x.id, x.uses.length ? 'Em uso: ' + x.uses.join(', ') : 'Sem uso à vista')).join('') || empty('O servidor ainda não tem ícones.');
      q(main, '.n').textContent = icons.length ? plural(icons.length, 'ícone', 'ícones') : '';
      draw();
    };
    main.addEventListener('click', async (e) => {
      const b = e.target.closest('[data-icon-id]');
      if (b) { const id = Number(b.dataset.iconId); if (!picked.delete(id)) picked.add(id); draw(); return; }
      if (e.target.closest('.up')) {
        const r = await act('UploadIcons');
        if (!r || W !== w || !grid.isConnected) return;
        if (r.value.errors.length) w.dlg.setError(r.value.errors.join('; '));
        if (r.value.ids.length) load();
      } else if (e.target.closest('.del')) {
        const list = icons.filter((x) => picked.has(x.id));
        const uses = Array.from(new Set(list.flatMap((x) => x.uses)));
        const ok = await D.askConfirm({ title: 'Apagar ícones', okLabel: 'Apagar', danger: true,
          text: (list.length === 1 ? 'Apagar este ícone?' : 'Apagar estes ' + list.length + ' ícones?') + (uses.length ? ' Ficam sem ícone: ' + uses.join(', ') + '.' : ' Nada que esteja à vista usa ' + (list.length === 1 ? 'ele' : 'eles') + '; quem não está conectado pode usar.') });
        if (!ok || W !== w) return;
        for (const x of list) if (!(await act('DeleteIcon', x.id))) break;
        if (grid.isConnected) load();
      }
    });
    load();
  }

  // ------------------------------------------------------------------ canais
  // [o que a pessoa faz, o poder que ela tem, o poder que o canal exige]
  const ACCESS = [
    ['Entrar', 'i_channel_join_power', 'i_channel_needed_join_power'],
    ['Ver quem está no canal', 'i_channel_subscribe_power', 'i_channel_needed_subscribe_power'],
    ['Falar', 'i_client_talk_power', 'i_client_needed_talk_power'],
    ['Ver a descrição', 'i_channel_description_view_power', 'i_channel_needed_description_view_power'],
    ['Ver os arquivos', 'i_ft_file_browse_power', 'i_ft_needed_file_browse_power'],
    ['Baixar arquivos', 'i_ft_file_download_power', 'i_ft_needed_file_download_power'],
    ['Enviar arquivos', 'i_ft_file_upload_power', 'i_ft_needed_file_upload_power'],
    ['Editar o canal', 'i_channel_modify_power', 'i_channel_needed_modify_power'],
    ['Apagar o canal', 'i_channel_delete_power', 'i_channel_needed_delete_power'],
  ];

  function showChannels(main, opts) {
    const w = W;
    let sel = opts.channel || w.sel.channel || w.state.self.channelId;
    main.innerHTML = '<div class="adm-split"><div class="adm-side"><div class="list-box adm-list"></div></div><div class="adm-detail"><div class="adm-head"></div><div class="adm-body"></div></div></div>';
    const listEl = q(main, '.adm-list'), head = q(main, '.adm-head'), body = q(main, '.adm-body');
    const cur = () => w.state.channels.find((c) => c.id === sel);
    const renderList = () => {
      const html = w.state.channels.map((c) => `<div class="list-item${c.id === sel ? ' selected' : ''}" data-id="${c.id}" style="padding-left:${7 + (c.depth || 0) * 12}px"><span class="t">${esc(D.channelLabel(c))}</span>${ic(c.iconId)}</div>`).join('');
      if (listEl._html !== html) { listEl._html = html; listEl.innerHTML = html; }
    };
    const renderHead = () => {
      const c = cur();
      const html = c ? `<div class="adm-title">${ic(c.iconId)}<b>${esc(D.channelLabel(c))}</b><button type="button" class="btn small ico" ${why(whyPerms())}>Ícone…</button></div>` : '';
      if (head._html !== html) { head._html = html; head.innerHTML = html; }
    };
    const select = (id, pane) => {
      sel = w.sel.channel = id;
      renderList(); renderHead();
      if (!cur()) { body.innerHTML = empty('Selecione um canal.'); gates(); return; }
      innerTabs(body, 'channel', [
        { id: 'access', label: 'Quem pode', show: (box) => accessPane(box, id) },
        { id: 'perms', label: 'Todas as permissões', show: (box) => permEditor(box, { kind: 'channel', id, id2: 0 }) },
      ], { pane });
      gates();
    };
    w.onState = () => { renderList(); if (sel && !cur()) select((w.state.channels[0] || {}).id || 0); else renderHead(); };
    select(cur() ? sel : (w.state.channels[0] || {}).id || 0, opts.pane);
    const it = q(listEl, '.selected');
    if (it) it.scrollIntoView({ block: 'nearest' });
    listEl.addEventListener('click', (e) => { const x = e.target.closest('.list-item'); if (x && Number(x.dataset.id) !== sel) select(Number(x.dataset.id)); });
    head.addEventListener('click', async (e) => {
      const c = cur();
      if (!c || !e.target.closest('.ico')) return;
      const id = await pickIcon({ tab: w.tab, current: c.iconId });
      if (id !== null && W === w) act('SetIcon', 'channel', c.id, id);
    });
  }

  // groupPowers lê os poderes de cada grupo, para dizer quem passa em cada
  // exigência. Um grupo por vez: muitos pedidos juntos esbarram na proteção
  // do servidor contra excesso de comandos.
  async function groupPowers(box) {
    const w = W;
    const all = groupsOf('servergroup').map((g) => ['servergroup', g]).concat(groupsOf('channelgroup').map((g) => ['channelgroup', g]));
    const out = [];
    for (let i = 0; i < all.length; i++) {
      const [kind, g] = all[i], key = kind + ':' + g.id;
      if (!w.powers.has(key)) {
        box.innerHTML = empty('Lendo os grupos (' + (i + 1) + ' de ' + all.length + ')…');
        const r = lackOf(w.tab, [LIST_PERM[kind]]) ? { error: '' } : await request(w, 'GetPermissions', [kind, g.id, 0]);
        if (!box.isConnected) return null;
        w.powers.set(key, r.error !== undefined ? null : new Map(r.value.map((p) => [p.name, p.value])));
      }
      if (w.powers.get(key)) out.push({ kind, name: g.name, powers: w.powers.get(key) });
    }
    return out;
  }

  async function accessPane(box, channelID) {
    const w = W;
    const lack = lackOf(w.tab, [LIST_PERM.channel]);
    if (lack) { box.innerHTML = empty('Você não pode ver as permissões do canal: ' + lack + '.'); return; }
    const perms = await fill(box, 'GetPermissions', 'channel', channelID, 0);
    if (!perms) return;
    const needed = new Map(perms.map((p) => [p.name, p.value]));
    const groups = await groupPowers(box);
    if (!groups) return;
    const has = (g, power, v) => { const p = g.powers.get(power) || 0; return p === -1 || p >= v; };
    const names = (power, v, kind) => groups.filter((g) => g.kind === kind && has(g, power, v)).map((g) => g.name);
    const who = (power, v) => {
      if (v <= 0) return 'Todos';
      const s = names(power, v, 'servergroup'), c = names(power, v, 'channelgroup');
      return [s.join(', '), c.length ? 'no canal: ' + c.join(', ') : ''].filter(Boolean).join(' · ') || 'Nenhum grupo';
    };
    const optionText = (power, v) => (v > 0 ? 'Poder ' + v + ': ' : '') + who(power, v);
    const draw = () => {
      box.innerHTML = '<div class="adm-access">' + ACCESS.map(([label, power, key], i) => {
        const cur = Math.max(0, needed.get(key) || 0);
        const values = new Set([0]);
        groups.forEach((g) => { const p = g.powers.get(power) || 0; if (p > 0) values.add(p); });
        const list = Array.from(values).sort((a, b) => a - b);
        const known = list.includes(cur);
        return `<div class="adm-row"><span class="lbl">${esc(label)}</span><div class="ctl"><select data-i="${i}" ${why(whyPerms())}>` +
          list.map((v) => `<option value="${v}"${v === cur ? ' selected' : ''}>${esc(optionText(power, v))}</option>`).join('') +
          `<option value="other"${known ? '' : ' selected'}>${known ? 'Outro poder…' : esc(optionText(power, cur))}</option></select></div></div>`;
      }).join('') + '</div><div class="muted-text small">Cada opção mostra os grupos que passam. Vale o poder que a pessoa tem: quem está em mais de um grupo passa pelo maior deles.' +
        (groups.length ? '' : ' Não foi possível ler as permissões dos grupos.') + '</div>';
      gates();
    };
    draw();
    box.addEventListener('change', async (e) => {
      const el = e.target.closest('select[data-i]');
      if (!el) return;
      const [label, , key] = ACCESS[Number(el.dataset.i)];
      let v = Number(el.value);
      if (el.value === 'other') {
        const raw = await D.askText({ title: label, text: 'Poder exigido para “' + label.toLowerCase() + '” (0 = todos):', value: String(needed.get(key) || 0), max: 9 });
        v = raw === null ? NaN : Math.trunc(Number(raw));
        if (raw !== null && !(v >= 0)) w.dlg.setError('Use um número a partir de 0.');
      }
      if (v >= 0 && W === w) {
        const ok = v > 0 ? await act('SetPermissions', 'channel', channelID, 0, [{ name: key, value: v, negated: false, skip: false }])
          : needed.has(key) ? await act('RemovePermissions', 'channel', channelID, 0, [key]) : true;
        if (ok) { if (v > 0) needed.set(key, v); else needed.delete(key); }
      }
      if (box.isConnected) draw();
    });
  }

  // ------------------------------------------------------------------ pessoas
  const personName = (p) => p.nickname || 'pessoa nº ' + p.databaseId;
  const PAGE = 50;

  // onlinePeople: quem está conectado e à vista, sem perguntar ao servidor
  const onlinePeople = (w) => w.state.clients.filter((c) => c.type === 0 && c.databaseId > 0)
    .map((c) => ({ databaseId: c.databaseId, uid: c.uid, nickname: c.nickname, clientId: c.id }));

  function pickPerson(o) {
    const w = W;
    return new Promise((resolve) => {
      let done = false, sel = null, people = onlinePeople(w), seq = 0;
      const finish = (v) => { if (!done) { done = true; resolve(v); } };
      const draw = (d) => {
        d.q('.adm-list').innerHTML = people.map((p, i) => `<div class="list-item" data-i="${i}"><span class="on${p.clientId ? ' yes' : ''}"></span><span class="t">${esc(personName(p))}</span></div>`).join('') || empty('Ninguém encontrado.');
      };
      const submit = (d) => {
        if (!sel) { d.setError('Escolha uma pessoa.'); return; }
        const channelId = o.channel ? Number(d.q('.f-ch').value) || 0 : 0;
        finish({ databaseId: sel.databaseId, channelId, person: sel });
        d.close();
      };
      const dlg = D.openDialog({
        title: o.title,
        cls: 'small',
        body: '<div class="dlg-form one"><input type="text" class="f-find" placeholder="Procurar por apelido ou identidade" spellcheck="false" data-no-enter="1" data-focus>' +
          '<div class="list-box adm-list pick"></div>' + (o.channel ? `<label>No canal:</label><select class="f-ch">${channelOptions()}</select>` : '') + '</div>',
        buttons: [{ label: 'Cancelar', action: (d) => d.close() }, { label: o.okLabel || 'OK', primary: true, action: submit }],
        onOpen: (d) => { draw(d); if (o.channel) d.q('.f-ch').value = String(w.state.self.channelId); },
        onClose: () => finish(null),
      });
      const find = D.debounce(async () => {
        const text = dlg.q('.f-find').value.trim(), mine = ++seq;
        dlg.setError('');
        sel = null;
        const local = onlinePeople(w).filter((p) => fold(p.nickname).includes(fold(text)) || p.uid === text);
        people = local;
        draw(dlg);
        if (text.length < 2) return;
        const r = await findPeople(w, text);
        if (dlg.closed || mine !== seq) return;
        if (r.error !== undefined) { dlg.setError('Só quem está conectado: ' + r.error); return; }
        const seen = new Set(local.map((p) => p.databaseId));
        people = local.concat(r.people.filter((p) => !seen.has(p.databaseId)));
        draw(dlg);
      }, 350);
      dlg.q('.f-find').addEventListener('input', find);
      dlg.q('.adm-list').addEventListener('click', (e) => { const it = e.target.closest('[data-i]'); if (it) { sel = people[Number(it.dataset.i)]; dlg.qa('.adm-list .list-item').forEach((x) => x.classList.toggle('selected', x === it)); } });
      dlg.q('.adm-list').addEventListener('dblclick', (e) => { if (e.target.closest('[data-i]') && sel) submit(dlg); });
    });
  }

  function showPeople(main, opts) {
    const w = W;
    let start = 0, total = 0, hidden = 0, people = [], sel = opts.databaseId || 0, searching = '', lack = '';
    main.innerHTML = '<div class="adm-split people"><div class="adm-side">' +
      '<input type="text" class="f-find" placeholder="Procurar pessoa" title="Por parte do apelido ou pela identidade inteira" spellcheck="false"><div class="list-box adm-list"></div>' +
      '<div class="adm-bar"><button type="button" class="btn small prev" data-off="1" data-need="" title="Página anterior">‹</button><span class="muted-text n"></span><button type="button" class="btn small next" data-off="1" data-need="" title="Próxima página">›</button></div></div>' +
      '<div class="adm-detail"></div></div>';
    const listEl = q(main, '.adm-list'), detail = () => q(main, '.adm-detail'), find = q(main, '.f-find');
    const draw = () => {
      const online = new Set(onlinePeople(w).map((p) => p.databaseId));
      listEl.innerHTML = people.map((p, i) => `<div class="list-item${p.databaseId === sel ? ' selected' : ''}" data-i="${i}" title="${esc(p.lastConnected ? 'última vez: ' + D.fmtDate(p.lastConnected) : '')}"><span class="on${online.has(p.databaseId) ? ' yes' : ''}"></span><span class="t">${esc(personName(p))}</span></div>`).join('') || empty(searching ? 'Ninguém encontrado.' : 'Ninguém.');
      q(main, '.n').textContent = lack ? 'só quem está conectado: ' + lack : searching ? (total > people.length ? people.length + ' de ' + total : '') : total ? (start + 1 - (start ? hidden : 0)) + '–' + (Math.min(start + PAGE, total) - hidden) + ' de ' + (total - hidden) : '';
      q(main, '.prev').dataset.off = !searching && start > 0 ? '' : '1';
      q(main, '.next').dataset.off = !searching && start + PAGE < total ? '' : '1';
      gates();
    };
    let seq = 0;
    const load = async () => {
      const mine = ++seq;
      searching = find.value.trim();
      lack = searching ? '' : lackOf(w.tab, ['b_virtualserver_client_dblist']);
      if (!lack) {
        let page;
        if (searching) {
          listEl.innerHTML = LOADING;
          page = await findPeople(w, searching);
          if (mine !== seq || !listEl.isConnected) return;
          lack = page.error || '';
        } else {
          page = await fill(listEl, 'ListPeople', start, PAGE);
          if (!page || mine !== seq) return;
          if (!start) hidden = page.hidden || 0; // o usuário interno do servidor, que conta no total
        }
        people = page.people || [];
        total = page.total || 0;
      }
      if (lack) { // sem a lista guardada, ainda dá para ver quem está conectado
        people = onlinePeople(w).filter((p) => fold(p.nickname).includes(fold(searching)) || p.uid === searching);
        total = people.length; start = 0;
      }
      draw();
    };
    const select = (id, pane, focus) => { sel = id; draw(); personPane(detail(), id, pane, focus); };
    find.addEventListener('input', D.debounce(() => { if (find.isConnected) { start = 0; load(); } }, 400));
    q(main, '.prev').addEventListener('click', () => { start = Math.max(0, start - PAGE); load(); });
    q(main, '.next').addEventListener('click', () => { start += PAGE; load(); });
    listEl.addEventListener('click', (e) => { const it = e.target.closest('[data-i]'); if (it) select(people[Number(it.dataset.i)].databaseId); });
    if (sel) personPane(detail(), sel, opts.pane, opts.focus); else detail().innerHTML = empty('Selecione uma pessoa.');
    load();
  }

  async function personPane(box, databaseId, pane, focus) {
    const w = W;
    box = replaceBox(box);
    const p = await fill(box, 'GetPerson', databaseId);
    if (!p) return;
    box.innerHTML = `<div class="adm-head"><div class="adm-title"><b>${esc(personName(p))}</b>${p.clientId ? '<span class="id-badge use">conectado</span>' : ''}</div></div><div class="adm-body"></div>`;
    innerTabs(q(box, '.adm-body'), 'person', [
      { id: 'data', label: 'Dados e grupos', show: (b) => personData(b, p, focus) },
      { id: 'perms', label: 'Permissões', show: (b) => personPerms(b, p) },
      { id: 'why', label: 'Por que pode ou não', show: (b) => explainPane(b, p) },
    ], { pane });
  }
  function personData(box, p, focus) {
    const w = W, me = p.databaseId === self().databaseId;
    const kv = (k, v) => `<span class="k">${k}:</span><span class="v">${v}</span>`;
    const date = (t) => (t ? esc(D.fmtDate(t)) : '<span class="none">—</span>');
    box.innerHTML = '<div class="kv">' + kv('Identidade', `<span class="sel">${esc(p.uid)}</span>`) + kv('Número', String(p.databaseId)) + kv('Primeira vez', date(p.created)) + kv('Última vez', date(p.lastConnected)) +
      kv('Conexões', String(p.connections)) + kv('Último IP', p.lastIp ? '<button type="button" class="btn small ip">Mostrar</button>' : '<span class="none">o servidor não informou</span>') + '</div>' +
      '<div class="adm-subhead">Grupos do servidor</div><div class="adm-checks">' +
      groupsOf('servergroup').map((g) => {
        const def = g.id === w.state.server.defaultServerGroup;
        const on = p.serverGroups.includes(g.id);
        // no grupo padrão está quem não tem outro: não se põe nem se tira ninguém dele
        return `<label class="check"><input type="checkbox" data-g="${g.id}"${on ? ' checked' : ''} ${def ? 'data-off="1" data-need=""' : why(whyMember(w.tab, g, !on))}>${ic(g.iconId, g.name)}<span>${esc(g.name)}${def ? ' (padrão)' : ''}</span></label>`;
      }).join('') + '</div>' +
      `<div class="adm-subhead">Anotação</div><textarea class="f-note" rows="3" maxlength="200" ${need('b_client_modify_dbproperties')}>${esc(p.description)}</textarea>` +
      `<div class="adm-bar"><button type="button" class="btn small save-note" data-off="1" ${need('b_client_modify_dbproperties')}>Salvar anotação</button><span class="grow"></span>` +
      `<button type="button" class="btn small ico" ${why(whyPerms())}>Ícone…</button>` +
      (me ? '' : `<button type="button" class="btn small complain" ${need('i_client_complain_power')}>Reclamar…</button><button type="button" class="btn small ban" ${need('b_client_ban_create')}>Banir…</button>`) + '</div>';
    const note = q(box, '.f-note'), save = q(box, '.save-note');
    note.addEventListener('input', () => { save.dataset.off = note.value === p.description ? '1' : ''; gates(); });
    if (focus === 'note' && !lackOf(w.tab, ['b_client_modify_dbproperties'])) { note.focus(); note.scrollIntoView({ block: 'nearest' }); }
    box.addEventListener('change', async (e) => {
      const el = e.target.closest('[data-g]');
      if (!el) return;
      const id = Number(el.dataset.g), g = groupsOf('servergroup').find((x) => x.id === id) || { name: '' };
      if (!el.checked && me && !(await confirmLeaveGroup(g.name))) { el.checked = true; return; }
      if (W !== w) return;
      const r = await act(el.checked ? 'AddGroupMember' : 'RemoveGroupMember', 'servergroup', id, p.databaseId, 0);
      if (!r) { el.checked = !el.checked; return; }
      const def = w.state.server.defaultServerGroup;
      const set = new Set(p.serverGroups.filter((x) => x !== def));
      if (el.checked) set.add(id); else set.delete(id);
      if (!set.size && def) set.add(def); // sem nenhum outro, a pessoa volta ao padrão
      p.serverGroups = Array.from(set);
      if (!box.isConnected) return;
      qa(box, '[data-g]').forEach((x) => {
        const gid = Number(x.dataset.g), gr = groupsOf('servergroup').find((y) => y.id === gid);
        x.checked = p.serverGroups.includes(gid);
        if (gr && gid !== def) x.dataset.why = whyMember(w.tab, gr, !x.checked);
      });
      gates();
    });
    box.addEventListener('click', async (e) => {
      const b = e.target.closest('button');
      if (!b) return;
      if (b.matches('.ip')) { const s = document.createElement('span'); s.className = 'sel'; s.textContent = p.lastIp; b.replaceWith(s); }
      else if (b.matches('.save-note')) { const v = note.value; if (await act('SetPersonDescription', p.databaseId, v)) { p.description = v; save.dataset.off = '1'; gates(); } }
      else if (b.matches('.ico')) { const id = await pickIcon({ tab: w.tab, current: 0 }); if (id !== null && W === w) act('SetIcon', 'client', p.databaseId, id); }
      else if (b.matches('.complain')) complain(w.tab, p);
      else if (b.matches('.ban')) banDialog({ by: 'uid', value: p.uid, name: personName(p) });
    });
  }

  function personPerms(box, p) {
    const online = W.state.clients.find((c) => c.databaseId === p.databaseId);
    box.innerHTML = `<div class="adm-bar"><label class="mode">Valem em: <select class="f-where">${channelOptions('todo o servidor')}</select></label></div><div class="perm-holder"></div>`;
    const where = q(box, '.f-where');
    const show = () => {
      const ch = Number(where.value);
      permEditor(replaceBox(q(box, '.perm-holder')), ch ? { kind: 'channelclient', id: ch, id2: p.databaseId } : { kind: 'client', id: p.databaseId, id2: 0, mine: !!online && online.id === W.state.self.clientId });
    };
    where.addEventListener('change', show);
    show();
  }

  const SOURCE = { channel: 'o canal', client: 'a própria pessoa', channelclient: 'a própria pessoa, neste canal' };
  function explainPane(box, p) {
    const w = W;
    const online = w.state.clients.find((c) => c.databaseId === p.databaseId);
    const def = online ? online.channelId : (w.state.channels.find((c) => c.isDefault) || w.state.channels[0] || {}).id;
    const lack = lackOf(w.tab, p.databaseId === self().databaseId ? ['b_client_permissionoverview_own', 'b_client_permissionoverview_view'] : ['b_client_permissionoverview_view']);
    if (lack) { box.innerHTML = empty('Você não pode ver o resumo de permissões desta pessoa: ' + lack + '.'); return; }
    box.innerHTML = `<div class="adm-bar"><label class="mode">No canal: <select class="f-where">${channelOptions()}</select></label><input type="text" class="f-find" placeholder="Procurar permissão" spellcheck="false"></div><div class="why-list"></div>`;
    const where = q(box, '.f-where'), find = q(box, '.f-find');
    where.value = String(def || '');
    let list = [];
    const groupLabel = (s) => (s.kind === 'servergroup' ? 'o grupo ' : 'o grupo de canal ') + ((w.state.groups[s.kind === 'servergroup' ? 'server' : 'channel'].find((g) => g.id === s.groupId) || {}).name || s.groupId);
    const draw = (out) => {
      const val = (name, v) => (name.startsWith('b_') ? (v ? 'Sim' : 'Não') : v === -1 ? 'sem limite' : String(v));
      const get = (name) => { const e = list.find((x) => x.name === name); return e ? e.value : 0; };
      const ch = w.state.channels.find((c) => c.id === Number(where.value)) || {};
      const words = fold(find.value).split(/\s+/).filter(Boolean);
      const rows = list.filter((e) => words.every((x) => fold(permText(w.tab, e.name) + ' ' + e.name).includes(x)));
      out.innerHTML = (words.length ? '' : '<div class="why-sum">' + ACCESS.slice(0, 7).map(([label, power, key]) => {
        const have = get(power), want = Math.max(0, get(key), key === 'i_client_needed_talk_power' ? Number(ch.neededTalkPower) || 0 : 0);
        const ok = have === -1 || have >= want;
        return `<div class="${ok ? 'yes' : 'no'}"><b>${ok ? '✓' : '✗'} ${esc(label)}</b> <span class="muted-text">tem ${have === -1 ? 'sem limite' : have}, o canal exige ${want}</span></div>`;
      }).join('') + '</div>') +
        '<div class="grid-box"><table class="grid"><thead><tr><th>Permissão</th><th>Vale</th><th>De onde vem</th></tr></thead><tbody>' +
        rows.map((e) => `<tr><td class="pname"><div>${esc(permText(w.tab, e.name))}</div><div class="tech">${esc(e.name)}</div></td><td><b>${esc(val(e.name, e.value))}</b></td><td class="src">` +
          e.sources.map((s) => `<div class="${s.wins ? 'wins' : ''}">${esc((s.groupId ? groupLabel(s) : SOURCE[s.kind] || s.kind) + ': ' + val(e.name, s.value) + (s.negated ? ', negado' : '') + (s.skip ? ', pular' : ''))}</div>`).join('') + '</td></tr>').join('') +
        `</tbody></table></div><div class="muted-text small">Em negrito, de onde vem o valor que vale. O que não aparece ninguém deu a esta pessoa.</div>`;
    };
    const load = async () => {
      const out = q(box, '.why-list');
      const got = await fill(out, 'ExplainPermissions', Number(where.value) || 0, p.databaseId);
      if (!got) return;
      list = got;
      try { await catalog(); } catch (e) { /* sem a lista ficam os nomes técnicos */ }
      if (out.isConnected) draw(out);
    };
    where.addEventListener('change', load);
    find.addEventListener('input', () => draw(q(box, '.why-list')));
    load();
  }

  async function complain(tab, p) {
    const text = await D.askText({ title: 'Reclamar de ' + personName(p), text: 'Quem modera o servidor vai ler. Reclamações demais podem banir a pessoa sozinhas.', placeholder: 'Motivo', okLabel: 'Reclamar', max: 200, emptyError: 'Escreva o motivo.' });
    if (text === null) return;
    D.callOn(tab, 'AddComplaint', p.databaseId, text).then(() => D.localLine('success', 'Reclamação sobre "' + personName(p) + '" enviada.'), (e) => { if (W) W.dlg.setError(D.errText(e)); else D.localLine('error', D.errText(e)); });
  }

  // ------------------------------------------------------------------ banimentos
  const reEscape = (s) => s.replace(/[.*+?^${}()|[\]\\\/]/g, '\\$&');
  const rePlain = (s) => (/(^|[^\\])[.*+?^${}()|[\]]/.test(s) ? null : s.replace(/\\(.)/g, '$1'));
  // describeName diz em palavras uma regra por apelido, que é uma expressão regular
  function describeName(re) {
    let m = /^\^(.*)\$$/.exec(re), t = m && rePlain(m[1]);
    if (t) return 'apelido “' + t + '”';
    m = /^\.\*(.+)\.\*$/.exec(re); t = m && rePlain(m[1]);
    return t ? 'apelido que contém “' + t + '”' : 'apelido: ' + re;
  }
  const DURATIONS = [[3600, '1 hora'], [86400, '1 dia'], [604800, '1 semana'], [2592000, '30 dias'], [0, 'para sempre']];
  const durationSelect = (cls, list) => `<select class="${cls}">${list.map(([v, t]) => `<option value="${v}">${t}</option>`).join('')}</select>`;

  function banDialog(o, done) {
    const w = W;
    o = o || {};
    D.openDialog({
      title: o.name ? 'Banir ' + o.name : 'Novo banimento',
      cls: 'small',
      body: '<div class="dlg-form"><label>Banir:</label><select class="f-by"><option value="uid">a identidade</option><option value="ip">o endereço IP</option><option value="is">o apelido exato</option><option value="has">apelidos que contêm</option><option value="re">apelidos (expressão regular)</option></select>' +
        `<label></label><input type="text" class="f-val" maxlength="200" spellcheck="false"><label>Duração:</label>${durationSelect('f-dur', DURATIONS)}<label>Motivo:</label><input type="text" class="f-why" maxlength="80" placeholder="(opcional)"></div>`,
      buttons: [
        { label: 'Cancelar', action: (d) => d.close() },
        { label: 'Banir', danger: true, action: async (d) => {
          const by = d.q('.f-by').value, v = d.q('.f-val').value.trim();
          if (!v) { d.setError('Diga quem banir.'); d.q('.f-val').focus(); return; }
          const ban = { ip: '', name: '', uid: '', duration: Number(d.q('.f-dur').value) || 0, reason: d.q('.f-why').value };
          if (by === 'ip' || by === 'uid') ban[by] = v;
          else ban.name = by === 'is' ? '^' + reEscape(v) + '$' : by === 'has' ? '.*' + reEscape(v) + '.*' : v;
          d.setError(''); d.setBusy(true);
          const r = await request(w, 'AddBan', [ban]);
          d.setBusy(false);
          if (r.error !== undefined) { d.setError(r.error); return; }
          d.close();
          if (done && W === w) done();
        } },
      ],
      onOpen: (d) => { d.q('.f-by').value = o.by || 'uid'; d.q('.f-val').value = o.value || ''; },
    });
  }

  const day = (sec) => D.fmtDate(sec).split(' ')[0];

  // listSection: barra + tabela, o formato das listas de moderação
  function listSection(main, bar, cols) {
    main.innerHTML = `<div class="adm-bar">${bar}<span class="muted-text n"></span></div><div class="grid-box fillh"><table class="grid act"><thead><tr>${cols.map((c) => `<th>${c}</th>`).join('')}<th></th></tr></thead><tbody></tbody></table><div class="adm-msg"></div></div>`;
    const body = q(main, 'tbody'), msg = q(main, '.adm-msg');
    return {
      async load(name, row, none, one, many) {
        body.innerHTML = '';
        const list = await fill(msg, name);
        if (!list) return null;
        msg.innerHTML = list.length ? '' : empty(none);
        body.innerHTML = list.map(row).join('');
        q(main, '.n').textContent = list.length ? plural(list.length, one, many) : '';
        gates();
        return list;
      },
    };
  }
  const rmBtn = (i, title, gate) => `<td class="c"><button type="button" class="rm" data-rm="${i}" title="${title}" ${gate}>×</button></td>`;

  function showBans(main) {
    const w = W;
    let bans = [];
    const t = listSection(main, `<button type="button" class="btn small new" ${need('b_client_ban_create')}>Novo…</button><button type="button" class="btn small clear" data-off="1" ${need('b_client_ban_delete')}>Limpar todos…</button>`,
      ['Quem', 'Motivo', 'Por', 'Quando', 'Até', 'Barrou']);
    const load = async () => {
      const got = await t.load('GetBans', (b, i) => {
        const whoIs = b.ip ? 'IP ' + b.ip : b.name ? describeName(b.name) : 'identidade ' + b.uid;
        return `<tr><td class="name" title="${esc(whoIs)}">${b.lastNickname ? '<b>' + esc(b.lastNickname) + '</b> · ' : ''}${esc(whoIs)}</td><td class="name" title="${esc(b.reason)}">${esc(b.reason) || '<span class="none">—</span>'}</td><td>${esc(b.invoker)}</td><td title="${esc(D.fmtDate(b.created))}">${esc(day(b.created))}</td>` +
          `<td title="${b.duration ? esc(D.fmtDate(b.created + b.duration)) : ''}">${b.duration ? esc(day(b.created + b.duration)) : 'sempre'}</td><td class="num">${plural(b.enforcements, 'vez', 'vezes')}</td>${rmBtn(i, 'Desfazer este banimento', need('b_client_ban_delete', 'b_client_ban_delete_own'))}</tr>`;
      }, 'Ninguém está banido.', 'banimento', 'banimentos');
      if (!got) return;
      bans = got;
      q(main, '.clear').dataset.off = bans.length ? '' : '1';
      gates();
    };
    main.addEventListener('click', async (e) => {
      const rm = e.target.closest('[data-rm]');
      if (rm) { if (await act('DeleteBan', bans[Number(rm.dataset.rm)].id) && main.isConnected) load(); return; }
      if (e.target.closest('.new')) { banDialog(null, () => { if (main.isConnected) load(); }); return; }
      if (!e.target.closest('.clear')) return;
      const typed = await D.askText({ title: 'Limpar todos os banimentos', text: 'Isto desfaz ' + (bans.length === 1 ? 'o banimento' : 'os ' + bans.length + ' banimentos') + ' e não tem volta. Para confirmar, escreva o nome do servidor: ' + w.name, okLabel: 'Limpar todos', danger: true });
      if (typed === null || W !== w) return;
      if (typed.trim() !== w.name.trim()) { w.dlg.setError('O nome não confere: nada foi apagado.'); return; }
      if (await act('DeleteAllBans') && main.isConnected) load();
    });
    load();
  }

  // ------------------------------------------------------------------ chaves de privilégio e senhas temporárias
  // Um segredo só aparece depois de um clique; até lá ele nem está na página.
  const secret = (i) => `<td><span class="secret">••••••••</span> <button type="button" class="btn small show" data-i="${i}">Mostrar</button> <button type="button" class="btn small copy" data-i="${i}">Copiar</button></td>`;
  async function secretClick(e, values) {
    const b = e.target.closest('.show, .copy');
    if (!b) return false;
    const v = values[Number(b.dataset.i)];
    if (b.matches('.copy')) { const ok = await D.copy(v); b.textContent = ok ? 'Copiado' : 'Não deu'; setTimeout(() => { b.textContent = 'Copiar'; }, 1500); return true; }
    const el = q(b.parentElement, '.secret'), on = b.textContent === 'Mostrar';
    el.textContent = on ? v : '••••••••';
    el.classList.toggle('sel', on);
    b.textContent = on ? 'Esconder' : 'Mostrar';
    return true;
  }

  function showKeys(main, opts) {
    innerTabs(main, 'keys', [
      { id: 'keys', label: 'Chaves de privilégio', show: keysPane },
      { id: 'temp', label: 'Senhas temporárias', show: tempPane },
    ], opts);
  }

  function keysPane(box) {
    const w = W;
    const lack = lackOf(w.tab, ['b_virtualserver_token_list']);
    let keys = [];
    const t = listSection(box, `<button type="button" class="btn small new" ${need('b_virtualserver_token_add')}>Nova chave…</button>`, ['Chave', 'Dá o grupo', 'Anotação', 'Criada em']);
    const load = async () => {
      if (lack) { q(box, '.adm-msg').innerHTML = empty('Você não pode ver as chaves: ' + lack + '.'); return; }
      const got = await t.load('GetPrivilegeKeys', (k, i) => {
        const g = w.state.groups[k.kind === 'servergroup' ? 'server' : 'channel'].find((x) => x.id === k.groupId);
        return `<tr>${secret(i)}<td>${esc(g ? g.name : 'grupo ' + k.groupId)}${k.channelId ? ' <span class="muted-text">em ' + esc(channelName(k.channelId)) + '</span>' : ''}</td><td class="name" title="${esc(k.description)}">${esc(k.description)}</td><td>${esc(D.fmtDate(k.created))}</td>${rmBtn(i, 'Apagar esta chave', need('b_virtualserver_token_delete'))}</tr>`;
      }, 'Nenhuma chave por usar.', 'chave', 'chaves');
      if (got) keys = got;
    };
    box.addEventListener('click', async (e) => {
      if (await secretClick(e, keys.map((k) => k.key))) return;
      const rm = e.target.closest('[data-rm]');
      if (rm) { if (await act('DeletePrivilegeKey', keys[Number(rm.dataset.rm)].key) && box.isConnected) load(); return; }
      if (e.target.closest('.new')) newKey(() => { if (box.isConnected) load(); });
    });
    load();
  }

  function newKey(done) {
    const w = W;
    D.openDialog({
      title: 'Nova chave de privilégio',
      cls: 'small',
      body: '<div class="dlg-form one"><div class="muted-text small">Quem usar a chave entra no grupo escolhido. Cada chave serve uma vez.</div>' +
        '<label>Tipo:</label><select class="f-kind"><option value="servergroup">Grupo do servidor</option><option value="channelgroup">Grupo de canal</option></select>' +
        `<label>Grupo:</label><select class="f-group"></select><div class="f-chbox"><label>No canal:</label><select class="f-ch">${channelOptions()}</select></div>` +
        '<label>Anotação:</label><input type="text" class="f-desc" maxlength="200" placeholder="(opcional) para quem é"></div>',
      buttons: [
        { label: 'Cancelar', action: (d) => d.close() },
        { label: 'Criar', primary: true, action: async (d) => {
          const kind = d.q('.f-kind').value, group = Number(d.q('.f-group').value);
          if (!group) { d.setError('Escolha o grupo que a chave dá.'); return; } // sem um padrão: seria fácil dar poder demais sem querer
          d.setError(''); d.setBusy(true);
          const r = await request(w, 'AddPrivilegeKey', [kind, group, kind === 'channelgroup' ? Number(d.q('.f-ch').value) : 0, d.q('.f-desc').value]);
          d.setBusy(false);
          if (r.error !== undefined) { d.setError(r.error); return; }
          d.close();
          if (done) done();
          D.openDialog({ title: 'Chave criada', cls: 'small', body: `<div class="dlg-form one"><div class="dlg-text">Mande esta chave a quem vai usá-la:</div><input type="text" class="f-key" readonly value="${esc(r.value)}"></div>`,
            buttons: [{ label: 'Copiar', action: async (x) => { if (await D.copy(r.value)) x.close(); else x.setError('Não deu para copiar: selecione a chave e copie com o teclado.'); } }, { label: 'Fechar', primary: true }] });
        } },
      ],
      onOpen: (d) => {
        const draw = () => { const k = d.q('.f-kind').value; d.q('.f-group').innerHTML = '<option value="0">(escolha)</option>' + (W ? groupOptions(k) : ''); d.q('.f-chbox').hidden = k !== 'channelgroup'; };
        d.q('.f-kind').addEventListener('change', draw);
        draw();
      },
    });
  }

  function tempPane(box) {
    const w = W;
    const perms = ['b_virtualserver_modify_temporary_passwords', 'b_virtualserver_modify_temporary_passwords_own'];
    const lack = lackOf(w.tab, perms);
    let list = [];
    const t = listSection(box, `<button type="button" class="btn small new" ${need(...perms)}>Nova senha…</button>`, ['Senha', 'Anotação', 'De', 'Vale até', 'Cai no canal']);
    const load = async () => {
      if (lack) { q(box, '.adm-msg').innerHTML = empty('Você não pode ver as senhas temporárias: ' + lack + '.'); return; }
      const got = await t.load('GetTempPasswords', (p, i) => `<tr>${secret(i)}<td class="name" title="${esc(p.description)}">${esc(p.description)}</td><td>${esc(p.creator)}</td><td>${esc(D.fmtDate(p.end))}</td><td>${esc(p.channelId ? channelName(p.channelId) : 'padrão')}</td>${rmBtn(i, 'Apagar esta senha', need(...perms))}</tr>`,
        'Nenhuma senha temporária.', 'senha', 'senhas');
      if (got) list = got;
    };
    box.addEventListener('click', async (e) => {
      if (await secretClick(e, list.map((p) => p.password))) return;
      const rm = e.target.closest('[data-rm]');
      if (rm) { if (await act('DeleteTempPassword', list[Number(rm.dataset.rm)].password) && box.isConnected) load(); return; }
      if (e.target.closest('.new')) newTemp(() => { if (box.isConnected) load(); });
    });
    load();
  }

  function newTemp(done) {
    const w = W;
    D.openDialog({
      title: 'Nova senha temporária',
      cls: 'small',
      body: '<div class="dlg-form one"><div class="muted-text small">Uma senha do servidor que deixa de valer sozinha. A senha normal continua valendo.</div>' +
        '<label>Senha:</label><input type="text" class="f-pw" maxlength="60" spellcheck="false" autocomplete="off" data-focus>' +
        `<label>Vale por:</label>${durationSelect('f-dur', [[3600, '1 hora'], [14400, '4 horas'], [86400, '1 dia'], [604800, '1 semana'], [2592000, '30 dias']])}` +
        `<label>Quem entra cai no canal:</label><select class="f-ch">${channelOptions('(o padrão)')}</select><div class="f-cpbox" hidden><label>Senha desse canal:</label><input type="password" class="f-cp" maxlength="60" autocomplete="off"></div>` +
        '<label>Anotação:</label><input type="text" class="f-desc" maxlength="200" placeholder="(opcional) para quem é"></div>',
      buttons: [
        { label: 'Cancelar', action: (d) => d.close() },
        { label: 'Criar', primary: true, action: async (d) => {
          const pw = d.q('.f-pw').value;
          if (!pw) { d.setError('Informe a senha.'); d.q('.f-pw').focus(); return; }
          d.setError(''); d.setBusy(true);
          const r = await request(w, 'AddTempPassword', [pw, d.q('.f-desc').value, Number(d.q('.f-dur').value), Number(d.q('.f-ch').value), d.q('.f-cpbox').hidden ? '' : d.q('.f-cp').value]);
          d.setBusy(false);
          if (r.error !== undefined) { d.setError(r.error); return; }
          d.close();
          if (done) done();
        } },
      ],
      onOpen: (d) => {
        d.q('.f-dur').value = '86400';
        d.q('.f-ch').addEventListener('change', () => { const ch = w.state.channels.find((c) => c.id === Number(d.q('.f-ch').value)); d.q('.f-cpbox').hidden = !(ch && ch.hasPassword); });
      },
    });
  }

  // ------------------------------------------------------------------ reclamações e registro
  function showComplaints(main) {
    const w = W;
    let list = [];
    const gate = need('b_client_complain_delete', 'b_client_complain_delete_own');
    const t = listSection(main, '', ['Sobre', 'Motivo', 'De', 'Quando']);
    const load = async () => {
      const got = await t.load('GetComplaints', (c, i, all) => {
        const n = all.filter((x) => x.targetId === c.targetId).length;
        const first = i === 0 || all[i - 1].targetId !== c.targetId;
        return `<tr><td class="name">${first ? '<b>' + esc(c.targetName || 'pessoa nº ' + c.targetId) + '</b>' + (n > 1 ? ` <button type="button" class="btn small all" data-t="${c.targetId}" ${need('b_client_complain_delete')}>Apagar as ${n}</button>` : '') : ''}</td>` +
          `<td class="wrap">${esc(c.message)}</td><td>${esc(c.fromName || 'pessoa nº ' + c.fromId)}</td><td>${esc(D.fmtDate(c.time))}</td>${rmBtn(i, 'Apagar esta reclamação', gate)}</tr>`;
      }, 'Nenhuma reclamação.', 'reclamação', 'reclamações');
      if (got) list = got;
    };
    main.addEventListener('click', async (e) => {
      const rm = e.target.closest('[data-rm]'), all = e.target.closest('.all');
      if (!rm && !all) return;
      const c = rm && list[Number(rm.dataset.rm)];
      if (await act('DeleteComplaint', rm ? c.targetId : Number(all.dataset.t), rm ? c.fromId : 0) && main.isConnected) load();
    });
    load();
  }

  const LEVEL = { error: 'erro', critical: 'erro', warning: 'aviso', info: 'info', debug: 'detalhe' };
  function showLog(main) {
    let lines = [], next = 0;
    main.innerHTML = '<div class="adm-bar"><input type="text" class="f-find" placeholder="Filtrar" spellcheck="false"><button type="button" class="btn small again">Atualizar</button><span class="muted-text n"></span></div>' +
      '<div class="list-box fillh srv-log"></div><div class="adm-bar"><button type="button" class="btn small more" data-off="1" data-need="">Ver anteriores</button></div>';
    const box = q(main, '.srv-log'), find = q(main, '.f-find');
    const draw = () => {
      const words = fold(find.value).split(/\s+/).filter(Boolean);
      const list = lines.filter((l) => words.every((x) => fold(l.text + ' ' + l.area).includes(x)));
      box.innerHTML = list.map((l) => `<div class="log-line lv-${esc(String(l.level).toLowerCase())}"><span class="when">${l.time ? esc(D.fmtDate(l.time / 1000)) : ''}</span><span class="lv">${esc(LEVEL[String(l.level).toLowerCase()] || l.level)}</span><span class="msg">${esc(l.text)}</span></div>`).join('') || empty(words.length ? 'Nada com esse texto no que foi carregado.' : 'O registro está vazio.');
      q(main, '.n').textContent = lines.length ? plural(lines.length, 'linha', 'linhas') + (next ? '' : ' (tudo)') : '';
      q(main, '.more').dataset.off = next ? '' : '1';
      gates();
    };
    const load = async (before) => {
      const keep = before ? lines : [];
      const page = before ? await act('GetServerLog', before) : await fill(box, 'GetServerLog', 0);
      if (!page || !box.isConnected) return;
      const got = before ? page.value : page;
      const top = box.scrollTop;
      lines = keep.concat(got.lines || []);
      next = got.next || 0;
      draw();
      if (before) box.scrollTop = top;
    };
    find.addEventListener('input', D.debounce(() => { if (box.isConnected) draw(); }, 150));
    q(main, '.again').addEventListener('click', () => load(0));
    q(main, '.more').addEventListener('click', () => { if (next) load(next); });
    load(0);
  }

  // ------------------------------------------------------------------ para os menus da janela principal
  async function chooseIcon(kind, id, current) {
    const tab = D.viewTab();
    const icon = await pickIcon({ tab, current });
    if (icon !== null) D.callOn(tab, 'SetIcon', kind, id, icon).catch((e) => D.localLine('error', D.errText(e)));
  }

  window.FuritoAdmin = {
    init(deps) { D = deps; },
    onState,
    onTabs,
    open,
    pickIcon,
    chooseIcon,
    complain: (p) => complain(D.viewTab(), p),
    confirmLeaveGroup,
    lack: (...names) => lackOf(D.viewTab(), names),
    whyMember: (g, adding) => whyMember(D.viewTab(), g, adding),
    current: () => W, // para o autoteste
  };
})();
