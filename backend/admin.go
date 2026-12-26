package backend

import (
	"errors"
	"fmt"
	"math"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"furito-ts/ts3"
)

// Administração do servidor (a janela "Administrar servidor"). Quem decide o
// que podemos fazer é o servidor: aqui só se confere a forma do que é enviado.
//
// Chaves de privilégio, senhas temporárias e IPs passam por aqui em texto
// puro, porque é assim que o servidor os manda: eles vão só para a janela que
// os pediu, nunca para o registro do app nem para o disco.

// ---------------------------------------------------------------- permissões

type PermissionInfoDTO struct {
	Name     string `json:"name"`
	Text     string `json:"text"` // em português ("" = não temos; use Desc)
	Desc     string `json:"desc"` // do servidor, em inglês
	Category string `json:"category"`
	Bool     bool   `json:"bool"` // sim/não (senão, número)
}

// GetPermissionCatalog lista as permissões que este servidor conhece, na ordem
// dele.
func (api *API) GetPermissionCatalog() ([]PermissionInfoDTO, error) {
	list, err := api.c.client.Catalog()
	if err != nil {
		return nil, err
	}
	out := make([]PermissionInfoDTO, 0, len(list))
	for _, p := range list {
		if p.Name == "" || ts3.IsGrantPermission(p.Name) {
			continue
		}
		dto := PermissionInfoDTO{Name: p.Name, Desc: p.Description, Category: ts3.PermOther, Bool: strings.HasPrefix(p.Name, "b_")}
		if t, ok := ts3.DescribePermission(p.Name); ok {
			dto.Text, dto.Category = t.Text, t.Category
		}
		out = append(out, dto)
	}
	return out, nil
}

// GetOwnPermissions devolve as nossas permissões que o servidor informa, com 0
// nas que nos faltam. O que não está aqui é desconhecido, e não proibido.
func (api *API) GetOwnPermissions() (map[string]int, error) {
	return api.c.client.OwnPermissions()
}

func (api *API) GetPermissions(kind string, id, id2 int) ([]PermDTO, error) {
	perms, err := api.c.client.Permissions(ts3.PermTarget{Kind: kind, ID: id, ID2: id2})
	if err != nil {
		return nil, err
	}
	out := make([]PermDTO, 0, len(perms))
	for _, p := range perms {
		if !ts3.IsGrantPermission(p.Name) {
			out = append(out, PermDTO{Name: p.Name, Value: p.Value, Negated: p.Negated, Skip: p.Skip})
		}
	}
	return out, nil
}

func (api *API) SetPermissions(kind string, id, id2 int, perms []PermDTO) error {
	list := make([]ts3.Permission, 0, len(perms))
	for _, p := range perms {
		list = append(list, ts3.Permission{Name: strings.TrimSpace(p.Name), Value: p.Value, Negated: p.Negated, Skip: p.Skip})
	}
	return api.c.client.SetPermissions(ts3.PermTarget{Kind: kind, ID: id, ID2: id2}, list)
}

func (api *API) RemovePermissions(kind string, id, id2 int, names []string) error {
	return api.c.client.RemovePermissions(ts3.PermTarget{Kind: kind, ID: id, ID2: id2}, names)
}

// PermSourceDTO é um dos lugares em que uma permissão foi dada a alguém.
type PermSourceDTO struct {
	Kind    string `json:"kind"` // servergroup | channelgroup | channel | client | channelclient
	GroupID int    `json:"groupId"`
	Value   int    `json:"value"`
	Negated bool   `json:"negated"`
	Skip    bool   `json:"skip"`
	Wins    bool   `json:"wins"` // é a que vale
}

type PermExplainDTO struct {
	Name    string          `json:"name"`
	Value   int             `json:"value"`
	Sources []PermSourceDTO `json:"sources"`
}

// ExplainPermissions diz, para cada permissão atribuída a uma pessoa num
// canal, o valor que vale e de onde ele vem.
func (api *API) ExplainPermissions(channelID, databaseID int) ([]PermExplainDTO, error) {
	list, err := api.c.client.PermOverview(channelID, databaseID)
	if err != nil {
		return nil, err
	}
	byName := make(map[string][]ts3.PermAssignment)
	var names []string
	for _, a := range list {
		if ts3.IsGrantPermission(a.Name) {
			continue
		}
		if byName[a.Name] == nil {
			names = append(names, a.Name)
		}
		byName[a.Name] = append(byName[a.Name], a)
	}
	out := make([]PermExplainDTO, 0, len(names))
	for _, name := range names {
		value, winner := ts3.Effective(byName[name])
		e := PermExplainDTO{Name: name, Value: value}
		for i, a := range byName[name] {
			e.Sources = append(e.Sources, PermSourceDTO{Kind: a.Kind, GroupID: a.GroupID, Value: a.Value, Negated: a.Negated, Skip: a.Skip, Wins: i == winner})
		}
		out = append(out, e)
	}
	return out, nil
}

// ---------------------------------------------------------------- grupos

// isServerGroup lê o tipo de grupo que a interface manda.
func isServerGroup(kind string) (bool, error) {
	switch kind {
	case ts3.PermServerGroup:
		return true, nil
	case ts3.PermChannelGroup:
		return false, nil
	}
	return false, errors.New("tipo de grupo desconhecido")
}

func groupName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return "", errors.New("informe o nome do grupo")
	}
	return name, nil
}

// CreateGroup cria um grupo (com source > 0, copiando as permissões daquele) e
// devolve o número dele.
func (api *API) CreateGroup(kind, name string, source int) (int, error) {
	server, err := isServerGroup(kind)
	if err != nil {
		return 0, err
	}
	if name, err = groupName(name); err != nil {
		return 0, err
	}
	return api.c.client.CreateGroup(server, name, source)
}

func (api *API) RenameGroup(kind string, id int, name string) error {
	server, err := isServerGroup(kind)
	if err != nil {
		return err
	}
	if name, err = groupName(name); err != nil {
		return err
	}
	return api.c.client.RenameGroup(server, id, name)
}

// DeleteGroup apaga um grupo, mesmo com gente dentro: a janela já mostrou
// quantas pessoas são.
func (api *API) DeleteGroup(kind string, id int) error {
	server, err := isServerGroup(kind)
	if err != nil {
		return err
	}
	return api.c.client.DeleteGroup(server, id, true)
}

// SortGroups grava a ordem dos grupos, do primeiro para o último. Só muda o
// número de ordem dos que saíram do lugar.
func (api *API) SortGroups(kind string, ids []int) error {
	server, err := isServerGroup(kind)
	if err != nil {
		return err
	}
	snap := api.c.client.Snapshot()
	groups := snap.ChannelGroups
	if server {
		groups = snap.ServerGroups
	}
	current := make([]int, len(ids))
	for i, id := range ids {
		g, ok := groups[id]
		if !ok {
			return errors.New("um dos grupos não existe mais; tente de novo")
		}
		current[i] = g.SortID
	}
	for i, sortID := range newSortIDs(current) {
		if sortID == current[i] {
			continue
		}
		target := ts3.PermTarget{Kind: kind, ID: ids[i]}
		if err := api.c.client.SetPermissions(target, []ts3.Permission{{Name: "i_group_sort_id", Value: sortID}}); err != nil {
			return err
		}
	}
	return nil
}

// newSortIDs devolve números de ordem estritamente crescentes para uma lista,
// mantendo os que já servem: mover um grupo numa lista bem espaçada muda só o
// dele.
func newSortIDs(current []int) []int {
	n := len(current)
	// a maior sequência crescente fica como está (com lugar para os que
	// ficam entre dois mantidos)
	best, prev := make([]int, n), make([]int, n)
	end := -1
	for i := range current {
		best[i], prev[i] = 1, -1
		if current[i] < i+1 { // não caberiam os i anteriores, que começam em 1
			best[i] = 0
			continue
		}
		for j := 0; j < i; j++ {
			if best[j] > 0 && current[i]-current[j] >= i-j && best[j]+1 > best[i] {
				best[i], prev[i] = best[j]+1, j
			}
		}
		if best[i] > 0 && (end < 0 || best[i] > best[end]) {
			end = i
		}
	}
	keep := make([]bool, n)
	for i := end; i >= 0; i = prev[i] {
		keep[i] = true
	}
	out := append([]int(nil), current...)
	for i := 0; i < n; {
		if keep[i] {
			i++
			continue
		}
		j := i
		for j < n && !keep[j] {
			j++
		}
		low, step := 0, 10
		if i > 0 {
			low = out[i-1]
		}
		if j < n {
			step = (out[j] - low) / (j - i + 1)
		}
		for k := i; k < j; k++ {
			out[k] = low + step*(k-i+1)
		}
		i = j
	}
	return out
}

// PersonDTO é alguém que já passou pelo servidor, conectado ou não.
type PersonDTO struct {
	DatabaseID    int    `json:"databaseId"`
	UID           string `json:"uid"`
	Nickname      string `json:"nickname"`
	Description   string `json:"description"`
	Created       int64  `json:"created"` // unix s; 0 = desconhecido
	LastConnected int64  `json:"lastConnected"`
	Connections   int    `json:"connections"`
	LastIP        string `json:"lastIp"`
	ClientID      int    `json:"clientId"`  // > 0 se está conectado e à vista
	ChannelID     int    `json:"channelId"` // nos membros de um grupo de canal: em que canal
	ServerGroups  []int  `json:"serverGroups"`
}

func unixOrZero(t time.Time) int64 {
	if t.IsZero() {
		return 0
	}
	return t.Unix()
}

func personDTO(p ts3.DBClient, online map[int]int) PersonDTO {
	return PersonDTO{
		DatabaseID: p.DatabaseID, UID: p.UID, Nickname: p.Nickname, Description: p.Description,
		Created: unixOrZero(p.Created), LastConnected: unixOrZero(p.LastConnected), Connections: p.Connections,
		LastIP: p.LastIP, ClientID: online[p.DatabaseID], ServerGroups: []int{},
	}
}

// online diz quem está conectado e à vista: número no banco de dados → id de cliente.
func (c *conn) online() map[int]int {
	ids := make(map[int]int)
	for _, cl := range c.client.Snapshot().Clients {
		if cl.Type == 0 && cl.DatabaseID > 0 {
			ids[cl.DatabaseID] = int(cl.ID)
		}
	}
	return ids
}

// maxLookups limita quantas pessoas são consultadas uma a uma num pedido só.
const maxLookups = 60

// GetGroupMembers lista quem está num grupo, conectado ou não.
func (api *API) GetGroupMembers(kind string, id int) ([]PersonDTO, error) {
	server, err := isServerGroup(kind)
	if err != nil {
		return nil, err
	}
	members, err := api.c.client.GroupMembers(server, id)
	if err != nil {
		return nil, err
	}
	online := api.c.online()
	names := make(map[int]ts3.DBClient)
	for _, cl := range api.c.client.Snapshot().Clients {
		names[cl.DatabaseID] = ts3.DBClient{Nickname: cl.Nickname, UID: cl.UID}
	}
	out := make([]PersonDTO, 0, len(members))
	lookups := 0
	for _, m := range members {
		if m.Nickname == "" { // nos grupos de canal o servidor só diz o número
			known, ok := names[m.DatabaseID]
			if !ok && lookups < maxLookups {
				lookups++
				known, _ = api.c.client.DBClient(m.DatabaseID) // sem o nome, fica o número
				names[m.DatabaseID] = known
			}
			m.Nickname, m.UID = known.Nickname, known.UID
		}
		p := personDTO(ts3.DBClient{DatabaseID: m.DatabaseID, UID: m.UID, Nickname: m.Nickname}, online)
		p.ChannelID = m.ChannelID
		out = append(out, p)
	}
	sort.SliceStable(out, func(i, j int) bool { return strings.ToLower(out[i].Nickname) < strings.ToLower(out[j].Nickname) })
	return out, nil
}

// AddGroupMember põe alguém num grupo. Num grupo de canal, é o grupo da pessoa
// naquele canal.
func (api *API) AddGroupMember(kind string, groupID, databaseID, channelID int) error {
	server, err := isServerGroup(kind)
	if err != nil {
		return err
	}
	if server {
		return api.c.client.AddServerGroup(databaseID, groupID)
	}
	if channelID <= 0 {
		return errors.New("escolha o canal")
	}
	return api.c.client.SetChannelGroup(databaseID, channelID, groupID)
}

// RemoveGroupMember tira alguém de um grupo. Quem sai de um grupo de canal
// volta para o padrão: ninguém fica sem grupo de canal.
func (api *API) RemoveGroupMember(kind string, groupID, databaseID, channelID int) error {
	server, err := isServerGroup(kind)
	if err != nil {
		return err
	}
	if server {
		return api.c.client.RemoveServerGroup(databaseID, groupID)
	}
	def := api.c.client.Snapshot().Server.DefaultChannelGroup
	if def == 0 {
		return errors.New("o servidor não disse qual é o grupo de canal padrão")
	}
	return api.c.client.SetChannelGroup(databaseID, channelID, def)
}

// ---------------------------------------------------------------- ícones

type IconFileDTO struct {
	ID       uint32   `json:"id"`
	Size     int64    `json:"size"`
	Modified int64    `json:"modified"` // unix s
	Uses     []string `json:"uses"`     // onde aparece, até onde dá para ver
}

// iconUses diz onde cada ícone aparece: no servidor, nos grupos, nos canais e
// nas pessoas que estão à vista (o servidor não informa as demais).
func iconUses(snap ts3.Snapshot) map[uint32][]string {
	uses := make(map[uint32][]string)
	add := func(id uint32, what string) {
		if id != 0 {
			uses[id] = append(uses[id], what)
		}
	}
	add(snap.Server.IconID, "servidor")
	for _, groups := range []struct {
		kind string
		list map[int]ts3.GroupInfo
	}{{"grupo", snap.ServerGroups}, {"grupo de canal", snap.ChannelGroups}} {
		ids := make([]int, 0, len(groups.list))
		for id, g := range groups.list {
			if g.Type == 1 {
				ids = append(ids, id)
			}
		}
		sort.Ints(ids)
		for _, id := range ids {
			add(groups.list[id].IconID, groups.kind+" "+groups.list[id].Name)
		}
	}
	for _, ch := range snap.Channels {
		add(ch.Channel.IconID, "canal "+ch.Channel.Name)
	}
	for _, cl := range snap.Clients {
		add(cl.IconID, "pessoa "+cl.Nickname)
	}
	return uses
}

func (api *API) ListIcons() ([]IconFileDTO, error) {
	icons, err := api.c.client.ListIcons()
	if err != nil {
		return nil, err
	}
	uses := iconUses(api.c.client.Snapshot())
	out := make([]IconFileDTO, 0, len(icons))
	for _, ic := range icons {
		dto := IconFileDTO{ID: ic.ID, Size: ic.Size, Modified: unixOrZero(ic.Modified), Uses: uses[ic.ID]}
		if dto.Uses == nil {
			dto.Uses = []string{}
		}
		out = append(out, dto)
	}
	return out, nil
}

type IconUploadDTO struct {
	IDs    []uint32 `json:"ids"`    // os enviados, na ordem escolhida
	Errors []string `json:"errors"` // "arquivo: motivo"
}

// UploadIcons envia como ícones as imagens que o usuário escolher.
func (api *API) UploadIcons() (IconUploadDTO, error) {
	open := api.app.openPicker.Load()
	if open == nil || *open == nil {
		return IconUploadDTO{}, errors.New("seletor de arquivos indisponível")
	}
	paths, err := (*open)("Escolher imagens para usar como ícones", true)
	if err != nil {
		return IconUploadDTO{}, err
	}
	return api.c.uploadIcons(paths), nil
}

func (c *conn) uploadIcons(paths []string) IconUploadDTO {
	out := IconUploadDTO{IDs: []uint32{}, Errors: []string{}}
	for _, path := range paths {
		id, err := c.uploadIcon(path)
		if err != nil {
			out.Errors = append(out.Errors, filepath.Base(path)+": "+err.Error())
			continue
		}
		out.IDs = append(out.IDs, id)
	}
	return out
}

func (c *conn) uploadIcon(path string) (uint32, error) {
	info, err := os.Stat(path)
	if err != nil || info.IsDir() {
		return 0, errors.New("não foi possível abrir o arquivo")
	}
	if info.Size() > maxIconSource {
		return 0, errors.New("imagem grande demais (máximo 20 MB)")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return 0, errors.New("não foi possível abrir o arquivo")
	}
	icon, err := makeIcon(data)
	if err != nil {
		return 0, err
	}
	id, err := c.client.UploadIcon(icon)
	if err != nil {
		return 0, err
	}
	c.forgetIcon(id) // se já tinha sido procurado sem sucesso
	return id, nil
}

// forgetIcon faz um ícone ser buscado de novo no servidor.
func (c *conn) forgetIcon(id uint32) {
	c.app.iconMu.Lock()
	delete(c.iconFailed, id)
	delete(c.app.icons, id)
	c.app.iconMu.Unlock()
	os.Remove(filepath.Join(c.app.iconDir, strconv.FormatUint(uint64(id), 10)))
}

func (api *API) DeleteIcon(id uint32) error {
	if err := api.c.client.DeleteIcon(id); err != nil {
		return err
	}
	api.c.forgetIcon(id)
	return nil
}

// SetIcon troca o ícone de algo: "server", ou um alvo de permissão (grupo,
// canal, pessoa). 0 tira o ícone.
func (api *API) SetIcon(kind string, id int, icon uint32) error {
	if kind == "server" {
		return api.c.client.EditServer([]ts3.Param{{Key: "virtualserver_icon_id", Value: strconv.FormatUint(uint64(icon), 10)}})
	}
	target := ts3.PermTarget{Kind: kind, ID: id}
	if icon == 0 {
		return api.c.client.RemovePermissions(target, []string{"i_icon_id"})
	}
	return api.c.client.SetPermissions(target, []ts3.Permission{{Name: "i_icon_id", Value: int(icon)}})
}

// ---------------------------------------------------------------- configurações do servidor

// Tipos de configuração.
const (
	settingText     = "text"
	settingInt      = "int"
	settingBool     = "bool"
	settingFloat    = "float"
	settingQuota    = "quota" // número sem sinal; "" = sem limite
	settingPassword = "password"
)

type serverSetting struct {
	key, kind, perm string
	min, max        int64
}

const permVS = "b_virtualserver_modify_"

// serverSettings são as configurações que a janela edita, com a permissão que
// o servidor exige para cada uma. O ícone tem caminho próprio (SetIcon).
var serverSettings = []serverSetting{
	{key: "name", kind: settingText, perm: permVS + "name"},
	{key: "name_phonetic", kind: settingText, perm: permVS + "name"},
	{key: "password", kind: settingPassword, perm: permVS + "password"},
	{key: "maxclients", kind: settingInt, perm: permVS + "maxclients", min: 1, max: 100000},
	{key: "reserved_slots", kind: settingInt, perm: permVS + "reserved_slots", max: 100000},
	{key: "welcomemessage", kind: settingText, perm: permVS + "welcomemessage"},
	{key: "hostmessage", kind: settingText, perm: permVS + "hostmessage"},
	{key: "hostmessage_mode", kind: settingInt, perm: permVS + "hostmessage", max: 3},

	{key: "hostbanner_gfx_url", kind: settingText, perm: permVS + "hostbanner"},
	{key: "hostbanner_url", kind: settingText, perm: permVS + "hostbanner"},
	{key: "hostbanner_gfx_interval", kind: settingInt, perm: permVS + "hostbanner", max: 86400},
	{key: "hostbanner_mode", kind: settingInt, perm: permVS + "hostbanner", max: 2},
	{key: "hostbutton_gfx_url", kind: settingText, perm: permVS + "hostbutton"},
	{key: "hostbutton_tooltip", kind: settingText, perm: permVS + "hostbutton"},
	{key: "hostbutton_url", kind: settingText, perm: permVS + "hostbutton"},

	{key: "needed_identity_security_level", kind: settingInt, perm: permVS + "needed_identity_security_level", max: 60},
	{key: "codec_encryption_mode", kind: settingInt, perm: permVS + "codec_encryption_mode", max: 2},
	{key: "antiflood_points_tick_reduce", kind: settingInt, perm: permVS + "antiflood", min: 1, max: 1000000},
	{key: "antiflood_points_needed_command_block", kind: settingInt, perm: permVS + "antiflood", max: 1000000},
	{key: "antiflood_points_needed_ip_block", kind: settingInt, perm: permVS + "antiflood", max: 1000000},
	{key: "antiflood_points_needed_plugin_block", kind: settingInt, perm: permVS + "antiflood", max: 1000000},
	{key: "complain_autoban_count", kind: settingInt, perm: permVS + "complain", max: 1000000},
	{key: "complain_autoban_time", kind: settingInt, perm: permVS + "complain", max: 1000000000},
	{key: "complain_remove_time", kind: settingInt, perm: permVS + "complain", max: 1000000000},

	{key: "default_server_group", kind: settingInt, perm: permVS + "default_servergroup", min: 1, max: math.MaxInt32},
	{key: "default_channel_group", kind: settingInt, perm: permVS + "default_channelgroup", min: 1, max: math.MaxInt32},
	{key: "default_channel_admin_group", kind: settingInt, perm: permVS + "default_channeladmingroup", min: 1, max: math.MaxInt32},
	{key: "channel_temp_delete_delay_default", kind: settingInt, perm: permVS + "channel_temp_delete_delay_default", max: 1000000000},
	{key: "priority_speaker_dimm_modificator", kind: settingFloat, perm: permVS + "priority_speaker_dimm_modificator", min: -50, max: 0},
	{key: "min_clients_in_channel_before_forced_silence", kind: settingInt, perm: permVS + "channel_forced_silence", max: 1000000},

	{key: "download_quota", kind: settingQuota, perm: permVS + "ft_quotas", max: math.MaxUint32},
	{key: "upload_quota", kind: settingQuota, perm: permVS + "ft_quotas", max: math.MaxUint32},
	{key: "max_download_total_bandwidth", kind: settingQuota, perm: permVS + "ft_settings"},
	{key: "max_upload_total_bandwidth", kind: settingQuota, perm: permVS + "ft_settings"},
	{key: "log_client", kind: settingBool, perm: permVS + "log_settings"},
	{key: "log_query", kind: settingBool, perm: permVS + "log_settings"},
	{key: "log_channel", kind: settingBool, perm: permVS + "log_settings"},
	{key: "log_permissions", kind: settingBool, perm: permVS + "log_settings"},
	{key: "log_server", kind: settingBool, perm: permVS + "log_settings"},
	{key: "log_filetransfer", kind: settingBool, perm: permVS + "log_settings"},
}

const settingPrefix = "virtualserver_"

// unlimitedQuota: o servidor guarda "sem limite" como o maior número que cabe,
// de 32 bits nas cotas (max preenchido na tabela) e de 64 na velocidade.
const unlimitedQuota = math.MaxUint32

type ServerSettingDTO struct {
	Key   string `json:"key"`
	Kind  string `json:"kind"`
	Perm  string `json:"perm"` // a permissão que o servidor exige para mudar
	Value string `json:"value"`
	Known bool   `json:"known"` // o servidor informou o valor atual
	Min   int64  `json:"min"`
	Max   int64  `json:"max"`
}

// GetServerSettings lê as configurações do servidor. Em "password", o valor é
// "1" quando há uma senha: ela mesma o servidor não conta.
func (api *API) GetServerSettings() ([]ServerSettingDTO, error) {
	vars, err := api.c.client.ServerVars()
	if err != nil {
		return nil, err
	}
	out := make([]ServerSettingDTO, 0, len(serverSettings))
	for _, s := range serverSettings {
		out = append(out, s.dto(vars))
	}
	return out, nil
}

func (s serverSetting) dto(vars map[string]string) ServerSettingDTO {
	key := settingPrefix + s.key
	if s.kind == settingPassword {
		key = settingPrefix + "flag_password"
	}
	value, known := vars[key]
	switch s.kind {
	case settingQuota:
		if n, err := strconv.ParseUint(value, 10, 64); err != nil || n >= unlimitedQuota {
			value = ""
		}
	case settingFloat:
		if f, err := strconv.ParseFloat(value, 64); err == nil {
			value = strconv.FormatFloat(f, 'f', -1, 64)
		}
	}
	return ServerSettingDTO{Key: s.key, Kind: s.kind, Perm: s.perm, Value: value, Known: known, Min: s.min, Max: s.max}
}

// encode confere um valor vindo da interface e o escreve como o servidor
// espera.
func (s serverSetting) encode(value string) (string, error) {
	invalid := fmt.Errorf("valor inválido em %q", s.key)
	switch s.kind {
	case settingText:
		return value, nil
	case settingPassword:
		return ts3.HashPassword(value), nil
	case settingBool:
		if value != "0" && value != "1" {
			return "", invalid
		}
		return value, nil
	case settingInt:
		n, err := strconv.ParseInt(strings.TrimSpace(value), 10, 64)
		if err != nil || n < s.min || n > s.max {
			return "", fmt.Errorf("%w: use um número de %d a %d", invalid, s.min, s.max)
		}
		return strconv.FormatInt(n, 10), nil
	case settingFloat:
		f, err := strconv.ParseFloat(strings.Replace(strings.TrimSpace(value), ",", ".", 1), 64)
		if err != nil || math.IsNaN(f) || f < float64(s.min) || f > float64(s.max) {
			return "", fmt.Errorf("%w: use um número de %d a %d", invalid, s.min, s.max)
		}
		return strconv.FormatFloat(f, 'f', -1, 64), nil
	case settingQuota:
		value = strings.TrimSpace(value)
		limit := uint64(math.MaxUint64)
		if s.max > 0 {
			limit = uint64(s.max)
		}
		if value == "" {
			return strconv.FormatUint(limit, 10), nil
		}
		n, err := strconv.ParseUint(value, 10, 64)
		if err != nil || n > limit {
			return "", fmt.Errorf("%w: use um número, ou deixe vazio para não ter limite", invalid)
		}
		return strconv.FormatUint(n, 10), nil
	}
	return "", invalid
}

// SetServerSettings muda as configurações indicadas. A janela manda só o que a
// pessoa mudou: o servidor confere uma permissão por item.
func (api *API) SetServerSettings(changes map[string]string) error {
	params, err := encodeSettings(changes)
	if err != nil {
		return err
	}
	return api.c.client.EditServer(params)
}

func encodeSettings(changes map[string]string) ([]ts3.Param, error) {
	var params []ts3.Param
	for _, s := range serverSettings { // na ordem da tabela, para o comando ser sempre o mesmo
		value, ok := changes[s.key]
		if !ok {
			continue
		}
		encoded, err := s.encode(value)
		if err != nil {
			return nil, err
		}
		params = append(params, ts3.Param{Key: settingPrefix + s.key, Value: encoded})
	}
	if len(params) != len(changes) {
		return nil, errors.New("configuração desconhecida")
	}
	return params, nil
}

// onHostMessage mostra o aviso que o dono do servidor deixou para quem entra,
// do jeito que ele escolheu. Ao voltar de uma queda ele não se repete.
func (c *conn) onHostMessage(srv ts3.ServerInfo, reconnected bool) {
	mode := srv.HostMessageMode
	if srv.HostMessage == "" || mode == ts3.HostMessageNone || reconnected && mode != ts3.HostMessageQuit {
		return
	}
	c.addMessage(Message{Kind: "log", Level: "warn", Text: srv.HostMessage, Rich: true})
	show := func(quit bool) {
		c.app.emit("hostMessage", HostMessageDTO{Tab: c.id, Server: srv.Name, Text: clipBytes(srv.HostMessage, maxMessageText), Quit: quit})
	}
	switch mode {
	case ts3.HostMessageModal:
		show(false)
	case ts3.HostMessageQuit:
		// Neste modo quem recebe o aviso não fica, e quem tem de sair é o
		// cliente: o servidor não desconecta ninguém. Quem pode mudar o aviso
		// fica, ou não teria como voltar atrás.
		go func() {
			if c.mayChangeHostMessage() {
				show(false)
				return
			}
			show(true)
			c.cancelReconnect(true)
			c.client.Disconnect()
		}()
	}
}

// mayChangeHostMessage espera as nossas permissões, que chegam logo depois de
// entrar, e diz se podemos mudar o aviso do servidor.
func (c *conn) mayChangeHostMessage() bool {
	for i := 0; i < 30; i++ {
		own, err := c.client.OwnPermissions()
		if err != nil {
			return false
		}
		if len(own) > 0 {
			return own["b_virtualserver_modify_hostmessage"] != 0
		}
		time.Sleep(100 * time.Millisecond)
	}
	return false
}

// HostMessageDTO é o aviso do servidor que aparece numa janela.
type HostMessageDTO struct {
	Tab    int    `json:"tab"`
	Server string `json:"server"`
	Text   string `json:"text"` // BBCode do dono do servidor
	Quit   bool   `json:"quit"` // saímos do servidor, a pedido dele
}

// ---------------------------------------------------------------- canais

// MoveChannel põe um canal dentro de parentID (0 = raiz), logo depois do canal
// afterID (0 = primeiro).
func (api *API) MoveChannel(channelID, parentID, afterID int) error {
	parents := make(map[int]int)
	for _, oc := range api.c.client.Snapshot().Channels {
		parents[oc.Channel.ID] = oc.Channel.ParentID
	}
	if _, ok := parents[channelID]; !ok {
		return errors.New("o canal não existe mais")
	}
	for id, steps := parentID, 0; id != 0 && steps <= len(parents); id, steps = parents[id], steps+1 {
		if id == channelID {
			return errors.New("um canal não pode ficar dentro dele mesmo")
		}
	}
	return api.c.client.MoveChannel(channelID, parentID, afterID)
}

// ---------------------------------------------------------------- pessoas

type PeoplePageDTO struct {
	People []PersonDTO `json:"people"`
	Total  int         `json:"total"`
	Hidden int         `json:"hidden"` // fora desta página de propósito (queryGuest), mas contados em Total
}

// queryGuest é a entrada do servidor para conexões ServerQuery: não é ninguém.
const queryGuest = "ServerQuery"

// ListPeople devolve uma página de quem já passou pelo servidor.
func (api *API) ListPeople(start, count int) (PeoplePageDTO, error) {
	people, total, err := api.c.client.DBClients(start, count)
	if err != nil {
		return PeoplePageDTO{}, err
	}
	online := api.c.online()
	out := PeoplePageDTO{People: make([]PersonDTO, 0, len(people)), Total: total}
	for _, p := range people {
		if p.UID != queryGuest {
			out.People = append(out.People, personDTO(p, online))
		} else {
			out.Hidden++
		}
	}
	return out, nil
}

// maxFound limita os resultados de uma busca: cada um é um pedido ao servidor.
const maxFound = 30

// FindPeople procura por parte do apelido ou pela identidade inteira.
func (api *API) FindPeople(text string) (PeoplePageDTO, error) {
	text = strings.TrimSpace(text)
	out := PeoplePageDTO{People: []PersonDTO{}}
	if text == "" {
		return out, nil
	}
	ids, err := api.c.client.FindDBClients(text, looksLikeUID(text))
	if err != nil {
		return out, err
	}
	out.Total = len(ids)
	online := api.c.online()
	for _, id := range ids[:min(len(ids), maxFound)] {
		p, err := api.c.client.DBClient(id)
		if err != nil {
			var refused *ts3.ServerError
			if errors.As(err, &refused) && refused.Permission != "" {
				return out, err // sem permissão para um, sem permissão para todos
			}
			continue
		}
		if p.UID != queryGuest {
			out.People = append(out.People, personDTO(p, online))
		}
	}
	return out, nil
}

var uidPattern = regexp.MustCompile(`^(?:[A-Za-z0-9+/]{27}=|[A-Za-z0-9+/]{43}=)$`)

// looksLikeUID diz se um texto é uma identidade inteira: o SHA-1 (TS3) ou o
// SHA-256 (TS6) da chave, em base64.
func looksLikeUID(s string) bool { return uidPattern.MatchString(s) }

// GetPerson devolve os dados e os grupos de uma pessoa.
func (api *API) GetPerson(databaseID int) (PersonDTO, error) {
	p, err := api.c.client.DBClient(databaseID)
	if err != nil {
		return PersonDTO{}, err
	}
	dto := personDTO(p, api.c.online())
	groups, err := api.c.client.ServerGroupsOf(databaseID)
	if err != nil {
		return PersonDTO{}, err
	}
	dto.ServerGroups = append(dto.ServerGroups, groups...)
	return dto, nil
}

// SetPersonDescription muda a anotação que o servidor guarda de uma pessoa.
func (api *API) SetPersonDescription(databaseID int, text string) error {
	return api.c.client.SetClientDescription(databaseID, text)
}

// ---------------------------------------------------------------- banimentos

type BanDTO struct {
	ID           int    `json:"id"`
	IP           string `json:"ip"`
	Name         string `json:"name"` // expressão regular
	UID          string `json:"uid"`
	LastNickname string `json:"lastNickname"`
	Created      int64  `json:"created"`  // unix s
	Duration     int64  `json:"duration"` // segundos; 0 = para sempre
	Reason       string `json:"reason"`
	Invoker      string `json:"invoker"`
	Enforcements int    `json:"enforcements"`
}

func (api *API) GetBans() ([]BanDTO, error) {
	bans, err := api.c.client.Bans()
	if err != nil {
		return nil, err
	}
	out := make([]BanDTO, 0, len(bans))
	for _, b := range bans {
		uid := b.UID
		if uid == "" {
			uid = b.MyTSID
		}
		out = append(out, BanDTO{ID: b.ID, IP: b.IP, Name: b.Name, UID: uid, LastNickname: b.LastNickname,
			Created: unixOrZero(b.Created), Duration: int64(b.Duration / time.Second), Reason: b.Reason, Invoker: b.Invoker, Enforcements: b.Enforcements})
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Created > out[j].Created })
	return out, nil
}

// AddBan bane por IP, apelido ou identidade, mesmo de quem não está conectado.
func (api *API) AddBan(b BanDTO) error {
	b.IP, b.UID = strings.TrimSpace(b.IP), strings.TrimSpace(b.UID)
	if b.IP != "" && net.ParseIP(b.IP) == nil {
		return errors.New("endereço IP inválido")
	}
	if b.UID != "" && !looksLikeUID(b.UID) {
		return errors.New("identidade inválida: ela tem 28 ou 44 letras e termina em =")
	}
	snap := api.c.client.Snapshot()
	for _, cl := range snap.Clients {
		if cl.ID != snap.SelfID {
			continue
		}
		if b.UID != "" && b.UID == cl.UID {
			return errors.New("esta é a sua própria identidade")
		}
		if b.Name != "" {
			if re, err := regexp.Compile("^(?:" + b.Name + ")$"); err == nil && re.MatchString(cl.Nickname) {
				return errors.New("esta regra também baniria você (" + cl.Nickname + ")")
			}
		}
	}
	return api.c.client.AddBan(ts3.Ban{IP: b.IP, Name: b.Name, UID: b.UID, Reason: b.Reason, Duration: time.Duration(max(b.Duration, 0)) * time.Second})
}

func (api *API) DeleteBan(id int) error { return api.c.client.DeleteBan(id) }

func (api *API) DeleteAllBans() error { return api.c.client.DeleteAllBans() }

// ---------------------------------------------------------------- chaves e senhas temporárias

type PrivilegeKeyDTO struct {
	Key         string `json:"key"`
	Kind        string `json:"kind"` // servergroup | channelgroup
	GroupID     int    `json:"groupId"`
	ChannelID   int    `json:"channelId"`
	Created     int64  `json:"created"`
	Description string `json:"description"`
}

func (api *API) GetPrivilegeKeys() ([]PrivilegeKeyDTO, error) {
	keys, err := api.c.client.PrivilegeKeys()
	if err != nil {
		return nil, err
	}
	out := make([]PrivilegeKeyDTO, 0, len(keys))
	for _, k := range keys {
		kind := ts3.PermChannelGroup
		if k.Server {
			kind = ts3.PermServerGroup
		}
		out = append(out, PrivilegeKeyDTO{Key: k.Key, Kind: kind, GroupID: k.GroupID, ChannelID: k.ChannelID, Created: unixOrZero(k.Created), Description: k.Description})
	}
	return out, nil
}

// AddPrivilegeKey cria uma chave que dá um grupo a quem a usar e a devolve.
func (api *API) AddPrivilegeKey(kind string, groupID, channelID int, description string) (string, error) {
	server, err := isServerGroup(kind)
	if err != nil {
		return "", err
	}
	if !server && channelID <= 0 {
		return "", errors.New("escolha o canal em que o grupo vale")
	}
	return api.c.client.AddPrivilegeKey(ts3.PrivilegeKey{Server: server, GroupID: groupID, ChannelID: channelID, Description: strings.TrimSpace(description)})
}

func (api *API) DeletePrivilegeKey(key string) error { return api.c.client.DeletePrivilegeKey(key) }

type TempPasswordDTO struct {
	Password    string `json:"password"`
	Description string `json:"description"`
	Creator     string `json:"creator"`
	Start       int64  `json:"start"`
	End         int64  `json:"end"`
	ChannelID   int    `json:"channelId"`
}

func (api *API) GetTempPasswords() ([]TempPasswordDTO, error) {
	list, err := api.c.client.TempPasswords()
	if err != nil {
		return nil, err
	}
	out := make([]TempPasswordDTO, 0, len(list))
	for _, p := range list {
		out = append(out, TempPasswordDTO{Password: p.Password, Description: p.Description, Creator: p.Creator,
			Start: unixOrZero(p.Start), End: unixOrZero(p.End), ChannelID: p.ChannelID})
	}
	return out, nil
}

// AddTempPassword cria uma senha do servidor que vale por seconds segundos.
// Quem a usa cai em channelID (0 = o canal padrão).
func (api *API) AddTempPassword(password, description string, seconds, channelID int, channelPassword string) error {
	if password == "" {
		return errors.New("informe a senha")
	}
	if seconds <= 0 {
		return errors.New("informe por quanto tempo a senha vale")
	}
	return api.c.client.AddTempPassword(password, strings.TrimSpace(description), time.Duration(seconds)*time.Second, channelID, channelPassword)
}

func (api *API) DeleteTempPassword(password string) error {
	return api.c.client.DeleteTempPassword(password)
}

// ---------------------------------------------------------------- reclamações e registro

type ComplaintDTO struct {
	TargetID   int    `json:"targetId"`
	TargetName string `json:"targetName"`
	FromID     int    `json:"fromId"`
	FromName   string `json:"fromName"`
	Message    string `json:"message"`
	Time       int64  `json:"time"`
}

func (api *API) GetComplaints() ([]ComplaintDTO, error) {
	list, err := api.c.client.Complaints()
	if err != nil {
		return nil, err
	}
	out := make([]ComplaintDTO, 0, len(list))
	for _, c := range list {
		out = append(out, ComplaintDTO{TargetID: c.TargetID, TargetName: c.TargetName, FromID: c.FromID, FromName: c.FromName, Message: c.Message, Time: unixOrZero(c.Time)})
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].TargetID != out[j].TargetID {
			return out[i].TargetID < out[j].TargetID
		}
		return out[i].Time > out[j].Time
	})
	return out, nil
}

// AddComplaint reclama de alguém para quem modera o servidor.
func (api *API) AddComplaint(databaseID int, message string) error {
	message = strings.TrimSpace(message)
	if message == "" {
		return errors.New("escreva o motivo da reclamação")
	}
	return api.c.client.AddComplaint(databaseID, message)
}

// DeleteComplaint apaga uma reclamação; com fromID 0, todas sobre a pessoa.
func (api *API) DeleteComplaint(targetID, fromID int) error {
	if fromID == 0 {
		return api.c.client.DeleteComplaints(targetID)
	}
	return api.c.client.DeleteComplaint(targetID, fromID)
}

type LogLineDTO struct {
	Time  int64  `json:"time"` // unix ms; 0 = sem data
	Level string `json:"level"`
	Area  string `json:"area"`
	Text  string `json:"text"`
}

type LogPageDTO struct {
	Lines []LogLineDTO `json:"lines"` // da mais nova para a mais antiga
	Next  int64        `json:"next"`  // passe a GetServerLog para ver as anteriores; 0 = não há
}

func (api *API) GetServerLog(before int64) (LogPageDTO, error) {
	lines, next, err := api.c.client.ServerLog(before)
	if err != nil {
		return LogPageDTO{}, err
	}
	out := LogPageDTO{Lines: make([]LogLineDTO, 0, len(lines)), Next: next}
	for _, l := range lines {
		ms := int64(0)
		if !l.Time.IsZero() {
			ms = l.Time.UnixMilli()
		}
		out.Lines = append(out.Lines, LogLineDTO{Time: ms, Level: l.Level, Area: l.Area, Text: l.Text})
	}
	return out, nil
}
