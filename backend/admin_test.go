package backend

import (
	"bytes"
	"encoding/json"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"image/png"
	"math/rand"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"furito-ts/ts3"
)

// Reordenar grupos muda o mínimo de números, e o resultado é sempre crescente.
func TestNewSortIDs(t *testing.T) {
	changes := func(before, after []int) int {
		n := 0
		for i := range before {
			if before[i] != after[i] {
				n++
			}
		}
		return n
	}
	for _, tt := range []struct {
		in      []int
		changed int
	}{
		{nil, 0},
		{[]int{0}, 1},
		{[]int{0, 0, 0}, 3},            // servidor que nunca ordenou
		{[]int{10, 20, 30, 40}, 0},     // já em ordem
		{[]int{40, 10, 20, 30}, 1},     // o último virou o primeiro
		{[]int{20, 30, 40, 10}, 1},     // o primeiro virou o último
		{[]int{10, 30, 20, 40}, 1},     // dois trocados
		{[]int{5, 7, 6}, 1},            // sem lugar entre 5 e 7, mas depois há
		{[]int{1, 2, 9, 3, 4}, 2},      // 9 entre 2 e 3 não cabe: os seguintes andam
		{[]int{100, 100, 100}, 2},      // empatados
		{[]int{-5, 0, 10}, 2},          // negativos não servem
		{[]int{1000, 1001, 1002}, 0},   // apertados, mas em ordem
		{[]int{300, 100, 200, 400}, 1}, // para antes de todos
	} {
		got := newSortIDs(tt.in)
		if n := changes(tt.in, got); n != tt.changed {
			t.Errorf("%v → %v: %d mudanças, esperado %d", tt.in, got, n, tt.changed)
		}
	}
	rng := rand.New(rand.NewSource(1))
	for i := 0; i < 5000; i++ {
		in := make([]int, rng.Intn(12))
		for k := range in {
			in[k] = rng.Intn(25) - 3
		}
		got := newSortIDs(in)
		for k := range got {
			if got[k] < 1 || k > 0 && got[k] <= got[k-1] {
				t.Fatalf("%v → %v não é crescente", in, got)
			}
		}
	}
}

func encodePNG(t *testing.T, img image.Image) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func TestMakeIcon(t *testing.T) {
	red := color.NRGBA{R: 200, A: 255}
	fill := func(w, h int, c color.Color) *image.NRGBA {
		img := image.NewNRGBA(image.Rect(0, 0, w, h))
		for y := 0; y < h; y++ {
			for x := 0; x < w; x++ {
				img.Set(x, y, c)
			}
		}
		return img
	}
	decode := func(data []byte) *image.NRGBA {
		t.Helper()
		img, err := png.Decode(bytes.NewReader(data))
		if err != nil {
			t.Fatal(err)
		}
		if n, ok := img.(*image.NRGBA); ok {
			return n
		}
		n := image.NewNRGBA(img.Bounds())
		for y := 0; y < n.Rect.Dy(); y++ {
			for x := 0; x < n.Rect.Dx(); x++ {
				n.Set(x, y, img.At(x, y))
			}
		}
		return n
	}

	// a que já serve vai como está, byte a byte
	small := encodePNG(t, fill(16, 16, red))
	if got, err := makeIcon(small); err != nil || !bytes.Equal(got, small) {
		t.Errorf("ícone pronto deveria ir como está: %v", err)
	}
	var anim bytes.Buffer
	frame := image.NewPaletted(image.Rect(0, 0, 16, 16), color.Palette{color.Black, color.White})
	if err := gif.EncodeAll(&anim, &gif.GIF{Image: []*image.Paletted{frame, frame}, Delay: []int{5, 5}}); err != nil {
		t.Fatal(err)
	}
	if got, err := makeIcon(anim.Bytes()); err != nil || !bytes.Equal(got, anim.Bytes()) {
		t.Errorf("GIF animado pequeno deveria ir como está: %v", err)
	}

	// grande: vira 16×16, sem distorcer, com o resto transparente
	icon := decode(must2(t)(makeIcon(encodePNG(t, fill(400, 200, red)))))
	if icon.Rect.Dx() != 16 || icon.Rect.Dy() != 16 {
		t.Fatalf("tamanho %v", icon.Rect)
	}
	if icon.NRGBAAt(8, 8) != red || icon.NRGBAAt(0, 4) != red || icon.NRGBAAt(15, 11) != red {
		t.Errorf("meio do ícone: %v %v %v", icon.NRGBAAt(8, 8), icon.NRGBAAt(0, 4), icon.NRGBAAt(15, 11))
	}
	if icon.NRGBAAt(8, 3).A != 0 || icon.NRGBAAt(8, 12).A != 0 {
		t.Error("as faixas de cima e de baixo deveriam ser transparentes")
	}

	// a transparência pesa na média: a borda não escurece
	half := fill(32, 32, color.NRGBA{})
	for y := 0; y < 32; y++ {
		for x := 0; x < 17; x++ {
			half.Set(x, y, red)
		}
	}
	icon = decode(must2(t)(makeIcon(encodePNG(t, half))))
	if c := icon.NRGBAAt(8, 8); c.R < 198 || c.G != 0 || c.A < 120 || c.A > 135 {
		t.Errorf("borda meio transparente: %v", c)
	}

	// JPEG; pequena demais no lado menor; ícone pesado
	var jpg bytes.Buffer
	if err := jpeg.Encode(&jpg, fill(640, 480, color.White), nil); err != nil {
		t.Fatal(err)
	}
	if c := decode(must2(t)(makeIcon(jpg.Bytes()))).NRGBAAt(8, 8); c.R < 250 || c.A != 255 {
		t.Errorf("JPEG: %v", c)
	}
	if c := decode(must2(t)(makeIcon(encodePNG(t, fill(1000, 1, red))))).NRGBAAt(3, 7); c != red {
		t.Errorf("faixa de um ponto: %v", c)
	}
	noise := image.NewNRGBA(image.Rect(0, 0, 300, 300))
	rand.New(rand.NewSource(1)).Read(noise.Pix)
	if got := must2(t)(makeIcon(encodePNG(t, noise))); len(got) > ts3.MaxIconSize {
		t.Errorf("ícone de %d bytes", len(got))
	}

	for name, data := range map[string][]byte{
		"texto":      []byte("não sou uma imagem"),
		"vazio":      nil,
		"svg":        []byte("<svg xmlns='http://www.w3.org/2000/svg'/>"),
		"cortada":    small[:len(small)/2],
		"gigantesca": hugePNG(),
	} {
		if _, err := makeIcon(data); err == nil {
			t.Errorf("%s: deveria ser recusado", name)
		}
	}
}

func must2(t *testing.T) func([]byte, error) []byte {
	return func(data []byte, err error) []byte {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return data
	}
}

// hugePNG declara 60000×60000 pontos em poucos bytes.
func hugePNG() []byte {
	data := []byte("\x89PNG\r\n\x1a\n\x00\x00\x00\x0dIHDR\x00\x00\xea\x60\x00\x00\xea\x60\x08\x06\x00\x00\x00")
	return append(data, 0x5c, 0x72, 0xa8, 0x66)
}

// Enviar ícones: cada arquivo que não serve diz por quê, sem parar os demais
// (desconectado, nenhum chega ao servidor).
func TestUploadIconsReportsEachFile(t *testing.T) {
	app, _ := newTestApp(t)
	dir := t.TempDir()
	good, bad := filepath.Join(dir, "bom.png"), filepath.Join(dir, "ruim.txt")
	os.WriteFile(good, encodePNG(t, image.NewNRGBA(image.Rect(0, 0, 16, 16))), 0o600)
	os.WriteFile(bad, []byte("texto"), 0o600)
	app.SetOpenPicker(func(string, bool) ([]string, error) { return []string{bad, good, filepath.Join(dir, "sumiu.png")}, nil })
	res, err := app.API().UploadIcons()
	if err != nil || len(res.IDs) != 0 || len(res.Errors) != 3 {
		t.Fatalf("%+v, %v", res, err)
	}
	for i, want := range []string{"ruim.txt: use uma imagem PNG", "bom.png: não conectado", "sumiu.png: não foi possível abrir"} {
		if !strings.HasPrefix(res.Errors[i], want) {
			t.Errorf("%q, esperado %q", res.Errors[i], want)
		}
	}
	app.SetOpenPicker(func(string, bool) ([]string, error) { return nil, nil }) // a pessoa cancelou
	if res, err := app.API().UploadIcons(); err != nil || len(res.IDs)+len(res.Errors) != 0 {
		t.Errorf("cancelar não é erro: %+v, %v", res, err)
	}
}

func TestEncodeSettings(t *testing.T) {
	params, err := encodeSettings(map[string]string{
		"upload_quota": "", "download_quota": " 500 ", "max_upload_total_bandwidth": "", "name": "Casa | Nova", "password": "abc",
		"maxclients": "32", "log_client": "1", "priority_speaker_dimm_modificator": "-18,5",
	})
	want := []ts3.Param{
		{Key: "virtualserver_name", Value: "Casa | Nova"},
		{Key: "virtualserver_password", Value: ts3.HashPassword("abc")},
		{Key: "virtualserver_maxclients", Value: "32"},
		{Key: "virtualserver_priority_speaker_dimm_modificator", Value: "-18.5"},
		{Key: "virtualserver_download_quota", Value: "500"},
		{Key: "virtualserver_upload_quota", Value: "4294967295"},
		{Key: "virtualserver_max_upload_total_bandwidth", Value: "18446744073709551615"},
		{Key: "virtualserver_log_client", Value: "1"},
	}
	if err != nil || !reflect.DeepEqual(params, want) {
		t.Errorf("%v, %v", params, err)
	}
	if p, err := encodeSettings(map[string]string{"password": ""}); err != nil || p[0].Value != "" {
		t.Errorf("senha vazia tira a senha: %v, %v", p, err)
	}
	for key, value := range map[string]string{
		"maxclients": "0", "hostmessage_mode": "4", "log_client": "sim", "upload_quota": "-1", "reserved_slots": "",
		"priority_speaker_dimm_modificator": "NaN", "icon_id": "1", "machine_id": "x", "download_quota": "4294967296", "needed_identity_security_level": "1e3",
	} {
		if p, err := encodeSettings(map[string]string{key: value}); err == nil {
			t.Errorf("%s=%q deveria ser recusado: %v", key, value, p)
		}
	}
}

func TestReadSettings(t *testing.T) {
	vars := map[string]string{
		"virtualserver_flag_password": "1", "virtualserver_upload_quota": "4294967295", "virtualserver_download_quota": "500",
		"virtualserver_max_upload_total_bandwidth": "18446744073709551615", "virtualserver_priority_speaker_dimm_modificator": "-18.0000",
		"virtualserver_name": "Casa",
	}
	want := map[string]string{"password": "1", "upload_quota": "", "download_quota": "500", "max_upload_total_bandwidth": "",
		"priority_speaker_dimm_modificator": "-18", "name": "Casa"}
	seen := map[string]bool{}
	for _, s := range serverSettings {
		if seen[s.key] {
			t.Errorf("%s repetida", s.key)
		}
		seen[s.key] = true
		if _, ok := ts3.DescribePermission(s.perm); !ok {
			t.Errorf("%s: permissão %q não existe", s.key, s.perm)
		}
		dto := s.dto(vars)
		value, known := want[s.key]
		if dto.Known != known || dto.Value != value {
			t.Errorf("%s: %+v", s.key, dto)
		}
	}
}

func TestIconUses(t *testing.T) {
	uses := iconUses(ts3.Snapshot{
		Server:        ts3.ServerInfo{IconID: 7},
		ServerGroups:  map[int]ts3.GroupInfo{9: {Name: "Mod", IconID: 7, Type: 1}, 2: {Name: "Modelo", IconID: 7, Type: 0}, 6: {Name: "Dono", IconID: 300, Type: 1}},
		ChannelGroups: map[int]ts3.GroupInfo{5: {Name: "Operador", IconID: 8, Type: 1}},
		Channels:      []ts3.OrderedChannel{{Channel: ts3.Channel{Name: "Sala", IconID: 7}}, {Channel: ts3.Channel{Name: "Sem"}}},
		Clients:       []ts3.ClientInfo{{Nickname: "Ana", IconID: 8}},
	})
	want := map[uint32][]string{7: {"servidor", "grupo Mod", "canal Sala"}, 300: {"grupo Dono"}, 8: {"grupo de canal Operador", "pessoa Ana"}}
	if !reflect.DeepEqual(uses, want) {
		t.Errorf("%v", uses)
	}
}

func TestGroupEntriesFollowTheServerOrder(t *testing.T) {
	list := groupEntries(map[int]ts3.GroupInfo{9: {Name: "c", SortID: 20}, 6: {Name: "b", SortID: 10}, 8: {Name: "a", SortID: 10}, 1: {Name: "d", SortID: 30, NeededModify: 75, NameMode: 2}})
	order := ""
	for _, g := range list {
		order += g.Name
	}
	if order != "bacd" || list[3].NeededModify != 75 || list[3].NameMode != 2 {
		t.Errorf("%s %+v", order, list)
	}
}

// Pedidos que não fazem sentido são recusados aqui, com um motivo que se
// entende, sem ir ao servidor.
func TestAdminRefusesNonsense(t *testing.T) {
	app, _ := newTestApp(t)
	api := app.API()
	uid := strings.Repeat("A", 27) + "="
	for name, err := range map[string]error{
		"IP":                api.AddBan(BanDTO{IP: "300.1.2.3"}),
		"identidade":        api.AddBan(BanDTO{UID: "curta="}),
		"nada":              api.AddBan(BanDTO{Reason: "x"}),
		"grupo sem nome":    second(api.CreateGroup("servergroup", "  ", 0)),
		"tipo de grupo":     second(api.CreateGroup("outro", "x", 0)),
		"canal que sumiu":   api.MoveChannel(1, 0, 0),
		"chave sem canal":   second(api.AddPrivilegeKey("channelgroup", 5, 0, "")),
		"senha vazia":       api.AddTempPassword("", "", 60, 0, ""),
		"senha sem prazo":   api.AddTempPassword("x", "", 0, 0, ""),
		"reclamação vazia":  api.AddComplaint(4, " "),
		"membro sem canal":  api.AddGroupMember("channelgroup", 5, 4, 0),
		"alvo de permissão": api.SetPermissions("channelclient", 1, 0, []PermDTO{{Name: "b_x", Value: 1}}),
	} {
		if err == nil || strings.Contains(err.Error(), "não conectado") {
			t.Errorf("%s: %v", name, err)
		}
	}
	if err := api.AddBan(BanDTO{UID: uid, IP: " 2001:db8::1 "}); err == nil || !strings.Contains(err.Error(), "não conectado") {
		t.Errorf("banimento válido deveria seguir para o servidor: %v", err)
	}
	if page, err := api.FindPeople("  "); err != nil || len(page.People) != 0 {
		t.Errorf("busca vazia: %+v, %v", page, err)
	}
	if !looksLikeUID("rUug7rqKZTPhXTDchroe0/SahmKouy7vwsnfEprzHcA=") || looksLikeUID("Leko") {
		t.Error("identidades do TS3 e do TS6")
	}
}

func second[T any](_ T, err error) error { return err }

// O aviso do servidor segue o modo escolhido pelo dono e não volta a cada
// reconexão.
func TestHostMessage(t *testing.T) {
	app, em := newTestApp(t)
	c := app.current()
	windows := func() int { return len(em.eventsNamed("hostMessage")) }
	show := func(mode int, text string, reconnected bool) (logs, opened int) {
		before, w := len(app.API().GetMessages()), windows()
		c.onHostMessage(ts3.ServerInfo{Name: "Casa", HostMessage: text, HostMessageMode: mode}, reconnected)
		if mode == ts3.HostMessageQuit { // este decide depois de conhecer as nossas permissões
			waitFor(t, "a janela do aviso", 3*time.Second, func() bool { return windows() > w })
		}
		return len(app.API().GetMessages()) - before, windows() - w
	}
	for _, tt := range []struct {
		mode         int
		text         string
		reconnected  bool
		logs, opened int
	}{
		{ts3.HostMessageNone, "oi", false, 0, 0},
		{ts3.HostMessageLog, "oi", false, 1, 0},
		{ts3.HostMessageModal, "oi", false, 1, 1},
		{ts3.HostMessageQuit, "oi", false, 1, 1},
		{ts3.HostMessageModal, "", false, 0, 0},
		{ts3.HostMessageModal, "oi", true, 0, 0},
		{ts3.HostMessageQuit, "oi", true, 1, 1},
	} {
		if logs, opened := show(tt.mode, tt.text, tt.reconnected); logs != tt.logs || opened != tt.opened {
			t.Errorf("modo %d (volta: %v): %d no registro, %d janelas", tt.mode, tt.reconnected, logs, opened)
		}
	}
	if m := app.API().GetMessages(); !m[len(m)-1].Rich {
		t.Error("o aviso é BBCode do dono do servidor, como as boas-vindas")
	}
}

// Quem edita um canal sem mandar o banner nem o limite com subcanais (um
// cliente antigo da API) não os apaga.
func TestChannelSpecOptionalFields(t *testing.T) {
	var spec ChannelSpec
	if err := json.Unmarshal([]byte(`{"name":"Sala","maxClients":-1}`), &spec); err != nil {
		t.Fatal(err)
	}
	if s, err := spec.toTS3(); err != nil || s.BannerURL != nil || s.BannerMode != nil || s.MaxFamilyClients != nil {
		t.Errorf("%+v, %v", s, err)
	}
	if err := json.Unmarshal([]byte(`{"name":"Sala","bannerUrl":"","maxFamilyClients":-2}`), &spec); err != nil {
		t.Fatal(err)
	}
	if s, _ := spec.toTS3(); s.BannerURL == nil || *s.BannerURL != "" || *s.MaxFamilyClients != ts3.FamilyInherited {
		t.Errorf("%+v", s)
	}
}
