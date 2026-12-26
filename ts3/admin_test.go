package ts3

import (
	"errors"
	"fmt"
	"hash/crc32"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeServer responde aos comandos de um cliente de teste com linhas
// gravadas de um servidor TS6 de verdade.
type fakeServer struct {
	c  *Client
	s  *session
	mu sync.Mutex
	// reply devolve as linhas de dados e a de erro ("" = deu certo).
	reply func(cmd string) (lines []string, err string)
	sent  []string
}

func newFakeServer(t *testing.T, reply func(cmd string) ([]string, string)) *fakeServer {
	c, s := fuzzSession(t)
	s.connected.Store(true)
	f := &fakeServer{c: c, s: s, reply: reply}
	c.Logf = func(format string, args ...any) {
		line := fmt.Sprintf(format, args...)
		cmd, ok := strings.CutPrefix(line, "-> ")
		if !ok {
			return
		}
		cmd, _, _ = strings.Cut(cmd, " return_code=")
		f.mu.Lock()
		f.sent = append(f.sent, cmd)
		f.mu.Unlock()
		go func() {
			lines, fail := f.reply(cmd)
			c.req.mu.Lock()
			code := ""
			if c.req.cur != nil {
				code = c.req.cur.code
			}
			c.req.mu.Unlock()
			for _, l := range lines {
				c.handleCommand(s, l)
			}
			if fail == "" {
				fail = `error id=0 msg=ok`
			}
			c.handleCommand(s, fail+" return_code="+code)
		}()
	}
	return f
}

func (f *fakeServer) commands() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := f.sent
	f.sent = nil
	return out
}

// Um catálogo curto, no formato do servidor: primeiro os fins de categoria,
// depois as permissões, cujo número é a posição.
const testCatalog = `notifypermissionlist group_id_end=0|group_id_end=3|permname=b_virtualserver_modify_name permdesc=Modify\sserver\sname|permname=b_virtualserver_servergroup_create permdesc=Create\sserver\sgroups|permname=b_coisa_nova permdesc=Something\snew`

func TestIconIDFormats(t *testing.T) {
	for in, want := range map[string]uint32{
		"2887783970":           2887783970, // servidor
		"-1407183326":          2887783970, // grupos
		"18446744072302368290": 2887783970, // canais e clientes no TS6
		"18446744071671917311": 2257332991,
		"300":                  300,
		"0":                    0,
		"":                     0,
		"-1":                   0,
		"4294967295":           0,
		"18446744073709551615": 0,
		"abc":                  0,
	} {
		if got := iconID(in); got != want {
			t.Errorf("iconID(%q) = %d, esperado %d", in, got, want)
		}
	}
}

// Um grupo apagado no servidor some da lista: ela vem sempre inteira.
func TestDeletedGroupsDisappear(t *testing.T) {
	c, s := fuzzSession(t)
	c.handleCommand(s, `notifyservergrouplist sgid=6 name=Admin type=1 iconid=300 sortid=0 namemode=1 n_modifyp=75 n_member_addp=75 n_member_removep=75|sgid=9 name=Novo type=1 iconid=-1407183326 n_modifyp=30`)
	g := c.Snapshot().ServerGroups
	if len(g) != 2 || g[9].Name != "Novo" || g[9].IconID != 2887783970 || g[9].NeededModify != 30 || g[8].Name != "" {
		t.Fatalf("grupos: %+v", g)
	}
	c.handleCommand(s, `notifyservergrouplist sgid=6 name=Admin type=1`)
	if g := c.Snapshot().ServerGroups; len(g) != 1 || g[6].Name != "Admin" {
		t.Errorf("o grupo apagado deveria ter sumido: %+v", g)
	}
	c.handleCommand(s, `notifychannelgrouplist cgid=5 name=Dono type=1`)
	if g := c.Snapshot().ChannelGroups; len(g) != 1 || g[5].Name != "Dono" {
		t.Errorf("grupos de canal: %+v", g)
	}
}

// Uma recusa diz qual permissão faltou, em português; o catálogo que traduz o
// número é pedido uma vez só.
func TestRefusalNamesThePermission(t *testing.T) {
	f := newFakeServer(t, func(cmd string) ([]string, string) {
		if cmd == "permissionlist" {
			return []string{testCatalog}, ""
		}
		id := "2"
		switch {
		case strings.Contains(cmd, "nova"):
			id = "3"
		case strings.Contains(cmd, "poder"):
			id = itoa(1 | grantBit)
		case strings.Contains(cmd, "alem"):
			id = "99"
		}
		return nil, `error id=2568 msg=insufficient\sclient\spermissions failed_permid=` + id
	})
	for name, want := range map[string]string{
		"x":     "permissão insuficiente: “Criar grupos do servidor” (b_virtualserver_servergroup_create)",
		"nova":  "permissão insuficiente: b_coisa_nova",
		"poder": "permissão insuficiente: i_needed_modify_power_virtualserver_modify_name",
		"alem":  "permissão insuficiente",
	} {
		_, err := f.c.CreateGroup(true, name, 0)
		if err == nil || err.Error() != want {
			t.Errorf("%s: %v\nesperado %s", name, err, want)
		}
	}
	lists := 0
	for _, cmd := range f.commands() {
		if cmd == "permissionlist" {
			lists++
		}
	}
	if lists != 1 {
		t.Errorf("o catálogo foi pedido %d vezes", lists)
	}

	// num comando sem pedido em andamento (entrar num canal), vai para o registro
	logs := make(chan string, 4)
	f.c.OnLog = func(level, text string) { logs <- level + ": " + text }
	f.c.handleCommand(f.s, `error id=2568 msg=insufficient\sclient\spermissions failed_permid=1`)
	select {
	case got := <-logs:
		if got != "error: Erro do servidor: permissão insuficiente: “Mudar o nome do servidor” (b_virtualserver_modify_name)" {
			t.Error(got)
		}
	case <-time.After(3 * time.Second):
		t.Error("a recusa não chegou ao registro")
	}
}

// O servidor manda as nossas permissões ao entrar e depois só as que mudaram.
func TestOwnPermissionsAreMerged(t *testing.T) {
	f := newFakeServer(t, func(string) ([]string, string) { return []string{testCatalog}, "" })
	f.c.handleCommand(f.s, `notifyclientneededpermissions permid=1 permvalue=1|permid=2 permvalue=1`)
	rev := f.c.Snapshot().PermsRev
	f.c.handleCommand(f.s, `notifyclientneededpermissions permid=2 permvalue=0|permid=0 permvalue=5|permid=77 permvalue=1`)
	if f.c.Snapshot().PermsRev == rev {
		t.Error("a mudança deveria ser percebida")
	}
	own, err := f.c.OwnPermissions()
	want := map[string]int{"b_virtualserver_modify_name": 1, "b_virtualserver_servergroup_create": 0}
	if err != nil || !reflect.DeepEqual(own, want) {
		t.Errorf("%v, %v", own, err)
	}
}

// Um servidor TS6 só cita as permissões que temos: as outras que ele costuma
// informar valem 0, e as que ele nunca informa continuam desconhecidas.
func TestOwnPermissionsMissing(t *testing.T) {
	for _, tt := range []struct {
		version, sent string
		want          map[string]int
	}{
		{"6.0.0-beta15.1 [Build: 1]", "", map[string]int{}}, // a lista ainda não chegou
		{"6.0.0-beta15.1 [Build: 1]", "permid=2 permvalue=1", map[string]int{"b_virtualserver_modify_name": 0, "b_virtualserver_servergroup_create": 1}},
		{"3.13.7 [Build: 1]", "permid=2 permvalue=1", map[string]int{"b_virtualserver_servergroup_create": 1}},
	} {
		f := newFakeServer(t, func(string) ([]string, string) { return []string{testCatalog}, "" })
		f.c.mu.Lock()
		f.c.server.Version = tt.version
		f.c.mu.Unlock()
		if tt.sent != "" {
			f.c.handleCommand(f.s, "notifyclientneededpermissions "+tt.sent)
		}
		if own, err := f.c.OwnPermissions(); err != nil || !reflect.DeepEqual(own, tt.want) {
			t.Errorf("%s, %q: %v, %v", tt.version, tt.sent, own, err)
		}
	}
	n := 0
	for _, p := range permTexts {
		if p.Reported {
			n++
		}
	}
	if n != 126 || permTexts["b_virtualserver_client_dbsearch"].Reported || !permTexts["b_virtualserver_client_dblist"].Reported {
		t.Errorf("%d permissões marcadas como informadas", n)
	}
}

func TestPermissionCommands(t *testing.T) {
	f := newFakeServer(t, func(cmd string) ([]string, string) {
		if strings.HasPrefix(cmd, "servergrouppermlist") {
			return []string{`notifyservergrouppermlist sgid=9 permsid=i_icon_id permvalue=-1407183326 permnegated=0 permskip=0|permsid=b_client_ban_create permvalue=1 permnegated=1 permskip=1|permsid=b\sx permvalue=1`}, ""
		}
		if strings.HasPrefix(cmd, "channelpermlist") {
			return nil, `error id=1281 msg=database\sempty\sresult\sset`
		}
		return nil, ""
	})
	got, err := f.c.Permissions(PermTarget{Kind: PermServerGroup, ID: 9})
	want := []Permission{{Name: "i_icon_id", Value: 2887783970}, {Name: "b_client_ban_create", Value: 1, Negated: true, Skip: true}}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("permissões: %+v, %v", got, err)
	}
	if got, err := f.c.Permissions(PermTarget{Kind: PermChannel, ID: 2}); err != nil || len(got) != 0 {
		t.Errorf("canal sem permissões: %+v, %v", got, err)
	}
	f.commands()

	set := []Permission{{Name: "i_client_talk_power", Value: 10, Negated: true, Skip: true}, {Name: "b_client_ban_create", Value: 1}}
	for _, tt := range []struct {
		target PermTarget
		set    string
		del    string
	}{
		{PermTarget{PermServerGroup, 9, 0},
			"servergroupaddperm sgid=9 permsid=i_client_talk_power permvalue=10 permnegated=1 permskip=1|permsid=b_client_ban_create permvalue=1 permnegated=0 permskip=0",
			"servergroupdelperm sgid=9 permsid=i_client_talk_power|permsid=b_client_ban_create"},
		{PermTarget{PermChannelGroup, 5, 0},
			"channelgroupaddperm cgid=5 permsid=i_client_talk_power permvalue=10|permsid=b_client_ban_create permvalue=1",
			"channelgroupdelperm cgid=5 permsid=i_client_talk_power|permsid=b_client_ban_create"},
		{PermTarget{PermChannel, 2, 0},
			"channeladdperm cid=2 permsid=i_client_talk_power permvalue=10|permsid=b_client_ban_create permvalue=1",
			"channeldelperm cid=2 permsid=i_client_talk_power|permsid=b_client_ban_create"},
		{PermTarget{PermClient, 4, 0},
			"clientaddperm cldbid=4 permsid=i_client_talk_power permvalue=10 permskip=1|permsid=b_client_ban_create permvalue=1 permskip=0",
			"clientdelperm cldbid=4 permsid=i_client_talk_power|permsid=b_client_ban_create"},
		{PermTarget{PermChannelClient, 2, 4},
			"channelclientaddperm cid=2 cldbid=4 permsid=i_client_talk_power permvalue=10|permsid=b_client_ban_create permvalue=1",
			"channelclientdelperm cid=2 cldbid=4 permsid=i_client_talk_power|permsid=b_client_ban_create"},
	} {
		if err := f.c.SetPermissions(tt.target, set); err != nil {
			t.Error(err)
		}
		if err := f.c.RemovePermissions(tt.target, []string{"i_client_talk_power", "b_client_ban_create"}); err != nil {
			t.Error(err)
		}
		if got := f.commands(); len(got) != 2 || got[0] != tt.set || got[1] != tt.del {
			t.Errorf("%s:\n got %q\nwant %q\n     %q", tt.target.Kind, got, tt.set, tt.del)
		}
	}

	// muitas de uma vez: em partes
	many := make([]string, maxPermsPerCommand+1)
	for i := range many {
		many[i] = "b_x" + itoa(i)
	}
	if err := f.c.RemovePermissions(PermTarget{Kind: PermServerGroup, ID: 9}, many); err != nil || len(f.commands()) != 2 {
		t.Errorf("em partes: %v", err)
	}

	// alvo ou nome que não existe não vira comando
	for _, bad := range []PermTarget{{"outro", 1, 0}, {PermServerGroup, 0, 0}, {PermChannelClient, 2, 0}} {
		if err := f.c.SetPermissions(bad, set); err == nil {
			t.Errorf("alvo %+v deveria ser recusado", bad)
		}
	}
	if err := f.c.SetPermissions(PermTarget{Kind: PermServerGroup, ID: 9}, []Permission{{Name: "b_x permvalue=1|x"}}); err == nil {
		t.Error("nome inválido deveria ser recusado")
	}
	if got := f.commands(); len(got) != 0 {
		t.Errorf("nada deveria ter sido enviado: %q", got)
	}
}

// Quando o servidor reclama do excesso de comandos, o pedido é refeito depois
// do tempo que ele pede.
func TestAskWaitsOutTheFloodProtection(t *testing.T) {
	refusals := 2
	f := newFakeServer(t, func(cmd string) ([]string, string) {
		if refusals > 0 {
			refusals--
			return nil, `error id=524 msg=client\sis\sflooding extra_msg=retry\sin\s20ms`
		}
		return []string{`notifybanlist banid=1 ip=172.17.0.1 name= uid= mytsid= lastnickname=Beto created=1798278659 duration=5 invokername=Ana invokercldbid=3 reason=teste enforcements=1|banid=2 ip= name=Fulano.* uid= mytsid= lastnickname= created=1798278659 duration=0 invokername=Ana reason= enforcements=0`}, ""
	})
	begin := time.Now()
	bans, err := f.c.Bans()
	if err != nil || len(bans) != 2 || len(f.commands()) != 3 {
		t.Fatalf("%+v, %v", bans, err)
	}
	if e := time.Since(begin); e < 200*time.Millisecond || e > 2*time.Second {
		t.Errorf("espera de %v", e)
	}
	if b := bans[0]; b.IP != "172.17.0.1" || b.LastNickname != "Beto" || b.Duration != 5*time.Second || b.Created.Unix() != 1798278659 || b.Enforcements != 1 || b.Invoker != "Ana" {
		t.Errorf("banimento: %+v", b)
	}
	if b := bans[1]; b.Name != "Fulano.*" || b.Duration != 0 || b.LastNickname != "" {
		t.Errorf("banimento permanente: %+v", b)
	}
}

func TestCreateGroupFindsItsNumber(t *testing.T) {
	f := newFakeServer(t, func(cmd string) ([]string, string) {
		return []string{`notifyservergrouplist sgid=6 name=Admin type=1|sgid=8 name=Guest type=1|sgid=11 name=Mod type=1`}, ""
	})
	if id, err := f.c.CreateGroup(true, "Mod", 0); err != nil || id != 11 {
		t.Errorf("grupo criado: %d, %v", id, err)
	}
	f.c.CreateGroup(true, "Mod", 6)
	f.c.DeleteGroup(true, 11, true)
	f.c.RenameGroup(false, 5, "Dono do canal")
	want := []string{
		"servergroupadd name=Mod type=1",
		"servergroupcopy ssgid=6 tsgid=0 name=Mod type=1",
		"servergroupdel sgid=11 force=1",
		`channelgrouprename cgid=5 name=Dono\sdo\scanal`,
	}
	if got := f.commands(); !reflect.DeepEqual(got, want) {
		t.Errorf("comandos:\n got %q\nwant %q", got, want)
	}
}

// Formatos das demais listas, gravados de um servidor TS6 6.0.0-beta15.1.
func TestAdminLists(t *testing.T) {
	f := newFakeServer(t, func(cmd string) ([]string, string) {
		switch name, _, _ := strings.Cut(cmd, " "); name {
		case "clientdblist":
			return []string{`notifyclientdblist count=3 cldbid=2 client_unique_identifier=ServerQuery client_nickname=ServerQuery\sGuest client_created=1798278643 client_lastconnected=1798278643 client_totalconnections=0 client_description= client_lastip=|cldbid=3 client_unique_identifier=uidAna client_nickname=Ana client_created=1798278649 client_lastconnected=1798278650 client_totalconnections=7 client_description=dona client_lastip=172.17.0.1`}, ""
		case "clientdbinfo":
			return []string{`client_unique_identifier=rUug7rqKZTPhXTDchroe0\/SahmKouy7vwsnfEprzHcA= client_nickname=Beto client_database_id=4 client_created=1798278650 client_lastconnected=1798278650 client_totalconnections=1 client_flag_avatar= client_description=anotado client_lastip=172.17.0.1`}, ""
		case "clientdbfind":
			return []string{`notifyclientdbfind cldbid=4|cldbid=9`}, ""
		case "servergroupclientlist":
			return []string{`notifyservergroupclientlist sgid=9 cldbid=4 client_nickname=Beto client_unique_identifier=uidBeto`}, ""
		case "servergroupsbyclientid":
			return []string{`notifyservergroupsbyclientid name=Mod sgid=9 cldbid=4|name=Outro sgid=11`}, ""
		case "tokenadd":
			return []string{`notifytokenadd token=abc+\/=`}, ""
		case "tokenlist":
			return []string{`notifytokenlist token=k1 token_type=0 token_id1=9 token_id2=0 token_created=1798278658 token_description=convite token_customset=|token=k2 token_type=1 token_id1=5 token_id2=2 token_created=1798278658 token_description= token_customset=`}, ""
		case "servertemppasswordlist":
			return []string{`notifyservertemppasswordlist nickname=Ana uid=uidAna desc=x pw_clear=abc start=1798278657 end=1798279257 tcid=0 tcpw=`}, ""
		case "complainlist":
			return []string{`notifycomplainlist tcldbid=4 tname=Beto fcldbid=3 fname=Ana message=reclama timestamp=1798278658`}, ""
		case "logview":
			return []string{`notifyserverlog last_pos=40193 file_size=40713 l=2026-12-26\s09:50:57.164855\pINFO\s\s\s\s\pVirtualServer\s\p1\s\s\ppermission\s'x'\p'y'\swas\sadded|l=linha\sfora\sdo\sformato`}, ""
		case "ftgetfilelist":
			return []string{`notifyfilelist cid=0 path=\/icons name=icon_12345 size=91 datetime=1798278209076 type=1|name=icon_2887783970 size=300 datetime=1798278209076 type=1|name=icon_99999999999 size=1 datetime=1 type=1|name=outro size=1 datetime=1 type=1`, `notifyfilelistfinished cid=0 path=\/icons`}, ""
		}
		return nil, `error id=1 msg=inesperado`
	})
	c := f.c

	people, total, err := c.DBClients(0, 25)
	if err != nil || total != 3 || len(people) != 2 || people[1].Nickname != "Ana" || people[1].Connections != 7 || people[1].LastIP != "172.17.0.1" || people[1].LastConnected.Unix() != 1798278650 {
		t.Errorf("pessoas: %+v, %d, %v", people, total, err)
	}
	if p, err := c.DBClient(4); err != nil || p.Nickname != "Beto" || p.Description != "anotado" || p.UID != "rUug7rqKZTPhXTDchroe0/SahmKouy7vwsnfEprzHcA=" {
		t.Errorf("pessoa: %+v, %v", p, err)
	}
	if _, err := c.DBClient(5); err == nil {
		t.Error("a resposta sobre outra pessoa não serve")
	}
	if ids, err := c.FindDBClients("be", false); err != nil || !reflect.DeepEqual(ids, []int{4, 9}) {
		t.Errorf("busca: %v, %v", ids, err)
	}
	if m, err := c.GroupMembers(true, 9); err != nil || len(m) != 1 || m[0] != (GroupMember{DatabaseID: 4, Nickname: "Beto", UID: "uidBeto"}) {
		t.Errorf("membros: %+v, %v", m, err)
	}
	if ids, err := c.ServerGroupsOf(4); err != nil || !reflect.DeepEqual(ids, []int{9, 11}) {
		t.Errorf("grupos da pessoa: %v, %v", ids, err)
	}
	if k, err := c.AddPrivilegeKey(PrivilegeKey{Server: true, GroupID: 9, ChannelID: 3}); err != nil || k != "abc+/=" {
		t.Errorf("chave: %q, %v", k, err)
	}
	keys, err := c.PrivilegeKeys()
	if err != nil || len(keys) != 2 || !keys[0].Server || keys[0].GroupID != 9 || keys[0].Description != "convite" || keys[1].Server || keys[1].ChannelID != 2 {
		t.Errorf("chaves: %+v, %v", keys, err)
	}
	pws, err := c.TempPasswords()
	if err != nil || len(pws) != 1 || pws[0].Password != "abc" || pws[0].Creator != "Ana" || pws[0].End.Sub(pws[0].Start) != 10*time.Minute {
		t.Errorf("senhas temporárias: %+v, %v", pws, err)
	}
	if l, err := c.Complaints(); err != nil || len(l) != 1 || l[0].TargetName != "Beto" || l[0].FromID != 3 || l[0].Message != "reclama" {
		t.Errorf("reclamações: %+v, %v", l, err)
	}
	lines, next, err := c.ServerLog(0)
	if err != nil || next != 40193 || len(lines) != 2 || lines[0].Level != "INFO" || lines[0].Area != "VirtualServer" || lines[0].Text != "permission 'x'|'y' was added" || lines[0].Time.Hour() != 9 || lines[1].Text != "linha fora do formato" {
		t.Errorf("registro: %+v, %d, %v", lines, next, err)
	}
	if _, next, _ := c.ServerLog(40193); next != 0 {
		t.Error("sem avançar, o registro acabou")
	}
	icons, err := c.ListIcons()
	if err != nil || len(icons) != 2 || icons[0].ID != 12345 || icons[0].Size != 91 || icons[1].ID != 2887783970 {
		t.Errorf("ícones: %+v, %v", icons, err)
	}
	for _, cmd := range f.commands() {
		if strings.HasPrefix(cmd, "tokenadd") && cmd != "tokenadd tokentype=0 tokenid1=9 tokenid2=0 tokendescription=" {
			t.Errorf("chave de grupo do servidor não leva canal: %s", cmd)
		}
	}
	if _, err := c.UploadIcon(make([]byte, MaxIconSize+1)); err == nil {
		t.Error("ícone grande demais deveria ser recusado antes do envio")
	}
	if crc32.ChecksumIEEE([]byte("123456789")) != 0xCBF43926 {
		t.Error("CRC32 diferente do que os outros clientes usam")
	}
}

// As configurações vêm em três partes: ao conectar, a pedido e a cada edição.
func TestServerSettingsAreMerged(t *testing.T) {
	f := newFakeServer(t, func(cmd string) ([]string, string) {
		if cmd == "servergetvariables" {
			return []string{`notifyserverupdated virtualserver_maxclients=32 virtualserver_reserved_slots=1 virtualserver_flag_password=1 virtualserver_hostmessage=oi virtualserver_hostmessage_mode=2`}, ""
		}
		return nil, ""
	})
	f.s.connected.Store(false)
	f.c.handleCommand(f.s, `initserver virtualserver_name=Casa virtualserver_icon_id=2887783970 virtualserver_default_server_group=8 virtualserver_hostbutton_url=https:\/\/exemplo.com virtualserver_hostbutton_tooltip=Site aclid=1 acn=Eu client_talk_power=0`)
	f.c.handleCommand(f.s, `notifyserveredited reasonid=10 invokerid=1 virtualserver_name=Casa\sNova`)
	vars, err := f.c.ServerVars()
	if err != nil || vars["virtualserver_name"] != "Casa Nova" || vars["virtualserver_reserved_slots"] != "1" || vars["virtualserver_flag_password"] != "1" || vars["client_talk_power"] != "" || vars["acn"] != "" {
		t.Errorf("configurações: %v, %v", vars, err)
	}
	srv := f.c.Snapshot().Server
	if srv.Name != "Casa Nova" || srv.IconID != 2887783970 || srv.DefaultServerGroup != 8 || srv.ButtonLink != "https://exemplo.com" || srv.HostMessage != "oi" || srv.HostMessageMode != HostMessageModal {
		t.Errorf("servidor: %+v", srv)
	}
	f.commands()
	if err := f.c.EditServer([]Param{{"virtualserver_name", "A B"}, {"virtualserver_maxclients", "10"}}); err != nil {
		t.Error(err)
	}
	if err := f.c.EditServer(nil); err != nil {
		t.Error(err)
	}
	if err := f.c.EditServer([]Param{{"client_nickname", "x"}}); err == nil {
		t.Error("só configurações do servidor")
	}
	if got := f.commands(); !reflect.DeepEqual(got, []string{`serveredit virtualserver_name=A\sB virtualserver_maxclients=10`}) {
		t.Errorf("comandos: %q", got)
	}
}

// As combinações foram medidas num servidor TS6 com o poder de fala, que ele
// informa de volta no apelido de cada um.
func TestEffectivePermission(t *testing.T) {
	g := func(v int, flags string) PermAssignment {
		return PermAssignment{Kind: PermServerGroup, Value: v, Negated: strings.Contains(flags, "n"), Skip: strings.Contains(flags, "p")}
	}
	of := func(kind string, v int, skip bool) PermAssignment {
		return PermAssignment{Kind: kind, Value: v, Skip: skip}
	}
	cg, ch := of(PermChannelGroup, 5, false), of(PermChannel, 7, false)
	for _, tt := range []struct {
		name string
		list []PermAssignment
		want int
		win  int
	}{
		{"nada", nil, 0, -1},
		{"um grupo", []PermAssignment{g(10, "")}, 10, 0},
		{"o maior", []PermAssignment{g(10, ""), g(30, "")}, 30, 1},
		{"negado vence, menor", []PermAssignment{g(10, "n"), g(30, "")}, 10, 0},
		{"negado vence, maior", []PermAssignment{g(10, ""), g(30, "n")}, 30, 1},
		{"dois negados: o menor", []PermAssignment{g(30, "n"), g(10, "n"), g(5, "")}, 10, 1},
		{"grupo de canal vence", []PermAssignment{g(10, ""), g(30, ""), cg}, 5, 2},
		{"pular no que vence", []PermAssignment{g(10, ""), g(30, "p"), cg}, 30, 1},
		{"pular no que não vence", []PermAssignment{g(10, "p"), g(30, ""), cg}, 5, 2},
		{"o canal não dá nada a ninguém", []PermAssignment{g(10, ""), g(30, ""), cg, ch}, 5, 2},
		{"pessoa sem pular", []PermAssignment{g(30, ""), of(PermClient, 20, false), ch, cg}, 5, 3},
		{"pessoa no canal vence tudo", []PermAssignment{g(30, ""), of(PermClient, 20, true), ch, cg, of(PermChannelClient, 3, false)}, 3, 4},
	} {
		if v, w := Effective(tt.list); v != tt.want || w != tt.win {
			t.Errorf("%s: %d (posição %d), esperado %d (%d)", tt.name, v, w, tt.want, tt.win)
		}
	}
}

// Senhas e chaves não aparecem no registro de depuração, nem as que mandamos
// nem as que o servidor manda.
func TestDebugLogHidesSecrets(t *testing.T) {
	c, s := fuzzSession(t)
	var log strings.Builder
	c.Logf = func(format string, args ...any) { fmt.Fprintf(&log, format+"\n", args...) }
	c.debugOut(`servertemppasswordadd pw=segredo desc=x tcpw=segredo`)
	c.debugOut(`tokendelete token=segredo`)
	c.debugOut(`serveredit virtualserver_password=segredo virtualserver_name=visivel`)
	c.debugOut(`channeledit cid=1 channel_password=segredo`)
	c.handleCommand(s, `notifytokenlist token=segredo token_type=0|token=segredo token_type=1`)
	c.handleCommand(s, `notifyservertemppasswordlist desc=x pw_clear=segredo|pw_clear=segredo`)
	if got := log.String(); strings.Contains(got, "segredo") || !strings.Contains(got, "visivel") || strings.Count(got, "<oculto>") != 9 {
		t.Errorf("registro:\n%s", got)
	}
}

// O limite de pessoas somando os subcanais e o banner só são enviados por quem
// os conhece e quando mudam.
func TestChannelExtras(t *testing.T) {
	ch := &Channel{MaxClients: -1, MaxFamilyClients: FamilyUnlimited}
	steps := []struct {
		line   string
		family int
	}{
		{`x channel_maxfamilyclients=5 channel_flag_maxfamilyclients_unlimited=0`, 5},
		{`x channel_flag_maxfamilyclients_inherited=1`, FamilyInherited},
		{`x channel_flag_maxfamilyclients_inherited=0`, 5},
		{`x channel_flag_maxfamilyclients_unlimited=1`, FamilyUnlimited},
		{`x channel_flag_maxfamilyclients_unlimited=0`, 5},
		{`x channel_name=y`, 5},
	}
	for _, st := range steps {
		_, items := ParseCommand(st.line)
		applyChannelFields(ch, items[0])
		if ch.MaxFamilyClients != st.family {
			t.Errorf("%s: %d, esperado %d", st.line, ch.MaxFamilyClients, st.family)
		}
	}

	cur := Channel{Name: "Sala", MaxClients: -1, MaxFamilyClients: 5, BannerURL: "https://a/b.png"}
	spec := ChannelSpec{Name: "Sala", MaxClients: -1}
	if p := spec.changes(cur); len(p) != 0 {
		t.Errorf("quem não conhece o banner nem o limite não mexe neles: %v", p)
	}
	url, mode, family := "", 2, FamilyInherited
	spec.BannerURL, spec.BannerMode, spec.MaxFamilyClients = &url, &mode, &family
	want := []Param{{"channel_banner_gfx_url", ""}, {"channel_banner_mode", "2"},
		{"channel_flag_maxfamilyclients_unlimited", "0"}, {"channel_flag_maxfamilyclients_inherited", "1"}}
	if p := spec.changes(cur); !reflect.DeepEqual(p, want) {
		t.Errorf("mudanças: %v", p)
	}
	mode, family = 0, FamilyUnlimited
	for _, p := range spec.params() {
		if strings.Contains(p.Key, "banner") || strings.Contains(p.Key, "family") {
			t.Errorf("na criação, o que está no padrão não vai: %v", p)
		}
	}
}

// O servidor só avisa sobre o canal que mudou de lugar; os vizinhos são
// religados aqui. As linhas foram gravadas de um servidor TS6, e a última
// ordem é a que ele informou a quem entrou depois.
func TestChannelMovesKeepTheOrder(t *testing.T) {
	c, s := fuzzSession(t)
	tree := func() string {
		out := ""
		for _, oc := range c.Snapshot().Channels {
			out += strings.Repeat(">", oc.Depth) + oc.Channel.Name + " "
		}
		return strings.TrimSpace(out)
	}
	c.channels = map[int]*Channel{}
	for _, st := range []struct{ line, want string }{
		{`channellist cid=1 cpid=0 channel_name=L channel_order=0`, "L"},
		{`notifychannelcreated cid=2 cpid=0 channel_name=A channel_order=1`, "L A"},
		{`notifychannelcreated cid=3 cpid=0 channel_name=B channel_order=2`, "L A B"},
		{`notifychannelcreated cid=4 cpid=0 channel_name=C channel_order=3`, "L A B C"},
		{`notifychannelcreated cid=5 cpid=0 channel_name=D channel_order=4`, "L A B C D"},
		{`notifychanneledited cid=4 reasonid=10 channel_order=2`, "L A C B D"},
		{`notifychanneledited cid=5 reasonid=10 channel_order=0`, "D L A C B"},
		{`notifychanneledited cid=2 reasonid=10 channel_order=3`, "D L C B A"},
		{`notifychannelmoved cid=3 cpid=2 order=0 reasonid=1`, "D L C A >B"},
		{`notifychannelmoved cid=4 cpid=2 order=3 reasonid=1`, "D L A >B >C"},
		{`notifychanneledited cid=4 reasonid=10 channel_order=0`, "D L A >C >B"},
		{`notifychannelmoved cid=5 cpid=2 order=4 reasonid=1`, "L A >C >D >B"},
		{`notifychannelmoved cid=5 cpid=0 order=1 reasonid=1`, "L D A >C >B"},
		{`notifychanneledited cid=5 channel_name=D channel_order=1`, "L D A >C >B"}, // repetido
		{`notifychannelcreated cid=6 cpid=2 channel_name=E channel_order=4`, "L D A >C >E >B"},
		{`notifychanneldeleted cid=4`, "L D A >E >B"},
		{`notifychanneldeleted cid=1|cid=5`, "A >E >B"},
	} {
		c.handleCommand(s, st.line)
		if got := tree(); got != st.want {
			t.Fatalf("%s\n got %s\nwant %s", st.line, got, st.want)
		}
	}
	if ch := c.channels[2]; ch.Order != 0 {
		t.Errorf("A ficou sem ninguém antes: %+v", ch)
	}
}

// Dentro do mesmo canal pai a ordem é uma edição; o servidor recusa o
// channelmove.
func TestMoveChannelCommand(t *testing.T) {
	f := newFakeServer(t, func(string) ([]string, string) { return nil, "" })
	f.c.handleCommand(f.s, `channellist cid=1 cpid=0 channel_name=A channel_order=0|cid=2 cpid=0 channel_name=B channel_order=1|cid=3 cpid=2 channel_name=C channel_order=0`)
	f.commands()
	for _, m := range [][3]int{{2, 0, 0}, {3, 0, 1}, {2, 0, 1}} {
		if err := f.c.MoveChannel(m[0], m[1], m[2]); err != nil {
			t.Error(err)
		}
	}
	if err := f.c.MoveChannel(99, 0, 0); err == nil {
		t.Error("canal inexistente")
	}
	want := []string{"channeledit cid=2 channel_order=0", "channelmove cid=3 cpid=0 order=1"} // o terceiro já estava no lugar
	if got := f.commands(); !reflect.DeepEqual(got, want) {
		t.Errorf("comandos: %q", got)
	}
}

// Toda permissão tem texto e categoria próprios, e nenhum texto se repete: a
// pessoa escolhe por ele.
func TestPermissionTable(t *testing.T) {
	seen := map[string]string{}
	for _, name := range permOrder {
		p := permTexts[name]
		if !permName.MatchString(name) || p.Text == "" || p.Category == "" || p.Category == PermOther {
			t.Errorf("entrada incompleta: %q %+v", name, p)
		}
		if other := seen[p.Text]; other != "" {
			t.Errorf("%q e %q têm o mesmo texto", other, name)
		}
		seen[p.Text] = name
	}
	if len(permOrder) != 255 || len(permTexts) != 255 {
		t.Errorf("%d permissões na tabela", len(permOrder))
	}
}

func TestServerErrorKeepsItsCode(t *testing.T) {
	f := newFakeServer(t, func(string) ([]string, string) { return nil, `error id=2567 msg=group\sis\snot\sempty` })
	err := f.c.DeleteGroup(true, 6, false)
	var se *ServerError
	if !errors.As(err, &se) || se.ID != ErrGroupInUse {
		t.Errorf("%v", err)
	}
}
