package backend

import (
	"errors"
	"image"
	"image/color"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"furito-ts/ts3"
)

// Teste ao vivo da administração do servidor, com três pessoas: o dono, um
// moderador com poucas permissões e um visitante sem nenhuma. Muda tudo num
// servidor; use um descartável (não roda por padrão):
//
//	FURITO_ICON_TEST_HOST=127.0.0.1:19987 FURITO_ICON_TEST_TOKEN=... go test ./backend/ -run LiveServerAdmin -v
func TestLiveServerAdmin(t *testing.T) {
	host, token := os.Getenv("FURITO_ICON_TEST_HOST"), os.Getenv("FURITO_ICON_TEST_TOKEN")
	if host == "" || token == "" {
		t.Skip("defina FURITO_ICON_TEST_HOST e FURITO_ICON_TEST_TOKEN")
	}
	type person struct {
		app *App
		em  *fakeEmitter
		*API
	}
	join := func(name string) person {
		t.Helper()
		dir := t.TempDir()
		app, err := NewApp(Options{IdentityPath: filepath.Join(dir, "id.json"), SettingsPath: filepath.Join(dir, "cfg", "s.json"), DisableAudioDevices: true})
		if err != nil {
			t.Fatal(err)
		}
		em := &fakeEmitter{}
		app.SetEmitter(em)
		t.Cleanup(app.Shutdown)
		if err := app.API().Connect(ConnectRequest{Host: host, Nickname: name}); err != nil {
			t.Fatal(err)
		}
		waitFor(t, name+" conectar", 12*time.Second, func() bool {
			st := app.API().GetState()
			return st.Status == "connected" && st.Self.ClientID != 0 && len(st.Channels) > 0 && len(st.Groups.Server) > 0
		})
		return person{app, em, app.API()}
	}
	me := func(p person) ClientDTO {
		st := p.GetState()
		for _, cl := range st.Clients {
			if cl.ID == st.Self.ClientID {
				return cl
			}
		}
		return ClientDTO{}
	}
	group := func(p person, kind, name string) GroupEntry {
		list := p.GetState().Groups.Server
		if kind == "channelgroup" {
			list = p.GetState().Groups.Channel
		}
		for _, g := range list {
			if g.Name == name && g.Type == 1 {
				return g
			}
		}
		return GroupEntry{}
	}
	channel := func(p person, name string) ChannelDTO {
		for _, ch := range p.GetState().Channels {
			if ch.Name == name {
				return ch
			}
		}
		return ChannelDTO{}
	}
	must := func(what string, err error) {
		t.Helper()
		if err != nil {
			t.Errorf("%s: %v", what, err)
		}
	}
	// refused confere que a recusa diz qual permissão faltou.
	refused := func(what string, err error, perm string) {
		t.Helper()
		var se *ts3.ServerError
		if !errors.As(err, &se) || se.Permission != perm {
			t.Errorf("%s deveria ser recusado por falta de %s: %v", what, perm, err)
		}
	}
	soon := func(what string, cond func() bool) { t.Helper(); waitFor(t, what, 4*time.Second, cond) }

	owner, mod, guest := join("Dona"), join("Moderador"), join("Visitante")
	modDB, guestDB := me(mod).DatabaseID, me(guest).DatabaseID

	// ---- 1. base: o que podemos fazer, e as recusas
	catalog, err := owner.GetPermissionCatalog()
	must("catálogo", err)
	if len(catalog) < 200 {
		t.Fatalf("catálogo com %d permissões", len(catalog))
	}
	for _, p := range catalog {
		if p.Text == "" {
			t.Errorf("permissão sem texto em português: %s (%s)", p.Name, p.Desc)
		}
	}
	own, err := guest.GetOwnPermissions()
	must("permissões do visitante", err)
	for _, name := range []string{"b_virtualserver_modify_name", "b_client_ban_list", "b_virtualserver_token_list", "i_group_modify_power"} {
		if v, known := own[name]; !known || v != 0 {
			t.Errorf("visitante: %s = %d (%v), deveria ser sabidamente 0", name, v, known)
		}
	}
	if v, known := own["b_virtualserver_client_dbsearch"]; known {
		t.Errorf("o servidor não informa se podemos procurar pessoas, e veio %d", v)
	}
	refused("mudar o nome do servidor", guest.SetServerSettings(map[string]string{"name": "x"}), "b_virtualserver_modify_name")
	refused("criar grupo", second(guest.CreateGroup("servergroup", "x", 0)), "b_virtualserver_servergroup_create")
	refused("ver banimentos", second(guest.GetBans()), "b_client_ban_list")
	refused("ver pessoas", second(guest.ListPeople(0, 25)), "b_virtualserver_client_dblist")
	// (cada recusa pesa na proteção contra excesso de comandos: divididas entre dois)
	refused("ver chaves", second(mod.GetPrivilegeKeys()), "b_virtualserver_token_list")
	refused("ver o registro", second(mod.GetServerLog(0)), "b_virtualserver_log_view")
	refused("ver reclamações", second(mod.GetComplaints()), "b_client_complain_list")

	rev := owner.GetState().Server.PermsRev
	must("usar a chave de dono", owner.UsePrivilegeKey(token))
	soon("as permissões do dono chegarem", func() bool { return owner.GetState().Server.PermsRev != rev })
	own, err = owner.GetOwnPermissions()
	must("permissões do dono", err)
	if own["b_virtualserver_modify_name"] != 1 || own["b_virtualserver_servergroup_create"] != 1 || own["i_group_modify_power"] < 75 {
		t.Errorf("permissões do dono: %v", own)
	}

	// ---- 2. ícones
	dir := t.TempDir()
	picture := func(name string, w, h int, c color.Color) string {
		img := image.NewNRGBA(image.Rect(0, 0, w, h))
		for y := 0; y < h; y++ {
			for x := 0; x < w; x++ {
				img.Set(x, y, c)
			}
		}
		file := filepath.Join(dir, name)
		os.WriteFile(file, encodePNG(t, img), 0o600)
		return file
	}
	files := []string{picture("grande.png", 500, 300, color.NRGBA{R: 255, A: 255}), picture("pequeno.png", 16, 16, color.NRGBA{B: 200, A: 255}), picture("verde.png", 40, 40, color.NRGBA{G: 160, A: 255})}
	pick := func(string, bool) ([]string, error) { return files, nil }
	owner.app.SetOpenPicker(pick)
	guest.app.SetOpenPicker(pick)
	up, err := owner.UploadIcons()
	must("enviar ícones", err)
	if len(up.IDs) != 3 || len(up.Errors) != 0 {
		t.Fatalf("envio: %+v", up)
	}
	if res, _ := guest.UploadIcons(); len(res.IDs) != 0 || len(res.Errors) != 3 || !strings.Contains(res.Errors[0], "(b_icon_manage)") && !strings.Contains(res.Errors[0], "(i_max_icon_filesize)") {
		t.Errorf("o visitante não deveria poder enviar ícones: %+v", res)
	}
	iconIDs := map[uint32]IconFileDTO{}
	icons, err := owner.ListIcons()
	must("listar ícones", err)
	for _, ic := range icons {
		iconIDs[ic.ID] = ic
	}
	high := uint32(0) // um número acima de 2³¹: é o que o TS6 escreve em 64 bits
	for _, id := range up.IDs {
		if _, ok := iconIDs[id]; !ok {
			t.Errorf("ícone %d não está na lista", id)
		}
		if id >= 1<<31 {
			high = id
		}
		if url, err := guest.GetIcon(int64(id)); err != nil || !strings.HasPrefix(url, "data:image/png") {
			t.Errorf("o visitante deveria ver o ícone %d: %v", id, err)
		}
	}
	for i := 0; high == 0 && i < 40; i++ {
		files = []string{picture("alto.png", 16, 16, color.NRGBA{R: uint8(i * 6), G: 90, A: 255})}
		res, err := owner.UploadIcons()
		must("enviar ícone de número alto", err)
		if len(res.IDs) == 1 && res.IDs[0] >= 1<<31 {
			high = res.IDs[0]
		}
	}
	if high == 0 {
		t.Fatal("nenhum ícone de número alto")
	}

	// ---- 3. grupos
	modGroup, err := owner.CreateGroup("servergroup", "Mod", 0)
	must("criar grupo", err)
	copyGroup, err := owner.CreateGroup("servergroup", "Mod cópia", modGroup)
	must("copiar grupo", err)
	helper, err := owner.CreateGroup("channelgroup", "Ajudante", 0)
	must("criar grupo de canal", err)
	if modGroup == 0 || copyGroup == 0 || copyGroup == modGroup || helper == 0 {
		t.Fatalf("grupos: %d %d %d", modGroup, copyGroup, helper)
	}
	must("renomear", owner.RenameGroup("servergroup", copyGroup, "Veterano"))
	must("ícone do grupo", owner.SetIcon("servergroup", modGroup, high))
	must("nome na árvore", owner.SetPermissions("servergroup", modGroup, 0, []PermDTO{{Name: "i_group_show_name_in_tree", Value: 2}}))
	admin := group(owner, "servergroup", "Server Admin").ID
	soon("o grupo aparecer para os outros", func() bool {
		g := group(guest, "servergroup", "Mod")
		return g.ID == modGroup && g.IconID == high && g.NameMode == 2 && group(guest, "servergroup", "Veterano").ID == copyGroup
	})
	order := []int{copyGroup, modGroup, admin}
	must("ordenar grupos", owner.SortGroups("servergroup", order))
	soon("a ordem chegar", func() bool {
		pos := map[int]int{}
		for i, g := range guest.GetState().Groups.Server {
			pos[g.ID] = i
		}
		return pos[copyGroup] < pos[modGroup] && pos[modGroup] < pos[admin]
	})
	must("pôr o moderador no grupo", owner.AddGroupMember("servergroup", modGroup, modDB, 0))
	soon("o grupo no moderador", func() bool { return strings.HasSuffix(me(mod).NameSuffix, "[Mod]") })
	members, err := owner.GetGroupMembers("servergroup", modGroup)
	must("membros", err)
	if len(members) != 1 || members[0].DatabaseID != modDB || members[0].Nickname != "Moderador" || members[0].ClientID != me(mod).ID {
		t.Errorf("membros: %+v", members)
	}
	lobby := owner.GetState().Channels[0].ID
	must("grupo de canal", owner.AddGroupMember("channelgroup", helper, guestDB, lobby))
	soon("o grupo de canal no visitante", func() bool { return me(guest).ChannelGroup == "Ajudante" })
	members, err = owner.GetGroupMembers("channelgroup", helper)
	must("membros do grupo de canal", err)
	if len(members) != 1 || members[0].Nickname != "Visitante" || members[0].ChannelID != lobby {
		t.Errorf("membros do grupo de canal: %+v", members)
	}
	must("tirar do grupo de canal", owner.RemoveGroupMember("channelgroup", helper, guestDB, lobby))
	soon("a volta ao grupo padrão", func() bool { return me(guest).ChannelGroupID == owner.GetState().Server.DefaultChannelGroup })
	must("apagar grupo", owner.DeleteGroup("servergroup", copyGroup))
	must("apagar grupo de canal", owner.DeleteGroup("channelgroup", helper))
	soon("os grupos sumirem", func() bool {
		return group(guest, "servergroup", "Veterano").ID == 0 && group(guest, "channelgroup", "Ajudante").ID == 0
	})

	// ---- 4. permissões
	must("permissões do moderador", owner.SetPermissions("servergroup", modGroup, 0, []PermDTO{
		{Name: "b_client_ban_list", Value: 1}, {Name: "b_virtualserver_modify_name", Value: 1}, {Name: "i_client_talk_power", Value: 30},
	}))
	soon("o moderador ficar sabendo", func() bool {
		own, err := mod.GetOwnPermissions()
		return err == nil && own["b_client_ban_list"] == 1 && own["b_virtualserver_modify_name"] == 1
	})
	must("o moderador muda o nome", mod.SetServerSettings(map[string]string{"name": "Casa do Moderador"}))
	refused("o moderador muda a senha", mod.SetServerSettings(map[string]string{"password": "x"}), "b_virtualserver_modify_password")
	refused("o moderador muda o grupo", mod.SetPermissions("servergroup", modGroup, 0, []PermDTO{{Name: "b_client_ban_create", Value: 1}}), "i_group_modify_power")
	must("tirar permissão", owner.RemovePermissions("servergroup", modGroup, 0, []string{"b_client_ban_list"}))
	soon("o moderador perder a permissão", func() bool { own, _ := mod.GetOwnPermissions(); return own["b_client_ban_list"] == 0 })

	for _, tt := range []struct {
		kind    string
		id, id2 int
		neg     bool
		skip    bool
	}{{"servergroup", modGroup, 0, true, true}, {"channelgroup", group(owner, "channelgroup", "Operator").ID, 0, false, false}, {"channel", lobby, 0, false, false}, {"client", guestDB, 0, false, true}, {"channelclient", lobby, guestDB, false, false}} {
		must("gravar em "+tt.kind, owner.SetPermissions(tt.kind, tt.id, tt.id2, []PermDTO{{Name: "i_client_poke_power", Value: 7, Negated: tt.neg, Skip: tt.skip}, {Name: "i_icon_id", Value: int(high)}}))
		perms, err := owner.GetPermissions(tt.kind, tt.id, tt.id2)
		must("ler de "+tt.kind, err)
		got := map[string]PermDTO{}
		for _, p := range perms {
			got[p.Name] = p
		}
		if p := got["i_client_poke_power"]; p.Value != 7 || p.Negated != tt.neg || p.Skip != tt.skip {
			t.Errorf("%s: %+v", tt.kind, p)
		}
		if p := got["i_icon_id"]; uint32(p.Value) != high {
			t.Errorf("%s: ícone %d, esperado %d", tt.kind, p.Value, high)
		}
		if tt.kind == "channel" {
			soon("o ícone do canal", func() bool { return guest.GetState().Channels[0].IconID == high })
		}
		if tt.kind == "client" {
			soon("o ícone da pessoa", func() bool { ic := me(guest).Icons; return len(ic) > 0 && ic[len(ic)-1].ID == high })
		}
		must("limpar "+tt.kind, owner.RemovePermissions(tt.kind, tt.id, tt.id2, []string{"i_client_poke_power", "i_icon_id"}))
		perms, _ = owner.GetPermissions(tt.kind, tt.id, tt.id2)
		for _, p := range perms {
			if p.Name == "i_client_poke_power" || p.Name == "i_icon_id" {
				t.Errorf("%s: %s continua lá", tt.kind, p.Name)
			}
		}
	}

	// o valor calculado tem de ser o que o servidor aplica: o poder de fala
	// aparece de volta em cada pessoa
	g1, _ := owner.CreateGroup("servergroup", "P1", 0)
	g2, _ := owner.CreateGroup("servergroup", "P2", 0)
	must("P1", owner.AddGroupMember("servergroup", g1, guestDB, 0))
	must("P2", owner.AddGroupMember("servergroup", g2, guestDB, 0))
	cgroup := me(guest).ChannelGroupID
	const talk = "i_client_talk_power"
	type give struct {
		kind    string
		id, id2 int
		p       PermDTO
	}
	sg := func(id, v int, neg, skip bool) give {
		return give{"servergroup", id, 0, PermDTO{Name: talk, Value: v, Negated: neg, Skip: skip}}
	}
	cg := give{"channelgroup", cgroup, 0, PermDTO{Name: talk, Value: 5}}
	person1 := func(v int, skip bool) give {
		return give{"client", guestDB, 0, PermDTO{Name: talk, Value: v, Skip: skip}}
	}
	inChannel := give{"channelclient", lobby, guestDB, PermDTO{Name: talk, Value: 3}}
	for i, combo := range [][]give{
		{sg(g1, 10, false, false)},
		{sg(g1, 10, false, false), sg(g2, 30, false, false)},
		{sg(g1, 10, true, false), sg(g2, 30, false, false)},
		{sg(g1, 10, false, false), sg(g2, 30, true, false)},
		{sg(g1, 30, true, false), sg(g2, 10, false, false)},
		{sg(g1, 30, true, false), sg(g2, 10, true, false)},
		{sg(g1, 10, true, false), sg(g2, 30, true, false)},
		{sg(g1, 10, false, false), sg(g2, 10, true, true), cg},
		{sg(g1, 10, false, false), sg(g2, 30, false, false), cg},
		{sg(g1, 10, false, false), sg(g2, 30, false, true), cg},
		{sg(g1, 10, false, true), sg(g2, 30, false, false), cg},
		{sg(g1, 10, true, true), sg(g2, 30, false, false), cg},
		{sg(g1, 10, false, false), person1(20, false)},
		{sg(g1, 40, false, false), person1(20, false)},
		{sg(g1, 40, true, false), person1(20, false)},
		{sg(g1, 40, false, false), person1(20, false), cg},
		{sg(g1, 40, false, false), person1(20, true), cg},
		{sg(g1, 40, false, true), person1(20, false), cg},
		{person1(20, true), cg, inChannel},
		{sg(g1, 40, false, true), cg, inChannel},
		{cg, {"channel", lobby, 0, PermDTO{Name: talk, Value: 7}}},
	} {
		for _, g := range combo {
			must("combinação", owner.SetPermissions(g.kind, g.id, g.id2, []PermDTO{g.p}))
		}
		time.Sleep(150 * time.Millisecond)
		explain, err := owner.ExplainPermissions(lobby, guestDB)
		must("explicar", err)
		value, wins := 0, "nada"
		for _, e := range explain {
			if e.Name == talk {
				value = e.Value
				for _, s := range e.Sources {
					if s.Wins {
						wins = s.Kind
					}
				}
			}
		}
		if real := me(guest).TalkPower; value != real {
			t.Errorf("combinação %d: calculado %d (%s), o servidor aplica %d: %+v", i, value, wins, real, combo)
		}
		for _, g := range combo {
			must("desfazer combinação", owner.RemovePermissions(g.kind, g.id, g.id2, []string{talk}))
		}
	}

	// ---- 5. configurações do servidor
	settings, err := owner.GetServerSettings()
	must("ler configurações", err)
	want := map[string]string{
		"name": "Casa | Nova", "name_phonetic": "casa", "maxclients": "20", "reserved_slots": "2", "welcomemessage": "Oi [b]gente[/b]\nlinha 2",
		"hostmessage": "Leia as regras", "hostmessage_mode": "2", "hostbanner_gfx_url": "https://exemplo.com/a.png", "hostbanner_url": "https://exemplo.com",
		"hostbanner_gfx_interval": "120", "hostbanner_mode": "2", "hostbutton_gfx_url": "https://exemplo.com/b.png", "hostbutton_tooltip": "Nosso site", "hostbutton_url": "https://exemplo.com/x",
		"needed_identity_security_level": "8", "codec_encryption_mode": "2", "antiflood_points_tick_reduce": "7", "antiflood_points_needed_command_block": "170",
		"antiflood_points_needed_ip_block": "270", "antiflood_points_needed_plugin_block": "9", "complain_autoban_count": "4", "complain_autoban_time": "1100", "complain_remove_time": "3500",
		"default_channel_admin_group": "", "channel_temp_delete_delay_default": "30", "priority_speaker_dimm_modificator": "-12.5", "min_clients_in_channel_before_forced_silence": "80",
		"download_quota": "900", "upload_quota": "800", "max_download_total_bandwidth": "5000000", "max_upload_total_bandwidth": "4000000",
		"log_client": "1", "log_query": "1", "log_channel": "1", "log_permissions": "1", "log_server": "1", "log_filetransfer": "1", "password": "segredo",
	}
	for _, s := range settings {
		if !s.Known {
			t.Errorf("o servidor não informou %s", s.Key)
		}
		if v, ok := want[s.Key]; !ok {
			if s.Key != "default_server_group" && s.Key != "default_channel_group" {
				t.Errorf("%s fica sem teste", s.Key)
			}
			want[s.Key] = s.Value
		} else if v == "" {
			want[s.Key] = s.Value
		}
	}
	// um por um, para achar o que o servidor não aceita
	for key, value := range want {
		must("mudar "+key, owner.SetServerSettings(map[string]string{key: value}))
	}
	want["password"] = "1"
	check := func(what string, want map[string]string) {
		t.Helper()
		settings, err := owner.GetServerSettings()
		must("reler configurações", err)
		for _, s := range settings {
			if v, ok := want[s.Key]; ok && s.Value != v {
				t.Errorf("%s: %s = %q, esperado %q", what, s.Key, s.Value, v)
			}
		}
	}
	check("gravado", want)
	// daqui em diante o teste entra e sai muito, sempre do mesmo endereço
	must("afrouxar o anti-flood", owner.SetServerSettings(map[string]string{"antiflood_points_needed_ip_block": "100000", "antiflood_points_needed_command_block": "100000", "antiflood_points_tick_reduce": "1000"}))
	unlimited := map[string]string{"download_quota": "", "upload_quota": "", "max_download_total_bandwidth": "", "max_upload_total_bandwidth": "", "password": ""}
	must("sem limites", owner.SetServerSettings(unlimited))
	unlimited["password"] = "0"
	check("sem limites", unlimited)
	must("ícone do servidor", owner.SetIcon("server", 0, high))
	must("ícone do grupo, de novo", owner.SetIcon("servergroup", modGroup, high))
	soon("as mudanças chegarem ao visitante", func() bool {
		srv := guest.GetState().Server
		return srv.Name == "Casa | Nova" && srv.IconID == high && srv.ButtonURL == "https://exemplo.com/b.png" && srv.ButtonTooltip == "Nosso site" && srv.ButtonLink == "https://exemplo.com/x"
	})
	newcomer := join("Novato")
	soon("o aviso do servidor aparecer para quem entra", func() bool { return len(newcomer.em.eventsNamed("hostMessage")) == 1 })
	newcomer.Disconnect()

	// ---- 6. canais
	for _, name := range []string{"A", "B", "C"} {
		must("criar canal", owner.CreateChannel(ChannelSpec{Name: name, Kind: "permanent", MaxClients: -1, Codec: 4, CodecQuality: 6}))
	}
	soon("os canais aparecerem", func() bool { return channel(guest, "C").ID != 0 })
	a, b, c := channel(owner, "A").ID, channel(owner, "B").ID, channel(owner, "C").ID
	treeOf := func(p person) string {
		out := ""
		for _, ch := range p.GetState().Channels[1:] {
			out += strings.Repeat(">", ch.Depth) + ch.Name + " "
		}
		return strings.TrimSpace(out)
	}
	move := func(id, parent, after int, want string) {
		t.Helper()
		must("mover para "+want, owner.MoveChannel(id, parent, after))
		waitFor(t, "a árvore ficar "+want+", mas está "+treeOf(guest), 4*time.Second, func() bool { return treeOf(guest) == want && treeOf(owner) == want })
	}
	move(c, 0, a, "A C B")
	move(b, a, 0, "A >B C")
	move(c, a, b, "A >B >C")
	move(c, a, 0, "A >C >B")
	move(c, b, 0, "A >B >>C")
	if err := owner.MoveChannel(a, c, 0); err == nil {
		t.Error("um canal não pode ir para dentro dele mesmo")
	}
	move(b, 0, a, "A B >C")
	refused("mover canal", guest.MoveChannel(a, 0, b), "b_channel_modify_sortorder")
	banner, mode, family := "https://exemplo.com/canal.png", 2, 5
	must("banner e limite do canal", owner.EditChannel(b, ChannelSpec{Name: "B", Kind: "permanent", MaxClients: -1, Codec: 4, CodecQuality: 6, BannerURL: &banner, BannerMode: &mode, MaxFamilyClients: &family}))
	soon("banner e limite chegarem", func() bool {
		ch := channel(guest, "B")
		return ch.BannerURL == banner && ch.BannerMode == 2 && ch.MaxFamilyClients == 5
	})
	for _, family := range []int{-2, 5, -1, 5} {
		must("limite com subcanais", owner.EditChannel(b, ChannelSpec{Name: "B", Kind: "permanent", MaxClients: -1, Codec: 4, CodecQuality: 6, MaxFamilyClients: &family}))
		waitFor(t, "limite com subcanais", 4*time.Second, func() bool { return channel(guest, "B").MaxFamilyClients == family })
	}

	// ---- 7. pessoas e moderação
	page, err := owner.ListPeople(0, 50)
	must("pessoas", err)
	if len(page.People) < 3 || len(page.People)+page.Hidden != page.Total {
		t.Errorf("pessoas: %+v", page)
	}
	found, err := owner.FindPeople("oderad")
	must("busca", err)
	if len(found.People) != 1 || found.People[0].DatabaseID != modDB || found.People[0].ClientID == 0 {
		t.Errorf("busca por apelido: %+v", found)
	}
	found, err = owner.FindPeople(me(guest).UID)
	if err != nil || len(found.People) != 1 || found.People[0].Nickname != "Visitante" {
		t.Errorf("busca por identidade: %+v, %v", found, err)
	}
	if found, err := owner.FindPeople("ninguém com este nome"); err != nil || len(found.People) != 0 {
		t.Errorf("busca sem resultado: %+v, %v", found, err)
	}
	must("anotação", owner.SetPersonDescription(guestDB, "entrou hoje | novo"))
	soon("a anotação chegar", func() bool { return me(guest).Description == "entrou hoje | novo" })
	p, err := owner.GetPerson(guestDB)
	must("pessoa", err)
	if p.Description != "entrou hoje | novo" || len(p.ServerGroups) != 2 || p.LastIP == "" {
		t.Errorf("pessoa: %+v", p)
	}

	// quem está num grupo não está no padrão, e estes não deixam usar chaves
	must("sair de P1", owner.RemoveGroupMember("servergroup", g1, guestDB, 0))
	must("sair de P2", owner.RemoveGroupMember("servergroup", g2, guestDB, 0))
	key, err := owner.AddPrivilegeKey("servergroup", modGroup, 0, "convite")
	must("criar chave", err)
	key2, err := owner.AddPrivilegeKey("channelgroup", group(owner, "channelgroup", "Channel Admin").ID, a, "")
	must("criar chave de canal", err)
	keys, err := owner.GetPrivilegeKeys()
	must("listar chaves", err)
	if len(keys) != 2 {
		t.Errorf("chaves: %d", len(keys))
	}
	must("o visitante usa a chave", guest.UsePrivilegeKey(key))
	soon("o visitante virar moderador", func() bool { return strings.Contains(strings.Join(me(guest).ServerGroups, ","), "Mod") })
	must("apagar chave", owner.DeletePrivilegeKey(key2))
	if keys, _ := owner.GetPrivilegeKeys(); len(keys) != 0 {
		t.Errorf("sobraram %d chaves", len(keys))
	}
	must("tirar do grupo", owner.RemoveGroupMember("servergroup", modGroup, guestDB, 0))

	must("reclamar", guest.AddComplaint(modDB, "fala alto"))
	comps, err := owner.GetComplaints()
	must("reclamações", err)
	if len(comps) != 1 || comps[0].TargetName != "Moderador" || comps[0].FromName != "Visitante" || comps[0].Message != "fala alto" {
		t.Errorf("reclamações: %+v", comps)
	}
	must("apagar reclamação", owner.DeleteComplaint(modDB, guestDB))
	must("reclamar de novo", guest.AddComplaint(modDB, "outra"))
	must("apagar todas", owner.DeleteComplaint(modDB, 0))
	if comps, err := owner.GetComplaints(); err != nil || len(comps) != 0 {
		t.Errorf("sobraram reclamações: %+v, %v", comps, err)
	}

	must("senha do servidor", owner.SetServerSettings(map[string]string{"password": "fixa"}))
	must("senha temporária", owner.AddTempPassword("visita", "festa", 600, a, ""))
	pws, err := owner.GetTempPasswords()
	must("senhas temporárias", err)
	if len(pws) != 1 || pws[0].Password != "visita" || pws[0].End-pws[0].Start != 600 || pws[0].ChannelID != a {
		t.Errorf("senhas temporárias: %+v", pws)
	}
	enter := func(password string) (string, int) {
		app, err := NewApp(Options{IdentityPath: filepath.Join(t.TempDir(), "id.json"), SettingsPath: filepath.Join(t.TempDir(), "s.json"), DisableAudioDevices: true})
		if err != nil {
			t.Fatal(err)
		}
		defer app.Shutdown()
		app.API().Connect(ConnectRequest{Host: host, Nickname: "Convidado", ServerPassword: password})
		for i := 0; i < 100; i++ {
			st := app.API().GetState()
			if st.Status == "connected" && st.Self.ChannelID != 0 {
				return "", st.Self.ChannelID
			}
			if st.Error != "" {
				return st.Error, 0
			}
			time.Sleep(100 * time.Millisecond)
		}
		return "não respondeu", 0
	}
	if reason, ch := enter("visita"); reason != "" || ch != a {
		t.Errorf("entrar com a senha temporária: %q, canal %d", reason, ch)
	}
	must("apagar senha temporária", owner.DeleteTempPassword("visita"))
	if reason, _ := enter("visita"); reason == "" {
		t.Error("a senha temporária apagada não deveria servir mais")
	}
	must("tirar a senha", owner.SetServerSettings(map[string]string{"password": ""}))

	must("banir por nome", owner.AddBan(BanDTO{Name: "Fulano.*", Duration: 60, Reason: "teste | nome"}))
	must("banir por IP", owner.AddBan(BanDTO{IP: "203.0.113.9"}))
	must("banir por identidade", owner.AddBan(BanDTO{UID: me(guest).UID, Duration: 3600, Reason: "x"}))
	if err := owner.AddBan(BanDTO{Name: "D.na"}); err == nil {
		t.Error("banir o próprio apelido deveria ser recusado")
	}
	bans, err := owner.GetBans()
	must("banimentos", err)
	if len(bans) != 3 {
		t.Fatalf("banimentos: %+v", bans)
	}
	for _, b := range bans {
		if b.Name != "" && (b.Duration != 60 || b.Reason != "teste | nome" || b.Invoker != "Dona") || b.IP != "" && b.Duration != 0 {
			t.Errorf("banimento: %+v", b)
		}
	}
	must("desfazer um", owner.DeleteBan(bans[0].ID))
	if left, _ := owner.GetBans(); len(left) != 2 {
		t.Errorf("sobraram %d banimentos", len(left))
	}
	must("desfazer todos", owner.DeleteAllBans())
	if left, err := owner.GetBans(); err != nil || len(left) != 0 {
		t.Errorf("sobraram banimentos: %+v, %v", left, err)
	}

	log1, err := owner.GetServerLog(0)
	must("registro", err)
	if len(log1.Lines) != 100 || log1.Next == 0 || log1.Lines[0].Time < log1.Lines[99].Time || log1.Lines[0].Text == "" || log1.Lines[0].Level == "" {
		t.Errorf("registro: %d linhas, próxima %d", len(log1.Lines), log1.Next)
	}
	log2, err := owner.GetServerLog(log1.Next)
	must("página anterior do registro", err)
	if len(log2.Lines) == 0 || log2.Lines[0].Time > log1.Lines[len(log1.Lines)-1].Time || log2.Lines[0] == log1.Lines[len(log1.Lines)-1] {
		t.Errorf("a segunda página deveria continuar a primeira:\n%+v\n%+v", log1.Lines[len(log1.Lines)-1], log2.Lines[0])
	}

	// ---- apagar ícone
	icons, err = owner.ListIcons()
	must("ícones e onde são usados", err)
	for _, ic := range icons {
		if ic.ID == high && strings.Join(ic.Uses, ",") != "servidor,grupo Mod" {
			t.Errorf("usos do ícone: %v", ic.Uses)
		}
	}
	must("apagar ícone", owner.DeleteIcon(high))
	icons, _ = owner.ListIcons()
	for _, ic := range icons {
		if ic.ID == high {
			t.Error("o ícone apagado continua na lista")
		}
	}

	// ---- aviso que manda sair: vale para os outros, não para quem pode mudá-lo
	must("aviso que manda sair", owner.SetServerSettings(map[string]string{"hostmessage": "Em manutenção", "hostmessage_mode": "3"}))
	last := func(p person) HostMessageDTO {
		list := p.em.eventsNamed("hostMessage")
		if len(list) == 0 {
			return HostMessageDTO{}
		}
		return list[len(list)-1].(HostMessageDTO)
	}
	seen := len(guest.em.eventsNamed("hostMessage"))
	must("o visitante volta", guest.Connect(ConnectRequest{Host: host, Nickname: "Visitante"}))
	waitFor(t, "o visitante sair sozinho", 8*time.Second, func() bool {
		return len(guest.em.eventsNamed("hostMessage")) > seen && last(guest).Quit && guest.GetState().Status == "disconnected"
	})
	must("a dona volta", owner.Connect(ConnectRequest{Host: host, Nickname: "Dona"}))
	waitFor(t, "a dona ver o aviso", 8*time.Second, func() bool { return last(owner).Text == "Em manutenção" })
	time.Sleep(500 * time.Millisecond)
	if last(owner).Quit || owner.GetState().Status != "connected" {
		t.Error("a dona deveria poder ficar para mudar o aviso")
	}
	must("tirar o aviso", owner.SetServerSettings(map[string]string{"hostmessage_mode": "0"}))
	must("o visitante volta de novo", guest.Connect(ConnectRequest{Host: host, Nickname: "Visitante"}))
	waitFor(t, "o visitante ficar", 8*time.Second, func() bool {
		return guest.GetState().Status == "connected" && group(guest, "servergroup", "Mod").ID != 0
	})

	must("tirar o ícone do servidor", owner.SetIcon("server", 0, 0))
	must("tirar o ícone do grupo", owner.SetIcon("servergroup", modGroup, 0))
	soon("o grupo ficar sem ícone", func() bool {
		return group(guest, "servergroup", "Mod").IconID == 0 && guest.GetState().Server.IconID == 0
	})
}
