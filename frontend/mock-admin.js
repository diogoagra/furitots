/*
 * mock-admin.js — a administração do servidor no modo demonstração.
 *
 * Usado só por bridge.js, quando não há o backend de verdade: um servidor de
 * mentira guardado na memória, com o mesmo formato de respostas de
 * backend/admin.go. Cada servidor de demonstração tem os seus dados, para que
 * uma mistura entre abas apareça.
 */
(function () {
  'use strict';

  // [categoria, "nome|texto", …] — uma amostra das permissões do servidor
  const PERMS = [
    ['Servidor: administração', 'b_virtualserver_token_list|Ver as chaves de privilégio', 'b_virtualserver_token_add|Criar chaves de privilégio', 'b_virtualserver_token_delete|Apagar chaves de privilégio', 'b_virtualserver_log_view|Ver o registro do servidor',
      'b_virtualserver_client_dblist|Listar quem já passou pelo servidor', 'b_virtualserver_client_dbsearch|Procurar quem já passou pelo servidor'],
    ['Servidor: configurações', 'b_virtualserver_modify_name|Mudar o nome do servidor', 'b_virtualserver_modify_welcomemessage|Mudar a mensagem de boas-vindas', 'b_virtualserver_modify_maxclients|Mudar o número de vagas', 'b_virtualserver_modify_reserved_slots|Mudar as vagas reservadas',
      'b_virtualserver_modify_password|Mudar a senha do servidor', 'b_virtualserver_modify_hostmessage|Mudar o aviso ao entrar', 'b_virtualserver_modify_hostbanner|Mudar o banner', 'b_virtualserver_modify_hostbutton|Mudar o botão do servidor',
      'b_virtualserver_modify_icon_id|Mudar o ícone do servidor', 'b_virtualserver_modify_antiflood|Mudar a proteção contra excesso de comandos', 'b_virtualserver_modify_complain|Mudar as regras de reclamações',
      'b_virtualserver_modify_default_servergroup|Mudar o grupo de servidor padrão', 'b_virtualserver_modify_default_channelgroup|Mudar o grupo de canal padrão', 'b_virtualserver_modify_default_channeladmingroup|Mudar o grupo dado a quem cria um canal',
      'b_virtualserver_modify_ft_quotas|Mudar as cotas de transferência', 'b_virtualserver_modify_ft_settings|Mudar as transferências de arquivos', 'b_virtualserver_modify_log_settings|Mudar o que o servidor registra',
      'b_virtualserver_modify_needed_identity_security_level|Mudar o nível de segurança exigido', 'b_virtualserver_modify_codec_encryption_mode|Mudar a criptografia da voz', 'b_virtualserver_modify_channel_temp_delete_delay_default|Mudar o tempo até apagar canais temporários',
      'b_virtualserver_modify_priority_speaker_dimm_modificator|Mudar o quanto a voz prioritária abaixa as outras', 'b_virtualserver_modify_channel_forced_silence|Mudar o silêncio em canais cheios',
      'b_virtualserver_modify_temporary_passwords|Administrar as senhas temporárias de todos', 'b_virtualserver_modify_temporary_passwords_own|Administrar as próprias senhas temporárias'],
    ['Canal: criar', 'b_channel_create_child|Criar subcanais', 'b_channel_create_permanent|Criar canais permanentes', 'b_channel_create_temporary|Criar canais temporários', 'b_channel_create_with_password|Criar canais com senha'],
    ['Canal: modificar', 'b_channel_modify_parent|Mover canais para outro canal pai', 'b_channel_modify_sortorder|Mudar a ordem dos canais', 'b_channel_modify_name|Mudar o nome de canais', 'i_channel_modify_power|Poder de modificar canais', 'i_channel_needed_modify_power|Poder exigido para modificar o canal',
      'i_channel_permission_modify_power|Poder de mudar permissões de canais', 'i_channel_needed_permission_modify_power|Poder exigido para mudar as permissões do canal'],
    ['Canal: apagar', 'i_channel_delete_power|Poder de apagar canais', 'i_channel_needed_delete_power|Poder exigido para apagar o canal'],
    ['Canal: acesso', 'b_channel_join_ignore_password|Entrar em canais sem a senha', 'i_channel_join_power|Poder de entrar em canais', 'i_channel_needed_join_power|Poder exigido para entrar no canal', 'i_channel_subscribe_power|Poder de ver quem está em outros canais',
      'i_channel_needed_subscribe_power|Poder exigido para ver quem está no canal', 'i_channel_description_view_power|Poder de ver a descrição de canais', 'i_channel_needed_description_view_power|Poder exigido para ver a descrição do canal'],
    ['Grupos: informações', 'i_icon_id|Ícone', 'b_icon_manage|Enviar e apagar ícones do servidor', 'i_group_sort_id|Ordem do grupo', 'i_group_show_name_in_tree|Mostrar o nome do grupo na árvore', 'b_group_is_permanent|O grupo fica guardado depois que a pessoa sai',
      'b_virtualserver_servergroup_permission_list|Ver as permissões dos grupos do servidor', 'b_virtualserver_servergroup_client_list|Ver quem está nos grupos do servidor', 'b_virtualserver_channelgroup_permission_list|Ver as permissões dos grupos de canal',
      'b_virtualserver_channelgroup_client_list|Ver quem está nos grupos de canal', 'b_virtualserver_client_permission_list|Ver as permissões de pessoas', 'b_virtualserver_channel_permission_list|Ver as permissões de canais', 'b_virtualserver_channelclient_permission_list|Ver as permissões de pessoas em canais'],
    ['Grupos: criar', 'b_virtualserver_servergroup_create|Criar grupos do servidor', 'b_virtualserver_channelgroup_create|Criar grupos de canal'],
    ['Grupos: modificar', 'i_group_modify_power|Poder de modificar grupos', 'i_group_needed_modify_power|Poder exigido para modificar o grupo', 'i_group_member_add_power|Poder de pôr pessoas em grupos', 'i_group_needed_member_add_power|Poder exigido para pôr pessoas no grupo',
      'i_group_member_remove_power|Poder de tirar pessoas de grupos', 'i_group_needed_member_remove_power|Poder exigido para tirar pessoas do grupo', 'i_permission_modify_power|Poder de mudar permissões', 'b_permission_modify_power_ignore|Mudar qualquer permissão, sem conferir o poder'],
    ['Grupos: apagar', 'b_virtualserver_servergroup_delete|Apagar grupos do servidor', 'b_virtualserver_channelgroup_delete|Apagar grupos de canal'],
    ['Pessoas: informações', 'i_client_permission_modify_power|Poder de mudar permissões de pessoas', 'i_client_max_clones_uid|Conexões extras com a mesma identidade', 'b_client_is_priority_speaker|Ter voz prioritária', 'b_client_ignore_antiflood|Não ser barrado por excesso de comandos', 'b_client_use_reserved_slot|Usar as vagas reservadas'],
    ['Pessoas: administração', 'b_client_permissionoverview_view|Ver o resumo de permissões de qualquer pessoa', 'i_client_kick_from_server_power|Poder de expulsar do servidor', 'i_client_ban_power|Poder de banir', 'i_client_move_power|Poder de mover pessoas', 'i_client_complain_power|Poder de reclamar de pessoas',
      'b_client_complain_list|Ver as reclamações', 'b_client_complain_delete|Apagar qualquer reclamação', 'b_client_complain_delete_own|Apagar as próprias reclamações', 'b_client_ban_list|Ver os banimentos', 'b_client_ban_create|Criar banimentos', 'b_client_ban_delete|Desfazer qualquer banimento', 'b_client_ban_delete_own|Desfazer os próprios banimentos'],
    ['Pessoas: conversa e voz', 'b_client_server_textmessage_send|Escrever no chat do servidor', 'i_client_talk_power|Poder de fala', 'i_client_needed_talk_power|Poder de fala exigido', 'i_client_poke_power|Poder de cutucar', 'i_client_whisper_power|Poder de sussurrar'],
    ['Pessoas: modificar', 'b_client_modify_dbproperties|Mudar os dados guardados de uma pessoa'],
    ['Arquivos', 'i_ft_file_upload_power|Poder de enviar arquivos', 'i_ft_needed_file_upload_power|Poder exigido para enviar arquivos', 'i_ft_file_download_power|Poder de baixar arquivos', 'i_ft_needed_file_download_power|Poder exigido para baixar arquivos',
      'i_ft_file_browse_power|Poder de ver a lista de arquivos', 'i_ft_needed_file_browse_power|Poder exigido para ver a lista de arquivos'],
  ];
  const CATALOG = PERMS.flatMap(([category, ...list]) => list.map((x) => { const [name, text] = x.split('|'); return { name, text, desc: '', category, bool: name.startsWith('b_') }; }));
  // as que um servidor de verdade nunca diz se temos (ts3/permissions.go, sem +)
  const reported = (name) => /^i_(group_modify|group_member_add|group_member_remove|permission_modify|ft_file_browse)_power$/.test(name) || (name.startsWith('b_') &&
    !['b_channel_modify_parent', 'b_client_complain_delete', 'b_client_complain_delete_own', 'b_client_ignore_antiflood', 'b_client_is_priority_speaker', 'b_client_modify_dbproperties',
      'b_client_use_reserved_slot', 'b_group_is_permanent', 'b_permission_modify_power_ignore', 'b_virtualserver_client_dbsearch'].includes(name));
  const permText = (name) => (CATALOG.find((p) => p.name === name) || { text: name }).text;

  const HOUR = 3600, DAY = 86400;
  const now = () => Math.floor(Date.now() / 1000);

  const VS = 'b_virtualserver_modify_';
  // [chave, tipo, permissão, valor, mín, máx]
  const SETTINGS = [
    ['name', 'text', 'name', ''], ['name_phonetic', 'text', 'name', ''], ['password', 'password', 'password', '0'], ['maxclients', 'int', 'maxclients', '32', 1, 100000], ['reserved_slots', 'int', 'reserved_slots', '0', 0, 100000],
    ['welcomemessage', 'text', 'welcomemessage', ''], ['hostmessage', 'text', 'hostmessage', ''], ['hostmessage_mode', 'int', 'hostmessage', '0', 0, 3],
    ['hostbanner_gfx_url', 'text', 'hostbanner', ''], ['hostbanner_url', 'text', 'hostbanner', ''], ['hostbanner_gfx_interval', 'int', 'hostbanner', '0', 0, 86400], ['hostbanner_mode', 'int', 'hostbanner', '0', 0, 2],
    ['hostbutton_gfx_url', 'text', 'hostbutton', ''], ['hostbutton_tooltip', 'text', 'hostbutton', ''], ['hostbutton_url', 'text', 'hostbutton', ''],
    ['needed_identity_security_level', 'int', 'needed_identity_security_level', '8', 0, 60], ['codec_encryption_mode', 'int', 'codec_encryption_mode', '0', 0, 2],
    ['antiflood_points_tick_reduce', 'int', 'antiflood', '5', 1, 1000000], ['antiflood_points_needed_command_block', 'int', 'antiflood', '150', 0, 1000000], ['antiflood_points_needed_ip_block', 'int', 'antiflood', '250', 0, 1000000], ['antiflood_points_needed_plugin_block', 'int', 'antiflood', '0', 0, 1000000],
    ['complain_autoban_count', 'int', 'complain', '5', 0, 1000000], ['complain_autoban_time', 'int', 'complain', '1200', 0, 1000000000], ['complain_remove_time', 'int', 'complain', '3600', 0, 1000000000],
    ['default_server_group', 'int', 'default_servergroup', '8', 1, 2147483647], ['default_channel_group', 'int', 'default_channelgroup', '8', 1, 2147483647], ['default_channel_admin_group', 'int', 'default_channeladmingroup', '5', 1, 2147483647],
    ['channel_temp_delete_delay_default', 'int', 'channel_temp_delete_delay_default', '0', 0, 1000000000], ['priority_speaker_dimm_modificator', 'float', 'priority_speaker_dimm_modificator', '-18', -50, 0], ['min_clients_in_channel_before_forced_silence', 'int', 'channel_forced_silence', '100', 0, 1000000],
    ['download_quota', 'quota', 'ft_quotas', '', 0, 4294967295], ['upload_quota', 'quota', 'ft_quotas', '', 0, 4294967295], ['max_download_total_bandwidth', 'quota', 'ft_settings', '', 0, 0], ['max_upload_total_bandwidth', 'quota', 'ft_settings', '5242880', 0, 0],
    ['log_client', 'bool', 'log_settings', '1'], ['log_query', 'bool', 'log_settings', '0'], ['log_channel', 'bool', 'log_settings', '0'], ['log_permissions', 'bool', 'log_settings', '1'], ['log_server', 'bool', 'log_settings', '0'], ['log_filetransfer', 'bool', 'log_settings', '0'],
  ];

  const perm = (name, value, negated, skip) => ({ name, value, negated: !!negated, skip: !!skip });
  const group = (id, name, iconId, type, sortId, power) => ({ id, name, iconId, type, sortId, nameMode: 0, neededModify: power, neededAdd: power, neededRemove: power });

  // server cria os dados de um servidor de demonstração
  function server(which) {
    const a = which === 'a';
    const data = {
      settings: new Map(SETTINGS.map((s) => [s[0], s[3]])),
      iconId: a ? 7654321 : 0,
      groups: {
        server: [group(6, 'Server Admin', 300, 1, 10, 75), group(7, 'Normal', 0, 1, 20, 50), group(9, 'VIP', a ? 7654321 : 0, 1, 30, 50), group(8, 'Guest', 0, 1, 40, 50), group(2, 'Admin Server Query', 500, 2, 50, 100)],
        channel: [group(5, 'Channel Admin', 100, 1, 10, 75), group(6, 'Operator', 200, 1, 20, 50), group(7, 'Voice', 600, 1, 30, 50), group(8, 'Guest', 0, 1, 40, 50)],
      },
      perms: {
        'servergroup:6': [perm('b_client_ignore_antiflood', 1, false, true), perm('b_virtualserver_modify_name', 1), perm('i_client_ban_power', 75), perm('i_client_kick_from_server_power', 75), perm('i_client_move_power', 75), perm('i_group_modify_power', 75),
          perm('i_permission_modify_power', 75), perm('i_channel_join_power', 75), perm('i_channel_subscribe_power', 75), perm('i_client_talk_power', 75), perm('i_channel_modify_power', 75), perm('i_channel_delete_power', 75), perm('i_ft_file_upload_power', 75), perm('i_ft_file_download_power', 75)],
        'servergroup:7': [perm('b_channel_create_temporary', 1), perm('i_channel_join_power', 10), perm('i_channel_subscribe_power', 10), perm('i_client_poke_power', 25), perm('i_ft_file_upload_power', 25)],
        'servergroup:8': [perm('b_channel_create_temporary', 1), perm('b_client_server_textmessage_send', 1, true), perm('i_channel_join_power', 0)],
        'servergroup:9': [perm('b_client_is_priority_speaker', 1), perm('i_icon_id', 7654321), perm('i_channel_join_power', 50)],
        'channelgroup:5': [perm('i_channel_modify_power', 70), perm('i_client_talk_power', 100), perm('i_channel_join_power', 70)],
        'channelgroup:7': [perm('i_client_talk_power', 50)],
        'channel:3': [perm('i_channel_needed_join_power', 10)],
        'channel:9': [perm('i_client_needed_talk_power', 100)],
      },
      own: Object.fromEntries(CATALOG.map((p) => [p.name, p.bool ? 1 : 75])),
      permsRev: 1,
      icons: a ? [[1234567, 812], [7654321, 640], [222333, 455], [998877, 1204], [3123456789, 377], [445566, 903]].map(([id, size], i) => ({ id, size, modified: now() - (i + 2) * 5 * DAY })) : [{ id: 5551, size: 420, modified: now() - DAY }],
      people: new Map(),
      bans: a ? [
        { id: 3, ip: '', name: '', uid: 'q8ZtV1mXhPp0dN3rYcLw7sKeJgA=', lastNickname: 'Gritador', created: now() - 2 * DAY, duration: 7 * DAY, reason: 'gritaria', invoker: 'Zé Pequeno', enforcements: 4 },
        { id: 2, ip: '203.0.113.45', name: '', uid: '', lastNickname: '', created: now() - 30 * DAY, duration: 0, reason: '', invoker: 'Zé Pequeno', enforcements: 1 },
        { id: 1, ip: '', name: '.*spam.*', uid: '', lastNickname: '', created: now() - 90 * DAY, duration: 0, reason: 'robôs de propaganda', invoker: 'Zé Pequeno', enforcements: 27 },
      ] : [],
      keys: a ? [{ key: 'Xk29vLwQ0aBcD3eFgH4iJkL5mNoP6qRs', kind: 'servergroup', groupId: 9, channelId: 0, created: now() - 3 * DAY, description: 'para a Ana' }] : [],
      temp: a ? [{ password: 'visita-2026', description: 'campeonato de sábado', creator: 'Zé Pequeno', start: now() - HOUR, end: now() + 5 * HOUR, channelId: 3 }] : [],
      complaints: a ? [
        { targetId: 105, targetName: 'Marcão', fromId: 104, fromName: 'Ana Banana', message: 'fica tocando música no microfone', time: now() - 5 * HOUR },
        { targetId: 105, targetName: 'Marcão', fromId: 106, fromName: 'Tião', message: 'música alta de novo', time: now() - DAY },
        { targetId: 109, targetName: 'Dona Morte', fromId: 105, fromName: 'Marcão', message: 'saiu no meio da partida', time: now() - 3 * DAY },
      ] : [],
      seq: 100,
    };
    // quem já passou por aqui e não está conectado
    const names = a ? ['Abel', 'Bruna', 'Carlão', 'Débora', 'Elias', 'Fabi', 'Guto', 'Helena', 'Igor', 'Juca', 'Kátia', 'Léo', 'Manu', 'Nando', 'Olga', 'Paulão', 'Quico', 'Rafa', 'Sílvia', 'Tato'] : ['Fernanda', 'Gil'];
    for (let i = 0; i < (a ? 60 : 2); i++) {
      const id = 201 + i;
      data.people.set(id, { databaseId: id, uid: 'visitante' + id + 'AAAAAAAAAAAAAAA=', nickname: names[i % names.length] + (i >= names.length ? ' ' + (1 + Math.floor(i / names.length)) : ''), description: i === 1 ? 'organiza os campeonatos' : '',
        created: now() - (400 - i) * DAY, lastConnected: now() - (i + 1) * 3 * DAY, connections: 3 + (i * 7) % 90, lastIp: '198.51.100.' + (i + 1), clientId: 0, channelId: 0, serverGroups: i % 9 === 1 ? [7] : [8] });
    }
    // o que vai no estado da aba (state.server)
    data.serverFields = () => {
      const s = data.settings, out = {
        iconId: data.iconId, buttonUrl: s.get('hostbutton_gfx_url'), buttonTooltip: s.get('hostbutton_tooltip'), buttonLink: s.get('hostbutton_url'),
        defaultServerGroup: Number(s.get('default_server_group')), defaultChannelGroup: Number(s.get('default_channel_group')), defaultChannelAdminGroup: Number(s.get('default_channel_admin_group')), permsRev: data.permsRev,
      };
      // o que ninguém mudou aqui continua como bridge.js o criou
      if (data.changed) Object.assign(out, { name: s.get('name'), welcomeMessage: s.get('welcomemessage'), maxClients: Number(s.get('maxclients')), bannerUrl: s.get('hostbanner_gfx_url'), bannerLink: s.get('hostbanner_url') });
      return out;
    };
    return data;
  }

  // methods devolve os métodos da API; x traz o que é de bridge.js
  function methods(x) {
    const { ok, fail } = x;
    const list = (kind) => x.admin().groups[kind === 'servergroup' ? 'server' : 'channel'];
    const find = (kind, id) => list(kind).find((g) => g.id === id);
    const key = (kind, id, id2) => kind + ':' + id + (id2 ? ':' + id2 : '');
    const permsOf = (k) => x.admin().perms[k] || (x.admin().perms[k] = []);
    const refused = (name) => (x.st().status !== 'connected' ? 'não conectado' : x.admin().own[name] === 0 ? 'permissão insuficiente: “' + permText(name) + '” (' + name + ')' : '');
    // need só roda fn se temos a permissão, como o servidor
    const need = (name, fn) => { const no = refused(name); return no ? fail(no) : fn(); };
    const done = (v) => { x.pushState(); return ok(v === undefined ? null : v); };

    // as permissões que mudam o que a lista de grupos e a de canais mostram
    function reflect(kind, id) {
      const v = (name, d) => { const p = permsOf(key(kind, id)).find((q) => q.name === name); return p ? p.value : d; };
      if (kind === 'channel') {
        const c = x.findChannel(id);
        if (c) { c.iconId = v('i_icon_id', 0); c.neededTalkPower = v('i_client_needed_talk_power', 0); }
        return;
      }
      const g = kind.endsWith('group') && find(kind, id);
      if (!g) return;
      g.iconId = v('i_icon_id', g.iconId === 100 || g.iconId === 200 || g.iconId === 300 || g.iconId === 600 ? g.iconId : 0);
      g.nameMode = v('i_group_show_name_in_tree', 0);
      g.sortId = v('i_group_sort_id', g.sortId);
      g.neededModify = v('i_group_needed_modify_power', g.neededModify);
      list(kind).sort((a, b) => a.sortId - b.sortId || a.id - b.id);
      x.st().clients.forEach(x.refreshGroups);
    }

    // people junta quem está conectado a quem já passou
    function people() {
      const all = x.admin().people;
      x.st().clients.forEach((c) => {
        if (c.type !== 0) return;
        const p = all.get(c.databaseId) || { description: '', created: now() - 200 * DAY, connections: 40 + c.id, lastIp: '192.0.2.' + c.id };
        all.set(c.databaseId, Object.assign(p, { databaseId: c.databaseId, uid: c.uid, nickname: c.nickname, lastConnected: now(), channelId: 0, serverGroups: c.serverGroupIds.slice() }));
      });
      const online = new Map(x.st().clients.map((c) => [c.databaseId, c.id]));
      return Array.from(all.values()).map((p) => Object.assign({}, p, { clientId: online.get(p.databaseId) || 0 })).sort((a, b) => a.databaseId - b.databaseId);
    }
    function setGroups(databaseId, change) {
      const def = Number(x.admin().settings.get('default_server_group'));
      const next = (ids) => { const s = change(ids.filter((id) => id !== def)); return s.length ? s : [def]; };
      const c = x.st().clients.find((y) => y.databaseId === databaseId);
      if (c) { c.serverGroupIds = next(c.serverGroupIds); x.refreshGroups(c); }
      const p = x.admin().people.get(databaseId);
      if (p) p.serverGroups = next(p.serverGroups);
    }
    function uses(id) {
      const out = [];
      if (x.admin().iconId === id) out.push('servidor');
      list('servergroup').forEach((g) => { if (g.iconId === id) out.push('grupo ' + g.name); });
      list('channelgroup').forEach((g) => { if (g.iconId === id) out.push('grupo de canal ' + g.name); });
      x.st().channels.forEach((c) => { if (c.iconId === id) out.push('canal ' + c.name); });
      return out;
    }
    const LIST_NEED = { servergroup: 'b_virtualserver_servergroup_permission_list', channelgroup: 'b_virtualserver_channelgroup_permission_list', channel: 'b_virtualserver_channel_permission_list', client: 'b_virtualserver_client_permission_list', channelclient: 'b_virtualserver_channelclient_permission_list' };

    const api = {
      GetPermissionCatalog: () => ok(CATALOG),
      GetOwnPermissions: () => ok(Object.fromEntries(Object.entries(x.admin().own).filter(([name]) => reported(name)))),
      GetPermissions: (kind, id, id2) => need(LIST_NEED[kind], () => ok(permsOf(key(kind, id, id2)))),
      SetPermissions(kind, id, id2, perms) {
        return need('i_permission_modify_power', () => {
          for (const p of perms) if (!CATALOG.some((c) => c.name === p.name)) return fail('permissão desconhecida: ' + p.name);
          const l = permsOf(key(kind, id, id2));
          perms.forEach((p) => { const i = l.findIndex((q) => q.name === p.name); if (i === -1) l.push(Object.assign({}, p)); else l[i] = Object.assign({}, p); });
          reflect(kind, id);
          return done();
        });
      },
      RemovePermissions(kind, id, id2, names) {
        return need('i_permission_modify_power', () => {
          x.admin().perms[key(kind, id, id2)] = permsOf(key(kind, id, id2)).filter((p) => !names.includes(p.name));
          reflect(kind, id);
          return done();
        });
      },
      ExplainPermissions(channelID, databaseID) {
        return need('b_client_permissionoverview_view', () => {
          const p = people().find((y) => y.databaseId === databaseID);
          if (!p) return fail('pessoa desconhecida');
          const c = x.st().clients.find((y) => y.databaseId === databaseID);
          const from = p.serverGroups.map((g) => ['servergroup', g, key('servergroup', g)]).concat([['channelgroup', (c && c.channelGroupId) || 8, key('channelgroup', (c && c.channelGroupId) || 8)], ['channel', 0, key('channel', channelID)], ['client', 0, key('client', databaseID)], ['channelclient', 0, key('channelclient', channelID, databaseID)]]);
          const by = new Map();
          from.forEach(([kind, groupId, k]) => permsOf(k).forEach((q) => { if (!by.has(q.name)) by.set(q.name, []); by.get(q.name).push({ kind, groupId, value: q.value, negated: q.negated, skip: q.skip, wins: false }); }));
          const rank = ['servergroup', 'channel', 'channelgroup', 'client', 'channelclient'];
          return ok(Array.from(by, ([name, sources]) => {
            const best = sources.reduce((a, b) => (rank.indexOf(b.kind) > rank.indexOf(a.kind) || (b.kind === a.kind && b.value > a.value) ? b : a));
            best.wins = true;
            return { name, value: best.value, sources };
          }));
        });
      },

      CreateGroup(kind, name, source) {
        return need('b_virtualserver_' + kind + '_create', () => {
          name = String(name).trim();
          if (!name) return fail('informe o nome do grupo');
          if (list(kind).some((g) => g.name === name)) return fail('já existe um grupo com esse nome');
          const id = ++x.admin().seq, from = find(kind, source);
          list(kind).push(Object.assign(group(id, name, 0, 1, Math.max(0, ...list(kind).map((g) => g.sortId)) + 10, 50), from ? { iconId: from.iconId } : {}));
          x.admin().perms[key(kind, id)] = from ? permsOf(key(kind, source)).filter((p) => p.name !== 'i_group_sort_id').map((p) => Object.assign({}, p)) : [];
          return done(id);
        });
      },
      RenameGroup(kind, id, name) {
        const g = find(kind, id);
        if (!g) return fail('grupo inexistente');
        if (!String(name).trim()) return fail('informe o nome do grupo');
        g.name = String(name).trim();
        x.st().clients.forEach(x.refreshGroups);
        return done();
      },
      DeleteGroup(kind, id) {
        return need('b_virtualserver_' + kind + '_delete', () => {
          const s = x.admin().settings;
          if ([s.get(kind === 'servergroup' ? 'default_server_group' : 'default_channel_group')].includes(String(id))) return fail('o grupo padrão não pode ser apagado');
          const all = x.admin().groups[kind === 'servergroup' ? 'server' : 'channel'];
          all.splice(all.findIndex((g) => g.id === id), 1);
          if (kind === 'servergroup') people().filter((p) => p.serverGroups.includes(id)).forEach((p) => setGroups(p.databaseId, (ids) => ids.filter((g) => g !== id)));
          else x.st().clients.forEach((c) => { if (c.channelGroupId === id) { c.channelGroupId = 8; x.refreshGroups(c); } });
          return done();
        });
      },
      SortGroups(kind, ids) {
        ids.forEach((id, i) => { find(kind, id).sortId = (i + 1) * 10; });
        list(kind).sort((a, b) => a.sortId - b.sortId);
        return done();
      },
      GetGroupMembers(kind, id) {
        return need('b_virtualserver_' + kind + '_client_list', () => ok(kind === 'servergroup'
          ? people().filter((p) => p.serverGroups.includes(id)).sort((a, b) => a.nickname.localeCompare(b.nickname, 'pt-BR'))
          : x.st().clients.filter((c) => c.channelGroupId === id).map((c) => ({ databaseId: c.databaseId, nickname: c.nickname, uid: c.uid, clientId: c.id, channelId: c.channelId, serverGroups: [] }))));
      },
      AddGroupMember(kind, groupID, databaseID, channelID) {
        if (kind === 'servergroup') { people(); setGroups(databaseID, (ids) => ids.filter((g) => g !== groupID).concat([groupID])); return done(); }
        if (!channelID) return fail('escolha o canal');
        const c = x.st().clients.find((y) => y.databaseId === databaseID && y.channelId === channelID);
        if (c) { c.channelGroupId = groupID; x.refreshGroups(c); }
        return done();
      },
      RemoveGroupMember(kind, groupID, databaseID) {
        if (kind === 'servergroup') { people(); setGroups(databaseID, (ids) => ids.filter((g) => g !== groupID)); return done(); }
        const c = x.st().clients.find((y) => y.databaseId === databaseID);
        if (c) { c.channelGroupId = 8; x.refreshGroups(c); }
        return done();
      },

      ListIcons: () => ok(x.admin().icons.map((i) => Object.assign({}, i, { uses: uses(i.id) }))),
      UploadIcons: () => need('b_icon_manage', () => { const id = 9000000 + (++x.admin().seq); x.admin().icons.push({ id, size: 512, modified: now() }); return ok({ ids: [id], errors: [] }); }),
      DeleteIcon: (id) => need('b_icon_manage', () => { x.admin().icons = x.admin().icons.filter((i) => i.id !== id); return ok(null); }),
      SetIcon(kind, id, icon) {
        if (kind === 'server') return need(VS + 'icon_id', () => { x.admin().iconId = icon; return done(); });
        return icon ? api.SetPermissions(kind, id, 0, [perm('i_icon_id', icon)]) : api.RemovePermissions(kind, id, 0, ['i_icon_id']);
      },

      GetServerSettings() {
        const a = x.admin(), sv = x.st().server;
        if (!a.changed) { // o ponto de partida é o que a aba já mostra
          a.settings.set('name', sv.name); a.settings.set('welcomemessage', sv.welcomeMessage); a.settings.set('maxclients', String(sv.maxClients));
          a.settings.set('hostbanner_gfx_url', sv.bannerUrl || ''); a.settings.set('hostbanner_url', sv.bannerLink || '');
        }
        return ok(SETTINGS.map(([k, kind, p, , min, max]) => ({ key: k, kind, perm: VS + p, value: a.settings.get(k), known: true, min: min || 0, max: max || 0 })));
      },
      SetServerSettings(ch) {
        const a = x.admin();
        for (const k of Object.keys(ch)) {
          const s = SETTINGS.find((y) => y[0] === k);
          if (!s) return fail('configuração desconhecida');
          const no = refused(VS + s[2]);
          if (no) return fail(no);
          if (s[1] === 'int' && !(ch[k].trim() !== '' && Number(ch[k]) >= s[4] && Number(ch[k]) <= s[5])) return fail('valor inválido em "' + k + '": use um número de ' + s[4] + ' a ' + s[5]);
        }
        return api.GetServerSettings().then(() => {
          a.changed = true;
          Object.keys(ch).forEach((k) => a.settings.set(k, k === 'password' ? (ch[k] ? '1' : '0') : ch[k]));
          return done();
        });
      },

      MoveChannel(channelID, parentID, afterID) {
        const s = x.st(), c = x.findChannel(channelID);
        if (!c) return fail('o canal não existe mais');
        for (let p = x.findChannel(parentID); p; p = x.findChannel(p.parentId)) if (p.id === channelID) return fail('um canal não pode ficar dentro dele mesmo');
        const kids = (id) => s.channels.filter((y) => y.parentId === id && y !== c);
        const order = new Map();
        [0].concat(s.channels.map((y) => y.id)).forEach((id) => order.set(id, kids(id)));
        const sib = order.get(parentID);
        sib.splice(afterID ? sib.findIndex((y) => y.id === afterID) + 1 : 0, 0, c);
        c.parentId = parentID;
        const out = [];
        const walk = (id, depth) => order.get(id).forEach((y) => { y.depth = depth; out.push(y); walk(y.id, depth + 1); });
        walk(0, 0);
        s.channels = out;
        return done();
      },

      ListPeople: (start, count) => need('b_virtualserver_client_dblist', () => { const all = people(); return ok({ people: all.slice(start, start + count), total: all.length }); }),
      FindPeople: (text) => need('b_virtualserver_client_dbsearch', () => { const l = people().filter((p) => p.uid === text || p.nickname.toLowerCase().includes(String(text).toLowerCase())); return ok({ people: l.slice(0, 30), total: l.length }); }),
      GetPerson: (id) => { const p = people().find((y) => y.databaseId === id); return p ? ok(p) : fail('o servidor não tem os dados desta pessoa'); },
      SetPersonDescription: (id, text) => need('b_client_modify_dbproperties', () => { people(); x.admin().people.get(id).description = String(text); return done(); }),

      GetBans: () => need('b_client_ban_list', () => ok(x.admin().bans)),
      AddBan: (b) => need('b_client_ban_create', () => {
        if (b.ip && !/^[\d.]+$|:/.test(b.ip)) return fail('endereço IP inválido');
        x.admin().bans.unshift(Object.assign({}, b, { id: ++x.admin().seq, lastNickname: '', created: now(), invoker: x.st().self.nickname, enforcements: 0 }));
        return ok(null);
      }),
      DeleteBan: (id) => need('b_client_ban_delete', () => { x.admin().bans = x.admin().bans.filter((b) => b.id !== id); return ok(null); }),
      DeleteAllBans: () => need('b_client_ban_delete', () => { x.admin().bans = []; return ok(null); }),

      GetPrivilegeKeys: () => need('b_virtualserver_token_list', () => ok(x.admin().keys)),
      AddPrivilegeKey: (kind, groupId, channelId, description) => need('b_virtualserver_token_add', () => {
        const k = 'Demo' + Math.random().toString(36).slice(2, 12) + Math.random().toString(36).slice(2, 12);
        x.admin().keys.push({ key: k, kind, groupId, channelId, created: now(), description });
        return ok(k);
      }),
      DeletePrivilegeKey: (k) => need('b_virtualserver_token_delete', () => { x.admin().keys = x.admin().keys.filter((y) => y.key !== k); return ok(null); }),
      GetTempPasswords: () => ok(x.admin().temp),
      AddTempPassword: (password, description, seconds, channelId) => { x.admin().temp.push({ password, description, creator: x.st().self.nickname, start: now(), end: now() + seconds, channelId }); return ok(null); },
      DeleteTempPassword: (password) => { x.admin().temp = x.admin().temp.filter((p) => p.password !== password); return ok(null); },

      GetComplaints: () => need('b_client_complain_list', () => ok(x.admin().complaints)),
      AddComplaint: (id, message) => need('i_client_complain_power', () => {
        const p = people().find((y) => y.databaseId === id), me = x.findClient(x.SELF_ID);
        x.admin().complaints.push({ targetId: id, targetName: p ? p.nickname : '', fromId: me.databaseId, fromName: me.nickname, message, time: now() });
        return ok(null);
      }),
      DeleteComplaint: (target, from) => need('b_client_complain_delete', () => { x.admin().complaints = x.admin().complaints.filter((c) => c.targetId !== target || (from && c.fromId !== from)); return ok(null); }),
      GetServerLog: (before) => need('b_virtualserver_log_view', () => {
        const from = before || 120, lines = [];
        for (let i = from; i > Math.max(0, from - 50); i--) {
          const [level, area, text] = [['INFO', 'VirtualServerBase', 'client connected \'Ana Banana\'(id:104) from 192.0.2.4:51234'], ['INFO', 'VirtualServer', 'permission \'i_channel_join_power\'(id:141) with values (value:10, negated:0, skipchannel:0) was added by \'Zé Pequeno\'(id:103) to servergroup \'Normal\'(id:7)'],
            ['WARNING', 'VirtualServer', 'client \'Tião\'(id:106) was kicked from channel'], ['ERROR', 'Accounting', 'demonstração de uma linha de erro'], ['INFO', 'VirtualServerBase', 'client disconnected \'Marcão\'(id:105) reason \'reasonmsg=tchau\'']][i % 5];
          lines.push({ time: Date.now() - (120 - i) * 780000, level, area, text });
        }
        return ok({ lines, next: Math.max(0, from - 50) });
      }),

      // só no modo demonstração: muda as nossas permissões ("faltam" estas), como faria um administrador
      _mockLack(names) {
        const a = x.admin();
        a.own = Object.fromEntries(CATALOG.map((p) => [p.name, names.includes(p.name) || names === 'all' ? 0 : p.bool ? 1 : 75]));
        a.permsRev++;
        return done();
      },
      // só no modo demonstração: o aviso do dono do servidor para quem entra
      _mockHostMessage(text, quit) { x.hostMessage({ text, quit: !!quit }); return ok(null); },
    };
    return api;
  }

  window.FuritoMockAdmin = { server, methods };
})();
